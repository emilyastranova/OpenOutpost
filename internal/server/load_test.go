package server

import "testing"

func TestLoad(t *testing.T) {
	x := start(t)
	x.s.opt.Version = "9.8.7"
	guest, tech, lib := x.visitor(), x.with("Tek", "technician"), x.with("Lib", "librarian")
	has(t, guest.get("/library"), "OpenOutpost 9.8.7</p>") // everyone sees the version
	for _, y := range []*site{guest, lib} {
		if r, page := y.do("GET", "/operator/load", "", ""); r.StatusCode != 403 {
			t.Error("not theirs to see:", r.StatusCode, page)
		}
	}
	hasNot(t, lib.get("/operator"), "/operator/load")
	has(t, tech.get("/operator"), `href="/operator/load"`)
	has(t, tech.get("/operator/load"), "<h1>Load", "It runs OpenOutpost 9.8.7", "Processor", "Memory", "Network", "data-load", "load.js")
}
