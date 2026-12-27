// Package certs makes the certificates that let phones treat the outpost as a
// secure site. Browsers only allow offline apps over HTTPS, and a public
// certificate cannot be issued or renewed without the Internet.
//
// Asking people to trust a certificate authority is a lot to ask, so this one
// is limited by name constraints: it can only vouch for this outpost's names
// and private network addresses, never for a bank or an email provider.
//
// The operator can add names. That takes a new certificate, because the limits
// are part of it, but the key stays the same. Devices that accepted an earlier
// one go on working at the names it had, as long as they are never shown a
// name it did not have. So each added name gets a server certificate of its own.
package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/store"
)

type Authority struct {
	dir  string
	base []string // names every outpost has

	mu   sync.Mutex
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	leaf map[string]*tls.Certificate
	town town // shared with other outposts, see town.go
}

func (a *Authority) files() (cert, key string) {
	return filepath.Join(a.dir, "ca.crt"), filepath.Join(a.dir, "ca.key")
}

// Load reads the authority from dir, creating it on first use.
func Load(dir, site string, names []string) (*Authority, error) {
	a := &Authority{dir: dir, base: names, leaf: map[string]*tls.Certificate{}}
	certFile, keyFile := a.files()
	cb, err := os.ReadFile(certFile)
	if errors.Is(err, fs.ErrNotExist) {
		return a, a.Renew(site)
	}
	if err != nil {
		return nil, err
	}
	kb, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, err
	}
	c, k := decode(cb), decode(kb)
	if c == nil || k == nil {
		return nil, errors.New("certs: could not read " + dir)
	}
	if a.cert, err = x509.ParseCertificate(c); err != nil {
		return nil, err
	}
	if a.key, err = x509.ParseECPrivateKey(k); err != nil {
		return nil, err
	}
	if !a.key.PublicKey.Equal(a.cert.PublicKey) {
		// The power went out while a new pair was being saved.
		if err := a.issue(a.key, a.cert.Subject, a.cert.PermittedDNSDomains); err != nil {
			return nil, err
		}
	}
	a.loadTown()
	return a, nil
}

// Extra lists the names the operator added.
func (a *Authority) Extra() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.extra()
}

func (a *Authority) extra() (out []string) {
	if a.cert == nil {
		return nil
	}
	for _, n := range a.cert.PermittedDNSDomains {
		if !slices.Contains(a.base, n) {
			out = append(out, n)
		}
	}
	return
}

// Base lists the names every outpost has.
func (a *Authority) Base() []string { return a.base }

// SetExtra replaces the added names. Devices have to accept the new
// certificate to use a name they have not seen, and only for that.
func (a *Authority) SetExtra(names []string) error {
	var add []string
	for _, n := range names {
		n, err := CheckName(n)
		if err != nil {
			return err
		}
		if !slices.Contains(a.base, n) && !slices.Contains(add, n) {
			add = append(add, n)
		}
	}
	if len(add) > maxExtra {
		return fmt.Errorf("add up to %d names", maxExtra)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if slices.Equal(add, a.extra()) {
		return nil
	}
	return a.issue(a.key, a.cert.Subject, append(slices.Clone(a.base), add...))
}

// Renew starts over with a new key. Every device has to accept it again.
func (a *Authority) Renew(site string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// The number tells an old and a new one apart in a device's settings.
	name := pkix.Name{CommonName: fmt.Sprintf("%s (OpenOutpost, local only, %04x)", site, serial().Uint64()&0xffff)}
	return a.issue(key, name, append(slices.Clone(a.base), a.extra()...))
}

const maxExtra = 20

// Second-level names that belong to a whole country's sites.
var shared = []string{"ac", "co", "com", "edu", "go", "gob", "gov", "govt", "ltd", "me", "mil", "ne", "net", "nom", "or", "org", "plc", "sch"}

// CheckName tidies a name, or says why it cannot be used. A certificate
// covers everything under a name too, so "com" would cover far too much.
func CheckName(n string) (string, error) {
	n = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n)), ".")
	if net.ParseIP(n) != nil {
		return "", fmt.Errorf("%s is a number. Private addresses already work, and others cannot be added", n)
	}
	if strings.ContainsAny(n, "/:") {
		return "", fmt.Errorf("write only the name, without http:// or a port, such as library.lan")
	}
	l := strings.Split(n, ".")
	for _, p := range l {
		if p == "" || len(p) > 63 || len(n) > 253 || p[0] == '-' || p[len(p)-1] == '-' || strings.Trim(p, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return "", fmt.Errorf("“%s” is not a name that can be used. Use letters without accents, numbers and hyphens, such as library.lan", n)
		}
	}
	last := l[len(l)-1]
	if len(l) < 2 || strings.Trim(last, "0123456789") == "" {
		return "", fmt.Errorf("“%s” needs an ending, such as %s.local or %s.lan", n, l[0], l[0])
	}
	if len(l) == 2 && len(last) == 2 && slices.Contains(shared, l[0]) {
		return "", fmt.Errorf("“%s” would cover every site under it. Add the full name of this outpost", n)
	}
	return n, nil
}

func decode(b []byte) []byte {
	if p, _ := pem.Decode(b); p != nil {
		return p.Bytes
	}
	return nil
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	return n
}

func private() (out []*net.IPNet) {
	for _, c := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "127.0.0.0/8", "fc00::/7", "fe80::/10", "::1/128"} {
		_, n, _ := net.ParseCIDR(c)
		out = append(out, n)
	}
	return
}

// limited makes t an authority for these names and private addresses only.
func limited(t *x509.Certificate, names []string) *x509.Certificate {
	t.SerialNumber = serial()
	// Wide dates, because either clock may be wrong.
	t.NotBefore = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	t.NotAfter = time.Date(2049, 12, 31, 0, 0, 0, 0, time.UTC)
	t.IsCA, t.BasicConstraintsValid, t.KeyUsage = true, true, x509.KeyUsageCertSign
	t.PermittedDNSDomainsCritical, t.PermittedDNSDomains, t.PermittedIPRanges = true, names, private()
	return t
}

// issue makes the authority's certificate, saves it and starts using it.
func (a *Authority) issue(key *ecdsa.PrivateKey, subject pkix.Name, names []string) error {
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return err
	}
	t := limited(&x509.Certificate{Subject: pkix.Name{CommonName: subject.CommonName}, MaxPathLenZero: true}, names)
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	certFile, keyFile := a.files()
	if err := store.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		return err
	}
	if err := store.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return err
	}
	a.cert, a.key, a.leaf = cert, key, map[string]*tls.Certificate{}
	if a.town.key != nil {
		return a.linkSelf()
	}
	if a.town.link != nil && a.fits(a.town.cert, a.town.link) != nil {
		a.town.link = nil // the key is new, so the town has to vouch for it again
	}
	return nil
}

// DER is the certificate people install on their devices: the town's if the
// outpost has a share in one, or else its own.
func (a *Authority) DER() []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.town.link != nil {
		return a.town.cert.Raw
	}
	return a.cert.Raw
}

// Own is the outpost's own certificate.
func (a *Authority) Own() []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cert.Raw
}

// Fingerprint is the SHA-256 of a certificate, as devices show it.
func Fingerprint(der []byte) string {
	return strings.ReplaceAll(fmt.Sprintf("% X", sha256.Sum256(der)), " ", ":")
}

func (a *Authority) Fingerprint() string { return Fingerprint(a.DER()) }

// TLS returns a config that issues a certificate for whichever local address
// a visitor used, so the outpost keeps working when its address changes.
func (a *Authority) TLS() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: a.get}
}

func (a *Authority) get(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
	var ips []net.IP
	id, names := "names", a.base
	if host, _, err := net.SplitHostPort(h.Conn.LocalAddr().String()); err == nil {
		if ip := net.ParseIP(host); ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
			ips, id = []net.IP{ip}, ip.String()
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if n := strings.ToLower(h.ServerName); slices.Contains(a.extra(), n) {
		id, names, ips = "name "+n, []string{n}, nil
	}
	now := time.Now()
	if c := a.leaf[id]; c != nil && now.After(c.Leaf.NotBefore) && now.Before(c.Leaf.NotAfter.Add(-30*24*time.Hour)) {
		return c, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	t := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: names[0]},
		// Apple devices refuse certificates valid for more than 825 days.
		NotBefore:   now.Add(-400 * 24 * time.Hour),
		NotAfter:    now.Add(400 * 24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    names,
		IPAddresses: ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, a.cert, key.Public(), a.key)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	next := a.cert.Raw
	if a.town.link != nil {
		next = a.town.link.Raw // a device that knows only a.cert finds it by its name
	}
	c := &tls.Certificate{Certificate: [][]byte{der, next}, PrivateKey: key, Leaf: leaf}
	a.leaf[id] = c
	return c, nil
}
