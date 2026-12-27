package server

import (
	"bytes"
	"encoding/json"
	"html"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"openoutpost/internal/carry"
	"openoutpost/internal/store"
)

func (x *site) named(name string) *site {
	x.t.Helper()
	if err := x.s.update(func(c *Config) error { c.Name = name; return nil }); err != nil {
		x.t.Fatal(err)
	}
	return x
}

func (x *site) parcel(query string) []byte {
	x.t.Helper()
	r, err := http.Get(x.url + "/api/v1/parcel?" + query)
	if err != nil {
		x.t.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil || r.StatusCode != 200 || int64(len(b)) != r.ContentLength {
		x.t.Fatal(r.Status, err, len(b), r.ContentLength)
	}
	return b
}

func (x *site) drop(b []byte) (receipt, string) {
	x.t.Helper()
	r, err := http.Post(x.url+"/api/v1/parcels?runner=Ada", "application/octet-stream", bytes.NewReader(b))
	if err != nil {
		x.t.Fatal(err)
	}
	defer r.Body.Close()
	var out struct {
		receipt
		Error string
	}
	json.NewDecoder(r.Body).Decode(&out)
	return out.receipt, out.Error
}

func (x *site) trust(y *site) {
	x.s.net.change(func() {
		n := x.s.net.meet(y.s.net.id.Key, y.s.config().Name)
		n.Trust = trusted
	})
}

func (x *site) add(r store.Record) store.Record {
	x.t.Helper()
	out, err := x.s.contribute(r)
	if err != nil {
		x.t.Fatal(err)
	}
	return out
}

func TestCarrying(t *testing.T) {
	a, b, c := start(t).named("Alder"), start(t).named("Birch"), start(t).named("Cedar")
	pic, err := a.s.saveImage(testPNG(), true)
	if err != nil {
		t.Fatal(err)
	}
	post := a.add(store.Record{Kind: "post", Title: "Well is safe again", Body: "Tested twice.", Author: "Ana", Images: []store.Image{pic}})
	a.add(store.Record{Kind: "bulletin", Title: "Boil all water", Body: "Until Friday.", Category: "urgent"})
	p := a.parcel("pictures=1")

	// Nobody at Birch knows Alder yet, so its parcel waits.
	rc, e := b.drop(p)
	if e != "" || !rc.Held || rc.Waiting != 2 || rc.Added != 0 || rc.Trust != "" {
		t.Fatalf("%+v %s", rc, e)
	}
	if _, body := b.do("GET", "/", "", ""); strings.Contains(body, "Boil all water") {
		t.Error("an unconfirmed parcel was shown")
	}
	w := b.s.waiting()
	if len(w) != 1 || w[0].Code != a.s.ownCode() {
		t.Fatalf("%+v", w)
	}
	b.trust(a)
	if rc, err := b.s.accept(w[0].File); err != nil || rc.Added != 2 {
		t.Fatalf("%+v %v", rc, err)
	}
	if _, body := b.do("GET", "/", "", ""); !strings.Contains(body, "Boil all water") || !strings.Contains(body, "Alder") {
		t.Error("the bulletin is not on the front page")
	}
	if _, body := b.do("GET", "/board/"+post.ID, "", ""); !strings.Contains(body, "Sent by <strong>Alder") || !strings.Contains(body, a.s.ownCode()) {
		t.Error("the post does not say where it came from")
	}
	if r, _ := b.do("GET", "/images/"+pic.ID+".jpg", "", ""); r.StatusCode != 200 {
		t.Error("the picture did not arrive")
	}
	// The same again changes nothing.
	if rc, _ := b.drop(p); rc.Added != 0 || rc.Known != 2 || rc.Held {
		t.Errorf("%+v", rc)
	}

	// A reply travels back, and Birch's receipt means only news is sent next.
	b.add(store.Record{Kind: "reply", Parent: post.ID, Body: "Thank you", Author: "Bo"})
	a.trust(b)
	if rc, e := a.drop(b.parcel("")); e != "" || rc.Added != 1 {
		t.Fatalf("%+v %s", rc, e)
	}
	if _, body := a.do("GET", "/board/"+post.ID, "", ""); !strings.Contains(body, "Thank you") {
		t.Error("the reply did not arrive")
	}
	a.add(store.Record{Kind: "post", Title: "Second", Author: "Ana"})
	small, err := carry.Open(bytes.NewReader(a.parcel("pictures=1&for=" + strings.ReplaceAll(b.s.net.id.Key, "+", "%2B"))))
	if err != nil || small.Since == 0 || small.Count != 2 { // the new post, and Birch's reply
		t.Fatalf("%+v %v", small, err)
	}

	// Cedar trusts only Birch, but still learns that Alder wrote the post.
	c.trust(b)
	if rc, e := c.drop(b.parcel("pictures=1")); e != "" || rc.Added != 3 {
		t.Fatalf("%+v %s", rc, e)
	}
	_, body := c.do("GET", "/board/"+post.ID, "", "")
	// A note is folded away, unless it is a warning.
	has(t, body, `<details class="source" open>`)
	if !strings.Contains(body, "Says it is from Alder") || !strings.Contains(body, "Passed on by Birch") {
		t.Error("the way it came is not shown")
	}
	if _, body := c.do("GET", "/", "", ""); strings.Contains(body, "Boil all water") {
		t.Error("a bulletin from an unconfirmed outpost is on the front page")
	}

	// What Alder takes back disappears everywhere. An old parcel cannot undo it.
	if err := a.s.moderateItem(post.ID, store.Remove); err != nil {
		t.Fatal(err)
	}
	if rc, _ := b.drop(a.parcel("")); rc.Withdrawn != 1 {
		t.Errorf("%+v", rc)
	}
	b.drop(p)
	if r, _ := b.do("GET", "/board/"+post.ID, "", ""); r.StatusCode != 404 {
		t.Error("a withdrawn post is still shown")
	}
	// What Cedar's operator removed stays away too.
	if err := c.s.moderateItem(post.ID, store.Remove); err != nil {
		t.Fatal(err)
	}
	if rc, _ := c.drop(b.parcel("")); rc.Added != 1 { // only the second post
		t.Errorf("%+v", rc)
	}
	if _, ok := c.s.db.Get(post.ID); ok {
		t.Error("a removed post came back")
	}

	// Everything survives a restart.
	s2, err := store.Open(filepath.Join(b.dir, "community", "log.jsonl"))
	if err != nil || s2.Skipped != 0 {
		t.Fatal(err, s2.Skipped)
	}
	if n, m := len(s2.List(func(i store.Item) bool { return !i.Hidden })), len(b.s.db.List(func(i store.Item) bool { return !i.Hidden })); n != m || n == 0 {
		t.Errorf("%d items after a restart, %d before", n, m)
	}
	s2.Close()
}

func TestParcelTampering(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	b.trust(a)
	a.add(store.Record{Kind: "post", Title: "The bridge is closed", Author: "Ana"})
	p := a.parcel("file=Medical/water.md")
	for name, f := range map[string]func([]byte) []byte{
		"text":     func(p []byte) []byte { return bytes.Replace(p, []byte("closed"), []byte("opened"), 1) },
		"file":     func(p []byte) []byte { return bytes.Replace(p, []byte("Boil it"), []byte("Fine as"), 1) },
		"manifest": func(p []byte) []byte { return bytes.Replace(p, []byte("Alder"), []byte("Birch"), 1) },
		"cut":      func(p []byte) []byte { return p[:len(p)/2] },
		"junk":     func(p []byte) []byte { return []byte("hello") },
	} {
		if rc, e := b.drop(f(bytes.Clone(p))); e == "" || rc.Added != 0 {
			t.Errorf("%s: %+v %q", name, rc, e)
		}
	}
	for _, p := range b.s.posts(true) { // genuine items may arrive before the damage is found
		if p.Title != "The bridge is closed" {
			t.Error("stored something that was changed:", p.Title)
		}
	}
	if _, e := b.drop(b.parcel("")); !strings.Contains(e, "packed here") {
		t.Error(e)
	}
	// Someone who signs a parcel with their own key cannot sign for Alder.
	evil := start(t).named("Alder")
	if rc, e := b.drop(evil.parcel("")); e != "" || rc.Trust != "" || rc.Code == a.s.ownCode() {
		t.Errorf("%+v %s", rc, e)
	}
	// Bad contributions from a trusted outpost are still refused.
	id := a.s.net.id
	sign := func(r store.Record) carry.Line {
		x, _ := id.Sign("item", carry.Item{Type: carry.Contribution, Outpost: "Alder", Stamp: 1, Record: &r})
		return carry.Line{Signed: x}
	}
	ok := store.Record{ID: strings.Repeat("a", 20), Kind: "post", Time: 5, Title: "ok"}
	var lines []carry.Line
	for _, f := range []func(*store.Record){
		func(r *store.Record) { r.Kind = "mod" }, func(r *store.Record) { r.ID = "../x" }, func(r *store.Record) { r.Images = []store.Image{{ID: "../../x"}} },
		func(r *store.Record) { r.Title = strings.Repeat("x", 200) }, func(r *store.Record) { r.Fingerprint = "ABCD" }, func(r *store.Record) { r.Kind = "place" },
	} {
		r := ok
		f(&r)
		lines = append(lines, sign(r))
	}
	raw, _ := carry.EncodeLines(append(lines, sign(ok)))
	m := carry.Manifest{ID: strings.Repeat("b", 20), Outpost: "Alder", Made: 1, Files: []carry.File{{Path: "items.jsonl", Kind: carry.Items, Size: int64(len(raw)), SHA256: sumOf(raw)}}}
	var buf bytes.Buffer
	carry.Pack(&buf, id, m, func(carry.File) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil })
	if rc, e := b.drop(buf.Bytes()); e != "" || rc.Refused != 6 || rc.Added != 1 {
		t.Errorf("%+v %s", rc, e)
	}
	for _, bad := range []string{"library/../x", "/etc/passwd", "library/a\\b", "library/.hidden", "library/con.txt", "", "a//b", "library/x."} {
		if carry.Safe(bad) {
			t.Error("accepted path", bad)
		}
	}
}

func TestCarryingFiles(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	b.trust(a)
	put := func(x *site, name, text string) {
		f := filepath.Join(x.dir, "library", name)
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := x.s.lib.Rescan(); err != nil {
			t.Fatal(err)
		}
	}
	put(a, "Guides/ration.md", "# Rations\n\nOne loaf each.")
	put(a, "Medical/water.md", "# Safe water\n\nAlder's own words.")
	q := "file=Guides/ration.md&file=Medical/water.md"
	rc, e := b.drop(a.parcel(q))
	if e != "" || len(rc.Files) != 2 {
		t.Fatalf("%+v %s", rc, e)
	}
	if d, ok := b.s.lib.Doc("Medical/water.md"); !ok || !strings.Contains(d.Body, "Boil it") {
		t.Error("a file that was here before was replaced")
	}
	if _, ok := b.s.lib.Doc("Medical/water (Alder).md"); !ok {
		t.Error("the other file is not next to it")
	}
	if _, body := b.do("GET", "/library/Guides/ration.md", "", ""); !strings.Contains(body, "Sent by <strong>Alder") {
		t.Error("no origin on the file")
	}
	// A new version from the same outpost replaces the old one.
	put(a, "Guides/ration.md", "# Rations\n\nTwo loaves each.")
	if rc, e := b.drop(a.parcel(q)); e != "" || len(rc.Files) != 1 {
		t.Fatalf("%+v %s", rc, e)
	}
	if d, _ := b.s.lib.Doc("Guides/ration.md"); !strings.Contains(d.Body, "Two loaves") {
		t.Error("the update did not arrive")
	}
	// Passed on, it still carries Alder's signature.
	c := start(t).named("Cedar")
	c.trust(b)
	c.drop(b.parcel(q))
	if d, _ := c.s.lib.Doc("Guides/ration.md"); d.Prov.From == nil || d.Prov.From.Code != a.s.ownCode() {
		t.Errorf("%+v", d.Prov.From)
	}
}

func TestPlannedUpdates(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	b.trust(a)
	a.s.opt.Version = "9.9"
	os.MkdirAll(a.s.kitDir(), 0o755)
	if err := os.WriteFile(filepath.Join(a.s.kitDir(), programFor("9.9")), []byte("#!/bin/sh\necho 9.9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := a.parcel("program=1")
	if rc, e := b.drop(p); e != "" || rc.Program != "" || len(rc.Skipped) != 1 || len(b.s.updates()) != 0 {
		t.Fatalf("software was taken without consent: %+v %s", rc, e)
	}
	b.s.net.change(func() { b.s.net.find(a.s.net.id.Key, "").Software = true })
	if rc, e := b.drop(p); e != "" || rc.Program != "9.9" {
		t.Fatalf("%+v %s", rc, e)
	}
	u := b.s.updates()
	if len(u) != 1 || !u[0].Fits || u[0].From != "Alder" {
		t.Fatalf("%+v", u)
	}
	file, _, err := b.s.checkedProgram("9.9", true)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(file, []byte("changed"), 0o644)
	if _, _, err := b.s.checkedProgram("9.9", true); err == nil {
		t.Error("a changed program passed the check")
	}
}

func TestOutpostPages(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	a.add(store.Record{Kind: "post", Title: "Hello", Author: "Ana"})
	for _, p := range []string{"/carry/genuine", "/bulletins", "/api/v1/outposts"} {
		if r, body := a.do("GET", p, "", ""); r.StatusCode != 200 || !strings.Contains(body, a.s.ownCode()) && p != "/bulletins" {
			t.Error(p, r.StatusCode)
		}
	}
	if r, _ := b.do("GET", "/operator/outposts", "", ""); r.StatusCode != 403 {
		t.Error("anyone can manage outposts")
	}
	b.login()
	b.drop(a.parcel(""))
	r, body := b.do("GET", "/operator/outposts", "", "")
	if r.StatusCode != 200 || !strings.Contains(body, "trust this outpost") || !strings.Contains(body, a.s.ownCode()) {
		t.Fatal(r.StatusCode, "no waiting parcel")
	}
	if _, body = b.form("/operator/outposts", "do", "accept-trust", "file", b.s.waiting()[0].File, "code", a.s.ownCode()); !strings.Contains(body, "1 new") || !strings.Contains(body, "Genuine") {
		t.Error("the parcel was not taken in")
	}
	b.form("/operator/outposts", "do", "block", "code", a.s.ownCode())
	if len(b.s.posts(false)) != 0 {
		t.Error("posts from a blocked outpost are shown")
	}
	b.form("/operator/outposts", "do", "add", "code", strings.ToLower(strings.ReplaceAll(a.s.ownCode(), "-", " ")))
	if len(b.s.posts(false)) != 1 {
		t.Error("typing a code did not restore trust")
	}
	b.form("/bulletins", "title", "Curfew", "body", "At nine", "category", "urgent", "days", "1")
	if o, _ := b.s.bulletins(); len(o) != 1 || !o[0].Urgent() || o[0].Expires == 0 {
		t.Errorf("%+v", o)
	} else {
		b.form("/bulletins", "title", "Curfew lifted", "body", "Good night", "replaces", o[0].ID, "days", "1")
	}
	if o, _ := b.s.bulletins(); len(o) != 1 || o[0].Title != "Curfew lifted" {
		t.Errorf("%+v", o)
	}
}

func testPNG() []byte {
	m := image.NewRGBA(image.Rect(0, 0, 300, 200))
	for i := range m.Pix {
		m.Pix[i] = uint8(i * 7)
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}

func TestVersionIn(t *testing.T) {
	for name, want := range map[string]string{"openoutpost-0.2.0-linux-amd64": "0.2.0", "openoutpost-1.0-rc1-windows-arm64.exe": "1.0-rc1", "LICENSES.txt": "9"} {
		if got := versionIn(name, "9"); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// A runner hands over a file on the page and is offered one for the way back.
func TestCarryRoundTrip(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	a.add(store.Record{Kind: "post", Title: "Hello", Author: "Ana"})
	b.add(store.Record{Kind: "post", Title: "And back", Author: "Bo"})
	hand := func(to *site, parcel []byte) string {
		var form bytes.Buffer
		m := multipart.NewWriter(&form)
		m.WriteField("runner", "Ada")
		f, _ := m.CreateFormFile("parcel", "alder (1).parcel")
		f.Write(parcel)
		m.Close()
		r, page := to.do("POST", "/carry", m.FormDataContentType(), form.String())
		if r.StatusCode != 200 {
			t.Fatal(r.StatusCode)
		}
		return page
	}
	hasNot(t, b.get("/carry"), "Take a parcel back")
	page := hand(b, a.parcel(""))
	has(t, page, "Parcel received from Alder", "Take a parcel back to Alder")
	link := regexp.MustCompile(`/carry/parcel\?[^"]+`).FindString(page)
	r, back := b.do("GET", html.UnescapeString(link), "", "")
	if r.StatusCode != 200 || !strings.HasSuffix(r.Header.Get("Content-Disposition"), `.parcel"`) {
		t.Fatal(link, r.StatusCode)
	}
	has(t, hand(a, []byte(back)), "Parcel received from Birch", "1 waiting")
}

func TestSourceNote(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	p := a.add(store.Record{Kind: "post", Title: "Hello", Author: "Ana"})
	b.trust(a)
	b.drop(a.parcel(""))
	for _, x := range []*site{a, b} {
		has(t, x.get("/board/"+p.ID), `<details class="source"><summary>`, "Community contribution")
	}
	has(t, b.get("/board/"+p.ID), "from Alder</span>")
}
