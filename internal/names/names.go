// Package names looks up Internet names on Android.
//
// Programs written in Go ask the servers listed in /etc/resolv.conf. Android
// has no such file, and hands every question to a service of its own instead.
// That service follows the settings of the phone, such as those of the Wi-Fi or
// Private DNS. Importing this package makes lookups go there. It changes
// nothing on other systems.
package names

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
)

const service = "/dev/socket/dnsproxyd"

// dialer gives connections that look like one to a DNS server over TCP. The
// questions go to the socket at path, or if there is none, to one of the
// servers listed in the file.
func dialer(path, file string) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		var d net.Dialer
		c, err := d.DialContext(ctx, "unix", path)
		if err == nil {
			return &proxied{Conn: c}, nil
		}
		for _, s := range servers(file) {
			if c, e := d.DialContext(ctx, network, net.JoinHostPort(s, "53")); e == nil {
				return c, nil
			}
		}
		return nil, err
	}
}

// servers reads a file such as Termux has.
func servers(file string) (out []string) {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	for s := bufio.NewScanner(f); s.Scan(); {
		if w := strings.Fields(s.Text()); len(w) > 1 && w[0] == "nameserver" && net.ParseIP(w[1]) != nil {
			out = append(out, w[1])
		}
	}
	return
}

func termuxFile() string {
	if p := os.Getenv("PREFIX"); filepath.IsAbs(p) {
		return filepath.Join(p, "etc/resolv.conf")
	}
	return ""
}

// proxied turns one DNS question into the command the service knows. A question
// and its answer each have their length in front, as in DNS over TCP.
type proxied struct {
	net.Conn
	asked  []byte
	answer *bytes.Reader
}

func (p *proxied) Write(b []byte) (int, error) {
	p.asked = append(p.asked, b...)
	if len(p.asked) < 2 || len(p.asked)-2 < int(binary.BigEndian.Uint16(p.asked)) {
		return len(b), nil
	}
	// The numbers stand for the network in use, and no special wishes.
	if _, err := fmt.Fprintf(p.Conn, "resnsend 0 0 %s\x00", base64.StdEncoding.EncodeToString(p.asked[2:])); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (p *proxied) Read(b []byte) (int, error) {
	if p.answer == nil {
		a, err := p.receive()
		if err != nil {
			return 0, err
		}
		p.answer = bytes.NewReader(append(binary.BigEndian.AppendUint16(nil, uint16(len(a))), a...))
	}
	return p.answer.Read(b)
}

func (p *proxied) receive() ([]byte, error) {
	var head struct{ Result, Size int32 }
	if err := binary.Read(p.Conn, binary.BigEndian, &head.Result); err != nil {
		return nil, err
	}
	if head.Result < 0 {
		return nil, fmt.Errorf("Android could not look the name up (error %d)", -head.Result)
	}
	if err := binary.Read(p.Conn, binary.BigEndian, &head.Size); err != nil {
		return nil, err
	}
	if head.Size < 12 || head.Size > 65535 || len(p.asked) < 4 {
		return nil, errors.New("Android gave an answer that makes no sense")
	}
	a := make([]byte, head.Size)
	if _, err := io.ReadFull(p.Conn, a); err != nil {
		return nil, err
	}
	copy(a, p.asked[2:4]) // answers it remembers can have the number of another question
	return a, nil
}
