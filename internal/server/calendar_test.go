package server

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/store"
)

func inDays(n int) string { return time.Now().AddDate(0, 0, n).Format("2006-01-02") }

func dayOf(year int, month time.Month, day int) string {
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}

var eventLink = regexp.MustCompile(`/x/calendar/event\?id=([a-zA-Z0-9~%-]+)`)

// event adds one and returns its id.
func (x *site) event(kv ...string) string {
	x.t.Helper()
	x.s.limit = limiter{}
	st, page := x.form("/x/calendar/add", kv...)
	m := eventLink.FindStringSubmatch(page)
	if st != 200 || m == nil {
		x.t.Fatal(st, page)
	}
	return m[1]
}

func TestCalendarRepeats(t *testing.T) {
	x := start(t)
	x.enable("calendar")
	y := time.Now().Year() + 1
	month := func(id, m string) string {
		page := x.get("/x/calendar/?month=" + m)
		var got []string
		for _, d := range regexp.MustCompile(`id="d-(\d{4}-\d\d-\d\d)"`).FindAllStringSubmatch(page, -1) {
			got = append(got, d[1][8:])
		}
		return strings.Join(got, " ")
	}
	want := func(name string, date time.Time, repeat string, extra []string, ask time.Time) {
		t.Helper()
		id := x.event(append([]string{"title", name, "date", date.Format("2006-01-02"), "start", "10:00", "repeat", repeat}, extra...)...)
		// What the calendar shows against the plainest way of counting.
		var exp []string
		on := map[time.Weekday]bool{}
		for i := range 7 {
			for j := 0; j < len(extra); j += 2 {
				if extra[j] == fmt.Sprintf("wd%d", i) {
					on[time.Weekday(i)] = true
				}
			}
		}
		for d := ask; d.Month() == ask.Month(); d = d.AddDate(0, 0, 1) {
			n := int(d.Sub(date).Hours() / 24)
			last := d.AddDate(0, 0, 7).Month() != d.Month()
			hit := n >= 0 && map[string]bool{
				"": n == 0, "day": true, "week": len(on) == 0 && n%7 == 0 || on[d.Weekday()],
				"2week": n%14 == 0, "month": d.Day() == date.Day(), "nth": d.Weekday() == date.Weekday() && (d.Day()-1)/7 == (date.Day()-1)/7,
				"last": d.Weekday() == date.Weekday() && last, "year": d.Day() == date.Day() && d.Month() == date.Month(),
			}[repeat]
			for j := 0; j < len(extra); j += 2 {
				if extra[j] == "last" && d.Format("2006-01-02") > extra[j+1] {
					hit = false
				}
			}
			if hit {
				exp = append(exp, d.Format("02"))
			}
		}
		if got := month(id, ask.Format("2006-01")); got != strings.Join(exp, " ") {
			t.Errorf("%s in %s: got %s, want %s", name, ask.Format("2006-01"), got, exp)
		}
		x.s.limit = limiter{}
		if st, page := x.form("/x/calendar/edit?id="+id, "action", "remove"); st != 200 && st != 303 {
			t.Fatal(st, page)
		}
	}
	at := func(m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	ann := x.join("Ann")
	x = ann
	want("once", at(3, 9), "", nil, at(3, 1))
	want("daily", at(3, 9), "day", []string{"last", at(3, 20).Format("2006-01-02")}, at(3, 1))
	want("weekly", at(1, 6), "week", nil, at(6, 1))
	want("two weekdays", at(1, 6), "week", []string{"wd2", "1", "wd5", "1"}, at(6, 1))
	want("fortnight", at(1, 6), "2week", nil, at(5, 1))
	want("fortnight later", at(1, 6), "2week", nil, at(12, 1))
	want("31st in a long month", at(1, 31), "month", nil, at(5, 1))
	want("31st in a short month", at(1, 31), "month", nil, at(6, 1))
	want("second such day", at(2, 10), "nth", nil, at(9, 1))
	want("fifth such day", at(1, 30), "nth", nil, at(2, 1))
	want("last such day", at(1, 30), "last", nil, at(2, 1))
	want("last such day", at(1, 30), "last", nil, at(5, 1))
	want("yearly", at(2, 14), "year", nil, at(2, 1))
}

func TestCalendarAnswers(t *testing.T) {
	x := start(t)
	x.enable("calendar")
	ann, bo, guest := x.join("Ann"), x.join("Bo"), x.visitor()
	id := ann.event("title", "Supper <b>", "date", inDays(3), "start", "18:00", "rsvp", "1", "room", "3", "private", "1", "place", "Hall")
	at := "/x/calendar/event?id=" + id
	say := func(v *site, kv ...string) (int, string) {
		x.s.limit = limiter{}
		return v.form(at, append([]string{"action", "answer"}, kv...)...)
	}
	if st, page := say(bo, "answer", "yes", "count", "2", "note", "No nuts please"); st != 200 || !strings.Contains(page, "See you there") {
		t.Fatal(st, page)
	}
	_, page := say(guest, "answer", "yes", "count", "2", "name", "Zed")
	if !strings.Contains(page, "waiting list") {
		t.Error("someone was let into a full event", page)
	}
	code := secret(t, page)
	has(t, page, "2 going", "2 waiting", "Room for 1 more of 3", "Supper &lt;b&gt;")
	hasNot(t, page, "No nuts", "Bo and 1 more")
	page = ann.get(at)
	has(t, page, "No nuts please", "Zed")
	// Only the code, or the account, changes an answer.
	if _, page = say(x.visitor(), "answer", "no", "name", "Zed", "code", "wrong-code"); !strings.Contains(page, "does not belong") {
		t.Error(page)
	}
	say(guest, "answer", "yes", "count", "1", "code", code)
	page = guest.get(at)
	has(t, page, "3 going")
	hasNot(t, page, "Waiting for a place", "1 waiting")
	say(bo, "answer", "no")
	page = guest.get(at)
	has(t, page, "1 going")
	// Names of accounts are taken, and nonsense is refused.
	if _, page = say(guest, "answer", "yes", "name", "Ann"); strings.Contains(page, "See you there") {
		t.Error("a guest answered as Ann")
	}
	if _, page = say(bo, "answer", "perhaps"); !strings.Contains(page, "Choose an answer") {
		t.Error(page)
	}
	if st, _ := bo.form("/x/calendar/edit?id="+id, "action", "remove"); st != 403 {
		t.Error("removed by somebody else", st)
	}
	bo.form("/x/calendar/edit?id="+id, "action", "cancel")
	if page = bo.get(at); strings.Contains(page, "Cancelled") {
		t.Error("cancelled by somebody else")
	}
	ann.form("/x/calendar/edit?id="+id, "action", "cancel", "why", "Storm")
	page = bo.get(at)
	has(t, page, "Cancelled.", "Storm")
	if _, page = say(bo, "answer", "yes"); !strings.Contains(page, "Cancelled") || strings.Contains(page, "See you there") {
		t.Error("answered a cancelled event")
	}
	list := x.get("/x/calendar/list")
	hasNot(t, list, "owner", "secret", "No nuts", "Zed")

	// One day of a series can be called off without the rest.
	weekly := ann.event("title", "Choir", "date", inDays(1), "start", "19:00", "repeat", "week", "rsvp", "1")
	w := "/x/calendar/event?id=" + weekly + "&on="
	x.s.limit = limiter{}
	ann.form(w+inDays(8), "action", "skip")
	page = bo.get(w + inDays(8))
	has(t, page, "Only this day is cancelled")
	page = bo.get(w + inDays(1))
	hasNot(t, page, "Only this day is cancelled")
	x.s.limit = limiter{}
	bo.form(w+inDays(1), "action", "answer", "answer", "yes")
	page = bo.get(w + inDays(15))
	has(t, page, "0 going")

	// Sent later, as a script does, and twice because the signal dropped.
	send := func() map[string]any {
		x.s.limit = limiter{}
		_, b := bo.form("/x/calendar/add", "title", "Kites", "date", inDays(4), "start", "09:00", "later", "1", "once", "abc123")
		var a map[string]any
		if json.Unmarshal([]byte(b), &a) != nil || a["ok"] != true {
			t.Fatal(b)
		}
		return a
	}
	if a, b := send(), send(); a["url"] != b["url"] {
		t.Error("added twice", a, b)
	}
	if st, b := bo.form("/x/calendar/add", "title", "", "date", inDays(4), "later", "1"); st != 400 || !strings.Contains(b, `"error"`) {
		t.Error(st, b)
	}
	for _, bad := range [][]string{{"date", inDays(-9)}, {"date", "2026-02-31"}, {"date", inDays(2), "start", "25:00"}, {"date", inDays(2), "endDate", inDays(1)}, {"date", inDays(2), "endDate", inDays(12), "repeat", "week"}} {
		x.s.limit = limiter{}
		if _, page := bo.form("/x/calendar/add", append([]string{"title", "Bad"}, bad...)...); !strings.Contains(page, `role="alert"`) {
			t.Error("accepted", bad)
		}
	}
}

func TestCalendarFiles(t *testing.T) {
	x := start(t)
	x.enable("calendar")
	y := time.Now().Year() + 1
	id := x.event("title", "Long; name, with \\ marks "+strings.Repeat("é", 60), "date", dayOf(y, 3, 9), "start", "22:00", "end", "01:00", "repeat", "week", "last", dayOf(y, 5, 1), "details", "One\nTwo\nBEGIN:VEVENT")
	r, b := x.do("GET", "/x/calendar/event.ics?id="+id, "", "")
	if r.Header.Get("Content-Type") != "text/calendar; charset=utf-8" || !strings.Contains(r.Header.Get("Content-Disposition"), ".ics") {
		t.Error(r.Header)
	}
	for _, l := range strings.Split(b, "\r\n") {
		if len(l) > 75 {
			t.Error("line too long", len(l), l)
		}
	}
	flat := strings.ReplaceAll(b, "\r\n ", "")
	has(t, flat, fmt.Sprintf("DTSTART:%d0309T220000\r\n", y), fmt.Sprintf("DTEND:%d0310T010000\r\n", y), fmt.Sprintf("UNTIL=%d0501T235900", y), `Long\; name\, with \\ marks é`, `One\nTwo`)
	if strings.Count(flat, "\r\nBEGIN:VEVENT\r\n") != 1 {
		t.Error("text broke out of its line")
	}
	day := x.event("title", "Fair", "date", dayOf(y, 7, 1), "endDate", dayOf(y, 7, 3))
	b = x.get("/x/calendar/event.ics?id=" + day)
	has(t, b, fmt.Sprintf("DTSTART;VALUE=DATE:%d0701", y), fmt.Sprintf("DTEND;VALUE=DATE:%d0704", y))
	b = x.get("/x/calendar/calendar.ics")
	if strings.Count(b, "\r\nBEGIN:VEVENT\r\n") != 2 {
		t.Error(b)
	}
}

func TestNews(t *testing.T) {
	x := start(t)
	x.enable("calendar")
	x.enable("market")
	x.s.limit = limiter{}
	_, p := x.post(map[string]string{"title": "Bridge is out", "body": "Use the <script>x</script> ford", "author": "Al"})
	x.post(map[string]string{"kind": "reply", "parent": p["id"].(string), "body": "Thanks", "author": "Cy"})
	x.event("title", "Barn dance", "date", inDays(2), "start", "20:00", "place", "Barn")
	news := func() map[string]map[string]any {
		b := x.get("/api/v1/news")
		var a struct{ Items []map[string]any }
		if err := json.Unmarshal([]byte(b), &a); err != nil {
			t.Fatal(err, b)
		}
		m := map[string]map[string]any{}
		for _, i := range a.Items {
			m[i["title"].(string)] = i
		}
		return m
	}
	n := news()
	for _, k := range []string{"Bridge is out", "Reply to Bridge is out", "Barn dance", "Safe water"} {
		if n[k] == nil {
			t.Fatal("missing", k, n)
		}
	}
	page := x.get("/new")
	has(t, page, "Bridge is out", "Barn dance", "Coming up", "Barn")
	hasNot(t, page, "<script>x")
	home := x.get("/")
	has(t, home, "Coming up", "Barn dance")
	r, _ := x.do("GET", "/api/v1/news", "", "")
	if r2, _ := x.do("GET", "/api/v1/news", "", "", "If-None-Match", r.Header.Get("ETag")); r2.StatusCode != 304 {
		t.Error("not cheap to ask again", r2.StatusCode)
	}
	// Changing an event makes it unread again.
	m := eventLink.FindStringSubmatch(page)
	id, _ := url.QueryUnescape(m[1])
	x.s.limit = limiter{}
	x.form("/x/calendar/edit?id="+id, "title", "Barn dance", "date", inDays(2), "start", "21:00", "place", "Barn")
	after := news()["Changed: Barn dance"]
	if after == nil || after["key"] != n["Barn dance"]["key"] || after["version"] == n["Barn dance"]["version"] {
		t.Error(after)
	}
	// Hidden posts, and replies to them, are not news.
	if err := x.s.moderateItem(p["id"].(string), store.Hide); err != nil {
		t.Fatal(err)
	}
	if n = news(); n["Bridge is out"] != nil || n["Reply to Bridge is out"] != nil {
		t.Error("hidden posts are in the news")
	}
}

// An event travels to another outpost, and the answers given there come back.
func TestCalendarCarried(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	a.enable("calendar")
	b.enable("calendar")
	a.trust(b)
	b.trust(a)
	id := a.event("title", "Valley fair", "date", inDays(5), "start", "10:00", "rsvp", "1", "contact", "Channel 7", "why", "x")
	if rc, e := b.drop(a.parcel("")); e != "" || rc.Held {
		t.Fatalf("%+v %s", rc, e)
	}
	page := b.get("/x/calendar/")
	has(t, page, "Valley fair", "From Alder")
	far, _ := url.QueryUnescape(eventLink.FindStringSubmatch(page)[1])
	news := b.get("/new")
	has(t, news, "Valley fair", "brought from Alder")
	b.s.limit = limiter{}
	_, page = b.form("/x/calendar/event?id="+url.QueryEscape(far), "action", "answer", "answer", "yes", "count", "3", "name", "Bea", "note", "Only for here")
	has(t, page, "See you there", "3 going")
	if rc, e := a.drop(b.parcel("")); e != "" || rc.Held {
		t.Fatalf("%+v %s", rc, e)
	}
	page = a.get("/x/calendar/event?id=" + id)
	has(t, page, "3 going", "Bea", "at Birch")
	hasNot(t, page, "Only for here")
	// Nobody there can change it here.
	b.form("/x/calendar/edit?id="+url.QueryEscape(far), "action", "remove")
	b.form("/x/calendar/event?id="+url.QueryEscape(far), "action", "skip")
	if page = b.get("/x/calendar/"); !strings.Contains(page, "Valley fair") {
		t.Error("removed from afar")
	}
	// A cancellation follows with the next parcel.
	a.form("/x/calendar/edit?id="+id, "action", "cancel")
	b.drop(a.parcel(""))
	has(t, b.get("/new"), "Cancelled: Valley fair")
}

// What people wrote themselves is not news to them, on any of their devices.
// Answers to it are, and so is everything for everyone else.
func TestOwnIsNotNews(t *testing.T) {
	x := start(t)
	x.enable("calendar")
	x.enable("market")
	x.s.limit = limiter{}
	ann, bo := x.join("Ann"), x.join("Bo")
	_, p := ann.post(map[string]string{"title": "Bridge is out", "body": "Use the ford"})
	id := p["id"].(string)
	bo.post(map[string]string{"kind": "reply", "parent": id, "body": "Thanks"})
	ann.event("title", "Barn dance", "date", inDays(2), "start", "20:00", "place", "Barn")
	ann.form("/x/market/add", "kind", "sell", "title", "Honey", "price", "3", "contact", "Stall", "days", "30")
	mine := func(v *site) string {
		var a struct {
			Items []struct {
				Title string
				Mine  bool
			}
		}
		if err := json.Unmarshal([]byte(v.get("/api/v1/news")), &a); err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, i := range a.Items {
			if i.Mine {
				out = append(out, i.Title)
			}
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	for v, want := range map[*site]string{ann: "Barn dance, Bridge is out, Honey", bo: "Reply to Bridge is out", x.visitor(): ""} {
		if got := mine(v); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if n := strings.Count(ann.get("/new"), "data-mine"); n != 3 {
		t.Error("marked on the page:", n)
	}
	// A changed post is still their own.
	ann.post(map[string]string{"title": "Bridge is out", "body": "Use the ferry", "replaces": id})
	if got := mine(ann); !strings.Contains(got, "Bridge") {
		t.Error(got)
	}
}
