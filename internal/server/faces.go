package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"openoutpost/internal/accounts"
	"openoutpost/internal/picture"
	"openoutpost/internal/store"
)

func (s *Server) faceFile(id string) string {
	return filepath.Join(s.opt.DataDir, "faces", id+".jpg")
}

// faceURL is where an account's picture is, or "".
func faceURL(a *accounts.Account) string {
	if a == nil || a.Picture == "" {
		return ""
	}
	return "/people/" + url.PathEscape(a.Username) + "/picture?v=" + a.Picture
}

func (s *Server) face(w http.ResponseWriter, r *http.Request) {
	a := s.acc.ByName(r.PathValue("username"))
	if a == nil || a.Username != r.PathValue("username") || a.Picture == "" || a.Suspended && !s.duty(r).Sees() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-cache")
	if r.URL.Query().Get("v") == a.Picture {
		w.Header().Set("Cache-Control", "private, max-age=604800")
	}
	http.ServeFile(w, r, s.faceFile(a.ID))
}

func (s *Server) faceSave(w http.ResponseWriter, r *http.Request) {
	script := strings.Contains(r.Header.Get("Accept"), "application/json")
	u := s.user(r)
	fail := func(status int, err error) {
		if script {
			apiError(w, r, status, err.Error())
		} else {
			s.showAccount(w, r, status, accountPage{User: u, Error: full(err)})
		}
	}
	if u == nil {
		fail(http.StatusForbidden, errors.New("sign in first"))
		return
	}
	if !s.limit.allow("image "+visitor(clientIP(r)), 24, 12) {
		fail(http.StatusTooManyRequests, errors.New("too many pictures. Try again in a minute"))
		return
	}
	if !s.readForm(w, r) {
		return
	}
	if r.FormValue("do") == "remove" {
		s.dropFace(u.ID)
		http.Redirect(w, r, "/account?saved=1", http.StatusSeeOther)
		return
	}
	f, _, err := r.FormFile("picture")
	if err != nil {
		fail(400, errors.New("choose a picture first"))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err == nil {
		data, err = picture.Face(data)
	}
	if err != nil {
		fail(400, err)
		return
	}
	sum := sha256.Sum256(data)
	err = os.MkdirAll(filepath.Dir(s.faceFile(u.ID)), 0o755)
	if err == nil {
		err = store.WriteFile(s.faceFile(u.ID), data, 0o644)
	}
	if err == nil {
		err = s.acc.SetPicture(u.ID, hex.EncodeToString(sum[:6]))
	}
	if err != nil {
		fail(500, err)
		return
	}
	if script {
		reply(w, r, 200, map[string]bool{"ok": true})
		return
	}
	http.Redirect(w, r, "/account?saved=1", http.StatusSeeOther)
}

func (s *Server) dropFace(id string) {
	if err := s.acc.SetPicture(id, ""); err != nil && !errors.Is(err, accounts.ErrGone) {
		log.Print("profile picture: ", err)
	}
	if err := os.Remove(s.faceFile(filepath.Base(id))); err != nil && !os.IsNotExist(err) {
		log.Print("profile picture: ", err)
	}
}
