// Package server is the OpenOutpost web interface and HTTP API.
package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/backup"
	"openoutpost/internal/certs"
	"openoutpost/internal/content"
	"openoutpost/internal/host"
	"openoutpost/internal/lang"
	"openoutpost/internal/library"
	"openoutpost/internal/load"
	"openoutpost/internal/plugins"
	"openoutpost/internal/store"
	bundled "openoutpost/plugins"
	"openoutpost/web"
)

type Options struct {
	DataDir    string
	LibraryDir string
	PluginDirs []string
	Name       string // overrides the saved name when set
	Version    string
	HTTPPort   string
	HTTPSPort  string                                 // "" when HTTPS is off
	Unlisted   bool                                   // nothing on the network looks up its names
	Named      func(names []string)                   // called when the operator changes the added names
	Idle       bool                                   // do not continue downloads
	Restart    func()                                 // starts the program again after an update, or nil
	Proxies    []netip.Prefix                         // in front of the outpost, believed about who is visiting
	Host       func(host.Request) (host.Reply, error) // looks after the computer this runs on, or nil
	// WriteDisk erases a card on this computer and writes to it, or is nil.
	WriteDisk func(id string, size int64, fill func(io.Writer) error, checking func()) error
	Demo      time.Duration // a public demo that starts over this often, or 0
}

// Config is saved as config.json in the data folder.
type Config struct {
	Name       string          `json:"name"`
	Short      string          `json:"short_name,omitempty"` // follows the @ in usernames, instead of the whole name
	Address    string          `json:"address,omitempty"`    // a name on the network that no other outpost has
	Password   string          `json:"operator_password"`    // salted hash
	Fresh      bool            `json:"fresh,omitempty"`      // still being set up, on a computer that set itself up
	SessionKey string          `json:"session_key"`
	Plugins    map[string]bool `json:"plugins"`
	Branding   Branding        `json:"branding"`
	Sheets     Sheets          `json:"sheets"`
	// Who may contribute, and whether people can make their own accounts.
	AccountsOnly bool `json:"accounts_only,omitempty"`
	NoSignUp     bool `json:"no_sign_up,omitempty"`
	ImageLimit   int  `json:"image_limit_mb,omitempty"` // space for contributed pictures
	// Who may add e-books besides librarians: nobody, "accounts" or "guests".
	Books      string `json:"books,omitempty"`
	BookSize   int    `json:"book_size_mb,omitempty"`
	BookRoom   int    `json:"book_room_mb,omitempty"` // for all of them
	Kilometres bool   `json:"kilometres,omitempty"`   // instead of miles, for those who did not choose
}

type Server struct {
	opt       Options
	lib       *library.Library
	db        *store.Store
	plug      *plugins.Manager
	auth      *certs.Authority
	pages     map[string]*template.Template
	assets    map[string]asset
	assetHash string
	meter     load.Meter
	english   *tongue
	tongues   map[string]*tongue
	langs     []*lang.Language
	limit     limiter
	taking    intake
	saving    sync.Mutex   // one backup at a time
	beats     atomic.Int64 // see pulse
	grown     growth
	demoRoom  int64 // how much visitors of a public demo may add
	idx       *indexes
	books     *bookIndexes
	arrivals  arrivals
	net       *network
	react     *reactions
	reports   *reports
	book      *dutyBook
	links     *links
	held      struct {
		sync.Mutex
		m map[string]heldParcel
	}
	acc      *accounts.Store
	tiles    openMaps
	cut      mapCut
	world    worldMap
	shelf    appQueue
	deeps    deepSearches
	down     *content.Manager
	kiwix    editions
	welcomed welcomed
	getting  getting    // programs for a Raspberry Pi
	writing  writing    // a card for one
	packing  sync.Mutex // large downloads are put together one at a time
	quit     chan struct{}
	tidying  sync.WaitGroup // of old pictures and reports

	mu  sync.RWMutex
	cfg Config

	// FirstPassword is set when a new operator password was just generated.
	FirstPassword string
}

type asset struct {
	raw, gz []byte
	ctype   string
}

func New(opt Options) (*Server, error) {
	if err := os.MkdirAll(opt.DataDir, 0o755); err != nil {
		return nil, err
	}
	s := &Server{opt: opt, demoRoom: demoGrowth, quit: make(chan struct{}), deeps: deepSearches{m: map[string]*deepSearch{}}}
	if did, err := backup.Finish(opt.DataDir, opt.LibraryDir); err != nil {
		return nil, fmt.Errorf("restoring a backup: %w", err)
	} else if did {
		log.Print("The backup is in place. What was here before is kept in a folder that starts with " + backup.Before)
	}
	if err := s.loadConfig(); err != nil {
		return nil, err
	}
	var err error
	if s.db, err = store.Open(filepath.Join(opt.DataDir, "community", "log.jsonl")); err != nil {
		return nil, err
	}
	if s.db.Skipped > 0 {
		log.Printf("community log: skipped %d damaged line(s)", s.db.Skipped)
	}
	if s.react, err = openReactions(reactionsFile(opt.DataDir)); err != nil {
		return nil, err
	}
	if s.reports, err = openReports(opt.DataDir); err != nil {
		return nil, err
	}
	if s.book, err = openDutyBook(opt.DataDir); err != nil {
		return nil, err
	}
	if s.net, err = openNetwork(opt.DataDir); err != nil {
		return nil, err
	}
	if s.links, err = openLinks(opt.DataDir); err != nil {
		return nil, err
	}
	if err := s.settle(); err != nil {
		return nil, err
	}
	if s.acc, err = accounts.Open(opt.DataDir); err != nil {
		return nil, err
	}
	s.db.Blocked = func(key string) bool { return s.net.get(key).Trust == blocked }
	if s.lib, err = library.Open(opt.LibraryDir, filepath.Join(opt.DataDir, "verified.json")); err != nil {
		return nil, err
	}
	if err := s.loadAssets(); err != nil {
		return nil, err
	}
	var dirs []fs.FS
	home := ""
	if len(opt.PluginDirs) > 0 {
		home = opt.PluginDirs[0]
	}
	for _, d := range opt.PluginDirs {
		dirs = append(dirs, os.DirFS(d))
	}
	s.plug = plugins.New(home, append(dirs, bundled.FS), filepath.Join(opt.DataDir, "plugin-data"), s)
	s.plug.Static = func(name string, l *lang.Language) string {
		v := s.assetHash
		if l != nil && s.tongues[l.Code] != nil {
			v = s.tongues[l.Code].v
		}
		return "/static/" + name + "?v=" + v
	}
	s.plug.Load(s.config().Plugins)
	s.idx = newIndexes(filepath.Join(opt.DataDir, "index"))
	s.books = newBookIndexes(filepath.Join(opt.DataDir, "index", "books"))
	s.books.also = s.makeCovers
	s.down = content.NewManager(content.Kiwix(), s.lib, opt.LibraryDir, filepath.Join(opt.DataDir, "downloads.json"))
	s.down.OnDone = s.downloaded
	s.books.wake(s.lib)
	if !opt.Idle {
		s.down.Start()
		s.startLinks()
	}
	s.tidying.Go(func() {
		for {
			s.sweepImages(24 * time.Hour)
			s.sweepFaces()
			s.tidyReports()
			s.net.change(s.net.dropEnded)
			select {
			case <-time.After(12 * time.Hour):
			case <-s.quit:
				return
			}
		}
	})
	if opt.Demo != 0 {
		s.demoFull() // notes how large it is now
	}
	return s, nil
}

func (s *Server) Close() error {
	close(s.quit)
	s.links.mu.Lock()
	list := slices.Clone(s.links.List)
	s.links.mu.Unlock()
	s.stopLinks(list...)
	if !s.opt.Idle {
		s.down.Stop()
	}
	s.idx.close()
	s.books.close()
	s.lib.Close()
	s.tidying.Wait()
	return s.db.Close()
}

// Authority returns the certificate authority, creating it on first use.
func (s *Server) Authority() (*certs.Authority, error) {
	a, err := certs.Load(filepath.Join(s.opt.DataDir, "certs"), s.config().Name, []string{"outpost.local", "outpost.internal", "localhost"})
	if err != nil {
		return nil, err
	}
	s.auth = a
	return a, s.certify()
}

func (s *Server) config() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Server) loadConfig() error {
	c, err := ReadConfig(s.opt.DataDir)
	if err != nil {
		return err
	}
	if c.Password == "" {
		s.FirstPassword = randomPassword()
		c.Password = hashPassword(s.FirstPassword)
	}
	if s.opt.Name != "" {
		c.Name = s.opt.Name
	}
	s.cfg = c
	return SaveConfig(s.opt.DataDir, c)
}

func ReadConfig(dir string) (Config, error) {
	c := Config{Name: defaultName, SessionKey: randomHex(32)}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	if err == nil {
		if err := json.Unmarshal(b, &c); err != nil {
			return c, fmt.Errorf("config.json: %w", err)
		}
	}
	if c.Plugins == nil {
		c.Plugins = map[string]bool{}
	}
	return c, nil
}

func SaveConfig(dir string, c Config) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFile(filepath.Join(dir, "config.json"), append(b, '\n'), 0o600)
}

func (s *Server) loadAssets() error {
	s.assets = map[string]asset{}
	h := sha256.New()
	err := fs.WalkDir(web.FS, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(web.FS, p)
		if err != nil {
			return err
		}
		h.Write([]byte(p))
		h.Write(b)
		s.assets[path.Base(p)] = asset{raw: b, ctype: mime.TypeByExtension(path.Ext(p))}
		return nil
	})
	if err != nil {
		return err
	}
	s.assetHash = hex.EncodeToString(h.Sum(nil)[:5])
	types := map[string]string{".js": "text/javascript; charset=utf-8", ".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".webmanifest": "application/manifest+json", ".png": "image/png"}
	for name, a := range s.assets {
		if t := types[path.Ext(name)]; t != "" {
			a.ctype = t // the system's own MIME table may be missing or odd
		}
		if name == "sw.js" || name == "round.html" {
			a.raw = bytes.ReplaceAll(a.raw, []byte("__VERSION__"), []byte(s.assetHash))
		}
		if path.Ext(name) != ".png" {
			a.gz = gz(a.raw)
		}
		s.assets[name] = a
	}

	if s.pages, err = parsePages(nil); err != nil {
		return err
	}
	s.loadLanguages()
	return nil
}

func gz(b []byte) []byte {
	var buf bytes.Buffer
	w, _ := gzip.NewWriterLevel(&buf, 6)
	w.Write(b)
	w.Close()
	return buf.Bytes()
}

var funcs = template.FuncMap{
	"mdhelp": func() template.HTML { return template.HTML(library.MarkdownHelp()) },
	"date": func(t int64) string {
		if t == 0 {
			return ""
		}
		return time.Unix(t, 0).Format("2 Jan 2006, 15:04")
	},
	"clock":  func(t int64) string { return time.Unix(t, 0).Format("15:04") },
	"size":   sizeText,
	"path":   escapePath,
	"origin": originText,
	"isURL":  func(s string) bool { return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") },
	"face":   faceURL,
	"roles":  heldRoles,
	"count": func(v any, one, many string) string {
		n := fmt.Sprint(v)
		if n == "1" {
			return "1 " + one
		}
		return n + " " + many
	},
	"t": func(v any) string { return fmt.Sprint(v) }, // in another language: translate
	"covers": func(l []library.Doc, yes bool) (out []thing) { // books are shown by their covers
		for _, d := range l {
			if (d.Class == library.Books) == yes {
				out = append(out, thingOf(d))
			}
		}
		return
	},
	"args": func(v ...any) []any { return v },
	"join": func(l []string) string { return strings.Join(l, ", ") },
}

func sizeText(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d bytes", n)
	case n < 1e6:
		return fmt.Sprintf("%.0f KB", float64(n)/1e3)
	case n < 1e9:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

func escapePath(p string) string { return (&url.URL{Path: "/" + p}).EscapedPath()[1:] }

// originText shortens a source URL to its host.
func originText(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return strings.TrimPrefix(u.Host, "www.")
	}
	return s
}

// view is what every template receives.
type view struct {
	Site, Title, Section string
	Here                 string // current address, for returning after a form
	Eink                 bool
	Duty, Duties         accounts.Duty // the roles they act with now, and those they have
	OnDuty, Serves       bool          // acts with a role now; has an account with one
	Reports, Looks       int           // things people reported, and want a second look at
	Agree, Todo          int           // what needs a second steward, and everything that waits for them
	Waiting, Held        int           // parcels to look at; things in them that people may choose to read
	Theme                string        // "light", "dark" or "" if nothing was chosen
	User                 *accounts.Account
	Face                 string // address of their picture
	Fresh                string // a code to show once
	Outpost, Code, Hide  string // which outpost this is, and the codes of those not shown
	Unnamed              bool
	Saved                bool
	AccountsOnly         bool
	Nav                  []plugins.NavLink
	Ways                 []plugins.Way // for runners to carry news
	Kept                 []string      // pages of plugins to have out of range
	HasMap, HasApps      bool
	V                    string
	Lang                 string // the code of the language of this page
	Metric               bool   // distances in kilometres, not miles
	Langs                []spoken
	LangNote             string // such as that nobody has checked the translation
	Pulse                string
	Rendered             int64
	Brand                Branding
	BrandV               string
	Data                 any
	Demo                 string // how often a public demo starts over, or ""
	Version              string // of this program
	New                  bool   // a Raspberry Pi or similar that nobody has set up yet
	Better, Near         string // secure addresses that would serve this visitor better, or ""
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, page, title, section string, data any) {
	c, l := s.config(), tongueOf(r)
	if l == nil {
		l = s.speak(r)
	}
	s.keepCookies(w, r)
	pulse := r.Header.Get(livePulse)
	v := view{
		Outpost: s.sid(), Code: s.ownCode(), Hide: strings.Join(s.hides(r).list(), "."), Unnamed: s.unnamed(),
		Brand: c.Branding, BrandV: c.Branding.version(),
		Site: c.Name, Title: l.text(title), Lang: l.code(), Metric: s.metric(r), Langs: s.choices(l), LangNote: l.note(), Section: section, Here: r.URL.RequestURI(),
		Eink: wantsEink(r), Theme: theme(r), Duty: s.duty(r), Duties: s.duties(r), User: s.user(r), Fresh: s.takeFresh(w, r), Saved: r.URL.Query().Get("saved") != "", AccountsOnly: c.AccountsOnly, Nav: s.plug.Nav(l.language()), Ways: s.plug.Ways(), Kept: s.plug.Kept(), HasMap: s.hasMap(), HasApps: s.hasKind("app"), V: l.v,
		Rendered: time.Now().Unix(), Data: data, Demo: s.DemoEvery(), Pulse: pulse, Version: s.opt.Version,
	}
	if v.Eink { // where the menu is a page of its own, the app cannot see what is in it
		v.Kept = append([]string{"/bulletins", "/outposts", "/keys", "/setup"}, v.Kept...)
		for _, n := range v.Nav {
			v.Kept = append(v.Kept, n.URL)
		}
		if v.Demo == "" {
			v.Kept = append(v.Kept, "/who")
		}
		if v.Brand.HasContacts() {
			v.Kept = append(v.Kept, "/contacts")
		}
	}
	v.New = s.fresh()
	if page != "welcome" { // which says that none of this is needed
		v.Better, v.Near = s.betterURL(r)
	}
	v.Face = faceURL(v.User)
	v.OnDuty, v.Serves = v.Duty != 0, v.Demo == "" && v.User.Duty() != 0
	if v.Duties.Liaison() {
		v.Waiting = s.waitingCount()
	}
	if v.Duties.Moderator() {
		v.Reports = len(s.openReports(r))
	}
	if v.Duties&judges != 0 {
		for _, x := range s.looks(r) {
			if x.Fair {
				v.Looks++
			}
		}
	}
	if v.Duties.Steward() {
		for _, x := range s.pendingViews(r) {
			if !x.Mine {
				v.Agree++
			}
		}
	}
	v.Todo = v.Waiting + v.Reports + v.Looks + v.Agree
	if section == "new" || (section == "board" || section == "bulletins") && s.seesUnconfirmed(r) {
		v.Held = len(s.unconfirmedFor(r))
	}
	if r.Method != http.MethodGet {
		v.Here = "/"
	}
	var buf bytes.Buffer
	if err := l.pages[page].Execute(&buf, v); err != nil {
		log.Printf("template %s: %v", page, err)
		http.Error(w, "This page could not be shown.", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	csp := pageCSP
	if v.Better != "" { // to see if the device trusts the certificate
		csp += strings.TrimRight("; connect-src 'self' "+v.Better+" "+v.Near, " ")
	}
	h.Set("Content-Security-Policy", csp)
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Language", l.code())
	h.Add("Vary", "Accept-Language")
	if section == "account" || section == "people" || section == "resources" || v.Fresh != "" {
		h.Set("Cache-Control", "no-store")
	}
	send(w, r, status, buf.Bytes())
}

// roundCSP is for the empty page that carries news to other addresses.
const roundCSP = "default-src 'none'; script-src 'self'; connect-src 'self' http: https:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

const pageCSP = "default-src 'self'; img-src 'self' data: blob:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// send writes a text response, compressed when the browser allows it.
func send(w http.ResponseWriter, r *http.Request, status int, b []byte) {
	h := w.Header()
	h.Add("Vary", "Accept-Encoding")
	if len(b) > 1000 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		b = gz(b)
	}
	h.Set("Content-Length", fmt.Sprint(len(b)))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		w.Write(b)
	}
}

func (s *Server) message(w http.ResponseWriter, r *http.Request, status int, title, text string) {
	s.render(w, r, status, "message", title, "", say(r, text))
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.message(w, r, http.StatusNotFound, "Nothing here", "This outpost has no page at that address. It may have been removed, or the link may point to something that was never saved.")
}

// wantsEink honours the visitor's choice, then recognises common e-readers.
func wantsEink(r *http.Request) bool {
	if c, err := r.Cookie("view"); err == nil {
		return c.Value == "eink"
	}
	ua := strings.ToLower(r.UserAgent())
	for _, d := range []string{"kindle", "kobo", "nook", "remarkable", "pocketbook", "tolino", "e-reader", "eink"} {
		if strings.Contains(ua, d) {
			return true
		}
	}
	return false
}

func theme(r *http.Request) string {
	if c, err := r.Cookie("theme"); err == nil && (c.Value == "light" || c.Value == "dark") {
		return c.Value
	}
	return ""
}

func (s *Server) setView(w http.ResponseWriter, r *http.Request) {
	// Scripts read these cookies to restyle saved pages, so they are not HttpOnly.
	keep := func(name, v string) {
		http.SetCookie(w, &http.Cookie{Name: name, Value: v, Path: "/", MaxAge: 5 * 365 * 24 * 3600, SameSite: http.SameSiteLaxMode})
	}
	switch v := r.FormValue("theme"); {
	case r.FormValue("lang") == "en" || s.tongues[r.FormValue("lang")] != nil:
		keep("lang", r.FormValue("lang"))
	case v == "light" || v == "dark":
		keep("theme", v)
	case r.FormValue("units") == "mi" || r.FormValue("units") == "km":
		keep("units", r.FormValue("units"))
	case r.FormValue("view") == "eink":
		keep("view", "eink")
	default:
		keep("view", "standard")
	}
	back(w, r)
}

// back returns to the page a form came from, never to another site.
func back(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, local(r.FormValue("back")), http.StatusSeeOther)
}

// local is an address at this outpost, whatever a form asked for.
func local(to string) string {
	if !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.ContainsAny(to, "\\\r\n\t") {
		return "/"
	}
	return to
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("name") == "brand.css" {
		s.brandCSS(w, r)
		return
	}
	s.asset(w, r, r.PathValue("name"), "public, max-age=31536000, immutable")
}

func (s *Server) asset(w http.ResponseWriter, r *http.Request, name, cache string) {
	v := r.URL.Query().Get("v")
	if name == "sw.js" {
		v = s.speak(r).v
	}
	a, ok := s.assetFor(name, v)
	if !ok {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", a.ctype)
	h.Set("Cache-Control", cache)
	h.Set("Vary", "Accept-Encoding")
	if name == "sw.js" {
		h.Set("Vary", "Accept-Encoding, Accept-Language, Cookie")
	}
	if name == "round.html" {
		h.Set("Content-Security-Policy", roundCSP)
	}
	b := a.raw
	if a.gz != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		b = a.gz
	}
	h.Set("Content-Length", fmt.Sprint(len(b)))
	w.Write(b)
}

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", s.home)
	m.HandleFunc("GET /static/{name}", s.static)
	m.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) { s.asset(w, r, "sw.js", "no-cache") })
	m.HandleFunc("GET /manifest.webmanifest", s.manifest)
	m.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) { s.asset(w, r, "icon.svg", "max-age=86400") })
	m.HandleFunc("POST /view", s.setView)

	m.HandleFunc("GET /branding/{name}", s.logo)
	m.HandleFunc("GET /contacts", s.contacts)
	m.HandleFunc("GET /images/{name}", s.image)

	m.HandleFunc("GET /new", s.newsPage)
	m.HandleFunc("GET /unconfirmed", s.unconfirmedPage)
	m.HandleFunc("POST /unconfirmed", s.unconfirmedSave)
	m.HandleFunc("GET /outposts", s.knownOutposts)
	m.HandleFunc("POST /outposts", s.hideOutpost)
	m.HandleFunc("GET /faces/{name}", s.awayPicture)
	m.HandleFunc("GET /search", s.search)
	m.HandleFunc("GET /library", s.libraryIndex)
	m.HandleFunc("GET /library/{path...}", s.libraryDoc)
	m.HandleFunc("GET /shelf/{kind}", s.shelfPage)
	m.HandleFunc("GET /cover/{path...}", s.cover)
	m.HandleFunc("GET /files/{path...}", s.libraryFile)
	m.HandleFunc("GET /read/{zim}/{$}", s.readMain)
	m.HandleFunc("GET /browse/{zim}", s.browse)
	m.HandleFunc("GET /read/{zim}/{ns}/{path...}", s.readArticle)
	m.HandleFunc("GET /zim/{zim}/{ns}/{path...}", s.rawArticle)
	m.HandleFunc("GET /archive/{name}", s.archiveFile)

	m.HandleFunc("GET /board", s.board)
	m.HandleFunc("POST /board", s.boardCreate)
	m.HandleFunc("GET /board/{id}", s.boardPost)
	m.HandleFunc("POST /board/{id}", s.boardReply)
	m.HandleFunc("GET /community/new", s.communityEdit)
	m.HandleFunc("POST /community", s.communitySave)
	m.HandleFunc("GET /community/{id}", s.communityPage)
	m.HandleFunc("GET /community/{id}/edit", s.communityEdit)
	m.HandleFunc("POST /community/{id}/pages", s.curate)
	m.HandleFunc("GET /signed/{id}", s.signedOriginal)
	m.HandleFunc("GET /board/{id}/edit", s.boardEdit)
	m.HandleFunc("POST /board/{id}/edit", s.boardEdit)
	m.HandleFunc("GET /history/{id}", s.history)
	m.HandleFunc("POST /react", s.reactTo)
	m.HandleFunc("GET /delete/{id}", s.deletePage)
	m.HandleFunc("GET /report/{id}", s.reportPage)
	m.HandleFunc("POST /report/{id}", s.reportPage)
	m.HandleFunc("POST /operator/reports", s.need(accounts.Moderator, s.reportsKeep))
	m.HandleFunc("POST /operator/looks", s.need(judges, s.lookSave))
	m.HandleFunc("POST /operator/agree", s.need(accounts.Steward, s.agree))
	m.HandleFunc("GET /who", s.whoPage)
	m.HandleFunc("GET /space", s.spacePage)
	m.HandleFunc("GET /decision/{id}", s.decisionPage)
	m.HandleFunc("POST /decision/{id}", s.decisionPage)
	m.HandleFunc("GET /keys", s.keys)
	m.HandleFunc("POST /own", s.own)
	m.HandleFunc("GET /code", s.useCode)
	m.HandleFunc("POST /code", s.useCode)
	m.HandleFunc("GET /account", s.account)
	m.HandleFunc("GET /people/{username}", s.person)
	m.HandleFunc("POST /people/{username}", s.need(judges, s.personSave))
	m.HandleFunc("GET /people/{username}/picture", s.face)
	m.HandleFunc("POST /account/picture", s.faceSave)
	m.HandleFunc("POST /account", s.accountChange)
	m.HandleFunc("POST /account/new", s.accountNew)
	m.HandleFunc("POST /account/sign-in", s.accountSignIn)
	m.HandleFunc("POST /account/sign-out", s.accountSignOut)
	m.HandleFunc("POST /account/recover", s.accountRecover)
	m.HandleFunc("POST /account/passkey/{step}", s.passkey)
	m.HandleFunc("GET /operator/certificate", s.need(accounts.Technician, s.certificate))
	m.HandleFunc("POST /operator/certificate", s.need(accounts.Technician, s.certificateSave))
	m.HandleFunc("GET /operator/town", s.need(accounts.Technician, s.town))
	m.HandleFunc("POST /operator/town", s.need(accounts.Technician, s.townSave))
	m.HandleFunc("GET /operator/town/file", s.need(accounts.Technician, s.townFile))
	m.HandleFunc("GET /operator/accounts", s.need(accounts.Steward, s.accountsPage))
	m.HandleFunc("GET /operator/accounts/{username}", s.need(accounts.Steward, s.rolesPage))
	m.HandleFunc("POST /operator/accounts", s.need(accounts.Steward, s.accountsSave))
	m.HandleFunc("POST /keys", s.keyAdd)

	m.HandleFunc("GET /maps", s.mapsPage)
	m.HandleFunc("GET /maps/tiles/{version}/{z}/{x}/{y}/{path...}", s.mapTile)
	m.HandleFunc("GET /maps/pack/{path...}", s.mapPack)
	m.HandleFunc("POST /maps/places", s.placeSave)
	m.HandleFunc("GET /maps/place/{id}", s.placePage)
	m.HandleFunc("GET /maps/places.gpx", s.placesGPX)
	m.HandleFunc("GET /maps/gpx/{id}", s.placeGPX)
	m.HandleFunc("GET /maps/places.geojson", s.placesGeoJSON)
	m.HandleFunc("POST /operator/places", s.need(accounts.Librarian, s.placesImport))
	m.HandleFunc("GET /operator/content/map", s.need(accounts.Librarian, s.contentMap))
	m.HandleFunc("POST /operator/content/map", s.need(accounts.Librarian, s.contentMapSave))
	m.HandleFunc("GET /operator/content/map/size", s.need(accounts.Librarian, s.mapSize))
	m.HandleFunc("GET /operator/content/map/find", s.need(accounts.Librarian, s.mapFind))
	m.HandleFunc("GET /operator/content/world/{version}/{z}/{x}/{y}", s.need(accounts.Librarian, s.worldTile))

	m.HandleFunc("GET /apps", s.appsPage)
	m.HandleFunc("GET /operator/backup", s.need(accounts.Technician, s.backupPage))
	m.HandleFunc("POST /operator/backup", s.need(accounts.Technician, s.backupMake))
	m.HandleFunc("POST /operator/backup/upload", s.need(accounts.Technician, s.backupUpload))
	m.HandleFunc("POST /operator/backup/do", s.need(accounts.Technician, s.backupDo))
	m.HandleFunc("GET /operator/files", s.need(accounts.Librarian, s.filesPage))
	m.HandleFunc("POST /operator/files/upload", s.need(accounts.Librarian, s.filesUpload))
	m.HandleFunc("GET /operator/books", s.need(accounts.Librarian, s.booksDuty))
	m.HandleFunc("POST /operator/books", s.need(accounts.Librarian, s.bookRules))
	m.HandleFunc("GET /operator/posts", s.need(accounts.Steward|accounts.Moderator, s.postsPage))
	m.HandleFunc("GET /operator/keys", s.need(accounts.Liaison, s.keysDuty))
	m.HandleFunc("GET /books/add", s.bookAdd)
	m.HandleFunc("POST /books/add", s.bookTake)
	m.HandleFunc("GET /books/remove", s.bookRemove)
	m.HandleFunc("POST /books/remove", s.bookRemove)
	m.HandleFunc("POST /operator/files/gather", s.need(accounts.Librarian, s.filesGather))
	m.HandleFunc("GET /operator/files/edit", s.need(accounts.Librarian, s.fileEdit))
	m.HandleFunc("POST /operator/files/edit", s.need(accounts.Librarian, s.fileEdit))
	m.HandleFunc("GET /book/file/{path...}", s.bookFile)
	m.HandleFunc("GET /book/{part}/{path...}", s.bookChapter)
	m.HandleFunc("GET /operator/apps", s.need(accounts.Technician, s.appsOperator))
	m.HandleFunc("POST /operator/apps", s.need(accounts.Technician, s.appsFetch))
	m.HandleFunc("POST /operator/apps/upload", s.need(accounts.Technician, s.appsUpload))
	m.HandleFunc("POST /operator/apps/remove", s.need(accounts.Technician, s.appsRemove))

	m.HandleFunc("GET /bulletins", s.bulletinsPage)
	m.HandleFunc("POST /bulletins", s.need(accounts.Announcer, s.bulletinSave))
	m.HandleFunc("GET /carry", s.carryPage)
	m.HandleFunc("POST /carry", s.carryDrop)
	m.HandleFunc("GET /carry/parcel", s.carryParcel)
	m.HandleFunc("GET /carry/pick-up", s.pickUp)
	m.HandleFunc("GET /carry/drop", s.dropOff)
	m.HandleFunc("GET /carry/genuine", s.genuine)
	m.HandleFunc("GET /menu", func(w http.ResponseWriter, r *http.Request) { s.render(w, r, 200, "menu", "More", "menu", nil) })
	m.HandleFunc("GET /carry/read", s.carryRead)
	m.HandleFunc("GET /write", s.writePage)
	m.HandleFunc("GET /operator/outposts", s.need(accounts.Liaison, s.outpostsPage))
	m.HandleFunc("POST /operator/outposts", s.need(accounts.Liaison, s.outpostsSave))
	m.HandleFunc("GET /operator/links", s.need(accounts.Liaison, s.linksPage))
	m.HandleFunc("POST /operator/links", s.need(accounts.Liaison, s.linksSave))

	m.HandleFunc("GET /offline", s.offline)
	m.HandleFunc("GET /export", s.export)
	m.HandleFunc("GET /outpost-ca.crt", s.caCert)
	m.HandleFunc("GET /setup", s.setup)
	m.HandleFunc("GET /welcome", s.welcome)
	m.HandleFunc("POST /welcome", s.welcome)
	m.HandleFunc("GET /pi", s.piPage)
	m.HandleFunc("POST /pi", s.piCard)
	m.HandleFunc("GET /pi/files/{name}", s.cardFile)
	m.HandleFunc("POST /operator/pi", s.need(accounts.Technician, s.cardGet))
	m.HandleFunc("POST /operator/pi/upload", s.need(accounts.Technician, s.cardUpload))
	m.HandleFunc("GET /operator/card", s.need(accounts.Technician, s.cardPage))
	m.HandleFunc("POST /operator/card", s.need(accounts.Technician, s.cardWrite))
	m.HandleFunc("GET /operator/first", s.need(accounts.Steward, s.first))
	m.HandleFunc("POST /operator/first", s.need(accounts.Steward, s.firstSave))
	m.HandleFunc("GET /operator/load", s.need(accounts.Technician, s.loadPage))
	m.HandleFunc("GET /operator/host", s.need(accounts.Technician, s.hostPage))
	m.HandleFunc("POST /operator/host", s.need(accounts.Technician, s.hostSave))
	m.HandleFunc("GET /resources", s.resources)
	m.HandleFunc("GET /resources/{id}", s.resource)
	m.HandleFunc("GET /resources/print", s.printPage)
	m.HandleFunc("POST /resources/print", s.printOut)
	m.HandleFunc("POST /resources", s.need(accounts.Steward|accounts.Technician, s.resourcesSave))
	m.HandleFunc("GET /docs/{name}", s.guidePage)
	m.HandleFunc("GET /docs/images/{name}", s.guidePicture)
	m.HandleFunc("GET /docs", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/kit", http.StatusSeeOther) })
	m.HandleFunc("GET /kit", s.kit)
	m.HandleFunc("GET /kit/{name}", s.kitFile)

	m.HandleFunc("GET /operator", s.operator)
	m.HandleFunc("POST /operator/login", s.login)
	m.HandleFunc("POST /operator/logout", s.logout)
	m.HandleFunc("POST /operator/view", s.operatorView)
	m.HandleFunc("POST /operator/moderate", s.moderate)
	m.HandleFunc("POST /operator/rescan", s.need(accounts.Librarian, s.rescan))
	m.HandleFunc("POST /operator/plugin", s.need(accounts.Technician, s.pluginToggle))
	m.HandleFunc("GET /operator/plugins", s.need(accounts.Technician, s.pluginsPage))
	m.HandleFunc("POST /operator/plugins", s.need(accounts.Technician, s.pluginInstall))
	m.HandleFunc("GET /operator/plugins/file", s.need(accounts.Technician, s.pluginDownload))
	m.HandleFunc("GET /operator/branding", s.need(accounts.Steward|accounts.Announcer, s.brandingForm))
	m.HandleFunc("POST /operator/branding", s.need(accounts.Steward|accounts.Announcer, s.brandingSave))
	m.HandleFunc("GET /operator/content", s.need(accounts.Librarian, s.contentPage))
	m.HandleFunc("POST /operator/content", s.need(accounts.Librarian, s.contentAdd))
	m.HandleFunc("POST /operator/content/job", s.need(accounts.Librarian, s.contentJob))
	m.HandleFunc("POST /operator/content/index", s.need(accounts.Librarian, s.contentIndex))

	m.HandleFunc("/x/{id}/{path...}", s.pluginPage)
	s.apiRoutes(m)
	m.HandleFunc("/", s.notFound)

	// Rejects forms submitted from other sites or from sandboxed archive pages.
	cross := http.NewCrossOriginProtection()
	cross.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "This form was sent from another site, so it was refused.", http.StatusForbidden)
	}))
	// A runner's app may hand over a parcel from the address of another outpost.
	// Anyone can deliver one, but it must not count as sent by whoever is signed
	// in here.
	other := http.NewCrossOriginProtection()
	cross.AddInsecureBypassPattern("POST /api/v1/parcels")
	checked := cross.Handler(m)
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/parcels" && other.Check(r) != nil {
			r.Header.Del("Cookie")
		}
		checked.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = s.behindProxy(r)
		if s.probe(w, r) {
			return
		}
		r = s.withTongue(r)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		if !s.rightOutpost(w, r) {
			return
		}
		if s.demoRefuses(w, r) {
			return
		}
		if r.Method == http.MethodPost {
			limit := int64(256 << 10)
			if takesPictures(r) {
				limit = maxUpload
				// Photos can take a while over a weak signal.
				http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Minute))
			}
			if r.URL.Path == "/operator/town" { // a file with a part for every outpost
				limit = 2 << 20
			}
			if isParcel(r) || isLarge(r) {
				r.Body = steady{r.Body, http.NewResponseController(w)}
			} else {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
		}
		if r.Method == http.MethodGet { // before it is made, so that nothing is missed
			r.Header.Set(livePulse, s.pulse())
		} else {
			r.Header.Del(livePulse)
			defer s.changed(r)
		}
		inner.ServeHTTP(w, r)
	})
}

func (s *Server) manifest(w http.ResponseWriter, r *http.Request) {
	c := s.config()
	icons := []map[string]string{
		{"src": "/static/icon.svg", "sizes": "any", "type": "image/svg+xml", "purpose": "any"},
		{"src": "/static/icon-192.png", "sizes": "192x192", "type": "image/png"},
		{"src": "/static/icon-512.png", "sizes": "512x512", "type": "image/png"},
	}
	if i := s.logoIcon(c.Branding.Logo); i != nil {
		icons = []map[string]string{i}
	}
	b, _ := json.Marshal(map[string]any{
		"name": c.Name, "short_name": c.Name, "start_url": "/", "scope": "/", "display": "standalone",
		"background_color": "#e9eee9", "theme_color": c.Branding.Theme(), "icons": icons,
		// On computers, a parcel can then be opened with the app.
		"file_handlers": []any{map[string]any{"action": "/carry/read", "accept": map[string]any{"application/x-tar": []string{".parcel"}}}},
	})
	w.Header().Set("Content-Type", "application/manifest+json")
	send(w, r, 200, b)
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// limiter allows short bursts per address, then slows them down.
type limiter struct {
	mu     sync.Mutex
	m      map[string]*bucket
	tidied time.Time
}

type bucket struct {
	left float64
	at   time.Time
}

func (l *limiter) allow(key string, burst, perMinute float64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.m == nil {
		l.m = map[string]*bucket{}
	}
	if len(l.m) > 5000 && now.Sub(l.tidied) > 10*time.Second {
		l.tidied = now
		for k, b := range l.m { // nothing here takes longer than this to fill up again
			if now.Sub(b.at) > 10*time.Minute {
				delete(l.m, k)
			}
		}
		if len(l.m) > 100000 {
			l.m = map[string]*bucket{}
		}
	}
	b := l.m[key]
	if b == nil {
		b = &bucket{burst, now}
		l.m[key] = b
	}
	b.left = min(burst, b.left+now.Sub(b.at).Minutes()*perMinute)
	b.at = now
	if b.left < 1 {
		return false
	}
	b.left--
	return true
}
