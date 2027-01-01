package load

import (
	"testing"
	"time"
)

func TestCPU(t *testing.T) {
	// Guests, the last two, are part of the first two already.
	busy, all := cpu("cpu  100 10 50 800 30 4 6 0 99 9\ncpu0 1 2 3 4 5\n")
	if busy != 170 || all != 1000 {
		t.Error(busy, all)
	}
	if busy, all = cpu(""); busy+all != 0 {
		t.Error("something from nothing")
	}
	if n := ownCPU("7 (a b) c) S 1 2 3 4 5 6 7 8 9 10 40 2 0"); n != 42 {
		t.Error(n)
	}
	ownCPU("")
}

func TestMemory(t *testing.T) {
	if used, total := memory("MemTotal: 1000 kB\nMemFree: 10 kB\nMemAvailable: 600 kB\n"); used != 400*1024 || total != 1000*1024 {
		t.Error(used, total)
	}
	if used, _ := memory("MemTotal: 1000 kB\nMemFree: 100 kB\nBuffers: 50 kB\nCached: 250 kB\n"); used != 600*1024 {
		t.Error(used)
	}
}

func TestNets(t *testing.T) {
	const dev = "Inter-| Receive | Transmit\n face |bytes packets|bytes\n    lo: 9 0 0 0 0 0 0 0 9 0\n wlan0: 500 1 0 0 0 0 0 0 70 1\n  eth0:0 0 0 0 0 0 0 0 0 0\ndocker0: 5 0 0 0 0 0 0 0 5 0\n"
	n := nets(dev, func(name, what string) bool { return name == "wlan0" || name == "eth0" && what == "device" })
	if len(n) != 1 || n[0] != (net{"wlan0", true, 500, 70}) {
		t.Errorf("%+v", n)
	}
	if n = nets(dev, func(string, string) bool { return false }); len(n) != 2 {
		t.Errorf("in a container: %+v", n)
	}
}

func TestCompare(t *testing.T) {
	at := time.Now()
	a := sample{at: at, busy: 100, own: 10, all: 1000, nets: []net{{"eth0", false, 1000, 5000}}}
	b := sample{at: at.Add(2 * time.Second), busy: 150, own: 20, all: 1200, used: 1, total: 4, nets: []net{{"eth0", false, 5000, 10}, {"usb0", false, 7, 7}}}
	r := compare(a, b)
	if !r.KnowsCPU || r.CPU != 25 || r.OwnCPU != 5 || r.Memory != 25 {
		t.Errorf("%+v", r)
	}
	if r.Nets[0].In != 2000 || r.Nets[0].Out != 0 || r.Nets[1].In != 0 { // one started over, one is new
		t.Errorf("%+v", r.Nets)
	}
	if r = compare(a, a); r.KnowsCPU || r.KnowsNet {
		t.Errorf("no time passed: %+v", r)
	}
}

func TestNow(t *testing.T) {
	var m Meter
	r := m.Now()
	if !r.KnowsCPU || !r.KnowsMemory || r.Own == 0 {
		t.Errorf("%+v", r)
	}
	at := time.Now()
	if m.Now(); time.Since(at) > shortest/2 {
		t.Error("the second reading had to wait")
	}
}
