package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/carry"
	"openoutpost/internal/store"
)

// People who wrote something that travels are described along with it, signed
// by the outpost where they have their account. Everywhere else they appear as
// username@outpost. Ways to reach them, and everything about signing in, stay
// at home.

// away is someone with an account at another outpost.
type away struct {
	carry.Line
	Stamp    int64        `json:"stamp"`
	Received int64        `json:"received"`
	Person   carry.Person `json:"person"`
}

const (
	pictureIDLen = 40
	maxFace      = 400 << 10
	maxFaces     = 200 << 20 // all of them together
)

var facePath = regexp.MustCompile(`^faces/([0-9a-f]{40})\.jpg$`)

func (s *Server) awayFace(id string) string {
	return filepath.Join(s.opt.DataDir, "faces-away", filepath.Base(id)+".jpg")
}

func pictureID(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])[:pictureIDLen]
}

// ownPeople signs a description of everyone here whose words travel. Someone
// whose words no longer do is taken back.
func (s *Server) ownPeople() (lines []carry.Line, faces map[string]string) {
	faces = map[string]string{}
	sample := s.samples()
	who := map[string]carry.Person{}
	for _, i := range s.db.List(func(i store.Item) bool { return i.From == nil && i.User != "" && !i.Hidden }) {
		if _, ok := who[i.User]; ok || sample[i.ID] {
			continue
		}
		a := s.acc.Author(i.User, i.Time)
		if a == nil {
			continue
		}
		p := carry.Person{Username: a.Username, Since: a.Created}
		if !a.Suspended {
			p.Name = a.Name
			if !a.StayHome {
				p.Pronouns, p.Bio = a.Pronouns, a.Bio
				if a.Picture != "" {
					if b, err := os.ReadFile(s.faceFile(a.ID)); err == nil && len(b) <= maxFace {
						p.Picture = pictureID(b)
						faces[p.Picture] = s.faceFile(a.ID)
					}
				}
			}
		}
		who[i.User] = p
	}
	c := s.config()
	from := c.Name
	if c.Short != "" {
		from += "\n" + c.Short
	}
	var items []carry.Item
	s.net.change(func() {
		now := time.Now().Unix()
		add := func(p carry.Person, hash string) {
			m := s.net.Sent[p.Username]
			if m.Hash != hash {
				m = mine{hash, max(m.Stamp+1, now)}
				s.net.Sent[p.Username] = m
			}
			items = append(items, carry.Item{Type: carry.Someone, Stamp: m.Stamp, Target: p.Username, Person: &p})
		}
		for _, p := range who {
			b, _ := json.Marshal(p)
			add(p, sumOf(append(b, from...)))
		}
		for u, m := range s.net.Sent {
			if _, ok := who[u]; ok {
				continue
			}
			if m.Hash == "" && now-m.Stamp > 400*24*3600 {
				delete(s.net.Sent, u)
				continue
			}
			add(carry.Person{Username: u, Gone: true}, "")
		}
	})
	for _, i := range items {
		s.signFrom(&i)
		if x, err := s.net.id.Sign("item", i); err == nil {
			lines = append(lines, carry.Line{Signed: x})
		}
	}
	return
}

// peopleLines has everyone to describe in a parcel, with their pictures by ID.
func (s *Server) peopleLines() ([]carry.Line, map[string]string) {
	lines, faces := s.ownPeople()
	s.net.mu.Lock()
	defer s.net.mu.Unlock()
	for _, a := range s.net.People {
		if x := s.net.find(a.Key, carry.Code(a.Key)); x != nil && x.Trust == blocked {
			continue
		}
		lines = append(lines, a.Line)
		if p := a.Person.Picture; p != "" {
			faces[p] = s.awayFace(p)
		}
	}
	return lines, faces
}

func fitPerson(i carry.Item) bool {
	p := i.Person
	if p == nil || p.Username != i.Target || !accounts.IsUsername(p.Username) || p.Picture != "" && !facePath.MatchString("faces/"+p.Picture+".jpg") {
		return false
	}
	t, err := accounts.Profile{Name: p.Name, Pronouns: p.Pronouns, Bio: p.Bio}.Tidy()
	return err == nil && t.Name == p.Name && t.Pronouns == p.Pronouns && t.Bio == p.Bio
}

// takePerson remembers someone from elsewhere. The lock must be held.
func (n *network) takePerson(l carry.Line, i carry.Item) {
	k := l.Key + "/" + i.Target
	old, ok := n.People[k]
	if ok && i.Stamp <= old.Stamp || !ok && len(n.People) >= 20000 {
		return
	}
	n.People[k] = away{l, i.Stamp, time.Now().Unix(), *i.Person}
}

// takeFace stores a profile picture. Its name is made from what is in it, and
// the outpost of the person signed that name.
func (s *Server) takeFace(f carry.File, r io.Reader) error {
	m := facePath.FindStringSubmatch(f.Path)
	if m == nil || f.Size > maxFace {
		return carry.ErrFormat
	}
	if !s.net.wants(m[1]) {
		return nil
	}
	if _, err := os.Stat(s.awayFace(m[1])); err == nil || folderSize(filepath.Dir(s.awayFace(""))) > maxFaces {
		return nil
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	c, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || kind != "jpeg" || c.Width > 2000 || c.Height > 2000 || pictureID(b) != m[1] {
		return carry.ErrFormat
	}
	if err := os.MkdirAll(filepath.Dir(s.awayFace(m[1])), 0o755); err != nil {
		return err
	}
	return store.WriteFile(s.awayFace(m[1]), b, 0o644)
}

// wants reports whether a picture belongs to someone known here.
func (n *network) wants(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, a := range n.People {
		if a.Person.Picture == id {
			x := n.find(a.Key, carry.Code(a.Key))
			return x == nil || x.Trust != blocked
		}
	}
	return false
}

func (s *Server) sweepFaces() {
	l, _ := os.ReadDir(filepath.Join(s.opt.DataDir, "faces-away"))
	for _, e := range l {
		if id := strings.TrimSuffix(e.Name(), ".jpg"); !s.net.wants(id) {
			warn("profile pictures", os.Remove(s.awayFace(id)))
		}
	}
}

func (s *Server) awayPicture(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(r.PathValue("name"), ".jpg")
	if !facePath.MatchString("faces/"+id+".jpg") || !s.net.wants(id) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=604800")
	http.ServeFile(w, r, s.awayFace(id))
}

// person finds whoever wrote something at another outpost.
func (n *network) person(key, username string, at int64) (carry.Person, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	a, ok := n.People[key+"/"+username]
	return a.Person, ok && !a.Person.Gone && a.Person.Since <= at
}

func (s *Server) awayFaceURL(p carry.Person) string {
	if p.Picture == "" {
		return ""
	}
	if _, err := os.Stat(s.awayFace(p.Picture)); err != nil {
		return ""
	}
	return "/faces/" + p.Picture + ".jpg"
}

// handle is what someone from another outpost is called here.
func (s *Server) handle(username, key, outpost string) string {
	return username + "@" + s.handleAt(key, outpost)
}

// handleAt is what follows the @ for people of another outpost. Outposts that
// would look the same are told apart by their code.
func (s *Server) handleAt(key, outpost string) string {
	n := s.net.get(key)
	if n.Name == "" {
		n.Name = outpost
	}
	at := n.handle()
	if s.sameHandle(at) {
		at += "-" + strings.ToLower(short(key))
	}
	return at
}

// dress adds what is known about an author from another outpost.
func (s *Server) dress(p *post) {
	f := p.From
	if p.User == "" || p.Kind == store.Bulletin {
		return
	}
	p.Prov.Handle = s.handle(p.User, f.Key, f.Outpost)
	p.Person = p.User + "@" + carry.Code(f.Key)
	who, ok := s.net.person(f.Key, p.User, p.Time)
	if !ok {
		return
	}
	p.Face, p.Prov.Pronouns = s.awayFaceURL(who), who.Pronouns
	if p.Fingerprint == "" {
		if p.Author = who.Name; p.Author == "" {
			p.Author = who.Username
		}
		p.Prov.Author = p.Author
	}
}

// awayPerson is the page about someone with an account elsewhere.
func (s *Server) awayPerson(w http.ResponseWriter, r *http.Request, username, code string) {
	code, ok := carry.TidyCode(code)
	n := s.net.byCode(code)
	if !ok || n == nil || n.Trust == blocked || n.Key == "" || !accounts.IsUsername(username) {
		s.notFound(w, r)
		return
	}
	posts := s.presentAll(s.db.List(func(i store.Item) bool {
		return i.From != nil && i.From.Key == n.Key && i.User == username && i.Replaces == "" && i.Kind != store.Reply && i.Kind != store.Key && !i.Hidden && !i.Expired()
	}))
	who, ok := s.net.person(n.Key, username, 1<<62)
	if !ok && len(posts) == 0 {
		s.notFound(w, r)
		return
	}
	name := who.Name
	if name == "" {
		name = username
	}
	s.render(w, r, 200, "person", name, "people", map[string]any{"Name": name, "Username": s.handle(username, n.Key, n.Name), "Pronouns": who.Pronouns, "Bio": bio(who.Bio, s.mentions(n.Key, 0)), "Face": s.awayFaceURL(who),
		"Posts": posts, "Home": s.outpostName(n.Key, n.Name), "HomeAbout": n.About, "HomeCode": n.Code, "Trusted": n.Trust == trusted})
}

func folderSize(dir string) (n int64) {
	l, _ := os.ReadDir(dir)
	for _, e := range l {
		if i, err := e.Info(); err == nil {
			n += i.Size()
		}
	}
	return n
}
