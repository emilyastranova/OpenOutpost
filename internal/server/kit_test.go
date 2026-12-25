package server

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func (x *site) stock(files map[string]string) {
	os.MkdirAll(x.s.kitDir(), 0o755)
	for n, b := range files {
		os.WriteFile(filepath.Join(x.s.kitDir(), n), []byte(b), 0o644)
	}
}

func TestGuides(t *testing.T) {
	x := start(t)
	page := x.get("/kit")
	for _, g := range guides {
		has(t, page, "/docs/"+g.ID)
		has(t, x.get("/docs/"+g.ID), g.Title)
	}
	has(t, page, "no copies of OpenOutpost to share yet")
	has(t, x.get("/docs/README"), `src="/docs/images/home.png"`, `href="/docs/PLUGINS"`)
	has(t, x.get("/docs/HOSTS"), `href="/docs/CARRYING#contributions"`)
	has(t, x.get("/docs/CARRYING"), `id="contributions"`)
	has(t, x.get("/docs/DEVELOPING"), `id="make-a-kit"`)
	has(t, x.get("/docs/MAINTAINING"), `id="start-it"`)
	for p, want := range map[string]int{"/docs/images/home.png": 200, "/docs/images/none.png": 404, "/docs/none": 404, "/docs/images/..%2fAPI.md": 404} {
		if r, _ := x.do("GET", p, "", ""); r.StatusCode != want {
			t.Error(p, r.StatusCode)
		}
	}
}

func TestDevKit(t *testing.T) {
	x := start(t)
	x.stock(map[string]string{"openoutpost-9.1-windows-amd64.exe": "w", "openoutpost-9.1-linux-arm64": "l", "openoutpost-9.1-source.tar.gz": "source",
		"openoutpost-9.1-history.bundle": "history", "go1.99.1.windows-amd64.zip": "gowin", "go1.99.1.linux-amd64.tar.gz": "golin", "SHA256SUMS": "s"})
	has(t, x.get("/kit"), "Most Windows computers", "Raspberry Pi 3 or later", "openoutpost-dev-windows-amd64.zip", "openoutpost-dev-linux-amd64.tar")
	hasNot(t, x.get("/kit"), "openoutpost-dev-darwin")

	r, b := x.do("GET", "/kit/openoutpost-dev-windows-amd64.zip", "", "")
	z, err := zip.NewReader(strings.NewReader(b), int64(len(b)))
	if r.StatusCode != 200 || err != nil {
		t.Fatal(r.StatusCode, err)
	}
	got := map[string]string{}
	for _, f := range z.File {
		o, _ := f.Open()
		c, _ := io.ReadAll(o)
		got[f.Name] = string(c)
	}
	const at = "openoutpost-dev/"
	if got[at+"parts/go1.99.1.windows-amd64.zip"] != "gowin" || got[at+"parts/openoutpost-9.1-source.tar.gz"] != "source" || got[at+"parts/openoutpost-9.1-history.bundle"] != "history" {
		t.Error("parts are missing")
	}
	has(t, got[at+"setup.cmd"], "GOCACHE=%CD%", sumOf([]byte("gowin")), sumOf([]byte("source")), "\r\n")
	has(t, got[at+"guides/README.html"], `src="images/home.png"`, `href="PLUGINS.html"`)

	_, b = x.do("GET", "/kit/openoutpost-dev-linux-amd64.tar", "", "")
	tr, script := tar.NewReader(strings.NewReader(b)), ""
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if h.Name == at+"setup.sh" {
			c, _ := io.ReadAll(tr)
			script = string(c)
		}
	}
	if sh, err := exec.LookPath("sh"); err == nil {
		c := exec.Command(sh, "-n")
		c.Stdin = strings.NewReader(script)
		if out, err := c.CombinedOutput(); err != nil || script == "" {
			t.Error(err, string(out))
		}
	}
	for _, p := range []string{"/kit/openoutpost-dev-darwin-arm64.tar", "/kit/openoutpost-dev-linux-amd64.zip", "/kit/openoutpost-dev-plan9-amd64.tar"} {
		if r, _ := x.do("GET", p, "", ""); r.StatusCode != 404 {
			t.Error(p, r.StatusCode)
		}
	}
}

// Tools are large, so they travel only when asked for, and an outpost that
// already runs the version can still add them.
func TestKitTravels(t *testing.T) {
	a, b := start(t), start(t)
	a.stock(map[string]string{"openoutpost-9.1-linux-amd64": "l", "openoutpost-9.1-source.tar.gz": "source", "go1.99.1.linux-amd64.tar.gz": "golin"})
	if p := a.parcel("program=1"); bytes.Contains(p, []byte("golin")) || !bytes.Contains(p, []byte("source")) {
		t.Error("the tools went along unasked, or the program did not")
	}
	b.trust(a)
	b.s.net.change(func() { b.s.net.find(a.s.net.id.Key, "").Software = true })
	b.stock(map[string]string{"openoutpost-9.0-source.tar.gz": "old", "go1.98.linux-amd64.tar.gz": "old"})
	if rc, msg := b.drop(a.parcel("tools=1")); msg != "" {
		t.Fatal(msg, rc)
	}
	if err := b.s.shelve("../kit"); err == nil {
		t.Error("shelved something outside the updates")
	}
	if err := b.s.shelve("9.1"); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, k := range b.s.kitFiles() {
		names = append(names, k.Name)
	}
	if got := strings.Join(names, " "); got != "go1.99.1.linux-amd64.tar.gz openoutpost-9.1-linux-amd64 openoutpost-9.1-source.tar.gz" {
		t.Error(got)
	}
}
