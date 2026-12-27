package server

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"openoutpost/internal/accounts"
	"openoutpost/internal/carry"
	"openoutpost/internal/library"
	"openoutpost/internal/store"
)

// Two outposts can have the same address: every one answers to outpost.local,
// and many Wi-Fi boxes hand out the same numbers. A browser takes them for one
// site. So everything it keeps is labelled with the outpost it belongs to,
// and each outpost also has an address that no other one has.

// sid is a short label for this outpost, made from its key.
func (s *Server) sid() string {
	return strings.ToLower(strings.ReplaceAll(s.ownCode(), "-", ""))[:10]
}

// cookie names a cookie of this outpost.
func (s *Server) cookie(name string) string { return name + "-" + s.sid() }

// slug is an outpost's name as part of an address, as in ana@cedar-hollow.
func slug(name string) string {
	if n := strings.Trim(strings.NewReplacer(".", "-", "_", "-").Replace(accounts.Suggest(name)), "-"); n != "" {
		return n
	}
	return "outpost"
}

var isShort = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,28}[a-z0-9]$`).MatchString

// handleOf is what follows the @ in the usernames of an outpost's people. It
// is the short name, or made from the whole one.
func handleOf(name, short string) string {
	if isShort(short) {
		return short
	}
	return slug(name)
}

func (c Config) handle() string { return handleOf(c.Name, c.Short) }

func (n *neighbour) handle() string { return handleOf(n.Name, n.Short) }

// call notes the short name that an outpost gave itself at some time. Without a
// time it only counts as long as nothing better is known.
func (n *neighbour) call(short string, at int64) {
	if at < n.ShortAt {
		return
	}
	if !isShort(short) {
		short = ""
	}
	n.Short, n.ShortAt = short, at
}

const defaultName = "OpenOutpost"

func (s *Server) unnamedName() string { return "Outpost " + s.ownCode()[:5] }

// unnamed reports whether the operator has yet to choose a name.
func (s *Server) unnamed() bool {
	n := s.config().Name
	return n == defaultName || n == s.unnamedName()
}

// addressFor makes an address from the part after the @.
func (s *Server) addressFor(handle string) string {
	n, end := handle, strings.ToLower(s.ownCode()[:4])
	if !strings.HasSuffix(n, "-"+end) && !strings.Contains(n, "-"+strings.ToLower(s.ownCode()[:5])) {
		n += "-" + end
	}
	return n + ".local"
}

// settle gives a new outpost a name and an address of its own.
func (s *Server) settle() error {
	c := s.config()
	if c.Name != defaultName && c.Address != "" {
		return nil
	}
	return s.update(func(c *Config) error {
		if c.Name == defaultName {
			c.Name = s.unnamedName()
		}
		if c.Address == "" {
			c.Address = s.addressFor(c.handle())
		}
		return nil
	})
}

// Address is the name on the network that belongs to this outpost alone.
func (s *Server) Address() string { return s.config().Address }

// certify adds the outpost's own address to its certificate. Devices that
// accepted an earlier one keep working at the addresses it had.
func (s *Server) certify() error {
	if s.auth == nil {
		return nil
	}
	defer s.tellNames()
	a, extra := s.config().Address, s.auth.Extra()
	if a == "" || slices.Contains(extra, a) {
		return nil
	}
	return s.auth.SetExtra(append([]string{a}, extra...))
}

// moveAddress changes the outpost's own address.
func (s *Server) moveAddress(to string) error {
	old := s.config().Address
	if to == old {
		return nil
	}
	if s.auth != nil {
		extra := slices.DeleteFunc(s.auth.Extra(), func(n string) bool { return n == old || n == to })
		if err := s.auth.SetExtra(append([]string{to}, extra...)); err != nil {
			return err
		}
	}
	if err := s.update(func(c *Config) error { c.Address = to; return nil }); err != nil {
		return err
	}
	if s.auth != nil && s.opt.Named != nil {
		s.opt.Named(s.auth.Extra())
	}
	s.tellNames()
	return nil
}

// ownURL is the secure address that belongs to this outpost alone, or "".
func (s *Server) ownURL() string {
	a := s.config().Address
	if s.opt.HTTPSPort == "" || a == "" || s.opt.Unlisted {
		return ""
	}
	return s.secureURL(a)
}

// ownAddress accepts what another outpost says is its address.
func ownAddress(a string) string {
	u, err := url.Parse(a)
	if err != nil || len(a) > 200 || u.Scheme != "https" || u.Host == "" || a != "https://"+u.Host {
		return ""
	}
	return a
}

// sharedAddress reports whether another outpost may have the address a visitor
// used.
func (s *Server) sharedAddress(r *http.Request) bool {
	h := strings.ToLower(r.Host)
	if x, _, err := net.SplitHostPort(h); err == nil {
		h = x
	}
	if h == "localhost" || h == s.config().Address || h == "::1" || strings.HasPrefix(h, "127.") {
		return false
	}
	return s.auth == nil || !slices.Contains(s.auth.Extra(), h)
}

const (
	outpostHeader = "X-Outpost"
	appHeader     = "X-App" // the version of the pages and scripts, so that open ones know if they are old
)

// rightOutpost answers for this outpost only. A page kept from another one
// says which it is from, so what was written there never ends up here.
func (s *Server) rightOutpost(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set(outpostHeader, s.sid())
	w.Header().Set(appHeader, s.speak(r).v)
	if to := r.Header.Get(outpostHeader); to == "" || to == s.sid() {
		return true
	}
	reply(w, r, http.StatusConflict, map[string]any{"error": "this is another outpost", "outpost": s.sid(), "name": s.config().Name})
	return false
}

// --- Outposts someone does not want to hear from ---------------------------

const (
	hiddenCookie = "hidden"
	hideHeader   = "X-Hide" // for copies, which are fetched without cookies
)

// hiding has the codes of outposts that a visitor chose not to see.
type hiding map[string]bool

func (s *Server) hides(r *http.Request) hiding {
	var l []string
	if h := r.Header.Get(hideHeader); h != "" {
		l = strings.Split(h, ".")
	} else if u := s.user(r); u != nil {
		l = u.Hidden
	} else if c, err := r.Cookie(s.cookie(hiddenCookie)); err == nil {
		l = strings.Split(c.Value, ".")
	}
	h := hiding{}
	for _, c := range l[:min(len(l), accounts.MaxHidden)] {
		if c, ok := carry.TidyCode(c); ok {
			h[c] = true
		}
	}
	return h
}

func (h hiding) list() []string {
	l := make([]string, 0, len(h))
	for c := range h {
		l = append(l, c)
	}
	slices.Sort(l)
	return l
}

func (h hiding) from(p library.Provenance) bool { return p.From != nil && h[p.From.Code] }

func (h hiding) posts(l []post) []post {
	if len(h) == 0 {
		return l
	}
	return slices.DeleteFunc(l, func(p post) bool { return h.from(p.Prov) })
}

type knownOutpost struct {
	neighbour
	Shown  string
	Handle string
	Count  int
	Hidden bool
}

func (s *Server) knownOutposts(w http.ResponseWriter, r *http.Request) {
	count := map[string]int{}
	for _, k := range s.heardFrom() {
		count[k]++
	}
	h := s.hides(r)
	var l []knownOutpost
	for _, n := range s.net.list() {
		if n.Trust != blocked {
			l = append(l, knownOutpost{n, s.outpostName(n.Key, n.Name), s.handleAt(n.Key, n.Name), count[n.Code], h[n.Code]})
		}
	}
	c := s.config()
	s.render(w, r, 200, "known", "Outposts", "outposts", map[string]any{"List": l, "Code": s.ownCode(), "Handle": c.handle(), "About": c.Branding.Tagline, "Own": s.ownURL()})
}

// heardFrom lists the codes behind everything here that came from elsewhere.
func (s *Server) heardFrom() (codes []string) {
	for _, i := range s.db.List(func(store.Item) bool { return true }) {
		if i.From != nil && !i.Hidden && !i.Expired() {
			codes = append(codes, carry.Code(i.From.Key))
		}
	}
	s.net.mu.Lock()
	defer s.net.mu.Unlock()
	for _, e := range s.net.Entries {
		if !e.Gone {
			codes = append(codes, carry.Code(e.Key))
		}
	}
	return
}

func (s *Server) hideOutpost(w http.ResponseWriter, r *http.Request) {
	code, ok := carry.TidyCode(r.FormValue("code"))
	if !ok || s.net.byCode(code) == nil {
		s.notFound(w, r)
		return
	}
	h := s.hides(r)
	if r.FormValue("hide") == "1" {
		if len(h) >= accounts.MaxHidden {
			s.message(w, r, 400, "That is a lot of outposts", "You can hide up to 40. Show one again first.")
			return
		}
		h[code] = true
	} else {
		delete(h, code)
	}
	if u := s.user(r); u != nil {
		if err := s.acc.SetHidden(u.ID, h.list()); err != nil {
			s.message(w, r, 500, "That did not work", err.Error())
			return
		}
	} else if len(h) > 0 {
		setCookie(w, r, s.cookie(hiddenCookie), strings.Join(h.list(), "."), 365*24*3600, false)
	} else {
		setCookie(w, r, s.cookie(hiddenCookie), "", -1, false)
	}
	http.Redirect(w, r, "/outposts#"+code, http.StatusSeeOther)
}

func (n *network) byCode(code string) *neighbour {
	n.mu.Lock()
	defer n.mu.Unlock()
	if x := n.find("", code); x != nil {
		c := *x
		return &c
	}
	return nil
}

// outpostName tells outposts with the same name apart by their code.
func (s *Server) outpostName(key, name string) string {
	if s.sameName(name) {
		return name + " (" + short(key) + ")"
	}
	return name
}

// short is the first part of an outpost's code.
func short(key string) string {
	c := carry.Code(key)
	return c[:min(5, len(c))]
}

// sameName reports whether more than one outpost goes by a name.
func (s *Server) sameName(name string) bool {
	k := accounts.Key(name)
	s.net.mu.Lock()
	n := s.net.names[k]
	s.net.mu.Unlock()
	return n > 1 || k == accounts.Key(s.config().Name)
}

// sameHandle reports whether more than one outpost has a handle.
func (s *Server) sameHandle(handle string) bool {
	s.net.mu.Lock()
	n := s.net.handles[handle]
	s.net.mu.Unlock()
	return n > 1 || handle == s.config().handle()
}

// signFrom fills in which outpost an item is from.
func (s *Server) signFrom(i *carry.Item) {
	c := s.config()
	i.Outpost = c.Name
	if i.Type == carry.Contribution || i.Type == carry.Someone && !i.Person.Gone {
		i.Short = c.Short
	}
}

// keepCookies moves someone from the cookie of an earlier version, which had
// the same name at every outpost, to one of this outpost's own.
func (s *Server) keepCookies(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(s.accountCookie(r)); err == nil {
		return
	}
	if t := s.token(r); t != "" {
		age := 0
		if s.acc.Lasts(t) {
			age = int(accounts.Long.Seconds())
		}
		setCookie(w, r, s.accountCookie(r), t, age, false)
		setCookie(w, r, oldAccountCookie(r), "", -1, false)
	}
}

func warn(what string, err error) {
	if err != nil {
		log.Printf("%s: %v", what, err)
	}
}
