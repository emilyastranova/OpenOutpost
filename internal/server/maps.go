package server

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/clean"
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
	for _, k := range RouteKinds {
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
	Base    string     `json:"base,omitempty"` // where the tiles are, if not in the library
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
			[4]float64{i.Box.West, i.Box.South, i.Box.East, i.Box.North}, clean.HTML(i.Credit, nil).Text, d.Prov.Retrieved, ""})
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

func (s *Server) mapsPage(w http.ResponseWriter, r *http.Request) {
	d := draft{}
	if root := r.URL.Query().Get("edit"); root != "" { // to change it with the map in view
		for _, p := range s.places() {
			if a := s.accessTo(r, p.ID); rootOf(p.Record) == root && a != nil && a.May() {
				d = draft{Title: p.Title, Body: p.Body, Category: p.Category, Lat: p.Lat(), Lon: p.Lon(), Line: p.Line, Replaces: root, Images: p.Images, Access: a}
			}
		}
	}
	s.showMaps(w, r, 200, d)
}

func (s *Server) showMaps(w http.ResponseWriter, r *http.Request, status int, d draft) {
	list := s.maps()
	b, _ := json.Marshal(list)
	if d.Lat == "" {
		d.Lat, d.Lon = r.URL.Query().Get("lat"), r.URL.Query().Get("lon")
	}
	s.render(w, r, status, "maps", "Map", "maps", map[string]any{"Maps": list, "JSON": string(b), "Places": s.hides(r).posts(s.places()), "Kinds": PlaceKinds, "Routes": RouteKinds, "Draft": d})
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
	sendTile(w, b, m.Gzipped())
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
	d.Lat, d.Lon, d.Line = r.FormValue("lat"), r.FormValue("lon"), r.FormValue("line")
	rec := store.Record{Kind: store.Place, Title: d.Title, Body: d.Body, Author: d.Author, Category: d.Category, Replaces: d.Replaces, Images: d.Images, Geo: point(d.Lat, d.Lon), Line: d.Line, Expires: expiry(r.FormValue("days"))}
	if err == nil {
		rec, err = s.save(w, r, rec)
	}
	if err != nil {
		d.Error = err.Error()
		if d.Replaces != "" {
			d.Access = s.accessTo(r, d.Replaces)
			s.render(w, r, 400, "place", "Change a place", "maps", map[string]any{"Edit": true, "Kinds": PlaceKinds, "Routes": RouteKinds, "Draft": d})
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
	d := map[string]any{"Place": cur, "Revs": revs, "Kinds": PlaceKinds, "Routes": RouteKinds, "Edit": r.URL.Query().Get("edit") != "", "Root": root,
		"Draft": draft{Title: cur.Title, Body: cur.Body, Category: cur.Category, Lat: cur.Lat(), Lon: cur.Lon(), Line: cur.Line, Replaces: root, Images: cur.Images, Access: access}, "Access": access}
	s.render(w, r, 200, "place", cur.Title, "maps", d)
}

func (s *Server) placesGeoJSON(w http.ResponseWriter, r *http.Request) {
	list := []map[string]any{}
	for _, p := range s.hides(r).posts(s.places()) {
		m := p.api()
		delete(m, "html")
		list = append(list, map[string]any{"type": "Feature", "id": p.ID, "geometry": shapeOf(p), "properties": m})
	}
	reply(w, r, 200, map[string]any{"type": "FeatureCollection", "features": list})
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
