package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	mrand "math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/carry"
	"openoutpost/internal/link"
	"openoutpost/internal/store"
	"openoutpost/web"

	"github.com/dop251/goja"
)

// handset runs the script for runners' devices, with what a browser offers.
type handset struct {
	t  *testing.T
	vm *goja.Runtime
	to string // the outpost's side of the talk
}

func newHandset(t *testing.T) *handset {
	t.Helper()
	p := &handset{t: t, vm: goja.New()}
	raw := func(v goja.Value) []byte {
		o := v.ToObject(p.vm)
		from, n := o.Get("byteOffset").ToInteger(), o.Get("byteLength").ToInteger()
		return slices.Clone(o.Get("buffer").Export().(goja.ArrayBuffer).Bytes()[from : from+n])
	}
	p.vm.Set("encode", func(s string) goja.Value { return p.bytes([]byte(s)) })
	p.vm.Set("decode", func(v goja.Value) string { return string(raw(v)) })
	latin := func(b []byte) string {
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		return string(r)
	}
	p.vm.Set("btoa", func(s string) string {
		var b []byte
		for _, r := range s {
			b = append(b, byte(r))
		}
		return base64.StdEncoding.EncodeToString(b)
	})
	p.vm.Set("atob", func(s string) string {
		b, _ := base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
		return latin(b)
	})
	p.vm.Set("fill", func(v goja.Value) goja.Value {
		o := v.ToObject(p.vm)
		rand.Read(o.Get("buffer").Export().(goja.ArrayBuffer).Bytes())
		return v
	})
	p.vm.Set("goSha", func(v goja.Value) goja.Value { h := sha256.Sum256(raw(v)); return p.bytes(h[:]) })
	p.run(`var window = this, crypto = { getRandomValues: fill };
		function TextEncoder() {} TextEncoder.prototype.encode = encode;
		function TextDecoder() {} TextDecoder.prototype.decode = decode;`)
	src, err := web.FS.ReadFile("static/carry.js")
	if err != nil {
		t.Fatal(err)
	}
	p.run(string(src))
	return p
}

func (p *handset) bytes(b []byte) goja.Value {
	v, err := p.vm.New(p.vm.Get("Uint8Array"), p.vm.ToValue(p.vm.NewArrayBuffer(slices.Clone(b))))
	if err != nil {
		p.t.Fatal(err)
	}
	return v
}

func (p *handset) run(src string) goja.Value {
	p.t.Helper()
	v, err := p.vm.RunString(src)
	if err != nil {
		p.t.Fatal(err)
	}
	return v
}

func TestPhoneFormats(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	p := newHandset(t)
	for _, n := range []int{0, 1, 55, 56, 63, 64, 65, 500} {
		p.vm.Set("n", n)
		if !p.run(`var x = fill(new Uint8Array(n)); Carry.hex(Carry.sha256(x)) === Carry.hex(goSha(x))`).ToBoolean() {
			t.Error("sha256 is wrong for", n)
		}
	}
	key := a.s.net.id.Key
	p.vm.Set("key", key)
	peer := shortPeer(key)
	p.vm.Set("peer", p.bytes(peer[:]))
	if got := p.run(`Carry.code(key)`).String(); got != carry.Code(key) {
		t.Error("code", got, carry.Code(key))
	}
	if !p.run(`Carry.peerOf(key) === Carry.hex(peer)`).ToBoolean() {
		t.Error("short names differ")
	}
	var long strings.Builder
	for range 3000 {
		long.WriteString([]string{"water ", "Brücke ", "bridge ", "🚲 ", "xq ", "\n\n- **"}[mrand.IntN(6)])
	}
	for _, body := range []string{"x", "Bring **pots** tomorrow", long.String()} {
		rec := store.Record{ID: "abc", Kind: store.Post, Time: 1700000000, Title: "Größe", Body: body}
		s, _ := a.s.net.id.Sign("item", carry.Item{Type: carry.Contribution, Outpost: "Alder", Stamp: 5, Record: &rec})
		for _, by := range []*site{a, b} {
			l := carry.Line{Signed: s}
			if by == b {
				l.Path = []store.Hop{{Key: b.s.net.id.Key, Outpost: "Birch", Time: 9}}
			}
			c, err := carry.Compact(l, by.s.net.id)
			if err != nil {
				t.Fatal(err)
			}
			id := versionID(carry.Contribution, key, "abc", 5)
			p.vm.Set("c", p.bytes(c))
			p.vm.Set("sender", by.s.net.id.Key)
			p.vm.Set("want", s.Data)
			p.vm.Set("sig", s.Sig)
			p.vm.Set("id", p.bytes(id[:]))
			if !p.run(`var l = Carry.expand(c, sender); l.data === want && l.sig === sig && l.key === key && !l.path === (sender === key) && Carry.versionOf(JSON.parse(l.data), l.key) === Carry.hex(id)`).ToBoolean() {
				t.Errorf("unpacked wrongly (%d bytes, passed on: %v)", len(body), by == b)
			}
		}
	}
}

// meet lets the phone exchange news with an outpost for a while, in made-up
// time, on a link that loses messages.
func (p *handset) meet(x *site, loss float64, long time.Duration) {
	p.t.Helper()
	tr := link.Traits{Size: 180, Answer: 3 * time.Second, Pause: 10 * time.Minute, Most: 1800, Direct: true, Quiet: true, Turn: 250 * time.Millisecond,
		Time: func(n int) time.Duration { return 200*time.Millisecond + time.Duration(n)*8*time.Millisecond }}
	l := &linkState{ID: "phone", On: true, Kind: "x/sound", traits: &tr}
	h := x.s.linkHost(l, tr)
	talk := link.NewLink(h, linkSecret("two words", "link messages"), tr)
	p.run(`var talk = new Carry.Exchange({ words: " Two  WORDS", size: 180, time: function (n) { return 200 + 8 * n; }, cargo: cargo, took: function (l) { got.push(l); } })`)
	step, _ := goja.AssertFunction(p.run(`(function (now) { return talk.step(now); })`))
	hear, _ := goja.AssertFunction(p.run(`(function (b, now) { return talk.hear(b, now); })`))
	now := time.Now()
	began := now
	ms := func() goja.Value { return p.vm.ToValue(float64(now.Sub(began).Microseconds())/1000 + 1) }
	var next [2]time.Time
	for now.Before(began.Add(long)) {
		now = now.Add(50 * time.Millisecond)
		if !now.Before(next[0]) {
			v, err := step(goja.Undefined(), ms())
			if err != nil {
				p.t.Fatal(err)
			}
			if !goja.IsNull(v) {
				b := []byte{}
				o := v.ToObject(p.vm)
				b = append(b, o.Get("buffer").Export().(goja.ArrayBuffer).Bytes()...)
				if len(b) > tr.Size {
					p.t.Fatal("too long:", len(b))
				}
				now = now.Add(tr.Time(len(b)))
				if mrand.Float64() >= loss {
					talk.Hear(b, now)
				}
				continue
			}
		}
		if b, _ := talk.Step(now); b != nil {
			now = now.Add(tr.Time(len(b)))
			if mrand.Float64() >= loss {
				if _, err := hear(goja.Undefined(), p.bytes(b), ms()); err != nil {
					p.t.Fatal(err)
				}
			}
		}
	}
	x.s.links.mu.Lock()
	x.s.links.save()
	x.s.links.mu.Unlock()
}

func TestPhoneCarriesNews(t *testing.T) {
	a, b, c := start(t).named("Alder"), start(t).named("Birch"), start(t).named("Cedar")
	b.trust(a) // Alder does not know Birch, and that does not matter
	a.trust(c)
	far := c.add(store.Record{Kind: store.Post, Title: "From Cedar", Body: "By runner, then by sound"})
	a.drop(c.parcel(""))
	var ids []string
	for i, title := range []string{"Boil water", "Ferry", "Lost dog", "Seeds", "Road", "Choir", "Mill", "Wood", "Clinic", "Bees"} {
		kind := store.Post
		if i == 0 {
			kind = store.Bulletin
		}
		ids = append(ids, a.add(store.Record{Kind: kind, Title: title, Body: strings.Repeat(title+" news. ", 5+i*9)}).ID)
	}
	p := newHandset(t)
	p.run(`var got = [], cargo = [];`)
	p.meet(a, 0.2, 20*time.Minute)
	if n := p.run(`got.length`).ToInteger(); n != 11 {
		t.Fatalf("the phone got %d of 11", n)
	}
	if first := p.run(`JSON.parse(got[0].data).record.title`).String(); first != "Boil water" {
		t.Error("the bulletin was not first, but", first)
	}
	if raw := a.s.links.Has; len(raw) != 1 {
		t.Error("the outpost does not know what the phone has", len(raw))
	}
	if n, err := openLinks(a.dir); err != nil || len(n.Has) != 0 {
		t.Error("runners were written down", err)
	}
	// On to the next outpost.
	p.run(`cargo = got.map(function (l) { var d = Carry.from64(l.sender), out = new Uint8Array(32 + l.blob.length); out.set(d); out.set(l.blob, 32); return { id: Carry.versionOf(JSON.parse(l.data), l.key), data: out }; }); got = [];`)
	mine := b.add(store.Record{Kind: store.Post, Title: "Hello from Birch", Body: "Take this along"})
	p.meet(b, 0.2, 25*time.Minute)
	for _, id := range append(ids, far.ID) {
		if !b.knows(id) {
			t.Error("did not arrive:", id)
		}
	}
	if x, _ := b.s.db.Raw(far.ID); x.From == nil || x.From.Key != c.s.net.id.Key || len(x.From.Path) == 0 {
		t.Errorf("lost where it came from: %+v", x.From)
	}
	if p.run(`got.length`).ToInteger() != 1 || !strings.Contains(p.run(`got[0].data`).String(), mine.ID) {
		t.Error("the phone did not get the news from Birch")
	}
	if n := p.run(`talk.given`).ToInteger(); n != 11 {
		t.Errorf("the phone says it handed over %d of 11", n)
	}
	// An outpost that trusts nobody takes nothing, however often it is offered.
	d := start(t).named("Dell")
	p.meet(d, 0, 10*time.Minute)
	if d.knows(ids[1]) || d.knows(mine.ID) {
		t.Error("took news from an outpost it does not trust")
	}
}
