package accounts

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Contact is a way to reach someone, in their own words. It can be a phone, a
// Meshtastic node, an address for letters, or a bench at noon on Sundays.
type Contact struct {
	How    string `json:"how"`
	Detail string `json:"detail"`
}

// Profile is what people may tell others about themselves. All of it is
// optional.
type Profile struct {
	Name     string    `json:"name,omitempty"` // shown instead of the username
	Pronouns string    `json:"pronouns,omitempty"`
	Bio      string    `json:"bio,omitempty"` // Markdown
	Contacts []Contact `json:"contacts,omitempty"`
	Members  bool      `json:"members_only,omitempty"` // contacts are for people signed in here
	StayHome bool      `json:"stay_home,omitempty"`    // pronouns, bio and picture do not travel with what they write
}

const (
	MaxContacts = 30
	MaxBio      = 1000
)

// Shown is the name others see.
func (a *Account) Shown() string {
	if a.Name != "" {
		return a.Name
	}
	return a.Username
}

var IsUsername = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,28}[a-z0-9]$`).MatchString

// Suggest turns whatever someone typed into a username, or "".
func Suggest(s string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(strings.ToLower(strings.TrimSpace(s))) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case unicode.IsMark(r) || r == '\'' || r == '’':
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
		if b.Len() >= 30 {
			break
		}
	}
	u := strings.Trim(b.String()[:min(b.Len(), 30)], "-")
	if !IsUsername(u) {
		return ""
	}
	return u
}

func tidyUsername(s string) (string, error) {
	u := strings.ToLower(strings.TrimSpace(s))
	if IsUsername(u) && len(Key(u)) >= 2 {
		return u, nil
	}
	const rule = "usernames are 2 to 30 letters without accents, numbers, dots, hyphens or underscores, with no spaces"
	if n := Suggest(s); n != "" && n != u {
		return "", fmt.Errorf("%s. How about “%s”?", rule, n)
	}
	return "", errors.New(rule)
}

// plain keeps text on its line, and refuses characters that hide or reorder it.
func plain(s string, most int, lines bool) (string, bool) {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(norm.NFC.String(s), "\r\n", "\n"), "\n") {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			out = append(out, l)
		}
	}
	sep := " "
	if lines {
		sep = "\n"
	}
	s = strings.Join(out, sep)
	for _, r := range s {
		// U+200D joins the parts of some emoji and letters.
		if r != '\n' && r != '\u200d' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return "", false
		}
	}
	return s, utf8.ValidString(s) && utf8.RuneCountInString(s) <= most
}

// written keeps the lines and indents of a longer text, with at most one empty
// line in a row.
func written(s string, most int) (string, bool) {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(norm.NFC.String(s), "\r\n", "\n"), "\n") {
		l = strings.TrimRightFunc(strings.ReplaceAll(l, "\t", "    "), unicode.IsSpace)
		if _, ok := plain(l, most, false); !ok {
			return "", false
		}
		if l != "" || len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, l)
		}
	}
	s = strings.TrimRight(strings.Join(out, "\n"), "\n")
	return s, utf8.RuneCountInString(s) <= most
}

// Tidy checks a profile and evens out its spaces.
func (p Profile) Tidy() (Profile, error) {
	var ok bool
	if p.Name, ok = plain(p.Name, 40, false); !ok {
		return p, errors.New("use a display name of up to 40 characters")
	}
	if p.Name != "" && Key(p.Name) == "" {
		return p, errors.New("use at least one letter or number in the display name")
	}
	// These would look like part of the page, or split a list of names.
	if strings.ContainsAny(p.Name, "()[]<>@,;") {
		return p, errors.New("leave brackets, commas and @ out of the display name")
	}
	if p.Pronouns, ok = plain(p.Pronouns, 40, false); !ok {
		return p, errors.New("use up to 40 characters for pronouns")
	}
	if p.Bio, ok = written(p.Bio, MaxBio); !ok {
		return p, fmt.Errorf("use up to %d characters for the bio", MaxBio)
	}
	var l []Contact
	for _, c := range p.Contacts {
		how, ok1 := plain(c.How, 60, false)
		detail, ok2 := plain(c.Detail, 500, true)
		switch {
		case !ok1:
			return p, errors.New("use up to 60 characters to name a way to reach you")
		case !ok2:
			return p, fmt.Errorf("use up to 500 characters for “%s”", how)
		case how == "" && detail == "":
			continue
		case how == "":
			return p, errors.New("say what each contact method is, such as Phone or Meeting point")
		case detail == "":
			return p, fmt.Errorf("fill in the details for “%s”, or clear it to remove it", how)
		}
		l = append(l, Contact{how, detail})
	}
	if len(l) > MaxContacts {
		return p, fmt.Errorf("add up to %d ways to reach you", MaxContacts)
	}
	p.Contacts = l
	return p, nil
}

func (s *Store) SetPicture(id, version string) error {
	return s.change(id, func(a *Account) error { a.Picture = version; return nil })
}

func (s *Store) SetProfile(id string, p Profile) error {
	p, err := p.Tidy()
	if err != nil {
		return err
	}
	return s.change(id, func(a *Account) error {
		if p.Name != "" {
			if o := s.byKey(Key(p.Name)); o != nil && o.ID != id {
				return errors.New("someone here already uses that name, or one very like it")
			}
		}
		a.Profile = p
		return nil
	})
}
