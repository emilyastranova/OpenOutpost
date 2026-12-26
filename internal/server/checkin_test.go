package server

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/carry"
)

var checkLink = regexp.MustCompile(`/x/checkin/entry\?id=([a-z0-9-]+)`)

func (x *site) checkin(kind, name, see string, kv ...string) string {
	x.t.Helper()
	st, page := x.form("/x/checkin/add?kind="+kind, append([]string{"name", name, "see", see, "days", "7", "agree", "1", "contact", "channel 5", "note", "by the river"}, kv...)...)
	m := checkLink.FindStringSubmatch(page)
	if st != 200 || m == nil {
		x.t.Fatal(st, page)
	}
	return m[1]
}

// Whoever can only be found by full name must not turn up anywhere else.
func TestCheckinPrivacy(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	a.enable("checkin")
	b.enable("checkin")
	b.trust(a)
	guest := a.visitor()
	id := guest.checkin("safe", "Zélie Quimby", "name", "place", "Secretville")
	guest.checkin("safe", "Harriet Local", "here")
	guest.checkin("safe", "Ann Everywhere", "all", "place", "The <school>")
	guest.checkin("looking", "Zelie Quimby", "all", "by", "Omar")

	other := a.visitor()
	for _, p := range []string{"/x/checkin/", "/x/checkin/list", "/search?q=Zelie+Quimby", "/new", "/api/v1/news", "/", "/offline"} {
		r, page := other.do("GET", p, "", "")
		hasNot(t, page, "Secretville", "Zélie", id)
		if r.StatusCode >= 500 {
			t.Error(p, r.StatusCode)
		}
	}
	page := other.get("/x/checkin/")
	has(t, page, "Harriet Local", "Ann Everywhere", "The &lt;school&gt;", "Zelie Quimby", "Omar (guest)")
	for _, what := range []string{"all", "x:checkin/"} {
		file := other.get("/export?format=txt&what=" + url.QueryEscape(what))
		has(t, file, "Ann Everywhere")
		hasNot(t, file, "Secretville", "Zélie", "Harriet") // Harriet did not agree to leave the outpost
	}
	look := func(name string) string { _, p := other.form("/x/checkin/find", "name", name); return p }
	for _, n := range []string{"Zelie", "Quimby", "Z Quimby", "Zelie Q"} {
		hasNot(t, look(n), "Secretville", id)
	}
	has(t, look("quimby ZELIE"), "Secretville", "Zélie Quimby")
	hasNot(t, look("quimby ZELIE"), id) // the address would let others follow it
	has(t, look("Nobody Known"), "Nothing was found", "does not mean something is wrong")
	has(t, look("everywhere"), "Ann Everywhere")

	// Whoever is looked for hears of it. Whoever looks does not.
	has(t, guest.get("/x/checkin/entry?id="+id), "Zélie Quimby")
	st, done := guest.form("/x/checkin/add?kind=safe", "name", "Zelie Quimby", "see", "name", "agree", "1", "days", "3")
	if st != 200 {
		t.Fatal(st)
	}
	has(t, done, "Someone is looking for a person with this name", "They are not told", "channel 5")

	// What travels.
	raw := string(a.parcel(""))
	hasNot(t, raw, "Secretville", "Harriet", "Zélie", id)
	b.drop([]byte(raw))
	page = b.get("/x/checkin/")
	has(t, page, "Ann Everywhere", "From Alder", "by the river", "Omar (guest)", "The &lt;school&gt;")
	hasNot(t, page, "Harriet", "Secretville")
	has(t, b.get("/api/v1/news"), "Looking for Zelie Quimby")
	hasNot(t, b.get("/api/v1/news"), "Ann Everywhere")

	// The operator sees them all.
	hasNot(t, other.get("/x/checkin/unlisted"), "Secretville")
	a.login()
	has(t, a.get("/x/checkin/unlisted"), "Do not pass them on", "Secretville")
	hasNot(t, a.get("/x/checkin/"), "Secretville") // devices keep this page
	has(t, a.get("/"), "/x/checkin/add?kind=safe") // and the form
}

func TestCheckinRules(t *testing.T) {
	x := start(t)
	x.enable("checkin")
	g := x.visitor()
	for _, c := range [][]string{
		{"safe", "name", "Ann Reed", "agree", "1"},                                   // no choice of who sees it
		{"safe", "name", "", "see", "here", "agree", "1"},                            // no name
		{"safe", "name", "Ann Reed", "see", "here"},                                  // not agreed
		{"safe", "name", "Ann", "see", "name", "agree", "1"},                         // could be anyone
		{"help", "name", "Ann Reed", "see", "here", "agree", "1"},                    // with what?
		{"looking", "name", "Ann Reed", "see", "here", "agree", "1"},                 // no way to answer
		{"looking", "name", "Ann Reed", "see", "name", "contact", "x", "agree", "1"}, // nobody would see it
	} {
		if _, page := g.form("/x/checkin/add?kind="+c[0], c[1:]...); !strings.Contains(page, `role="alert"`) {
			t.Error(c, "was accepted")
		}
	}
	hasNot(t, g.get("/x/checkin/"), "Ann Reed")

	// Sent late from a phone, twice.
	old := time.Now().Add(-26 * time.Hour)
	var first struct {
		OK                        bool
		Code, URL, Title, Message string
	}
	for i := range 2 {
		st, body := g.form("/x/checkin/add?kind=safe", "name", "Ann Reed", "see", "here", "agree", "1", "days", "3", "later", "1", "once", "abc", "written", strconv.FormatInt(old.UnixMilli(), 10))
		var r = first
		if json.Unmarshal([]byte(body), &r); st != 200 || !r.OK || i == 0 && r.Code == "" {
			t.Fatal(st, body)
		}
		if i == 0 {
			first = r
		} else if r.URL != first.URL {
			t.Error("it is here twice")
		}
	}
	page := g.get("/x/checkin/")
	has(t, page, old.Format("2 Jan 2006, 15:04"))
	if strings.Count(page, "Ann Reed") != 1 {
		t.Error("listed more than once")
	}
	st, body := g.form("/x/checkin/add?kind=safe", "name", "Too Late", "see", "here", "agree", "1", "days", "3", "later", "1", "once", "d", "written", strconv.FormatInt(time.Now().Add(-100*time.Hour).UnixMilli(), 10))
	if st != 400 || !strings.Contains(body, "has ended") {
		t.Error(st, body)
	}

	// Only its writer can change it.
	if st, _ := x.visitor().form(first.URL, "name", "Ann Reed", "see", "all", "kind", "help", "note", "x"); st != 403 {
		t.Error("a stranger changed it:", st)
	}
	hasNot(t, x.visitor().get(first.URL), "<form method=\"post\" class=\"form\"")
	g.form("/code", "code", first.Code)
	has(t, g.get(first.URL), "Change it")
	g.form(first.URL, "name", "Ann Reed", "see", "here", "kind", "help", "note", "Insulin", "days", "3")
	has(t, g.get("/x/checkin/"), "Needs help", "Insulin")
	g.form(first.URL, "action", "remove")
	hasNot(t, g.get("/x/checkin/"), "Ann Reed")
}

// What has ended is erased, here and where it was carried to.
func TestCheckinEnds(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	a.enable("checkin")
	b.enable("checkin")
	b.trust(a)
	id := a.checkin("safe", "Ann Reed", "all")
	parcel := a.parcel("")
	b.drop(parcel)
	has(t, b.get("/x/checkin/"), "Ann Reed")
	b.s.net.change(func() {
		if len(b.s.net.Entries) != 1 {
			t.Fatal(len(b.s.net.Entries))
		}
		for k, e := range b.s.net.Entries {
			if want := time.Now().Add(7 * 24 * time.Hour).UnixMilli(); e.Until < want-60000 || e.Until > want {
				t.Error("ends at", e.Until, want)
			}
			e.Until = time.Now().UnixMilli() - 1
			b.s.net.Entries[k] = e
		}
	})
	hasNot(t, b.get("/x/checkin/"), "Ann Reed")
	hasNot(t, string(b.parcel("")), "Ann Reed")
	if len(b.s.net.Entries) != 0 {
		t.Error("it is still stored")
	}

	// An old copy does not bring it back.
	line, err := a.s.net.id.Sign("item", carry.Item{Type: carry.Entry, Outpost: "Alder", Stamp: time.Now().Unix() + 5, Plugin: "checkin", Target: id, Until: time.Now().UnixMilli() - 1, Value: json.RawMessage(`{"kind":"safe","name":"Ann Reed"}`)})
	if err != nil {
		t.Fatal(err)
	}
	var i carry.Item
	json.Unmarshal([]byte(line.Data), &i)
	b.s.net.change(func() { b.s.net.takeEntry(carry.Line{Signed: line}, i) })
	if len(b.s.net.Entries) != 0 {
		t.Error("an old copy brought it back")
	}

	// Taking it back works as for everything else.
	b.drop(parcel)
	has(t, b.get("/x/checkin/"), "Ann Reed")
	a.login()
	a.form("/x/checkin/entry?id="+id, "action", "remove")
	b.drop(a.parcel(""))
	hasNot(t, b.get("/x/checkin/"), "Ann Reed")
}
