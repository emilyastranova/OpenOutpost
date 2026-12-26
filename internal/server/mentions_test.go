package server

import (
	"strings"
	"testing"

	"openoutpost/internal/library"
)

func TestMentionText(t *testing.T) {
	find := func(h string) string {
		if h == "ann" || h == "bo.lee" || h == "ann@cedar-hollow" {
			return "/people/" + h
		}
		return ""
	}
	for in, want := range map[string]string{
		"Hi @ann, and @Bo.Lee.":        `Hi <a href="/people/ann">@ann</a>, and <a href="/people/bo.lee">@Bo.Lee</a>.`,
		"**@ann** (@ann@cedar-hollow)": `<strong><a href="/people/ann">@ann</a></strong> (<a href="/people/ann@cedar-hollow">@ann@cedar-hollow</a>)`,
		"@zoe and @ and @@ann":         `@zoe and @ and @@ann`,
		"`@ann` \\@ann":                `<code>@ann</code> @ann`,
		"bo@ann x@ann.org /@ann":       `bo@ann <a href="mailto:x@ann.org">x@ann.org</a> /@ann`,
		"[see @ann there](/board)":     `<a href="/board">see @ann there</a>`,
		"@ann@elsewhere":               `@ann@elsewhere`,
	} {
		if got := strings.TrimSpace(library.PostedBy(in, find)); got != "<p>"+want+"</p>" {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
	if got := library.Posted("@ann"); strings.Contains(got, "href") {
		t.Error(got)
	}
}

func TestMentions(t *testing.T) {
	a, b := start(t).named("Cedar Hollow"), start(t).named("Birch")
	a.trust(b)
	b.trust(a)
	ann, bo, sam := a.join("Ann Lee"), a.join("Bo"), b.join("Sam")
	b.join("Ann Lee") // someone else with the same username
	const link = `<a href="/people/ann-lee">@ann-lee</a>`

	_, p := bo.post(map[string]string{"title": "Bridge", "body": "Ask @ann-lee or @nobody about it."})
	id := p["id"].(string)
	has(t, a.get("/board/"+id), link, "or @nobody about")
	has(t, ann.get("/new"), "Bo mentioned you: Bridge", "Mentions you")
	has(t, ann.get("/api/v1/news"), `"you":true`)
	for _, v := range []*site{bo, a.visitor()} {
		hasNot(t, v.get("/api/v1/news"), `"you"`, "mentioned you")
	}
	// Whoever wrote nothing is not listed, but can be found by username.
	has(t, a.get("/api/v1/people"), `"handle":"bo"`)
	hasNot(t, a.get("/api/v1/people"), "ann-lee")
	has(t, a.get("/api/v1/people?q=ann-lee"), `"name":"Ann Lee"`)
	hasNot(t, a.get("/api/v1/people?q=ann"), "Ann")
	ann.post(map[string]string{"title": "Mill", "body": "Note to @ann-lee."})
	hasNot(t, ann.get("/new"), "mentioned you: Mill")

	// At another outpost, @ann-lee is still the one at the first.
	if _, msg := b.drop(a.parcel("")); msg != "" {
		t.Fatal(msg)
	}
	away := "/people/ann-lee@" + a.s.ownCode()
	has(t, b.get("/board/"+id), `<a href="`+away+`">@ann-lee</a>`)
	has(t, b.get("/api/v1/people"), `"handle":"ann-lee@cedar-hollow"`, `"url":"`+away+`"`)
	hasNot(t, b.get("/api/v1/people"), `"handle":"ann-lee"`)

	// An answer from there reaches her at home.
	_, p = sam.post(map[string]string{"title": "Thanks", "body": "Good to know, @ann-lee@cedar-hollow."})
	has(t, b.get("/board/"+p["id"].(string)), `<a href="`+away+`">@ann-lee@cedar-hollow</a>`)
	if _, msg := a.drop(b.parcel("")); msg != "" {
		t.Fatal(msg)
	}
	has(t, a.get("/board/"+p["id"].(string)), `<a href="/people/ann-lee">@ann-lee@cedar-hollow</a>`)
	has(t, ann.get("/new"), "Sam mentioned you: Thanks")

	has(t, func() string {
		_, page := a.do("POST", "/api/v1/preview", "application/json", `{"body":"@ann-lee"}`)
		return strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\"`, `"`).Replace(page)
	}(), link)
}
