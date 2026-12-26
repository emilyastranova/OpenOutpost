package link

import (
	"crypto/rand"
	"slices"
	"time"
)

// Trying out a link: one end sends numbered messages, and every outpost that
// hears one sends it back. Nothing else is exchanged by the end that tests. The
// others need not do anything, and go on as usual.

const (
	ping = 5
	pong = 6

	// Rounds is how many messages a test sends, short and long in turn.
	Rounds   = 10
	pingHead = 6 // a random name for the test, the number and a flag
	mostPong = 60
)

// Result is what a test found out about one outpost.
type Result struct {
	Back  [2]int           // answers to short and to long messages
	There int              // how many messages arrived there, as far as it said
	Trip  [2]time.Duration // average time until the answer
	last  int              // number of the last answer
}

// Test is the state of a test.
type Test struct {
	Sent  [2]int // short and long
	Echo  int    // messages of its own that this outpost heard
	Peers map[Peer]*Result
	Done  bool

	name [4]byte
	n    int
	at   time.Time // when the last one was sent
	long bool
	next time.Time
}

type pinged struct {
	name  [4]byte
	count int
}

// Try starts a test, or a new one.
func (l *Link) Try(now time.Time) {
	t := &Test{Peers: map[Peer]*Result{}}
	rand.Read(t.name[:])
	l.test, l.round, l.queue, l.pause = t, nil, nil, time.Time{}
	l.helloAt, l.inquire = now, true
}

// EndTry goes back to exchanging news.
func (l *Link) EndTry() { l.test = nil }

// Testing gives the state of the test, if there is one.
func (l *Link) Testing() *Test { return l.test }

func (l *Link) try(now time.Time) ([]byte, time.Duration) {
	t := l.test
	if now.Before(t.next) {
		return nil, min(idle, max(t.next.Sub(now), time.Millisecond))
	}
	if t.n >= Rounds && len(t.Peers) > 0 {
		t.Done = true
		return nil, idle
	}
	if l.Limited = !l.host.Allow(true); l.Limited {
		return nil, idle
	}
	t.n++
	t.long = t.n%2 == 0
	k, size := 0, min(48, l.t.Size)
	if t.long {
		k, size = 1, l.t.Size
	}
	b := append(append(l.start(ping), t.name[:]...), byte(t.n), byte(k))
	fill := make([]byte, size-len(b)-tagLen)
	rand.Read(fill)
	t.Sent[k]++
	t.at = now
	t.next = now.Add(l.patience() + 2*l.t.Time(size) + 4*l.slot())
	if t.n > Rounds { // nobody answers yet. Someone may be moving an antenna
		t.next = t.next.Add(min(time.Minute, time.Duration(t.n-Rounds)*5*time.Second))
	}
	return l.send(l.seal(append(b, fill...)), now), 0
}

// pinged answers a message of someone else's test.
func (l *Link) pinged(from Peer, b []byte, now time.Time) {
	if len(b) < pingHead {
		return
	}
	if now.Sub(l.pongs) > 10*time.Minute {
		l.pongs, l.ponged = now, 0
	}
	if l.ponged++; l.ponged > mostPong || len(l.pinging) > 100 {
		return
	}
	p := l.pinging[from]
	if p == nil || [4]byte(b) != p.name {
		p = &pinged{name: [4]byte(b)}
		l.pinging[from] = p
	}
	p.count++
	out := append(append(l.start(pong), from[:]...), b[:pingHead]...)
	out = append(out, byte(min(p.count, 255)))
	// As long as the message itself, to try the way back in the same way.
	if n := header + len(b) - len(out); n > 0 {
		fill := make([]byte, n)
		rand.Read(fill)
		out = append(out, fill...)
	}
	turn := random(time.Duration(min(len(l.members), 6)) * l.t.Time(header+len(b)+tagLen) * 3 / 2)
	l.replies = slices.DeleteFunc(l.replies, func(r reply) bool { return r.to == from && r.pong != nil })
	l.replies = append(l.replies, reply{to: from, at: now.Add(l.slot()/8 + turn), pong: out})
}

func (l *Link) answeredPing(from Peer, b []byte, now time.Time) {
	t := l.test
	if t == nil || len(b) < peerLen+pingHead+1 || Peer(b) != l.self || [4]byte(b[peerLen:]) != t.name {
		return
	}
	b = b[peerLen+4:]
	n, k := int(b[0]), int(b[1]&1)
	r := t.Peers[from]
	if r == nil {
		if len(t.Peers) >= 30 {
			return
		}
		r = &Result{}
		t.Peers[from] = r
	}
	if n <= r.last || n > t.n {
		return // repeated by the carrier
	}
	r.last, r.There = n, max(r.There, int(b[2]))
	r.Back[k]++
	if n == t.n {
		r.Trip[k] += (now.Sub(t.at) - r.Trip[k]) / time.Duration(r.Back[k])
	}
	if t.n < 3 { // give others some time to show up
		if at := now.Add(12 * l.slot()); at.Before(t.next) {
			t.next = at
		}
		return
	}
	for _, r := range t.Peers {
		if r.last != t.n {
			return
		}
	}
	t.next = now.Add(time.Duration(1+l.t.Rest)*l.slot() + random(l.slot()))
}

// echo notes that this outpost hears itself, which shows that both the
// sending and the receiving half of a device work.
func (l *Link) echo(b []byte) {
	if t := l.test; t != nil && b[0] == ping && len(b) > header+4 && [4]byte(b[header:]) == t.name {
		t.Echo++
	}
}
