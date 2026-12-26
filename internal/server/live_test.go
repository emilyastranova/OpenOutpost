package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPulse(t *testing.T) {
	x := start(t)
	pulse := func() string {
		var a struct{ Pulse string }
		if err := json.Unmarshal([]byte(x.get("/api/v1/status")), &a); err != nil || a.Pulse == "" {
			t.Fatal(err, a)
		}
		return a.Pulse
	}
	first := pulse()
	if pulse() != first {
		t.Error("it changes by itself")
	}
	has(t, x.get("/board"), `data-pulse="`+first+`"`)
	form := "application/x-www-form-urlencoded"
	x.do("POST", "/view", form, "theme=dark")
	x.do("POST", "/api/v1/preview", "application/json", `{"body":"x"}`)
	if pulse() != first {
		t.Error("what concerns one person counts for everyone")
	}
	_, made := x.post(map[string]string{"title": "Live", "body": "x"})
	id := made["id"].(string)
	second := pulse()
	if second == first {
		t.Error("a post was not noticed")
	}
	x.do("POST", "/react", form, "target="+id+"&kind=like&back=/board")
	if pulse() == second {
		t.Error("a reaction was not noticed")
	}
	// Scripts compare what they get, so a page must be the same every time.
	for _, p := range []string{"/", "/board", "/board/" + id, "/new", "/library", "/bulletins", "/x/calendar/", "/x/market/"} {
		_, a := x.do("GET", p, "", "", "X-Live", "1")
		_, b := x.do("GET", p, "", "", "X-Live", "1")
		cut := func(s string) string { return s[strings.Index(s, "<main"):] }
		if cut(a) != cut(b) {
			t.Error(p, "is different each time")
		}
	}
}
