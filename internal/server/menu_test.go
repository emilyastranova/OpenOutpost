package server

import (
	"strings"
	"testing"
)

// The bar has the same few links however many plugins there are, and every
// other page is in the menu.
func TestMenu(t *testing.T) {
	x := start(t)
	x.login()
	x.form("/operator/plugin", "id", "market", "do", "on")
	page := x.get("/")
	bar := page[strings.Index(page, `aria-label="Main"`):]
	bar, rest, _ := strings.Cut(bar, "</nav>")
	has(t, bar, `href="/library"`, `href="/board"`, `href="/apps"`, `href="/carry"`)
	hasNot(t, bar, "/x/market/", `href="/offline"`)
	rest, foot, _ := strings.Cut(rest, "<footer>")
	all := []string{"/x/market/", "/offline", "/write", "/bulletins", "/outposts", "/who", "/kit", "/keys", "/resources"}
	for _, u := range all {
		has(t, rest, `href="`+u+`"`)
		has(t, x.get("/menu"), `href="`+u+`"`)
		hasNot(t, foot, `href="`+u+`"`)
	}
	has(t, x.get("/apps"), `href="/x/market/"`)
	// The parts of the Runner page have their own addresses.
	has(t, x.get("/carry"), `href="/carry/pick-up"`, `href="/carry/drop"`, `href="/carry/genuine"`, "Run automatically")
	has(t, x.get("/carry/pick-up"), `action="/carry/parcel"`)
	has(t, x.get("/carry/drop"), `action="/carry"`)
	has(t, x.get("/carry/genuine"), x.s.ownCode())
	// An e-reader gets a link instead of a menu that opens.
	x.form("/view", "view", "eink")
	ink := x.get("/")
	has(t, ink, `href="/menu"`, `data-keep="/bulletins /outposts /keys /setup /x/market/ /who"`)
	hasNot(t, ink, "<details class=\"more\"")
}
