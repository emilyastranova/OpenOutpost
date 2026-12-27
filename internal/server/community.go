package server

import (
	"errors"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"openoutpost/internal/accounts"
	"openoutpost/internal/carry"
	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/pgp"
	"openoutpost/internal/store"
)

const tooFast = "This device has sent a lot in the last minute. Wait a moment, then try again. Go back to keep what you wrote."

// Categories for board posts, in display order.
var Categories = []struct{ ID, Name string }{
	{"news", "News"}, {"notice", "Notice"}, {"need", "Need"}, {"offer", "Offer"}, {"note", "Note"},
}

func categoryName(id string) string {
	for _, c := range Categories {
		if c.ID == id {
			return c.Name
		}
	}
	return "Note"
}

// post is a contribution ready to show: a board post, reply or page revision.
type post struct {
	store.Item
	URL     string
	Label   string // category name
	Prov    library.Provenance
	Person  string // username, if they have a page here
	Face    string // address of their picture
	Replies int
	Tally   map[string]int // reactions
	Acts    []Act          // the same as buttons
	away    []string       // pictures that have not arrived here yet
	slim    bool           // without links to full-size pictures
	find    library.Finder // who is mentioned
}

func (p post) content() clean.Result {
	c := clean.HTML(library.PostedBy(p.Body, p.find), nil)
	c.HTML += gallery(p.Images, !p.slim, p.away)
	for _, im := range p.Images {
		c.Text = strings.TrimSpace(c.Text + "\n\n[Picture] " + im.Caption)
	}
	return c
}

// ImageCount describes how many pictures there are.
func (p post) ImageCount() int { return len(p.Images) }

func (p post) HTML() template.HTML { return template.HTML(p.content().HTML) }
func (p post) Text() string        { return p.content().Text }

func (s *Server) present(it store.Item) post {
	p := post{Item: it, URL: "/board/" + it.ID, Label: categoryName(it.Category)}
	key := ""
	if it.From != nil {
		key = it.From.Key
		for _, im := range it.Images {
			if _, err := os.Stat(s.imageFile(im.ID, ".jpg")); err != nil {
				p.away = append(p.away, im.ID)
			}
		}
	}
	p.find = s.mentions(key, max(it.Time, it.Edited))
	switch {
	case it.Kind == store.Page:
		p.URL = "/community/" + rootOf(it.Record)
		if p.Collection() {
			p.Label = "Collection"
		} else {
			p.Label = "Page"
		}
	case it.Kind == store.Reply:
		p.URL = "/board/" + it.Parent + "#" + it.ID
	case it.Kind == store.Place:
		p.URL = "/maps/place/" + rootOf(it.Record)
		p.Label, _ = placeKind(it.Category)
	case it.Kind == store.Bulletin:
		p.URL, p.Label = "/bulletins#"+it.ID, "Bulletin"
	}
	if it.Kind == store.Post || it.Kind == store.Reply {
		p.Tally = s.tally(it.ID)
	}
	p.Prov = library.Provenance{Kind: library.Community, Author: it.Author, Endorsed: it.Endorsed}
	p.Prov.Official = it.Kind == store.Bulletin
	p.Prov.User = it.User
	if a := s.acc.Author(it.User, it.Time); a != nil && it.From == nil {
		if !a.Suspended {
			p.Person, p.Face, p.Prov.Pronouns = a.Username, faceURL(a), a.Pronouns
		}
		if it.Fingerprint == "" { // people can change the name they go by
			p.Author, p.Prov.Author = a.Shown(), a.Shown()
		}
	}
	p.Prov.Guest = !it.Member && it.Kind != store.Bulletin && it.Fingerprint == ""
	if f := it.From; f != nil {
		s.dress(&p)
		p.Prov.From = &library.From{Outpost: f.Outpost, Code: carry.Code(f.Key), Trusted: s.net.trusts(f.Key), Endorsed: f.Endorsed, Via: via(f.Path)}
	}
	if it.Fingerprint != "" {
		p.Prov.Signature, p.Prov.Fingerprint = "signed", it.Fingerprint
		if k, ok := s.key(it.Fingerprint); ok && k.Endorsed {
			p.Prov.Signature = "vouched"
		}
	}
	return p
}

// byTime puts the newest first. Things from other outposts arrive in batches,
// long after they were written, so the order of arrival is no use for them.
func (s *Server) byTime(l []store.Item) []store.Item {
	foreign := false
	when := func(i store.Item) int64 {
		if i.From != nil { // their clock may run ahead
			return min(i.Time, i.From.Received)
		}
		return i.Time
	}
	for _, i := range l {
		foreign = foreign || i.From != nil
	}
	if foreign {
		sort.SliceStable(l, func(i, j int) bool { return when(l[i]) > when(l[j]) })
	}
	return l
}

func (s *Server) presentAll(items []store.Item) []post {
	out := make([]post, len(items))
	for i, it := range items {
		out[i] = s.present(it)
	}
	return out
}

// posts lists board posts, newest first.
func (s *Server) posts(hidden bool) []post {
	replies := s.replyCounts()
	out := s.presentAll(s.byTime(s.db.List(func(i store.Item) bool { return i.Kind == store.Post && (hidden || !i.Hidden) })))
	for i := range out {
		out[i].Replies = replies[out[i].ID]
	}
	return out
}

func (s *Server) replyCounts() map[string]int {
	out := map[string]int{}
	for _, r := range s.db.List(func(i store.Item) bool { return i.Kind == store.Reply && !i.Hidden }) {
		out[r.Parent]++
	}
	return out
}

// Excerpt is the start of the text, for a list.
func (p post) Excerpt() string { return shorten(clean.HTML(library.Posted(p.Body), nil).Text, 280) }

func rootOf(r store.Record) string {
	if r.Replaces != "" {
		return r.Replaces
	}
	return r.ID
}

// communityPages lists the current revision of each community page.
func (s *Server) communityPages() []post {
	return s.presentAll(s.latest(store.Page))
}

// latest lists the current revision of everything of one kind.
func (s *Server) latest(kind string) []store.Item {
	seen := map[string]bool{}
	var out []store.Item
	for _, i := range s.byTime(s.db.List(func(i store.Item) bool { return i.Kind == kind && !i.Hidden && s.counts(i) })) {
		if !seen[rootOf(i.Record)] {
			seen[rootOf(i.Record)] = true
			out = append(out, i)
		}
	}
	return out
}

func (s *Server) revisions(root string, hidden bool) []post {
	return s.presentAll(s.byTime(s.db.List(func(i store.Item) bool {
		return i.Kind == store.Page && rootOf(i.Record) == root && (hidden || !i.Hidden)
	})))
}

func (s *Server) key(fingerprint string) (store.Item, bool) {
	l := s.db.List(func(i store.Item) bool { return i.Kind == store.Key && i.Fingerprint == fingerprint })
	if len(l) == 0 {
		return store.Item{}, false
	}
	return l[0], true
}

func (s *Server) allKeys() []store.Item {
	return s.db.List(func(i store.Item) bool { return i.Kind == store.Key && !i.Hidden })
}

// contribute validates and stores a contribution. The web forms, the API and
// plugins all go through it.
func (s *Server) contribute(r store.Record) (store.Record, error) {
	r.Member = r.Author != ""
	out, _, err := s.contributeAs(r, actor{system: true})
	return out, err
}

// contributeAs is contribute for a visitor. A guest gets back the code for
// changing what they added.
func (s *Server) contributeAs(r store.Record, by actor) (store.Record, string, error) {
	if !by.system {
		if s.config().AccountsOnly && by.user == nil && by.duty == 0 && !by.brought {
			return r, "", errSignIn
		}
		if by.user.IsPaused() {
			return r, "", pausedError(by.user)
		}
		r.Member = by.user != nil || by.duty != 0
		if by.user != nil {
			r.Author, r.User = by.user.Shown(), by.user.Username
		}
		if r.Replaces != "" {
			old, ok := s.db.Get(r.Replaces)
			if ok && r.IsEdit() && old.Kind == r.Kind {
				if first, there := s.db.Get(rootOf(old.Record)); there {
					old = first
				}
				if err := s.mayEdit(old, by); err != nil {
					return r, "", err
				}
				r = asEdit(r, old.Record)
			} else if ok && old.Kind == r.Kind {
				if err := s.mayChange(rootOf(old.Record), by); err != nil {
					return r, "", err
				}
			}
		}
	}
	out, err := s.check(r, by)
	if err != nil {
		return out, "", err
	}
	code := ""
	if out.Replaces == "" && (out.Kind != store.Reply || by.user != nil) {
		code = s.claim(out.ID, by)
	}
	return out, code, nil
}

func (s *Server) check(r store.Record, by actor) (store.Record, error) {
	in := store.Record{Member: r.Member, User: r.User, ID: r.ID, Written: r.Written,
		Kind: r.Kind, Title: strings.Join(strings.Fields(r.Title), " "), Category: r.Category,
		Body: strings.TrimSpace(strings.ReplaceAll(r.Body, "\r\n", "\n")), Parent: r.Parent, Replaces: r.Replaces,
		Author: strings.Join(strings.Fields(r.Author), " "), Expires: r.Expires,
	}
	if !utf8.ValidString(in.Title + in.Body + in.Author) {
		return in, errors.New("the text contains characters that could not be read")
	}
	switch in.Kind {
	case store.Page:
	case store.Post:
		in.Parent = ""
	case store.Place:
		in.Parent = ""
		if r.Line != "" {
			var err error
			if in.Line, r.Geo, err = tidyLine(r.Line); err != nil {
				return in, err
			}
			if !isRouteKind(in.Category) {
				in.Category = "walk"
			}
		} else if isRouteKind(in.Category) && in.Category != "closed" {
			in.Category = "other"
		}
		if !onEarth(r.Geo) {
			return in, errors.New("say where it is, as latitude and longitude in degrees, such as 38.57331 and -109.54984")
		}
		in.Geo = &store.Geo{Lat: math.Round(r.Geo.Lat*1e6) / 1e6, Lon: math.Round(r.Geo.Lon*1e6) / 1e6}
		if name, _ := placeKind(in.Category); name == "Other" {
			in.Category = "other"
		}
	case store.Bulletin: // callers make sure this is an announcer
		in.Parent = ""
		if in.Category != "urgent" {
			in.Category = "notice"
		}
	case store.Reply:
		if p, ok := s.db.Get(in.Parent); !ok || p.Kind != store.Post || p.Hidden {
			return in, errors.New("the post you are replying to is no longer here")
		}
		in.Title, in.Category = "", ""
	default:
		return in, errors.New("kind must be post, reply, page or place")
	}
	var before store.Item
	if in.Replaces != "" {
		var ok bool
		if before, ok = s.db.Get(in.Replaces); !ok || before.Kind != in.Kind {
			return in, errors.New("what you are editing is no longer here")
		}
		in.Replaces = rootOf(before.Record)
	}
	if in.Kind == store.Page {
		if err := s.placed(&in, r, by); err != nil {
			return in, err
		}
	} else if in.Kind == store.Post {
		known := false
		for _, c := range Categories {
			known = known || c.ID == in.Category
		}
		if !known {
			in.Category = "note"
		}
	} else if in.Kind != store.Bulletin && in.Kind != store.Place {
		in.Category = ""
	}

	var err error
	if in.Images, err = s.attached(r.Images); err != nil {
		return in, err
	}

	if pgp.IsSigned(in.Body) {
		var keys []string
		for _, k := range s.allKeys() {
			keys = append(keys, k.PublicKey)
		}
		sig, err := pgp.Verify(in.Body, keys)
		if err != nil {
			return in, err
		}
		k, ok := s.key(sig.Fingerprint)
		if !ok {
			return in, pgp.ErrUnknownKey
		}
		in.Signed, in.Fingerprint, in.SignedAt, in.Author = in.Body, sig.Fingerprint, sig.Time.Unix(), k.Author
		in.Body = strings.TrimSpace(strings.ReplaceAll(sig.Text, "\r\n", "\n"))
		if in.Kind != store.Reply {
			// The title must come from the signed text, or anyone could put a
			// misleading title on someone else's signed words.
			first, rest, _ := strings.Cut(in.Body, "\n")
			in.Title, in.Body = strings.TrimSpace(strings.TrimLeft(first, "# ")), strings.TrimSpace(rest)
		}
		again := s.db.All(func(i store.Item) bool {
			return i.Fingerprint == in.Fingerprint && i.SignedAt == in.SignedAt && i.Kind != store.Key && i.Title+i.Body == in.Title+in.Body
		})
		if len(again) > 0 {
			return in, errors.New("this signed message has already been posted")
		}
	} else {
		for _, k := range s.allKeys() {
			if k.Endorsed && strings.EqualFold(k.Author, in.Author) {
				return in, errors.New("that name belongs to a verified key. Sign the message, or use a different name")
			}
		}
		if err := s.nameFree(in.Author, by); err != nil && !in.IsEdit() && !by.brought {
			return in, err
		}
	}
	if in.Author == "" {
		in.Author = "Anonymous"
	}
	switch {
	case in.Kind != store.Reply && in.Title == "":
		return in, errors.New("add a title")
	case in.Body == "" && in.Kind != store.Post && in.Kind != store.Place && !isCollection(in) && len(in.Images) == 0:
		return in, errors.New("write something first")
	case utf8.RuneCountInString(in.Title) > 140:
		return in, errors.New("keep the title under 140 characters")
	case utf8.RuneCountInString(in.Author) > 60:
		return in, errors.New("keep the name under 60 characters")
	case len(in.Body) > 100<<10:
		return in, errors.New("that is too long. Split it into parts under 100 KB")
	}
	if in.IsEdit() && in.Title == before.Title && in.Body == before.Body && in.Category == before.Category && in.Signed == before.Signed && sameImages(in.Images, before.Images) && samePlace(in, before.Record) {
		return before.Record, errSame
	}
	out, err := s.db.Add(in)
	if err == nil && in.Kind == store.Post && !in.IsEdit() && !strings.HasSuffix(in.Author, "(plugin)") {
		p := s.present(store.Item{Record: out})
		s.plug.Emit("post.created", map[string]any{"id": p.ID, "title": p.Title, "text": p.Text(), "author": p.Author, "category": p.Category, "url": p.URL})
	}
	return out, err
}

// samePlace reports whether a place was not moved, and ends when it did.
func samePlace(a, b store.Record) bool {
	return a.Line == b.Line && a.Expires == b.Expires && (a.Geo == nil) == (b.Geo == nil) && coord(a.Geo, false) == coord(b.Geo, false) && coord(a.Geo, true) == coord(b.Geo, true)
}

func (s *Server) mayPost(w http.ResponseWriter, r *http.Request) bool {
	if s.limit.allow("post "+visitor(clientIP(r)), 10, 6) {
		return s.readForm(w, r)
	}
	s.message(w, r, http.StatusTooManyRequests, "Slow down a little", tooFast)
	return false
}

// memberOnly turns guests away where stewards want accounts, and anyone whose
// posting is paused.
func (s *Server) memberOnly(w http.ResponseWriter, r *http.Request) bool {
	u := s.user(r)
	if u.IsPaused() {
		s.message(w, r, http.StatusForbidden, "Nothing was changed", full(pausedError(u)))
		return false
	}
	if !s.config().AccountsOnly || u != nil || s.duty(r) != 0 {
		return true
	}
	s.showAccount(w, r, http.StatusForbidden, accountPage{Error: full(errSignIn), Back: localPath(r.URL.RequestURI())})
	return false
}

// draft carries a rejected form back so nothing typed is lost.
type draft struct {
	Error, Title, Body, Author, Category, Replaces string
	Lat, Lon, Line                                 string // places
	Images                                         []store.Image
	Access                                         *access // when changing something
	Collection, Closed                             bool
	In                                             string // the collection a page goes in
	Cols                                           []collection
}

// draftFrom reads a submitted form. Pictures are stored right away, so they
// survive if the rest of the form needs another try.
func (s *Server) draftFrom(r *http.Request) (draft, error) {
	images, err := s.formImages(r)
	return draft{Images: images, Title: r.FormValue("title"), Body: r.FormValue("body"), Author: r.FormValue("author"), Category: r.FormValue("category"), Replaces: r.FormValue("replaces")}, err
}

// save stores what a visitor sent, and passes on the code a guest gets.
func (s *Server) save(w http.ResponseWriter, r *http.Request, rec store.Record) (store.Record, error) {
	out, code, err := s.contributeAs(rec, s.actor(r, r.FormValue("code")))
	if err == nil {
		s.keepFresh(w, r, out.ID, code)
	}
	return out, err
}

func (s *Server) accessTo(r *http.Request, id string) *access {
	it, ok := s.db.Get(id)
	if !ok {
		return nil
	}
	a := s.access(r, it)
	return &a
}

// submit turns a form into a contribution.
func (s *Server) submit(w http.ResponseWriter, r *http.Request, kind, parent string) (draft, store.Record, error) {
	d, err := s.draftFrom(r)
	rec := store.Record{Kind: kind, Title: d.Title, Body: d.Body, Author: d.Author, Category: d.Category, Replaces: d.Replaces, Parent: parent, Images: d.Images}
	if err == nil {
		rec, err = s.save(w, r, rec)
	}
	if err != nil {
		d.Error = err.Error()
		d.Access = s.accessTo(r, d.Replaces)
	}
	return d, rec, err
}

// How much of the board and of a conversation is on one page.
const (
	postsPerPage   = 20
	repliesPerPage = 30
)

func (s *Server) boardData(r *http.Request, d draft) map[string]any {
	all := s.hides(r).posts(s.posts(s.duty(r).Sees()))
	cat := r.URL.Query().Get("category")
	var pinned, rest []post
	for _, p := range all {
		if cat != "" && p.Category != cat {
			continue
		}
		if p.Pinned {
			pinned = append(pinned, p)
		} else {
			rest = append(rest, p)
		}
	}
	base := "/board?page="
	if cat != "" {
		base = "/board?category=" + url.QueryEscape(cat) + "&page="
	}
	rest, at := paged(rest, intParam(r, "page", 1, 1e6), postsPerPage, base)
	if at.Page > 1 {
		pinned = nil
	}
	s.acts(r, pinned, rest)
	return map[string]any{"Pinned": pinned, "Posts": rest, "At": at, "Categories": Categories, "Category": cat, "Draft": d}
}

func (s *Server) board(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, 200, "board", "Board", "board", s.boardData(r, draft{Category: "note"}))
}

func (s *Server) boardCreate(w http.ResponseWriter, r *http.Request) {
	if !s.mayPost(w, r) {
		return
	}
	d, rec, err := s.submit(w, r, store.Post, "")
	if err != nil {
		s.render(w, r, 400, "board", "Board", "board", s.boardData(r, d))
		return
	}
	http.Redirect(w, r, "/board/"+rec.ID, http.StatusSeeOther)
}

func (s *Server) showPost(w http.ResponseWriter, r *http.Request, status int, d draft) {
	op := s.duty(r).Sees()
	it, ok := s.db.Get(r.PathValue("id"))
	if !ok || it.Kind != store.Post || (it.Hidden && !op) {
		s.gone(w, r, r.PathValue("id"))
		return
	}
	if it.IsEdit() {
		http.Redirect(w, r, "/board/"+it.Replaces, http.StatusSeeOther)
		return
	}
	replies := s.hides(r).posts(s.presentAll(s.db.List(func(i store.Item) bool {
		return i.Kind == store.Reply && i.Parent == it.ID && (op || !i.Hidden)
	})))
	for i, j := 0, len(replies)-1; i < j; i, j = i+1, j-1 {
		replies[i], replies[j] = replies[j], replies[i]
	}
	total, page := len(replies), intParam(r, "page", 1, 1e6)
	if at := r.URL.Query().Get("at"); at != "" { // the page with one reply on it
		if i := slices.IndexFunc(replies, func(p post) bool { return p.ID == at }); i >= 0 {
			page = i/repliesPerPage + 1
		}
	}
	replies, at := paged(replies, page, repliesPerPage, "/board/"+it.ID+"?page=")
	p := s.present(it)
	p.Replies = total
	top := []post{p}
	s.acts(r, top, replies)
	mine := map[string]access{} // replies by whoever is reading
	for _, p := range replies {
		if a := s.access(r, p.Item); a.Right == accounts.Own || a.Right == accounts.ByCode {
			mine[p.ID] = a
		}
	}
	s.render(w, r, status, "post", it.Title, "board", map[string]any{"Post": top[0], "Replies": replies, "At": at, "Draft": d, "Access": s.access(r, it), "Mine": mine})
}

func (s *Server) boardPost(w http.ResponseWriter, r *http.Request) { s.showPost(w, r, 200, draft{}) }

func (s *Server) boardReply(w http.ResponseWriter, r *http.Request) {
	if !s.mayPost(w, r) {
		return
	}
	d, rec, err := s.submit(w, r, store.Reply, r.PathValue("id"))
	if err != nil {
		s.showPost(w, r, 400, d)
		return
	}
	http.Redirect(w, r, "/board/"+rec.Parent+"?at="+rec.ID+"#"+rec.ID, http.StatusSeeOther)
}

func (s *Server) communityPage(w http.ResponseWriter, r *http.Request) {
	root := r.PathValue("id")
	revs := s.revisions(root, s.duty(r).Sees())
	if len(revs) == 0 {
		s.gone(w, r, root)
		return
	}
	cur := s.current(revs)
	latest := cur.ID
	if want := r.URL.Query().Get("rev"); want != "" {
		found := false
		for _, p := range revs {
			if p.ID == want {
				cur, found = p, true
			}
		}
		if !found {
			s.notFound(w, r)
			return
		}
	}
	a := article{Title: cur.Title, HTML: cur.HTML(), Prov: cur.Prov, Page: &cur, Revs: revs, Root: root, Export: "page:" + cur.ID, Access: s.accessTo(r, revs[0].ID)}
	if cur.ID != latest {
		a.Notice = "You are reading an earlier version of this page."
		if !s.counts(cur.Item) {
			a.Notice = "This is a change suggested at another outpost. It takes effect if a librarian here endorses it."
		}
	}
	if cur.Collection() {
		s.showCollection(w, r, a)
		return
	}
	a.In = s.in(cur)
	s.render(w, r, 200, "article", cur.Title, "library", a)
}

func (s *Server) communityEdit(w http.ResponseWriter, r *http.Request) {
	d := draft{Collection: r.URL.Query().Get("collection") != "", In: r.URL.Query().Get("in")}
	title := "Write a page"
	if d.Collection {
		title = "Start a collection"
	}
	if id := r.PathValue("id"); id != "" {
		revs := s.revisions(id, false)
		if len(revs) == 0 {
			s.notFound(w, r)
			return
		}
		cur := s.current(revs)
		d.Title, d.Body, d.Replaces, d.Images, d.Access = cur.Title, cur.Body, id, cur.Images, s.accessTo(r, cur.ID)
		d.Collection, d.Closed, d.In = cur.Collection(), cur.Closed, cur.Parent
		title = "Edit " + d.Title
	}
	d.Cols = s.openTo(s.actor(r, ""))
	s.render(w, r, 200, "edit", title, "library", d)
}

func (s *Server) communitySave(w http.ResponseWriter, r *http.Request) {
	if !s.mayPost(w, r) {
		return
	}
	d, err := s.draftFrom(r)
	d.In, d.Collection, d.Closed = r.FormValue("parent"), r.FormValue("collection") != "", r.FormValue("adding") == "helpers"
	var rec store.Record
	if err == nil {
		rec = store.Record{Kind: store.Page, Title: d.Title, Body: d.Body, Author: d.Author, Replaces: d.Replaces, Images: d.Images, Parent: d.In, Closed: d.Closed}
		if d.Collection {
			rec.Category = collectionKind
		}
		rec, err = s.save(w, r, rec)
	}
	if err != nil {
		d.Error, d.Cols = err.Error(), s.openTo(s.actor(r, ""))
		s.render(w, r, 400, "edit", "Write a page", "library", d)
		return
	}
	http.Redirect(w, r, "/community/"+rootOf(rec), http.StatusSeeOther)
}

// signedOriginal returns the exact signed text so anyone can check it with
// their own copy of GnuPG instead of trusting this outpost.
func (s *Server) signedOriginal(w http.ResponseWriter, r *http.Request) {
	it, ok := s.db.Get(r.PathValue("id"))
	if !ok || (it.Hidden && !s.duty(r).Sees()) || (it.Signed == "" && it.PublicKey == "") {
		s.notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(it.Signed + it.PublicKey))
}

func (s *Server) keys(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, 200, "keys", "Signing keys", "", map[string]any{"Keys": s.allKeys(), "Error": "", "Key": ""})
}

func (s *Server) addKey(text string) (store.Record, error) {
	k, err := pgp.ParseKey(text)
	if err != nil {
		return store.Record{}, err
	}
	if len(k.Armored) > 64<<10 {
		return store.Record{}, errors.New("that key is too large. Export it with: gpg --armor --export-options export-minimal --export YOUR_NAME")
	}
	if old, ok := s.key(k.Fingerprint); ok {
		return old.Record, nil
	}
	name := []rune(strings.Join(strings.Fields(k.Name), " "))
	return s.db.Add(store.Record{Kind: store.Key, Author: string(name[:min(len(name), 60)]), Fingerprint: k.Fingerprint, PublicKey: k.Armored})
}

func (s *Server) keyAdd(w http.ResponseWriter, r *http.Request) {
	if !s.mayPost(w, r) || !s.memberOnly(w, r) {
		return
	}
	if _, err := s.addKey(r.FormValue("key")); err != nil {
		text := r.FormValue("key")
		if errors.Is(err, pgp.ErrPrivateKey) {
			text = ""
		}
		s.render(w, r, 400, "keys", "Signing keys", "", map[string]any{"Keys": s.allKeys(), "Error": err.Error(), "Key": text})
		return
	}
	http.Redirect(w, r, "/keys", http.StatusSeeOther)
}
