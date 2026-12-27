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

	"openoutpost/internal/accounts"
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

// Prepare gives a new outpost what someone chose before it started for the
// first time. Without a code it makes one up and returns it, unless there is a
// password already.
func Prepare(dir, name, code string, sheets Sheets) (string, error) {
	c, err := ReadConfig(dir)
	if err != nil {
		return "", err
	}
	made := ""
	if code == "" && c.Password == "" {
		made = randomPassword()
		code = made
	}
	if code != "" {
		c.Password, c.SessionKey, c.Fresh = hashPassword(code), randomHex(32), true
	}
	if name = strings.Join(strings.Fields(name), " "); name != "" {
		c.Name = clip(name, 80)
	}
	if sheets.WiFi != "" {
		c.Sheets.WiFi, c.Sheets.Password = sheets.WiFi, sheets.Password
	}
	return made, SaveConfig(dir, c)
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

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("login "+visitor(clientIP(r)), 5, 2) {
		s.message(w, r, http.StatusTooManyRequests, "Too many attempts", "Wait a minute, then try again.")
		return
	}
	hash, typed := s.config().Password, strings.TrimSpace(r.FormValue("password"))
	// Phones like to start with a capital letter, and the code has none.
	if !checkPassword(hash, typed) && !checkPassword(hash, strings.ToLower(typed)) {
		s.showOperator(w, r, http.StatusForbidden, "That password is not right.")
		return
	}
	if u := s.user(r); u != nil && r.FormValue("mine") != "" {
		err := s.acc.SetAllRoles(u.ID)
		if err == nil {
			s.note(entry{Time: time.Now().Unix(), Who: u.ID, Name: u.Username, What: "claimed"})
			err = s.acc.Operate(s.token(r), true)
		}
		if err != nil {
			s.showOperator(w, r, 400, sentence(err)+".")
			return
		}
		http.Redirect(w, r, "/operator", http.StatusSeeOther)
		return
	}
	e := entry{Time: time.Now().Unix(), What: "password"}
	if u := s.user(r); u != nil {
		e.Who, e.Name = u.ID, u.Username
	}
	s.note(e)
	exp := strconv.FormatInt(time.Now().Add(sessionLength).Unix(), 10)
	http.SetCookie(w, &http.Cookie{Name: s.cookie(sessionCookie), Value: exp + "." + s.sign(exp), Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLength.Seconds())})
	to := "/operator"
	if s.unnamed() || s.fresh() {
		to = "/operator/first"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// operatorView switches someone who has a role between the two views.
func (s *Server) operatorView(w http.ResponseWriter, r *http.Request) {
	on := r.FormValue("as") == "operator"
	if err := s.acc.Operate(s.token(r), on); err != nil {
		s.message(w, r, http.StatusForbidden, "You need a role for this", sentence(err)+".")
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
	if s.acc.OnDuty(s.token(r)) != 0 {
		s.acc.Operate(s.token(r), false)
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) operator(w http.ResponseWriter, r *http.Request) { s.showOperator(w, r, 200, "") }

func (s *Server) showOperator(w http.ResponseWriter, r *http.Request, status int, msg string) {
	d := map[string]any{"Error": msg, "Secure": r.TLS != nil}
	duty := s.duty(r)
	if duty.Librarian() {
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
		d["Problems"], d["Changed"] = s.lib.Problems(), changed
	}
	if duty.Moderator() {
		d["Reported"] = s.openReports(r)
	}
	if duty.Sees() {
		d["Looks"] = s.looks(r)
		d["Hidden"] = s.presentAll(s.db.List(func(i store.Item) bool { return i.Hidden }))
	}
	if duty.Steward() {
		d["Agree"] = s.pendingViews(r)
		d["Removed"], d["Accepted"] = s.db.Removed(), r.URL.Query().Get("accepted") != ""
		d["Few"] = len(s.acc.Holders(accounts.Steward)) < 2
	}
	if duty.Liaison() {
		d["Keys"] = s.allKeys()
	}
	if duty.Technician() {
		d["LastBackup"], d["NeedsBackup"] = s.needsBackup()
		d["TownAsks"], d["TownOffer"] = s.townNews()
	}
	if duty != 0 {
		// Machines without a clock battery start up in the past.
		d["BadClock"] = time.Now().Year() < 2026
		d["Now"] = time.Now().Unix()
		var mine []roleInfo
		for _, x := range Roles {
			if duty&x.Duty != 0 {
				mine = append(mine, x)
			}
		}
		d["Mine"] = mine
	}
	s.render(w, r, status, "operator", "Duties", "operator", d)
}

// keepers are the roles that may do something with a contribution.
func keepers(kind, action string) accounts.Duty {
	switch kind {
	case store.Bulletin:
		return accounts.Announcer
	case store.Key:
		return accounts.Liaison
	}
	switch action {
	case store.Pin, store.Unpin:
		return accounts.Announcer
	case store.Endorse, store.Unendorse:
		if kind == store.Page || kind == store.Place {
			return accounts.Librarian
		}
	case store.Remove, store.Allow:
		return accounts.Steward
	}
	return accounts.Moderator
}

func (s *Server) moderate(w http.ResponseWriter, r *http.Request) {
	id, action := r.FormValue("target"), r.FormValue("action")
	it, ok := s.db.Raw(id)
	s.need(keepers(it.Kind, action), func(w http.ResponseWriter, r *http.Request) {
		if action == store.Allow {
			if err := s.acceptAgain(id); err != nil {
				s.message(w, r, 400, "That did not work", err.Error())
				return
			}
			s.note(s.signed(r, accounts.Steward, "accept"))
			http.Redirect(w, r, "/operator?accepted=1#removed", http.StatusSeeOther)
			return
		}
		if !ok {
			s.notFound(w, r)
			return
		}
		s.decide(w, r, it, action)
	})(w, r)
}

// decide does what someone with the right role wants done with a contribution.
func (s *Server) decide(w http.ResponseWriter, r *http.Request, it store.Item, action string) {
	fail := func(err error) { s.message(w, r, 400, "That did not work", full(err)) }
	role := keepers(it.Kind, action)
	e := s.signed(r, role, action)
	e.Kind = it.Kind
	content := it.Kind != store.Bulletin && it.Kind != store.Key
	switch action {
	case store.Remove:
		if r.FormValue("sure") == "" {
			shown, _ := s.db.Get(it.ID)
			s.render(w, r, 200, "remove", "Remove for good?", "", map[string]any{"Item": s.present(shown), "Back": local(r.FormValue("back")), "Two": content && !s.alone(r)})
			return
		}
		if content && !s.alone(r) {
			if err := s.propose(r, "remove", it.ID, 0); err != nil {
				fail(err)
				return
			}
			s.message(w, r, 200, "Another steward has to agree", "Nothing was removed yet. The other stewards see what you asked for under Duties. It stays there for 30 days.")
			return
		}
		if err := s.carryOut(e, "remove", it.ID, 0); err != nil {
			fail(err)
			return
		}
	case store.Hide:
		e.Reason = r.FormValue("reason")
		note, problem := strings.TrimSpace(clip(r.FormValue("note"), 300)), ""
		switch {
		case reasonName(e.Reason) == "" && r.Form.Has("reason"):
			problem = "Choose why"
		case e.Reason == "other" && note == "":
			problem = "Say why"
		}
		if problem != "" || e.Reason == "" {
			shown, _ := s.db.Get(it.ID)
			status := 200
			if problem != "" {
				status = 400
			}
			p := s.present(shown)
			s.render(w, r, status, "hide", "Hide this?", "", map[string]any{"Item": p, "Text": shorten(p.Text(), 200), "Reasons": Reasons, "Reason": e.Reason, "Note": note, "Error": problem, "Back": local(r.FormValue("back"))})
			return
		}
		if err := s.moderateItem(it.ID, action); err != nil {
			fail(err)
			return
		}
		full := e
		full.Note = note
		warn("log of duties", s.book.change(func() {
			s.book.Log = append(s.book.Log, e)
			s.book.Hidden[it.ID] = &decision{entry: full}
		}))
	case store.Unhide:
		d, _ := s.book.decision(it.ID)
		if !s.fair(r, role, s.writers(it)...) {
			fail(errOwnCase)
			return
		}
		if err := s.moderateItem(it.ID, action); err != nil {
			fail(err)
			return
		}
		if d.Asked != 0 && d.Closed == 0 {
			e.What = "overturned"
		}
		warn("log of duties", s.book.change(func() {
			s.book.Log = append(s.book.Log, e)
			delete(s.book.Hidden, it.ID)
		}))
	default:
		if action == store.Endorse && content && !s.fair(r, role, s.writers(it)...) {
			fail(errOwnCase)
			return
		}
		if err := s.moderateItem(it.ID, action); err != nil {
			fail(err)
			return
		}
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
	if action == store.Remove || action == store.Hide {
		if err := s.reports.forget(rootOf(it.Record)); err != nil {
			return err
		}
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
	s.books.wake(s.lib)
	http.Redirect(w, r, "/operator/content#archives", http.StatusSeeOther)
}

var _ plugins.Host = (*Server)(nil)
