package server

import (
	"archive/zip"
	"bytes"
	"mime/multipart"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/line"
	"openoutpost/internal/store"
)

func zipped(files ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		w, _ := z.Create(files[i])
		w.Write([]byte(files[i+1]))
	}
	z.Close()
	return b.Bytes()
}

func hello(version, perms, main string) []byte {
	return zipped("hello/plugin.json", `{"id":"hello","name":"Hello","version":"`+version+`","api":1,"permissions":[`+perms+`]}`, "hello/main.js", main, "hello/assets/a.css", "p{}", "hello/.DS_Store", "x")
}

func (x *site) install(b []byte) (int, string) {
	x.t.Helper()
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	w, _ := m.CreateFormFile("file", "plugin.zip")
	w.Write(b)
	m.Close()
	r, page := x.do("POST", "/operator/plugins", m.FormDataContentType(), body.String())
	return r.StatusCode, page
}

const greet = `outpost.page("/", {title: "Hello"}, function () { var n = (outpost.storage.get("n") || 0) + 1; outpost.storage.set("n", n); return "VERSION visit " + n; });`

func TestPluginPage(t *testing.T) {
	x := start(t)
	if st, _ := x.install(hello("1", "", "")); st == 200 {
		if _, err := os.Stat(filepath.Join(x.dir, "plugins", "hello")); err == nil {
			t.Fatal("anyone can install plugins")
		}
	}
	x.login()
	dir := x.s.opt.PluginDirs
	if len(dir) == 0 {
		t.Fatal("the test needs a folder for plugins")
	}
	x.enable("supplies")
	other := x.s.plug.Get("supplies")
	old := func(v string) string { return strings.Replace(greet, "VERSION", v, 1) }

	st, page := x.install(hello("1.0", `"storage"`, old("one")))
	if st != 200 {
		t.Fatal(page)
	}
	has(t, page, "Hello was added", "Turn on", "Remove Hello")
	if r, _ := x.do("GET", "/x/hello/", "", ""); r.StatusCode != 404 {
		t.Error("a new plugin runs before the operator turned it on")
	}
	x.form("/operator/plugin", "id", "hello", "do", "on")
	has(t, x.get("/x/hello/"), "one visit 1")

	// An update keeps what was stored, and everything else goes on running.
	_, page = x.install(hello("1.1", `"storage"`, old("two")))
	has(t, page, "updated from version 1.0 to 1.1", "Back to 1.0")
	has(t, x.get("/x/hello/"), "two visit 2")
	// One that does not start changes nothing.
	st, page = x.install(hello("1.2", `"storage"`, "this is not a script"))
	if st != 400 {
		t.Error(st)
	}
	has(t, page, "does not start", "1.1 runs again")
	has(t, x.get("/x/hello/"), "two visit 3")
	_, page = x.form("/operator/plugin", "id", "hello", "do", "back")
	has(t, page, "back to version 1.0")
	has(t, x.get("/x/hello/"), "one visit 4")
	// One that wants more has to be turned on again.
	_, page = x.install(hello("2.0", `"storage","links"`, old("three")))
	has(t, page, "asks for more than before")
	if r, _ := x.do("GET", "/x/hello/", "", ""); r.StatusCode != 404 {
		t.Error("it runs with permissions nobody agreed to")
	}
	x.form("/operator/plugin", "id", "hello", "do", "on")
	has(t, x.get("/x/hello/"), "three visit 5")
	if x.s.plug.Get("supplies") != other {
		t.Error("another plugin was restarted")
	}
	if !x.s.config().Plugins["hello"] {
		t.Error("it would be off after a restart")
	}

	r, z := x.do("GET", "/operator/plugins/file?id=hello", "", "")
	if r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	x.form("/operator/plugin", "id", "hello", "do", "remove", "data", "1")
	if r, _ := x.do("GET", "/x/hello/", "", ""); r.StatusCode != 404 {
		t.Error("still there")
	}
	_, page = x.install([]byte(z))
	has(t, page, "Hello was added")
	x.form("/operator/plugin", "id", "hello", "do", "on")
	has(t, x.get("/x/hello/"), "three visit 1")

	for name, b := range map[string][]byte{
		"not a zip file":       []byte("hello"),
		"no plugin.json":       zipped("a.txt", "x"),
		"more than one plugin": zipped("a/plugin.json", "{}", "b/plugin.json", "{}"),
		"not allowed":          zipped("plugin.json", `{"id":"evil","version":"1","api":1}`, "main.js", "", "../../evil.js", "x"),
		"no main.js":           zipped("plugin.json", `{"id":"evil","version":"1","api":1}`),
		"unknown permission":   zipped("plugin.json", `{"id":"evil","version":"1","api":1,"permissions":["all"]}`, "main.js", ""),
		"id must use":          zipped("plugin.json", `{"id":"../x","version":"1","api":1}`, "main.js", ""),
	} {
		st, page := x.install(b)
		if st != 400 || !strings.Contains(page, name) {
			t.Errorf("%s: %d", name, st)
		}
	}
	left, _ := os.ReadDir(dir[0])
	for _, e := range left {
		if e.Name() != "hello" && !strings.HasPrefix(e.Name(), ".old-") {
			t.Error("left behind:", e.Name())
		}
	}
	// One of the same name as a built-in takes its place until it is removed.
	x.install(zipped("plugin.json", `{"id":"jobs","name":"My jobs","version":"9","api":1}`, "main.js", `outpost.page("/", {title: "Mine"}, function () { return "mine"; });`))
	x.form("/operator/plugin", "id", "jobs", "do", "on")
	has(t, x.get("/x/jobs/"), "mine")
	_, page = x.form("/operator/plugin", "id", "jobs", "do", "remove")
	hasNot(t, page, "Remove My jobs")
	if p := x.s.plug.Find("jobs"); p == nil || p.Installed {
		t.Error("the built-in one did not come back")
	}
}

// A plugin that adds a kind of link, over a real connection.
func TestPluginLink(t *testing.T) {
	cable := &line.Cable{}
	var at [2]string
	for i := range at {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		at[i] = l.Addr().String()
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go cable.Serve(i, c)
			}
		}()
	}
	// Messages as hexadecimal text, one on each line.
	const src = `outpost.link.provide({name: "Pigeon", about: "Slow but sure", over: "stream", minutes: 5,
		fields: [{id: "loft", label: "Loft", options: [["a", "North"], ["b", "South"]], value: "b"}],
		open: function (set, secret) {
			if (set.loft !== "b" || secret("x").length !== 32) throw new Error("wrong settings");
			var rest = "", n = 0;
			return {size: 200, time: function (n) { return 0.001 + n / 1e6; }, answer: 0.1, pause: 60, most: 2000,
				encode: function (b) { var s = ""; b.forEach(function (x) { s += (x < 16 ? "0" : "") + x.toString(16); }); s += "\n"; var o = new Uint8Array(s.length); for (var i = 0; i < s.length; i++) o[i] = s.charCodeAt(i); return o; },
				decode: function (b) { b.forEach(function (x) { rest += String.fromCharCode(x); }); var l = rest.split("\n"); rest = l.pop(); n += l.length; return l.map(function (s) { var o = new Uint8Array(s.length / 2); for (var i = 0; i < o.length; i++) o[i] = parseInt(s.substr(2 * i, 2), 16); return o; }); },
				facts: function () { return [["Pigeons seen", n]]; }};
		}});`
	z := zipped("plugin.json", `{"id":"pigeon","name":"Pigeons","version":"1","api":1,"permissions":["links","devices"]}`, "main.js", src)
	a, b := start(t).named("Alder"), start(t).named("Birch")
	a.trust(b)
	b.trust(a)
	for i, x := range []*site{a, b} {
		x.login()
		if st, page := x.install(z); st != 200 {
			t.Fatal(page)
		}
		_, page := x.form("/operator/plugin", "id", "pigeon", "do", "on")
		has(t, page, "It adds a way for", "Pigeon")
		has(t, x.get("/operator/links?add=x/pigeon"), "Slow but sure", "Loft", "Where it is")
		if st, page := x.form("/operator/links", "kind", "x/pigeon", "minutes", "5", "do", "on", "set-device", at[i], "set-loft", "b"); st != 200 {
			t.Fatal(page)
		}
		defer x.s.stopLinks(x.s.links.List...)
	}
	wait := func(id string) bool {
		for range 200 {
			if b.knows(id) {
				return true
			}
			time.Sleep(50 * time.Millisecond)
		}
		return false
	}
	p := a.add(store.Record{Kind: store.Post, Title: "By pigeon", Body: strings.Repeat("coo ", 200)})
	if !wait(p.ID) {
		t.Fatal("nothing arrived", a.get("/operator/links"))
	}
	has(t, a.get("/operator/links"), "Pigeons seen", "In reach")
	// Turned off and on again, the link comes back by itself.
	a.form("/operator/plugin", "id", "pigeon", "do", "off")
	time.Sleep(50 * time.Millisecond)
	has(t, a.get("/operator/links"), "plugin that is turned off")
	a.form("/operator/plugin", "id", "pigeon", "do", "on")
	if p := a.add(store.Record{Kind: store.Post, Title: "Again", Body: "coo"}); !wait(p.ID) {
		t.Error("the link did not come back")
	}
}

// Ways to carry news belong on the page for that, and not in the menu.
func TestCarryWays(t *testing.T) {
	x := start(t)
	hasNot(t, x.get("/carry"), "By sound", "data-keep")
	x.login()
	x.form("/operator/plugin", "id", "sound", "do", "on")
	page := x.get("/carry")
	has(t, page, "Pick up a parcel", "By sound", "Not set up at", "Set it up under Links", `href="/x/sound/"`, `data-keep="/x/sound/"`)
	has(t, x.get("/carry/read"), "By sound")
	hasNot(t, x.get("/"), `href="/x/sound/"`)
	hasNot(t, x.get("/menu"), `href="/x/sound/"`)
	x.s.links.List = append(x.s.links.List, &linkState{ID: "a", Kind: "x/sound", On: true})
	has(t, x.get("/carry"), "Ready at")
}
