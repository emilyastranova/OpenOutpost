package server

import (
	"encoding/json"
	"openoutpost/internal/accounts"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openoutpost/internal/store"
)

func (x *site) id(name string) string { return x.s.acc.ByName(name).ID }

// role has someone with the password give or take roles, all of them for
// "operator" and "member".
func (x *site) role(name, do string) {
	x.t.Helper()
	boss := x.visitor()
	boss.login()
	x.s.limit = limiter{}
	try := func(kv ...string) {
		x.t.Helper()
		if st, page := boss.form("/operator/accounts", append([]string{"id", x.id(name)}, kv...)...); st != 200 {
			x.t.Fatal(st, page)
		}
	}
	switch {
	case do == "operator" || do == "member":
		for i := range Roles { // the steward role goes last
			try("do", map[string]string{"operator": "give", "member": "take"}[do], "role", Roles[len(Roles)-1-i].ID)
		}
	case accounts.Role(do) != 0:
		try("do", "give", "role", do)
	default:
		try("do", do)
	}
}

func TestOperatorRole(t *testing.T) {
	x := start(t)
	ann, bo := x.join("Ann"), x.join("Bo")
	_, p := bo.post(map[string]string{"title": "Lost dog", "body": "Brown."})
	post := p["id"].(string)
	closed := func(v *site, why string) {
		t.Helper()
		for _, u := range []string{"/operator/accounts", "/operator/outposts", "/operator/content"} {
			if r, _ := v.do("GET", u, "", ""); r.StatusCode != 403 {
				t.Error(why, u, r.StatusCode)
			}
		}
		for _, f := range [][]string{{"/operator/moderate", "target", post, "action", "hide", "reason", "spam"}, {"/operator/accounts", "id", x.id("Bo"), "do", "suspend"},
			{"/operator/accounts", "id", x.id("Ann"), "do", "give", "role", "steward"}, {"/bulletins", "title", "Fake", "body", "x"}, {"/operator/outposts", "do", "delete", "file", "x.parcel"}} {
			if st, _ := v.form(f[0], f[1:]...); st != 403 {
				t.Error(why, f, st)
			}
		}
		if it, _ := x.s.db.Get(post); it.Hidden {
			t.Error(why, "hid a post")
		}
	}
	closed(ann, "no role")
	if st, _ := ann.form("/operator/view", "as", "operator"); st != 403 {
		t.Error("switched without the role:", st)
	}
	closed(ann, "after trying to switch")
	hasNot(t, ann.get("/"), "On duty")

	x.role("Ann", "operator")
	has(t, ann.get("/"), "On duty")
	hasNot(t, ann.get("/"), `<a href="/operator">Duties</a>
`)
	closed(ann, "normal view")
	has(t, ann.get("/operator"), "Go on duty")
	hasNot(t, ann.get("/board/"+post), "/operator/moderate")
	has(t, x.visitor().get("/people/ann"), "Steward</span>", "Librarian</span>")

	if st, page := ann.form("/operator/view", "as", "operator", "back", "/board/"+post); st != 200 || !strings.Contains(page, "/operator/moderate") {
		t.Error("no operator view:", st)
	}
	ann.get("/operator/accounts")
	if st, _ := ann.form("/operator/moderate", "target", post, "action", "hide", "reason", "spam"); st != 200 {
		t.Error(st)
	}
	ann.form("/operator/moderate", "target", post, "action", "unhide")
	// Another device of theirs, and everyone else, is not switched with it.
	other := x.visitor()
	x.s.limit = limiter{}
	other.form("/account/sign-in", "username", "ann", "password", "a good password")
	has(t, other.get("/"), "On duty")
	closed(other, "their other device")
	closed(bo, "someone else")

	// They cannot lock themselves out by mistake.
	for _, do := range []string{"suspend", "delete"} {
		if st, _ := ann.form("/operator/accounts", "id", x.id("Ann"), "do", do, "sure", "1"); st != 400 {
			t.Error(do, st)
		}
	}

	// Back to normal, also with the password still in the browser.
	ann.login()
	ann.form("/operator/view", "as", "normal")
	closed(ann, "back to normal")
	ann.form("/operator/view", "as", "operator")
	x.role("Ann", "member")
	closed(ann, "role taken away")
	x.role("Ann", "operator")
	closed(ann, "given again, but not switched")
	ann.form("/operator/view", "as", "operator")
	x.role("Ann", "member") // a steward has to lose that role first
	x.role("Ann", "moderator")
	x.role("Ann", "suspend")
	closed(ann, "suspended")
	x.role("Ann", "allow")
	closed(ann, "signed out")
}

func TestOperatorClaim(t *testing.T) {
	x := start(t)
	ann := x.join("Ann")
	if st, _ := ann.form("/operator/login", "password", "wrong password", "mine", "1"); st != 403 || (x.s.acc.ByName("Ann").Duty() != 0) {
		t.Error("became an operator with a wrong password")
	}
	ann.login()
	if x.s.acc.ByName("Ann").Duty() != 0 {
		t.Error("became an operator without asking for it")
	}
	ann.form("/operator/logout")
	if st, _ := ann.form("/operator/login", "password", x.s.FirstPassword, "mine", "1"); st != 200 || x.s.acc.ByName("Ann").Duty() != accounts.Every {
		t.Error("did not become an operator:", st)
	}
	has(t, ann.get("/operator"), "Back to my normal view")
	ann.form("/operator/logout")
	if r, _ := ann.do("GET", "/operator/accounts", "", ""); r.StatusCode != 403 {
		t.Error(r.StatusCode)
	}
	// A role cannot be asked for in any other form.
	bo := x.join("Bo")
	bo.form("/account", "do", "profile", "display", "Bo", "operator", "true", "Operator", "1")
	bo.form("/account", "do", "operator", "id", x.id("Bo"))
	if x.s.acc.ByName("Bo").Duty() != 0 {
		t.Error("made themselves an operator")
	}
}

func TestUnconfirmed(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	pic, err := a.s.saveImage(testPNG(), true)
	if err != nil {
		t.Fatal(err)
	}
	post := a.add(store.Record{Kind: "post", Title: "Well is safe again", Body: "Tested **twice**. <script>alert(1)</script>", Author: "Ana", Images: []store.Image{pic}})
	a.add(store.Record{Kind: "bulletin", Title: "Boil all water", Body: "Until Friday.", Category: "urgent"})
	a.enable("market")
	a.form("/x/market/add", "kind", "sell", "title", "Spare rope", "details", "Ten metres", "contact", "Ask Ana", "name", "Ana")
	ann, op, guest := b.join("Ann"), b.join("Olu"), b.visitor()
	b.role("Olu", "operator")
	boss := b.visitor()
	boss.login()
	boss.form("/operator/plugin", "id", "market", "enable", "1")
	if rc, e := b.drop(a.parcel("pictures=1")); e != "" || !rc.Held {
		t.Fatalf("%+v %s", rc, e)
	}

	// Operators are told, in either view. Nobody else is.
	for range 2 {
		has(t, op.get("/"), "1 parcel is", "waiting for you")
		has(t, op.get("/new"), "Parcel waiting from Alder", a.s.ownCode())
		has(t, op.get("/api/v1/news"), "Parcel waiting from Alder", "/operator/outposts#waiting")
		op.form("/operator/view", "as", "operator")
	}
	op.form("/operator/view", "as", "normal")
	for _, v := range []*site{ann, guest} {
		hasNot(t, v.get("/")+v.get("/new")+v.get("/api/v1/news"), "Parcel waiting", "waiting for you", "Well is safe", "Boil all")
		page := v.get("/unconfirmed")
		hasNot(t, page, "Well is safe", "Boil all", "Spare rope", "Alder")
		has(t, page, "Show me unconfirmed news")
	}

	for _, v := range []*site{ann, guest} {
		if st, page := v.form("/unconfirmed", "show", "1"); st != 200 {
			t.Fatal(st)
		} else {
			has(t, page, "Well is safe again", "<strong>twice</strong>", "Boil all water", "Alder", a.s.ownCode(), "Not confirmed", "1 picture")
			hasNot(t, page, "<script>alert")
			has(t, page, "Spare rope", "Ten metres")
		}
		has(t, v.get("/new"), "Well is safe again", "nobody here has confirmed")
		has(t, v.get("/api/v1/news"), "Boil all water", "/unconfirmed#h-")
		// It stays in its place.
		hasNot(t, v.get("/")+v.get("/bulletins")+v.get("/board")+v.get("/search?q=well")+v.get("/x/market")+v.get("/api/v1/changes?since=0"), "Boil all water", "Well is safe", "Spare rope")
		if r, _ := v.do("GET", "/board/"+post.ID, "", ""); r.StatusCode != 404 {
			t.Error("it has a page:", r.StatusCode)
		}
		if r, _ := v.do("GET", "/images/"+pic.ID+".jpg", "", ""); r.StatusCode == 200 {
			t.Error("its picture can be seen")
		}
		hasNot(t, v.get("/new"), "Parcel waiting")
	}
	hasNot(t, b.visitor().get("/unconfirmed"), "Boil all water") // nobody else's choice
	if p := b.parcel(""); strings.Contains(string(p), "Boil all water") {
		t.Error("it was passed on")
	}

	ann.form("/unconfirmed", "show", "0")
	hasNot(t, ann.get("/unconfirmed")+ann.get("/new"), "Boil all water")
	ann.form("/unconfirmed", "show", "1")

	// Blocking hides it at once, and taking it in puts it where it belongs.
	block := func(as string) {
		b.s.net.change(func() { b.s.net.meet(a.s.net.id.Key, "Alder").Trust = as })
	}
	block(blocked)
	hasNot(t, ann.get("/unconfirmed")+ann.get("/api/v1/news"), "Boil all water")
	block(unknown)
	has(t, ann.get("/unconfirmed"), "Boil all water")
	if _, err := b.s.accept(b.s.waiting()[0].File); err != nil {
		t.Fatal(err)
	}
	hasNot(t, ann.get("/unconfirmed"), "Boil all water")
	has(t, ann.get("/board/"+post.ID), "Well is safe again")
	hasNot(t, op.get("/")+op.get("/api/v1/news"), "waiting for you", "Parcel waiting")

	// What an operator removed for good does not come back this way.
	b.s.moderateItem(post.ID, store.Remove)
	os.WriteFile(filepath.Join(b.s.incomingDir(), "again.parcel"), a.parcel(""), 0o644)
	hasNot(t, ann.get("/unconfirmed"), "Well is safe")
	// A damaged file tells the operator and shows nothing.
	os.WriteFile(filepath.Join(b.s.incomingDir(), "bad.parcel"), []byte("junk"), 0o644)
	has(t, op.get("/new"), "A parcel that cannot be read")
	ann.get("/unconfirmed")
}

func TestEntryInWords(t *testing.T) {
	for in, want := range map[string]string{
		`{"title":"<b>Rope</b>","price":"2 eggs","details":"a<i>b"}`: "a&lt;i&gt;b<br>Price: 2 eggs",
		`{"type":"item","name":"Rice","count":4,"unit":"kg"}`:        "Amount: 4 kg",
		`{"type":"answers","title":"x"}`:                             "",
		`{"title":"old","ends":5}`:                                   "",
		`[1]`:                                                        "", `{"title":{"a":1}}`: "",
	} {
		h := heldItem{}
		ok := h.entry(json.RawMessage(in))
		if ok != (want != "") || !strings.Contains(string(h.HTML), want) {
			t.Error(in, ok, h.HTML)
		}
	}
}
