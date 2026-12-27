package server

import (
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/store"
)

// A trail or route is a place with a line. The place is where it starts, which
// is what outposts from before there were lines show of it.

// RouteKinds are the kinds of lines on the map.
var RouteKinds = []struct{ ID, Name, Letter string }{
	{"walk", "On foot", "~"}, {"bike", "By bike", "~"}, {"horse", "By horse", "~"}, {"drive", "By vehicle", "~"}, {"boat", "By boat", "~"}, {"closed", "Closed or blocked", "X"},
}

func isRouteKind(id string) bool {
	for _, k := range RouteKinds {
		if k.ID == id {
			return true
		}
	}
	return false
}

const (
	mostPoints = 2000  // that are kept of a line
	mostRead   = 200e3 // that are read from a file
	mostLine   = 40 << 10
)

var errLine = errors.New("the line could not be read. Draw it again")

// writeLine packs the parts of a line into text, each as an encoded polyline
// with five decimals, about a metre. Spaces divide the parts.
func writeLine(parts [][]store.Geo) string {
	var b strings.Builder
	num := func(v int64) {
		u := uint64(v) << 1
		if v < 0 {
			u = ^u
		}
		for u >= 0x20 {
			b.WriteByte(byte(u&0x1f|0x20) + 63)
			u >>= 5
		}
		b.WriteByte(byte(u) + 63)
	}
	for i, p := range parts {
		if i > 0 {
			b.WriteByte(' ')
		}
		var lat, lon int64
		for _, g := range p {
			a, o := int64(math.Round(g.Lat*1e5)), int64(math.Round(g.Lon*1e5))
			num(a - lat)
			num(o - lon)
			lat, lon = a, o
		}
	}
	return b.String()
}

// readLine is the opposite. Every part has to have two points or more, on
// earth.
func readLine(t string) ([][]store.Geo, error) {
	var out [][]store.Geo
	for _, f := range strings.Fields(t) {
		var part []store.Geo
		var at [2]int64
		for i := 0; i < len(f); {
			for k := range at {
				var u uint64
				for shift := 0; ; shift += 5 {
					if i >= len(f) || f[i] < 63 || f[i] > 126 || shift > 30 {
						return nil, errLine
					}
					c := uint64(f[i] - 63)
					i++
					u |= c & 0x1f << shift
					if c < 0x20 {
						break
					}
				}
				v := int64(u >> 1)
				if u&1 != 0 {
					v = ^v
				}
				at[k] += v
			}
			g := store.Geo{Lat: float64(at[0]) / 1e5, Lon: float64(at[1]) / 1e5}
			if !onEarth(&g) {
				return nil, errLine
			}
			part = append(part, g)
		}
		if len(part) < 2 {
			return nil, errLine
		}
		out = append(out, part)
	}
	if len(out) == 0 {
		return nil, errLine
	}
	return out, nil
}

func points(parts [][]store.Geo) (n int) {
	for _, p := range parts {
		n += len(p)
	}
	return
}

func kmBetween(a, b store.Geo) float64 {
	const r = math.Pi / 180
	q := math.Pow(math.Sin((b.Lat-a.Lat)*r/2), 2) + math.Cos(a.Lat*r)*math.Cos(b.Lat*r)*math.Pow(math.Sin((b.Lon-a.Lon)*r/2), 2)
	return 12742 * math.Asin(math.Min(1, math.Sqrt(q)))
}

func kmLong(parts [][]store.Geo) (km float64) {
	for _, p := range parts {
		for i := 1; i < len(p); i++ {
			km += kmBetween(p[i-1], p[i])
		}
	}
	return
}

// thin leaves out points that change little, until few enough are left.
func thin(parts [][]store.Geo, most int) [][]store.Geo {
	for metres := 2.0; points(parts) > most; metres *= 1.6 {
		var out [][]store.Geo
		for _, p := range parts {
			if len(p) > 2 || metres < 1000 {
				out = append(out, straighten(p, metres))
			}
		}
		if len(out) == 0 {
			return parts[:1]
		}
		parts = out
	}
	return parts
}

// straighten is the Douglas-Peucker method, without recursion.
func straighten(p []store.Geo, metres float64) []store.Geo {
	if len(p) < 3 {
		return p
	}
	kx := 111320 * math.Cos(p[0].Lat*math.Pi/180)
	off := func(g, a, b store.Geo) float64 {
		x, y, dx, dy := (g.Lon-a.Lon)*kx, (g.Lat-a.Lat)*111320, (b.Lon-a.Lon)*kx, (b.Lat-a.Lat)*111320
		if q := dx*dx + dy*dy; q > 0 {
			u := math.Max(0, math.Min(1, (x*dx+y*dy)/q))
			x, y = x-u*dx, y-u*dy
		}
		return math.Hypot(x, y)
	}
	keep := make([]bool, len(p))
	keep[0], keep[len(p)-1] = true, true
	for todo := [][2]int{{0, len(p) - 1}}; len(todo) > 0; {
		a, b := todo[len(todo)-1][0], todo[len(todo)-1][1]
		todo = todo[:len(todo)-1]
		far, at := metres, -1
		for i := a + 1; i < b; i++ {
			if d := off(p[i], p[a], p[b]); d > far {
				far, at = d, i
			}
		}
		if at > 0 {
			keep[at] = true
			todo = append(todo, [2]int{a, at}, [2]int{at, b})
		}
	}
	var out []store.Geo
	for i, g := range p {
		if keep[i] {
			out = append(out, g)
		}
	}
	return out
}

// tidyLine checks a line that somebody sent, and shortens it if needed.
func tidyLine(t string) (string, *store.Geo, error) {
	if len(t) > 4<<20 {
		return "", nil, errLine
	}
	parts, err := readLine(t)
	if err != nil {
		return "", nil, err
	}
	parts = thin(parts, mostPoints)
	start := parts[0][0]
	return writeLine(parts), &start, nil
}

// fairLine checks a line from another outpost.
func fairLine(t string) bool {
	if t == "" {
		return true
	}
	if len(t) > mostLine {
		return false
	}
	_, err := readLine(t)
	return err == nil
}

// --- For templates ----------------------------------------------------------

func (p post) IsRoute() bool { return p.Line != "" }

// Km is the length of a route, for scripts.
func (p post) Km() string {
	parts, _ := readLine(p.Line)
	return strconv.FormatFloat(kmLong(parts), 'f', 3, 64)
}

func (p post) length(unit float64) string {
	parts, _ := readLine(p.Line)
	v := kmLong(parts) / unit
	if v < 10 {
		return strconv.FormatFloat(v, 'f', 1, 64)
	}
	return strconv.FormatFloat(v, 'f', 0, 64)
}
func (p post) InKm() string    { return p.length(1) }
func (p post) InMiles() string { return p.length(1.609344) }

// metric reports whether someone sees kilometres instead of miles. Everyone
// can choose, and stewards choose what counts for those who did not.
func (s *Server) metric(r *http.Request) bool {
	if c, err := r.Cookie("units"); err == nil && (c.Value == "km" || c.Value == "mi") {
		return c.Value == "km"
	}
	return s.config().Kilometres
}

// --- GPX -------------------------------------------------------------------

func gpxHead(name string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<gpx version="1.1" creator="OpenOutpost" xmlns="http://www.topografix.com/GPX/1/1">` + "\n<metadata><name>" + clean.Escape(name) + "</name><time>" + time.Now().UTC().Format(time.RFC3339) + "</time></metadata>\n"
}

// writeGPX adds places as waypoints, and then routes as tracks, which is the
// order the format asks for.
func writeGPX(b *strings.Builder, list []post) {
	about := func(p post) string {
		return clean.Escape(strings.TrimSpace(p.Text() + "\n[" + provenanceLine(p.Prov) + "]"))
	}
	for _, p := range list {
		if !p.IsRoute() {
			fmt.Fprintf(b, "<wpt lat=\"%s\" lon=\"%s\"><time>%s</time><name>%s</name><desc>%s</desc><type>%s</type></wpt>\n", p.Lat(), p.Lon(),
				time.Unix(p.Time, 0).UTC().Format(time.RFC3339), clean.Escape(p.Title), about(p), clean.Escape(p.Label))
		}
	}
	for _, p := range list {
		if !p.IsRoute() {
			continue
		}
		fmt.Fprintf(b, "<trk><name>%s</name><desc>%s</desc><type>%s</type>", clean.Escape(p.Title), about(p), clean.Escape(p.Label))
		parts, _ := readLine(p.Line)
		for _, part := range parts {
			b.WriteString("<trkseg>")
			for _, g := range part {
				fmt.Fprintf(b, `<trkpt lat="%.5f" lon="%.5f"/>`, g.Lat, g.Lon)
			}
			b.WriteString("</trkseg>")
		}
		b.WriteString("</trk>\n")
	}
	b.WriteString("</gpx>\n")
}

func sendGPX(w http.ResponseWriter, r *http.Request, name, file string, list []post) {
	var b strings.Builder
	b.WriteString(gpxHead(name))
	writeGPX(&b, list)
	w.Header().Set("Content-Type", "application/gpx+xml")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName(file)+".gpx"))
	send(w, r, 200, []byte(b.String()))
}

func (s *Server) placesGPX(w http.ResponseWriter, r *http.Request) {
	name := s.config().Name
	sendGPX(w, r, name, name+" places", s.hides(r).posts(s.places()))
}

// placeGPX is one place or route.
func (s *Server) placeGPX(w http.ResponseWriter, r *http.Request) {
	for _, p := range s.hides(r).posts(s.places()) {
		if rootOf(p.Record) == r.PathValue("id") {
			sendGPX(w, r, p.Title, p.Title, []post{p})
			return
		}
	}
	s.notFound(w, r)
}

type gpxPoint struct {
	Lat  float64 `xml:"lat,attr"`
	Lon  float64 `xml:"lon,attr"`
	Name string  `xml:"name"`
	Desc string  `xml:"desc"`
	Type string  `xml:"type"`
}

type gpxFile struct {
	Points []gpxPoint `xml:"wpt"`
	Tracks []struct {
		Name string `xml:"name"`
		Desc string `xml:"desc"`
		Type string `xml:"type"`
		Segs []struct {
			Points []gpxPoint `xml:"trkpt"`
		} `xml:"trkseg"`
	} `xml:"trk"`
	Routes []struct {
		Name   string     `xml:"name"`
		Desc   string     `xml:"desc"`
		Type   string     `xml:"type"`
		Points []gpxPoint `xml:"rtept"`
	} `xml:"rte"`
}

// records turns a file into what can be added to the map, places first.
func (g gpxFile) records() (out []store.Record, bad int) {
	named := func(n, other string) string {
		if n = clip(strings.TrimSpace(n), 140); n == "" {
			return other
		}
		return n
	}
	for _, p := range g.Points {
		kind := "other"
		for _, k := range PlaceKinds {
			if strings.EqualFold(k.Name, p.Type) || strings.EqualFold(k.ID, p.Type) {
				kind = k.ID
			}
		}
		out = append(out, store.Record{Title: named(p.Name, "Waypoint"), Body: p.Desc, Category: kind, Geo: &store.Geo{Lat: p.Lat, Lon: p.Lon}})
	}
	line := func(name, desc, kind string, segs [][]gpxPoint) {
		var parts [][]store.Geo
		n := 0
		for _, l := range segs {
			var part []store.Geo
			for _, p := range l {
				if g := (store.Geo{Lat: p.Lat, Lon: p.Lon}); onEarth(&g) && (len(part) == 0 || part[len(part)-1] != g) {
					part = append(part, g)
				}
			}
			if n += len(part); len(part) > 1 && n < mostRead {
				parts = append(parts, part)
			}
		}
		if len(parts) == 0 {
			bad++
			return
		}
		out = append(out, store.Record{Title: named(name, "Track"), Body: desc, Category: routeKind(kind), Line: writeLine(thin(parts, mostPoints))})
	}
	for _, t := range g.Tracks {
		var segs [][]gpxPoint
		for _, x := range t.Segs {
			segs = append(segs, x.Points)
		}
		line(t.Name, t.Desc, t.Type, segs)
	}
	for _, t := range g.Routes {
		line(t.Name, t.Desc, t.Type, [][]gpxPoint{t.Points})
	}
	return
}

// routeKind understands the words that other apps use for a kind of track.
func routeKind(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	for _, k := range RouteKinds {
		if t == k.ID || t == strings.ToLower(k.Name) {
			return k.ID
		}
	}
	for _, x := range [][2]string{{"cycl", "bike"}, {"bik", "bike"}, {"hors", "horse"}, {"rid", "horse"}, {"driv", "drive"}, {"car", "drive"}, {"motor", "drive"}, {"boat", "boat"}, {"kayak", "boat"}, {"canoe", "boat"}, {"paddl", "boat"}} {
		if strings.Contains(t, x[0]) {
			return x[1]
		}
	}
	return "walk"
}

// placesImport adds waypoints, tracks and routes from a GPX file, as GPS units
// and map apps save them.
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
	var g gpxFile
	if err := xml.NewDecoder(f).Decode(&g); err != nil {
		fail("It is not a GPX file, or it is damaged.")
		return
	}
	key := func(r store.Record) string {
		if r.Line != "" {
			return r.Title + r.Line
		}
		return r.Title + coord(r.Geo, false) + coord(r.Geo, true)
	}
	have := map[string]bool{}
	for _, p := range s.places() {
		have[key(p.Record)] = true
	}
	list, left := g.records()
	added := 0
	for _, x := range list {
		if have[key(x)] {
			continue
		}
		if added == 1000 {
			left++
			continue
		}
		x.Kind, x.Author = store.Place, s.config().Name
		if _, err := s.contribute(x); err != nil {
			left++
			continue
		}
		added++
	}
	s.message(w, r, 200, "Places added", fmt.Sprintf("%d added, %d left out.", added, left))
}

// shapeOf is a place or route as GeoJSON.
func shapeOf(p post) map[string]any {
	parts, _ := readLine(p.Line)
	if len(parts) == 0 {
		return map[string]any{"type": "Point", "coordinates": []float64{p.Geo.Lon, p.Geo.Lat}}
	}
	lines := make([][][2]float64, len(parts))
	for i, l := range parts {
		for _, g := range l {
			lines[i] = append(lines[i], [2]float64{g.Lon, g.Lat})
		}
	}
	if len(lines) == 1 {
		return map[string]any{"type": "LineString", "coordinates": lines[0]}
	}
	return map[string]any{"type": "MultiLineString", "coordinates": lines}
}
