package server

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/library"
	"openoutpost/internal/plugins"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/clearsign"
)

type site struct {
	t   *testing.T
	s   *Server
	url string
	c   *http.Client
	dir string
}

func start(t *testing.T) *site {
	t.Helper()
	dir := t.TempDir()
	lib := filepath.Join(dir, "library")
	write := func(p, body string) {
		p = filepath.Join(lib, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	z, err := os.ReadFile("testdata/wiki.zim")
	if err != nil {
		t.Fatal(err)
	}
	write("wiki.zim", string(z))
	write("Medical/water.md", "---\nsource: https://health.example/water\nretrieved: 2026-02-03\n---\n# Safe water\n\nBoil it. [Filter](filter.md)\n\n![pic](pic.png) <script>bad()</script>")
	write("Medical/filter.md", "# Filters\n\nSand.")
	write("Medical/pic.png", "\x89PNG\r\n\x1a\n")
	write("Medical/page.html", "<script>1</script>")
	sum, _ := library.HashFile(filepath.Join(lib, "Medical/filter.md"))
	library.WriteSources(lib, map[string]library.SourceInfo{
		"Medical/filter.md": {Origin: "https://f.example", SHA256: sum},
		"Medical/pic.png":   {Origin: "https://p.example", SHA256: strings.Repeat("0", 64)},
	})
	s, err := New(Options{DataDir: dir, LibraryDir: lib, PluginDirs: []string{filepath.Join(dir, "plugins"), "../../plugins"}, HTTPSPort: "8443"})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	jar, _ := cookiejar.New(nil)
	return &site{t, s, ts.URL, &http.Client{Jar: jar}, dir}
}

func (x *site) do(method, path, ctype, body string, h ...string) (*http.Response, string) {
	x.t.Helper()
	req, err := http.NewRequest(method, x.url+path, strings.NewReader(body))
	if err != nil {
		x.t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for i := 0; i < len(h); i += 2 {
		req.Header.Set(h[i], h[i+1])
	}
	r, err := x.c.Do(req)
	if err != nil {
		x.t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r, string(b)
}

func (x *site) get(path string) string {
	x.t.Helper()
	r, b := x.do("GET", path, "", "")
	if r.StatusCode != 200 {
		x.t.Fatalf("GET %s: %d", path, r.StatusCode)
	}
	return b
}

func (x *site) form(path string, kv ...string) (int, string) {
	x.t.Helper()
	x.s.limit = limiter{}
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	r, b := x.do("POST", path, "application/x-www-form-urlencoded", v.Encode())
	return r.StatusCode, b
}

func (x *site) post(m map[string]string) (int, map[string]any) {
	x.t.Helper()
	x.s.limit = limiter{}
	b, _ := json.Marshal(m)
	r, body := x.do("POST", "/api/v1/posts", "application/json", string(b))
	var out map[string]any
	json.Unmarshal([]byte(body), &out)
	return r.StatusCode, out
}

func (x *site) login() {
	x.t.Helper()
	if code, _ := x.form("/operator/login", "password", x.s.FirstPassword); code != 200 {
		x.t.Fatal("login failed", code)
	}
}

func has(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("missing %q", w)
		}
	}
}

func hasNot(t *testing.T, body string, bad ...string) {
	t.Helper()
	for _, w := range bad {
		if strings.Contains(body, w) {
			t.Errorf("should not contain %q", w)
		}
	}
}

func TestReading(t *testing.T) {
	t.Parallel()
	x := start(t)
	b := x.get("/library/Medical/water.md")
	has(t, b, "Backup copy", "health.example", "2026-02-03", `href="/library/Medical/filter.md"`, `src="/files/Medical/pic.png"`)
	hasNot(t, b, "<script>bad")
	b = x.get("/read/wiki/")
	has(t, b, `href="/read/wiki/C/Burn"`)
	b = x.get("/read/wiki/C/Burn")
	has(t, b, "Backup copy", "wiki.example", "2026-01-02", `href="/read/wiki/C/Water_%28cold%29#how"`, `src="/zim/wiki/C/img/a%3Fb.png"`)
	hasNot(t, b, "alert(1)", "onclick", "tracker.example")
	if n := strings.Count(b, "<h1"); n != 1 {
		t.Errorf("%d main headings", n)
	}
	x.get("/read/wiki/C/Water_%28cold%29")
	if r, b := x.do("GET", "/read/wiki/C/Scald", "", ""); r.Request.URL.String() != x.url+"/read/wiki/C/Water_%28cold%29#how" || !strings.Contains(b, "Wet.") {
		t.Error("section redirect went to", r.Request.URL)
	}
	has(t, x.get("/api/v1/articles/wiki/C/Scald?format=text"), "Wet.")
	if x.get("/zim/wiki/C/img/a%3Fb.png") != "\x89PNG\r\n\x1a\n" {
		t.Error("image differs")
	}
	for _, p := range []string{"/zim/wiki/C/Burn", "/files/Medical/page.html"} {
		if r, _ := x.do("GET", p, "", ""); !strings.HasPrefix(r.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%s is not sandboxed", p)
		}
	}
	has(t, x.get("/search?q=burn"), "/read/wiki/C/Burn")
	has(t, x.get("/search?q=boil"), "Safe water")
	for _, p := range []string{"/files/../config.json", "/files/%2e%2e/config.json", "/library/sources.json", "/kit/..%2fconfig.json", "/read/wiki/C/none", "/x/supplies"} {
		if r, _ := x.do("GET", p, "", ""); r.StatusCode != 404 {
			t.Errorf("%s: %d", p, r.StatusCode)
		}
	}
	// Checksums are compared in the background.
	for i := 0; ; i++ {
		if d, _ := x.s.lib.Doc("Medical/pic.png"); d.Prov.Integrity == library.Changed {
			break
		} else if i > 200 {
			t.Fatal("checksum never checked")
		}
		time.Sleep(10 * time.Millisecond)
	}
	has(t, x.get("/library/Medical/pic.png"), "has changed since it was saved")
	has(t, x.get("/library/Medical/filter.md"), "Matches the checksum")
}

func TestEink(t *testing.T) {
	t.Parallel()
	x := start(t)
	_, b := x.do("GET", "/", "", "", "User-Agent", "Mozilla/5.0 (X11; Linux armv7l) Kindle/3.0+")
	has(t, b, "/static/eink.css")
	has(t, x.get("/"), "/static/style.css")
	x.form("/view", "view", "eink", "back", "//evil.example")
	has(t, x.get("/"), "/static/eink.css")
}

func TestContributionsAndModeration(t *testing.T) {
	t.Parallel()
	x := start(t)
	code, p := x.post(map[string]string{"title": "Dry well", "body": "Go **north** <img src=x onerror=1>", "author": "Sam", "category": "notice"})
	if code != 201 {
		t.Fatal(code, p)
	}
	id := p["id"].(string)
	b := x.get("/board/" + id)
	has(t, b, "Community contribution", "Nobody has checked it yet", "<strong>north</strong>")
	hasNot(t, b, "onerror")
	if code, _ := x.post(map[string]string{"kind": "reply", "parent": id, "body": "Thanks"}); code != 201 {
		t.Error("reply", code)
	}
	for _, bad := range []map[string]string{{"body": "x"}, {"kind": "mod", "title": "x"}, {"kind": "reply", "parent": "nope", "body": "x"}, {"kind": "page", "title": "x"}} {
		if code, _ := x.post(bad); code != 400 {
			t.Errorf("%v: %d", bad, code)
		}
	}
	if code, _ := x.form("/operator/moderate", "target", id, "action", "hide", "reason", "spam"); code != 403 {
		t.Error("moderation without signing in:", code)
	}
	if r, _ := x.do("POST", "/board", "application/x-www-form-urlencoded", "title=x", "Origin", "null", "Sec-Fetch-Site", "cross-site"); r.StatusCode != 403 {
		t.Error("cross-site post:", r.StatusCode)
	}

	// Pages keep history, and an edit does not inherit an endorsement.
	_, pg := x.post(map[string]string{"kind": "page", "title": "Rope", "body": "v1"})
	root := pg["id"].(string)
	x.login()
	x.form("/operator/moderate", "target", root, "action", "endorse")
	has(t, x.get("/community/"+root), "It was checked and endorsed here")
	x.post(map[string]string{"kind": "page", "title": "Rope", "body": "v2", "replaces": root})
	has(t, x.get("/community/"+root), "v2", "Nobody has checked it yet", "Versions")
	has(t, x.get("/community/"+root+"?rev="+root), "v1", "earlier version")

	var ch struct {
		Cursor  int64
		Items   []map[string]any
		Removed []string
	}
	json.Unmarshal([]byte(x.get("/api/v1/changes?since=0")), &ch)
	if len(ch.Items) != 4 {
		t.Errorf("%d items", len(ch.Items))
	}
	x.form("/operator/moderate", "target", id, "action", "hide", "reason", "spam")
	json.Unmarshal([]byte(x.get(fmt.Sprintf("/api/v1/changes?since=%d", ch.Cursor))), &ch)
	if len(ch.Removed) != 1 || ch.Removed[0] != id {
		t.Errorf("removed %v", ch.Removed)
	}
	if r, b := x.do("GET", "/export?what=board&format=txt", "", ""); r.StatusCode != 404 {
		t.Error("the only post is hidden, so there should be nothing to export:", b)
	}
	hasNot(t, x.get("/api/v1/posts"), "north")
}

func TestExport(t *testing.T) {
	t.Parallel()
	x := start(t)
	x.post(map[string]string{"title": "A & <b>", "body": "one<br>\n\n- a\n- b\n\n|x|y|\n|-|-|\n|1|2|"})
	for _, what := range []string{"board", "shelf:Medical", "zim:wiki/C/Burn"} {
		has(t, x.get("/export?format=html&what="+url.QueryEscape(what)), "<!doctype html>", `class="prov"`)
		if txt := x.get("/export?format=txt&what=" + url.QueryEscape(what)); !strings.Contains(txt, "Backup copy") && !strings.Contains(txt, "Community contribution") {
			t.Errorf("%s: no provenance in text", what)
		}
		b := x.get("/export?format=epub&what=" + url.QueryEscape(what))
		z, err := zip.NewReader(strings.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		if z.File[0].Name != "mimetype" || z.File[0].Method != zip.Store {
			t.Error("mimetype must come first, uncompressed")
		}
		for _, f := range z.File {
			if !regexp.MustCompile(`\.(xhtml|opf|ncx|xml)$`).MatchString(f.Name) {
				continue
			}
			r, _ := f.Open()
			for d := xml.NewDecoder(r); ; {
				if _, err := d.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("%s in %s: %v", f.Name, what, err)
				}
			}
		}
	}
}

func TestSigning(t *testing.T) {
	t.Parallel()
	x := start(t)
	e, err := openpgp.NewEntity("Dr Ada", "", "ada@example.org", nil)
	if err != nil {
		t.Fatal(err)
	}
	var pub, priv, msg bytes.Buffer
	w, _ := armor.Encode(&pub, openpgp.PublicKeyType, nil)
	e.Serialize(w)
	w.Close()
	w, _ = armor.Encode(&priv, openpgp.PrivateKeyType, nil)
	e.SerializePrivate(w, nil)
	w.Close()
	sw, err := clearsign.Encode(&msg, e.PrivateKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(sw, "Clinic open\n\nMondays only.")
	sw.Close()
	signed := msg.String()

	if code, b := x.form("/keys", "key", priv.String()); code != 400 || strings.Contains(b, "BEGIN PGP PRIVATE") {
		t.Error("private key must be refused and not echoed:", code)
	}
	if code, a := x.post(map[string]string{"body": signed}); code != 400 {
		t.Error("unknown key accepted", a)
	}
	if code, _ := x.form("/keys", "key", pub.String()); code != 200 {
		t.Fatal("key refused", code)
	}
	if code, _ := x.post(map[string]string{"body": strings.Replace(signed, "Mondays", "Tuesdays", 1)}); code != 400 {
		t.Error("altered text accepted")
	}
	if code, _ := x.post(map[string]string{"body": signed + "\nand more"}); code != 400 {
		t.Error("text outside the signature accepted")
	}
	code, p := x.post(map[string]string{"title": "Fake title", "author": "Mallory", "body": signed})
	if code != 201 || p["title"] != "Clinic open" || p["author"] != "Dr Ada" {
		t.Fatal(code, p)
	}
	page := "/board/" + p["id"].(string)
	has(t, x.get(page), "nobody here has confirmed")
	if code, _ := x.post(map[string]string{"body": signed}); code != 400 {
		t.Error("same signed message accepted twice")
	}
	x.login()
	k := x.s.allKeys()[0]
	x.form("/operator/moderate", "target", k.ID, "action", "endorse")
	has(t, x.get(page), "someone here has confirmed who holds the key")
	if code, _ := x.post(map[string]string{"title": "x", "author": "dr ada"}); code != 400 {
		t.Error("unsigned post used a verified name")
	}
}

func TestPlugin(t *testing.T) {
	t.Parallel()
	x := start(t)
	// A plugin that asks for nothing, then tries everything.
	dir := filepath.Join(x.dir, "plugins", "nosy")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"nosy","api":1}`), 0o644)
	os.WriteFile(filepath.Join(dir, "main.js"), []byte(`
		outpost.page("/loop", {}, function () { for (;;) {} });
		outpost.page("/", {}, function () {
			var got = [];
			[function () { outpost.storage.get("x"); }, function () { outpost.board.list(); }, function () { outpost.board.create({title: "x"}); },
			 function () { outpost.library.search("x"); }, function () { require("fs"); }].forEach(function (f, i) { try { f(); got.push(i); } catch (e) {} });
			return { json: got };
		});`), 0o644)
	x.login()
	x.form("/operator/plugin", "id", "supplies", "enable", "1")
	has(t, x.get("/"), `href="/x/supplies/"`)
	code, b := x.form("/x/supplies/", "name", "Rice <b>", "count", "4", "unit", "kg")
	if code != 200 {
		t.Fatal(code, b)
	}
	has(t, b, "Rice &lt;b&gt;", "4 kg")
	_, b = x.form("/x/supplies/", "name", "Rice <b>", "change", "1")
	has(t, b, "5 kg")
	has(t, x.get("/search?q=rice"), "5 kg in stock")
	has(t, x.get("/x/supplies/list"), `"count":5`)

	x.s.plug = plugins.New("", []fs.FS{os.DirFS(filepath.Join(x.dir, "plugins"))}, x.dir, x.s)
	x.s.plug.Load(map[string]bool{"nosy": true})
	if got := x.get("/x/nosy/"); got != "[]" {
		t.Errorf("allowed without permission: %s", got)
	}
	begun := time.Now()
	if r, _ := x.do("GET", "/x/nosy/loop", "", ""); r.StatusCode != 500 || time.Since(begun) > 10*time.Second {
		t.Error("endless loop was not stopped", r.StatusCode)
	}
	x.get("/x/nosy/")
}

func TestCertificate(t *testing.T) {
	t.Parallel()
	x := start(t)
	a, err := x.s.Authority()
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", a.TLS())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go http.Serve(l, x.s.Handler())
	ca, err := x509.ParseCertificate(a.DER())
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	conn, err := tls.Dial("tcp", l.Addr().String(), &tls.Config{RootCAs: roots, ServerName: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	leaf := conn.ConnectionState().PeerCertificates[0]
	conn.Close()
	if leaf.VerifyHostname("outpost.local") != nil || !ca.PermittedDNSDomainsCritical || len(ca.PermittedIPRanges) == 0 {
		t.Error("wrong names or missing limits")
	}
}
