package server

import (
	"io"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/zim"
)

// Some archives are a shelf of PDFs. Their front page has no list of them,
// only a script (Nautilus) that makes one from database.js. Such scripts do
// not run here, so the list is made from the same file.

type shelfDoc struct {
	Title, About, Author string
	Files                []string
}

const mostDocuments = 8 << 20

var (
	documentList = regexp.MustCompile(`(?is)<ul[^>]*\sid="doc-list"[^>]*>.*?</ul>`)
	documentRest = regexp.MustCompile(`(?is)<p>\s*No result for this search request\.?\s*</p>|<span[^>]*>\s*Loading…\s*</span>|<div[^>]*>\s*Loading…\s*</div>|<a\s[^>]*href="#"[^>]*>.*?</a>`)
	shelfLists   sync.Map // archive name to shelfOf
)

type shelfOf struct {
	changed time.Time
	docs    []shelfDoc
	page    zim.Entry
}

// documentsIn lists the documents of an archive that is a shelf of them, and
// gives its front page. Other archives have none.
func documentsIn(z library.Archive) ([]shelfDoc, zim.Entry) {
	if v, ok := shelfLists.Load(z.Name); ok && v.(shelfOf).changed.Equal(z.Zim.ModTime()) {
		return v.(shelfOf).docs, v.(shelfOf).page
	}
	s := shelfOf{changed: z.Zim.ModTime()}
	if e, err := z.Zim.Main(); err == nil {
		if e, err = z.Zim.Resolve(e); err == nil && e.IsHTML() {
			s.page = e
			if f, err := z.Zim.Find(e.NS, path.Join(path.Dir(e.URL), "database.js")); err == nil {
				if f, err = z.Zim.Resolve(f); err == nil {
					if rd, err := z.Zim.Content(f); err == nil {
						if b, err := io.ReadAll(io.LimitReader(rd, mostDocuments)); err == nil {
							s.docs = parseDocuments(string(b))
						}
					}
				}
			}
		}
	}
	shelfLists.Store(z.Name, s)
	return s.docs, s.page
}

// withDocuments puts the list of documents where the script would.
func withDocuments(z library.Archive, page string) string {
	if !documentList.MatchString(page) {
		return page
	}
	docs, _ := documentsIn(z)
	if len(docs) == 0 {
		return page
	}
	var b strings.Builder
	b.WriteString("<ul>")
	for _, d := range docs {
		b.WriteString("<li><p>")
		if len(d.Files) == 1 {
			b.WriteString(`<a href="` + d.link(0) + `">` + clean.Escape(d.Title) + "</a>")
		} else {
			b.WriteString("<strong>" + clean.Escape(d.Title) + "</strong>")
		}
		b.WriteString("</p>")
		if d.About != "" {
			b.WriteString("<p>" + clean.Escape(d.About) + "</p>")
		}
		if d.Author != "" {
			b.WriteString("<p><small>" + clean.Escape(d.Author) + "</small></p>")
		}
		if len(d.Files) > 1 {
			b.WriteString("<ul>")
			for i, f := range d.Files {
				b.WriteString(`<li><a href="` + d.link(i) + `">` + clean.Escape(path.Base(f)) + "</a></li>")
			}
			b.WriteString("</ul>")
		}
		b.WriteString("</li>")
	}
	b.WriteString("</ul>")
	list := b.String()
	page = documentRest.ReplaceAllString(page, "")
	return documentList.ReplaceAllStringFunc(page, func(string) string { return list })
}

// link gives the address of a file from the front page.
func (d shelfDoc) link(i int) string {
	return clean.Escape((&url.URL{Path: "files/" + d.Files[i]}).EscapedPath())
}

// findDocuments looks for words in the names and descriptions of documents.
func findDocuments(z library.Archive, q string, limit int) []hit {
	docs, page := documentsIn(z)
	words := strings.Fields(strings.ToLower(q))
	var out []hit
	for _, d := range docs {
		if len(out) == limit {
			break
		}
		if library.Score(strings.ToLower(d.Title+"\n"+d.About+"\n"+d.Author), len(d.Title), words) <= 0 {
			continue
		}
		to := readURL("/read/", z.Name, page)
		if len(d.Files) == 1 {
			f := page
			f.URL = path.Join(path.Dir(page.URL), "files", d.Files[0])
			to = readURL("/zim/", z.Name, f)
		}
		out = append(out, hit{Title: d.Title, URL: to, Snippet: d.About, In: z.Title, Prov: z.Prov})
	}
	return out
}

// parseDocuments reads "var DATABASE = [{...}, ...]". Its strings may have
// either kind of quote, which JSON does not allow.
func parseDocuments(s string) []shelfDoc {
	i := strings.Index(s, "[")
	if i < 0 {
		return nil
	}
	p := literal{s: s[i:]}
	list, _ := p.value(0).([]any)
	if p.bad {
		return nil
	}
	var out []shelfDoc
	for _, x := range list {
		m, _ := x.(map[string]any)
		text := func(k string) string { t, _ := m[k].(string); return strings.TrimSpace(t) }
		d := shelfDoc{Title: text("ti"), About: text("dsc"), Author: text("aut")}
		files, _ := m["fp"].([]any)
		for _, f := range files {
			if n, _ := f.(string); n != "" {
				d.Files = append(d.Files, n)
			}
		}
		if len(d.Files) == 0 {
			continue
		}
		if d.Title == "" {
			d.Title = path.Base(d.Files[0])
		}
		out = append(out, d)
	}
	return out
}

// literal reads the plain values of JavaScript: lists, objects, strings and
// words such as null. Nothing is run.
type literal struct {
	s   string
	i   int
	bad bool
}

func (p *literal) next() byte {
	for p.i < len(p.s) && strings.IndexByte(" \t\r\n,", p.s[p.i]) >= 0 {
		p.i++
	}
	if p.i >= len(p.s) {
		p.bad = true
		return 0
	}
	return p.s[p.i]
}

func (p *literal) value(depth int) any {
	if depth > 8 {
		p.bad = true
	}
	c := p.next()
	switch {
	case p.bad:
		return nil
	case c == '[':
		p.i++
		var l []any
		for !p.bad {
			if p.next() == ']' {
				p.i++
				return l
			}
			l = append(l, p.value(depth+1))
		}
	case c == '{':
		p.i++
		m := map[string]any{}
		for !p.bad {
			if p.next() == '}' {
				p.i++
				return m
			}
			k, _ := p.value(depth + 1).(string)
			if p.next() != ':' {
				p.bad = true
				return nil
			}
			p.i++
			m[k] = p.value(depth + 1)
		}
	case c == '\'' || c == '"':
		return p.text(c)
	default:
		n := strings.IndexAny(p.s[p.i:], ",:]} \t\r\n")
		if n <= 0 {
			p.bad = true
			return nil
		}
		w := p.s[p.i : p.i+n]
		p.i += n
		if w == "null" || w == "None" {
			return nil
		}
		return w
	}
	return nil
}

func (p *literal) text(quote byte) string {
	var b strings.Builder
	for p.i++; p.i < len(p.s); p.i++ {
		c := p.s[p.i]
		if c == quote {
			p.i++
			return b.String()
		}
		if c != '\\' || p.i+1 >= len(p.s) {
			b.WriteByte(c)
			continue
		}
		p.i++
		digits := 0
		switch c = p.s[p.i]; c {
		case 'n', 'r', 't':
			b.WriteByte(' ')
		case 'u':
			digits = 4
		case 'x':
			digits = 2
		default:
			b.WriteByte(c)
		}
		if digits > 0 && p.i+digits < len(p.s) {
			if n, err := strconv.ParseUint(p.s[p.i+1:p.i+1+digits], 16, 32); err == nil {
				b.WriteRune(rune(n))
			}
			p.i += digits
		}
	}
	p.bad = true
	return ""
}
