package search

import (
	"bufio"
	"bytes"
	"container/heap"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
)

// An index file holds, in order: a fixed header, the postings of every word,
// the word list, a sampled word list that is kept in memory, and one record
// per document. Numbers in postings are gaps between documents, so most take
// a single byte.
const (
	magic      = "OOIDX\x00\x00\x02"
	headerSize = 8 + 16 + 4 + 8 + 4*8 + 4
	sampleRate = 64
	docSize    = 6 // entry number and length
	// flushAt bounds memory while building. Beyond it, partial results go to
	// disk and are merged at the end.
	flushAt = 48 << 20
	// fanIn is how many partial results are read at once. The largest
	// archives make over a thousand, more than some systems let one program open.
	fanIn = 64
)

type posting struct {
	data        []byte
	first, last uint32
	n           uint32
}

// Builder creates an index. Documents must be added in order.
type Builder struct {
	path  string
	id    [16]byte
	limit int
	terms map[string]*posting
	size  int
	docs  *os.File
	docw  *bufio.Writer
	n     uint32
	total uint64
	runs  []string
	made  int // runs written so far, for naming them
	loose int // runs at the end of the list that have not been merged
	fan   int
	tf    map[string]uint32
}

func NewBuilder(path string, id [16]byte) (*Builder, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	b := &Builder{path: path, id: id, limit: flushAt, fan: fanIn, terms: map[string]*posting{}, tf: map[string]uint32{}}
	var err error
	if b.docs, err = os.Create(path + ".docs.tmp"); err != nil {
		return nil, err
	}
	b.docw = bufio.NewWriter(b.docs)
	return b, nil
}

// Add indexes one page. Words in the title count more than words in the text.
func (b *Builder) Add(entry uint32, title, text string) error {
	clear(b.tf)
	length := uint32(0)
	Words(title, func(w string) { b.tf[w] += 4 })
	Words(text, func(w string) { b.tf[w]++; length++ })
	doc := b.n
	b.n++
	b.total += uint64(length)
	var rec [docSize]byte
	binary.LittleEndian.PutUint32(rec[:], entry)
	binary.LittleEndian.PutUint16(rec[4:], uint16(min(length, math.MaxUint16)))
	if _, err := b.docw.Write(rec[:]); err != nil {
		return err
	}
	for w, tf := range b.tf {
		p := b.terms[w]
		if p == nil {
			p = &posting{first: doc}
			b.terms[w] = p
			b.size += len(w) + 100 // the map and struct cost about this much
		} else {
			before := len(p.data)
			p.data = appendGap(p.data, doc-p.last)
			b.size += len(p.data) - before
		}
		p.data = appendCount(p.data, tf)
		p.last = doc
		p.n++
		b.size++
	}
	if b.size > b.limit {
		return b.flush()
	}
	return nil
}

func appendGap(d []byte, gap uint32) []byte { return binary.AppendUvarint(d, uint64(gap)) }
func appendCount(d []byte, n uint32) []byte { return append(d, byte(min(n, 255))) }

func (b *Builder) flush() error {
	if len(b.terms) == 0 {
		return nil
	}
	f, err := b.newRun()
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<16)
	words := make([]string, 0, len(b.terms))
	for t := range b.terms {
		words = append(words, t)
	}
	sort.Strings(words)
	for _, t := range words {
		writeRun(w, t, *b.terms[t])
	}
	b.terms, b.size = map[string]*posting{}, 0
	if err := errors.Join(w.Flush(), f.Close()); err != nil {
		return err
	}
	if b.loose++; b.loose == b.fan {
		return b.combine()
	}
	return nil
}

func (b *Builder) newRun() (*os.File, error) {
	name := fmt.Sprintf("%s.%d.tmp", b.path, b.made)
	f, err := os.Create(name)
	if err == nil {
		b.made++
		b.runs = append(b.runs, name)
	}
	return f, err
}

func writeRun(w *bufio.Writer, word string, p posting) {
	buf := binary.AppendUvarint(nil, uint64(len(word)))
	buf = append(buf, word...)
	for _, v := range []uint32{p.n, p.first, p.last, uint32(len(p.data))} {
		buf = binary.AppendUvarint(buf, uint64(v))
	}
	w.Write(buf)
	w.Write(p.data)
}

// combine replaces the loose runs with one.
func (b *Builder) combine() error {
	old := b.runs[len(b.runs)-b.loose:]
	f, err := b.newRun()
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<16)
	var all posting
	err = merge(old, func(word string, p posting, last bool) {
		if all.n == 0 {
			all.first = p.first
		} else {
			all.data = appendGap(all.data, p.first-all.last)
		}
		all.data = append(all.data, p.data...)
		all.n, all.last = all.n+p.n, p.last
		if last {
			writeRun(w, word, all)
			all = posting{data: all.data[:0]}
		}
	})
	if err := errors.Join(err, w.Flush(), f.Close()); err != nil {
		return err
	}
	for _, r := range old {
		os.Remove(r)
	}
	b.runs = append(b.runs[:len(b.runs)-1-b.loose], b.runs[len(b.runs)-1])
	b.loose = 0
	return nil
}

// merge reads runs side by side and passes on each word's parts in order.
func merge(names []string, fn func(word string, p posting, last bool)) error {
	var h runs
	for i, name := range names {
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		r := &run{r: bufio.NewReaderSize(f, 1<<16), n: i}
		if err := r.next(); err == nil {
			h = append(h, r)
		} else if err != io.EOF {
			return err
		}
	}
	heap.Init(&h)
	for len(h) > 0 {
		r := h[0]
		word, p := r.word, r.p
		switch err := r.next(); err {
		case nil:
			heap.Fix(&h, 0)
		case io.EOF:
			heap.Pop(&h)
		default:
			return err
		}
		fn(word, p, len(h) == 0 || h[0].word != word)
	}
	return nil
}

// Abort removes temporary files.
func (b *Builder) Abort() {
	b.docs.Close()
	os.Remove(b.docs.Name())
	for _, r := range b.runs {
		os.Remove(r)
	}
	os.Remove(b.path + ".tmp")
	os.Remove(b.path + ".words.tmp")
}

type run struct {
	r    *bufio.Reader
	n    int // order, so documents stay ascending
	word string
	p    posting
}

func (r *run) next() error {
	l, err := binary.ReadUvarint(r.r)
	if err != nil {
		return err
	}
	w := make([]byte, l)
	if _, err := io.ReadFull(r.r, w); err != nil {
		return err
	}
	var v [4]uint32
	for i := range v {
		x, err := binary.ReadUvarint(r.r)
		if err != nil {
			return err
		}
		v[i] = uint32(x)
	}
	r.word, r.p = string(w), posting{n: v[0], first: v[1], last: v[2], data: make([]byte, v[3])}
	_, err = io.ReadFull(r.r, r.p.data)
	return err
}

type runs []*run

func (h runs) Len() int { return len(h) }
func (h runs) Less(i, j int) bool {
	return h[i].word < h[j].word || h[i].word == h[j].word && h[i].n < h[j].n
}
func (h runs) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *runs) Push(x any)   { *h = append(*h, x.(*run)) }
func (h *runs) Pop() any     { o := *h; x := o[len(o)-1]; *h = o[:len(o)-1]; return x }

// Finish merges everything into the final file.
func (b *Builder) Finish() (err error) {
	defer b.Abort()
	if err := errors.Join(b.flush(), b.docw.Flush()); err != nil {
		return err
	}
	out, err := os.Create(b.path + ".tmp")
	if err != nil {
		return err
	}
	defer out.Close()
	words, err := os.Create(b.path + ".words.tmp")
	if err != nil {
		return err
	}
	defer words.Close()

	w, ww := bufio.NewWriterSize(out, 1<<16), bufio.NewWriter(words)
	w.Write(make([]byte, headerSize))
	pos, wpos := uint64(headerSize), uint64(0)
	var sample []byte
	samples := uint32(0)
	var buf []byte
	count, start, n, last := 0, pos, uint32(0), uint32(0)
	err = merge(b.runs, func(word string, p posting, end bool) {
		buf = appendGap(buf[:0], p.first-last)
		w.Write(buf)
		w.Write(p.data)
		pos += uint64(len(buf) + len(p.data))
		n, last = n+p.n, p.last
		if !end {
			return
		}
		if count%sampleRate == 0 {
			sample = binary.AppendUvarint(sample, uint64(len(word)))
			sample = append(sample, word...)
			sample = binary.AppendUvarint(sample, wpos)
			samples++
		}
		buf = binary.AppendUvarint(buf[:0], uint64(len(word)))
		buf = append(buf, word...)
		buf = binary.AppendUvarint(buf, uint64(n))
		buf = binary.AppendUvarint(buf, start)
		buf = binary.AppendUvarint(buf, pos-start)
		ww.Write(buf)
		wpos += uint64(len(buf))
		count, start, n, last = count+1, pos, 0, 0
	})
	if err != nil {
		return err
	}
	if err := ww.Flush(); err != nil {
		return err
	}
	wordsAt := pos
	for _, f := range []*os.File{words, b.docs} {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}
	if _, err := io.Copy(w, words); err != nil {
		return err
	}
	sampleAt := wordsAt + wpos
	w.Write(sample)
	docsAt := sampleAt + uint64(len(sample))
	if _, err := io.Copy(w, b.docs); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	le := binary.LittleEndian
	hd := append([]byte(magic), b.id[:]...)
	hd = le.AppendUint32(hd, b.n)
	hd = le.AppendUint64(hd, b.total)
	for _, v := range []uint64{wordsAt, sampleAt, docsAt, uint64(len(sample))} {
		hd = le.AppendUint64(hd, v)
	}
	hd = le.AppendUint32(hd, samples)
	if _, err := out.WriteAt(hd, 0); err != nil {
		return err
	}
	if err := errors.Join(out.Sync(), out.Close()); err != nil {
		return err
	}
	return os.Rename(b.path+".tmp", b.path)
}

// Index answers queries from a finished file. Only a sample of the word list
// is held in memory.
type Index struct {
	ID   [16]byte
	Size int64

	f                       *os.File
	docs                    uint32
	avg                     float64
	wordsAt, wordsEnd, doc0 int64
	sample                  []sampled
}

type sampled struct {
	word string
	pos  int64
}

var errBad = errors.New("the search index is damaged or from another version, so it needs to be rebuilt")

func Open(path string) (*Index, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	x := &Index{f: f}
	if err := x.load(); err != nil {
		f.Close()
		return nil, err
	}
	return x, nil
}

func (x *Index) Close() error { return x.f.Close() }

func (x *Index) load() error {
	st, err := x.f.Stat()
	if err != nil {
		return err
	}
	x.Size = st.Size()
	h := make([]byte, headerSize)
	if _, err := x.f.ReadAt(h, 0); err != nil || string(h[:8]) != magic {
		return errBad
	}
	le := binary.LittleEndian
	copy(x.ID[:], h[8:])
	x.docs = le.Uint32(h[24:])
	x.avg = max(1, float64(le.Uint64(h[28:]))/max(1, float64(x.docs)))
	x.wordsAt, x.wordsEnd, x.doc0 = int64(le.Uint64(h[36:])), int64(le.Uint64(h[44:])), int64(le.Uint64(h[52:]))
	n, count := int64(le.Uint64(h[60:])), le.Uint32(h[68:])
	if x.wordsAt < headerSize || x.wordsEnd < x.wordsAt || x.doc0 != x.wordsEnd+n || n < 0 || x.doc0+int64(x.docs)*docSize != x.Size {
		return errBad
	}
	b := make([]byte, n)
	if _, err := x.f.ReadAt(b, x.wordsEnd); err != nil && !(err == io.EOF && n == 0) {
		return errBad
	}
	for range count {
		w, rest, ok := cut(b)
		if !ok {
			return errBad
		}
		pos, k := binary.Uvarint(rest)
		if k <= 0 {
			return errBad
		}
		x.sample = append(x.sample, sampled{w, x.wordsAt + int64(pos)})
		b = rest[k:]
	}
	return nil
}

func cut(b []byte) (string, []byte, bool) {
	l, k := binary.Uvarint(b)
	if k <= 0 || l > uint64(len(b)-k) {
		return "", nil, false
	}
	return string(b[k : k+int(l)]), b[k+int(l):], true
}

type list struct {
	r     *bufio.Reader
	n     uint32
	doc   uint32
	tf    uint32
	begun bool
	done  bool
}

func (l *list) next() {
	gap, err := binary.ReadUvarint(l.r)
	if err != nil {
		l.done = true
		return
	}
	c, err := l.r.ReadByte()
	if err != nil {
		l.done = true
		return
	}
	l.doc += uint32(gap)
	l.tf, l.begun = uint32(c), true
}

func (x *Index) find(word string) (*list, error) {
	i := sort.Search(len(x.sample), func(i int) bool { return x.sample[i].word > word }) - 1
	if i < 0 {
		return nil, nil
	}
	end := x.wordsEnd
	if i+1 < len(x.sample) {
		end = x.sample[i+1].pos
	}
	if end-x.sample[i].pos > 1<<20 || end < x.sample[i].pos {
		return nil, errBad
	}
	b := make([]byte, end-x.sample[i].pos)
	if _, err := x.f.ReadAt(b, x.sample[i].pos); err != nil {
		return nil, errBad
	}
	for len(b) > 0 {
		w, rest, ok := cut(b)
		if !ok {
			return nil, errBad
		}
		var v [3]uint64
		for j := range v {
			n, k := binary.Uvarint(rest)
			if k <= 0 {
				return nil, errBad
			}
			v[j], rest = n, rest[k:]
		}
		if w == word {
			l := &list{n: uint32(v[0]), r: bufio.NewReaderSize(io.NewSectionReader(x.f, int64(v[1]), int64(v[2])), 32<<10)}
			l.next()
			return l, nil
		}
		b = rest
	}
	return nil, nil
}

type Hit struct {
	Entry uint32
	Score float64
}

type hits []Hit

func (h hits) Len() int           { return len(h) }
func (h hits) Less(i, j int) bool { return h[i].Score < h[j].Score }
func (h hits) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *hits) Push(x any)        { *h = append(*h, x.(Hit)) }
func (h *hits) Pop() any          { o := *h; v := o[len(o)-1]; *h = o[:len(o)-1]; return v }

// Search returns the best pages that contain every word.
func (x *Index) Search(words []string, limit int) ([]Hit, error) {
	var lists []*list
	for _, w := range words {
		l, err := x.find(w)
		if err != nil {
			return nil, err
		}
		if l == nil {
			return nil, nil
		}
		lists = append(lists, l)
	}
	if len(lists) == 0 {
		return nil, nil
	}
	slices.SortFunc(lists, func(a, b *list) int { return int(a.n) - int(b.n) })
	// Document lengths are read in blocks, since matches come in order.
	block, blockAt := []byte(nil), uint32(0)
	const per = 4096
	var top hits
	for !lists[0].done {
		doc, all := lists[0].doc, true
		for _, l := range lists[1:] {
			for !l.done && l.doc < doc {
				l.next()
			}
			if l.done {
				all = false
				lists[0].done = true
				break
			}
			if l.doc != doc {
				all = false
				break
			}
		}
		if lists[0].done {
			break
		}
		if all && doc < x.docs {
			if at := doc / per; block == nil || at != blockAt {
				n := min(int64(per), int64(x.docs)-int64(at)*per)
				block, blockAt = make([]byte, n*docSize), at
				if _, err := x.f.ReadAt(block, x.doc0+int64(at)*per*docSize); err != nil && err != io.EOF {
					return nil, errBad
				}
			}
			rec := block[(doc%per)*docSize:]
			length := float64(binary.LittleEndian.Uint16(rec[4:]))
			score := 0.0
			for _, l := range lists {
				idf := math.Log(1 + (float64(x.docs)-float64(l.n)+.5)/(float64(l.n)+.5))
				tf := float64(l.tf)
				score += idf * tf * 2.2 / (tf + 1.2*(.25+.75*length/x.avg))
			}
			if len(top) < limit || score > top[0].Score {
				heap.Push(&top, Hit{binary.LittleEndian.Uint32(rec), score})
				if len(top) > limit {
					heap.Pop(&top)
				}
			}
		}
		lists[0].next()
	}
	slices.SortFunc(top, func(a, b Hit) int {
		if a.Score > b.Score {
			return -1
		} else if a.Score < b.Score {
			return 1
		}
		return int(int64(a.Entry) - int64(b.Entry))
	})
	return top, nil
}

// Match reports whether text holds every word. It is what searching without
// an index uses.
func Match(text string, words []string) (count int) {
	seen := make(map[string]int, len(words))
	for _, w := range words {
		seen[w] = 0
	}
	Words(text, func(w string) {
		if n, ok := seen[w]; ok {
			seen[w] = n + 1
		}
	})
	for _, n := range seen {
		if n == 0 {
			return 0
		}
		count += min(n, 20)
	}
	return count
}

// MayContain is a quick test on raw HTML that rules out most pages before the
// costly work of cleaning them. Words with accents cannot be ruled out.
func MayContain(lower []byte, words []string) bool {
	for _, w := range words {
		ascii := true
		for i := range len(w) {
			ascii = ascii && w[i] < 0x80
		}
		if ascii && !bytes.Contains(lower, []byte(w[:max(1, len(w)-1)])) {
			return false
		}
	}
	return true
}
