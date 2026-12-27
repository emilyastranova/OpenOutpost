package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Visitors at a plain or shared address are offered a better one. Those who
// are at the right one already, or could not use it, are left alone.
func TestSetup(t *testing.T) {
	x := start(t).named("Alder")
	x.s.opt.HTTPSPort = "8443"
	if _, err := x.s.Authority(); err != nil {
		t.Fatal(err)
	}
	own := x.s.ownURL()
	page := func(host, path string, secure bool) (string, string) {
		r := httptest.NewRequest("GET", "http://"+host+path, nil)
		if secure {
			r.TLS = &tls.ConnectionState{}
		}
		w := httptest.NewRecorder()
		x.s.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatal(host, path, w.Code)
		}
		return w.Body.String(), w.Header().Get("Content-Security-Policy")
	}
	for _, c := range []struct {
		host   string
		secure bool
		near   string
		offer  bool
	}{
		{"outpost.local:8080", false, "https://outpost.local:8443", true},
		{"192.168.1.5:8080", false, "https://192.168.1.5:8443", true},
		{"outpost.local:8443", true, "", true},
		{x.s.Address() + ":8080", false, "", true},
		{x.s.Address() + ":8443", true, "", false},
		{"localhost:8080", false, "", false},
		{"127.0.0.1:8080", false, "", false},
	} {
		body, csp := page(c.host, "/", c.secure)
		if got := strings.Contains(body, `data-better="`+own+`"`); got != c.offer {
			t.Error(c.host, c.secure, "offered:", got)
		}
		if got := strings.Contains(csp, "connect-src 'self' "+own); got != c.offer {
			t.Error(c.host, c.secure, csp)
		}
		if near := `data-near-by="`; strings.Contains(body, near) != (c.near != "") || !strings.Contains(body, c.near) {
			t.Error(c.host, "near:", c.near)
		}
	}
	plain, _ := page("outpost.local:8080", "/setup", false)
	has(t, plain, "/outpost-ca.crt", own+"/setup", "Android", "iPhone", x.s.Address(), "SHA-256", "/docs/DEVICE")
	home, _ := page(x.s.Address()+":8443", "/setup", true)
	has(t, home, "You are there", "/account?new=1")
	hasNot(t, home, "data-ready")
	has(t, x.get("/docs/DEVICE"), "Certificate Trust Settings", `href="/setup"`)
	hasNot(t, x.get("/docs/DEVICE"), "Where life or health")

	// Without a name on the network, the secure form of the same address will do.
	x.s.opt.Unlisted = true
	if body, _ := page("192.168.1.5:8080", "/", false); !strings.Contains(body, `data-better="https://192.168.1.5:8443"`) || strings.Contains(body, "data-near-by") {
		t.Error("no secure address without a name")
	}
	if body, _ := page("192.168.1.5:8443", "/setup", true); !strings.Contains(body, "You are there") {
		t.Error("asks for more than there is")
	}

	// Naming an outpost changes its address, so that comes first.
	y := start(t)
	y.s.opt.HTTPSPort = "8443"
	if _, err := y.s.Authority(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "http://outpost.local:8080/", nil)
	w := httptest.NewRecorder()
	y.s.Handler().ServeHTTP(w, r)
	hasNot(t, w.Body.String(), "data-better")
	has(t, y.get("/setup"), "no name yet")
}
