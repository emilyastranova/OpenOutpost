package server

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/plugins"
	"openoutpost/internal/store"
	"openoutpost/internal/zim"
)

// maxArticle bounds how much HTML is cleaned for one page.
const maxArticle = 16 << 20

type shelf struct {
	Name string
	Docs []library.Doc
}

func (s *Server) shelves() []shelf {
	var out []shelf
	for _, d := range s.lib.Docs() {
		if n := len(out); n == 0 || out[n-1].Name != d.Shelf {
			out = append(out, shelf{Name: d.Shelf})
		}
		out[len(out)-1].Docs = append(out[len(out)-1].Docs, d)
	}
	return out
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	var pinned, recent []post
	h := s.hides(r)
	for _, p := range h.posts(s.posts(false)) {
		if p.Pinned {
			pinned = append(pinned, p)
		} else if len(recent) < 5 {
			recent = append(recent, p)
		}
	}
	contacts := s.config().Branding.Contacts
	official, _ := s.bulletins()
	official = h.posts(official)
	shelves, loose, cols := s.arranged(h)
	s.render(w, r, 200, "home", "", "home", map[string]any{
		"Contacts":  contacts[:min(len(contacts), 4)],
		"Bulletins": official[:min(len(official), 4)],
		"Pinned":    pinned, "Recent": recent, "Basics": basics, "Shelves": shelves,
		"Archives": s.lib.Archives(), "Community": loose, "Collections": cols, "Soon": s.soon(6, h, tongueOf(r)),
	})
}

func (s *Server) libraryIndex(w http.ResponseWriter, r *http.Request) {
	shelves, loose, cols := s.arranged(s.hides(r))
	s.render(w, r, 200, "library", "Library", "library", map[string]any{
		"Basics": basics, "Shelves": shelves, "Archives": s.lib.Archives(), "Community": loose, "Collections": cols,
	})
}

// article is the data behind every reading page.
type article struct {
	Title    string
	HTML     template.HTML
	Prov     library.Provenance
	Doc      *library.Doc
	Archive  *library.Archive
	Original string // address of the archive's own layout
	Export   string // "what" parameter for downloads
	Page     *post
	Revs     []post
	Root     string
	Notice   string
	Access   *access
	In       *post // the collection it is part of
	App      bool  // the page is a program, which only the original layout can run
}

func (s *Server) libraryDoc(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lib.Doc(r.PathValue("path"))
	if !ok {
		s.notFound(w, r)
		return
	}
	if d.Kind == "book" {
		s.bookPage(w, r, d)
		return
	}
	a := article{Title: d.Title, Prov: d.Prov, Doc: &d, In: s.holds(d)}
	if d.Kind == "page" {
		a.HTML = template.HTML(s.docContent(d).HTML)
		a.Export = "doc:" + d.Path
	}
	s.render(w, r, 200, "article", d.Title, "library", a)
}

// docContent renders a local page. Links to other library files are pointed
// at their pages, and images at the files themselves.
func (s *Server) docContent(d library.Doc) clean.Result {
	base := &url.URL{Path: "/" + d.Path}
	body := library.Markdown(d.Body)
	if strings.EqualFold(path.Ext(d.Path), ".txt") {
		body = "<pre>" + clean.Escape(d.Body) + "</pre>"
	}
	return clean.HTML(dropTitle(body, d.Title), func(tag, link string) string {
		u, err := url.Parse(link)
		if err != nil {
			return ""
		}
		if u.Scheme != "" || u.Host != "" {
			if tag == "a" {
				return link
			}
			return ""
		}
		if u.Path == "" {
			return link
		}
		t := base.ResolveReference(u)
		prefix := "/library"
		if _, ok := s.lib.Doc(strings.TrimPrefix(t.Path, "/")); !ok {
			if tag == "a" {
				return link // an address on this outpost, such as /board
			}
			return ""
		}
		if tag != "a" {
			prefix = "/files"
		}
		out := prefix + t.EscapedPath()
		if t.Fragment != "" {
			out += "#" + t.EscapedFragment()
		}
		return out
	})
}

// dropTitle removes an opening heading that only repeats the page title. It
// may be nested, but nothing readable can come before it.
func dropTitle(html, title string) string {
	from := strings.Index(html, "<h1")
	if from < 0 {
		return html
	}
	n := strings.Index(html[from:], "</h1>")
	if n < 0 {
		return html
	}
	to := from + n + len("</h1>")
	if clean.HTML(html[:from], nil).Text != "" || clean.HTML(html[from:to], nil).Text != title {
		return html
	}
	return html[:from] + html[to:]
}

// Types a browser can open directly without being able to run scripts on this
// site. Anything else is sandboxed.
var passive = map[string]string{
	".pdf": "application/pdf", ".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".ogv": "video/ogg",
	".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".opus": "audio/ogg", ".m4a": "audio/mp4", ".m4b": "audio/mp4", ".flac": "audio/flac", ".wav": "audio/wav",
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
	".txt": "text/plain; charset=utf-8", ".md": "text/plain; charset=utf-8", ".epub": "application/epub+zip",
}

const sandboxCSP = "sandbox allow-scripts allow-popups allow-forms allow-modals"

func (s *Server) libraryFile(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lib.Doc(r.PathValue("path"))
	if !ok {
		s.notFound(w, r)
		return
	}
	if t := passive[strings.ToLower(path.Ext(d.Path))]; t != "" {
		w.Header().Set("Content-Type", t)
	} else if d.Kind == "app" {
		w.Header().Set("Content-Type", "application/octet-stream")
		if platformOf(d.Path) == "android" {
			w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", path.Base(d.Path)))
	} else {
		w.Header().Set("Content-Security-Policy", sandboxCSP)
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, d.File())
}

// archiveFile sends a whole archive, for people who have a reader app.
func (s *Server) archiveFile(w http.ResponseWriter, r *http.Request) {
	z, ok := s.lib.Archive(strings.TrimSuffix(r.PathValue("name"), ".zim"))
	if !ok {
		s.notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/x-zim")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", z.Name+".zim"))
	http.ServeFile(w, r, z.File())
}

func readURL(prefix, name string, e zim.Entry) string {
	return prefix + name + "/" + string(e.NS) + "/" + escapePath(e.URL)
}

func (s *Server) readMain(w http.ResponseWriter, r *http.Request) {
	z, ok := s.lib.Archive(r.PathValue("zim"))
	if !ok {
		s.notFound(w, r)
		return
	}
	e, err := z.Zim.Main()
	if err != nil {
		s.message(w, r, 200, z.Title, "This archive has no front page. Use search to find articles in it.")
		return
	}
	http.Redirect(w, r, readURL("/read/", z.Name, e), http.StatusFound)
}

// findArticle looks up the entry named in the address and follows redirects.
func (s *Server) findArticle(r *http.Request) (library.Archive, zim.Entry, bool) {
	z, ok := s.lib.Archive(r.PathValue("zim"))
	ns := r.PathValue("ns")
	if !ok || len(ns) != 1 {
		return z, zim.Entry{}, false
	}
	e, err := z.Zim.Find(ns[0], r.PathValue("path"))
	if err != nil {
		return z, e, false
	}
	e, err = z.Zim.Resolve(e)
	return z, e, err == nil
}

func (s *Server) readArticle(w http.ResponseWriter, r *http.Request) {
	z, e, ok := s.findArticle(r)
	if !ok {
		s.notFound(w, r)
		return
	}
	if !e.IsHTML() {
		http.Redirect(w, r, readURL("/zim/", z.Name, e), http.StatusFound)
		return
	}
	c, err := loadArticle(z, e)
	if err == nil && strings.HasPrefix(c.Refresh, "/read/") {
		http.Redirect(w, r, c.Refresh, http.StatusFound)
		return
	}
	if err != nil {
		s.message(w, r, 500, "Could not open this article", "The archive "+z.Title+" may be damaged. Whoever runs this outpost can check it with: openoutpost check")
		return
	}
	if a, b := strings.Index(c.HTML, "<video"), strings.Index(c.HTML, "</video>"); c.Script && a >= 0 && b > a && strings.Count(c.HTML, "<video") == 1 {
		// Pages built around a video often bury it once their layout is gone.
		b += len("</video>")
		c.HTML = c.HTML[a:b] + c.HTML[:a] + c.HTML[b:]
	}
	s.render(w, r, 200, "article", c.Title, "library", article{
		Title: c.Title, HTML: template.HTML(withSizes(z, c.HTML)), Prov: z.Prov, Archive: &z, App: c.Script && len(strings.Fields(c.Text)) < 60 && !strings.Contains(c.HTML, "<a href") && !strings.Contains(c.HTML, "<video") && !strings.Contains(c.HTML, "<audio"),
		Original: readURL("/zim/", z.Name, e), Export: "zim:" + z.Name + "/" + string(e.NS) + "/" + e.URL,
	})
}

// articleContent loads an article, following pages that only redirect.
func articleContent(z library.Archive, e zim.Entry) (clean.Result, error) {
	for hops := 0; ; hops++ {
		c, err := loadArticle(z, e)
		to, ok := strings.CutPrefix(c.Refresh, "/read/"+z.Name+"/")
		if err != nil || !ok || hops == 4 {
			return c, err
		}
		u, err := url.Parse("/" + to)
		if err != nil || len(u.Path) < 4 {
			return c, nil
		}
		next, err := z.Zim.Find(u.Path[1], u.Path[3:])
		if err == nil {
			next, err = z.Zim.Resolve(next)
		}
		if err != nil || !next.IsHTML() {
			return c, nil
		}
		e = next
	}
}

func loadArticle(z library.Archive, e zim.Entry) (clean.Result, error) {
	rd, err := z.Zim.Content(e)
	if err != nil {
		return clean.Result{}, err
	}
	b, err := io.ReadAll(io.LimitReader(rd, maxArticle))
	if err != nil {
		return clean.Result{}, err
	}
	base := &url.URL{Path: "/" + string(e.NS) + "/" + e.URL}
	c := clean.HTML(withDocuments(z, string(b)), func(tag, link string) string {
		u, err := url.Parse(link)
		if err != nil {
			return ""
		}
		if u.Scheme != "" || u.Host != "" {
			if tag == "a" {
				return link
			}
			return ""
		}
		if u.Path == "" {
			return link // a link within the page
		}
		t := base.ResolveReference(u)
		if len(t.Path) < 4 || t.Path[2] != '/' {
			return ""
		}
		prefix := "/zim/"
		if tag == "a" {
			if f, ok := linkedFile(z, t.Path); ok {
				return f
			}
			prefix = "/read/"
		}
		out := prefix + z.Name + (&url.URL{Path: t.Path}).EscapedPath()
		if u.Fragment != "" {
			out += "#" + u.EscapedFragment()
		}
		return out
	})
	if e.Title != e.URL || c.Title == "" {
		c.Title = e.Title
	}
	c.HTML = dropTitle(c.HTML, c.Title)
	return c, nil
}

// browse lists every page in an archive by title. It is the way in for
// archives whose front page is a program, such as collections of videos, on
// devices that cannot run it.
func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	z, ok := s.lib.Archive(r.PathValue("zim"))
	if !ok {
		s.notFound(w, r)
		return
	}
	const each = 100
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = min(max(page, 1), int(z.Zim.Articles())/each+1)
	list, more := z.Zim.List((page-1)*each, each)
	type row struct{ URL, Title string }
	var rows []row
	for _, e := range list {
		if e.IsHTML() {
			rows = append(rows, row{readURL("/read/", z.Name, e), e.Title})
		}
	}
	d := map[string]any{"Archive": z, "Rows": rows, "Page": page, "Prev": page - 1, "Next": 0}
	if more {
		d["Next"] = page + 1
	}
	s.render(w, r, 200, "browse", z.Title, "library", d)
}

// Archives wrap their videos in players of their own, which some browsers block
// or fail to start. Without scripts the browser's own player takes over, and
// the page needs no sandbox.
const stillCSP = "script-src 'none'; object-src 'none'; frame-src 'none'; base-uri 'none'; form-action 'none'"

var (
	videoOpen = regexp.MustCompile(`(?i)<video\b`)
	videoTag  = regexp.MustCompile(`(?is)<video\b[^>]*>.*?</video>`)
	videoHead = regexp.MustCompile(`(?is)^<video\b[^>]*\scontrols\b[^>]*>`)
	videoFile = regexp.MustCompile(`(?is)<(?:video|source)\b[^>]*\ssrc\s*=\s*["']?[^"'\s>]`)
)

// playsAlone reports whether a page has a video that works without scripts.
func playsAlone(page []byte) bool {
	for _, v := range videoTag.FindAll(page, -1) {
		if videoHead.Match(v) && videoFile.Match(v) {
			return true
		}
	}
	return false
}

// sandboxHelp stands in for what a sandboxed page may not use: the browser's
// storage, cookies and background workers from a file. Some courses stop at once
// without them. Storage is only in memory and forgotten when the page is closed,
// and workers stay inside the sandbox, so archives get no new rights.
const sandboxHelp = `<script>(function(){
try{window.localStorage.length;return}catch(e){}
function put(o,n,d){d.configurable=true;try{Object.defineProperty(o,n,d)}catch(e){}}
["localStorage","sessionStorage"].forEach(function(n){var m={},has=function(k){return Object.prototype.hasOwnProperty.call(m,k)};
put(window,n,{value:{getItem:function(k){return has(k)?m[k]:null},setItem:function(k,v){m[k]=String(v)},removeItem:function(k){delete m[k]},clear:function(){m={}},key:function(i){var k=Object.keys(m)[i];return k===undefined?null:k},get length(){return Object.keys(m).length}}})});
put(document,"cookie",{get:function(){return""},set:function(){}});
var W=window.Worker;if(!W)return;
function Worker(u,o){var a=new URL(u,document.baseURI).href;if(/^(blob|data):/.test(a))return new W(a,o);
var s=JSON.stringify(a);s=o&&o.type==="module"?"import "+s:"importScripts("+s+")";
return new W(URL.createObjectURL(new Blob([s],{type:"text/javascript"})),o)}
Worker.prototype=W.prototype;put(window,"Worker",{value:Worker,writable:true})
})()</script>`

var scriptOpen = regexp.MustCompile(`(?i)<script[\s>]`)

// withHelp puts it before the first script of a page.
func withHelp(page []byte) []byte {
	at := scriptOpen.FindIndex(page)
	if at == nil {
		return page
	}
	return slices.Concat(page[:at[0]], []byte(sandboxHelp), page[at[0]:])
}

// rawArticle serves archive files as they are, apart from pages with videos or scripts. HTML runs in a sandbox with its
// own origin, so scripts inside an archive cannot act as the visitor.
func (s *Server) rawArticle(w http.ResponseWriter, r *http.Request) {
	z, e, ok := s.findArticle(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if want := readURL("/zim/", z.Name, e); e.URL != r.PathValue("path") {
		http.Redirect(w, r, want, http.StatusFound)
		return
	}
	c, err := z.Zim.Content(e)
	if err != nil {
		http.Error(w, "This part of the archive could not be read.", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", e.Mime)
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cache-Control", "max-age=3600")
	if !strings.HasPrefix(e.Mime, "application/pdf") {
		h.Set("Content-Security-Policy", sandboxCSP)
	}
	changed := z.Zim.ModTime()
	if e.IsHTML() {
		// Browsers keep the old policy when told that a page has not changed.
		h.Set("Cache-Control", "no-cache")
		changed = time.Time{}
		page, err := io.ReadAll(c)
		if err == nil {
			_, err = c.Seek(0, io.SeekStart)
		}
		if err != nil {
			http.Error(w, "This part of the archive could not be read.", http.StatusInternalServerError)
			return
		}
		if playsAlone(page) {
			h.Set("Content-Security-Policy", stillCSP)
			// Inside a sandboxed frame, subtitles load only if asked for this way.
			page = videoOpen.ReplaceAll(page, []byte(`<video crossorigin="anonymous"`))
			http.ServeContent(w, r, "", changed, bytes.NewReader(page))
			return
		}
		http.ServeContent(w, r, "", changed, bytes.NewReader(withHelp(page)))
		return
	}
	http.ServeContent(w, r, "", changed, c)
}

type hit struct {
	Title   string             `json:"title"`
	URL     string             `json:"url"`
	Snippet string             `json:"snippet,omitempty"`
	In      string             `json:"in"`
	Prov    library.Provenance `json:"provenance"`
}

func (s *Server) find(q string, limit int, h hiding) []hit {
	hits := []hit{}
	until := time.Now().Add(700 * time.Millisecond)
	if strings.TrimSpace(q) == "" {
		return hits
	}
	for _, d := range s.lib.Search(q, limit) {
		x := hit{Title: d.Title, URL: "/library/" + escapePath(d.Path), In: d.Shelf, Prov: d.Prov}
		if c := s.holds(d); c != nil {
			x.In = c.Title
		}
		if d.Kind == "page" {
			x.Snippet = library.Snippet(clean.HTML(library.Markdown(d.Body), nil).Text, q)
		}
		hits = append(hits, x)
	}
	hits = append(hits, s.inBooks(q, min(limit, 15), until)...)
	hits = append(hits, findBasics(q, limit)...)
	for _, z := range s.lib.Archives() {
		hits = append(hits, findDocuments(z, q, min(limit, 15))...)
		hits = append(hits, s.inArchive(z, q, min(limit, 15), until)...)
	}
	words := strings.Fields(strings.ToLower(q))
	add := func(list []post, where string) {
		n := 0
		for _, p := range list {
			if n == limit {
				return
			}
			if library.Score(strings.ToLower(p.Title+"\n"+p.Body+"\n"+p.Author), len(p.Title), words) > 0 {
				hits = append(hits, hit{Title: p.Title, URL: p.URL, Snippet: library.Snippet(p.Text(), q), In: where, Prov: p.Prov})
				n++
			}
		}
	}
	add(h.posts(s.communityPages()), "Community pages")
	add(h.posts(s.posts(false)), "Board")
	add(h.posts(s.places()), "Map")
	return hits
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.FormValue("q"))
	if len(q) > 200 {
		q = q[:200]
	}
	h := s.hides(r)
	var extra []plugins.Result
	if q != "" {
		extra = s.plug.Search(q, h, tongueOf(r).language())
	}
	title := "Search"
	if q != "" {
		title = say(r, "Search") + ": " + q
	}
	d := map[string]any{"Q": q, "Hits": s.find(q, 20, h), "Plugins": extra, "Here": r.URL.RequestURI()}
	if left := s.unindexed(); len(left) > 0 {
		d["Unindexed"] = left
		if q != "" && r.FormValue("deep") != "" {
			v := s.deep(q)
			d["Deep"] = &v
		}
	}
	s.render(w, r, 200, "search", title, "library", d)
}

// PluginSearch, PluginPosts and PluginCreatePost implement plugins.Host.
func (s *Server) PluginSearch(q string, limit int) []map[string]any {
	out := []map[string]any{}
	for _, h := range s.find(q, limit, nil) {
		if len(out) == limit {
			break
		}
		out = append(out, map[string]any{"title": h.Title, "url": h.URL, "snippet": h.Snippet, "in": h.In, "provenance": h.Prov})
	}
	return out
}

func (s *Server) PluginPosts(limit int) []map[string]any {
	out := []map[string]any{}
	for _, p := range s.posts(false) {
		if len(out) == limit {
			break
		}
		out = append(out, map[string]any{"id": p.ID, "title": p.Title, "text": p.Text(), "author": p.Author, "category": p.Category, "time": p.Time, "url": p.URL, "provenance": p.Prov})
	}
	return out
}

func (s *Server) PluginCreatePost(plugin, title, body, category string) (string, error) {
	r, err := s.contribute(store.Record{Kind: store.Post, Title: title, Body: body, Category: category, Author: plugin + " (plugin)"})
	return r.ID, err
}

func (s *Server) pluginPage(w http.ResponseWriter, r *http.Request) {
	p := s.plug.Get(r.PathValue("id"))
	if p == nil {
		s.notFound(w, r)
		return
	}
	file := r.PathValue("path")
	if name, ok := strings.CutPrefix(file, "assets/"); ok {
		s.pluginAsset(w, r, p, name)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	req := plugins.Request{Method: r.Method, Path: "/" + strings.Trim(file, "/"), Query: map[string]string{}, Form: map[string]string{}, Operator: s.duty(r).Moderator(), Roles: s.duty(r).IDs(), Hide: s.hides(r), Code: s.guestCode(r), Lang: tongueOf(r).language()}
	if u := s.user(r); u != nil && p.Can("accounts") {
		req.User = pluginUser(u)
	}
	for k := range r.URL.Query() {
		req.Query[k] = r.URL.Query().Get(k)
	}
	if r.Method == http.MethodPost {
		if !s.limit.allow("post "+visitor(clientIP(r)), 20, 20) {
			s.message(w, r, 429, "Slow down a little", tooFast)
			return
		}
		if !s.memberOnly(w, r) {
			return
		}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			b, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "Too large", http.StatusRequestEntityTooLarge)
				return
			}
			req.Body = string(b)
		} else {
			r.ParseForm()
			for k := range r.PostForm {
				req.Form[k] = r.PostForm.Get(k)
			}
		}
	}
	res, err := p.Handle(req)
	switch {
	case err != nil:
		s.message(w, r, 500, p.Name+" had a problem", fmt.Sprintf("The rest of the outpost still works. Details for the plugin's author: %v", err))
	case res.Redirect != "":
		http.Redirect(w, r, res.Redirect, http.StatusSeeOther)
	case res.ContentType != "":
		w.Header().Set("Content-Type", res.ContentType)
		if res.Download != "" {
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", res.Download))
		}
		send(w, r, res.Status, []byte(res.Body))
	case res.Status == 404 && res.HTML == "":
		s.notFound(w, r)
	default:
		s.render(w, r, res.Status, "plugin", res.Title, "x/"+p.ID, map[string]any{"HTML": template.HTML(res.HTML), "Plugin": p})
	}
}

func (s *Server) pluginAsset(w http.ResponseWriter, r *http.Request, p *plugins.Plugin, name string) {
	types := map[string]string{".css": "text/css; charset=utf-8", ".png": "image/png", ".jpg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}
	if p.Can("browser.scripts") {
		types[".js"] = "text/javascript; charset=utf-8"
	}
	t := types[path.Ext(name)]
	if t == "" || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", t)
	http.ServeFileFS(w, r, p.FS, "assets/"+name)
}
