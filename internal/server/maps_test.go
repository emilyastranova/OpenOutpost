package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"strings"
	"testing"
)

func TestPlaces(t *testing.T) {
	x := start(t)
	if code, page := x.form("/maps/places", "title", "Nowhere", "lat", "91", "lon", "0"); code != 400 || !strings.Contains(page, "Not saved") {
		t.Error("accepted a place off the earth", code)
	}
	_, page := x.form("/maps/places", "title", "Well <b>", "category", "water", "lat", "38.5750, -109.5520", "body", "Hand pump")
	l := x.s.places()
	if len(l) != 1 || l[0].Geo.Lat != 38.575 || l[0].Geo.Lon != -109.552 {
		t.Fatalf("%+v", l)
	}
	code := secret(t, page)
	if st, _ := x.form("/maps/places", "title", "Tampered", "lat", "1", "lon", "1", "replaces", l[0].ID); st != 400 {
		t.Error("a place was changed without its code:", st)
	}
	x.form("/maps/places", "code", code, "title", "Well, closed", "category", "closed", "lat", "38.5750", "lon", "-109.5520", "replaces", l[0].ID, "days", "7")
	page = x.get("/maps/place/" + l[0].ID)
	has(t, page, "Well, closed", "Earlier versions", "Well &lt;b&gt;", "Until")
	if n := len(x.s.places()); n != 1 {
		t.Error("places:", n)
	}
	has(t, x.get("/maps/places.gpx"), `lat="38.57500"`, "<name>Well, closed</name>")
	has(t, x.get("/api/v1/places"), `"FeatureCollection"`, `-109.552`)
	has(t, x.get("/api/v1/packs"), `"places"`)
	has(t, x.get("/search?q=well"), "/maps/place/")
	has(t, x.get("/export?what=places&format=txt"), "38.57500, -109.55200")

	x.login()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	f, _ := w.CreateFormFile("gpx", "points.gpx")
	f.Write([]byte(`<gpx><wpt lat="38.575" lon="-109.552"><name>Well, closed</name></wpt><wpt lat="38.6" lon="-109.5"><name>Camp</name><type>shelter</type></wpt><wpt lat="99" lon="1"><name>Bad</name></wpt></gpx>`))
	w.Close()
	_, page = x.do("POST", "/operator/places", w.FormDataContentType(), b.String())
	has(t, page, "1 added, 1 left out")

	var g struct{ Features []json.RawMessage }
	json.Unmarshal([]byte(x.get("/api/v1/places")), &g)
	if len(g.Features) != 2 {
		t.Error(len(g.Features))
	}
}

// The app keeps the menu's pages and reads the names of archives and shelves
// from the library page.
func TestOfflineShell(t *testing.T) {
	x := start(t)
	has(t, x.get("/offline"), "data-saved", "data-find", "data-in-range", "Choose what to keep")
	has(t, x.get("/library"), `href="/shelf/pages" data-shelf`, `<nav aria-label="Main"`)
	has(t, x.get("/shelf/pages"), `<li class="item"><a href="/library/`)
}
