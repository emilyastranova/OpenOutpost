package server

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openoutpost/internal/content"
	"openoutpost/internal/library"
)

func TestArchiveUpdates(t *testing.T) {
	x := start(t)
	old, _ := os.ReadFile("testdata/wiki.zim")
	fresh, _ := os.ReadFile("testdata/shelf.zim")
	var offline, wrong atomic.Bool
	var date atomic.Value
	date.Store("2026-05")
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := fresh
		if date.Load() == "2026-01" {
			body = old
		}
		switch {
		case offline.Load():
			panic(http.ErrAbortHandler)
		case strings.HasPrefix(r.URL.Path, "/catalog"):
			if r.URL.Query().Get("name") != "wiki" {
				fmt.Fprint(w, `<feed xmlns="http://www.w3.org/2005/Atom"></feed>`)
				return
			}
			fmt.Fprintf(w, `<feed xmlns="http://www.w3.org/2005/Atom"><entry><title>Wiki</title><name>wiki</name><flavour>nopic</flavour><link type="application/x-zim" href="%[1]s/wiki_nopic_2026-09.zim.meta4" length="9"/></entry>
				<entry><title>Wiki</title><name>wiki</name><flavour>maxi</flavour><link type="application/x-zim" href="%[1]s/wiki_maxi_%[2]s.zim.meta4" length="%[3]d"/></entry></feed>`, ts.URL, date.Load(), len(body))
		case strings.HasSuffix(r.URL.Path, ".sha256"):
			if wrong.Load() {
				body = nil
			}
			fmt.Fprintf(w, "%x  x\n", sha256.Sum256(body))
		default:
			w.Write(body)
		}
	}))
	defer ts.Close()
	host, _ := url.Parse(ts.URL)
	c := x.s.down.Client
	c.Base, c.HTTP, c.Allowed = ts.URL, ts.Client(), func(u *url.URL) bool { return u.Host == host.Host }

	lib := filepath.Join(x.dir, "library")
	file := func(d string) string { return filepath.Join(lib, "Kiwix", "wiki_maxi_"+d+".zim") }
	there := func(d string) bool { _, err := os.Stat(file(d)); return err == nil }
	os.MkdirAll(filepath.Dir(file("")), 0o755)
	os.WriteFile(file("2026-01"), old, 0o644)
	library.WriteSources(lib, map[string]library.SourceInfo{"Kiwix/wiki_maxi_2026-01.zim": {SHA256: strings.Repeat("0", 64)}})
	const at, name = "/operator/content/index", "wiki_maxi_2026-01"
	if code, _ := x.form(at, "do", "remove", "sure", "1", "archive", name); code != 403 || !there("2026-01") {
		t.Fatal("open to everyone", code)
	}
	x.login()
	x.form("/operator/rescan")
	until := func(what string, ok func() bool) {
		t.Helper()
		for range 500 {
			if ok() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s never happened: %+v", what, x.s.down.Jobs())
	}
	state := func(s string) func() bool {
		return func() bool { j := x.s.down.Jobs(); return len(j) == 1 && j[0].State == s }
	}
	page := func() string { return x.get("/operator/content") }
	until("noticing the damage", func() bool { return strings.Contains(page(), "damaged or was changed") })

	// Without Internet nothing changes.
	offline.Store(true)
	if code, p := x.form(at, "do", "again", "archive", name); code != 502 || !strings.Contains(p, "could not reach Kiwix") && !strings.Contains(p, "Could not reach Kiwix") {
		t.Error(code)
	}
	x.form(at, "do", "check")
	until("the check", func() bool { return !strings.Contains(page(), "Asking Kiwix") })
	has(t, page(), "could not reach Kiwix", "Not everything could be checked")
	offline.Store(false)

	// The same edition again, over the damaged one. A bad copy changes nothing.
	date.Store("2026-01")
	x.s.idx.build(must(x.s.lib.Archive(name)))
	until("the index", func() bool { return x.s.idx.use(must(x.s.lib.Archive(name)), nil) })
	before, _ := os.Stat(file("2026-01"))
	wrong.Store(true)
	x.form(at, "do", "again", "archive", name)
	until("the failure", state(content.Failed))
	if now, _ := os.Stat(file("2026-01")); now == nil || !os.SameFile(before, now) {
		t.Error("a bad copy took the place of the old file")
	}
	wrong.Store(false)
	x.form(at, "do", "again", "archive", name)
	until("the download", state(content.Done))
	if now, _ := os.Stat(file("2026-01")); os.SameFile(before, now) {
		t.Error("it was not downloaded again")
	}
	until("the repair", func() bool { return !strings.Contains(page(), "damaged or was changed") })
	x.form(at, "do", "check")
	until("the check", func() bool { return strings.Contains(page(), "This is the newest edition.") })

	// A newer edition takes the place of the old one, and its index is made again.
	date.Store("2026-05")
	x.form(at, "do", "check")
	until("the check", func() bool {
		return strings.Contains(page(), "No newer editions") || strings.Contains(page(), "Newer editions found")
	})
	has(t, page(), "Newer editions found: 1.", "Newer edition from 2026-05", `value="update"`)
	x.form(at, "do", "update", "archive", name)
	until("the update", func() bool { return state(content.Done)() && !there("2026-01") })
	until("the new index", func() bool {
		z, ok := x.s.lib.Archive("wiki_maxi_2026-05")
		return ok && x.s.idx.use(z, nil)
	})
	if _, ok := x.s.lib.Archive(name); ok {
		t.Error("the old edition is still listed")
	}
	if _, err := os.Stat(filepath.Join(x.dir, "index", name+".idx")); err == nil {
		t.Error("the old index is still there")
	}

	// Removing asks first, and lets go of everything about it.
	_, p := x.form(at, "do", "remove", "archive", "wiki_maxi_2026-05")
	has(t, p, "Remove this archive?", "Its search index goes too", "download it again while you have Internet")
	if !there("2026-05") {
		t.Fatal("removed without asking")
	}
	_, p = x.form(at, "do", "remove", "sure", "1", "archive", "wiki_maxi_2026-05")
	hasNot(t, p, "wiki_maxi_2026-05")
	if there("2026-05") || len(x.s.down.Jobs()) != 0 {
		t.Error("something is left")
	}
	until("forgetting it", func() bool { m, _ := library.ReadSources(lib); return len(m) == 0 })
	_, p = x.form(at, "do", "remove", "archive", "wiki")
	has(t, p, "cannot download it again by itself")
	hasNot(t, p, "Its search index goes too")
}

func must(z library.Archive, ok bool) library.Archive {
	if !ok {
		panic("no such archive")
	}
	return z
}
