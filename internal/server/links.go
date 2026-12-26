package server

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/carry"
	"openoutpost/internal/line"
	"openoutpost/internal/link"
	"openoutpost/internal/meshcore"
	"openoutpost/internal/plugins"
	"openoutpost/internal/store"
)

// Links keep this outpost and others up to date between visits by runners.
// docs/LINKS.md explains them.

// carriers are the ways a link can go that are part of the program. Plugins
// add more.
var carriers = []link.Kind{meshcore.Kind, line.Kind}

const (
	newsOnly = 14 // days: older things do not go over slow links
	maxLinks = 8
)

func (s *Server) linkKinds() []link.Kind {
	return append(slices.Clone(carriers), s.plug.LinkKinds()...)
}

func (s *Server) carrierKind(id string) *link.Kind {
	for _, k := range s.linkKinds() {
		if k.ID == id {
			return &k
		}
	}
	return nil
}

var errNoKind = errors.New("this kind of link comes from a plugin that is turned off or was removed")

// ofPlugin reports whether a plugin provides a kind of link.
func ofPlugin(kind, plugin string) bool {
	id := plugins.LinkKindID(plugin)
	return kind == id || strings.HasPrefix(kind, id+"/")
}

// withPluginLinks makes a change to a plugin while the links that need it are
// disconnected.
func (s *Server) withPluginLinks(plugin string, change func()) {
	var which []*linkState
	s.links.mu.Lock()
	for _, l := range s.links.List {
		if plugin != "" && ofPlugin(l.Kind, plugin) {
			which = append(which, l)
		}
	}
	s.links.mu.Unlock()
	s.stopLinks(which...)
	change()
	s.startLinks()
}

// links is the setup and state of all links, saved as links.json.
type links struct {
	file  string
	mu    sync.Mutex
	saved time.Time

	List []*linkState `json:"links"`
	// Has notes which versions other outposts have, as far as was heard over any
	// link, by the key of the outpost and the ID of the contribution.
	Has map[string]map[string]int64 `json:"has,omitempty"`

	names map[link.ID]sending  // what the short names stand for
	early map[link.ID][]string // who has something that is not known here yet
}

type linkState struct {
	ID      string            `json:"id"`
	Kind    string            `json:"kind"`
	On      bool              `json:"on"`
	Set     map[string]string `json:"set"`
	Words   string            `json:"words,omitempty"`  // that all outposts on the link know
	Minutes int               `json:"minutes"`          // of sending a day, or 0 for no limit
	Repeat  int               `json:"repeat,omitempty"` // 0 to talk with others, or else only send, with this many minutes between, or 1 for no break
	Day     string            `json:"day,omitempty"`
	Used    time.Duration     `json:"used,omitempty"` // of that day's sending time
	Sent    int               `json:"sent,omitempty"`
	Got     int               `json:"got,omitempty"`
	Heard   map[string]int64  `json:"heard,omitempty"`  // when, by the key of the outpost
	Runner  int64             `json:"runner,omitempty"` // when a runner was last here

	traits  *link.Traits // while connected
	problem string
	limited bool
	reaches map[string]bool // outposts that news gets through to at present
	testing bool            // or about to be tested
	test    *linkTest       // the last one, or the one that runs
	facts   func() [][2]string
	passes  int // of a link that only sends
	stop    chan struct{}
	stopped chan struct{}
}

func openLinks(dir string) (*links, error) {
	n := &links{file: filepath.Join(dir, "links.json")}
	b, err := os.ReadFile(n.file)
	if err == nil {
		err = json.Unmarshal(b, n)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", n.file, err)
	}
	if n.Has == nil {
		n.Has = map[string]map[string]int64{}
	}
	n.names, n.early = map[link.ID]sending{}, map[link.ID][]string{}
	return n, nil
}

// save must be called with the lock held.
func (n *links) save() {
	all := n.Has
	n.Has = maps.Clone(all)
	maps.DeleteFunc(n.Has, func(k string, _ map[string]int64) bool { return strings.HasPrefix(k, aRunner) })
	b, err := json.Marshal(n)
	n.Has = all
	if err == nil {
		err = store.WriteFile(n.file, append(b, '\n'), 0o600)
	}
	if err != nil {
		log.Print("links: ", err)
	}
	n.saved = time.Now()
}

// find must be called with the lock held.
func (n *links) find(id string) *linkState {
	for _, l := range n.List {
		if l.ID == id {
			return l
		}
	}
	return nil
}

// today starts a new day's sending time if there is one. The lock must be held.
func (l *linkState) today() {
	if d := time.Now().Format(time.DateOnly); d != l.Day {
		l.Day, l.Used = d, 0
	}
}

// startLinks connects those that the operator turned on.
func (s *Server) startLinks() {
	s.links.mu.Lock()
	defer s.links.mu.Unlock()
	for _, l := range s.links.List {
		if (l.On || l.testing) && l.stop == nil {
			l.problem = ""
			l.stop, l.stopped = make(chan struct{}), make(chan struct{})
			go s.runLink(l, l.Words, maps.Clone(l.Set), l.stop, l.stopped)
		}
	}
}

func (s *Server) stopLinks(which ...*linkState) {
	s.links.mu.Lock()
	var wait []chan struct{}
	for _, l := range which {
		if l.stop != nil {
			close(l.stop)
			l.stop, l.testing = nil, false
			wait = append(wait, l.stopped)
		}
	}
	s.links.mu.Unlock()
	for _, c := range wait {
		<-c
	}
}

func (s *Server) runLink(l *linkState, words string, set map[string]string, stop, stopped chan struct{}) {
	n := s.links
	defer func() {
		n.mu.Lock()
		l.traits, l.limited, l.reaches, l.facts = nil, false, nil, nil
		if l.stop == stop {
			l.stop, l.testing = nil, false
		}
		n.save()
		n.mu.Unlock()
		close(stopped)
	}()
	wait := 5 * time.Second
	for {
		began := time.Now()
		err := errNoKind
		k := s.carrierKind(l.Kind)
		if k != nil {
			err = s.useLink(l, k, words, set, stop)
		}
		if errors.Is(err, errTested) {
			return
		}
		select {
		case <-stop:
			return
		default:
		}
		n.mu.Lock()
		if text := linkProblem(set["device"], err); text != l.problem {
			l.problem = text
			log.Printf("link by %s: %v", l.Kind, err)
		}
		l.traits, l.reaches, l.facts = nil, nil, nil
		n.mu.Unlock()
		if time.Since(began) > time.Minute {
			wait = 5 * time.Second
		}
		select {
		case <-stop:
			return
		case <-time.After(wait):
			wait = min(2*wait, time.Minute)
		}
	}
}

// linkProblem says what is wrong in a way that helps to fix it.
func linkProblem(device string, err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission) && runtime.GOOS == "linux":
		return "This outpost may not use " + device + ". Add the user it runs as to the group dialout, then restart the computer"
	case errors.Is(err, fs.ErrNotExist):
		return "There is nothing at " + device + ". Check the cable"
	}
	var dial *net.OpError
	if errors.As(err, &dial) && dial.Op == "dial" {
		return "Nothing answers at " + device + ". Check that it is on, and that the address is right"
	}
	return sentence(err)
}

// useLink runs a link until something goes wrong.
func (s *Server) useLink(l *linkState, k *link.Kind, words string, set map[string]string, stop chan struct{}) error {
	c, err := k.Open(set, func(purpose string) [32]byte { return linkSecret(words, purpose) })
	if err != nil {
		return err
	}
	defer c.Close()
	n, traits := s.links, c.Traits()
	n.mu.Lock()
	l.traits, l.problem = &traits, ""
	if f, ok := c.(interface{ Facts() [][2]string }); ok {
		l.facts = f.Facts
	}
	testing, only, repeat := l.testing, !l.On, l.Repeat
	n.mu.Unlock()
	h := s.linkHost(l, traits)
	talk := link.NewLink(h, linkSecret(words, "link messages"), traits)
	if repeat > 0 {
		rest := time.Duration(repeat) * time.Minute
		if repeat == 1 {
			rest = 0
		}
		talk.Repeat(func() []link.Item { return s.program(traits) }, rest)
	}
	friends := h.friends()
	var testEnd time.Time
	if testing {
		talk.Try(time.Now())
		testEnd = time.Now().Add(testTime)
	}
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		if x := talk.Testing(); x != nil {
			over := time.Now().After(testEnd)
			s.noteTest(l, h, x, traits, over || x.Done)
			if over && only {
				return errTested
			}
			if over || x.Done && !only {
				talk.EndTry()
				n.mu.Lock()
				l.testing = false
				n.mu.Unlock()
			}
		}
		b, wait := talk.Step(time.Now())
		if b != nil {
			switch err := c.Send(b); {
			case err == nil:
				n.mu.Lock()
				l.Used += traits.Time(len(b))
				n.mu.Unlock()
			case errors.Is(err, link.ErrBusy):
				talk.Unsent(b, time.Now())
			default:
				return err
			}
			continue
		}
		n.mu.Lock()
		l.limited, l.passes = talk.Limited, talk.Passes()
		l.reaches = map[string]bool{}
		for p, ok := range talk.Reaches(time.Now()) {
			l.reaches[h.keys[p]] = ok
		}
		if time.Since(n.saved) > time.Minute {
			n.save()
		}
		n.mu.Unlock()
		if f := h.friends(); f != friends {
			friends = f
			talk.Greet(time.Now())
		}
		t.Reset(min(max(wait, time.Millisecond), 10*time.Second))
		select {
		case <-stop:
			return nil
		case b, ok := <-c.Data():
			if !ok {
				return fmt.Errorf("the connection was lost: %w", c.Err())
			}
			if p, ok := talk.Hear(b, time.Now()); ok && h.Trusts(p) {
				h.heard(h.keys[p])
			}
		case <-t.C:
		}
	}
}

// --- What goes over a link ----------------------------------------------

type sending struct {
	id    string // of the contribution
	stamp int64
}

// linkHost connects the exchange over one link to this outpost.
type linkHost struct {
	s    *Server
	l    *linkState
	t    link.Traits
	keys map[link.Peer]string           // of outposts, by their short names
	out  map[link.ID]map[link.Peer]bool // what is being sent, and for whom
	run  map[link.Peer]bool             // runners among them
	done map[link.ID]bool               // taken in or refused since the start
}

func (s *Server) linkHost(l *linkState, t link.Traits) *linkHost {
	h := &linkHost{s: s, l: l, t: t, keys: map[link.Peer]string{}, out: map[link.ID]map[link.Peer]bool{}, run: map[link.Peer]bool{}, done: map[link.ID]bool{}}
	for _, x := range s.net.list() { // trusted ones come first
		if p := shortPeer(x.Key); x.Key != "" && h.keys[p] == "" {
			h.keys[p] = x.Key
		}
	}
	return h
}

// linkSecret is what outposts on a link have in common. Without any words it is
// no secret at all, and every outpost in reach may join.
func linkSecret(words, purpose string) [32]byte {
	words = strings.ToLower(strings.Join(strings.Fields(words), " "))
	return sha256.Sum256([]byte("openoutpost " + purpose + " v1\n" + words))
}

func shortPeer(key string) link.Peer {
	h := sha256.Sum256([]byte("openoutpost peer v1\n" + key))
	return link.Peer(h[:len(link.Peer{})])
}

// friends counts the trusted outposts whose keys are known.
func (h *linkHost) friends() (n int) {
	for _, k := range h.keys {
		if h.s.net.trusts(k) {
			n++
		}
	}
	return
}

// versionID is the short name of one version of a contribution. Both outposts
// work it out in the same way.
func versionID(kind, key, target string, stamp int64) link.ID {
	h := sha256.Sum256([]byte(kind + "\n" + key + "\n" + target + "\n" + strconv.FormatInt(stamp, 10)))
	return link.ID(h[:len(link.ID{})])
}

// queued is something the other outpost should get.
type queued struct {
	link.Item
	sending
	Title  string
	Wait   string // why it needs a runner instead
	rank   int
	time   int64
	parent string
	root   string   // of a later version
	To     []string // names of those who lack it, for the operator
}

// passed reports whether something came from or through an outpost.
func passed(f *store.From, key string) bool {
	return f != nil && (f.Key == key || slices.ContainsFunc(f.Path, func(h store.Hop) bool { return h.Key == key }))
}

// better lists the other links that reach an outpost at present and are faster
// than this one. If they fail, this one steps in.
func (s *Server) better(l *linkState, t link.Traits, peer string) (out []link.Traits) {
	slowness := func(t link.Traits) time.Duration { return time.Duration(1+t.Rest) * t.Time(200) }
	s.links.mu.Lock()
	defer s.links.mu.Unlock()
	for _, o := range s.links.List {
		if o == l || o.traits == nil || o.limited || !o.reaches[peer] {
			continue
		}
		if a, b := slowness(*o.traits), slowness(t); a < b || a == b && o.ID < l.ID {
			out = append(out, *o.traits)
		}
	}
	return
}

// name notes what a short name stands for, and who was heard to have it. The
// lock must be held.
func (n *links) name(id link.ID, x sending) {
	if _, ok := n.names[id]; ok {
		return
	}
	n.names[id] = x
	for _, key := range n.early[id] {
		n.note(key, x)
	}
	delete(n.early, id)
}

// note remembers that an outpost has something, and reports whether that is
// new. The lock must be held.
func (n *links) note(key string, x sending) bool {
	if n.Has[key] == nil {
		n.Has[key] = map[string]int64{}
	}
	if n.Has[key][x.id] >= x.stamp {
		return false
	}
	n.Has[key][x.id] = x.stamp
	return true
}

// linkQueue lists what another outpost does not have yet, the most important
// first, except for what a better link takes care of. It stops after a number
// of things that can go now.
func (s *Server) linkQueue(peer string, t link.Traits, better []link.Traits, most int, skip func(link.ID) bool) (list []queued) {
	acked := s.net.get(peer).Acked
	s.links.mu.Lock()
	has := maps.Clone(s.links.Has[peer])
	s.links.mu.Unlock()
	kinds, since := []string{store.Bulletin, store.Post, store.Reply}, time.Now().AddDate(0, 0, -newsOnly).Unix()
	if t.Fast {
		kinds, since = append(kinds, store.Page, store.Place), 0
	}
	samples := s.samples()
	name := s.config().Name
	own := s.net.id.Key
	type candidate struct {
		queued
		item carry.Item
		from *store.From
	}
	var all []candidate
	coming := map[string]bool{}
	handled := map[string]bool{} // by a better link
	ids, _ := s.db.Changes(acked)
	for _, id := range ids {
		it, ok := s.db.Raw(id)
		if !ok || samples[id] || samples[it.Parent] && it.Kind != store.Page || samples[it.Replaces] || it.Expired() {
			continue
		}
		rank := slices.Index(kinds, it.Kind)
		if rank < 0 {
			continue
		}
		c := candidate{queued: queued{Title: it.Title, rank: rank, time: it.Time, root: it.Replaces}, from: it.From}
		if c.Title == "" {
			c.Title = shorten(it.Body, 60)
		}
		if it.Kind == store.Reply {
			c.Title, c.parent = "Reply: "+c.Title, it.Parent
		}
		if it.Replaces != "" {
			c.Title = "Change: " + c.Title
		}
		switch {
		case it.From != nil:
			if it.Hidden || passed(it.From, peer) {
				continue
			}
			c.sending = sending{id, it.From.Stamp}
			c.ID = versionID(carry.Contribution, it.From.Key, id, it.From.Stamp)
		case it.Hidden:
			if has[id] == 0 && acked == 0 {
				continue // it never got there
			}
			c.item = carry.Item{Type: carry.Withdraw, Stamp: it.Touched, Target: id}
		default:
			rec := it.Record
			rec.Seq = 0
			c.item = carry.Item{Type: carry.Contribution, Stamp: it.Touched, Endorsed: it.Endorsed, Record: &rec}
			if it.Signed != "" {
				c.Wait = "it has a PGP signature"
			}
		}
		if it.Time < since && !it.Hidden && has[id] == 0 {
			continue
		}
		if it.From != nil && it.Signed != "" {
			c.Wait = "it has a PGP signature"
		}
		if it.From == nil {
			c.sending = sending{id, it.Touched}
			c.ID = versionID(c.item.Type, own, id, it.Touched)
		}
		if has[id] >= c.stamp {
			continue
		}
		if slices.ContainsFunc(better, func(b link.Traits) bool { return c.Wait == "" && len(it.Body)+3000 < b.Most }) {
			handled[id] = true // surely fits there
			continue
		}
		coming[id] = true
		all = append(all, c)
	}
	for _, g := range s.db.GoneSince(acked) {
		if !g.Foreign && has[g.ID] < g.Touched && (has[g.ID] > 0 || acked > 0 && g.Time >= since) {
			all = append(all, candidate{queued: queued{Title: "Removed: " + g.Title, time: g.Time, rank: 1, sending: sending{g.ID, g.Touched},
				Item: link.Item{ID: versionID(carry.Withdraw, own, g.ID, g.Touched)}}, item: carry.Item{Type: carry.Withdraw, Stamp: g.Touched, Target: g.ID}})
		}
	}
	slices.SortStableFunc(all, func(a, b candidate) int { return cmp.Or(a.rank-b.rank, cmp.Compare(a.time, b.time)) })
	held := map[string]bool{}
	// absent reports whether the other outpost lacks something that this
	// builds on, and will not get it this way.
	absent := func(id string) bool {
		if id == "" || has[id] > 0 {
			return false
		}
		if held[id] {
			return true
		}
		p, ok := s.db.Raw(id)
		return ok && !coming[id] && !handled[id] && p.Touched > acked && !passed(p.From, peer)
	}
	s.links.mu.Lock()
	for _, c := range all {
		s.links.name(c.ID, c.sending)
	}
	s.links.mu.Unlock()
	ready := 0
	for _, c := range all {
		if ready >= most {
			break
		}
		if s.gotIt(peer, c.sending) || skip != nil && skip(c.ID) {
			continue
		}
		if c.Wait == "" && absent(c.parent) {
			c.Wait = "the post it answers has to come first"
		} else if c.Wait == "" && absent(c.root) {
			c.Wait = "the first version has to come first"
		}
		if c.Wait == "" {
			l := carry.Line{}
			var err error
			if c.from != nil {
				l = carry.Line{Signed: carry.Signed{Data: c.from.Data, Key: c.from.Key, Sig: c.from.Sig}, Path: c.from.Path}
			} else {
				c.item.Outpost = name
				l.Signed, err = s.net.id.Sign("item", c.item)
			}
			if err == nil {
				c.Data, err = carry.Compact(l, s.net.id)
			}
			if err != nil {
				log.Print("links: ", err)
				continue
			}
			if slices.ContainsFunc(better, func(b link.Traits) bool { return b.Fits(c.Data) }) {
				continue
			}
			if !t.Fits(c.Data) {
				c.Wait = "it is too long"
			}
		}
		if c.Wait != "" {
			held[c.id] = true
		} else {
			ready++
		}
		c.Urgent = c.rank == 0
		list = append(list, c.queued)
	}
	return list
}

// mostProgram is how many things a link that only sends repeats.
const mostProgram = 60

// program is what a link that only sends repeats: bulletins, and then the
// newest posts and replies.
func (s *Server) program(t link.Traits) (out []link.Item) {
	var l []queued
	for _, q := range s.linkQueue("", t, nil, 1<<20, nil) {
		if q.Wait == "" {
			l = append(l, q)
		}
	}
	slices.SortStableFunc(l, func(a, b queued) int {
		return cmp.Or(cmp.Compare(min(a.rank, 1), min(b.rank, 1)), cmp.Compare(b.time, a.time))
	})
	l = l[:min(len(l), mostProgram)]
	slices.SortStableFunc(l, byRank)
	for _, q := range l {
		out = append(out, q.Item)
	}
	return out
}

// gotIt reports whether an outpost was heard to have something.
func (s *Server) gotIt(peer string, x sending) bool {
	s.links.mu.Lock()
	defer s.links.mu.Unlock()
	return s.links.Has[peer][x.id] >= x.stamp
}

func (h *linkHost) Self() link.Peer { return shortPeer(h.s.net.id.Key) }

func (h *linkHost) Hello() []byte {
	return append(carry.Raw(h.s.net.id.Key), clip(h.s.config().Name, 40)...)
}

// Met notes who is on the link. That is only a claim, so nothing is taken from
// that outpost before the operator has compared its code.
func (h *linkHost) Met(p link.Peer, b []byte) {
	if len(b) < 32 {
		return
	}
	key, name := carry.KeyOf(b[:32]), clip(string(b[32:]), 80)
	if shortPeer(key) != p || key == h.s.net.id.Key {
		return
	}
	if old := h.keys[p]; old != "" && old != key && h.s.net.trusts(old) {
		return
	}
	known := h.s.net.get(key)
	if known.Name == "" || known.Key == "" {
		if name == "" {
			name = carry.Code(key)
		}
		if known.Trust != trusted && len(h.keys) >= 200 {
			return // nobody has that many neighbours
		}
		h.s.net.change(func() { h.s.net.meet(key, name) })
	}
	h.keys[p] = key
	h.heard(key)
}

// aRunner starts the names of runners, where others have the key of an outpost.
const aRunner = "runner/"

// Runner notes a runner whose phone or computer is on the link. Runners get the
// public news like anyone who opens the site. They need no trust for what
// they bring either, because it carries the signatures of outposts.
func (h *linkHost) Runner(p link.Peer, b []byte) {
	if len(b) < 32 || shortPeer(carry.KeyOf(b[:32])) != p || h.keys[p] != "" {
		return
	}
	if len(h.run) >= 100 { // forget them all, which only costs time
		h.s.links.mu.Lock()
		for p := range h.run {
			delete(h.s.links.Has, h.keys[p])
			delete(h.keys, p)
		}
		h.s.links.mu.Unlock()
		clear(h.run)
	}
	h.keys[p], h.run[p] = aRunner+carry.KeyOf(b[:32]), true
}

func (h *linkHost) heard(key string) {
	h.s.links.mu.Lock()
	defer h.s.links.mu.Unlock()
	if strings.HasPrefix(key, aRunner) {
		h.l.Runner = time.Now().Unix()
		return
	}
	if h.l.Heard == nil {
		h.l.Heard = map[string]int64{}
	}
	h.l.Heard[key] = time.Now().Unix()
}

func (h *linkHost) Knows(p link.Peer) bool { return h.keys[p] != "" }
func (h *linkHost) Trusts(p link.Peer) bool {
	return h.run[p] || h.keys[p] != "" && h.s.net.trusts(h.keys[p])
}

// Next gives the next few things to send. Official news goes by itself, since
// it may use airtime that other things may not.
func (h *linkHost) Next(to []link.Peer, most int, skip func(link.ID) bool) (out []link.Item) {
	clear(h.out)
	var all []queued
	for _, p := range to {
		key := h.keys[p]
		for _, q := range h.s.linkQueue(key, h.t, h.s.better(h.l, h.t, key), most, skip) {
			if q.Wait != "" {
				continue
			}
			if h.out[q.ID] == nil {
				h.out[q.ID] = map[link.Peer]bool{}
				all = append(all, q)
			}
			h.out[q.ID][p] = true
		}
	}
	slices.SortStableFunc(all, byRank)
	for _, q := range all {
		if len(out) >= most || len(out) > 0 && out[0].Urgent != q.Urgent {
			break
		}
		out = append(out, q.Item)
	}
	return out
}

func byRank(a, b queued) int { return cmp.Or(a.rank-b.rank, cmp.Compare(a.time, b.time)) }

func (h *linkHost) Lacks(p link.Peer, id link.ID) bool {
	if !h.out[id][p] {
		return false
	}
	h.s.links.mu.Lock()
	x := h.s.links.names[id]
	h.s.links.mu.Unlock()
	return !h.s.gotIt(h.keys[p], x)
}

func (h *linkHost) Known(id link.ID) bool {
	if h.done[id] {
		return true
	}
	return len(h.s.db.All(func(i store.Item) bool {
		return i.From != nil && versionID(carry.Contribution, i.From.Key, i.ID, i.From.Stamp) == id
	})) > 0
}

func (h *linkHost) Take(p link.Peer, id link.ID, b []byte) bool {
	if n, ok := carry.ExpandNote(b); ok && h.run[p] && link.ID(carry.NoteVersion(n)) == id {
		return h.takeNote(id, n)
	}
	key := h.keys[p]
	if h.run[p] { // it comes from the outpost named first
		if len(b) < 32 {
			return false
		}
		key, b = carry.KeyOf(b[:32]), b[32:]
	}
	l, err := carry.Expand(b, key)
	var i carry.Item
	if err != nil || l.Open("item", &i) != nil {
		return false
	}
	target := i.Target
	if i.Record != nil {
		target = i.Record.ID
	}
	if versionID(i.Type, l.Key, target, i.Stamp) != id {
		return false
	}
	h.done[id] = true
	from := h.s.net.get(key)
	if from.Trust != trusted {
		return true
	}
	lines, err := carry.EncodeLines([]carry.Line{l})
	var rc receipt
	if err == nil {
		err = h.s.takeItems(bytes.NewReader(lines), &carry.Parcel{Manifest: carry.Manifest{Outpost: from.Name, Made: time.Now().Unix()}, Key: key}, true, &rc)
	}
	if err != nil {
		log.Print("links: ", err)
		delete(h.done, id)
		return false
	}
	if rc.Added+rc.Updated+rc.Withdrawn > 0 {
		h.s.links.mu.Lock()
		h.l.Got++
		h.s.links.mu.Unlock()
	}
	return true
}

// takeNote posts what a runner brought for someone who wrote it out of range.
// If that is not possible here, the runner still has it.
func (h *linkHost) takeNote(id link.ID, n carry.Note) bool {
	if len(n.Pictures) > 0 || !h.s.limit.allow("note by link", 100, 20) {
		return false
	}
	h.done[id] = true
	p, err := h.s.takeNote(n, nil, actor{})
	if err != nil {
		log.Printf("links: a post that a runner brought was refused: %v", err)
	} else if !p.Known {
		h.s.links.mu.Lock()
		h.l.Got++
		h.s.links.mu.Unlock()
	}
	return true
}

// Has notes that an outpost has something, whoever brought it. That holds for
// all links.
func (h *linkHost) Has(p link.Peer, id link.ID) {
	key := h.keys[p]
	acked := h.s.net.get(key).Acked
	n := h.s.links
	n.mu.Lock()
	defer n.mu.Unlock()
	x, ok := n.names[id]
	if !ok {
		if len(n.early) > 2000 {
			clear(n.early) // it is only asked for once more
		}
		if !slices.Contains(n.early[id], key) {
			n.early[id] = append(n.early[id], key)
		}
		return
	}
	if !n.note(key, x) {
		return
	}
	if h.out[id][p] {
		h.l.Sent++
	}
	if has := n.Has[key]; len(has) > 2000 { // parcels have confirmed the older ones
		for k := range has {
			if it, ok := h.s.db.Raw(k); !ok || it.Touched <= acked {
				delete(has, k)
			}
		}
	}
	if time.Since(n.saved) > 5*time.Second { // spares memory cards on fast links
		n.save()
	}
}

// Allow keeps a fifth of the day's sending time for official news and answers.
func (h *linkHost) Allow(urgent bool) bool {
	h.s.links.mu.Lock()
	defer h.s.links.mu.Unlock()
	h.l.today()
	limit := time.Duration(h.l.Minutes) * time.Minute
	if !urgent {
		limit = limit * 4 / 5
	}
	return h.l.Minutes == 0 || h.l.Used < limit
}

// --- The operator's page ------------------------------------------------

type fieldView struct {
	link.Field
	Value string
	Found []string
}

// linkPeer is an outpost that was heard on a link.
type linkPeer struct {
	Name, Code string
	Heard      int64
	Trusted    bool
	Reached    bool
}

// repeats are the choices for linkState.Repeat.
var repeats = [][2]any{{0, "Talks with other outposts and runners"}, {1, "Only sends, over and over"}, {10, "Only sends, every 10 minutes"}, {60, "Only sends, every hour"}}

type linkView struct {
	linkState
	Kind        *link.Kind
	Fields      []fieldView
	Traits      *link.Traits
	Outposts    []linkPeer
	Time        string
	Problem     string
	Limited     bool
	Ready, Held []queued
	More        bool
	Test        *linkTest
	Testing     bool
	Runner      int64
	Facts       [][2]string
	Passes      int
}

func (v *linkView) fill() {
	for _, f := range v.Kind.Fields {
		x := fieldView{Field: f, Value: f.Default}
		if v.Set != nil {
			x.Value = v.Set[f.ID]
		}
		if f.Suggest != nil {
			x.Found = f.Suggest()
		}
		v.Fields = append(v.Fields, x)
	}
}

func (s *Server) linksPage(w http.ResponseWriter, r *http.Request) {
	var add *linkView
	if k := s.carrierKind(r.URL.Query().Get("add")); k != nil {
		add = &linkView{Kind: k, linkState: linkState{Minutes: k.Minutes}}
		add.fill()
	}
	s.showLinks(w, r, 200, add, "")
}

// showLinks shows all links, and a form for a new one or for one that could
// not be saved.
func (s *Server) showLinks(w http.ResponseWriter, r *http.Request, status int, form *linkView, problem string) {
	n := s.links
	var list []*linkView
	var states []*linkState
	var facts []func() [][2]string
	busy := false // a test is running
	n.mu.Lock()
	for _, l := range n.List {
		k := s.carrierKind(l.Kind)
		if k == nil {
			k = &link.Kind{ID: l.Kind, Name: "Link of a plugin"}
		}
		l.today()
		v := &linkView{Kind: k, Traits: l.traits, Time: l.Used.Round(time.Second).String(), Problem: l.problem, Limited: l.limited, Test: l.test, Testing: l.testing, Runner: l.Runner, Passes: l.passes}
		busy = busy || l.testing
		facts = append(facts, l.facts)
		v.linkState = linkState{ID: l.ID, On: l.On, Set: maps.Clone(l.Set), Words: l.Words, Minutes: l.Minutes, Repeat: l.Repeat, Sent: l.Sent, Got: l.Got, Heard: maps.Clone(l.Heard), reaches: l.reaches}
		states = append(states, l)
		list = append(list, v)
	}
	n.mu.Unlock()
	for i, v := range list {
		v.fill()
		if v.Traits != nil {
			v.Facts = v.Traits.Facts
		}
		if facts[i] != nil {
			v.Facts = append(slices.Clone(v.Facts), facts[i]()...)
		}
		var all []queued
		for _, x := range s.net.list() {
			at := v.Heard[x.Key]
			if x.Key == "" || at == 0 || x.Trust == blocked {
				continue
			}
			p := linkPeer{Name: x.Name, Code: x.Code, Heard: at, Trusted: x.Trust == trusted, Reached: v.reaches[x.Key]}
			v.Outposts = append(v.Outposts, p)
			if v.Traits == nil || !p.Trusted {
				continue
			}
			for _, q := range s.linkQueue(x.Key, *v.Traits, s.better(states[i], *v.Traits, x.Key), 30, nil) {
				if k := slices.IndexFunc(all, func(o queued) bool { return o.ID == q.ID && o.Wait == q.Wait }); k >= 0 {
					all[k].To = append(all[k].To, x.Name)
				} else {
					q.To = []string{x.Name}
					all = append(all, q)
				}
			}
		}
		slices.SortStableFunc(all, byRank)
		for _, q := range all {
			if q.Wait != "" {
				v.Held = append(v.Held, q)
			} else if len(v.Ready) < 30 {
				v.Ready = append(v.Ready, q)
			} else {
				v.More = true
			}
		}
	}
	s.render(w, r, status, "links", "Links", "operator", map[string]any{"List": list, "Form": form, "Kinds": s.linkKinds(), "Busy": busy, "Code": s.ownCode(),
		"Limits": []int{5, 10, 30, 60, 0}, "Repeats": repeats, "Days": newsOnly, "Error": problem, "Full": len(list) >= maxLinks})
}

func (s *Server) linksSave(w http.ResponseWriter, r *http.Request) {
	id, do, n := r.FormValue("id"), r.FormValue("do"), s.links
	back := func() { http.Redirect(w, r, "/operator/links", http.StatusSeeOther) }
	n.mu.Lock()
	old := n.find(id)
	n.mu.Unlock()
	if id != "" && old == nil {
		back()
		return
	}
	switch do {
	case "off", "remove":
		if old != nil {
			s.stopLinks(old)
			n.mu.Lock()
			old.On, old.problem = false, ""
			if do == "remove" {
				n.List = slices.DeleteFunc(n.List, func(l *linkState) bool { return l == old })
			}
			n.save()
			n.mu.Unlock()
		}
		back()
		return
	case "start", "try": // with the settings it has
		if old != nil {
			s.stopLinks(old)
			n.mu.Lock()
			if old.problem = ""; do == "start" {
				old.On = true
			} else {
				old.testing, old.test = true, nil
			}
			n.save()
			n.mu.Unlock()
			s.startLinks()
		}
		http.Redirect(w, r, "/operator/links#link-"+id, http.StatusSeeOther)
		return
	case "on", "test":
	default:
		back()
		return
	}
	k := s.carrierKind(r.FormValue("kind"))
	if old != nil {
		k = s.carrierKind(old.Kind)
	}
	if k == nil {
		back()
		return
	}
	x := linkState{ID: id, Kind: k.ID, Words: clip(r.FormValue("words"), 200), On: do == "on", testing: do == "test", Set: map[string]string{}}
	x.Minutes, _ = strconv.Atoi(r.FormValue("minutes"))
	x.Repeat, _ = strconv.Atoi(r.FormValue("repeat"))
	problem := ""
	for _, f := range k.Fields {
		v := strings.TrimSpace(r.FormValue("set-" + f.ID))
		x.Set[f.ID] = v
		switch {
		case f.Check:
			if v != "" {
				x.Set[f.ID] = "1"
			}
		case f.Options != nil:
			if !slices.ContainsFunc(f.Options, func(o [2]string) bool { return o[0] == v }) {
				problem = "Choose one for: " + f.Label
			}
		case v == "" || len(v) > 200 || strings.ContainsAny(v, " \t\r\n"):
			problem = "Fill in: " + f.Label
		}
	}
	if x.Repeat < 0 || x.Repeat > 24*60 {
		problem = "Choose whether it only sends"
	}
	if x.Minutes < 0 || x.Minutes > 24*60 {
		problem = "Choose how long it may send each day"
	}
	n.mu.Lock()
	for _, l := range n.List {
		if l != old && (l.On || l.testing) && x.Set["device"] != "" && l.Set["device"] == x.Set["device"] {
			problem = "Another link uses " + x.Set["device"] + " already"
		}
	}
	if old == nil && len(n.List) >= maxLinks {
		problem = "There are too many links already"
	}
	n.mu.Unlock()
	if problem != "" {
		v := &linkView{Kind: k, linkState: x} // keeps what was typed
		v.fill()
		s.showLinks(w, r, 400, v, problem)
		return
	}
	if old != nil {
		s.stopLinks(old)
	}
	n.mu.Lock()
	if old == nil {
		x.ID = randomHex(4)
		n.List = append(n.List, &x)
	} else {
		old.Words, old.Set, old.Minutes, old.Repeat, old.problem = x.Words, x.Set, x.Minutes, x.Repeat, ""
		old.testing = x.testing
		if old.On = old.On || x.On; x.testing {
			old.test = nil
		}
		id = old.ID
	}
	if id == "" {
		id = x.ID
	}
	n.save()
	n.mu.Unlock()
	s.startLinks()
	http.Redirect(w, r, "/operator/links#link-"+id, http.StatusSeeOther)
}
