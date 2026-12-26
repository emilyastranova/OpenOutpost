package meshcore

import (
	"bufio"
	"encoding/binary"
	"io"
	"math/rand/v2"
	"sync"
	"time"
)

// Air is a make-believe stretch of air with radios in it. The radios talk like
// real ones with MeshCore's companion firmware, so everything but the radio
// waves can be tried without any.
type Air struct {
	Loss  float64 // share of messages that nobody hears, from 0 to 1
	Speed float64 // how much faster than real, or 0 for no waiting at all
	Info  Info

	mu     sync.Mutex
	radios []*fake
	Sent   int
	Lost   int
}

type fake struct {
	air      *Air
	mu       sync.Mutex
	w        io.Writer
	channels [8][48]byte // name and secret
	in       [][]byte
	from, to time.Time // of the last message sent, to find collisions
	queued   int
}

// Radio adds a radio. Connect to it with Serve, again and again if needed.
func (a *Air) Radio() *fake {
	f := &fake{air: a}
	copy(f.channels[0][:], "Public")
	f.channels[0][47] = 1
	a.mu.Lock()
	a.radios = append(a.radios, f)
	a.mu.Unlock()
	return f
}

// Serve answers commands until the connection ends.
func (f *fake) Serve(rw io.ReadWriteCloser) {
	defer rw.Close()
	f.mu.Lock()
	f.w = rw
	f.mu.Unlock()
	in := bufio.NewReader(rw)
	for {
		c, err := in.ReadByte()
		if err != nil {
			return
		}
		if c != toRadio {
			continue
		}
		var n [2]byte
		if _, err := io.ReadFull(in, n[:]); err != nil {
			return
		}
		b := make([]byte, binary.LittleEndian.Uint16(n[:]))
		if _, err := io.ReadFull(in, b); err != nil {
			return
		}
		if len(b) > 0 {
			f.write(f.answer(b))
		}
	}
}

func (f *fake) write(b []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.w != nil {
		f.w.Write(append([]byte{fromRadio, byte(len(b)), byte(len(b) >> 8)}, b...))
	}
}

func (f *fake) answer(b []byte) []byte {
	i := f.air.Info
	switch b[0] {
	case cmdStart:
		out := make([]byte, 58)
		out[0] = rspSelf
		binary.LittleEndian.PutUint32(out[48:], uint32(i.MHz*1000))
		binary.LittleEndian.PutUint32(out[52:], uint32(i.KHz*1000))
		out[56], out[57] = byte(i.SF), byte(i.CR)
		return append(out, i.Name...)
	case cmdQuery:
		out := make([]byte, 82)
		out[0], out[1], out[3] = rspDevice, 10, byte(len(f.channels))
		copy(out[20:60], i.Model)
		return out
	case cmdGetChannel, cmdSetChannel:
		if len(b) < 2 || int(b[1]) >= len(f.channels) {
			return []byte{rspError, errNotFound}
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if b[0] == cmdSetChannel {
			if len(b) != 50 {
				return []byte{rspError, 6}
			}
			copy(f.channels[b[1]][:], b[2:])
			return []byte{rspOK}
		}
		return append([]byte{rspChannel, b[1]}, f.channels[b[1]][:]...)
	case cmdNext:
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.in) == 0 {
			return []byte{rspNoMore}
		}
		x := f.in[0]
		f.in = f.in[1:]
		return x
	case cmdSendData:
		if len(b) < 6 || b[2] != flood && b[2] != 0 || b[3] == 0 && b[4] == 0 || int(b[1]) >= len(f.channels) || len(b)-5 > 167 {
			return []byte{rspError, 6}
		}
		if len(b)-5 > MostBytes {
			return []byte{rspError, errTableFull}
		}
		f.mu.Lock()
		full := f.queued >= 4
		if !full {
			f.queued++
		}
		f.mu.Unlock()
		if full {
			return []byte{rspError, errTableFull}
		}
		go f.transmit(b[1], b[2], b[3:5], b[5:])
		return []byte{rspOK}
	}
	return []byte{rspError, 1}
}

func (f *fake) transmit(channel, path byte, kind, data []byte) {
	a := f.air
	long := time.Duration(0)
	if a.Speed > 0 {
		long = time.Duration(float64(a.Info.Airtime(len(data))) / a.Speed)
	}
	f.mu.Lock()
	secret := string(f.channels[channel][32:])
	start := time.Now()
	if start.Before(f.to) {
		start = f.to
	}
	f.from, f.to = start, start.Add(long)
	end := f.to
	f.mu.Unlock()
	time.Sleep(time.Until(end))
	a.mu.Lock()
	others := append([]*fake(nil), a.radios...)
	a.Sent++
	a.mu.Unlock()
	heard := byte(0xff)
	if path == flood {
		heard = 0
	}
	for _, o := range others {
		if o == f {
			f.mu.Lock()
			f.queued--
			f.mu.Unlock()
			continue
		}
		o.mu.Lock()
		// A radio that is sending hears nothing.
		lost := rand.Float64() < a.Loss || long > 0 && o.from.Before(end) && o.to.After(start)
		slot := -1
		for i, c := range o.channels {
			if string(c[32:]) == secret {
				slot = i
			}
		}
		if !lost && slot >= 0 {
			m := append([]byte{rspData, 20, 0, 0, byte(slot), heard, kind[0], kind[1], byte(len(data))}, data...)
			o.in = append(o.in, m)
		}
		o.mu.Unlock()
		if lost {
			a.mu.Lock()
			a.Lost++
			a.mu.Unlock()
		} else if slot >= 0 {
			o.write([]byte{pushWaiting})
		}
	}
}

// Counts says how many messages were sent, and how many of them got lost.
func (a *Air) Counts() (sent, lost int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Sent, a.Lost
}
