package accounts

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccounts(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ann, rec, err := s.Create(" Ann-Lee ", "correct horse")
	if err != nil || ann.Username != "ann-lee" {
		t.Fatal(ann, err)
	}
	for _, bad := range [][2]string{{"ann-lee", "long enough"}, {"annlee", "long enough"}, {"ann lee", "long enough"}, {"A", "long enough"}, {"<b>", "long enough"}, {"Bo", "short"}, {"bobby-tables", "bobby tables"}} {
		if _, _, err := s.Create(bad[0], bad[1]); err == nil {
			t.Error("accepted", bad)
		}
	}
	if _, err := s.SignIn("ANN LEE", "correct horse"); err != nil {
		t.Error(err)
	}
	for _, bad := range [][2]string{{"Ann Lee", "wrong"}, {"", "decoy"}, {"Nobody", "decoy"}} {
		if a, err := s.SignIn(bad[0], bad[1]); err != ErrSignIn || a != nil {
			t.Error("signed in as", bad, a)
		}
	}
	one, _ := s.Start(ann.ID, true)
	two, _ := s.Start(ann.ID, false)
	if s.Session(one) == nil || s.Session(two).ID != ann.ID || s.Session(strings.Repeat("0", 64)) != nil {
		t.Error("sessions are mixed up")
	}
	b, _ := os.ReadFile(filepath.Join(dir, "accounts.json"))
	for _, secret := range []string{one, "correct horse", rec} {
		if strings.Contains(string(b), secret) {
			t.Error("a secret is stored as it is")
		}
	}
	if s, err = Open(dir); err != nil || s.Session(one) == nil {
		t.Fatal("not signed in after a restart", err)
	}
	if err := s.SetPassword(ann.ID, "battery staple", one); err != nil || s.Session(one) == nil || s.Session(two) != nil {
		t.Error("changing the password should sign out only other devices", err)
	}
	_, next, err := s.Recover("ann lee", strings.ToUpper(rec), "third password")
	if err != nil || s.Session(one) != nil {
		t.Error("recovery", err)
	}
	if _, _, err := s.Recover("ann lee", rec, "fourth password"); err != ErrRecovery {
		t.Error("a recovery code worked twice")
	}
	if _, _, err := s.Recover("ann lee", next, "short"); err == nil {
		t.Error("recovery took a weak password")
	}
	s.Suspend(ann.ID, true)
	if _, err := s.SignIn("Ann Lee", "third password"); err != ErrSuspended {
		t.Error(err)
	}
	if _, err := s.Start(ann.ID, true); err == nil {
		t.Error("a suspended account got a session")
	}
}

func TestRights(t *testing.T) {
	s, _ := Open(t.TempDir())
	ann, _, _ := s.Create("Ann", "long enough")
	bo, _, _ := s.Create("bo-berg", "long enough")
	if c, _ := s.Claim("a", ann); c != "" {
		t.Error("an account needs no code")
	}
	c, _ := s.Claim("b", nil)
	s.Claim("c", nil)
	for _, x := range []struct {
		thing string
		who   *Account
		code  string
		want  string
	}{{"a", ann, "", Own}, {"a", bo, "", None}, {"a", nil, c, None}, {"b", nil, strings.ToUpper(c), ByCode}, {"b", nil, "", None}, {"c", nil, c, None}, {"unknown", ann, "x", None}} {
		if got := s.Right(x.thing, x.who, x.code); got != x.want {
			t.Errorf("%+v: %q", x, got)
		}
	}
	ids, err := s.Helpers("bo berg, Ann")
	if err != nil || len(ids) != 2 || s.Usernames(ids) != "bo-berg, ann" {
		t.Error(ids, err)
	}
	if _, err := s.Helpers("Cy"); err == nil {
		t.Error("an unknown helper was accepted")
	}
	s.SetOwner("a", func(o *Owner) { o.Helpers = ids })
	if s.Right("a", bo, "") != Helper {
		t.Error("a helper cannot help")
	}
	s.Delete(ann.ID)
	if again, _, _ := s.Create("Ann", "long enough"); s.Right("a", again, "") != None {
		t.Error("a new account took over an old one's things")
	}
}

func TestPasskeys(t *testing.T) {
	s, _ := Open(t.TempDir())
	ann, _, _ := s.Create("Ann", "long enough")
	bo, _, _ := s.Create("Bo", "long enough")
	const site, origin = "outpost.local", "https://outpost.local:8443"
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	id := []byte("credential")
	auth := func(site string, flags byte, extra []byte) []byte {
		h := sha256.Sum256([]byte(site))
		return append(append(h[:], flags, 0, 0, 0, 0), extra...)
	}
	client := func(kind, ch, origin string) string {
		return raw.EncodeToString([]byte(`{"type":"` + kind + `","challenge":"` + ch + `","origin":"` + origin + `"}`))
	}
	made := append(append(make([]byte, 16), 0, byte(len(id))), id...)
	add := func(who, ch string) error {
		return s.AddPasskey(who, Proof{ID: raw.EncodeToString(id), PublicKey: raw.EncodeToString(pub), ClientData: client("webauthn.create", ch, origin), AuthData: raw.EncodeToString(auth(site, 0x45, made))}, site, origin)
	}
	if add(bo.ID, s.Challenge(ann.ID)) == nil {
		t.Error("someone else's challenge was accepted")
	}
	if err := add(ann.ID, s.Challenge(ann.ID)); err != nil {
		t.Fatal(err)
	}
	if add(bo.ID, s.Challenge(bo.ID)) == nil {
		t.Error("the same passkey was added twice")
	}
	sign := func(ch, kind, origin, at string, flags byte, signer *ecdsa.PrivateKey) (*Account, error) {
		a, c := auth(at, flags, nil), client(kind, ch, origin)
		cb, _ := raw.DecodeString(c)
		sum := sha256.Sum256(cb)
		m := sha256.Sum256(append(a[:len(a):len(a)], sum[:]...))
		sig, _ := ecdsa.SignASN1(rand.Reader, signer, m[:])
		return s.PasskeySignIn(Proof{ID: raw.EncodeToString(id), ClientData: c, AuthData: raw.EncodeToString(a), Signature: raw.EncodeToString(sig)}, site, origin1)
	}
	ch := s.Challenge("")
	if a, err := sign(ch, "webauthn.get", origin, site, 5, k); err != nil || a.ID != ann.ID {
		t.Fatal(a, err)
	}
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	for name, f := range map[string]func() (*Account, error){
		"replay":        func() (*Account, error) { return sign(ch, "webauthn.get", origin, site, 5, k) },
		"made up":       func() (*Account, error) { return sign("AAAA", "webauthn.get", origin, site, 5, k) },
		"wrong origin":  func() (*Account, error) { return sign(s.Challenge(""), "webauthn.get", "https://evil", site, 5, k) },
		"wrong site":    func() (*Account, error) { return sign(s.Challenge(""), "webauthn.get", origin, "evil", 5, k) },
		"wrong kind":    func() (*Account, error) { return sign(s.Challenge(""), "webauthn.create", origin, site, 5, k) },
		"no check":      func() (*Account, error) { return sign(s.Challenge(""), "webauthn.get", origin, site, 1, k) },
		"other key":     func() (*Account, error) { return sign(s.Challenge(""), "webauthn.get", origin, site, 5, other) },
		"for adding it": func() (*Account, error) { return sign(s.Challenge(ann.ID), "webauthn.get", origin, site, 5, k) },
	} {
		if a, err := f(); err == nil || a != nil {
			t.Error(name, "was accepted")
		}
	}
}

func TestWithoutPassword(t *testing.T) {
	s, _ := Open(t.TempDir())
	const site = "outpost.local"
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	proof := func(cred, ch string) Proof {
		h := sha256.Sum256([]byte(site))
		auth := append(append(append(h[:], 0x45, 0, 0, 0, 0), append(make([]byte, 16), 0, byte(len(cred)))...), cred...)
		return Proof{ID: raw.EncodeToString([]byte(cred)), PublicKey: raw.EncodeToString(pub), AuthData: raw.EncodeToString(auth),
			ClientData: raw.EncodeToString([]byte(`{"type":"webauthn.create","challenge":"` + ch + `","origin":"` + origin1 + `"}`))}
	}
	id, name, ch, err := s.Join("Ann Lee ")
	if err == nil {
		t.Error("a username with a space was accepted")
	}
	if id, name, ch, err = s.Join("Ann-Lee"); err != nil || name != "ann-lee" {
		t.Fatal(name, err)
	}
	if _, _, err := s.CreateWithPasskey(id, "someone-else", proof("one", ch), site, origin1); err == nil {
		t.Error("the username was swapped")
	}
	id, name, ch, _ = s.Join("ann-lee")
	_, _, late, _ := s.Join("ann-lee")
	ann, rec, err := s.CreateWithPasskey(id, name, proof("one", ch), site, origin1)
	if err != nil || ann.ID != id || len(ann.Passkeys) != 1 || ann.Password != "" {
		t.Fatal(ann, err)
	}
	if _, _, err := s.CreateWithPasskey(id, name, proof("two", late), site, origin1); err == nil {
		t.Error("the account was made twice")
	}
	if _, _, _, err := s.Join("ann.lee"); err == nil {
		t.Error("a taken username was offered")
	}
	id, name, ch, _ = s.Join("bo")
	if _, _, err := s.CreateWithPasskey(id, name, proof("one", ch), site, origin1); err == nil || s.ByName("bo") != nil {
		t.Error("one passkey opened two accounts")
	}
	for _, p := range []string{"", "decoy", "ann-lee"} {
		if a, _ := s.SignIn("ann-lee", p); a != nil || s.Matches(ann.ID, p) {
			t.Error("signed in without a password, using", p)
		}
	}
	if s.RemovePasskey(ann.ID, ann.Passkeys[0].ID) == nil {
		t.Error("the only way in was removed")
	}
	s.SetPassword(ann.ID, "long enough", "")
	if _, err := s.SignIn("ann-lee", "long enough"); err != nil {
		t.Error(err)
	}
	if err := s.DropPassword(ann.ID); err != nil {
		t.Error(err)
	}
	s.SetPassword(ann.ID, "long enough", "")
	if err := s.RemovePasskey(ann.ID, ann.Passkeys[0].ID); err != nil || s.DropPassword(ann.ID) == nil {
		t.Error("the only way in was removed", err)
	}
	if _, _, err := s.Recover("ann-lee", rec, ""); err != nil || s.Matches(ann.ID, "long enough") {
		t.Error("recovery kept the old password", err)
	}
}

const origin1 = "https://outpost.local:8443"

func TestPasskeySite(t *testing.T) {
	for host, want := range map[string][2]string{"192.168.0.5:8443": {}, "[fe80::1]:8443": {}, "outpost.local:8443": {"", "outpost.local"}, "localhost:8080": {"localhost", "localhost"}} {
		p, _, _ := PasskeySite(&http.Request{Host: host})
		e, _, _ := PasskeySite(&http.Request{Host: host, TLS: &tls.ConnectionState{}})
		if p != want[0] || e != want[1] {
			t.Errorf("%s: %q %q", host, p, e)
		}
	}
}

func TestSuggest(t *testing.T) {
	for in, want := range map[string]string{"Ann Lee": "ann-lee", " José  Núñez! ": "jose-nunez", "O'Brien": "obrien", "王": "", "a": "", "x y": "x-y", strings.Repeat("ab ", 20): "ab-ab-ab-ab-ab-ab-ab-ab-ab-ab"} {
		if got := Suggest(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// Accounts made when there was one name for everything.
func TestOldAccounts(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "accounts.json"), []byte(`{"accounts":{"u1":{"id":"u1","name":"Ann Lee","password":"`+hash("long enough")+`"},"u2":{"id":"u2","name":"王芳"},"u3":{"id":"u3","name":"Ann Leé 2"}}}`), 0o600)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a, err := s.SignIn("Ann Lee", "long enough"); err != nil || a.Username != "ann-lee" || a.Shown() != "Ann Lee" {
		t.Error(a, err)
	}
	if a := s.Get("u2"); a.Username != "member" || a.Shown() != "王芳" {
		t.Errorf("%+v", a)
	}
}

// Accounts from before recovery codes were checked quickly still have slow ones.
func TestOldRecoveryCode(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, rec, err := s.Create("ann", "a good password")
	if err != nil || !strings.HasPrefix(s.Get(a.ID).Password, "pbkdf2$150000$") || !strings.HasPrefix(s.Get(a.ID).Recovery, "pbkdf2$1000$") {
		t.Fatal(err, s.Get(a.ID))
	}
	s.change(a.ID, func(x *Account) error { x.Recovery = hash(rec); return nil })
	_, next, err := s.Recover("ann", rec, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Recover("ann", next, "another password"); err != nil {
		t.Error(err)
	}
	if _, err = s.SignIn("ann", "another password"); err != nil {
		t.Error(err)
	}
}
