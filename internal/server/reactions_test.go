package server

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"openoutpost/internal/store"
)

func TestReactions(t *testing.T) {
	x := start(t)
	ann, guest := x.join("Ann"), x.visitor()
	ann.form("/board", "title", "Bridge closed", "body", "Until Sunday.")
	id := x.firstPost()
	like := func(v *site, kind string) int {
		st, _ := v.form("/react", "target", id, "kind", kind, "back", "/board")
		return st
	}
	like(ann, "like")
	like(guest, "like")
	like(guest, "funny")
	if c := x.s.tally(id); c["like"] != 2 || c["funny"] != 1 {
		t.Error(c)
	}
	has(t, guest.get("/board/"+id), `class="act like" name="kind" value="like" aria-pressed="true"`, "<b>2</b>")
	has(t, x.visitor().get("/board"), `class="act like" name="kind" value="like" aria-pressed="false"`, "<b>2</b>", "Until Sunday.")
	if b := guest.get("/api/v1/posts/" + id); !strings.Contains(b, `"reactions":{"funny":1,"like":2}`) {
		t.Error(b)
	}
	like(guest, "like") // takes it back
	if c := x.s.tally(id); c["like"] != 1 {
		t.Error(c)
	}
	if st := like(guest, "<b>"); st != 404 {
		t.Error("made-up reaction:", st)
	}
	if st, _ := guest.form("/react", "target", strings.Repeat("0", 20), "kind", "like"); st != 404 {
		t.Error("reaction to nothing:", st)
	}
	// Only the buttons, for the script.
	r, b := ann.do("POST", "/react", "application/x-www-form-urlencoded", "target="+id+"&kind=sad&back=/board", "X-Part", "1")
	if r.StatusCode != 200 || !strings.HasPrefix(b, `<div class="acts"`) || strings.Contains(b, "<html") {
		t.Error(r.StatusCode, b)
	}
	// Where they go back to stays on this site.
	r, _ = ann.do("POST", "/react", "application/x-www-form-urlencoded", "target="+id+"&kind=sad&back=//evil.example/")
	if strings.Contains(r.Request.URL.Host, "evil") {
		t.Error(r.Request.URL)
	}

	// They are still there after starting again, with half a line at the end.
	path := reactionsFile(x.s.opt.DataDir)
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"t":"` + id)
	f.Close()
	y, err := openReactions(path)
	if err != nil || fmt.Sprint(y.count(id)) != "map[funny:1 like:1]" {
		t.Error(err, y.count(id))
	}
	x.s.react = y
	ann.form("/own", "thing", id, "do", "remove", "sure", "1")
	if b, _ := os.ReadFile(path); len(x.s.tally(id)) != 0 || strings.Contains(string(b), "\n\n") {
		t.Error("kept after the post was deleted")
	}

	x.s.update(func(c *Config) error { c.AccountsOnly = true; return nil })
	ann.form("/board", "title", "Members", "body", "Hello")
	id = x.firstPost()
	if st := like(guest, "like"); st != 403 || len(x.s.tally(id)) != 0 {
		t.Error("a guest reacted where only members may:", st)
	}
}

func TestReactionsTravel(t *testing.T) {
	a, b, c := start(t).named("Alder"), start(t).named("Birch"), start(t).named("Cedar")
	a.add(store.Record{Kind: store.Post, Author: "Ann", Title: "Soup night", Body: "Friday"})
	id := a.firstPost()
	b.trust(a)
	a.trust(b)
	c.trust(b)
	like := func(x *site) *site { v := x.visitor(); v.form("/react", "target", id, "kind", "like"); return v }
	like(a)
	like(a)
	p := a.parcel("")
	if rc, _ := b.drop(p); rc.Added != 1 { // the post, not the likes
		t.Errorf("%+v", rc)
	}
	bo := like(b)
	like(b)
	a.drop(b.parcel(""))
	a.drop(b.parcel("")) // twice is not double
	b.drop(a.parcel(""))
	for _, x := range []*site{a, b} {
		if n := x.s.tally(id)["like"]; n != 4 {
			t.Error("likes:", n)
		}
	}
	// Cedar does not know Alder, so only the likes from Birch count there.
	c.drop(b.parcel(""))
	if n := c.s.tally(id)["like"]; n != 2 {
		t.Error("counted an unconfirmed outpost:", n)
	}
	bo.form("/react", "target", id, "kind", "like")
	a.drop(b.parcel(""))
	if n := a.s.tally(id)["like"]; n != 3 {
		t.Error("after taking one back:", n)
	}
	for _, l := range b.s.reactionEntries() {
		var v map[string]int
		if json.Unmarshal(l.Value, &v) != nil || strings.Contains(string(l.Value), ":\"") {
			t.Error("a parcel says more than how many:", string(l.Value))
		}
	}
}

func TestPages(t *testing.T) {
	x := start(t)
	for i := range 45 {
		x.add(store.Record{Kind: store.Post, Author: "Ann", Title: fmt.Sprintf("Post number %02d.", i), Body: "x", Category: "note"})
	}
	id := x.firstPost()
	var last string
	for i := range 61 {
		last = x.add(store.Record{Kind: store.Reply, Author: "Bo", Body: fmt.Sprintf("Answer %02d.", i), Parent: id}).ID
	}
	page := x.get("/board")
	has(t, page, "number 44.", "number 25.", "Page 1 of 3", `href="/board?page=2"`)
	hasNot(t, page, "number 24.", "Newer posts")
	if strings.Index(page, `id="write"`) > strings.Index(page, "number 44.") {
		t.Error("the writing box is below the posts")
	}
	page = x.get("/board?page=3")
	has(t, page, "number 04.", "number 00.", `href="/board?page=2"`)
	hasNot(t, page, "number 05.", "Older posts")
	has(t, x.get("/board?page=2"), `href="/board">Newer`)
	has(t, x.get("/board?page=99&category=note"), "Page 3 of 3", "/board?category=note&amp;page=2")

	page = x.get("/board/" + id)
	has(t, page, "Answer 00.", "Answer 29.", "<b>61</b>", "Page 1 of 3")
	hasNot(t, page, "Answer 30.")
	if strings.Index(page, `id="reply"`) > strings.Index(page, "Answer 00.") {
		t.Error("the reply box is below the replies")
	}
	has(t, x.get("/board/"+id+"?at="+last), "Answer 60.", "Page 3 of 3")
	_, page = x.form("/board/"+id, "body", "One more")
	has(t, page, "One more", "Page 3 of 3")
	has(t, x.get("/api/v1/packs"), `/board?page=3`, "/board/"+id+"?page=3")
}
