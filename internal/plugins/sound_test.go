package plugins

import (
	"math"
	"math/rand/v2"
	"testing"

	"openoutpost/internal/sound"
	bundled "openoutpost/plugins"

	"github.com/dop251/goja"
)

// The modem of the sound plugin, as it runs in the outpost: with noise and an
// echo, and with a receiver whose clock is a little off.
func TestModem(t *testing.T) {
	src, err := bundled.FS.ReadFile("sound/assets/modem.js")
	if err != nil {
		t.Fatal(err)
	}
	in := &instance{vm: goja.New()}
	in.vm.Set("tools", soundTools(in.vm))
	if _, err := in.vm.RunString(string(src) + `
		Modem.tools.fft = tools.fft; Modem.tools.find = tools.find;
		var ear = new Modem.Receiver();
		function hear(x) { return ear.hear(x); }`); err != nil {
		t.Fatal(err)
	}
	encode, _ := goja.AssertFunction(in.vm.Get("Modem").ToObject(in.vm).Get("encode"))
	hear, _ := goja.AssertFunction(in.vm.Get("hear"))
	for _, speed := range []string{"quick", "normal", "careful"} {
		msg := make([]byte, 100)
		for i := range msg {
			msg[i] = byte(rand.Uint32())
		}
		v, err := encode(goja.Undefined(), in.bytes(msg), in.vm.ToValue(speed))
		if err != nil {
			t.Fatal(err)
		}
		a, _ := array(v)
		x := a.all()
		y := make([]float64, 5000+len(x)+12000)
		for i := range y {
			p := float64(i-5000) * (1 + 80e-6)
			if k := int(math.Floor(p)); k >= 0 && k+1 < len(x) {
				y[i] = x[k]*(1-p+float64(k)) + x[k+1]*(p-float64(k))
			}
		}
		for i := len(y) - 1; i > 700; i-- {
			y[i] += 0.4*y[i-700] + 0.03*rand.NormFloat64()
		}
		raw := make([]byte, len(y)*2)
		for i, f := range y {
			s := int16(max(-1, min(1, f*0.5)) * 32767)
			raw[2*i], raw[2*i+1] = byte(s), byte(s>>8)
		}
		var got [][]byte
		for len(raw) > 0 {
			n := min(len(raw), sound.Chunk)
			r, err := hear(goja.Undefined(), in.floats(raw[:n]))
			if err != nil {
				t.Fatal(err)
			}
			raw = raw[n:]
			o := r.ToObject(in.vm)
			if o.Get("length").ToInteger() > 0 {
				b, _ := contents(o.Get("0"))
				got = append(got, b)
			}
		}
		if len(got) != 1 || string(got[0]) != string(msg) {
			t.Errorf("%s: %d messages, or the wrong one", speed, len(got))
		}
	}
}

func TestFind(t *testing.T) {
	x, p := make([]float64, 5000), make([]float64, 300)
	for i := range p {
		p[i] = rand.NormFloat64()
	}
	for i := range x {
		x[i] = rand.NormFloat64()
	}
	copy(x[1234:], p)
	if at, score := sound.Find(x, p); at != 1234 || score < 0.99 {
		t.Error(at, score)
	}
}
