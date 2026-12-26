package meshcore

import (
	"bytes"
	"fmt"
	"net"
	"testing"
	"time"
)

var usual = Info{KHz: 62.5, SF: 7, CR: 5}

func TestAirtime(t *testing.T) {
	// The usual figure for 50 bytes at SF7, 125 kHz and 4/5 is about 0.1 s.
	if d := (Info{SF: 7, KHz: 125, CR: 5}).Airtime(37); d < 90*time.Millisecond || d > 130*time.Millisecond {
		t.Error(d)
	}
	if a, b := usual.Airtime(165), (Info{SF: 10, KHz: 62.5, CR: 5}).Airtime(165); a < 400*time.Millisecond || a > 900*time.Millisecond || b < 5*a {
		t.Error(a, b)
	}
}

func TestRadio(t *testing.T) {
	air := &Air{Info: Info{Name: "Shed", Model: "Test", MHz: 910.525, KHz: 62.5, SF: 7, CR: 5}}
	named := func(f *fake, name string, secret byte) (*Radio, error) {
		here, there := net.Pipe()
		go f.Serve(there)
		return Start(here, name, [16]byte{secret}, false)
	}
	connect := func(f *fake, secret byte) (*Radio, error) { return named(f, "Outpost", secret) }
	f, g, h := air.Radio(), air.Radio(), air.Radio()
	a, err := connect(f, 5)
	if err != nil {
		t.Fatal(err)
	}
	b, err := connect(g, 5)
	if err != nil {
		t.Fatal(err)
	}
	c, err := connect(h, 6)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Shed" || a.MHz != 910.525 || a.KHz != 62.5 || a.SF != 7 || a.CR != 5 || a.Model != "Test" || a.Channel != 1 {
		t.Errorf("%+v", a.Info)
	}
	long := bytes.Repeat([]byte{0x3e, 0x3c, 0}, 55)
	if err := a.Send(long); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-b.Data():
		if !bytes.Equal(got, long) {
			t.Error("arrived changed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing arrived")
	}
	select {
	case <-c.Data():
		t.Error("another channel heard it")
	default:
	}
	if a.Send(append(long, 1)) == nil {
		t.Error("sent too much at once")
	}
	// Connecting again finds the same channel instead of filling another.
	a.Close()
	if a, err = connect(f, 5); err != nil || a.Channel != 1 {
		t.Fatal(err)
	}
	for i := byte(20); i < 26; i++ {
		x, err := named(f, fmt.Sprint("Channel ", i), i)
		if err != nil {
			t.Fatal(i, err)
		}
		x.Close()
	}
	// With other shared words, it changes its own channel and no other.
	if x, err := connect(f, 30); err != nil || x.Channel != 1 {
		t.Error("should use its own channel again", err)
	}
	if _, err := named(f, "One more", 40); err == nil {
		t.Error("overwrote a channel that is in use")
	}
	b.Close()
	if _, ok := <-b.Data(); ok {
		t.Error("still open")
	}
}
