package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/clean"
	"openoutpost/internal/store"
)

// Visitors can point out something to the moderators. A report changes nothing
// by itself, or a few people together could silence anyone. Reports stay at
// this outpost.

// Reasons to report something, in display order.
var Reasons = []struct{ ID, Name string }{
	{"danger", "It could get someone hurt, such as wrong advice about water or medicine"},
	{"person", "It threatens or insults someone"},
	{"private", "It gives away something private"},
	{"spam", "It is a scam or advertising"},
	{"other", "Something else"},
}

const (
	mostReported = 1000 // things at a time
	mostReports  = 50   // about one thing
)

func reasonName(id string) string {
	for _, x := range Reasons {
		if x.ID == id {
			return x.Name
		}
	}
	return ""
}

type report struct {
	Who     string `json:"who"`               // an account, or a hash for a guest
	Account bool   `json:"account,omitempty"` // Who is an account
	Reason  string `json:"reason"`
	Note    string `json:"note,omitempty"`
	Version string `json:"version"` // what they saw
	Time    int64  `json:"time"`
}

// reported is one thing, and what people said about it.
type reported struct {
	Reports []report `json:"reports,omitempty"`
	// Kept is the version a moderator looked at and left as it was, and Heard
	// is who had reported it. They cannot bring it up again.
	Kept  string   `json:"kept,omitempty"`
	When  int64    `json:"when,omitempty"`
	Heard []string `json:"heard,omitempty"`
}

type reports struct {
	mu     sync.Mutex
	file   string
	Secret string               `json:"secret"` // so that the hashes say nothing about anyone's address
	Things map[string]*reported `json:"things"`
}

func openReports(dir string) (*reports, error) {
	x := &reports{file: filepath.Join(dir, "reports.json")}
	b, err := os.ReadFile(x.file)
	if err == nil {
		err = json.Unmarshal(b, x)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", x.file, err)
	}
	if x.Secret == "" {
		x.Secret = randomHex(16)
	}
	if x.Things == nil {
		x.Things = map[string]*reported{}
	}
	return x, nil
}

// save must be called with the lock held.
func (x *reports) save() error {
	b, err := json.Marshal(x)
	if err != nil {
		return err
	}
	return store.WriteFile(x.file, append(b, '\n'), 0o600)
}

var errHeard = errors.New("a moderator has looked at this already and kept it")

var errFullReports = errors.New("there are too many reports already. Tell a moderator in person")

// add notes a report. Whoever reports the same thing again changes what they
// said before.
func (x *reports) add(id string, r report) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	t := x.Things[id]
	if t == nil {
		if len(x.Things) >= mostReported {
			return errFullReports
		}
		t = &reported{}
	}
	if t.Kept == r.Version && slices.Contains(t.Heard, r.Who) {
		return errHeard
	}
	if i := slices.IndexFunc(t.Reports, func(o report) bool { return o.Who == r.Who }); i >= 0 {
		t.Reports[i] = r
	} else if len(t.Reports) < mostReports {
		t.Reports = append(t.Reports, r)
	} else {
		return nil // they have heard enough to look at it
	}
	x.Things[id] = t
	return x.save()
}

// keep closes the reports about something that stays as it is.
func (x *reports) keep(id, version string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	t := x.Things[id]
	if t == nil || len(t.Reports) == 0 {
		return nil
	}
	if t.Kept != version {
		t.Heard = nil
	}
	for _, r := range t.Reports {
		if !slices.Contains(t.Heard, r.Who) {
			t.Heard = append(t.Heard, r.Who)
		}
	}
	t.Reports, t.Kept, t.When = nil, version, time.Now().Unix()
	return x.save()
}

// forget drops everything about something that was hidden or removed.
func (x *reports) forget(ids ...string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	had := len(x.Things)
	for _, id := range ids {
		delete(x.Things, id)
	}
	if len(x.Things) == had {
		return nil
	}
	return x.save()
}

// reportable finds the version of something that people see now.
func (s *Server) reportable(id string) (it store.Item, ok bool) {
	it, ok = s.db.Get(id)
	if !ok || !slices.Contains([]string{store.Post, store.Reply, store.Page, store.Place}, it.Kind) {
		return it, false
	}
	root := rootOf(it.Record)
	if it.Kind == store.Page || it.Kind == store.Place {
		for _, x := range s.latest(it.Kind) {
			if rootOf(x.Record) == root {
				return x, true
			}
		}
		return it, false
	}
	it, ok = s.db.Get(root)
	return it, ok && !it.Hidden
}

func versionOf(it store.Item) string {
	if it.Edit != "" {
		return it.Edit
	}
	return it.ID
}

// informant names who reports something, the same each time.
func (s *Server) informant(r *http.Request) (who string, account bool) {
	if u := s.user(r); u != nil {
		return u.ID, true
	}
	h := hmac.New(sha256.New, []byte(s.reports.Secret))
	h.Write([]byte(visitor(clientIP(r))))
	return hex.EncodeToString(h.Sum(nil)[:10]), false
}

func (s *Server) reportPage(w http.ResponseWriter, r *http.Request) {
	it, ok := s.reportable(r.PathValue("id"))
	if !ok || s.opt.Demo != 0 {
		s.notFound(w, r)
		return
	}
	p := s.present(it)
	d := map[string]any{"Item": p, "Text": shorten(p.Text(), 200), "Reasons": Reasons, "Reason": r.FormValue("reason"), "Note": clip(r.FormValue("note"), 500), "Version": versionOf(it)}
	show := func(status int, problem string) {
		d["Error"] = problem
		s.render(w, r, status, "report", "Report to the moderators", "", d)
	}
	if r.Method != http.MethodPost {
		show(200, "")
		return
	}
	if !s.limit.allow("report "+visitor(clientIP(r)), 5, 1) {
		show(http.StatusTooManyRequests, "You have sent several reports in a short time. Wait a few minutes")
		return
	}
	reason, note := r.FormValue("reason"), strings.TrimSpace(clip(strings.ToValidUTF8(r.FormValue("note"), ""), 500))
	switch {
	case reasonName(reason) == "":
		show(400, "Choose what is wrong with it")
		return
	case reason == "other" && note == "":
		show(400, "Say what is wrong with it")
		return
	}
	// It may have been changed while they were writing. Moderators are told.
	version := r.FormValue("version")
	if x, ok := s.db.Raw(version); !ok || rootOf(x.Record) != rootOf(it.Record) {
		version = versionOf(it)
	}
	who, account := s.informant(r)
	if err := s.reports.add(rootOf(it.Record), report{who, account, reason, note, version, time.Now().Unix()}); errors.Is(err, errHeard) {
		show(http.StatusConflict, "A moderator has looked at your report already, and decided to keep this. If you see it differently, talk to them")
		return
	} else if err != nil {
		show(http.StatusInsufficientStorage, sentence(err))
		return
	}
	d["Done"] = true
	show(200, "")
}

type reportView struct {
	Reason, Note, By string
	Time             int64
	Older            bool // about an earlier version
}

type reportedView struct {
	Root, Version string
	Item          post
	Text          string
	Earlier       bool  // hiding it brings back the version before
	Kept          int64 // when a moderator left it as it was before
	Reports       []reportView
	Last          int64
}

// openReports lists what a moderator should look at, newest first. What people
// say about something of their own goes to the others.
func (s *Server) openReports(r *http.Request) []reportedView {
	s.reports.mu.Lock()
	things := map[string]reported{}
	for id, t := range s.reports.Things {
		c := *t
		c.Reports = slices.Clone(t.Reports)
		things[id] = c
	}
	s.reports.mu.Unlock()
	var out []reportedView
	for id, t := range things {
		it, ok := s.reportable(id)
		if !ok || len(t.Reports) == 0 { // its writer may have deleted it
			continue
		}
		if !s.fair(r, accounts.Moderator, s.writers(it)...) {
			continue
		}
		v := reportedView{Root: id, Version: versionOf(it), Item: s.present(it), Kept: t.When}
		v.Earlier = (it.Kind == store.Page || it.Kind == store.Place) && it.ID != id
		v.Text = shorten(v.Item.Text(), 300)
		for _, r := range t.Reports {
			x := reportView{Reason: reasonName(r.Reason), Note: r.Note, Time: r.Time, Older: r.Version != v.Version, By: "a guest"}
			if r.Account {
				if x.By = s.acc.Usernames([]string{r.Who}); x.By == "" {
					x.By = "someone who has left"
				} else {
					x.By = "@" + x.By
				}
			}
			v.Reports, v.Last = append(v.Reports, x), max(v.Last, r.Time)
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b reportedView) int {
		if a.Last != b.Last {
			return int(b.Last - a.Last)
		}
		return strings.Compare(a.Root, b.Root)
	})
	return out
}

func (s *Server) reportsKeep(w http.ResponseWriter, r *http.Request) {
	it, ok := s.reportable(r.FormValue("root"))
	if ok && !s.fair(r, accounts.Moderator, s.writers(it)...) {
		s.message(w, r, http.StatusForbidden, "Nothing was changed", full(errOwnCase))
		return
	}
	if err := s.reports.keep(r.FormValue("root"), r.FormValue("version")); err != nil {
		s.message(w, r, 500, "That did not work", full(err))
		return
	}
	if ok {
		e := s.signed(r, accounts.Moderator, "keep")
		e.Kind = it.Kind
		s.note(e)
	}
	http.Redirect(w, r, "/operator#reports", http.StatusSeeOther)
}

// tidyReports drops reports about what is gone.
func (s *Server) tidyReports() {
	s.reports.mu.Lock()
	var ids []string
	for id := range s.reports.Things {
		ids = append(ids, id)
	}
	s.reports.mu.Unlock()
	warn("reports", s.reports.forget(slices.DeleteFunc(ids, func(id string) bool { _, ok := s.db.Get(id); return ok })...))
	warn("log of duties", s.book.change(func() {
		for id := range s.book.Hidden {
			if _, ok := s.db.Raw(id); !ok {
				delete(s.book.Hidden, id)
			}
		}
	}))
}

func (s *Server) reportNews(r *http.Request) (out []newsItem) {
	for _, v := range s.openReports(r) {
		title := v.Item.Title
		if title == "" {
			title = "a reply by " + v.Item.Author
		}
		text := v.Reports[len(v.Reports)-1].Reason
		out = append(out, newsItem{Key: "r:" + v.Root, Version: fmt.Sprintf("%x-%d", v.Last, len(v.Reports)), Kind: "Your duties", Title: "Reported: " + title, URL: "/operator#reports", Changed: v.Last, Written: v.Last, Text: text, HTML: template.HTML("<p>" + clean.Escape(text) + "</p>")})
	}
	return
}
