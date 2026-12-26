package server

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	liveHeader = "X-Live"  // a script asks, to bring an open page up to date
	livePulse  = "X-Pulse" // set on requests here, never believed from outside
)

var began = time.Now().UnixMilli()

// pulse changes whenever something that pages show may have changed. Open pages
// ask for it often, so it takes no work to find.
func (s *Server) pulse() string {
	return strconv.FormatInt(began+s.beats.Load(), 36) + "." + strconv.FormatInt(s.db.Seq(), 36)
}

// changed notes that a form or an app sent something. What only concerns the
// person who sent it does not count.
func (s *Server) changed(r *http.Request) {
	p := r.URL.Path
	for _, x := range []string{"/view", "/account", "/operator/login", "/operator/logout", "/operator/view", "/unconfirmed", "/api/v1/preview", "/api/v1/images"} {
		if p == x || strings.HasPrefix(p, x+"/") && p != "/account/picture" {
			return
		}
	}
	s.beats.Add(1)
}
