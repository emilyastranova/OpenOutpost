// Package pgp checks clearsigned messages and handles public keys.
package pgp

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/clearsign"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

const begin = "-----BEGIN PGP SIGNED MESSAGE-----"

var (
	ErrPrivateKey = errors.New("that is a PRIVATE key. Never share it. It was not saved. Export the public key instead: gpg --armor --export YOUR_NAME")
	ErrUnknownKey = errors.New("signed with a key this outpost does not have. Add the public key first, then post again")
)

// IsSigned reports whether text looks like a clearsigned message.
func IsSigned(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), begin) }

type PublicKey struct {
	Armored     string
	Fingerprint string
	Name        string // claimed by whoever made the key
}

// ParseKey reads one armored public key and strips anything else.
func ParseKey(s string) (PublicKey, error) {
	if strings.Contains(s, "PRIVATE KEY BLOCK") {
		return PublicKey{}, ErrPrivateKey
	}
	list, err := openpgp.ReadArmoredKeyRing(strings.NewReader(strings.TrimSpace(s)))
	if err != nil {
		return PublicKey{}, errors.New("could not read a PGP public key from that text")
	}
	if len(list) != 1 {
		return PublicKey{}, errors.New("paste exactly one public key")
	}
	e := list[0]
	if e.PrivateKey != nil {
		return PublicKey{}, ErrPrivateKey
	}
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err != nil {
		return PublicKey{}, err
	}
	if err := e.Serialize(w); err != nil {
		return PublicKey{}, err
	}
	if err := w.Close(); err != nil {
		return PublicKey{}, err
	}
	k := PublicKey{Armored: buf.String(), Fingerprint: fingerprint(e)}
	if id := e.PrimaryIdentity(); id != nil && id.UserId != nil {
		k.Name = id.UserId.Name
	}
	if k.Name == "" {
		k.Name = "Key " + k.Fingerprint[len(k.Fingerprint)-8:]
	}
	return k, nil
}

func fingerprint(e *openpgp.Entity) string { return fmt.Sprintf("%X", e.PrimaryKey.Fingerprint) }

type Signed struct {
	Text        string
	Fingerprint string
	Time        time.Time // claimed by the signer
}

// Verify checks a clearsigned message against armored public keys. Text
// outside the signed part is refused so it cannot pass as signed.
func Verify(msg string, keys []string) (Signed, error) {
	if !IsSigned(msg) {
		return Signed{}, errors.New("not a clearsigned PGP message")
	}
	b, rest := clearsign.Decode([]byte(strings.TrimSpace(msg)))
	if b == nil {
		return Signed{}, errors.New("the signed message is incomplete. Copy everything, including the BEGIN and END lines")
	}
	if len(bytes.TrimSpace(rest)) > 0 {
		return Signed{}, errors.New("there is text after the signature. Only the signed message can be posted")
	}
	raw, err := io.ReadAll(io.LimitReader(b.ArmoredSignature.Body, 64<<10))
	if err != nil {
		return Signed{}, errors.New("the signature is damaged")
	}
	p, err := packet.Read(bytes.NewReader(raw))
	if err != nil {
		return Signed{}, errors.New("the signature is damaged")
	}
	sig, ok := p.(*packet.Signature)
	if !ok {
		return Signed{}, errors.New("the signature is damaged")
	}
	b.ArmoredSignature.Body = bytes.NewReader(raw)

	var ring openpgp.EntityList
	for _, k := range keys {
		if l, err := openpgp.ReadArmoredKeyRing(strings.NewReader(k)); err == nil {
			ring = append(ring, l...)
		}
	}
	if sig.IssuerKeyId != nil && len(ring.KeysById(*sig.IssuerKeyId)) == 0 {
		return Signed{}, ErrUnknownKey
	}
	// Judge the key as of the signing time. An outpost clock can be years off,
	// and that should not make good signatures fail.
	cfg := &packet.Config{Time: func() time.Time { return sig.CreationTime }}
	who, err := b.VerifySignature(ring, cfg)
	if err != nil {
		return Signed{}, errors.New("the signature does not match the text. It was changed after signing, or copied incompletely")
	}
	return Signed{Text: string(b.Plaintext), Fingerprint: fingerprint(who), Time: sig.CreationTime}, nil
}
