package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/store"
)

// with makes an account that has some roles, and is on duty.
func (x *site) with(name string, roles ...string) *site {
	x.t.Helper()
	v := x.join(name)
	for _, r := range roles {
		if err := x.s.acc.SetRole(x.id(name), r, true, 0); err != nil {
			x.t.Fatal(err)
		}
	}
	if st, _ := v.form("/operator/view", "as", "operator"); st != 200 {
		x.t.Fatal(name, "cannot go on duty:", st)
	}
	return v
}

func (x *site) mod(id, action string, more ...string) int {
	x.t.Helper()
	st, _ := x.form("/operator/moderate", append([]string{"target", id, "action", action}, more...)...)
	return st
}

// Every page and form belongs to the roles listed here, and to no other.
func TestEachRole(t *testing.T) {
	x := start(t)
	who := map[string]*site{}
	for _, r := range accounts.RoleIDs {
		who[r] = x.with("P"+r, r)
	}
	who["none"] = x.join("Nobody")
	who["guest"] = x.visitor()
	only := func(what string, may []string, try func(v *site) int) {
		t.Helper()
		for name, v := range who {
			st, yes := try(v), false
			for _, m := range may {
				yes = yes || m == name
			}
			if yes == (st == 403) {
				t.Error(name, what, st)
			}
		}
	}
	for path, may := range map[string]string{
		"/operator/content": "librarian", "/operator/files": "librarian", "/operator/apps": "technician", "/operator/plugins": "technician",
		"/operator/certificate": "technician", "/operator/backup": "technician", "/operator/outposts": "liaison", "/operator/links": "liaison",
		"/operator/accounts": "steward", "/operator/branding": "steward announcer", "/operator/books": "librarian", "/operator/posts": "steward moderator", "/operator/keys": "liaison",
	} {
		only(path, strings.Fields(may), func(v *site) int {
			r, _ := v.do("GET", path, "", "")
			return r.StatusCode
		})
		for name, v := range who { // Duties leads only to what opens
			if name != "none" && name != "guest" && strings.Contains(v.get("/operator"), `href="`+path+`"`) != strings.Contains(may, name) {
				t.Error(name, "has the wrong tab for", path)
			}
		}
	}
	// Bodies that are refused later, so that nothing changes.
	for path, may := range map[string]string{
		"/bulletins": "announcer", "/operator/files/gather": "librarian", "/operator/content": "librarian", "/operator/content/job": "librarian", "/operator/rescan": "librarian",
		"/operator/reports": "moderator", "/operator/looks": "moderator steward", "/operator/agree": "steward", "/operator/accounts": "steward", "/people/pmoderator": "moderator steward",
		"/operator/outposts": "liaison", "/operator/links": "liaison", "/operator/plugin": "technician", "/operator/certificate": "technician", "/operator/apps/remove": "technician", "/operator/backup/do": "technician",
	} {
		only("POST "+path, strings.Fields(may), func(v *site) int {
			// Who gets past the role is told something else than this.
			v.s.limit = limiter{}
			r, page := v.do("POST", path, "application/x-www-form-urlencoded", "x=1")
			if r.StatusCode == 403 && !strings.Contains(page, "need a role") && !strings.Contains(page, "Someone else looks after this") {
				return 400
			}
			return r.StatusCode
		})
	}
	page := x.add(store.Record{Kind: store.Page, Title: "Wells", Body: "x", Author: "A"}).ID
	key := func(kind, action string, may string, more ...string) {
		t.Helper()
		only(kind+" "+action, strings.Fields(may), func(v *site) int {
			id := page
			if kind == "post" {
				id = x.add(store.Record{Kind: store.Post, Title: "T" + randomHex(4), Body: "x", Author: "A"}).ID
			} else if kind == "bulletin" {
				id = x.add(store.Record{Kind: store.Bulletin, Title: "B" + randomHex(4), Body: "x", Author: "A"}).ID
			}
			return v.mod(id, action, more...)
		})
	}
	key("post", "pin", "announcer")
	key("post", "endorse", "moderator")
	key("post", "hide", "moderator", "reason", "spam")
	key("post", "remove", "steward", "sure", "1")
	key("bulletin", "remove", "announcer", "sure", "1")
	key("bulletin", "hide", "announcer", "reason", "spam")
	key("page", "endorse", "librarian")
	key("page", "unendorse", "librarian")

	// What librarians may change, moderators may not, and the other way round.
	may := func(v, thing string) bool { return x.s.rightTo(thing, actor{duty: accounts.Role(v)}) == right }
	post := x.add(store.Record{Kind: store.Post, Title: "P", Body: "x", Author: "A"}).ID
	for _, r := range accounts.RoleIDs {
		if may(r, page) != (r == "librarian") || may(r, post) != (r == "moderator") {
			t.Error(r, "has the wrong rights:", may(r, page), may(r, post))
		}
	}

	// Nobody can take over a post that way, and then edit it.
	who["moderator"].form("/own", "thing", post, "do", "share", "owner", "Pmoderator")
	if o := x.s.acc.Owner(post); o.Account != "" {
		t.Error("a moderator made themselves the owner of a post")
	}

	// An announcer changes the contacts, and nothing else on that page.
	name := x.s.config().Name
	who["announcer"].form("/operator/branding", "name", "Taken over", "contacts", "Clinic | 555", "image_limit", "7", "colour", "#112233", "tagline", "Mine")
	if c := x.s.config(); c.Name != name || c.ImageLimit == 7 || c.Branding.Colour != "" || c.Branding.Tagline != "" || len(c.Branding.Contacts) != 1 {
		t.Errorf("%+v", c)
	}
	who["steward"].form("/operator/branding", "name", "Cedar", "contacts", "", "image_limit", "70", "colour", "#112233", "tagline", "For all")
	if c := x.s.config(); c.Name != "Cedar" || c.ImageLimit != 70 || c.Branding.Tagline != "For all" || len(c.Branding.Contacts) != 1 {
		t.Errorf("%+v", c)
	}
}

// Whoever was an operator before keeps access, with every role.
func TestRolesFromBefore(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "accounts.json"), []byte(`{"accounts":{"a1":{"id":"a1","username":"ann","operator":true,"created":5},"b1":{"id":"b1","username":"bo","created":5}},"sessions":{}}`), 0o600)
	s, err := accounts.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if s.Get("a1").Duty() != accounts.Every || !s.Get("a1").Lasting("steward") || s.Get("b1").Duty() != 0 {
			t.Error(s.Get("a1").Roles, s.Get("b1").Roles)
		}
		s.Pause("b1", 0) // saves
		if s, err = accounts.Open(dir); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "accounts.json")); strings.Contains(string(b), `"operator"`) {
		t.Error("the old mark is still there")
	}
}

func TestStewards(t *testing.T) {
	x := start(t)
	ann := x.with("Ann", "steward")
	bo, cy := x.join("Bo"), x.join("Cy")
	give := func(v *site, name, do, role string, more ...string) (int, string) {
		t.Helper()
		kv := []string{"id", x.id(name), "do", "roles"}
		if do == "take" {
			kv = append(kv, "was", role+"=")
		} else {
			kv = append(kv, "role", role)
		}
		return v.form("/operator/accounts", append(kv, more...)...)
	}
	is := func(name string, d accounts.Duty, why string) {
		t.Helper()
		if got := x.s.acc.ByName(name).Duty(); got != d {
			t.Error(why+":", name, got.IDs())
		}
	}
	// The last one stays.
	for _, do := range [][]string{{"take"}, {"give", "until-steward", "2090-01-01"}} {
		if st, page := give(ann, "Ann", do[0], "steward", do[1:]...); st != 400 || !strings.Contains(page, "without an end date") {
			t.Error(do, st)
		}
	}
	if st, _ := ann.form("/account", "do", "delete", "sure", "1"); st != 400 || x.s.acc.ByName("Ann") == nil {
		t.Error("the last steward deleted their account")
	}
	for _, bad := range []string{"", "king", "operator"} {
		if st, _ := give(ann, "Bo", "give", bad); st != 400 {
			t.Error("gave", bad, st)
		}
	}
	// Alone, a steward names the second.
	give(ann, "Bo", "give", "steward")
	is("Bo", accounts.Steward, "alone")
	bo.form("/operator/view", "as", "operator")

	// From then on it takes both.
	pend := func() string {
		if l := x.s.book.waiting(); len(l) > 0 {
			return l[0].ID
		}
		return ""
	}
	_, page := give(ann, "Cy", "give", "steward")
	has(t, page, "waits until another steward agrees", "before they get this role")
	is("Cy", 0, "before the second agreed")
	if st, _ := give(ann, "Cy", "give", "steward"); st != 400 {
		t.Error("asked twice:", st)
	}
	has(t, ann.get("/operator"), "Take it back")
	hasNot(t, ann.get("/operator"), "Agree and do it")
	has(t, bo.get("/operator"), "Agree and do it", "@cy")
	has(t, bo.get("/"), "a second steward")
	has(t, bo.get("/new"), "A steward needs you to agree")
	if st, _ := ann.form("/operator/agree", "id", pend(), "do", "agree"); st != 403 {
		t.Error("agreed with themselves:", st)
	}
	is("Cy", 0, "after agreeing with themselves")
	bo.form("/operator/agree", "id", pend(), "do", "agree")
	is("Cy", accounts.Steward, "both agreed")
	if len(x.s.book.waiting()) != 0 {
		t.Error("still waiting")
	}
	has(t, x.visitor().get("/who"), "@bo", "made", "@cy", "together with @ann")

	// So does taking it away and removing something, but not stepping down.
	give(ann, "Cy", "take", "steward")
	is("Cy", accounts.Steward, "taken by one")
	bo.form("/operator/agree", "id", pend(), "do", "drop")
	is("Cy", accounts.Steward, "turned down")
	post := x.add(store.Record{Kind: store.Post, Title: "Spam", Body: "x", Author: "A"}).ID
	_, page = ann.form("/operator/moderate", "target", post, "action", "remove")
	has(t, page, "This takes two stewards", "Ask another steward")
	ann.mod(post, "remove", "sure", "1")
	if _, ok := x.s.db.Get(post); !ok {
		t.Error("one steward removed it")
	}
	has(t, bo.get("/operator"), "Spam")
	bo.form("/operator/agree", "id", pend(), "do", "agree")
	if _, ok := x.s.db.Get(post); ok {
		t.Error("still there after both agreed")
	}
	cy.form("/operator/view", "as", "operator")
	give(cy, "Cy", "take", "steward")
	is("Cy", 0, "stepped down")
	if st, _ := cy.form("/operator/accounts", "do", "settings"); st != 403 {
		t.Error("still on duty after stepping down:", st)
	}

	// Someone who asked and is no longer a steward does not count.
	give(ann, "Cy", "give", "steward")
	x.s.acc.SetRole(x.id("Ann"), "steward", false, 0)
	x.s.acc.SetRole(x.id("Cy"), "steward", true, 0)
	cy.form("/operator/view", "as", "operator")
	x.s.acc.SetRole(x.id("Cy"), "steward", false, 0)
	if st, _ := bo.form("/operator/agree", "id", pend(), "do", "agree"); st != 400 {
		t.Error("counted a former steward:", st)
	}
	is("Cy", 0, "asked for by a former steward")

	// Nobody gets into the account of a steward this way.
	x.s.acc.SetRole(x.id("Ann"), "steward", true, 0)
	ann.form("/operator/view", "as", "operator")
	for _, do := range []string{"recovery", "suspend", "delete"} {
		if st, _ := ann.form("/operator/accounts", "id", x.id("Bo"), "do", do, "sure", "1"); st != 400 {
			t.Error(do, "for another steward:", st)
		}
	}
	if st, page := ann.form("/operator/accounts", "id", x.id("Cy"), "do", "recovery"); st != 200 || !strings.Contains(page, "recovery code for") {
		t.Error("no recovery code for someone else:", st)
	}

	// The password acts alone, and that is on record.
	boss := x.visitor()
	boss.login()
	give(boss, "Cy", "give", "steward")
	is("Cy", accounts.Steward, "with the password")
	has(t, x.visitor().get("/who"), "signed in with the operator password", ", with the operator password")
}

func TestRoleEnds(t *testing.T) {
	x := start(t)
	ann, bo := x.with("Ann", "steward"), x.join("Bo")
	day := time.Now().AddDate(0, 0, 3).Format(time.DateOnly)
	for _, bad := range []string{"tomorrow", "2020-01-01"} {
		if st, _ := ann.form("/operator/accounts", "id", x.id("Bo"), "do", "roles", "role", "moderator", "until-moderator", bad); st != 400 {
			t.Error(bad, st)
		}
	}
	ann.form("/operator/accounts", "id", x.id("Bo"), "do", "roles", "role", "moderator", "until-moderator", day)
	until := x.s.acc.ByName("Bo").Roles["moderator"]
	if got := time.Unix(until, 0).Format(time.DateOnly); got != day {
		t.Error("ends", got)
	}
	bo.form("/operator/view", "as", "operator")
	has(t, bo.get("/operator"), "Moderator")
	has(t, bo.get("/new"), "You have a new role")
	x.s.acc.SetRole(x.id("Bo"), "moderator", true, time.Now().Unix()-1)
	if st, _ := bo.form("/operator/reports", "root", "x"); st != 403 {
		t.Error("the role did not end:", st)
	}
	hasNot(t, x.visitor().get("/people/bo"), "Moderator")
	hasNot(t, bo.get("/"), "On duty")
}

func TestSecondLook(t *testing.T) {
	x := start(t)
	mia, ned := x.with("Mia", "moderator"), x.with("Ned", "moderator")
	ann := x.join("Ann")
	_, p := ann.post(map[string]string{"title": "Lost dog", "body": "Brown, very fast."})
	id := p["id"].(string)

	_, page := mia.form("/operator/moderate", "target", id, "action", "hide")
	has(t, page, "Hide this?", "Why?")
	if it, _ := x.s.db.Get(id); it.Hidden {
		t.Fatal("hidden without a reason")
	}
	for _, bad := range [][]string{{"reason", "x"}, {"reason", "other"}, {"reason", ""}} {
		if st := mia.mod(id, "hide", bad...); st != 400 {
			t.Error(bad, st)
		}
	}
	mia.mod(id, "hide", "reason", "person", "note", "Calls <b>Bo</b> names")

	// Others learn that it was hidden, by whom and why, but not what it was.
	guest := x.visitor()
	r, page := guest.do("GET", "/board/"+id, "", "")
	if r.StatusCode != 404 {
		t.Error(r.StatusCode)
	}
	has(t, page, "@mia", "Moderator", "threatens or insults", "Calls &lt;b&gt;Bo&lt;/b&gt; names")
	hasNot(t, page, "Lost dog", "Brown", "Ann", "@ann", "Why should it be shown")
	log := guest.get("/who")
	has(t, log, "@mia", "a post", "threatens or insults")
	hasNot(t, log, "Lost dog", "Brown", "@ann", "names", id)
	if st, _ := guest.form("/decision/"+id, "plea", "Mine!"); st != 403 {
		t.Error("someone else asked:", st)
	}

	// Its writer hears of it and asks.
	has(t, ann.get("/new"), "Something you wrote was hidden", "/decision/"+id)
	hasNot(t, guest.get("/new")+x.join("Zed").get("/new"), "Something you wrote")
	if st, _ := ann.form("/decision/"+id, "plea", " "); st != 400 {
		t.Error("without a word:", st)
	}
	has(t, ann.get("/decision/"+id), "Why should it be shown")
	ann.form("/decision/"+id, "plea", "It is about my <i>dog</i>")
	if st, _ := ann.form("/decision/"+id, "plea", "Again"); st != 409 {
		t.Error("asked twice:", st)
	}
	hasNot(t, guest.get("/decision/"+id)+guest.get("/who"), "my &lt;i&gt;dog", "second look on")

	// Not the one who hid it.
	has(t, mia.get("/operator"), "It is about my &lt;i&gt;dog", "someone else decides")
	if st, _ := mia.form("/operator/looks", "target", id, "do", "keep"); st != 403 {
		t.Error("decided about their own decision:", st)
	}
	has(t, ned.get("/"), "1 second look")
	has(t, ned.get("/new"), "Someone asks for a second look")
	hasNot(t, mia.get("/new"), "Someone asks for a second look")
	ned.form("/operator/looks", "target", id, "do", "show")
	if it, _ := x.s.db.Get(id); it.Hidden {
		t.Error("still hidden")
	}
	has(t, guest.get("/who"), "@ned", "took a second look and showed")
	if st, _ := ned.form("/operator/looks", "target", id, "do", "keep"); st != 409 {
		t.Error("decided again:", st)
	}
	hasNot(t, ann.get("/new"), "Something you wrote was hidden")

	// Kept hidden the next time.
	mia.mod(id, "hide", "reason", "spam")
	ann.form("/decision/"+id, "plea", "Please")
	ned.form("/operator/looks", "target", id, "do", "keep")
	has(t, ann.get("/decision/"+id), "@ned", "kept it hidden")
	has(t, ann.get("/new"), "took a second look and kept it hidden")

	// A guest asks with their code, and with nobody else around, the one who hid
	// it may decide after all.
	x.s.acc.SetRole(x.id("Ned"), "moderator", false, 0)
	g := x.visitor()
	_, p = g.post(map[string]string{"title": "Guest", "body": "Hello."})
	gid, code := p["id"].(string), p["code"].(string)
	mia.mod(gid, "hide", "reason", "spam")
	_, page = g.do("GET", "/board/"+gid, "", "")
	hasNot(t, page, "Why should it be shown")
	g.form("/code", "code", code, "back", "/decision/"+gid)
	g.form("/decision/"+gid, "plea", "I am real")
	mia.form("/operator/looks", "target", gid, "do", "show")
	if it, _ := x.s.db.Get(gid); it.Hidden {
		t.Error("nobody could decide")
	}

	// It is all still there after a restart, and nothing else is kept.
	book, err := openDutyBook(x.dir)
	if err != nil || len(book.Log) != len(x.s.book.Log) || len(book.Hidden) != 1 {
		t.Error(err, len(book.Log), len(book.Hidden))
	}
	b, _ := json.Marshal(book.Log)
	hasNot(t, string(b), "ann", id, gid)
}

func TestOwnCase(t *testing.T) {
	x := start(t)
	mia, guest := x.with("Mia", "moderator"), x.visitor()
	_, p := mia.post(map[string]string{"title": "Bo is a liar", "body": "x"})
	id := p["id"].(string)
	guest.report(id, "person", "")
	has(t, mia.get("/operator"), "Bo is a liar") // there is nobody else
	ned := x.with("Ned", "moderator")
	hasNot(t, mia.get("/operator")+mia.get("/new"), "threatens or insults")
	hasNot(t, mia.get("/"), "to look at")
	has(t, ned.get("/operator"), "Bo is a liar")
	has(t, ned.get("/"), "1 report")
	if st, _ := mia.form("/operator/reports", "root", id, "version", id); st != 403 {
		t.Error("kept their own post:", st)
	}
	if st := mia.mod(id, "endorse"); st != 400 {
		t.Error("endorsed their own post:", st)
	}
	ned.mod(id, "hide", "reason", "person")
	if st := mia.mod(id, "unhide"); st != 400 {
		t.Error("showed their own post again:", st)
	}
	// With the password it is on record who has it.
	if it, _ := x.s.db.Get(id); !it.Hidden {
		t.Error("not hidden")
	}
}

func TestPause(t *testing.T) {
	x := start(t)
	mia, sue := x.with("Mia", "moderator"), x.with("Sue", "steward")
	ann, lib := x.join("Ann"), x.with("Lib", "librarian")
	for _, bad := range [][]string{{"days", "8", "reason", "spam"}, {"days", "0", "reason", "spam"}, {"days", "1"}} {
		if st, _ := mia.form("/people/ann", append([]string{"do", "pause"}, bad...)...); st != 403 {
			t.Error(bad, st)
		}
	}
	mia.form("/people/ann", "do", "pause", "days", "3", "reason", "spam")
	if a := x.s.acc.ByName("Ann"); !a.IsPaused() || a.Paused > time.Now().AddDate(0, 0, 3).Unix()+5 {
		t.Fatal(a.Paused)
	}
	if st, p := ann.post(map[string]string{"title": "Buy", "body": "x"}); st < 400 || !strings.Contains(p["error"].(string), "paused") {
		t.Error("posted:", st, p)
	}
	post := x.add(store.Record{Kind: store.Post, Title: "P", Body: "x", Author: "A"}).ID
	if st, page := ann.form("/react", "target", post, "kind", "like"); st != http.StatusForbidden || !strings.Contains(page, "paused") {
		t.Error("reacted:", st)
	}
	has(t, ann.get("/people/ann"), "Posting is paused")
	hasNot(t, x.visitor().get("/people/ann"), "Posting is paused")
	hasNot(t, x.visitor().get("/who"), "@ann")
	has(t, x.visitor().get("/who"), "paused someone")
	mia.form("/people/ann", "do", "unpause")
	if st, _ := ann.post(map[string]string{"title": "Back", "body": "x"}); st >= 400 {
		t.Error("still paused:", st)
	}
	// Someone with a role is for stewards.
	if st, _ := mia.form("/people/lib", "do", "pause", "days", "1", "reason", "spam"); st != 403 || x.s.acc.ByName("Lib").IsPaused() {
		t.Error("a moderator paused a librarian:", st)
	}
	if st, _ := sue.form("/people/lib", "do", "pause", "days", "1", "reason", "spam"); st != 200 || !x.s.acc.ByName("Lib").IsPaused() {
		t.Error("a steward could not:", st)
	}
	_ = lib
	// It ends by itself.
	x.s.acc.Pause(x.id("Lib"), time.Now().Unix()-1)
	if x.s.acc.ByName("Lib").IsPaused() {
		t.Error("did not end")
	}
}

func TestDutyBookLimits(t *testing.T) {
	b, err := openDutyBook(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.Pending = []pending{{ID: "old", Time: 5}, {ID: "new", Time: time.Now().Unix()}}
	for i := range mostLogged + 5 {
		b.Log = append(b.Log, entry{What: "keep", Reason: strconv.Itoa(i)})
	}
	if err := b.change(func() {}); err != nil || len(b.Log) != mostLogged || b.Log[0].Reason != "5" || len(b.Pending) != 1 {
		t.Error(err, len(b.Log), b.Pending)
	}
	os.WriteFile(b.file, []byte("{"), 0o600)
	if _, err := openDutyBook(filepath.Dir(b.file)); err == nil {
		t.Error("opened a damaged file")
	}
}

// Several roles go together, and only what someone changed is changed.
func TestSeveralRoles(t *testing.T) {
	x := start(t)
	ann, bo := x.with("Ann", "steward"), x.join("Bo")
	set := func(v *site, name string, kv ...string) (int, string) {
		t.Helper()
		return v.form("/operator/accounts", append([]string{"id", x.id(name), "do", "roles"}, kv...)...)
	}
	is := func(name, want, why string) {
		t.Helper()
		if got := strings.Join(x.s.acc.ByName(name).Duty().IDs(), " "); got != want {
			t.Errorf("%s: %s is %q, not %q", why, name, got, want)
		}
	}
	page := ann.get("/operator/accounts/bo")
	for _, y := range Roles {
		has(t, page, y.Name, `name="role" value="`+y.ID+`"`)
	}
	has(t, page, "Make Bo an operator")
	has(t, ann.get("/people/bo"), "/operator/accounts/bo")
	hasNot(t, bo.get("/people/bo"), "/operator/accounts/bo")
	if r, _ := bo.do("GET", "/operator/accounts/bo", "", ""); r.StatusCode != 403 {
		t.Error(r.StatusCode)
	}
	if r, _ := ann.do("GET", "/operator/accounts/nobody", "", ""); r.StatusCode != 404 {
		t.Error(r.StatusCode)
	}

	day := time.Now().AddDate(0, 0, 3).Format(time.DateOnly)
	set(ann, "Bo", "role", "moderator", "role", "librarian", "role", "announcer", "until-announcer", day)
	is("Bo", "moderator librarian announcer", "three at once")
	if a := x.s.acc.ByName("Bo"); a.Roles["announcer"] == 0 || a.Roles["moderator"] != 0 {
		t.Error(a.Roles)
	}
	has(t, x.visitor().get("/who"), "Moderator, Librarian")
	has(t, ann.get("/operator/accounts/bo"), `value="announcer=`+day+`"`)

	// A mistake changes nothing and keeps what was ticked.
	st, page := set(ann, "Bo", "was", "moderator=", "role", "liaison", "until-liaison", "2020-01-01")
	if st != 400 || !strings.Contains(page, `value="liaison" checked`) || strings.Contains(page, `value="moderator" checked`) {
		t.Error("after a mistake:", st)
	}
	is("Bo", "moderator librarian announcer", "after a mistake")

	// From a page that was opened before someone else gave the librarian role.
	set(ann, "Bo", "was", "moderator=", "was", "announcer="+day, "role", "announcer", "until-announcer", day, "role", "liaison")
	is("Bo", "librarian announcer liaison", "one swapped")

	// Alone, one steward makes an operator, which also ends the last days.
	ann.form("/operator/accounts", "id", x.id("Bo"), "do", "operator")
	if a := x.s.acc.ByName("Bo"); !a.Duty().All() || a.Roles["announcer"] != 0 {
		t.Error("no operator:", a.Roles)
	}
	page = x.visitor().get("/people/bo")
	has(t, page, ">Operator<")
	hasNot(t, page, "Librarian")
	hasNot(t, ann.get("/operator/accounts/bo"), "Make Bo an operator")
	has(t, bo.get("/new"), "You have a new role")

	// With two stewards, only that role waits.
	cy := x.join("Cy")
	_, page = ann.form("/operator/accounts", "id", x.id("Cy"), "do", "operator")
	has(t, page, "waits until another steward agrees")
	hasNot(t, page, "Make Cy an operator")
	is("Cy", "moderator librarian announcer liaison technician", "before the second agreed")
	if st, _ := ann.form("/operator/accounts", "id", x.id("Cy"), "do", "operator"); st != 200 || len(x.s.book.waiting()) != 1 {
		t.Error("asked again:", st, len(x.s.book.waiting()))
	}
	set(ann, "Cy", "was", "librarian=", "was", "moderator=", "role", "moderator")
	is("Cy", "moderator announcer liaison technician", "others can change meanwhile")
	bo.form("/operator/view", "as", "operator")
	bo.form("/operator/agree", "id", x.s.book.waiting()[0].ID, "do", "agree")
	is("Cy", "steward moderator announcer liaison technician", "both agreed")

	// Everything goes, except that a steward cannot do that to another alone.
	ann.form("/operator/accounts", "id", x.id("Cy"), "do", "none")
	is("Cy", "steward", "one steward took everything")
	cy.form("/operator/view", "as", "operator")
	cy.form("/operator/accounts", "id", x.id("Cy"), "do", "none")
	is("Cy", "", "stepped down")

	// The last steward cannot leave, and then nothing else changes either.
	bo.form("/operator/accounts", "id", x.id("Bo"), "do", "none")
	set(ann, "Ann", "role", "moderator")
	if st, _ := ann.form("/operator/accounts", "id", x.id("Ann"), "do", "none"); st != 400 {
		t.Error("the last steward left:", st)
	}
	is("Ann", "steward moderator", "the last steward")
	bo.form("/account", "do", "roles", "id", x.id("Bo"), "role", "steward")
	bo.form("/operator/accounts", "id", x.id("Bo"), "do", "operator")
	is("Bo", "", "helped themselves")
}
