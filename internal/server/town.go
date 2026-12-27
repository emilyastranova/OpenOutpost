package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"openoutpost/internal/carry"
	"openoutpost/internal/certs"
)

// Outposts of a town can share one certificate, so that people accept it once.
// See certs/town.go for how. Here is how they agree on it: with a signed note
// that travels in their parcels, or as a file for whoever is in a hurry. No
// secret key is ever in it.

// townNote is what one outpost says to the others about it.
type townNote struct {
	Outpost string `json:"outpost"`
	Stamp   int64  `json:"stamp"` // in milliseconds

	// From the outpost that looks after a town's certificate.
	Name  string            `json:"name,omitempty"`
	Root  []byte            `json:"root,omitempty"`
	Links map[string][]byte `json:"links,omitempty"` // what it says about others, by their key

	// From an outpost that wants a share: its own certificate, and the
	// fingerprint of the one it chose. A file may leave that open.
	Cert []byte `json:"cert,omitempty"`
	Want string `json:"want,omitempty"`
}

type townState struct {
	Name    string        `json:"name,omitempty"` // of the one made here
	Join    *townOffer    `json:"join,omitempty"` // the one chosen, which may still have to answer
	Offers  []*townOffer  `json:"offers,omitempty"`
	Members []*townMember `json:"members,omitempty"`
}

type townOffer struct {
	Key     string `json:"key"`
	Outpost string `json:"outpost"`
	Name    string `json:"name"`
	Root    []byte `json:"root"`
	Stamp   int64  `json:"stamp"`
	No      bool   `json:"no,omitempty"` // not interested
}

func (o townOffer) Code() string  { return carry.Code(o.Key) }
func (o townOffer) Print() string { return certs.Fingerprint(o.Root) }

type townMember struct {
	Key     string   `json:"key"`
	Outpost string   `json:"outpost"`
	Stamp   int64    `json:"stamp"`
	Cert    []byte   `json:"cert,omitempty"` // what Link was made for
	Names   []string `json:"names,omitempty"`
	Link    []byte   `json:"link,omitempty"`
	// A request that someone here has to look at.
	Ask      []byte   `json:"ask,omitempty"`
	AskNames []string `json:"ask_names,omitempty"`
	Down     []byte   `json:"down,omitempty"` // the last one turned down
}

func (m townMember) Code() string { return carry.Code(m.Key) }

const (
	mostOffers  = 50
	mostMembers = 300
)

// townNote says what others need to know, or nil if that is nothing. In a file
// it always has the outpost's own certificate, so that one trip is enough.
func (s *Server) townNote(forKey string, file bool) *carry.Signed {
	if s.auth == nil {
		return nil
	}
	n := townNote{Outpost: s.config().Name, Stamp: time.Now().UnixMilli()}
	root, made := s.auth.Town()
	s.net.mu.Lock()
	t := &s.net.Town
	if made {
		n.Name, n.Root, n.Links = t.Name, root.Raw, map[string][]byte{}
		for _, m := range t.Members {
			if m.Link != nil && (forKey == "" || forKey == m.Key) {
				n.Links[m.Key] = m.Link
			}
		}
	} else if t.Join != nil && (root == nil || !bytes.Equal(root.Raw, t.Join.Root) || slices.ContainsFunc(s.auth.Outside(), certs.Coverable)) {
		n.Want = certs.Fingerprint(t.Join.Root)
	}
	s.net.mu.Unlock()
	if n.Want != "" || file && !made {
		n.Cert = s.auth.Own()
	}
	if n.Root == nil && n.Cert == nil {
		return nil
	}
	x, err := s.net.id.Sign("town", n)
	if err != nil {
		log.Print("town: ", err)
		return nil
	}
	return &x
}

// takeTown reads another outpost's note. With file set, someone who looks
// after this outpost chose to open it. It says what changed, for them.
func (s *Server) takeTown(x carry.Signed, file bool) (string, error) {
	var n townNote
	if s.auth == nil {
		return "", errors.New("the secure address is turned off here")
	}
	if err := x.Open("town", &n); err != nil {
		return "", errors.New("this file is damaged, or it is not from an outpost")
	}
	if x.Key == s.net.id.Key {
		return "", errors.New("this file is from this outpost. Open it at the other one")
	}
	from := s.net.get(x.Key)
	if from.Trust == blocked {
		return "", errors.New("this outpost is blocked here")
	}
	n.Outpost, n.Name = clip(n.Outpost, 80), clip(n.Name, 60)
	said := "nothing"
	if n.Root != nil {
		if _, err := certs.CheckTown(n.Root); err != nil {
			return "", err
		}
		if n.Name == "" {
			n.Name = n.Outpost
		}
		if file || from.Trust == trusted {
			if s.noteOffer(townOffer{Key: x.Key, Outpost: n.Outpost, Name: n.Name, Root: n.Root, Stamp: n.Stamp}) {
				said = "offer"
			}
		}
	}
	if link := n.Links[s.net.id.Key]; link != nil && n.Root != nil {
		joined, err := s.takeLink(x.Key, n, link, file)
		if file && err != nil {
			return "", err
		}
		if joined {
			said = "joined"
		}
	}
	if n.Cert != nil {
		root, made := s.auth.Town()
		if made && (n.Want == certs.Fingerprint(root.Raw) || file) {
			got, err := s.takeAsk(x.Key, n, file)
			if file && err != nil {
				return "", err
			}
			if got != "" {
				said = got
			}
		} else if file && !made {
			return "", errors.New("this file asks for a share in a town's certificate, and this outpost does not look after one. Start one here first, or open the file where it was started")
		}
	}
	return said, nil
}

func (s *Server) noteOffer(o townOffer) (fresh bool) {
	s.net.mu.Lock()
	t := &s.net.Town
	i := slices.IndexFunc(t.Offers, func(x *townOffer) bool { return x.Key == o.Key })
	same := i >= 0 && (t.Offers[i].Stamp >= o.Stamp || bytes.Equal(t.Offers[i].Root, o.Root) && t.Offers[i].Name == o.Name && t.Offers[i].Outpost == o.Outpost)
	full := i < 0 && len(t.Offers) >= mostOffers
	s.net.mu.Unlock()
	if same || full {
		return false
	}
	s.net.change(func() {
		t.Offers = append(slices.DeleteFunc(t.Offers, func(x *townOffer) bool { return x.Key == o.Key }), &o)
	})
	return true
}

func (s *Server) takeLink(key string, n townNote, link []byte, file bool) (bool, error) {
	s.net.mu.Lock()
	j := s.net.Town.Join
	chosen := j != nil && j.Key == key && bytes.Equal(j.Root, n.Root)
	late := chosen && n.Stamp < j.Stamp
	s.net.mu.Unlock()
	if !file && (!chosen || late) {
		return false, nil
	}
	if err := s.auth.JoinTown(n.Root, link); err != nil {
		return false, err
	}
	s.net.change(func() {
		s.net.Town.Join = &townOffer{Key: key, Outpost: n.Outpost, Name: n.Name, Root: n.Root, Stamp: n.Stamp}
	})
	return true, nil
}

// takeAsk notes that an outpost wants a share. An outpost that has one gets
// its new address covered without anyone's help, as long as the address ends
// with its own code.
func (s *Server) takeAsk(key string, n townNote, file bool) (string, error) {
	c, names, err := certs.Candidate(n.Cert)
	if err != nil {
		return "", err
	}
	s.net.mu.Lock()
	t := &s.net.Town
	m := s.member(key)
	old := m != nil && (m.Stamp > n.Stamp || bytes.Equal(m.Ask, n.Cert))
	has := m != nil && m.Link != nil && bytes.Equal(m.Cert, n.Cert)
	no := m != nil && !file && bytes.Equal(m.Down, n.Cert)
	full := m == nil && len(t.Members) >= mostMembers
	names = s.free(key, names)
	known := false
	if m != nil && m.Link != nil {
		if was, err := certs.Parse(m.Cert); err == nil && certs.SameKey(was, c) {
			known = !slices.ContainsFunc(names, func(x string) bool { return !slices.Contains(m.Names, x) && !hasCode(x, key) })
		}
	}
	s.net.mu.Unlock()
	switch {
	case has:
		return "has", nil
	case no:
		return "", nil
	case old:
		return "asks", nil
	case full:
		return "", errors.New("there are too many outposts in the list")
	}
	s.net.change(func() {
		if m == nil {
			m = &townMember{Key: key}
			t.Members = append(t.Members, m)
		}
		m.Outpost, m.Stamp, m.Ask, m.AskNames = n.Outpost, n.Stamp, n.Cert, names
	})
	if known {
		return "has", s.admit(key)
	}
	return "asks", nil
}

// member finds an outpost with a share, or one that asked. The lock must be
// held.
func (s *Server) member(key string) *townMember {
	for _, m := range s.net.Town.Members {
		if m.Key == key {
			return m
		}
	}
	return nil
}

// free leaves out names that belong to this outpost or to another member. The
// lock must be held.
func (s *Server) free(key string, names []string) (out []string) {
	taken := s.auth.Extra()
	for _, m := range s.net.Town.Members {
		if m.Key != key {
			taken = append(taken, m.Names...)
		}
	}
	base := s.auth.Base()
	for _, n := range names {
		if slices.Contains(base, n) || !slices.ContainsFunc(taken, func(t string) bool {
			return !slices.Contains(base, t) && (n == t || strings.HasSuffix(n, "."+t) || strings.HasSuffix(t, "."+n))
		}) {
			out = append(out, n)
		}
	}
	return
}

// hasCode reports whether a name ends the way an outpost's own address does.
func hasCode(name, key string) bool {
	n, ok := strings.CutSuffix(name, ".local")
	c := strings.ToLower(carry.Code(key))
	return ok && !strings.Contains(n, ".") && (strings.HasSuffix(n, "-"+c[:4]) || strings.HasSuffix(n, "-"+c[:5]))
}

// admit gives an outpost that asked its share.
func (s *Server) admit(key string) error {
	s.net.mu.Lock()
	m := s.member(key)
	if m == nil || m.Ask == nil {
		s.net.mu.Unlock()
		return errors.New("this outpost is not asking any more")
	}
	cert, names := m.Ask, s.free(key, m.AskNames)
	s.net.mu.Unlock()
	link, err := s.auth.Vouch(cert, names)
	if err != nil {
		return err
	}
	s.net.change(func() { m.Cert, m.Names, m.Link, m.Ask, m.AskNames = cert, names, link, nil, nil })
	return nil
}

// townNews counts the outposts that wait for an answer, and says if there is
// an offer to look at.
func (s *Server) townNews() (c int, offer bool) {
	if s.auth == nil {
		return
	}
	root, _ := s.auth.Town()
	s.net.mu.Lock()
	defer s.net.mu.Unlock()
	if root == nil && s.net.Town.Join == nil {
		offer = slices.ContainsFunc(s.net.Town.Offers, func(o *townOffer) bool { return !o.No })
	}
	for _, m := range s.net.Town.Members {
		if m.Ask != nil {
			c++
		}
	}
	return
}

// townName is what people know the shared certificate by, or "".
func (s *Server) townName() string {
	if s.auth == nil {
		return ""
	}
	root, made := s.auth.Town()
	if root == nil || bytes.Equal(s.auth.DER(), s.auth.Own()) {
		return ""
	}
	s.net.mu.Lock()
	defer s.net.mu.Unlock()
	if t := s.net.Town; made {
		return t.Name
	} else if t.Join != nil && bytes.Equal(t.Join.Root, root.Raw) {
		return t.Join.Name
	}
	return strings.TrimSpace(strings.Split(root.Subject.CommonName, "(")[0])
}

func (s *Server) town(w http.ResponseWriter, r *http.Request) {
	s.showTown(w, r, 200, map[string]any{"Done": r.URL.Query().Get("done")})
}

func (s *Server) showTown(w http.ResponseWriter, r *http.Request, status int, d map[string]any) {
	if s.auth != nil {
		root, made := s.auth.Town()
		d["On"], d["Made"], d["Town"], d["Fingerprint"] = true, made, s.townName(), s.auth.Fingerprint()
		s.net.mu.Lock()
		t := s.net.Town
		var asks, in []townMember
		for _, m := range t.Members {
			if m.Ask != nil {
				asks = append(asks, *m)
			}
			if m.Link != nil {
				in = append(in, *m)
			}
		}
		var offers []townOffer
		for _, o := range t.Offers {
			if !o.No && !made && (t.Join == nil || !bytes.Equal(t.Join.Root, o.Root)) {
				offers = append(offers, *o)
			}
		}
		if t.Join != nil {
			j := *t.Join
			d["Join"], d["Waiting"] = j, root == nil || !bytes.Equal(root.Raw, j.Root) || d["Town"] == ""
		}
		s.net.mu.Unlock()
		d["Asks"], d["Members"], d["Offers"] = asks, in, offers
		if d["Town"] != "" {
			d["Outside"] = s.auth.Outside()
		}
		d["Suggest"] = s.config().Name
	}
	s.render(w, r, status, "town", "One certificate for the town", "operator", d)
}

func (s *Server) townSave(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		s.notFound(w, r)
		return
	}
	do, key, done := r.FormValue("do"), r.FormValue("key"), r.FormValue("do")
	_, made := s.auth.Town()
	sure := func() error {
		if r.FormValue("sure") == "" {
			return errors.New("tick the box to confirm")
		}
		return nil
	}
	var err error
	t := &s.net.Town
	switch do {
	case "start":
		name := clip(r.FormValue("name"), 60)
		if name == "" {
			err = errors.New("give it a name, such as the name of the town")
		} else if made {
			err = errors.New("this outpost looks after one already")
		} else if err = s.auth.StartTown(name); err == nil {
			s.net.change(func() { t.Name, t.Join, t.Members = name, nil, nil })
		}
	case "join":
		if made {
			err = errors.New("this outpost looks after a town's certificate itself")
			break
		}
		err = errors.New("that offer is gone")
		s.net.change(func() {
			for _, o := range t.Offers {
				if o.Key == key {
					j := *o
					j.Stamp = 0 // an answer may be on its way already
					t.Join, err = &j, nil
				}
			}
		})
	case "no":
		s.net.change(func() {
			for _, o := range t.Offers {
				if o.Key == key {
					o.No = true
				}
			}
		})
	case "cancel": // back to the one in use, if any
		root, _ := s.auth.Town()
		s.net.change(func() {
			t.Join = nil
			for _, o := range t.Offers {
				if root != nil && bytes.Equal(o.Root, root.Raw) {
					j := *o
					t.Join = &j
				}
			}
		})
	case "add":
		err = s.admit(key)
	case "turndown":
		s.net.change(func() {
			if m := s.member(key); m != nil {
				m.Down, m.Ask, m.AskNames = m.Ask, nil, nil // its parcels go on asking
			}
		})
	case "remove":
		s.net.change(func() { t.Members = slices.DeleteFunc(t.Members, func(m *townMember) bool { return m.Key == key }) })
	case "leave":
		if err = sure(); err == nil {
			err = s.auth.LeaveTown()
		}
		if err == nil {
			s.net.change(func() { t.Name, t.Join, t.Members = "", nil, nil })
		}
	case "file":
		f, _, e := r.FormFile("file")
		if e != nil {
			err = errors.New("choose a file first")
			break
		}
		defer f.Close()
		var x carry.Signed
		if json.NewDecoder(http.MaxBytesReader(w, f, 2<<20)).Decode(&x) != nil {
			err = errors.New("this is not a file from this page of another outpost")
			break
		}
		done, err = s.takeTown(x, true)
	default:
		err = errors.New("choose what to do")
	}
	if err != nil {
		s.showTown(w, r, 400, map[string]any{"Error": sentence(err) + "."})
		return
	}
	http.Redirect(w, r, "/operator/town?done="+done, http.StatusSeeOther)
}

// townFile is the note as a file, to carry it by hand.
func (s *Server) townFile(w http.ResponseWriter, r *http.Request) {
	x := s.townNote("", true)
	if x == nil {
		s.notFound(w, r)
		return
	}
	b, _ := json.Marshal(x)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+s.config().handle()+`.town"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}
