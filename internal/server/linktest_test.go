package server

import (
	"net"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/line"
	"openoutpost/internal/link"
	"openoutpost/internal/store"
)

func TestTryLink(t *testing.T) {
	for _, tr := range []link.Traits{slow, slower, fast} {
		for _, loss := range []float64{0, 0.15, 0.5} {
			a, b := start(t).named("Alder"), start(t).named("Birch")
			a.trust(b)
			b.trust(a)
			p := a.add(store.Record{Kind: store.Post, Title: "News", Body: "Has to wait"})
			r := tie(tr, loss, a, b)
			x := r.ends[0].talk
			x.Try(ropeTime)
			talk(8*time.Hour, func() bool { return x.Testing().Done }, r)
			v := x.Testing()
			peer := v.Peers[shortPeer(b.s.net.id.Key)]
			if !v.Done || peer == nil || v.Sent[0]+v.Sent[1] < link.Rounds {
				t.Fatalf("size %d, loss %.2f: the test did not finish: %+v, other side %+v, rope sent %d", tr.Size, loss, v, r.ends[1].talk, r.sent)
			}
			back := peer.Back[0] + peer.Back[1]
			if loss == 0 && (back != link.Rounds || peer.There != link.Rounds || peer.Trip[1] <= 0) {
				t.Errorf("loss %.2f: wrong result: %+v", loss, peer)
			}
			if b.knows(p.ID) {
				t.Error("news went over a link that was only being tested")
			}
			a.s.noteTest(r.ends[0].h.l, r.ends[0].h, v, tr, true)
			if q := r.ends[0].h.l.test.Heard[0]; q.Name != "Birch" || loss == 0 && !q.Good {
				t.Errorf("loss %.2f: %+v", loss, q)
			}
			x.EndTry()
			talk(6*time.Hour, func() bool { return b.knows(p.ID) }, r)
			if !b.knows(p.ID) {
				t.Errorf("loss %.2f: no news after the test", loss)
			}
			r.untie()
		}
	}
}

func TestTryLinkNobody(t *testing.T) {
	a := start(t).named("Alder")
	r := tie(slow, 0, a)
	x := r.ends[0].talk
	x.Try(ropeTime)
	talk(10*time.Minute, nil, r)
	if v := x.Testing(); v.Done || len(v.Peers) > 0 || v.Sent[0]+v.Sent[1] < 5 {
		t.Errorf("%+v", v)
	}
}

// The same from the operator's page, over a real connection.
func TestTryLinkPage(t *testing.T) {
	cable := &line.Cable{}
	var at [2]string
	for i := range at {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		at[i] = l.Addr().String()
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go cable.Serve(i, c)
			}
		}()
	}
	a, b := start(t).named("Alder"), start(t).named("Birch")
	for i, x := range []*site{b, a} {
		x.login()
		do := []string{"on", "test"}[i]
		if st, page := x.form("/operator/links", "kind", "serial", "minutes", "0", "do", do, "set-device", at[i], "set-speed", "115200"); st != 200 {
			t.Fatal(st, page)
		}
		defer x.s.stopLinks(x.s.links.List...)
	}
	var page string
	for range 300 {
		if page = a.get("/operator/links"); strings.Contains(page, "The test is done") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	has(t, page, "The test is done", "Birch", "Works well", "Ready to use", "This is only a test", "Start using it", "Not confirmed")
	id := a.s.links.List[0].ID
	if a.s.links.List[0].On {
		t.Error("the test turned the link on")
	}
	a.form("/operator/links", "id", id, "do", "off")
	has(t, a.get("/operator/links"), "Last tested", "This link is turned off", "Works well")
	a.form("/operator/links", "id", id, "do", "start")
	time.Sleep(100 * time.Millisecond)
	if page = a.get("/operator/links"); strings.Contains(page, "This is only a test") || !strings.Contains(page, "Turn off") {
		t.Error("the link was not started")
	}
}
