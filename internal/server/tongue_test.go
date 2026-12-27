package server

import (
	"encoding/json"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"openoutpost/internal/lang"
	"openoutpost/internal/store"
	"openoutpost/web"

	"github.com/dop251/goja/parser"
)

func englishTexts(t *testing.T) (out []string) {
	b, err := web.FS.ReadFile("lang/en.json")
	var l []struct{ Text string }
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range l {
		out = append(out, x.Text)
	}
	return
}

// speaks adds a language in which every text is in brackets.
func (x *site) speaks(code string) *site {
	x.t.Helper()
	texts := map[string]string{}
	for _, k := range englishTexts(x.t) {
		v := "⟦" + strings.ReplaceAll(k, "|", "⟧|⟦") + "⟧"
		if lang.Check(k, v) == nil {
			texts[k] = v
		}
	}
	b, _ := json.Marshal(map[string]any{"name": "Brackets", "texts": texts})
	os.MkdirAll(filepath.Join(x.dir, "lang"), 0o755)
	if err := os.WriteFile(filepath.Join(x.dir, "lang", code+".json"), b, 0o644); err != nil {
		x.t.Fatal(err)
	}
	x.s.langs = nil
	x.s.loadLanguages()
	return x
}

func (x *site) in(code, path string) string {
	x.t.Helper()
	r, b := x.do("GET", path, "", "", "Accept-Language", code)
	if r.StatusCode != 200 {
		x.t.Fatalf("GET %s: %d", path, r.StatusCode)
	}
	return b
}

func TestLanguages(t *testing.T) {
	x := start(t).speaks("fr")
	post := x.add(store.Record{Kind: store.Post, Title: "Save", Body: "Your name", Author: "Library"})

	has(t, x.get("/board"), `<html lang="en"`, "<h1>Board</h1>", `value="fr"`)
	fr := x.in("fr-CA,fr;q=0.9,en;q=0.5", "/board/"+post.ID)
	has(t, fr, `<html lang="fr"`, "⟦Write a reply⟧", "<h1>Save</h1>", "<p>Your name</p>", "<strong>Library</strong>")
	hasNot(t, fr, "⟦Save⟧</h1>", "⟦Your name⟧</p>")

	// A choice counts more than the browser, and a request without cookies can say it.
	x.form("/view", "lang", "fr", "back", "/")
	page := x.get("/board")
	has(t, page, "<h1>⟦Board⟧</h1>", `aria-current="true">Brackets`)
	if _, b := x.do("GET", "/board", "", "", "X-Lang", "en"); !strings.Contains(b, "<h1>Board</h1>") {
		t.Error("X-Lang does not count")
	}
	x.form("/view", "lang", "nonsense", "back", "/")
	has(t, x.get("/board"), "<h1>⟦Board⟧</h1>")

	// Pages, scripts and the offline worker are of the same version.
	v := regexp.MustCompile(`data-v="([^"]+)"`).FindStringSubmatch(page)[1]
	if r, _ := x.do("GET", "/board", "", ""); r.Header.Get("X-App") != v || !strings.Contains(v, "-fr-") {
		t.Error("versions:", r.Header.Get("X-App"), v)
	}
	has(t, x.get("/sw.js"), `"shell-`+v+`"`)
	js := x.get("/static/app.js?v=" + v)
	has(t, js, "⟦Not posted:⟧")
	hasNot(t, x.get("/static/app.js?v="+x.s.assetHash), "⟦")
	for name, a := range x.s.tongues["fr"].assets {
		if strings.HasSuffix(name, ".js") {
			if _, err := parser.ParseFile(nil, name, string(a.raw), 0); err != nil {
				t.Error(name, err)
			}
		}
	}

	// Errors, with values in them.
	if _, b := x.form("/board", "title", "", "body", ""); !strings.Contains(b, "⟦") {
		t.Error("the error is in English")
	}
	if r, b := x.do("POST", "/api/v1/posts", "application/json", `{"title":""}`); r.StatusCode < 400 || !strings.Contains(b, "⟦") {
		t.Error("the API answers in English:", b)
	}
	x.form("/view", "lang", "en", "back", "/")
	hasNot(t, x.get("/board"), "⟦")
}

func TestPluginLanguages(t *testing.T) {
	x := start(t).speaks("fr")
	x.login()
	for _, id := range []string{"calendar", "checkin", "directory", "jobs", "market", "supplies", "games"} {
		x.form("/operator/plugin", "id", id, "enable", "1")
	}
	x.form("/view", "lang", "fr", "back", "/")
	for _, p := range []string{"/x/calendar/", "/x/calendar/add", "/x/calendar/?month=2030-02", "/x/checkin/", "/x/checkin/add?kind=safe", "/x/directory/", "/x/jobs/", "/x/market/", "/x/market/add", "/x/supplies/", "/x/games/"} {
		b := x.get(p)
		has(t, b, "⟦")
	}
	has(t, x.get("/x/calendar/?month=2030-02"), "⟦February⟧ 2030")

	// What a form chooses is stored the same in every language.
	x.form("/x/supplies/", "name", "Lamp oil", "count", "3", "cat", "Fuel", "terms", "ask")
	x.form("/x/supplies/", "name", "Odd thing", "count", "1", "cat", "nonsense", "terms", "ask")
	x.form("/x/market/add", "title", "A chair", "cat", "nonsense", "kind", "sell", "contact", "Ask", "days", "7")
	for _, f := range []string{"supplies", "market"} {
		b, err := os.ReadFile(filepath.Join(x.dir, "plugin-data", f+".json"))
		if err != nil {
			t.Fatal(err)
		}
		has(t, string(b), `"cat":"Other"`)
		hasNot(t, string(b), `"cat":"⟦`)
	}
	has(t, x.get("/x/supplies/"), "<h2>⟦Fuel⟧</h2>", "Lamp oil")
	x.form("/view", "lang", "en", "back", "/")
	has(t, x.get("/x/supplies/"), "<h2>Fuel</h2>")

	// A plugin can bring its own.
	x.install(zipped("plugin.json", `{"id":"tools","name":"Tools","version":"1","api":1}`,
		"main.js", `var K = ["Hammer"]; outpost.page("/", {title: "Tool shed", nav: true}, function () { return "<h1>Tool shed</h1><p>" + outpost.t(K[0]) + K[0] + outpost.lang() + "</p>"; });`,
		"lang/fr.json", `{"name":"Français","texts":{"Tool shed":"Remise","Hammer":"Marteau"}}`))
	x.form("/operator/plugin", "id", "tools", "enable", "1")
	b := x.in("fr", "/x/tools/")
	if c, _ := x.do("GET", "/x/tools/", "", "", "X-Lang", "fr"); c.StatusCode != 200 {
		t.Fatal(c.StatusCode)
	}
	_, b = x.do("GET", "/x/tools/", "", "", "X-Lang", "fr")
	has(t, b, "<h1>Remise</h1><p>MarteauHammerfr</p>", "<title>Remise", ">Remise</a>")
}

// Every page, to see what is not translated. Set SHOW=1 to list it.
func TestLeftInEnglish(t *testing.T) {
	x := start(t).speaks("fr")
	x.login()
	x.form("/view", "lang", "fr", "back", "/")
	word := regexp.MustCompile(`\pL{3}`)
	for _, p := range []string{"/", "/library", "/board", "/maps", "/offline", "/new", "/carry", "/carry/read", "/carry/pick-up", "/carry/drop", "/carry/genuine", "/menu", "/apps", "/write", "/outposts", "/keys", "/kit", "/code", "/bulletins", "/search?q=water", "/account", "/unconfirmed", "/community/new",
		"/operator", "/operator/accounts", "/operator/backup", "/operator/branding", "/operator/certificate", "/operator/content", "/operator/outposts", "/operator/plugins", "/operator/links", "/operator/apps", "/nothing"} {
		r, b := x.do("GET", p, "", "")
		if r.StatusCode >= 500 {
			t.Error(p, r.StatusCode)
		}
		b = regexp.MustCompile(`(?s)<(script|style|svg).*?</(script|style|svg)>`).ReplaceAllString(b, "")
		b = regexp.MustCompile(`<[^>]*>`).ReplaceAllString(b, "\x00")
		for strings.Contains(b, "⟦") {
			c := regexp.MustCompile(`(?s)⟦[^⟦⟧]*⟧`).ReplaceAllString(b, "\x00")
			if c == b {
				t.Error(p, "has brackets that do not match")
				break
			}
			b = c
		}
		var left []string
		for _, s := range strings.Split(html.UnescapeString(b), "\x00") {
			if s = strings.Join(strings.Fields(s), " "); word.MatchString(s) && !slices.Contains(left, s) {
				left = append(left, s)
			}
		}
		if os.Getenv("SHOW") != "" {
			t.Logf("%s: %q", p, left)
		}
	}
}

func TestLanguageFiles(t *testing.T) {
	files, _ := filepath.Glob("../../web/lang/*.json")
	all := englishTexts(t)
	for _, f := range files {
		if filepath.Base(f) == "en.json" {
			continue
		}
		b, _ := os.ReadFile(f)
		l, err := lang.Read(f, b)
		if err != nil {
			t.Error(err)
			continue
		}
		old := 0
		for k := range l.Texts {
			if !slices.Contains(all, k) {
				old++
			}
		}
		t.Logf("%s: %d of %d texts, and %d no longer used", l.Name, len(l.Texts)-old, len(all), old)
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the list is not checked without Go")
	}
	c := exec.Command("go", "run", "./tools/lang", "-check")
	c.Dir = "../.."
	if out, err := c.CombinedOutput(); err != nil {
		t.Errorf("%s", out)
	}
}
