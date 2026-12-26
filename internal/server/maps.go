package server

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/content"
	"openoutpost/internal/library"
	"openoutpost/internal/store"
	"openoutpost/internal/tiles"
)

// PlaceKinds for points on the map. The letter is shown inside the marker, so
// that colour is never the only clue.
var PlaceKinds = []struct{ ID, Name, Letter string }{
	{"water", "Water", "W"}, {"food", "Food", "F"}, {"health", "Health", "+"}, {"shelter", "Shelter", "S"}, {"power", "Power", "P"},
	{"radio", "Radio and phone", "R"}, {"meeting", "Meeting point", "M"}, {"outpost", "Outpost", "O"}, {"hazard", "Danger", "!"}, {"closed", "Closed or blocked", "X"}, {"other", "Other", "•"},
}

func placeKind(id string) (name, letter string) {
	for _, k := range PlaceKinds {
		if k.ID == id {
			return k.Name, k.Letter
		}
	}
	return "Other", "•"
}

// Letter is what a place's marker shows.
func (p post) Letter() string { _, l := placeKind(p.Category); return l }

func (p post) Lat() string { return coord(p.Geo, false) }
func (p post) Lon() string { return coord(p.Geo, true) }

// GeoLink opens the place in whatever map app a phone has.
func (p post) GeoLink() template.URL {
	return template.URL("geo:" + p.Lat() + "," + p.Lon() + "?q=" + p.Lat() + "," + p.Lon() + "(" + url.QueryEscape(p.Title) + ")")
}

func copyTo(w io.Writer, r io.Reader) {
	if _, err := io.Copy(w, r); err != nil {
		panic(http.ErrAbortHandler) // so the browser reports a failed download
	}
}

func coord(g *store.Geo, lon bool) string {
	if g == nil {
		return ""
	}
	v := g.Lat
	if lon {
		v = g.Lon
	}
	return strconv.FormatFloat(v, 'f', 5, 64) // about a metre
}

// openMaps keeps map files open between requests.
type openMaps struct {
	mu sync.Mutex
	m  map[string]openMap
}

type openMap struct {
	*tiles.Map
	mod  time.Time
	size int64
}

func (o *openMaps) get(d library.Doc) (*tiles.Map, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if x, ok := o.m[d.Path]; ok && x.mod.Equal(d.Modified()) && x.size == d.Size {
		return x.Map, nil
	}
	m, err := tiles.Open(d.File())
	if err != nil {
		return nil, err
	}
	if o.m == nil {
		o.m = map[string]openMap{}
	}
	o.m[d.Path] = openMap{m, d.Modified(), d.Size} // an old one is closed once nobody reads it
	return m, nil
}

type mapInfo struct {
	Path    string     `json:"path"`
	Title   string     `json:"title"`
	Size    int64      `json:"size"`
	Version string     `json:"version"`
	MaxZoom int        `json:"max"`
	Zoom    int        `json:"zoom"`
	Lat     float64    `json:"lat"`
	Lon     float64    `json:"lon"`
	Box     [4]float64 `json:"box"`
	Credit  string     `json:"credit"`
	Date    string     `json:"date,omitempty"`
}

func (s *Server) maps() []mapInfo {
	out := []mapInfo{}
	for _, d := range s.lib.Docs() {
		if d.Kind != "map" {
			continue
		}
		m, err := s.tiles.get(d)
		if err != nil {
			log.Printf("map %s: %v", d.Path, err)
			continue
		}
		i := m.Info()
		out = append(out, mapInfo{d.Path, d.Title, d.Size, strconv.FormatInt(d.Modified().Unix(), 36), i.MaxZoom, i.Zoom, i.Lat, i.Lon,
			[4]float64{i.Box.West, i.Box.South, i.Box.East, i.Box.North}, clean.HTML(i.Credit, nil).Text, d.Prov.Retrieved})
	}
	return out
}

// hasMap decides whether the menu needs a link to the map.
func (s *Server) hasMap() bool {
	return s.hasKind("map") || len(s.places()) > 0
}

func (s *Server) hasKind(kind string) bool {
	return slices.ContainsFunc(s.lib.Docs(), func(d library.Doc) bool { return d.Kind == kind })
}

func (s *Server) places() []post {
	var out []post
	for _, p := range s.presentAll(s.latest(store.Place)) {
		if !p.Expired() && p.Geo != nil {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) mapsPage(w http.ResponseWriter, r *http.Request) { s.showMaps(w, r, 200, draft{}) }

func (s *Server) showMaps(w http.ResponseWriter, r *http.Request, status int, d draft) {
	list := s.maps()
	b, _ := json.Marshal(list)
	if d.Lat == "" {
		d.Lat, d.Lon = r.URL.Query().Get("lat"), r.URL.Query().Get("lon")
	}
	s.render(w, r, status, "maps", "Map", "maps", map[string]any{"Maps": list, "JSON": string(b), "Places": s.hides(r).posts(s.places()), "Kinds": PlaceKinds, "Draft": d})
}

func (s *Server) mapFile(w http.ResponseWriter, r *http.Request) (library.Doc, *tiles.Map, bool) {
	d, ok := s.lib.Doc(r.PathValue("path"))
	if ok && d.Kind == "map" {
		if m, err := s.tiles.get(d); err == nil {
			return d, m, true
		}
	}
	http.NotFound(w, r)
	return d, nil, false
}

func (s *Server) mapTile(w http.ResponseWriter, r *http.Request) {
	_, m, ok := s.mapFile(w, r)
	if !ok {
		return
	}
	var v [3]uint32
	for i, k := range []string{"z", "x", "y"} {
		n, err := strconv.ParseUint(r.PathValue(k), 10, 24)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		v[i] = uint32(n)
	}
	b, err := m.Tile(v[0], v[1], v[2])
	h := w.Header()
	h.Set("Cache-Control", "public, max-age=604800") // the address has the map's version in it
	if errors.Is(err, tiles.ErrNone) {
		w.WriteHeader(http.StatusNoContent)
		return
	} else if err != nil {
		http.Error(w, "This part of the map could not be read.", 500)
		return
	}
	h.Set("Content-Type", "application/x-protobuf")
	if m.Gzipped() {
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(b)))
	w.Write(b)
}

// mapPack sends a whole map in a form that is simple to read in a browser: an
// index in JSON, then the tiles one after another.
func (s *Server) mapPack(w http.ResponseWriter, r *http.Request) {
	d, m, ok := s.mapFile(w, r)
	if !ok {
		return
	}
	if d.Size > 2<<30 {
		http.Error(w, "This map is too large to keep in a browser.", http.StatusRequestEntityTooLarge)
		return
	}
	var index [][4]uint64
	if err := m.All(func(id uint64, run uint32, off uint64, n uint32) error {
		index = append(index, [4]uint64{id, uint64(run), off, uint64(n)})
		return nil
	}); err != nil {
		http.Error(w, "This map is damaged.", 500)
		return
	}
	head, _ := json.Marshal(map[string]any{"gzip": m.Gzipped(), "tiles": index})
	data := m.Data()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", fmt.Sprint(4+int64(len(head))+data.Size()))
	h.Set("Cache-Control", "no-store")
	w.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(head))))
	w.Write(head)
	http.NewResponseController(w).Flush()
	copyTo(w, data)
}

// --- Places -------------------------------------------------------------

var digits = regexp.MustCompile(`-?\d+(?:\.\d+)?`)

// point reads coordinates as typed or pasted, such as "38.5733, -109.5498".
func point(lat, lon string) *store.Geo {
	if strings.TrimSpace(lon) == "" {
		if l := digits.FindAllString(lat, -1); len(l) == 2 {
			lat, lon = l[0], l[1]
		}
	}
	a, err1 := strconv.ParseFloat(strings.TrimSpace(lat), 64)
	b, err2 := strconv.ParseFloat(strings.TrimSpace(lon), 64)
	if err1 != nil || err2 != nil || math.IsNaN(a) || math.IsNaN(b) {
		return nil
	}
	return &store.Geo{Lat: a, Lon: b}
}

func (s *Server) placeSave(w http.ResponseWriter, r *http.Request) {
	if !s.mayPost(w, r) {
		return
	}
	d, err := s.draftFrom(r)
	d.Lat, d.Lon = r.FormValue("lat"), r.FormValue("lon")
	rec := store.Record{Kind: store.Place, Title: d.Title, Body: d.Body, Author: d.Author, Category: d.Category, Replaces: d.Replaces, Images: d.Images, Geo: point(d.Lat, d.Lon), Expires: expiry(r.FormValue("days"))}
	if err == nil {
		rec, err = s.save(w, r, rec)
	}
	if err != nil {
		d.Error = err.Error()
		if d.Replaces != "" {
			d.Access = s.accessTo(r, d.Replaces)
			s.render(w, r, 400, "place", "Change a place", "maps", map[string]any{"Edit": true, "Kinds": PlaceKinds, "Draft": d})
			return
		}
		s.showMaps(w, r, 400, d)
		return
	}
	http.Redirect(w, r, "/maps/place/"+rootOf(rec), http.StatusSeeOther)
}

func expiry(days string) int64 {
	n, err := strconv.Atoi(days)
	if err != nil || n < 1 || n > 4000 {
		return 0
	}
	return time.Now().Unix() + int64(n)*24*3600
}

func (s *Server) placePage(w http.ResponseWriter, r *http.Request) {
	root := r.PathValue("id")
	var revs []post
	for _, p := range s.presentAll(s.byTime(s.db.List(func(i store.Item) bool {
		return i.Kind == store.Place && rootOf(i.Record) == root && (s.duty(r).Sees() || !i.Hidden)
	}))) {
		revs = append(revs, p)
	}
	if len(revs) == 0 {
		s.gone(w, r, root)
		return
	}
	cur := s.current(revs)
	access := s.accessTo(r, cur.ID)
	d := map[string]any{"Place": cur, "Revs": revs, "Kinds": PlaceKinds, "Edit": r.URL.Query().Get("edit") != "", "Root": root,
		"Draft": draft{Title: cur.Title, Body: cur.Body, Category: cur.Category, Lat: cur.Lat(), Lon: cur.Lon(), Replaces: root, Images: cur.Images, Access: access}, "Access": access}
	s.render(w, r, 200, "place", cur.Title, "maps", d)
}

func (s *Server) placesGPX(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<gpx version="1.1" creator="OpenOutpost" xmlns="http://www.topografix.com/GPX/1/1">` + "\n<metadata><name>" + clean.Escape(s.config().Name) + "</name><time>" + time.Now().UTC().Format(time.RFC3339) + "</time></metadata>\n")
	for _, p := range s.hides(r).posts(s.places()) {
		fmt.Fprintf(&b, "<wpt lat=\"%s\" lon=\"%s\"><time>%s</time><name>%s</name><desc>%s</desc><type>%s</type></wpt>\n", p.Lat(), p.Lon(),
			time.Unix(p.Time, 0).UTC().Format(time.RFC3339), clean.Escape(p.Title), clean.Escape(strings.TrimSpace(p.Text()+"\n["+provenanceLine(p.Prov)+"]")), clean.Escape(p.Label))
	}
	b.WriteString("</gpx>\n")
	w.Header().Set("Content-Type", "application/gpx+xml")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName(s.config().Name)+"-places.gpx"))
	send(w, r, 200, []byte(b.String()))
}

func (s *Server) placesGeoJSON(w http.ResponseWriter, r *http.Request) {
	list := []map[string]any{}
	for _, p := range s.hides(r).posts(s.places()) {
		m := p.api()
		delete(m, "html")
		list = append(list, map[string]any{"type": "Feature", "id": p.ID, "geometry": map[string]any{"type": "Point", "coordinates": []float64{p.Geo.Lon, p.Geo.Lat}}, "properties": m})
	}
	reply(w, r, 200, map[string]any{"type": "FeatureCollection", "features": list})
}

// placesImport adds waypoints from a GPX file, as GPS units and map apps save
// them.
func (s *Server) placesImport(w http.ResponseWriter, r *http.Request) {
	if !s.readForm(w, r) {
		return
	}
	fail := func(m string) { s.message(w, r, 400, "The file could not be used", m) }
	f, _, err := r.FormFile("gpx")
	if err != nil {
		fail("Choose a .gpx file first.")
		return
	}
	defer f.Close()
	var g struct {
		Points []struct {
			Lat  float64 `xml:"lat,attr"`
			Lon  float64 `xml:"lon,attr"`
			Name string  `xml:"name"`
			Desc string  `xml:"desc"`
			Type string  `xml:"type"`
		} `xml:"wpt"`
	}
	if err := xml.NewDecoder(f).Decode(&g); err != nil {
		fail("It is not a GPX file, or it is damaged.")
		return
	}
	have := map[string]bool{}
	for _, p := range s.places() {
		have[p.Title+p.Lat()+p.Lon()] = true
	}
	added, left := 0, 0
	for _, p := range g.Points {
		geo := &store.Geo{Lat: p.Lat, Lon: p.Lon}
		title := clip(p.Name, 140)
		if title == "" {
			title = "Waypoint"
		}
		if have[title+coord(geo, false)+coord(geo, true)] {
			continue
		}
		kind := "other"
		for _, k := range PlaceKinds {
			if strings.EqualFold(k.Name, p.Type) || strings.EqualFold(k.ID, p.Type) {
				kind = k.ID
			}
		}
		if added == 1000 {
			left++
			continue
		}
		if _, err := s.contribute(store.Record{Kind: store.Place, Title: title, Body: p.Desc, Category: kind, Geo: geo, Author: s.config().Name}); err != nil {
			left++
			continue
		}
		added++
	}
	s.message(w, r, 200, "Places added", fmt.Sprintf("%d added, %d left out.", added, left))
}

// --- Getting maps ---------------------------------------------------------

// mapCut is a map being downloaded. There is one at a time.
type mapCut struct {
	mu     sync.Mutex
	name   string
	state  string // "", "downloading", "done" or "failed"
	err    string
	got    int64
	total  int64
	cancel context.CancelFunc
}

type cutView struct {
	Name, State, Error string
	Got, Total         int64
}

func (v cutView) Percent() int64 {
	if v.Total == 0 {
		return 0
	}
	return v.Got * 100 / v.Total
}

func (c *mapCut) view() cutView {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cutView{c.name, c.state, c.err, c.got, c.total}
}

// mapSource finds the newest world map that Protomaps publishes. It is made
// from OpenStreetMap every day.
var mapSource = func(ctx context.Context) (*tiles.Cutter, string, error) {
	c := &http.Client{Timeout: 5 * time.Minute}
	r, err := http.NewRequestWithContext(ctx, "GET", "https://build-metadata.protomaps.dev/builds.json", nil)
	if err != nil {
		return nil, "", err
	}
	r.Header.Set("User-Agent", "OpenOutpost")
	res, err := c.Do(r)
	if err != nil {
		return nil, "", tiles.ErrOffline
	}
	defer res.Body.Close()
	var l []struct{ Key, Version string }
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&l) != nil {
		return nil, "", errors.New("the map server did not list any maps. Try again later")
	}
	ok := regexp.MustCompile(`^(\d{4})(\d\d)(\d\d)\.pmtiles$`)
	for i := len(l) - 1; i >= 0; i-- {
		if m := ok.FindStringSubmatch(l[i].Key); m != nil && strings.HasPrefix(l[i].Version, "4.") {
			return &tiles.Cutter{HTTP: c, URL: "https://build.protomaps.com/" + l[i].Key, Wait: 3 * time.Second}, m[1] + "-" + m[2] + "-" + m[3], nil
		}
	}
	return nil, "", errors.New("the map server has no map this version can use")
}

type mapForm struct {
	Name, Where string
	Km, Detail  int
	Error       string
	Bytes       int64
	Ready       bool
}

func (s *Server) contentMap(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("do") == "stop" {
		s.cut.mu.Lock()
		if s.cut.cancel != nil {
			s.cut.cancel()
		}
		s.cut.mu.Unlock()
		http.Redirect(w, r, "/operator/content#maps", http.StatusSeeOther)
		return
	}
	f := mapForm{Name: clip(r.FormValue("name"), 60), Where: r.FormValue("where")}
	f.Km, _ = strconv.Atoi(r.FormValue("km"))
	f.Detail, _ = strconv.Atoi(r.FormValue("detail"))
	show := func(err error) {
		if err != nil {
			f.Error = err.Error()
		}
		d := s.contentData(r)
		d["Map"], d["Q"], d["Lang"] = f, "", ""
		s.render(w, r, 200, "content", "Library content", "operator", d)
	}
	at := point(f.Where, "")
	switch {
	case !onEarth(at):
		show(errors.New("give the middle of the area as latitude and longitude, such as 38.573, -109.550"))
		return
	case fileName(f.Name) == "outpost" && f.Name != "outpost":
		show(errors.New("give the map a name"))
		return
	case f.Km < 1 || f.Km > 1000 || f.Detail < 8 || f.Detail > 15:
		show(errors.New("choose a size and level of detail"))
		return
	}
	if s.cut.view().State == "downloading" {
		show(errors.New("another map is still being downloaded"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	c, date, err := mapSource(ctx)
	var plan *tiles.Plan
	if err == nil {
		plan, err = c.Plan(ctx, tiles.Around(at.Lat, at.Lon, float64(f.Km)), f.Detail)
	}
	if err == nil {
		f.Bytes = plan.Bytes
		if free, ok := content.Free(s.opt.LibraryDir); ok && free < 2*f.Bytes+keepFree {
			err = errors.New("there is not enough space for this map")
		}
	}
	if err != nil {
		show(err)
		return
	}
	if r.FormValue("do") != "download" {
		f.Ready = true
		show(nil)
		return
	}
	go s.saveMap(c, plan, f.Name, date)
	time.Sleep(100 * time.Millisecond) // so the next page already shows it
	http.Redirect(w, r, "/operator/content#maps", http.StatusSeeOther)
}

func (s *Server) saveMap(c *tiles.Cutter, p *tiles.Plan, name, date string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.cut.mu.Lock()
	if s.cut.state == "downloading" {
		s.cut.mu.Unlock()
		return
	}
	s.cut.name, s.cut.state, s.cut.err, s.cut.got, s.cut.total, s.cut.cancel = name, "downloading", "", 0, p.Bytes, cancel
	s.cut.mu.Unlock()
	rel := "Maps/" + fileName(name) + ".pmtiles"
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
		if err := s.lib.Record(rel, library.SourceInfo{Title: name, Origin: "https://www.openstreetmap.org", Retrieved: date, License: "ODbL, © OpenStreetMap contributors", SHA256: sum, Download: c.URL}); err != nil {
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
