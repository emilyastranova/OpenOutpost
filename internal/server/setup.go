package server

import (
	"net"
	"net/http"
	"slices"
	"strings"
)

// Browsers only allow the app and passkeys at a secure address, and only once
// the device trusts this outpost's certificate. The outpost cannot see whether
// it does, but a page can: it asks for the secure address in the background,
// which fails without a warning. So nobody is sent to an address that greets
// them with one, and no browser is told to go there anyway.

func hostOf(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		return strings.ToLower(h)
	}
	return strings.ToLower(strings.Trim(r.Host, "[]"))
}

// secureURL is the secure address with a name or number. Browsers leave out the
// usual port, so it has to be left out here too.
func (s *Server) secureURL(host string) string {
	if s.opt.HTTPSPort == "443" {
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		return "https://" + host
	}
	return "https://" + net.JoinHostPort(host, s.opt.HTTPSPort)
}

// securePort is what follows a name in a secure address.
func (s *Server) securePort() string {
	if s.opt.HTTPSPort == "443" {
		return ""
	}
	return ":" + s.opt.HTTPSPort
}

// nearURL is the secure address with the name or number a visitor used, or "".
func (s *Server) nearURL(r *http.Request) string {
	h := hostOf(r)
	if s.opt.HTTPSPort == "" || h == "" || strings.ContainsAny(h, " ;,'\"") {
		return ""
	}
	return s.secureURL(h)
}

// atHome reports whether a visitor already uses a secure address that belongs
// to this outpost alone, or that there is no such address.
func (s *Server) atHome(r *http.Request) bool {
	return r.TLS != nil && (s.ownURL() == "" || !s.sharedAddress(r))
}

// betterURL gives the addresses that would serve a visitor better than the one
// they use: the outpost's own, and one for devices that cannot find that name.
// Before the outpost has a name there is none, because naming it changes them.
func (s *Server) betterURL(r *http.Request) (own, near string) {
	h := hostOf(r)
	if s.unnamed() || s.DemoEvery() != "" || h == "localhost" || h == "::1" || strings.HasPrefix(h, "127.") || s.atHome(r) {
		return "", ""
	}
	own = s.ownURL()
	if r.TLS == nil {
		near = s.nearURL(r)
	}
	if own == "" { // not announced on the network
		own = near
	}
	if near == own {
		near = ""
	}
	return own, near
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	d := map[string]any{"Home": s.atHome(r), "Secure": r.TLS != nil, "Own": s.ownURL(), "Near": s.nearURL(r), "Alone": s.ownURL() != ""}
	if d["Own"] == "" {
		d["Own"] = s.nearURL(r)
	}
	if s.auth != nil && d["Own"] != "" {
		d["Fingerprint"], d["Names"] = s.auth.Fingerprint(), append(slices.Clone(s.auth.Base()), s.auth.Extra()...)
		d["Town"], d["Issuer"] = s.townName(), s.config().Name
		if d["Town"] != "" {
			d["Issuer"] = d["Town"]
		}
	}
	s.render(w, r, 200, "setup", "Set up this device", "setup", d)
}
