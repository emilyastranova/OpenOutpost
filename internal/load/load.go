// Package load finds out how busy the computer is. It only works while someone
// looks, so an idle outpost spends nothing on it.
package load

import (
	"sync"
	"time"
)

// sample is what the system counts, mostly since it started.
type sample struct {
	at             time.Time
	busy, own, all uint64 // time of the processor: in use, for this program, and in total
	used, total    int64  // memory
	mine           int64  // memory of this program
	nets           []net
}

type net struct {
	name    string
	wifi    bool
	in, out uint64
}

// Net is a network connection, in bytes per second and in total.
type Net struct {
	Name          string
	WiFi          bool
	In, Out       int64
	AllIn, AllOut int64
}

// Reading is how busy the computer is. What the system does not say is unknown.
type Reading struct {
	KnowsCPU, KnowsMemory, KnowsNet bool
	CPU, OwnCPU                     int // percent of all cores
	Used, Total, Own                int64
	Memory                          int // percent
	Nets                            []Net
}

// Meter compares what the system counts now with a moment ago.
type Meter struct {
	mu   sync.Mutex
	was  sample
	last Reading
}

const (
	shortest = time.Second // over less than this, the numbers jump about
	longest  = 20 * time.Second
)

// Now measures. The first time, and after a pause, it takes a second. People
// who look at the same time share one reading.
func (m *Meter) Now() Reading {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := take()
	since := now.at.Sub(m.was.at)
	if m.was.at.IsZero() || since > longest {
		m.was = now
		time.Sleep(shortest)
		now = take()
	} else if since < shortest {
		return m.last
	}
	m.last, m.was = compare(m.was, now), now
	return m.last
}

// Memory reports how much of the memory is in use, in percent. It is quick.
func Memory() (percent int, ok bool) {
	x := take()
	return part(uint64(x.used), uint64(x.total)), x.total > 0
}

func part(a, all uint64) int {
	if all == 0 {
		return 0
	}
	return int(min(100, (200*a/all+1)/2))
}

// less subtracts, and a counter that started over gives nothing.
func less(a, b uint64) uint64 {
	if a < b {
		return 0
	}
	return a - b
}

func compare(a, b sample) Reading {
	r := Reading{Used: b.used, Total: b.total, Own: b.mine, KnowsMemory: b.total > 0, Memory: part(uint64(b.used), uint64(b.total))}
	if all := less(b.all, a.all); all > 0 {
		r.KnowsCPU, r.CPU, r.OwnCPU = true, part(less(b.busy, a.busy), all), part(less(b.own, a.own), all)
	}
	s := b.at.Sub(a.at).Seconds()
	if s <= 0 {
		return r
	}
	for _, n := range b.nets {
		x := Net{Name: n.name, WiFi: n.wifi, AllIn: int64(n.in), AllOut: int64(n.out)}
		for _, o := range a.nets {
			if o.name == n.name {
				x.In, x.Out = int64(float64(less(n.in, o.in))/s), int64(float64(less(n.out, o.out))/s)
			}
		}
		r.Nets = append(r.Nets, x)
	}
	r.KnowsNet = len(r.Nets) > 0
	return r
}
