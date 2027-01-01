package server

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fullBook is a book that says everything about itself.
func fullBook(title, author, isbn, subjects string) string {
	var pic, b bytes.Buffer
	png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 600, 900)))
	z := zip.NewWriter(&b)
	about := "<title>" + title + "</title><creator>" + author + "</creator><identifier>uuid:1</identifier><identifier>" + isbn + "</identifier><publisher>Field Press</publisher><date>2011-04-01</date><description>&lt;p&gt;All about &lt;b&gt;" + title + "&lt;/b&gt;&lt;script&gt;x&lt;/script&gt;</description>"
	for _, s := range strings.Split(subjects, "|") {
		about += "<subject>" + s + "</subject>"
	}
	for _, f := range [][2]string{
		{"META-INF/container.xml", `<container><rootfiles><rootfile full-path="b.opf"/></rootfiles></container>`},
		{"b.opf", `<package><metadata>` + about + `<meta name="calibre:series" content="Homestead"/><meta name="calibre:series_index" content="2.0"/></metadata><manifest><item id="a" href="a.xhtml"/><item id="c" href="c.png" media-type="image/png" properties="cover-image"/></manifest><spine><itemref idref="a"/></spine></package>`},
		{"a.xhtml", "<html><body><p>Text.</p></body></html>"}, {"c.png", pic.String()},
	} {
		w, _ := z.Create(f[0])
		w.Write([]byte(f[1]))
	}
	z.Close()
	return b.String()
}

func TestShelves(t *testing.T) {
	x := start(t)
	x.login()
	// Nothing has to be filled in, and no collection is needed.
	_, page := x.send("/operator/files/upload", nil, "x1.epub", fullBook("The Goat Keeper", "Ada Vale", "0-306-40615-2", "Farming; Animals|farming"), "x2.epub", fullBook("Beekeeping", "Bo Reed", "9780804429573", "Farming"), "talk.mp4", "v", "leaflet.pdf", "%PDF-1.4")
	has(t, page, "The Goat Keeper", "Ada Vale", "under Books", "under Videos", "under Documents", "/operator/files/edit?path=Books")
	d, ok := x.s.lib.Doc("Books/x1.epub")
	if !ok || d.ISBN != "9780306406157" || strings.Join(d.Subjects, ",") != "Farming,Animals" || d.Series != "Homestead 2" || d.Published != "2011" || d.Summary != "All about The Goat Keeper" || d.Info.Title != "" {
		t.Fatalf("%+v", d)
	}
	if _, ok := x.s.lib.Doc("Videos/talk.mp4"); !ok {
		t.Error("the video is somewhere else")
	}
	lib := x.get("/library")
	has(t, lib, "/shelf/books", "/shelf/videos", "/shelf/documents", "Newest books", "Beekeeping", "/cover/Books/x1.epub?v=")
	hasNot(t, lib, "/shelf/sound", "Leaflet")

	shelf := x.get("/shelf/books")
	has(t, shelf, "<option>Farming</option>", "<option>Animals</option>")
	if strings.Index(shelf, "Beekeeping") > strings.Index(shelf, "The Goat Keeper") {
		t.Error("not by title, without The")
	}
	shelf = x.get("/shelf/books?sort=author")
	if strings.Index(shelf, "Beekeeping") < strings.Index(shelf, "The Goat Keeper") {
		t.Error("not by author")
	}
	for q, want := range map[string]bool{"q=goat": true, "q=vale": true, "q=0306406152": true, "q=978-0-306-40615-7": true, "q=homestead": true, "q=animals": true, "cat=animals": true, "q=field+press": true,
		"q=reed": false, "q=zebra": false, "cat=fiction": false, "q=goat&cat=fiction": false} {
		if got := strings.Contains(x.get("/shelf/books?"+q), "/library/Books/x1.epub"); got != want {
			t.Error(q, got)
		}
	}
	has(t, x.get("/search?q=0-306-40615-2"), "The Goat Keeper")
	has(t, x.get("/library/Books/x1.epub"), "Homestead 2", "9780306406157", "/shelf/books?cat=Farming", "Field Press, 2011", "All about")
	hasNot(t, x.get("/shelf/books?q=%22%3E%3Cscript%3Ealert"), "<script>alert")
	has(t, x.get("/shelf/books?page=99&sort=nonsense"), "Beekeeping")
	if r, _ := x.do("GET", "/shelf/nonsense", "", ""); r.StatusCode != 404 {
		t.Error(r.StatusCode)
	}

	has(t, x.get("/api/v1/library"), `"isbn":"9780306406157"`, `"class":"books"`, `"author":"Ada Vale"`)

	// Covers are small, and kept until the book changes.
	r, pic := x.do("GET", coverURL(d), "", "")
	if c, _, err := image.DecodeConfig(strings.NewReader(pic)); err != nil || c.Height != 360 || !strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
		t.Error(c, err, r.Header)
	}
	if r, _ := x.do("GET", "/cover/Documents/leaflet.pdf", "", ""); r.StatusCode != 404 {
		t.Error("a cover of a leaflet", r.StatusCode)
	}

	// A librarian can correct what the file says. Only that is written down.
	edit := []string{"path", "Books/x1.epub", "title", "The Goat Keeper", "author", "Ada M. Vale", "isbn", "0306406152", "series", "Homestead 2", "subjects", "Goats, Milk"}
	if c, page := x.form("/operator/files/edit", append(edit, "isbn", "123")...); c == 400 {
		has(t, page, "not a complete ISBN")
	}
	x.form("/operator/files/edit", edit...)
	d, _ = x.s.lib.Doc("Books/x1.epub")
	if i := d.Info; i.Title != "" || i.Author != "Ada M. Vale" || i.ISBN != "" || i.Series != "" || strings.Join(i.Subjects, "|") != "Goats|Milk" {
		t.Errorf("%+v", i)
	}
	has(t, x.get("/shelf/books?cat=milk"), "Ada M. Vale")
	// PDFs can be books too.
	x.form("/operator/files/edit", "path", "Documents/leaflet.pdf", "title", "Leaflet", "isbn", "", "class", "books")
	has(t, x.get("/shelf/books"), "Leaflet")
	_, page = x.send("/operator/files/upload", url.Values{"books": {"1"}}, "novel.pdf", "%PDF-1.5")
	has(t, page, "under Books", "does not say who wrote it")
	if _, err := os.Stat(filepath.Join(x.dir, "library", "Books", "novel.pdf")); err != nil {
		t.Error(err)
	}
}

func TestLongShelf(t *testing.T) {
	x := start(t)
	dir := filepath.Join(x.dir, "library", "Talks")
	os.MkdirAll(dir, 0o755)
	for i := range shelfPage + 5 {
		os.WriteFile(filepath.Join(dir, "talk "+strings.Repeat("i", i+1)+".mp3"), []byte("x"), 0o644)
	}
	x.s.lib.Rescan()
	page := x.get("/shelf/sound?q=talk&sort=title")
	has(t, page, "Page 1 of 2", `rel="next" href="/shelf/sound?page=2&amp;q=talk&amp;sort=title"`)
	if n := strings.Count(page, `<li class="item">`); n != shelfPage {
		t.Error(n)
	}
	if n := strings.Count(x.get("/shelf/sound?q=talk&sort=title&page=2"), `<li class="item">`); n != 5 {
		t.Error(n)
	}
}
