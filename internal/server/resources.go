package server

import (
	"errors"
	"html/template"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"openoutpost/internal/certs"
	"openoutpost/internal/qr"
)

// Sheets to print about this outpost. They are made when someone opens them,
// from what the outpost knows about itself, so they are never out of date on
// the screen. On paper they say when they were made.

// Sheets is what only a person can tell about how to get here.
type Sheets struct {
	WiFi     string `json:"wifi,omitempty"`
	Password string `json:"wifi_password,omitempty"`
	Help     string `json:"help,omitempty"` // where to ask, in person
}

type sheet struct {
	ID, Title, About string
}

var sheets = []sheet{
	{"connect", "How to connect", "A poster for the wall, with the Wi-Fi, the address and what people find here"},
	{"cards", "Cards to hand out", "Eight small ones on a page, to cut out"},
	{"setup", "Set up your phone", "The certificate, the app and passkeys, step by step"},
	{"contacts", "Official contacts", "Who to reach, and how"},
	{"checkin", "Say that you are safe", "How to check in after a storm or a fire, and how to look for someone"},
	{"runners", "For runners", "How to carry news to other outposts, and which ones there are"},
	{"keepers", "For the people who look after it", "Addresses, codes and what to do when something fails. Keep it in a folder next to the computer."},
}

// sheetData is what the sheets say.
type sheetData struct {
	List             []sheet
	Show             []string // the ones on this page
	ID               string   // the one that was asked for, or "all"
	Print            string   // the title if it is one sheet
	Name, Web        string   // Web is the address to type first
	Number           string   // the same with a number, or "" if Web is that
	Own, NearOwn     string   // secure addresses
	Numbers          []string // to choose from
	At, Keep         string   // the chosen one, and how to say so in a link
	WiFi, Password   string
	Locked           bool // the Wi-Fi has a password that this visitor does not see
	Duty             bool
	Sheets           Sheets
	Town, Print256   string // the certificate that people accept
	OwnPrint         string
	Contacts         []Contact
	Friends          []neighbour
	Made             int64
	Version          string
	Cards            []int
	Saved            bool
	Error            string
	CanEdit, Checkin bool
	Code             string
	Blank            bool   // lines to write on, and nothing about any outpost
	Elsewhere        bool   // the sheets are for another outpost
	Form             *slip  // what was changed for this printout
	For              string // the code of the outpost, or "other", or "" for this one
}

// slip is what the sheets say when someone changes it for one printout. It is
// never stored, and arrives in the body of a form, so that the password stays
// out of addresses and the browser's history.
type slip struct {
	Sheets
	Name, Web, Number, Own string
	Ask                    bool // leave the password off, and say to ask for it
	Checkin                bool
	Sheet                  string
}

// numbers lists this computer's addresses on private networks, the likeliest
// one first.
func (s *Server) numbers(r *http.Request) (out []string) {
	add := func(a netip.Addr) {
		a = a.Unmap().WithZone("")
		if a.Is4() && a.IsPrivate() && !slices.Contains(out, a.String()) {
			out = append(out, a.String())
		}
	}
	if a, err := netip.ParseAddr(hostOf(r)); err == nil {
		add(a)
	}
	if l, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		if a, err := netip.ParseAddrPort(l.String()); err == nil {
			add(a.Addr())
		}
	}
	// This sends nothing. It only asks which address would be used.
	if c, err := net.Dial("udp", "192.0.2.1:9"); err == nil {
		if a, err := netip.ParseAddrPort(c.LocalAddr().String()); err == nil {
			add(a.Addr())
		}
		c.Close()
	}
	all, _ := net.InterfaceAddrs()
	for _, x := range all {
		if p, err := netip.ParsePrefix(x.String()); err == nil {
			add(p.Addr())
		}
	}
	return
}

func plainURL(host, port string) string {
	if port == "" || port == "80" {
		return "http://" + host
	}
	return "http://" + net.JoinHostPort(host, port)
}

func (s *Server) sheetData(r *http.Request) sheetData {
	c := s.config()
	port := s.opt.HTTPPort
	if _, p, err := net.SplitHostPort(r.Host); port == "" && err == nil && r.TLS == nil {
		port = p
	}
	d := sheetData{Name: c.Name, Numbers: s.numbers(r), Sheets: c.Sheets, WiFi: c.Sheets.WiFi, Contacts: c.Branding.Contacts, Code: s.ownCode(),
		Duty: s.duty(r) != 0, CanEdit: s.duty(r).Steward() || s.duty(r).Technician(), Made: time.Now().Unix(), Version: s.opt.Version, Own: s.ownURL(), Checkin: s.plug.Get("checkin") != nil, Cards: make([]int, 8)}
	if d.Duty {
		d.Password = c.Sheets.Password
	} else {
		d.Locked, d.Sheets = c.Sheets.Password != "", Sheets{}
	}
	if len(d.Numbers) > 0 {
		d.At = d.Numbers[0]
		if at := r.FormValue("at"); slices.Contains(d.Numbers, at) {
			d.At, d.Keep = at, "?at="+at
		}
		d.Number = plainURL(d.At, port)
		if s.opt.HTTPSPort != "" {
			d.NearOwn = "https://" + net.JoinHostPort(d.At, s.opt.HTTPSPort)
		}
	}
	if d.Web, d.Number = d.Number, ""; !s.opt.Unlisted && s.opt.HTTPSPort != "" {
		d.Web, d.Number = plainURL("outpost.local", port), d.Web
	}
	if d.Web == "" {
		d.Web = "http://" + r.Host
	}
	if s.auth != nil {
		d.Town, d.Print256, d.OwnPrint = s.townName(), s.auth.Fingerprint(), certs.Fingerprint(s.auth.Own())
	}
	for _, n := range s.net.list() {
		if n.Trust == trusted && len(d.Friends) < 12 {
			d.Friends = append(d.Friends, n)
		}
	}
	d.listSheets()
	return d
}

// listSheets picks the sheets that make sense with what is known.
func (d *sheetData) listSheets() {
	d.List = nil
	for _, x := range sheets {
		switch x.ID {
		case "contacts":
			if len(d.Contacts) == 0 {
				continue
			}
		case "checkin":
			if !d.Checkin {
				continue
			}
		case "setup":
			if d.Print256 == "" && !d.Elsewhere {
				continue
			}
		case "keepers":
			if !d.Duty || d.Elsewhere {
				continue
			}
		}
		d.List = append(d.List, x)
	}
}

// QR draws a code that opens a page of this outpost.
func (d sheetData) QR(path string) template.HTML { return drawn(d.Web + path) }

func (d sheetData) QRTo(address string) template.HTML { return drawn(address) }

// WiFiQR lets a phone join by pointing its camera at it.
func (d sheetData) WiFiQR() template.HTML {
	if d.WiFi == "" || d.Locked {
		return ""
	}
	esc := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, `:`, `\:`, `"`, `\"`)
	t := "WIFI:T:nopass;S:" + esc.Replace(d.WiFi) + ";;"
	if d.Password != "" {
		t = "WIFI:T:WPA;S:" + esc.Replace(d.WiFi) + ";P:" + esc.Replace(d.Password) + ";;"
	}
	return drawn(t)
}

func drawn(text string) template.HTML {
	c, err := qr.Encode(text)
	if err != nil {
		return ""
	}
	return template.HTML(c.SVG("QR code"))
}

func (s *Server) resources(w http.ResponseWriter, r *http.Request) {
	d := s.sheetData(r)
	d.Saved = r.URL.Query().Get("done") != ""
	s.showResources(w, r, 200, d)
}

func (s *Server) showResources(w http.ResponseWriter, r *http.Request, status int, d sheetData) {
	title := "Outpost resources"
	if d.Print != "" {
		title = d.Print
	}
	s.render(w, r, status, "resources", title, "resources", d)
}

func (s *Server) resource(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("blank") != "" {
		s.showSheets(w, r, sheetData{Blank: true, List: sheets, Cards: make([]int, 8)}, r.PathValue("id"))
		return
	}
	d := s.sheetData(r)
	d.Form = s.ownSlip(d)
	d.Form.Sheet = r.PathValue("id")
	s.showSheets(w, r, d, d.Form.Sheet)
}

func (s *Server) showSheets(w http.ResponseWriter, r *http.Request, d sheetData, id string) {
	for _, x := range d.List {
		if id == x.ID || id == "all" {
			d.Show, d.Print = append(d.Show, x.ID), x.Title
		}
	}
	if len(d.Show) == 0 || s.opt.Demo != 0 {
		s.notFound(w, r)
		return
	}
	if id == "all" {
		d.Print = "Every sheet"
	}
	d.ID = id
	s.showResources(w, r, 200, d)
}

func sheetsFrom(r *http.Request) Sheets {
	return Sheets{WiFi: r.FormValue("wifi"), Password: r.FormValue("password"), Help: clip(r.FormValue("help"), 200)}
}

func (in Sheets) check() error {
	switch {
	case len(in.WiFi) > 32:
		return errors.New("a Wi-Fi name has up to 32 letters")
	case strings.ContainsFunc(in.WiFi+in.Password, func(c rune) bool { return c < ' ' || c == 0x7f }):
		return errors.New("the Wi-Fi name and password go on one line each")
	case in.Password != "" && in.WiFi == "":
		return errors.New("write the name of the Wi-Fi too")
	case in.Password != "" && (len(in.Password) < 8 || len(in.Password) > 63):
		return errors.New("a Wi-Fi password has 8 to 63 letters")
	}
	return nil
}

// webAddress tidies an address that someone typed for a sheet.
func webAddress(in, scheme string) (string, error) {
	if in = strings.TrimSpace(in); in == "" {
		return "", nil
	}
	if !strings.Contains(in, "://") {
		in = scheme + "://" + in
	}
	u, err := url.Parse(in)
	if err != nil || len(in) > 120 || u.Hostname() == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" || strings.ContainsAny(in, " \"<>") {
		return "", errors.New("an address looks like http://outpost.local:8080")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// ownSlip starts from what this outpost knows.
func (s *Server) ownSlip(d sheetData) *slip {
	return &slip{Sheets: Sheets{WiFi: d.WiFi, Password: d.Password, Help: s.config().Sheets.Help}, Name: d.Name, Web: d.Web, Number: d.Number, Own: d.Own, Ask: d.Locked, Checkin: d.Checkin}
}

// printData is what the sheets say for the outpost that was picked, before
// anyone changes it.
func (s *Server) printData(r *http.Request) sheetData {
	d := s.sheetData(r)
	d.For = r.FormValue("for")
	if d.For == "" {
		d.Form = s.ownSlip(d)
		return d
	}
	// Nothing of this outpost may end up on the sheets of another.
	d.Elsewhere, d.Form = true, &slip{Web: plainURL("outpost.local", "8080")}
	for _, n := range d.Friends {
		if n.Code == d.For {
			d.Form.Name, d.Form.Own = n.Name, n.Address
		}
	}
	if d.Form.Name == "" {
		d.For = "other"
	}
	return d
}

func (s *Server) printPage(w http.ResponseWriter, r *http.Request) {
	if s.opt.Demo != 0 {
		s.notFound(w, r)
		return
	}
	s.showResources(w, r, 200, s.printData(r))
}

// printOut makes sheets with other details, for this outpost or another. They
// are only shown, so everyone may do it.
func (s *Server) printOut(w http.ResponseWriter, r *http.Request) {
	if s.opt.Demo != 0 {
		s.notFound(w, r)
		return
	}
	d := s.printData(r)
	in := &slip{Sheets: sheetsFrom(r), Name: clip(r.FormValue("name"), 60), Ask: r.FormValue("ask") != "", Checkin: r.FormValue("checkin") != "", Sheet: r.FormValue("sheet")}
	err := in.check()
	take := func(to *string, field, scheme string) {
		a, bad := webAddress(r.FormValue(field), scheme)
		if *to = a; bad != nil {
			*to = clip(r.FormValue(field), 120)
			if err == nil {
				err = bad
			}
		}
	}
	take(&in.Web, "web", "http")
	take(&in.Number, "number", "http")
	take(&in.Own, "own", "https")
	if err == nil && in.Name == "" {
		err = errors.New("write the name of the outpost")
	}
	if err == nil && in.Web == "" {
		err = errors.New("write the address of the outpost")
	}
	locked := d.Locked && in.WiFi == d.WiFi && in.Password == ""
	d.Form = in
	if err != nil {
		d.Error = sentence(err) + "."
		s.showResources(w, r, 400, d)
		return
	}
	d.Name, d.Web, d.Number, d.Own, d.Checkin = in.Name, in.Web, in.Number, in.Own, in.Checkin
	d.WiFi, d.Password, d.Locked, d.Sheets = in.WiFi, in.Password, in.Ask || locked, in.Sheets
	if d.Locked {
		d.Password = ""
	}
	if d.Elsewhere {
		code := d.Code
		if d.Code = d.For; d.For == "other" {
			d.Code = ""
		}
		friends := []neighbour{{Name: s.config().Name, Code: code, Address: s.ownURL()}}
		for _, n := range d.Friends {
			if n.Code != d.Code {
				friends = append(friends, n)
			}
		}
		d.Friends, d.Contacts, d.NearOwn, d.Town, d.Print256, d.OwnPrint = friends, nil, "", "", "", ""
	}
	d.listSheets()
	if in.Sheet == "" {
		in.Sheet = "all"
	}
	s.showSheets(w, r, d, in.Sheet)
}

func (s *Server) resourcesSave(w http.ResponseWriter, r *http.Request) {
	in := sheetsFrom(r)
	err := in.check()
	if err == nil {
		err = s.update(func(c *Config) error { c.Sheets = in; return nil })
	}
	if err != nil {
		d := s.sheetData(r)
		d.Sheets, d.Error = in, sentence(err)+"."
		s.showResources(w, r, 400, d)
		return
	}
	http.Redirect(w, r, "/resources?done=1", http.StatusSeeOther)
}
