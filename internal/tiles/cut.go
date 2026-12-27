package tiles

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

// Cutter copies one area out of a map: a file, or one on a web server that can
// send parts of a file.
type Cutter struct {
	HTTP *http.Client
	URL  string
	Wait time.Duration // before trying again
	File io.ReaderAt   // instead of a server

	mu     sync.Mutex
	h      head
	root   []entry
	leaves map[uint64][]entry
}

// Cutter makes smaller maps out of this one.
func (m *Map) Cutter() *Cutter { return &Cutter{File: m.f} }

// open reads the start of the map, once.
func (c *Cutter) open(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.root != nil {
		return nil
	}
	b, err := c.read(ctx, 0, headerSize)
	if err != nil {
		return err
	}
	h, err := parseHead(b)
	if err != nil {
		return err
	}
	if b, err = c.read(ctx, h.RootOff, h.RootLen); err != nil {
		return err
	}
	root, err := parseDir(b, h.DirComp)
	if err != nil {
		return err
	}
	c.h, c.root, c.leaves = h, root, map[uint64][]entry{}
	return nil
}

func (c *Cutter) leaf(ctx context.Context, e entry) ([]entry, error) {
	c.mu.Lock()
	l, ok := c.leaves[e.offset]
	c.mu.Unlock()
	if ok {
		return l, nil
	}
	b, err := c.read(ctx, c.h.LeafOff+e.offset, uint64(e.length))
	if err != nil {
		return nil, err
	}
	if l, err = parseDir(b, c.h.DirComp); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.leaves) > 200 {
		clear(c.leaves)
	}
	c.leaves[e.offset] = l
	return l, nil
}

// Tile reads one tile, for looking around before choosing an area. It also
// tells whether the tile is compressed.
func (c *Cutter) Tile(ctx context.Context, z, x, y uint32) ([]byte, bool, error) {
	if z > 24 || x>>z > 0 || y>>z > 0 {
		return nil, false, ErrNone
	}
	if err := c.open(ctx); err != nil {
		return nil, false, err
	}
	id, l := tileID(z, x, y), c.root
	for range 4 {
		e, ok := find(l, id)
		if !ok {
			return nil, false, ErrNone
		}
		if e.run > 0 {
			b, err := c.read(ctx, c.h.DataOff+e.offset, uint64(e.length))
			return b, c.h.TileComp == 2, err
		}
		var err error
		if l, err = c.leaf(ctx, e); err != nil {
			return nil, false, err
		}
	}
	return nil, false, errFormat
}

var ErrOffline = errors.New("could not reach the map server. This needs an Internet connection")

func (c *Cutter) get(ctx context.Context, off, n uint64) (io.ReadCloser, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", c.URL, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "OpenOutpost")
	r.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+n-1))
	res, err := c.HTTP.Do(r)
	if err != nil {
		return nil, ErrOffline
	}
	if res.StatusCode != http.StatusPartialContent {
		res.Body.Close()
		return nil, fmt.Errorf("the map server answered %s", res.Status)
	}
	return res.Body, nil
}

func (c *Cutter) read(ctx context.Context, off, n uint64) ([]byte, error) {
	if n > maxDir {
		return nil, errFormat
	}
	if c.File != nil {
		b := make([]byte, n)
		if _, err := c.File.ReadAt(b, int64(off)); err != nil {
			return nil, errFormat
		}
		return b, ctx.Err()
	}
	var last error
	for try := range 4 {
		if try > 0 {
			select {
			case <-time.After(c.Wait):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		b, err := c.get(ctx, off, n)
		if err == nil {
			buf := make([]byte, n)
			_, err = io.ReadFull(b, buf)
			b.Close()
			if err == nil {
				return buf, nil
			}
		}
		last = err
	}
	return nil, last
}

// Plan is an area looked up on the server, ready to download.
type Plan struct {
	Box     Box
	MaxZoom int
	Bytes   int64 // to download
	Tiles   int
	list    []entry
}

const maxTiles = 400_000

// Plan finds the tiles for an area. It reads only the index of the map.
func (c *Cutter) Plan(ctx context.Context, box Box, maxZoom int) (*Plan, error) {
	if err := c.open(ctx); err != nil {
		return nil, err
	}
	p := &Plan{Box: box, MaxZoom: min(maxZoom, int(c.h.MaxZoom))}
	var ids []uint64
	for z := uint32(0); z <= uint32(p.MaxZoom); z++ {
		x0, y0, x1, y1 := box.cover(z)
		if len(ids)+int(x1-x0+1)*int(y1-y0+1) > maxTiles {
			return nil, errors.New("that area is too large for this much detail. Choose a smaller one, or less detail")
		}
		for x := x0; x <= x1; x++ {
			for y := y0; y <= y1; y++ {
				ids = append(ids, tileID(z, x, y))
			}
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if err := c.locate(ctx, c.root, ids, p, 0); err != nil {
		return nil, err
	}
	seen := map[uint64]bool{}
	for _, e := range p.list {
		if !seen[e.offset] {
			seen[e.offset] = true
			p.Bytes += int64(e.length)
		}
	}
	p.Tiles = len(p.list)
	if p.Tiles == 0 {
		return nil, errors.New("the map has nothing there")
	}
	return p, nil
}

func (c *Cutter) locate(ctx context.Context, l []entry, ids []uint64, p *Plan, depth int) error {
	if depth > 4 {
		return errFormat
	}
	for i := 0; i < len(ids); {
		e, ok := find(l, ids[i])
		if !ok {
			i++
			continue
		}
		if e.run > 0 {
			p.list = append(p.list, entry{ids[i], e.offset, e.length, 1})
			i++
			continue
		}
		j := i + 1
		for j < len(ids) {
			if n, ok := find(l, ids[j]); !ok || n.id != e.id {
				break
			}
			j++
		}
		next, err := c.leaf(ctx, e)
		if err != nil {
			return err
		}
		if err := c.locate(ctx, next, ids[i:j], p, depth+1); err != nil {
			return err
		}
		i = j
	}
	return nil
}

// Save downloads the tiles of a plan and writes them as a map of their own.
func (c *Cutter) Save(ctx context.Context, p *Plan, file string, progress func(int64)) error {
	pieces := map[uint64]uint32{}
	for _, e := range p.list {
		pieces[e.offset] = e.length
	}
	order := make([]uint64, 0, len(pieces))
	for o := range pieces {
		order = append(order, o)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })

	data, err := os.CreateTemp("", "outpost-map-*")
	if err != nil {
		return err
	}
	defer os.Remove(data.Name())
	defer data.Close()
	w := bufio.NewWriterSize(data, 1<<20)
	at := map[uint64]uint64{} // where each piece went
	var size uint64
	var got int64
	for i := 0; i < len(order); {
		// Neighbouring pieces come in one request, small gaps included.
		start, end, j := order[i], order[i]+uint64(pieces[order[i]]), i+1
		for j < len(order) && order[j] <= end+32<<10 && order[j]+uint64(pieces[order[j]])-start < 8<<20 {
			end = max(end, order[j]+uint64(pieces[order[j]]))
			j++
		}
		b, err := c.read(ctx, c.h.DataOff+start, end-start)
		if err != nil {
			return err
		}
		for _, o := range order[i:j] {
			n := uint64(pieces[o])
			at[o] = size
			if _, err := w.Write(b[o-start : o-start+n]); err != nil {
				return err
			}
			size += n
			got += int64(n)
		}
		progress(got)
		i = j
	}
	if err := w.Flush(); err != nil {
		return err
	}

	var list []entry
	for _, e := range p.list {
		e.offset = at[e.offset]
		if n := len(list); n > 0 && list[n-1].offset == e.offset && list[n-1].id+uint64(list[n-1].run) == e.id {
			list[n-1].run++
			continue
		}
		list = append(list, e)
	}
	root, leaves := buildDir(list), []byte(nil)
	if len(root) > 16384-headerSize {
		var top []entry
		const each = 2048
		for i := 0; i < len(list); i += each {
			d := buildDir(list[i:min(len(list), i+each)])
			top = append(top, entry{list[i].id, uint64(len(leaves)), uint32(len(d)), 0})
			leaves = append(leaves, d...)
		}
		root = buildDir(top)
	}
	meta := []byte("{}")
	if b, err := c.read(ctx, c.h.MetaOff, c.h.MetaLen); err == nil {
		if b, err = unzip(b, c.h.DirComp); err == nil && json.Valid(b) {
			meta = b
		}
	}
	var z = gzipped(meta)
	h := c.h
	h.RootOff, h.RootLen = headerSize, uint64(len(root))
	h.MetaOff, h.MetaLen = h.RootOff+h.RootLen, uint64(len(z))
	h.LeafOff, h.LeafLen = h.MetaOff+h.MetaLen, uint64(len(leaves))
	h.DataOff, h.DataLen = h.LeafOff+h.LeafLen, size
	h.Addressed, h.Entries, h.Contents = uint64(p.Tiles), uint64(len(list)), uint64(len(pieces))
	h.Clustered, h.DirComp, h.MinZoom, h.MaxZoom = 0, 2, 0, uint8(p.MaxZoom)
	e7 := func(v float64) int32 { return int32(v * 1e7) }
	h.West, h.South, h.East, h.North = e7(p.Box.West), e7(p.Box.South), e7(p.Box.East), e7(p.Box.North)
	h.MidLon, h.MidLat, h.MidZoom = e7((p.Box.West+p.Box.East)/2), e7((p.Box.South+p.Box.North)/2), uint8(min(13, p.MaxZoom))

	out, err := os.Create(file)
	if err != nil {
		return err
	}
	for _, b := range [][]byte{h.bytes(), root, z, leaves} {
		if _, err := out.Write(b); err != nil {
			out.Close()
			return err
		}
	}
	if _, err = data.Seek(0, io.SeekStart); err == nil {
		if _, err = io.Copy(out, data); err == nil {
			err = out.Sync()
		}
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
