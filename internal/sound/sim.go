package sound

import (
	"encoding/binary"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"sync"
	"time"
)

// Room is a make-believe room with a speaker and a microphone for everyone in
// it. It has echoes and noise.
type Room struct {
	Noise float64 // about 0.01 for a quiet room, where a voice is 0.1
	Echo  time.Duration

	mu     sync.Mutex
	once   sync.Once
	ends   []*roomEnd
	filter []tap
	Played int // samples
}

type tap struct {
	delay int
	gain  float64
}

type roomEnd struct {
	conn    net.Conn
	pending []float64
	past    []float64 // what it played lately
	at      int
	hum     float64
}

const roomPast = Rate // one second

func (r *Room) begin() {
	n := int(r.Echo.Seconds() * Rate)
	r.filter = []tap{{40, 0.7}}
	for range 60 {
		if n > 200 {
			d := 200 + rand.IntN(min(n, roomPast-Chunk)-200)
			r.filter = append(r.filter, tap{d, 0.12 * rand.NormFloat64() * math.Pow(10, -3*float64(d)/float64(n))})
		}
	}
	go func() {
		for next := time.Now(); ; {
			next = next.Add(100 * time.Millisecond)
			time.Sleep(time.Until(next))
			r.tick()
		}
	}()
}

// Serve connects someone until they leave.
func (r *Room) Serve(c net.Conn) {
	r.once.Do(r.begin)
	defer c.Close()
	e := &roomEnd{conn: c, past: make([]float64, roomPast)}
	r.mu.Lock()
	r.ends = append(r.ends, e)
	r.mu.Unlock()
	b := make([]byte, Chunk)
	for {
		if _, err := io.ReadFull(c, b[:2]); err != nil {
			break
		}
		n, err := c.Read(b[2:])
		if n%2 == 1 && err == nil {
			_, err = io.ReadFull(c, b[2+n:3+n])
			n++
		}
		r.mu.Lock()
		for i := 0; i+1 < n+2; i += 2 {
			e.pending = append(e.pending, float64(int16(binary.LittleEndian.Uint16(b[i:])))/32768)
		}
		r.Played += (n + 2) / 2
		r.mu.Unlock()
		if err != nil {
			break
		}
	}
	r.mu.Lock()
	for i, x := range r.ends {
		if x == e {
			r.ends = append(r.ends[:i:i], r.ends[i+1:]...)
			break
		}
	}
	r.mu.Unlock()
}

// tick moves everyone's sound on by a tenth of a second.
func (r *Room) tick() {
	r.mu.Lock()
	defer r.mu.Unlock()
	const n = Chunk / 2
	mix := make([]float64, n)
	for _, e := range r.ends {
		k := min(n, len(e.pending))
		for i := range n {
			v := 0.0
			if i < k {
				v = e.pending[i]
			}
			e.past[(e.at+i)%roomPast] = v
		}
		e.pending = e.pending[k:]
		for _, t := range r.filter {
			for i := range n {
				mix[i] += 0.5 * t.gain * e.past[(e.at+i-t.delay+roomPast)%roomPast]
			}
		}
		e.at = (e.at + n) % roomPast
	}
	b := make([]byte, Chunk)
	for _, e := range r.ends {
		for i, v := range mix {
			e.hum = 0.6*e.hum + 0.8*rand.NormFloat64()*r.Noise
			binary.LittleEndian.PutUint16(b[i*2:], uint16(int16(max(-1, min(1, v+e.hum))*32000)))
		}
		e.conn.SetWriteDeadline(time.Now().Add(20 * time.Millisecond))
		if _, err := e.conn.Write(b); err != nil {
			e.conn.Close()
		}
	}
}

func (r *Room) Seconds() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Played / Rate
}
