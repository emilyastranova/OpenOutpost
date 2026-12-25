package certs

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestNames(t *testing.T) {
	dir := t.TempDir()
	base := []string{"outpost.local", "localhost"}
	a, err := Load(dir, "Test", base)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", a.TLS())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	trust := func() *x509.CertPool { // a device that accepts the certificate now
		c, err := x509.ParseCertificate(a.DER())
		if err != nil {
			t.Fatal(err)
		}
		p := x509.NewCertPool()
		p.AddCert(c)
		return p
	}
	check := func(why string, p *x509.CertPool, name string, want bool) {
		t.Helper()
		c, err := tls.Dial("tcp", l.Addr().String(), &tls.Config{RootCAs: p, ServerName: name})
		if err == nil {
			c.Close()
		}
		if (err == nil) != want {
			t.Errorf("%s, %s: %v", why, name, err)
		}
	}
	first := trust()
	check("first", first, "outpost.local", true)
	check("first", first, "library.lan", false)

	if err := a.SetExtra([]string{"Library.LAN.", "library.lan", "help.example.org", "outpost.local"}); err != nil {
		t.Fatal(err)
	}
	if n := a.Extra(); len(n) != 2 || n[0] != "library.lan" {
		t.Error(n)
	}
	second := trust()
	for _, n := range []string{"outpost.local", "localhost", "127.0.0.1"} {
		check("accepted before the change", first, n, true)
		check("accepted after the change", second, n, true)
	}
	check("accepted before the change", first, "library.lan", false)
	check("accepted after the change", second, "library.lan", true)
	check("accepted after the change", second, "LIBRARY.lan", true)
	check("accepted after the change", second, "help.example.org", true)
	check("accepted after the change", second, "example.org", false)

	before := a.DER()
	if a.SetExtra([]string{"library.lan", "help.example.org"}); !bytes.Equal(before, a.DER()) {
		t.Error("saving the same names made a new certificate")
	}
	b, err := Load(dir, "Test", base)
	if err != nil || !bytes.Equal(b.DER(), before) || len(b.Extra()) != 2 {
		t.Error("names were lost in a restart", err)
	}

	if err := a.Renew("Test"); err != nil {
		t.Fatal(err)
	}
	check("the old key", second, "outpost.local", false)
	check("the new key", trust(), "library.lan", true)
	a.SetExtra(nil)
	check("removed", trust(), "library.lan", false)

	// The power goes out between saving the key and the certificate.
	other, _ := Load(t.TempDir(), "Other", base)
	k, _ := os.ReadFile(filepath.Join(other.dir, "ca.key"))
	os.WriteFile(filepath.Join(dir, "ca.key"), k, 0o600)
	c, err := Load(dir, "Test", base)
	if err != nil || !c.key.PublicKey.Equal(c.cert.PublicKey) {
		t.Error("a mismatched pair was kept", err)
	}
	if st, _ := os.Stat(filepath.Join(dir, "ca.key")); st.Mode().Perm() != 0o600 {
		t.Error("the key is readable by others")
	}
}

func TestCheckName(t *testing.T) {
	for _, n := range []string{"library.lan", "a.b.local", "xn--bcher-kva.local", "outpost.example.co.uk", "host.tail1234.ts.net"} {
		if got, err := CheckName(n); err != nil || got != n {
			t.Error(n, got, err)
		}
	}
	for _, n := range []string{"", "com", "co.uk", "com.au", "*.lan", "192.168.0.5", net.IPv6loopback.String(), "https://a.lan", "a.lan:8443", "a..lan", "-a.lan", "bücher.local", "a b.lan", "a.lan\n", "1.2.3"} {
		if got, err := CheckName(n); err == nil && n != "a.lan\n" {
			t.Error("accepted", n, got)
		}
	}
}
