package accounts

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Passkeys follow the W3C Web Authentication standard. The browser hands over
// the new public key in a common format, so no CBOR decoder is needed. The
// attestation, which names the maker of a device, is not asked for.

// Passkey is a public key held by someone's phone, computer or security key.
type Passkey struct {
	ID    string `json:"id"` // base64url
	Name  string `json:"name"`
	Site  string `json:"site"` // the host name it works at
	Key   []byte `json:"key"`  // PKIX
	Added int64  `json:"added"`
}

type challenge struct {
	account string // who may add a passkey, or "" for signing in
	expires time.Time
}

var (
	raw        = base64.RawURLEncoding
	ErrPasskey = errors.New("that passkey could not be used here")
)

// PasskeySite returns the host name passkeys would be tied to. Browsers
// refuse them at plain numbers such as 192.168.1.5 and without encryption.
func PasskeySite(r *http.Request) (site, origin string, ok bool) {
	host := strings.ToLower(r.Host)
	site = host
	if h, _, err := net.SplitHostPort(host); err == nil {
		site = h
	}
	if site == "" || net.ParseIP(strings.Trim(site, "[]")) != nil {
		return "", "", false
	}
	if r.TLS != nil {
		return site, "https://" + strings.TrimSuffix(host, ":443"), true
	}
	if site == "localhost" {
		return site, "http://" + strings.TrimSuffix(host, ":80"), true
	}
	return "", "", false
}

// Challenge starts adding a passkey to an account, or signing in if id is "".
func (s *Store) Challenge(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, c := range s.challenges {
		if now.After(c.expires) || len(s.challenges) > 2000 {
			delete(s.challenges, k)
		}
	}
	c := raw.EncodeToString([]byte(random(16)))
	s.challenges[c] = challenge{id, now.Add(5 * time.Minute)}
	return c
}

// Proof is what the browser sends back. Bytes are in base64url.
type Proof struct {
	ID         string `json:"id"`
	ClientData string `json:"clientData"`
	AuthData   string `json:"authData"`
	Signature  string `json:"signature"` // signing in
	PublicKey  string `json:"publicKey"` // adding
	Name       string `json:"name"`      // adding
	Long       bool   `json:"long"`      // signing in
}

// check covers everything but the signature. Each challenge works once.
func (s *Store) check(p Proof, kind, account, site, origin string) (auth, client []byte, err error) {
	auth, err1 := raw.DecodeString(p.AuthData)
	client, err2 := raw.DecodeString(p.ClientData)
	var c struct{ Type, Challenge, Origin string }
	if err1 != nil || err2 != nil || json.Unmarshal(client, &c) != nil || len(auth) < 37 {
		return nil, nil, ErrPasskey
	}
	s.mu.Lock()
	ch, ok := s.challenges[c.Challenge]
	delete(s.challenges, c.Challenge)
	s.mu.Unlock()
	if !ok || time.Now().After(ch.expires) || ch.account != account {
		return nil, nil, errors.New("that took too long. Try again")
	}
	want := sha256.Sum256([]byte(site))
	const present, verified = 1, 4
	if c.Type != kind || c.Origin != origin || !bytes.Equal(auth[:32], want[:]) || auth[32]&present == 0 || auth[32]&verified == 0 {
		return nil, nil, ErrPasskey
	}
	return auth, client, nil
}

var errKnown = errors.New("that passkey is already in use")

func (s *Store) known(key string) bool {
	for _, a := range s.p.Accounts {
		if slices.ContainsFunc(a.Passkeys, func(k Passkey) bool { return k.ID == key }) {
			return true
		}
	}
	return false
}

// Join starts making an account that signs in with a passkey. The challenge
// only works for this ID and username.
func (s *Store) Join(username string) (id, name, challenge string, err error) {
	if name, err = s.Free(username); err != nil {
		return
	}
	id = newID()
	return id, name, s.Challenge(joining(id, name)), nil
}

func joining(id, name string) string { return "join " + id + " " + name }

// CreateWithPasskey finishes what Join started.
func (s *Store) CreateWithPasskey(id, name string, p Proof, site, origin string) (*Account, string, error) {
	k, err := s.newPasskey(joining(id, name), p, site, origin)
	if err != nil {
		return nil, "", err
	}
	return s.add(&Account{ID: id, Username: name, Passkeys: []Passkey{k}})
}

func (s *Store) newPasskey(challenge string, p Proof, site, origin string) (Passkey, error) {
	auth, _, err := s.check(p, "webauthn.create", challenge, site, origin)
	if err != nil {
		return Passkey{}, err
	}
	cred, err1 := raw.DecodeString(p.ID)
	key, err2 := raw.DecodeString(p.PublicKey)
	if err1 != nil || err2 != nil || len(cred) < 1 || len(cred) > 1023 || len(key) > 2048 {
		return Passkey{}, ErrPasskey
	}
	// The device's own data must name the same passkey.
	const attested = 0x40
	if auth[32]&attested == 0 || len(auth) < 55+len(cred) || int(auth[53])<<8|int(auth[54]) != len(cred) || !bytes.Equal(auth[55:55+len(cred)], cred) {
		return Passkey{}, ErrPasskey
	}
	if _, err := parseKey(key); err != nil {
		return Passkey{}, err
	}
	name := strings.Join(strings.Fields(p.Name), " ")
	if name == "" || !utf8.ValidString(name) {
		name = "Passkey"
	}
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	return Passkey{p.ID, name, site, key, time.Now().Unix()}, nil
}

func (s *Store) AddPasskey(id string, p Proof, site, origin string) error {
	k, err := s.newPasskey(id, p, site, origin)
	if err != nil {
		return err
	}
	return s.change(id, func(a *Account) error {
		if len(a.Passkeys) >= maxPasskeys {
			return errors.New("remove an old passkey first")
		}
		if s.known(k.ID) {
			return errKnown
		}
		a.Passkeys = append(a.Passkeys, k)
		return nil
	})
}

func (s *Store) RemovePasskey(id, key string) error {
	return s.change(id, func(a *Account) error {
		if a.Password == "" && len(a.Passkeys) == 1 {
			return errors.New("this is your only way to sign in. Add a password or another passkey first")
		}
		a.Passkeys = slices.DeleteFunc(a.Passkeys, func(k Passkey) bool { return k.ID == key })
		return nil
	})
}

func (s *Store) PasskeySignIn(p Proof, site, origin string) (*Account, error) {
	auth, client, err := s.check(p, "webauthn.get", "", site, origin)
	if err != nil {
		return nil, err
	}
	sig, err := raw.DecodeString(p.Signature)
	if err != nil {
		return nil, ErrPasskey
	}
	s.mu.Lock()
	var who *Account
	var key []byte
	for _, a := range s.p.Accounts {
		for _, k := range a.Passkeys {
			if k.ID == p.ID && k.Site == site {
				who, key = s.copyOf(a), k.Key
			}
		}
	}
	s.mu.Unlock()
	if who == nil {
		return nil, errors.New("this outpost does not know that passkey. It may belong to another outpost")
	}
	sum := sha256.Sum256(client)
	if !verify(key, append(auth[:len(auth):len(auth)], sum[:]...), sig) {
		return nil, ErrPasskey
	}
	if who.Suspended {
		return nil, ErrSuspended
	}
	return who, nil
}

func parseKey(b []byte) (any, error) {
	k, err := x509.ParsePKIXPublicKey(b)
	if err != nil {
		return nil, ErrPasskey
	}
	switch k := k.(type) {
	case *ecdsa.PublicKey:
		if k.Curve == elliptic.P256() {
			return k, nil
		}
	case ed25519.PublicKey:
		return k, nil
	case *rsa.PublicKey:
		if n := k.N.BitLen(); n >= 2048 && n <= 4096 {
			return k, nil
		}
	}
	return nil, errors.New("this kind of passkey is not supported")
}

func verify(key, msg, sig []byte) bool {
	k, err := parseKey(key)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(msg)
	switch k := k.(type) {
	case *ecdsa.PublicKey:
		return ecdsa.VerifyASN1(k, sum[:], sig)
	case ed25519.PublicKey:
		return ed25519.Verify(k, msg, sig)
	case *rsa.PublicKey:
		return rsa.VerifyPKCS1v15(k, crypto.SHA256, sum[:], sig) == nil
	}
	return false
}
