package carry

import (
	"bytes"
	"compress/flate"
	"crypto/ed25519"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
)

// Links can be very slow, so a contribution crosses them in a compact form. It
// unpacks to exactly the same signed text. docs/LINKS.md describes it.

const (
	compactV1   = 1
	compactKey  = 0x10 // the key is included, because someone else wrote it
	compactMost = 256 << 10
)

// words primes the compression with what contributions usually contain. Both
// ends need the same text, so it can never change. A better one would need a
// new format number.
const words = ` the and for you with that this have from are will can not your please bring there was they all any but our out who when where what need offer notice news water food help road bridge clinic school meeting power radio market tomorrow today morning evening Monday Tuesday Wednesday Thursday Friday Saturday Sunday January February March April May June July August September October November December \n\n- **","expires":1","geo":{"lat":,"lon":,"images":[{"id":"","width":1600,"height":1200,"bytes":,"caption":"","full":"jpg","full_size":[{"key":"","outpost":"","time":17}]{"type":"withdraw","outpost":"","stamp":,"target":"{"type":"contribution","outpost":"","stamp":1,"endorsed":true,"record":{"id":"","kind":"bulletin","time":17,"author":"","kind":"reply","time":17,"author":"Anonymous","user":"","member":true,"body":"","parent":"","replaces":"","kind":"post","time":17,"author":"","title":"","body":"","category":"notice","category":"news","category":"need","category":"offer","category":"note"}}`

var errCompact = errors.New("not a contribution in compact form")

// Compact packs a line for a slow link. The receiver knows the key of this
// outpost, which also signs what it passes on for others.
func Compact(l Line, by *Identity) ([]byte, error) {
	sig, err := dec(l.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, errCompact
	}
	out := append([]byte{compactV1}, sig...)
	if l.Key != by.Key {
		key, err := dec(l.Key)
		if err != nil || len(key) != ed25519.PublicKeySize {
			return nil, errCompact
		}
		out[0] |= compactKey
		out = append(out, key...)
	}
	var path []byte
	if len(l.Path) > 0 {
		if path, err = json.Marshal(l.Path); err != nil {
			return nil, err
		}
	}
	var b bytes.Buffer
	z, err := flate.NewWriterDict(&b, flate.BestCompression, []byte(words))
	if err != nil {
		return nil, err
	}
	z.Write(binary.AppendUvarint(nil, uint64(len(path))))
	z.Write(path)
	io.WriteString(z, l.Data)
	if err := z.Close(); err != nil {
		return nil, err
	}
	out = append(out, b.Bytes()...)
	if l.Key != by.Key {
		out = append(out, ed25519.Sign(by.priv, message("passed on", string(out)))...)
	}
	return out, nil
}

// Expand undoes Compact, and checks that the sender passed it on. The signature
// of the outpost that wrote it still has to be checked.
func Expand(b []byte, sender string) (l Line, err error) {
	if len(b) < 1+ed25519.SignatureSize || b[0]&^compactKey != compactV1 {
		return l, errCompact
	}
	flags := b[0]
	if n := len(b) - ed25519.SignatureSize; flags&compactKey != 0 {
		key, err := dec(sender)
		if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, message("passed on", string(b[:n])), b[n:]) {
			return l, errCompact
		}
		if b = b[:n]; n < 1+ed25519.SignatureSize {
			return l, errCompact
		}
	}
	l.Key, l.Sig, b = sender, enc(b[1:1+ed25519.SignatureSize]), b[1+ed25519.SignatureSize:]
	if flags&compactKey != 0 {
		if len(b) < ed25519.PublicKeySize {
			return l, errCompact
		}
		l.Key, b = enc(b[:ed25519.PublicKeySize]), b[ed25519.PublicKeySize:]
	}
	text, err := io.ReadAll(io.LimitReader(flate.NewReaderDict(bytes.NewReader(b), []byte(words)), compactMost+1))
	if err != nil || len(text) > compactMost {
		return l, errCompact
	}
	n, k := binary.Uvarint(text)
	if k <= 0 || n > uint64(len(text)-k) {
		return l, errCompact
	}
	if path := text[k : k+int(n)]; n > 0 && json.Unmarshal(path, &l.Path) != nil {
		return l, errCompact
	}
	l.Data = string(text[k+int(n):])
	return l, nil
}
