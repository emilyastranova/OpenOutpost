package server

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/carry"
	"openoutpost/internal/library"
	"openoutpost/internal/store"
)

// mentions finds the people that a text means. "ann" is someone at the outpost
// the text was written at, which has this key or is this one if it is empty.
// "ann@cedar-hollow" is someone at the outpost of that name. The time is when
// it was written, since usernames can later belong to someone else.
func (s *Server) mentions(key string, at int64) library.Finder {
	if at == 0 {
		at = time.Now().Unix()
	}
	return func(handle string) string {
		who, place, far := strings.Cut(handle, "@")
		if !accounts.IsUsername(who) {
			return ""
		}
		home := key
		if far {
			var ok bool
			if home, ok = s.outpostCalled(place, key); !ok {
				return ""
			}
		}
		if home == "" || home == s.net.id.Key {
			if a := s.acc.Author(who, at); a == nil || a.Suspended {
				return ""
			}
			return "/people/" + who
		}
		if _, ok := s.net.person(home, who, at); !ok || s.net.get(home).Trust == blocked {
			return ""
		}
		return "/people/" + who + "@" + carry.Code(home)
	}
}

// outpostCalled finds the outpost that is meant by the last part of a handle. If more
// than one has the name, it is the one where the text is from, or none.
func (s *Server) outpostCalled(name, from string) (key string, ok bool) {
	own := s.net.id.Key
	if from == "" {
		from = own
	}
	var found, long []string
	exact := ""
	try := func(key, handle, called string) {
		switch end := "-" + strings.ToLower(short(key)); name {
		case handle + end:
			exact = key
		case handle:
			found = append(found, key)
		case slug(called): // it was called that before it had a short name
			long = append(long, key)
		case slug(called) + end:
			exact = key
		}
	}
	c := s.config()
	try(own, c.handle(), c.Name)
	s.net.mu.Lock()
	defer s.net.mu.Unlock()
	for _, n := range s.net.Outposts {
		if n.Key != "" {
			try(n.Key, n.handle(), n.Name)
		}
	}
	if len(found) == 0 {
		found = long
	}
	switch {
	case exact != "":
		return exact, true
	case len(found) == 1:
		return found[0], true
	case slices.Contains(found, from):
		return from, true
	}
	return "", false
}

var toSomeone = regexp.MustCompile(`<a href="/people/([a-z0-9._-]+)"[^>]*>@`)

// mentionedIn lists the usernames here that a finished text mentions.
func mentionedIn(html string) (out []string) {
	for _, m := range toSomeone.FindAllStringSubmatch(html, -1) {
		out = append(out, m[1])
	}
	return
}

type known struct {
	Handle  string `json:"handle"` // what to type after the @
	Name    string `json:"name"`
	URL     string `json:"url"`
	Picture string `json:"picture,omitempty"`
}

const knownMost = 300

// apiPeople lists people to mention: those who wrote something that is public
// here, latest first. Whoever has an account but wrote nothing is not listed.
// With q it only looks for that username, which anyone can do with its page.
func (s *Server) apiPeople(w http.ResponseWriter, r *http.Request) {
	out := []known{}
	if q := strings.ToLower(r.FormValue("q")); q != "" {
		if a := s.acc.ByName(q); a != nil && a.Username == q && !a.Suspended {
			out = append(out, known{a.Username, a.Shown(), "/people/" + a.Username, faceURL(a)})
		}
		reply(w, r, 200, map[string]any{"people": out})
		return
	}
	type writer struct{ key, user string }
	last := map[writer]store.Item{}
	when := func(i store.Item) int64 { return max(i.Time, i.Edited) }
	for _, i := range s.db.List(func(i store.Item) bool {
		return i.User != "" && !i.Hidden && !i.Expired() && i.Kind != store.Bulletin
	}) {
		k := writer{user: i.User}
		if i.From != nil {
			k.key = i.From.Key
		}
		if old, ok := last[k]; !ok || when(old) < when(i) {
			last[k] = i
		}
	}
	list := make([]store.Item, 0, len(last))
	for _, i := range last {
		list = append(list, i)
	}
	slices.SortFunc(list, func(a, b store.Item) int {
		if d := when(b) - when(a); d != 0 {
			return int(d)
		}
		return strings.Compare(a.User, b.User)
	})
	h := s.hides(r)
	for _, i := range list {
		if len(out) == knownMost {
			break
		}
		if i.From == nil {
			if a := s.acc.Author(i.User, i.Time); a != nil && !a.Suspended {
				out = append(out, known{a.Username, a.Shown(), "/people/" + a.Username, faceURL(a)})
			}
			continue
		}
		p := s.present(i)
		who, ok := s.net.person(i.From.Key, i.User, i.Time)
		if !ok || h.from(p.Prov) || s.net.get(i.From.Key).Trust == blocked {
			continue
		}
		name := who.Name
		if name == "" {
			name = who.Username
		}
		out = append(out, known{p.Prov.Handle, name, "/people/" + p.Person, p.Face})
	}
	reply(w, r, 200, map[string]any{"people": out})
}
