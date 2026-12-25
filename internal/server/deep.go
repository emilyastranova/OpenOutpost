package server

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/library"
	"openoutpost/internal/search"
	"openoutpost/internal/zim"
)

// Archives can be searched in full in two ways. An operator can build an
// index, which takes space and answers at once. Without one, a deep search
// reads the whole archive while the visitor waits.

type indexJob struct {
	State       string // "waiting", "building" or "failed"
	Done, Total int
	Error       string
	stop        bool
}

func (j indexJob) Percent() int { return j.Done * 100 / max(1, j.Total) }

type indexes struct {
	dir  string
	mu   sync.RWMutex // held for reading during searches, so files are not closed underneath
	open map[string]*search.Index
	jmu  sync.Mutex
	jobs map[string]*indexJob
	turn sync.Mutex // one build at a time
}

func newIndexes(dir string) *indexes {
	// Left over from a build that was cut short.
	for _, p := range []string{"*.tmp", "*.new"} {
		l, _ := filepath.Glob(filepath.Join(dir, p))
		for _, f := range l {
			os.Remove(f)
		}
	}
	return &indexes{dir: dir, open: map[string]*search.Index{}, jobs: map[string]*indexJob{}}
}

// close stops any build and waits for it to tidy up.
func (x *indexes) close() {
	x.jmu.Lock()
	for _, j := range x.jobs {
		j.stop = true
	}
	x.jmu.Unlock()
	x.turn.Lock()
	defer x.turn.Unlock()
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, i := range x.open {
		if i != nil {
			i.Close()
		}
	}
	x.open = map[string]*search.Index{}
}

// refresh notices indexes made by the command line while the site was running.
func (x *indexes) refresh() {
	x.mu.Lock()
	defer x.mu.Unlock()
	for n, i := range x.open {
		if i == nil {
			delete(x.open, n)
		}
	}
}

func (x *indexes) path(z library.Archive) string { return filepath.Join(x.dir, z.Name+".idx") }

// use runs f with the archive's index and reports whether there is one.
func (x *indexes) use(z library.Archive, f func(*search.Index)) bool {
	x.mu.RLock()
	i, known := x.open[z.Name]
	if known && (i == nil || i.ID == z.Zim.UUID()) {
		defer x.mu.RUnlock()
		if i != nil && f != nil {
			f(i)
		}
		return i != nil
	}
	x.mu.RUnlock()

	x.mu.Lock()
	if old := x.open[z.Name]; old != nil {
		old.Close()
	}
	i, err := search.Open(x.path(z))
	if err == nil && i.ID != z.Zim.UUID() { // made for another edition
		i.Close()
		i = nil
	} else if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("index %s: %v", z.Name, err)
		}
		i = nil
	}
	x.open[z.Name] = i
	x.mu.Unlock()
	if i == nil {
		return false
	}
	return x.use(z, f)
}

func (x *indexes) forget(name string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if i := x.open[name]; i != nil {
		i.Close()
	}
	delete(x.open, name)
}

func (x *indexes) remove(z library.Archive) error {
	x.forget(z.Name)
	err := os.Remove(x.path(z))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (x *indexes) job(name string) *indexJob {
	x.jmu.Lock()
	defer x.jmu.Unlock()
	if j := x.jobs[name]; j != nil {
		c := *j
		return &c
	}
	return nil
}

func (x *indexes) cancel(name string) {
	x.jmu.Lock()
	defer x.jmu.Unlock()
	if j := x.jobs[name]; j != nil {
		j.stop = true
		if j.State != "building" {
			delete(x.jobs, name)
		}
	}
}

// build starts indexing in the background.
func (x *indexes) build(z library.Archive) {
	x.jmu.Lock()
	if j := x.jobs[z.Name]; j != nil && j.State != "failed" {
		x.jmu.Unlock()
		return
	}
	j := &indexJob{State: "waiting"}
	x.jobs[z.Name] = j
	x.jmu.Unlock()
	set := func(f func()) { x.jmu.Lock(); f(); x.jmu.Unlock() }
	go func() {
		x.turn.Lock()
		defer x.turn.Unlock()
		stopped := func() (s bool) { set(func() { s = j.stop }); return }
		if stopped() {
			return
		}
		set(func() { j.State = "building" })
		tmp := x.path(z) + ".new"
		err := search.BuildArchive(z.Zim, tmp, func(d, t int) { set(func() { j.Done, j.Total = d, t }) }, stopped)
		if err == nil {
			x.forget(z.Name)
			if err = os.Rename(tmp, x.path(z)); err == nil {
				x.forget(z.Name)
			}
		}
		set(func() {
			if err == nil || err == zim.ErrStopped {
				delete(x.jobs, z.Name)
				return
			}
			log.Printf("index %s: %v", z.Name, err)
			j.State, j.Error = "failed", err.Error()
		})
	}()
}

// inArchive finds articles by title, then by content if there is an index.
// Snippets mean unpacking articles, so they stop once time is up.
func (s *Server) inArchive(z library.Archive, q string, limit int, until time.Time) []hit {
	var out []hit
	seen := map[uint32]bool{}
	add := func(e zim.Entry, snippet string) {
		if !seen[e.Index] && len(out) < limit {
			seen[e.Index] = true
			out = append(out, hit{Title: e.Title, URL: readURL("/read/", z.Name, e), Snippet: snippet, In: z.Title, Prov: z.Prov})
		}
	}
	words := search.Query(q)
	var found []search.Hit
	s.idx.use(z, func(x *search.Index) {
		var err error
		if found, err = x.Search(words, 200); err != nil {
			log.Printf("index %s: %v", z.Name, err)
		}
	})
	titles := limit
	if len(found) > 0 {
		titles = min(5, limit)
	}
	for _, e := range z.Zim.Suggest(q, titles) {
		add(e, "")
	}
	// Among good matches, prefer those whose title has the words too.
	type ranked struct {
		e     zim.Entry
		score float64
	}
	var rank []ranked
	for _, h := range found {
		if e, err := z.Zim.Entry(h.Entry); err == nil {
			for _, w := range words {
				if search.Match(e.Title, []string{w}) > 0 {
					h.Score *= 1.5
				}
			}
			rank = append(rank, ranked{e, h.Score})
		}
	}
	slices.SortStableFunc(rank, func(a, b ranked) int {
		if a.score > b.score {
			return -1
		} else if a.score < b.score {
			return 1
		}
		return 0
	})
	for i, r := range rank {
		if len(out) == limit {
			break
		}
		snippet := ""
		if i < 8 && !seen[r.e.Index] && time.Now().Before(until) {
			if c, err := loadArticle(z, r.e); err == nil {
				snippet = snippetFor(c.Text, words)
			}
		}
		add(r.e, snippet)
	}
	return out
}

// snippetFor shows the part of a text where the words are found.
func snippetFor(text string, words []string) string {
	for _, w := range words {
		if w = w[:max(1, len(w)-1)]; strings.Contains(strings.ToLower(text), w) {
			return library.Snippet(text, w)
		}
	}
	return library.Snippet(text, "")
}

// deepSearch reads through archives that have no index.
type deepSearch struct {
	mu      sync.Mutex
	hits    []scored
	percent int
	where   string
	running bool
	partial bool // stopped before reaching the end
	seen    time.Time
}

type scored struct {
	hit
	score int
}

const (
	deepLimit = 60
	deepIdle  = 2 * time.Minute  // stops when nobody has looked for this long
	deepKeep  = 10 * time.Minute // how long results are remembered
	deepMost  = 2                // running at once
)

type deepSearches struct {
	mu sync.Mutex
	m  map[string]*deepSearch
}

type deepView struct {
	Hits             []hit
	Percent          int
	Where            string
	Running, Partial bool
	Busy             bool // too many others are running
}

// unindexed lists the archives a normal search cannot look inside.
func (s *Server) unindexed() []library.Archive {
	var out []library.Archive
	for _, z := range s.lib.Archives() {
		if !s.idx.use(z, nil) {
			out = append(out, z)
		}
	}
	return out
}

// deep starts a deep search, or reports how far an earlier one has come.
func (s *Server) deep(q string) deepView {
	words := search.Query(q)
	if len(words) == 0 {
		return deepView{}
	}
	key := strings.Join(words, " ")
	s.deeps.mu.Lock()
	running := 0
	for k, d := range s.deeps.m {
		d.mu.Lock()
		if d.running {
			running++
		} else if time.Since(d.seen) > deepKeep {
			delete(s.deeps.m, k)
		}
		d.mu.Unlock()
	}
	d := s.deeps.m[key]
	if d == nil {
		if running >= deepMost {
			s.deeps.mu.Unlock()
			return deepView{Busy: true}
		}
		d = &deepSearch{running: true, seen: time.Now()}
		s.deeps.m[key] = d
		go s.scan(d, words)
	}
	s.deeps.mu.Unlock()
	// Small libraries finish quickly, so give them a moment.
	for range 15 {
		d.mu.Lock()
		run := d.running
		d.mu.Unlock()
		if !run {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seen = time.Now()
	v := deepView{Percent: d.percent, Where: d.where, Running: d.running, Partial: d.partial}
	for _, h := range d.hits {
		v.Hits = append(v.Hits, h.hit)
	}
	return v
}

func (s *Server) scan(d *deepSearch, words []string) {
	stop := func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return time.Since(d.seen) > deepIdle
	}
	archives := s.unindexed()
	var size, before int64
	for _, z := range archives {
		size += z.Size
	}
	partial := false
	for _, z := range archives {
		d.mu.Lock()
		d.where = z.Title
		d.mu.Unlock()
		refs, err := z.Zim.Pages(stop)
		if err == nil {
			err = z.Zim.ReadPages(refs, func(i int, html []byte) error {
				if i%64 == 0 {
					if stop() {
						return zim.ErrStopped
					}
					d.mu.Lock()
					d.percent = int((before + z.Size*int64(i)/int64(len(refs))) * 100 / max(1, size))
					d.mu.Unlock()
				}
				if !search.MayContain(bytes.ToLower(html), words) {
					return nil
				}
				c := clean.HTML(string(html), nil)
				score := search.Match(c.Title+"\n"+c.Text, words)
				if score == 0 || c.Refresh != "" {
					return nil
				}
				if search.Match(c.Title, words) > 0 {
					score += 1000
				}
				e, err := z.Zim.Entry(refs[i].Index)
				if err != nil {
					return nil
				}
				d.mu.Lock()
				defer d.mu.Unlock()
				if len(d.hits) == deepLimit && score <= d.hits[deepLimit-1].score {
					return nil
				}
				h := scored{hit{Title: e.Title, URL: readURL("/read/", z.Name, e), Snippet: snippetFor(c.Text, words), In: z.Title, Prov: z.Prov}, score}
				at, _ := slices.BinarySearchFunc(d.hits, h, func(a, b scored) int { return b.score - a.score })
				d.hits = slices.Insert(d.hits, at, h)
				d.hits = d.hits[:min(len(d.hits), deepLimit)]
				return nil
			})
		}
		if err != nil {
			partial = true
			if err == zim.ErrStopped {
				break
			}
			log.Printf("deep search in %s: %v", z.Name, err)
		}
		before += z.Size
	}
	d.mu.Lock()
	d.running, d.partial, d.percent, d.seen = false, partial, 100, time.Now()
	d.mu.Unlock()
}
