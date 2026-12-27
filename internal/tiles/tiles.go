// Package tiles reads map files in the PMTiles format, and cuts small ones out
// of a large one on the Internet without downloading all of it.
package tiles

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"sort"
	"sync"
)

const headerSize = 127

var le = binary.LittleEndian

type head struct {
	RootOff, RootLen, MetaOff, MetaLen, LeafOff, LeafLen, DataOff, DataLen uint64
	Addressed, Entries, Contents                                           uint64
	Clustered, DirComp, TileComp, Type, MinZoom, MaxZoom                   uint8
	West, South, East, North                                               int32 // in 1e-7 degrees
	MidZoom                                                                uint8
	MidLon, MidLat                                                         int32
}

var errFormat = errors.New("not a PMTiles map, or it is damaged")

func parseHead(b []byte) (h head, err error) {
	if len(b) < headerSize || string(b[:7]) != "PMTiles" || b[7] != 3 {
		return h, errFormat
	}
	if err := binary.Read(bytes.NewReader(b[8:headerSize]), le, &h); err != nil {
		return h, err
	}
	if h.DirComp != 2 && h.DirComp != 1 || h.TileComp != 2 && h.TileComp != 1 || h.Type != 1 {
		return h, errors.New("only vector maps with gzip compression can be shown")
	}
	return h, nil
}

func (h head) bytes() []byte {
	b := bytes.NewBufferString("PMTiles\x03")
	binary.Write(b, le, h)
	return b.Bytes()
}

type entry struct {
	id     uint64
	offset uint64
	length uint32
	run    uint32 // 0 points to another directory
}

const maxDir = 32 << 20

func unzip(b []byte, comp uint8) ([]byte, error) {
	if comp == 1 {
		return b, nil
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, errFormat
	}
	out, err := io.ReadAll(io.LimitReader(z, maxDir))
	if err != nil {
		return nil, errFormat
	}
	return out, nil
}

func parseDir(b []byte, comp uint8) ([]entry, error) {
	b, err := unzip(b, comp)
	if err != nil {
		return nil, err
	}
	bad := false
	next := func() uint64 {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			bad = true
			return 0
		}
		b = b[n:]
		return v
	}
	n := next()
	if bad || n > uint64(len(b)) {
		return nil, errFormat
	}
	out := make([]entry, n)
	var id uint64
	for i := range out {
		id += next()
		out[i].id = id
	}
	for i := range out {
		out[i].run = uint32(next())
	}
	for i := range out {
		out[i].length = uint32(next())
	}
	for i := range out {
		if v := next(); v > 0 {
			out[i].offset = v - 1
		} else if i > 0 {
			out[i].offset = out[i-1].offset + uint64(out[i-1].length)
		}
	}
	if bad {
		return nil, errFormat
	}
	return out, nil
}

func buildDir(l []entry) []byte {
	var b []byte
	b = binary.AppendUvarint(b, uint64(len(l)))
	var last uint64
	for _, e := range l {
		b = binary.AppendUvarint(b, e.id-last)
		last = e.id
	}
	for _, e := range l {
		b = binary.AppendUvarint(b, uint64(e.run))
	}
	for _, e := range l {
		b = binary.AppendUvarint(b, uint64(e.length))
	}
	for i, e := range l {
		if i > 0 && e.offset == l[i-1].offset+uint64(l[i-1].length) {
			b = append(b, 0)
		} else {
			b = binary.AppendUvarint(b, e.offset+1)
		}
	}
	var z bytes.Buffer
	w, _ := gzip.NewWriterLevel(&z, 9)
	w.Write(b)
	w.Close()
	return z.Bytes()
}

// find gives the entry that covers a tile, or points to where it is listed.
func find(l []entry, id uint64) (entry, bool) {
	i := sort.Search(len(l), func(i int) bool { return l[i].id > id }) - 1
	if i < 0 || l[i].run > 0 && id >= l[i].id+uint64(l[i].run) {
		return entry{}, false
	}
	return l[i], true
}

// tileID numbers tiles along a Hilbert curve, zoom level by zoom level.
func tileID(z, x, y uint32) uint64 {
	id := (uint64(1)<<(2*z) - 1) / 3
	n := uint32(1) << z
	for s := n / 2; s > 0; s /= 2 {
		var rx, ry uint32
		if x&s > 0 {
			rx = 1
		}
		if y&s > 0 {
			ry = 1
		}
		id += uint64(s) * uint64(s) * uint64(3*rx^ry)
		if ry == 0 {
			if rx == 1 {
				x, y = s-1-x&(s-1), s-1-y&(s-1)
			} else {
				x, y = x&(s-1), y&(s-1)
			}
			x, y = y, x
		} else {
			x, y = x&(s-1), y&(s-1)
		}
	}
	return id
}

// Box is an area in degrees.
type Box struct{ West, South, East, North float64 }

// Around is the box that reaches some distance from a point in every direction.
func Around(lat, lon, km float64) Box {
	dy := km / 111.32
	dx := dy / math.Max(.05, math.Cos(lat*math.Pi/180))
	return Box{math.Max(-180, lon-dx), math.Max(-85, lat-dy), math.Min(180, lon+dx), math.Min(85, lat+dy)}
}

// Valid reports whether the box is a real area that maps can show.
func (b Box) Valid() bool {
	return b.West >= -180 && b.East <= 180 && b.South >= -85.06 && b.North <= 85.06 && b.West < b.East && b.South < b.North
}

// cover gives the range of tiles that touch a box.
func (b Box) cover(z uint32) (x0, y0, x1, y1 uint32) {
	n := math.Exp2(float64(z))
	at := func(v float64) uint32 { return uint32(math.Max(0, math.Min(n-1, math.Floor(v*n)))) }
	y := func(lat float64) float64 {
		r := lat * math.Pi / 180
		return (1 - math.Log(math.Tan(r)+1/math.Cos(r))/math.Pi) / 2
	}
	return at((b.West + 180) / 360), at(y(b.North)), at((b.East + 180) / 360), at(y(b.South))
}

// Info describes a map to the viewer.
type Info struct {
	MinZoom, MaxZoom int
	Box              Box
	Lat, Lon         float64 // a good place to start
	Zoom             int
	Credit           string
}

type Map struct {
	f    *os.File
	h    head
	root []entry

	mu     sync.Mutex
	leaves map[uint64][]entry
}

func Open(file string) (*Map, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	m := &Map{f: f, leaves: map[uint64][]entry{}}
	b := make([]byte, headerSize)
	if _, err = io.ReadFull(f, b); err == nil {
		if m.h, err = parseHead(b); err == nil {
			if b, err = m.read(m.h.RootOff, m.h.RootLen); err == nil {
				m.root, err = parseDir(b, m.h.DirComp)
			}
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return m, nil
}

func (m *Map) Close() error { return m.f.Close() }

func (m *Map) read(off, n uint64) ([]byte, error) {
	if n > maxDir {
		return nil, errFormat
	}
	b := make([]byte, n)
	if _, err := m.f.ReadAt(b, int64(off)); err != nil {
		return nil, errFormat
	}
	return b, nil
}

func (m *Map) leaf(e entry) ([]entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l, ok := m.leaves[e.offset]; ok {
		return l, nil
	}
	b, err := m.read(m.h.LeafOff+e.offset, uint64(e.length))
	if err != nil {
		return nil, err
	}
	l, err := parseDir(b, m.h.DirComp)
	if err != nil {
		return nil, err
	}
	if len(m.leaves) > 200 {
		clear(m.leaves)
	}
	m.leaves[e.offset] = l
	return l, nil
}

var ErrNone = errors.New("the map has nothing there")

// Gzipped reports whether tiles are compressed.
func (m *Map) Gzipped() bool { return m.h.TileComp == 2 }

// Tile returns a tile as stored.
func (m *Map) Tile(z, x, y uint32) ([]byte, error) {
	if z > 24 || x>>z > 0 || y>>z > 0 {
		return nil, ErrNone
	}
	id, l := tileID(z, x, y), m.root
	for range 4 {
		e, ok := find(l, id)
		if !ok {
			return nil, ErrNone
		}
		if e.run > 0 {
			return m.read(m.h.DataOff+e.offset, uint64(e.length))
		}
		var err error
		if l, err = m.leaf(e); err != nil {
			return nil, err
		}
	}
	return nil, errFormat
}

func (m *Map) Info() Info {
	h := m.h
	i := Info{int(h.MinZoom), int(h.MaxZoom), Box{float64(h.West) / 1e7, float64(h.South) / 1e7, float64(h.East) / 1e7, float64(h.North) / 1e7}, float64(h.MidLat) / 1e7, float64(h.MidLon) / 1e7, int(h.MidZoom), ""}
	if b, err := m.read(h.MetaOff, h.MetaLen); err == nil {
		if b, err = unzip(b, h.DirComp); err == nil {
			var x struct{ Attribution string }
			json.Unmarshal(b, &x)
			i.Credit = x.Attribution
		}
	}
	return i
}

// All visits every distinct piece of tile data in ID order, with the tiles
// that use it.
func (m *Map) All(fn func(id uint64, run uint32, offset uint64, length uint32) error) error {
	var walk func(l []entry, depth int) error
	walk = func(l []entry, depth int) error {
		if depth > 4 {
			return errFormat
		}
		for _, e := range l {
			if e.run > 0 {
				if err := fn(e.id, e.run, e.offset, e.length); err != nil {
					return err
				}
				continue
			}
			next, err := m.leaf(e)
			if err == nil {
				err = walk(next, depth+1)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	return walk(m.root, 0)
}

// Data is the part of the file that holds tiles, which offsets count from.
func (m *Map) Data() *io.SectionReader {
	return io.NewSectionReader(m.f, int64(m.h.DataOff), int64(m.h.DataLen))
}

func gzipped(b []byte) []byte {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write(b)
	w.Close()
	return z.Bytes()
}
