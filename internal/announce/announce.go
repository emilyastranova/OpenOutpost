// Package announce answers for the outpost's name on the local network, so
// that phones and computers can open outpost.local without any setup. It
// speaks just enough multicast DNS (RFC 6762) for one name. Passkeys depend
// on it, because browsers tie them to a name and refuse plain numbers.
package announce

import (
	"encoding/binary"
	"log"
	"net"
	"strings"
	"sync"
	"time"
)

var group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

const (
	typeA    = 1
	typeNSEC = 47
	typeAny  = 255
	classIn  = 1
	top      = 0x8000 // "only record of its kind" in answers, "answer me directly" in questions
	ttl      = 120
)

type Responder struct {
	name string // without the final dot
	only net.IP // nil for every address of this computer

	mu    sync.Mutex
	conns map[string]*net.UDPConn // by interface name
	taken bool
	stop  chan struct{}
}

// Start answers for name until Close. only limits it to one address.
func Start(name string, only net.IP) *Responder {
	r := &Responder{name: strings.ToLower(name), only: only, conns: map[string]*net.UDPConn{}, stop: make(chan struct{})}
	go func() {
		for {
			r.listen() // networks come and go
			select {
			case <-r.stop:
				return
			case <-time.After(30 * time.Second):
			}
		}
	}()
	return r
}

func (r *Responder) Close() {
	close(r.stop)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.conns {
		c.Close()
	}
	r.conns = nil
}

func (r *Responder) listen() {
	ifs, err := net.Interfaces()
	if err != nil {
		return
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || len(r.addrs(i.Name)) == 0 {
			continue
		}
		r.mu.Lock()
		if r.conns == nil || r.conns[i.Name] != nil {
			r.mu.Unlock()
			continue
		}
		c, err := net.ListenMulticastUDP("udp4", &i, group)
		if err == nil {
			r.conns[i.Name] = c
		}
		r.mu.Unlock()
		if err == nil {
			go r.serve(i.Name, c)
			go r.probe(i.Name, c)
		}
	}
}

func (r *Responder) addrs(iface string) (out []net.IP) {
	i, err := net.InterfaceByName(iface)
	if err != nil {
		return nil
	}
	l, _ := i.Addrs()
	for _, a := range l {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && (r.only == nil || r.only.Equal(n.IP)) {
			out = append(out, n.IP.To4())
		}
	}
	return
}

// probe asks whether another device has the name, and then announces it.
func (r *Responder) probe(iface string, c *net.UDPConn) {
	q := append([]byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}, question(r.name)...)
	for range 3 {
		c.WriteToUDP(q, group)
		time.Sleep(250 * time.Millisecond)
	}
	if !r.isTaken() {
		c.WriteToUDP(answer(r.name, r.addrs(iface), 0, false), group)
	}
}

func (r *Responder) isTaken() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.taken
}

func (r *Responder) serve(iface string, c *net.UDPConn) {
	defer func() {
		c.Close()
		r.mu.Lock()
		if r.conns[iface] == c {
			delete(r.conns, iface)
		}
		r.mu.Unlock()
	}()
	b := make([]byte, 9000)
	for {
		n, from, err := c.ReadFromUDP(b)
		if err != nil {
			return
		}
		m := parse(b[:n], r.name)
		mine := r.addrs(iface)
		if len(mine) == 0 {
			return // the network is gone
		}
		if m.claims && !r.own(from.IP) {
			r.mu.Lock()
			if !r.taken {
				r.taken = true
				log.Printf("Another device (%s) already answers for %s, so this outpost will not. Use its number instead, and passkeys only on this computer.", from.IP, r.name)
			}
			r.mu.Unlock()
		}
		if !m.asks || r.isTaken() {
			continue
		}
		to, legacy := group, from.Port != group.Port
		if legacy || m.direct {
			to = from
		}
		id := uint16(0)
		if legacy {
			id = m.id
		}
		c.WriteToUDP(answer(r.name, mine, id, legacy), to)
	}
}

func (r *Responder) own(ip net.IP) bool {
	l, _ := net.InterfaceAddrs()
	for _, a := range l {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// --- Messages -------------------------------------------------------------

type message struct {
	id     uint16
	asks   bool // for our name
	direct bool // and wants the answer sent straight back
	claims bool // says it has our name
}

func parse(b []byte, name string) (m message) {
	if len(b) < 12 {
		return
	}
	m.id = binary.BigEndian.Uint16(b)
	response := b[2]&0x80 != 0
	qs, as := int(binary.BigEndian.Uint16(b[4:])), int(binary.BigEndian.Uint16(b[6:]))
	p := 12
	for range qs {
		n, next, ok := readName(b, p)
		if !ok || next+4 > len(b) {
			return
		}
		t, class := binary.BigEndian.Uint16(b[next:]), binary.BigEndian.Uint16(b[next+2:])
		p = next + 4
		// AAAA is answered too, with the news that there is only an A.
		if !response && strings.EqualFold(n, name) && class&^top == classIn && (t == typeA || t == 28 || t == typeAny) {
			m.asks, m.direct = true, m.direct || class&top != 0
		}
	}
	for range as {
		n, next, ok := readName(b, p)
		if !ok || next+10 > len(b) {
			return
		}
		t, life, size := binary.BigEndian.Uint16(b[next:]), binary.BigEndian.Uint32(b[next+4:]), int(binary.BigEndian.Uint16(b[next+8:]))
		p = next + 10 + size
		if response && t == typeA && life > 0 && strings.EqualFold(n, name) {
			m.claims = true
		}
	}
	return
}

func readName(b []byte, p int) (name string, next int, ok bool) {
	var parts []string
	total := 0
	for jumps := 0; ; {
		if p >= len(b) {
			return "", 0, false
		}
		n := int(b[p])
		switch {
		case n == 0:
			if next == 0 {
				next = p + 1
			}
			return strings.Join(parts, "."), next, true
		case n&0xc0 == 0xc0:
			if p+1 >= len(b) || jumps > 10 {
				return "", 0, false
			}
			if next == 0 {
				next = p + 2
			}
			p, jumps = (n&0x3f)<<8|int(b[p+1]), jumps+1
		case n&0xc0 != 0 || p+1+n > len(b) || total+n > 255:
			return "", 0, false
		default:
			parts, total, p = append(parts, string(b[p+1:p+1+n])), total+n+1, p+1+n
		}
	}
}

func writeName(name string) (b []byte) {
	for _, l := range strings.Split(name, ".") {
		b = append(append(b, byte(len(l))), l...)
	}
	return append(b, 0)
}

func question(name string) []byte {
	return append(writeName(name), 0, typeA, 0, classIn)
}

func answer(name string, ips []net.IP, id uint16, legacy bool) []byte {
	b := binary.BigEndian.AppendUint16(nil, id)
	b = append(b, 0x84, 0) // an answer, from who is in charge of the name
	class, qs := uint16(classIn|top), 0
	if legacy { // plain DNS programs expect their question back
		class, qs = classIn, 1
	}
	for _, n := range []int{qs, len(ips), 0, 1} {
		b = binary.BigEndian.AppendUint16(b, uint16(n))
	}
	if legacy {
		b = append(b, question(name)...)
	}
	record := func(t uint16, data []byte) {
		b = append(b, writeName(name)...)
		b = binary.BigEndian.AppendUint16(b, t)
		b = binary.BigEndian.AppendUint16(b, class)
		b = binary.BigEndian.AppendUint32(b, ttl)
		b = append(binary.BigEndian.AppendUint16(b, uint16(len(data))), data...)
	}
	for _, ip := range ips {
		record(typeA, ip.To4())
	}
	record(typeNSEC, append(writeName(name), 0, 1, 0x40)) // nothing but an A
	return b
}
