package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/content"
	"openoutpost/internal/library"
	"openoutpost/internal/tiles"
)

// worldMap is the map on the Internet that areas are cut from. It is only
// opened when a librarian chooses an area.
type worldMap struct {
	mu   sync.Mutex
	c    *tiles.Cutter
	date string
	at   time.Time
}

func (w *worldMap) open(ctx context.Context) (*tiles.Cutter, string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.c != nil && time.Since(w.at) < time.Hour {
		return w.c, w.date, nil
	}
	c, date, err := mapSource(ctx)
	if err != nil {
		return nil, "", err
	}
	w.c, w.date, w.at = c, date, time.Now()
	return c, date, nil
}

// spot is somewhere that was found by its name.
type spot struct {
	Name string     `json:"name"`
	Full string     `json:"full"`
	Box  [4]float64 `json:"box"` // west, south, east, north
}

func (x spot) Area() string { return boxText(x.box()) }
func (x spot) box() tiles.Box {
	return tiles.Box{West: x.Box[0], South: x.Box[1], East: x.Box[2], North: x.Box[3]}
}

func boxText(b tiles.Box) string {
	return fmt.Sprintf("%.5f,%.5f,%.5f,%.5f", b.West, b.South, b.East, b.North)
}

func readBox(t string) (tiles.Box, bool) {
	var v [4]float64
	l := strings.Split(t, ",")
	if len(l) != 4 {
		return tiles.Box{}, false
	}
	for i, x := range l {
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil || math.IsNaN(f) {
			return tiles.Box{}, false
		}
		v[i] = f
	}
	b := tiles.Box{West: v[0], South: v[1], East: v[2], North: v[3]}
	return b, b.Valid()
}

// findPlace asks Nominatim, the search of OpenStreetMap. It is asked once for
// every search that a librarian sends, never while they type.
var findPlace = func(ctx context.Context, q, lang string) ([]spot, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", "https://nominatim.openstreetmap.org/search?"+url.Values{"format": {"jsonv2"}, "limit": {"6"}, "q": {q}, "accept-language": {lang}}.Encode(), nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "OpenOutpost")
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(r)
	if err != nil {
		return nil, errors.New("searching by name needs an Internet connection. Without one, move the map to the area instead")
	}
	defer res.Body.Close()
	var l []struct {
		Name string   `json:"name"`
		Full string   `json:"display_name"`
		Box  []string `json:"boundingbox"` // south, north, west, east
	}
	if res.StatusCode != 200 || json.NewDecoder(http.MaxBytesReader(nil, res.Body, 1<<20)).Decode(&l) != nil {
		return nil, errors.New("the search did not answer. Try again in a moment, or move the map to the area")
	}
	var out []spot
	for _, x := range l {
		if len(x.Box) != 4 {
			continue
		}
		b, ok := readBox(x.Box[2] + "," + x.Box[0] + "," + x.Box[3] + "," + x.Box[1])
		if !ok {
			continue
		}
		if x.Name == "" {
			x.Name, _, _ = strings.Cut(x.Full, ",")
		}
		b = roomy(b)
		out = append(out, spot{clip(x.Name, 60), x.Full, [4]float64{b.West, b.South, b.East, b.North}})
	}
	return out, nil
}

// roomy adds some surroundings, so a town comes with the roads out of it.
func roomy(b tiles.Box) tiles.Box {
	lat, lon := (b.South+b.North)/2, (b.West+b.East)/2
	h := (b.North - b.South) / 2 * 111.32
	w := (b.East - b.West) / 2 * 111.32 * math.Max(.05, math.Cos(lat*math.Pi/180))
	if h > 500 || w > 500 {
		return b
	}
	a, c := tiles.Around(lat, lon, h*1.15+3), tiles.Around(lat, lon, w*1.15+3)
	return tiles.Box{West: c.West, South: a.South, East: c.East, North: a.North}
}

// spots looks among the places here first, and then on the Internet.
func (s *Server) spots(r *http.Request, q string) ([]spot, error) {
	var out []spot
	for _, p := range s.hides(r).posts(s.places()) {
		if len(out) < 4 && strings.Contains(strings.ToLower(p.Title), strings.ToLower(q)) {
			b := tiles.Around(p.Geo.Lat, p.Geo.Lon, 8)
			out = append(out, spot{clip(p.Title, 60), p.Title + ", " + p.Lat() + ", " + p.Lon(), [4]float64{b.West, b.South, b.East, b.North}})
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	l, err := findPlace(ctx, q, s.speak(r).code())
	if len(out) > 0 {
		err = nil
	}
	return append(out, l...), err
}

const mileKm = 1.609344

// mapForm is what somebody asked for.
type mapForm struct {
	Name, Where, From, Area string
	Reach, Detail           int
	Error                   string
	Found                   []spot
	Searched, Ready, Again  bool
	Replaces                bool // there is one with this name
	Bytes                   int64
	box                     tiles.Box
}

func (s *Server) mapForm(r *http.Request) mapForm {
	f := mapForm{Name: clip(strings.TrimSpace(r.FormValue("name")), 60), Where: clip(strings.TrimSpace(r.FormValue("where")), 200), From: r.FormValue("from"), Area: r.FormValue("area"), Again: r.FormValue("again") != ""}
	f.Reach, _ = strconv.Atoi(r.FormValue("reach"))
	f.Detail, _ = strconv.Atoi(r.FormValue("detail"))
	if f.Reach < 1 || f.Reach > 600 {
		f.Reach = 10
	}
	if f.Detail < 8 || f.Detail > 15 {
		f.Detail = 15
	}
	return f
}

// area works out which part of the map is meant. Without scripts there is
// only a place, and how far to go from there.
func (s *Server) area(r *http.Request, f *mapForm) error {
	if b, ok := readBox(f.Area); ok {
		f.box = b
		return nil
	}
	at := point(f.Where, "")
	if at == nil {
		return errors.New("choose an area first")
	}
	if !onEarth(at) {
		return errors.New("those coordinates are not on earth. Latitude comes first, such as 38.573, -109.550")
	}
	km := float64(f.Reach)
	if !s.metric(r) {
		km *= mileKm
	}
	f.box = tiles.Around(at.Lat, at.Lon, km)
	f.Area = boxText(f.box)
	return nil
}

func mapPath(name string) string { return "Maps/" + fileName(name) + ".pmtiles" }

// cutPlan looks up an area, in the map of the world or in one that is here.
func (s *Server) cutPlan(r *http.Request, f *mapForm) (*tiles.Cutter, *tiles.Plan, library.SourceInfo, error) {
	var c *tiles.Cutter
	var src library.SourceInfo
	if err := s.area(r, f); err != nil {
		return nil, nil, src, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	_, err := os.Stat(filepath.Join(s.opt.LibraryDir, filepath.FromSlash(mapPath(f.Name))))
	f.Replaces = f.Name != "" && err == nil
	if f.From == "" {
		var date string
		if c, date, err = s.world.open(ctx); err != nil {
			return nil, nil, src, err
		}
		src = library.SourceInfo{Origin: "https://www.openstreetmap.org", Retrieved: date, License: "ODbL, © OpenStreetMap contributors", Download: c.URL}
	} else {
		d, ok := s.lib.Doc(f.From)
		if !ok || d.Kind != "map" {
			return nil, nil, src, errors.New("that map is no longer here")
		}
		m, err := s.tiles.get(d)
		if err != nil {
			return nil, nil, src, err
		}
		i := m.Info()
		b := &f.box
		b.West, b.East, b.South, b.North = math.Max(b.West, i.Box.West), math.Min(b.East, i.Box.East), math.Max(b.South, i.Box.South), math.Min(b.North, i.Box.North)
		if !b.Valid() {
			return nil, nil, src, errors.New("that area is outside the map you chose")
		}
		f.Area = boxText(*b)
		c, src = m.Cutter(), library.SourceInfo{Origin: d.Prov.Origin, Retrieved: d.Prov.Retrieved, License: d.Prov.License}
	}
	p, err := c.Plan(ctx, f.box, f.Detail)
	if err != nil {
		return nil, nil, src, err
	}
	f.Bytes = p.Bytes
	if free, ok := content.Free(s.opt.LibraryDir); ok && free < 2*f.Bytes+keepFree {
		return nil, nil, src, errors.New("there is not enough space for this map")
	}
	return c, p, src, nil
}

// contentMap is where a librarian chooses an area to make a map of.
func (s *Server) contentMap(w http.ResponseWriter, r *http.Request) {
	f := s.mapForm(r)
	if d, ok := s.lib.Doc(r.FormValue("again")); ok && d.Kind == "map" && f.Area == "" {
		if m, err := s.tiles.get(d); err == nil {
			i := m.Info()
			f.Name, f.Area, f.Detail = d.Title, boxText(i.Box), max(8, min(15, i.MaxZoom))
		}
	}
	s.showMapForm(w, r, 200, f)
}

func (s *Server) showMapForm(w http.ResponseWriter, r *http.Request, status int, f mapForm) {
	list := s.maps()
	b, _ := json.Marshal(append([]mapInfo{{Title: "World", Version: time.Now().Format("20060102"), MaxZoom: 15, Zoom: 2, Lat: 25, Box: [4]float64{-180, -85, 180, 85}, Credit: "Protomaps © OpenStreetMap", Base: "/operator/content/world/"}}, list...))
	here := ""
	if len(list) > 0 {
		here = spot{Box: list[0].Box}.Area()
		for _, m := range list {
			if m.Path == f.From {
				here = spot{Box: m.Box}.Area()
			}
		}
	} else if l := s.places(); len(l) > 0 {
		here = boxText(tiles.Around(l[0].Geo.Lat, l[0].Geo.Lon, 30))
	}
	s.render(w, r, status, "mapcut", "Get a map", "operator", map[string]any{"F": f, "Maps": list, "JSON": string(b), "Here": here, "Reach": []int{3, 5, 10, 25, 50, 100, 200}, "Cut": s.cut.view()})
}

func (s *Server) contentMapSave(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("do") == "stop" {
		s.cut.mu.Lock()
		if s.cut.cancel != nil {
			s.cut.cancel()
		}
		s.cut.mu.Unlock()
		http.Redirect(w, r, "/operator/content#maps", http.StatusSeeOther)
		return
	}
	f := s.mapForm(r)
	fail := func(err error) {
		f.Error = err.Error()
		s.showMapForm(w, r, 400, f)
	}
	do := r.FormValue("do")
	if do == "find" || f.Area == "" && f.Where != "" && point(f.Where, "") == nil {
		if f.Where == "" {
			fail(errors.New("write the name of a place first"))
			return
		}
		var err error
		if f.Area = ""; point(f.Where, "") != nil {
			if err = s.area(r, &f); err != nil {
				fail(err)
				return
			}
		} else if f.Found, err = s.spots(r, f.Where); err != nil {
			fail(err)
			return
		} else {
			f.Searched = true
		}
		s.showMapForm(w, r, 200, f)
		return
	}
	c, plan, src, err := s.cutPlan(r, &f)
	if err != nil {
		fail(err)
		return
	}
	if do != "download" {
		f.Ready = true
		s.showMapForm(w, r, 200, f)
		return
	}
	switch {
	case fileName(f.Name) == "outpost" && f.Name != "outpost":
		fail(errors.New("give the map a name"))
	case f.Replaces && f.From != "":
		fail(errors.New("there is a map with this name already. Choose another name, so that the larger one stays"))
	case s.cut.view().State == "downloading":
		fail(errors.New("another map is still being made"))
	default:
		src.Title = f.Name
		go s.saveMap(c, plan, src)
		time.Sleep(100 * time.Millisecond) // so the next page already shows it
		http.Redirect(w, r, "/operator/content#maps", http.StatusSeeOther)
	}
}

// mapSize tells how large an area would be, while it is being chosen.
func (s *Server) mapSize(w http.ResponseWriter, r *http.Request) {
	f := s.mapForm(r)
	if _, _, _, err := s.cutPlan(r, &f); err != nil {
		if r.Context().Err() == nil {
			apiError(w, r, 400, err.Error())
		}
		return
	}
	reply(w, r, 200, map[string]any{"bytes": f.Bytes, "size": sizeText(f.Bytes), "replaces": f.Replaces})
}

func (s *Server) mapFind(w http.ResponseWriter, r *http.Request) {
	q := clip(strings.TrimSpace(r.FormValue("q")), 200)
	if q == "" {
		apiError(w, r, 400, "write the name of a place first")
		return
	}
	l, err := s.spots(r, q)
	if err != nil {
		apiError(w, r, 502, err.Error())
		return
	}
	if l == nil {
		l = []spot{}
	}
	reply(w, r, 200, map[string]any{"found": l})
}

// worldTile passes on a piece of the map of the world, for finding an area.
func (s *Server) worldTile(w http.ResponseWriter, r *http.Request) {
	var v [3]uint32
	for i, k := range []string{"z", "x", "y"} {
		n, err := strconv.ParseUint(r.PathValue(k), 10, 24)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		v[i] = uint32(n)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	c, _, err := s.world.open(ctx)
	var b []byte
	var zipped bool
	if err == nil {
		b, zipped, err = c.Tile(ctx, v[0], v[1], v[2])
	}
	h := w.Header()
	if errors.Is(err, tiles.ErrNone) {
		w.WriteHeader(http.StatusNoContent)
		return
	} else if err != nil {
		h.Set("Cache-Control", "no-store")
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	h.Set("Cache-Control", "private, max-age=86400")
	sendTile(w, b, zipped)
}

func sendTile(w http.ResponseWriter, b []byte, zipped bool) {
	h := w.Header()
	h.Set("Content-Type", "application/x-protobuf")
	if zipped {
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(b)))
	w.Write(b)
}

func (s *Server) saveMap(c *tiles.Cutter, p *tiles.Plan, src library.SourceInfo) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.cut.mu.Lock()
	if s.cut.state == "downloading" {
		s.cut.mu.Unlock()
		return
	}
	s.cut.name, s.cut.state, s.cut.err, s.cut.got, s.cut.total, s.cut.cancel = src.Title, "downloading", "", 0, p.Bytes, cancel
	s.cut.mu.Unlock()
	rel := mapPath(src.Title)
	err := func() error {
		tmp := filepath.Join(s.opt.LibraryDir, ".downloads", path.Base(rel)+".part")
		final := filepath.Join(s.opt.LibraryDir, filepath.FromSlash(rel))
		for _, d := range []string{filepath.Dir(tmp), filepath.Dir(final)} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
		}
		defer os.Remove(tmp)
		if err := c.Save(ctx, p, tmp, func(n int64) { s.cut.mu.Lock(); s.cut.got = n; s.cut.mu.Unlock() }); err != nil {
			return err
		}
		sum, err := library.HashFile(tmp)
		if err != nil {
			return err
		}
		if err := os.Rename(tmp, final); err != nil {
			return err
		}
		src.SHA256 = sum
		if err := s.lib.Record(rel, src); err != nil {
			return err
		}
		return s.lib.Rescan()
	}()
	s.cut.mu.Lock()
	defer s.cut.mu.Unlock()
	s.cut.cancel = nil
	if s.cut.state = "done"; ctx.Err() != nil {
		s.cut.state = ""
	} else if err != nil {
		s.cut.state, s.cut.err = "failed", err.Error()
	}
}
