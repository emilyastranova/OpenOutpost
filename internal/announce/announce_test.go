package announce

import (
	"net"
	"testing"
)

func TestMessages(t *testing.T) {
	const name = "outpost.local"
	q := func(n string) []byte {
		return append([]byte{0, 7, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}, question(n)...)
	}
	if m := parse(q("Outpost.LOCAL"), name); !m.asks || m.id != 7 || m.claims || m.direct {
		t.Errorf("%+v", m)
	}
	if m := parse(q("other.local"), name); m.asks {
		t.Error("answered for another name")
	}
	for _, legacy := range []bool{false, true} {
		if m := parse(answer(name, []net.IP{net.IPv4(10, 0, 0, 1)}, 7, legacy), name); !m.claims || m.asks {
			t.Errorf("%+v", m)
		}
	}
	loop := append([]byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}, 0xc0, 12, 0, 1, 0, 1)
	parse(loop, name)
}

func FuzzParse(f *testing.F) {
	f.Add(answer("outpost.local", []net.IP{net.IPv4(10, 0, 0, 1)}, 1, true))
	f.Fuzz(func(t *testing.T, b []byte) { parse(b, "outpost.local") })
}
