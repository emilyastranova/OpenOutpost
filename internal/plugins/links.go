package plugins

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"regexp"
	"strconv"
	"sync"
	"time"

	"openoutpost/internal/link"
	"openoutpost/internal/serial"
	"openoutpost/internal/sound"

	"github.com/dop251/goja"
)

// A plugin can add a kind of link. It turns messages into sound or bytes and
// back, and the outpost does the rest: the devices, the exchange, trust, daily
// limits and the operator's page.

const (
	bySound  = "sound"
	byStream = "stream"

	slowCall = 10 * time.Second // for turning a message into sound on a slow machine
)

type linkKind struct {
	link.Kind
	over string
	open goja.Callable
}

var linkID = regexp.MustCompile(`^[a-z0-9-]{0,20}$`)

// LinkKinds lists the kinds of links that a running plugin adds.
func (p *Plugin) LinkKinds() (out []link.Kind) {
	if p.run != nil {
		for _, k := range p.run.links {
			out = append(out, k.Kind)
		}
	}
	return
}

// LinkKinds lists those of all plugins.
func (m *Manager) LinkKinds() (out []link.Kind) {
	for _, p := range m.List() {
		out = append(out, p.LinkKinds()...)
	}
	return
}

// LinkKindID starts the name of every kind that a plugin adds.
func LinkKindID(plugin string) string { return "x/" + plugin }

func (p *Plugin) provideLink(in *instance, v *goja.Object) error {
	o, _ := v.Export().(map[string]any)
	id := str(o["id"])
	open, ok := goja.AssertFunction(v.Get("open"))
	if !ok || str(o["name"]) == "" || !linkID.MatchString(id) {
		return errors.New("a kind of link needs a name and an open function")
	}
	k := &linkKind{over: str(o["over"]), open: open}
	k.ID, k.Name, k.About, k.Note = LinkKindID(p.ID), str(o["name"]), str(o["about"]), str(o["note"])
	if id != "" {
		k.ID += "/" + id
	}
	k.Minutes = int(number(o["minutes"]))
	switch k.over {
	case bySound:
		if !p.Can("sound") {
			return errors.New(`add "sound" to permissions in plugin.json to use this`)
		}
		k.Fields = []link.Field{{ID: "device", Label: "Sound device", Hint: "default is the one this computer uses", Default: "default", Suggest: sound.Names}}
	case byStream:
		if !p.Can("devices") {
			return errors.New(`add "devices" to permissions in plugin.json to use this`)
		}
		k.Fields = []link.Field{{ID: "device", Label: "Where it is", Hint: "a port such as /dev/ttyUSB0 or COM3, or an address with a port", Suggest: serial.Ports}}
	default:
		return errors.New(`"over" has to be "sound" or "stream"`)
	}
	fields, _ := o["fields"].([]any)
	for _, x := range fields {
		f, _ := x.(map[string]any)
		n := link.Field{ID: str(f["id"]), Label: str(f["label"]), Hint: str(f["hint"]), Default: str(f["value"])}
		n.Check, _ = f["check"].(bool)
		opts, _ := f["options"].([]any)
		for _, y := range opts {
			if z, _ := y.([]any); len(z) == 2 {
				n.Options = append(n.Options, [2]string{str(z[0]), str(z[1])})
			}
		}
		if n.ID == "" || n.ID == "device" || n.Label == "" || !linkID.MatchString(n.ID) || !n.Check && len(n.Options) == 0 {
			return fmt.Errorf("the setting %q needs a label, and options or check", n.ID)
		}
		k.Fields = append(k.Fields, n)
	}
	k.Open = func(set map[string]string, secret func(string) [32]byte) (link.Carrier, error) {
		return p.openLink(in, k, set, secret)
	}
	in.links = append(in.links, k)
	return nil
}

// jsLink is a carrier whose messages a plugin turns into sound or bytes.
type jsLink struct {
	in      *instance
	encode  goja.Callable
	decode  goja.Callable
	busy    goja.Callable
	facts   goja.Callable
	this    goja.Value
	sound   bool
	dev     io.ReadCloser
	traits  link.Traits
	data    chan []byte
	out     chan []byte
	done    chan struct{}
	once    sync.Once
	err     error
	waiting sync.Mutex // held while something is being sent
}

// inside runs code in the plugin, with a time limit.
func (in *instance) inside(f func() error) (err error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return errStopped
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the plugin crashed: %v", r)
		}
	}()
	_, err = in.within(slowCall, func() (goja.Value, error) { return nil, f() })
	return err
}

func (p *Plugin) openLink(in *instance, k *linkKind, set map[string]string, secret func(string) [32]byte) (link.Carrier, error) {
	c := &jsLink{in: in, sound: k.over == bySound, data: make(chan []byte, 64), out: make(chan []byte, 1), done: make(chan struct{})}
	t := &c.traits
	err := in.inside(func() error {
		v, err := k.open(goja.Undefined(), in.js(set), in.vm.ToValue(func(purpose string) goja.Value {
			b := secret(purpose)
			return in.bytes(b[:])
		}))
		if err != nil {
			return err
		}
		o, ok := v.(*goja.Object)
		if !ok {
			return errors.New("open has to return an object")
		}
		c.this = o
		fn := func(name string) goja.Callable { f, _ := goja.AssertFunction(o.Get(name)); return f }
		c.encode, c.decode, c.busy, c.facts = fn("encode"), fn("decode"), fn("busy"), fn("facts")
		timer := fn("time")
		if c.encode == nil || c.decode == nil || timer == nil {
			return errors.New("open has to return encode, decode and time")
		}
		num := func(name string, fallback float64) float64 {
			if v := o.Get(name); v != nil && !goja.IsUndefined(v) {
				if f := v.ToFloat(); f >= 0 && f < 1e9 {
					return f
				}
			}
			return fallback
		}
		sec := func(f float64) time.Duration { return time.Duration(f * float64(time.Second)) }
		t.Size, t.Rest, t.Most = int(num("size", 160)), int(num("rest", 0)), int(num("most", 1800))
		t.Answer, t.Pause = max(sec(num("answer", 5)), 100*time.Millisecond), max(sec(num("pause", 3600)), time.Minute)
		if x := o.Get("fast"); x != nil {
			t.Fast = x.ToBoolean()
		}
		if x := o.Get("quiet"); x != nil {
			t.Quiet = x.ToBoolean()
		}
		t.Direct, t.Turn = true, min(sec(num("turn", 0)), 10*time.Second)
		if x := o.Get("relayed"); x != nil {
			t.Direct = !x.ToBoolean()
		}
		if x := o.Get("name"); x != nil && !goja.IsUndefined(x) {
			t.Name = x.String()
		}
		if t.Size < 64 || t.Size > 4000 {
			return errors.New("size has to be from 64 to 4000")
		}
		// Asked once for each length, so that nothing else has to wait for
		// the plugin.
		table := make([]time.Duration, t.Size+1)
		for i := range table {
			v, err := timer(o, in.vm.ToValue(i))
			if err != nil {
				return err
			}
			if table[i] = sec(v.ToFloat()); table[i] <= 0 || table[i] > 10*time.Minute {
				return errors.New("time has to return seconds")
			}
		}
		t.Time = func(n int) time.Duration { return table[min(max(n, 0), t.Size)] }
		return nil
	})
	if err != nil {
		return nil, err
	}
	if c.sound {
		c.dev, err = sound.Open(set["device"])
	} else {
		speed, _ := strconv.Atoi(set["speed"])
		if speed == 0 {
			speed = 115200
		}
		c.dev, err = serial.Dial(set["device"], speed, "7000")
	}
	if err != nil {
		return nil, err
	}
	go c.listen()
	go c.speak()
	return c, nil
}

func (c *jsLink) Traits() link.Traits { return c.traits }
func (c *jsLink) Data() <-chan []byte { return c.data }
func (c *jsLink) Err() error          { <-c.done; return c.err }
func (c *jsLink) Close() error        { c.fail(net.ErrClosed); return nil }

// Facts asks the plugin what to show the operator just now.
func (c *jsLink) Facts() (out [][2]string) {
	if c.facts == nil {
		return nil
	}
	c.in.inside(func() error {
		v, err := c.facts(c.this)
		if err != nil {
			return err
		}
		l, _ := v.Export().([]any)
		for _, x := range l {
			if y, _ := x.([]any); len(y) == 2 && len(out) < 10 {
				out = append(out, [2]string{str(y[0]), str(y[1])})
			}
		}
		return nil
	})
	return out
}

func (c *jsLink) fail(err error) {
	c.once.Do(func() {
		c.err = err
		close(c.done)
		c.dev.Close()
	})
}

func (c *jsLink) Send(b []byte) error {
	select {
	case <-c.done:
		return c.err
	default:
	}
	if !c.waiting.TryLock() {
		return link.ErrBusy
	}
	var raw []byte
	busy := false
	err := c.in.inside(func() error {
		if c.busy != nil {
			v, err := c.busy(c.this)
			if err != nil {
				return err
			}
			if busy = v.ToBoolean(); busy {
				return nil
			}
		}
		v, err := c.encode(c.this, c.in.bytes(b))
		if err != nil {
			return err
		}
		if c.sound {
			raw, err = samples(v)
		} else {
			raw, err = contents(v)
			raw = append([]byte{}, raw...)
		}
		return err
	})
	if busy {
		err = link.ErrBusy
	}
	if err != nil {
		c.waiting.Unlock()
		return err
	}
	c.out <- raw // there is room, since only one is on its way
	return nil
}

func (c *jsLink) speak() {
	for {
		select {
		case b := <-c.out:
			var err error
			if d, ok := c.dev.(sound.Device); ok && c.sound {
				err = d.Play(b)
			} else {
				_, err = c.dev.(io.Writer).Write(b)
			}
			c.waiting.Unlock()
			if err != nil {
				c.fail(err)
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *jsLink) listen() {
	defer close(c.data)
	b := make([]byte, 4096)
	if c.sound {
		b = make([]byte, sound.Chunk)
	}
	for {
		n, err := c.dev.Read(b)
		if err != nil {
			c.fail(err)
			return
		}
		var got [][]byte
		err = c.in.inside(func() error {
			var arg goja.Value
			if c.sound {
				arg = c.in.floats(b[:n])
			} else {
				arg = c.in.bytes(b[:n])
			}
			v, err := c.decode(c.this, arg)
			if err != nil || v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
				return err
			}
			l := v.ToObject(c.in.vm)
			for i := range min(l.Get("length").ToInteger(), 100) {
				m, err := contents(l.Get(strconv.FormatInt(i, 10)))
				if err != nil {
					return err
				}
				got = append(got, append([]byte{}, m...))
			}
			return nil
		})
		if err != nil {
			log.Print("plugin link: ", err)
			c.fail(err)
			return
		}
		for _, m := range got {
			select {
			case c.data <- m:
			case <-c.done:
				return
			}
		}
	}
}

// --- Passing bytes and samples in and out ----------------------------------

func (in *instance) typed(kind string, b []byte) goja.Value {
	v, err := in.vm.New(in.vm.Get(kind), in.vm.ToValue(in.vm.NewArrayBuffer(b)))
	if err != nil {
		panic(err)
	}
	return v
}

func (in *instance) bytes(b []byte) goja.Value {
	return in.typed("Uint8Array", append([]byte{}, b...))
}

// floats turns 16-bit samples into numbers from -1 to 1.
func (in *instance) floats(b []byte) goja.Value {
	out := make([]byte, len(b)*2)
	for i := 0; i+1 < len(b); i += 2 {
		f := float32(int16(binary.LittleEndian.Uint16(b[i:]))) / 32768
		binary.LittleEndian.PutUint32(out[i*2:], math.Float32bits(f))
	}
	return in.typed("Float32Array", out)
}

var errArray = errors.New("expected a typed array")

// contents gives the memory behind a typed array, without a copy.
func contents(v goja.Value) ([]byte, error) {
	o, ok := v.(*goja.Object)
	if !ok || o.Get("buffer") == nil {
		return nil, errArray
	}
	b, ok := o.Get("buffer").Export().(goja.ArrayBuffer)
	if !ok {
		return nil, errArray
	}
	from, n := o.Get("byteOffset").ToInteger(), o.Get("byteLength").ToInteger()
	return b.Bytes()[from : from+n], nil
}

// numbers reads and writes a Float32Array or Float64Array.
type numbers struct {
	b    []byte
	wide bool
}

func array(v goja.Value) (n numbers, err error) {
	if n.b, err = contents(v); err != nil {
		return
	}
	switch v.(*goja.Object).Get("BYTES_PER_ELEMENT").ToInteger() {
	case 4:
	case 8:
		n.wide = true
	default:
		err = errArray
	}
	return
}

func (n numbers) len() int {
	if n.wide {
		return len(n.b) / 8
	}
	return len(n.b) / 4
}

func (n numbers) at(i int) float64 {
	if n.wide {
		return math.Float64frombits(binary.LittleEndian.Uint64(n.b[i*8:]))
	}
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(n.b[i*4:])))
}

func (n numbers) set(i int, f float64) {
	if n.wide {
		binary.LittleEndian.PutUint64(n.b[i*8:], math.Float64bits(f))
	} else {
		binary.LittleEndian.PutUint32(n.b[i*4:], math.Float32bits(float32(f)))
	}
}

func (n numbers) all() []float64 {
	out := make([]float64, n.len())
	for i := range out {
		out[i] = n.at(i)
	}
	return out
}

// samples turns numbers from -1 to 1 into 16-bit sound.
func samples(v goja.Value) ([]byte, error) {
	a, err := array(v)
	if err != nil {
		return nil, err
	}
	if a.len() > sound.Rate*120 {
		return nil, errors.New("that is more than two minutes of sound")
	}
	out := make([]byte, a.len()*2)
	for i := range a.len() {
		binary.LittleEndian.PutUint16(out[i*2:], uint16(int16(max(-1, min(1, a.at(i)))*32767)))
	}
	return out, nil
}

// soundTools are the two slow steps of nearly every modem, done outside the
// interpreter.
func soundTools(vm *goja.Runtime) *goja.Object {
	fail := func(err error) { panic(vm.NewGoError(err)) }
	o := vm.NewObject()
	o.Set("fft", func(re, im goja.Value) {
		a, err := array(re)
		b, err2 := array(im)
		if err != nil || err2 != nil || a.len() != b.len() || a.len() > 1<<18 {
			fail(errArray)
		}
		x, y := a.all(), b.all()
		if err := sound.FFT(x, y); err != nil {
			fail(err)
		}
		for i := range x {
			a.set(i, x[i])
			b.set(i, y[i])
		}
	})
	o.Set("find", func(in, pattern goja.Value) goja.Value {
		a, err := array(in)
		b, err2 := array(pattern)
		if err != nil || err2 != nil || a.len() > 1<<18 {
			fail(errArray)
		}
		at, score := sound.Find(a.all(), b.all())
		return vm.NewArray(at, score)
	})
	return o
}
