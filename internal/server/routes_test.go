package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"mime/multipart"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/store"
	"openoutpost/internal/tiles"
)

func TestLines(t *testing.T) {
	// The example in the description of the format.
	l, err := readLine("_p~iF~ps|U_ulLnnqC_mqNvxq`@")
	if err != nil || len(l) != 1 || len(l[0]) != 3 || l[0][0] != (store.Geo{Lat: 38.5, Lon: -120.2}) || l[0][2] != (store.Geo{Lat: 43.252, Lon: -126.453}) {
		t.Fatal(l, err)
	}
	two := [][]store.Geo{l[0], {{Lat: -1.00001, Lon: 179.99999}, {Lat: 0, Lon: -180}}}
	back, err := readLine(writeLine(two))
	if err != nil || len(back) != 2 || back[1][0] != two[1][0] || back[1][1] != two[1][1] {
		t.Error(back, err)
	}
	for _, bad := range []string{"", "_p~iF~ps|U", "_p~iF", "~~~~~~~~~~~~~~~~~~~~", "<script>", "_p~iF~ps|U_ulLnnqC é", strings.Repeat("_", 50)} {
		if _, err := readLine(bad); err == nil {
			t.Errorf("%q was read as a line", bad)
		}
	}
	if fairLine(strings.Repeat("_p~iF~ps|U_ulLnnqC ", 9000)) {
		t.Error("no limit on the length")
	}
	// A long track keeps its ends and its length, with far fewer points.
	var long []store.Geo
	for i := range 30000 {
		a := float64(i) / 30000 * 2 * math.Pi
		long = append(long, store.Geo{Lat: 38 + .1*math.Sin(a) + .0002*math.Sin(40*a), Lon: -109 + .1*math.Cos(a)})
	}
	was := kmLong([][]store.Geo{long})
	short := thin([][]store.Geo{long}, mostPoints)
	if n := points(short); n > mostPoints || n < 100 || short[0][0] != long[0] || short[0][len(short[0])-1] != long[len(long)-1] {
		t.Error("points:", n)
	}
	if now := kmLong(short); math.Abs(now-was) > was/50 {
		t.Error("length:", was, now)
	}
}

func upload(x *site, path, field, name, data string) string {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	f, _ := w.CreateFormFile(field, name)
	f.Write([]byte(data))
	w.Close()
	_, page := x.do("POST", path, w.FormDataContentType(), b.String())
	return page
}

func TestRoutes(t *testing.T) {
	x := start(t).named("Cedar")
	line := writeLine([][]store.Geo{{{Lat: 38.5, Lon: -109.5}, {Lat: 38.6, Lon: -109.5}}})
	if code, page := x.form("/maps/places", "title", "Bad", "line", "nonsense"); code != 400 {
		t.Error("accepted a line that is not one", code, page)
	}
	_, page := x.form("/maps/places", "title", "Rim path", "category", "walk", "line", line, "body", "No water")
	l := x.s.places()
	if len(l) != 1 || l[0].Line != line || l[0].Lat() != "38.50000" || l[0].Label != "On foot" {
		t.Fatalf("%+v", l)
	}
	code, root := secret(t, page), l[0].ID
	has(t, x.get("/maps/place/"+root), "6.9 miles", "/maps#show="+root)
	has(t, x.get("/maps"), `data-line="`, "6.9 miles", `data-units="mi"`)
	has(t, x.get("/export?what=places&format=txt"), "6.9 miles (11 km)")
	has(t, x.get("/api/v1/places"), `"LineString"`, `[-109.5,38.5]`)
	gpx := x.get("/maps/gpx/" + root)
	has(t, gpx, "<trk><name>Rim path</name>", `<trkpt lat="38.60000" lon="-109.50000"/>`)

	// A new line for the same route is a change that its history shows.
	next := writeLine([][]store.Geo{{{Lat: 38.5, Lon: -109.5}, {Lat: 38.5, Lon: -109.4}}})
	if st, _ := x.form("/maps/places", "code", code, "title", "Rim path", "category", "walk", "line", next, "body", "No water", "replaces", root); st >= 400 {
		t.Fatal("not changed:", st)
	}
	if l = x.s.places(); len(l) != 1 || l[0].Line != next {
		t.Errorf("%+v", l)
	}
	has(t, x.get("/history/"+root), "Its line was changed")

	// Steward's choice for everyone, and somebody's own.
	x.s.update(func(c *Config) error { c.Kilometres = true; return nil })
	has(t, x.get("/maps"), "8.7 km", `data-units="km"`)

	// Another outpost gets it whole.
	y := start(t).named("Birch")
	y.trust(x)
	y.drop(x.parcel(""))
	if l := y.s.places(); len(l) != 1 || l[0].Line != next || l[0].Category != "walk" {
		t.Errorf("%+v", l)
	}

	// GPX comes back in as it went out, and only once.
	z := start(t)
	z.login()
	has(t, upload(z, "/operator/places", "gpx", "a.gpx", gpx), "1 added, 0 left out")
	has(t, upload(z, "/operator/places", "gpx", "a.gpx", gpx), "0 added, 0 left out")
	if l := z.s.places(); len(l) != 1 || l[0].Line != line || l[0].Category != "walk" {
		t.Errorf("%+v", l)
	}
	has(t, upload(z, "/operator/places", "gpx", "b.gpx", `<gpx><rte><name>River</name><type>Kayaking</type><rtept lat="1" lon="1"/><rtept lat="1.1" lon="1"/></rte><trk><name>Dot</name><trkseg><trkpt lat="1" lon="1"/></trkseg></trk></gpx>`), "1 added, 1 left out")
	has(t, z.get("/maps"), "By boat")

	// Scripts can send one too.
	b, _ := json.Marshal(map[string]string{"kind": "place", "title": "API way", "line": line, "category": "bike"})
	if r, body := z.do("POST", "/api/v1/posts", "application/json", string(b)); r.StatusCode >= 300 {
		t.Error(r.Status, body)
	}
	has(t, z.get("/maps"), "API way", "By bike")
}

// planet writes a map where every tile is the same.
func planet(t *testing.T, file string) string {
	t.Helper()
	pack := func(s string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		z.Write([]byte(s))
		z.Close()
		return b.Bytes()
	}
	tile, meta := pack("tile"), pack(`{"attribution":"Test"}`)
	var dir []byte
	for _, v := range []uint64{1, 0, 80000, uint64(len(tile)), 1} {
		dir = binary.AppendUvarint(dir, v)
	}
	root := pack(string(dir))
	b := []byte("PMTiles\x03")
	at := uint64(127)
	num := func(n int) {
		b = binary.LittleEndian.AppendUint64(b, at)
		b = binary.LittleEndian.AppendUint64(b, uint64(n))
		at += uint64(n)
	}
	num(len(root))
	num(len(meta))
	num(0)
	num(len(tile))
	for range 3 {
		b = binary.LittleEndian.AppendUint64(b, 1)
	}
	b = append(b, 1, 2, 2, 1, 0, 8)
	for _, v := range []int32{-1800000000, -850000000, 1800000000, 850000000} {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	b = append(b, 4)
	b = append(b, make([]byte, 8)...)
	b = append(append(append(b, root...), meta...), tile...)
	os.MkdirAll(filepath.Dir(file), 0o755)
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestMapChooser(t *testing.T) {
	oldFind, oldSource := findPlace, mapSource
	defer func() { findPlace, mapSource = oldFind, oldSource }()
	online := false
	m, err := tiles.Open(planet(t, filepath.Join(t.TempDir(), "world.pmtiles")))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	mapSource = func(context.Context) (*tiles.Cutter, string, error) {
		if !online {
			return nil, "", tiles.ErrOffline
		}
		return m.Cutter(), "2026-12-01", nil
	}
	asked := ""
	findPlace = func(_ context.Context, q, _ string) ([]spot, error) {
		if !online {
			return nil, errors.New("searching needs the Internet")
		}
		asked = q
		return []spot{{"Moab", "Moab, Grand County, Utah", [4]float64{-109.6, 38.5, -109.5, 38.6}}}, nil
	}
	x := start(t)
	if st, _ := x.do("GET", "/operator/content/map/find?q=moab", "", ""); st.StatusCode < 300 {
		t.Error("strangers can search the Internet through the outpost:", st.Status)
	}
	if st, _ := x.do("GET", "/operator/content/world/v/0/0/0", "", ""); st.StatusCode == 200 {
		t.Error("strangers can read the world map through the outpost")
	}
	x.login()
	has(t, x.get("/operator/content"), "Get a map")
	has(t, x.get("/operator/content/map"), "data-cut", "Every house and footpath", "25 miles")

	// Without Internet nothing breaks, and it says why.
	if st, page := x.form("/operator/content/map", "do", "find", "where", "Moab"); st != 400 || !strings.Contains(page, "searching needs the Internet") {
		t.Error(st, page)
	}
	if st, page := x.form("/operator/content/map", "do", "check", "where", "38.57, -109.55"); st != 400 {
		t.Error(st, page)
	}
	online = true
	_, page := x.form("/operator/content/map", "do", "find", "where", "Moab")
	has(t, page, "Moab, Grand County, Utah", `value="-109.60000,38.50000,-109.50000,38.60000"`)
	if asked != "Moab" {
		t.Error(asked)
	}
	if st, b := x.do("GET", "/operator/content/world/v/3/1/2", "", ""); st.StatusCode != 200 || b != "tile" {
		t.Errorf("%s %q", st.Status, b)
	}
	if st, _ := x.do("GET", "/operator/content/world/v/3/9/2", "", ""); st.StatusCode != 204 {
		t.Error("a tile off the map:", st.Status)
	}
	has(t, x.get("/operator/content/map/size?area="+url.QueryEscape("-109.6,38.5,-109.5,38.6")), `"bytes"`)
	for _, bad := range []string{"1,2,3", "5,5,1,1", "NaN,1,2,3", "-999,0,0,1"} {
		if st, _ := x.do("GET", "/operator/content/map/size?area="+url.QueryEscape(bad), "", ""); st.StatusCode != 400 {
			t.Error(bad, st.Status)
		}
	}
	wait := func(name string) {
		t.Helper()
		for range 100 {
			if v := x.s.cut.view(); v.Name == name && v.State == "done" {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%+v", x.s.cut.view())
	}
	x.form("/operator/content/map", "do", "download", "name", "Moab", "area", "-111,37,-108,40", "detail", "8")
	wait("Moab")
	if l := x.s.maps(); len(l) != 1 || l[0].Title != "Moab" || l[0].Date != "2026-12-01" {
		t.Fatalf("%+v", l)
	}

	// After the outage, a smaller map comes out of the one that is here.
	online = false
	cut := []string{"do", "download", "from", "Maps/Moab.pmtiles", "area", "-110,38,-109,39", "detail", "8", "name"}
	if st, page := x.form("/operator/content/map", append(cut, "Moab")...); st != 400 || !strings.Contains(page, "a map with this name already") {
		t.Error("the larger map could be lost:", st)
	}
	x.form("/operator/content/map", append(cut, "Canyon")...)
	wait("Canyon")
	l := x.s.maps()
	if len(l) != 2 {
		t.Fatalf("%+v", l)
	}
	for _, i := range l {
		if i.Title == "Canyon" && (i.Date != "2026-12-01" || i.Box[0] < -112 || i.Credit != "Test") {
			t.Errorf("%+v", i)
		}
	}
	if st, page := x.form("/operator/content/map", "do", "check", "from", "Maps/Moab.pmtiles", "area", "10,50,11,51"); st != 400 || !strings.Contains(page, "outside the map") {
		t.Error(st)
	}
	has(t, x.get("/operator/content/map?again=Maps/Moab.pmtiles"), `value="Moab"`)
	has(t, x.get("/maps"), "Canyon")
}
