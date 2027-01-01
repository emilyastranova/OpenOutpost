package server

import (
	"strings"
	"testing"
)

func TestFill(t *testing.T) {
	const gb = 1_000_000_000
	for _, c := range []struct {
		free, total int64
		percent     int
		level       string
	}{{16 * gb, 32 * gb, 50, ""}, {2 * gb, 32 * gb, 94, "low"}, {keepFree, 32 * gb, 100, "full"}, {0, 32 * gb, 100, "full"}, {50 * gb, 1000 * gb, 95, ""}} {
		if x := fill(c.free, c.total); x.Percent != c.percent || x.Level != c.level || x.Free < 0 {
			t.Errorf("%+v gave %+v", c, x)
		}
	}
}

func TestSpace(t *testing.T) {
	x := start(t)
	guest := x.visitor()
	if !x.s.space().Known {
		t.Skip("this system does not say")
	}
	has(t, guest.get("/library"), "How full this outpost is", "% full", `href="/space"`)
	has(t, guest.get("/menu"), `href="/space"`)
	page := guest.get("/space")
	has(t, page, "<h1>Storage", "% full", "What takes up the room", "Pages in the library", "/shelf/pages")
	_, main, _ := strings.Cut(page, "<main")
	hasNot(t, main, "/operator/content", x.dir) // neither tools nor where it is kept
	has(t, guest.get("/api/v1/status"), `"space":{"free":`)
}
