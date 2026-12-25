// Package library indexes reference material: ZIM archives, Markdown pages,
// PDFs, videos and other files in one folder.
package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/store"
	"openoutpost/internal/zim"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// Provenance kinds. Everything a reader sees carries exactly one.
const (
	Source    = "source"    // a backup of something published elsewhere
	Outpost   = "outpost"   // added by the operator, with no upstream recorded
	Community = "community" // contributed by someone on the network
)

// Integrity of a file whose checksum was recorded.
const (
	Unrecorded = ""
	Checking   = "checking"
	Verified   = "verified"
	Changed    = "changed"
)

type Provenance struct {
	Kind      string `json:"kind"`
	Origin    string `json:"origin,omitempty"`
	Retrieved string `json:"retrieved,omitempty"`
	License   string `json:"license,omitempty"`
	Integrity string `json:"integrity,omitempty"`
	Author    string `json:"author,omitempty"`
	Endorsed  bool   `json:"endorsed,omitempty"`
	// Signature is "", "signed" (valid, owner not vouched for) or "vouched".
	Signature   string `json:"signature,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

type Doc struct {
	Path  string     `json:"path"`
	Title string     `json:"title"`
	Kind  string     `json:"type"` // page, pdf, video, audio, image, file
	Shelf string     `json:"shelf"`
	Size  int64      `json:"size"`
	Prov  Provenance `json:"provenance"`
	Body  string     `json:"-"`

	file, lower string
	mod         time.Time
	sum         string
}

func (d Doc) File() string { return d.file }

type Archive struct {
	Name     string       `json:"name"`
	Title    string       `json:"title"`
	Summary  string       `json:"summary,omitempty"`
	Language string       `json:"language,omitempty"`
	Articles uint32       `json:"articles"`
	Size     int64        `json:"size"`
	Prov     Provenance   `json:"provenance"`
	Zim      *zim.Archive `json:"-"`

	rel, file, sum string
	mod            time.Time
}

// SourceInfo is what sources.json records about a file.
type SourceInfo struct {
	Title     string `json:"title,omitempty"`
	Origin    string `json:"origin,omitempty"`
	Retrieved string `json:"retrieved,omitempty"`
	License   string `json:"license,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	Download  string `json:"download,omitempty"` // where the copy came from, if not the source itself
}

type Library struct {
	dir, cacheFile string

	scan sync.Mutex // one scan at a time
	mu   sync.RWMutex
	docs map[string]*Doc
	list []*Doc
	zims []*Archive
	bad  []string
}

const sourcesFile = "sources.json"

func Open(dir, cacheFile string) (*Library, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	l := &Library{dir: dir, cacheFile: cacheFile}
	return l, l.Rescan()
}

// Rescan rebuilds the index. Archives that have not changed stay open.
func (l *Library) Rescan() error {
	l.scan.Lock()
	defer l.scan.Unlock()
	sources, err := ReadSources(l.dir)
	if err != nil {
		return err
	}
	l.mu.RLock()
	open := map[string]*Archive{}
	for _, z := range l.zims {
		open[z.rel] = z
	}
	l.mu.RUnlock()

	docs, names := map[string]*Doc{}, map[string]bool{}
	var list []*Doc
	var zims []*Archive
	var bad []string
	err = filepath.WalkDir(l.dir, func(file string, e fs.DirEntry, err error) error {
		if err != nil {
			bad = append(bad, err.Error())
			return nil
		}
		if strings.HasPrefix(e.Name(), ".") && file != l.dir {
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		st, err := os.Stat(file) // follows links, so files can live on another drive
		if err != nil || !st.Mode().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(l.dir, file)
		rel = filepath.ToSlash(rel)
		if rel == sourcesFile {
			return nil
		}
		info := sources[rel]
		if strings.EqualFold(path.Ext(rel), ".zim") {
			z := open[rel]
			if z == nil || z.Size != st.Size() || !z.mod.Equal(st.ModTime()) {
				a, err := zim.Open(file)
				if err != nil {
					bad = append(bad, rel+": "+err.Error())
					return nil
				}
				z = &Archive{Zim: a}
			}
			// Copy, so readers of the old index never see a half-updated entry.
			next := &Archive{Zim: z.Zim, rel: rel, file: file, mod: st.ModTime(), Size: st.Size()}
			next.describe(info)
			for base, n := next.Name, 2; names[next.Name]; n++ {
				next.Name = fmt.Sprintf("%s-%d", base, n)
			}
			names[next.Name] = true
			zims = append(zims, next)
			return nil
		}
		d := &Doc{Path: rel, file: file, mod: st.ModTime(), Size: st.Size(), Kind: kindOf(rel)}
		if i := strings.Index(rel, "/"); i > 0 {
			d.Shelf = humanise(rel[:i])
		} else {
			d.Shelf = "General"
		}
		d.Title = humanise(strings.TrimSuffix(path.Base(rel), path.Ext(rel)))
		if d.Kind == "page" {
			b, err := os.ReadFile(file)
			if err != nil {
				bad = append(bad, rel+": "+err.Error())
				return nil
			}
			meta, body := FrontMatter(string(b))
			d.Body = body
			if t := first(meta["title"], heading(body)); t != "" {
				d.Title = t
			}
			info.Origin = first(info.Origin, meta["source"])
			info.Retrieved = first(info.Retrieved, meta["retrieved"])
			info.License = first(info.License, meta["license"])
		}
		d.Title = first(info.Title, d.Title)
		d.Prov, d.sum = provenance(info), info.SHA256
		d.lower = strings.ToLower(d.Title + "\n" + d.Body)
		docs[rel] = d
		list = append(list, d)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Shelf != list[j].Shelf {
			return list[i].Shelf < list[j].Shelf
		}
		return strings.ToLower(list[i].Title) < strings.ToLower(list[j].Title)
	})
	sort.Slice(zims, func(i, j int) bool { return zims[i].Title < zims[j].Title })
	for _, b := range bad {
		log.Print("library: skipped ", b)
	}
	// Archives that were replaced or removed are left for the garbage
	// collector to close, because a request may still be reading them.
	l.mu.Lock()
	l.docs, l.list, l.zims, l.bad = docs, list, zims, bad
	l.mu.Unlock()
	go l.verify(list, zims)
	return nil
}

func (a *Archive) describe(info SourceInfo) {
	z := a.Zim
	a.Name = slug(strings.TrimSuffix(path.Base(a.rel), path.Ext(a.rel)))
	a.Title = first(info.Title, z.Meta("Title"), a.Name)
	a.Summary, a.Language, a.Articles = z.Meta("Description"), z.Meta("Language"), z.Articles()
	a.Prov = provenance(info)
	a.Prov.Kind = Source
	a.Prov.Origin = first(info.Origin, z.Meta("Source"), z.Meta("Creator"))
	a.Prov.Retrieved = first(info.Retrieved, z.Meta("Date"))
	a.Prov.License = first(info.License, z.Meta("License"))
	a.sum = info.SHA256
}

func provenance(i SourceInfo) Provenance {
	p := Provenance{Kind: Outpost, Origin: i.Origin, Retrieved: i.Retrieved, License: i.License}
	if i.Origin != "" {
		p.Kind = Source
	}
	if i.SHA256 != "" {
		p.Integrity = Checking
	}
	return p
}

type checked struct {
	Size int64  `json:"size"`
	Mod  int64  `json:"mod"`
	Sum  string `json:"sum"`
}

// verify hashes files that have a recorded checksum. Results are remembered,
// so a large archive is only read in full once unless it changes.
func (l *Library) verify(docs []*Doc, zims []*Archive) {
	l.scan.Lock()
	defer l.scan.Unlock()
	cache := map[string]checked{}
	if b, err := os.ReadFile(l.cacheFile); err == nil {
		json.Unmarshal(b, &cache)
	}
	dirty := false
	check := func(rel, file, want string, size int64, mod time.Time, p *Provenance) {
		if want == "" {
			return
		}
		c := cache[rel]
		if c.Sum == "" || c.Size != size || c.Mod != mod.UnixNano() {
			sum, err := HashFile(file)
			if err != nil {
				log.Print("library: ", err)
				return
			}
			c = checked{size, mod.UnixNano(), sum}
			cache[rel], dirty = c, true
		}
		l.mu.Lock()
		if p.Integrity = Changed; strings.EqualFold(c.Sum, want) {
			p.Integrity = Verified
		}
		l.mu.Unlock()
	}
	for _, d := range docs {
		check(d.Path, d.file, d.sum, d.Size, d.mod, &d.Prov)
	}
	for _, z := range zims {
		check(z.rel, z.file, z.sum, z.Size, z.mod, &z.Prov)
	}
	if dirty {
		b, _ := json.MarshalIndent(cache, "", " ")
		if err := store.WriteFile(l.cacheFile, b, 0o644); err != nil {
			log.Print("library: ", err)
		}
	}
}

func HashFile(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func ReadSources(dir string) (map[string]SourceInfo, error) {
	m := map[string]SourceInfo{}
	b, err := os.ReadFile(filepath.Join(dir, sourcesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", sourcesFile, err)
	}
	return m, nil
}

func WriteSources(dir string, m map[string]SourceInfo) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFile(filepath.Join(dir, sourcesFile), append(b, '\n'), 0o644)
}

// Record notes where a file came from, given that its checksum was just
// confirmed. It saves reading a very large file again at the next scan.
func (l *Library) Record(rel string, info SourceInfo) error {
	l.scan.Lock()
	defer l.scan.Unlock()
	st, err := os.Stat(filepath.Join(l.dir, filepath.FromSlash(rel)))
	if err != nil {
		return err
	}
	m, err := ReadSources(l.dir)
	if err != nil {
		return err
	}
	m[rel] = info
	if err := WriteSources(l.dir, m); err != nil {
		return err
	}
	cache := map[string]checked{}
	if b, err := os.ReadFile(l.cacheFile); err == nil {
		json.Unmarshal(b, &cache)
	}
	cache[rel] = checked{st.Size(), st.ModTime().UnixNano(), info.SHA256}
	b, _ := json.MarshalIndent(cache, "", " ")
	return store.WriteFile(l.cacheFile, b, 0o644)
}

func (l *Library) Docs() []Doc {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]Doc, len(l.list))
	for i, d := range l.list {
		out[i] = *d
	}
	return out
}

func (l *Library) Doc(p string) (Doc, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if d := l.docs[p]; d != nil {
		return *d, true
	}
	return Doc{}, false
}

func (l *Library) Archives() []Archive {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]Archive, len(l.zims))
	for i, z := range l.zims {
		out[i] = *z
	}
	return out
}

// ArchiveAt finds an archive by its path in the library folder.
func (l *Library) ArchiveAt(rel string) (Archive, bool) {
	for _, z := range l.Archives() {
		if z.rel == rel {
			return z, true
		}
	}
	return Archive{}, false
}

// File is where the archive is stored.
func (a Archive) File() string { return a.file }

func (l *Library) Archive(name string) (Archive, bool) {
	for _, z := range l.Archives() {
		if z.Name == name {
			return z, true
		}
	}
	return Archive{}, false
}

// Problems lists files that could not be indexed.
func (l *Library) Problems() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]string(nil), l.bad...)
}

// Search ranks local documents by how well they match every word in q.
func (l *Library) Search(q string, limit int) []Doc {
	words := strings.Fields(strings.ToLower(q))
	type hit struct {
		d Doc
		n int
	}
	var hits []hit
	l.mu.RLock()
	for _, d := range l.list {
		if n := Score(d.lower, len(d.Title), words); n > 0 {
			hits = append(hits, hit{*d, n})
		}
	}
	l.mu.RUnlock()
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].n > hits[j].n })
	var out []Doc
	for i := 0; i < len(hits) && i < limit; i++ {
		out = append(out, hits[i].d)
	}
	return out
}

// Score rates lower-case text whose first titleLen bytes are its title. It is
// zero unless every word appears.
func Score(text string, titleLen int, words []string) int {
	total := 0
	for _, w := range words {
		n := min(strings.Count(text, w), 10)
		if n == 0 {
			return 0
		}
		if strings.Contains(text[:min(titleLen, len(text))], w) {
			n += 30
		}
		total += n
	}
	return total
}

// Snippet returns the text around the first matching word.
func Snippet(text, q string) string {
	flat := []rune(strings.Join(strings.Fields(text), " "))
	low := []rune(strings.ToLower(string(flat)))
	at := 0
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if i := strings.Index(string(low), w); i >= 0 {
			at = len([]rune(string(low)[:i]))
			break
		}
	}
	from := min(max(at-50, 0), len(flat))
	to := min(from+180, len(flat))
	s := string(flat[from:to])
	if from > 0 {
		s = "…" + s
	}
	if to < len(flat) {
		s += "…"
	}
	return s
}

// Markdown converts Markdown to HTML. Raw HTML in the input is dropped.
var md = goldmark.New(goldmark.WithExtensions(extension.GFM))

func Markdown(s string) string {
	var b bytes.Buffer
	if err := md.Convert([]byte(s), &b); err != nil {
		return ""
	}
	return b.String()
}

// FrontMatter splits simple "key: value" lines between --- marks from a page.
func FrontMatter(s string) (map[string]string, string) {
	m := map[string]string{}
	s = strings.ReplaceAll(strings.TrimPrefix(s, "\ufeff"), "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		return m, s
	}
	head, body, ok := strings.Cut(s[4:], "\n---\n")
	if !ok {
		return m, s
	}
	for _, line := range strings.Split(head, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			m[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return m, strings.TrimLeft(body, "\n")
}

func heading(body string) string {
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "# ") {
			return strings.TrimSpace(l[2:])
		}
	}
	return ""
}

func kindOf(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".markdown", ".txt":
		return "page"
	case ".pdf":
		return "pdf"
	case ".mp4", ".webm", ".m4v", ".ogv":
		return "video"
	case ".mp3", ".ogg", ".m4a", ".opus", ".wav":
		return "audio"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return "image"
	}
	return "file"
}

func humanise(s string) string {
	s = strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(s))
	if s == "" {
		return "Untitled"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func slug(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 32
		}
		return '-'
	}, s)
	return first(strings.Trim(s, "-."), "archive")
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
