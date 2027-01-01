package server

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"openoutpost/internal/backup"
)

// isLarge reports whether someone is sending a large file. Operators can send
// any size, and books from visitors have a limit of their own.
func isLarge(r *http.Request) bool {
	return r.Method == http.MethodPost && (r.URL.Path == "/operator/backup/upload" || r.URL.Path == "/operator/files/upload" || r.URL.Path == "/operator/apps/upload" || r.URL.Path == "/operator/pi/upload" || r.URL.Path == "/books/add")
}

func (s *Server) backupPage(w http.ResponseWriter, r *http.Request) { s.showBackup(w, r, 200, "") }

func (s *Server) showBackup(w http.ResponseWriter, r *http.Request, status int, problem string) {
	small, whole := backup.Size(s.opt.DataDir, s.opt.LibraryDir)
	d := map[string]any{"Error": problem, "Secure": r.TLS != nil, "Last": backup.Last(s.opt.DataDir), "Small": small, "Library": whole - small,
		"Earlier": backup.Earliers(s.opt.DataDir), "Code": s.ownCode(), "CanRestart": s.opt.Restart != nil}
	if a, ok := backup.Staged(s.opt.DataDir); ok {
		d["Staged"] = a
	}
	s.render(w, r, status, "backup", "Backup", "operator", d)
}

// needsBackup reports whether it is time for another one.
func (s *Server) needsBackup() (last int64, due bool) {
	last = backup.Last(s.opt.DataDir)
	return last, time.Since(time.Unix(last, 0)) > 30*24*time.Hour
}

func (s *Server) backupMake(w http.ResponseWriter, r *http.Request) {
	pass := r.FormValue("password")
	if pass != r.FormValue("again") {
		s.showBackup(w, r, 400, "The two passwords are not the same")
		return
	}
	if !s.saving.TryLock() {
		s.showBackup(w, r, 409, "A backup is being made already")
		return
	}
	defer s.saving.Unlock()
	name := fileName(s.config().Name) + time.Now().Format("-2006-01-02") + ".backup.zip"
	if pass != "" {
		name += ".gpg"
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	h.Set("Cache-Control", "no-store")
	a, err := backup.Write(w, backup.Options{Data: s.opt.DataDir, Library: s.opt.LibraryDir, WithLibrary: r.FormValue("library") != "", Password: pass, Version: s.opt.Version})
	if err != nil {
		log.Print("backup: ", err)
		panic(http.ErrAbortHandler) // so that the browser does not call it complete
	}
	warn("backup", backup.Note(s.opt.DataDir, a))
}

func (s *Server) backupUpload(w http.ResponseWriter, r *http.Request) {
	fail := func(t string) { s.showBackup(w, r, 400, t) }
	m, err := r.MultipartReader()
	if err != nil {
		fail("Choose a backup first")
		return
	}
	if !s.saving.TryLock() {
		fail("A backup is being made or read already")
		return
	}
	defer s.saving.Unlock()
	pass := ""
	for {
		p, err := m.NextPart()
		if err != nil {
			fail("Choose a backup first")
			return
		}
		if p.FormName() == "password" {
			b, _ := io.ReadAll(io.LimitReader(p, 2000))
			pass = string(b)
		}
		if p.FormName() != "file" || p.FileName() == "" {
			continue
		}
		if _, err := backup.Unpack(p, s.opt.DataDir, pass); errors.Is(err, backup.ErrLocked) {
			fail("This backup has a password. Type it and choose the file again")
			return
		} else if err != nil {
			fail("Nothing was changed: " + err.Error())
			return
		}
		http.Redirect(w, r, "/operator/backup#restore", http.StatusSeeOther)
		return
	}
}

func (s *Server) backupDo(w http.ResponseWriter, r *http.Request) {
	var err error
	switch r.FormValue("do") {
	case "cancel":
		err = backup.Cancel(s.opt.DataDir)
	case "forget":
		err = backup.Forget(s.opt.DataDir, r.FormValue("folder"))
	case "restore", "back":
		if s.opt.Restart == nil {
			err = errors.New("this outpost cannot restart itself")
			break
		}
		if r.FormValue("do") == "restore" {
			err = backup.Take(s.opt.DataDir)
		} else {
			err = backup.GoBack(s.opt.DataDir, r.FormValue("folder"))
		}
		if err == nil {
			s.message(w, r, 200, "Restoring", "This outpost is starting again with the other data. Open it again in a few seconds, and sign in with the password it had then.")
			time.AfterFunc(500*time.Millisecond, s.opt.Restart)
			return
		}
	}
	if err != nil {
		s.showBackup(w, r, 400, sentence(err))
		return
	}
	http.Redirect(w, r, "/operator/backup", http.StatusSeeOther)
}
