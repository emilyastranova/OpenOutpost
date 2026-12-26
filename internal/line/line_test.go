package line

import (
	"bytes"
	"math/rand/v2"
	"net"
	"testing"
	"time"

	"openoutpost/internal/serial"
)

func TestLine(t *testing.T) {
	a, b := net.Pipe()
	x, y := Start(a, 9600), Start(b, 9600)
	for range 200 {
		m := make([]byte, 1+rand.IntN(large))
		for i := range m {
			m[i] = byte(rand.Uint32())
			if i%3 == 0 { // often the bytes that need care
				m[i] = []byte{end, esc, escEnd, escEsc}[rand.IntN(4)]
			}
		}
		go x.Send(m)
		select {
		case got := <-y.Data():
			if !bytes.Equal(got, m) {
				t.Fatal("arrived changed")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("nothing arrived")
		}
	}
	// Noise and endless messages are dropped, and the next one gets through.
	go func() {
		a.Write([]byte{1, 2, esc, 9, 3, end, 7, esc, end})
		a.Write(append(bytes.Repeat([]byte{5}, 3*longest), end))
		x.Send([]byte("still here"))
	}()
	if got := <-y.Data(); string(got) != "still here" {
		t.Errorf("%q", got[:min(len(got), 20)])
	}
	x.Close()
	if _, ok := <-y.Data(); ok || y.Err() == nil {
		t.Error("still open")
	}
	if s, f := Start(a, 1200).Traits(), Start(a, 115200).Traits(); s.Fast || !f.Fast || s.Size >= f.Size || f.Time(1000) > 100*time.Millisecond || s.Time(200) < time.Second {
		t.Errorf("%+v %+v", s, f)
	}
	for addr, want := range map[string]bool{"/dev/ttyACM0": true, "COM3": true, "com12": true, `\\.\COM4`: true, "192.168.1.9": false, "radio.lan:5000": false, "common": false, "[::1]:5000": false} {
		if serial.IsPort(addr) != want {
			t.Error(addr)
		}
	}
}
