package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/carry"
	"openoutpost/internal/link"
	"openoutpost/internal/store"
)

func noteOf(n int, kind, title, body, author string) carry.Note {
	ref := strings.Repeat("0", 31) + string(rune('0'+n))
	h := sha256.Sum256([]byte("thing " + carry.NoteID(ref) + "\x00" + "aaaaa-bbbbb"))
	return carry.Note{Ref: ref, Kind: kind, Title: title, Body: body, Author: author, Written: time.Now().Add(-50 * time.Hour).Unix(), Changed: 5, Proof: hex.EncodeToString(h[:])}
}

// Someone brings what others wrote at home, all in one parcel.
func TestNotes(t *testing.T) {
	cedar, birch := start(t).named("Cedar"), start(t).named("Birch")
	post, col, page, reply, bad := noteOf(1, "post", "Need firewood", "Two loads.", "Ann"), noteOf(2, "collection", "Family recipes", "", "Ann"), noteOf(3, "page", "Bread", "Flour and water.", "Sam"), noteOf(4, "reply", "", "I have some.", "Sam"), noteOf(5, "bulletin", "All clear", "Trust me.", "Cedar")
	page.Parent, reply.Parent = carry.NoteID(col.Ref), carry.NoteID(post.Ref)
	post.Pictures = []carry.Drawing{{File: "notes/p.png", Caption: "Our shed"}}
	rc, why := cedar.drop(runnerParcel(t, nil, reply, page, bad, post, col))
	if why != "" || rc.New() != 4 || len(rc.Posted) != 5 {
		t.Fatal(why, rc.Posted)
	}
	b := cedar.get("/board/" + carry.NoteID(post.Ref))
	has(t, b, "Need firewood", "Ann", "(written ", "Our shed", "I have some.")
	has(t, cedar.get("/community/"+carry.NoteID(col.Ref)), "Family recipes", "Bread", "1 page")
	hasNot(t, cedar.get("/bulletins"), "All clear")

	// The writer's own code works, though nobody but them ever saw it.
	if !cedar.s.acc.Owner(carry.NoteID(post.Ref)).Open && cedar.s.acc.Right(carry.NoteID(post.Ref), nil, "aaaaa-bbbbb") != "code" {
		t.Error("the code does not work:", cedar.s.acc.Right(carry.NoteID(post.Ref), nil, "aaaaa-bbbbb"))
	}

	// Again, and then by the writer: still there once.
	rc, _ = cedar.drop(runnerParcel(t, nil, reply, page, post, col))
	if rc.New() != 0 || rc.Before() != 4 {
		t.Error(rc.Posted)
	}
	code, a := cedar.post(map[string]string{"ref": post.Ref, "kind": "post", "title": post.Title, "body": post.Body, "author": "Ann", "proof": post.Proof})
	if code != 200 || a["known"] != true || a["owned"] != true || a["differs"] == true {
		t.Error(code, a)
	}
	if _, a = cedar.post(map[string]string{"ref": post.Ref, "kind": "post", "title": post.Title, "body": "Other words."}); a["differs"] != true {
		t.Error(a)
	}

	// Another outpost got some of it directly. Cedar's news does not double it.
	if rc, _ = birch.drop(runnerParcel(t, nil, page)); rc.New() != 1 {
		t.Fatal("a page without its collection:", rc.Posted)
	}
	birch.trust(cedar)
	birch.drop(cedar.parcel(""))
	if n := strings.Count(birch.get("/library")+birch.get("/community/"+carry.NoteID(col.Ref)), "<strong>Bread"); n != 1 {
		t.Error("Bread is there", n, "times")
	}

	// What the operator removed stays away.
	cedar.s.db.Moderate(carry.NoteID(post.Ref), store.Remove)
	if rc, _ = cedar.drop(runnerParcel(t, nil, post)); rc.New() != 0 || rc.Posted[0].Error == "" {
		t.Error(rc.Posted)
	}
}

// Nobody can pass for a member, and accounts-only outposts want to know who
// brings something.
func TestNoteNames(t *testing.T) {
	x := start(t)
	if _, _, err := x.s.acc.Create("walt", "a long password"); err != nil {
		t.Fatal(err)
	}
	rc, _ := x.drop(runnerParcel(t, nil, noteOf(1, "post", "Hello", "", "Walt")))
	if rc.New() != 1 {
		t.Fatal(rc.Posted)
	}
	has(t, x.get("/board/"+carry.NoteID(noteOf(1, "", "", "", "").Ref)), "Walt (name not checked)")
	x.s.update(func(c *Config) error { c.AccountsOnly = true; return nil })
	if rc, _ = x.drop(runnerParcel(t, nil, noteOf(2, "post", "Hello again", "", "Ann"))); rc.New() != 0 || !strings.Contains(rc.Posted[0].Error, "ign in") {
		t.Error(rc.Posted)
	}
}

func TestNoteByLink(t *testing.T) {
	x := start(t)
	h := x.s.linkHost(&linkState{}, link.Traits{Size: 180, Most: 2000})
	key := make([]byte, 32)
	p := shortPeer(carry.KeyOf(key))
	h.Runner(p, key)
	n := noteOf(1, "post", "By sound", "Hello", "Ann")
	b, _ := json.Marshal(n)
	if !h.Take(p, link.ID(carry.NoteVersion(n)), carry.CompactNote(b)) || !x.knows(carry.NoteID(n.Ref)) {
		t.Fatal("it was not posted")
	}
	if !h.Known(link.ID(carry.NoteVersion(n))) {
		t.Error("it would be asked for again")
	}
}

// The page for runners knows which outposts the operator trusts, so that a page
// made on the way can say so.
func TestReadKnowsTrusted(t *testing.T) {
	a := start(t).named("Cedar")
	has(t, a.get("/carry/read"), `data-trusted="`+a.s.ownCode()+`"`, "/static/leaf.js?v=")
}
