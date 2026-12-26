package server

import (
	"crypto/tls"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"strings"
	"sync"
)

// ParseProxies reads the addresses of proxies in front of the outpost, such as
// "127.0.0.1, 10.0.0.0/8".
func ParseProxies(list string) (out []netip.Prefix, err error) {
	for _, x := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' }) {
		p, err := netip.ParsePrefix(x)
		if err != nil {
			a, err := netip.ParseAddr(x)
			if err != nil {
				return nil, fmt.Errorf("%q is not an address such as 127.0.0.1 or 10.0.0.0/8", x)
			}
			p = netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen())
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

var proxyHint sync.Once

// behindProxy makes a request look as it did to the proxy that passed it on.
// Anyone can send these headers, so only known proxies are believed.
func (s *Server) behindProxy(r *http.Request) *http.Request {
	from := r.Header.Values("X-Forwarded-For")
	if len(from) == 0 {
		return r
	}
	known := func(a netip.Addr) bool {
		for _, p := range s.opt.Proxies {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	at, err := netip.ParseAddr(clientIP(r))
	if err != nil || !known(at.Unmap()) {
		if len(s.opt.Proxies) == 0 {
			proxyHint.Do(func() {
				log.Printf("A request says that it came through a proxy at %s. If that is yours, start with -proxy %s, or all visitors count as one.", clientIP(r), clientIP(r))
			})
		}
		return r
	}
	// Each proxy adds the address it heard from at the end. The last one that
	// is not a proxy is the visitor. What is before it could be made up.
	hops := strings.Split(strings.Join(from, ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		at = a.Unmap()
		if !known(at) {
			break
		}
	}
	r = r.WithContext(r.Context()) // a copy
	r.RemoteAddr = netip.AddrPortFrom(at, 0).String()
	if r.TLS == nil && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		r.TLS = &tls.ConnectionState{} // encrypted as far as the visitor can tell
	}
	return r
}

// visitor is what limits count by. One home or server usually has a whole /64 of
// IPv6 addresses.
func visitor(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil || a.Unmap().Is4() {
		return ip
	}
	p, _ := a.WithZone("").Prefix(64)
	return p.String()
}
