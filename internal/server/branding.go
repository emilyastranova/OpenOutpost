package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/picture"
	"openoutpost/internal/store"
)

// Branding lets a town, clinic or club run an outpost under its own name.
type Branding struct {
	Tagline  string    `json:"tagline,omitempty"`
	About    string    `json:"about,omitempty"`  // Markdown, shown on the contact page
	Colour   string    `json:"colour,omitempty"` // header colour, as #rrggbb
	Logo     string    `json:"logo,omitempty"`   // file name in the branding folder
	Contacts []Contact `json:"contacts,omitempty"`
}

type Contact struct {
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"` // phone number, radio channel or address
	Note   string `json:"note,omitempty"`
}

var phone = regexp.MustCompile(`^\+?[0-9][0-9 ().-]{2,20}$`)

// Link makes phone numbers and email addresses tappable.
func (c Contact) Link() template.URL {
	if phone.MatchString(c.Detail) {
		n := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' || r == '+' {
				return r
			}
			return -1
		}, c.Detail)
		return template.URL("tel:" + n)
	}
	if strings.Count(c.Detail, "@") == 1 && !strings.ContainsAny(c.Detail, " <>\"'") {
		return template.URL("mailto:" + c.Detail)
	}
	return ""
}

// parseContacts reads one contact per line, as "name | detail | note".
func parseContacts(s string) []Contact {
	var out []Contact
	for _, l := range strings.Split(s, "\n") {
		f := strings.SplitN(l, "|", 3)
		for len(f) < 3 {
			f = append(f, "")
		}
		if c := (Contact{strings.TrimSpace(f[0]), strings.TrimSpace(f[1]), strings.TrimSpace(f[2])}); c.Name != "" && len(out) < 100 {
			out = append(out, c)
		}
	}
	return out
}

func (b Branding) ContactLines() string {
	var l []string
	for _, c := range b.Contacts {
		s := c.Name
		if c.Detail != "" || c.Note != "" {
			s += " | " + c.Detail
		}
		if c.Note != "" {
			s += " | " + c.Note
		}
		l = append(l, s)
	}
	return strings.Join(l, "\n")
}

var colour = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// ink picks black or white text, whichever reads better on a colour.
func ink(c string) string {
	lum := 0.0
	for i, k := range []float64{.2126, .7152, .0722} {
		v, _ := strconv.ParseUint(c[1+2*i:3+2*i], 16, 8)
		f := float64(v) / 255
		lum += k * f * f // close enough to the sRGB curve
	}
	if lum > .19 {
		return "#10201a"
	}
	return "#f4f7f4"
}

func (b Branding) css() string {
	if !colour.MatchString(b.Colour) {
		return ""
	}
	return fmt.Sprintf(":root:root{--pine:%s;--pine-ink:%s}", b.Colour, ink(b.Colour))
}

// Theme is the colour browsers use around the page.
func (b Branding) Theme() string {
	if colour.MatchString(b.Colour) {
		return b.Colour
	}
	return defaultColour
}

const defaultColour = "#17342b"

// HasContacts reports whether there is a contact page worth linking to.
func (b Branding) HasContacts() bool { return len(b.Contacts) > 0 || b.About != "" }

// logoIcon describes the logo as an app icon if its shape allows that.
func (s *Server) logoIcon(name string) map[string]string {
	if name == "" {
		return nil
	}
	f, err := os.Open(filepath.Join(s.opt.DataDir, "branding", name))
	if err != nil {
		return nil
	}
	defer f.Close()
	c, kind, err := image.DecodeConfig(f)
	if err != nil || c.Width != c.Height || c.Width < 192 {
		return nil
	}
	return map[string]string{"src": "/branding/" + name, "sizes": fmt.Sprintf("%dx%d", c.Width, c.Height), "type": "image/" + kind}
}

func (b Branding) version() string {
	h := sha256.Sum256([]byte(b.Colour + b.Logo))
	return hex.EncodeToString(h[:4])
}

func (s *Server) brandCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Write([]byte(s.config().Branding.css()))
}

func (s *Server) logo(w http.ResponseWriter, r *http.Request) {
	l := s.config().Branding.Logo
	if l == "" || r.PathValue("name") != l {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(l, ".png") {
		w.Header().Set("Content-Type", "image/png")
	} else {
		w.Header().Set("Content-Type", "image/jpeg")
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(s.opt.DataDir, "branding", l))
}

func (s *Server) contacts(w http.ResponseWriter, r *http.Request) {
	b := s.config().Branding
	s.render(w, r, 200, "contacts", "Official contacts", "contacts", map[string]any{
		"About": template.HTML(clean.HTML(library.PostedBy(b.About, s.mentions("", 0)), nil).HTML), "Contacts": b.Contacts,
	})
}

// contactPart is the contact page as something to download.
func (s *Server) contactPart() (part, bool) {
	b := s.config().Branding
	if len(b.Contacts) == 0 && b.About == "" {
		return part{}, false
	}
	h := library.PostedBy(b.About, s.mentions("", 0))
	if len(b.Contacts) > 0 {
		h += "<table><thead><tr><th>Who</th><th>How</th><th>Notes</th></tr></thead><tbody>"
		for _, c := range b.Contacts {
			h += "<tr><td>" + clean.Escape(c.Name) + "</td><td>" + clean.Escape(c.Detail) + "</td><td>" + clean.Escape(c.Note) + "</td></tr>"
		}
		h += "</tbody></table>"
	}
	return part{Title: "Official contacts", Result: clean.HTML(h, nil), Prov: library.Provenance{Kind: library.Outpost}}, true
}

func (s *Server) update(f func(*Config) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.cfg
	if err := f(&c); err != nil {
		return err
	}
	if err := SaveConfig(s.opt.DataDir, c); err != nil {
		return err
	}
	s.cfg = c
	return nil
}

func (s *Server) showBranding(w http.ResponseWriter, r *http.Request, status int, name, short string, b Branding, limit int, msg string) {
	if limit <= 0 {
		limit = defaultMax
	}
	s.render(w, r, status, "branding", "Name and contacts", "operator", map[string]any{
		"Address": s.config().Address, "Port": s.securePort(), "Secure": s.opt.HTTPSPort != "", "Next": s.addressFor(handleOf(name, short)), "New": s.unnamed(), "Short": short,
		"Name": name, "B": b, "Error": msg, "Saved": r.URL.Query().Get("saved") != "", "ImageLimit": limit, "ImageUse": s.imageUse(), "Kilometres": s.config().Kilometres,
	})
}

func (s *Server) brandingForm(w http.ResponseWriter, r *http.Request) {
	c := s.config()
	s.showBranding(w, r, 200, c.Name, c.Short, c.Branding, c.ImageLimit, "")
}

func (s *Server) brandingSave(w http.ResponseWriter, r *http.Request) {
	if !s.readForm(w, r) {
		return
	}
	name := strings.Join(strings.Fields(r.FormValue("name")), " ")
	short := strings.ToLower(strings.Join(strings.Fields(r.FormValue("short")), "-"))
	short = strings.TrimPrefix(short, "@")
	limit, _ := strconv.Atoi(r.FormValue("image_limit"))
	next := Branding{
		Tagline: strings.Join(strings.Fields(r.FormValue("tagline")), " "),
		About:   strings.TrimSpace(strings.ReplaceAll(r.FormValue("about"), "\r\n", "\n")),
		Colour:  strings.ToLower(strings.TrimSpace(r.FormValue("colour"))), Contacts: parseContacts(r.FormValue("contacts")),
		Logo: s.config().Branding.Logo,
	}
	// Announcers keep the contacts, and stewards the rest.
	c, duty := s.config(), s.duty(r)
	if !duty.Announcer() {
		next.About, next.Contacts = c.Branding.About, c.Branding.Contacts
	}
	if !duty.Steward() {
		name, short, limit, next.Tagline, next.Colour = c.Name, c.Short, c.ImageLimit, c.Branding.Tagline, c.Branding.Colour
		if limit <= 0 {
			limit = defaultMax
		}
	}
	err := func() error {
		if name == "" || len(name) > 80 {
			return errors.New("Give the outpost a name of up to 80 characters.")
		}
		if short != "" && !isShort(short) {
			return errors.New("Use 2 to 30 small letters from a to z, digits and dashes for the short name. It cannot start or end with a dash.")
		}
		if next.Colour == defaultColour {
			next.Colour = ""
		}
		if next.Colour != "" && !colour.MatchString(next.Colour) {
			return errors.New("Write the colour as # and six digits, such as #17342b.")
		}
		if limit < 1 {
			return errors.New("Space for pictures must be at least 1 MB.")
		}
		if !duty.Steward() {
			return nil
		}
		if r.FormValue("remove_logo") != "" {
			next.Logo = ""
		}
		if r.MultipartForm != nil && len(r.MultipartForm.File["logo"]) > 0 && r.MultipartForm.File["logo"][0].Size > 0 {
			data, err := readUpload(r.MultipartForm.File["logo"][0])
			if err != nil {
				return err
			}
			p, err := picture.Process(data, true)
			if err != nil {
				return errors.New("The seal could not be used: " + err.Error() + ".")
			}
			if p.Full == nil {
				p.Full, p.FullExt = p.Small, "jpg"
			}
			sum := sha256.Sum256(p.Full)
			next.Logo = "logo-" + hex.EncodeToString(sum[:5]) + "." + p.FullExt
			if err := os.MkdirAll(filepath.Join(s.opt.DataDir, "branding"), 0o755); err != nil {
				return err
			}
			return store.WriteFile(filepath.Join(s.opt.DataDir, "branding", next.Logo), p.Full, 0o644)
		}
		return nil
	}()
	// The first real name also gives the outpost its address. After that people
	// may rely on it, so it only changes if the operator says so.
	if err == nil && duty.Steward() && (s.unnamed() || r.FormValue("move") != "") {
		err = s.moveAddress(s.addressFor(handleOf(name, short)))
	}
	if err == nil {
		err = s.update(func(c *Config) error {
			c.Name, c.Short, c.Branding, c.ImageLimit = name, short, next, limit
			if duty.Steward() {
				c.Kilometres = r.FormValue("units") == "km"
			}
			return nil
		})
	}
	if err != nil {
		s.showBranding(w, r, 400, name, short, next, limit, err.Error())
		return
	}
	http.Redirect(w, r, "/operator/branding?saved=1", http.StatusSeeOther)
}
