package server

import (
	"archive/zip"
	"bytes"
	"mime/multipart"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/library"
)

func testBook() string {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range [][2]string{
		{"META-INF/container.xml", `<container><rootfiles><rootfile full-path="b.opf"/></rootfiles></container>`},
		{"b.opf", `<package><metadata><title>Wells and pumps</title><creator>Ada Vale</creator></metadata><manifest><item id="a" href="a.xhtml"/><item id="b" href="b.xhtml"/><item id="p" href="p.png" media-type="image/png"/><item id="n" href="n.ncx"/></manifest><spine toc="n"><itemref idref="a"/><itemref idref="b"/></spine></package>`},
		{"n.ncx", `<ncx><navPoint><navLabel><text>Digging</text></navLabel><content src="a.xhtml"/></navPoint><navPoint><navLabel><text>Cleaning</text></navLabel><content src="b.xhtml"/></navPoint></ncx>`},
		{"a.xhtml", `<html><body><h1>Digging</h1><p>Dig to the water. <a href="b.xhtml">Then clean it</a></p><img src="p.png"/><script>bad()</script></body></html>`},
		{"b.xhtml", `<html><body><p>Chlorinate the borehole.</p></body></html>`},
		{"p.png", "a picture"},
	} {
		w, _ := z.Create(f[0])
		w.Write([]byte(f[1]))
	}
	z.Close()
	return b.String()
}

// send uploads files as the form does. Names and contents alternate.
func (x *site) send(path string, fields url.Values, files ...string) (int, string) {
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	for k, v := range fields {
		m.WriteField(k, v[0])
	}
	for i := 0; i < len(files); i += 2 {
		w, _ := m.CreateFormFile("file", files[i])
		w.Write([]byte(files[i+1]))
	}
	m.Close()
	r, page := x.do("POST", path, m.FormDataContentType(), b.String())
	if to := r.Header.Get("Location"); to != "" {
		page = x.get(to)
	}
	return r.StatusCode, page
}

func TestAddFiles(t *testing.T) {
	x := start(t)
	if code, _ := x.send("/operator/files/upload", nil, "a.txt", "hello"); code != 403 {
		t.Error("a visitor could add files", code)
	}
	x.login()
	big := strings.Repeat("0123456789", 100_000) // more than an ordinary form may hold
	_, page := x.send("/operator/files/upload", url.Values{"shelf": {"Old films"}, "origin": {"A studio"}, "license": {"Public domain"}},
		"../../talk one.mkv", big, "notes: 1?.dwg", "plan", "CON.txt", "words")
	has(t, page, `href="/library/Old%20films/talk%20one.mkv"`, "Talk one", `href="/library/Old%20films/notes-%201-.dwg"`, `href="/library/Old%20films/_CON.txt"`)
	hasNot(t, page, "Not added")
	d, ok := x.s.lib.Doc("Old films/talk one.mkv")
	if !ok || d.Size != 1_000_000 || d.Info.SHA256 == "" || d.Prov.Kind != library.Source || d.Prov.License != "Public domain" {
		t.Fatalf("%+v", d)
	}
	has(t, x.get("/library"), "Old films", "Talk one")
	_, page = x.send("/operator/files/upload", url.Values{"shelf": {"old films"}}, "talk one.mkv", big)
	has(t, page, "the same file is on this shelf already")
	_, page = x.send("/operator/files/upload", url.Values{"shelf": {"old films"}, "title": {"Second cut"}}, "talk one.mkv", "other")
	has(t, page, "/library/Old%20films/talk%20one%202.mkv", "Second cut")

	// Its details can be changed, and it can be removed.
	p := "Old films/talk one 2.mkv"
	if code, page := x.form("/operator/files/edit", "path", p, "title", "Third cut", "retrieved", "yesterday"); code != 400 || !strings.Contains(page, "year, month and day") {
		t.Error("took a bad date", code)
	}
	x.form("/operator/files/edit", "path", p, "title", "Third cut", "origin", "https://example.org/", "retrieved", "2020-05")
	has(t, x.get("/library/Old%20films/talk%20one%202.mkv"), "Third cut", "Backup copy", "2020-05", "Edit details or remove")
	if _, page := x.form("/operator/files/edit", "path", p, "do", "remove"); !strings.Contains(page, "Remove this file?") {
		t.Error("did not ask first")
	}
	x.form("/operator/files/edit", "path", p, "do", "remove", "sure", "1")
	if _, ok := x.s.lib.Doc(p); ok {
		t.Error("still there")
	}
	for i := 0; ; i++ {
		b, _ := os.ReadFile(filepath.Join(x.dir, "library", "sources.json"))
		if !bytes.Contains(b, []byte("talk one 2")) {
			break
		} else if i > 200 {
			t.Fatal("still in sources.json")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAddArchive(t *testing.T) {
	x := start(t)
	x.login()
	z, err := os.ReadFile("testdata/shelf.zim")
	if err != nil {
		t.Fatal(err)
	}
	_, page := x.send("/operator/files/upload", nil, "shelf_en_2024-08.zim", string(z), "half.zim", string(z[:300]), "wiki.zimaa", "x")
	has(t, page, `href="/read/shelf_en_2024-08/"`, "damaged or incomplete", "one part of a split archive")
	if _, err := os.Stat(filepath.Join(x.dir, "library", "Kiwix", "half.zim")); err == nil {
		t.Error("kept a damaged archive")
	}
	has(t, x.get("/read/shelf_en_2024-08/"), "Safe Water School")
	_, page = x.send("/operator/files/upload", nil, "shelf_en_2024-08.zim", string(z))
	has(t, page, "is in the library already")
	if l, _ := os.ReadDir(filepath.Join(x.dir, "library", ".downloads")); len(l) > 0 {
		t.Error("left something behind", l[0].Name())
	}
}

func TestLargeAppUpload(t *testing.T) {
	x := start(t)
	x.login()
	x.send("/operator/apps/upload", url.Values{"title": {"Tool"}}, "tool.exe", strings.Repeat("x", 1<<20))
	has(t, x.get("/apps"), "Tool")
}

func TestBooks(t *testing.T) {
	x := start(t)
	x.login()
	_, page := x.send("/operator/files/upload", url.Values{"shelf": {"Books"}}, "wells.epub", testBook(), "torn.epub", "nothing")
	has(t, page, "Wells and pumps")
	if d, _ := x.s.lib.Doc("Books/torn.epub"); d.Kind != "file" {
		t.Errorf("%+v", d)
	}
	has(t, x.get("/library"), "Ada Vale")
	page = x.get("/library/Books/wells.epub")
	has(t, page, "Ada Vale", `href="/book/1/Books/wells.epub">Digging`, `href="/book/2/Books/wells.epub">Cleaning`, `data-with="/book/1/Books/wells.epub /book/2/Books/wells.epub /book/file/Books/wells.epub?f=p.png"`)
	page = x.get("/book/1/Books/wells.epub")
	has(t, page, `<h1>Digging</h1>`, "Dig to the water", `href="/book/2/Books/wells.epub">Then clean it`, `src="/book/file/Books/wells.epub?f=p.png"`, `rel="next"`, "Part 1 of 2")
	hasNot(t, page, "bad()", `rel="prev"`)
	if strings.Count(page, "<h1") != 1 {
		t.Error("the heading is there twice")
	}
	if r, b := x.do("GET", "/book/file/Books/wells.epub?f=p.png", "", ""); b != "a picture" || r.Header.Get("Content-Type") != "image/png" {
		t.Error(b, r.Header)
	}
	for _, p := range []string{"/book/3/Books/wells.epub", "/book/0/Books/wells.epub", "/book/x/Books/wells.epub", "/book/1/Books/torn.epub", "/book/file/Books/wells.epub?f=b.opf", "/book/file/Books/wells.epub?f=../x.png"} {
		if r, _ := x.do("GET", p, "", ""); r.StatusCode != 404 {
			t.Error(p, r.StatusCode)
		}
	}
	for i := 0; ; i++ { // it is indexed in the background
		if page = x.get("/search?q=chlorinate+borehole"); strings.Contains(page, "/book/2/Books/wells.epub") {
			break
		} else if i > 300 {
			t.Fatal("not found inside the book")
		}
		time.Sleep(10 * time.Millisecond)
	}
	has(t, page, "Chlorinate the borehole", "Cleaning", "Wells and pumps")
	has(t, x.get("/search?q=ada+vale"), `href="/library/Books/wells.epub"`)
	x.form("/operator/files/edit", "path", "Books/wells.epub", "do", "remove", "sure", "1")
	hasNot(t, x.get("/search?q=chlorinate+borehole"), "/book/2/")
}
