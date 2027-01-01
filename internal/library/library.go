// Package library indexes reference material: ZIM archives, Markdown pages,
// PDFs, videos and other files in one folder.
package library

import (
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
	"sync/atomic"
	"time"

	"openoutpost/internal/epub"
	"openoutpost/internal/store"
	"openoutpost/internal/zim"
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
	User      string `json:"user,omitempty"`   // their username, if they had an account
	Handle    string `json:"handle,omitempty"` // username@outpost, if that account is elsewhere
	Pronouns  string `json:"pronouns,omitempty"`
	Guest     bool   `json:"guest,omitempty"` // the author typed any name they liked
	Endorsed  bool   `json:"endorsed,omitempty"`
	// From is the outpost that sent it here, if it was not added here.
	From     *From `json:"from,omitempty"`
	Official bool  `json:"official,omitempty"` // a bulletin from an operator
	// Signature is "", "signed" (valid, owner not vouched for) or "vouched".
	Signature   string `json:"signature,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// From names another outpost.
type From struct {
	Outpost  string `json:"outpost"`
	Code     string `json:"code"` // short form of its key
	Trusted  bool   `json:"trusted"`
	Endorsed bool   `json:"endorsed,omitempty"` // by the operator there
	Via      string `json:"via,omitempty"`      // outposts that passed it on
}

type Doc struct {
	Path   string     `json:"path"`
	Title  string     `json:"title"`
	Author string     `json:"author,omitempty"`
	Class  string     `json:"class"` // where the library shows it, such as books
	Kind   string     `json:"type"`  // page, book, pdf, video, audio, image, map, app, file
	Shelf  string     `json:"shelf"`
	Size   int64      `json:"size"`
	Prov   Provenance `json:"provenance"`
	Info   SourceInfo `json:"-"`
	Body   string     `json:"-"`
	Details

	file, lower string
	found       found
	mod         time.Time
	sum         string
}

// Text is what can be searched, in lower case. It begins with the title.
func (d Doc) Text() string { return d.lower }

func (d Doc) File() string { return d.file }

func (d Doc) Modified() time.Time { return d.mod }

// Added is when a document was saved from its source, or else when its file
// last changed.
func (d Doc) Added() time.Time {
	if t, err := time.ParseInLocation("2006-01-02", d.Prov.Retrieved, time.Local); err == nil {
		return t
	}
	return d.mod
}

type Archive struct {
	Name     string       `json:"name"`
	Title    string       `json:"title"`
	Summary  string       `json:"summary,omitempty"`
	Language string       `json:"language,omitempty"`
	Articles uint32       `json:"articles"`
	Size     int64        `json:"size"`
	Prov     Provenance   `json:"provenance"`
	Zim      *zim.Archive `json:"-"`

	info           SourceInfo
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
	// The collection that a file is in, by the ID of its page.
	Collection string `json:"collection,omitempty"`
	// What a librarian wrote in place of what the file says:
	Author   string   `json:"author,omitempty"`
	ISBN     string   `json:"isbn,omitempty"`
	Series   string   `json:"series,omitempty"`
	Subjects []string `json:"subjects,omitempty"`
	Class    string   `json:"class,omitempty"`
	// For books that a visitor added: their name, and the ID of their account,
	// which stays at this outpost.
	By    string `json:"by,omitempty"`
	Guest bool   `json:"guest,omitempty"`
	Adder string `json:"adder,omitempty"`
	// For apps:
	About    string `json:"about,omitempty"`
	Platform string `json:"platform,omitempty"`
	Version  string `json:"version,omitempty"`
	Package  string `json:"package,omitempty"` // Android's name for the app
	// For files that another outpost sent:
	Outpost string          `json:"outpost,omitempty"`
	Code    string          `json:"code,omitempty"`
	Proof   json.RawMessage `json:"proof,omitempty"` // that outpost's signature
}

type Library struct {
	dir, cacheFile string

	scan           sync.Mutex // one scan at a time
	sumMu, cacheMu sync.Mutex

	jobMu sync.Mutex // starting a job, or no longer
	jobs  sync.WaitGroup
	ended atomic.Bool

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

// background runs f, unless the library was closed.
func (l *Library) background(f func()) {
	l.jobMu.Lock()
	defer l.jobMu.Unlock()
	if !l.ended.Load() {
		l.jobs.Go(f)
	}
}

// Close waits for work in the background, so that nothing is written after
// it. A check of a large file stops, and starts over the next time.
func (l *Library) Close() {
	l.jobMu.Lock()
	l.ended.Store(true)
	l.jobMu.Unlock()
	l.jobs.Wait()
}

var errClosed = errors.New("the library was closed")

// untilClosed is a file that cannot be read any more once the library closes.
type untilClosed struct {
	io.Reader
	l *Library
}

func (r untilClosed) Read(b []byte) (int, error) {
	if r.l.ended.Load() {
		return 0, errClosed
	}
	return r.Reader.Read(b)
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

	l.mu.RLock()
	before := l.docs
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
		if d.Kind == "book" || d.Kind == "pdf" || d.Kind == "image" {
			// Opening each file again would slow down every scan.
			if old := before[rel]; old != nil && old.Size == d.Size && old.mod.Equal(d.mod) {
				d.Kind, d.found = old.Kind, old.found
			} else if d.Kind == "pdf" {
				d.found = fromPDF(file)
			} else if d.Kind == "image" {
				d.found.cover = smallable(rel)
			} else if b, err := epub.Open(file); err != nil {
				d.Kind = "file" // it can still be downloaded
			} else {
				d.found = fromBook(b)
				b.Close()
			}
			if m := inName.FindStringSubmatch(path.Base(rel)); m != nil && d.found.ISBN == "" {
				d.found.ISBN = ISBN(m[1])
			}
		}
		d.Prov, d.sum, d.Info = provenance(info), info.SHA256, info
		d.describe()
		d.lower = d.text()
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
	l.background(func() { l.verify(list, zims) })
	return nil
}

func (a *Archive) Modified() time.Time { return a.mod }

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
	a.sum, a.info = info.SHA256, info
}

func provenance(i SourceInfo) Provenance {
	p := Provenance{Kind: Outpost, Origin: i.Origin, Retrieved: i.Retrieved, License: i.License}
	if i.Origin != "" {
		p.Kind = Source
	} else if i.By != "" {
		p.Kind, p.Author, p.Guest = Community, i.By, i.Guest
		if !i.Guest && i.Code == "" {
			p.User = i.By
		}
	}
	if i.SHA256 != "" {
		p.Integrity = Checking
	}
	if i.Code != "" { // only files from trusted outposts get here
		p.From = &From{Outpost: i.Outpost, Code: i.Code, Trusted: true}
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
	cache := l.cached()
	dirty := false
	check := func(rel, file, want string, size int64, mod time.Time, p *Provenance) {
		if want == "" {
			return
		}
		c := cache[rel]
		if c.Sum == "" || c.Size != size || c.Mod != mod.UnixNano() {
			f, err := os.Open(file)
			sum := ""
			if err == nil {
				sum, err = hash(untilClosed{f, l})
				f.Close()
			}
			if err != nil {
				if !errors.Is(err, errClosed) {
					log.Print("library: ", err)
				}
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
		if err := l.saveCache(cache); err != nil {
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
	return hash(f)
}

func hash(r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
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
	if info.SHA256 == "" {
		return nil
	}
	return l.saveCache(map[string]checked{rel: {st.Size(), st.ModTime().UnixNano(), info.SHA256}})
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
	words := Terms(q)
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

// File is anything in the library, for sending elsewhere.
type File struct {
	Path, Title string
	Size        int64
	Archive     bool
	Kind        string
	Info        SourceInfo
	Disk        string
}

// Files lists everything in the library.
func (l *Library) Files() []File {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var out []File
	for _, z := range l.zims {
		out = append(out, File{z.rel, z.Title, z.Size, true, "archive", z.info, z.file})
	}
	for _, d := range l.list {
		out = append(out, File{d.Path, d.Title, d.Size, false, d.Kind, d.Info, d.file})
	}
	return out
}

// Sum gives a file's checksum, reading it only if it changed since last time.
func (l *Library) Sum(f File) (string, error) {
	st, err := os.Stat(f.Disk)
	if err != nil {
		return "", err
	}
	l.sumMu.Lock()
	defer l.sumMu.Unlock()
	cache := l.cached()
	if c := cache[f.Path]; c.Sum != "" && c.Size == st.Size() && c.Mod == st.ModTime().UnixNano() {
		return c.Sum, nil
	}
	sum, err := HashFile(f.Disk)
	if err != nil {
		return "", err
	}
	cache = l.cached()
	cache[f.Path] = checked{st.Size(), st.ModTime().UnixNano(), sum}
	return sum, l.saveCache(cache)
}

// Sums lists the checksums that are already known.
func (l *Library) Sums() []string {
	var out []string
	cache := l.cached()
	for _, f := range l.Files() {
		if c := cache[f.Path]; c.Sum != "" && c.Size == f.Size {
			out = append(out, c.Sum)
		}
	}
	return out
}

func (l *Library) cached() map[string]checked {
	l.cacheMu.Lock()
	defer l.cacheMu.Unlock()
	cache := map[string]checked{}
	if b, err := os.ReadFile(l.cacheFile); err == nil {
		json.Unmarshal(b, &cache)
	}
	return cache
}

// saveCache adds to what is on disk, because two scans may overlap.
func (l *Library) saveCache(add map[string]checked) error {
	all := l.cached()
	for k, v := range add {
		all[k] = v
	}
	l.cacheMu.Lock()
	defer l.cacheMu.Unlock()
	b, _ := json.MarshalIndent(all, "", " ")
	return store.WriteFile(l.cacheFile, b, 0o644)
}

func kindOf(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".markdown", ".txt":
		return "page"
	case ".epub":
		return "book"
	case ".pdf":
		return "pdf"
	case ".mp4", ".webm", ".m4v", ".ogv":
		return "video"
	case ".mp3", ".ogg", ".m4a", ".m4b", ".opus", ".wav", ".flac":
		return "audio"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return "image"
	case ".pmtiles":
		return "map"
	case ".apk", ".exe", ".msi", ".appimage", ".deb", ".rpm", ".flatpak", ".dmg", ".pkg":
		return "app"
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
