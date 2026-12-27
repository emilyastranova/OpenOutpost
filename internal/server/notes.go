package server

import (
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/carry"
	"openoutpost/internal/store"
)

// People write away from the outpost too. Their device sends it the next time
// it is in range, or someone else brings it for them: in a parcel, from their
// own device, or by sound. It may come in all of these ways, so everything has
// an ID that its writer's device has already chosen.

const mostNoteBytes = 48 << 20 // of pictures in one parcel, which are held in memory

var (
	errGone   = errors.New("it was removed here")
	errOther  = errors.New("an earlier copy of it came first, with a different text")
	proofForm = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// posted says what became of something written away from the outpost.
type posted struct {
	Ref   string `json:"ref"`
	Title string `json:"title"`
	URL   string `json:"url,omitempty"`
	Known bool   `json:"known,omitempty"` // it was here already
	Error string `json:"error,omitempty"`
	Later bool   `json:"later,omitempty"` // there was too much at once
}

// known finds something that came before with the same reference.
func (s *Server) knownNote(ref, title, body string) (it store.Item, there bool, err error) {
	id := carry.NoteID(ref)
	if id == "" {
		return it, false, errors.New("not a valid reference")
	}
	if s.db.Erased(id) {
		return it, false, errGone
	}
	it, there = s.db.Raw(id)
	if there && !it.IsEdit() && it.Signed == "" && (it.Body != strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n")) || it.Kind != store.Reply && it.Title != strings.Join(strings.Fields(title), " ")) {
		return it, true, errOther
	}
	return it, there, nil
}

// guestName is the name to show for what someone else brought. Nobody proved
// that a member wrote it, so it must not look as if they had.
func (s *Server) guestName(name string) string {
	name = strings.Join(strings.Fields(strings.ToValidUTF8(name, "")), " ")
	taken := s.nameFree(name, actor{}) != nil || slices.ContainsFunc(s.allKeys(), func(k store.Item) bool { return k.Endorsed && strings.EqualFold(k.Author, name) })
	if taken {
		name = clip(strings.ReplaceAll(strings.ReplaceAll(name, "(", ""), ")", ""), 38) + " (name not checked)"
	}
	return name
}

// owned gives something to whoever knows the code behind the proof, and
// reports whether that was needed.
func (s *Server) owned(id, code, proof string) bool {
	if code == "" || !proofForm.MatchString(proof) {
		return false
	}
	if err := s.acc.SetOwner(id, func(o *accounts.Owner) { o.Code = proof }); err != nil {
		log.Printf("could not record who added %s: %v", id, err)
		return false
	}
	return true
}

// written checks the time that a device says something was written.
func written(t int64) int64 {
	if now := time.Now().Unix(); t > now-3600 || t < now-3*365*86400 {
		return 0 // just now, or its clock is wrong
	}
	return t
}

// takeNote posts what someone brought for another person.
func (s *Server) takeNote(n carry.Note, images []store.Image, by actor) (posted, error) {
	out := posted{Ref: n.Ref, Title: clip(n.Title, 80)}
	if out.Title == "" {
		out.Title = shorten(n.Body, 60)
	}
	it, there, err := s.knownNote(n.Ref, n.Title, n.Body)
	if err != nil {
		return out, err
	}
	if there {
		out.Known, out.URL = true, s.present(it).URL
		return out, nil
	}
	if s.config().AccountsOnly && by.user == nil && by.duty == 0 {
		return out, errSignIn
	}
	if by.user.IsPaused() {
		return out, pausedError(by.user)
	}
	rec := store.Record{ID: carry.NoteID(n.Ref), Written: written(n.Written), Kind: n.Kind, Title: n.Title, Body: n.Body, Author: s.guestName(n.Author), Category: n.Category, Parent: n.Parent, Images: images}
	switch n.Kind {
	case collectionKind:
		rec.Kind, rec.Category = store.Page, collectionKind
	case store.Place:
		rec.Geo, rec.Line, rec.Expires = point(n.Lat, n.Lon), n.Line, expiry(n.Days)
	case store.Post, store.Reply, store.Page:
	default:
		return out, errors.New("this cannot be posted by someone else")
	}
	rec, code, err := s.contributeAs(rec, actor{brought: true})
	if errors.Is(err, store.ErrExists) {
		out.Known, err = true, nil
	}
	if err != nil {
		return out, err
	}
	s.owned(rec.ID, code, n.Proof)
	if it, ok := s.db.Raw(carry.NoteID(n.Ref)); ok {
		out.URL = s.present(it).URL
	}
	return out, nil
}

// noteOrder puts first what others in the same parcel belong to.
func noteOrder(a, b carry.Note) int {
	rank := func(n carry.Note) int { return slices.Index([]string{store.Reply, store.Page}, n.Kind) }
	if x, y := rank(a), rank(b); x != y {
		return x - y
	}
	return int(max(-1, min(1, a.Written-b.Written)))
}

// notes is what a parcel brought along of these.
type notes struct {
	list     []carry.Note
	pictures map[string][]byte
	size     int
}

func (n *notes) picture(f carry.File, r io.Reader) error {
	if f.Size > maxUpload || n.size+int(f.Size) > mostNoteBytes {
		return nil // those posts are refused, and stay with the runner
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if n.pictures == nil {
		n.pictures = map[string][]byte{}
	}
	n.pictures[f.Path], n.size = b, n.size+len(b)
	return nil
}

// takeNotes posts what a parcel brought, and adds it to the receipt.
func (s *Server) takeNotes(r *http.Request, rc *receipt) {
	by := s.actor(r, "")
	slices.SortStableFunc(rc.notes.list, noteOrder)
	for _, n := range rc.notes.list {
		p, err := posted{Ref: n.Ref, Title: clip(n.Title, 80)}, error(nil)
		if !s.limit.allow("note "+visitor(clientIP(r)), 100, 20) {
			p.Later, err = true, errors.New("too much at once. Hand it over again in a few minutes")
		}
		var images []store.Image
		if _, there, _ := s.knownNote(n.Ref, n.Title, n.Body); err == nil && !there && !(s.config().AccountsOnly && by.user == nil && by.duty == 0) {
			images, err = s.notePictures(n, rc.notes.pictures)
		}
		if err == nil {
			p, err = s.takeNote(n, images, by)
		}
		if err != nil {
			p.Error = strings.TrimSuffix(err.Error(), ".")
		}
		if p.Title == "" {
			p.Title = shorten(n.Body, 60)
		}
		rc.Posted = append(rc.Posted, p)
	}
	rc.notes = notes{}
}

func (s *Server) notePictures(n carry.Note, files map[string][]byte) (out []store.Image, err error) {
	if len(n.Pictures) > maxImages {
		return nil, errors.New("it has too many pictures")
	}
	for _, x := range n.Pictures {
		b, ok := files[x.File]
		if !ok {
			return nil, errors.New("its pictures are missing or too large")
		}
		im, err := s.saveImage(b, false)
		if err != nil {
			return nil, err
		}
		im.Caption = x.Caption
		out = append(out, im)
	}
	return out, nil
}

func (rc receipt) count(f func(posted) bool) (n int) {
	for _, p := range rc.Posted {
		if f(p) {
			n++
		}
	}
	return
}

// New counts what was posted for people, and Before what was here already.
func (rc receipt) New() int {
	return rc.count(func(p posted) bool { return p.Error == "" && !p.Known })
}
func (rc receipt) Before() int {
	return rc.count(func(p posted) bool { return p.Error == "" && p.Known })
}
