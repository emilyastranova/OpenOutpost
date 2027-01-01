package server

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/host"
)

// Pages for the small computer that an outpost runs on, and for the first
// minutes of a new one. The outpost only asks. See internal/host for who acts.

func (s *Server) ask(q host.Request) (host.Reply, error) {
	if s.opt.Host == nil {
		return host.Reply{}, errors.New("this outpost cannot change the computer that it runs on")
	}
	return s.opt.Host(q)
}

// tellNames passes on the names that belong to this outpost, for phones that
// ask its own Wi-Fi for them.
func (s *Server) tellNames() {
	if s.opt.Host == nil || s.auth == nil {
		return
	}
	names := slices.DeleteFunc(s.auth.Extra(), func(n string) bool { return !strings.HasSuffix(n, ".local") || strings.Count(n, ".") != 1 })
	go func() {
		for range 20 { // at the start, the other side may not be there yet
			if _, err := s.opt.Host(host.Request{Do: "names", Names: names}); err == nil {
				return
			}
			select {
			case <-s.quit:
				return
			case <-time.After(3 * time.Second):
			}
		}
	}()
}

func (s *Server) hostPage(w http.ResponseWriter, r *http.Request) {
	s.showHost(w, r, 200, nil, "")
}

func (s *Server) showHost(w http.ResponseWriter, r *http.Request, status int, in *host.Network, problem string) {
	d := map[string]any{"On": s.opt.Host != nil, "Error": problem, "Done": r.URL.Query().Get("done"), "First": s.fresh() || r.FormValue("first") != "", "Countries": host.Countries, "Secure": r.TLS != nil}
	if s.opt.Host != nil {
		a, err := s.ask(host.Request{Do: "status"})
		if err != nil {
			d["Fault"] = sentence(err) + "."
		} else {
			st := a.Status
			n := st.Network
			if in != nil {
				n = *in
			}
			if n.Own.Name == "" {
				n.Own.Name = wifiName(s.config().Name)
			}
			if n.Country == "" {
				n.Country = countryOf(r)
			}
			d["S"], d["N"], d["Now"], d["Own"] = st, n, time.Now().UnixMilli(), s.ownURL()
			d["BadClock"] = time.Now().Year() < 2026
			if r.FormValue("look") != "" {
				if a, err := s.ask(host.Request{Do: "scan"}); err == nil {
					d["Seen"], d["Looked"] = a.Seen, true
				}
			}
			if a, err := s.ask(host.Request{Do: "drives"}); err == nil {
				d["Drives"] = a.Drives
			}
		}
	}
	s.render(w, r, status, "host", "This computer", "operator", d)
}

// wifiName shortens a name to what fits in a Wi-Fi's name.
func wifiName(n string) string {
	for len(n) > 32 {
		i := strings.LastIndexByte(n, ' ')
		if i < 1 {
			return clip(n, 16)
		}
		n = n[:i]
	}
	return n
}

// countryOf guesses from the language of the browser, as in en-US.
func countryOf(r *http.Request) string {
	for l := range strings.SplitSeq(r.Header.Get("Accept-Language"), ",") {
		l, _, _ = strings.Cut(strings.TrimSpace(l), ";")
		if _, c, ok := strings.Cut(l, "-"); ok && slices.ContainsFunc(host.Countries, func(x host.Country) bool { return x.Code == strings.ToUpper(c) }) {
			return strings.ToUpper(c)
		}
	}
	return ""
}

// networkFrom reads the Wi-Fi settings from a form.
func networkFrom(r *http.Request) host.Network {
	line := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	return host.Network{Mode: line("mode"), Country: strings.ToUpper(line("country")),
		Own:    host.WiFi{Name: line("own"), Password: r.FormValue("own_password")},
		Join:   host.WiFi{Name: line("join"), Password: r.FormValue("join_password")},
		Hidden: line("hidden") != "", Alone: line("alone") != "", USB: line("usb") != ""}
}

// tidy leaves out what does not matter for the choice that was made.
func tidyNetwork(n host.Network) host.Network {
	if n.Mode != host.Join {
		n.Join, n.Hidden, n.Alone = host.WiFi{}, false, false
	}
	if n.Mode == host.Off {
		n.Own = host.WiFi{}
	}
	return n
}

func (s *Server) hostSave(w http.ResponseWriter, r *http.Request) {
	do := r.FormValue("do")
	q := host.Request{Do: do}
	var in *host.Network
	switch do {
	case "look":
		http.Redirect(w, r, "/operator/host?look=1#wifi", http.StatusSeeOther)
		return
	case "network":
		n := tidyNetwork(networkFrom(r))
		q.Network, in = &n, &n
	case "clock":
		q.Time, _ = strconv.ParseInt(r.FormValue("time"), 10, 64)
		if t, err := time.ParseInLocation("2006-01-02T15:04", r.FormValue("local"), time.Local); q.Time == 0 && err == nil {
			q.Time = t.UnixMilli() // without scripts, in the outpost's own time zone
		}
		q.Zone = r.FormValue("zone")
	case "library":
		q.Drive = r.FormValue("drive")
	case "restart", "off":
		if r.FormValue("sure") == "" {
			s.showHost(w, r, 400, nil, "Tick the box to confirm.")
			return
		}
	default:
		s.notFound(w, r)
		return
	}
	if _, err := s.ask(q); err != nil {
		s.showHost(w, r, 400, in, sentence(err)+".")
		return
	}
	e := entry{Time: time.Now().Unix(), Role: "technician", What: "host"}
	if u := s.user(r); u != nil {
		e.Who, e.Name = u.ID, u.Username
	}
	switch do {
	case "network":
		// So that the printed sheets say the right thing. The password of
		// someone else's network is not for everyone, so it stays off.
		warn("sheets", s.update(func(c *Config) error {
			switch {
			case in.Mode == host.Own && in.Own.Password == host.Kept && c.Sheets.WiFi == in.Own.Name:
			case in.Mode == host.Own && in.Own.Password == host.Kept:
				c.Sheets.WiFi, c.Sheets.Password = in.Own.Name, ""
			case in.Mode == host.Own:
				c.Sheets.WiFi, c.Sheets.Password = in.Own.Name, in.Own.Password
			case in.Mode == host.Join && c.Sheets.WiFi != in.Join.Name:
				c.Sheets.WiFi, c.Sheets.Password = "", "" // someone can fill it in for the sheets
			}
			return nil
		}))
		s.note(e)
		s.render(w, r, 200, "hostwait", "The network is changing", "operator", map[string]any{"N": in, "Own": s.ownURL(), "Plain": plainURL("outpost.local", s.opt.HTTPPort), "Any": plainURL(anyName(r), s.opt.HTTPPort), "First": s.fresh()})
		return
	case "restart", "off", "library":
		s.note(e)
	}
	if do == "off" {
		s.message(w, r, 200, "The computer is shutting down", "Wait until its light stops blinking before you unplug it, about 20 seconds. To start it again, unplug it and plug it in.")
		return
	}
	if do == "restart" {
		s.message(w, r, 200, "The computer is restarting", "This takes one to three minutes. Then load the page again.")
		return
	}
	to := "/operator/host?done=" + do + "#" + do
	if b := local(r.FormValue("back")); b == "/operator/first" {
		to = b
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// --- The first setup -------------------------------------------------------

// fresh reports whether someone still has to set up this outpost, on a
// computer that set itself up.
func (s *Server) fresh() bool { return s.opt.Host != nil && (s.unnamed() || s.config().Fresh) }

func (s *Server) first(w http.ResponseWriter, r *http.Request) { s.showFirst(w, r, 200, "") }

func (s *Server) showFirst(w http.ResponseWriter, r *http.Request, status int, problem string) {
	u := s.user(r)
	d := map[string]any{"Error": problem, "Host": s.opt.Host != nil, "Now": time.Now().Unix(), "BadClock": time.Now().Year() < 2026, "Home": s.atHome(r), "Own": s.ownURL(),
		"Mine": u != nil && u.Duty().All(), "Holders": len(s.acc.Holders(accounts.Steward)), "Name": r.FormValue("name"), "Short": r.FormValue("short"), "Next": s.config().Address}
	if s.opt.Host != nil {
		if a, err := s.ask(host.Request{Do: "status"}); err == nil {
			d["S"] = a.Status
		}
	}
	s.render(w, r, status, "first", "Set up this outpost", "operator", d)
}

func (s *Server) firstSave(w http.ResponseWriter, r *http.Request) {
	var err error
	switch r.FormValue("do") {
	case "name":
		name, short := strings.Join(strings.Fields(r.FormValue("name")), " "), strings.TrimPrefix(strings.ToLower(strings.Join(strings.Fields(r.FormValue("short")), "-")), "@")
		switch {
		case name == "" || len(name) > 80:
			err = errors.New("give the outpost a name of up to 80 letters")
		case short != "" && !isShort(short):
			err = errors.New("use 2 to 30 small letters from a to z, digits and dashes for the short name")
		case s.unnamed():
			err = s.moveAddress(s.addressFor(handleOf(name, short)))
		}
		if err == nil {
			err = s.update(func(c *Config) error { c.Name, c.Short = name, short; return nil })
		}
	case "mine":
		u := s.user(r)
		if u == nil || !s.hasPassword(r) {
			err = errors.New("sign in with your account, and with the code")
			break
		}
		if err = s.acc.SetAllRoles(u.ID); err == nil {
			s.note(entry{Time: time.Now().Unix(), Who: u.ID, Name: u.Username, What: "claimed"})
			err = s.acc.Operate(s.token(r), true)
		}
	case "done":
		if s.unnamed() {
			err = errors.New("give the outpost a name first")
		} else if err = s.update(func(c *Config) error { c.Fresh = false; return nil }); err == nil {
			http.Redirect(w, r, "/operator", http.StatusSeeOther)
			return
		}
	default:
		err = errors.New("choose what to do")
	}
	if err != nil {
		s.showFirst(w, r, 400, sentence(err)+".")
		return
	}
	http.Redirect(w, r, "/operator/first", http.StatusSeeOther)
}

// --- The welcome page ------------------------------------------------------
// Phones ask well-known addresses if there is Internet when they join a Wi-Fi.
// On the outpost's own network those lead here, and the phone shows the page by
// itself. Afterwards it gets the answers it wants, or it would leave again.

const welcomeLasts = 12 * time.Hour

type welcomed struct {
	sync.Mutex
	m map[string]time.Time
}

func (x *welcomed) add(ip string) {
	x.Lock()
	defer x.Unlock()
	if x.m == nil || len(x.m) > 5000 {
		x.m = map[string]time.Time{}
	}
	x.m[ip] = time.Now()
}

func (x *welcomed) has(ip string) bool {
	x.Lock()
	defer x.Unlock()
	return time.Since(x.m[ip]) < welcomeLasts
}

// probe answers such a question, and reports whether it was one.
func (s *Server) probe(w http.ResponseWriter, r *http.Request) bool {
	h := hostOf(r)
	if s.opt.Host == nil || !slices.Contains(host.Probes, h) {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	if !s.welcomed.has(clientIP(r)) {
		http.Redirect(w, r, plainURL(host.OwnIP, s.opt.HTTPPort)+"/welcome", http.StatusFound)
		return true
	}
	say := func(kind, text string) {
		w.Header().Set("Content-Type", kind)
		w.Write([]byte(text))
	}
	switch {
	case h == "captive.apple.com":
		say("text/html", "<HTML><HEAD><TITLE>Success</TITLE></HEAD><BODY>Success</BODY></HTML>")
	case r.URL.Path == "/connecttest.txt":
		say("text/plain", "Microsoft Connect Test")
	case r.URL.Path == "/ncsi.txt":
		say("text/plain", "Microsoft NCSI")
	case r.URL.Path == "/success.txt":
		say("text/plain", "success\n")
	case r.URL.Path == "/canonical.html":
		say("text/html", `<meta http-equiv="refresh" content="0;url=https://support.mozilla.org/kb/captive-portal"/>`)
	case h == "nmcheck.gnome.org" || h == "network-test.debian.org":
		w.Header().Set("X-NetworkManager-Status", "online")
		say("text/plain", "NetworkManager is online\n")
	default:
		w.Header().Set("X-NetworkManager-Status", "online")
		w.WriteHeader(http.StatusNoContent)
	}
	return true
}

func (s *Server) welcome(w http.ResponseWriter, r *http.Request) {
	if s.opt.Host == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	in := r.Method == http.MethodPost
	if in {
		s.welcomed.add(clientIP(r))
	}
	c, device := s.config(), deviceOf(r.UserAgent())
	near := plainURL(anyName(r), s.opt.HTTPPort)
	at := near
	if c.Address != "" && !s.opt.Unlisted && !s.unnamed() { // it changes with the first name
		at = plainURL(c.Address, s.opt.HTTPPort)
	}
	// Windows opens its normal browser, and the others a small window.
	s.render(w, r, 200, "welcome", "Welcome", "", map[string]any{"In": in, "Address": at, "Any": near, "Device": device, "Window": device != "windows", "Guests": !c.AccountsOnly})
}

// anyName is the name of whatever outpost is near. Apple's devices do not find
// the one in .internal, and some others do not find the one in .local.
func anyName(r *http.Request) string {
	if d := deviceOf(r.UserAgent()); d == "ios" || d == "mac" { // iPads may say that they are a Mac
		return "outpost.local"
	}
	return host.AnyName
}
