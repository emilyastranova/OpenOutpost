package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/carry"
	"openoutpost/internal/store"
)

// Trust an operator can place in another outpost.
const (
	unknown = ""
	trusted = "trusted" // its parcels are taken in at once
	blocked = "blocked"
)

// neighbour is another outpost, as remembered here.
type neighbour struct {
	Key      string   `json:"key,omitempty"` // empty until its first parcel arrives
	Code     string   `json:"code"`
	Name     string   `json:"name"`
	Short    string   `json:"short,omitempty"`    // what follows the @ there, if it chose something
	ShortAt  int64    `json:"short_at,omitempty"` // when it said so
	About    string   `json:"about,omitempty"`    // what it is for, in its own words
	Address  string   `json:"address,omitempty"`  // the secure one that only it has
	Trust    string   `json:"trust,omitempty"`
	Software bool     `json:"software,omitempty"` // may offer new versions of OpenOutpost
	Seen     int64    `json:"seen,omitempty"`     // when its last parcel was packed
	Got      int64    `json:"got,omitempty"`      // everything up to here has arrived
	Acked    int64    `json:"acked,omitempty"`    // it has everything of ours up to here
	Have     []string `json:"have,omitempty"`
}

// delivery is a line in the log of parcels handed over.
type delivery struct {
	Time    int64  `json:"time"`
	Out     bool   `json:"out,omitempty"`
	Outpost string `json:"outpost"`
	Code    string `json:"code,omitempty"`
	Runner  string `json:"runner,omitempty"`
	Size    int64  `json:"size"`
	Note    string `json:"note"`
}

// shared is a plugin entry from another outpost.
type shared struct {
	carry.Line
	Stamp    int64 `json:"stamp"`
	Gone     bool  `json:"gone,omitempty"`
	Received int64 `json:"received"`
	Until    int64 `json:"until,omitempty"` // in milliseconds
}

func ended(until int64) bool { return until > 0 && until < time.Now().UnixMilli() }

// dropEnded erases entries that were only meant for some time. Copies that
// arrive later are refused, since they say so too. The lock must be held.
func (n *network) dropEnded() {
	maps.DeleteFunc(n.Entries, func(_ string, e shared) bool { return ended(e.Until) })
}

type mine struct {
	Hash  string `json:"hash"` // "" once it is gone
	Stamp int64  `json:"stamp"`
}

// network is everything known about other outposts, saved as outposts.json.
type network struct {
	file string
	id   *carry.Identity
	mu   sync.Mutex

	Outposts []*neighbour      `json:"outposts"`
	Log      []delivery        `json:"log"`
	Entries  map[string]shared `json:"entries"` // by key/plugin/id
	Mine     map[string]mine   `json:"mine"`    // by plugin/id
	People   map[string]away   `json:"people"`  // by key/username
	Sent     map[string]mine   `json:"sent"`    // descriptions of people here, by username
	Town     townState         `json:"town"`    // sharing one certificate

	counts  map[string][]map[string]int // reactions, by post; made when needed
	names   map[string]int              // how many outposts go by each name
	handles map[string]int              // and by what follows the @
}

func openNetwork(dir string) (*network, error) {
	id, err := carry.Load(filepath.Join(dir, "identity.json"))
	if err != nil {
		return nil, err
	}
	n := &network{file: filepath.Join(dir, "outposts.json"), id: id, Entries: map[string]shared{}, Mine: map[string]mine{}}
	b, err := os.ReadFile(n.file)
	if err == nil {
		err = json.Unmarshal(b, n)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if n.Entries == nil {
		n.Entries = map[string]shared{}
	}
	if n.Mine == nil {
		n.Mine = map[string]mine{}
	}
	if n.People == nil {
		n.People = map[string]away{}
	}
	if n.Sent == nil {
		n.Sent = map[string]mine{}
	}
	n.count()
	return n, nil
}

// change edits the state and saves it.
func (n *network) change(f func()) {
	n.mu.Lock()
	defer n.mu.Unlock()
	f()
	n.counts = nil
	n.count()
	if len(n.Log) > 300 {
		n.Log = n.Log[len(n.Log)-300:]
	}
	b, err := json.Marshal(n)
	if err == nil {
		err = store.WriteFile(n.file, append(b, '\n'), 0o600)
	}
	if err != nil {
		log.Print("outposts: ", err)
	}
}

func (n *network) count() {
	n.names, n.handles = map[string]int{}, map[string]int{}
	for _, x := range n.Outposts {
		n.names[accounts.Key(x.Name)]++
		n.handles[x.handle()]++
	}
}

// find must be called with the lock held.
func (n *network) find(key, code string) *neighbour {
	for _, x := range n.Outposts {
		if key != "" && x.Key == key || x.Code == code {
			return x
		}
	}
	return nil
}

// get returns a copy of what is known about an outpost.
func (n *network) get(key string) neighbour {
	n.mu.Lock()
	defer n.mu.Unlock()
	if x := n.find(key, carry.Code(key)); x != nil {
		return *x
	}
	return neighbour{Key: key, Code: carry.Code(key)}
}

func (n *network) trusts(key string) bool { return n.get(key).Trust == trusted }

// meet notes an outpost's current name. The lock must be held.
func (n *network) meet(key, name string) *neighbour {
	x := n.find(key, carry.Code(key))
	if x == nil {
		x = &neighbour{Code: carry.Code(key)}
		if len(n.Outposts) >= 2000 { // far more than walking distance
			return x
		}
		n.Outposts = append(n.Outposts, x)
	}
	x.Key, x.Name = key, name
	return x
}

func (n *network) list() []neighbour {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []neighbour
	for _, x := range n.Outposts {
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Trust == trusted) != (out[j].Trust == trusted) {
			return out[i].Trust == trusted
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (n *network) recent(max int) []delivery {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []delivery
	for i := len(n.Log) - 1; i >= 0 && len(out) < max; i-- {
		out = append(out, n.Log[i])
	}
	return out
}

// ownEntries signs what this outpost's plugins share. Entries that changed or
// went away since last time get a new stamp.
func (s *Server) ownEntries() []carry.Line {
	list, answered := s.plug.Shared()
	list = append(list, s.reactionEntries()...)
	answered[carried] = true
	name := s.config().Name
	var items []carry.Item
	s.net.change(func() {
		s.net.dropEnded()
		now := time.Now().Unix()
		seen := map[string]bool{}
		next := func(old int64) int64 { return max(old+1, now) }
		for _, e := range list {
			k := e.Plugin + "/" + e.ID
			if seen[k] {
				continue
			}
			if ended(e.Until) {
				continue
			}
			seen[k] = true
			h := sha256.Sum256(append([]byte(name+"\n"), e.Value...))
			sum := hex.EncodeToString(h[:12])
			if e.Until > 0 {
				sum += fmt.Sprintf("-%x", e.Until)
			}
			m := s.net.Mine[k]
			if m.Hash != sum {
				m = mine{sum, next(m.Stamp)}
				s.net.Mine[k] = m
			}
			items = append(items, carry.Item{Type: carry.Entry, Outpost: name, Stamp: m.Stamp, Plugin: e.Plugin, Target: e.ID, Time: e.Time, Until: e.Until, Value: e.Value})
		}
		for k, m := range s.net.Mine {
			p, id, _ := strings.Cut(k, "/")
			if seen[k] || !answered[p] && m.Hash != "" {
				continue
			}
			if m.Hash != "" {
				m = mine{"", next(m.Stamp)}
				s.net.Mine[k] = m
			} else if now-m.Stamp > 400*24*3600 {
				delete(s.net.Mine, k)
				continue
			}
			items = append(items, carry.Item{Type: carry.Withdraw, Outpost: name, Stamp: m.Stamp, Plugin: p, Target: id})
		}
	})
	var out []carry.Line
	for _, i := range items {
		if x, err := s.net.id.Sign("item", i); err == nil {
			out = append(out, carry.Line{Signed: x})
		}
	}
	return out
}

// takeEntry stores an entry from elsewhere. The lock must be held.
func (n *network) takeEntry(l carry.Line, i carry.Item) string {
	k := l.Key + "/" + i.Plugin + "/" + i.Target
	old, ok := n.Entries[k]
	if ok && i.Stamp <= old.Stamp {
		return store.Known
	}
	if ended(i.Until) {
		delete(n.Entries, k)
		return store.Known
	}
	gone := i.Type == carry.Withdraw
	if !ok && len(n.Entries) >= 20000 {
		return store.Refused
	}
	n.Entries[k] = shared{l, i.Stamp, gone, time.Now().Unix(), i.Until}
	switch {
	case gone && (!ok || old.Gone):
		return store.Known
	case gone:
		return store.Withdrawn
	case ok && !old.Gone:
		return store.Updated
	}
	return store.Added
}

// PluginShared gives a plugin the entries that came from other outposts.
func (s *Server) PluginShared(plugin string) []map[string]any {
	out := []map[string]any{}
	s.net.mu.Lock()
	defer s.net.mu.Unlock()
	for _, e := range s.net.Entries {
		var i carry.Item
		if e.Gone || ended(e.Until) || json.Unmarshal([]byte(e.Data), &i) != nil || i.Plugin != plugin {
			continue
		}
		x := s.net.find(e.Key, carry.Code(e.Key))
		if x != nil && x.Trust == blocked {
			continue
		}
		out = append(out, map[string]any{"id": i.Target, "data": i.Value, "from": i.Outpost, "code": carry.Code(e.Key),
			"trusted": x != nil && x.Trust == trusted, "via": via(e.Path), "time": i.Time, "received": e.Received * 1000})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i]["code"].(string)+out[i]["id"].(string) < out[j]["code"].(string)+out[j]["id"].(string)
	})
	return out
}

func via(path []store.Hop) string {
	var l []string
	for _, h := range path {
		l = append(l, h.Outpost)
	}
	return strings.Join(l, ", then ")
}
