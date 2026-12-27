package server

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/backup"
)

// A public demo is an outpost for strangers on the Internet to try. It runs on
// a copy of the data that is thrown away at every reset. Nobody is an operator
// there, and nothing is taken in that could be large.

const (
	demoCopy   = "demo-copy" // inside the data folder
	demoGrowth = 100 << 20   // how much visitors may add between resets
)

// CopyForDemo makes a fresh copy of the data folder and returns where it is.
// The original is not changed.
func CopyForDemo(data string) (string, error) {
	to := filepath.Join(data, demoCopy)
	if i, err := os.Lstat(to); err == nil {
		if _, err := os.Stat(filepath.Join(to, demoCopy)); !i.IsDir() || err != nil {
			return "", errors.New(to + " is in the way. It was not made by a demo, so move it elsewhere first")
		}
		if err := os.RemoveAll(to); err != nil {
			return "", err
		}
	}
	if err := os.Mkdir(to, 0o700); err != nil {
		return "", err
	}
	// Says that this folder may be deleted.
	if err := os.WriteFile(filepath.Join(to, demoCopy), []byte("This copy is deleted at every reset.\n"), 0o600); err != nil {
		return "", err
	}
	// The library is only read, and the rest is of no use without an operator.
	skip := map[string]bool{demoCopy: true, "library": true, "incoming": true, "links.json": true, "downloads.json": true, "updates": true, "restore": true}
	list, err := os.ReadDir(data)
	if err != nil {
		return "", err
	}
	for _, e := range list {
		from, at := filepath.Join(data, e.Name()), filepath.Join(to, e.Name())
		if skip[e.Name()] || strings.HasPrefix(e.Name(), backup.Before) {
			continue
		}
		if e.Name() == "kit" || e.Name() == "cards" || e.Name() == "index" { // large, and only read
			if abs, err := filepath.Abs(from); err == nil && os.Symlink(abs, at) == nil {
				continue
			}
		}
		if err := copyAll(from, at); err != nil {
			return "", err
		}
	}
	return to, nil
}

func copyAll(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		at := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(at, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(at, b, 0o600)
	})
}

// RenewDemo makes the sample content again, so that its dates are not in the
// past. It does nothing without sample content.
func (s *Server) RenewDemo() error {
	if _, err := os.Stat(s.demoFile()); err != nil {
		return nil
	}
	if err := s.RemoveDemo(); err != nil {
		return err
	}
	return s.AddDemo()
}

// growth watches how much visitors of a demo have added.
type growth struct {
	mu    sync.Mutex
	at    time.Time
	first int64
	full  bool
}

func (s *Server) demoFull() bool {
	g := &s.grown
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Since(g.at) < 5*time.Second {
		return g.full
	}
	var n int64
	filepath.WalkDir(s.opt.DataDir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	if g.at.IsZero() {
		g.first = n
	}
	g.at, g.full = time.Now(), n-g.first > s.demoRoom
	return g.full
}

// demoRefuses answers what a public demo does not do.
func (s *Server) demoRefuses(w http.ResponseWriter, r *http.Request) bool {
	if s.opt.Demo == 0 {
		return false
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow") // strangers write here
	no := func(status int, title, text string) bool {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			apiError(w, r, status, strings.ToLower(title[:1])+title[1:])
		} else {
			s.message(w, r, status, title, text)
		}
		return true
	}
	switch p := r.URL.Path; {
	case p == "/operator" || strings.HasPrefix(p, "/operator/"):
		return no(http.StatusForbidden, "Nobody has a role in this demo", "People with a role look after an outpost: they moderate, add library files and maps, and choose plugins. To see that side, run OpenOutpost yourself.")
	case isParcel(r):
		return no(http.StatusForbidden, "This demo does not take parcels", "You can pick up a parcel here and read it in the app. To hand one over, run OpenOutpost yourself.")
	case r.Method != http.MethodGet && r.Method != http.MethodHead && p != "/view" && p != "/account/sign-out" && s.demoFull():
		return no(http.StatusInsufficientStorage, "This demo is full", "Visitors have added as much as fits. It starts over every "+s.DemoEvery()+", and then there is room again.")
	}
	return false
}

// DemoEvery says how often it starts over, such as "6 hours".
func (s *Server) DemoEvery() string {
	d := s.opt.Demo
	switch {
	case d == 0:
		return ""
	case d == time.Hour:
		return "hour"
	case d%time.Hour == 0:
		return fmt.Sprintf("%d hours", d/time.Hour)
	}
	return fmt.Sprintf("%d minutes", int(d/time.Minute))
}
