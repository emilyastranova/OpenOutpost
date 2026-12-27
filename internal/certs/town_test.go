package certs

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
)

func TestTown(t *testing.T) {
	base := []string{"outpost.local", "outpost.internal", "localhost"}
	type place struct {
		*Authority
		dir, at string
	}
	open := func(name string, extra ...string) *place {
		dir := t.TempDir()
		a, err := Load(dir, name, base)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.SetExtra(extra); err != nil {
			t.Fatal(err)
		}
		l, err := tls.Listen("tcp", "127.0.0.1:0", a.TLS())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go func() { c.(*tls.Conn).Handshake(); c.Close() }()
			}
		}()
		return &place{a, dir, l.Addr().String()}
	}
	opens := func(why string, der []byte, p *place, name string, want bool) {
		t.Helper()
		c, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		pool := x509.NewCertPool()
		pool.AddCert(c)
		x, err := tls.Dial("tcp", p.at, &tls.Config{RootCAs: pool, ServerName: name})
		if err == nil {
			x.Close()
		}
		if (err == nil) != want {
			t.Errorf("%s, %s: %v", why, name, err)
		}
	}
	cedar, birch := open("Cedar", "cedar-aaaa.local"), open("Birch", "birch-bbbb.local", "birch.lan", "birch.example.org")
	oldCedar, oldBirch := cedar.DER(), birch.DER()
	if err := cedar.StartTown("Moab"); err != nil {
		t.Fatal(err)
	}
	root := cedar.DER()
	if bytes.Equal(root, oldCedar) {
		t.Fatal("still hands out its own certificate")
	}
	opens("town", root, cedar, "cedar-aaaa.local", true)
	opens("town, before joining", root, birch, "birch-bbbb.local", false)

	_, names, err := Candidate(birch.Own())
	if err != nil || len(names) != 5 {
		t.Fatal(names, err)
	}
	link, err := cedar.Vouch(birch.Own(), names)
	if err != nil {
		t.Fatal(err)
	}
	if cedar.JoinTown(root, link) == nil {
		t.Error("took what was made for another outpost")
	}
	if err := birch.JoinTown(root, link); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(birch.DER(), root) || !bytes.Equal(birch.Own(), oldBirch) {
		t.Error("wrong certificates")
	}
	if o := birch.Outside(); len(o) != 1 || o[0] != "birch.example.org" {
		t.Error(o)
	}
	for _, n := range []string{"outpost.local", "localhost", "127.0.0.1", "birch-bbbb.local", "birch.lan"} {
		opens("town", root, birch, n, true)
		opens("accepted before it joined", oldBirch, birch, n, true)
	}
	opens("town", root, birch, "birch.example.org", false)
	opens("its own", oldBirch, birch, "birch.example.org", true)
	opens("accepted before the town", oldCedar, cedar, "cedar-aaaa.local", true)
	opens("another outpost's own", oldCedar, birch, "outpost.local", false)

	// What Birch was given does not let it pass for Cedar.
	birch.SetExtra([]string{"birch-bbbb.local", "cedar-aaaa.local"})
	opens("an outpost that claims another's name", root, birch, "cedar-aaaa.local", false)
	opens("its own name still", root, birch, "birch-bbbb.local", true)

	// It is all still there after a restart, and a new name here is covered at once.
	again, err := Load(cedar.dir, "Cedar", base)
	if _, made := again.Town(); err != nil || !made || !bytes.Equal(again.DER(), root) {
		t.Error("lost in a restart", err)
	}
	cedar.SetExtra([]string{"moab-aaaa.local"})
	opens("a new name", root, cedar, "moab-aaaa.local", true)
	if again, err = Load(birch.dir, "Birch", base); err != nil || !bytes.Equal(again.DER(), root) {
		t.Error("lost in a restart", err)
	}

	// A new key has to be vouched for again. Until then people get its own.
	if err := birch.Renew("Birch"); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(birch.DER(), root) || birch.JoinTown(root, link) == nil {
		t.Error("the old answer fits a new key")
	}
	opens("town, new key", root, birch, "outpost.local", false)
	opens("its own, new key", birch.DER(), birch, "outpost.local", true)
	_, names, _ = Candidate(birch.Own())
	if link, err = cedar.Vouch(birch.Own(), names); err == nil {
		err = birch.JoinTown(root, link)
	}
	opens("town, vouched for again", root, birch, "outpost.local", true)

	if birch.StartTown("Other") == nil {
		t.Error("made a town's certificate while part of another")
	}
	if _, err := birch.Vouch(oldCedar, names); err == nil {
		t.Error("vouched without the key")
	}
	if _, err := CheckTown(oldBirch); err == nil {
		t.Error("example.org passed for a town's name")
	}
	if err := cedar.LeaveTown(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cedar.dir, "town.key")); err == nil {
		t.Error("the key is still there")
	}
	opens("after leaving", root, cedar, "moab-aaaa.local", false)
	opens("others stay", root, birch, "outpost.local", true)
	opens("after leaving, its own", cedar.DER(), cedar, "moab-aaaa.local", true)
}
