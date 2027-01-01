package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestISBN(t *testing.T) {
	for in, want := range map[string]string{
		"0-306-40615-2": "9780306406157", "978-0-306-40615-7": "9780306406157", "urn:isbn:9780306406157": "9780306406157", "ISBN 080442957X": "9780804429573",
		"0-306-40615-3": "", "9780306406158": "", "1234": "", "": "", "uuid:aa": "", "0X06406152": "",
	} {
		if got := ISBN(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := isbn10("9780804429573"); got != "080442957X" {
		t.Error(got)
	}
}

func TestPDFDetails(t *testing.T) {
	dir := t.TempDir()
	read := func(s string) found {
		f := filepath.Join(dir, "x.pdf")
		os.WriteFile(f, []byte(s), 0o644)
		return fromPDF(f)
	}
	pad := strings.Repeat("0123456789abcde\n", 200_000) // the details are at the end of a large file
	f := read("%PDF-1.4\n" + pad + "7 0 obj\n<< /Title (Well \\(and pump\\) care\\056) /Author <FEFF00C10064> >>\nendobj\ntrailer << /Info 7 0 R >>")
	if f.title != "Well (and pump) care." || f.author != "Ád" {
		t.Errorf("%+v", f)
	}
	f = read("%PDF-1.4\n1 0 obj\n<< /Title (Microsoft Word - a.doc) >>\nendobj\n<dc:title><rdf:Alt><rdf:li xml:lang=\"x-default\">Goats &amp; sheep</rdf:li></rdf:Alt></dc:title><pdfx:isbn>0-306-40615-2</pdfx:isbn> trailer << /Info 1 0 R >>")
	if f.title != "Goats & sheep" || f.ISBN != "9780306406157" {
		t.Errorf("%+v", f)
	}
	for _, s := range []string{"", "%PDF", "/Info 1 0 R 1 0 obj /Title (", "/Info 1 0 R 1 0 obj /Title (\\", "/Info 1 0 R 1 0 obj /Title <zz> endobj", "/Info 1 0 R 1 0 obj /Title"} {
		if f := read(s); f.title != "" {
			t.Errorf("%q gave %q", s, f.title)
		}
	}
}

func TestClasses(t *testing.T) {
	for _, c := range []struct {
		d    Doc
		want string
	}{
		{Doc{Path: "General/a.epub", Kind: "book"}, Books}, {Doc{Path: "x/a.mobi", Kind: "file"}, Books},
		{Doc{Path: "x/a.pdf", Kind: "pdf"}, Documents}, {Doc{Path: "Books/a.pdf", Kind: "pdf", Shelf: "Books"}, Books},
		{Doc{Path: "x/a.pdf", Kind: "pdf", Details: Details{ISBN: "9780306406157"}}, Books},
		{Doc{Path: "x/a.pdf", Kind: "pdf", Info: SourceInfo{Class: Books}}, Books},
		{Doc{Path: "x/a.mp4", Kind: "video", Info: SourceInfo{Class: Books}}, Videos}, {Doc{Path: "x/a.dwg", Kind: "file"}, Others},
	} {
		if got := classOf(&c.d); got != c.want {
			t.Error(c.d.Path, got, c.want)
		}
	}
}
