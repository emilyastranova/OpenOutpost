package server

import (
	"fmt"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openoutpost/internal/carry"
	"openoutpost/internal/line"
	"openoutpost/internal/link"
	"openoutpost/internal/meshcore"
	"openoutpost/internal/store"
)

var (
	slow   = link.Traits{Size: 165, Rest: 2, Answer: 15 * time.Second, Pause: time.Hour, Most: 1800, Time: meshcore.Info{KHz: 62.5, SF: 7, CR: 5}.Airtime}
	slower = link.Traits{Size: 200, Answer: 5 * time.Second, Pause: 20 * time.Minute, Most: 1800, Time: func(n int) time.Duration { return time.Duration(n) * 33 * time.Millisecond }}
	fast   = link.Traits{Size: 1000, Answer: 5 * time.Second, Pause: 5 * time.Minute, Most: 200 << 10, Fast: true, Time: func(n int) time.Duration { return time.Duration(n) * 87 * time.Microsecond }}
)

// rope is a pretend link between two or more outposts, in made-up time.
type rope struct {
	tr     link.Traits
	loss   float64
	cut    bool // nothing gets through, and nobody is told
	ends   []*ropeEnd
	air    []inAir
	sent   int // besides introductions
	pieces int
	bytes  int
}

type ropeEnd struct {
	x    *site
	h    *linkHost
	talk *link.Link
	next time.Time
}

type inAir struct {
	at   time.Time
	from int
	b    []byte
}

var ropes atomic.Int32

func tie(tr link.Traits, loss float64, sites ...*site) *rope {
	r := &rope{tr: tr, loss: loss}
	for _, x := range sites {
		l := &linkState{ID: fmt.Sprint("rope", ropes.Add(1)), On: true, Kind: "serial", traits: &r.tr}
		x.s.links.mu.Lock()
		x.s.links.List = append(x.s.links.List, l)
		x.s.links.mu.Unlock()
		h := x.s.linkHost(l, tr)
		r.ends = append(r.ends, &ropeEnd{x: x, h: h, talk: link.NewLink(h, linkSecret("", "link messages"), tr)})
	}
	return r
}

// untie takes a link away, as when the operator removes it.
func (r *rope) untie() {
	for _, e := range r.ends {
		l := e.x.s.links
		l.mu.Lock()
		l.List = slices.DeleteFunc(l.List, func(x *linkState) bool { return x == e.h.l })
		l.mu.Unlock()
	}
}

var ropeTime = time.Now()

// talk lets links run at the same time, until all is done or time is up.
func talk(long time.Duration, done func() bool, all ...*rope) time.Duration {
	now := ropeTime
	begin, end := now, now.Add(long)
	for now.Before(end) && (done == nil || !done()) {
		soon := end
		for _, r := range all {
			var rest []inAir
			for _, f := range r.air {
				if f.at.After(now) {
					rest = append(rest, f)
					continue
				}
				for i, e := range r.ends {
					if i != f.from && !r.cut && rand.Float64() >= r.loss {
						e.talk.Hear(f.b, now)
						e.next = now
					}
				}
			}
			r.air = rest
			for i, e := range r.ends {
				if !e.next.After(now) {
					b, wait := e.talk.Step(now)
					if b != nil {
						if b[0] != 4 { // introductions never stop
							r.sent++
						}
						if b[0] == 3 {
							r.pieces++
						}
						r.bytes += len(b)
						r.air = append(r.air, inAir{now.Add(r.tr.Time(len(b))), i, b})
						wait = r.tr.Time(len(b))
					}
					e.next = now.Add(max(wait, time.Millisecond))
					l := e.x.s.links
					l.mu.Lock()
					e.h.l.reaches, e.h.l.limited = map[string]bool{}, e.talk.Limited
					for p, ok := range e.talk.Reaches(now) {
						e.h.l.reaches[e.h.keys[p]] = ok
					}
					l.mu.Unlock()
				}
				if e.next.Before(soon) {
					soon = e.next
				}
			}
			for _, f := range r.air {
				if f.at.Before(soon) {
					soon = f.at
				}
			}
		}
		now = soon
	}
	ropeTime = now
	return now.Sub(begin)
}

func (x *site) queue(peer *site, t link.Traits) []queued {
	return x.s.linkQueue(peer.s.net.id.Key, t, nil, 50, nil)
}

// overLink lets two outposts talk over a link of their own for a while.
// It returns how many pieces of news were sent.
func overLink(t *testing.T, a, b *site, tr link.Traits, loss float64, long time.Duration) int {
	t.Helper()
	r := tie(tr, loss, a, b)
	defer r.untie()
	talk(long, nil, r)
	return r.pieces
}

func (x *site) knows(id string) bool { _, ok := x.s.db.Raw(id); return ok }

func titles(l []queued) string {
	var b strings.Builder
	for _, q := range l {
		fmt.Fprintf(&b, "%s|%s;", q.Title, q.Wait)
	}
	return b.String()
}

func TestLinkNews(t *testing.T) {
	a, b, c := start(t).named("Alder"), start(t).named("Birch"), start(t).named("Cedar")
	a.trust(b)
	b.trust(a)
	a.trust(c)
	far := c.add(store.Record{Kind: store.Post, Title: "From Cedar", Body: "By runner, then by radio"})
	a.drop(c.parcel(""))

	dee := a.join("Dee")
	_, m := dee.post(map[string]string{"title": "Spare seedlings", "body": "Bring **pots**"})
	post := m["id"].(string)
	a.add(store.Record{Kind: store.Reply, Parent: post, Body: "Two for me"})
	a.add(store.Record{Kind: store.Page, Title: "A page", Body: "Stays for the runner"})
	var words strings.Builder
	for range 900 {
		fmt.Fprintf(&words, "%x ", rand.Uint32())
	}
	long := a.add(store.Record{Kind: store.Post, Title: "A long story", Body: words.String()})
	a.add(store.Record{Kind: store.Reply, Parent: long.ID, Body: "What a story"})
	pic, _ := a.s.db.Add(store.Record{Kind: store.Post, Time: time.Now().Unix(), Title: "Ridge view", Images: []store.Image{{ID: strings.Repeat("ab", 10), Caption: "The ridge", Width: 10, Height: 10, Bytes: 5}}})
	clock := a.s.db.Now
	a.s.db.Now = func() time.Time { return time.Now().AddDate(0, 0, -40) }
	old := a.add(store.Record{Kind: store.Post, Title: "Ancient", Body: "x"})
	a.s.db.Now = clock
	a.add(store.Record{Kind: store.Bulletin, Title: "Boil water", Body: "Until Friday"})

	q := a.queue(b, slow)
	if len(q) == 0 || q[0].Title != "Boil water" || !q[0].Urgent {
		t.Error("official news is not first:", titles(q))
	}
	if s := titles(q); !strings.Contains(s, "A long story|it is too long") || !strings.Contains(s, "What a story|the post it answers") || strings.Contains(s, "A page") {
		t.Error(s)
	}
	mine := b.add(store.Record{Kind: store.Post, Title: "Hello from Birch", Body: "Can you read this?"})

	t.Logf("%d pieces", overLink(t, a, b, slow, 0.3, 3*time.Hour))
	page := b.get("/board/" + post)
	has(t, page, "Spare seedlings", "<strong>pots</strong>", "Two for me", "Alder")
	has(t, b.get("/"), "Boil water")
	has(t, b.get("/board/"+far.ID), "From Cedar", "Cedar")
	has(t, b.get("/board/"+pic.ID), "It has not arrived yet", "The ridge")
	hasNot(t, b.get("/board/"+pic.ID), "<img src=\"/images/")
	has(t, a.get("/board/"+mine.ID), "Can you read this?")
	board := b.get("/board")
	hasNot(t, board, "A long story", "Ancient")
	if x, _ := b.s.db.Raw(far.ID); x.From == nil || x.From.Key != c.s.net.id.Key || len(x.From.Path) != 1 || x.From.Path[0].Outpost != "Alder" {
		t.Errorf("lost where it came from: %+v", x.From)
	}
	for _, q := range a.queue(b, slow) {
		if q.Wait == "" {
			t.Error("still to be sent:", q.Title)
		}
	}
	if n := overLink(t, a, b, slow, 0, time.Hour); n > 0 {
		t.Error("talks when there is nothing to say:", n)
	}

	// Changes and removals follow. Birch answers, and keeps its own words.
	dee.form("/board/"+post+"/edit", "title", "Spare seedlings", "body", "All gone, sorry")
	b.add(store.Record{Kind: store.Reply, Parent: post, Body: "Thank you anyway"})
	if err := a.s.db.Moderate(far.ID, store.Hide); err != nil {
		t.Fatal(err)
	}
	if err := a.s.db.Moderate(pic.ID, store.Remove); err != nil {
		t.Fatal(err)
	}
	overLink(t, a, b, slow, 0.3, 3*time.Hour)
	has(t, b.get("/board/"+post), "All gone, sorry", "Thank you anyway")
	has(t, a.get("/board/"+post), "All gone, sorry", "Thank you anyway")
	if it, ok := b.s.db.Raw(pic.ID); ok && !it.Hidden {
		t.Error("a removed post is still there")
	}
	has(t, b.get("/board/"+far.ID), "From Cedar") // not Alder's to take back

	// The runner brings the rest, and what came by radio is not taken twice.
	rc, _ := b.drop(a.parcel("pictures=1"))
	if rc.Refused > 0 || rc.Added < 3 {
		t.Errorf("%+v", rc)
	}
	has(t, b.get("/board"), "A long story", "Ancient")
	b.get("/board/" + old.ID)
	// Once Alder hears of it, nothing is left for the radio.
	a.drop(b.parcel(""))
	for _, q := range slices.Concat(a.queue(b, slow), b.queue(a, slow)) {
		t.Error("still waiting:", q.Title, q.Wait)
	}
}

func TestLinkTrust(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	a.trust(b)
	b.trust(a)
	p := a.add(store.Record{Kind: store.Post, Title: "Forged", Body: "x"})
	r := tie(slow, 0, a, b)
	h, g := r.ends[0].h, r.ends[1].h
	h.l.Minutes = 60
	alder, birch := h.Self(), g.Self()
	list := h.Next([]link.Peer{birch}, 8, nil)
	if len(list) != 1 {
		t.Fatal(list)
	}
	bad := slices.Clone(list[0].Data)
	bad[20] ^= 1
	if g.Take(alder, list[0].ID, bad) || g.Take(alder, link.ID{1}, list[0].Data) {
		t.Error("took something damaged")
	}
	b.s.net.change(func() { b.s.net.find(a.s.net.id.Key, "").Trust = blocked })
	g.Take(alder, list[0].ID, list[0].Data)
	if _, ok := b.s.db.Raw(p.ID); ok {
		t.Error("took news from a blocked outpost")
	}
	// An exhausted day stays quiet, and the next one starts again.
	h.l.Minutes = 10
	h.l.today()
	h.l.Used = 9 * time.Minute
	if h.Allow(false) || !h.Allow(true) {
		t.Error("nothing is kept for official news")
	}
	h.l.Used = 10 * time.Minute
	if h.Allow(true) {
		t.Error("goes over the limit")
	}
	h.l.Minutes = 0
	if !h.Allow(false) {
		t.Error("there should be no limit")
	}
	h.l.Minutes, h.l.Day = 10, "2001-01-01"
	if !h.Allow(false) {
		t.Error("a new day does not start again")
	}
}

// Outposts that never met find each other. Nothing goes over before both
// operators trust the other one, and then it goes at once.
func TestLinkStrangers(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	p := a.add(store.Record{Kind: store.Post, Title: "Hello", Body: "Anyone there?"})
	r := tie(slow, 0.2, a, b)
	talk(time.Hour, nil, r)
	if b.knows(p.ID) {
		t.Fatal("took news from a stranger")
	}
	b.login()
	has(t, b.get("/operator/links"), "Alder", "Not confirmed", a.s.ownCode())
	b.form("/operator/outposts", "do", "trust", "code", a.s.ownCode())
	for _, e := range r.ends {
		e.talk.Greet(ropeTime)
	}
	talk(time.Hour, nil, r)
	if b.knows(p.ID) {
		t.Fatal("Alder does not trust Birch yet, so it should not talk to it")
	}
	a.trust(b)
	r.ends[0].talk.Greet(ropeTime)
	if took := talk(time.Hour, func() bool { return b.knows(p.ID) }, r); took > 10*time.Minute {
		t.Error("too slow to start:", took)
	}
	// Nobody can use another's name to rename or replace an outpost.
	h := r.ends[1].h
	h.Met(shortPeer(a.s.net.id.Key), append(carry.Raw(a.s.net.id.Key), "Impostor"...))
	h.Met(link.Peer{1, 2, 3, 4}, append(carry.Raw(a.s.net.id.Key), "Impostor"...))
	if x := b.s.net.get(a.s.net.id.Key); x.Name != "Alder" || h.keys[link.Peer{1, 2, 3, 4}] != "" {
		t.Error("took a false introduction")
	}
}

// What people really have: a cable and two radios between two outposts, a
// serial line from one of them to a third, and all of it failing now and then.
func TestLinksMixed(t *testing.T) {
	a, b, c := start(t).named("Alder"), start(t).named("Birch"), start(t).named("Cedar")
	for _, x := range [][2]*site{{a, b}, {b, c}} {
		x[0].trust(x[1])
		x[1].trust(x[0])
	}
	radio, mesh, cable, tty := tie(slower, 0.3, a, b), tie(slow, 0.3, a, b), tie(fast, 0.05, a, b), tie(fast, 0.05, b, c)
	all := []*rope{radio, mesh, cable, tty}
	n := 0
	news := func(x *site) string {
		n++
		return x.add(store.Record{Kind: store.Post, Title: fmt.Sprint("News ", n), Body: strings.Repeat("Some words. ", 40)}).ID
	}
	arrives := func(what string, long time.Duration, from *site) {
		t.Helper()
		var ids []string
		for range 4 {
			ids = append(ids, news(from))
		}
		before := [4]int{}
		for i, r := range all {
			before[i] = r.bytes
		}
		done := func() bool {
			for _, id := range ids {
				if !a.knows(id) || !b.knows(id) || !c.knows(id) {
					return false
				}
			}
			return true
		}
		took := talk(long, done, all...)
		if !done() {
			t.Errorf("%s: did not arrive everywhere", what)
		}
		for i, r := range all {
			before[i] = r.bytes - before[i]
		}
		t.Logf("%s: %v, bytes over radio, mesh, cable, tty: %v", what, took.Round(time.Second), before)
	}
	talk(5*time.Minute, nil, all...) // find each other
	was := radio.bytes + mesh.bytes
	arrives("all well", 10*time.Minute, a)
	if radio.bytes+mesh.bytes > was+300 {
		t.Error("the radios repeat what the cable brings")
	}
	cable.cut = true
	arrives("cable cut", 2*time.Hour, a)
	arrives("cable still cut, other way", 2*time.Hour, c)
	mesh.cut = true
	arrives("only the slowest radio left", 6*time.Hour, a)
	radio.cut = true
	lost := news(a)
	talk(3*time.Hour, nil, all...)
	if b.knows(lost) {
		t.Error("arrived without a link")
	}
	mesh.cut, tty.cut = false, true
	talk(12*time.Hour, func() bool { return b.knows(lost) }, all...) // it calls only once an hour by now
	if !b.knows(lost) || c.knows(lost) {
		t.Error("should be at Birch and wait there")
	}
	cable.cut, tty.cut = false, false
	if talk(2*time.Hour, func() bool { return c.knows(lost) }, all...); !c.knows(lost) {
		t.Error("did not go on when the line was back")
	}
	arrives("back again", time.Hour, c)
	// Everyone has everything once, and the links fall silent.
	talk(3*time.Hour, nil, all...)
	quiet := 0
	for _, r := range all {
		quiet -= r.sent
	}
	talk(6*time.Hour, nil, all...)
	for _, r := range all {
		quiet += r.sent
	}
	if quiet > 20 {
		t.Error("talks when there is nothing to say:", quiet)
	}
}

// Four outposts share one radio channel.
func TestLinkGroup(t *testing.T) {
	var all []*site
	for _, n := range []string{"Alder", "Birch", "Cedar", "Dogwood"} {
		all = append(all, start(t).named(n))
	}
	for _, x := range all {
		for _, y := range all {
			if x != y {
				x.trust(y)
			}
		}
	}
	r := tie(slow, 0.2, all...)
	var ids []string
	for _, x := range all {
		for i := range 2 {
			ids = append(ids, x.add(store.Record{Kind: store.Post, Title: fmt.Sprint("Post ", i), Body: "From here"}).ID)
		}
	}
	done := func() bool {
		for _, x := range all {
			for _, id := range ids {
				if !x.knows(id) {
					return false
				}
			}
		}
		return true
	}
	took := talk(6*time.Hour, done, r)
	t.Logf("%v, %d messages", took.Round(time.Second), r.sent)
	if !done() {
		t.Error("not everyone has everything")
	}
}

// A fast link takes library pages, places and long and old things too, and news
// goes on from one link to the next, but not back or around in circles.
func TestLinksJoin(t *testing.T) {
	a, b, c := start(t).named("Alder"), start(t).named("Birch"), start(t).named("Cedar")
	for _, x := range [][2]*site{{a, b}, {b, c}, {a, c}} {
		x[0].trust(x[1])
		x[1].trust(x[0])
	}
	anna := a.join("Anna")
	anna.form("/community", "collection", "1", "title", "Recipes")
	col := a.page("Recipes")
	anna.form("/community", "title", "Soup", "body", strings.Repeat("Potatoes and time. ", 3000), "parent", col)
	post := a.add(store.Record{Kind: store.Post, Title: "Hello", Body: "From Alder"})
	for _, q := range a.queue(b, slow) {
		if q.id != post.ID {
			t.Error("too much for a slow link:", q.Title)
		}
	}
	n := overLink(t, a, b, fast, 0.2, 10*time.Minute)
	t.Logf("%d pieces", n)
	has(t, b.get("/community/"+col), "Recipes", "Soup", "1 page")
	overLink(t, b, c, fast, 0.2, 10*time.Minute)
	has(t, c.get("/community/"+col), "Soup")
	has(t, c.get("/board/"+post.ID), "From Alder", "Alder")
	for _, q := range slices.Concat(b.queue(a, fast), c.queue(b, fast), c.queue(a, fast)) {
		t.Error("goes back:", q.Title)
	}
	// Alder does not know yet that Cedar has it all. One round of questions
	// settles that, without sending the texts again.
	if n := overLink(t, a, c, fast, 0, time.Minute); n > 0 {
		t.Error("sent again what was there:", n)
	}
}

// The whole way: operator page, connection, radio, and back.
func TestLinksPage(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	if a.form("/operator/links", "do", "on", "kind", "serial"); len(a.s.links.List) > 0 {
		t.Error("anyone can add a link")
	}
	a.login()
	b.login()
	a.trust(b)
	b.trust(a)
	has(t, a.get("/operator/links"), "MeshCore radio", "Serial line")
	has(t, a.get("/operator/links?add=meshcore"), "Let repeaters pass it on", "Shared words")
	has(t, a.get("/operator/links?add=serial"), "115200 bits a second")
	air := &meshcore.Air{Speed: 1, Info: meshcore.Info{Name: "Shed", MHz: 910.525, KHz: 500, SF: 5, CR: 5}}
	cable := &line.Cable{Noise: 0.0001}
	ends := 0
	listen := func(serve func(net.Conn)) string {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				serve(c)
			}
		}()
		return l.Addr().String()
	}
	radio := func() string {
		r := air.Radio()
		return listen(func(c net.Conn) { r.Serve(c) })
	}
	wire := func() string {
		i := ends
		ends++
		return listen(func(c net.Conn) { cable.Serve(i, c) })
	}
	birch := b.s.net.id.Key
	for _, bad := range [][]string{
		{"kind", "meshcore", "minutes", "10"},
		{"kind", "meshcore", "set-device", "x", "minutes", "9999"}, {"kind", "serial", "set-device", "x", "set-speed", "7", "minutes", "0"},
	} {
		if code, _ := a.form("/operator/links", append(bad, "do", "on")...); code != 400 {
			t.Error("accepted", bad)
		}
	}
	wait := func(x *site, id string) {
		t.Helper()
		for end := time.Now().Add(45 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if _, ok := x.s.db.Raw(id); ok {
				return
			}
			if time.Now().After(end) {
				t.Fatal("it never arrived")
			}
		}
	}
	p := a.add(store.Record{Kind: store.Post, Title: "Over the air", Body: "Hello"})
	a.form("/operator/links", "do", "on", "kind", "meshcore", "set-device", radio(), "minutes", "10")
	b.form("/operator/links", "do", "on", "kind", "meshcore", "set-device", radio(), "minutes", "10")
	wait(b, p.ID)
	has(t, b.get("/operator/links"), "MeshCore radio", "Alder", "In reach", "Shed", "910.525", "1 item", "This link is slow")
	a.form("/operator/links", "do", "off", "id", a.s.links.List[0].ID)
	has(t, a.get("/operator/links"), "turned off")

	// A second link, of another kind, to the same outpost.
	page := a.add(store.Record{Kind: store.Page, Title: "By cable", Body: strings.Repeat("Long. ", 2000)})
	port := wire()
	a.form("/operator/links", "do", "on", "kind", "serial", "set-device", port, "set-speed", "115200", "minutes", "0")
	b.form("/operator/links", "do", "on", "kind", "serial", "set-device", wire(), "set-speed", "115200", "minutes", "0")
	wait(b, page.ID)
	has(t, b.get("/operator/links"), "MeshCore radio</h2>", "Serial line</h2>")
	if code, _ := a.form("/operator/links", "do", "on", "kind", "meshcore", "set-device", port, "minutes", "10"); code != 400 {
		t.Error("two links on one port")
	}
	a.form("/operator/links", "do", "remove", "id", a.s.links.List[0].ID)
	if len(a.s.links.List) != 1 || a.s.links.List[0].Kind != "serial" {
		t.Error("removed the wrong link")
	}

	// It says what is wrong, and remembers the links after a restart.
	a.form("/operator/links", "do", "on", "id", a.s.links.List[0].ID, "set-device", "/dev/no-such-port", "set-speed", "9600", "minutes", "0")
	for end := time.Now().Add(5 * time.Second); !strings.Contains(a.get("/operator/links"), "There is nothing at /dev/no-such-port"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no explanation")
		}
	}
	if s := linkProblem("127.0.0.1:1", func() error { _, err := net.Dial("tcp", "127.0.0.1:1"); return err }()); !strings.HasPrefix(s, "Nothing answers at 127.0.0.1:1") {
		t.Error(s)
	}
	n, err := openLinks(a.dir)
	if err != nil || len(n.List) != 1 || n.List[0].Set["speed"] != "9600" || len(n.Has[birch]) == 0 {
		t.Errorf("%v %+v", err, n)
	}
}
