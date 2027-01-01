package server

import (
	"encoding/json"
	"errors"
	"hash/crc32"
	"net/http"
	manual "openoutpost"
	"strconv"
	"strings"
	"time"

	"openoutpost/internal/carry"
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
	get("people", s.apiPeople)
	get("changes", s.apiChanges)
	get("news", s.apiNews)
	get("packs", s.apiPacks)
	get("outposts", s.apiOutposts)
	get("parcel", s.carryParcel)
	get("bulletins", func(w http.ResponseWriter, r *http.Request) {
		a, b := s.bulletins()
		a, b = s.hides(r).posts(a), s.hides(r).posts(b)
		reply(w, r, 200, map[string]any{"bulletins": apiList(a), "unconfirmed": apiList(b)})
	})
	get("places", s.placesGeoJSON)
	get("apps", s.apiApps)
	m.HandleFunc("POST /api/v1/parcels", s.apiParcelDrop)
	m.HandleFunc("POST /api/v1/posts", s.apiCreate)
	m.HandleFunc("POST /api/v1/preview", s.apiPreview)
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
	reply(w, r, status, map[string]string{"error": say(r, msg)})
}

func (s *Server) apiStatus(w http.ResponseWriter, r *http.Request) {
	cursor := s.db.Seq()
	out := map[string]any{"name": s.config().Name, "handle": s.config().handle(), "software": "openoutpost", "version": s.opt.Version, "api": 1, "app": s.speak(r).v, "guests": !s.config().AccountsOnly, "about": s.config().Branding.Tagline, "outpost": s.sid(), "address": s.ownURL(), "key": s.net.id.Key, "code": s.ownCode(), "time": time.Now().Unix(), "cursor": cursor, "pulse": s.pulse()}
	if x := s.space(); x.Known && s.DemoEvery() == "" {
		out["space"] = map[string]int64{"free": x.Free, "total": x.Total}
	}
	reply(w, r, 200, out)
}

func (s *Server) apiLibrary(w http.ResponseWriter, r *http.Request) {
	docs := []map[string]any{}
	for _, d := range s.lib.Docs() {
		in := ""
		if c := s.holds(d); c != nil {
			in = c.Root()
		}
		x := map[string]any{"collection": in, "path": d.Path, "title": d.Title, "type": d.Kind, "class": d.Class, "shelf": d.Shelf, "size": d.Size, "provenance": d.Prov, "file": "/files/" + escapePath(d.Path)}
		for k, v := range map[string]string{"author": d.Author, "isbn": d.ISBN, "series": d.Series, "publisher": d.Publisher, "published": d.Published, "summary": d.Summary} {
			if v != "" {
				x[k] = v
			}
		}
		if len(d.Subjects) > 0 {
			x["subjects"] = d.Subjects
		}
		docs = append(docs, x)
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
	hits := s.find(q, intParam(r, "limit", 20, 100), s.hides(r))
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
	m := map[string]any{"member": p.Member, "id": p.ID, "kind": p.Kind, "title": p.Title, "markdown": p.Body, "html": c.HTML, "text": c.Text, "author": p.Author, "time": p.Time, "pinned": p.Pinned, "url": p.URL, "provenance": p.Prov}
	for k, v := range map[string]string{"category": p.Category, "parent": p.Parent, "replaces": p.Replaces} {
		if v != "" {
			m[k] = v
		}
	}
	if p.Geo != nil {
		m["lat"], m["lon"] = p.Geo.Lat, p.Geo.Lon
		if p.IsRoute() {
			m["line"], m["km"] = p.Line, json.Number(p.Km())
		}
	}
	if p.Collection() {
		m["closed"] = p.Closed
	}
	if p.Expires > 0 {
		m["expires"] = p.Expires
	}
	if len(p.Tally) > 0 {
		m["reactions"] = p.Tally
	}
	if p.Edited > 0 {
		m["edited"], m["history_url"] = p.Edited, "/history/"+p.ID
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
	l := s.hides(r).posts(s.posts(false))
	reply(w, r, 200, map[string]any{"posts": apiList(l[:min(len(l), intParam(r, "limit", 50, 500))])})
}

func (s *Server) apiPages(w http.ResponseWriter, r *http.Request) {
	reply(w, r, 200, map[string]any{"pages": apiList(s.hides(r).posts(s.communityPages()))})
}

func (s *Server) apiPost(w http.ResponseWriter, r *http.Request) {
	it, ok := s.db.Get(r.PathValue("id"))
	if !ok || it.Hidden || it.Kind == store.Key {
		apiError(w, r, 404, "no such post")
		return
	}
	if it.IsEdit() { // the address of a version leads to what it is a version of
		if it, ok = s.db.Get(it.Replaces); !ok || it.Hidden {
			apiError(w, r, 404, "no such post")
			return
		}
	}
	p := s.present(it)
	if f := r.URL.Query().Get("format"); f != "" && f != "json" {
		document(w, r, p.Title, p.content(), p.Body, p.Prov)
		return
	}
	m := p.api()
	if p.Collection() {
		ids, files := []string{}, []string{}
		_, _, cols := s.arranged(s.hides(r))
		for _, c := range cols {
			if rootOf(c.Record) == rootOf(p.Record) {
				for _, x := range c.Pages {
					ids = append(ids, x.ID)
				}
				for _, d := range c.Files {
					files = append(files, d.Path)
				}
			}
		}
		m["pages"], m["files"] = ids, files
	}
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
	seen := map[string]bool{}
	for _, id := range ids {
		it, ok := s.db.Get(id)
		if ok && it.IsEdit() { // give the post or reply with its new text
			id = it.Replaces
			it, ok = s.db.Get(id)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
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
	// Pages says more about each address, so a device can keep only what it
	// wants and fetch only what changed.
	Pages []packPage `json:"pages"`
}

type packPage struct {
	URL      string `json:"url"`
	Time     int64  `json:"time,omitempty"`     // when it was added, or 0 if that means nothing
	Version  string `json:"version,omitempty"`  // changes with the page. Without one, always fetch
	Category string `json:"category,omitempty"` // for board posts
	Keep     bool   `json:"keep,omitempty"`     // pinned or endorsed by the operator
}

func (p *pack) add(bytes int64, x packPage) {
	p.URLs, p.Pages, p.Bytes = append(p.URLs, x.URL), append(p.Pages, x), p.Bytes+bytes
}

// packs are sets of pages the web app can save for offline use.
func (s *Server) packs(h hiding, l *tongue) []pack {
	board := pack{ID: "board", Title: "Board"}
	board.add(0, packPage{URL: "/board", Keep: true})
	touched := map[string]int64{} // the newest change to a post or its replies
	for _, r := range s.db.List(func(i store.Item) bool { return i.Kind == store.Reply }) {
		touched[r.Parent] = max(touched[r.Parent], r.Touched)
	}
	var newest int64
	n := 0 // on the board, after the pinned ones
	version := func(n int64) string { return strconv.FormatInt(n, 36) }
	for i, p := range h.posts(s.posts(false)) {
		if i == 2000 {
			break
		}
		board.add(int64(len(p.Body)), packPage{p.URL, p.Time, version(max(p.Touched, touched[p.ID])), p.Category, p.Pinned || p.Endorsed})
		for x := 2; x <= (p.Replies+repliesPerPage-1)/repliesPerPage; x++ {
			board.add(0, packPage{p.URL + "?page=" + strconv.Itoa(x), p.Time, version(touched[p.ID]), p.Category, p.Pinned || p.Endorsed})
		}
		if !p.Pinned { // later pages of the board itself
			n++
		}
		newest = max(newest, p.Touched, touched[p.ID])
	}
	for x := 2; x <= (n+postsPerPage-1)/postsPerPage; x++ {
		board.add(0, packPage{URL: "/board?page=" + strconv.Itoa(x), Version: version(newest) + "-" + strconv.Itoa(n), Keep: true})
	}
	out := []pack{board}
	if a, _ := s.bulletins(); len(h.posts(a)) > 0 {
		b := pack{ID: "bulletins", Title: "Bulletins"}
		b.add(0, packPage{URL: "/bulletins", Keep: true})
		out = append([]pack{b}, out...)
	}
	bas := pack{ID: "basics", Title: "Basic skills"}
	for _, g := range basics {
		b, _ := manual.Docs.ReadFile(g.File)
		bas.add(int64(len(b)), packPage{URL: "/docs/" + g.ID, Version: strconv.FormatUint(uint64(crc32.ChecksumIEEE(b)), 36), Keep: true})
	}
	out = append(out, bas)
	for _, sh := range s.shelves() {
		p := pack{ID: "shelf:" + sh.Name, Title: sh.Name}
		for _, d := range sh.Docs {
			if d.Kind == "page" {
				p.add(d.Size, packPage{URL: "/library/" + escapePath(d.Path), Time: d.Added().Unix(), Version: version(d.Modified().Unix())})
			}
		}
		if len(p.URLs) > 0 {
			out = append(out, p)
		}
	}
	com := pack{ID: "community", Title: "Community pages"}
	loose, cols := grouped(h.posts(s.communityPages()))
	for _, c := range cols { // its page lists what is in it
		newest := c.Touched
		for _, p := range c.Pages {
			newest = max(newest, p.Touched)
			loose = append(loose, p)
		}
		com.add(int64(len(c.Body)), packPage{c.URL, c.Time, version(newest) + "-" + strconv.Itoa(len(c.Pages)), "", c.Endorsed})
	}
	for _, p := range loose {
		com.add(int64(len(p.Body)), packPage{p.URL, p.Time, version(p.Touched), "", p.Endorsed})
	}
	if len(com.URLs) > 0 {
		out = append(out, com)
	}
	if l := h.posts(s.places()); len(l) > 0 {
		x := pack{ID: "places", Title: "Places on the map"}
		for _, p := range l {
			x.add(int64(len(p.Body)), packPage{p.URL, p.Time, version(p.Touched), "", p.Endorsed})
		}
		out = append(out, x)
	}
	if s.config().Branding.HasContacts() {
		c := pack{ID: "contacts", Title: "Official contacts"}
		c.add(0, packPage{URL: "/contacts", Keep: true})
		out = append(out, c)
	}
	for _, p := range s.plug.OfflinePages(h) {
		x := pack{ID: "x:" + strings.TrimPrefix(p.URL, "/x/"), Title: p.Title}
		x.add(0, packPage{URL: p.URL, Keep: true})
		for _, a := range p.Also {
			x.add(0, packPage{URL: a.URL, Time: a.Time, Version: a.Version, Keep: true})
		}
		out = append(out, x)
	}
	for i := range out { // each page also carries a few KB of layout
		out[i].Bytes += int64(len(out[i].URLs)) * 6000
		if l != nil && !strings.HasPrefix(out[i].ID, "shelf") {
			out[i].Title = l.text(out[i].Title)
		}
	}
	return out
}

func (s *Server) apiPacks(w http.ResponseWriter, r *http.Request) {
	reply(w, r, 200, map[string]any{"packs": s.packs(s.hides(r), tongueOf(r)), "layout": s.opt.Version + s.speak(r).v + s.config().Branding.version() + s.config().Name + strings.Join(s.hides(r).list(), "")})
}

func (s *Server) apiCreate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind, Title, Body, Author, Category, Parent, Replaces, Code string
		Ref, Proof                                                  string // set by devices that may send it more than once
		Written                                                     int64
		Brought                                                     bool   // for someone else
		Adding                                                      string // collections: "helpers" or anything else
		Images                                                      []store.Image
		Line                                                        string // of a route
		Lat, Lon, Days                                              any    // numbers, or text from a form
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apiError(w, r, 400, "send a JSON object")
		return
	}
	key, burst, rate := "post ", 10.0, 6.0
	if in.Written > 0 && in.Ref != "" { // all that was written while out of range
		key, burst, rate = "note ", 100, 20
	}
	if !s.limit.allow(key+visitor(clientIP(r)), burst, rate) {
		w.Header().Set("Retry-After", "30")
		apiError(w, r, 429, "too many posts, try again shortly")
		return
	}
	text := func(v any) string {
		if f, ok := v.(float64); ok {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
		t, _ := v.(string)
		return t
	}
	if in.Brought {
		p, err := s.takeNote(carry.Note{Ref: in.Ref, Kind: in.Kind, Title: in.Title, Body: in.Body, Author: in.Author, Category: in.Category, Parent: in.Parent, Lat: text(in.Lat), Lon: text(in.Lon), Line: in.Line, Days: text(in.Days), Written: in.Written, Proof: in.Proof}, in.Images, s.actor(r, ""))
		if err != nil {
			apiError(w, r, 400, err.Error())
			return
		}
		reply(w, r, 201, p)
		return
	}
	if in.Ref != "" {
		it, there, err := s.knownNote(in.Ref, in.Title, in.Body)
		if err != nil && !errors.Is(err, errOther) {
			apiError(w, r, 400, err.Error())
			return
		}
		if there { // the answer got lost, or someone else brought it
			if it.IsEdit() {
				it, _ = s.db.Raw(it.Replaces)
			}
			out := s.present(it).api()
			out["known"], out["differs"], out["owned"] = true, err != nil, in.Proof != "" && s.acc.Owner(rootOf(it.Record)).Code == in.Proof
			reply(w, r, 200, out)
			return
		}
	}
	var days int64
	if in.Kind == store.Place {
		days = expiry(text(in.Days))
	}
	if in.Kind == store.Bulletin {
		apiError(w, r, 403, "announcers publish bulletins, on the Bulletins page")
		return
	}
	if in.Kind == "" {
		in.Kind = store.Post
	}
	if in.Kind == collectionKind {
		in.Kind, in.Category = store.Page, collectionKind
	}
	rec, code, err := s.contributeAs(store.Record{ID: carry.NoteID(in.Ref), Written: written(in.Written), Closed: in.Adding == "helpers", Kind: in.Kind, Title: in.Title, Body: in.Body, Author: in.Author, Category: in.Category, Parent: in.Parent, Replaces: in.Replaces, Images: in.Images, Geo: point(text(in.Lat), text(in.Lon)), Line: in.Line, Expires: days}, s.actor(r, in.Code))
	if err != nil {
		apiError(w, r, 400, err.Error())
		return
	}
	if rec.IsEdit() {
		rec.ID = rec.Replaces
	}
	it, _ := s.db.Get(rec.ID)
	out := s.present(it).api()
	if s.owned(rec.ID, code, in.Proof) {
		out["owned"] = true // the device has the code
	} else if code != "" {
		out["code"] = code // needed to change it later, and given only once
	}
	reply(w, r, 201, out)
}

// apiPreview shows how a text would look, without keeping it.
func (s *Server) apiPreview(w http.ResponseWriter, r *http.Request) {
	var in struct{ Body string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		apiError(w, r, 400, "send a JSON object")
		return
	}
	reply(w, r, 200, map[string]any{"html": clean.HTML(library.PostedBy(in.Body, s.mentions("", 0)), nil).HTML})
}

func (s *Server) apiAddKey(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("post "+visitor(clientIP(r)), 10, 6) {
		apiError(w, r, 429, "too many posts, try again shortly")
		return
	}
	if s.config().AccountsOnly && s.user(r) == nil && s.duty(r) == 0 {
		apiError(w, r, 403, errSignIn.Error())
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
