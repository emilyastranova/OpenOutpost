package server

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"openoutpost/internal/library"
)

// span limits a download to things added between two moments. A zero end is
// open.
type span struct{ From, To time.Time }

func (p span) has(t time.Time) bool {
	return (p.From.IsZero() || !t.Before(p.From)) && (p.To.IsZero() || t.Before(p.To))
}

func (p span) all() bool { return p.From.IsZero() && p.To.IsZero() }

// ms gives the ends to plugins, in the milliseconds JavaScript uses.
func (p span) ms() (from, to int64) {
	if !p.From.IsZero() {
		from = p.From.UnixMilli()
	}
	if !p.To.IsZero() {
		to = p.To.UnixMilli()
	}
	return
}

func (p span) String() string {
	const f = "2 January 2006"
	last := p.To.Add(-time.Second).Format(f) // the end is the start of the next day
	switch {
	case p.all():
		return ""
	case p.To.IsZero():
		return "added since " + p.From.Format(f)
	case p.From.IsZero():
		return "added up to " + last
	}
	return "added from " + p.From.Format(f) + " to " + last
}

// spanFrom reads "from" and "to" dates, or a number of recent "days". Dates
// win when both are given, because picking one takes more effort.
func spanFrom(q url.Values) span {
	var p span
	day := func(k string) time.Time {
		t, _ := time.ParseInLocation("2006-01-02", strings.TrimSpace(q.Get(k)), time.Local)
		return t
	}
	p.From = day("from")
	if t := day("to"); !t.IsZero() {
		p.To = t.AddDate(0, 0, 1)
	}
	if n, err := strconv.Atoi(q.Get("days")); p.all() && err == nil && n > 0 && n < 36500 {
		p.From = time.Now().AddDate(0, 0, -n)
	}
	return p
}

func (p span) doc(d library.Doc) bool { return p.all() || p.has(d.Added()) }
