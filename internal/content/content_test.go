package content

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

	"openoutpost/internal/library"
)

func TestPresets(t *testing.T) {
	seen := map[string]bool{}
	for _, g := range Essentials {
		for _, i := range g.Items {
			if seen[i.ID()] {
				t.Error("listed twice:", i.ID())
			}
			seen[i.ID()] = true
		}
	}
	room := map[string]int64{"small": 1.8 * gb, "medium": 14 * gb, "large": 115 * gb, "huge": 230 * gb, "school": 460 * gb}
	for _, p := range Presets {
		for _, id := range p.Items {
			if !seen[id] {
				t.Errorf("%s: unknown %s", p.ID, id)
			}
		}
		t.Logf("%s: %.1f GB", p.ID, float64(p.Bytes())/gb)
		if p.Bytes() > room[p.ID] {
			t.Errorf("%s does not fit: %d MB", p.ID, p.Bytes()/mb)
		}
	}
}

func TestDownload(t *testing.T) {
	zim, err := os.ReadFile("../server/testdata/wiki.zim")
	if err != nil {
		t.Fatal(err)
	}
	var calls, resumed atomic.Int32
	var wrong atomic.Bool
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/catalog"):
			fmt.Fprintf(w, `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:dc="http://purl.org/dc/terms/"><entry><title>Test</title><name>wiki</name><flavour>maxi</flavour><author><name>Someone</name></author><dc:issued>2026-01-02T00:00:00Z</dc:issued>
				<link type="application/x-zim" href="https://elsewhere.example/evil.zim" length="5"/><link type="application/x-zim" href="%s/zim/wiki_2026-01.zim.meta4" length="%d"/></entry></feed>`, ts.URL, len(zim))
		case strings.HasSuffix(r.URL.Path, ".sha256"):
			b := zim
			if wrong.Load() {
				b = nil
			}
			fmt.Fprintf(w, "%x  wiki.zim\n", sha256.Sum256(b))
		default:
			if r.Header.Get("Range") != "" {
				resumed.Add(1)
			}
			if calls.Add(1) == 1 { // drop the first connection halfway
				w.Header().Set("Content-Length", fmt.Sprint(len(zim)))
				w.Write(zim[:300])
				w.(http.Flusher).Flush()
				panic(http.ErrAbortHandler)
			}
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader(string(zim)))
		}
	}))
	defer ts.Close()
	host, _ := url.Parse(ts.URL)
	c := &Client{Base: ts.URL, HTTP: ts.Client(), Allowed: func(u *url.URL) bool { return u.Host == host.Host }}
	dir := t.TempDir()
	lib, err := library.Open(filepath.Join(dir, "lib"), filepath.Join(dir, "verified.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(c, lib, filepath.Join(dir, "lib"), filepath.Join(dir, "downloads.json"))
	m.Wait = time.Millisecond
	done := make(chan string, 1)
	m.OnDone = func(_ Job, rel string) { done <- rel }
	wait := func(state string) Job {
		for range 500 {
			if j := m.Jobs(); len(j) == 1 && j[0].State == state {
				return j[0]
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("never became %s: %+v", state, m.Jobs())
		return Job{}
	}
	m.Start()
	wrong.Store(true)
	m.Add("wiki:maxi", "Test", 1, false)
	if j := wait(Failed); !strings.Contains(j.Error, "checksum") {
		t.Error(j.Error)
	}
	if resumed.Load() != 1 {
		t.Error("did not continue where it stopped")
	}
	if len(lib.Archives()) != 0 {
		t.Error("a file with a bad checksum reached the library")
	}
	wrong.Store(false)
	m.Resume("wiki:maxi")
	if rel := <-done; rel != "Kiwix/wiki_2026-01.zim" {
		t.Error(rel)
	}
	z, ok := lib.ArchiveAt("Kiwix/wiki_2026-01.zim")
	if !ok || z.Prov.Origin != "https://www.wiki.example/" || z.Prov.Integrity == "" {
		t.Fatalf("%+v", z.Prov)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib", ".downloads")); err == nil {
		t.Error("partial files left behind")
	}
	m.Stop()
	if m = NewManager(c, lib, dir, filepath.Join(dir, "downloads.json")); len(m.Jobs()) != 1 {
		t.Error("queue was not saved")
	}
}
