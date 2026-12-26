package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/carry"

	"openoutpost/internal/store"
)

func TestBehindProxy(t *testing.T) {
	p, err := ParseProxies("127.0.0.1, 10.0.0.0/8,::1")
	if err != nil || len(p) != 3 {
		t.Fatal(p, err)
	}
	if _, err := ParseProxies("nginx"); err == nil {
		t.Error("a name was taken for an address")
	}
	s := &Server{opt: Options{Proxies: p}}
	for _, c := range []struct {
		from, forwarded, proto, want string
		secure                       bool
	}{
		{"127.0.0.1:5", "203.0.113.9", "https", "203.0.113.9", true},
		{"127.0.0.1:5", "1.1.1.1, 203.0.113.9", "http", "203.0.113.9", false}, // the first one is made up
		{"127.0.0.1:5", "203.0.113.9, 10.1.2.3", "https", "203.0.113.9", true},
		{"[::1]:5", "2001:db8::7", "https", "2001:db8::7", true},
		{"127.0.0.1:5", "nonsense", "https", "127.0.0.1", true},
		{"198.51.100.1:5", "203.0.113.9", "https", "198.51.100.1", false}, // not a proxy
		{"127.0.0.1:5", "", "https", "127.0.0.1", false},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.from
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		r.Header.Set("X-Forwarded-Proto", c.proto)
		out := s.behindProxy(r)
		if clientIP(out) != c.want || (out.TLS != nil) != c.secure {
			t.Errorf("%+v: %s %v", c, clientIP(out), out.TLS != nil)
		}
	}
	if visitor("2001:db8::1") != visitor("2001:db8::ffff") || visitor("2001:db8::1") == visitor("2001:db8:0:1::1") || visitor("192.0.2.1") == visitor("192.0.2.2") {
		t.Error("visitors are not told apart as they should be")
	}
}

func TestPublicDemo(t *testing.T) {
	dir := t.TempDir()
	open := func(o Options) *Server {
		o.LibraryDir, o.PluginDirs = filepath.Join(dir, "library"), []string{"../../plugins"}
		s, err := New(o)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := open(Options{DataDir: dir, Idle: true})
	if err := first.AddDemo(); err != nil {
		t.Fatal(err)
	}
	password := first.FirstPassword
	first.Close()
	log := filepath.Join(dir, "community", "log.jsonl")
	before, _ := os.ReadFile(log)

	at, err := CopyForDemo(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := open(Options{DataDir: at, Idle: true})
	if err := s.RenewDemo(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open(Options{DataDir: at, Idle: true, Demo: 6 * time.Hour})
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	x := &site{t: t, s: s, url: ts.URL, c: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}

	has(t, x.get("/"), "This is a public demo", "every 6 hours")
	if strings.Contains(x.get("/"), `href="/operator"`) {
		t.Error("the demo points to the operator pages")
	}
	form := "application/x-www-form-urlencoded"
	for _, c := range [][4]string{
		{"GET", "/operator", "", ""},
		{"POST", "/operator/login", form, "password=" + password},
		{"POST", "/carry", "multipart/form-data; boundary=x", "--x--"},
		{"POST", "/api/v1/parcels", "text/plain", "x"},
	} {
		if r, _ := x.do(c[0], c[1], c[2], c[3]); r.StatusCode != http.StatusForbidden || r.Header.Get("X-Robots-Tag") == "" {
			t.Error(c[0], c[1], r.StatusCode)
		}
	}
	// Not even with a session made elsewhere with the same key.
	r := httptest.NewRequest("GET", "/", nil)
	exp := "99999999999"
	r.AddCookie(&http.Cookie{Name: s.cookie(sessionCookie), Value: exp + "." + s.sign(exp)})
	if !s.hasPassword(r) || s.duty(r) != 0 || s.duties(r) != 0 {
		t.Error("someone is an operator in the demo")
	}

	x.post(map[string]string{"title": "From a visitor", "body": "x"})
	p := x.s.db.List(func(i store.Item) bool { return i.Kind == store.Post })[0].ID
	hasNot(t, x.get("/board/"+p), "/report/") // nobody would read it
	if r, _ := x.do("POST", "/report/"+p, form, "reason=spam"); r.StatusCode != 404 {
		t.Error("the demo took a report:", r.StatusCode)
	}
	s.demoRoom, s.grown.at = 0, time.Unix(1, 0)
	if r, body := x.do("POST", "/api/v1/posts", "application/json", `{"title":"More","body":"x"}`); r.StatusCode != http.StatusInsufficientStorage {
		t.Error("a full demo took more:", r.StatusCode, body)
	}
	if r, _ := x.do("GET", "/board", "", ""); r.StatusCode != 200 {
		t.Error("a full demo cannot be read")
	}
	s.Close()

	if after, _ := os.ReadFile(log); !bytes.Equal(before, after) {
		t.Error("the original changed")
	}
	if at, err = CopyForDemo(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(at, "community", "log.jsonl")); strings.Contains(string(b), "From a visitor") {
		t.Error("the demo did not start over")
	}
	// A folder that a demo did not make is left alone.
	os.Remove(filepath.Join(at, demoCopy))
	if _, err := CopyForDemo(dir); err == nil {
		t.Error("someone's folder was deleted")
	}
}

func TestIntake(t *testing.T) {
	var in intake
	a, b := in.enter("a"), in.enter("a")
	if a == nil || b == nil || in.enter("a") != nil {
		t.Error("one visitor can have two at once")
	}
	a()
	if in.enter("a") == nil {
		t.Error("the place was not given back")
	}
	for _, x := range "bcde" {
		in.enter(string(x))
	}
	if in.enter("z") != nil {
		t.Error("too many at once")
	}
	if err := carry.EachLine(strings.NewReader(`{"data":"`+strings.Repeat("x", 3<<20)+`"}`), func(carry.Line) error { return nil }); err == nil {
		t.Error("an endless line was read")
	}
}
