// Package sound plays and records through the computer's own tools, so that it
// needs no library. All sound is one channel of 16 bits at 48000 samples a
// second.
package sound

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/serial"
)

const (
	Rate  = 48000
	Chunk = Rate / 10 * 2 // bytes in a tenth of a second
)

// Device is a speaker and a microphone.
type Device interface {
	io.Reader                  // what the microphone hears, without end
	Play(samples []byte) error // returns when it has been played
	Close() error
}

// Open opens a sound device by its name, such as "default" or "plughw:1". The
// address of a program, such as 127.0.0.1:6000, works too: raw samples then go
// both ways over the connection.
func Open(name string) (Device, error) {
	if _, _, err := net.SplitHostPort(name); err == nil && !serial.IsPort(name) && !strings.Contains(name, ",") {
		c, err := net.DialTimeout("tcp", name, 10*time.Second)
		if err != nil {
			return nil, err
		}
		return &remote{Conn: c}, nil
	}
	if runtime.GOOS != "linux" {
		return nil, errors.New("the speaker and microphone can only be used on Linux so far")
	}
	if name == "" || name[0] == '-' {
		return nil, errors.New("that is not the name of a sound device")
	}
	if _, err := exec.LookPath("aplay"); err != nil {
		return nil, errors.New("the programs aplay and arecord are missing. Install the package alsa-utils")
	}
	d := &alsa{name: name}
	d.rec = exec.Command("arecord", append(args(name), "--buffer-time=1000000")...)
	d.rec.Stderr = &d.said
	var err error
	if d.in, err = d.rec.StdoutPipe(); err == nil {
		err = d.rec.Start()
	}
	if err != nil {
		return nil, err
	}
	return d, nil
}

func args(name string) []string {
	return []string{"-q", "-D", name, "-t", "raw", "-f", "S16_LE", "-c", "1", "-r", "48000"}
}

type alsa struct {
	name string
	rec  *exec.Cmd
	in   io.Reader
	said note
	mu   sync.Mutex
	play *exec.Cmd
	shut bool
}

// note keeps the first words of a program that failed.
type note struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (n *note) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.b.Len() < 2000 {
		n.b.Write(p)
	}
	return len(p), nil
}

func (n *note) problem(what string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	line, _, _ := strings.Cut(strings.TrimSpace(n.b.String()), "\n")
	if line == "" {
		line = "it stopped"
	}
	return errors.New("the " + what + " cannot be used: " + line)
}

func (d *alsa) Read(p []byte) (int, error) {
	n, err := io.ReadFull(d.in, p)
	if err != nil {
		d.rec.Wait()
		return n, d.said.problem("microphone")
	}
	return n, nil
}

func (d *alsa) Play(b []byte) error {
	var said note
	c := exec.Command("aplay", args(d.name)...)
	c.Stdin, c.Stderr = bytes.NewReader(b), &said
	d.mu.Lock()
	if d.shut {
		d.mu.Unlock()
		return net.ErrClosed
	}
	err := c.Start()
	d.play = c
	d.mu.Unlock()
	if err == nil {
		err = c.Wait()
	}
	if err != nil {
		return said.problem("speaker")
	}
	return nil
}

func (d *alsa) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.shut = true
	d.rec.Process.Kill()
	if d.play != nil && d.play.Process != nil {
		d.play.Process.Kill()
	}
	return nil
}

// Names lists sound devices to choose from.
func Names() []string {
	out, err := exec.Command("arecord", "-L").Output()
	if err != nil {
		return nil
	}
	var l []string
	for _, s := range strings.Split(string(out), "\n") {
		if s != "" && s[0] != ' ' && s[0] != '\t' && (s == "default" || strings.HasPrefix(s, "plughw:") || s == "pipewire" || s == "pulse") && len(l) < 8 {
			l = append(l, s)
		}
	}
	return l
}

type remote struct{ net.Conn }

func (r *remote) Read(p []byte) (int, error) { return io.ReadFull(r.Conn, p) }

// Play returns after as long as playing takes, because the other end only
// passes the samples on.
func (r *remote) Play(b []byte) error {
	t := time.Now()
	for len(b) > 0 { // evenly, as a sound card would
		n := min(len(b), Chunk)
		if _, err := r.Write(b[:n]); err != nil {
			return err
		}
		b = b[n:]
		t = t.Add(time.Duration(n/2) * time.Second / Rate)
		time.Sleep(time.Until(t))
	}
	return nil
}
