package server

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"openoutpost/internal/carry"
	"openoutpost/internal/plugins"
	"openoutpost/internal/store"
)

// reactionKinds are what people can say without words. The first is the main
// one. The words are for screens and ears that cannot do emoji.
var reactionKinds = []struct{ ID, Icon, Word string }{
	{"like", "♥\ufe0e", "Like"},
	{"thanks", "🙏", "Thanks"},
	{"agree", "👍", "Agree"},
	{"funny", "😂", "Funny"},
	{"wow", "😮", "Wow"},
	{"sad", "😢", "Sad"},
}

func isReaction(kind string) bool {
	for _, k := range reactionKinds {
		if k.ID == kind {
			return true
		}
	}
	return false
}

// carried is the name counts travel under. No plugin can have it.
const carried = "_reactions"

const mostReactions = 5000 // people per post, so a script cannot fill the disk

type reaction struct {
	Target string `json:"t"`
	Kind   string `json:"k,omitempty"` // empty: the post is gone
	Who    string `json:"w,omitempty"`
	On     bool   `json:"on,omitempty"`
}

// reactions keeps who reacted to what, in a file with one line per change.
// Only the counts are ever shown or carried.
type reactions struct {
	mu   sync.Mutex
	path string
	on   map[string]map[string]map[string]bool // post, kind, who
}

func openReactions(path string) (*reactions, error) {
	x := &reactions{path: path, on: map[string]map[string]map[string]bool{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return x, nil
	} else if err != nil {
		return nil, err
	}
	lines, live := 0, 0
	for sc := bufio.NewScanner(bytes.NewReader(b)); sc.Scan(); {
		var r reaction
		lines++
		if json.Unmarshal(sc.Bytes(), &r) == nil { // else power was lost while writing it
			x.apply(r)
		}
	}
	var buf bytes.Buffer
	for t, kinds := range x.on {
		for k, who := range kinds {
			for w := range who {
				l, _ := json.Marshal(reaction{t, k, w, true})
				buf.Write(append(l, '\n'))
				live++
			}
		}
	}
	if lines != live || !bytes.HasSuffix(b, []byte("\n")) {
		return x, store.WriteFile(path, buf.Bytes(), 0o600)
	}
	return x, nil
}

func (x *reactions) apply(r reaction) {
	switch {
	case r.Kind == "":
		delete(x.on, r.Target)
	case r.On:
		if x.on[r.Target] == nil {
			x.on[r.Target] = map[string]map[string]bool{}
		}
		if x.on[r.Target][r.Kind] == nil {
			x.on[r.Target][r.Kind] = map[string]bool{}
		}
		x.on[r.Target][r.Kind][r.Who] = true
	default:
		delete(x.on[r.Target][r.Kind], r.Who)
	}
}

func (x *reactions) write(r reaction) error {
	f, err := os.OpenFile(x.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(r)
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		x.apply(r)
	}
	return err
}

// toggle adds a reaction, or takes it back.
func (x *reactions) toggle(target, kind, who string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	on := x.on[target][kind][who]
	if !on && len(x.on[target][kind]) >= mostReactions {
		return errors.New("this has more reactions than can be counted")
	}
	return x.write(reaction{target, kind, who, !on})
}

// forget drops the reactions to something that was removed.
func (x *reactions) forget(target string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.on[target] != nil {
		if err := x.write(reaction{Target: target}); err != nil {
			log.Print("reactions: ", err)
		}
	}
}

func (x *reactions) count(target string) map[string]int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.counts(target)
}

func (x *reactions) counts(target string) map[string]int {
	out := map[string]int{}
	for k, who := range x.on[target] {
		if len(who) > 0 {
			out[k] = len(who)
		}
	}
	return out
}

func (x *reactions) mine(target, who string) map[string]bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := map[string]bool{}
	for k, l := range x.on[target] {
		out[k] = who != "" && l[who]
	}
	return out
}

// tally adds up the reactions from here and from confirmed outposts.
func (s *Server) tally(id string) map[string]int {
	out := s.react.count(id)
	for _, c := range s.net.reactionsTo(id) {
		for k, n := range c {
			out[k] += n
		}
	}
	return out
}

// reactionsTo gives the counts of each confirmed outpost.
func (n *network) reactionsTo(id string) []map[string]int {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.counts == nil {
		n.counts = map[string][]map[string]int{}
		for k, e := range n.Entries {
			var i carry.Item
			var c map[string]int
			if e.Gone || !strings.Contains(k, "/"+carried+"/") || json.Unmarshal([]byte(e.Data), &i) != nil || json.Unmarshal(i.Value, &c) != nil {
				continue
			}
			if x := n.find(e.Key, carry.Code(e.Key)); x == nil || x.Trust != trusted {
				continue
			}
			for k, v := range c {
				if !isReaction(k) || v < 1 || v > mostReactions {
					delete(c, k)
				}
			}
			n.counts[i.Target] = append(n.counts[i.Target], c)
		}
	}
	return n.counts[id]
}

// reactionEntries are the counts from here, for other outposts.
func (s *Server) reactionEntries() []plugins.Entry {
	var out []plugins.Entry
	sample := s.samples()
	s.react.mu.Lock()
	defer s.react.mu.Unlock()
	for id := range s.react.on {
		it, ok := s.db.Get(id)
		c := s.react.counts(id)
		if !ok || it.Hidden || sample[id] || sample[it.Parent] || len(c) == 0 {
			continue
		}
		v, _ := json.Marshal(c)
		out = append(out, plugins.Entry{Plugin: carried, ID: id, Value: v})
	}
	return out
}

// Act is a reaction as a button under a post.
type Act struct {
	ID, Icon, Word string
	Count          int
	On             bool
}

func (p *post) act(mine map[string]bool) {
	p.Acts = nil
	for _, k := range reactionKinds {
		p.Acts = append(p.Acts, Act{k.ID, k.Icon, k.Word, p.Tally[k.ID], mine[k.ID]})
	}
}

const reactCookie = "react"

// reactor tells people apart without saying who they are. Guests count once
// per browser.
func (s *Server) reactor(r *http.Request) string {
	if a := s.user(r); a != nil {
		return "u:" + a.ID
	}
	if c, err := r.Cookie(s.cookie(reactCookie)); err == nil && len(c.Value) == 32 {
		return guestReactor(c.Value)
	}
	return ""
}

func guestReactor(v string) string {
	h := sha256.Sum256([]byte("react " + v))
	return "g:" + hex.EncodeToString(h[:10])
}

// acts puts the buttons under the posts on a page.
func (s *Server) acts(r *http.Request, lists ...[]post) {
	who := s.reactor(r)
	for _, l := range lists {
		for i := range l {
			l[i].act(s.react.mine(l[i].ID, who))
		}
	}
}

func (s *Server) reactTo(w http.ResponseWriter, r *http.Request) {
	if !s.memberOnly(w, r) {
		return
	}
	part := r.Header.Get("X-Part") != ""
	if !s.limit.allow("react "+visitor(clientIP(r)), 60, 60) {
		if part {
			http.Error(w, tooFast, http.StatusTooManyRequests)
			return
		}
		s.message(w, r, http.StatusTooManyRequests, "Slow down a little", tooFast)
		return
	}
	id, kind := r.FormValue("target"), r.FormValue("kind")
	it, ok := s.db.Get(id)
	if !ok || it.Hidden || it.IsEdit() || it.Kind != store.Post && it.Kind != store.Reply || !isReaction(kind) {
		s.notFound(w, r)
		return
	}
	who := s.reactor(r)
	if who == "" {
		v := randomHex(16)
		setCookie(w, r, s.cookie(reactCookie), v, 400*24*3600, false)
		who = guestReactor(v)
	}
	if err := s.react.toggle(id, kind, who); err != nil {
		s.message(w, r, http.StatusInternalServerError, "That did not work", full(err))
		return
	}
	if part { // only the buttons, for a page that is already open
		p := s.present(it)
		p.Replies = s.replyCounts()[id]
		p.act(s.react.mine(id, who))
		var buf bytes.Buffer
		if err := tongueOf(r).pages["post"].ExecuteTemplate(&buf, "acts", []any{p, r.FormValue("back")}); err != nil {
			http.Error(w, "This could not be shown.", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(buf.Bytes())
		return
	}
	back := localPath(r.FormValue("back"))
	if back == "" {
		back = s.present(it).URL
	}
	back, _, _ = strings.Cut(back, "#")
	http.Redirect(w, r, back+"#"+id, http.StatusSeeOther)
}

func reactionsFile(dir string) string { return filepath.Join(dir, "community", "reactions.jsonl") }

// pages splits a long list. Next and Prev are 0 at the ends.
type pages struct {
	Page, Pages, Prev, Next int
	Base                    string // address, up to the page number
}

func paged[T any](l []T, page, size int, base string) ([]T, pages) {
	n := max(1, (len(l)+size-1)/size)
	page = max(1, min(page, n))
	p := pages{Page: page, Pages: n, Prev: page - 1, Base: base}
	if page < n {
		p.Next = page + 1
	}
	return l[(page-1)*size : min(len(l), page*size)], p
}

// First is the address of the first page, which has no number.
func (p pages) First() string { return strings.TrimRight(strings.TrimSuffix(p.Base, "page="), "?&") }

// Back is the address of the page before.
func (p pages) Back() string {
	if p.Prev == 1 {
		return p.First()
	}
	return p.At(p.Prev)
}

func (p pages) At(n int) string { return p.Base + strconv.Itoa(n) }
