package server

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The lists in some archives are made by scripts, which do not run here.
func TestShelfOfDocuments(t *testing.T) {
	x := start(t)
	b, err := os.ReadFile("testdata/shelf.zim")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(x.dir, "library", "shelf.zim"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	x.login()
	x.form("/operator/rescan")
	page := x.get("/read/shelf/")
	has(t, page, "Giardia: a &#39;factsheet&#39;", "Parasites &lt;b&gt;in&lt;/b&gt; water", "An agency", "Safe Water School",
		`href="/zim/shelf/C/files/Water%20%281%29.pdf" data-size="12"`, `href="/zim/shelf/C/files/b.pdf" data-size="`, "About this shelf")
	hasNot(t, page, "No result for this", "Loading…", "small program from the archive")
	if _, got := x.do("GET", "/read/shelf/C/files/Water%20%281%29.pdf", "", ""); got != "%PDF-1.4 one" {
		t.Errorf("the document gave %.80q", got)
	}
	// The documents go along in a download that has room for them.
	files := unzip(t, x.get("/export?what=zim:shelf/C/Main&format=zip"))
	if files["Water-shelf/media/1-Water-1.pdf"] != "%PDF-1.4 one" || !strings.Contains(files["Water-shelf/index.html"], `href="media/1-Water-1.pdf"`) {
		t.Errorf("the .zip has %.600q", files)
	}
	has(t, x.get("/export?what=zim:shelf/C/Main&format=html&pictures=1"), "documents left out to keep this file small: 3.")
	has(t, x.get("/search?q=giardia"), "a &#39;factsheet&#39;", "/zim/shelf/C/files/Water%20%281%29.pdf")
	has(t, x.get("/search?q=safe+water+school"), `href="/read/shelf/C/Main"`)
}

func TestParseDocuments(t *testing.T) {
	got := parseDocuments(`var DATABASE = [{'ti': "It's", 'fp': ['a\'b.pdf'], 'n': 3, 'x': None}, {"ti": "caf\u00e9 \xe9", "fp": ["c.pdf",],}, {"ti": "no file", "fp": []}];`)
	want := []shelfDoc{{Title: "It's", Files: []string{"a'b.pdf"}}, {Title: "café é", Files: []string{"c.pdf"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	for _, s := range []string{"", "[", "[{", "[{'a'", "[{'a':", "[{'a':'b", "[}", "]", "[{'ti':'x','fp':['y']}", strings.Repeat("[", 1000), "[{:1}]", `['\`, `['\u12`} {
		if got := parseDocuments(s); got != nil {
			t.Errorf("%.20q gave %+v", s, got)
		}
	}
}

func FuzzParseDocuments(f *testing.F) {
	f.Add(`var DATABASE = [{'ti': "It's", 'fp': ['a\'b.pdf'], 'n': 3, 'x': None}];`)
	f.Fuzz(func(t *testing.T, s string) { parseDocuments(s) })
}

func TestBasics(t *testing.T) {
	x := start(t)
	page, home := x.get("/shelf/basics"), x.get("/")
	has(t, home, "/shelf/basics")
	has(t, x.get("/library"), "/shelf/basics")
	for _, g := range basics {
		has(t, page, "/docs/"+g.ID)
		has(t, x.get("/docs/"+g.ID), g.Title, "/shelf/basics", "More basic skills")
		if g.ID != "DEVICE" { // which is about the outpost itself
			has(t, x.get("/docs/"+g.ID), "not from an official source")
		}
	}
	hasNot(t, x.get("/kit"), "/docs/RADIO")
	has(t, x.get("/docs/RADIO"), `href="/docs/LINKS"`, "<table")
	has(t, x.get("/docs/HUNTING"), `href="/docs/FISHING"`)
	has(t, x.get("/search?q=repeater"), "/docs/RADIO")
	has(t, x.get("/api/v1/packs"), `"/docs/WATER"`)
}
