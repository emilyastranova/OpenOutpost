// Package card makes a finished memory card image for a Raspberry Pi: it adds
// files to the first partition of Raspberry Pi OS while the image streams by.
// The image is never unpacked to a file, as small computers have no space for
// that. The first folder can be anywhere in the partition, so the beginning is
// read twice: once to look, and once to write.
package card

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/ulikunitz/xz"
)

// File is something to put on the card. Name has at most one folder in it.
type File struct {
	Name string
	Size int64
	Open func() (io.ReadCloser, error)
}

// Text is a small file.
func Text(name, text string) File {
	return File{name, int64(len(text)), func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(text)), nil }}
}

const (
	sector  = 512
	maxHead = 64 << 20 // what is kept in memory at most
	lastOne = 0x0fffffff

	lastFree = 0xffffffff // where to look for a free cluster is not known
)

var le = binary.LittleEndian

// patch is a stretch of the image that is replaced.
type patch struct {
	off, size int64
	open      func() (io.ReadCloser, error) // nil goes on with the one before
	last      bool
	text      []byte // instead of a file
}

type image struct {
	in      io.Reader
	head    []byte
	base    int64 // where the partition begins
	end     int64 // of the last partition
	fat     int64
	fatSize int64
	fats    int
	data    int64
	cluster int64
	top     uint32 // one after the last cluster
	next    uint32
	root    []uint32
	folder  map[uint32][]byte // what is in those
	info    int64             // where the count of free clusters is, or 0
	patches []patch
}

func (m *image) need(n int64) error {
	if n > maxHead {
		return errors.New("the image is built in a way that is not supported")
	}
	if have := int64(len(m.head)); have < n {
		m.head = append(m.head, make([]byte, n-have)...)
		if _, err := io.ReadFull(m.in, m.head[have:]); err != nil {
			return errors.New("the image is not whole")
		}
	}
	return nil
}

func (m *image) at(c uint32) int64 { return m.data + int64(c-2)*m.cluster }

func (m *image) entry(c uint32) uint32 { return le.Uint32(m.head[m.fat+int64(c)*4:]) & lastOne }

func (m *image) link(c, to uint32) {
	p := m.head[m.fat+int64(c)*4:]
	le.PutUint32(p, le.Uint32(p)&^lastOne|to)
}

func (m *image) chain(c uint32) (l []uint32, err error) {
	for c >= 2 && c < 0x0ffffff7 {
		if c >= m.top || len(l) > int(m.top) {
			return nil, errors.New("the image is damaged")
		}
		l = append(l, c)
		c = m.entry(c)
	}
	return l, nil
}

func open(in io.Reader) (*image, error) {
	m := &image{in: in, next: 2}
	if err := m.need(sector); err != nil {
		return nil, err
	}
	p := m.head[446:]
	if m.head[510] != 0x55 || m.head[511] != 0xaa || p[4] != 0x0b && p[4] != 0x0c {
		return nil, errors.New("this is not an image of Raspberry Pi OS")
	}
	for i := range 4 {
		q := p[16*i:]
		m.end = max(m.end, (int64(le.Uint32(q[8:]))+int64(le.Uint32(q[12:])))*sector)
	}
	m.base = int64(le.Uint32(p[8:])) * sector
	if err := m.need(m.base + sector); err != nil {
		return nil, err
	}
	b := m.head[m.base:]
	per, reserved, total := int64(b[13]), int64(le.Uint16(b[14:])), int64(le.Uint32(b[32:]))
	m.fats, m.fatSize, m.cluster = int(b[16]), int64(le.Uint32(b[36:]))*sector, per*sector
	if le.Uint16(b[11:]) != sector || per == 0 || reserved == 0 || m.fats == 0 || m.fatSize == 0 || le.Uint16(b[17:]) != 0 {
		return nil, errors.New("this is not an image of Raspberry Pi OS")
	}
	m.fat = m.base + reserved*sector
	m.data = m.fat + int64(m.fats)*m.fatSize
	n := (m.base + total*sector - m.data) / m.cluster
	if n < 1 || (n+2)*4 > m.fatSize {
		return nil, errors.New("the image is damaged")
	}
	m.top = uint32(n + 2)
	first, info := le.Uint32(b[44:]), int64(le.Uint16(b[48:]))
	if err := m.need(m.data); err != nil {
		return nil, err
	}
	var err error
	if m.root, err = m.chain(first); err != nil {
		return nil, err
	}
	if len(m.root) == 0 {
		return nil, errors.New("the image is damaged")
	}
	if int64(len(m.root))*m.cluster > 4<<20 { // 65536 names are the most there can be
		return nil, errors.New("the image is damaged")
	}
	m.folder = map[uint32][]byte{}
	pos := m.data
	for _, c := range slices.Sorted(slices.Values(m.root)) {
		text := make([]byte, m.cluster)
		if _, err := io.CopyN(io.Discard, in, m.at(c)-pos); err != nil {
			return nil, errors.New("the image is not whole")
		}
		if _, err := io.ReadFull(in, text); err != nil {
			return nil, errors.New("the image is not whole")
		}
		m.folder[c], pos = text, m.at(c)+m.cluster
	}
	if info > 0 && info < reserved && le.Uint32(m.head[m.base+info*sector:]) == 0x41615252 {
		m.info = m.base + info*sector
	}
	return m, nil
}

// slots are the 32-byte places in the first folder, in order.
func (m *image) slots() (l [][]byte) {
	end := false
	for _, c := range m.root {
		for text := m.folder[c]; len(text) > 0; text = text[32:] {
			s := text[:32]
			if end = end || s[0] == 0; end {
				clear(s) // nothing after the end counts
			}
			l = append(l, s)
		}
	}
	return l
}

// each goes through the names in a folder. at is the place of the short name,
// and from the place of the first part of the long one.
func each(l [][]byte, f func(name string, from, at int)) {
	var long []uint16
	from := -1
	for i, s := range l {
		switch {
		case s[0] == 0:
			return
		case s[0] == 0xe5:
			long, from = nil, -1
		case s[11] == 0x0f:
			if s[0]&0x40 != 0 {
				long, from = nil, i
			}
			var part []uint16
			for _, r := range [][2]int{{1, 11}, {14, 26}, {28, 32}} {
				for o := r[0]; o < r[1]; o += 2 {
					part = append(part, le.Uint16(s[o:]))
				}
			}
			long = append(part, long...)
		default:
			name := ""
			if from >= 0 {
				if n := slices.Index(long, 0); n >= 0 {
					long = long[:n]
				}
				name = string(utf16.Decode(long))
			} else {
				name, from = strings.TrimRight(string(s[:8]), " "), i
				if e := strings.TrimRight(string(s[8:11]), " "); e != "" {
					name += "." + e
				}
			}
			if s[11]&8 == 0 { // not the name of the drive
				f(name, from, i)
			}
			long, from = nil, -1
		}
	}
}

// take reserves room for a file, always further on than the one before, so
// that everything can be written in one go.
func (m *image) take(size int64) (l []uint32, err error) {
	for n := (size + m.cluster - 1) / m.cluster; n > 0; m.next++ {
		if m.next >= m.top {
			return nil, errors.New("there is not enough space on the first part of the image")
		}
		if m.entry(m.next) == 0 {
			l = append(l, m.next)
			n--
		}
	}
	for i, c := range l {
		if i+1 < len(l) {
			m.link(c, l[i+1])
		} else {
			m.link(c, lastOne)
		}
	}
	return l, nil
}

func (m *image) put(l []uint32, open func() (io.ReadCloser, error)) {
	for i := 0; i < len(l); {
		n := 1
		for i+n < len(l) && l[i+n] == l[i]+uint32(n) {
			n++
		}
		p := patch{off: m.at(l[i]), size: int64(n) * m.cluster, last: i+n == len(l)}
		if i == 0 {
			p.open = open
		}
		m.patches = append(m.patches, p)
		i += n
	}
}

const isFolder = 0x10

// names writes the entries for one file: its long name in parts, then a short
// one that is only there for very old systems.
func names(name, start string, number int, kind byte, first uint32, size int64, now time.Time) (l [][]byte) {
	short := []byte(fmt.Sprintf("%.6s~%d   ", start, number))
	sum := byte(0)
	for _, c := range short {
		sum = sum>>1 | sum<<7
		sum += c
	}
	long := append(utf16.Encode([]rune(name)), 0)
	for len(long)%13 != 0 {
		long = append(long, 0xffff)
	}
	if n := len(utf16.Encode([]rune(name))); n%13 == 0 {
		long = long[:n] // a name that fits exactly has no end mark
	}
	for i := len(long)/13 - 1; i >= 0; i-- {
		s := make([]byte, 32)
		s[0], s[11], s[13] = byte(i+1), 0x0f, sum
		if i == len(long)/13-1 {
			s[0] |= 0x40
		}
		part := long[i*13:]
		for _, r := range [][2]int{{1, 11}, {14, 26}, {28, 32}} {
			for o := r[0]; o < r[1]; o += 2 {
				le.PutUint16(s[o:], part[0])
				part = part[1:]
			}
		}
		l = append(l, s)
	}
	return append(l, short32(short, kind, first, size, now))
}

func short32(name []byte, kind byte, first uint32, size int64, now time.Time) []byte {
	s := make([]byte, 32)
	copy(s, name[:11])
	s[11] = kind
	day := uint16(max(now.Year()-1980, 0)<<9 | int(now.Month())<<5 | now.Day())
	hour := uint16(now.Hour()<<11 | now.Minute()<<5 | now.Second()/2)
	le.PutUint16(s[14:], hour)
	le.PutUint16(s[16:], day)
	le.PutUint16(s[18:], day)
	le.PutUint16(s[20:], uint16(first>>16))
	le.PutUint16(s[22:], hour)
	le.PutUint16(s[24:], day)
	le.PutUint16(s[26:], uint16(first))
	le.PutUint32(s[28:], uint32(size))
	return s
}

func (m *image) add(files []File) error {
	slots := m.slots()
	replaced := map[string]bool{}
	for _, f := range files {
		top, _, _ := strings.Cut(f.Name, "/")
		replaced[strings.ToLower(top)] = true
	}
	var err error
	each(slots, func(name string, from, at int) { // take out what is replaced
		s := slots[at]
		if !replaced[strings.ToLower(name)] || err != nil {
			return
		}
		if s[11]&isFolder != 0 {
			err = errors.New("this image was prepared for an outpost before. Use a fresh one")
			return
		}
		var l []uint32
		if l, err = m.chain(uint32(le.Uint16(s[20:]))<<16 | uint32(le.Uint16(s[26:]))); err != nil {
			return
		}
		for _, c := range l {
			m.link(c, 0)
		}
		for i := from; i <= at; i++ {
			slots[i][0] = 0xe5
		}
	})
	if err != nil {
		return err
	}

	now := time.Now()
	number := 0
	folders := map[string][][]byte{}
	var order []string
	place := func(f File, kind byte) error {
		if f.Size >= 4<<30 {
			return errors.New("a file is too large for the card")
		}
		l, err := m.take(f.Size)
		if err != nil {
			return err
		}
		first := uint32(0)
		if len(l) > 0 {
			first = l[0]
			m.put(l, f.Open)
		}
		number++
		dir, name, in := strings.Cut(f.Name, "/")
		if !in {
			dir, name = "", f.Name
		}
		if _, ok := folders[dir]; !ok && in {
			order = append(order, dir)
		}
		size := f.Size
		if kind == isFolder {
			size = 0
		}
		folders[dir] = append(folders[dir], names(name, "OPENOU", number, kind, first, size, now)...)
		return nil
	}
	for _, f := range files {
		if err := place(f, 0x20); err != nil {
			return err
		}
	}
	for _, d := range order {
		l := folders[d]
		text := make([]byte, 64, 64+32*len(l))
		for _, s := range l {
			text = append(text, s...)
		}
		// A folder begins with itself and the one above, which is the first.
		at := m.next
		for at < m.top && m.entry(at) != 0 {
			at++
		}
		copy(text, short32([]byte(".          "), isFolder, at, 0, now))
		copy(text[32:], short32([]byte("..         "), isFolder, 0, 0, now))
		if err := place(File{d, int64(len(text)), func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(text)), nil }}, isFolder); err != nil {
			return err
		}
	}

	l := folders[""]
	free := 0
	for i, s := range slots {
		if free++; s[0] != 0 && s[0] != 0xe5 {
			free = 0
		}
		if free == len(l) {
			for j := range l {
				copy(slots[i-free+1+j], l[j])
			}
			l = nil
			break
		}
	}
	if l != nil { // the first folder is full, so it gets longer
		for _, s := range slots {
			if s[0] == 0 {
				s[0] = 0xe5
			}
		}
		text := bytes.Join(l, nil)
		more, err := m.take(int64(len(text)))
		if err != nil {
			return err
		}
		m.link(m.root[len(m.root)-1], more[0])
		m.put(more, func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(text)), nil })
	}
	for c, text := range m.folder {
		m.patches = append(m.patches, patch{off: m.at(c), size: m.cluster, text: text})
	}
	slices.SortFunc(m.patches, func(a, b patch) int { return cmp.Compare(a.off, b.off) })
	if m.info > 0 {
		n := uint32(0)
		for c := uint32(2); c < m.top; c++ {
			if m.entry(c) == 0 {
				n++
			}
		}
		le.PutUint32(m.head[m.info+488:], n)
		le.PutUint32(m.head[m.info+492:], lastFree)
	}
	one := m.head[m.fat : m.fat+m.fatSize]
	for i := 1; i < m.fats; i++ {
		copy(m.head[m.fat+int64(i)*m.fatSize:], one)
	}
	return nil
}

// Write copies an image from in to out and adds the files to it.
func Write(out io.Writer, image func() (io.ReadCloser, error), files []File) error {
	look, err := image()
	if err != nil {
		return err
	}
	m, err := open(look)
	look.Close()
	if err != nil {
		return err
	}
	if err := m.add(files); err != nil {
		return err
	}
	in, err := image()
	if err != nil {
		return err
	}
	defer in.Close()
	if _, err := io.CopyN(io.Discard, in, int64(len(m.head))); err != nil {
		return err
	}
	from := io.MultiReader(bytes.NewReader(m.head), in)
	buf := make([]byte, 256<<10)
	copyN := func(w io.Writer, r io.Reader, n int64) error {
		got, err := io.CopyBuffer(onlyWriter{w}, io.LimitReader(r, n), buf)
		if err == nil && got < n {
			err = io.ErrUnexpectedEOF
		}
		return err
	}
	pos := int64(0)
	var src io.ReadCloser
	defer func() {
		if src != nil {
			src.Close()
		}
	}()
	for _, p := range m.patches {
		if err := copyN(out, from, p.off-pos); err != nil {
			return err
		}
		if p.text != nil {
			if _, err := out.Write(p.text); err != nil {
				return err
			}
		} else if p.open != nil {
			if src, err = p.open(); err != nil {
				return err
			}
		}
		if p.text == nil {
			if err := copyN(out, io.MultiReader(src, zeros{}), p.size); err != nil {
				return err
			}
		}
		if p.last {
			src.Close()
			src = nil
		}
		if err := copyN(io.Discard, from, p.size); err != nil {
			return err
		}
		pos = p.off + p.size
	}
	n, err := io.CopyBuffer(onlyWriter{out}, from, buf)
	if err == nil && pos+n < m.end {
		err = io.ErrUnexpectedEOF
	}
	return err
}

type onlyWriter struct{ io.Writer }

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// Check says if an image is one that sets itself up from files.
func Check(in io.Reader) error {
	m, err := open(in)
	if err != nil {
		return err
	}
	found := false
	each(m.slots(), func(name string, _, _ int) { found = found || strings.EqualFold(name, "user-data") })
	if !found {
		return errors.New("this version of Raspberry Pi OS cannot be set up from files. It has to be from December 2025 or later")
	}
	return nil
}

// --- Compressed images -----------------------------------------------------

// Size is how large an .xz file is when unpacked. That is written at its end.
func Size(f *os.File) (int64, error) {
	bad := errors.New("the image is not whole")
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	foot := make([]byte, 12)
	if _, err := f.ReadAt(foot, max(st.Size()-12, 0)); err != nil || string(foot[10:]) != "YZ" {
		return 0, bad
	}
	n := (int64(le.Uint32(foot[4:])) + 1) * 4
	if n > 16<<20 || n+24 > st.Size() {
		return 0, bad
	}
	index := make([]byte, n)
	if _, err := f.ReadAt(index, st.Size()-12-n); err != nil || index[0] != 0 {
		return 0, bad
	}
	r := bytes.NewReader(index[1:])
	count, err := binary.ReadUvarint(r)
	if err != nil {
		return 0, bad
	}
	total := uint64(0)
	for range count {
		_, err1 := binary.ReadUvarint(r)
		size, err2 := binary.ReadUvarint(r)
		if total += size; err1 != nil || err2 != nil || total > 1<<40 {
			return 0, bad
		}
	}
	return int64(total), nil
}

// Unpack reads an .xz file. The system's own program for that is several times
// faster, so it is used if it is there.
func Unpack(file string) (io.ReadCloser, error) {
	if tool, err := exec.LookPath("xz"); err == nil {
		c := exec.Command(tool, "-dc", "--", file)
		out, err := c.StdoutPipe()
		if err == nil && c.Start() == nil {
			return &piped{ReadCloser: out, c: c}, nil
		}
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	r, err := xz.NewReader(bufio.NewReaderSize(f, 256<<10)) // it reads single bytes
	if err != nil {
		f.Close()
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{r, f}, nil
}

type piped struct {
	io.ReadCloser
	c    *exec.Cmd
	done bool
}

func (p *piped) Read(b []byte) (int, error) {
	n, err := p.ReadCloser.Read(b)
	if err == io.EOF && !p.done {
		p.done = true
		if p.c.Wait() != nil {
			return n, errors.New("the image is damaged")
		}
	}
	return n, err
}

func (p *piped) Close() error {
	if !p.done {
		p.done = true
		p.c.Process.Kill()
		p.c.Wait()
	}
	return nil
}
