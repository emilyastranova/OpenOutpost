// Package carry moves content between outposts that have no connection to each
// other. People take parcels from one outpost to the next.
//
// Every outpost has a signing key. Each contribution is signed by the outpost
// where it was written and keeps that signature however many times it is passed
// on, so nobody who carries it can change it unnoticed. The parcel as a whole
// is signed by the outpost that packed it. docs/CARRYING.md explains the format.
package carry

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"openoutpost/internal/store"
)

// Identity is this outpost's signing key.
type Identity struct {
	Key  string // public half, in base64
	priv ed25519.PrivateKey
}

// Load reads the key from a file, making one the first time.
func Load(file string) (*Identity, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		seed := make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return nil, err
		}
		b, _ = json.Marshal(map[string]string{"seed": enc(seed), "note": "This is the outpost's signing key. Keep it private, and keep a backup."})
		if err := store.WriteFile(file, append(b, '\n'), 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	var f struct {
		Seed string `json:"seed"`
	}
	json.Unmarshal(b, &f)
	seed, err := dec(f.Seed)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("%s is damaged. Restore it from a backup, or delete it to give this outpost a new identity", file)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return &Identity{enc(priv.Public().(ed25519.PublicKey)), priv}, nil
}

func enc(b []byte) string          { return base64.RawStdEncoding.EncodeToString(b) }
func dec(s string) ([]byte, error) { return base64.RawStdEncoding.DecodeString(s) }

// Without 0, 1, I and O, which are easily mixed up when read aloud.
const letters = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

// Code is the short form of a key that people compare by eye or over a radio.
// It holds 100 bits, far too many to find a second key with the same code.
func Code(key string) string {
	raw, err := dec(key)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return ""
	}
	h := sha256.Sum256(append([]byte("openoutpost code\n"), raw...))
	var b strings.Builder
	var acc, bits uint
	for i := 0; b.Len() < 23; {
		if bits < 5 {
			acc, bits, i = acc<<8|uint(h[i]), bits+8, i+1
		}
		bits -= 5
		if b.Len()%6 == 5 {
			b.WriteByte('-')
		}
		b.WriteByte(letters[acc>>bits&31])
	}
	return b.String()
}

// TidyCode accepts a code as people type it.
func TidyCode(s string) (string, bool) {
	var b strings.Builder
	for _, c := range strings.ToUpper(s) {
		if strings.ContainsRune(letters, c) {
			if b.Len()%6 == 5 {
				b.WriteByte('-')
			}
			b.WriteRune(c)
		} else if !strings.ContainsRune(" -.\t\r\n", c) {
			return "", false
		}
	}
	return b.String(), b.Len() == 23
}

// Signed is a piece of JSON with a signature. Data is kept as the exact text
// that was signed, so it can be passed on by versions that do not know every
// field in it.
type Signed struct {
	Data string `json:"data"`
	Key  string `json:"key"`
	Sig  string `json:"sig"`
}

// The purpose is part of what is signed, so that one kind of message can never
// be passed off as another.
func message(purpose, data string) []byte {
	return []byte("openoutpost " + purpose + " v1\n" + data)
}

func (i *Identity) Sign(purpose string, v any) (Signed, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return Signed{}, err
	}
	return Signed{string(b), i.Key, enc(ed25519.Sign(i.priv, message(purpose, string(b))))}, nil
}

var ErrSignature = errors.New("the signature does not match, so this was changed or damaged after it was signed")

// Open checks the signature and decodes the data.
func (s Signed) Open(purpose string, v any) error {
	key, err := dec(s.Key)
	sig, err2 := dec(s.Sig)
	if err != nil || err2 != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, message(purpose, s.Data), sig) {
		return ErrSignature
	}
	return json.Unmarshal([]byte(s.Data), v)
}

// Raw is a key as bytes, and KeyOf undoes that.
func Raw(key string) []byte { b, _ := dec(key); return b }

func KeyOf(raw []byte) string { return enc(raw) }
