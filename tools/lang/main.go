// Command lang lists every text the site shows in web/lang/en.json, for
// translators. Run it after changing texts:
//
//	go run ./tools/lang
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"openoutpost/internal/lang"
	"openoutpost/internal/library"
)

type entry struct {
	Text  string `json:"text"`
	Where string `json:"where"`
}

var (
	list []entry
	have = map[string]bool{}
)

func add(where string, texts ...string) {
	for _, t := range texts {
		if !have[t] && (where == "units" || !odd.MatchString(t)) {
			have[t] = true
			list = append(list, entry{t, where})
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func main() {
	log.SetFlags(0)
	for _, f := range must(filepath.Glob("web/templates/*.html")) {
		add(filepath.Base(f), lang.InTemplate(string(must(os.ReadFile(f))))...)
	}
	for _, f := range append(must(filepath.Glob("web/static/*.js")), must(filepath.Glob("plugins/*/main.js"))...) {
		where := filepath.Base(f)
		if strings.HasPrefix(f, "plugins") {
			where = "plugin " + filepath.Base(filepath.Dir(f))
			var m struct{ Name, Description string }
			json.Unmarshal(must(os.ReadFile(filepath.Join(filepath.Dir(f), "plugin.json"))), &m)
			add(where, m.Name, m.Description)
		}
		add(where, must(lang.InScript(f, string(must(os.ReadFile(f)))))...)
	}
	add("editor help", lang.InTemplate(library.MarkdownHelp())...)
	add("plugins", must(lang.InScript("owner.js", string(must(os.ReadFile("internal/plugins/owner.js")))))...)
	add("units", "feet", "mile", "miles") // single words, which are left out otherwise
	for m := time.January; m <= time.December; m++ {
		add("dates", m.String(), m.String()[:3])
	}
	for d := time.Sunday; d <= time.Saturday; d++ {
		add("dates", d.String(), d.String()[:3])
	}
	for _, dir := range []string{"server", "accounts", "store", "carry", "plugins", "library", "content", "link", "certs", "picture", "tiles", "backup", "meshcore", "line", "serial", "sound", "host", "card"} {
		files, _ := filepath.Glob("internal/" + dir + "/*.go")
		for _, f := range files {
			if b := filepath.Base(f); !strings.HasSuffix(b, "_test.go") && b != "demo.go" && b != "export.go" && (dir != "host" || b != "install.go" && b != "adopt.go" && b != "countries.go") {
				inGo(f)
			}
		}
	}
	var b bytes.Buffer
	b.WriteString("[\n")
	for i, x := range list {
		var l bytes.Buffer
		e := json.NewEncoder(&l)
		e.SetEscapeHTML(false)
		e.Encode(x)
		b.Write(bytes.TrimSpace(l.Bytes()))
		if i < len(list)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("]\n")
	if len(os.Args) > 1 && os.Args[1] == "-check" {
		if !bytes.Equal(b.Bytes(), must(os.ReadFile("web/lang/en.json"))) {
			log.Fatal("web/lang/en.json is out of date. Run: go run ./tools/lang")
		}
		return
	}
	if err := os.WriteFile("web/lang/en.json", b.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	words := 0
	for _, x := range list {
		words += len(strings.Fields(x.Text))
	}
	fmt.Println(len(list), "texts,", words, "words")
}

// Texts for programs, which stay as they are.
var odd = regexp.MustCompile(`^\.?[a-z]{2,4}$|^[A-Z-]+[:;]|^noopener|^BEGIN|^END|^VCAL|^\.[a-zA-Z]`)

var (
	verb   = regexp.MustCompile(`%[-+#0-9.]*[a-zA-Z]`)
	spoken = regexp.MustCompile(`^([A-Z][a-z’']+$|[^/#.]*\pL[\pL’']*[,.:;]? .*\pL{2})`)
	code   = regexp.MustCompile(`["<>{}\\=]|^(GET|POST|PRAGMA|SELECT|default-src|public,|max-age) ?|; |^\S+ \S+/|application/`)
)

func inGo(f string) {
	t := must(parser.ParseFile(token.NewFileSet(), f, nil, 0))
	where := filepath.Base(filepath.Dir(f)) + "/" + filepath.Base(f)
	ast.Inspect(t, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.Field:
			ast.Inspect(n.Type, func(ast.Node) bool { return true })
			return false
		case *ast.CallExpr:
			if s, ok := n.Fun.(*ast.SelectorExpr); ok {
				if x, ok := s.X.(*ast.Ident); ok && (x.Name == "log" || x.Name == "regexp" || s.Sel.Name == "HandleFunc") {
					return false
				}
			}
			if x, ok := n.Fun.(*ast.Ident); ok && (x.Name == "panic" || x.Name == "warn") {
				return false
			}
		case *ast.BinaryExpr:
			if n.Op != token.ADD {
				return n.Op == token.LAND || n.Op == token.LOR
			}
			if s, ok := chain(n); ok {
				keep(where, s)
				ast.Inspect(n, func(x ast.Node) bool {
					if c, ok := x.(*ast.CallExpr); ok {
						for _, a := range c.Args {
							if l, ok := a.(*ast.BasicLit); ok && l.Kind == token.STRING {
								s, _ := strconv.Unquote(l.Value)
								keep(where, s)
							}
						}
					}
					return true
				})
				return false
			}
		case *ast.CaseClause:
			for _, s := range n.Body {
				ast.Inspect(s, func(ast.Node) bool { return false })
			}
		case *ast.BasicLit:
			if n.Kind == token.STRING {
				s, _ := strconv.Unquote(n.Value)
				keep(where, s)
			}
		}
		return true
	})
}

// chain reads "a" + x + "b" as one text.
func chain(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			a, x := chain(e.X)
			b, y := chain(e.Y)
			return a + b, x || y
		}
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, _ := strconv.Unquote(e.Value)
			return s, true
		}
	}
	return "%s", false
}

func keep(where, s string) {
	if slices.Contains([]string{"GET", "POST"}, s) || !spoken.MatchString(s) || code.MatchString(s) {
		return
	}
	n := 0
	s = verb.ReplaceAllStringFunc(s, func(string) string { n++; return "{" + strconv.Itoa(n) + "}" })
	add(where, strings.TrimSpace(s))
}
