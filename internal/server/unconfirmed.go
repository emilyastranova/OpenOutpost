package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"openoutpost/internal/carry"
	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/store"
)

// What an unconfirmed outpost sent waits in its parcel until an operator
// decides. People can choose to read it before that. It is only ever shown on
// a page of its own and in their own What's new, and nothing is stored.

// heldLine is an item in a waiting parcel, checked against its signature.
type heldLine struct {
	key  string // who wrote it
	path []store.Hop
	item carry.Item
}

// heldParcel remembers what a file held, so that it is read only once.
type heldParcel struct {
	size, arrived int64
	key           string // who packed it
	runner        bool   // on their own device
	lines         []heldLine
}

// heldItem is one of them as shown.
type heldItem struct {
	ID, Kind, Title, Author string
	Outpost, Code, Via      string
	Written, Arrived        int64
	Stamp                   int64
	Text                    string
	HTML                    template.HTML
	Pictures                int
	Coords                  string
}

// A stranger decides what is in a parcel, so what is kept in memory is bounded.
const (
	heldMost    = 500     // things shown
	heldParcelN = 50      // parcels read
	heldBytes   = 1 << 20 // from each parcel
)

func (s *Server) readHeld(file string) (heldParcel, error) {
	var h heldParcel
	f, err := os.Open(file)
	if err != nil {
		return h, err
	}
	defer f.Close()
	p, err := carry.Open(f)
	if err != nil {
		return h, err
	}
	h.key, h.runner = p.Key, p.ByRunner()
	var keys []string
	for {
		x, r, err := p.Next()
		if err == io.EOF {
			return h, nil
		}
		if err != nil {
			return h, err
		}
		if x.Kind != carry.Items {
			continue // files and pictures wait for the operator
		}
		if x.Size > carry.MaxItems {
			return h, carry.ErrFormat
		}
		size, enough := 0, errors.New("enough")
		err = carry.EachLine(r, func(l carry.Line) error {
			if size += len(l.Data); size > heldBytes {
				return enough
			}
			var i carry.Item
			if err := l.Open("item", &i); err != nil && p.ByRunner() {
				return nil
			} else if err != nil {
				return errors.New("something in this parcel is not genuine")
			}
			if i.Record != nil && s.unfit(*i.Record, &keys) != nil {
				return nil
			}
			if l.Key != p.Key && !p.ByRunner() && len(l.Path) < 20 {
				l.Path = append(l.Path, store.Hop{Key: p.Key, Outpost: clip(p.Outpost, 80), Time: p.Made})
			}
			h.lines = append(h.lines, heldLine{l.Key, l.Path, i})
			return nil
		})
		if err != nil && err != enough {
			return h, err
		}
		return h, nil // the items come first, and are all that is needed
	}
}

// heldParcels reads the parcels that wait because nobody here has confirmed
// the outpost that packed them.
func (s *Server) heldParcels() []heldParcel {
	list, _ := os.ReadDir(s.incomingDir())
	s.held.Lock()
	defer s.held.Unlock()
	next := map[string]heldParcel{}
	var out []heldParcel
	for _, e := range list {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".parcel") || e.Name()[0] == '.' {
			continue
		}
		if len(next) == heldParcelN {
			break
		}
		i, err := e.Info()
		if err != nil {
			continue
		}
		h, ok := s.held.m[e.Name()]
		if !ok || h.size != i.Size() || h.arrived != i.ModTime().Unix() {
			h, err = s.readHeld(filepath.Join(s.incomingDir(), e.Name()))
			if err != nil {
				h = heldParcel{} // the operator is told what is wrong with it
			}
			h.size, h.arrived = i.Size(), i.ModTime().Unix()
		}
		next[e.Name()] = h
		if h.runner || h.key != "" && s.net.get(h.key).Trust == unknown {
			out = append(out, h)
		}
	}
	s.held.m = next
	return out
}

// unconfirmed lists what waiting parcels hold, newest first, without anything
// that is already here, was taken back or comes from a blocked outpost.
func (s *Server) unconfirmed() []heldItem {
	type found struct {
		heldLine
		arrived int64
	}
	newest := map[string]found{}
	for _, h := range s.heldParcels() {
		for _, l := range h.lines {
			if s.net.get(l.key).Trust != unknown || l.key == s.net.id.Key {
				continue
			}
			id := l.item.Plugin + "/" + l.item.Target
			if l.item.Record != nil {
				id = "/" + l.item.Record.ID
			}
			id = l.key + "/" + id
			if old, ok := newest[id]; !ok || l.item.Stamp > old.item.Stamp {
				newest[id] = found{l, h.arrived}
			}
		}
	}
	kinds := map[string]string{store.Post: "Board", store.Reply: "Reply", store.Bulletin: "Bulletin", store.Page: "Page", store.Place: "Place"}
	names := map[string]string{}
	for _, p := range s.plug.List() {
		names[p.ID] = p.Name
	}
	var out []heldItem
	latest := map[string]int{} // pages and places by where their versions began
	for _, l := range newest {
		i := l.item
		h := heldItem{Outpost: clip(i.Outpost, 80), Code: carry.Code(l.key), Via: via(l.path), Arrived: l.arrived, Stamp: i.Stamp, Written: i.Time / 1000}
		switch {
		case i.Type == carry.Withdraw:
			continue
		case i.Record != nil:
			r := *i.Record
			if _, here := s.db.Get(r.ID); here || s.db.Erased(r.ID) || kinds[r.Kind] == "" || r.Expires > 0 && r.Expires < time.Now().Unix() {
				continue
			}
			h.ID, h.Kind, h.Title, h.Author, h.Written, h.Pictures = r.ID, kinds[r.Kind], r.Title, r.Author, r.Time, len(r.Images)
			if isCollection(r) {
				h.Kind = "Collection"
			}
			if r.Kind == store.Reply {
				h.Title = "A reply"
				if on, ok := newest[l.key+"//"+r.Parent]; ok && on.item.Record != nil {
					h.Title = "Reply to " + on.item.Record.Title
				} else if on, ok := s.db.Get(r.Parent); ok && !on.Hidden {
					h.Title = "Reply to " + on.Title
				}
			}
			if r.User != "" {
				from := h.Outpost
				if isShort(i.Short) {
					from = i.Short
				}
				h.Author += " (" + s.handle(r.User, l.key, from) + ")"
			}
			if r.Kind == store.Bulletin {
				h.Author = "" // it is not official here
			}
			if r.Geo != nil {
				h.Coords = fmt.Sprintf("%.5f, %.5f", r.Geo.Lat, r.Geo.Lon)
			}
			c := clean.HTML(library.PostedBy(r.Body, s.mentions(l.key, r.Time)), nil)
			h.Text, h.HTML = shorten(c.Text, 140), template.HTML(c.HTML)
			root := l.key + rootOf(r)
			if at, ok := latest[root]; ok {
				if out[at].Stamp < h.Stamp {
					out[at] = h
				}
				continue
			}
			latest[root] = len(out)
		case i.Plugin != "":
			if s.net.has(l.key, i) || ended(i.Until) || !h.entry(i.Value) {
				continue
			}
			h.ID, h.Kind = i.Plugin+"-"+i.Target, names[i.Plugin]
			if h.Kind == "" {
				h.Kind = "Listing"
			}
		default:
			continue
		}
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b heldItem) int {
		if a.Written != b.Written {
			return int(b.Written - a.Written)
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out[:min(len(out), heldMost)]
}

// unconfirmedFor leaves out the outposts that a visitor hides.
func (s *Server) unconfirmedFor(r *http.Request) []heldItem {
	h := s.hides(r)
	return slices.DeleteFunc(s.unconfirmed(), func(i heldItem) bool { return h[i.Code] })
}

// has reports whether an entry was already taken in.
func (n *network) has(key string, i carry.Item) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	e, ok := n.Entries[key+"/"+i.Plugin+"/"+i.Target]
	return ok && e.Stamp >= i.Stamp
}

// entry puts a plugin's entry into words. The plugin itself never sees it.
func (h *heldItem) entry(value json.RawMessage) bool {
	var v map[string]any
	if json.Unmarshal(value, &v) != nil || v["type"] == "answers" {
		return false
	}
	get := func(k string) string {
		switch x := v[k].(type) {
		case string:
			return clip(x, 2000)
		case float64:
			return strings.TrimSuffix(fmt.Sprintf("%.2f", x), ".00")
		}
		return ""
	}
	if ends, ok := v["ends"].(float64); ok && ends > 0 && ends < float64(time.Now().UnixMilli()) {
		return false
	}
	used := ""
	for _, k := range []string{"title", "item", "name"} {
		if h.Title = clip(get(k), 140); h.Title != "" {
			used = k
			break
		}
	}
	if h.Title == "" {
		return false
	}
	var html, text []string
	for _, f := range [][2]string{{"details", ""}, {"does", ""}, {"count", "Amount"}, {"left", "Amount"}, {"price", "Price"}, {"pay", "Pay"}, {"date", "Date"}, {"start", "From"}, {"end", "Until"},
		{"when", "When"}, {"place", "Place"}, {"hours", "Hours"}, {"host", "Host"}, {"who", "Who"}, {"name", "Name"}, {"contact", "Contact"}, {"phone", "Contact"}, {"terms", "Terms"}} {
		t := get(f[0])
		if t == "" || f[0] == used {
			continue
		}
		if f[0] == "count" || f[0] == "left" {
			t = strings.TrimSpace(t + " " + get("unit"))
		}
		text = append(text, t)
		if f[1] != "" {
			t = f[1] + ": " + t
		}
		html = append(html, clean.Escape(t))
	}
	h.Text = shorten(strings.Join(text, ", "), 140)
	if len(html) > 0 {
		h.HTML = template.HTML("<p>" + strings.Join(html, "<br>") + "</p>")
	}
	return true
}

const unconfirmedCookie = "unconfirmed" // for guests. Others have it with their account

func (s *Server) seesUnconfirmed(r *http.Request) bool {
	if u := s.user(r); u != nil {
		return u.Unconfirmed
	}
	c, err := r.Cookie(s.cookie(unconfirmedCookie))
	return err == nil && c.Value == "1"
}

func (s *Server) unconfirmedPage(w http.ResponseWriter, r *http.Request) {
	d := map[string]any{"Sees": s.seesUnconfirmed(r)}
	if d["Sees"] == true {
		d["Items"] = s.unconfirmedFor(r)
	}
	s.render(w, r, 200, "unconfirmed", "From unconfirmed outposts", "new", d)
}

func (s *Server) unconfirmedSave(w http.ResponseWriter, r *http.Request) {
	on := r.FormValue("show") == "1"
	if u := s.user(r); u != nil {
		if err := s.acc.SetUnconfirmed(u.ID, on); err != nil {
			s.message(w, r, 500, "That did not work", err.Error())
			return
		}
	} else if on {
		setCookie(w, r, s.cookie(unconfirmedCookie), "1", 365*24*3600, false)
	} else {
		setCookie(w, r, s.cookie(unconfirmedCookie), "", -1, false)
	}
	http.Redirect(w, r, "/unconfirmed", http.StatusSeeOther)
}

// newsFor adds what only some people are told: people with a role about what
// waits for them, and those who chose it about unconfirmed news.
func (s *Server) newsFor(r *http.Request) []newsItem {
	out := s.news(s.hides(r), tongueOf(r))
	n := len(out)
	if a := s.user(r); a != nil {
		for i := range out {
			n := &out[i]
			n.Mine = n.by == a.ID
			if !n.Mine && slices.Contains(n.to, a.Username) {
				n.You, n.Kind = true, "Mentions you"
				if n.Who != "" {
					n.Title = strings.TrimSuffix(n.Who, " (guest)") + " " + say(r, "mentioned you:") + " " + n.Title
				}
			}
		}
	}
	l, told := tongueOf(r), len(out)
	d := s.duties(r)
	if d.Moderator() {
		out = append(out, s.reportNews(r)...)
	}
	if d.Liaison() {
		for _, w := range s.waiting() {
			x := newsItem{Key: "w:" + w.File, Version: fmt.Sprintf("%x", w.Arrived), Kind: "Your duties", URL: "/operator/outposts#waiting", Changed: w.Arrived, Written: w.Arrived}
			if w.Error != "" {
				x.Title, x.Text = "A parcel that cannot be read", w.Error
			} else {
				x.Title, x.Text = "Parcel waiting from "+w.Outpost, fmt.Sprintf("%d items, code %s. ", w.Count, w.Code)
				if w.Trust == trusted {
					x.Text += "You trust this outpost."
				} else {
					x.Text += "Nobody here has confirmed this outpost."
				}
			}
			x.HTML = template.HTML("<p>" + clean.Escape(x.Text) + "</p><p>Compare the code with the operator there, then take the parcel in, trust the outpost or delete it.</p>")
			out = append(out, x)
		}
	}
	out = append(out, s.dutyNews(r)...)
	for i := range out[told:] { // the program wrote all of these
		x := &out[told+i]
		x.Title, x.Text = l.text(x.Title), l.text(x.Text)
		x.HTML = template.HTML(l.language().HTML(string(x.HTML)))
	}
	if s.seesUnconfirmed(r) {
		since := time.Now().AddDate(0, 0, -newsDays).Unix()
		for _, h := range s.unconfirmedFor(r) {
			if h.Arrived < since {
				continue
			}
			x := newsItem{Key: "q:" + h.Code + ":" + h.ID, Version: fmt.Sprintf("%x", h.Stamp), Kind: h.Kind, Title: h.Title, URL: "/unconfirmed#h-" + h.ID, Changed: h.Arrived, Written: h.Written, From: h.Outpost, Code: h.Code, Text: h.Text, Who: h.Author}
			if len(h.HTML) <= newsBody {
				x.HTML = h.HTML
			} else {
				x.HTML = template.HTML("<p>" + clean.Escape(h.Text) + "</p>")
			}
			out = append(out, x)
		}
	}
	for i := range out {
		out[i].Kind = l.text(out[i].Kind)
	}
	if len(out) > n {
		slices.SortStableFunc(out, func(a, b newsItem) int { return int(b.Changed - a.Changed) })
	}
	return out[:min(len(out), newsMost)]
}
