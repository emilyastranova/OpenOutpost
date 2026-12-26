package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"openoutpost/internal/carry"
	"openoutpost/internal/library"
	"openoutpost/internal/self"
)

func sumOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (s *Server) updateDir() string { return filepath.Join(s.opt.DataDir, "updates") }

var versionName = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.-]{0,30}$`)

// takeProgram keeps a copy of OpenOutpost until the operator installs it. The
// caller has checked that its signer may offer updates.
func (s *Server) takeProgram(f carry.File, r io.Reader, c carry.Claim) error {
	name := path.Base(f.Path)
	if f.Path != "program/"+name || !versionName.MatchString(c.Info.Version) {
		return carry.ErrFormat
	}
	dir := filepath.Join(s.updateDir(), c.Info.Version)
	if err := s.place(r, dir, filepath.Join(dir, name), 0o644); err != nil {
		return err
	}
	b, _ := json.Marshal(f.Proof)
	return os.WriteFile(filepath.Join(dir, ".proof-"+name), b, 0o644)
}

type update struct {
	Version string
	Files   int
	Size    int64
	From    string // who signed it
	Fits    bool   // there is a program for this kind of machine
	Current bool
}

var programName = regexp.MustCompile(`^openoutpost-(.+?)-(?:linux|windows|darwin|android|freebsd|openbsd|netbsd|source|src)\b`)

// versionIn reads the version from a program's file name. An outpost may hand
// on a newer version than the one it runs.
func versionIn(name, otherwise string) string {
	if m := programName.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return otherwise
}

func programFor(version string) string {
	n := "openoutpost-" + version + "-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		n += ".exe"
	}
	return n
}

func (s *Server) updates() []update {
	var out []update
	dirs, _ := os.ReadDir(s.updateDir())
	for _, d := range dirs {
		if !d.IsDir() || !versionName.MatchString(d.Name()) {
			continue
		}
		u := update{Version: d.Name(), Current: d.Name() == s.opt.Version}
		files, _ := os.ReadDir(filepath.Join(s.updateDir(), d.Name()))
		for _, f := range files {
			if i, err := f.Info(); err == nil && f.Name()[0] != '.' {
				u.Files, u.Size = u.Files+1, u.Size+i.Size()
			}
		}
		if _, c, err := s.checkedProgram(d.Name(), false); err == nil {
			u.Fits, u.From = true, c.Outpost
		}
		out = append(out, u)
	}
	return out
}

// checkedProgram finds the program for this machine and checks who signed it.
// With full set it also reads the file and compares its checksum.
func (s *Server) checkedProgram(version string, full bool) (string, carry.Claim, error) {
	var c carry.Claim
	if !versionName.MatchString(version) {
		return "", c, os.ErrNotExist
	}
	dir, name := filepath.Join(s.updateDir(), version), programFor(version)
	b, err := os.ReadFile(filepath.Join(dir, ".proof-"+name))
	if err != nil {
		return "", c, err
	}
	var p carry.Signed
	if err := json.Unmarshal(b, &p); err != nil {
		return "", c, err
	}
	if err := p.Open("file", &c); err != nil {
		return "", c, err
	}
	if n := s.net.get(p.Key); !n.Software || n.Trust != trusted {
		return "", c, errors.New("the operator has not agreed to updates from " + c.Outpost)
	}
	if c.Path != name || c.Info.Version != version {
		return "", c, errors.New("this file was signed under a different name or version")
	}
	file := filepath.Join(dir, name)
	if full {
		if sum, err := library.HashFile(file); err != nil {
			return "", c, err
		} else if sum != c.SHA256 {
			return "", c, carry.ErrSignature
		}
	}
	return file, c, nil
}

// install swaps in a new version. The old program stays next to it, with .old
// added to its name.
func (s *Server) install(version string) error {
	file, _, err := s.checkedProgram(version, true)
	if err != nil {
		return err
	}
	exe, err := self.Path()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return err
	}
	next := exe + ".new"
	if runtime.GOOS == "windows" {
		next = strings.TrimSuffix(exe, ".exe") + ".new.exe"
	}
	if err := copyFile(file, next, 0o755); err != nil {
		return err
	}
	defer os.Remove(next)
	// Make sure it starts on this machine before relying on it.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := self.Command(ctx, next, "version").Output()
	if err != nil || strings.TrimSpace(string(out)) != version {
		return fmt.Errorf("the new version does not start on this machine, so nothing was changed (%v)", err)
	}
	os.Remove(exe + ".old")
	if err := os.Rename(exe, exe+".old"); err != nil {
		return err
	}
	if err := os.Rename(next, exe); err != nil {
		os.Rename(exe+".old", exe)
		return err
	}
	return s.shelve(version)
}

// shelve makes a version that arrived the one to hand on. Tools stay, unless
// newer ones came along.
func (s *Server) shelve(version string) error {
	if !versionName.MatchString(version) {
		return os.ErrNotExist
	}
	dir := filepath.Join(s.updateDir(), version)
	if err := os.MkdirAll(s.kitDir(), 0o755); err != nil {
		return err
	}
	old, _ := os.ReadDir(s.kitDir())
	for _, e := range old {
		if n := strings.TrimPrefix(e.Name(), ".proof-"); strings.HasPrefix(n, "openoutpost-") {
			os.Remove(filepath.Join(s.kitDir(), e.Name()))
		}
	}
	files, _ := os.ReadDir(dir)
	if slices.ContainsFunc(files, func(e os.DirEntry) bool { return kitGo.MatchString(e.Name()) }) {
		for _, e := range old {
			if kitGo.MatchString(strings.TrimPrefix(e.Name(), ".proof-")) {
				os.Remove(filepath.Join(s.kitDir(), e.Name()))
			}
		}
	}
	for _, e := range files {
		if err := os.Rename(filepath.Join(dir, e.Name()), filepath.Join(s.kitDir(), e.Name())); err != nil {
			return err
		}
	}
	return os.Remove(dir)
}

func copyFile(from, to string, mode os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
