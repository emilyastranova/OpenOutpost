package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/store"
)

func (x *site) report(id, reason, note string) int {
	x.t.Helper()
	st, _ := x.form("/report/"+id, "reason", reason, "note", note)
	return st
}

func TestReports(t *testing.T) {
	x := start(t).named("Cedar")
	bad := x.add(store.Record{Kind: store.Post, Title: "Drink bleach", Body: "It cures everything", Author: "Mallory"})
	ann := x.visitor().join("Ann")
	guest := x.visitor()
	op := x.visitor()
	op.login()

	has(t, guest.get("/board/"+bad.ID), "/report/"+bad.ID)
	hasNot(t, op.get("/board/"+bad.ID), "/report/")
	has(t, guest.get("/report/"+bad.ID), "Drink bleach", "Neither the moderators")
	if a, b := guest.report(bad.ID, "", ""), guest.report(bad.ID, "other", " "); a != 400 || b != 400 {
		t.Error("an empty report:", a, b)
	}
	hasNot(t, op.get("/"), "report to look at")
	guest.report(bad.ID, "danger", "My <b>neighbour</b> tried it")
	guest.report(bad.ID, "danger", "Really, <b>do</b> something") // the same person again
	ann.report(bad.ID, "spam", "")
	page := op.get("/operator")
	has(t, page, "Drink bleach", "Really, &lt;b&gt;do&lt;/b&gt; something", "a guest", "@ann", "Duties (1)")
	hasNot(t, page, "neighbour")
	has(t, op.get("/api/v1/news"), "Reported: Drink bleach")

	// Nobody else hears of it, and the post stays.
	for _, y := range []*site{guest, ann} {
		hasNot(t, y.get("/board/"+bad.ID)+y.get("/api/v1/news")+y.get("/new"), "Reported", "do something", "@ann reported")
	}
	hasNot(t, string(x.parcel("")), "do something", "reason")
	b, _ := os.ReadFile(x.dir + "/reports.json")
	hasNot(t, string(b), "127.0.0.1", "::1")
	for _, y := range []*site{guest, ann} {
		if st, _ := y.form("/operator/reports", "root", bad.ID, "version", bad.ID); st != http.StatusForbidden {
			t.Error("a visitor closed reports:", st)
		}
	}

	// Kept: the same people cannot bring it up again, others can.
	op.form("/operator/reports", "root", bad.ID, "version", bad.ID)
	hasNot(t, op.get("/operator"), "Drink bleach")
	if a, b := guest.report(bad.ID, "spam", ""), ann.report(bad.ID, "spam", ""); a != http.StatusConflict || b != http.StatusConflict {
		t.Error("after it was kept:", a, b)
	}
	hasNot(t, op.get("/operator"), "Drink bleach")
	x.visitor().join("Bo").report(bad.ID, "danger", "")
	has(t, op.get("/operator"), "Drink bleach", "A moderator kept it before", "@bo")

	// Hidden: closed, and no longer there to report.
	op.form("/operator/moderate", "target", bad.ID, "action", store.Hide, "reason", "danger", "back", "/operator#reports")
	if len(x.s.openReports(httptest.NewRequest("GET", "/", nil))) != 0 || len(x.s.reports.Things) != 0 {
		t.Error("still open after hiding it")
	}
	if st := guest.report(bad.ID, "danger", ""); st != 404 {
		t.Error("reported something hidden:", st)
	}
}

func TestReportKinds(t *testing.T) {
	x := start(t)
	post := x.add(store.Record{Kind: store.Post, Title: "Fine", Body: "x", Author: "A"})
	reply := x.add(store.Record{Kind: store.Reply, Parent: post.ID, Body: "A nasty reply", Author: "A"})
	first := x.add(store.Record{Kind: store.Page, Title: "Water", Body: "Boil it", Author: "A"})
	page := x.add(store.Record{Kind: store.Page, Title: "Water", Body: "Do not boil it", Author: "A", Replaces: first.ID})
	place := x.add(store.Record{Kind: store.Place, Title: "Ann's empty house", Geo: &store.Geo{Lat: 1, Lon: 2}, Author: "A"})
	news := x.add(store.Record{Kind: store.Bulletin, Title: "Official", Body: "x"})
	g := x.visitor()
	for path, id := range map[string]string{"/board/" + post.ID: reply.ID, "/community/" + first.ID: page.ID, "/maps/place/" + place.ID: place.ID} {
		has(t, g.get(path), "/report/"+id)
		if st := g.report(id, "private", ""); st != 200 {
			t.Error(path, st)
		}
	}
	if st := g.report(news.ID, "spam", ""); st != 404 {
		t.Error("bulletin:", st)
	}
	g.report(first.ID, "danger", "") // by an old address: the same page
	if n := len(x.s.openReports(httptest.NewRequest("GET", "/", nil))); n != 3 {
		t.Error("open:", n)
	}
	op := x.visitor()
	op.login()
	has(t, op.get("/operator"), "A nasty reply", "Do not boil it", "Ann&#39;s empty house", "Duties (3)")

	// A change after the report shows, and reports survive a restart.
	x.add(store.Record{Kind: store.Page, Title: "Water", Body: "Boil it for a minute", Author: "A", Replaces: first.ID})
	has(t, op.get("/operator"), "Boil it for a minute", "It was changed since")
	again, err := openReports(x.dir)
	if err != nil || len(again.Things) != 3 || again.Secret != x.s.reports.Secret {
		t.Error("after a restart:", err)
	}
	// Removed by its writer.
	if err := x.s.moderateItem(reply.ID, store.Remove); err != nil {
		t.Fatal(err)
	}
	if n := len(x.s.openReports(httptest.NewRequest("GET", "/", nil))); n != 2 {
		t.Error("open after one was removed:", n)
	}
}

func TestReportFlood(t *testing.T) {
	x := start(t)
	post := x.add(store.Record{Kind: store.Post, Title: "Fine", Body: "x", Author: "A"})
	g := x.visitor()
	refused := 0
	for range 9 { // without the pause that form() gives
		if r, _ := g.do("POST", "/report/"+post.ID, "application/x-www-form-urlencoded", "reason=spam"); r.StatusCode == 429 {
			refused++
		}
	}
	if refused < 3 {
		t.Error("refused", refused)
	}
	for i := range 200 {
		if err := x.s.reports.add(post.ID, report{Who: fmt.Sprint(i), Reason: "spam", Version: post.ID, Time: time.Now().Unix()}); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(x.s.reports.Things[post.ID].Reports); n != mostReports {
		t.Error("kept", n)
	}
	if strings.Contains(x.visitor().get("/board/"+post.ID), "hidden-item") || !regexp.MustCompile("Fine").MatchString(x.visitor().get("/board")) {
		t.Error("many reports hid it")
	}
}
