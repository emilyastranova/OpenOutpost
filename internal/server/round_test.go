package server

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// An app that came from one outpost brings news to another by itself.
func TestRoundElsewhere(t *testing.T) {
	a, b := start(t).named("Cedar"), start(t).named("Birch")
	b.trust(a)
	a.post(map[string]string{"title": "First", "body": "x"})
	r, body := a.do("GET", "/api/v1/parcel?since=0", "", "")
	if r.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Error("others cannot read a parcel")
	}
	sam := b.join("Sam")
	from := []string{"Origin", "http://cedar.local", "Sec-Fetch-Site", "cross-site"}
	if r, page := sam.do("POST", "/api/v1/parcels", "text/plain", body, from...); r.StatusCode != 200 || r.Header.Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(page, `"added":1`) {
		t.Fatal(r.StatusCode, page)
	}
	// Nothing else may be sent from there, and nobody counts as signed in.
	if r, _ := sam.do("POST", "/api/v1/posts", "text/plain", `{"title":"x","body":"y"}`, from...); r.StatusCode != http.StatusForbidden {
		t.Error("a post from another site:", r.StatusCode)
	}

	// Only what changed since the last time.
	open := func(q string) string {
		_, body := a.do("GET", "/api/v1/parcel?"+q, "", "")
		return body
	}
	_, cursor := a.s.db.Changes(0)
	a.post(map[string]string{"title": "Second", "body": "y"})
	if p := open("since=" + strconv.FormatInt(cursor, 10)); strings.Contains(p, "First") || !strings.Contains(p, "Second") {
		t.Error("the wrong things are in a parcel of what is new")
	}
	if p := open(""); !strings.Contains(p, "First") {
		t.Error("a whole parcel is not whole")
	}
}

func TestAppVersion(t *testing.T) {
	x := start(t)
	r, page := x.do("GET", "/", "", "")
	v := r.Header.Get("X-App")
	if v == "" || !strings.Contains(page, `data-v="`+v+`"`) {
		t.Error("a page does not have the version that answers name:", v)
	}
	r, page = x.do("GET", "/static/round.html", "", "")
	if !strings.Contains(page, "runner.js?v="+v) || !strings.Contains(r.Header.Get("Content-Security-Policy"), "connect-src") || !strings.Contains(r.Header.Get("Content-Type"), "text/html") {
		t.Error(r.Header, page)
	}
	if r, _ = x.do("GET", "/", "", ""); strings.Contains(r.Header.Get("Content-Security-Policy"), "connect-src") {
		t.Error("ordinary pages may talk to other addresses")
	}
	for in, want := range map[string]string{"https://birch.local:8443": "https://birch.local:8443", "http://birch.local": "", "https://a.local/x": "", "javascript:1": "", "https://u@a.local": ""} {
		if got := ownAddress(in); got != want {
			t.Error(in, got)
		}
	}
}
