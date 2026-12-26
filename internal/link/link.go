// Package link keeps outposts up to date over a connection that may be slow and
// lose messages, such as a radio. It does not matter which: a Carrier moves the
// messages, and this package decides what to say. Two outposts may share a
// link, or a whole group of which not everyone hears everyone. docs/LINKS.md
// describes it, and how to add a carrier.
//
// The exchange has four kinds of message, besides two for trying out a link. A hello says who is there. An offer
// lists a few contributions by a short ID, and whom it is for. Each of those
// answers in turn which of them, or which pieces of them, it lacks. Then every
// piece that somebody lacks is sent once, for all to hear, and the offer is made
// again until nobody lacks anything. Every message makes sense by itself, so any
// of them may be lost, repeated or late.
package link

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"math/rand/v2"
	"slices"
	"time"
)

const (
	tagLen     = 4
	idLen      = 6
	peerLen    = 4
	header     = 1 + peerLen
	overhead   = header + idLen + 2 + tagLen // of a piece
	batchSize  = 8
	mostAsked  = 8 // outposts that one offer asks
	mostPieces = 255
	mostParts  = 64 // unfinished contributions kept
	partsKept  = 24 * time.Hour
	idle       = 10 * time.Second
	helloRest  = 10 * time.Minute // between introductions that nobody asked for
	helloAgain = time.Hour
	tooStuck   = 6 // rounds without any progress
)

const (
	offer  = 1
	answer = 2
	piece  = 3
	hello  = 4

	complete = 0xff

	// Flags of a hello.
	inquiry = 1 // others should introduce themselves too
	carried = 2 // from the device of a runner, not from an outpost
	oneWay  = 4 // the sender does not listen, so there is no point in answering

	runnerGone = 10 * time.Minute
)

// ErrBusy means that a carrier has too much to send already.
var ErrBusy = errors.New("busy")

// ID names one version of one contribution.
type ID [idLen]byte

// Peer names an outpost in messages.
type Peer [peerLen]byte

type Item struct {
	ID     ID
	Data   []byte
	Urgent bool // may use the part of the day's sending time kept for official news
}

// Host is the outpost at this end of a link.
type Host interface {
	Self() Peer
	Hello() []byte                                       // what to say when introducing this outpost, shortest first
	Met(p Peer, b []byte)                                // someone said hello
	Runner(p Peer, b []byte)                             // the same, by a runner who carries news in the app
	Knows(p Peer) bool                                   // whether it has been introduced
	Trusts(p Peer) bool                                  // whether to exchange news with it
	Next(to []Peer, most int, skip func(ID) bool) []Item // what at least one of them should get next
	Lacks(p Peer, id ID) bool                            // whether it should still get this
	Has(p Peer, id ID)                                   // it said that it has this
	Known(id ID) bool                                    // no need to send this here
	Take(from Peer, id ID, b []byte) bool                // false if it was damaged on the way
	Allow(urgent bool) bool                              // whether there is sending time left today
}

type frame struct {
	b      []byte
	urgent bool
	id     ID // of a piece
}

type partKey struct {
	from Peer
	id   ID
}

type part struct {
	pieces [][]byte
	have   int
	at     time.Time
	bad    int
}

// member is another outpost that was heard on this link.
type member struct {
	heard   time.Time
	asked   time.Time
	retry   time.Time // when to ask it again
	tries   int       // questions without an answer
	missing int       // pieces at the last answer
	stuck   int       // answers since then without progress
	runner  bool
	deaf    bool // only sends
}

// round is one offer and the answers to it.
type round struct {
	items    []Item
	asked    []Peer
	answered map[Peer]bool
	need     map[ID][]bool // pieces that someone lacks
	deadline time.Time
	latest   time.Time
}

type reply struct {
	to   Peer
	ids  []ID
	at   time.Time
	pong []byte // to a test, instead of ids
}

// Link is one end of the exchange. It does nothing by itself: the caller asks
// it what to send, and tells it what was heard.
type Link struct {
	host    Host
	key     []byte
	t       Traits
	self    Peer
	members map[Peer]*member
	parts   map[partKey]*part
	replies []reply
	queue   []frame
	round   *round

	helloAt time.Time // when to introduce this outpost, if that is due
	helloed time.Time
	inquire bool      // the next hello asks others for theirs
	said    int       // introductions so far
	free    time.Time // when the carrier may be used again
	quiet   time.Time // others are probably still sending
	pause   time.Time
	others  map[ID]time.Time // what someone else is passing on, and until when to leave it to them

	loop   func() []Item // what to repeat, if this end only sends
	passes int           // how often it was all sent

	test    *Test // while this end tries out the link
	pinging map[Peer]*pinged
	pongs   time.Time // since when ponged counts
	ponged  int
	called  time.Time // when anyone else last said anything

	Heard   time.Time // when any other outpost was last heard
	Limited bool      // today's sending time is used up
}

func NewLink(h Host, secret [32]byte, t Traits) *Link {
	return &Link{host: h, key: secret[:], t: t, self: h.Self(), members: map[Peer]*member{}, parts: map[partKey]*part{}, others: map[ID]time.Time{}, pinging: map[Peer]*pinged{}, inquire: true}
}

// Reaches lists the trusted outposts heard on this link, and whether news gets
// through to them at present.
func (l *Link) Reaches(now time.Time) map[Peer]bool {
	out := map[Peer]bool{}
	for p, m := range l.members {
		out[p] = m.tries < 2 && !now.Before(m.retry)
	}
	return out
}

// Repeat makes this end only send: all that next gives, over and over, with a
// break after each time. Others can listen without ever answering, and pick up
// what they missed when it comes round again.
func (l *Link) Repeat(next func() []Item, rest time.Duration) {
	l.loop, l.t.Pause = next, rest
}

// Passes says how often everything was sent, for a link that only sends.
func (l *Link) Passes() int { return l.passes }

func (l *Link) repeat(now time.Time) ([]byte, time.Duration) {
	if now.Before(l.quiet) {
		return nil, l.quiet.Sub(now)
	}
	if now.Before(l.pause) {
		return nil, min(idle, l.pause.Sub(now))
	}
	if len(l.queue) == 0 {
		name := append(l.start(hello), oneWay)
		name = append(name, l.host.Hello()...)
		who := frame{b: l.seal(name[:min(len(name), l.t.Size-tagLen)]), urgent: true}
		for _, it := range l.loop() {
			size := l.t.Size - overhead
			of := max(1, (len(it.Data)+size-1)/size)
			if of > mostPieces {
				continue
			}
			for i := range of {
				if len(l.queue)%8 == 0 { // for those who just began to listen
					l.queue = append(l.queue, who)
				}
				l.queue = append(l.queue, frame{b: l.piece1(it, i, of), urgent: it.Urgent})
			}
		}
		if len(l.queue) == 0 {
			l.queue = append(l.queue, who)
		}
	}
	f := l.queue[0]
	if !l.host.Allow(f.urgent) {
		return nil, l.exhausted(now)
	}
	l.Limited = false
	if l.queue = l.queue[1:]; len(l.queue) == 0 {
		l.passes++
		l.pause = now.Add(l.t.Time(len(f.b)) + max(3*time.Second, l.t.Pause))
	}
	return l.send(f.b, now), 0
}

func (l *Link) piece1(it Item, i, of int) []byte {
	size := l.t.Size - overhead
	b := append(l.start(piece), it.ID[:]...)
	b = append(b, byte(i), byte(of))
	return l.seal(append(b, it.Data[i*size:min(len(it.Data), (i+1)*size)]...))
}

func (l *Link) start(kind byte) []byte { return append([]byte{kind}, l.self[:]...) }

func (l *Link) seal(b []byte) []byte {
	m := hmac.New(sha256.New, l.key)
	m.Write(b)
	return append(b, m.Sum(nil)[:tagLen]...)
}

func (l *Link) open(b []byte) (kind byte, from Peer, rest []byte, ok bool) {
	if len(b) < header+tagLen {
		return
	}
	n := len(b) - tagLen
	m := hmac.New(sha256.New, l.key)
	m.Write(b[:n])
	return b[0], Peer(b[1:]), b[header:n], hmac.Equal(b[n:], m.Sum(nil)[:tagLen])
}

// slot is the time that one answer gets.
func (l *Link) slot() time.Duration {
	return l.t.Time(min(l.t.Size, 90))*3/2 + 10*time.Millisecond
}

func random(d time.Duration) time.Duration { return time.Duration(rand.Int64N(int64(d) + 1)) }

func (l *Link) patience() time.Duration {
	if l.t.Direct {
		return max(l.t.Answer, 3*l.t.Time(l.t.Size))
	}
	return max(l.t.Answer, 12*l.t.Time(l.t.Size))
}

// Step returns the next message to send, if it is time for one, or how long to
// wait before asking again.
func (l *Link) Step(now time.Time) ([]byte, time.Duration) {
	if now.Before(l.free) {
		return nil, l.free.Sub(now)
	}
	if l.loop != nil && l.test == nil {
		return l.repeat(now)
	}
	wait := idle
	until := func(t time.Time) { wait = min(wait, max(t.Sub(now), time.Millisecond)) }
	for i, r := range l.replies {
		if now.Before(r.at) {
			until(r.at)
			continue
		}
		l.replies = slices.Delete(l.replies, i, i+1)
		if l.Limited = !l.host.Allow(true); !l.Limited {
			if r.pong != nil {
				return l.send(l.seal(r.pong), now), 0
			}
			return l.send(l.reply(r), now), 0
		}
		break
	}
	if l.t.Quiet && l.test == nil && now.Sub(l.called) > 4*l.patience() {
		return nil, wait // until someone calls
	}
	if now.Before(l.quiet) {
		until(l.quiet)
		return nil, wait
	}
	if now.Before(l.pause) {
		until(l.pause)
		return nil, wait
	}
	if l.helloAt.IsZero() {
		// Say hello less and less often, but never stop: others may come into
		// reach at any time, and two groups may not know of each other.
		most := l.t.Pause
		if len(l.members) > 0 {
			most = max(most, helloAgain)
		}
		if l.said == 0 {
			l.helloAt = now.Add(random(2 * l.slot()))
		} else {
			d := min(most, 12*l.slot()<<min(l.said-1, 12))
			l.helloAt = l.helloed.Add(d + random(d/4))
		}
		l.inquire = l.inquire || len(l.members) == 0
	}
	if !l.helloAt.IsZero() {
		if !now.Before(l.helloAt) {
			return l.introduce(now)
		}
		until(l.helloAt)
	}
	if l.test != nil {
		b, d := l.try(now)
		return b, min(wait, d)
	}
	for len(l.queue) > 0 {
		f := l.queue[0]
		l.queue = l.queue[1:]
		if f.id != (ID{}) && !l.wanted(f.id) {
			continue // it came to them in another way in the meantime
		}
		if !l.host.Allow(f.urgent) {
			return nil, l.exhausted(now)
		}
		l.Limited = false
		return l.send(f.b, now), 0
	}
	if l.round != nil {
		if len(l.round.answered) < len(l.round.asked) && now.Before(l.round.deadline) {
			until(l.round.deadline)
			return nil, wait
		}
		l.settle(now)
		return l.Step(now)
	}
	var ask []Peer
	for p, m := range l.members {
		if m.runner && now.Sub(m.heard) > runnerGone {
			delete(l.members, p)
			continue
		}
		if m.deaf || !l.host.Trusts(p) {
			continue
		}
		if now.Before(m.retry) {
			until(m.retry)
			continue
		}
		ask = append(ask, p)
	}
	if len(ask) == 0 {
		return nil, wait
	}
	slices.SortFunc(ask, func(a, b Peer) int { return l.members[a].asked.Compare(l.members[b].asked) })
	most := min(mostAsked, (l.t.Size-header-tagLen-1)/2/peerLen)
	for id, t := range l.others {
		if !now.Before(t) {
			delete(l.others, id)
		}
	}
	items := l.host.Next(ask, min(batchSize, (l.t.Size-header-tagLen-1-most*peerLen)/idLen), func(id ID) bool { return !l.others[id].IsZero() })
	if len(items) == 0 {
		l.Limited = false
		return nil, wait
	}
	if !l.host.Allow(items[0].Urgent) {
		return nil, l.exhausted(now)
	}
	l.Limited = false
	return l.send(l.offer(items, ask, most, now), now), 0
}

func (l *Link) exhausted(now time.Time) time.Duration {
	l.Limited, l.queue, l.round = true, nil, nil
	l.pause = now.Add(time.Minute)
	return idle
}

// wanted reports whether anyone in reach still lacks something.
func (l *Link) wanted(id ID) bool {
	for p := range l.members {
		if l.host.Trusts(p) && l.host.Lacks(p, id) {
			return true
		}
	}
	return false
}

func (l *Link) introduce(now time.Time) ([]byte, time.Duration) {
	l.helloAt, l.helloed = time.Time{}, now
	l.said++
	if !l.host.Allow(true) {
		return nil, l.exhausted(now)
	}
	flag := byte(0)
	if l.inquire {
		flag = inquiry
	}
	l.inquire = false
	b := append(l.start(hello), flag)
	b = append(b, l.host.Hello()...)
	return l.send(l.seal(b[:min(len(b), l.t.Size-tagLen)]), now), 0
}

func (l *Link) offer(items []Item, ask []Peer, most int, now time.Time) []byte {
	r := &round{items: items, answered: map[Peer]bool{}, need: map[ID][]bool{}}
	for _, p := range ask {
		if len(r.asked) < most && slices.ContainsFunc(items, func(i Item) bool { return l.host.Lacks(p, i.ID) }) {
			r.asked = append(r.asked, p)
			l.members[p].asked = now
		}
	}
	b := append(l.start(offer), byte(len(r.asked)))
	for _, p := range r.asked {
		b = append(b, p[:]...)
	}
	for _, i := range items {
		b = append(b, i.ID[:]...)
	}
	long := l.patience() + time.Duration(len(r.asked))*l.slot()
	r.deadline, r.latest = now.Add(long+random(long/2)), now.Add(6*long)
	l.round = r
	return l.seal(b)
}

// settle ends a round: it queues what somebody lacks, and gives those who did
// not answer some rest.
func (l *Link) settle(now time.Time) {
	r := l.round
	l.round = nil
	for _, p := range r.asked {
		m := l.members[p]
		if r.answered[p] || m == nil {
			continue
		}
		if m.tries++; m.tries%3 == 0 { // out of reach: ask three times, less and less often
			most := l.t.Pause
			if now.Sub(m.heard) < time.Hour { // in reach after all, but a bad link
				most = min(most, 2*time.Minute)
			}
			m.retry = now.Add(min(most, 30*time.Second<<min(m.tries/3-1, 7)))
		}
	}
	for _, it := range r.items {
		need := r.need[it.ID]
		for i, yes := range need {
			if yes {
				l.queue = append(l.queue, frame{l.piece1(it, i, len(need)), it.Urgent, it.ID})
			}
		}
	}
}

// send notes that the carrier is busy, and then has to rest.
func (l *Link) send(b []byte, now time.Time) []byte {
	l.free = now.Add(time.Duration(1+l.t.Rest) * l.t.Time(len(b)))
	return b
}

// Unsent puts back a message that the carrier did not take.
func (l *Link) Unsent(b []byte, now time.Time) {
	l.free = now.Add(min(5*time.Second, 1+l.patience()/4))
	if l.t.Direct { // someone is talking, or this outpost still is
		l.free = now.Add(min(time.Second, l.slot()/4))
	}
	switch b[0] {
	case piece:
		l.queue = slices.Insert(l.queue, 0, frame{b, false, ID(b[header:])})
	case offer:
		l.round = nil // made again
	case hello:
		l.helloAt = l.free
	} // others ask again for an answer
}

// reply says what is missing here. For each ID there is one byte: 255 if
// nothing is, or else the length of the bitmap of pieces that follows it.
func (l *Link) reply(r reply) []byte {
	b := append(l.start(answer), r.to[:]...)
	first := len(b)
	for _, id := range r.ids {
		if len(b)+idLen+1+(mostPieces+7)/8+tagLen > l.t.Size && len(b) > first {
			break // the rest is offered again
		}
		b = append(b, id[:]...)
		p := l.parts[partKey{r.to, id}]
		switch {
		case p != nil && p.bad >= 3 || l.host.Known(id):
			b = append(b, complete)
		case p == nil || p.have == 0:
			b = append(b, 0)
		default:
			bits := make([]byte, (len(p.pieces)+7)/8)
			for i, x := range p.pieces {
				if x != nil {
					bits[i/8] |= 1 << (i % 8)
				}
			}
			b = append(append(b, byte(len(bits))), bits...)
		}
	}
	return l.seal(b)
}

// Hear takes in a message from another outpost, and says from which.
func (l *Link) Hear(b []byte, now time.Time) (from Peer, ok bool) {
	whole := b
	kind, from, b, ok := l.open(b)
	if !ok {
		return from, false
	}
	if from == l.self {
		l.echo(whole)
		return from, false
	}
	l.called = now
	if t := now.Add(l.t.Turn); t.After(l.free) {
		l.free = t
	}
	runner, deaf := false, false
	if kind == hello && len(b) > 0 {
		new := l.members[from] == nil
		deaf = b[0]&oneWay != 0
		if runner = b[0]&carried != 0; runner {
			l.host.Runner(from, b[1:])
		} else {
			l.host.Met(from, b[1:])
		}
		if !deaf && (b[0]&inquiry != 0 || new) && now.Sub(l.helloed) > 5*l.slot() {
			slots := 8
			if runner { // someone is standing there and waiting
				slots = 1
			}
			l.greet(now, false, slots)
		}
	} else if !l.host.Knows(from) && now.Sub(l.helloed) > helloRest {
		l.greet(now, true, 8) // to find out who that is
	}
	switch kind {
	case ping:
		l.pinged(from, b, now)
		l.hold(now, 1)
	case pong:
		l.answeredPing(from, b, now)
	}
	if !l.host.Trusts(from) {
		if kind != hello && kind != pong {
			l.hold(now, l.gap())
		}
		return from, true
	}
	m := l.members[from]
	if m == nil {
		m = &member{}
		l.members[from] = m
		if kind != hello && l.helloed.IsZero() {
			l.greet(now, false, 8)
		}
	}
	l.Heard, m.heard, m.runner = now, now, m.runner || runner
	if kind == hello {
		m.deaf = deaf
	}
	if m.tries > 0 {
		m.tries, m.retry = 0, time.Time{}
	}
	switch kind {
	case offer:
		if l.test != nil {
			l.hold(now, 1) // there is time for that afterwards
			break
		}
		l.offered(from, b, now)
	case answer:
		l.answered(from, m, b, now)
	case piece:
		l.hold(now, l.gap())
		if len(b) >= idLen+3 {
			l.leave(ID(b), now)
			l.piece(partKey{from, ID(b)}, int(b[idLen]), int(b[idLen+1]), b[idLen+2:], now)
		}
	}
	return from, true
}

// leave lets someone else pass something on. If that does not work out, this
// outpost steps in after a while.
func (l *Link) leave(id ID, now time.Time) {
	if len(l.members) > 1 && len(l.others) < 1000 {
		l.others[id] = now.Add(3*l.patience() + random(4*l.patience()))
	}
}

// Greet introduces this outpost again, for example because it trusts others now.
func (l *Link) Greet(now time.Time) {
	l.said = 0 // and soon again, in case it gets lost
	l.greet(now, true, 8)
}

// greet plans an introduction, at a moment that others are unlikely to choose.
func (l *Link) greet(now time.Time, ask bool, slots int) {
	l.inquire = l.inquire || ask
	if at := now.Add(random(time.Duration(slots) * l.slot())); l.helloAt.IsZero() || at.Before(l.helloAt) {
		l.helloAt = at
	}
}

// spread is the time over which outposts that all want to begin spread out.
func (l *Link) spread() time.Duration { return time.Duration(4+3*len(l.members)) * l.slot() }

// gap is how many messages long to wait for the next one of several, even if
// one of them gets lost.
func (l *Link) gap() int { return 2*(1+l.t.Rest) + 1 }

// hold leaves the air to others, who are about to send some more messages.
func (l *Link) hold(now time.Time, messages int) {
	d := time.Duration(messages)*l.t.Time(l.t.Size) + random(l.spread())
	if t := now.Add(d); t.After(l.quiet) {
		l.quiet = t
	}
	if r := l.round; r != nil { // the answers will be late too
		if t := now.Add(l.patience()); t.After(r.deadline) && t.Before(r.latest) {
			r.deadline = t
		}
	}
}

func (l *Link) offered(from Peer, b []byte, now time.Time) {
	if len(b) < 1 || len(b) < 1+int(b[0])*peerLen {
		return
	}
	n := int(b[0])
	turn := n + rand.IntN(4) // after those who were asked
	for i := range n {
		if Peer(b[1+i*peerLen:]) == l.self {
			turn = i
		}
	}
	r := reply{to: from, at: now.Add(time.Duration(turn)*l.slot() + l.slot()/8)}
	for b = b[1+n*peerLen:]; len(b) >= idLen && len(r.ids) < batchSize; b = b[idLen:] {
		r.ids = append(r.ids, ID(b))
		l.host.Has(from, ID(b))
		l.leave(ID(b), now)
	}
	l.replies = slices.DeleteFunc(l.replies, func(x reply) bool { return x.to == from && x.pong == nil })
	if turn >= n && !slices.ContainsFunc(r.ids, func(id ID) bool { return !l.host.Known(id) }) {
		r.ids = nil // nobody asked, and nothing is missing
	}
	if len(r.ids) > 0 && len(l.replies) < 16 {
		l.replies = append(l.replies, r)
	}
	l.hold(now, l.gap())
	if t := now.Add(time.Duration(n+4) * l.slot()); t.After(l.quiet) {
		l.quiet = t
	}
}

func (l *Link) answered(from Peer, m *member, b []byte, now time.Time) {
	if len(b) < peerLen {
		return
	}
	r := l.round
	if Peer(b) != l.self {
		r = nil // but it is good to know what others have
		l.hold(now, l.gap())
	}
	missing, mine := 0, false
	for b = b[peerLen:]; len(b) > idLen; {
		id, n := ID(b), int(b[idLen])
		b = b[idLen+1:]
		if n == complete {
			l.host.Has(from, id)
			mine = true
			continue
		}
		if n > len(b) {
			break
		}
		bits := b[:n]
		b = b[n:]
		if r == nil {
			continue
		}
		k := slices.IndexFunc(r.items, func(i Item) bool { return i.ID == id })
		if k < 0 {
			continue
		}
		mine = true
		size := l.t.Size - overhead
		of := max(1, (len(r.items[k].Data)+size-1)/size)
		if r.need[id] == nil {
			r.need[id] = make([]bool, of)
		}
		for i := range of {
			if i/8 >= len(bits) || bits[i/8]&(1<<(i%8)) == 0 {
				r.need[id][i] = true
				missing++
			}
		}
	}
	if r == nil || !mine || r.answered[from] {
		return
	}
	r.answered[from] = true
	if !slices.Contains(r.asked, from) {
		r.asked = append(r.asked, from)
	}
	if m.missing > 0 && missing >= m.missing {
		if m.stuck++; m.stuck >= tooStuck { // offers get through but nothing else does
			m.retry, m.stuck, missing = now.Add(min(l.t.Pause, 10*time.Minute)), 0, 0
		}
	} else {
		m.stuck = 0
	}
	m.missing = missing
}

func (l *Link) piece(k partKey, i, of int, data []byte, now time.Time) {
	if of < 1 || i >= of || l.host.Known(k.id) {
		return
	}
	p := l.parts[k]
	if p == nil {
		var oldest partKey
		for x, y := range l.parts {
			if now.Sub(y.at) > partsKept || l.host.Known(x.id) {
				delete(l.parts, x)
			} else if o := l.parts[oldest]; o == nil || y.at.Before(o.at) {
				oldest = x
			}
		}
		if len(l.parts) >= mostParts {
			delete(l.parts, oldest)
		}
		p = &part{}
		l.parts[k] = p
	}
	if len(p.pieces) != of {
		p.pieces, p.have = make([][]byte, of), 0
	}
	p.at = now
	if p.pieces[i] != nil {
		return
	}
	p.pieces[i] = slices.Clone(data)
	if p.have++; p.have < of {
		return
	}
	if l.host.Take(k.from, k.id, slices.Concat(p.pieces...)) {
		delete(l.parts, k)
	} else { // ask for all of it again, but not for ever
		p.pieces, p.have, p.bad = nil, 0, p.bad+1
	}
}
