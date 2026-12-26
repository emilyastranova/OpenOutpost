package epub

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t testing.TB, files map[string]string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, s := range files {
		w, _ := z.Create(n)
		w.Write([]byte(s))
	}
	z.Close()
	f := filepath.Join(t.TempDir(), "a.epub")
	if err := os.WriteFile(f, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

const container = `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/book.opf"/></rootfiles></container>`

func sample() map[string]string {
	return map[string]string{
		"META-INF/container.xml": container,
		"OEBPS/book.opf": `<?xml version="1.0" encoding="utf-8"?><package xmlns="http://www.idpf.org/2007/opf"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:title> Wells &amp;
 pumps </dc:title><dc:creator>Ada</dc:creator><dc:creator>Bo</dc:creator><dc:language>en</dc:language><meta property="dcterms:modified">2026-12-26T00:00:00Z</meta><link rel="record" href="x"/><meta name="cover" content="c"/></metadata>
<manifest><item id="x" href="Text/cover.xhtml" media-type="application/xhtml+xml"/><item id="a" href="Text/one%20well.xhtml" media-type="application/xhtml+xml"/><item id="b" href="Text/two.xhtml" media-type="application/xhtml+xml"/>
<item id="c" href="Images/c.png" media-type="image/png"/><item id="gone" href="Images/gone.png" media-type="image/png"/><item id="n" href="toc.ncx" media-type="application/x-dtbncx+xml"/></manifest>
<spine toc="n"><itemref idref="x"/><itemref idref="a"/><itemref idref="a"/><itemref idref="b"/><itemref idref="none"/></spine></package>`,
		"OEBPS/toc.ncx": `<ncx><navMap><navPoint><navLabel><text>Digging</text></navLabel><content src="Text/one%20well.xhtml#s"/><navPoint><navLabel><text>Deeper</text></navLabel><content src="Text/one%20well.xhtml#t"/></navPoint></navPoint>
<navPoint><navLabel><text>Caf&#233;</text></navLabel><content src="Text/two.xhtml"/></navPoint></navMap></ncx>`,
		"OEBPS/Text/cover.xhtml": `<html><head><title/></head><body><svg xmlns:xlink="x" viewBox="0 0 1 1"><g><image width="1" xlink:href="../Images/c.png"/></g></svg><p>Front</p></body></html>`,
		"OEBPS/Text/one well.xhtml": `<html><head><title>t</title><script src="x.js"/></head><body><a id="s"/><h1>Digging</h1><p onclick="x()">Dig <a href="two.xhtml#n1">deep</a>, <a href="../../../../etc/passwd">not here</a>, <a href="https://example.org/">site</a>.</p>
<p/><img src="../Images/c.png"/><img src="../Images/none.png"/><script>alert(1)</script></body></html>`,
		"OEBPS/Text/two.xhtml": `<html><body><p id="n1">Pump.</p></body></html>`,
		"OEBPS/Images/c.png":   "png",
	}
}

var links = Links{Chapter: func(n int) string { return "/c/" + string(rune('0'+n)) }, Media: func(p string) string { return "/m/" + p }}

func TestBook(t *testing.T) {
	b, err := Open(write(t, sample()))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.Title != "Wells & pumps" || b.Author != "Ada, Bo" || b.Cover != "OEBPS/Images/c.png" || b.Locked || len(b.Media) != 1 {
		t.Errorf("%+v", b)
	}
	if len(b.Chapters) != 3 || b.Chapters[0].Title != "" || b.Chapters[1].Title != "Digging" || b.Chapters[2].Title != "Café" {
		t.Fatalf("%+v", b.Chapters)
	}
	c, err := b.Chapter(0, links)
	if err != nil || !strings.Contains(c.HTML, `src="/m/OEBPS/Images/c.png"`) || !strings.Contains(c.HTML, "Front") {
		t.Errorf("%v %s", err, c.HTML)
	}
	c, _ = b.Chapter(1, links)
	for _, s := range []string{`<a id="s"></a><h1>`, `href="/c/2#n1"`, `href="https://example.org/"`, `/m/OEBPS/Images/c.png`} {
		if !strings.Contains(c.HTML, s) {
			t.Errorf("no %s in %s", s, c.HTML)
		}
	}
	for _, s := range []string{"passwd", "none.png", "alert", "onclick"} {
		if strings.Contains(c.HTML, s) {
			t.Errorf("%s in %s", s, c.HTML)
		}
	}
	if _, err := b.Chapter(3, links); err == nil {
		t.Error("a chapter past the end")
	}
}

func TestNewerContents(t *testing.T) {
	f := sample()
	delete(f, "OEBPS/toc.ncx")
	f["OEBPS/book.opf"] = strings.Replace(f["OEBPS/book.opf"], `<item id="gone"`, `<item id="nav" href="nav.xhtml" properties="nav" media-type="application/xhtml+xml"/><item id="gone"`, 1)
	f["OEBPS/nav.xhtml"] = `<html xmlns:epub="e"><body><nav epub:type="landmarks"><a href="Text/two.xhtml">Wrong</a></nav><nav epub:type="toc"><ol><li><a href="Text/one%20well.xhtml">The <b>first</b> well</a></li></ol></nav><nav epub:type="page-list"><a href="Text/two.xhtml">12</a></nav></body></html>`
	f["META-INF/encryption.xml"] = `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/></EncryptedData></encryption>`
	b, err := Open(write(t, f))
	if err != nil {
		t.Fatal(err)
	}
	if b.Chapters[1].Title != "The first well" || b.Chapters[2].Title != "" || b.Locked {
		t.Errorf("%+v", b.Chapters)
	}
	b.Close()
	f["META-INF/encryption.xml"] = `<encryption><EncryptedData><enc:EncryptionMethod Algorithm='http://www.w3.org/2001/04/xmlenc#aes128-cbc'/></EncryptedData></encryption>`
	if b, err = Open(write(t, f)); err != nil || !b.Locked {
		t.Error("a locked book was not noticed", err)
	}
	b.Close()
}

func TestBadBooks(t *testing.T) {
	for _, f := range []map[string]string{{}, {"META-INF/container.xml": "<x"}, {"META-INF/container.xml": container}, {"META-INF/container.xml": container, "OEBPS/book.opf": "<package></package>"}} {
		if _, err := Open(write(t, f)); err == nil {
			t.Errorf("opened %v", f)
		}
	}
	big := sample()
	big["OEBPS/Text/two.xhtml"] = strings.Repeat("a", mostChapter+1)
	b, err := Open(write(t, big))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err := b.Chapter(2, links); err == nil {
		t.Error("took a chapter without limit")
	}
}

func FuzzBook(f *testing.F) {
	s := sample()
	f.Add(s["OEBPS/book.opf"], s["OEBPS/toc.ncx"], s["OEBPS/Text/one well.xhtml"])
	f.Fuzz(func(t *testing.T, opf, ncx, page string) {
		s := sample()
		s["OEBPS/book.opf"], s["OEBPS/toc.ncx"], s["OEBPS/Text/one well.xhtml"] = opf, ncx, page
		if b, err := Open(write(t, s)); err == nil {
			for i := range b.Chapters {
				if c, err := b.Chapter(i, links); err == nil && strings.Contains(strings.ToLower(c.HTML), "<script") {
					t.Error(c.HTML)
				}
			}
			b.Close()
		}
	})
}
