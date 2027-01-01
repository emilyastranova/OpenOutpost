package server

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	ebook "openoutpost/internal/epub"
	"openoutpost/internal/library"
)

// People who are no librarians can add e-books, if a librarian lets them. They
// are marked as from the community, like pages.

const (
	booksByMembers = "accounts"
	booksByAll     = "guests"
	bookSize       = 50   // MB for one book
	bookRoom       = 2000 // MB for all that visitors add
	booksAtOnce    = 20
)

// bookLimits gives the most that one book, and all of them, may hold.
func (c Config) bookLimits() (one, all int64) {
	one, all = int64(c.BookSize), int64(c.BookRoom)
	if one <= 0 {
		one = bookSize
	}
	if all <= 0 {
		all = bookRoom
	}
	return one << 20, all << 20
}

// takesBooks reports whether visitors can add books at all, and takesBooksFrom
// whether this one can without signing in first.
func (s *Server) takesBooks() bool {
	b := s.config().Books
	return s.DemoEvery() == "" && (b == booksByMembers || b == booksByAll)
}

func (s *Server) takesBooksFrom(r *http.Request) bool {
	c := s.config()
	return s.takesBooks() && (s.user(r) != nil || s.duty(r) != 0 || c.Books == booksByAll && !c.AccountsOnly)
}

// booksAdded counts what visitors added.
func (s *Server) booksAdded() (n int, size int64) {
	for _, d := range s.lib.Docs() {
		if d.Info.By != "" && d.Info.Code == "" {
			n++
			size += d.Size
		}
	}
	return
}

// mayAddBook turns away whoever cannot add one, and says why.
func (s *Server) mayAddBook(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case !s.takesBooks():
		s.message(w, r, http.StatusForbidden, "Only librarians add books here", "You can ask one to add yours. Who does what lists them.")
	case !s.takesBooksFrom(r):
		s.showAccount(w, r, http.StatusForbidden, accountPage{Error: "Only people with an account can add books here. Sign in first.", Back: "/books/add"})
	default:
		return s.memberOnly(w, r)
	}
	return false
}

func (s *Server) bookAdd(w http.ResponseWriter, r *http.Request) {
	if !s.mayAddBook(w, r) {
		return
	}
	_, _, cols := s.arranged(s.hides(r))
	by := s.actor(r, "")
	var open []collection
	for _, c := range cols {
		if s.mayAdd(c.post, by) {
			open = append(open, c)
		}
	}
	one, all := s.config().bookLimits()
	_, used := s.booksAdded()
	s.render(w, r, 200, "addbook", "Add books", "library", map[string]any{"Cols": open, "In": r.FormValue("in"), "Most": one, "Left": max(0, all-used), "Many": booksAtOnce, "Came": s.came(r.FormValue("done"))})
}

func (s *Server) bookTake(w http.ResponseWriter, r *http.Request) {
	if !s.mayAddBook(w, r) {
		return
	}
	refuse := func(status int, why string) {
		w.Header().Set("Connection", "close") // the rest of a large file is not wanted
		s.message(w, r, status, "Nothing was added", why)
	}
	if !s.limit.allow("book "+visitor(clientIP(r)), 10, 1) {
		refuse(http.StatusTooManyRequests, tooFast)
		return
	}
	one, all := s.config().bookLimits()
	_, used := s.booksAdded()
	if left := all - used; left <= 0 || r.ContentLength > left+1<<20 {
		refuse(http.StatusInsufficientStorage, "There is not enough room left for books from visitors. A librarian can make room.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, min(all-used, booksAtOnce*one)+1<<20)
	m, err := r.MultipartReader()
	if err != nil {
		refuse(400, "Choose a file first.")
		return
	}
	by := s.actor(r, "")
	info := library.SourceInfo{By: "Anonymous", Guest: true}
	if by.user != nil {
		info.By, info.Guest, info.Adder = by.user.Username, false, by.user.ID
	} else if by.duty != 0 {
		info.By, info.Guest = operator, false
	}
	var came []arrival
	keep := map[string]library.SourceInfo{}
	status, size := 400, int64(0)
	for {
		p, err := m.NextPart()
		if err != nil {
			if err != io.EOF && (len(came) == 0 || came[len(came)-1].Error == "") {
				came = append(came, arrival{Name: say(r, "The rest"), Error: "the connection was lost before everything arrived"})
			}
			break
		}
		if p.FormName() != "file" {
			if len(came) > 0 { // what comes after the books is too late for them
				continue
			}
			b, _ := io.ReadAll(io.LimitReader(p, 4000))
			switch v := strings.TrimSpace(string(b)); p.FormName() {
			case "in":
				if c, ok := s.collectionAt(v); ok && s.mayAdd(c, by) {
					info.Collection = v
				}
			case "license":
				info.License = clip(v, 100)
			case "author":
				if info.Guest && v != "" {
					if err := s.nameFree(v, by); err != nil {
						refuse(400, full(err))
						return
					}
					info.By = clip(v, 60)
				}
			}
			continue
		}
		if p.FileName() == "" {
			continue
		}
		if len(came) == booksAtOnce {
			came = append(came, arrival{Name: say(r, "The rest"), Error: fmt.Sprintf("you can add %d books at a time", booksAtOnce)})
			break
		}
		a, i := arrival{Name: p.FileName()}, info
		if !strings.EqualFold(path.Ext(p.FileName()), ".epub") {
			a.Error = "only e-books that end in .epub can be added here. A librarian can add other files"
		} else if rel, err := s.takeUpload(p, &i, min(one, all-used-size), goodBook); err != nil {
			if large := (*http.MaxBytesError)(nil); errors.Is(err, errTooLarge) || errors.As(err, &large) {
				status = http.StatusRequestEntityTooLarge
				if err = fmt.Errorf("it is too large. One book can hold up to %s here", sizeText(one)); all-used-size < one {
					status = http.StatusInsufficientStorage
					err = errors.New("there is not enough room left for books from visitors. A librarian can make room")
				}
			}
			a.Error = err.Error()
		} else {
			a.Rel, keep[rel] = rel, i
			if st, err := os.Stat(filepath.Join(s.opt.LibraryDir, filepath.FromSlash(rel))); err == nil {
				size += st.Size()
			}
		}
		came = append(came, a)
	}
	switch {
	case len(came) == 0:
		refuse(400, "Choose a file first.")
		return
	case len(came) == 1 && came[0].Error != "":
		refuse(status, full(errors.New(came[0].Error)))
		return
	}
	s.arrived(keep)
	to := "/books/add?done=" + s.arrivals.set(came)
	if len(came) == 1 {
		if d, ok := s.lib.Doc(came[0].Rel); ok { // straight to the book
			to = "/library/" + escapePath(d.Path) + "?done=1"
		}
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// goodBook looks at a book before it goes in the library.
func goodBook(file string) error {
	b, err := ebook.Open(file)
	if err != nil {
		return errors.New("this is not a readable e-book. The file may be damaged")
	}
	defer b.Close()
	if b.Locked {
		return errors.New("this book is locked by the shop that sold it, so nobody else could open it")
	}
	return nil
}

// bookMine reports whether a visitor added this book themselves.
func (s *Server) bookMine(r *http.Request, d library.Doc) bool {
	u := s.user(r)
	return u != nil && !u.IsPaused() && d.Info.Adder == u.ID && d.Info.Code == ""
}

// bookRemove lets people take back a book that they added.
func (s *Server) bookRemove(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lib.Doc(r.FormValue("path"))
	if !ok || !s.bookMine(r, d) {
		s.notFound(w, r)
		return
	}
	if r.Method != http.MethodPost || r.FormValue("sure") == "" {
		s.render(w, r, 200, "removefile", "Remove this file?", "library", map[string]any{"Doc": d, "Title": d.Title, "To": "/books/remove"})
		return
	}
	if err := s.lib.RemoveDoc(d); err != nil {
		s.message(w, r, 500, "The file could not be removed", err.Error())
		return
	}
	http.Redirect(w, r, "/library", http.StatusSeeOther)
}

// booksOf lists what someone added.
func (s *Server) booksOf(id string) (out []library.Doc) {
	for _, d := range s.lib.Docs() {
		if d.Info.Adder == id && d.Info.Code == "" {
			out = append(out, d)
		}
	}
	return
}

// bookRules saves who may add books.
func (s *Server) bookRules(w http.ResponseWriter, r *http.Request) {
	who := r.FormValue("who")
	one, err1 := strconv.Atoi(r.FormValue("size"))
	all, err2 := strconv.Atoi(r.FormValue("room"))
	if err1 != nil || err2 != nil || one < 1 || one > 2000 || all < one || all > 1e6 {
		s.message(w, r, 400, "Nothing was changed", "One book can hold 1 to 2000 MB, and all of them together at least as much as one.")
		return
	}
	if who != booksByMembers && who != booksByAll {
		who = ""
	}
	if err := s.update(func(c *Config) error { c.Books, c.BookSize, c.BookRoom = who, one, all; return nil }); err != nil {
		s.message(w, r, 500, "Nothing was changed", err.Error())
		return
	}
	http.Redirect(w, r, "/operator/books?saved=1", http.StatusSeeOther)
}

// arrived records new files and shows them in the library.
func (s *Server) arrived(keep map[string]library.SourceInfo) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for rel, i := range keep {
			if err := s.lib.Record(rel, i); err != nil {
				log.Print("library: ", err)
			}
		}
		if err := s.lib.Rescan(); err != nil {
			log.Print("library: ", err)
		}
		s.idx.refresh()
		s.books.wake(s.lib)
	}()
	select { // a check of a very large file may have to end first
	case <-done:
	case <-time.After(10 * time.Second):
	}
}
