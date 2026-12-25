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
	"sync"
	"time"
)

// Record kinds.
const (
	Post  = "post"  // a notice on the board
	Reply = "reply" // a reply to a post
	Page  = "page"  // a community wiki page, or a new revision of one
	Key   = "key"   // a PGP public key
	mod   = "mod"   // an operator decision about another record
)

// Moderation actions.
const (
	Hide      = "hide"
	Unhide    = "unhide"
	Endorse   = "endorse" // for keys: the operator vouches for the owner
	Unendorse = "unendorse"
	Pin       = "pin"
	Unpin     = "unpin"
	Remove    = "remove" // erases the content from disk
)

var ErrNotFound = errors.New("not found")

type Record struct {
	Seq      int64  `json:"seq"`
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Time     int64  `json:"time"`
	Author   string `json:"author,omitempty"`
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
	Target      string  `json:"target,omitempty"`
	Action      string  `json:"action,omitempty"`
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
}

type Store struct {
	path  string
	mu    sync.RWMutex
	f     *os.File
	log   []Record
	items map[string]*Item
	order []string
	seq   int64
	// Skipped counts unreadable lines found at start-up.
	Skipped int
	// Now is the clock for new records.
	Now func() time.Time
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	s := &Store{path: path, items: map[string]*Item{}, Now: time.Now}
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
				if json.Unmarshal(t, &rec) != nil || rec.ID == "" {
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
		if s.items[r.ID] == nil {
			s.items[r.ID] = &Item{Record: r}
			s.order = append(s.order, r.ID)
		}
		return
	}
	it := s.items[r.Target]
	if it == nil {
		return
	}
	switch r.Action {
	case Hide:
		it.Hidden = true
	case Unhide:
		it.Hidden = false
	case Endorse:
		it.Endorsed = true
	case Unendorse:
		it.Endorsed = false
	case Pin:
		it.Pinned = true
	case Unpin:
		it.Pinned = false
	case Remove:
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
	line, err := json.Marshal(r)
	if err != nil {
		return r, err
	}
	if _, err := s.f.Write(append(line, '\n')); err != nil {
		return r, err
	}
	if err := s.f.Sync(); err != nil {
		return r, err
	}
	s.apply(r)
	return r, nil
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
	if _, err := s.write(Record{Kind: mod, Target: target, Action: action}); err != nil {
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
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		buf.Write(append(b, '\n'))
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
	return *it, true
}

// List returns items the filter accepts, newest first. Order follows arrival,
// not the clock, because an outpost may have no reliable time source.
func (s *Store) List(keep func(Item) bool) []Item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Item
	for i := len(s.order) - 1; i >= 0; i-- {
		if it := *s.items[s.order[i]]; keep(it) {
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
