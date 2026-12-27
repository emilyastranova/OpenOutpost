package server

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/plugins"
	"openoutpost/internal/store"
)

// fromLine names the outpost something came from.
func fromLine(f *library.From) string {
	s := f.Outpost + " (code " + f.Code + ")"
	if f.Via != "" {
		s += ", passed on by " + f.Via
	}
	if !f.Trusted {
		s += ". Nobody here has confirmed that outpost"
	}
	return s
}

// provenanceLine says in one sentence where something came from. Exports carry
// it with every item, because a copy may be read far from this outpost.
func provenanceLine(p library.Provenance) (out string) {
	switch p.Kind {
	case library.Source:
		s := "Backup copy"
		if p.From != nil {
			defer func() { out += " Sent by " + fromLine(p.From) + "." }()
		}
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
		if p.Handle != "" {
			s += " (" + p.Handle + ")"
		} else if p.User != "" && p.User != p.Author {
			s += " (@" + p.User + ")"
		}
		if p.Guest {
			s += " (guest)"
		}
		if p.Official {
			s = "Official bulletin"
		}
		if p.From != nil {
			s += " at " + fromLine(p.From)
		} else if p.Official {
			return s + " from the operator of this outpost."
		}
		switch p.Signature {
		case "vouched":
			s += ", signed with a key the operator recognises"
		case "signed":
			s += ", signed with a key nobody here has confirmed"
		}
		if p.Official {
			return s + "."
		}
		if p.From != nil && p.From.Endorsed && !p.Endorsed {
			s += ". Endorsed by the operator there"
		}
		if p.Endorsed {
			return s + ". Endorsed by the outpost operator."
		}
		return s + ". Not checked by the operator."
	}
	if p.From != nil {
		return "Sent by the operator of " + fromLine(p.From) + "."
	}
	return "Added by the outpost operator. No outside source recorded."
}

type part struct {
	Title string
	clean.Result
	Prov library.Provenance
	URL  string // where it is on this outpost
}

func (s *Server) offline(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	d := map[string]any{"Packs": s.packs(s.hides(r), tongueOf(r)), "Archives": s.lib.Archives(), "What": r.URL.Query().Get("what"), "Categories": Categories}
	if s.opt.HTTPSPort != "" {
		d["Own"] = s.ownURL()
		d["Secure"] = "https://" + net.JoinHostPort(strings.Trim(host, "[]"), s.opt.HTTPSPort) + "/offline"
	}
	if s.auth != nil {
		d["Names"] = append(slices.Clone(s.auth.Base()), s.auth.Extra()...)
	}
	s.render(w, r, 200, "offline", "Offline", "offline", d)
}

func (s *Server) caCert(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		s.notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="outpost-ca.crt"`)
	if r.URL.Query().Get("own") != "" { // not the one shared with other outposts
		w.Write(s.auth.Own())
		return
	}
	w.Write(s.auth.DER())
}

func (s *Server) postPart(p post, all bool) part {
	p.slim = !all
	c := p.content()
	for _, x := range s.db.List(func(i store.Item) bool { return i.Kind == store.Reply && i.Parent == p.ID && !i.Hidden }) {
		q := s.present(x)
		q.slim = !all
		c.HTML += "<h4>Reply</h4><p><em>" + clean.Escape(provenanceLine(q.Prov)) + "</em></p>" + q.content().HTML
		c.Text += "\n\nReply [" + provenanceLine(q.Prov) + "]\n" + q.Text()
	}
	return part{Title: p.Title, Result: c, Prov: p.Prov, URL: p.URL}
}

func pagePart(p post, all bool) part {
	p.slim = !all
	return part{Title: p.Title, Result: p.content(), Prov: p.Prov, URL: p.URL}
}

func (s *Server) docPart(d library.Doc) part {
	p := part{Title: d.Title, Prov: d.Prov, URL: "/library/" + escapePath(d.Path)}
	file := "/files/" + clean.Escape(escapePath(d.Path))
	switch d.Kind {
	case "page":
		p.Result = s.docContent(d)
	case "video", "audio":
		p.HTML = "<" + d.Kind + ` controls="controls" src="` + file + `"></` + d.Kind + ">"
	case "image":
		p.HTML = `<p><img src="` + file + `" alt="` + clean.Escape(d.Title) + `"/></p>`
	default:
		p.HTML = `<p><a href="` + file + `">Open this file, ` + sizeText(d.Size) + "</a></p>"
	}
	return p
}

// collect gathers what a download should contain. With all set, that includes
// files that are not pages, such as videos and PDFs.
func (s *Server) collect(what string, all bool, when span, h hiding) (string, []part) {
	kind, id, _ := strings.Cut(what, ":")
	var out []part
	switch kind {
	case "all":
		for _, p := range s.packs(h, nil) {
			_, more := s.collect(p.ID, all, when, h)
			out = append(out, more...)
		}
		return s.config().Name, out
	case "board":
		for _, p := range h.posts(s.posts(false)) {
			if when.has(time.Unix(p.Time, 0)) {
				out = append(out, s.postPart(p, all))
			}
		}
		return "Board", out
	case "bulletins":
		a, _ := s.bulletins()
		for _, p := range h.posts(a) {
			if when.has(time.Unix(p.Time, 0)) {
				out = append(out, pagePart(p, all))
			}
		}
		return "Bulletins", out
	case "community":
		for _, p := range h.posts(s.communityPages()) {
			if p.Collection() && p.Body == "" && len(p.Images) == 0 {
				continue
			}
			if when.has(time.Unix(p.Time, 0)) {
				out = append(out, pagePart(p, all))
			}
		}
		return "Community pages", out
	case "places":
		for _, p := range h.posts(s.places()) {
			if when.has(time.Unix(p.Time, 0)) {
				x := pagePart(p, all)
				at := p.Label + " at " + p.Lat() + ", " + p.Lon()
				if p.IsRoute() {
					at = p.Label + ", " + p.InMiles() + " miles (" + p.InKm() + " km), starts at " + p.Lat() + ", " + p.Lon()
				}
				x.HTML, x.Text = "<p>"+at+"</p>"+x.HTML, at+"\n\n"+x.Text
				out = append(out, x)
			}
		}
		return "Places on the map", out
	case "contacts":
		if p, ok := s.contactPart(); ok {
			return p.Title, []part{p}
		}
	case "x":
		from, to := when.ms()
		for _, p := range s.plug.OfflinePages(h) {
			if p.URL != "/x/"+id {
				continue
			}
			res, err := p.Plugin.Handle(plugins.Request{Method: "GET", Path: p.Path, Query: map[string]string{}, Form: map[string]string{}, Download: true, Hide: h, From: from, To: to})
			if err != nil || res.HTML == "" {
				break
			}
			c := clean.HTML(res.HTML, nil)
			c.HTML = dropTitle(c.HTML, p.Title)
			return p.Title, []part{{Title: p.Title, Result: c, Prov: library.Provenance{Kind: library.Community, Author: "people on this network"}, URL: p.URL}}
		}
	case "shelf":
		for _, d := range s.lib.Docs() {
			if d.Shelf == id && (all || d.Kind == "page") && when.doc(d) {
				out = append(out, s.docPart(d))
			}
		}
		return id, out
	case "doc":
		if d, ok := s.lib.Doc(id); ok && d.Kind == "page" {
			return d.Title, []part{s.docPart(d)}
		}
	case "page", "post":
		if it, ok := s.db.Get(id); ok && !it.Hidden && (it.Kind == store.Page || it.Kind == store.Post) {
			p := s.present(it)
			if it.Kind == store.Post {
				return p.Title, []part{s.postPart(p, all)}
			}
			if p.Collection() { // all of it, as one book
				out = append(out, pagePart(p, all))
				_, _, cols := s.arranged(h)
				for _, c := range cols {
					if rootOf(c.Record) == rootOf(p.Record) {
						for _, x := range c.Pages {
							out = append(out, pagePart(x, all))
						}
						for _, d := range c.Files {
							if all || d.Kind == "page" {
								out = append(out, s.docPart(d))
							}
						}
					}
				}
				return p.Title, out
			}
			return p.Title, []part{pagePart(p, all)}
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
			return c.Title, []part{{Title: c.Title, Result: c, Prov: z.Prov, URL: readURL("/read/", z.Name, e)}}
		}
	}
	return "", nil
}

// media opens a file that a page refers to by its address on this outpost.
func (s *Server) media(link string) (io.ReadSeekCloser, string, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, "", err
	}
	if n, ok := strings.CutPrefix(u.Path, "/images/"); ok {
		if len(n) < 24 || !imageID.MatchString(n[:20]) || strings.ContainsAny(n, `/\`) || !s.imageVisible(n[:20], false) {
			return nil, "", fs.ErrNotExist
		}
		f, err := os.Open(filepath.Join(s.imageDir(), n))
		return f, passive[path.Ext(n)], err
	}
	if n, ok := strings.CutPrefix(u.Path, "/files/"); ok {
		d, ok := s.lib.Doc(n)
		if !ok {
			return nil, "", fs.ErrNotExist
		}
		f, err := os.Open(d.File())
		t := passive[strings.ToLower(path.Ext(n))]
		if strings.EqualFold(path.Ext(n), ".svg") {
			t = "image/svg+xml"
		}
		return f, t, err
	}
	if n, ok := strings.CutPrefix(u.Path, "/zim/"); ok {
		name, rest, _ := strings.Cut(n, "/")
		z, ok := s.lib.Archive(name)
		if !ok || len(rest) < 3 {
			return nil, "", fs.ErrNotExist
		}
		e, err := z.Zim.Find(rest[0], rest[2:])
		if err == nil {
			e, err = z.Zim.Resolve(e)
		}
		if err != nil {
			return nil, "", err
		}
		c, err := z.Zim.Content(e)
		if err != nil {
			return nil, "", err
		}
		return keepOpen{c}, strings.TrimSpace(strings.Split(e.Mime, ";")[0]), nil
	}
	return nil, "", fs.ErrNotExist
}

type keepOpen struct{ io.ReadSeeker }

func (keepOpen) Close() error { return nil }

// maxPictures limits what goes into a single web page or e-book. Many devices
// struggle to open larger ones, and it bounds memory here.
const maxPictures = 30 << 20

type extra struct {
	name, link, mime string
	data             []byte // nil when it is copied straight from disk
}

// bundle decides what happens to the pictures and links in a download.
type bundle struct {
	s       *Server
	mode    string            // "" for text only, "embed", "epub" or "zip"
	pages   map[string]string // addresses that are part of the same download
	names   map[string]string
	files   []extra
	used    int
	missing int
}

func (b *bundle) rewrite(tag, link string) string {
	if tag == "a" {
		if strings.HasPrefix(link, "http") || strings.HasPrefix(link, "mailto:") {
			return link
		}
		plain, _, _ := strings.Cut(link, "#")
		if to := b.pages[plain]; to != "" {
			return to
		}
		file := strings.HasPrefix(link, "/zim/")
		if b.mode != "zip" {
			if file && b.mode != "" {
				b.missing++
			}
			return ""
		}
		if n, ok := strings.CutPrefix(plain, "/library/"); ok {
			link = "/files/" + n
		}
		if !file && !strings.HasPrefix(link, "/files/") && !strings.HasPrefix(link, "/images/") {
			return ""
		}
	}
	if b.mode == "" {
		return ""
	}
	if name, ok := b.names[link]; ok {
		return name
	}
	if b.mode != "zip" && tag != "img" {
		if tag != "source" && tag != "track" {
			b.missing++
		}
		return ""
	}
	name := b.add(link)
	b.names[link] = name
	if name == "" {
		b.missing++
	}
	return name
}

func (b *bundle) add(link string) string {
	f, kind, err := b.s.media(link)
	if err != nil {
		return ""
	}
	defer f.Close()
	x := extra{link: link, mime: kind}
	if b.mode != "zip" {
		if !strings.HasPrefix(kind, "image/") {
			return ""
		}
		size, err := f.Seek(0, io.SeekEnd)
		if err != nil || size > int64(maxPictures-b.used) {
			return ""
		}
		f.Seek(0, io.SeekStart)
		if x.data, err = io.ReadAll(io.LimitReader(f, size)); err != nil {
			return ""
		}
		b.used += len(x.data)
		if b.mode == "embed" {
			return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(x.data)
		}
	}
	x.name = fmt.Sprintf("media/%d%s%s", len(b.files)+1, fileLabel(link), extension(link, kind))
	b.files = append(b.files, x)
	return x.name
}

func extension(link, kind string) string {
	for e, t := range map[string]string{".jpg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml"} {
		if t == kind {
			return e
		}
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	e := strings.ToLower(path.Ext(u.Path))
	if len(e) > 6 || strings.Trim(e, ".abcdefghijklmnopqrstuvwxyz0123456789") != "" {
		return ""
	}
	return e
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	format, when := r.URL.Query().Get("format"), spanFrom(r.URL.Query())
	title, parts := s.collect(r.URL.Query().Get("what"), format == "zip", when, s.hides(r))
	if len(parts) == 0 && !when.all() {
		s.message(w, r, 404, "Nothing to download", "Nothing in that collection was "+when.String()+". Go back and choose a longer time.")
		return
	}
	if len(parts) == 0 {
		s.message(w, r, 404, "Nothing to download", "There is nothing in that collection yet.")
		return
	}
	// Links would point back at an outpost that is out of reach, so only
	// those that still work elsewhere are kept.
	b := &bundle{s: s, pages: map[string]string{}, names: map[string]string{}}
	switch {
	case format == "zip":
		b.mode = "zip"
	case r.URL.Query().Get("pictures") == "":
	case format == "epub":
		b.mode = "epub"
	case format != "txt":
		b.mode = "embed"
	}
	if b.mode != "" {
		s.packing.Lock()
		defer s.packing.Unlock()
	}
	for i, p := range parts {
		b.pages[p.URL] = fmt.Sprintf("#part-%d", i)
		if format == "epub" {
			b.pages[p.URL] = fmt.Sprintf("p%d.xhtml", i)
		}
	}
	delete(b.pages, "")
	for i := range parts {
		parts[i].HTML = clean.HTML(parts[i].HTML, b.rewrite).HTML
	}
	name := fileName(title)
	from := "Saved from " + s.config().Name + " on " + time.Now().Format("2 January 2006")
	if !when.all() {
		from += ", with only what was " + when.String()
	}
	switch {
	case b.missing > 0 && b.mode == "zip":
		from += fmt.Sprintf(". Files that could not be read and were left out: %d.", b.missing)
	case b.missing > 0:
		from += fmt.Sprintf(". Pictures, videos, recordings or documents left out to keep this file small: %d. The .zip download has them.", b.missing)
	}
	send := func(ctype, ext string) {
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+ext))
	}
	switch format {
	case "txt":
		var t strings.Builder
		t.WriteString(title + "\n" + from + "\n")
		for _, p := range parts {
			t.WriteString("\n\n" + strings.Repeat("=", 40) + "\n" + p.Title + "\n[" + provenanceLine(p.Prov) + "]\n\n" + p.Text + "\n")
		}
		send("text/plain; charset=utf-8", ".txt")
		io.WriteString(w, t.String())
	case "epub":
		out, err := epub(title, s.config().Name, from, parts, b.files)
		if err != nil {
			s.message(w, r, 500, "The book could not be made", err.Error())
			return
		}
		send("application/epub+zip", ".epub")
		w.Write(out)
	case "zip":
		send("application/zip", ".zip")
		if err := s.writeZip(w, name, standalone(title, parts, from), b.files); err != nil {
			log.Printf("download %s: %v", name, err)
			panic(http.ErrAbortHandler) // so the browser reports a failed download
		}
	default:
		send("text/html; charset=utf-8", ".html")
		io.WriteString(w, standalone(title, parts, from))
	}
}

// writeZip sends a web page and its files without holding them in memory.
func (s *Server) writeZip(w io.Writer, folder, page string, files []extra) error {
	z := zip.NewWriter(w)
	put := func(name string, method uint16, r io.Reader) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: folder + "/" + name, Method: method, Modified: time.Now()})
		if err == nil {
			_, err = io.Copy(f, r)
		}
		return err
	}
	if err := put("index.html", zip.Deflate, strings.NewReader(page)); err != nil {
		return err
	}
	for _, x := range files {
		f, _, err := s.media(x.link)
		if err != nil {
			return err
		}
		err = put(x.name, zip.Store, f) // media is already compressed
		f.Close()
		if err != nil {
			return err
		}
	}
	return z.Close()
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
pre{white-space:pre-wrap}section{margin-bottom:3em}img,video{max-width:100%;height:auto}figure{margin:1em 0}`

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

func epub(title, author, from string, parts []part, files []extra) ([]byte, error) {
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
	for i, f := range files {
		add("OEBPS/"+f.name, string(f.data), zip.Store)
		fmt.Fprintf(&items, `<item id="m%d" href="%s" media-type="%s"/>`, i, f.name, clean.Escape(f.mime))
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
