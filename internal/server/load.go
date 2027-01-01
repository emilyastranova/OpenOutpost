package server

import (
	"net/http"
	"runtime"
)

// loadPage shows how busy the computer is. A script asks for it again every few
// seconds, and puts in the new numbers.
func (s *Server) loadPage(w http.ResponseWriter, r *http.Request) {
	if s.DemoEvery() != "" {
		s.notFound(w, r)
		return
	}
	s.render(w, r, 200, "load", "Load", "operator", map[string]any{"Now": s.meter.Now(), "Cores": runtime.NumCPU()})
}
