package server

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"openoutpost/internal/card"
	"openoutpost/internal/content"
	"openoutpost/internal/host"
	"openoutpost/internal/self"
)

// A new Raspberry Pi sets itself up from files on its card. Someone writes the
// normal Raspberry Pi OS to a card, and copies what is in the zip from here to
// the small part of it that every computer can read. No Internet is needed.

const (
	piAll = "arm"   // runs on every model
	pi64  = "arm64" // a little faster on newer ones
)

// piPrograms finds the programs to put on a card, by the kind of processor.
func (s *Server) piPrograms() map[string]string {
	l, versions := map[string]string{}, map[string]string{}
	for _, k := range s.kitFiles() {
		if m := kitProgram.FindStringSubmatch(k.Name); m != nil && m[2] == "linux" && (m[3] == piAll || m[3] == pi64) && atLeast(m[1], 0, 1, 4) {
			if v := versions[m[3]]; v == "" || newer(m[1], v) {
				l[m[3]], versions[m[3]] = filepath.Join(s.kitDir(), k.Name), m[1]
			}
		}
	}
	if runtime.GOOS == "linux" && (runtime.GOARCH == piAll || runtime.GOARCH == pi64) && l[runtime.GOARCH] == "" {
		if exe, err := self.Path(); err == nil {
			l[runtime.GOARCH] = exe
		}
	}
	return l
}

var plainVersion = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)`)

// atLeast compares versions. One without a number is someone's own build.
func atLeast(v string, want ...int) bool {
	m := plainVersion.FindStringSubmatch(v)
	if m == nil {
		return true
	}
	for i, w := range want {
		var n int
		fmt.Sscan(m[i+1], &n)
		if n != w {
			return n > w
		}
	}
	return true
}

func newer(a, b string) bool {
	var n [3]int
	m := plainVersion.FindStringSubmatch(b)
	if m == nil {
		return false
	}
	for i := range n {
		fmt.Sscan(m[i+1], &n[i])
	}
	return a != b && atLeast(a, n[:]...)
}

func (s *Server) released() bool {
	return plainVersion.FindString(s.opt.Version) == s.opt.Version && s.opt.Version != "" && atLeast(s.opt.Version, 0, 1, 4)
}

func (s *Server) piPage(w http.ResponseWriter, r *http.Request) {
	s.showPi(w, r, 200, host.Card{Network: host.Network{Mode: host.Own, Own: host.WiFi{Name: "Outpost"}, Country: countryOf(r)}, Code: setupCode()}, "", "")
}

// setupCode is short enough to type on a phone. Guessing is slowed down.
func setupCode() string { return randomPassword()[:14] }

func (s *Server) showPi(w http.ResponseWriter, r *http.Request, status int, c host.Card, key, problem string) {
	p := s.piPrograms()
	system, tools := s.cardFiles()
	d := map[string]any{"C": c, "Key": key, "Error": problem, "Countries": host.Countries, "Done": r.URL.Query().Get("done"),
		"Ready": len(p) > 0, "All": p[piAll] != "", "Get": s.getting.state(), "CanGet": s.released() && s.opt.Demo == 0, "Secure": r.TLS != nil,
		"System": system, "Tools": tools, "Image": system != nil && s.mayImage(r), "Write": system != nil && s.canWrite(r)}
	if free, ok := content.Free(s.opt.DataDir); ok {
		d["Free"], d["FreeKnown"] = max(0, free-keepFree), true
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, status, "pi", "Set up a Raspberry Pi", "resources", d)
}

// mayImage is for people with an account, as a whole image is a lot of work
// for a small computer.
func (s *Server) mayImage(r *http.Request) bool {
	return s.opt.Demo == 0 && (s.user(r) != nil || s.duty(r) != 0)
}

var (
	isCode   = regexp.MustCompile(`^[a-z0-9-]{8,40}$`).MatchString
	isSSHKey = regexp.MustCompile(`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(256|384|521)|sk-[a-z0-9@.-]+) [A-Za-z0-9+/=]+( [A-Za-z0-9@._ -]*)?$`).MatchString
)

func (s *Server) piCard(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("card "+visitor(clientIP(r)), 6, 3) {
		s.message(w, r, http.StatusTooManyRequests, "Slow down a little", tooFast)
		return
	}
	c := host.Card{Network: tidyNetwork(networkFrom(r)), Name: clip(strings.Join(strings.Fields(r.FormValue("outpost")), " "), 80), Code: r.FormValue("code"), Zone: r.FormValue("zone"), Made: time.Now().Unix()}
	key := strings.TrimSpace(r.FormValue("key"))
	err := c.Check()
	if err == nil && !isCode(c.Code) {
		err = errors.New("load this page again for a new code")
	}
	if err == nil && key != "" && (len(key) > 2000 || !isSSHKey(key)) {
		err = errors.New("an SSH key is one line, and starts like ssh-ed25519 AAAA")
	}
	programs := s.piPrograms()
	if err == nil && len(programs) == 0 {
		err = errors.New("the program for a Raspberry Pi is not here yet")
	}
	if err != nil {
		s.showPi(w, r, 400, c, key, sentence(err)+".")
		return
	}
	files, err := cardFilesFor(c, key, programs)
	if err != nil {
		s.showPi(w, r, 500, c, key, sentence(err)+".")
		return
	}
	system, _ := s.cardFiles()
	switch do := r.FormValue("do"); {
	case do == "image" && system != nil && s.mayImage(r):
		s.sendImage(w, r, system, files)
		return
	case do == "write" && system != nil && s.canWrite(r):
		s.writing.mu.Lock()
		if !s.writing.busy {
			s.writing.plan, s.writing.done, s.writing.fault = &cardPlan{c, files, time.Now()}, false, ""
		}
		s.writing.mu.Unlock()
		http.Redirect(w, r, "/operator/card", http.StatusSeeOther)
		return
	case do != "" && do != "files":
		s.showPi(w, r, 403, c, key, "Sign in first, and try again.")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="outpost-card.zip"`)
	h.Set("Cache-Control", "no-store")
	http.NewResponseController(w).SetWriteDeadline(time.Time{})
	if err := writeCard(w, files); err != nil {
		panic(http.ErrAbortHandler) // so that the browser sees it is not whole
	}
}

func writeCard(w io.Writer, files []card.File) error {
	z := zip.NewWriter(w)
	now := time.Now()
	for _, f := range files {
		o, err := z.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		_, err = io.Copy(o, in)
		in.Close()
		if err != nil {
			return err
		}
	}
	return z.Close()
}

// cardUserData is read by cloud-init, which is part of Raspberry Pi OS. Its
// usual place for commands comes only after someone has answered questions at a
// keyboard, so this uses an earlier one. That one runs at every start, and does
// nothing once the settings are gone.
func cardUserData(key string) string {
	t := "#cloud-config\n# Made by OpenOutpost.\nbootcmd:\n  - [sh, -c, 'if [ -f /boot/firmware/openoutpost/start.sh ]; then sh /boot/firmware/openoutpost/start.sh; fi']\n"
	if key != "" {
		k, _ := json.Marshal(key) // which is also right for YAML
		t += "enable_ssh: true\nssh_pwauth: false\nusers:\n  - name: outpost\n    groups: [adm, dialout, sudo, plugdev, netdev]\n    shell: /bin/bash\n    lock_passwd: true\n    sudo: 'ALL=(ALL) NOPASSWD:ALL'\n    ssh_authorized_keys:\n      - " + string(k) + "\n"
	}
	return t
}

const cardStart = `#!/bin/sh
# Sets up OpenOutpost when a Raspberry Pi starts for the first time.
cd "$(dirname "$0")" || exit 0
[ -f settings.json ] || exit 0
case "$(uname -m)" in
  aarch64) kind=arm64 ;;
  x86_64) kind=amd64 ;;
  *) kind=arm ;;
esac
[ -f "openoutpost-linux-$kind" ] || kind=arm
to=/usr/local/lib/openoutpost
mkdir -p "$to"
cp "openoutpost-linux-$kind" "$to/openoutpost.new" && chmod 755 "$to/openoutpost.new" && mv -f "$to/openoutpost.new" "$to/openoutpost" || exit 0
exec systemd-run --no-block --collect --unit=openoutpost-setup --description="Setting up OpenOutpost" \
  --property=After=NetworkManager.service --property=Wants=NetworkManager.service \
  "$to/openoutpost" setup -card "$PWD"
`

// --- Getting the programs --------------------------------------------------

const releases = "https://github.com/emilyastranova/OpenOutpost/releases/download/v"

// getPrograms gets the programs for a Raspberry Pi from where OpenOutpost is
// published. They have the version that runs here.
func (s *Server) getPrograms(ctx context.Context, from string) error {
	sums, err := askSums(ctx, from+"SHA256SUMS")
	if err != nil {
		return err
	}
	for _, arch := range []string{piAll, pi64} {
		name := "openoutpost-" + s.opt.Version + "-linux-" + arch
		if err := s.getFile(ctx, from+name, filepath.Join(s.kitDir(), name), sums[name], 200<<20); err != nil {
			return err
		}
	}
	return nil
}
