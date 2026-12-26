// Package line lets outposts talk over a serial line: a cable, or a pair of
// radio modems that behave like one. The other end of the line may also be a
// program on the network, which can then pass the messages on in any way it
// likes. Messages are framed as in SLIP (RFC 1055).
package line

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"openoutpost/internal/link"
	"openoutpost/internal/serial"
)

const (
	end    = 0xc0
	esc    = 0xdb
	escEnd = 0xdc
	escEsc = 0xdd

	small, large = 200, 1000 // bytes in a message, on slow and fast lines
	longest      = 4096      // taken from the other side
)

// Kind is what the operator can choose.
var Kind = link.Kind{
	ID: "serial", Name: "Serial line",
	About: "A cable between two serial ports, or two radio modems that act like one. A program of your own can also take the place of the cable, for two outposts or more.",
	Note:  "Set the same speed at both ends. If the line goes over the air, set a daily limit and follow the radio rules where you are.",
	Fields: []link.Field{
		{ID: "device", Label: "Where it is", Hint: "a port such as /dev/ttyUSB0 or COM3, or the address of a program, such as 127.0.0.1:7000", Suggest: serial.Ports},
		{ID: "speed", Label: "Speed", Options: speeds(), Default: "115200"},
	},
	Open: func(set map[string]string, _ func(string) [32]byte) (link.Carrier, error) {
		speed, err := strconv.Atoi(set["speed"])
		if err != nil {
			return nil, err
		}
		rw, err := serial.Dial(set["device"], speed, "7000")
		if err != nil {
			return nil, err
		}
		return Start(rw, speed), nil
	},
}

func speeds() (out [][2]string) {
	for _, n := range serial.Speeds {
		out = append(out, [2]string{strconv.Itoa(n), strconv.Itoa(n) + " bits a second"})
	}
	return
}

// Line is an open serial line.
type Line struct {
	rw    io.ReadWriteCloser
	speed int
	data  chan []byte
	done  chan struct{}
	once  sync.Once
	err   error
}

func Start(rw io.ReadWriteCloser, speed int) *Line {
	l := &Line{rw: rw, speed: max(speed, 300), data: make(chan []byte, 64), done: make(chan struct{})}
	go l.read()
	return l
}

func (l *Line) Traits() link.Traits {
	t := link.Traits{Size: small, Answer: 5 * time.Second, Pause: 5 * time.Minute, Most: 3000, Time: func(n int) time.Duration {
		return time.Duration(n+3) * 10 * time.Second / time.Duration(l.speed) // with start and stop bits
	}, Facts: [][2]string{{"Speed", strconv.Itoa(l.speed) + " bits a second"}}}
	if l.speed >= 9600 {
		t.Size, t.Most, t.Fast = large, 200<<10, true
	}
	return t
}

func (l *Line) Send(b []byte) error {
	out := []byte{end} // ends any noise before it
	for _, c := range b {
		switch c {
		case end:
			out = append(out, esc, escEnd)
		case esc:
			out = append(out, esc, escEsc)
		default:
			out = append(out, c)
		}
	}
	_, err := l.rw.Write(append(out, end))
	if err != nil {
		l.fail(err)
	}
	return err
}

func (l *Line) Data() <-chan []byte { return l.data }
func (l *Line) Err() error          { <-l.done; return l.err }
func (l *Line) Close() error        { l.fail(net.ErrClosed); return nil }

func (l *Line) fail(err error) {
	l.once.Do(func() {
		if errors.Is(err, io.EOF) {
			err = errors.New("it was closed at the other end")
		}
		l.err = err
		close(l.done)
		l.rw.Close()
	})
}

func (l *Line) read() {
	defer close(l.data)
	in := bufio.NewReader(l.rw)
	var b []byte
	escaped, bad := false, false
	for {
		c, err := in.ReadByte()
		if err != nil {
			l.fail(err)
			return
		}
		switch {
		case c == end:
			if len(b) > 0 && !bad && !escaped {
				select {
				case l.data <- bytes.Clone(b):
				case <-l.done:
					return
				}
			}
			b, escaped, bad = b[:0], false, false
			continue
		case escaped:
			escaped = false
			switch c {
			case escEnd:
				c = end
			case escEsc:
				c = esc
			default:
				bad = true
			}
		case c == esc:
			escaped = true
			continue
		}
		if len(b) >= longest {
			bad = true
		}
		if !bad {
			b = append(b, c)
		}
	}
}
