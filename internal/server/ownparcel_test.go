package server

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"strings"
	"testing"

	"openoutpost/internal/carry"
	"openoutpost/internal/store"
)

var notePNG = func() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, 40, 30)))
	return b.Bytes()
}()

// runnerParcel packs lines the way a runner's device does: without a
// signature on the whole.
func runnerParcel(t *testing.T, lines []carry.Line, notes ...carry.Note) []byte {
	t.Helper()
	items, err := carry.EncodeLines(lines)
	if err != nil {
		t.Fatal(err)
	}
	files := []carry.File{{Path: "items.jsonl", Kind: carry.Items, Size: int64(len(items)), SHA256: sumOf(items)}}
	var written bytes.Buffer
	for _, n := range notes {
		json.NewEncoder(&written).Encode(n)
	}
	if len(notes) > 0 {
		files = append(files, carry.File{Path: "notes/p.png", Kind: carry.NotePicture, Size: int64(len(notePNG)), SHA256: sumOf(notePNG)},
			carry.File{Path: "notes.jsonl", Kind: carry.Notes, Size: int64(written.Len()), SHA256: sumOf(written.Bytes())})
	}
	m, _ := json.Marshal(carry.Manifest{Format: 1, ID: randomHex(10), Outpost: "A runner", Made: 1790000000, Count: len(lines), Files: files})
	head, _ := json.Marshal(carry.Signed{Data: string(m)})
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range []struct {
		name string
		b    []byte
	}{{"manifest.json", head}, {"items.jsonl", items}, {"notes/p.png", notePNG}, {"notes.jsonl", written.Bytes()}} {
		if len(notes) == 0 && strings.HasPrefix(f.name, "notes") {
			continue
		}
		w.WriteHeader(&tar.Header{Name: f.name, Size: int64(len(f.b)), Mode: 0o644})
		w.Write(f.b)
	}
	w.Close()
	return b.Bytes()
}

func linesOf(t *testing.T, parcel []byte) []carry.Line {
	t.Helper()
	p, err := carry.Open(bytes.NewReader(parcel))
	if err != nil {
		t.Fatal(err)
	}
	_, r, err := p.Next()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	l, err := carry.DecodeLines(b)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestRunnerParcel(t *testing.T) {
	cedar, birch, dale := start(t).named("Cedar"), start(t).named("Birch"), start(t).named("Dale")
	a := cedar.add(store.Record{Kind: store.Post, Title: "Ferry is back", Body: "Every hour.", Author: "Dee"})
	b := cedar.add(store.Record{Kind: store.Post, Title: "Lost dog", Body: "Brown.", Author: "Ann"})
	lines := linesOf(t, cedar.parcel(""))

	// Things from an outpost that is trusted are taken in, without the runner
	// becoming an outpost.
	birch.trust(cedar)
	rc, bad := birch.drop(runnerParcel(t, lines))
	if bad != "" || rc.Added != 2 || !rc.Runner || rc.Held || !birch.knows(a.ID) || !birch.knows(b.ID) {
		t.Fatal(rc, bad)
	}
	for _, n := range birch.s.net.list() {
		if n.Key == "" || n.Name != "Cedar" {
			t.Error("met", n)
		}
	}
	if n := birch.s.net.get(cedar.s.net.id.Key); n.Got != 0 {
		t.Error("a runner's parcel says nothing about what is missing in between:", n.Got)
	}
	if it, _ := birch.s.db.Raw(a.ID); it.From == nil || len(it.From.Path) != 0 {
		t.Error("the runner is on the path", it.From)
	}

	// Where nobody trusts it, it waits, and says what it is.
	dale.login()
	if rc, bad = dale.drop(runnerParcel(t, lines)); bad != "" || !rc.Held || rc.Waiting != 2 || dale.knows(a.ID) {
		t.Fatal(rc, bad)
	}
	page := dale.get("/operator/outposts")
	has(t, page, "Made by a runner", "Take it in")
	hasNot(t, page, "The code matches, trust this outpost")
	// People who chose to read waiting news see it.
	if h := dale.s.heldParcels(); len(h) != 1 || len(h[0].lines) != 2 || !h[0].runner {
		t.Error("held", h)
	}
	dale.form("/operator/outposts", "do", "accept", "file", dale.s.waiting()[0].File, "code", "")
	if !dale.knows(a.ID) || len(dale.s.waiting()) != 0 {
		t.Error("not taken in")
	}

	// One bad thing does not spoil the rest, and nothing forged gets in.
	east := start(t).named("East")
	east.trust(cedar)
	forged := append([]carry.Line(nil), lines...)
	forged[0].Data = strings.Replace(forged[0].Data, "Ferry", "Merry", 1)
	if rc, bad = east.drop(runnerParcel(t, forged)); bad != "" || rc.Refused != 1 || rc.Added != 1 {
		t.Error(rc, bad)
	}
}

// What a trusted outpost passed on over a link keeps the proof of that.
func TestRunnerParcelPassedOn(t *testing.T) {
	cedar, birch, dale := start(t).named("Cedar"), start(t).named("Birch"), start(t).named("Dale")
	a := cedar.add(store.Record{Kind: store.Post, Title: "Ferry is back", Body: "Every hour.", Author: "Dee"})
	l := linesOf(t, cedar.parcel(""))[0]
	dale.trust(birch)

	forged := l
	blob, _ := carry.Compact(l, cedar.s.net.id)
	forged.Via = &carry.Via{Key: birch.s.net.id.Key, Blob: blob} // Birch never signed it
	if rc, bad := dale.drop(runnerParcel(t, []carry.Line{forged})); bad != "" || rc.Waiting != 1 || dale.knows(a.ID) {
		t.Fatal("a false claim was believed", rc, bad)
	}
	blob, err := carry.Compact(l, birch.s.net.id)
	if err != nil {
		t.Fatal(err)
	}
	l.Via = &carry.Via{Key: birch.s.net.id.Key, Blob: blob}
	if rc, bad := dale.drop(runnerParcel(t, []carry.Line{l})); bad != "" || rc.Added != 1 || !dale.knows(a.ID) {
		t.Fatal(rc, bad)
	}
}
