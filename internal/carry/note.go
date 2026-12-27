package carry

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"regexp"
	"strconv"
)

// Kinds of files that only parcels from a runner's device have.
const (
	Notes       = "notes"
	NotePicture = "note-picture"
)

// MaxNotes bounds how many notes one parcel may bring.
const MaxNotes = 500

// Note is something that a person wrote on their device and no outpost has
// taken in yet. Nobody has signed it. Anyone may bring it to an outpost, more
// than once and to several, because Ref decides the ID it gets everywhere.
type Note struct {
	Ref      string    `json:"ref"` // random, and only known to those who carry it
	Kind     string    `json:"kind"`
	Title    string    `json:"title,omitempty"`
	Body     string    `json:"body,omitempty"`
	Author   string    `json:"author,omitempty"`
	Category string    `json:"category,omitempty"`
	Parent   string    `json:"parent,omitempty"`
	Lat      string    `json:"lat,omitempty"`
	Lon      string    `json:"lon,omitempty"`
	Line     string    `json:"line,omitempty"` // places: the course of a route
	Days     string    `json:"days,omitempty"`
	Written  int64     `json:"written"`
	Changed  int64     `json:"changed"`         // newer copies replace older ones on the way
	Proof    string    `json:"proof,omitempty"` // hash of the writer's code for changing it later
	Pictures []Drawing `json:"pictures,omitempty"`
}

// Drawing is a picture of a note, in a file of its own.
type Drawing struct {
	File    string `json:"file"`
	Caption string `json:"caption,omitempty"`
}

var noteRef = regexp.MustCompile(`^[0-9a-f]{32}$`)

// NoteID is the ID that something written away from an outpost has at all of
// them, or "" if the reference is not valid.
func NoteID(ref string) string {
	if !noteRef.MatchString(ref) {
		return ""
	}
	h := sha256.Sum256([]byte("openoutpost note v1\n" + ref))
	return hex.EncodeToString(h[:10])
}

// NoteVersion is the short name of a note on a link.
func NoteVersion(n Note) (out [6]byte) {
	h := sha256.Sum256([]byte("note\n" + n.Ref + "\n" + strconv.FormatInt(n.Changed, 10)))
	copy(out[:], h[:])
	return
}

const compactNote = 2

// CompactNote packs the JSON of a note for a link.
func CompactNote(b []byte) []byte {
	var out bytes.Buffer
	out.WriteByte(compactNote)
	z, _ := flate.NewWriter(&out, flate.BestCompression)
	z.Write(b)
	z.Close()
	return out.Bytes()
}

// ExpandNote reads a note that came over a link.
func ExpandNote(b []byte) (n Note, ok bool) {
	if len(b) < 2 || b[0] != compactNote {
		return n, false
	}
	text, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(b[1:])), compactMost+1))
	if err != nil || len(text) > compactMost || json.Unmarshal(text, &n) != nil {
		return n, false
	}
	return n, NoteID(n.Ref) != ""
}

// DecodeNotes reads the file of notes in a parcel.
func DecodeNotes(b []byte) (out []Note, err error) {
	d := json.NewDecoder(bytes.NewReader(b))
	for {
		var n Note
		if err := d.Decode(&n); err == io.EOF {
			return out, nil
		} else if err != nil || len(out) >= MaxNotes {
			return nil, ErrDamaged
		}
		out = append(out, n)
	}
}
