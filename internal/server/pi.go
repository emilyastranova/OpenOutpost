package server

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/host"
	"openoutpost/internal/library"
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
	busy, fault := s.getting.state()
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, status, "pi", "Set up a Raspberry Pi", "resources", map[string]any{"C": c, "Key": key, "Error": problem, "Countries": host.Countries,
		"Ready": len(p) > 0, "All": p[piAll] != "", "Busy": busy, "Fault": fault, "CanGet": s.released() && s.opt.Demo == 0, "Secure": r.TLS != nil})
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
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="outpost-card.zip"`)
	h.Set("Cache-Control", "no-store")
	http.NewResponseController(w).SetWriteDeadline(time.Time{})
	if err := writeCard(w, c, key, programs); err != nil {
		panic(http.ErrAbortHandler) // so that the browser sees it is not whole
	}
}

func writeCard(w io.Writer, c host.Card, key string, programs map[string]string) error {
	z := zip.NewWriter(w)
	now := time.Now()
	add := func(name string) (io.Writer, error) {
		return z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
	}
	settings, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	for _, f := range [][2]string{
		{"user-data", cardUserData(key)},
		// A new number makes the system read its settings again, also on a card
		// that was used before.
		{"meta-data", "dsmode: local\ninstance_id: openoutpost-" + randomHex(6) + "\n"},
		{"openoutpost/start.sh", cardStart},
		{"openoutpost/settings.json", string(settings) + "\n"},
	} {
		o, err := add(f[0])
		if err != nil {
			return err
		}
		if _, err := io.WriteString(o, f[1]); err != nil {
			return err
		}
	}
	for arch, file := range programs {
		in, err := os.Open(file)
		if err != nil {
			return err
		}
		o, err := add("openoutpost/openoutpost-linux-" + arch)
		if err == nil {
			_, err = io.Copy(o, in)
		}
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

type getting struct {
	mu    sync.Mutex
	busy  bool
	fault string
}

func (g *getting) state() (bool, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.busy, g.fault
}

const releases = "https://github.com/emilyastranova/OpenOutpost/releases/download/v"

// piFetch gets the programs for a Raspberry Pi from where OpenOutpost is
// published. They have the version that runs here.
func (s *Server) piFetch(w http.ResponseWriter, r *http.Request) {
	if !s.released() {
		s.message(w, r, 400, "That did not work", "This is not a published version, so there is nothing to download. Make a kit, or copy the programs into the kit folder.")
		return
	}
	s.getting.mu.Lock()
	start := !s.getting.busy
	s.getting.busy, s.getting.fault = true, ""
	s.getting.mu.Unlock()
	if start {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
			defer cancel()
			go func() {
				select {
				case <-s.quit:
					cancel()
				case <-ctx.Done():
				}
			}()
			err := s.getPrograms(ctx, releases+s.opt.Version+"/")
			s.getting.mu.Lock()
			defer s.getting.mu.Unlock()
			s.getting.busy = false
			if err != nil {
				log.Print("programs for a Raspberry Pi: ", err)
				s.getting.fault = "The download did not work. Check that this computer is on the Internet, and try again."
			}
		}()
	}
	http.Redirect(w, r, "/pi", http.StatusSeeOther)
}

func (s *Server) getPrograms(ctx context.Context, from string) error {
	get := func(name string, limit int64) (io.ReadCloser, error) {
		q, err := http.NewRequestWithContext(ctx, "GET", from+name, nil)
		if err != nil {
			return nil, err
		}
		q.Header.Set("User-Agent", "OpenOutpost")
		a, err := http.DefaultClient.Do(q)
		if err != nil {
			return nil, err
		}
		if a.StatusCode != 200 {
			a.Body.Close()
			return nil, fmt.Errorf("%s: %s", name, a.Status)
		}
		return struct {
			io.Reader
			io.Closer
		}{io.LimitReader(a.Body, limit), a.Body}, nil
	}
	in, err := get("SHA256SUMS", 64<<10)
	if err != nil {
		return err
	}
	list, err := io.ReadAll(in)
	in.Close()
	if err != nil {
		return err
	}
	sums := map[string]string{}
	for l := range strings.Lines(string(list)) {
		if f := strings.Fields(l); len(f) == 2 {
			sums[strings.TrimPrefix(f[1], "*")] = f[0]
		}
	}
	if err := os.MkdirAll(s.kitDir(), 0o755); err != nil {
		return err
	}
	for _, arch := range []string{piAll, pi64} {
		name := "openoutpost-" + s.opt.Version + "-linux-" + arch
		if sums[name] == "" {
			return errors.New(name + " is not in SHA256SUMS")
		}
		to := filepath.Join(s.kitDir(), name)
		if sum, err := library.HashFile(to); err == nil && sum == sums[name] {
			continue
		}
		in, err := get(name, 200<<20)
		if err != nil {
			return err
		}
		part := filepath.Join(s.kitDir(), "."+name+".part")
		out, err := os.Create(part)
		if err == nil {
			_, err = io.Copy(out, in)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
		}
		in.Close()
		if err == nil {
			var sum string
			if sum, err = library.HashFile(part); err == nil && sum != sums[name] {
				err = errors.New(name + " was damaged on the way")
			}
		}
		if err == nil {
			err = os.Rename(part, to)
		}
		if err != nil {
			os.Remove(part)
			return err
		}
	}
	return nil
}
