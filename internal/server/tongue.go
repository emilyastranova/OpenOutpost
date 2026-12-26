package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"openoutpost/internal/lang"
	"openoutpost/internal/library"
	"openoutpost/web"
)

// A tongue is the site in one language: its pages and scripts. Those in
// another language than English are made when someone first asks for them.
type tongue struct {
	*lang.Language // nil for English
	v              string
	once           sync.Once
	pages          map[string]*template.Template
	assets         map[string]asset
	err            error
}

// languages are those that visitors can choose, besides English.
func (s *Server) loadLanguages() {
	sub, _ := fs.Sub(web.FS, "lang")
	list, problems := lang.Load(sub)
	// An operator can add or correct one without a new version of the program.
	own, more := lang.Load(os.DirFS(filepath.Join(s.opt.DataDir, "lang")))
	for _, err := range append(problems, more...) {
		log.Printf("language left out: %v", err)
	}
	s.english = &tongue{v: s.assetHash, pages: s.pages, assets: s.assets}
	s.english.once.Do(func() {})
	s.tongues = map[string]*tongue{}
	for _, l := range lang.Merge(list, own) {
		b, _ := json.Marshal(l.Texts)
		sum := sha256.Sum256(b)
		s.tongues[l.Code] = &tongue{Language: l, v: s.assetHash + "-" + l.Code + "-" + hex.EncodeToString(sum[:3])}
		s.langs = append(s.langs, l)
	}
}

func (t *tongue) code() string {
	if t == nil || t.Language == nil {
		return "en"
	}
	return t.Code
}

func (t *tongue) text(x string) string {
	if t == nil {
		return x
	}
	return t.Language.Text(x)
}

func (t *tongue) note() string {
	if t == nil || t.Language == nil {
		return ""
	}
	return t.Status
}

// language is what plugins are given.
func (t *tongue) language() *lang.Language {
	if t == nil {
		return nil
	}
	return t.Language
}

const langHeader = "X-Lang" // pages ask for copies to keep without cookies

type tongueKey struct{}

// speak finds the language for a request: what someone chose, or else what
// their browser asks for.
func (s *Server) speak(r *http.Request) *tongue {
	code := r.Header.Get(langHeader)
	if c, err := r.Cookie("lang"); code == "" && err == nil {
		code = c.Value
	}
	if t := s.tongues[code]; t != nil {
		return s.ready(t)
	}
	if code != "en" {
		if l := lang.Pick(s.langs, r.Header.Get("Accept-Language")); l != nil {
			return s.ready(s.tongues[l.Code])
		}
	}
	return s.english
}

func (s *Server) withTongue(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), tongueKey{}, s.speak(r)))
}

func tongueOf(r *http.Request) *tongue {
	t, _ := r.Context().Value(tongueKey{}).(*tongue)
	return t
}

func say(r *http.Request, x string) string { return tongueOf(r).text(x) }

// ready makes the pages and scripts of a language. If that fails, which only a
// mistake in this program can cause, visitors get English.
func (s *Server) ready(t *tongue) *tongue {
	t.once.Do(func() {
		if t.pages, t.err = parsePages(t.Language); t.err == nil {
			t.assets, t.err = s.translateAssets(t)
		}
		if t.err != nil {
			log.Printf("language %s: %v", t.Code, t.err)
		}
	})
	if t.err != nil {
		return s.english
	}
	return t
}

func (s *Server) translateAssets(t *tongue) (map[string]asset, error) {
	out := maps.Clone(s.assets)
	for name, a := range out {
		if path.Ext(name) != ".js" && name != "round.html" {
			continue
		}
		b := bytes.ReplaceAll(a.raw, []byte(s.assetHash), []byte(t.v))
		if path.Ext(name) == ".js" {
			x, err := lang.Script(name, string(b), func(k string) string { return t.Texts[k] })
			if err != nil {
				return nil, err
			}
			b = []byte(x)
		}
		out[name] = asset{raw: b, gz: gz(b), ctype: a.ctype}
	}
	return out, nil
}

// assetFor finds a file in the language that its address names.
func (s *Server) assetFor(name, v string) (asset, bool) {
	t := s.english
	if _, rest, ok := strings.Cut(v, "-"); ok {
		if i := strings.LastIndexByte(rest, '-'); i > 0 {
			if x := s.tongues[rest[:i]]; x != nil {
				t = s.ready(x)
			}
		}
	}
	a, ok := t.assets[name]
	return a, ok
}

// parsePages reads the templates, in one language.
func parsePages(l *lang.Language) (map[string]*template.Template, error) {
	read := func(f string) (string, error) {
		b, err := fs.ReadFile(web.FS, f)
		if err != nil || l == nil {
			return string(b), err
		}
		return lang.Template(string(b), func(k string) string { return l.Texts[k] }), nil
	}
	fm := funcs
	if l != nil {
		fm = maps.Clone(funcs)
		fm["t"] = func(v any) string { return l.Text(fmt.Sprint(v)) }
		fm["count"] = func(v any, one, many string) string { return l.Count(fmt.Sprint(v), one, many) }
		fm["date"] = func(t int64) string { return inWords(l, funcs["date"].(func(int64) string)(t)) }
		fm["mdhelp"] = func() template.HTML { return template.HTML(l.HTML(library.MarkdownHelp())) }
	}
	files, err := fs.Glob(web.FS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	layout, err := read("templates/layout.html")
	if err != nil {
		return nil, err
	}
	base, err := template.New("layout.html").Funcs(fm).Parse(layout)
	if err != nil {
		return nil, err
	}
	pages := map[string]*template.Template{}
	for _, f := range files {
		name := strings.TrimSuffix(path.Base(f), ".html")
		if name == "layout" {
			continue
		}
		src, err := read(f)
		if err != nil {
			return nil, err
		}
		t, err := base.Clone()
		if err == nil {
			_, err = t.New(path.Base(f)).Parse(src)
		}
		if err != nil {
			return nil, err
		}
		pages[name] = t
	}
	return pages, nil
}

// inWords translates the names of months and days in a date.
func inWords(l *lang.Language, d string) string {
	if l == nil {
		return d
	}
	w := strings.Split(d, " ")
	for i, x := range w {
		if t := l.Texts[strings.TrimSuffix(x, ",")]; t != "" {
			w[i] = t
			if strings.HasSuffix(x, ",") {
				w[i] += ","
			}
		}
	}
	return strings.Join(w, " ")
}

type spoken struct {
	Code, Name string
	On         bool
}

// choices are for the foot of every page.
func (s *Server) choices(t *tongue) (out []spoken) {
	if len(s.langs) == 0 {
		return nil
	}
	out = append(out, spoken{"en", "English", t.code() == "en"})
	for _, l := range s.langs {
		out = append(out, spoken{l.Code, l.Name, t.code() == l.Code})
	}
	return
}
