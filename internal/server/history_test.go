package server

import (
	"encoding/json"
	"openoutpost/internal/accounts"
	"regexp"
	"strings"
	"testing"

	"openoutpost/internal/store"
)

func (x *site) firstPost() string {
	x.t.Helper()
	return x.s.db.List(func(i store.Item) bool { return i.Kind == store.Post })[0].ID
}

func TestEditing(t *testing.T) {
	x := start(t)
	ann, bo, guest := x.join("Ann"), x.join("Bo"), x.visitor()
	ann.form("/board", "title", "Bridge closed", "body", "Until Sunday.", "category", "notice")
	id := x.firstPost()
	bo.form("/board/"+id, "body", "Thansk!")
	reply := x.s.db.List(func(i store.Item) bool { return i.Kind == store.Reply })[0].ID

	has(t, ann.get("/board/"+id), "/board/"+id+"/edit", "/delete/"+id)
	hasNot(t, ann.get("/board/"+id), "/board/"+reply+"/edit")
	hasNot(t, guest.get("/board/"+id), "/edit", "/delete/", `>Edit</a>`, `>Delete</a>`)
	x.role("Bo", "operator")
	bo.form("/operator/view", "as", "operator")
	hasNot(t, bo.get("/board/"+id), "/board/"+id+"/edit")
	for _, v := range []*site{bo, guest} { // an operator cannot change someone's words
		if st, _ := v.form("/board/"+id+"/edit", "title", "Bridge open", "body", "Go ahead."); st != 400 {
			t.Error("someone else edited it:", st)
		}
		if st, _ := v.post(map[string]string{"replaces": id, "title": "Bridge open", "body": "Go ahead."}); st != 400 {
			t.Error("someone else edited it with the API:", st)
		}
		hasNot(t, v.get("/board/"+id+"/edit"), "<textarea")
	}
	if st, _ := guest.form("/own", "thing", id, "do", "remove", "sure", "1"); st != 403 {
		t.Error("a guest deleted it:", st)
	}

	bo.form("/operator/moderate", "target", id, "action", "endorse")
	bo.form("/operator/moderate", "target", id, "action", "pin")
	has(t, guest.get("/board/"+id), "Endorsed")
	has(t, ann.get("/board/"+id+"/edit"), "Until Sunday.")
	_, page := ann.form("/board/"+id+"/edit", "title", "Bridge closed", "body", "Until Monday.", "category", "notice")
	has(t, page, "Until Monday.", "edited</a>", "/history/"+id, "Thansk!")
	hasNot(t, page, "Until Sunday.", "Endorsed") // the operator has not seen this version
	ann.form("/board/"+id+"/edit", "title", "Bridge closed", "body", "Until Monday.", "category", "notice")
	if n := len(x.s.db.Versions(id)); n != 1 {
		t.Error("saving without a change made a version:", n)
	}
	if n := strings.Count(guest.get("/board"), "Bridge closed"); n != 1 {
		t.Error("on the board", n, "times")
	}
	if l := x.s.posts(false); len(l) != 1 || !l[0].Pinned || l[0].Replies != 1 {
		t.Errorf("%+v", l)
	}
	bo.form("/operator/moderate", "target", id, "action", "endorse")
	has(t, guest.get("/board/"+id), "Endorsed")
	bo.form("/board/"+reply+"/edit", "body", "Thanks!")
	page = guest.get("/board/" + id)
	has(t, page, "Thanks!")
	hasNot(t, page, "Thansk!")

	has(t, guest.get("/history/"+id), "Until <del>Sunday</del><ins>Monday</ins>.", "First version")
	has(t, guest.get("/history/"+reply), "<del>Thansk</del><ins>Thanks</ins>!")
	edit := x.s.db.Versions(id)[0].ID
	has(t, guest.get("/board/"+edit), "Until Monday.", "Thanks!")

	var got struct {
		ID, Markdown string
		Edited       int64
		Replies      []struct{ Markdown string }
	}
	json.Unmarshal([]byte(guest.get("/api/v1/posts/"+id)), &got)
	if got.ID != id || got.Markdown != "Until Monday." || got.Edited == 0 || len(got.Replies) != 1 || got.Replies[0].Markdown != "Thanks!" {
		t.Errorf("%+v", got)
	}
	if b := guest.get("/api/v1/changes"); strings.Count(b, `"kind":"post"`) != 1 || strings.Contains(b, "Sunday") || strings.Contains(b, edit) {
		t.Error("changes:", b)
	}
	if b := guest.get("/api/v1/news"); strings.Count(b, `"kind":"Board"`) != 1 || !strings.Contains(b, `"version":"`+edit[:8]+`"`) {
		t.Error("news:", b)
	}

	// A guest edits with their code, and keeps the name they gave.
	_, p := guest.post(map[string]string{"title": "Lost dog", "body": "Brown", "author": "Cy"})
	dog, code := p["id"].(string), p["code"].(string)
	if st, p := guest.post(map[string]string{"replaces": dog, "title": "Found dog", "body": "Brown", "code": code, "author": "Dee"}); st != 201 || p["title"] != "Found dog" || p["author"] != "Cy" || p["id"] != dog {
		t.Error(st, p)
	}

	// A hidden post hides its history. Starting again changes nothing.
	bo.form("/operator/moderate", "target", id, "action", "hide", "reason", "spam")
	if r, _ := guest.do("GET", "/history/"+id, "", ""); r.StatusCode != 404 {
		t.Error("the history of a hidden post can be read")
	}
	bo.form("/operator/moderate", "target", id, "action", "unhide")
	again, err := store.Open(x.s.opt.DataDir + "/community/log.jsonl")
	if err == nil {
		if it, _ := again.Get(id); it.Body != "Until Monday." || !it.Endorsed || !it.Pinned {
			t.Errorf("after starting again: %+v", it)
		}
		again.Close()
	} else {
		t.Error(err)
	}

	has(t, ann.get("/delete/"+id), "Delete this post?", "Until Monday.")
	ann.form("/own", "thing", id, "do", "remove", "sure", "1")
	if n := len(x.s.db.All(func(i store.Item) bool { return i.ID == id || i.Replaces == id })); n != 0 {
		t.Error("versions were left behind:", n)
	}
}

func TestEditsTravel(t *testing.T) {
	a, b, c := start(t).named("Alder"), start(t).named("Birch"), start(t).named("Cedar")
	ann := a.join("Ann")
	ann.form("/board", "title", "Bridge closed", "body", "Until Sunday.")
	id := a.firstPost()
	ann.form("/board/"+id, "body", "Bring boots.")
	reply := a.s.db.List(func(i store.Item) bool { return i.Kind == store.Reply })[0].ID
	b.trust(a)
	c.trust(a)
	c.trust(b)
	b.drop(a.parcel(""))
	has(t, b.get("/board/"+id), "Until Sunday.")
	ann.form("/board/"+id+"/edit", "title", "Bridge closed", "body", "Until Monday.")
	ann.form("/board/"+id+"/edit", "title", "Bridge closed", "body", "Until Tuesday.")
	ann.form("/board/"+reply+"/edit", "body", "Bring warm boots.")
	b.drop(a.parcel(""))
	c.drop(b.parcel("")) // passed on
	for _, x := range []*site{b, c} {
		page := x.get("/board/" + id)
		has(t, page, "Until Tuesday.", "edited</a>", "Bring warm boots.")
		hasNot(t, page, "Until Sunday.", "Until Monday.", "/edit")
		has(t, x.get("/history/"+id), "<del>Sunday</del><ins>Monday</ins>", "<del>Monday</del><ins>Tuesday</ins>")
		if n := len(x.s.posts(false)); n != 1 {
			t.Error("posts:", n)
		}
	}
	// Nobody elsewhere can put an edit on it.
	if _, _, err := b.s.contributeAs(store.Record{Kind: store.Post, Title: "Bridge open", Body: "x", Replaces: id}, actor{duty: accounts.Every}); err == nil {
		t.Error("another outpost edited it")
	}

	// Removed at Birch, it stays away, edits too, until it is accepted again.
	b.login()
	b.form("/operator/moderate", "target", id, "action", "remove", "sure", "1")
	ann.form("/board/"+id+"/edit", "title", "Bridge closed", "body", "Until Friday.")
	rc, _ := b.drop(a.parcel(""))
	if rc.Refused == 0 || rc.Added != 0 {
		t.Errorf("%+v", rc)
	}
	page := b.get("/operator/posts")
	has(t, page, "Bridge closed", "from Alder", "Accept it again")
	if n := strings.Count(page, "Accept it again"); n != 1 {
		t.Error("listed", n, "times")
	}
	has(t, page, regexp.MustCompile(`value="`+id+`"`).FindString(page))
	_, page = b.form("/operator/moderate", "target", id, "action", "allow")
	has(t, page, "It can come back now")
	hasNot(t, page, "Accept it again")
	key := strings.ReplaceAll(b.s.net.id.Key, "+", "%2B")
	a.drop(b.parcel("")) // tells Alder what Birch has
	if rc, _ = b.drop(a.parcel("for=" + key)); rc.Refused != 0 {
		t.Errorf("%+v", rc)
	}
	has(t, b.get("/board/"+id), "Until Friday.", "Bring warm boots.")

	// Deleting it at home takes it back everywhere.
	ann.form("/own", "thing", id, "do", "remove", "sure", "1")
	b.drop(a.parcel(""))
	c.drop(a.parcel(""))
	for _, x := range []*site{b, c} {
		if r, _ := x.visitor().do("GET", "/board/"+id, "", ""); r.StatusCode != 404 {
			t.Error("still there after it was deleted at home:", r.StatusCode)
		}
	}
}
