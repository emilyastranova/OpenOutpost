// Package zim reads ZIM archives, the format Kiwix uses for offline copies of
// Wikipedia, medical wikis, repair guides and similar collections.
//
// Files are read with ReadAt rather than mmap so that archives larger than
// 4 GB work on 32-bit machines. All offsets come from an untrusted file, so
// every one is checked before use.
package zim

import (
	"bytes"
	"cmp"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

const (
	magic          = 72173914
	headerSize     = 80
	noIndex        = 0xffffffff
	mimeRedirect   = 0xffff
	mimeLinkTarget = 0xfffe
	mimeDeleted    = 0xfffd
	maxCluster     = 128 << 20 // largest decompressed cluster we accept
	cachedClusters = 6
)

var (
	ErrNotFound = errors.New("zim: entry not found")
	errCorrupt  = errors.New("zim: archive is damaged or not a ZIM file")
)

type Entry struct {
	Index    uint32
	NS       byte
	URL      string
	Title    string
	Mime     string
	redirect bool
	target   uint32
	cluster  uint32
	blob     uint32
}

func (e Entry) IsHTML() bool { return strings.HasPrefix(e.Mime, "text/html") }

type Archive struct {
	f        *os.File
	size     int64
	entries  uint32
	clusters uint32
	urlPtr   int64
	cluPtr   int64
	mainPage uint32
	sumPos   int64
	newNS    bool
	mimes    []string

	titlePos   int64 // file offset of the title-ordered index
	titleCount uint32
	titleFront bool // index lists only front articles

	mu    sync.Mutex
	cache []cachedCluster
}

type cachedCluster struct {
	n    uint32
	data []byte
}

func Open(path string) (*Archive, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	a, err := newArchive(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return a, nil
}

func newArchive(f *os.File) (*Archive, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	h := make([]byte, headerSize)
	if _, err := f.ReadAt(h, 0); err != nil {
		return nil, errCorrupt
	}
	le := binary.LittleEndian
	if le.Uint32(h) != magic {
		return nil, errCorrupt
	}
	major, minor := le.Uint16(h[4:]), le.Uint16(h[6:])
	if major != 5 && major != 6 {
		return nil, fmt.Errorf("zim: unsupported version %d", major)
	}
	a := &Archive{
		f: f, size: st.Size(),
		entries: le.Uint32(h[24:]), clusters: le.Uint32(h[28:]),
		urlPtr: int64(le.Uint64(h[32:])), cluPtr: int64(le.Uint64(h[48:])),
		mainPage: le.Uint32(h[64:]), sumPos: int64(le.Uint64(h[72:])),
		newNS: major == 6 && minor >= 1,
	}
	mimePos := int64(le.Uint64(h[56:]))
	if !a.inFile(a.urlPtr, int64(a.entries)*8) || !a.inFile(a.cluPtr, int64(a.clusters)*8) ||
		!a.inFile(mimePos, 1) || a.sumPos < headerSize || a.sumPos > a.size {
		return nil, errCorrupt
	}
	if err := a.readMimes(mimePos); err != nil {
		return nil, err
	}
	a.findTitleIndex(int64(le.Uint64(h[40:])))
	return a, nil
}

func (a *Archive) Close() error { return a.f.Close() }

// Entries is the total number of directory entries, including images.
func (a *Archive) Entries() uint32 { return a.entries }

// Articles is the number of titles that can be searched.
func (a *Archive) Articles() uint32 { return a.titleCount }

func (a *Archive) inFile(off, n int64) bool {
	return off >= 0 && n >= 0 && off <= a.size && n <= a.size-off
}

func (a *Archive) readMimes(pos int64) error {
	buf := make([]byte, 64<<10)
	n, err := a.f.ReadAt(buf, pos)
	if err != nil && err != io.EOF {
		return err
	}
	buf = buf[:n]
	for {
		i := bytes.IndexByte(buf, 0)
		if i < 0 {
			return errCorrupt
		}
		if i == 0 {
			return nil
		}
		a.mimes = append(a.mimes, string(buf[:i]))
		buf = buf[i+1:]
	}
}

// findTitleIndex prefers the front-article listing of current archives and
// falls back to the header's title list, which older archives use.
func (a *Archive) findTitleIndex(headerPos int64) {
	if e, err := a.Find('X', "listing/titleOrdered/v1"); err == nil && !e.redirect {
		if off, n, ok, err := a.rawBlob(e); err == nil && ok {
			a.titlePos, a.titleCount, a.titleFront = off, uint32(n/4), true
			return
		}
	}
	if headerPos >= headerSize && a.inFile(headerPos, int64(a.entries)*4) {
		a.titlePos, a.titleCount = headerPos, a.entries
	}
}

func (a *Archive) u64(off int64) (int64, error) {
	var b [8]byte
	if _, err := a.f.ReadAt(b[:], off); err != nil {
		return 0, errCorrupt
	}
	return int64(binary.LittleEndian.Uint64(b[:])), nil
}

func (a *Archive) entryAt(i uint32) (Entry, error) {
	if i >= a.entries {
		return Entry{}, errCorrupt
	}
	pos, err := a.u64(a.urlPtr + int64(i)*8)
	if err != nil {
		return Entry{}, err
	}
	if !a.inFile(pos, 8) {
		return Entry{}, errCorrupt
	}
	for _, size := range []int{512, 64 << 10} {
		buf := make([]byte, size)
		n, err := a.f.ReadAt(buf, pos)
		if err != nil && err != io.EOF {
			return Entry{}, err
		}
		if e, ok := a.parseEntry(buf[:n]); ok {
			e.Index = i
			return e, nil
		}
	}
	return Entry{}, errCorrupt
}

func (a *Archive) parseEntry(b []byte) (Entry, bool) {
	if len(b) < 16 {
		return Entry{}, false
	}
	le := binary.LittleEndian
	mime := le.Uint16(b)
	e := Entry{NS: b[3]}
	var rest []byte
	switch mime {
	case mimeRedirect:
		e.redirect, e.target, rest = true, le.Uint32(b[8:]), b[12:]
	case mimeLinkTarget, mimeDeleted:
		e.cluster, rest = noIndex, b[8:]
	default:
		if int(mime) < len(a.mimes) {
			e.Mime = a.mimes[mime]
		}
		e.cluster, e.blob, rest = le.Uint32(b[8:]), le.Uint32(b[12:]), b[16:]
	}
	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return Entry{}, false
	}
	j := bytes.IndexByte(rest[i+1:], 0)
	if j < 0 {
		return Entry{}, false
	}
	e.URL, e.Title = string(rest[:i]), string(rest[i+1:i+1+j])
	if e.Title == "" {
		e.Title = e.URL
	}
	return e, true
}

// Find looks up an entry by namespace and path.
func (a *Archive) Find(ns byte, url string) (Entry, error) {
	lo, hi := uint32(0), a.entries
	for lo < hi {
		mid := lo + (hi-lo)/2
		e, err := a.entryAt(mid)
		if err != nil {
			return Entry{}, err
		}
		c := int(e.NS) - int(ns)
		if c == 0 {
			c = strings.Compare(e.URL, url)
		}
		switch {
		case c == 0:
			return e, nil
		case c < 0:
			lo = mid + 1
		default:
			hi = mid
		}
	}
	return Entry{}, ErrNotFound
}

// Resolve follows redirects to the entry that holds content.
func (a *Archive) Resolve(e Entry) (Entry, error) {
	for hops := 0; e.redirect; hops++ {
		if hops == 8 {
			return Entry{}, errCorrupt
		}
		var err error
		if e, err = a.entryAt(e.target); err != nil {
			return Entry{}, err
		}
	}
	if e.cluster == noIndex {
		return Entry{}, ErrNotFound
	}
	return e, nil
}

// Main returns the archive's front page.
func (a *Archive) Main() (Entry, error) {
	if a.mainPage != noIndex {
		if e, err := a.entryAt(a.mainPage); err == nil {
			return a.Resolve(e)
		}
	}
	if e, err := a.Find('W', "mainPage"); err == nil {
		return a.Resolve(e)
	}
	return Entry{}, ErrNotFound
}

// Meta returns a metadata value such as Title, Date or Source.
func (a *Archive) Meta(name string) string {
	e, err := a.Find('M', name)
	if err != nil {
		return ""
	}
	if e, err = a.Resolve(e); err != nil {
		return ""
	}
	r, err := a.Content(e)
	if err != nil {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(r, 4096))
	if !utf8.Valid(b) {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (a *Archive) clusterBounds(n uint32) (int64, int64, error) {
	if n >= a.clusters {
		return 0, 0, errCorrupt
	}
	start, err := a.u64(a.cluPtr + int64(n)*8)
	if err != nil {
		return 0, 0, err
	}
	end := a.sumPos
	if n+1 < a.clusters {
		// Clusters are normally in order. If not, the later size checks catch it.
		if next, err := a.u64(a.cluPtr + int64(n+1)*8); err == nil && next > start {
			end = next
		}
	}
	if !a.inFile(start, 1) || end > a.size || end <= start {
		return 0, 0, errCorrupt
	}
	return start, end, nil
}

// rawBlob gives the file range of a blob in an uncompressed cluster. Serving
// it straight from the file is what makes seeking in large videos cheap.
func (a *Archive) rawBlob(e Entry) (off, n int64, ok bool, err error) {
	start, end, err := a.clusterBounds(e.cluster)
	if err != nil {
		return 0, 0, false, err
	}
	var info [1]byte
	if _, err := a.f.ReadAt(info[:], start); err != nil {
		return 0, 0, false, errCorrupt
	}
	if c := info[0] & 0x0f; c != 0 && c != 1 {
		return 0, 0, false, nil
	}
	sec := io.NewSectionReader(a.f, start+1, end-start-1)
	from, to, err := blobRange(sec, sec.Size(), e.blob, info[0]&0x10 != 0)
	if err != nil {
		return 0, 0, false, err
	}
	return start + 1 + from, to - from, true, nil
}

func blobRange(r io.ReaderAt, size int64, blob uint32, wide bool) (int64, int64, error) {
	w := int64(4)
	if wide {
		w = 8
	}
	read := func(i int64) (int64, error) {
		b := make([]byte, w)
		if i*w+w > size {
			return 0, errCorrupt
		}
		if _, err := r.ReadAt(b, i*w); err != nil && err != io.EOF {
			return 0, errCorrupt
		}
		if wide {
			return int64(binary.LittleEndian.Uint64(b)), nil
		}
		return int64(binary.LittleEndian.Uint32(b)), nil
	}
	first, err := read(0)
	if err != nil {
		return 0, 0, err
	}
	if int64(blob)+1 >= first/w {
		return 0, 0, errCorrupt
	}
	from, err := read(int64(blob))
	if err != nil {
		return 0, 0, err
	}
	to, err := read(int64(blob) + 1)
	if err != nil {
		return 0, 0, err
	}
	if from < first || to < from || to > size {
		return 0, 0, errCorrupt
	}
	return from, to, nil
}

// Content returns a seekable reader over an entry's data.
func (a *Archive) Content(e Entry) (io.ReadSeeker, error) {
	off, n, raw, err := a.rawBlob(e)
	if err != nil {
		return nil, err
	}
	if raw {
		return io.NewSectionReader(a.f, off, n), nil
	}
	data, wide, err := a.inflate(e.cluster)
	if err != nil {
		return nil, err
	}
	from, to, err := blobRange(bytes.NewReader(data), int64(len(data)), e.blob, wide)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data[from:to]), nil
}

func (a *Archive) inflate(n uint32) ([]byte, bool, error) {
	start, end, err := a.clusterBounds(n)
	if err != nil {
		return nil, false, err
	}
	var info [1]byte
	if _, err := a.f.ReadAt(info[:], start); err != nil {
		return nil, false, errCorrupt
	}
	wide := info[0]&0x10 != 0

	// Holding the lock while decompressing also stops a burst of requests
	// from unpacking many clusters at once on a machine with little memory.
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, c := range a.cache {
		if c.n == n {
			copy(a.cache[1:i+1], a.cache[:i])
			a.cache[0] = c
			return c.data, wide, nil
		}
	}
	data, err := a.decompress(start, end, info[0])
	if err != nil {
		return nil, false, err
	}
	a.cache = append([]cachedCluster{{n, data}}, a.cache...)
	if len(a.cache) > cachedClusters {
		a.cache = a.cache[:cachedClusters]
	}
	return data, wide, nil
}

func (a *Archive) decompress(start, end int64, info byte) ([]byte, error) {
	src := io.NewSectionReader(a.f, start+1, end-start-1)
	var r io.Reader
	switch info & 0x0f {
	case 4:
		x, err := xz.NewReader(src)
		if err != nil {
			return nil, err
		}
		r = x
	case 5:
		d, err := zstd.NewReader(src, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxCluster))
		if err != nil {
			return nil, err
		}
		defer d.Close()
		r = d
	default:
		return nil, fmt.Errorf("zim: unsupported compression %d", info&0x0f)
	}
	return readCluster(r, info&0x10 != 0)
}

// readCluster reads exactly the size given by the cluster's offset table.
// Reading to the end of the stream instead would trip over whatever follows
// the cluster in the file.
func readCluster(r io.Reader, wide bool) ([]byte, error) {
	w := 4
	if wide {
		w = 8
	}
	num := func(b []byte) uint64 {
		if wide {
			return binary.LittleEndian.Uint64(b)
		}
		return uint64(binary.LittleEndian.Uint32(b))
	}
	// Grow as data arrives, so a false size cannot claim memory by itself.
	var buf bytes.Buffer
	fill := func(size uint64) error {
		if size > maxCluster {
			return errors.New("zim: cluster too large")
		}
		if size < uint64(buf.Len()) {
			return errCorrupt
		}
		_, err := io.CopyN(&buf, r, int64(size)-int64(buf.Len()))
		return err
	}
	if err := fill(uint64(w)); err != nil {
		return nil, err
	}
	if err := fill(num(buf.Bytes())); err != nil { // the whole offset table
		return nil, err
	}
	if err := fill(num(buf.Bytes()[buf.Len()-w:])); err != nil { // every blob
		return nil, err
	}
	return buf.Bytes(), nil
}

func (a *Archive) titleAt(i uint32) (Entry, error) {
	var b [4]byte
	if _, err := a.f.ReadAt(b[:], a.titlePos+int64(i)*4); err != nil {
		return Entry{}, errCorrupt
	}
	return a.entryAt(binary.LittleEndian.Uint32(b[:]))
}

// Suggest returns entries whose title starts with q. ZIM titles are sorted by
// byte value, so common capitalisations are each tried.
func (a *Archive) Suggest(q string, limit int) []Entry {
	q = strings.Join(strings.Fields(q), " ")
	if q == "" || a.titleCount == 0 {
		return nil
	}
	ns := byte('A')
	if a.newNS {
		ns = 'C'
	}
	lower := strings.ToLower(q)
	var out []Entry
	tried, seen := map[string]bool{}, map[string]bool{}
	for _, v := range []string{q, upperFirst(lower), titleCase(lower), lower, strings.ToUpper(q)} {
		if tried[v] {
			continue
		}
		tried[v] = true
		start := sort.Search(int(a.titleCount), func(i int) bool {
			e, err := a.titleAt(uint32(i))
			if err != nil {
				return true
			}
			if !a.titleFront && e.NS != ns {
				return e.NS > ns
			}
			return e.Title >= v
		})
		for i := start; i < int(a.titleCount) && len(out) < limit; i++ {
			e, err := a.titleAt(uint32(i))
			if err != nil || (!a.titleFront && e.NS != ns) || !strings.HasPrefix(e.Title, v) {
				break
			}
			if !e.redirect && !e.IsHTML() {
				continue
			}
			if e, err = a.resolveKeepingTitle(e); err != nil || seen[e.URL] {
				continue
			}
			seen[e.URL] = true
			out = append(out, e)
		}
	}
	return out
}

func (a *Archive) resolveKeepingTitle(e Entry) (Entry, error) {
	t := e.Title
	r, err := a.Resolve(e)
	r.Title = t
	return r, err
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

func titleCase(s string) string {
	w := strings.Fields(s)
	for i := range w {
		w[i] = upperFirst(w[i])
	}
	return strings.Join(w, " ")
}

// Check compares the archive with its built-in checksum. That detects a
// damaged copy. It does not prove who made the archive.
func (a *Archive) Check() error {
	want := make([]byte, md5.Size)
	if _, err := a.f.ReadAt(want, a.sumPos); err != nil {
		return errCorrupt
	}
	h := md5.New()
	if _, err := io.Copy(h, io.NewSectionReader(a.f, 0, a.sumPos)); err != nil {
		return err
	}
	if !bytes.Equal(h.Sum(nil), want) {
		return errors.New("zim: checksum does not match, the file is damaged")
	}
	return nil
}

// ModTime is when the archive file last changed.
func (a *Archive) ModTime() time.Time {
	if st, err := a.f.Stat(); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}

// UUID identifies this edition of the archive.
func (a *Archive) UUID() [16]byte {
	var id [16]byte
	a.f.ReadAt(id[:], 8)
	return id
}

// Entry returns a directory entry by position.
func (a *Archive) Entry(i uint32) (Entry, error) { return a.entryAt(i) }

// PageRef locates one HTML page. It is small because large archives have
// millions of them.
type PageRef struct{ Cluster, Blob, Index uint32 }

// Pages lists every HTML page once, in the order it is stored. stop is asked
// now and then whether to give up.
func (a *Archive) Pages(stop func() bool) ([]PageRef, error) {
	n, at := a.entries, a.entryAt
	if a.titleFront {
		n, at = a.titleCount, a.titleAt
	}
	ns := byte('A')
	if a.newNS {
		ns = 'C'
	}
	var out []PageRef
	for i := uint32(0); i < n; i++ {
		if i%4096 == 0 && stop() {
			return nil, ErrStopped
		}
		e, err := at(i)
		if err != nil {
			return nil, err
		}
		if e.NS == ns && !e.redirect && e.cluster != noIndex && e.IsHTML() {
			out = append(out, PageRef{e.cluster, e.blob, e.Index})
		}
	}
	slices.SortFunc(out, func(x, y PageRef) int {
		return cmp.Or(cmp.Compare(x.Cluster, y.Cluster), cmp.Compare(x.Blob, y.Blob))
	})
	return slices.Compact(out), nil
}

// ErrStopped is returned when a long operation was asked to stop.
var ErrStopped = errors.New("stopped")

const maxPage = 16 << 20

// ReadPages passes each page's HTML to fn, unpacking every cluster only once.
// Damaged clusters are skipped. The data is only valid during the call.
func (a *Archive) ReadPages(refs []PageRef, fn func(i int, html []byte) error) error {
	for i := 0; i < len(refs); {
		c := refs[i].Cluster
		j := i
		for j < len(refs) && refs[j].Cluster == c {
			j++
		}
		start, end, err := a.clusterBounds(c)
		var info [1]byte
		if err == nil {
			_, err = a.f.ReadAt(info[:], start)
		}
		var r io.ReaderAt
		var size int64
		if err == nil {
			if t := info[0] & 0x0f; t == 0 || t == 1 {
				sec := io.NewSectionReader(a.f, start+1, end-start-1)
				r, size = sec, sec.Size()
			} else {
				var data []byte
				if data, err = a.decompress(start, end, info[0]); err == nil {
					r, size = bytes.NewReader(data), int64(len(data))
				}
			}
		}
		for ; i < j; i++ {
			var html []byte
			if err == nil {
				if from, to, e := blobRange(r, size, refs[i].Blob, info[0]&0x10 != 0); e == nil && to-from <= maxPage {
					html = make([]byte, to-from)
					if _, e := r.ReadAt(html, from); e != nil && e != io.EOF {
						html = nil
					}
				}
			}
			if e := fn(i, html); e != nil {
				return e
			}
		}
	}
	return nil
}

// List gives pages in order of title, for browsing. More tells whether others
// follow.
func (a *Archive) List(from, n int) (out []Entry, more bool) {
	for i := max(0, from); i < int(a.titleCount); i++ {
		if len(out) == n {
			return out, true
		}
		if e, err := a.titleAt(uint32(i)); err == nil {
			if r, err := a.resolveKeepingTitle(e); err == nil {
				out = append(out, r)
			}
		}
	}
	return out, false
}
