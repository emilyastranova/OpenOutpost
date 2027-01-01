package server

import (
	"cmp"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"openoutpost/internal/accounts"
	"openoutpost/internal/library"
	"openoutpost/internal/store"
)

// A collection is a page with this category. Pages in it name it as their
// parent, so anyone may add to it, here or at another outpost, without
// changing the collection itself.
const collectionKind = "collection"

const mostOut = 2000 // pages someone can take out of a collection

type collection struct {
	post
	Pages []post
	Files []library.Doc
	Out   []post // pages that asked to be in it and were taken out
}

func isCollection(r store.Record) bool { return r.Kind == store.Page && r.Category == collectionKind }

// Collection reports whether this is a collection and not a single page.
func (p post) Collection() bool { return isCollection(p.Record) }

// ofPage finds the current version of a page or collection.
func (s *Server) ofPage(root string) (post, bool) {
	revs := s.revisions(root, false)
	if len(revs) == 0 {
		return post{}, false
	}
	return s.current(revs), true
}

// grouped sorts pages into collections. Pages whose collection is not here, or
// that were taken out of it, are loose.
func grouped(pages []post) (loose []post, cols []collection) {
	at := map[string]int{}
	for _, p := range pages {
		if p.Collection() {
			cols = append(cols, collection{post: p})
		}
	}
	slices.SortFunc(cols, func(a, b collection) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), cmp.Compare(rootOf(a.Record), rootOf(b.Record)))
	})
	for i, c := range cols {
		at[rootOf(c.Record)] = i
	}
	for _, p := range pages {
		if p.Collection() {
			continue
		}
		i, ok := at[p.Parent]
		if ok && slices.Contains(cols[i].Without, rootOf(p.Record)) {
			cols[i].Out = append(cols[i].Out, p)
			ok = false
		}
		if ok {
			cols[i].Pages = append(cols[i].Pages, p)
		} else {
			loose = append(loose, p)
		}
	}
	for _, c := range cols {
		slices.SortStableFunc(c.Pages, func(a, b post) int { return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)) })
	}
	return
}

var numbers = regexp.MustCompile(`\d+`)

// inOrder is a title to sort by, with chapter 2 before chapter 10.
func inOrder(title string) string {
	return numbers.ReplaceAllStringFunc(strings.ToLower(title), func(n string) string {
		n = strings.TrimLeft(n, "0")
		return strings.Repeat("0", max(0, 12-len(n))) + n
	})
}

// arranged is the library as people see it. Files that the operator put in a
// collection are there, and the others are on the shelf of their folder.
func (s *Server) arranged(h hiding) (shelves []shelf, loose []post, cols []collection) {
	loose, cols = grouped(h.posts(s.communityPages()))
	at := map[string]int{}
	for i, c := range cols {
		at[c.Root()] = i
	}
	for _, x := range s.shelves() {
		var left []library.Doc
		for _, d := range x.Docs {
			if i, ok := at[d.Info.Collection]; ok && d.Kind != "app" {
				cols[i].Files = append(cols[i].Files, d)
			} else {
				left = append(left, d)
			}
		}
		if len(left) > 0 {
			shelves = append(shelves, shelf{x.Name, left})
		}
	}
	for _, c := range cols {
		slices.SortStableFunc(c.Files, func(a, b library.Doc) int { return cmp.Compare(inOrder(a.Title), inOrder(b.Title)) })
	}
	return
}

// holds finds the collection a file is in.
func (s *Server) holds(d library.Doc) *post {
	if d.Info.Collection == "" || d.Kind == "app" {
		return nil
	}
	c, ok := s.ofPage(d.Info.Collection)
	if !ok || !c.Collection() || c.Root() != d.Info.Collection {
		return nil
	}
	return &c
}

// in finds the collection a page is part of.
func (s *Server) in(p post) *post {
	if p.Parent == "" || p.Kind != store.Page || p.Collection() {
		return nil
	}
	c, ok := s.ofPage(p.Parent)
	if !ok || !c.Collection() || slices.Contains(c.Without, rootOf(p.Record)) {
		return nil
	}
	return &c
}

// mayAdd reports whether someone may put pages in a collection.
func (s *Server) mayAdd(c post, by actor) bool {
	return !c.Closed || s.rightTo(rootOf(c.Record), by) != accounts.None
}

// mayCurate reports whether someone may take pages out of a collection.
func (s *Server) mayCurate(c post, by actor) bool {
	r := s.rightTo(rootOf(c.Record), by)
	return controls(r) || r == accounts.Helper
}

// open lists the collections that someone may put a page in.
func (s *Server) openTo(by actor) (out []collection) {
	_, all := grouped(s.communityPages())
	for _, c := range all {
		if s.mayAdd(c.post, by) {
			out = append(out, c)
		}
	}
	return
}

// placed settles which collection a page goes in, and what a new version of a
// collection keeps from the one before.
func (s *Server) placed(in *store.Record, r store.Record, by actor) error {
	var cur post
	if in.Replaces != "" {
		cur, _ = s.ofPage(in.Replaces)
		in.Category = cur.Category
	} else if in.Category != collectionKind {
		in.Category = ""
	}
	if isCollection(*in) {
		in.Parent, in.Closed, in.Without = "", r.Closed, cur.Without
		return nil
	}
	switch in.Parent {
	case "":
		in.Parent = cur.Parent // not mentioned, so it stays where it is
		return nil
	case "none":
		in.Parent = ""
		return nil
	case cur.Parent:
		return nil
	}
	c, ok := s.ofPage(in.Parent)
	if _, here := s.db.Raw(in.Parent); !here && r.ID != "" && imageID.MatchString(in.Parent) && !s.db.Erased(in.Parent) {
		return nil // written elsewhere, for a collection that has yet to come here
	}
	if !ok || !c.Collection() || rootOf(c.Record) != in.Parent {
		return errors.New("that collection is no longer here")
	}
	if !s.mayAdd(c, by) {
		return errors.New("only the person who started that collection and their helpers can add to it")
	}
	return nil
}

func (s *Server) showCollection(w http.ResponseWriter, r *http.Request, a article) {
	_, _, cols := s.arranged(s.hides(r))
	c := collection{post: *a.Page}
	if i := slices.IndexFunc(cols, func(x collection) bool { return rootOf(x.Record) == a.Root }); i >= 0 {
		c.Pages, c.Files, c.Out = cols[i].Pages, cols[i].Files, cols[i].Out
	}
	by := s.actor(r, "")
	s.render(w, r, 200, "collection", a.Title, "library", struct {
		article
		Col                collection
		Add, Curate, Books bool
	}{a, c, s.mayAdd(c.post, by), s.mayCurate(c.post, by), s.takesBooks()})
}

// curate takes a page out of a collection, or puts it back. The page itself
// stays in the library.
func (s *Server) curate(w http.ResponseWriter, r *http.Request) {
	if !s.mayPost(w, r) {
		return
	}
	root, page, by := r.PathValue("id"), r.FormValue("page"), s.actor(r, "")
	if by.user.IsPaused() {
		s.message(w, r, http.StatusForbidden, "Nothing was changed", full(pausedError(by.user)))
		return
	}
	c, ok := s.ofPage(root)
	p, there := s.ofPage(page)
	if !ok || !there || !c.Collection() || rootOf(c.Record) != root || p.Parent != root {
		s.notFound(w, r)
		return
	}
	if !s.mayCurate(c, by) {
		s.message(w, r, http.StatusForbidden, "Nothing was changed", "Only the person who started this collection, their helpers and librarians can choose what is in it.")
		return
	}
	it, _ := s.db.Raw(c.ID)
	rec := it.Record
	was := slices.Contains(rec.Without, page)
	rec.Without = slices.DeleteFunc(slices.Clone(rec.Without), func(x string) bool { return x == page })
	out := r.FormValue("do") == "out"
	if out {
		rec.Without = append(rec.Without, page)
	}
	if len(rec.Without) > mostOut {
		s.message(w, r, http.StatusBadRequest, "That did not work", "Too many pages were taken out of this collection.")
		return
	}
	if was != out {
		rec.ID, rec.Seq, rec.From, rec.Replaces = "", 0, nil, root
		if by.user != nil && rec.Signed == "" {
			rec.Author, rec.User, rec.Member = by.user.Shown(), by.user.Username, true
		}
		if _, err := s.db.Add(rec); err != nil {
			s.message(w, r, http.StatusInternalServerError, "That did not work", full(err))
			return
		}
	}
	http.Redirect(w, r, "/community/"+root+"#pages", http.StatusSeeOther)
}

// Root is the ID that stays the same when a page changes.
func (p post) Root() string { return rootOf(p.Record) }

// collectionNotes says what a new version of a collection did, besides its
// text.
func (s *Server) collectionNotes(old, now store.Item) (out []string) {
	name := func(id string) string {
		if p, ok := s.ofPage(id); ok {
			return "“" + p.Title + "”"
		}
		return "a page that is no longer here"
	}
	for _, id := range now.Without {
		if !slices.Contains(old.Without, id) {
			out = append(out, "Took out "+name(id)+".")
		}
	}
	for _, id := range old.Without {
		if !slices.Contains(now.Without, id) {
			out = append(out, "Put back "+name(id)+".")
		}
	}
	if now.Closed && !old.Closed {
		out = append(out, "Only helpers can add pages from here on.")
	} else if old.Closed && !now.Closed {
		out = append(out, "Everyone can add pages from here on.")
	}
	return
}
