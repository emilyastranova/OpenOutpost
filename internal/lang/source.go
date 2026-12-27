package lang

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/file"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
)

// find returns the translation of a text, or "" to leave it. The functions
// here call it for every text, so it can also be used to collect them.
type find = func(key string) string

type kind int

const (
	text   kind = iota
	inline      // a complete tag that can sit in a sentence, or a value
	end         // everything else ends a sentence
)

type piece struct {
	kind kind
	s    string
	tag  string // for inline tags: "a", or "/a"
}

var tags = regexp.MustCompile(`^</?([a-zA-Z][a-zA-Z0-9]*)`)

var flows = []string{"a", "strong", "em", "b", "i", "code", "kbd"}

// Template translates the source of a page.
func Template(src string, f find) string { return markup(src, f, true) }

// Markup translates a piece of HTML, which may start or stop inside a tag.
func Markup(src string, f find) string { return markup(src, f, false) }

func markup(src string, f find, actions bool) string {
	var out strings.Builder
	var run []piece
	flush := func() { out.WriteString(sentence(run, f)); run = run[:0] }
	rest := src
	if !actions { // it may start inside a tag
		gt, lt := strings.IndexByte(rest, '>'), strings.IndexByte(rest, '<')
		if gt >= 0 && (lt < 0 || gt < lt) && strings.ContainsAny(rest[:gt+1], `"=`) || gt == 0 {
			out.WriteString(attributes(rest[:gt+1], f, false))
			rest = rest[gt+1:]
		} else if gt < 0 && lt < 0 && strings.Contains(rest, `="`) {
			return attributes(rest, f, false)
		}
	}
	for rest != "" {
		switch {
		case actions && strings.HasPrefix(rest, "{{"):
			i := strings.Index(rest, "}}") + 2
			a := rest[:i]
			rest = rest[i:]
			if value(a) {
				run = append(run, piece{inline, action(a, f), ""})
			} else {
				flush()
				out.WriteString(action(a, f))
			}
		case rest[0] == '<':
			i := tagEnd(rest, actions)
			if i < 0 {
				flush()
				out.WriteString(attributes(rest, f, actions))
				return out.String()
			}
			t := rest[:i]
			rest = rest[i:]
			m := tags.FindStringSubmatch(t)
			if m != nil && slices.Contains(flows, m[1]) {
				n := m[1]
				if t[1] == '/' {
					n = "/" + n
				}
				run = append(run, piece{inline, attributes(t, f, actions), n})
			} else {
				flush()
				out.WriteString(attributes(t, f, actions))
				if m != nil && (m[1] == "script" || m[1] == "style" || m[1] == "svg" || m[1] == "pre") && t[1] != '/' {
					if j := strings.Index(rest, "</"+m[1]); j >= 0 {
						out.WriteString(rest[:j])
						rest = rest[j:]
					}
				}
			}
		default:
			i := strings.IndexByte(rest, '<')
			if j := strings.Index(rest, "{{"); actions && j >= 0 && (i < 0 || j < i) {
				i = j
			}
			if i < 0 {
				i = len(rest)
			}
			run = append(run, piece{text, rest[:i], ""})
			rest = rest[i:]
		}
	}
	flush()
	return out.String()
}

// tagEnd finds the end of a tag, past actions and quoted values.
func tagEnd(s string, actions bool) int {
	quoted := false
	for i := 0; i < len(s); i++ {
		switch {
		case actions && strings.HasPrefix(s[i:], "{{"):
			j := strings.Index(s[i:], "}}")
			if j < 0 {
				return -1
			}
			i += j + 1
		case s[i] == '"':
			quoted = !quoted
		case s[i] == '>' && !quoted:
			return i + 1
		}
	}
	return -1
}

var keyword = regexp.MustCompile(`^\{\{-?\s*(if|else|end|range|with|template|define|block|break|continue|/\*|\$\w+\s*:?=)`)

// value reports whether an action prints something short.
func value(a string) bool { return !keyword.MatchString(a) && !strings.Contains(a, "mdhelp") }

// sentence translates texts with the values and tags between them.
func sentence(run []piece, f find) string {
	var before, after string
	all := func(p []piece) string {
		var b strings.Builder
		for _, x := range p {
			b.WriteString(x.s)
		}
		return b.String()
	}
	blank := func(p piece) bool { return p.kind == text && strings.TrimSpace(p.s) == "" }
	for len(run) > 0 {
		first, last := run[0], run[len(run)-1]
		switch closer := match(run, 0); {
		case blank(first), first.tag != "" && closer < 0, first.tag != "" && onlyTag(run[1:closer]):
			before += first.s
			run = run[1:]
			if first.tag != "" && closer > 0 { // a link without words stays outside
				before += all(run[:closer])
				run = run[closer:]
			}
		case blank(last), strings.HasPrefix(last.tag, "/") && !matched(run, len(run)-1), last.tag != "" && !strings.HasPrefix(last.tag, "/"):
			after = last.s + after
			run = run[:len(run)-1]
		case first.tag != "" && closer == len(run)-1:
			before, after = before+first.s, last.s+after
			run = run[1 : len(run)-1]
		default:
			var key strings.Builder
			n := 0
			values := map[string]string{}
			for _, p := range run {
				if p.kind == text {
					key.WriteString(p.s)
					continue
				}
				n++
				k := "{" + strconv.Itoa(n) + "}"
				values[k] = p.s
				key.WriteString(k)
			}
			raw := key.String()
			k := squeeze(raw)
			if !natural(k) {
				return before + all(run) + after
			}
			t := f(k)
			if t == "" {
				return before + all(run) + after
			}
			lead := raw[:len(raw)-len(strings.TrimLeft(raw, " \n\t"))]
			trail := raw[len(strings.TrimRight(raw, " \n\t")):]
			return before + lead + place.ReplaceAllStringFunc(t, func(x string) string { return values[x] }) + trail + after
		}
	}
	return before + after
}

func onlyTag(p []piece) bool {
	for _, x := range p {
		if x.tag == "" && strings.TrimSpace(x.s) != "" {
			return false
		}
	}
	return true
}

// match finds where the tag at i closes, or -1.
func match(run []piece, i int) int {
	t, deep := run[i].tag, 0
	if t == "" || t[0] == '/' {
		return -1
	}
	for j := i + 1; j < len(run); j++ {
		if run[j].tag == t {
			deep++
		} else if run[j].tag == "/"+t {
			if deep == 0 {
				return j
			}
			deep--
		}
	}
	return -1
}

func matched(run []piece, j int) bool {
	for i := range run[:j] {
		if match(run, i) == j {
			return true
		}
	}
	return false
}

var attribute = regexp.MustCompile(`\b(title|alt|aria-label|placeholder|data-ask|data-label|label)="([^"{}<>]*)"`)

func attributes(t string, f find, actions bool) string {
	t = attribute.ReplaceAllStringFunc(t, func(a string) string {
		m := attribute.FindStringSubmatch(a)
		if k := squeeze(m[2]); natural(k) {
			if x := f(k); x != "" {
				return m[1] + `="` + x + `"`
			}
		}
		return a
	})
	if actions {
		t = regexp.MustCompile(`(?s)\{\{.*?\}\}`).ReplaceAllStringFunc(t, func(a string) string { return action(a, f) })
	}
	return t
}

var (
	quotedText = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)
	counted    = regexp.MustCompile(`(count [^"]*)"([^"]*)" "([^"]*)"`)
	worded     = regexp.MustCompile(`^(\p{Lu}[\pL’']+[.…]?$|[\pL’']+[,:]? .*\pL)`)
)

// action translates the texts inside {{ }}.
func action(a string, f find) string {
	if strings.HasPrefix(a, "{{/*") {
		return a
	}
	a = counted.ReplaceAllStringFunc(a, func(c string) string {
		m := counted.FindStringSubmatch(c)
		if one, many, ok := strings.Cut(f(m[2]+"|"+m[3]), "|"); ok {
			return m[1] + strconv.Quote(one) + " " + strconv.Quote(many)
		}
		return c
	})
	if strings.Contains(a, "{{count ") || strings.Contains(a, "(count ") || strings.Contains(a, "{{define ") || strings.Contains(a, "{{block ") {
		return a
	}
	return quotedText.ReplaceAllStringFunc(a, func(q string) string {
		s, err := strconv.Unquote(q)
		if err != nil || !worded.MatchString(s) {
			return q
		}
		if t := f(s); t != "" {
			return strconv.Quote(t)
		}
		return q
	})
}

// literal is a text in a script.
type literal struct {
	from, to int
	value    string
	early    bool // outside of every function, so it is read only once
	option   bool // given to outpost.page and the like, so it is not stored
	asked    bool // given to outpost.t already
}

// literals finds the texts of a script that may be shown. Names of fields and
// what is only compared are left alone.
func literals(name, src string) ([]literal, error) {
	prog, err := parser.ParseFile(nil, name, src, 0)
	if err != nil {
		return nil, err
	}
	var out []literal
	seen := map[uintptr]bool{}
	asking, option := false, false
	var walk func(v reflect.Value, deep int)
	walk = func(v reflect.Value, deep int) {
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem(), deep)
			}
			return
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i), deep)
			}
			return
		case reflect.Pointer:
			if v.IsNil() || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
		case reflect.Struct:
		default:
			return
		}
		if v.Kind() == reflect.Pointer {
			switch n := v.Interface().(type) {
			case *file.File:
				return
			case *ast.StringLiteral:
				from := int(n.Idx) - 1
				out = append(out, literal{from, from + len(n.Literal), n.Value.String(), deep == 0, option, asking})
				return
			case *ast.CallExpression:
				if x, ok := n.Callee.(*ast.Identifier); ok && slices.Contains(coded, x.Name.String()) {
					return
				}
				if d, ok := n.Callee.(*ast.DotExpression); ok && slices.Contains(coded, d.Identifier.Name.String()) {
					walk(reflect.ValueOf(n.Callee), deep)
					return
				}
				if d, ok := n.Callee.(*ast.DotExpression); ok && deep == 0 {
					if x, ok := d.Left.(*ast.Identifier); ok && x.Name == "outpost" && !asks(d) {
						option = true
						walk(reflect.ValueOf(n.ArgumentList), deep)
						option = false
						return
					}
				}
				if asks(n.Callee) {
					asking = true
					walk(reflect.ValueOf(n.ArgumentList), deep)
					asking = false
					return
				}
			case *ast.AssignExpression:
				if d, ok := n.Left.(*ast.DotExpression); ok && slices.Contains([]string{"className", "id", "href", "src", "type", "name", "rel", "cssText"}, d.Identifier.Name.String()) {
					return
				}
			case *ast.PropertyKeyed:
				if n.Computed {
					walk(reflect.ValueOf(n.Key), deep)
				}
				walk(reflect.ValueOf(n.Value), deep)
				return
			case *ast.BinaryExpression:
				switch n.Operator {
				case token.EQUAL, token.NOT_EQUAL, token.STRICT_EQUAL, token.STRICT_NOT_EQUAL, token.IN, token.INSTANCEOF:
					return
				}
			case *ast.CaseStatement:
				walk(reflect.ValueOf(n.Consequent), deep)
				return
			case *ast.BracketExpression:
				walk(reflect.ValueOf(n.Left), deep)
				if _, ok := n.Member.(*ast.StringLiteral); !ok {
					walk(reflect.ValueOf(n.Member), deep)
				}
				return
			case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
				deep++
			}
			v = v.Elem()
			if v.Kind() != reflect.Struct {
				return
			}
		}
		for i := range v.NumField() {
			if n := v.Type().Field(i).Name; v.Type().Field(i).IsExported() && n != "DeclarationList" && n != "File" {
				walk(v.Field(i), deep)
			}
		}
	}
	walk(reflect.ValueOf(prog), 0)
	slices.SortFunc(out, func(a, b literal) int { return a.from - b.from })
	return slices.CompactFunc(out, func(a, b literal) bool { return a.from == b.from }), nil
}

// What these functions are given is for the program.
var coded = []string{"createEvent", "initEvent", "querySelector", "querySelectorAll", "closest", "matches", "getAttribute", "hasAttribute", "removeAttribute", "getElementById", "createElement", "getItem", "setItem",
	"bytes", "sha256", "hmac"} // these sign and prove things, so a changed word breaks them

// asks recognises outpost.t("...") and its usual short name, T("...").
func asks(e ast.Expression) bool {
	switch e := e.(type) {
	case *ast.Identifier:
		return e.Name == "T"
	case *ast.DotExpression:
		x, ok := e.Left.(*ast.Identifier)
		return ok && x.Name == "outpost" && e.Identifier.Name == "t"
	}
	return false
}

var spoken = regexp.MustCompile(`[<>]|\pL[\pL’']*[,.:;!?]? |^[\s(]*\p{Lu}\pL+|(title|alt|aria-label|placeholder)="|^[ ,.]+\pL{2}|\pL{2}[ :.]+$|^ \pL{2,} $`)

// shown leaves out names, addresses and selectors.
func shown(s string) bool {
	return spoken.MatchString(s) && !strings.HasPrefix(s, "use strict") && letter.MatchString(s) || s == "optional"
}

// Script translates the texts in a script for browsers.
func Script(name, src string, f find) (string, error) {
	return rewrite(name, src, func(l literal) string {
		t := Markup(l.value, f)
		if t == l.value {
			return ""
		}
		return quote(t)
	})
}

// Plugin has a plugin ask for each text when it is needed, as different
// visitors can use different languages. A text that is also in a list outside
// of the functions can be something it stores, such as a category. That has to
// stay the same in all languages, so the plugin translates it where it shows it.
func Plugin(name, src string) (string, error) {
	list, err := literals(name, src)
	if err != nil {
		return "", err
	}
	stored := map[string]bool{}
	for _, l := range list {
		if l.early && !l.option {
			stored[l.value] = true
		}
	}
	return rewrite(name, src, func(l literal) string {
		if l.early || stored[l.value] || !hasText(l.value) {
			return ""
		}
		return "outpost.t(" + quote(l.value) + ")"
	})
}

func hasText(s string) (yes bool) {
	Markup(s, func(string) string { yes = true; return "" })
	return
}

func rewrite(name, src string, f func(literal) string) (string, error) {
	list, err := literals(name, src)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	at := 0
	for _, l := range list {
		if !shown(l.value) || l.asked || l.from < at {
			continue
		}
		if l.to > len(src) || src[l.from] != '"' && src[l.from] != '\'' {
			return "", fmt.Errorf("%s: a text is not where it should be", name)
		}
		if t := f(l); t != "" {
			out.WriteString(src[at:l.from] + t)
			at = l.to
		}
	}
	return out.String() + src[at:], nil
}

// quote writes a text for a script.
func quote(s string) string {
	q := strconv.QuoteToGraphic(s)
	return strings.NewReplacer(`\a`, `\x07`, "\u2028", `\u2028`, "\u2029", `\u2029`, `\U`, `\U`).Replace(q)
}

// InTemplate, InScript and InPlugin list the texts that can be translated.
func InTemplate(src string) (out []string) {
	Template(src, func(k string) string { out = append(out, k); return "" })
	return
}

func InScript(name, src string) (out []string, err error) {
	list, err := literals(name, src)
	for _, l := range list {
		if l.asked || shown(l.value) {
			Markup(l.value, func(k string) string { out = append(out, k); return "" })
		}
	}
	return
}
