package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"openoutpost/internal/accounts"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/store"
)

// visitor is another person, with their own cookies.
func (x *site) visitor() *site {
	jar, _ := cookiejar.New(nil)
	v := *x
	c := *x.c
	c.Jar = jar
	v.c = &c
	return &v
}

func (x *site) join(name string) *site {
	x.t.Helper()
	v := x.visitor()
	// Each device may only make a few accounts, and here everyone shares one.
	x.s.limit = limiter{}
	st, page := v.form("/account/new", "username", accounts.Suggest(name), "password", "a good password", "long", "1")
	if st != 200 {
		x.t.Fatal(st, page)
	}
	secret(x.t, page)
	if st, page = v.form("/account", "do", "profile", "display", name); st != 200 {
		x.t.Fatal(st, page)
	}
	return v
}

func (x *site) enable(id string) {
	x.login()
	x.form("/operator/plugin", "id", id, "enable", "1")
}

func TestOwnPages(t *testing.T) {
	x := start(t)
	ann, bo, guest := x.join("Ann"), x.join("Bo"), x.visitor()
	_, p := ann.post(map[string]string{"kind": "page", "title": "Rope", "body": "v1", "author": "Somebody else"})
	id := p["id"].(string)
	if p["author"] != "Ann" || p["member"] != true || p["code"] != nil {
		t.Error(p)
	}
	edit := map[string]string{"kind": "page", "title": "Rope", "body": "tampered", "replaces": id}
	for _, v := range []*site{bo, guest} {
		if st, _ := v.post(edit); st != 400 && st != 403 {
			t.Error("someone else changed a page:", st)
		}
		if st, _ := v.form("/community", "title", "Rope", "body", "tampered", "replaces", id); st != 400 {
			t.Error("someone else changed a page with the form:", st)
		}
		for _, do := range []string{"remove", "share", "adopt"} {
			if st, _ := v.form("/own", "thing", id, "do", do, "sure", "1", "open", "1", "code", "guess"); st != 403 {
				t.Error(do, "by someone else:", st)
			}
		}
	}
	hasNot(t, guest.get("/community/"+id), "tampered", "/edit\"")
	has(t, guest.get("/community/"+id+"/edit"), "Only the person who added this, their helpers")

	_, page := ann.form("/own", "thing", id, "do", "share", "helpers", "Nobody")
	has(t, page, "Nobody here has an account")
	ann.form("/own", "thing", id, "do", "share", "helpers", "bo")
	if st, _ := bo.post(edit); st != 201 {
		t.Error("a helper could not help:", st)
	}
	if st, _ := bo.form("/own", "thing", id, "do", "remove", "sure", "1"); st != 403 {
		t.Error("a helper took the page down:", st)
	}
	ann.form("/own", "thing", id, "do", "share", "open", "1")
	if st, _ := guest.post(edit); st != 201 {
		t.Error("an open page was not open:", st)
	}
	ann.form("/own", "thing", id, "do", "remove", "sure", "1")
	if r, _ := guest.do("GET", "/community/"+id, "", ""); r.StatusCode != 404 {
		t.Error("the page is still up:", r.StatusCode)
	}
}

func TestGuests(t *testing.T) {
	x := start(t)
	ann, guest := x.join("Ann Lee"), x.visitor()
	for _, name := range []string{"ann lee", "Ann-Lee", "Operator", "Market (plugin)"} {
		if st, _ := guest.post(map[string]string{"title": "x", "body": "x", "author": name}); st != 400 {
			t.Error("a guest posted as", name, st)
		}
	}
	_, p := guest.post(map[string]string{"title": "Lost dog", "body": "Brown", "author": "Cy"})
	id, code := p["id"].(string), p["code"].(string)
	// Nobody is offered to take down what a guest wrote, except that guest.
	has(t, guest.get("/board/"+id), "Cy, a guest")
	for _, v := range []*site{ann, guest} {
		v.form("/code", "code", "guess-wrong")
		hasNot(t, v.get("/board/"+id), "/delete/", "/own", "Move it to my account")
	}
	if _, page := guest.form("/code", "code", code); !strings.Contains(page, "Lost dog") || !strings.Contains(page, "/delete/") {
		t.Error("the code did not lead to what it is for")
	}
	hasNot(t, guest.get("/board/"+id), code)
	hasNot(t, ann.get("/board/"+id), "/delete/")
	guest.form("/code", "do", "forget")
	hasNot(t, guest.get("/board/"+id), "/delete/")
	if strings.Contains(guest.get("/api/v1/posts"), code) {
		t.Error("the code is public")
	}
	if st, _ := ann.form("/own", "thing", id, "do", "remove", "sure", "1"); st != 403 {
		t.Error("a post was removed without its code:", st)
	}
	ann.form("/own", "thing", id, "do", "adopt", "code", code)
	has(t, ann.get("/account"), "Lost dog")
	if st, _ := guest.form("/own", "thing", id, "do", "remove", "sure", "1", "code", code); st != 403 {
		t.Error("the old code still works:", st)
	}
	// The form shows the code once.
	_, page := guest.form("/board", "title", "Found dog", "body", "Brown")
	code = secret(t, page)
	if strings.Contains(guest.get("/board"), code) {
		t.Error("the code is shown again")
	}

	x.login()
	x.form("/operator/accounts", "do", "settings", "posting", "accounts", "signup", "closed")
	if st, _ := guest.post(map[string]string{"title": "x", "body": "x"}); st != 400 && st != 403 {
		t.Error("a guest posted:", st)
	}
	if st, _ := guest.form("/account/new", "username", "Dee", "password", "a good password"); st != 400 {
		t.Error("someone signed up:", st)
	}
	if st, _ := ann.post(map[string]string{"title": "x", "body": "x"}); st != 201 {
		t.Error("an account could not post:", st)
	}
}

func TestListingsHaveOwners(t *testing.T) {
	x := start(t)
	ann, bo, guest := x.join("Ann"), x.join("Bo"), x.visitor()
	for _, c := range []struct {
		plugin, list, edit string
		add, change        []string
	}{
		{"market", "listings", "/listing?id=", []string{"kind", "sell", "title", "Original", "contact", "1"}, []string{"kind", "sell", "title", "Tampered", "contact", "2", "days", "keep"}},
		{"jobs", "jobs", "/edit?id=", []string{"kind", "help", "title", "Original", "contact", "1"}, []string{"kind", "help", "title", "Tampered", "contact", "2", "days", "keep"}},
		{"directory", "entries", "/edit?id=", []string{"name", "Original", "phone", "1", "agree", "1"}, []string{"name", "Tampered", "phone", "2"}},
	} {
		x.enable(c.plugin)
		at := "/x/" + c.plugin
		read := func() []map[string]any {
			b := guest.get(at + "/list")
			hasNot(t, b, `"owner"`, `"helpers"`, `"code"`)
			var d map[string][]map[string]any
			json.Unmarshal([]byte(b), &d)
			return d[c.list]
		}
		ann.form(at+"/add", c.add...)
		id := read()[0]["id"].(string)
		for _, v := range []*site{bo, guest} {
			for _, more := range [][]string{nil, {"action", "remove"}, {"action", "owner", "helpers", "Bo"}, {"code", "guess"}} {
				v.form(at+c.edit+id, append(more, c.change...)...)
			}
		}
		if l := read(); len(l) != 1 || strings.Contains(guest.get(at+"/list"), "Tampered") {
			t.Fatalf("%s: someone else changed it: %v", c.plugin, l)
		}
		has(t, ann.get("/account"), "Original")
		ann.form(at+c.edit+id, "action", "owner", "helpers", "Bo")
		bo.form(at+c.edit+id, "action", "remove")
		bo.form(at+c.edit+id, c.change...)
		has(t, guest.get(at+"/list"), "Tampered")

		// A guest's listing moves to an account with its code.
		_, page := guest.form(at+"/add", c.add...)
		code := secret(t, page)
		var other string
		for _, e := range read() {
			if e["id"] != id {
				other = e["id"].(string)
			}
		}
		third := x.visitor()
		hasNot(t, third.get(at+c.edit+other), "<textarea", "Remove ")
		third.form("/code", "code", code)
		has(t, third.get(at+c.edit+other), "Remove ")
		hasNot(t, third.get(at+c.edit+id), "Remove ")
		bo.form(at+c.edit+other, "action", "owner", "adopt", "1", "code", code)
		guest.form(at+c.edit+other, append([]string{"action", "remove", "code", code}, c.change...)...)
		if len(read()) != 2 {
			t.Error(c.plugin, "the old code still works")
		}
		bo.form(at+c.edit+other, append([]string{"action", "remove"}, c.change...)...)
		if len(read()) != 1 {
			t.Error(c.plugin, "the new owner cannot remove it")
		}
	}
	_, page := guest.form("/x/market/add", "kind", "sell", "title", "Fake", "contact", "1", "name", "Ann")
	has(t, page, "belongs to someone with an account")
}

func TestAccountPages(t *testing.T) {
	x := start(t)
	v := x.visitor()
	for _, name := range []string{"Operator", "Test <script>", "x"} {
		if st, _ := v.form("/account/new", "username", name, "password", "a good password"); st != 400 {
			t.Error("made an account named", name)
		}
	}
	_, page := v.form("/account/new", "username", "Ann", "password", "a good password")
	code := secret(t, page)
	has(t, v.get("/account"), "<h1>ann</h1>", "signed in on 1 device")
	r, _ := v.do("GET", "/account", "", "")
	if r.Header.Get("Cache-Control") != "no-store" {
		t.Error("account pages could be cached")
	}
	v.do("POST", "/account/sign-out", "", "")
	hasNot(t, v.get("/account"), "Sign out")
	if st, _ := v.form("/account/sign-in", "username", "Ann", "password", "wrong"); st != 403 {
		t.Error(st)
	}
	v.form("/account/recover", "username", "Ann", "recovery", code, "password", "another password")
	has(t, v.get("/account"), "Sign out")
	other := x.visitor()
	r, _ = other.do("POST", "/account/sign-in", "application/x-www-form-urlencoded", "username=ann&password=another+password&back=//evil.example/")
	if r.Request.URL.Host != strings.TrimPrefix(x.url, "http://") || r.Request.URL.Path != "/account" {
		t.Error("sent to", r.Request.URL)
	}
	x.login()
	x.s.limit = limiter{}
	id := x.s.acc.ByName("Ann").ID
	x.form("/operator/accounts", "do", "suspend", "id", id)
	hasNot(t, v.get("/account"), "Sign out")
	if st, _ := v.form("/operator/accounts", "do", "delete", "id", id, "sure", "1"); st != 403 && st != 401 {
		t.Error("a visitor reached the operator's accounts page:", st)
	}
	limited := false
	for range 12 {
		if r, _ := v.do("POST", "/account/sign-in", "application/x-www-form-urlencoded", "username=ann&password=guess"); r.StatusCode == http.StatusTooManyRequests {
			limited = true
		}
	}
	if !limited {
		t.Error("passwords can be guessed without limit")
	}
}

// Another outpost can suggest a change to a page from here, but not make it.
func TestForeignRevisions(t *testing.T) {
	x := start(t)
	ann := x.join("Ann")
	_, p := ann.post(map[string]string{"kind": "page", "title": "Rope", "body": "ours"})
	id := p["id"].(string)
	root, _ := x.s.db.Get(id)
	r := store.Record{ID: strings.Repeat("a", 20), Kind: store.Page, Title: "Rope", Body: "theirs", Author: "X", Time: root.Time + 10, Replaces: id}
	if _, err := x.s.db.Import([]store.Arrival{{Record: &r, From: store.From{Key: "k", Outpost: "Elsewhere", Stamp: 1}}}); err != nil {
		t.Fatal(err)
	}
	hasNot(t, x.get("/community/"+id), "theirs")
	has(t, x.get("/community/"+id+"?rev="+r.ID), "theirs", "suggested at another outpost")
	x.login()
	x.form("/operator/moderate", "target", r.ID, "action", "endorse")
	has(t, x.get("/community/"+id), "theirs")
}

func TestAccountsStayHere(t *testing.T) {
	x := start(t)
	ann := x.join("Ann Unmistakable")
	ann.post(map[string]string{"title": "Hello", "body": "x"})
	id := x.s.acc.ByName("Ann Unmistakable").ID
	for _, p := range []string{"/api/v1/changes?since=0", "/api/v1/posts", "/api/v1/status", "/export?what=board&format=html"} {
		hasNot(t, x.get(p), id, "pbkdf2")
	}
	filepath.WalkDir(x.dir, func(p string, d os.DirEntry, err error) error {
		if n := filepath.Base(p); err == nil && !d.IsDir() && n != "accounts.json" && n != "owners.json" {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), id) {
				t.Error("an account ID is in", p)
			}
		}
		return nil
	})
	if st, _ := os.Stat(filepath.Join(x.dir, "accounts.json")); st == nil || st.Mode().Perm() != 0o600 {
		t.Error("others on this computer can read the accounts")
	}
}

// Forged forms, because hiding a button protects nothing.
func TestSuppliesTampering(t *testing.T) {
	x := start(t)
	ann, bo, guest := x.join("Ann"), x.join("Bo"), x.visitor()
	x.enable("supplies")
	at := "/x/supplies"
	ann.form(at+"/holders", "name", "Clinic", "kind", "Clinic")
	list := func() string { return x.get(at + "/list") }
	var d map[string][]map[string]any
	json.Unmarshal([]byte(list()), &d)
	holder := d["holders"][0]["id"].(string)
	ann.form(at+"/", "name", "Bandages", "count", "9", "holder", holder)
	ann.form(at+"/", "name", "Water", "count", "9")
	ann.form(at+"/kits", "name", "Kit", "contents", "1 water", "ready", "3")
	ann.form(at+"/requests", "item", "Insulin", "count", "4", "who", "Ann", "contact", "1")
	d = nil
	json.Unmarshal([]byte(list()), &d)
	before := list()
	pages := []string{"/", "/holder?id=" + holder}
	for kind, page := range map[string]string{"items": "/item?id=", "kits": "/kit?id=", "requests": "/request?id="} {
		if len(d[kind]) == 0 {
			t.Fatal("nothing in", kind)
		}
		for _, e := range d[kind] {
			pages = append(pages, page+e["id"].(string))
		}
	}
	for _, v := range []*site{bo, guest} {
		for _, p := range pages {
			for _, a := range []string{"", "remove", "move", "count", "owner", "pack", "give", "ask", "close", "drop"} {
				x.s.limit = limiter{}
				v.form(at+p, "action", a, "name", "Bandages", "count", "1", "n", "1", "to", "", "helpers", "Bo", "adopt", "1", "code", "guess", "holder", holder, "contents", "x", "open", "1", "id", d["items"][0]["id"].(string), "change", "1")
				if now := list(); now != before {
					t.Fatalf("%s with %q went through:\n%s\n%s", p, a, before, now)
				}
			}
		}
	}
	// The owner and a helper can.
	ann.form(at+"/holder?id="+holder, "action", "owner", "helpers", "Bo")
	bo.form(at+"/", "name", "Bandages", "count", "2", "holder", holder)
	has(t, list(), `"count":2`)
	has(t, ann.get("/account"), "Clinic", "Water", "Kit", "Insulin")
	has(t, x.get(at+"/log"), "by Bo")
}

func TestCertificatePage(t *testing.T) {
	x := start(t)
	if _, err := x.s.Authority(); err != nil {
		t.Fatal(err)
	}
	var told []string
	x.s.opt.Named = func(n []string) { told = n }
	if st, _ := x.form("/operator/certificate", "do", "names", "names", "evil.lan"); st != 403 && st != 401 {
		t.Error("a visitor changed the certificate:", st)
	}
	x.login()
	_, page := x.form("/operator/certificate", "do", "names", "names", "library.lan, <b>.lan")
	has(t, page, "not a name that can be used", "library.lan")
	_, page = x.form("/operator/certificate", "do", "names", "names", "library.lan\r\nhall.local")
	has(t, page, "Saved.", "https://library.lan:8443", "https://hall.local:8443")
	if len(told) != 3 || told[0] != x.s.Address() || len(x.s.addedNames()) != 2 {
		t.Error(told)
	}
	has(t, x.get("/setup"), "library.lan")
	old := x.s.auth.Fingerprint()
	x.form("/operator/certificate", "do", "renew")
	if x.s.auth.Fingerprint() != old {
		t.Error("renewed without confirming")
	}
	_, page = x.form("/operator/certificate", "do", "renew", "sure", "1")
	has(t, page, "new certificate", x.s.auth.Fingerprint())
	if x.s.auth.Fingerprint() == old {
		t.Error("not renewed")
	}
}

func TestProfiles(t *testing.T) {
	x := start(t)
	ann, guest := x.visitor(), x.visitor()
	st, page := ann.form("/account/new", "username", "Ann Lee", "password", "a good password")
	if st != 400 {
		t.Error("a username with a space was taken as it is:", st)
	}
	has(t, page, "How about “ann-lee”?", `value="ann-lee"`)
	ann.form("/account/new", "username", "Ann-Lee", "password", "a good password")
	_, p := ann.post(map[string]string{"title": "Hello", "body": "x"})
	id := p["id"].(string)
	if p["author"] != "ann-lee" {
		t.Error(p["author"])
	}
	form := func(more ...string) (int, string) {
		return ann.form("/account", append([]string{"do", "profile", "display", "Ann <Lee"}, more...)...)
	}
	if st, _ := form(); st != 400 {
		t.Error("brackets in a display name:", st)
	}
	// Forms repeat fields, one pair for each way.
	body := "do=profile&display=Ann+Lee+%F0%9F%8C%B2&pronouns=she%2Fthey&seen=everyone" +
		"&how=Meshtastic&detail=Node+%21a1b2c3d4+%3Cb%3E&how=Letter&detail=4+Mill+Lane%0D%0ACedar+Hollow&how=Radio&detail=144.390&how=Phone&detail=555+0100&how=&detail="
	r, page := ann.do("POST", "/account", "application/x-www-form-urlencoded", body)
	if r.StatusCode != 200 {
		t.Fatal(r.StatusCode, page)
	}
	page = guest.get("/people/ann-lee")
	has(t, page, "Ann Lee 🌲", "@ann-lee, she/they", "Node !a1b2c3d4 &lt;b&gt;", "4 Mill Lane\nCedar Hollow", "Hello", `href="tel:5550100"`)
	hasNot(t, page, "tel:144")
	// The new name shows on what was written before, with a link.
	has(t, guest.get("/board/"+id), `<a href="/people/ann-lee">Ann Lee 🌲</a></strong> (she/they)`, "(@ann-lee)")
	has(t, guest.get("/api/v1/posts"), `"user":"ann-lee"`)

	ann.do("POST", "/account", "application/x-www-form-urlencoded", strings.Replace(body, "everyone", "members", 1))
	page = guest.get("/people/ann-lee")
	hasNot(t, page, "Mill Lane", "a1b2c3d4")
	has(t, page, "to see how to reach")
	bo := x.join("Bo")
	has(t, bo.get("/people/ann-lee"), "Mill Lane")

	// Nobody can pass for someone else.
	for _, name := range []string{"ann lee", "ANN-LEE", "Operator", "Ann\u202eLee", "🌲"} {
		if st, _ := bo.form("/account", "do", "profile", "display", name); st != 400 {
			t.Errorf("took the display name %q", name)
		}
	}
	bo.form("/account", "do", "profile", "display", "Captain Bo")
	if st, _ := guest.form("/account/new", "username", "captain-bo", "password", "a good password"); st != 400 {
		t.Error("a username copied someone's display name")
	}
	if st, _ := guest.post(map[string]string{"title": "x", "body": "x", "author": "captain bo"}); st != 400 {
		t.Error("a guest used a display name")
	}
	if st, _ := guest.form("/account/sign-in", "username", "captain bo", "password", "a good password"); st != 403 {
		t.Error("signed in with a display name:", st)
	}

	// Listings show the name, and forms start with the first contact.
	x.enable("market")
	has(t, ann.get("/x/market/add?kind=sell"), "Meshtastic: Node !a1b2c3d4")
	ann.form("/x/market/add", "kind", "sell", "title", "Honey", "contact", "x")
	has(t, guest.get("/x/market/"), `<a href="/people/ann-lee">Ann Lee 🌲</a> (she/they)`)

	x.s.limit = limiter{}
	x.form("/operator/accounts", "do", "clear", "id", x.s.acc.ByName("ann-lee").ID)
	hasNot(t, bo.get("/people/ann-lee"), "Mill Lane", "she/they")
	// A later account with the same username did not write the old posts.
	x.s.acc.Delete(x.s.acc.ByName("ann-lee").ID)
	hasNot(t, guest.get("/board/"+id), "/people/")
}

func TestProfilePictures(t *testing.T) {
	x := start(t)
	ann, guest := x.join("Ann"), x.visitor()
	send := func(v *site, file []byte) (int, string) {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		f, _ := w.CreateFormFile("picture", "me.png")
		f.Write(file)
		w.Close()
		r, page := v.do("POST", "/account/picture", w.FormDataContentType(), b.String())
		return r.StatusCode, page
	}
	var p bytes.Buffer
	png.Encode(&p, image.NewRGBA(image.Rect(0, 0, 900, 700)))
	if st, _ := send(guest, p.Bytes()); st != 403 {
		t.Error("a guest sent a picture:", st)
	}
	if st, _ := send(ann, []byte("not a picture")); st != 400 {
		t.Error(st)
	}
	if st, page := send(ann, p.Bytes()); st != 200 {
		t.Fatal(st, page)
	}
	a := x.s.acc.ByName("ann")
	at := faceURL(a)
	has(t, guest.get("/people/ann"), at)
	r, b := guest.do("GET", at, "", "")
	m, err := jpeg.Decode(strings.NewReader(b))
	if err != nil || r.Header.Get("Content-Type") != "image/jpeg" || m.Bounds().Dx() != 512 || m.Bounds().Dy() != 512 {
		t.Error(r.Header, err)
	}
	_, post := ann.post(map[string]string{"title": "Hello", "body": "x"})
	has(t, guest.get("/board/"+post["id"].(string)), at)

	x.login()
	x.form("/operator/accounts", "do", "suspend", "id", a.ID)
	if r, _ := guest.do("GET", at, "", ""); r.StatusCode != 404 {
		t.Error("a suspended account still shows its picture:", r.StatusCode)
	}
	x.form("/operator/accounts", "do", "allow", "id", a.ID)
	x.form("/operator/accounts", "do", "clear", "id", a.ID)
	if _, err := os.Stat(x.s.faceFile(a.ID)); !os.IsNotExist(err) {
		t.Error("the file is still there", err)
	}
}

func TestConfirming(t *testing.T) {
	x := start(t)
	ann := x.join("Ann")
	id := x.s.acc.ByName("ann").ID
	defer func(d time.Duration) { accounts.ProofLasts = d }(accounts.ProofLasts)
	accounts.ProofLasts = 0
	x.s.limit = limiter{}
	has(t, ann.get("/account"), "Confirm it is you")
	hasNot(t, ann.get("/account"), "Delete my account", "Add a passkey</button>")
	for _, do := range [][]string{{"password", "next", "taken over now"}, {"recovery"}, {"delete", "sure", "1"}, {"nopassword"}, {"passkey", "key", "x"}, {"confirm"}, {"confirm", "password", "wrong"}} {
		if st, _ := ann.form("/account", append([]string{"do"}, do...)...); st != 400 {
			t.Error(do, "went through without confirming:", st)
		}
		x.s.limit = limiter{}
	}
	r, _ := ann.do("POST", "/account/passkey/new", "application/json", "{}")
	if r.StatusCode == 200 {
		t.Error("a passkey could be added without confirming")
	}
	if x.s.acc.Get(id) == nil || !x.s.acc.Matches(id, "a good password") {
		t.Fatal("the account changed")
	}
	accounts.ProofLasts = time.Minute
	if st, _ := ann.form("/account", "do", "confirm", "password", "a good password"); st != 200 {
		t.Error(st)
	}
	has(t, ann.get("/account"), "Delete my account")
	if st, page := ann.form("/account", "do", "nopassword"); st != 400 {
		t.Error("the only way in was removed", page)
	}

	// The operator makes an account, and its owner sets it up.
	x.login()
	x.s.limit = limiter{}
	_, page := x.form("/account/new", "username", "cy", "for", "1")
	code, cy := secret(t, page), x.visitor()
	if st, _ := cy.form("/account/new", "username", "dee", "for", "1"); st != 400 {
		t.Error("a visitor made an account without a password")
	}
	if st, _ := cy.form("/account/sign-in", "username", "cy", "password", ""); st != 403 {
		t.Error("signed in without a password:", st)
	}
	if st, _ := cy.form("/account/recover", "username", "cy", "recovery", code); st != 403 {
		t.Error("an address without passkeys needs a password")
	}
	cy.form("/account/recover", "username", "cy", "recovery", code, "password", "a good password")
	has(t, cy.get("/account"), "Sign out")
}

func TestSlowForms(t *testing.T) {
	x := start(t)
	p := x.get("/account")
	for _, a := range []string{"/account/sign-in", "/account/new"} {
		has(t, p, `action="`+a+`" class="form" data-slow`)
	}
	has(t, x.get("/account?recover=1"), `action="/account/recover" class="form" data-slow`)
	has(t, x.get("/operator"), `action="/operator/login" class="form" data-slow`)
}
