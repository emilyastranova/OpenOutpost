// Package lang shows the site in other languages.
//
// The English text is the key. Text is looked for where it is written, in the
// source of templates and scripts, and replaced before they run. What visitors
// write never passes through here, so it is never changed by accident.
// docs/TRANSLATING.md is the guide for translators.
package lang

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Language is one translation. A nil Language is English.
type Language struct {
	Code   string            `json:"-"`
	Name   string            `json:"name"`             // in the language itself
	Status string            `json:"status,omitempty"` // shown to readers, such as that nobody has checked it
	Texts  map[string]string `json:"texts"`

	once     sync.Once
	patterns []pattern
	memo     sync.Map // of HTML from plugins
}

var validCode = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})?$`)

// Read parses one language file, such as es.json.
func Read(name string, b []byte) (*Language, error) {
	l := &Language{Code: strings.TrimSuffix(path.Base(name), ".json")}
	if !validCode.MatchString(l.Code) || l.Code == "en" {
		return nil, fmt.Errorf("%s: name the file after the language, such as es.json or pt-BR.json", name)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields() // such as a text outside of "texts"
	if err := d.Decode(l); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if l.Name == "" {
		return nil, fmt.Errorf("%s: it needs a name", name)
	}
	for k, v := range l.Texts {
		if v == "" {
			delete(l.Texts, k)
		} else if err := Check(k, v); err != nil {
			return nil, fmt.Errorf("%s: %q: %w", name, k, err)
		}
	}
	return l, nil
}

// Load reads all languages in a folder. Files with a mistake are left out and
// reported, so that one of them does not keep an outpost from starting.
func Load(dir fs.FS) (out []*Language, problems []error) {
	files, _ := fs.Glob(dir, "*.json")
	for _, f := range files {
		if f == "en.json" {
			continue
		}
		b, err := fs.ReadFile(dir, f)
		if err == nil {
			var l *Language
			if l, err = Read(f, b); err == nil {
				out = append(out, l)
				continue
			}
		}
		problems = append(problems, err)
	}
	return
}

// Merge adds b to a. What b says counts.
func Merge(a, b []*Language) []*Language {
	out := slices.Clone(a)
	for _, x := range b {
		if i := slices.IndexFunc(out, func(l *Language) bool { return l.Code == x.Code }); i >= 0 {
			out[i] = out[i].With(x)
		} else {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b *Language) int { return strings.Compare(a.Code, b.Code) })
	return out
}

// With returns l with the texts of x on top.
func (l *Language) With(x *Language) *Language {
	n := &Language{Code: l.Code, Name: l.Name, Status: l.Status, Texts: map[string]string{}}
	for _, y := range []*Language{l, x} {
		for k, v := range y.Texts {
			n.Texts[k] = v
		}
	}
	if x.Name != "" {
		n.Name, n.Status = x.Name, x.Status
	}
	return n
}

var (
	place  = regexp.MustCompile(`\{\d+\}`)
	letter = regexp.MustCompile(`\pL\pL`)
)

// Check finds mistakes that would break a page.
func Check(key, text string) error {
	a, b := place.FindAllString(key, -1), place.FindAllString(text, -1)
	slices.Sort(a)
	slices.Sort(b)
	if !slices.Equal(a, b) {
		return fmt.Errorf("the translation must have the same numbers in braces: %s", strings.Join(a, " "))
	}
	if strings.ContainsAny(text, "<>`\\") || strings.Contains(text, "{{") || strings.ContainsFunc(text, unicode.IsControl) {
		return errors.New("the translation cannot have < > ` \\ or line breaks")
	}
	if strings.Contains(text, `"`) {
		return errors.New("use typographic quotation marks, such as “ ” or « »")
	}
	if strings.Count(key, "|") != strings.Count(text, "|") {
		return errors.New("write one form, a |, and the other form")
	}
	return nil
}

func natural(s string) bool { return letter.MatchString(place.ReplaceAllString(s, "")) }

func squeeze(s string) string { return strings.Join(strings.Fields(s), " ") }

// Text translates something the program says, such as an error. It may have
// values filled in. What is unknown stays as it is.
func (l *Language) Text(s string) string {
	if l == nil || s == "" {
		return s
	}
	if t, ok := l.exact(s); ok {
		return t
	}
	l.once.Do(l.compile)
	for _, v := range variants(s) {
		for _, p := range l.patterns {
			if m := p.re.FindStringSubmatch(v.text); m != nil {
				return v.back(place.ReplaceAllStringFunc(p.to, func(n string) string {
					x := m[p.at[n]]
					if t, ok := l.exact(x); ok && strings.Contains(x, " ") {
						return t
					}
					return x
				}))
			}
		}
	}
	return s
}

func (l *Language) exact(s string) (string, bool) {
	for _, v := range variants(s) {
		if t := l.Texts[v.text]; t != "" {
			return v.back(t), true
		}
	}
	return "", false
}

type variant struct {
	text string
	back func(string) string
}

// variants undoes what is done to errors to show them as a sentence.
func variants(s string) []variant {
	same := func(t string) string { return t }
	out := []variant{{s, same}}
	if r, n := utf8.DecodeRuneInString(s); unicode.IsUpper(r) {
		out = append(out, variant{string(unicode.ToLower(r)) + s[n:], upper})
	}
	if t, ok := strings.CutSuffix(s, "."); ok {
		for _, v := range out {
			b := v.back
			out = append(out, variant{strings.TrimSuffix(v.text, "."), func(t string) string { return b(t) + "." }})
		}
		_ = t
	}
	return out
}

func upper(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

type pattern struct {
	re *regexp.Regexp
	at map[string]int
	to string
}

func (l *Language) compile() {
	var keys []string
	for k := range l.Texts {
		if place.MatchString(k) && len(place.ReplaceAllString(k, "")) >= 6 {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b string) int { // the most telling first
		if d := len(place.ReplaceAllString(b, "")) - len(place.ReplaceAllString(a, "")); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	for _, k := range keys {
		p := pattern{at: map[string]int{}, to: l.Texts[k]}
		var re strings.Builder
		at := 0
		for i, x := range place.FindAllStringIndex(k, -1) {
			re.WriteString(regexp.QuoteMeta(k[at:x[0]]) + "(.*?)")
			p.at[k[x[0]:x[1]]] = i + 1
			at = x[1]
		}
		p.re = regexp.MustCompile(`(?s)^` + re.String() + regexp.QuoteMeta(k[at:]) + `$`)
		l.patterns = append(l.patterns, p)
	}
}

// Count picks one of two forms, such as "reply|replies".
func (l *Language) Count(n, one, many string) string {
	if l != nil {
		if t := l.Texts[one+"|"+many]; t != "" {
			one, many, _ = strings.Cut(t, "|")
		}
	}
	if n == "1" {
		return "1 " + one
	}
	return n + " " + many
}

// HTML translates a piece of a page that a plugin wrote in its code.
func (l *Language) HTML(s string) string {
	if l == nil || s == "" {
		return s
	}
	if t, ok := l.memo.Load(s); ok {
		return t.(string)
	}
	t := Markup(s, l.find)
	l.memo.Store(s, t)
	return t
}

func (l *Language) find(key string) string { return l.Texts[key] }

// Pick chooses from what a browser asks for in Accept-Language. It returns nil
// for English.
func Pick(have []*Language, accept string) *Language {
	type want struct {
		code string
		q    float64
	}
	var wants []want
	for _, x := range strings.Split(clip(accept), ",") {
		code, rest, _ := strings.Cut(strings.TrimSpace(x), ";")
		w := want{strings.ToLower(strings.TrimSpace(code)), 1}
		if q, ok := strings.CutPrefix(strings.TrimSpace(rest), "q="); ok {
			fmt.Sscanf(q, "%g", &w.q)
		}
		if w.code != "" && w.q > 0 {
			wants = append(wants, w)
		}
	}
	slices.SortStableFunc(wants, func(a, b want) int {
		switch {
		case a.q > b.q:
			return -1
		case a.q < b.q:
			return 1
		}
		return 0
	})
	for _, w := range wants {
		base, _, _ := strings.Cut(w.code, "-")
		if base == "en" {
			return nil
		}
		var near *Language
		for _, l := range have {
			c := strings.ToLower(l.Code)
			if c == w.code {
				return l
			}
			if b, _, _ := strings.Cut(c, "-"); b == base && near == nil {
				near = l
			}
		}
		if near != nil {
			return near
		}
	}
	return nil
}

func clip(s string) string { return s[:min(len(s), 500)] }
