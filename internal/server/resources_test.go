package server

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"openoutpost/internal/qr"
)

func TestResources(t *testing.T) {
	x := start(t).named("Cedar")
	x.s.opt.HTTPPort, x.s.opt.HTTPSPort = "8080", "8443"
	if _, err := x.s.Authority(); err != nil {
		t.Fatal(err)
	}
	drawing := func(text string) string {
		c, err := qr.Encode(text)
		if err != nil {
			t.Fatal(err)
		}
		return c.SVG("QR code")
	}
	guest := func(path string) (int, string) {
		r, err := http.Get(x.url + path)
		if err != nil {
			t.Fatal(err)
		}
		return r.StatusCode, body(r)
	}
	has(t, x.get("/library"), `href="/resources"`)
	_, page := guest("/resources")
	has(t, page, "/resources/connect", "/resources/setup", "/resources/cards", "/resources/runners")
	hasNot(t, page, "/resources/contacts", "/resources/keepers", "/resources/checkin", `name="password"`)
	_, page = guest("/resources/connect")
	has(t, page, "http://outpost.local:8080", drawing("http://outpost.local:8080/"), "paper-blank")
	if c, _ := guest("/resources/keepers"); c != 404 {
		t.Error("guests can print the sheet for keepers", c)
	}
	if r, err := http.PostForm(x.url+"/resources", url.Values{"wifi": {"x"}}); err != nil || r.StatusCode != 403 {
		t.Error("guests can change the sheets", err)
	}

	x.login()
	for _, bad := range [][2]string{{"", "12345678"}, {"Net", "short"}, {strings.Repeat("n", 33), ""}, {"Net", "two\nlines"}} {
		if c, _ := x.form("/resources", "wifi", bad[0], "password", bad[1]); c != 400 {
			t.Error("took", bad)
		}
	}
	x.form("/resources", "wifi", `Cedar; "guest"`, "password", `a:b,c\d;12`, "help", "The desk in the library")
	join := drawing(`WIFI:T:WPA;S:Cedar\; \"guest\";P:a\:b\,c\\d\;12;;`)
	page = x.get("/resources/connect")
	has(t, page, join, `a:b,c\d;12`, "The desk in the library")
	has(t, x.get("/resources/cards"), `a:b,c\d;12`)
	_, page = guest("/resources/connect")
	has(t, page, "Cedar; ", "Ask for the password", `<option value="connect" selected>`)
	hasNot(t, page, join, `a:b,c\d;12`)
	_, page = guest("/resources")
	hasNot(t, page, `a:b,c\d;12`)
	x.form("/resources", "wifi", "Open", "password", "")
	_, page = guest("/resources/connect")
	has(t, page, drawing("WIFI:T:nopass;S:Open;;"), "It has no password")

	x.form("/operator/branding", "name", "Cedar", "contacts", "Town clinic | 555-0100 | Day and night", "image_limit", "10")
	x.form("/operator/plugin", "id", "checkin", "do", "on")
	page = x.get("/resources/all")
	has(t, page, "Town clinic", "555-0100", x.s.ownCode(), x.s.auth.Fingerprint(), x.s.ownURL(), drawing("http://outpost.local:8080/setup"), drawing("http://outpost.local:8080/x/checkin/"))
	if n := strings.Count(page, "<article"); n != 7 {
		t.Error(n, "sheets")
	}
	if n := strings.Count(page, `class="paper-card"`); n != 8 {
		t.Error(n, "cards")
	}
	// Other details, for one printout only.
	x.form("/resources", "wifi", "Net", "password", "secret-word", "help", "The desk")
	before := x.s.config().Sheets
	c, page := x.form("/resources/print", "name", "Cedar", "wifi", "Fair", "password", "one-day-only", "web", "outpost.local:8080", "sheet", "connect")
	if has(t, page, drawing("WIFI:T:WPA;S:Fair;P:one-day-only;;"), "Change details"); c != 200 || x.s.config().Sheets != before {
		t.Error("the settings changed", c)
	}
	_, page = x.form("/resources/print", "name", "Cedar", "wifi", "Net", "password", "secret-word", "ask", "1", "web", "outpost.local:8080", "sheet", "connect")
	has(t, page, "Ask for the password")
	hasNot(t, page, "P:secret-word")
	_, page = guest("/resources/print")
	has(t, page, `value="Net"`)
	hasNot(t, page, "secret-word")
	r, _ := http.PostForm(x.url+"/resources/print", url.Values{"name": {"Cedar"}, "wifi": {"Net"}, "web": {"outpost.local:8080"}, "sheet": {"connect"}})
	has(t, body(r), "Ask for the password")

	// Blank sheets are for any outpost, so they say nothing about this one.
	_, page = guest("/resources/all?blank=1")
	page = page[strings.Index(page, "<article"):strings.LastIndex(page, "</article>")]
	hasNot(t, page, "Cedar", "secret-word", ">Net<", "The desk", "Town clinic", "555-0100", "<svg", "<img", x.s.ownCode(), x.s.ownURL(), x.s.auth.Fingerprint())
	if n := strings.Count(page, "<article"); n != 7 {
		t.Error(n, "blank sheets")
	}
	if n := strings.Count(page, "paper-empty"); n != 8 {
		t.Error(n, "blank cards")
	}
	_, page = guest("/resources/keepers?blank=1")
	has(t, page, "paper-blank", `href="/resources/keepers"`)
	has(t, x.get("/resources/cards"), "/resources/cards?blank=1")

	// Another outpost gets nothing that belongs to this one.
	page = x.get("/resources/print?for=other")
	has(t, page, `value="http://outpost.local:8080"`)
	hasNot(t, page, "secret-word", `value="Net"`, x.s.ownURL())
	_, page = x.form("/resources/print", "for", "other", "name", "Birch", "wifi", "Birch Net", "web", "http://10.0.0.7/", "own", "birch-abcd.local:8443", "sheet", "all")
	has(t, page, "Birch", drawing("http://10.0.0.7/setup"), "https://birch-abcd.local:8443", drawing("WIFI:T:nopass;S:Birch Net;;"), x.s.ownCode())
	hasNot(t, page, "Town clinic", x.s.auth.Fingerprint(), "The desk", "paper-keepers", "paper-checkin")
	if n := strings.Count(page, "<article"); n != 4 {
		t.Error(n, "sheets for another outpost")
	}
	for _, bad := range [][]string{{"name", "", "web", "a.local"}, {"name", "B", "web", ""}, {"name", "B", "web", "javascript://x"}, {"name", "B", "web", "http://a b"}, {"name", "B", "web", "a.local", "wifi", "N", "password", "short"}} {
		if c, _ := x.form("/resources/print", append(bad, "for", "other")...); c != 400 {
			t.Error("took", bad, c)
		}
	}
	// Without names on the network, the number is all there is.
	x.s.opt.Unlisted = true
	hasNot(t, x.get("/resources/connect"), "outpost.local")
}

func TestPrintForNeighbour(t *testing.T) {
	x, y := start(t).named("Cedar"), start(t).named("Birch")
	x.login()
	y.login()
	x.trust(y)
	page := x.get("/resources/print")
	has(t, page, "/resources/print?for="+y.s.ownCode())
	page = x.get("/resources/print?for=" + y.s.ownCode())
	has(t, page, `name="name" maxlength="60" value="Birch"`)
	_, page = x.form("/resources/print", "for", y.s.ownCode(), "name", "Birch", "web", "outpost.local:8080", "sheet", "runners")
	has(t, page, x.s.ownCode(), y.s.ownCode())
	if n := strings.Count(page, "<th>Birch</th>"); n != 1 {
		t.Error("Birch is listed", n, "times")
	}
}

func body(r *http.Response) string {
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return string(b)
}

func TestSandboxHelp(t *testing.T) {
	got := string(withHelp([]byte("<html><head><SCRIPT src=a.js></SCRIPT><script>b</script>")))
	if i, j := strings.Index(got, sandboxHelp), strings.Index(got, "<SCRIPT src"); i < 0 || i > j || strings.Count(got, sandboxHelp) != 1 {
		t.Error(got)
	}
	if plain := "<p>no scripts</p>"; string(withHelp([]byte(plain))) != plain {
		t.Error("changed a page without scripts")
	}
}
