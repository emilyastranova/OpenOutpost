// Package certs makes the certificates that let phones treat the outpost as a
// secure site. Browsers only allow offline apps over HTTPS, and a public
// certificate cannot be issued or renewed without the Internet.
//
// Asking people to trust a certificate authority is a lot to ask, so this one
// is limited by name constraints: it can only vouch for this outpost's names
// and private network addresses, never for a bank or an email provider.
package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"openoutpost/internal/store"
)

type Authority struct {
	cert  *x509.Certificate
	key   *ecdsa.PrivateKey
	names []string

	mu   sync.Mutex
	leaf map[string]*tls.Certificate
}

// Load reads the authority from dir, creating it on first use.
func Load(dir, site string, names []string) (*Authority, error) {
	certFile, keyFile := filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key")
	cb, err := os.ReadFile(certFile)
	if errors.Is(err, fs.ErrNotExist) {
		if err := create(dir, certFile, keyFile, site, names); err != nil {
			return nil, err
		}
		cb, err = os.ReadFile(certFile)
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
	a := &Authority{names: names, leaf: map[string]*tls.Certificate{}}
	if a.cert, err = x509.ParseCertificate(c); err != nil {
		return nil, err
	}
	if a.key, err = x509.ParseECPrivateKey(k); err != nil {
		return nil, err
	}
	return a, nil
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

func create(dir, certFile, keyFile, site string, names []string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	var private []*net.IPNet
	for _, c := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "127.0.0.0/8", "fc00::/7", "fe80::/10", "::1/128"} {
		_, n, _ := net.ParseCIDR(c)
		private = append(private, n)
	}
	t := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: site + " (OpenOutpost, local only)"},
		// Wide dates, because either clock may be wrong.
		NotBefore:             time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2049, 12, 31, 0, 0, 0, 0, time.UTC),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign,

		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         names,
		PermittedIPRanges:           private,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err := store.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		return err
	}
	return store.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
}

// DER is the certificate people install on their devices.
func (a *Authority) DER() []byte { return a.cert.Raw }

// TLS returns a config that issues a certificate for whichever local address
// a visitor used, so the outpost keeps working when its address changes.
func (a *Authority) TLS() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: a.get}
}

func (a *Authority) get(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
	var ips []net.IP
	id := "names"
	if host, _, err := net.SplitHostPort(h.Conn.LocalAddr().String()); err == nil {
		if ip := net.ParseIP(host); ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
			ips, id = []net.IP{ip}, ip.String()
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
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
		Subject:      pkix.Name{CommonName: a.names[0]},
		// Apple devices refuse certificates valid for more than 825 days.
		NotBefore:   now.Add(-400 * 24 * time.Hour),
		NotAfter:    now.Add(400 * 24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    a.names,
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
	c := &tls.Certificate{Certificate: [][]byte{der, a.cert.Raw}, PrivateKey: key, Leaf: leaf}
	a.leaf[id] = c
	return c, nil
}
