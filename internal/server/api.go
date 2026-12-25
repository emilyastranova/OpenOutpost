package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/store"
	"openoutpost/internal/zim"
)

// The API is documented in docs/API.md. Within v1, fields may be added but
// not changed or removed, because apps on devices in the field are hard to
// update.
func (s *Server) apiRoutes(m *http.ServeMux) {
	get := func(p string, h http.HandlerFunc) {
		m.HandleFunc("GET /api/v1/"+p, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			h(w, r)
		})
	}
	get("status", s.apiStatus)
	get("library", s.apiLibrary)
	get("docs/{path...}", s.apiDoc)
	get("articles/{zim}/{ns}/{path...}", s.apiArticle)
	get("search", s.apiSearch)
	get("posts", s.apiPosts)
	get("posts/{id}", s.apiPost)
	get("pages", s.apiPages)
	get("keys", s.apiKeys)
	get("changes", s.apiChanges)
	get("packs", s.apiPacks)
	m.HandleFunc("POST /api/v1/posts", s.apiCreate)
	m.HandleFunc("POST /api/v1/keys", s.apiAddKey)
	m.HandleFunc("POST /api/v1/images", s.apiImage)
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { apiError(w, r, 404, "no such API address") })
}

func reply(w http.ResponseWriter, r *http.Request, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		status, b = 500, []byte(`{"error":"could not encode the answer"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	send(w, r, status, append(b, '\n'))
}

func apiError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	reply(w, r, status, map[string]string{"error": msg})
}

func (s *Server) apiStatus(w http.ResponseWriter, r *http.Request) {
	_, cursor := s.db.Changes(1 << 62)
	reply(w, r, 200, map[string]any{"name": s.config().Name, "software": "openoutpost", "version": s.opt.Version, "api": 1, "time": time.Now().Unix(), "cursor": cursor})
}

func (s *Server) apiLibrary(w http.ResponseWriter, r *http.Request) {
	docs := []map[string]any{}
	for _, d := range s.lib.Docs() {
		docs = append(docs, map[string]any{"path": d.Path, "title": d.Title, "type": d.Kind, "shelf": d.Shelf, "size": d.Size, "provenance": d.Prov, "file": "/files/" + escapePath(d.Path)})
	}
	reply(w, r, 200, map[string]any{"documents": docs, "archives": s.lib.Archives()})
}

// document answers in the format asked for. Plain text exists for devices
// with no HTML renderer, and states its provenance in the first line.
func document(w http.ResponseWriter, r *http.Request, title string, c clean.Result, markdown string, p library.Provenance) {
	switch f := r.URL.Query().Get("format"); f {
	case "", "json":
		out := map[string]any{"title": title, "html": c.HTML, "text": c.Text, "provenance": p}
		if markdown != "" {
			out["markdown"] = markdown
		}
		reply(w, r, 200, out)
	case "text":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		send(w, r, 200, []byte("["+provenanceLine(p)+"]\n\n"+title+"\n\n"+c.Text+"\n"))
	case "html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", pageCSP)
		send(w, r, 200, []byte(standalone(title, []part{{Title: title, Result: c, Prov: p}}, "")))
	default:
		apiError(w, r, 400, "format must be json, text or html")
	}
}

func (s *Server) apiDoc(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lib.Doc(r.PathValue("path"))
	if !ok {
		apiError(w, r, 404, "no such document")
		return
	}
	if d.Kind != "page" {
		reply(w, r, 200, map[string]any{"title": d.Title, "type": d.Kind, "size": d.Size, "file": "/files/" + escapePath(d.Path), "provenance": d.Prov})
		return
	}
	document(w, r, d.Title, s.docContent(d), d.Body, d.Prov)
}

func (s *Server) apiArticle(w http.ResponseWriter, r *http.Request) {
	z, e, ok := s.findArticle(r)
	if !ok || !e.IsHTML() {
		apiError(w, r, 404, "no such article")
		return
	}
	s.sendArticle(w, r, z, e)
}

func (s *Server) sendArticle(w http.ResponseWriter, r *http.Request, z library.Archive, e zim.Entry) {
	c, err := articleContent(z, e)
	if err != nil {
		apiError(w, r, 500, "the archive could not be read")
		return
	}
	document(w, r, c.Title, c, "", z.Prov)
}

func intParam(r *http.Request, name string, def, most int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n < 1 {
		return def
	}
	return min(n, most)
}

func (s *Server) apiSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	q = q[:min(len(q), 200)]
	hits := s.find(q, intParam(r, "limit", 20, 100))
	answer := map[string]any{}
	if r.URL.Query().Get("deep") != "" {
		seen := map[string]bool{}
		for _, h := range hits {
			seen[h.URL] = true
		}
		v := deepView{Percent: 100}
		if q != "" && len(s.unindexed()) > 0 {
			v = s.deep(q)
		}
		for _, h := range v.Hits {
			if !seen[h.URL] {
				hits = append(hits, h)
			}
		}
		answer["running"], answer["percent"], answer["busy"], answer["partial"] = v.Running, v.Percent, v.Busy, v.Partial
	}
	out := []map[string]any{}
	for _, h := range hits {
		m := map[string]any{"title": h.Title, "url": h.URL, "snippet": h.Snippet, "in": h.In, "provenance": h.Prov}
		// Where to fetch the same thing through the API.
		if p, ok := strings.CutPrefix(h.URL, "/library/"); ok {
			m["api"] = "/api/v1/docs/" + p
		} else if p, ok := strings.CutPrefix(h.URL, "/read/"); ok {
			m["api"] = "/api/v1/articles/" + p
		} else if p, ok := strings.CutPrefix(h.URL, "/board/"); ok {
			m["api"] = "/api/v1/posts/" + p
		} else if p, ok := strings.CutPrefix(h.URL, "/community/"); ok {
			m["api"] = "/api/v1/posts/" + p
		}
		out = append(out, m)
	}
	answer["results"] = out
	reply(w, r, 200, answer)
}

func (p post) api() map[string]any {
	c := p.content()
	m := map[string]any{"id": p.ID, "kind": p.Kind, "title": p.Title, "markdown": p.Body, "html": c.HTML, "text": c.Text, "author": p.Author, "time": p.Time, "pinned": p.Pinned, "url": p.URL, "provenance": p.Prov}
	for k, v := range map[string]string{"category": p.Category, "parent": p.Parent, "replaces": p.Replaces} {
		if v != "" {
			m[k] = v
		}
	}
	images := []map[string]any{}
	for _, im := range p.Images {
		i := map[string]any{"id": im.ID, "caption": im.Caption, "width": im.Width, "height": im.Height, "bytes": im.Bytes, "url": "/images/" + im.ID + ".jpg"}
		if im.Full != "" {
			i["full_url"], i["full_bytes"] = "/images/"+im.ID+"-full."+im.Full, im.FullSize
		}
		images = append(images, i)
	}
	if len(images) > 0 {
		m["images"] = images
	}
	if p.Signed != "" {
		m["signed"], m["signed_at"] = p.Signed, p.SignedAt
	}
	return m
}

func apiList(list []post) []map[string]any {
	out := []map[string]any{}
	for _, p := range list {
		out = append(out, p.api())
	}
	return out
}

func (s *Server) apiPosts(w http.ResponseWriter, r *http.Request) {
	l := s.posts(false)
	reply(w, r, 200, map[string]any{"posts": apiList(l[:min(len(l), intParam(r, "limit", 50, 500))])})
}

func (s *Server) apiPages(w http.ResponseWriter, r *http.Request) {
	reply(w, r, 200, map[string]any{"pages": apiList(s.communityPages())})
}

func (s *Server) apiPost(w http.ResponseWriter, r *http.Request) {
	it, ok := s.db.Get(r.PathValue("id"))
	if !ok || it.Hidden || it.Kind == store.Key {
		apiError(w, r, 404, "no such post")
		return
	}
	p := s.present(it)
	if f := r.URL.Query().Get("format"); f != "" && f != "json" {
		document(w, r, p.Title, p.content(), p.Body, p.Prov)
		return
	}
	m := p.api()
	if p.Kind == store.Post {
		m["replies"] = apiList(s.presentAll(s.db.List(func(i store.Item) bool {
			return i.Kind == store.Reply && i.Parent == p.ID && !i.Hidden
		})))
	}
	reply(w, r, 200, m)
}

func (s *Server) apiKeys(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	for _, k := range s.allKeys() {
		out = append(out, map[string]any{"name": k.Author, "fingerprint": k.Fingerprint, "vouched": k.Endorsed, "public_key": k.PublicKey})
	}
	reply(w, r, 200, map[string]any{"keys": out})
}

// apiChanges lets a device keep a copy up to date by asking only for what is
// new since the cursor it was last given.
func (s *Server) apiChanges(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	ids, cursor := s.db.Changes(since)
	items, removed := []map[string]any{}, []string{}
	for _, id := range ids {
		it, ok := s.db.Get(id)
		if !ok || it.Hidden {
			removed = append(removed, id)
		} else if it.Kind != store.Key {
			items = append(items, s.present(it).api())
		}
	}
	reply(w, r, 200, map[string]any{"items": items, "removed": removed, "cursor": cursor})
}

type pack struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	URLs  []string `json:"urls"`
	Bytes int64    `json:"bytes"` // rough size of the text, without images
}

// packs are sets of pages the web app can save for offline use.
func (s *Server) packs() []pack {
	board := pack{ID: "board", Title: "Board", URLs: []string{"/board"}}
	for i, p := range s.posts(false) {
		if i == 200 {
			break
		}
		board.URLs = append(board.URLs, p.URL)
		board.Bytes += int64(len(p.Body))
	}
	out := []pack{board}
	for _, sh := range s.shelves() {
		p := pack{ID: "shelf:" + sh.Name, Title: sh.Name}
		for _, d := range sh.Docs {
			if d.Kind == "page" {
				p.URLs = append(p.URLs, "/library/"+escapePath(d.Path))
				p.Bytes += d.Size
			}
		}
		if len(p.URLs) > 0 {
			out = append(out, p)
		}
	}
	com := pack{ID: "community", Title: "Community pages"}
	for _, p := range s.communityPages() {
		com.URLs = append(com.URLs, p.URL)
		com.Bytes += int64(len(p.Body))
	}
	if len(com.URLs) > 0 {
		out = append(out, com)
	}
	if s.config().Branding.HasContacts() {
		out = append(out, pack{ID: "contacts", Title: "Official contacts", URLs: []string{"/contacts"}})
	}
	for _, p := range s.plug.OfflinePages() {
		out = append(out, pack{ID: "x:" + strings.TrimPrefix(p.URL, "/x/"), Title: p.Title, URLs: []string{p.URL}})
	}
	for i := range out { // each page also carries a few KB of layout
		out[i].Bytes += int64(len(out[i].URLs)) * 6000
	}
	return out
}

func (s *Server) apiPacks(w http.ResponseWriter, r *http.Request) {
	reply(w, r, 200, map[string]any{"packs": s.packs()})
}

func (s *Server) apiCreate(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("post "+clientIP(r), 10, 6) {
		w.Header().Set("Retry-After", "30")
		apiError(w, r, 429, "too many posts, try again shortly")
		return
	}
	var in struct {
		Kind, Title, Body, Author, Category, Parent, Replaces string
		Images                                                []store.Image
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apiError(w, r, 400, "send a JSON object")
		return
	}
	if in.Kind == "" {
		in.Kind = store.Post
	}
	rec, err := s.contribute(store.Record{Kind: in.Kind, Title: in.Title, Body: in.Body, Author: in.Author, Category: in.Category, Parent: in.Parent, Replaces: in.Replaces, Images: in.Images})
	if err != nil {
		apiError(w, r, 400, err.Error())
		return
	}
	it, _ := s.db.Get(rec.ID)
	reply(w, r, 201, s.present(it).api())
}

func (s *Server) apiAddKey(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("post "+clientIP(r), 10, 6) {
		apiError(w, r, 429, "too many posts, try again shortly")
		return
	}
	var in struct {
		PublicKey string `json:"public_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apiError(w, r, 400, "send a JSON object")
		return
	}
	k, err := s.addKey(in.PublicKey)
	if err != nil {
		apiError(w, r, 400, err.Error())
		return
	}
	reply(w, r, 201, map[string]string{"name": k.Author, "fingerprint": k.Fingerprint})
}
