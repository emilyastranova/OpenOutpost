package server

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/carry"
	"openoutpost/internal/library"
	"openoutpost/internal/plugins"
	"openoutpost/internal/store"
)

// steady keeps a long upload going for as long as data arrives.
type steady struct {
	io.ReadCloser
	c *http.ResponseController
}

func (s steady) Read(b []byte) (int, error) {
	s.c.SetReadDeadline(time.Now().Add(time.Minute))
	return s.ReadCloser.Read(b)
}

// isParcel reports whether a request may carry a parcel, which can be large.
func isParcel(r *http.Request) bool {
	return r.Method == http.MethodPost && (r.URL.Path == "/carry" || r.URL.Path == "/api/v1/parcels")
}

const tooMany = "Other parcels are being taken in right now. Try again in a minute."

// intake limits how many parcels are read at once, because each needs memory.
type intake struct {
	mu sync.Mutex
	n  int
	by map[string]int
}

// enter returns what to call at the end, or nil if there are too many already.
func (t *intake) enter(by string) func() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.n >= 6 || t.by[by] >= 2 {
		return nil
	}
	if t.by == nil {
		t.by = map[string]int{}
	}
	t.n++
	t.by[by]++
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.n--
		if t.by[by]--; t.by[by] == 0 {
			delete(t.by, by)
		}
	}
}

type carryFile struct {
	library.File
	Group string
}

func (s *Server) carryFiles() []carryFile {
	names := map[string]string{"map": "Maps", "app": "Apps", "archive": "Archives", "video": "Videos and sound", "audio": "Videos and sound"}
	var out []carryFile
	for _, f := range s.lib.Files() {
		if !carry.Safe("library/" + f.Path) {
			continue
		}
		g := names[f.Kind]
		if g == "" {
			g = "Other library files"
		}
		out = append(out, carryFile{f, g})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out
}

func (s *Server) ownCode() string { return carry.Code(s.net.id.Key) }

func (s *Server) carryPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, 200, "carry", "Runner", "carry", map[string]any{"Ways": s.carryWays()})
}

// pickUp has the choices for a parcel to download.
func (s *Server) pickUp(w http.ResponseWriter, r *http.Request) {
	var size, tools int64
	for _, k := range s.kitFiles() {
		if k.isTool() {
			tools += k.Size
		} else {
			size += k.Size
		}
	}
	s.render(w, r, 200, "pickup", "Pick up a parcel", "carry", map[string]any{
		"Outposts": s.unblocked(), "Files": s.carryFiles(), "Program": size, "Tools": tools, "Version": s.opt.Version, "Pictures": s.imageUse(),
	})
}

func (s *Server) dropOff(w http.ResponseWriter, r *http.Request) { s.showDrop(w, r, 200, nil, "") }

func (s *Server) genuine(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, 200, "genuine", "Is it genuine?", "carry", map[string]any{"Code": s.ownCode(), "Outposts": s.unblocked()})
}

// unblocked lists the outposts that are not blocked here.
func (s *Server) unblocked() (out []neighbour) {
	for _, n := range s.net.list() {
		if n.Trust != blocked {
			out = append(out, n)
		}
	}
	return
}

func (s *Server) showDrop(w http.ResponseWriter, r *http.Request, status int, rc *receipt, problem string) {
	var home neighbour // where the runner came from, to take something back
	for _, n := range s.unblocked() {
		if rc != nil && n.Key != "" && n.Code == rc.Code {
			home = n
		}
	}
	s.render(w, r, status, "dropoff", "Drop off a parcel", "carry", map[string]any{"Receipt": rc, "Home": home, "Error": problem})
}

func orderFrom(q url.Values) order {
	since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	return order{For: q.Get("for"), Pictures: q.Get("pictures") != "", Files: q["file"], Program: q.Get("program") != "" || q.Get("tools") != "", Tools: q.Get("tools") != "", All: q.Get("all") != "", Since: since}
}

func (s *Server) carryParcel(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("parcel "+visitor(clientIP(r)), 20, 10) {
		s.message(w, r, 429, "Slow down a little", "This device has asked for a lot of parcels. Wait a minute, then try again.")
		return
	}
	o := orderFrom(r.URL.Query())
	if r.URL.Query().Get("files") == "all" {
		for _, f := range s.carryFiles() {
			o.Files = append(o.Files, f.Path)
		}
	}
	p, err := s.pack(o)
	var size int64
	if err == nil {
		size, err = carry.PackedSize(s.net.id, p.Manifest)
	}
	if err != nil {
		s.message(w, r, 500, "The parcel could not be packed", err.Error())
		return
	}
	name := fileName(s.config().Name)
	to := "any outpost"
	if o.For != "" {
		n := s.net.get(o.For)
		to = n.Name
		name += "-to-" + fileName(n.Name)
	}
	h := w.Header()
	h.Set("Content-Type", "application/x-openoutpost-parcel")
	h.Set("Content-Length", fmt.Sprint(size))
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+time.Now().Format("-2006-01-02")+".parcel"))
	h.Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	if err := carry.Pack(w, s.net.id, p.Manifest, p.open); err != nil {
		log.Print("parcel: ", err)
		panic(http.ErrAbortHandler)
	}
	if o.Since > 0 { // an app that keeps itself up to date asks often
		return
	}
	s.net.change(func() {
		s.net.Log = append(s.net.Log, delivery{Time: time.Now().Unix(), Out: true, Outpost: to, Runner: clip(r.URL.Query().Get("runner"), 60), Size: size, Note: fmt.Sprintf("%d items, %d files", p.Count, len(p.Files)-1)})
	})
}

// carryDrop takes in an uploaded parcel. The file is read as it arrives, so it
// can be larger than memory.
func (s *Server) carryDrop(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("drop "+visitor(clientIP(r)), 15, 10) {
		s.message(w, r, 429, "Slow down a little", tooFast)
		return
	}
	done := s.taking.enter(visitor(clientIP(r)))
	if done == nil {
		s.message(w, r, 503, "One moment", tooMany)
		return
	}
	defer done()
	m, err := r.MultipartReader()
	if err != nil {
		s.showDrop(w, r, 400, nil, "Choose a parcel first")
		return
	}
	runner := ""
	for {
		var part *multipart.Part
		if part, err = m.NextPart(); err != nil {
			s.showDrop(w, r, 400, nil, "Choose a parcel first")
			return
		}
		if part.FormName() == "runner" {
			b, _ := io.ReadAll(io.LimitReader(part, 500))
			runner = string(b)
		}
		if part.FormName() == "parcel" && part.FileName() != "" {
			rc, err := s.receive(part, runner, false, func(rc *receipt) { s.takeNotes(r, rc) })
			if err != nil {
				s.showDrop(w, r, 400, nil, sentence(err))
				return
			}
			s.showDrop(w, r, 200, &rc, "")
			return
		}
	}
}

func sentence(err error) string {
	t := err.Error()
	return strings.TrimSuffix(strings.ToUpper(t[:1])+t[1:], ".")
}

func (s *Server) apiParcelDrop(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if !s.limit.allow("drop "+visitor(clientIP(r)), 15, 10) {
		w.Header().Set("Retry-After", "30")
		apiError(w, r, 429, "too many parcels, try again shortly")
		return
	}
	done := s.taking.enter(visitor(clientIP(r)))
	if done == nil {
		w.Header().Set("Retry-After", "30")
		apiError(w, r, 503, "other parcels are being taken in, try again shortly")
		return
	}
	defer done()
	rc, err := s.receive(r.Body, r.URL.Query().Get("runner"), false, func(rc *receipt) { s.takeNotes(r, rc) })
	if err != nil {
		apiError(w, r, 400, strings.TrimSuffix(err.Error(), "."))
		return
	}
	reply(w, r, 200, rc)
}

func (s *Server) apiOutposts(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	for _, n := range s.net.list() {
		if n.Trust != blocked {
			out = append(out, map[string]any{"name": n.Name, "handle": s.handleAt(n.Key, n.Name), "code": n.Code, "key": n.Key, "about": n.About, "address": n.Address, "trusted": n.Trust == trusted, "last_parcel": n.Seen})
		}
	}
	reply(w, r, 200, map[string]any{"name": s.config().Name, "handle": s.config().handle(), "about": s.config().Branding.Tagline, "address": s.ownURL(), "code": s.ownCode(), "key": s.net.id.Key, "outposts": out})
}

// --- For the operator ---------------------------------------------------

func (s *Server) outpostsPage(w http.ResponseWriter, r *http.Request) {
	s.showOutposts(w, r, 200, nil, "")
}

func (s *Server) showOutposts(w http.ResponseWriter, r *http.Request, status int, rc *receipt, problem string) {
	var kit int64
	for _, k := range s.kitFiles() {
		kit += k.Size
	}
	s.render(w, r, status, "outposts", "Other outposts", "operator", map[string]any{
		"Code": s.ownCode(), "Outposts": s.net.list(), "Waiting": s.waiting(), "Log": s.net.recent(40), "Updates": s.updates(),
		"Version": s.opt.Version, "Kit": kit, "KitDir": s.kitDir(), "Incoming": s.incomingDir(), "Receipt": rc, "Error": problem,
	})
}

func (s *Server) outpostsSave(w http.ResponseWriter, r *http.Request) {
	code, do := r.FormValue("code"), r.FormValue("do")
	fail := func(m string) { s.showOutposts(w, r, 400, nil, m) }
	switch do {
	case "add":
		c, ok := carry.TidyCode(code)
		if !ok {
			fail("That is not a whole code. It has 20 letters and numbers, in four groups of five")
			return
		}
		if c == s.ownCode() {
			fail("That is the code of this outpost")
			return
		}
		s.net.change(func() {
			n := s.net.find("", c)
			if n == nil {
				n = &neighbour{Code: c, Name: clip(r.FormValue("name"), 80)}
				if n.Name == "" {
					n.Name = c
				}
				s.net.Outposts = append(s.net.Outposts, n)
			}
			n.Trust, n.Software = trusted, r.FormValue("software") != ""
		})
	case "trust", "untrust", "block", "software", "nosoftware", "forget":
		s.net.change(func() {
			n := s.net.find("", code)
			if n == nil {
				return
			}
			switch do {
			case "trust":
				n.Trust = trusted
			case "untrust":
				n.Trust, n.Software = unknown, false
			case "block":
				n.Trust, n.Software = blocked, false
			case "software":
				n.Software = n.Trust == trusted
			case "nosoftware":
				n.Software = false
			case "forget":
				for i, x := range s.net.Outposts {
					if x == n {
						s.net.Outposts = append(s.net.Outposts[:i], s.net.Outposts[i+1:]...)
						break
					}
				}
			}
		})
	case "accept", "accept-trust":
		if do == "accept-trust" {
			list := s.waiting()
			s.net.change(func() {
				for _, x := range list {
					if x.File == r.FormValue("file") && x.Code == code {
						n := s.net.find("", code)
						if n == nil {
							n = &neighbour{Code: code, Name: x.Outpost}
							s.net.Outposts = append(s.net.Outposts, n)
						}
						n.Trust = trusted
					}
				}
			})
		}
		rc, err := s.accept(r.FormValue("file"))
		if err != nil {
			fail("The parcel could not be taken in: " + sentence(err))
			return
		}
		s.showOutposts(w, r, 200, &rc, "")
		return
	case "delete":
		f := r.FormValue("file")
		if f == filepath.Base(f) && strings.HasSuffix(f, ".parcel") {
			if err := os.Remove(filepath.Join(s.incomingDir(), f)); err != nil && !errors.Is(err, os.ErrNotExist) {
				fail(sentence(err))
				return
			}
		}
	case "shelve":
		if err := s.shelve(r.FormValue("version")); err != nil {
			fail("The files were not added: " + sentence(err))
			return
		}
	case "install":
		if s.opt.Restart == nil {
			fail("This outpost cannot restart itself")
			return
		}
		if err := s.install(r.FormValue("version")); err != nil {
			fail("The new version was not installed: " + sentence(err))
			return
		}
		s.message(w, r, 200, "Restarting", "The new version is installed, and this outpost is starting again. Open it again in a few seconds.")
		time.AfterFunc(500*time.Millisecond, s.opt.Restart)
		return
	}
	http.Redirect(w, r, "/operator/outposts", http.StatusSeeOther)
}

// --- Bulletins ----------------------------------------------------------

// bulletins lists official notices, newest first, without those that have
// ended or been replaced. Ones from outposts nobody here has vouched for come
// separately.
func (s *Server) bulletins() (official, unconfirmed []post) {
	replaced := map[string]bool{}
	all := s.byTime(s.db.List(func(i store.Item) bool { return i.Kind == store.Bulletin && !i.Hidden }))
	for _, i := range all {
		root := i.Origin() + rootOf(i.Record)
		if replaced[root] {
			continue
		}
		replaced[root] = true
		if i.Expired() {
			continue
		}
		p := s.present(i)
		if p.Prov.From == nil || p.Prov.From.Trusted {
			official = append(official, p)
		} else {
			unconfirmed = append(unconfirmed, p)
		}
	}
	sort.SliceStable(official, func(i, j int) bool { return official[i].Urgent() && !official[j].Urgent() })
	return
}

func (p post) Urgent() bool { return p.Kind == store.Bulletin && p.Category == "urgent" }

func (s *Server) bulletinsPage(w http.ResponseWriter, r *http.Request) {
	s.showBulletins(w, r, 200, draft{Replaces: r.URL.Query().Get("replaces")})
}

func (s *Server) showBulletins(w http.ResponseWriter, r *http.Request, status int, d draft) {
	if d.Replaces != "" && d.Error == "" {
		if it, ok := s.db.Get(d.Replaces); ok && it.Kind == store.Bulletin && it.From == nil {
			d.Title, d.Body, d.Category, d.Replaces = it.Title, it.Body, it.Category, rootOf(it.Record)
		}
	}
	a, b := s.bulletins()
	h := s.hides(r)
	a, b = h.posts(a), h.posts(b)
	s.render(w, r, status, "bulletins", "Bulletins", "bulletins", map[string]any{"Official": a, "Unconfirmed": b, "Draft": d})
}

func (s *Server) bulletinSave(w http.ResponseWriter, r *http.Request) {
	d := draft{Title: r.FormValue("title"), Body: r.FormValue("body"), Category: r.FormValue("category"), Replaces: r.FormValue("replaces")}
	rec := store.Record{Kind: store.Bulletin, Title: d.Title, Body: d.Body, Category: d.Category, Replaces: d.Replaces, Author: s.config().Name}
	var days int64
	fmt.Sscan(r.FormValue("days"), &days)
	if days > 0 && days < 4000 {
		rec.Expires = time.Now().Unix() + days*24*3600
	}
	if _, err := s.contribute(rec); err != nil {
		d.Error = err.Error()
		s.showBulletins(w, r, 400, d)
		return
	}
	http.Redirect(w, r, "/bulletins", http.StatusSeeOther)
}

// carryRead is a page that works by itself, on the device of a runner.
func (s *Server) carryRead(w http.ResponseWriter, r *http.Request) {
	trusted := []string{s.ownCode()}
	for _, n := range s.net.list() {
		if n.Trust == "trusted" && n.Key != "" {
			trusted = append(trusted, n.Code)
		}
	}
	s.render(w, r, 200, "carryread", "What you carry", "carry", map[string]any{"Trusted": strings.Join(trusted, " ")})
}

// writePage lists what this device keeps until it is in range.
func (s *Server) writePage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, 200, "write", "Waiting to be sent", "offline", nil)
}

// carryWay is a way to carry news that a plugin adds. It needs a link at the
// outpost, unlike a file.
type carryWay struct {
	plugins.Way
	Linked, Ready bool // the plugin adds links, and one of them is on
}

func (s *Server) carryWays() (out []carryWay) {
	for _, x := range s.plug.Ways() {
		v := carryWay{Way: x}
		if p := s.plug.Get(x.Plugin); p != nil {
			v.Linked = len(p.LinkKinds()) > 0
		}
		s.links.mu.Lock()
		for _, l := range s.links.List {
			v.Ready = v.Ready || l.On && l.problem == "" && ofPlugin(l.Kind, x.Plugin)
		}
		s.links.mu.Unlock()
		out = append(out, v)
	}
	return
}
