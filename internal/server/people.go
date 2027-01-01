package server

import (
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/plugins"
	"openoutpost/internal/store"
)

// actor is whoever is making a change.
type actor struct {
	user    *accounts.Account
	duty    accounts.Duty // the roles they act with
	system  bool          // the outpost itself or a plugin
	code    string        // a guest's code for something they added
	brought bool          // written by someone else, and brought here
}

// Browsers do not let a page without encryption replace a cookie set with it,
// so each kind of address has its own.
func (s *Server) accountCookie(r *http.Request) string { return s.cookie(oldAccountCookie(r)) }

// oldAccountCookie had the same name at every outpost.
func oldAccountCookie(r *http.Request) string {
	if r.TLS != nil {
		return "__Host-account"
	}
	return "account"
}

func (s *Server) user(r *http.Request) *accounts.Account {
	return s.acc.Session(s.token(r))
}

func (s *Server) actor(r *http.Request, code string) actor {
	if strings.TrimSpace(code) == "" {
		code = s.guestCode(r)
	}
	return actor{user: s.user(r), duty: s.duty(r), code: code}
}

func (s *Server) token(r *http.Request) string {
	if c, err := r.Cookie(s.accountCookie(r)); err == nil {
		return c.Value
	}
	// It may be another outpost's, so it only counts if it fits here.
	if c, err := r.Cookie(oldAccountCookie(r)); err == nil && s.acc.Session(c.Value) != nil {
		return c.Value
	}
	return ""
}

func setCookie(w http.ResponseWriter, r *http.Request, name, v string, age int, strict bool) {
	c := &http.Cookie{Name: name, Value: v, Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode, MaxAge: age}
	if strict {
		c.SameSite = http.SameSiteStrictMode
	}
	http.SetCookie(w, c)
}

func (s *Server) enter(w http.ResponseWriter, r *http.Request, a *accounts.Account, long bool) error {
	t, err := s.acc.Start(a.ID, long)
	if err != nil {
		return err
	}
	if old := s.token(r); old != "" {
		s.acc.End(old)
	}
	age := 0 // until the browser closes
	if long {
		age = int(accounts.Long.Seconds())
	}
	setCookie(w, r, s.accountCookie(r), t, age, false)
	return nil
}

// --- Who may change what --------------------------------------------------

var errSignIn = errors.New("this outpost only takes contributions from people with an account. Sign in first")

// nameFree stops guests from using a name that would mislead others.
func (s *Server) nameFree(name string, by actor) error {
	if by.system || by.user != nil || name == "" {
		return nil
	}
	k := accounts.Key(name)
	if a := s.acc.ByName(name); a != nil {
		return errors.New("that name belongs to someone with an account here. Sign in, or use a different name")
	}
	if by.duty == 0 && (k == accounts.Key(s.config().Name) || k == "operator" || accounts.Role(k) != 0 || strings.Contains(strings.ToLower(name), "(plugin)")) {
		return errors.New("that name is kept for the people who look after this outpost. Use a different name")
	}
	return nil
}

const right = "role" // on top of those in the accounts package

// lookAfter are the roles that may change what others added.
func (s *Server) lookAfter(thing string) accounts.Duty {
	if it, ok := s.db.Raw(thing); ok && (it.Kind == store.Page || it.Kind == store.Place) {
		return accounts.Librarian
	}
	return accounts.Moderator
}

func (s *Server) rightTo(thing string, by actor) string {
	r := s.acc.Right(thing, by.user, by.code)
	if by.system || by.duty&s.lookAfter(thing) != 0 {
		if r == accounts.Own {
			return r
		}
		return right
	}
	return r
}

func controls(r string) bool { return r == accounts.Own || r == accounts.ByCode || r == right }

func (s *Server) mayChange(thing string, by actor) error {
	if s.rightTo(thing, by) != accounts.None {
		return nil
	}
	if by.code != "" {
		return errors.New("that code does not belong to this")
	}
	if s.acc.Owner(thing).Code != "" {
		return errors.New("enter the code you got when you added this. If it is lost, ask someone who looks after this outpost")
	}
	return errors.New("only the person who added this, their helpers and those who look after it here can change it")
}

// access is what a page shows about changing the thing on it.
type access struct {
	Thing, Kind, Right string
	HasCode, Open      bool // it has a guest's code, whoever is reading; anyone may change it
	SignedIn           bool
	Collection         bool
	Owner, Helpers     string
}

func (a access) May() bool      { return a.Right != accounts.None }
func (a access) Controls() bool { return controls(a.Right) }
func (a access) ByRole() bool   { return a.Right == right }
func (a access) ByCode() bool   { return a.Right == accounts.ByCode }

// Mine reports whether the reader added it, rather than helps with it.
func (a access) Mine() bool   { return a.Right == accounts.Own || a.Right == accounts.ByCode }
func (a access) Shares() bool { return a.Kind == store.Page || a.Kind == store.Place }

func (s *Server) access(r *http.Request, i store.Item) access {
	thing, by := rootOf(i.Record), s.actor(r, "")
	o := s.acc.Owner(thing)
	x := access{Thing: thing, Kind: i.Kind, Right: s.rightTo(thing, by), HasCode: o.Code != "", Open: o.Open, SignedIn: by.user != nil, Collection: isCollection(i.Record)}
	if x.Controls() {
		x.Helpers = s.acc.Usernames(o.Helpers)
	}
	if x.ByRole() {
		x.Owner = s.acc.Usernames([]string{o.Account})
	}
	return x
}

// counts reports whether a new revision may stand in for the page or place it
// replaces. Everything written here was checked when it was saved. What
// another outpost says about a page it did not start is only a suggestion,
// until a librarian endorses it.
func (s *Server) counts(i store.Item) bool {
	if i.Replaces == "" || i.From == nil || i.Endorsed {
		return true
	}
	root, ok := s.db.Get(i.Replaces)
	return !ok || root.Origin() == i.Origin() || s.acc.Owner(i.Replaces).Open
}

// current picks the revision to show. The list has the newest first.
func (s *Server) current(revs []post) post {
	for _, p := range revs { // moderators see hidden revisions, but not first
		if !p.Hidden && s.counts(p.Item) {
			return p
		}
	}
	return revs[0]
}

// claim notes who added something, and gives a guest their code.
func (s *Server) claim(id string, by actor) string {
	if by.system || by.user == nil && by.duty != 0 {
		return ""
	}
	code, err := s.acc.Claim(id, by.user)
	if err != nil {
		log.Printf("could not record who added %s: %v", id, err)
		return ""
	}
	return code
}

// A guest enters their code once, on a page of its own. Until then nothing they
// added looks any different to them than to everyone else.
const guestCookie = "guest"

func (s *Server) guestCode(r *http.Request) string {
	if c, err := r.Cookie(s.cookie(guestCookie)); err == nil && len(c.Value) <= 40 {
		return c.Value
	}
	return ""
}

func (s *Server) useCode(w http.ResponseWriter, r *http.Request) {
	d := struct {
		Back, Error string
		Set         bool
	}{Back: local(r.FormValue("back"))}
	show := func(status int) { s.render(w, r, status, "code", "Use a guest code", "account", d) }
	if r.Method != http.MethodPost {
		show(http.StatusOK)
		return
	}
	if r.FormValue("do") == "forget" {
		setCookie(w, r, s.cookie(guestCookie), "", -1, true)
		http.Redirect(w, r, "/code", http.StatusSeeOther)
		return
	}
	if !s.limit.allow("own "+visitor(clientIP(r)), 20, 10) {
		s.message(w, r, http.StatusTooManyRequests, "Slow down a little", tooFast)
		return
	}
	code := strings.Map(func(c rune) rune {
		if c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			return c
		}
		return -1
	}, r.FormValue("code"))
	if code == "" || len(code) > 40 {
		d.Error = "Enter the code you got when you added it."
		show(http.StatusBadRequest)
		return
	}
	setCookie(w, r, s.cookie(guestCookie), code, 3600, true)
	if it, ok := s.db.Get(s.acc.ByCode(code)); ok {
		http.Redirect(w, r, s.present(it).URL, http.StatusSeeOther)
		return
	}
	d.Set = true // it may be for something in an app, which checks it itself
	show(http.StatusOK)
}

// The code reaches the visitor on the next page, and only once.
const freshCookie = "fresh"

func (s *Server) keepFresh(w http.ResponseWriter, r *http.Request, thing, code string) {
	if code != "" {
		setCookie(w, r, s.cookie(freshCookie), thing+"."+code, 600, true)
	}
}

func (s *Server) takeFresh(w http.ResponseWriter, r *http.Request) string {
	c, err := r.Cookie(s.cookie(freshCookie))
	if err != nil || r.Method != http.MethodGet || r.Header.Get(liveHeader) != "" { // a page has to show it
		return ""
	}
	thing, code, _ := strings.Cut(c.Value, ".")
	if !imageID.MatchString(thing) || !strings.HasSuffix(r.URL.Path, "/"+thing) || len(code) > 40 {
		return ""
	}
	setCookie(w, r, s.cookie(freshCookie), "", -1, true)
	return code
}

// own handles the forms for sharing, moving and taking down one's own things.
func (s *Server) own(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("own "+visitor(clientIP(r)), 20, 10) {
		s.message(w, r, http.StatusTooManyRequests, "Slow down a little", tooFast)
		return
	}
	thing := r.FormValue("thing")
	it, ok := s.db.Get(thing)
	if !ok || !slices.Contains([]string{store.Post, store.Reply, store.Page, store.Place}, it.Kind) || rootOf(it.Record) != thing {
		s.notFound(w, r)
		return
	}
	by := s.actor(r, r.FormValue("code"))
	fail := func(err error) { s.message(w, r, http.StatusForbidden, "Nothing was changed", sentence(err)+".") }
	if err := s.mayChange(thing, by); err != nil {
		fail(err)
		return
	}
	got := s.rightTo(thing, by)
	if !controls(got) {
		fail(errors.New("only the person who added this and those who look after it here can do that"))
		return
	}
	switch r.FormValue("do") {
	case "remove":
		if got == right {
			fail(errors.New("only the person who added this can delete it. A moderator can hide it"))
			return
		}
		if r.FormValue("sure") == "" {
			fail(errors.New("tick the box to confirm, because this cannot be undone"))
			return
		}
		for _, x := range s.db.List(func(i store.Item) bool { return i.Kind == it.Kind && rootOf(i.Record) == thing }) {
			if err := s.moderateItem(x.ID, store.Remove); err != nil {
				s.message(w, r, 500, "That did not work", err.Error())
				return
			}
		}
		if err := s.acc.SetOwner(thing, func(o *accounts.Owner) { *o = accounts.Owner{} }); err != nil {
			log.Print(err)
		}
		to := map[string]string{store.Post: "/board", store.Page: "/library", store.Place: "/maps", store.Reply: "/board/" + it.Parent}[it.Kind]
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	case "share":
		// Whoever owns a post can edit it, so nobody may hand out what others
		// wrote.
		if got == right && it.Kind != store.Page && it.Kind != store.Place {
			fail(errors.New("only the person who added this can do that"))
			return
		}
		ids, err := s.acc.Helpers(r.FormValue("helpers"))
		if err != nil {
			fail(err)
			return
		}
		var owner *accounts.Account
		name := strings.TrimSpace(r.FormValue("owner"))
		if got == right && name != "" {
			if owner = s.acc.ByName(name); owner == nil {
				fail(errors.New("nobody here has an account named “" + name + "”"))
				return
			}
		}
		err = s.acc.SetOwner(thing, func(o *accounts.Owner) {
			o.Helpers, o.Open = ids, r.FormValue("open") != ""
			if owner != nil && owner.ID != o.Account {
				o.Account, o.Code = owner.ID, ""
			}
		})
		if err != nil {
			s.message(w, r, 500, "That did not work", err.Error())
			return
		}
	case "adopt":
		if by.user == nil || s.acc.Right(thing, nil, by.code) != accounts.ByCode {
			fail(errors.New("sign in, and enter the code you got when you added this"))
			return
		}
		if err := s.acc.SetOwner(thing, func(o *accounts.Owner) { o.Account, o.Code = by.user.ID, "" }); err != nil {
			s.message(w, r, 500, "That did not work", err.Error())
			return
		}
	}
	http.Redirect(w, r, s.present(it).URL, http.StatusSeeOther)
}

func full(err error) string {
	t := sentence(err)
	if strings.HasSuffix(t, "?") {
		return t
	}
	return t + "."
}

// --- Account pages --------------------------------------------------------

type accountPage struct {
	Error, NewError, Name, Back string
	User                        *accounts.Account
	Code, CodeFor               string // a recovery code, shown once
	Recover, New                bool
	Secure, Keys                bool   // encrypted; passkeys work at this address
	KeyAddress                  string // where they do work
	NoSignUp                    bool
	Own                         string // an address only this outpost has, if this is not it
	Home                        string // the outpost as it appears after the @
	Devices                     int
	Proved, KeyHere             bool // confirmed a short while ago; has a passkey for this address
	Posts                       []post
	Listed                      []plugins.Result
	Books                       []library.Doc
	Profile                     accounts.Profile // as typed, with empty rows to fill in
}

func (s *Server) showAccount(w http.ResponseWriter, r *http.Request, status int, d accountPage) {
	if d.User == nil {
		d.User = s.user(r)
	}
	if d.Back == "" {
		d.Back = localPath(r.FormValue("back"))
	}
	site, _, keys := accounts.PasskeySite(r)
	d.Keys = keys
	d.Secure, d.NoSignUp = r.TLS != nil || strings.HasPrefix(r.Host, "localhost"), s.config().NoSignUp
	if s.opt.HTTPSPort != "" {
		if d.KeyAddress = s.ownURL(); d.KeyAddress == "" {
			d.KeyAddress = s.secureURL("outpost.local")
		}
	}
	if d.Home = s.config().handle(); s.sharedAddress(r) {
		d.Own = s.ownURL()
	}
	if d.User != nil && d.Code == "" {
		if d.Profile.Contacts == nil {
			d.Profile = d.User.Profile
		}
		// One row to start with, and another when they ask for it.
		if n := len(d.Profile.Contacts); n == 0 || r.FormValue("more") != "" && n < accounts.MaxContacts {
			d.Profile.Contacts = append(d.Profile.Contacts, accounts.Contact{})
		}
		d.Devices, d.Proved = s.acc.Devices(d.User.ID), s.acc.Proved(s.token(r))
		d.KeyHere = keys && slices.ContainsFunc(d.User.Passkeys, func(k accounts.Passkey) bool { return k.Site == site })
		mine := s.acc.Owned(d.User.ID)
		d.Posts = s.presentAll(s.db.List(func(i store.Item) bool { return i.Replaces == "" && !i.Hidden && slices.Contains(mine, i.ID) }))
		d.Books = s.booksOf(d.User.ID)
		d.Listed = s.plug.Mine(d.User.ID, tongueOf(r).language())
	}
	title := "Sign in"
	if d.User != nil {
		title = "My account"
	}
	s.render(w, r, status, "account", title, "account", d)
}

// localPath keeps an address only if it is on this site.
func localPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n\t") || strings.HasPrefix(p, "/account") {
		return ""
	}
	return p
}

func (s *Server) account(w http.ResponseWriter, r *http.Request) {
	s.showAccount(w, r, 200, accountPage{Recover: r.URL.Query().Get("recover") != "", New: r.URL.Query().Get("new") != ""})
}

func (s *Server) slow(w http.ResponseWriter, r *http.Request, name string) bool {
	// Guessing is limited per device, and per account across devices.
	if s.limit.allow("login "+visitor(clientIP(r)), 6, 3) && (name == "" || s.limit.allow("name "+accounts.Key(name), 30, 6)) {
		return false
	}
	s.message(w, r, http.StatusTooManyRequests, "Too many attempts", "Wait a minute, then try again.")
	return true
}

// reserved keeps people from using a name that would mislead others.
func (s *Server) reserved(name string) error {
	k := accounts.Key(name)
	if slices.Contains([]string{"operator", "admin", "administrator", "anonymous", "guest", "outpost", "steward", "moderator", "librarian", "announcer", "liaison", "technician", accounts.Key(s.config().Name)}, k) {
		return errors.New("that name is kept for the outpost. Choose another")
	}
	for _, x := range s.allKeys() {
		if x.Endorsed && accounts.Key(x.Author) == k {
			return errors.New("that name belongs to a verified signing key. Choose another, or ask a liaison")
		}
	}
	return nil
}

var errClosed = errors.New("new accounts are turned off here. Ask a steward for one")

func (s *Server) accountNew(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("username")
	fail := func(err error) {
		if n := accounts.Suggest(name); n != "" {
			name = n
		}
		s.showAccount(w, r, 400, accountPage{NewError: full(err), Name: name, New: true})
	}
	if s.config().NoSignUp && !s.duty(r).Steward() {
		fail(errClosed)
		return
	}
	if !s.limit.allow("signup "+visitor(clientIP(r)), 5, 1) {
		s.message(w, r, http.StatusTooManyRequests, "Slow down a little", "This device has made several accounts. Wait a few minutes, then try again.")
		return
	}
	if err := s.reserved(name); err != nil {
		fail(err)
		return
	}
	// A steward can make one for someone else, who then chooses how to
	// sign in with the recovery code.
	other := s.duty(r).Steward() && r.FormValue("for") != ""
	var a *accounts.Account
	var code string
	var err error
	if other && r.FormValue("password") == "" {
		a, code, err = s.acc.CreateFor(name)
	} else {
		a, code, err = s.acc.Create(name, r.FormValue("password"))
	}
	if err != nil {
		fail(err)
		return
	}
	if !other {
		if err := s.enter(w, r, a, r.FormValue("long") != ""); err != nil {
			fail(err)
			return
		}
	}
	s.showAccount(w, r, 200, accountPage{User: a, Code: code, CodeFor: a.Username})
}

func (s *Server) accountSignIn(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("username")
	if s.slow(w, r, name) {
		return
	}
	a, err := s.acc.SignIn(name, r.FormValue("password"))
	if err == nil {
		err = s.enter(w, r, a, r.FormValue("long") != "")
	}
	if err != nil {
		s.showAccount(w, r, http.StatusForbidden, accountPage{Error: full(err), Name: name})
		return
	}
	to := localPath(r.FormValue("back"))
	if to == "" {
		to = "/account"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Server) accountSignOut(w http.ResponseWriter, r *http.Request) {
	if t := s.token(r); t != "" {
		s.acc.End(t)
	}
	setCookie(w, r, s.accountCookie(r), "", -1, false)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) accountRecover(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("username")
	if s.slow(w, r, name) {
		return
	}
	var a *accounts.Account
	var code string
	var err error
	if _, _, keys := accounts.PasskeySite(r); !keys && r.FormValue("password") == "" {
		err = errors.New("choose a new password, because passkeys do not work at this address")
	} else {
		a, code, err = s.acc.Recover(name, r.FormValue("recovery"), r.FormValue("password"))
	}
	if err == nil {
		err = s.enter(w, r, a, false)
	}
	if err != nil {
		s.showAccount(w, r, http.StatusForbidden, accountPage{Error: full(err), Name: name, Recover: true})
		return
	}
	s.showAccount(w, r, 200, accountPage{User: a, Code: code, CodeFor: a.Username})
}

// accountChange handles the forms of someone who is signed in.
func (s *Server) accountChange(w http.ResponseWriter, r *http.Request) {
	u := s.user(r)
	if u == nil {
		s.showAccount(w, r, http.StatusForbidden, accountPage{Error: "Sign in first."})
		return
	}
	do := r.FormValue("do")
	if do == "profile" {
		s.saveProfile(w, r, u)
		return
	}
	if do != "devices" && s.slow(w, r, u.Username) {
		return
	}
	token, pass := s.token(r), r.FormValue("password")
	var err error
	to := "/account"
	switch {
	case pass != "" || do == "confirm":
		if !s.acc.Matches(u.ID, pass) {
			err = errors.New("the password is not right")
		} else {
			s.acc.Prove(token)
		}
	case do != "devices" && !s.acc.Proved(token):
		err = errors.New("confirm it is you first, under Passkeys and password")
	}
	if err == nil {
		switch do {
		case "confirm":
			to += "#security"
		case "password":
			err = s.acc.SetPassword(u.ID, r.FormValue("next"), token)
			to += "?saved=1"
		case "nopassword":
			err = s.acc.DropPassword(u.ID)
			to += "?saved=1"
		case "devices":
			err = s.acc.EndOthers(u.ID, token)
		case "passkey":
			err = s.acc.RemovePasskey(u.ID, r.FormValue("key"))
		case "recovery":
			var code string
			if code, err = s.acc.NewRecovery(u.ID); err == nil {
				s.showAccount(w, r, 200, accountPage{User: u, Code: code, CodeFor: u.Username})
				return
			}
		case "delete":
			if r.FormValue("sure") == "" {
				err = errors.New("tick the box to confirm")
			} else if s.lastSteward(u.ID) {
				err = errLastSteward
			} else if err = s.acc.Delete(u.ID); err == nil {
				s.dropFace(u.ID)
				s.accountSignOut(w, r)
				return
			}
		}
	}
	if err != nil {
		s.showAccount(w, r, 400, accountPage{User: u, Error: full(err)})
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Server) saveProfile(w http.ResponseWriter, r *http.Request, u *accounts.Account) {
	if !s.limit.allow("own "+visitor(clientIP(r)), 20, 10) {
		s.message(w, r, http.StatusTooManyRequests, "Slow down a little", tooFast)
		return
	}
	p := accounts.Profile{Name: r.FormValue("display"), Pronouns: r.FormValue("pronouns"), Bio: r.FormValue("bio"), Members: r.FormValue("seen") == "members", StayHome: r.FormValue("travel") == "" && r.Form.Has("travels")}
	how, detail := r.Form["how"], r.Form["detail"]
	for i := range min(len(how), len(detail), accounts.MaxContacts+2) {
		p.Contacts = append(p.Contacts, accounts.Contact{How: how[i], Detail: detail[i]})
	}
	err := s.reserved(p.Name)
	if err == nil {
		err = s.acc.SetProfile(u.ID, p)
	}
	if err != nil {
		s.showAccount(w, r, 400, accountPage{User: u, Error: full(err), Profile: p})
		return
	}
	to := "/account?saved=1"
	if r.FormValue("more") != "" { // the button for another row, without scripts
		to += "&more=1#reach"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func bio(s string, find library.Finder) template.HTML {
	return template.HTML(clean.HTML(library.PostedBy(s, find), nil).HTML)
}

// way is how to reach someone. A number is only a phone number if they say
// so, because it can also be a radio frequency.
type way struct{ Contact }

var phoneLike = regexp.MustCompile(`(?i)phone|call|text|sms|mobile|cell`)

func (w way) Link() template.URL {
	l := w.Contact.Link()
	if strings.HasPrefix(string(l), "tel:") && !phoneLike.MatchString(w.Name) {
		return ""
	}
	return l
}

// person is the page about someone who has an account.
func (s *Server) person(w http.ResponseWriter, r *http.Request) {
	if u, code, ok := strings.Cut(r.PathValue("username"), "@"); ok {
		s.awayPerson(w, r, u, code)
		return
	}
	a := s.acc.ByName(r.PathValue("username"))
	if a == nil || a.Username != r.PathValue("username") || a.Suspended && !s.duty(r).Sees() {
		s.notFound(w, r)
		return
	}
	u := s.user(r)
	d := map[string]any{"Name": a.Shown(), "Username": a.Username, "Pronouns": a.Pronouns, "Bio": bio(a.Bio, s.mentions("", 0)), "Face": faceURL(a), "Self": u != nil && u.ID == a.ID, "Has": len(a.Contacts) > 0, "Roles": roleNames(a.Duty())}
	if s.duty(r)&judges != 0 || u != nil && u.ID == a.ID {
		d["Paused"] = a.IsPaused()
		d["PausedUntil"] = a.Paused
	}
	d["Account"], d["Reasons"], d["Suspended"] = true, Reasons, a.Suspended
	d["Closed"] = a.Duty() != 0 && !s.duty(r).Steward()
	d["Full"] = a.Name != "" || a.Pronouns != "" || a.Bio != "" || a.Picture != "" || len(a.Contacts) > 0
	if !a.Members || u != nil || s.duty(r) != 0 {
		var l []way
		for _, c := range a.Contacts {
			l = append(l, way{Contact{Name: c.How, Detail: c.Detail}})
		}
		d["Contacts"] = l
	}
	mine := s.acc.Owned(a.ID)
	d["Posts"] = s.presentAll(s.db.List(func(i store.Item) bool {
		return i.Replaces == "" && i.Kind != store.Reply && !i.Hidden && !i.Expired() && slices.Contains(mine, i.ID)
	}))
	s.render(w, r, 200, "person", a.Shown(), "people", d)
}

// --- Passkeys -------------------------------------------------------------

func (s *Server) passkey(w http.ResponseWriter, r *http.Request) {
	site, origin, ok := accounts.PasskeySite(r)
	if !ok {
		apiError(w, r, 400, "passkeys need the outpost's secure address with a name")
		return
	}
	if !s.limit.allow("passkey "+visitor(clientIP(r)), 20, 10) {
		apiError(w, r, 429, "too many attempts. Wait a minute")
		return
	}
	u, step := s.user(r), r.PathValue("step")
	if u == nil && (step == "new" || step == "add" || step == "confirm") {
		apiError(w, r, 403, "sign in first")
		return
	}
	if (step == "new" || step == "add") && !s.acc.Proved(s.token(r)) {
		apiError(w, r, 403, "that took too long. Reload this page and confirm it is you")
		return
	}
	if (step == "join" || step == "create") && s.config().NoSignUp && !s.duty(r).Steward() {
		apiError(w, r, 403, errClosed.Error())
		return
	}
	var p struct {
		accounts.Proof
		User     string `json:"user"` // making an account
		Username string `json:"username"`
	}
	if step != "new" && step != "start" {
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			apiError(w, r, 400, "send a JSON object")
			return
		}
	}
	var err error
	switch step {
	case "new":
		var have []string
		for _, k := range u.Passkeys {
			if k.Site == site {
				have = append(have, k.ID)
			}
		}
		reply(w, r, 200, map[string]any{"challenge": s.acc.Challenge(u.ID), "site": site, "outpost": s.config().Name, "id": u.ID, "name": u.Shown(), "username": u.Username, "have": have})
		return
	case "join":
		var id, name, ch string
		if err = s.reserved(p.Username); err == nil {
			id, name, ch, err = s.acc.Join(p.Username)
		}
		if err == nil {
			reply(w, r, 200, map[string]any{"challenge": ch, "site": site, "outpost": s.config().Name, "id": id, "name": name, "username": name})
			return
		}
	case "create":
		if !s.limit.allow("signup "+visitor(clientIP(r)), 5, 1) {
			apiError(w, r, 429, "this device has made several accounts. Wait a few minutes, then try again")
			return
		}
		var a *accounts.Account
		var code string
		if err = s.reserved(p.Username); err == nil {
			a, code, err = s.acc.CreateWithPasskey(p.User, p.Username, p.Proof, site, origin)
		}
		if err == nil {
			if err = s.enter(w, r, a, p.Long); err == nil {
				reply(w, r, 200, map[string]any{"username": a.Username, "code": code})
				return
			}
		}
	case "confirm":
		var a *accounts.Account
		if a, err = s.acc.PasskeySignIn(p.Proof, site, origin); err == nil {
			if a.ID != u.ID {
				err = errors.New("that passkey belongs to another account")
			} else {
				s.acc.Prove(s.token(r))
			}
		}
	case "start":
		reply(w, r, 200, map[string]any{"challenge": s.acc.Challenge(""), "site": site})
		return
	case "add":
		err = s.acc.AddPasskey(u.ID, p.Proof, site, origin)
	case "sign-in":
		var a *accounts.Account
		if a, err = s.acc.PasskeySignIn(p.Proof, site, origin); err == nil {
			err = s.enter(w, r, a, p.Long)
		}
	default:
		apiError(w, r, 404, "no such address")
		return
	}
	if err != nil {
		apiError(w, r, 403, err.Error())
		return
	}
	reply(w, r, 200, map[string]bool{"ok": true})
}

// --- For stewards ---------------------------------------------------------

func (s *Server) accountsPage(w http.ResponseWriter, r *http.Request) {
	s.showAccounts(w, r, 200, map[string]any{})
}

func (s *Server) showAccounts(w http.ResponseWriter, r *http.Request, status int, d map[string]any) {
	c := s.config()
	d["List"], d["AccountsOnly"], d["NoSignUp"], d["Today"] = s.acc.List(), c.AccountsOnly, c.NoSignUp, time.Now().Unix()/86400*86400
	s.render(w, r, status, "accounts", "Accounts and roles", "operator", d)
}

func (s *Server) accountsSave(w http.ResponseWriter, r *http.Request) {
	id, do := r.FormValue("id"), r.FormValue("do")
	fail := func(err error) { s.showAccounts(w, r, 400, map[string]any{"Error": full(err)}) }
	u, a := s.user(r), s.acc.Get(id)
	if a == nil && do != "settings" {
		fail(accounts.ErrGone)
		return
	}
	self := u != nil && u.ID == id
	switch do {
	case "suspend", "delete":
		if self {
			fail(errors.New("that is your own account. Delete it under My account, or ask another steward"))
			return
		}
		if a.Duty().Steward() {
			fail(errors.New("they are a steward. Take that role away first"))
			return
		}
	case "recovery":
		// Or one steward could get into the account of another.
		if a.Duty().Steward() && !self && !s.hasPassword(r) {
			fail(errors.New("a new code for a steward takes the operator password"))
			return
		}
	}
	e := s.signed(r, accounts.Steward, do)
	var err error
	switch do {
	case "roles", "operator", "none":
		waits, err := s.rolesSave(r, a)
		if err != nil {
			s.showRoles(w, r, 400, s.acc.Get(id), err)
			return
		}
		to := "/operator/accounts/" + a.Username + "?saved=1"
		if waits {
			to = "/operator/accounts/" + a.Username + "?saved=asked"
		} else if self && !s.duty(r).Steward() {
			to = "/operator" // they gave up the role that opens the page
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	case "settings":
		err = s.update(func(c *Config) error {
			c.AccountsOnly, c.NoSignUp = r.FormValue("posting") == "accounts", r.FormValue("signup") == "closed"
			return nil
		})
	case "recovery":
		var code string
		if code, err = s.acc.NewRecovery(id); err == nil {
			s.note(e)
			s.showAccounts(w, r, 200, map[string]any{"Code": code, "CodeFor": a.Username})
			return
		}
	case "clear":
		if err = s.acc.SetProfile(id, accounts.Profile{}); err == nil {
			s.dropFace(id)
		}
	case "suspend", "allow":
		err = s.acc.Suspend(id, do == "suspend")
	case "delete":
		if r.FormValue("sure") == "" {
			err = errors.New("tick the box to confirm")
		} else if err = s.acc.Delete(id); err == nil {
			s.dropFace(id)
		}
	default:
		s.notFound(w, r)
		return
	}
	if err != nil {
		fail(err)
		return
	}
	s.note(e)
	http.Redirect(w, r, "/operator/accounts", http.StatusSeeOther)
}

// --- For plugins ----------------------------------------------------------

func (s *Server) PluginAccounts(names string) ([]string, error) { return s.acc.Helpers(names) }
func (s *Server) PluginUsernames(ids []string) string           { return s.acc.Usernames(ids) }

// PluginMentions finds people as an entry from an outpost means them. Its code
// is empty for entries from here.
func (s *Server) PluginMentions(code string) library.Finder {
	if code == "" || code == s.ownCode() {
		return s.mentions("", 0)
	}
	if n := s.net.byCode(code); n != nil && n.Key != "" {
		return s.mentions(n.Key, 0)
	}
	return nil
}

func (s *Server) PluginPerson(id string) *plugins.User {
	if a := s.acc.Get(id); a != nil {
		u := pluginUser(a)
		u.Contact = "" // theirs to share
		return u
	}
	return nil
}

func pluginUser(a *accounts.Account) *plugins.User {
	u := &plugins.User{ID: a.ID, Name: a.Shown(), Username: a.Username, Pronouns: a.Pronouns, Picture: faceURL(a)}
	if len(a.Contacts) > 0 {
		u.Contact = a.Contacts[0].How + ": " + strings.ReplaceAll(a.Contacts[0].Detail, "\n", ", ")
		if c := []rune(u.Contact); len(c) > 300 {
			u.Contact = string(c[:300])
		}
	}
	return u
}

func (s *Server) PluginNameFree(name string, user, operator bool) error {
	by := actor{}
	if operator {
		by.duty = accounts.Moderator
	}
	if user {
		return nil
	}
	return s.nameFree(name, by)
}
