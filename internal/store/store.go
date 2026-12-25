// Package store keeps community contributions in one append-only text file,
// one JSON record per line. It needs no database engine, survives power loss
// with at most the last line damaged, and can be read or rescued with any text
// editor.
package store

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Record kinds.
const (
	Post  = "post"  // a notice on the board
	Reply = "reply" // a reply to a post
	Page  = "page"  // a community wiki page, or a new revision of one
	Key   = "key"   // a PGP public key
	Place = "place" // a point on the map, or a new revision of one
	// Bulletin is an official notice from the operator of an outpost.
	Bulletin = "bulletin"
	mod      = "mod" // an operator decision about another record
)

// Moderation actions.
const (
	Hide      = "hide"
	Unhide    = "unhide"
	Endorse   = "endorse" // for keys: the operator vouches for the owner
	Unendorse = "unendorse"
	Pin       = "pin"
	Unpin     = "unpin"
	Remove    = "remove"   // erases the content from disk
	withdraw  = "withdraw" // the outpost it came from took it back
)

// foreign marks the removal of something another outpost wrote.
const foreign = "foreign"

var ErrNotFound = errors.New("not found")

type Record struct {
	Seq      int64  `json:"seq,omitempty"`
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Time     int64  `json:"time"`
	Author   string `json:"author,omitempty"`
	User     string `json:"user,omitempty"`   // username of the author
	Member   bool   `json:"member,omitempty"` // the author signed in where this was written
	Title    string `json:"title,omitempty"`
	Body     string `json:"body,omitempty"`
	Category string `json:"category,omitempty"`
	Parent   string `json:"parent,omitempty"`   // replies: the post
	Replaces string `json:"replaces,omitempty"` // pages: the first revision
	// Signed is the original PGP message. Body and Title come from inside it.
	Signed      string  `json:"signed,omitempty"`
	Fingerprint string  `json:"fingerprint,omitempty"`
	SignedAt    int64   `json:"signed_at,omitempty"`
	PublicKey   string  `json:"public_key,omitempty"`
	Images      []Image `json:"images,omitempty"`
	Geo         *Geo    `json:"geo,omitempty"`     // places
	Expires     int64   `json:"expires,omitempty"` // when it stops being shown, or 0
	Target      string  `json:"target,omitempty"`
	Action      string  `json:"action,omitempty"`
	From        *From   `json:"from,omitempty"` // set if another outpost sent it
}

type Geo struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// From is the proof of where a contribution from another outpost was written.
// Only this is kept on disk. The rest of the record is read back out of Data.
type From struct {
	Key      string `json:"key"`
	Outpost  string `json:"outpost"`
	Data     string `json:"data,omitempty"` // exactly what that outpost signed
	Sig      string `json:"sig,omitempty"`
	Stamp    int64  `json:"stamp"`
	Endorsed bool   `json:"endorsed,omitempty"` // by the operator there
	Path     []Hop  `json:"path,omitempty"`     // outposts that passed it on, first to last
	Received int64  `json:"received"`
}

// Hop is an outpost that passed something on.
type Hop struct {
	Key     string `json:"key"`
	Outpost string `json:"outpost"`
	Time    int64  `json:"time"`
}

// hydrate fills a record from another outpost out of its signed original.
func (r *Record) hydrate() bool {
	if r.From == nil || r.Kind == mod {
		return true
	}
	var x struct {
		Record *Record `json:"record"`
	}
	if json.Unmarshal([]byte(r.From.Data), &x) != nil || x.Record == nil || x.Record.ID != r.ID {
		return false
	}
	seq, from := r.Seq, r.From
	*r = *x.Record
	r.Seq, r.From = seq, from
	return true
}

func (r Record) line() ([]byte, error) {
	if r.From != nil && r.Kind != mod {
		r = Record{Seq: r.Seq, ID: r.ID, Kind: r.Kind, From: r.From}
	}
	b, err := json.Marshal(r)
	return append(b, '\n'), err
}

// Image is a picture attached to a contribution. The files are kept in the
// images folder next to the log.
type Image struct {
	ID       string `json:"id"`
	Caption  string `json:"caption,omitempty"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Bytes    int64  `json:"bytes"`
	Full     string `json:"full,omitempty"` // type of the full-size copy, if kept
	FullSize int64  `json:"full_bytes,omitempty"`
}

// Item is a record with the operator's decisions applied.
type Item struct {
	Record
	Hidden   bool
	Endorsed bool
	Pinned   bool
	// Touched is the Seq of the last change to this item.
	Touched int64

	withdrawn bool
	stamp     int64 // of the newest word from its own outpost
}

// view is an item as others should see it.
func (s *Store) view(i *Item) Item {
	x := *i
	x.Hidden = x.Hidden || x.withdrawn || x.From != nil && s.Blocked != nil && s.Blocked(x.From.Key)
	return x
}

// Origin is the key of the outpost an item was written at, or "" for here.
func (i Item) Origin() string {
	if i.From == nil {
		return ""
	}
	return i.From.Key
}

// Expired reports whether an item has reached its end date.
func (i Item) Expired() bool { return i.Expires > 0 && i.Expires < time.Now().Unix() }

// Gone is a contribution that was erased here.
type Gone struct {
	ID      string
	Foreign bool
	Touched int64
}

type Store struct {
	path  string
	mu    sync.RWMutex
	f     *os.File
	log   []Record
	items map[string]*Item
	order []string
	gone  map[string]Gone
	seq   int64
	// Skipped counts unreadable lines found at start-up.
	Skipped int
	// Now is the clock for new records.
	Now func() time.Time
	// Blocked, if set, hides everything written at an outpost.
	Blocked func(key string) bool
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	s := &Store{path: path, items: map[string]*Item{}, gone: map[string]Gone{}, Now: time.Now}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	s.f = f
	r := bufio.NewReader(f)
	endsClean := true
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			endsClean = line[len(line)-1] == '\n'
			var rec Record
			if t := bytes.TrimSpace(line); len(t) > 0 {
				if json.Unmarshal(t, &rec) != nil || rec.ID == "" || !rec.hydrate() {
					s.Skipped++
				} else {
					s.apply(rec)
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			f.Close()
			return nil, err
		}
	}
	if !endsClean { // power was lost mid-write: keep the next record off that line
		if _, err := f.Write([]byte("\n")); err != nil {
			f.Close()
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.Close()
}

func (s *Store) apply(r Record) {
	s.log = append(s.log, r)
	s.seq = max(s.seq, r.Seq)
	if r.Kind != mod {
		if it := s.items[r.ID]; it == nil {
			s.items[r.ID] = &Item{Record: r, Touched: r.Seq}
			if r.From != nil {
				s.items[r.ID].stamp = r.From.Stamp
			}
			s.order = append(s.order, r.ID)
		} else if it.From != nil && r.From != nil && it.From.Key == r.From.Key { // a newer copy
			it.Record, it.Touched, it.stamp, it.withdrawn = r, r.Seq, r.From.Stamp, false
		}
		return
	}
	it := s.items[r.Target]
	if it == nil {
		if r.Action == Remove { // its content is gone from the file already
			s.gone[r.Target] = Gone{r.Target, r.Category == foreign, r.Seq}
		}
		return
	}
	it.Touched = r.Seq
	switch r.Action {
	case withdraw:
		it.withdrawn, it.stamp = true, r.From.Stamp
	case Hide:
		it.Hidden = true
	case Unhide:
		it.Hidden, it.withdrawn = false, false
	case Endorse:
		it.Endorsed = true
	case Unendorse:
		it.Endorsed = false
	case Pin:
		it.Pinned = true
	case Unpin:
		it.Pinned = false
	case Remove:
		s.gone[r.Target] = Gone{r.Target, it.From != nil, r.Seq}
		delete(s.items, r.Target)
		for i, id := range s.order {
			if id == r.Target {
				s.order = append(s.order[:i], s.order[i+1:]...)
				break
			}
		}
	}
}

func (s *Store) write(r Record) (Record, error) {
	r.Seq = s.seq + 1
	r.Time = s.Now().Unix()
	salt := make([]byte, 8)
	rand.Read(salt)
	b, _ := json.Marshal(r)
	sum := sha256.Sum256(append(b, salt...))
	r.ID = hex.EncodeToString(sum[:10])
	return r, s.append(r)
}

func (s *Store) append(l ...Record) error {
	var buf []byte
	for _, r := range l {
		b, err := r.line()
		if err != nil {
			return err
		}
		buf = append(buf, b...)
	}
	if _, err := s.f.Write(buf); err != nil {
		return err
	}
	if err := s.f.Sync(); err != nil {
		return err
	}
	for _, r := range l {
		s.apply(r)
	}
	return nil
}

// Arrival is something another outpost sent, already checked by the caller.
type Arrival struct {
	Record *Record // nil if it was withdrawn
	Target string  // what was withdrawn
	From   From
}

// Results of Import.
const (
	Added     = "added"
	Updated   = "updated"
	Withdrawn = "withdrawn"
	Known     = "known"   // already here, or older than what is here
	Refused   = "refused" // removed by this operator, or the ID is taken
)

// Import stores arrivals in one go and says what became of each.
func (s *Store) Import(list []Arrival) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(list))
	var write []Record
	now := s.Now().Unix()
	stamps, keys := map[string]int64{}, map[string]string{} // of arrivals earlier in the same list
	for i, a := range list {
		id := a.Target
		if a.Record != nil {
			id = a.Record.ID
		}
		it, from := s.items[id], a.From
		from.Received = now
		old, again := stamps[id]
		if it != nil && !again {
			old = it.stamp
		}
		_, gone := s.gone[id]
		switch {
		case gone:
			out[i] = Refused
		case it != nil && it.From == nil:
			out[i] = Refused // it was written here
		case it != nil && it.From.Key != from.Key, again && keys[id] != from.Key:
			out[i] = Refused
		case (it != nil || again) && from.Stamp <= old:
			out[i] = Known
		case a.Record == nil && it == nil:
			out[i] = Known // never had it
		default:
			s.seq++
			r := Record{Seq: s.seq, ID: id, Kind: mod, Target: id, Action: withdraw, Time: now, From: &from}
			out[i] = Withdrawn
			if a.Record != nil {
				r = *a.Record
				r.Seq, r.From = s.seq, &from
				if out[i] = Added; it != nil {
					out[i] = Updated
				}
			} else {
				r.ID = id + "-" + strconv.FormatInt(from.Stamp, 10)
				r.From = &From{Key: from.Key, Outpost: from.Outpost, Stamp: from.Stamp, Received: now}
			}
			stamps[id], keys[id] = from.Stamp, from.Key
			write = append(write, r)
		}
	}
	if len(write) == 0 {
		return out, nil
	}
	return out, s.append(write...)
}

// Erased reports whether an operator removed a contribution for good.
func (s *Store) Erased(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, gone := s.gone[id]
	return gone
}

// GoneSince lists contributions erased after a cursor.
func (s *Store) GoneSince(since int64) []Gone {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Gone
	for _, g := range s.gone {
		if g.Touched > since {
			out = append(out, g)
		}
	}
	return out
}

// Add stores a contribution and returns it with its ID.
func (s *Store) Add(r Record) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(r)
}

// Moderate records an operator decision.
func (s *Store) Moderate(target, action string) error {
	switch action {
	case Hide, Unhide, Endorse, Unendorse, Pin, Unpin, Remove:
	default:
		return errors.New("unknown action")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items[target] == nil {
		return ErrNotFound
	}
	r := Record{Kind: mod, Target: target, Action: action}
	if action == Remove && s.items[target].From != nil {
		r.Category = foreign
	}
	if _, err := s.write(r); err != nil {
		return err
	}
	if action == Remove {
		return s.erase(target)
	}
	return nil
}

// erase rewrites the log without one record. The new file replaces the old one
// in a single step, so losing power leaves one or the other intact.
func (s *Store) erase(id string) error {
	kept := make([]Record, 0, len(s.log))
	var buf bytes.Buffer
	for _, r := range s.log {
		if r.ID == id {
			continue
		}
		kept = append(kept, r)
		b, err := r.line()
		if err != nil {
			return err
		}
		buf.Write(b)
	}
	s.f.Close() // Windows cannot replace a file that is open
	werr := WriteFile(s.path, buf.Bytes(), 0o644)
	f, err := os.OpenFile(s.path, os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	s.f = f
	if werr == nil {
		s.log = kept
	}
	return werr
}

func (s *Store) Get(id string) (Item, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	it := s.items[id]
	if it == nil {
		return Item{}, false
	}
	return s.view(it), true
}

// List returns items the filter accepts, newest first. Order follows arrival,
// not the clock, because an outpost may have no reliable time source.
func (s *Store) List(keep func(Item) bool) []Item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Item
	for i := len(s.order) - 1; i >= 0; i-- {
		if it := s.view(s.items[s.order[i]]); keep(it) {
			out = append(out, it)
		}
	}
	return out
}

// Changes lists the IDs touched after a cursor, oldest first, and the new
// cursor.
func (s *Store) Changes(since int64) ([]string, int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var ids []string
	seen := map[string]bool{}
	for _, r := range s.log {
		id := r.ID
		if r.Kind == mod {
			id = r.Target
		}
		if r.Seq > since && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, s.seq
}

// WriteFile replaces a file atomically.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
