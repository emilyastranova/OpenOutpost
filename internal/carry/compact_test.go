package carry

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"openoutpost/internal/store"
)

func TestCompact(t *testing.T) {
	load := func(n string) *Identity {
		i, err := Load(filepath.Join(t.TempDir(), n))
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	a, b, c := load("a"), load("b"), load("c")
	item := Item{Type: Contribution, Outpost: "Cedar Hollow", Stamp: 41, Record: &store.Record{ID: strings.Repeat("0a1b", 6), Kind: "post", Time: 1766600000, Author: "Dee", Title: "Spare <seedlings> & \"pots\"", Body: "Überall 🌱\nnear the mill", Category: "offer"}}
	x, err := a.Sign("item", item)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []Line{{Signed: x}, {Signed: x, Path: []store.Hop{{Key: c.Key, Outpost: "Third", Time: 5}}}} {
		for _, by := range []*Identity{a, b} {
			sender := by.Key
			z, err := Compact(l, by)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Expand(z, sender)
			if err != nil || got.Signed != l.Signed || len(got.Path) != len(l.Path) {
				t.Fatalf("%v %+v", err, got)
			}
			var i Item
			if err := got.Open("item", &i); err != nil || i.Record.Body != item.Record.Body {
				t.Fatal(err)
			}
			t.Logf("%d bytes as JSON, %d compact", len(x.Data)+len(x.Key)+len(x.Sig), len(z))
			for i := range z { // damage must never pass, or crash
				bad := bytes.Clone(z)
				bad[i] ^= 0x41
				if l, err := Expand(bad, sender); err == nil && l.Signed != x && l.Open("item", new(Item)) == nil {
					t.Fatal("took a damaged contribution")
				}
				Expand(z[:i], sender)
			}
			if _, err := Expand(z, c.Key); by == b && err == nil {
				t.Error("anyone can claim to have passed it on")
			}
		}
	}
	// A few bytes that unpack to very many are refused.
	if z, err := Compact(Line{Signed: Signed{Data: strings.Repeat("a", 5<<20), Key: a.Key, Sig: x.Sig}}, a); err != nil {
		t.Fatal(err)
	} else if _, err := Expand(z, a.Key); err == nil {
		t.Error("unpacked far too much")
	}
}
