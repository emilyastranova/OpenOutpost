package carry

import (
	"archive/tar"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"openoutpost/internal/library"
	"openoutpost/internal/store"
)

// Item types.
const (
	Contribution = "contribution" // a post, page, place or bulletin
	Withdraw     = "withdraw"     // its outpost took a contribution back
	Entry        = "entry"        // something a plugin shares, such as a market listing
	Someone      = "person"       // who wrote some of it, as they want to be shown
)

// Item is what an outpost signs: one contribution, or news about one.
type Item struct {
	Type     string          `json:"type"`
	Outpost  string          `json:"outpost"`         // name of the outpost it is from
	Short    string          `json:"short,omitempty"` // with contributions and people: what follows the @ in their usernames
	Stamp    int64           `json:"stamp"`           // rises with every change, so old copies lose
	Endorsed bool            `json:"endorsed,omitempty"`
	Record   *store.Record   `json:"record,omitempty"`
	Target   string          `json:"target,omitempty"` // for withdraw: the contribution or entry
	Plugin   string          `json:"plugin,omitempty"`
	Time     int64           `json:"time,omitempty"`
	Until    int64           `json:"until,omitempty"` // entries: when they are erased everywhere, in milliseconds
	Value    json.RawMessage `json:"value,omitempty"`
	Person   *Person         `json:"person,omitempty"`
}

// Person is what an outpost says about someone with an account there.
type Person struct {
	Username string `json:"username"`
	Name     string `json:"name,omitempty"`
	Pronouns string `json:"pronouns,omitempty"`
	Bio      string `json:"bio,omitempty"`
	Picture  string `json:"picture,omitempty"` // file in faces/, named after its contents
	Since    int64  `json:"since,omitempty"`   // things written before this are by someone else
	Gone     bool   `json:"gone,omitempty"`
}

// Line is an item as it travels: signed, with the outposts it passed through.
type Line struct {
	Signed
	Path []store.Hop `json:"path,omitempty"`
	// Via proves that an outpost passed the item on, in a parcel that a runner
	// made. It is the compact form, as that outpost sent it over a link.
	Via *Via `json:"via,omitempty"`
}

type Via struct {
	Key  string `json:"key"`
	Blob []byte `json:"blob"`
}

// PassedBy says which outpost provably handed on the item, or "".
func (l Line) PassedBy() string {
	if l.Via == nil {
		return ""
	}
	x, err := Expand(l.Via.Blob, l.Via.Key)
	if err != nil || x.Signed != l.Signed {
		return ""
	}
	return l.Via.Key
}

// File kinds.
const (
	Items   = "items"
	Picture = "picture"
	Library = "library"
	Program = "program" // a copy of OpenOutpost itself
	Face    = "face"    // a profile picture
)

type File struct {
	Path   string              `json:"path"`
	Kind   string              `json:"kind"`
	Size   int64               `json:"size"`
	SHA256 string              `json:"sha256"`
	Info   *library.SourceInfo `json:"info,omitempty"`
	// Proof is the signature of the outpost that first added the file. It
	// stays with the file from hand to hand.
	Proof *Signed `json:"proof,omitempty"`
}

// Claim is what a Proof signs.
type Claim struct {
	Outpost string             `json:"outpost"`
	Path    string             `json:"path"`
	SHA256  string             `json:"sha256"`
	Info    library.SourceInfo `json:"info"`
}

// Origin checks a file's proof and says who signed it.
func (f File) Origin() (Claim, string, bool) {
	var c Claim
	if f.Proof == nil || f.Proof.Open("file", &c) != nil || c.SHA256 != f.SHA256 {
		return c, "", false
	}
	return c, f.Proof.Key, true
}

// Manifest opens every parcel and lists all that is in it.
type Manifest struct {
	Format  int    `json:"format"`
	ID      string `json:"id"`
	Outpost string `json:"outpost"`
	Short   string `json:"short,omitempty"` // its short name, if it chose one
	About   string `json:"about,omitempty"` // what the outpost is for
	Version string `json:"version"`
	Address string `json:"address,omitempty"` // where the app can reach it nearby
	Made    int64  `json:"made"`
	For     string `json:"for,omitempty"` // key of the outpost it was packed for
	// Contributions changed after Since, up to and including Through, in the
	// packing outpost's own count.
	Since   int64 `json:"since"`
	Through int64 `json:"through"`
	// Got says how far this outpost has received from others. It tells them
	// what arrived, and what need not be sent again.
	Got   map[string]int64 `json:"got,omitempty"`
	Have  []string         `json:"have,omitempty"` // checksums of larger files already here
	Count int              `json:"count"`          // contributions inside
	Files []File           `json:"files"`
	// Town is about sharing one certificate between outposts.
	Town *Signed `json:"town,omitempty"`
}

func (m Manifest) Size() (n int64) {
	for _, f := range m.Files {
		n += f.Size
	}
	return n
}

// Sum adds up the files of one kind.
func (m Manifest) Sum(kind string) (count int, size int64) {
	for _, f := range m.Files {
		if f.Kind == kind {
			count, size = count+1, size+f.Size
		}
	}
	return
}

const (
	format       = 1
	manifestName = "manifest.json"
	maxManifest  = 16 << 20
	// MaxItems bounds the text in one parcel, which is held in memory.
	MaxItems = 64 << 20
)

// header is the same for every parcel, so the final size is known up front.
func header(name string, size int64) *tar.Header {
	return &tar.Header{Name: name, Size: size, Mode: 0o644, Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0), Format: tar.FormatPAX}
}

// Pack writes a parcel. open is asked for each file in turn.
func Pack(w io.Writer, id *Identity, m Manifest, open func(File) (io.ReadCloser, error)) error {
	b, err := seal(id, m)
	if err != nil {
		return err
	}
	t := tar.NewWriter(w)
	if err := t.WriteHeader(header(manifestName, int64(len(b)))); err != nil {
		return err
	}
	if _, err := t.Write(b); err != nil {
		return err
	}
	for _, f := range m.Files {
		if err := t.WriteHeader(header(f.Path, f.Size)); err != nil {
			return err
		}
		r, err := open(f)
		if err != nil {
			return err
		}
		n, err := io.Copy(t, io.LimitReader(r, f.Size))
		r.Close()
		if err == nil && n != f.Size {
			err = fmt.Errorf("%s changed while it was being packed", f.Path)
		}
		if err != nil {
			return err
		}
	}
	return t.Close()
}

func seal(id *Identity, m Manifest) ([]byte, error) {
	m.Format = format
	s, err := id.Sign("parcel", m)
	if err != nil {
		return nil, err
	}
	return json.Marshal(s)
}

// PackedSize is how many bytes Pack will write.
func PackedSize(id *Identity, m Manifest) (int64, error) {
	b, err := seal(id, m)
	if err != nil {
		return 0, err
	}
	var c counter
	t := tar.NewWriter(&c)
	add := func(name string, size int64) error {
		t = tar.NewWriter(&c) // each on its own, so no contents are needed
		if err := t.WriteHeader(header(name, size)); err != nil {
			return err
		}
		c += counter((size + 511) / 512 * 512)
		return nil
	}
	if err := add(manifestName, int64(len(b))); err != nil {
		return 0, err
	}
	for _, f := range m.Files {
		if err := add(f.Path, f.Size); err != nil {
			return 0, err
		}
	}
	return int64(c) + 1024, nil
}

type counter int64

func (c *counter) Write(b []byte) (int, error) { *c += counter(len(b)); return len(b), nil }

var ErrFormat = errors.New("this is not a parcel from an outpost, or it is damaged")

// Parcel is one being unpacked. Its files arrive in order, and each is checked
// against the signed list as it is read.
type Parcel struct {
	Manifest
	Key string // who packed it, or "" if a runner did
	t   *tar.Reader
	n   int
}

// Open reads and checks the first part of a parcel.
func Open(r io.Reader) (*Parcel, error) {
	t := tar.NewReader(r)
	h, err := t.Next()
	if err != nil || h.Name != manifestName || h.Size > maxManifest {
		return nil, ErrFormat
	}
	b, err := io.ReadAll(t)
	if err != nil {
		return nil, ErrFormat
	}
	var s Signed
	if json.Unmarshal(b, &s) != nil {
		return nil, ErrFormat
	}
	var m Manifest
	if s.Key == "" && s.Sig == "" {
		// Made by a runner's device, which has no key that anyone knows. Each
		// item in it still has the signature of its outpost.
		if json.Unmarshal([]byte(s.Data), &m) != nil {
			return nil, ErrFormat
		}
	} else if err := s.Open("parcel", &m); err != nil {
		return nil, err
	}
	if m.Format != format {
		return nil, fmt.Errorf("this parcel was made by a newer version (%s). Update this outpost first", m.Version)
	}
	seen := map[string]bool{}
	for _, f := range m.Files {
		if !Safe(f.Path) || seen[strings.ToLower(f.Path)] || f.Size < 0 || len(f.SHA256) != 64 {
			return nil, ErrFormat
		}
		seen[strings.ToLower(f.Path)] = true
	}
	return &Parcel{Manifest: m, Key: s.Key, t: t}, nil
}

// Safe reports whether a path stays inside the folder it is unpacked to, on
// every system.
func Safe(p string) bool {
	if p == "" || len(p) > 400 || path.Clean(p) != p || path.IsAbs(p) || strings.ContainsAny(p, "\\:*?\"<>|") {
		return false
	}
	for _, c := range p {
		if c < 32 {
			return false
		}
	}
	for _, x := range strings.Split(p, "/") {
		if x == "" || x[0] == '.' || strings.HasSuffix(x, ".") || strings.HasSuffix(x, " ") {
			return false
		}
		base, _, _ := strings.Cut(strings.ToUpper(x), ".")
		switch base { // names Windows keeps for itself
		case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "LPT1", "LPT2", "LPT3":
			return false
		}
	}
	return true
}

var ErrDamaged = errors.New("the parcel is damaged or incomplete. Ask for it to be packed again")

// ByRunner reports whether a runner's device put the parcel together. Nobody
// vouches for such a parcel as a whole.
func (p *Parcel) ByRunner() bool { return p.Key == "" }

// Next gives the next file. Its reader returns ErrDamaged instead of io.EOF if
// the contents are not what was signed.
func (p *Parcel) Next() (File, io.Reader, error) {
	if p.n == len(p.Files) {
		return File{}, nil, io.EOF
	}
	f := p.Files[p.n]
	p.n++
	h, err := p.t.Next()
	if err != nil || h.Name != f.Path || h.Size != f.Size {
		return f, nil, ErrDamaged
	}
	return f, &checked{r: p.t, want: f.SHA256, h: sha256.New()}, nil
}

type checked struct {
	r    io.Reader
	want string
	h    interface {
		io.Writer
		Sum([]byte) []byte
	}
}

func (c *checked) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.h.Write(b[:n])
	if err == io.EOF && hex.EncodeToString(c.h.Sum(nil)) != strings.ToLower(c.want) {
		return n, ErrDamaged
	}
	if err != nil && err != io.EOF {
		err = ErrDamaged
	}
	return n, err
}

// EncodeLines and DecodeLines turn items into the text file in a parcel.
func EncodeLines(l []Line) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	for _, x := range l {
		if err := e.Encode(x); err != nil {
			return nil, err
		}
	}
	return b.Bytes(), nil
}

func DecodeLines(b []byte) (out []Line, err error) {
	err = EachLine(bytes.NewReader(b), func(l Line) error { out = append(out, l); return nil })
	return out, err
}

const maxLine = 2 << 20 // one item, which is held in memory

// EachLine reads items one at a time, so that a large parcel needs little
// memory. It stops at the first error that do returns.
func EachLine(r io.Reader, do func(Line) error) error {
	in := bufio.NewScanner(r)
	in.Buffer(nil, maxLine)
	for in.Scan() {
		if len(bytes.TrimSpace(in.Bytes())) == 0 {
			continue
		}
		var l Line
		if json.Unmarshal(in.Bytes(), &l) != nil {
			return ErrDamaged
		}
		if err := do(l); err != nil {
			return err
		}
	}
	if in.Err() != nil {
		return ErrDamaged
	}
	return nil
}
