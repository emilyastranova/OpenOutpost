package search

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWords(t *testing.T) {
	for in, want := range map[string]string{
		"The Burns of Élan's café":   "burn elan cafe", // the stray "s" is short but kept below
		"boxes churches berries bus": "box church berry bus",
		"水を飲む":                       "水を を飲 飲む",
		"H2O, 220-volt!":             "h2o 220 volt",
	} {
		var got []string
		Words(in, func(w string) {
			if w != "s" {
				got = append(got, w)
			}
		})
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %v", in, got)
		}
	}
}

// The index must agree with a plain search, however often it spills to disk.
func TestIndexMatchesPlainSearch(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	var pages []string
	for range 3000 {
		var w []string
		for range 5 + rng.Intn(60) {
			w = append(w, fmt.Sprintf("w%dx", int(rng.ExpFloat64()*60)))
		}
		pages = append(pages, strings.Join(w, " "))
	}
	for _, limit := range []int{flushAt, 200_000, 20_000} {
		dir := t.TempDir()
		b, err := NewBuilder(filepath.Join(dir, "x.idx"), [16]byte{7})
		if err != nil {
			t.Fatal(err)
		}
		b.limit, b.fan = limit, 5
		for i, p := range pages {
			if err := b.Add(uint32(i*3), "", p); err != nil {
				t.Fatal(err)
			}
		}
		if limit == 20_000 && b.made < 30 {
			t.Error("too few partial results to test merging:", b.made)
		}
		if err := b.Finish(); err != nil {
			t.Fatal(err)
		}
		if left, _ := os.ReadDir(dir); len(left) != 1 {
			t.Errorf("temporary files left: %v", left)
		}
		x, err := Open(filepath.Join(dir, "x.idx"))
		if err != nil {
			t.Fatal(err)
		}
		if x.ID != [16]byte{7} {
			t.Error("lost ID")
		}
		for _, q := range []string{"w0x", "w3x w40x", "w1x w2x w3x", "w200x", "nothing", "w5x nothing"} {
			words := Query(q)
			var want, got []uint32
			for i, p := range pages {
				if Match(p, words) > 0 {
					want = append(want, uint32(i*3))
				}
			}
			h, err := x.Search(words, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			for i, v := range h {
				got = append(got, v.Entry)
				if i > 0 && v.Score > h[i-1].Score {
					t.Error("not sorted by score")
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("limit %d, %q: %d results, want %d", limit, q, len(got), len(want))
			}
			if top, _ := x.Search(words, 3); len(h) >= 3 && !slices.Equal(top, h[:3]) {
				t.Errorf("%q: top 3 differ", q)
			}
		}
		x.Close()
	}
}

func TestDamagedIndex(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.idx")
	b, _ := NewBuilder(p, [16]byte{})
	for i := range 200 {
		b.Add(uint32(i), "title", fmt.Sprintf("alpha beta%d", i))
	}
	if err := b.Finish(); err != nil {
		t.Fatal(err)
	}
	good, _ := os.ReadFile(p)
	for i := range good {
		bad := slices.Clone(good)
		bad[i] ^= 0x55
		os.WriteFile(p, bad, 0o644)
		if x, err := Open(p); err == nil {
			x.Search([]string{"alpha"}, 10)
			x.Search([]string{"beta42", "alpha"}, 10)
			x.Close()
		}
	}
}
