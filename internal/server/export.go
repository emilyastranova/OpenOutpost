package server

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/store"
)

// provenanceLine says in one sentence where something came from. Exports carry
// it with every item, because a copy may be read far from this outpost.
func provenanceLine(p library.Provenance) string {
	switch p.Kind {
	case library.Source:
		s := "Backup copy"
		if p.Origin != "" {
			s += " of " + originText(p.Origin)
		}
		if p.Retrieved != "" {
			s += ", saved " + p.Retrieved
		}
		switch p.Integrity {
		case library.Verified:
			s += ". Matches its recorded checksum."
		case library.Changed:
			s += ". WARNING: this file has changed since it was backed up."
		default:
			s += "."
		}
		return s
	case library.Community:
		s := "Community contribution by " + p.Author
		switch p.Signature {
		case "vouched":
			s += ", signed with a key the operator recognises"
		case "signed":
			s += ", signed with a key nobody here has confirmed"
		}
		if p.Endorsed {
			return s + ". Endorsed by the outpost operator."
		}
		return s + ". Not checked by the operator."
	}
	return "Added by the outpost operator. No outside source recorded."
}

type part struct {
	Title string
	clean.Result
	Prov library.Provenance
}

func (s *Server) offline(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	d := map[string]any{"Packs": s.packs()}
	if s.opt.HTTPSPort != "" {
		d["Secure"] = "https://" + net.JoinHostPort(strings.Trim(host, "[]"), s.opt.HTTPSPort) + "/offline"
	}
	s.render(w, r, 200, "offline", "Take it with you", "offline", d)
}

func (s *Server) caCert(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		s.notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="outpost-ca.crt"`)
	w.Write(s.auth.DER())
}

func (s *Server) postPart(p post) part {
	c := p.content()
	for _, x := range s.db.List(func(i store.Item) bool { return i.Kind == store.Reply && i.Parent == p.ID && !i.Hidden }) {
		q := s.present(x)
		c.HTML += "<h4>Reply</h4><p><em>" + clean.Escape(provenanceLine(q.Prov)) + "</em></p>" + q.content().HTML
		c.Text += "\n\nReply [" + provenanceLine(q.Prov) + "]\n" + q.Text()
	}
	return part{p.Title, c, p.Prov}
}

// collect gathers what a download should contain.
func (s *Server) collect(what string) (string, []part) {
	kind, id, _ := strings.Cut(what, ":")
	var out []part
	switch kind {
	case "board":
		for _, p := range s.posts(false) {
			out = append(out, s.postPart(p))
		}
		return "Board", out
	case "community":
		for _, p := range s.communityPages() {
			out = append(out, part{p.Title, p.content(), p.Prov})
		}
		return "Community pages", out
	case "shelf":
		for _, d := range s.lib.Docs() {
			if d.Shelf == id && d.Kind == "page" {
				out = append(out, part{d.Title, s.docContent(d), d.Prov})
			}
		}
		return id, out
	case "doc":
		if d, ok := s.lib.Doc(id); ok && d.Kind == "page" {
			return d.Title, []part{{d.Title, s.docContent(d), d.Prov}}
		}
	case "page", "post":
		if it, ok := s.db.Get(id); ok && !it.Hidden && (it.Kind == store.Page || it.Kind == store.Post) {
			p := s.present(it)
			if it.Kind == store.Post {
				return p.Title, []part{s.postPart(p)}
			}
			return p.Title, []part{{p.Title, p.content(), p.Prov}}
		}
	case "zim":
		name, rest, _ := strings.Cut(id, "/")
		z, ok := s.lib.Archive(name)
		if !ok || len(rest) < 3 {
			break
		}
		e, err := z.Zim.Find(rest[0], rest[2:])
		if err != nil {
			break
		}
		if e, err = z.Zim.Resolve(e); err != nil || !e.IsHTML() {
			break
		}
		if c, err := articleContent(z, e); err == nil {
			return c.Title, []part{{c.Title, c, z.Prov}}
		}
	}
	return "", nil
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	title, parts := s.collect(r.URL.Query().Get("what"))
	if len(parts) == 0 {
		s.message(w, r, 404, "Nothing to download", "There is nothing in that collection yet.")
		return
	}
	for i := range parts {
		// Links and images would point back at an outpost that is out of reach.
		parts[i].HTML = clean.HTML(parts[i].HTML, func(tag, link string) string {
			if tag == "a" && (strings.HasPrefix(link, "http") || strings.HasPrefix(link, "mailto:")) {
				return link
			}
			return ""
		}).HTML
	}
	name := fileName(title)
	from := "Saved from " + s.config().Name + " on " + time.Now().Format("2 January 2006")
	var body []byte
	var ctype string
	switch r.URL.Query().Get("format") {
	case "txt":
		var b strings.Builder
		b.WriteString(title + "\n" + from + "\n")
		for _, p := range parts {
			b.WriteString("\n\n" + strings.Repeat("=", 40) + "\n" + p.Title + "\n[" + provenanceLine(p.Prov) + "]\n\n" + p.Text + "\n")
		}
		body, ctype, name = []byte(b.String()), "text/plain; charset=utf-8", name+".txt"
	case "epub":
		b, err := epub(title, s.config().Name, from, parts)
		if err != nil {
			s.message(w, r, 500, "The book could not be made", err.Error())
			return
		}
		body, ctype, name = b, "application/epub+zip", name+".epub"
	default:
		body, ctype, name = []byte(standalone(title, parts, from)), "text/html; charset=utf-8", name+".html"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Write(body)
}

func fileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, s)
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	s = strings.Trim(s[:min(len(s), 60)], "-")
	if s == "" {
		return "outpost"
	}
	return s
}

const bookCSS = `body{font-family:Georgia,serif;line-height:1.5;max-width:42em;margin:0 auto;padding:1em}
.prov{border-left:4px solid #000;padding-left:.7em;font-size:.9em}table{border-collapse:collapse}td,th{border:1px solid #777;padding:.3em}
pre{white-space:pre-wrap}section{margin-bottom:3em}`

func section(p part, tag string) string {
	return "<" + tag + ">" + clean.Escape(p.Title) + "</" + tag + `><p class="prov">` + clean.Escape(provenanceLine(p.Prov)) + "</p>" + p.HTML
}

// standalone builds one HTML file with no outside dependencies. It opens on
// any device with a browser, without installing anything.
func standalone(title string, parts []part, from string) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + clean.Escape(title) + "</title><style>" + bookCSS + "</style></head><body>")
	if len(parts) > 1 {
		b.WriteString("<h1>" + clean.Escape(title) + "</h1>")
	}
	if from != "" {
		b.WriteString("<p>" + clean.Escape(from) + "</p>")
	}
	if len(parts) > 1 {
		b.WriteString("<ol>")
		for i, p := range parts {
			fmt.Fprintf(&b, `<li><a href="#part-%d">%s</a></li>`, i, clean.Escape(p.Title))
		}
		b.WriteString("</ol>")
	}
	for i, p := range parts {
		fmt.Fprintf(&b, `<section id="part-%d">%s</section>`, i, section(p, "h2"))
	}
	b.WriteString("</body></html>")
	return b.String()
}

func epub(title, author, from string, parts []part) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	var failed error
	add := func(name, body string, method uint16) {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err == nil {
			_, err = w.Write([]byte(body))
		}
		if err != nil && failed == nil {
			failed = err
		}
	}
	const x = `<?xml version="1.0" encoding="utf-8"?>` + "\n"
	page := func(t, body string) string {
		return x + `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>` + clean.Escape(t) + `</title><link rel="stylesheet" type="text/css" href="book.css"/></head><body>` + body + "</body></html>"
	}
	add("mimetype", "application/epub+zip", zip.Store) // must be first and uncompressed
	add("META-INF/container.xml", x+`<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`, zip.Deflate)
	add("OEBPS/book.css", bookCSS, zip.Deflate)
	id := "urn:openoutpost:" + randomHex(12)
	var items, spine, ncx, nav strings.Builder
	for i, p := range parts {
		add(fmt.Sprintf("OEBPS/p%d.xhtml", i), page(p.Title, section(p, "h1")), zip.Deflate)
		fmt.Fprintf(&items, `<item id="p%d" href="p%d.xhtml" media-type="application/xhtml+xml"/>`, i, i)
		fmt.Fprintf(&spine, `<itemref idref="p%d"/>`, i)
		fmt.Fprintf(&ncx, `<navPoint id="n%d" playOrder="%d"><navLabel><text>%s</text></navLabel><content src="p%d.xhtml"/></navPoint>`, i, i+1, clean.Escape(p.Title), i)
		fmt.Fprintf(&nav, `<li><a href="p%d.xhtml">%s</a></li>`, i, clean.Escape(p.Title))
	}
	add("OEBPS/nav.xhtml", page(title, "<h1>"+clean.Escape(title)+"</h1><p>"+clean.Escape(from)+`</p><nav epub:type="toc"><ol>`+nav.String()+"</ol></nav>"), zip.Deflate)
	// Older readers use the NCX table of contents instead of nav.xhtml.
	add("OEBPS/toc.ncx", x+`<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1"><head><meta name="dtb:uid" content="`+id+`"/></head><docTitle><text>`+clean.Escape(title)+`</text></docTitle><navMap>`+ncx.String()+"</navMap></ncx>", zip.Deflate)
	add("OEBPS/book.opf", x+`<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">`+id+`</dc:identifier><dc:title>`+clean.Escape(title)+`</dc:title><dc:language>en</dc:language><dc:creator>`+clean.Escape(author)+`</dc:creator><meta property="dcterms:modified">`+time.Now().UTC().Format("2006-01-02T15:04:05Z")+`</meta></metadata><manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/><item id="css" href="book.css" media-type="text/css"/>`+items.String()+`</manifest><spine toc="ncx"><itemref idref="nav"/>`+spine.String()+"</spine></package>", zip.Deflate)
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), failed
}
