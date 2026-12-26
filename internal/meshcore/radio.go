// Package meshcore lets outposts talk through MeshCore radios with the
// companion firmware, over USB or Wi-Fi.
// https://docs.meshcore.io/companion_protocol/ describes the commands.
package meshcore

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/link"
	"openoutpost/internal/serial"
)

const (
	cmdStart      = 0x01
	cmdNext       = 0x0a
	cmdQuery      = 0x16
	cmdGetChannel = 0x1f
	cmdSetChannel = 0x20
	cmdSendData   = 0x3e

	rspOK       = 0x00
	rspError    = 0x01
	rspSelf     = 0x05
	rspNoMore   = 0x0a
	rspDevice   = 0x0d
	rspChannel  = 0x12
	rspData     = 0x1b
	pushWaiting = 0x83

	errNotFound  = 2
	errTableFull = 3

	toRadio   = '<'
	fromRadio = '>'
	flood     = 0xff
	mostFrame = 512

	// dataType marks these messages among others on the same radio. It is from
	// the range MeshCore keeps for apps that are not registered yet.
	dataType = 0xff4f
)

// MostBytes is how much one data message holds.
const MostBytes = 165

// Kind is what the operator can choose.
var Kind = link.Kind{
	ID: "meshcore", Name: "MeshCore radio", Minutes: 10,
	About: "Small LoRa radios, one at each outpost. They reach for kilometres and need little power, but are very slow. Any number of outposts can share the air.",
	Note:  "Use the radio only for this. Messages that people send to it are thrown away. You are responsible for following the radio rules where you are.",
	Fields: []link.Field{
		{ID: "device", Label: "Where the radio is", Hint: "a USB port such as /dev/ttyACM0 or COM3, or its address on the network", Suggest: serial.Ports},
		{ID: "relay", Label: "Let repeaters pass it on", Hint: "Only if the radios cannot hear each other. It keeps the air busy for everyone on the mesh.", Check: true},
	},
	Open: func(set map[string]string, secret func(string) [32]byte) (link.Carrier, error) {
		rw, err := serial.Dial(set["device"], 115200, "5000")
		if err != nil {
			return nil, err
		}
		key := secret("meshcore channel")
		r, err := Start(rw, "Outpost link", [16]byte(key[:16]), set["relay"] != "")
		if err != nil {
			return nil, err
		}
		return r, nil
	},
}

// Traits describes the radio to the exchange.
func (r *Radio) Traits() link.Traits {
	t := link.Traits{Size: MostBytes, Time: r.Airtime, Rest: 2, Answer: 15 * time.Second, Pause: time.Hour, Most: 1800, Name: r.Name}
	if r.MHz > 0 {
		t.Facts = append(t.Facts, [2]string{"Radio settings", fmt.Sprintf("%g MHz, %g kHz, SF%d", r.MHz, r.KHz, r.SF)})
	}
	if r.Model != "" {
		t.Facts = append(t.Facts, [2]string{"Model", r.Model})
	}
	return t
}

// Info is what a radio says about itself.
type Info struct {
	Name    string
	Model   string
	MHz     float64
	KHz     float64 // bandwidth
	SF, CR  int
	Channel int
}

// Radio is a connected MeshCore radio with a private channel set up.
type Radio struct {
	Info
	rw    io.ReadWriteCloser
	relay bool
	cmd   sync.Mutex
	rsp   chan []byte
	poke  chan struct{}
	data  chan []byte
	done  chan struct{}
	once  sync.Once
	err   error
}

// Start gets a radio ready: it finds or makes the private channel. With relay
// set, repeaters pass the messages on.
func Start(rw io.ReadWriteCloser, name string, secret [16]byte, relay bool) (*Radio, error) {
	r := &Radio{rw: rw, relay: relay, rsp: make(chan []byte, 16), poke: make(chan struct{}, 1), data: make(chan []byte, 64), done: make(chan struct{})}
	go r.read()
	if err := r.setUp(name, secret); err != nil {
		r.Close()
		return nil, err
	}
	go r.poll()
	return r, nil
}

func (r *Radio) setUp(name string, secret [16]byte) error {
	var b []byte
	var err error
	for range 4 { // many boards restart when the port is opened
		if b, err = r.ask(append([]byte{cmdStart, 0, 0, 0, 0, 0, 0, 0}, "OpenOutpost"...), 3*time.Second, rspSelf); err == nil {
			break
		}
		select {
		case <-r.done:
			return err
		default:
		}
	}
	if err != nil {
		return errors.New("nothing answered like a MeshCore radio with companion firmware")
	}
	if len(b) >= 58 {
		r.MHz, r.KHz = float64(binary.LittleEndian.Uint32(b[48:]))/1000, float64(binary.LittleEndian.Uint32(b[52:]))/1000
		r.SF, r.CR, r.Name = int(b[56]), int(b[57]), text(b[58:])
	}
	if b, err = r.ask([]byte{cmdQuery, 3}, 5*time.Second, rspDevice); err != nil {
		return err
	}
	channels := 8
	if len(b) >= 80 {
		channels, r.Model = int(b[3]), text(b[20:60])
	}
	free := -1
	for i := range channels {
		b, err := r.ask([]byte{cmdGetChannel, byte(i)}, 5*time.Second, rspChannel)
		if err != nil {
			return err
		}
		if len(b) < 50 {
			return errors.New("the radio gave an answer that makes no sense")
		}
		if bytes.Equal(b[34:50], secret[:]) {
			r.Channel = i
			return nil
		}
		if i > 0 && text(b[2:34]) == name { // from before the shared words changed
			free = i
		}
		if i > 0 && free < 0 && text(b[2:34]) == "" && bytes.Equal(b[34:50], make([]byte, 16)) {
			free = i
		}
	}
	if free < 0 {
		return errors.New("all channels on the radio are in use. Delete one in the MeshCore app")
	}
	b = make([]byte, 50)
	b[0], b[1] = cmdSetChannel, byte(free)
	copy(b[2:33], name)
	copy(b[34:], secret[:])
	r.Channel = free
	_, err = r.ask(b, 5*time.Second, rspOK)
	return err
}

func text(b []byte) string {
	b, _, _ = bytes.Cut(b, []byte{0})
	return strings.TrimSpace(strings.ToValidUTF8(string(b), ""))
}

// Data gives the messages from the private channel. It closes when the
// connection to the radio is lost.
func (r *Radio) Data() <-chan []byte { return r.data }

// Err says why the connection ended.
func (r *Radio) Err() error {
	<-r.done
	return r.err
}

func (r *Radio) Close() error { r.fail(net.ErrClosed); return nil }

func (r *Radio) fail(err error) {
	r.once.Do(func() {
		r.err = err
		close(r.done)
		r.rw.Close()
	})
}

// Send passes one message to the radio, which sends it when the air is free.
func (r *Radio) Send(p []byte) error {
	if len(p) > MostBytes {
		return errors.New("too long for one message")
	}
	b := []byte{cmdSendData, byte(r.Channel), 0} // no path: only radios in reach
	if r.relay {
		b[2] = flood
	}
	b = binary.LittleEndian.AppendUint16(b, dataType)
	_, err := r.ask(append(b, p...), 5*time.Second, rspOK)
	return err
}

// ask sends a command and waits for one of the answers it can have.
func (r *Radio) ask(b []byte, wait time.Duration, want ...byte) ([]byte, error) {
	r.cmd.Lock()
	defer r.cmd.Unlock()
	for len(r.rsp) > 0 {
		<-r.rsp // late answers to earlier commands
	}
	out := append([]byte{toRadio, byte(len(b)), byte(len(b) >> 8)}, b...)
	if _, err := r.rw.Write(out); err != nil {
		r.fail(err)
		return nil, err
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		select {
		case x := <-r.rsp:
			if x[0] == rspError {
				code := byte(0)
				if len(x) > 1 {
					code = x[1]
				}
				if code == errTableFull {
					return nil, link.ErrBusy
				}
				return nil, fmt.Errorf("the radio refused a command (error %d)", code)
			}
			if len(want) == 0 || bytes.IndexByte(want, x[0]) >= 0 {
				return x, nil
			}
		case <-t.C:
			return nil, errors.New("the radio does not answer")
		case <-r.done:
			return nil, r.err
		}
	}
}

func (r *Radio) read() {
	in := bufio.NewReader(r.rw)
	for {
		c, err := in.ReadByte()
		if err == nil && c != fromRadio {
			continue // start-up messages of the board, or noise
		}
		var n [2]byte
		if err == nil {
			_, err = io.ReadFull(in, n[:])
		}
		size := int(binary.LittleEndian.Uint16(n[:]))
		if err == nil && (size == 0 || size > mostFrame) {
			continue
		}
		b := make([]byte, size)
		if err == nil {
			_, err = io.ReadFull(in, b)
		}
		if err != nil {
			r.fail(err)
			return
		}
		if b[0] == pushWaiting {
			select {
			case r.poke <- struct{}{}:
			default:
			}
		} else if b[0] < 0x80 {
			select {
			case r.rsp <- b:
			default:
			}
		}
	}
}

// poll collects what the radio has heard.
func (r *Radio) poll() {
	defer close(r.data)
	quiet := 0
	for {
		b, err := r.ask([]byte{cmdNext}, 5*time.Second)
		if err != nil {
			if quiet++; quiet >= 6 {
				r.fail(err)
			}
		} else {
			quiet = 0
		}
		if err == nil && b[0] != rspNoMore {
			if p, ok := r.payload(b); ok {
				select {
				case r.data <- p:
				case <-r.done:
					return
				}
			}
			continue
		}
		select {
		case <-r.poke:
		case <-time.After(5 * time.Second):
		case <-r.done:
			return
		}
	}
}

func (r *Radio) payload(b []byte) ([]byte, bool) {
	if b[0] != rspData || len(b) < 9 || int(b[4]) != r.Channel || binary.LittleEndian.Uint16(b[6:]) != dataType || len(b) < 9+int(b[8]) {
		return nil, false
	}
	return b[9 : 9+int(b[8])], true
}

// Airtime is how long a message of this many bytes keeps the radio busy, with
// what MeshCore and LoRa add to it.
func (i Info) Airtime(n int) time.Duration {
	sf, khz, cr := float64(i.SF), i.KHz, float64(i.CR)
	if i.SF < 5 || i.SF > 12 || khz < 7 || i.CR < 5 || i.CR > 8 {
		sf, khz, cr = 10, 62.5, 5 // it did not say: rather too much than too little
	}
	n = 5 + (n+3+15)/16*16 // header, path length, channel, check, whole blocks
	symbol := math.Exp2(sf) / khz
	low := 0.0
	if symbol >= 16 {
		low = 1
	}
	symbols := 16 + 4.25 + 8 + max(0, math.Ceil((8*float64(n)-4*sf+28+16)/(4*(sf-2*low))))*cr
	return time.Duration(symbols * symbol * float64(time.Millisecond))
}
