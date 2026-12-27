package certs

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"openoutpost/internal/store"
)

// Several outposts can share one certificate, so that people accept it once
// for a whole town. No key is copied for that. One outpost makes the town's
// certificate, and with it vouches for the certificate that another outpost
// already has: the same name and the same key, signed once more. A device then
// opens the other outpost if it trusts either of the two, and nobody who
// accepted the outpost's own certificate has to do anything.
//
// The town's certificate is limited too: to names that only exist on local
// networks, and to private addresses. What it says about one outpost is
// limited to that outpost's names.

// townNames can never belong to a site on the Internet, except that nobody has
// promised it for lan, which many routers use.
var townNames = []string{"local", "internal", "home.arpa", "lan", "localhost"}

func under(n string, list []string) bool {
	return slices.ContainsFunc(list, func(l string) bool { return n == l || strings.HasSuffix(n, "."+l) })
}

type town struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey // only where the town's certificate was made
	link *x509.Certificate // what it says about this outpost
}

func (a *Authority) townFile(end string) string { return filepath.Join(a.dir, "town"+end) }

func readCert(file string) (*x509.Certificate, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return x509.ParseCertificate(decode(b))
}

// loadTown reads what is there. Without it the outpost still has its own
// certificate, so a damaged file is no reason to stop.
func (a *Authority) loadTown() {
	c, err := readCert(a.townFile(".crt"))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err == nil {
		err = checkTown(c)
	}
	if err != nil {
		log.Print("the town's certificate could not be read: ", err)
		return
	}
	a.town = town{cert: c}
	if b, err := os.ReadFile(a.townFile(".key")); err == nil {
		if k, err := x509.ParseECPrivateKey(decode(b)); err == nil && k.PublicKey.Equal(c.PublicKey) {
			a.town.key = k
		} else {
			log.Print("the key of the town's certificate could not be read")
		}
	}
	if l, err := readCert(a.townFile("-link.crt")); err == nil && a.fits(c, l) == nil {
		a.town.link = l
	}
	if a.town.key != nil && a.town.link == nil {
		if err := a.linkSelf(); err != nil {
			log.Print("the town's certificate: ", err)
		}
	}
}

func save(file, kind string, der []byte, mode os.FileMode) error {
	return store.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), mode)
}

// checkTown makes sure that a certificate from elsewhere is as limited as the
// ones made here, before it is offered to anyone.
func checkTown(c *x509.Certificate) error {
	bad := errors.New("this is not the certificate of a town's outposts")
	if !c.IsCA || !c.BasicConstraintsValid || c.CheckSignatureFrom(c) != nil {
		return bad
	}
	if !c.PermittedDNSDomainsCritical || len(c.PermittedDNSDomains) == 0 || len(c.PermittedIPRanges) == 0 || len(c.UnhandledCriticalExtensions) > 0 {
		return bad
	}
	for _, n := range c.PermittedDNSDomains {
		if !under(n, townNames) {
			return bad
		}
	}
	for _, r := range c.PermittedIPRanges {
		if !slices.ContainsFunc(private(), func(p *net.IPNet) bool { return p.Contains(r.IP) && ones(r) >= ones(p) }) {
			return bad
		}
	}
	return nil
}

func ones(n *net.IPNet) int { o, _ := n.Mask.Size(); return o }

// fits reports whether link vouches for this outpost's present key. The lock
// must be held, or a not be in use yet.
func (a *Authority) fits(root, link *x509.Certificate) error {
	if link.CheckSignatureFrom(root) != nil || !link.IsCA || !a.key.PublicKey.Equal(link.PublicKey) || !bytes.Equal(link.RawSubject, a.cert.RawSubject) {
		return errors.New("this was made for another outpost, or before this one got a new certificate")
	}
	for _, n := range a.base {
		if !under(n, link.PermittedDNSDomains) {
			return errors.New("this does not cover " + n)
		}
	}
	return nil
}

// vouch signs another certificate's name and key, for the names given.
func (t town) vouch(c *x509.Certificate, names []string) ([]byte, error) {
	return x509.CreateCertificate(rand.Reader, limited(&x509.Certificate{
		RawSubject:     c.RawSubject,
		MaxPathLenZero: true,
	}, names), t.cert, c.PublicKey, t.key)
}

func covered(names []string) (out []string) {
	for _, n := range names {
		if under(n, townNames) {
			out = append(out, n)
		}
	}
	return
}

func (a *Authority) linkSelf() error {
	der, err := a.town.vouch(a.cert, covered(a.cert.PermittedDNSDomains))
	if err != nil {
		return err
	}
	return a.setLink(der)
}

func (a *Authority) setLink(der []byte) error {
	l, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	if err := a.fits(a.town.cert, l); err != nil {
		return err
	}
	if err := save(a.townFile("-link.crt"), "CERTIFICATE", der, 0o644); err != nil {
		return err
	}
	a.town.link, a.leaf = l, map[string]*tls.Certificate{}
	return nil
}

// StartTown makes a certificate that other outposts can share, with a new key.
func (a *Authority) StartTown(name string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.town.cert != nil && a.town.key == nil {
		return errors.New("this outpost is part of another town's certificate. Leave that first")
	}
	t := limited(&x509.Certificate{
		Subject:    pkix.Name{CommonName: fmt.Sprintf("%s (OpenOutpost town, local only, %04x)", name, serial().Uint64()&0xffff)},
		MaxPathLen: 1,
	}, townNames)
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	os.Remove(a.townFile("-link.crt"))
	if err := save(a.townFile(".key"), "EC PRIVATE KEY", kb, 0o600); err != nil {
		return err
	}
	if err := save(a.townFile(".crt"), "CERTIFICATE", der, 0o644); err != nil {
		return err
	}
	a.town = town{cert: cert, key: key}
	return a.linkSelf()
}

// Town is the certificate shared with other outposts, or nil, and whether it
// was made here.
func (a *Authority) Town() (c *x509.Certificate, made bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.town.cert, a.town.key != nil
}

// Outside lists the names that the town's certificate does not cover here.
func (a *Authority) Outside() (out []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.town.link == nil {
		return a.cert.PermittedDNSDomains
	}
	for _, n := range a.cert.PermittedDNSDomains {
		if !under(n, a.town.link.PermittedDNSDomains) {
			out = append(out, n)
		}
	}
	return
}

// Coverable reports whether a town's certificate may cover a name.
func Coverable(n string) bool { return under(n, townNames) }

// Candidate reads another outpost's own certificate, and lists the names in
// it that a town's certificate may cover. Being signed with its own key shows
// that whoever sent it has that key.
func Candidate(der []byte) (c *x509.Certificate, names []string, err error) {
	c, err = x509.ParseCertificate(der)
	if err != nil || !c.IsCA || c.CheckSignatureFrom(c) != nil {
		return nil, nil, errors.New("this is not the certificate of an outpost")
	}
	if names = covered(c.PermittedDNSDomains); len(names) == 0 || len(names) > maxExtra+10 {
		return nil, nil, errors.New("this certificate has no names that a town's certificate can cover")
	}
	return c, names, nil
}

// Vouch lets another outpost use the town's certificate, for these names.
func (a *Authority) Vouch(der []byte, names []string) ([]byte, error) {
	c, _, err := Candidate(der)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.town.key == nil {
		return nil, errors.New("the town's certificate was not made here")
	}
	return a.town.vouch(c, covered(names))
}

// CheckTown reads a town's certificate from elsewhere.
func CheckTown(der []byte) (*x509.Certificate, error) {
	c, err := x509.ParseCertificate(der)
	if err == nil {
		err = checkTown(c)
	}
	return c, err
}

// JoinTown starts using a town's certificate, given what it says about this
// outpost.
func (a *Authority) JoinTown(root, link []byte) error {
	r, err := CheckTown(root)
	if err != nil {
		return err
	}
	l, err := x509.ParseCertificate(link)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.town.key != nil {
		return errors.New("this outpost looks after a town's certificate itself")
	}
	if err := a.fits(r, l); err != nil {
		return err
	}
	old := a.town
	if a.town.link != nil && bytes.Equal(a.town.link.Raw, link) {
		return nil
	}
	a.town = town{cert: r}
	if err = save(a.townFile(".crt"), "CERTIFICATE", root, 0o644); err == nil {
		err = a.setLink(link)
	}
	if err != nil {
		a.town = old
	}
	return err
}

// LeaveTown goes back to the outpost's own certificate only. Where the town's
// certificate was made, its key is erased.
func (a *Authority) LeaveTown() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, end := range []string{".key", ".crt", "-link.crt"} {
		if err := os.Remove(a.townFile(end)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	a.town, a.leaf = town{}, map[string]*tls.Certificate{}
	return nil
}

// Parse reads a certificate.
func Parse(der []byte) (*x509.Certificate, error) { return x509.ParseCertificate(der) }

// SameKey reports whether two certificates are for one key.
func SameKey(a, b *x509.Certificate) bool {
	return bytes.Equal(a.RawSubjectPublicKeyInfo, b.RawSubjectPublicKeyInfo)
}
