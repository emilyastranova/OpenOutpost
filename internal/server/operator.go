package server

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"openoutpost/internal/library"
	"openoutpost/internal/plugins"
	"openoutpost/internal/store"
)

const (
	sessionCookie = "operator"
	sessionLength = 12 * time.Hour
	hashRounds    = 150000
)

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func randomPassword() string {
	b := make([]byte, 10)
	rand.Read(b)
	s := strings.ToLower(base32.StdEncoding.EncodeToString(b))
	return s[:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:16]
}

func hashPassword(p string) string {
	salt := randomHex(16)
	k, err := pbkdf2.Key(sha256.New, p, []byte(salt), hashRounds, 32)
	if err != nil {
		panic(err) // only possible with invalid constants
	}
	return fmt.Sprintf("pbkdf2$%d$%s$%x", hashRounds, salt, k)
}

// SetPassword changes the operator password saved in dir and signs everyone out.
func SetPassword(dir, p string) error {
	if len(p) < 8 {
		return fmt.Errorf("use at least 8 characters")
	}
	c, err := ReadConfig(dir)
	if err != nil {
		return err
	}
	c.Password, c.SessionKey = hashPassword(p), randomHex(32)
	return SaveConfig(dir, c)
}

func checkPassword(hash, p string) bool {
	f := strings.Split(hash, "$")
	if len(f) != 4 || f[0] != "pbkdf2" {
		return false
	}
	n, err := strconv.Atoi(f[1])
	if err != nil {
		return false
	}
	k, err := pbkdf2.Key(sha256.New, p, []byte(f[2]), n, 32)
	return err == nil && hmac.Equal([]byte(hex.EncodeToString(k)), []byte(f[3]))
}

func (s *Server) sign(expiry string) string {
	h := hmac.New(sha256.New, []byte(s.config().SessionKey))
	h.Write([]byte(expiry))
	return hex.EncodeToString(h.Sum(nil))
}

// isOperator reports whether a visitor acts as the operator right now: with
// the operator password, or an account that has the role and is switched to it.
func (s *Server) isOperator(r *http.Request) bool {
	return s.hasPassword(r) || s.acc.Operating(s.token(r))
}

// mayOperate also counts operators who are in their normal view.
func (s *Server) mayOperate(r *http.Request) bool {
	u := s.user(r)
	return u != nil && u.Operator || s.isOperator(r)
}

func (s *Server) hasPassword(r *http.Request) bool {
	c, err := r.Cookie(s.cookie(sessionCookie))
	if err != nil {
		if c, err = r.Cookie(sessionCookie); err != nil { // from before outposts had their own
			return false
		}
	}
	expiry, mac, ok := strings.Cut(c.Value, ".")
	if !ok || !hmac.Equal([]byte(mac), []byte(s.sign(expiry))) {
		return false
	}
	t, err := strconv.ParseInt(expiry, 10, 64)
	return err == nil && time.Now().Unix() < t
}

func (s *Server) requireOperator(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isOperator(r) {
			if s.mayOperate(r) {
				s.message(w, r, http.StatusForbidden, "Switch to the operator view", "You are in your normal view. Switch to Operator at the top of the page to open this.")
				return
			}
			s.message(w, r, http.StatusForbidden, "Operators only", "Sign in as an operator to do that.")
			return
		}
		next(w, r)
	}
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("login "+clientIP(r), 5, 2) {
		s.message(w, r, http.StatusTooManyRequests, "Too many attempts", "Wait a minute, then try again.")
		return
	}
	if !checkPassword(s.config().Password, strings.TrimSpace(r.FormValue("password"))) {
		s.showOperator(w, r, http.StatusForbidden, "That password is not right.")
		return
	}
	if u := s.user(r); u != nil && r.FormValue("mine") != "" {
		err := s.acc.SetOperator(u.ID, true)
		if err == nil {
			err = s.acc.Operate(s.token(r), true)
		}
		if err != nil {
			s.showOperator(w, r, 400, sentence(err)+".")
			return
		}
		http.Redirect(w, r, "/operator", http.StatusSeeOther)
		return
	}
	exp := strconv.FormatInt(time.Now().Add(sessionLength).Unix(), 10)
	http.SetCookie(w, &http.Cookie{Name: s.cookie(sessionCookie), Value: exp + "." + s.sign(exp), Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLength.Seconds())})
	http.Redirect(w, r, "/operator", http.StatusSeeOther)
}

// operatorView switches someone who has the role between the two views.
func (s *Server) operatorView(w http.ResponseWriter, r *http.Request) {
	on := r.FormValue("as") == "operator"
	if err := s.acc.Operate(s.token(r), on); err != nil {
		s.message(w, r, http.StatusForbidden, "Operators only", sentence(err)+".")
		return
	}
	if !on { // or a password typed earlier would keep it going
		s.dropPassword(w, r)
	}
	if !on && strings.HasPrefix(r.FormValue("back"), "/operator") {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	back(w, r)
}

func (s *Server) dropPassword(w http.ResponseWriter, r *http.Request) {
	setCookie(w, r, s.cookie(sessionCookie), "", -1, true)
	if _, err := r.Cookie(sessionCookie); err == nil {
		setCookie(w, r, sessionCookie, "", -1, true)
	}
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.dropPassword(w, r)
	if s.acc.Operating(s.token(r)) {
		s.acc.Operate(s.token(r), false)
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) operator(w http.ResponseWriter, r *http.Request) { s.showOperator(w, r, 200, "") }

func (s *Server) showOperator(w http.ResponseWriter, r *http.Request, status int, msg string) {
	d := map[string]any{"Error": msg, "Secure": r.TLS != nil}
	if s.isOperator(r) {
		var changed []string
		for _, x := range s.lib.Docs() {
			if x.Prov.Integrity == library.Changed {
				changed = append(changed, x.Path)
			}
		}
		for _, z := range s.lib.Archives() {
			if z.Prov.Integrity == library.Changed {
				changed = append(changed, z.Title)
			}
		}
		d["Plugins"], d["Problems"], d["Changed"] = s.plug.List(), s.lib.Problems(), changed
		d["Removed"], d["Accepted"] = s.db.Removed(), r.URL.Query().Get("accepted") != ""
		d["Hidden"] = s.presentAll(s.db.List(func(i store.Item) bool { return i.Hidden }))
		d["Keys"] = s.allKeys()
		// Machines without a clock battery start up in the past.
		d["BadClock"] = time.Now().Year() < 2026
		d["Now"] = time.Now().Unix()
	}
	s.render(w, r, status, "operator", "Operator", "operator", d)
}

func (s *Server) moderate(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("action") == store.Remove && r.FormValue("sure") == "" {
		it, ok := s.db.Get(r.FormValue("target"))
		if !ok {
			s.notFound(w, r)
			return
		}
		s.render(w, r, 200, "remove", "Remove for good?", "", map[string]any{"Item": s.present(it), "Back": r.FormValue("back")})
		return
	}
	if r.FormValue("action") == store.Allow {
		if err := s.acceptAgain(r.FormValue("target")); err != nil {
			s.message(w, r, 400, "That did not work", err.Error())
			return
		}
		http.Redirect(w, r, "/operator?accepted=1#removed", http.StatusSeeOther)
		return
	}
	if err := s.moderateItem(r.FormValue("target"), r.FormValue("action")); err != nil {
		s.message(w, r, 400, "That did not work", err.Error())
		return
	}
	back(w, r)
}

func (s *Server) moderateItem(id, action string) error {
	it, _ := s.db.Raw(id)
	if (action == store.Endorse || action == store.Unendorse) && !it.IsEdit() { // only the version that is shown
		if x, _ := s.db.Get(id); x.Edit != "" {
			id = x.Edit
		}
	}
	var versions []store.Item
	if action == store.Remove && !it.IsEdit() {
		versions = s.db.All(func(i store.Item) bool { return i.IsEdit() && i.Replaces == id })
	}
	if err := s.db.Moderate(id, action); err != nil {
		return err
	}
	if action == store.Remove {
		s.react.forget(id)
	}
	for _, v := range versions {
		if err := s.moderateItem(v.ID, action); err != nil {
			return err
		}
	}
	if action == store.Remove { // erase its pictures too, unless something else shows them
		for _, im := range it.Images {
			if !s.imageVisible(im.ID, true) {
				for _, x := range []string{".jpg", ".json", "-full.jpg", "-full.png"} {
					if err := os.Remove(s.imageFile(im.ID, x)); err != nil && !os.IsNotExist(err) {
						return err
					}
				}
			}
		}
	}
	return nil
}

// acceptAgain lets a post from elsewhere come back after it was removed. The
// other outposts think it arrived, so this one also stops telling them so. The
// next parcel made for it then has everything in it.
func (s *Server) acceptAgain(id string) error {
	if err := s.db.Accept(id); err != nil {
		return err
	}
	s.net.change(func() {
		for _, n := range s.net.Outposts {
			n.Got = 0
		}
	})
	return nil
}

func (s *Server) rescan(w http.ResponseWriter, r *http.Request) {
	if err := s.lib.Rescan(); err != nil {
		s.message(w, r, 500, "The library could not be scanned", err.Error())
		return
	}
	s.idx.refresh()
	http.Redirect(w, r, "/operator/content#archives", http.StatusSeeOther)
}

func (s *Server) pluginToggle(w http.ResponseWriter, r *http.Request) {
	id := r.FormValue("id")
	s.mu.Lock()
	next := map[string]bool{}
	for k, v := range s.cfg.Plugins {
		next[k] = v
	}
	if r.FormValue("enable") == "1" {
		next[id] = true
	} else {
		delete(next, id)
	}
	c := s.cfg
	c.Plugins = next
	err := SaveConfig(s.opt.DataDir, c)
	if err == nil {
		s.cfg = c
	}
	s.mu.Unlock()
	if err != nil {
		s.message(w, r, 500, "The change was not saved", err.Error())
		return
	}
	s.plug.Load(next)
	http.Redirect(w, r, "/operator", http.StatusSeeOther)
}

var _ plugins.Host = (*Server)(nil)
