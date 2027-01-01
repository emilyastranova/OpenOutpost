package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/clean"
	ebook "openoutpost/internal/epub"
	"openoutpost/internal/library"
	"openoutpost/internal/search"
)

// E-books open here as pages, one for each chapter.

func chapterURL(d library.Doc, n int) string {
	return "/book/" + strconv.Itoa(n+1) + "/" + escapePath(d.Path)
}

func bookFileURL(d library.Doc, name string) string {
	return "/book/file/" + escapePath(d.Path) + "?f=" + url.QueryEscape(name)
}

func bookLinks(d library.Doc) ebook.Links {
	return ebook.Links{Chapter: func(n int) string { return chapterURL(d, n) }, Media: func(f string) string { return bookFileURL(d, f) }}
}

// bookMedia is the type of a picture or recording in a book, or empty.
func bookMedia(name string) string {
	e := strings.ToLower(path.Ext(name))
	if e == ".svg" {
		return "image/svg+xml"
	}
	if t := passive[e]; strings.HasPrefix(t, "image/") || strings.HasPrefix(t, "audio/") || strings.HasPrefix(t, "video/") {
		return t
	}
	return ""
}

func (s *Server) openBook(p string) (library.Doc, *ebook.Book, bool) {
	d, ok := s.lib.Doc(p)
	if !ok || d.Kind != "book" {
		return d, nil, false
	}
	b, err := ebook.Open(d.File())
	return d, b, err == nil
}

type bookPart struct {
	N          int
	Title, URL string
}

// bookView is the front page of a book.
type bookView struct {
	Doc      library.Doc
	Author   string
	In       *post // the collection it is in
	Cover    string
	Locked   bool
	Mine     bool // the visitor added it
	Arrived  bool // just now
	First    string
	Parts    []bookPart
	Listed   bool   // the book names its chapters
	With     string // every address a copy for offline use needs
	Unpacked int64
}

func (s *Server) bookPage(w http.ResponseWriter, r *http.Request, d library.Doc) {
	_, b, ok := s.openBook(d.Path)
	if !ok {
		s.message(w, r, 500, "This book could not be opened", "The file may be damaged. A librarian can remove it and add it again.")
		return
	}
	defer b.Close()
	v := bookView{Doc: d, In: s.holds(d), Author: b.Author, Mine: s.bookMine(r, d), Arrived: r.FormValue("done") != "", Locked: b.Locked, First: chapterURL(d, 0)}
	if bookMedia(b.Cover) != "" {
		v.Cover = bookFileURL(d, b.Cover)
	}
	var with []string
	for i, c := range b.Chapters {
		v.Listed = v.Listed || c.Title != ""
		with = append(with, chapterURL(d, i))
		v.Unpacked += c.Size
	}
	for i, c := range b.Chapters {
		if c.Title != "" || !v.Listed {
			v.Parts = append(v.Parts, bookPart{i + 1, c.Title, chapterURL(d, i)})
		}
	}
	for _, m := range b.Media {
		if bookMedia(m) != "" {
			with = append(with, bookFileURL(d, m))
			v.Unpacked += b.Size(m)
		}
	}
	v.With = strings.Join(with, " ")
	s.render(w, r, 200, "book", d.Title, "library", v)
}

type chapterView struct {
	Doc        library.Doc
	Book       string // address of its front page
	N, Of      int
	Title      string
	HTML       template.HTML
	Prev, Next string
}

func (s *Server) bookChapter(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("part"))
	d, b, ok := s.openBook(r.PathValue("path"))
	if !ok {
		s.notFound(w, r)
		return
	}
	defer b.Close()
	if err != nil || n < 1 || n > len(b.Chapters) || b.Locked {
		s.notFound(w, r)
		return
	}
	c, err := b.Chapter(n-1, bookLinks(d))
	if err != nil {
		s.message(w, r, 500, "This part of the book could not be opened", "The file may be damaged. A librarian can remove it and add it again.")
		return
	}
	v := chapterView{Doc: d, Book: "/library/" + escapePath(d.Path), N: n, Of: len(b.Chapters), Title: b.Chapters[n-1].Title}
	v.HTML = template.HTML(dropTitle(c.HTML, v.Title))
	if n > 1 {
		v.Prev = chapterURL(d, n-2)
	}
	if n < len(b.Chapters) {
		v.Next = chapterURL(d, n)
	}
	title := d.Title
	if v.Title != "" {
		title = v.Title + " – " + d.Title
	}
	s.render(w, r, 200, "chapter", title, "library", v)
}

func (s *Server) bookFile(w http.ResponseWriter, r *http.Request) {
	d, b, ok := s.openBook(r.PathValue("path"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	defer b.Close()
	name := r.URL.Query().Get("f")
	t := bookMedia(name)
	if t == "" || b.Locked {
		http.NotFound(w, r)
		return
	}
	data, err := b.Read(name, 64<<20)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", t)
	w.Header().Set("Cache-Control", "max-age=3600")
	w.Header().Set("Content-Security-Policy", sandboxCSP)
	http.ServeContent(w, r, "", d.Modified(), bytes.NewReader(data))
}

// bookIndexes makes the text of books searchable. Books are small next to
// archives, so this happens by itself, in the background.
type bookIndexes struct {
	also func(*library.Library, func() bool) // more to do for new books
	dir  string
	mu   sync.Mutex
	busy bool
	more bool
	stop bool
	bad  map[string]bool
	done sync.WaitGroup
}

func newBookIndexes(dir string) *bookIndexes {
	l, _ := filepath.Glob(filepath.Join(dir, "*.tmp")) // from a build that was cut short
	n, _ := filepath.Glob(filepath.Join(dir, "*.new"))
	for _, f := range append(l, n...) {
		os.Remove(f)
	}
	return &bookIndexes{dir: dir, bad: map[string]bool{}}
}

func (x *bookIndexes) id(d library.Doc) [16]byte {
	h := sha256.Sum256(fmt.Appendf(nil, "1 %s %d %d", d.Path, d.Size, d.Modified().UnixNano()))
	return [16]byte(h[:16])
}

func (x *bookIndexes) file(d library.Doc) string {
	id := x.id(d)
	return filepath.Join(x.dir, hex.EncodeToString(id[:])+".idx")
}

// wake indexes books that are new and forgets those that are gone.
func (x *bookIndexes) wake(lib *library.Library) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.busy || x.stop {
		x.more = true
		return
	}
	x.busy = true
	x.done.Add(1)
	go func() {
		defer x.done.Done()
		for again := true; again; {
			x.round(lib)
			if x.also != nil {
				x.also(lib, x.stopped)
			}
			x.mu.Lock()
			again, x.more = x.more && !x.stop, false
			x.busy = again
			x.mu.Unlock()
		}
	}()
}

func (x *bookIndexes) stopped() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.stop
}

func (x *bookIndexes) close() {
	x.mu.Lock()
	x.stop = true
	x.mu.Unlock()
	x.done.Wait()
}

func (x *bookIndexes) round(lib *library.Library) {
	keep := map[string]bool{}
	for _, d := range lib.Docs() {
		if d.Kind != "book" {
			continue
		}
		f := x.file(d)
		keep[f] = true
		if _, err := os.Stat(f); err == nil || x.bad[f] {
			continue
		}
		if x.stopped() {
			return
		}
		if err := x.build(d, f); err != nil {
			if x.stopped() {
				return
			}
			x.bad[f] = true
			log.Printf("index %s: %v", d.Path, err)
		}
	}
	old, _ := filepath.Glob(filepath.Join(x.dir, "*.idx"))
	for _, f := range old {
		if !keep[f] {
			os.Remove(f)
		}
	}
}

func (x *bookIndexes) build(d library.Doc, to string) error {
	b, err := ebook.Open(d.File())
	if err != nil {
		return err
	}
	defer b.Close()
	ix, err := search.NewBuilder(to+".new", x.id(d))
	if err != nil {
		return err
	}
	defer ix.Abort()
	for i, c := range b.Chapters {
		if x.stopped() {
			return fmt.Errorf("stopped")
		}
		text := ""
		if !b.Locked {
			if t, err := b.Chapter(i, bookLinks(d)); err == nil {
				text = t.Text
			}
		}
		if err := ix.Add(uint32(i), c.Title, text); err != nil {
			return err
		}
	}
	if err := ix.Finish(); err != nil {
		return err
	}
	return os.Rename(to+".new", to)
}

// inBooks finds chapters that have every word.
func (s *Server) inBooks(q string, limit int, until time.Time) []hit {
	var out []hit
	words := search.Query(q)
	missing := false
	for _, d := range s.lib.Docs() {
		if d.Kind != "book" || len(words) == 0 {
			continue
		}
		if len(out) >= limit || time.Now().After(until) {
			break
		}
		x, err := search.Open(s.books.file(d))
		if err != nil {
			missing = true
			continue
		}
		found, err := x.Search(words, 3)
		x.Close()
		if err != nil || len(found) == 0 {
			continue
		}
		b, err := ebook.Open(d.File())
		if err != nil {
			continue
		}
		for _, f := range found {
			n := int(f.Entry)
			if n >= len(b.Chapters) {
				continue
			}
			h := hit{Title: b.Chapters[n].Title, URL: chapterURL(d, n), In: d.Title, Prov: d.Prov}
			if h.Title == "" {
				h.Title = d.Title
			}
			if time.Now().Before(until) {
				var c clean.Result
				if c, err = b.Chapter(n, bookLinks(d)); err == nil {
					h.Snippet = library.Snippet(c.Text, q)
				}
			}
			out = append(out, h)
		}
		b.Close()
	}
	if missing {
		s.books.wake(s.lib)
	}
	return out
}
