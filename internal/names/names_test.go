package names

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// serve stands in for the service of Android.
func serve(t *testing.T, path string, result int32) {
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Skip("no such sockets here: ", err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				s, _ := bufio.NewReader(c).ReadString(0)
				w := strings.Fields(strings.TrimSuffix(s, "\x00"))
				if len(w) != 4 || w[0] != "resnsend" {
					return
				}
				q, err := base64.StdEncoding.DecodeString(w[3])
				if err != nil {
					return
				}
				binary.Write(c, binary.BigEndian, result)
				if result < 0 {
					return
				}
				// The header, the question without what follows it, and one address.
				end := 12
				for q[end] != 0 {
					end += int(q[end]) + 1
				}
				end += 5
				a := slices.Clone(q[:end])
				copy(a, []byte{0, 0, 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0})
				if q[end-3] == 1 { // asked for IPv4
					a[7] = 1
					a = append(a, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 192, 0, 2, 7)
				}
				binary.Write(c, binary.BigEndian, int32(len(a)))
				c.Write(a)
			}()
		}
	}()
}

func TestLookup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	good, bad := filepath.Join(t.TempDir(), "s"), filepath.Join(t.TempDir(), "s")
	serve(t, good, 0)
	serve(t, bad, -64)
	r := &net.Resolver{PreferGo: true, Dial: dialer(good, "")}
	if l, err := r.LookupHost(ctx, "library.example."); err != nil || !slices.Equal(l, []string{"192.0.2.7"}) {
		t.Error(l, err)
	}
	r = &net.Resolver{PreferGo: true, Dial: dialer(bad, "")}
	if l, err := r.LookupHost(ctx, "library.example."); err == nil {
		t.Error("an error became", l)
	}
	r = &net.Resolver{PreferGo: true, Dial: dialer(filepath.Join(t.TempDir(), "none"), "")}
	if l, err := r.LookupHost(ctx, "library.example."); err == nil {
		t.Error("nobody answered, but got", l)
	}
}

func TestServers(t *testing.T) {
	f := filepath.Join(t.TempDir(), "resolv.conf")
	os.WriteFile(f, []byte("# comment\nnameserver 192.0.2.1\nnameserver nonsense\noptions x\nnameserver 2001:db8::1\n"), 0o644)
	if l := servers(f); !slices.Equal(l, []string{"192.0.2.1", "2001:db8::1"}) {
		t.Error(l)
	}
}
