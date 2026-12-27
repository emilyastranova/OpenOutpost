package server

import (
	"errors"
	"net/http"
	"slices"

	"openoutpost/internal/accounts"
	"openoutpost/internal/diff"
	"openoutpost/internal/store"
)

var (
	errNotAuthor = errors.New("only the person who wrote this can edit it")
	errSame      = errors.New("nothing was changed")
)

// mayEdit reports whether someone may change the words of a post or reply.
// That is only for its author. Moderators can hide it.
func (s *Server) mayEdit(old store.Item, by actor) error {
	if x := s.acc.Right(old.ID, by.user, by.code); old.From != nil || x != accounts.Own && x != accounts.ByCode {
		return errNotAuthor
	}
	return nil
}

// asEdit fills in what an edit cannot change.
func asEdit(in, old store.Record) store.Record {
	in.Replaces, in.Parent = old.ID, old.Parent
	in.Author, in.User, in.Member = old.Author, old.User, old.Member
	return in
}

func sameImages(a, b []store.Image) bool {
	return slices.EqualFunc(a, b, func(x, y store.Image) bool { return x.ID == y.ID && x.Caption == y.Caption })
}

// boardEdit is the form for changing a post or reply, and what takes it in.
func (s *Server) boardEdit(w http.ResponseWriter, r *http.Request) {
	it, ok := s.db.Get(r.PathValue("id"))
	if !ok || it.IsEdit() || it.Hidden || it.Kind != store.Post && it.Kind != store.Reply {
		s.notFound(w, r)
		return
	}
	d := draft{Title: it.Title, Body: it.Body, Category: it.Category, Images: it.Images, Replaces: it.ID}
	if it.Signed != "" {
		d.Body = it.Signed
	}
	show := func(status int) {
		s.render(w, r, status, "editpost", "Edit", "board", map[string]any{"Post": s.present(it), "Draft": d, "Categories": Categories,
			"Mine": s.mayEdit(it, s.actor(r, "")) == nil, "HasCode": s.acc.Owner(it.ID).Code != ""})
	}
	if r.Method != http.MethodPost {
		show(http.StatusOK)
		return
	}
	if !s.mayPost(w, r) {
		return
	}
	d, err := s.draftFrom(r)
	d.Replaces = it.ID
	if err == nil {
		_, err = s.save(w, r, store.Record{Kind: it.Kind, Title: d.Title, Body: d.Body, Category: d.Category, Images: d.Images, Replaces: it.ID})
	}
	if err != nil && !errors.Is(err, errSame) {
		d.Error = err.Error()
		show(http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, s.present(it).URL, http.StatusSeeOther)
}

// version is one step in the history of something.
type version struct {
	post
	First     bool
	NewTitle  []diff.Part
	NewBody   []diff.Part
	NewKind   string   // the category it moved to
	Notes     []string // collections: what went out or came back, and who may add
	Moved     bool     // places: somewhere else on the map
	Came      []store.Image
	Went      []store.Image
	Unchanged bool
}

// history shows every version of something and what each one changed.
func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	it, ok := s.db.Raw(id)
	if !ok || it.Hidden && !s.duty(r).Sees() || it.Kind == store.Key || it.Kind == store.Bulletin {
		s.notFound(w, r)
		return
	}
	if root := rootOf(it.Record); root != id {
		http.Redirect(w, r, "/history/"+root, http.StatusSeeOther)
		return
	}
	list := []store.Item{it}
	if it.Kind == store.Post || it.Kind == store.Reply {
		list = append(list, s.db.Versions(id)...)
	} else {
		later := s.byTime(s.db.List(func(i store.Item) bool { return i.Kind == it.Kind && i.Replaces == id && s.counts(i) }))
		slices.Reverse(later)
		list = append(list, later...)
	}
	if !s.duty(r).Sees() {
		list = slices.DeleteFunc(list, func(i store.Item) bool { return i.Hidden })
	}
	out := make([]version, len(list))
	for i, x := range list {
		v := version{post: s.present(x), First: i == 0}
		if i > 0 {
			old := list[i-1]
			if old.Title != x.Title {
				v.NewTitle = diff.Words(old.Title, x.Title)
			}
			if old.Body != x.Body {
				v.NewBody = diff.Words(old.Body, x.Body)
			}
			if old.Category != x.Category {
				v.NewKind = v.Label
			}
			v.Moved = old.Geo != nil && x.Geo != nil && (*old.Geo != *x.Geo || old.Line != x.Line)
			v.Came, v.Went = without(x.Images, old.Images), without(old.Images, x.Images)
			v.Notes = s.collectionNotes(old, x)
			v.Unchanged = v.Notes == nil && v.NewTitle == nil && v.NewBody == nil && v.NewKind == "" && !v.Moved && len(v.Came)+len(v.Went) == 0
		}
		out[len(list)-1-i] = v // newest first
	}
	now := s.present(it)
	if x, ok := s.db.Get(id); ok {
		now = s.present(x)
	}
	s.render(w, r, http.StatusOK, "history", "History", map[string]string{store.Place: "maps", store.Page: "library"}[it.Kind], map[string]any{"Now": now, "Versions": out})
}

func without(a, b []store.Image) []store.Image {
	var out []store.Image
	for _, x := range a {
		if !slices.ContainsFunc(b, func(y store.Image) bool { return x.ID == y.ID }) {
			out = append(out, x)
		}
	}
	return out
}

// deletePage asks before something is deleted. The form on it goes to own.
func (s *Server) deletePage(w http.ResponseWriter, r *http.Request) {
	it, ok := s.db.Get(r.PathValue("id"))
	if !ok || rootOf(it.Record) != it.ID || it.Kind == store.Key || it.Kind == store.Bulletin {
		s.notFound(w, r)
		return
	}
	if x := s.rightTo(it.ID, s.actor(r, "")); !controls(x) || x == right {
		s.message(w, r, http.StatusForbidden, "Nothing was changed", "Only the person who added this can delete it. A moderator can hide it.")
		return
	}
	p := s.present(it)
	s.render(w, r, http.StatusOK, "delete", "Delete", "", map[string]any{"Item": p, "Text": shorten(p.Text(), 200)})
}
