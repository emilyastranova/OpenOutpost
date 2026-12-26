package link

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// node is an outpost that keeps what it gets, and passes it on.
type node struct {
	name    byte
	items   map[ID]Item
	order   []ID
	has     map[Peer]map[ID]bool
	met     map[Peer]bool
	shun    map[Peer]bool
	allowed func(bool) bool
	spoil   int // how many arrivals to call damaged
	took    int
}

func newNode(name byte, items []Item) *node {
	n := &node{name: name, items: map[ID]Item{}, has: map[Peer]map[ID]bool{}, met: map[Peer]bool{}, shun: map[Peer]bool{}}
	for _, i := range items {
		n.items[i.ID] = i
		n.order = append(n.order, i.ID)
	}
	return n
}

func (n *node) Self() Peer              { return Peer{n.name} }
func (n *node) Hello() []byte           { return []byte{n.name} }
func (n *node) Met(p Peer, b []byte)    { n.met[p] = true }
func (n *node) Runner(p Peer, b []byte) { n.Met(p, b) }
func (n *node) Knows(p Peer) bool       { return n.met[p] }
func (n *node) Trusts(p Peer) bool      { return n.met[p] && !n.shun[p] }
func (n *node) Lacks(p Peer, id ID) bool {
	_, ok := n.items[id]
	return ok && !n.has[p][id]
}
func (n *node) Has(p Peer, id ID) {
	if n.has[p] == nil {
		n.has[p] = map[ID]bool{}
	}
	n.has[p][id] = true
}
func (n *node) Next(to []Peer, most int, skip func(ID) bool) (out []Item) {
	for _, id := range n.order {
		if len(out) < most && !skip(id) && slices.ContainsFunc(to, func(p Peer) bool { return n.Lacks(p, id) }) {
			out = append(out, n.items[id])
		}
	}
	return
}
func (n *node) Known(id ID) bool { _, ok := n.items[id]; return ok }
func (n *node) Take(from Peer, id ID, b []byte) bool {
	if n.spoil > 0 {
		n.spoil--
		return false
	}
	n.Has(from, id)
	n.took++
	n.items[id] = Item{ID: id, Data: b}
	n.order = append(n.order, id)
	return true
}
func (n *node) Allow(urgent bool) bool { return n.allowed == nil || n.allowed(urgent) }

// Three very different carriers: a radio that is slow and takes little at a
// time, a cable, and something with tiny messages.
var (
	usual = Traits{Size: 165, Rest: 2, Answer: 15 * time.Second, Pause: time.Hour, Most: 1800, Time: func(n int) time.Duration { return time.Duration(100+3*n) * time.Millisecond }}
	cable = Traits{Size: 1000, Answer: 5 * time.Second, Pause: 5 * time.Minute, Most: 200 << 10, Time: func(n int) time.Duration { return time.Duration(n) * 87 * time.Microsecond }}
	tiny  = Traits{Size: 64, Answer: time.Second, Pause: time.Minute, Most: 1800, Time: func(n int) time.Duration { return time.Duration(n) * 8 * time.Millisecond }}
)

func pieces(t Traits, b []byte) int { return (len(b) + t.Size - overhead - 1) / (t.Size - overhead) }

func items(n int, seed byte, most int) (out []Item) {
	for i := range n {
		b := make([]byte, 80+rand.IntN(most-80))
		for k := range b {
			b[k] = byte(rand.Uint32())
		}
		out = append(out, Item{ID: ID{seed, byte(i), 1}, Data: b})
	}
	return
}

type world struct {
	t     Traits
	loss  float64
	links []*Link
	hears func(from, to int) bool // nil if everyone hears everyone
	now   time.Time
	sent  int
	kinds [5]int // messages of each kind
	crash int    // messages lost because two came at once
}

func (w *world) join(n *node, key byte) *Link {
	l := NewLink(n, [32]byte{key}, w.t)
	w.links = append(w.links, l)
	return l
}

// run lets the links talk for some made-up time. A message is lost at random,
// if two arrive at once, or if the receiver is sending.
func (w *world) run(long time.Duration, done func() bool) time.Duration {
	if w.now.IsZero() {
		w.now = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	type flight struct {
		b        []byte
		from, to time.Time
		src      int
	}
	start := w.now
	var air []flight
	next := make([]time.Time, len(w.links))
	hears := func(a, b int) bool { return a != b && (w.hears == nil || w.hears(a, b)) }
	for w.now.Sub(start) < long && (done == nil || !done()) {
		soon := start.Add(long)
		for i, l := range w.links {
			if !w.now.Before(next[i]) {
				f, wait := l.Step(w.now)
				if f != nil {
					if len(f) > w.t.Size {
						panic(fmt.Sprint("message too long: ", len(f)))
					}
					w.sent++
					w.kinds[f[0]]++
					air = append(air, flight{f, w.now, w.now.Add(w.t.Time(len(f))), i})
				}
				next[i] = w.now.Add(wait)
			}
			if next[i].Before(soon) {
				soon = next[i]
			}
		}
		for _, f := range air {
			if f.b != nil && f.to.Before(soon) {
				soon = f.to
			}
		}
		w.now = later(soon, w.now.Add(time.Microsecond))
		for k := range air {
			f := &air[k]
			if f.b == nil || f.to.After(w.now) {
				continue
			}
			for i, l := range w.links {
				if !hears(f.src, i) {
					continue
				}
				clash := false
				for j, o := range air {
					clash = clash || j != k && (o.src == i || hears(o.src, i)) && o.from.Before(f.to) && o.to.After(f.from)
				}
				if clash {
					w.crash++
				} else if rand.Float64() >= w.loss {
					l.Hear(f.b, w.now)
					if rand.IntN(10) == 0 {
						l.Hear(f.b, w.now) // some come twice
					}
					next[i] = w.now
				}
			}
			f.b = nil
		}
		air = slices.DeleteFunc(air, func(f flight) bool { return f.b == nil && f.to.Before(w.now.Add(-2*w.t.Time(w.t.Size))) })
	}
	return w.now.Sub(start)
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// same reports whether everyone has everything, unchanged.
func same(t *testing.T, nodes []*node, all []Item) bool {
	for _, n := range nodes {
		for _, x := range all {
			got, ok := n.items[x.ID]
			if !ok {
				return false
			}
			if !bytes.Equal(got.Data, x.Data) {
				t.Fatal("arrived changed")
			}
		}
	}
	return true
}

func TestLink(t *testing.T) {
	line := func(a, b int) bool { return a-b == 1 || b-a == 1 }
	for _, c := range []struct {
		name  string
		t     Traits
		count int
		most  int
		hears func(a, b int) bool
	}{
		{"radio, two", usual, 2, 1800, nil},
		{"cable, two", cable, 2, 60 << 10, nil},
		{"tiny, two", tiny, 2, 1500, nil},
		{"radio, five", usual, 5, 1800, nil},
		{"radio, twelve", usual, 12, 600, nil},
		{"tiny, four", tiny, 4, 900, nil},
		{"radio, four in a row", usual, 4, 600, line},
		{"radio, star", usual, 5, 600, func(a, b int) bool { return a == 0 || b == 0 }},
	} {
		for _, loss := range []float64{0, 0.2, 0.5} {
			t.Run(fmt.Sprintf("%s, %.0f%% lost", c.name, loss*100), func(t *testing.T) {
				t.Parallel()
				w := &world{t: c.t, loss: loss, hears: c.hears}
				var nodes []*node
				var all []Item
				least := 0
				for i := range c.count {
					x := items(4, byte(i+1), c.most)
					all = append(all, x...)
					nodes = append(nodes, newNode(byte(i+1), x))
					w.join(nodes[i], 7)
				}
				nodes[1].spoil = 2
				for _, x := range all {
					least += pieces(c.t, x.Data)
				}
				took := w.run(48*time.Hour, func() bool { return same(t, nodes, all) })
				if !same(t, nodes, all) {
					t.Errorf("%s at %.0f%% loss: not everything arrived", c.name, loss*100)
					return
				}
				t.Logf("%s at %.0f%% loss: %d messages for %d pieces, %v, %d clashes, kinds %v", c.name, loss*100, w.sent, least, took.Round(time.Second), w.crash, w.kinds[1:])
				// They find out that everyone has everything, and then only say hello.
				w.run(24*time.Hour, nil)
				sent := w.sent - w.kinds[hello]
				w.run(12*time.Hour, nil)
				if more := w.sent - w.kinds[hello] - sent; more > 0 {
					t.Errorf("%s: %d messages long after everyone had everything", c.name, more)
				}
				for _, n := range nodes {
					if n.took > len(all) {
						t.Errorf("%s: took something twice", c.name)
					}
				}
			})
		}
	}
	if usual.Fits(make([]byte, 1801)) || tiny.Fits(make([]byte, 255*(64-overhead)+1)) || !cable.Fits(make([]byte, 100<<10)) {
		t.Error("wrong idea of what fits")
	}
}

// Five outposts that hear each other should need little more than two do.
func TestGroupSaves(t *testing.T) {
	sent := map[int]int{}
	for n := range 20 {
		count := []int{2, 6}[n%2]
		w := &world{t: usual}
		news := make([]Item, 8)
		for i := range news {
			news[i] = Item{ID: ID{1, byte(i), 1}, Data: make([]byte, 1500)}
		}
		var nodes []*node
		for i := range count {
			var x []Item
			if i == 0 {
				x = news
			}
			nodes = append(nodes, newNode(byte(i+1), x))
			w.join(nodes[i], 7)
		}
		w.run(2*time.Hour, func() bool { return same(t, nodes, news) })
		if !same(t, nodes, news) {
			t.Fatal("not everything arrived")
		}
		sent[count] += w.sent
	}
	t.Log(sent)
	if sent[6] > sent[2]*3/2 {
		t.Error("a group costs too much:", sent)
	}
}

func TestLinkAlone(t *testing.T) {
	// Out of reach, it must not keep calling, and it must recover.
	a, b := newNode(1, items(9, 1, 1800)), newNode(2, items(9, 2, 1800))
	w := &world{t: usual, loss: 1}
	w.join(a, 7)
	w.join(b, 7)
	w.run(24*time.Hour, nil)
	if w.sent > 90 {
		t.Error("calls into the void too often:", w.sent)
	}
	w.loss = 0
	if took := w.run(24*time.Hour, func() bool { return len(a.items)+len(b.items) == 36 }); took > 80*time.Minute {
		t.Error("took too long to find each other again:", took)
	}
	// One that goes away does not hold up the others.
	c, d, gone := newNode(1, nil), newNode(2, nil), newNode(3, nil)
	away := false
	w = &world{t: usual, hears: func(x, y int) bool { return !away || x != 2 && y != 2 }}
	w.join(c, 7)
	w.join(d, 7)
	w.join(gone, 7)
	w.run(time.Hour, nil)
	away = true
	for _, x := range items(20, 5, 1000) {
		c.items[x.ID] = x
		c.order = append(c.order, x.ID)
	}
	if took := w.run(24*time.Hour, func() bool { return len(d.items) == 20 }); took > 20*time.Minute {
		t.Error("held up by one that is away:", took)
	}
	away = false
	if took := w.run(24*time.Hour, func() bool { return len(gone.items) == 20 }); took > 80*time.Minute {
		t.Error("forgot the one that was away:", took)
	}

	// Two pairs that settled long ago find each other when an antenna goes up.
	var row []*node
	var all []Item
	joined := false
	w = &world{t: usual, loss: 0.2, hears: func(x, y int) bool { return x/2 == y/2 || joined && (x-y == 1 || y-x == 1) }}
	for i := range 4 {
		x := items(2, byte(i+1), 600)
		all = append(all, x...)
		row = append(row, newNode(byte(i+1), x))
		w.join(row[i], 7)
	}
	w.run(30*time.Hour, nil)
	joined = true
	if took := w.run(24*time.Hour, func() bool { return same(t, row, all) }); took > 8*time.Hour {
		t.Error("two groups did not find each other:", took)
	}

	// Strangers get nothing: neither with another secret, nor untrusted.
	a, b, x := newNode(1, items(9, 1, 1800)), newNode(2, items(9, 2, 1800)), newNode(3, items(9, 3, 1800))
	a.shun[x.Self()] = true
	w = &world{t: usual}
	w.join(a, 7)
	w.join(b, 8)
	w.join(x, 7)
	w.run(3*time.Hour, nil)
	if a.took+b.took+x.took > 0 {
		t.Error("exchanged something with a stranger")
	}
	if !a.met[x.Self()] || a.met[b.Self()] {
		t.Error("should have met", a.met)
	}

	// With no sending time left there is silence, except for official news.
	a, b = newNode(1, items(9, 1, 1800)), newNode(2, nil)
	a.allowed = func(urgent bool) bool { return urgent }
	w = &world{t: usual}
	l := w.join(a, 7)
	w.join(b, 7)
	w.run(time.Hour, nil)
	if b.took > 0 || !l.Limited {
		t.Error("sent without sending time")
	}
	a.items[ID{9}] = Item{ID: ID{9}, Data: []byte("Boil the water"), Urgent: true}
	a.order = []ID{{9}}
	w.run(time.Hour, nil)
	if !b.Known(ID{9}) {
		t.Error("official news did not go")
	}
	// Junk does no harm, not even from someone with the secret.
	for range 20000 {
		j := make([]byte, rand.IntN(165))
		for i := range j {
			j[i] = byte(rand.Uint32())
		}
		l.Hear(j, w.now)
		if len(j) > header {
			j[0] = byte(rand.IntN(6))
			copy(j[1:], []byte{2, 0, 0, 0})
			if len(j) > header+1 {
				j[header] %= 9
			}
			l.Hear(l.seal(j), w.now)
			l.Step(w.now)
		}
	}
}

// An end that only sends reaches someone who began late and misses a lot, and
// who never says a word.
func TestRepeat(t *testing.T) {
	var items []Item
	for i := range 6 {
		items = append(items, Item{ID: ID{9, byte(i)}, Data: bytes.Repeat([]byte{byte(i)}, 100+90*i)})
	}
	tr := Traits{Size: 120, Time: func(n int) time.Duration { return time.Duration(n) * 10 * time.Millisecond }, Answer: time.Second, Pause: time.Minute, Most: 2000, Quiet: true}
	from, to := newNode(1, items), newNode(2, nil)
	a, b := NewLink(from, [32]byte{}, tr), NewLink(to, [32]byte{}, tr)
	a.Repeat(func() []Item { return items }, 0)
	now, heard := time.Unix(1e9, 0), 0
	for range 4000 {
		m, wait := a.Step(now)
		if m == nil {
			now = now.Add(max(wait, time.Millisecond))
			continue
		}
		if heard++; heard > 7 && rand.IntN(3) > 0 {
			b.Hear(slices.Clone(m), now)
		}
		if len(to.items) == len(items) {
			break
		}
	}
	if len(to.items) != len(items) {
		t.Fatalf("got %d of %d", len(to.items), len(items))
	}
	if a.Passes() < 1 {
		t.Error("it never came round")
	}
	for range 50 { // the listener does not ask someone who cannot hear it
		if m, wait := b.Step(now); m != nil && m[0] != hello {
			t.Fatalf("asked with %d", m[0])
		} else {
			now = now.Add(max(wait, time.Millisecond))
		}
	}
}
