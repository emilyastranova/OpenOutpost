package server

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"openoutpost/internal/link"
)

// Trying out a link before news goes over it.

const testTime = 10 * time.Minute

var errTested = errors.New("the test is over")

// linkTest is what a test has shown so far, for the operator.
type linkTest struct {
	At      int64
	Sent    int
	Echo    bool
	Done    bool
	Heard   []testPeer
	Seconds string // that one long message takes
}

type testPeer struct {
	Key          string
	Name         string
	There, Back  int // of the messages sent, as a share of 100
	Trip         string
	Good, Usable bool
	Long         bool   // long messages get through too
	Post         string // how long a post of some lines takes
}

// noteTest writes down the state of a test for the page.
func (s *Server) noteTest(l *linkState, h *linkHost, x *link.Test, t link.Traits, done bool) {
	v := &linkTest{At: time.Now().Unix(), Sent: x.Sent[0] + x.Sent[1], Echo: x.Echo > 0, Done: done, Seconds: roughly(t.Time(t.Size))}
	for p, r := range x.Peers {
		sent := max(v.Sent, 1)
		if !x.Done && sent > 1 {
			sent-- // the last one may still be on its way
		}
		got := r.Back[0] + r.Back[1]
		q := testPeer{Key: h.keys[p], There: min(100, 100*r.There/sent), Back: min(100, 100*got/max(1, r.There)), Long: r.Back[1] > 0 || x.Sent[1] < 2}
		share := float64(got) / float64(sent) // there and back
		q.Good, q.Usable = share >= 0.8 && q.Long, share >= 0.3 && q.Long
		if trip := r.Trip[1]; trip > 0 {
			q.Trip = roughly(trip)
		} else {
			q.Trip = roughly(r.Trip[0])
		}
		// A post of 60 words has about 450 bytes when packed. It is offered,
		// asked for, sent, offered again and confirmed.
		size := t.Size - 17
		pieces := (450 + size - 1) / size
		air := time.Duration(pieces)*t.Time(t.Size) + 4*t.Time(60)
		q.Post = roughly(time.Duration(float64(time.Duration(1+t.Rest)*air) / max(0.1, share)))
		v.Heard = append(v.Heard, q)
	}
	slices.SortFunc(v.Heard, func(a, b testPeer) int { return cmp.Compare(a.Key, b.Key) })
	for i := range v.Heard {
		if v.Heard[i].Name = s.net.get(v.Heard[i].Key).Name; v.Heard[i].Name == "" {
			v.Heard[i].Name = "An outpost that has not said its name yet"
		}
	}
	s.links.mu.Lock()
	l.test = v
	s.links.mu.Unlock()
}

// roughly writes a duration as people say it.
func roughly(d time.Duration) string {
	switch {
	case d < 950*time.Millisecond:
		return fmt.Sprintf("%.1f seconds", max(0.1, d.Seconds()))
	case d < 10*time.Second:
		return plural(int(d.Seconds()+0.5), "second")
	case d < 100*time.Second:
		return fmt.Sprintf("%d seconds", int(d.Seconds()/5+0.5)*5)
	}
	return plural(int(d.Minutes()+0.5), "minute")
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprint(n, " ", what, "s")
}
