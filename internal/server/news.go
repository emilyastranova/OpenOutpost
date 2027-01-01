package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/plugins"
	"openoutpost/internal/store"
)

// newsItem is one thing on the What's new page. Which of them someone has read
// is known only to their own device.
type newsItem struct {
	Key     string        `json:"key"`
	Version string        `json:"version"` // changes with what it says
	Kind    string        `json:"kind"`
	Title   string        `json:"title"`
	URL     string        `json:"url"`
	Changed int64         `json:"changed"` // when it was added here, or arrived
	From    string        `json:"from,omitempty"`
	Code    string        `json:"code,omitempty"`
	Mine    bool          `json:"mine,omitempty"` // whoever asks wrote it
	You     bool          `json:"you,omitempty"`  // it mentions whoever asks
	by      string        // the account that wrote this version
	to      []string      // usernames of those it mentions
	Trusted bool          `json:"-"`
	Text    string        `json:"-"`
	Who     string        `json:"-"`
	Written int64         `json:"-"`
	HTML    template.HTML `json:"-"`
}

const (
	newsDays = 90
	newsMost = 400
	newsBody = 6000 // longer texts are cut short, and the rest is on their own page
)

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = strings.TrimSpace(string(r[:n]))
		if i := strings.LastIndex(s, " "); i > len(s)/2 {
			s = s[:i]
		}
		return s + "…"
	}
	return s
}

// news lists what was added, changed or brought here, newest first.
func (s *Server) news(h hiding, l *tongue) []newsItem {
	var out []newsItem
	since := time.Now().AddDate(0, 0, -newsDays).Unix()
	kinds := map[string]string{store.Post: "Board", store.Reply: "Reply", store.Bulletin: "Bulletin", store.Page: "Page", store.Place: "Place"}
	var list []store.Item
	for _, k := range []string{store.Post, store.Reply, store.Bulletin, store.Page, store.Place} {
		list = append(list, s.latest(k)...)
	}
	for _, it := range list {
		n := newsItem{Key: rootOf(it.Record), Version: it.ID[:min(8, len(it.ID))], Kind: kinds[it.Kind], Title: it.Title, Changed: it.Time, Written: it.Time}
		if isCollection(it.Record) {
			n.Kind = "Collection"
		}
		if it.Edited > 0 {
			n.Changed, n.Version = it.Edited, it.Edit[:min(8, len(it.Edit))]
		}
		if it.From != nil {
			n.Changed, n.Version = it.From.Received, n.Version+fmt.Sprintf("-%x", it.From.Stamp)
		}
		if it.Expired() || n.Changed < since {
			continue
		}
		if it.Kind == store.Reply {
			on, ok := s.db.Get(it.Parent)
			if !ok || on.Hidden {
				continue
			}
			n.Title = "Reply to " + on.Title
		}
		p := s.present(it)
		if h.from(p.Prov) {
			continue
		}
		n.URL, n.Who = p.URL, p.Author
		if it.Kind == store.Bulletin {
			n.Who = "Official"
		} else if p.Prov.Guest {
			n.Who = strings.TrimSpace(n.Who + " (guest)")
		}
		if it.From == nil {
			if a := s.acc.Author(it.User, it.Time); a != nil {
				n.by = a.ID
			}
		} else {
			n.From, n.Code, n.Trusted = p.Prov.From.Outpost, p.Prov.From.Code, p.Prov.From.Trusted
		}
		c := clean.HTML(library.PostedBy(it.Body, p.find), nil)
		n.to = mentionedIn(c.HTML)
		n.Text = shorten(c.Text, 140)
		if len(it.Body) <= newsBody {
			n.HTML = template.HTML(c.HTML)
		} else {
			n.HTML = template.HTML("<p>" + clean.Escape(shorten(c.Text, 1200)) + "</p>")
		}
		if k := len(it.Images); k == 1 {
			n.HTML += "<p>With a picture.</p>"
		} else if k > 1 {
			n.HTML += template.HTML(fmt.Sprintf("<p>With %d pictures.</p>", k))
		}
		out = append(out, n)
	}
	out = append(out, s.libraryNews(since, h)...)
	for _, x := range s.plug.News(h, l.language()) {
		if x.Changed < since {
			continue
		}
		sum := sha256.Sum256([]byte(x.Title + "\x00" + x.Text + "\x00" + x.HTML))
		out = append(out, newsItem{Key: x.Key, Version: hex.EncodeToString(sum[:4]), Kind: x.Kind, Title: x.Title, URL: x.URL, Changed: x.Changed, Written: x.Changed,
			From: x.From, Trusted: x.Trusted, by: x.By, to: mentionedIn(x.HTML), Text: shorten(x.Text, 140), HTML: template.HTML(x.HTML)})
	}
	slices.SortStableFunc(out, func(a, b newsItem) int { return int(b.Changed - a.Changed) })
	return out[:min(len(out), newsMost)]
}

// libraryNews names single files, but sums up a whole shelf or collection that
// was filled in one go.
func (s *Server) libraryNews(since int64, h hiding) (out []newsItem) {
	type batch struct{ shelf, url, key, day string }
	groups := map[batch][]library.Doc{}
	add := func(name, url, key string, docs []library.Doc) {
		for _, d := range docs {
			if t := d.Modified(); t.Unix() >= since {
				k := batch{name, url, key, t.Format("2006-01-02")}
				groups[k] = append(groups[k], d)
			}
		}
	}
	shelves, _, cols := s.arranged(h)
	for _, x := range shelves {
		add(x.Name, "/shelf/all?folder="+url.QueryEscape(x.Name), x.Name, x.Docs)
	}
	for _, c := range cols {
		add(c.Title, c.URL, c.Root(), c.Files)
	}
	for k, docs := range groups {
		if len(docs) > 4 {
			n := newsItem{Key: "l:" + k.key + ":" + k.day, Version: fmt.Sprint(len(docs)), Kind: "Library", Title: k.shelf, Text: fmt.Sprintf("%d new or changed files", len(docs)), URL: k.url}
			body := "<ul>"
			for i, d := range docs {
				n.Changed = max(n.Changed, d.Modified().Unix())
				if i < 30 {
					body += `<li><a href="/library/` + clean.Escape(escapePath(d.Path)) + `">` + clean.Escape(d.Title) + "</a></li>"
				}
			}
			body += "</ul>"
			if len(docs) > 30 {
				body += fmt.Sprintf("<p>And %d more.</p>", len(docs)-30)
			}
			n.HTML, n.Written = template.HTML(body), n.Changed
			out = append(out, n)
			continue
		}
		for _, d := range docs {
			t := d.Modified().Unix()
			out = append(out, newsItem{Key: "l:" + d.Path, Version: fmt.Sprintf("%x", t), Kind: "Library", Title: d.Title, Text: k.shelf, URL: "/library/" + escapePath(d.Path), Changed: t, Written: t})
		}
	}
	return
}

func (s *Server) apiNews(w http.ResponseWriter, r *http.Request) {
	l := s.newsFor(r)
	if l == nil {
		l = []newsItem{}
	}
	// Devices ask often, and mostly nothing has changed.
	h := sha256.New()
	fmt.Fprintln(h, tongueOf(r).code())
	for _, n := range l {
		fmt.Fprintln(h, n.Key, n.Version, n.Title, n.Changed, n.Mine, n.You)
	}
	tag := `W/"` + hex.EncodeToString(h.Sum(nil)[:8]) + `"`
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	reply(w, r, 200, map[string]any{"items": l})
}

type newsGroup struct {
	Day, From string
	Trusted   bool
	Items     []newsItem
}

func (s *Server) newsPage(w http.ResponseWriter, r *http.Request) {
	var groups []*newsGroup
	at := map[string]*newsGroup{}
	for _, n := range s.newsFor(r) {
		day := time.Unix(n.Changed, 0).Format("Monday 2 January")
		k := day + "\x00" + n.From + fmt.Sprint(n.Trusted)
		if at[k] == nil {
			at[k] = &newsGroup{Day: inWords(tongueOf(r).language(), day), From: n.From, Trusted: n.Trusted}
			groups = append(groups, at[k])
		}
		at[k].Items = append(at[k].Items, n)
	}
	s.render(w, r, 200, "new", "What's new", "new", map[string]any{"Groups": groups, "Soon": s.soon(12, s.hides(r), tongueOf(r))})
}

type soonItem struct {
	plugins.Soon
	Long string // the day in words
}

// soon lists what is about to happen, by day.
func (s *Server) soon(most int, h hiding, l *tongue) []soonItem {
	var out []soonItem
	for _, x := range s.plug.Upcoming(h, l.language()) {
		if t, err := time.Parse("2006-01-02", x.Day); err == nil {
			out = append(out, soonItem{x, inWords(l.language(), t.Format("Monday 2 January"))})
		}
	}
	slices.SortStableFunc(out, func(a, b soonItem) int { return strings.Compare(a.Day+a.Text, b.Day+b.Text) })
	return out[:min(len(out), most)]
}

func (s *Server) PluginPlaces() []map[string]any {
	out := []map[string]any{}
	for _, p := range s.places() {
		out = append(out, map[string]any{"name": p.Title, "url": p.URL})
	}
	return out
}
