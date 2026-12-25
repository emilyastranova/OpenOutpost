package tiles

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTileID(t *testing.T) {
	// From the PMTiles specification.
	for _, x := range [][4]uint64{{0, 0, 0, 0}, {1, 0, 0, 1}, {1, 0, 1, 2}, {1, 1, 1, 3}, {1, 1, 0, 4}, {2, 0, 0, 5}, {12, 3423, 1763, 19078479}} {
		if got := tileID(uint32(x[0]), uint32(x[1]), uint32(x[2])); got != x[3] {
			t.Errorf("%v: %d", x, got)
		}
	}
	seen := map[uint64]bool{}
	for x := range uint32(32) {
		for y := range uint32(32) {
			seen[tileID(5, x, y)] = true
		}
	}
	if len(seen) != 1024 || !seen[341] || !seen[1364] {
		t.Error("tiles at one zoom level do not fill their range")
	}
}

// world makes a map of every tile down to a zoom level.
func world(t *testing.T, zoom uint32) string {
	var list []entry
	var data []byte
	for z := uint32(0); z <= zoom; z++ {
		for x := range uint32(1) << z {
			for y := range uint32(1) << z {
				list = append(list, entry{id: tileID(z, x, y)})
			}
		}
	}
	want := map[uint64]string{}
	for z := uint32(0); z <= zoom; z++ {
		for x := range uint32(1) << z {
			for y := range uint32(1) << z {
				s := fmt.Sprintf("tile %d/%d/%d", z, x, y)
				if (x+y)%5 == 0 {
					s = "sea" // the same data many times over
				}
				want[tileID(z, x, y)] = s
			}
		}
	}
	at := map[string]entry{}
	for i := range list {
		list[i].id = uint64(i)
		s := want[uint64(i)]
		e, ok := at[s]
		if !ok {
			e = entry{offset: uint64(len(data)), length: uint32(len(s))}
			at[s] = e
			data = append(data, s...)
		}
		list[i].offset, list[i].length, list[i].run = e.offset, e.length, 1
	}
	var top []entry
	var leaves []byte
	for i := 0; i < len(list); i += 500 {
		d := buildDir(list[i:min(len(list), i+500)])
		top = append(top, entry{list[i].id, uint64(len(leaves)), uint32(len(d)), 0})
		leaves = append(leaves, d...)
	}
	root, meta := buildDir(top), gzipped([]byte(`{"attribution":"Test"}`))
	h := head{RootOff: headerSize, RootLen: uint64(len(root)), DirComp: 2, TileComp: 2, Type: 1, MaxZoom: uint8(zoom)}
	h.LeafOff, h.LeafLen = 16384, uint64(len(leaves))
	h.DataOff, h.DataLen = h.LeafOff+h.LeafLen, uint64(len(data))
	h.MetaOff, h.MetaLen = h.DataOff+h.DataLen, uint64(len(meta))
	b := append(h.bytes(), root...)
	b = append(b, make([]byte, 16384-len(b))...)
	b = append(append(append(b, leaves...), data...), meta...)
	f := filepath.Join(t.TempDir(), "world.pmtiles")
	if err := os.WriteFile(f, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestCut(t *testing.T) {
	src := world(t, 7)
	fails := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fails++; fails%4 == 0 {
			http.Error(w, "busy", 503)
			return
		}
		http.ServeFile(w, r, src)
	}))
	defer s.Close()
	c := &Cutter{HTTP: s.Client(), URL: s.URL, Wait: time.Millisecond}
	p, err := c.Plan(context.Background(), Around(38.57, -109.55, 900), 7)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "area.pmtiles")
	var got int64
	if err := c.Save(context.Background(), p, out, func(n int64) { got = n }); err != nil {
		t.Fatal(err)
	}
	if got != p.Bytes {
		t.Errorf("announced %d bytes, got %d", p.Bytes, got)
	}
	m, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	w, err := Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	n := 0
	for z := uint32(0); z <= 7; z++ {
		x0, y0, x1, y1 := p.Box.cover(z)
		for x := x0; x <= x1; x++ {
			for y := y0; y <= y1; y++ {
				a, err1 := m.Tile(z, x, y)
				b, err2 := w.Tile(z, x, y)
				if err1 != nil || err2 != nil || !bytes.Equal(a, b) {
					t.Fatalf("%d/%d/%d: %q %q %v %v", z, x, y, a, b, err1, err2)
				}
				n++
			}
		}
	}
	if n != p.Tiles || n < 60 {
		t.Error(n, p.Tiles)
	}
	if _, err := m.Tile(7, 100, 100); err != ErrNone {
		t.Error("a tile outside the area is there", err)
	}
	if i := m.Info(); i.Credit != "Test" || i.MaxZoom != 7 || i.Lat < 38 || i.Lat > 39 {
		t.Errorf("%+v", i)
	}
	if _, err := c.Plan(context.Background(), Box{-180, -85, 180, 85}, 15); err == nil && c.h.MaxZoom > 9 {
		t.Error("no limit on the area")
	}
}

func FuzzOpen(f *testing.F) {
	f.Add([]byte("PMTiles\x03"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if l, err := parseDir(b, 1); err == nil {
			find(l, 5)
		}
		parseHead(b)
	})
}
