package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/carry"
	"openoutpost/internal/store"
)

// at is the same browser at another outpost. Its cookies do not depend on the
// port, so this is what happens when two outposts have one address.
func (x *site) at(y *site) *site {
	v := *y
	c := *y.c
	c.Jar = x.c.Jar
	v.c = &c
	return &v
}

func TestTwoOutpostsOneAddress(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	ann := a.join("Ann")
	there := ann.at(b)
	hasNot(t, there.get("/account"), "Sign out")
	has(t, there.get("/account"), "Sign in to Birch", b.s.ownCode()[:5])

	// Signing in, working as operator and signing out at one leaves the other alone.
	b.s.limit = limiter{}
	if st, _ := there.form("/account/new", "username", "ann-b", "password", "a good password"); st != 200 {
		t.Fatal(st)
	}
	there.login()
	has(t, there.get("/operator"), "Accounts and roles", "This machine")
	has(t, ann.get("/operator"), "Operator password")
	has(t, ann.get("/account"), "<strong>ann</strong>", "Sign out")
	has(t, there.get("/account"), "<strong>ann-b</strong>")
	there.form("/account/sign-out")
	there.form("/operator/logout")
	has(t, there.get("/operator"), "Operator password")
	has(t, ann.get("/account"), "<strong>ann</strong>", "Sign out")

	// What a page of one outpost sends never lands at the other.
	body := `{"title":"Meet at the bridge","body":"Six o'clock."}`
	r, page := there.do("POST", "/api/v1/posts", "application/json", body, "X-Outpost", a.s.sid())
	if r.StatusCode != 409 || r.Header.Get("X-Outpost") != b.s.sid() || len(b.s.posts(false)) != 0 {
		t.Error(r.StatusCode, page)
	}
	if r, page = ann.do("POST", "/api/v1/posts", "application/json", body, "X-Outpost", a.s.sid()); r.StatusCode >= 300 {
		t.Error(r.StatusCode, page)
	}
}

func TestOldCookie(t *testing.T) {
	a, b := start(t), start(t)
	ann := a.join("Ann")
	u, _ := url.Parse(a.url)
	var tok string
	for _, c := range ann.c.Jar.Cookies(u) {
		if c.Name == a.s.cookie("account") {
			tok = c.Value
		}
	}
	old := a.visitor()
	old.c.Jar.SetCookies(u, []*http.Cookie{{Name: "account", Value: tok, Path: "/"}})
	hasNot(t, old.at(b).get("/account"), "Sign out")
	has(t, old.get("/account"), "<strong>ann</strong>")
	names := ""
	for _, c := range old.c.Jar.Cookies(u) {
		names += c.Name + " "
	}
	if names != a.s.cookie("account")+" " {
		t.Error(names)
	}
	has(t, old.get("/account"), "<strong>ann</strong>")
}

func (x *site) face(shade uint8) {
	x.t.Helper()
	m := image.NewGray(image.Rect(0, 0, 200, 200))
	for i := range m.Pix {
		m.Pix[i] = shade
	}
	var pic, b bytes.Buffer
	jpeg.Encode(&pic, m, nil)
	w := multipart.NewWriter(&b)
	f, _ := w.CreateFormFile("picture", "me.jpg")
	f.Write(pic.Bytes())
	w.Close()
	x.s.limit = limiter{}
	if r, page := x.do("POST", "/account/picture", w.FormDataContentType(), b.String()); r.StatusCode != 200 {
		x.t.Fatal(r.StatusCode, page)
	}
}

func TestAuthorsTravel(t *testing.T) {
	a, b, c := start(t).named("Longmont"), start(t).named("Birch"), start(t).named("Cedar")
	b.trust(a)
	c.trust(b)
	ann, bo := a.join("Ann Lee"), a.join("Bo")
	profile := func(v *site, kv ...string) {
		t.Helper()
		if st, page := v.form("/account", append([]string{"do", "profile", "travels", "1"}, kv...)...); st != 200 {
			t.Fatal(st, page)
		}
	}
	profile(ann, "display", "Ann Lee", "pronouns", "she/they", "travel", "1", "bio", "I fix *radios*.\r\n\r\n\r\n- by hand", "how", "Phone", "detail", "555-0199")
	ann.face(90)
	profile(bo, "display", "Bo", "pronouns", "he/him", "bio", "Private man")
	bo.face(200)
	_, p := ann.post(map[string]string{"title": "Bridge is out", "body": "Go by the mill."})
	id := p["id"].(string)
	bo.post(map[string]string{"title": "Lost dog", "body": "Brown."})
	a.join("Quiet") // wrote nothing, so stays unknown

	first := a.parcel("pictures=1")
	for _, secret := range []string{"555-0199", "quiet", "he/him", "Private man"} {
		if bytes.Contains(first, []byte(secret)) {
			t.Error("the parcel tells", secret)
		}
	}
	if rc, msg := b.drop(first); msg != "" || rc.Refused != 0 || rc.Added != 2 {
		t.Fatal(msg, rc)
	}
	page := b.get("/board/" + id)
	has(t, page, "ann-lee@longmont", "she/they", `src="/faces/`, "Ann Lee")
	has(t, b.get("/board"), "ann-lee@longmont", "bo@longmont")
	pic := page[strings.Index(page, "/faces/"):]
	pic = pic[:strings.Index(pic, `"`)]
	if r, _ := b.do("GET", pic, "", ""); r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/jpeg" {
		t.Error(pic, r.StatusCode)
	}
	who := "/people/ann-lee@" + a.s.ownCode()
	has(t, page, who)
	has(t, b.get(who), "Bridge is out", "has an account at <strong>Longmont</strong>", "she/they")
	hasNot(t, b.get(who), "555-0199")
	for _, page := range []string{b.get(who), a.get("/people/ann-lee")} {
		has(t, page, "I fix <em>radios</em>.", "<li>by hand</li>")
	}
	if n := strings.Count(ann.get("/account"), `class="way-row"`); n != 1 {
		t.Error("rows with one contact:", n)
	}
	if n := strings.Count(ann.get("/account?more=1"), `class="way-row"`); n != 2 {
		t.Error("rows after asking for another:", n)
	}
	if n := strings.Count(bo.get("/account"), `class="way-row"`); n != 1 {
		t.Error("rows at first:", n)
	}
	l, _ := os.ReadDir(filepath.Join(b.s.opt.DataDir, "faces-away"))
	if len(l) != 1 {
		t.Error("pictures that came:", len(l))
	}

	// An account with the same name here is someone else.
	b.join("ann-lee")
	hasNot(t, b.get("/people/ann-lee"), "Bridge is out")

	// Passed on by an outpost in between, still under the first one's signature.
	if _, msg := c.drop(b.parcel("pictures=1")); msg != "" {
		t.Fatal(msg)
	}
	has(t, c.get("/board/"+id), "ann-lee@longmont", "she/they", `src="/faces/`, "Passed on by Birch")

	// Changes follow, and so does a change of mind.
	time.Sleep(1100 * time.Millisecond)
	profile(ann, "display", "Annie", "pronouns", "they/them")
	if _, msg := b.drop(a.parcel("pictures=1")); msg != "" {
		t.Fatal(msg)
	}
	page = b.get("/board/" + id)
	has(t, page, "Annie", "ann-lee@longmont")
	hasNot(t, page, "Ann Lee", "she/they", "they/them", `src="/faces/`)
	b.s.sweepFaces()
	if l, _ = os.ReadDir(filepath.Join(b.s.opt.DataDir, "faces-away")); len(l) != 0 {
		t.Error("an old picture stayed")
	}
	b.drop(first) // an old parcel does not bring the old name back
	hasNot(t, b.get("/board/"+id), "Ann Lee")

	// Two outposts with one name are told apart.
	d := start(t).named("Longmont")
	b.trust(d)
	cy := d.join("Cy")
	cy.post(map[string]string{"title": "Rope", "body": "x"})
	b.drop(d.parcel(""))
	has(t, b.get("/board"), "cy@longmont-"+strings.ToLower(d.s.ownCode()[:5]), "ann-lee@longmont-"+strings.ToLower(a.s.ownCode()[:5]))
}

// An outpost can only describe its own people.
func TestForgedPerson(t *testing.T) {
	a, evil, b := start(t).named("Alder"), start(t).named("Alder"), start(t)
	ann := a.join("Ann")
	_, p := ann.post(map[string]string{"title": "Water", "body": "x"})
	b.trust(a)
	b.drop(a.parcel(""))
	var rc receipt
	say := func(p carry.Person) {
		x, err := evil.s.net.id.Sign("item", carry.Item{Type: carry.Someone, Outpost: "Alder", Stamp: time.Now().Unix() + 1000, Target: "ann", Person: &p})
		if err != nil {
			t.Fatal(err)
		}
		lines, _ := carry.EncodeLines([]carry.Line{{Signed: x}})
		if err := b.s.takeItems(bytes.NewReader(lines), &carry.Parcel{Key: evil.s.net.id.Key}, true, &rc); err != nil {
			t.Fatal(err)
		}
	}
	say(carry.Person{Username: "ann", Name: "Mallory"})
	hasNot(t, b.get("/board/"+p["id"].(string)), "Mallory")
	n := len(b.s.net.People)
	for _, bad := range []carry.Person{{Username: "bo"}, {Username: "ann", Name: "Operator <b>"}, {Username: "ann", Picture: "../../config"}, {Username: "ann", Pronouns: strings.Repeat("x", 500)}} {
		if fitPerson(carry.Item{Target: "ann", Person: &bad}) {
			t.Errorf("%+v", bad)
		}
	}
	if len(b.s.net.People) != n {
		t.Error("stored something odd")
	}
}

func TestHideOutposts(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	b.trust(a)
	a.enable("market")
	b.enable("market")
	a.form("/x/market/add", "kind", "sell", "title", "Alder honey", "price", "3", "contact", "Stall", "days", "30")
	a.add(store.Record{Kind: store.Post, Title: "Alder post", Body: "lantern", Author: "Z", Category: "note"})
	a.add(store.Record{Kind: store.Page, Title: "Alder page", Body: "lantern", Author: "Z"})
	a.add(store.Record{Kind: store.Bulletin, Title: "Alder bulletin", Body: "lantern", Author: "Alder"})
	a.add(store.Record{Kind: store.Place, Title: "Alder place", Body: "lantern", Author: "Z", Category: "water", Geo: &store.Geo{Lat: 40, Lon: -105}})
	b.add(store.Record{Kind: store.Post, Title: "Birch post", Body: "lantern", Author: "Y", Category: "note"})
	if _, msg := b.drop(a.parcel("")); msg != "" {
		t.Fatal(msg)
	}
	pages := map[string]string{"/": "Alder post", "/board": "Alder post", "/library": "Alder page", "/bulletins": "Alder bulletin", "/maps": "Alder place", "/search?q=lantern": "Alder page", "/new": "Alder place",
		"/x/market/": "Alder honey", "/api/v1/posts": "Alder post", "/api/v1/news": "Alder bulletin", "/maps/places.gpx": "Alder place", "/export?what=all&format=txt": "Alder page"}
	member, guest, other := b.join("Meg"), b.visitor(), b.visitor()
	look := func(v *site, shown bool) {
		t.Helper()
		for u, w := range pages {
			if strings.Contains(v.get(u), w) != shown {
				t.Errorf("%s: %q, want shown %v", u, w, shown)
			}
		}
	}
	has(t, b.get("/outposts"), "Alder", "Hide it")
	for _, v := range []*site{member, guest} {
		look(v, true)
		if st, _ := v.form("/outposts", "code", a.s.ownCode(), "hide", "1"); st != 200 {
			t.Fatal(st)
		}
		look(v, false)
		has(t, v.get("/board"), "Birch post")
		has(t, v.get("/outposts"), "Hidden from you", "Show it again")
	}
	look(other, true)
	if st, _ := guest.form("/outposts", "code", b.s.ownCode(), "hide", "1"); st != 404 {
		t.Error("hid the outpost itself:", st)
	}

	// Copies are fetched without cookies, so the page says what to leave out.
	_, copied := other.do("GET", "/board", "", "", "X-Hide", a.s.ownCode())
	hasNot(t, copied, "Alder post")
	has(t, copied, `data-hide="`+a.s.ownCode()+`"`)
	var packs struct{ Layout string }
	json.Unmarshal([]byte(guest.get("/api/v1/packs")), &packs)
	if packs.Layout == "" || strings.Contains(other.get("/api/v1/packs"), packs.Layout) {
		t.Error("kept pages are not brought up to date after hiding")
	}
	for _, v := range []*site{member, guest} {
		v.form("/outposts", "code", a.s.ownCode(), "hide", "0")
		look(v, true)
	}
}

func TestOutpostNames(t *testing.T) {
	x := start(t)
	x.s.opt.HTTPSPort = "8443"
	if _, err := x.s.Authority(); err != nil {
		t.Fatal(err)
	}
	var told []string
	x.s.opt.Named = func(n []string) { told = n }
	five := strings.ToLower(x.s.ownCode()[:5])
	if !x.s.unnamed() || x.s.Address() != "outpost-"+five+".local" || x.s.auth.Extra()[0] != x.s.Address() {
		t.Fatal(x.s.config().Name, x.s.Address(), x.s.auth.Extra())
	}
	x.login()
	has(t, x.get("/operator"), "no name yet")
	x.form("/operator/branding", "name", "Longmont Library", "tagline", "News for the east side", "image_limit", "10")
	at := "longmont-library-" + five[:4] + ".local"
	if x.s.Address() != at || len(told) != 1 || told[0] != at {
		t.Fatal(x.s.Address(), told)
	}
	hasNot(t, x.get("/operator"), "no name yet")
	has(t, x.get("/account"), "Sign in to Longmont Library", "News for the east side")
	has(t, x.get("/setup"), "https://"+at+":8443")
	x.form("/operator/branding", "name", "Longmont", "image_limit", "10") // people may use the address by now
	if x.s.Address() != at {
		t.Error(x.s.Address())
	}
	x.form("/operator/branding", "name", "Longmont", "image_limit", "10", "move", "1")
	if at = "longmont-" + five[:4] + ".local"; x.s.Address() != at || len(x.s.auth.Extra()) != 1 {
		t.Error(x.s.Address(), x.s.auth.Extra())
	}

	// What it is for goes along in parcels.
	x.form("/operator/branding", "name", "Longmont", "tagline", "News for the east side", "image_limit", "10")
	y := start(t)
	y.trust(x)
	y.drop(x.parcel(""))
	has(t, y.get("/outposts"), "Longmont", "News for the east side")

	for in, want := range map[string]string{"Cedar Hollow": "cedar-hollow", "Łódź": "odz", "a.b_c": "a-b-c", "…": "outpost"} {
		if got := slug(in); got != want {
			t.Error(in, got)
		}
	}
}

func TestShortName(t *testing.T) {
	a, b, c := start(t).named("Cedar Hollow Library"), start(t).named("Birch"), start(t).named("Alder")
	b.trust(a)
	c.trust(b)
	a.login()
	ann, sam := a.join("Ann"), b.join("Sam")
	set := func(short string) int {
		code, _ := a.form("/operator/branding", "name", "Cedar Hollow Library", "short", short, "image_limit", "10")
		return code
	}
	carryAll := func() {
		t.Helper()
		if _, msg := b.drop(a.parcel("")); msg != "" {
			t.Fatal(msg)
		}
		if _, msg := c.drop(b.parcel("")); msg != "" {
			t.Fatal(msg)
		}
	}
	_, p := ann.post(map[string]string{"title": "Bridge", "body": "It is closed."})
	id := p["id"].(string)
	carryAll()
	has(t, b.get("/board/"+id), "ann@cedar-hollow-library")

	for _, bad := range []string{"é", "x", "-cedar", "a.b", "a_b", strings.Repeat("x", 31), "<b>"} {
		if code := set(bad); code != 400 || a.s.config().Short != "" {
			t.Error(bad, code, a.s.config().Short)
		}
	}
	old := a.s.Address()
	if code := set("@Cedar "); code != 200 || a.s.config().Short != "cedar" || a.s.config().Name != "Cedar Hollow Library" || a.s.Address() != old {
		t.Fatal(code, a.s.config().Short, a.s.config().Name, a.s.Address())
	}
	has(t, ann.get("/account"), "ann@cedar<")
	has(t, a.get("/api/v1/status"), `"handle":"cedar"`)
	// It gets around with the next parcel, also through another outpost, and
	// without anything new from Ann.
	carryAll()
	for _, x := range []*site{b, c} {
		has(t, x.get("/board/"+id), "ann@cedar<", "Cedar Hollow Library")
		hasNot(t, x.get("/board/"+id), "ann@cedar-hollow-library")
		has(t, x.get("/outposts"), "name@cedar<")
		has(t, x.get("/api/v1/people"), `"handle":"ann@cedar"`)
	}
	// Both names work in what people write, there and at home.
	_, p = sam.post(map[string]string{"title": "Thanks", "body": "To @ann@cedar and @ann@cedar-hollow-library."})
	away := `<a href="/people/ann@` + a.s.ownCode() + `">`
	has(t, b.get("/board/"+p["id"].(string)), away+"@ann@cedar</a>", away+"@ann@cedar-hollow-library</a>")

	// Two that look the same get part of their code.
	d := start(t).named("Cedar")
	b.trust(d)
	_, p = d.join("Bo").post(map[string]string{"title": "Mill", "body": "Open."})
	if _, msg := b.drop(d.parcel("")); msg != "" {
		t.Fatal(msg)
	}
	has(t, b.get("/board/"+p["id"].(string)), "bo@cedar-"+strings.ToLower(d.s.ownCode()[:5])+"<")
	has(t, b.get("/board/"+id), "ann@cedar-"+strings.ToLower(a.s.ownCode()[:5])+"<")

	// An older parcel does not bring an older name back, and leaving it empty
	// goes back to the whole name.
	b.s.net.change(func() {
		n := b.s.net.find(a.s.net.id.Key, "")
		n.call("older", n.ShortAt-1)
		if n.Short != "cedar" {
			t.Error(n.Short)
		}
		n.ShortAt -= 5 // the next one comes some seconds later
	})
	set("")
	carryAll()
	has(t, b.get("/board/"+id), "ann@cedar-hollow-library<")

	// The first name and short name make the address.
	e := start(t)
	e.login()
	e.form("/operator/branding", "name", "Elm Street Clinic", "short", "elm", "image_limit", "10")
	if want := "elm-" + strings.ToLower(e.s.ownCode()[:4]) + ".local"; e.s.Address() != want {
		t.Error(e.s.Address(), want)
	}
}

func TestPreview(t *testing.T) {
	x := start(t)
	r, b := x.do("POST", "/api/v1/preview", "application/json", `{"body":"# Hi\none\ntwo <script>x</script>"}`)
	var a struct{ HTML string }
	json.Unmarshal([]byte(b), &a)
	if r.StatusCode != 200 || a.HTML != "<h2>Hi</h2>\n<p>one<br/>\ntwo x</p>\n" {
		t.Fatal(r.StatusCode, b)
	}
	if _, b := x.do("GET", "/api/v1/posts", "", ""); strings.Contains(b, "two x") {
		t.Fatal("a preview was kept")
	}
}
