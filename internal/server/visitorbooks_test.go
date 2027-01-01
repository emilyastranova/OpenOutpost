package server

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openoutpost/internal/carry"
)

func (x *site) letBooks(who string) {
	x.t.Helper()
	if c, b := x.form("/operator/books", "who", who, "size", "1", "room", "3"); c != 200 || !strings.Contains(b, "Saved.") {
		x.t.Fatal(c, b)
	}
}

func TestVisitorBooks(t *testing.T) {
	x := start(t)
	ana, ben, guest := x.join("ana"), x.join("ben"), x.visitor()
	// Nobody can, until a librarian says so.
	hasNot(t, ana.get("/library"), "/books/add")
	if c, _ := ana.send("/books/add", nil, "wells.epub", testBook()); c != 403 {
		t.Error("added while it is off", c)
	}
	if c, _ := ana.form("/operator/books", "who", "guests", "size", "1", "room", "3"); c == 200 && x.s.takesBooks() {
		t.Error("anyone can change who may add books")
	}
	x.login()
	has(t, x.get("/operator/books"), `value="" checked`, `value="50"`, `value="2000"`)
	x.letBooks("accounts")
	has(t, ana.get("/library"), "/books/add")
	has(t, ana.get("/books/add"), "Adding as", "@ana", "up to 1")
	if c, b := guest.send("/books/add", nil, "wells.epub", testBook()); c != 403 || !strings.Contains(b, "Only people with an account can add books") {
		t.Error("a guest added a book", c)
	}

	c, b := ana.send("/books/add", url.Values{"license": {"Public domain"}}, "wells.epub", testBook())
	if c != 200 {
		t.Fatal(c, b)
	}
	has(t, b, "in the library now", "Community contribution", "ana", "Public domain", "/books/remove?path=Books%2fwells.epub")
	hasNot(t, b, "Added by this outpost", "Edit details")
	d, ok := x.s.lib.Doc("Books/wells.epub")
	if !ok || d.Prov.Kind != "community" || d.Prov.Author != "ana" || d.Info.Adder == "" || d.Title != "Wells and pumps" {
		t.Fatalf("%+v", d)
	}
	has(t, ana.get("/account"), `href="/library/Books/wells.epub"`)
	has(t, x.get("/operator/books"), "1 book", "Wells and pumps", "/operator/files/edit?path=Books%2fwells.epub")
	has(t, x.get("/operator"), `href="/operator/books"`, "can add books")
	// Parcels say who it is from, but not which account that is.
	claim, _, ok := carry.File{SHA256: "b", Proof: x.s.proof("a", "b", d.Info)}.Origin()
	if !ok || claim.Info.Adder != "" || claim.Info.By != "ana" {
		t.Errorf("%+v", claim)
	}

	// What does not belong in the library stays out.
	for name, body := range map[string]string{"app.apk": "x", "page.html": "<p>", "torn.epub": "nothing", "big.epub": strings.Repeat("x", 3<<20), "wells.epub": testBook()} {
		if c, _ := ana.send("/books/add", nil, name, body); c < 400 {
			t.Error("took", name, c)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(x.s.opt.LibraryDir, ".downloads", "*")); len(left) != 0 {
		t.Error("left behind", left)
	}
	if n, _ := x.s.booksAdded(); n != 1 {
		t.Error(n, "books")
	}

	// Several at once. What is wrong with one does not stop the others.
	c, b = ana.send("/books/add", nil, "two.epub", testBook()+" ", "torn.epub", "nothing", "a.pdf", "%PDF", "big.epub", strings.Repeat("x", 1<<20+5), "three.epub", testBook()+"  ", "two again.epub", testBook()+" ")
	if c != 303 && c != 200 {
		t.Error(c)
	}
	has(t, b, "What arrived", "/library/Books/two.epub", "/library/Books/three.epub", "not a readable e-book", "end in .epub", "too large. One book", "Add more")
	hasNot(t, b, "Edit details")
	if n, _ := x.s.booksAdded(); n != 4 { // the last has another name, so it stays
		t.Error(n, "books")
	}
	for _, f := range []string{"two.epub", "three.epub", "two again.epub"} {
		if d, ok := x.s.lib.Doc("Books/" + f); !ok || d.Prov.Author != "ana" || d.Info.Adder == "" {
			t.Errorf("%s: %+v", f, d)
		}
		ana.form("/books/remove", "path", "Books/"+f, "sure", "1")
	}
	hasNot(t, ben.get("/books/add?done=1"), "What arrived")

	// Only the person who added it, and librarians, can remove it.
	hasNot(t, ben.get("/library/Books/wells.epub"), "/books/remove")
	if c, _ := ben.form("/books/remove", "path", "Books/wells.epub", "sure", "1"); c != 404 {
		t.Error("someone else removed it", c)
	}
	has(t, ana.get("/books/remove?path=Books%2fwells.epub"), `action="/books/remove"`)
	ana.form("/books/remove", "path", "Books/wells.epub", "sure", "1")
	if _, err := os.Stat(filepath.Join(x.s.opt.LibraryDir, "Books", "wells.epub")); err == nil {
		t.Error("still there")
	}
	if c, _ := ana.form("/books/remove", "path", "a.md", "sure", "1"); c != 404 {
		t.Error("removed a file of the outpost", c)
	}
}

func TestGuestBooks(t *testing.T) {
	x := start(t)
	x.join("ana")
	guest := x.visitor()
	x.login()
	x.letBooks("guests")
	has(t, guest.get("/books/add"), "only a librarian can remove")
	if c, _ := guest.send("/books/add", url.Values{"author": {"ana"}}, "wells.epub", testBook()); c != 400 {
		t.Error("used the name of someone with an account", c)
	}
	in := x.startCollection("Water")
	c, b := guest.send("/books/add", url.Values{"author": {"Pat"}, "in": {in}}, "wells.epub", testBook())
	if c != 200 {
		t.Fatal(c, b)
	}
	has(t, guest.get("/community/"+in), "/books/add?in="+in)
	has(t, b, "Pat", "a guest", "Water")
	hasNot(t, b, "/books/remove")
	// Where guests cannot post, they cannot add books.
	x.s.update(func(c *Config) error { c.AccountsOnly = true; return nil })
	if c, _ := guest.send("/books/add", nil, "other.epub", testBook()); c != 403 {
		t.Error(c)
	}
	x.s.update(func(c *Config) error { c.AccountsOnly = false; return nil })
	// The space for books from visitors has an end.
	x.s.update(func(c *Config) error { c.BookRoom, c.BookSize = 1, 1; return nil })
	pad := testBook() + strings.Repeat("x", 1<<20)
	if c, b := guest.send("/books/add", nil, "pad.epub", pad); c != 507 || !strings.Contains(b, "A librarian can make room") {
		t.Error(c, b)
	}
	x.form("/operator/files/edit", "path", x.s.booksPath(), "do", "remove", "sure", "1")
	if n, _ := x.s.booksAdded(); n != 0 {
		t.Error("a librarian could not remove it")
	}
}

func (s *Server) booksPath() string {
	for _, d := range s.lib.Docs() {
		if d.Info.By != "" {
			return d.Path
		}
	}
	return ""
}
