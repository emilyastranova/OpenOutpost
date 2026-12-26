// Package plugins runs JavaScript plugins inside the server.
//
// A plugin is a folder holding plugin.json and main.js. Its code sees only
// the "outpost" object, and only the parts its manifest asks for and the
// operator agreed to. It has no file, network or process access. Calls are
// time-limited, but memory is not, so plugins should still come from someone
// the operator trusts. docs/PLUGINS.md is the authoring guide.
package plugins

import (
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/lang"
	"openoutpost/internal/library"
	"openoutpost/internal/store"

	"github.com/dop251/goja"
)

const (
	APIVersion = 1
	callLimit  = 3 * time.Second
	maxStorage = 8 << 20
)

//go:embed owner.js
var ownerJS string

// Permissions a manifest can request, in the words shown to the operator.
var Permissions = map[string]string{
	"storage":         "Keep its own data on this outpost",
	"board.read":      "Read the board",
	"board.write":     "Post to the board",
	"library.search":  "Search the library",
	"search.provide":  "Add its own results to search",
	"accounts":        "See the name, pronouns and first contact method of whoever is signed in, and let people own what they add",
	"map.read":        "See the names of places on the map",
	"news.provide":    "Add to What's new and Coming up",
	"share":           "Send its entries to other outposts, and show theirs",
	"links":           "Add a way to exchange news with other outposts",
	"sound":           "Use the speaker and microphone of this outpost, while one of its links is on",
	"devices":         "Use the serial port or address that you enter for its links",
	"browser.scripts": "Run its own scripts in visitors' browsers, which gives it full control of the pages they see",
}

type Manifest struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	API         int      `json:"api"`
	Permissions []string `json:"permissions"`
}

// Host is what the server offers to plugins.
type Host interface {
	PluginPosts(limit int) []map[string]any
	PluginCreatePost(plugin, title, body, category string) (string, error)
	PluginSearch(q string, limit int) []map[string]any
	PluginShared(plugin string) []map[string]any // entries from other outposts
	PluginAccounts(names string) ([]string, error)
	PluginUsernames(ids []string) string
	PluginPerson(id string) *User
	PluginPlaces() []map[string]any
	PluginMentions(code string) library.Finder
	PluginNameFree(name string, user, operator bool) error
}

type Page struct {
	Path, Title string
	Nav         bool
	Keep        []string      // more pages that every device keeps for use out of range
	Carry       string        // name of a way to carry news, listed under Carry updates
	About       string        // what is good about it
	Offline     bool          // offered for saving and downloading
	also        goja.Callable // lists further pages to save with it
}

type Plugin struct {
	Manifest
	FS      fs.FS // its folder
	Enabled bool
	Error   string

	Installed bool   // added by the operator, and not part of the program
	Previous  string // version before the last update

	run *instance
}

// in adds the texts of the plugin itself, from lang/es.json and so on.
func (p *Plugin) in(l *lang.Language) *lang.Language {
	if l == nil || p.run == nil {
		return l
	}
	if x, ok := p.run.langs.Load(l.Code); ok && x.([2]*lang.Language)[0] == l {
		return x.([2]*lang.Language)[1]
	}
	out := l
	if b, err := fs.ReadFile(p.FS, "lang/"+l.Code+".json"); err == nil {
		if own, err := lang.Read(l.Code+".json", b); err != nil {
			log.Printf("plugin %s: %v", p.ID, err)
		} else {
			out = l.With(own)
		}
	}
	p.run.langs.Store(l.Code, [2]*lang.Language{l, out})
	return out
}

// ownerCode is the script that comes with "accounts", ready to translate.
var ownerCode = sync.OnceValue(func() string {
	s, err := lang.Plugin("owner.js", ownerJS)
	if err != nil {
		panic(err)
	}
	return strings.ReplaceAll(s, "outpost.t(", "o.t(") // its name for it in there
})

func (p Plugin) Can(perm string) bool {
	for _, x := range p.Permissions {
		if x == perm {
			return true
		}
	}
	return false
}

func (p Plugin) PermissionText() []string {
	var out []string
	for _, x := range p.Permissions {
		out = append(out, Permissions[x])
	}
	return out
}

type Manager struct {
	home    string  // folder for those the operator adds
	dirs    []fs.FS // the first one is home
	dataDir string
	host    Host

	Static func(name string, l *lang.Language) string // address of one of the outpost's own scripts or styles

	mu     sync.RWMutex
	list   []*Plugin
	change sync.Mutex // held while plugins are added, updated or removed
}

func New(home string, dirs []fs.FS, dataDir string, host Host) *Manager {
	return &Manager{home: home, dirs: dirs, dataDir: dataDir, host: host}
}

var validID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

func manifestID(b []byte) (string, error) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return "", fmt.Errorf("plugin.json: %w", err)
	}
	if !validID.MatchString(m.ID) {
		return "", errors.New("plugin.json: id must use only a-z, 0-9 and -")
	}
	return m.ID, nil
}

func readManifest(dir fs.FS, name string) (Manifest, error) {
	var m Manifest
	b, err := fs.ReadFile(dir, "plugin.json")
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("plugin.json: %w", err)
	}
	if m.Name == "" {
		m.Name = m.ID
	}
	if !validID.MatchString(m.ID) || m.ID != name {
		return m, errors.New("plugin.json: id must match the folder name and use only a-z, 0-9 and -")
	}
	if m.API != APIVersion {
		return m, fmt.Errorf("needs plugin API %d, this outpost has %d", m.API, APIVersion)
	}
	for _, p := range m.Permissions {
		if Permissions[p] == "" {
			return m, fmt.Errorf("plugin.json: unknown permission %q", p)
		}
	}
	return m, nil
}

func (m *Manager) List() []*Plugin {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.list
}

func (m *Manager) Get(id string) *Plugin {
	for _, p := range m.List() {
		if p.ID == id && p.run != nil {
			return p
		}
	}
	return nil
}

// OfflinePage is a plugin page that people can take with them.
type OfflinePage struct {
	Title, URL string
	Plugin     *Plugin
	Path       string
	Also       []SavedPage
}

// SavedPage is a page to save along with an offline page.
type SavedPage struct {
	URL, Version string
	Time         int64 // in seconds
}

func (m *Manager) OfflinePages(hide map[string]bool) []OfflinePage {
	var out []OfflinePage
	for _, p := range m.List() {
		if p.run == nil {
			continue
		}
		for _, pg := range p.run.pages {
			if pg.Offline {
				o := OfflinePage{Title: pg.Title, URL: "/x/" + p.ID + pg.Path, Plugin: p, Path: pg.Path}
				if pg.also != nil {
					for _, x := range p.objects(pg.also, "pages", hide, nil) {
						o.Also = append(o.Also, SavedPage{p.link(x["path"]), str(x["version"]), number(x["time"]) / 1000})
					}
				}
				out = append(out, o)
			}
		}
	}
	return out
}

// Way is a way for runners to carry news, besides a file.
type Way struct{ Plugin, Name, About, URL string }

func (m *Manager) Ways() (out []Way) {
	for _, p := range m.List() {
		if p.run == nil {
			continue
		}
		for _, pg := range p.run.pages {
			if pg.Carry != "" {
				out = append(out, Way{p.ID, pg.Carry, pg.About, p.link(pg.Path)})
			}
		}
	}
	return
}

// Kept lists the pages that every device should have out of range.
func (m *Manager) Kept() (out []string) {
	for _, w := range m.Ways() {
		out = append(out, w.URL)
	}
	for _, p := range m.List() {
		if p.run == nil {
			continue
		}
		for _, pg := range p.run.pages {
			for _, k := range pg.Keep {
				out = append(out, p.link(k))
			}
		}
	}
	return
}

// NavLink is a plugin page shown in the site menu.
type NavLink struct{ Title, URL string }

func (m *Manager) Nav(l *lang.Language) []NavLink {
	var out []NavLink
	for _, p := range m.List() {
		if p.run == nil {
			continue
		}
		for _, pg := range p.run.pages {
			if pg.Nav {
				out = append(out, NavLink{p.in(l).Text(pg.Title), "/x/" + p.ID + pg.Path})
			}
		}
	}
	return out
}

type Result struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
	Plugin  string `json:"plugin"`
}

// Search collects results from plugins that provide them.
// Search leaves out what came from the outposts in hide, given by code. So do
// News, Upcoming and Handle.
func (m *Manager) Search(q string, hide map[string]bool, l *lang.Language) []Result {
	var out []Result
	for _, p := range m.List() {
		if p.run == nil || p.run.search == nil {
			continue
		}
		v, err := p.run.callFor(p.run.search, q, hide, p.in(l))
		if err != nil {
			log.Printf("plugin %s: search: %v", p.ID, err)
			continue
		}
		out = append(out, p.results(v, 10)...)
	}
	return out
}

func (p *Plugin) results(v any, most int) (out []Result) {
	items, _ := v.([]any)
	for i, it := range items {
		o, _ := it.(map[string]any)
		if o == nil || i >= most {
			continue
		}
		// Results can only point into the plugin's own pages.
		out = append(out, Result{str(o["title"]), "/x/" + p.ID + "/" + strings.TrimLeft(str(o["path"]), "/"), str(o["snippet"]), p.Name})
	}
	return
}

// link points into the plugin's own pages, whatever it was given.
func (p *Plugin) link(path any) string { return "/x/" + p.ID + "/" + strings.TrimLeft(str(path), "/") }

func (p *Plugin) objects(fn goja.Callable, what string, hide map[string]bool, l *lang.Language) (out []map[string]any) {
	v, err := p.run.callFor(fn, nil, hide, l)
	if err != nil {
		log.Printf("plugin %s: %s: %v", p.ID, what, err)
	}
	list, _ := v.([]any)
	for i, x := range list {
		if o, _ := x.(map[string]any); o != nil && i < 1000 {
			out = append(out, o)
		}
	}
	return
}

func number(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	}
	return 0
}

// News is something new in a plugin.
type News struct {
	Key, Kind, Title, URL, Text, HTML string
	Changed                           int64 // when it was added, changed or arrived, in seconds
	From                              string
	Trusted                           bool
	By                                string // the account that added it, if any
}

func (m *Manager) News(hide map[string]bool, l *lang.Language) []News {
	var out []News
	for _, p := range m.List() {
		if p.run == nil || p.run.news == nil {
			continue
		}
		for _, o := range p.objects(p.run.news, "news", hide, p.in(l)) {
			n := News{Key: "x:" + p.ID + ":" + str(o["id"]), Kind: str(o["kind"]), Title: str(o["title"]), URL: p.link(o["path"]), Text: str(o["text"]), HTML: str(o["html"]), Changed: number(o["changed"]) / 1000, From: str(o["from"]), By: str(o["by"])}
			n.Trusted, _ = o["trusted"].(bool)
			if n.Kind == "" {
				n.Kind = p.Name
			}
			out = append(out, n)
		}
	}
	return out
}

// Soon is something about to happen, such as an event.
type Soon struct{ Title, URL, Day, Text string }

func (m *Manager) Upcoming(hide map[string]bool, l *lang.Language) []Soon {
	var out []Soon
	for _, p := range m.List() {
		if p.run != nil && p.run.soon != nil {
			for _, o := range p.objects(p.run.soon, "upcoming", hide, p.in(l)) {
				out = append(out, Soon{str(o["title"]), p.link(o["path"]), str(o["day"]), str(o["text"])})
			}
		}
	}
	return out
}

// Mine collects what an account has added in plugins.
func (m *Manager) Mine(account string, l *lang.Language) []Result {
	var out []Result
	for _, p := range m.List() {
		if p.run == nil || p.run.mine == nil {
			continue
		}
		v, err := p.run.callFor(p.run.mine, account, nil, p.in(l))
		if err != nil {
			log.Printf("plugin %s: list: %v", p.ID, err)
			continue
		}
		out = append(out, p.results(v, 200)...)
	}
	return out
}

// Entry is something a plugin shares with other outposts.
type Entry struct {
	Plugin, ID string
	Time       int64 // in milliseconds, if the entry has one
	Until      int64 // when it ends everywhere, or 0
	Value      json.RawMessage
}

const maxShared = 32 << 10 // for one entry

// Shared collects what plugins offer to other outposts. The second result
// lists the plugins that answered, so silence is not mistaken for deletion.
func (m *Manager) Shared() ([]Entry, map[string]bool) {
	var out []Entry
	answered := map[string]bool{}
	for _, p := range m.List() {
		if p.run == nil || p.run.share == nil {
			continue
		}
		v, err := p.run.call(p.run.share, nil)
		list, ok := v.([]any)
		if err != nil || !ok {
			log.Printf("plugin %s: sharing: %v", p.ID, err)
			continue
		}
		answered[p.ID] = true
		for _, x := range list {
			o, _ := x.(map[string]any)
			b, err := json.Marshal(o["data"])
			id := str(o["id"])
			if o == nil || err != nil || id == "" || len(id) > 100 || len(b) > maxShared {
				continue
			}
			t, _ := o["time"].(int64)
			out = append(out, Entry{Plugin: p.ID, ID: id, Time: t, Until: number(o["until"]), Value: b})
		}
	}
	return out, answered
}

// Emit tells plugins about an event without making the caller wait.
func (m *Manager) Emit(event string, data any) {
	for _, p := range m.List() {
		if p.run == nil {
			continue
		}
		for _, fn := range p.run.events[event] {
			go func() {
				if _, err := p.run.call(fn, data); err != nil {
					log.Printf("plugin %s: %s: %v", p.ID, event, err)
				}
			}()
		}
	}
}

type Request struct {
	Method   string            `json:"method"`
	Path     string            `json:"path"`
	Query    map[string]string `json:"query"`
	Form     map[string]string `json:"form"`
	Body     string            `json:"body"`
	Operator bool              `json:"operator"` // a moderator, who may change any entry
	Roles    []string          `json:"roles"`    // every role they act with
	User     *User             `json:"user"`     // the account signed in, with the "accounts" permission
	Download bool              `json:"download"` // the page is going into a file, so leave out forms
	From     int64             `json:"from"`     // with download: only what was added between these
	To       int64             `json:"to"`       // moments, in milliseconds. 0 means no limit
	Code     string            `json:"-"`        // a guest's code, which plugins see only as a hash:
	Guest    string            `json:"guest"`    // the same as outpost.hash(code)
	Hide     map[string]bool   `json:"-"`        // codes of outposts the visitor does not want to see
	Lang     *lang.Language    `json:"-"`        // nil for English
}

// User is an account as plugins see it.
type User struct {
	ID       string `json:"id"`
	Name     string `json:"name"` // the one to show
	Username string `json:"username"`
	Pronouns string `json:"pronouns"`
	Picture  string `json:"picture"` // its address, or ""
	Contact  string `json:"contact"` // the first way to reach them, for filling in forms
}

type Response struct {
	Status      int
	Title       string
	HTML        string // placed inside the site layout
	Body        string // sent as is, with ContentType
	ContentType string
	Redirect    string
	Download    string // file name, if Body is a file to keep
}

// Handle runs the plugin page matching the request path.
// hash is how a plugin keeps a code. It differs from plugin to plugin.
func (p *Plugin) hash(s string) string {
	h := sha256.Sum256([]byte(p.ID + "\x00" + s))
	return hex.EncodeToString(h[:])
}

func (p *Plugin) Handle(r Request) (Response, error) {
	h, ok := p.run.handlers[r.Path]
	if !ok {
		return Response{Status: 404}, nil
	}
	if r.Code != "" {
		r.Guest = p.hash(strings.ToLower(r.Code))
	}
	v, err := p.run.callFor(h.fn, r, r.Hide, p.in(r.Lang))
	if err != nil {
		return Response{}, err
	}
	res := Response{Status: 200, Title: p.in(r.Lang).Text(h.page.Title)}
	if s, ok := v.(string); ok {
		res.HTML = s
		return res, nil
	}
	o, _ := v.(map[string]any)
	if o == nil {
		return res, errors.New("page returned neither a string nor an object")
	}
	switch n := o["status"].(type) {
	case int64:
		if n >= 200 && n <= 599 {
			res.Status = int(n)
		}
	}
	if t := str(o["title"]); t != "" {
		res.Title = t
	}
	if to := str(o["redirect"]); to != "" {
		res.Redirect = "/x/" + p.ID + "/" + strings.TrimLeft(to, "/")
	} else if j, ok := o["json"]; ok {
		b, err := json.Marshal(j)
		if err != nil {
			return res, err
		}
		res.Body, res.ContentType = string(b), "application/json"
	} else if n := str(o["download"]); n != "" {
		res.Body, res.ContentType, res.Download = str(o["text"]), "application/octet-stream", n
		if strings.HasSuffix(n, ".ics") { // so phones offer to add it to their calendar
			res.ContentType = "text/calendar; charset=utf-8"
		}
	} else if t, ok := o["text"]; ok {
		res.Body, res.ContentType = str(t), "text/plain; charset=utf-8"
	} else {
		res.HTML = str(o["html"])
	}
	return res, nil
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

type handler struct {
	page Page
	fn   goja.Callable
}

// instance is one running plugin. The interpreter is single-threaded, so mu
// serialises every call into it.
type instance struct {
	mu       sync.Mutex
	vm       *goja.Runtime
	parse    goja.Callable
	pages    []Page
	handlers map[string]handler
	events   map[string][]goja.Callable
	search   goja.Callable
	share    goja.Callable
	mine     goja.Callable
	news     goja.Callable
	soon     goja.Callable
	data     map[string]json.RawMessage
	dataFile string
	hide     map[string]bool // during a call: outposts to leave out
	lang     *lang.Language  // and the language to answer in
	closed   bool
	links    []*linkKind
	langs    sync.Map // translations that come with it, by code
}

func (in *instance) limited(f func() (goja.Value, error)) (goja.Value, error) {
	return in.within(callLimit, f)
}

func (in *instance) within(limit time.Duration, f func() (goja.Value, error)) (goja.Value, error) {
	fired := make(chan struct{})
	t := time.AfterFunc(limit, func() {
		in.vm.Interrupt("took longer than " + limit.String())
		close(fired)
	})
	v, err := f()
	if !t.Stop() {
		<-fired
	}
	in.vm.ClearInterrupt()
	return v, err
}

func (in *instance) call(fn goja.Callable, arg any) (any, error) {
	return in.callFor(fn, arg, nil, nil)
}

func (in *instance) callFor(fn goja.Callable, arg any, hide map[string]bool, l *lang.Language) (out any, err error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return nil, errStopped
	}
	in.hide, in.lang = hide, l
	defer func() { in.hide, in.lang = nil, nil }()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("crashed: %v", r)
		}
	}()
	v, err := in.limited(func() (goja.Value, error) { return fn(goja.Undefined(), in.js(arg)) })
	if err != nil || v == nil {
		return nil, err
	}
	return v.Export(), nil
}

// js hands plain copies to the plugin, so it never holds live Go values.
func (in *instance) js(v any) goja.Value {
	b, err := json.Marshal(v)
	if err != nil {
		return goja.Null()
	}
	out, err := in.parse(goja.Undefined(), in.vm.ToValue(string(b)))
	if err != nil {
		return goja.Null()
	}
	return out
}

func (m *Manager) start(p *Plugin) (*instance, error) {
	src, err := fs.ReadFile(p.FS, "main.js")
	if err != nil {
		return nil, err
	}
	// Each text in it is looked up when it is used, so it needs no changes to
	// be translated.
	code, err := lang.Plugin(p.ID+"/main.js", string(src))
	if err != nil {
		return nil, err
	}
	prog, err := goja.Compile(p.ID+"/main.js", code, true)
	if err != nil {
		return nil, err
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(500)
	in := &instance{vm: vm, handlers: map[string]handler{}, events: map[string][]goja.Callable{},
		data: map[string]json.RawMessage{}, dataFile: filepath.Join(m.dataDir, p.ID+".json")}
	in.parse, _ = goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("parse"))
	stringify, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("stringify"))

	fail := func(format string, a ...any) { panic(vm.NewGoError(fmt.Errorf(format, a...))) }
	need := func(perm string) {
		if !p.Can(perm) {
			fail("add %q to permissions in plugin.json to use this", perm)
		}
	}
	fnArg := func(v goja.Value) goja.Callable {
		fn, ok := goja.AssertFunction(v)
		if !ok {
			fail("expected a function")
		}
		return fn
	}
	limit := func(v goja.Value) int {
		if n := int(v.ToInteger()); n > 0 && n <= 100 {
			return n
		}
		return 20
	}

	api := vm.NewObject()
	api.Set("id", p.ID)
	api.Set("version", APIVersion)
	api.Set("log", func(s string) { log.Printf("plugin %s: %s", p.ID, s) })
	api.Set("escape", clean.Escape)
	api.Set("t", func(s string) string { return in.lang.HTML(s) })
	api.Set("lang", func() string {
		if in.lang == nil {
			return "en"
		}
		return in.lang.Code
	})
	api.Set("markdown", func(s, from string) string {
		return clean.HTML(library.PostedBy(s, m.host.PluginMentions(from)), nil).HTML
	})
	api.DefineAccessorProperty("markdownHelp", vm.ToValue(func() string { return in.lang.HTML(library.MarkdownHelp()) }), nil, goja.FLAG_FALSE, goja.FLAG_TRUE)
	api.Set("url", func(path string, q map[string]string) string {
		v := url.Values{}
		for k, s := range q {
			v.Set(k, s)
		}
		u := "/x/" + p.ID + "/" + strings.TrimLeft(path, "/")
		if len(v) > 0 {
			u += "?" + v.Encode()
		}
		return u
	})
	// token and hash let a plugin hand someone a code for changing their own
	// entry later, without storing the code itself.
	api.Set("token", func() string {
		const letters = "abcdefghjkmnpqrstuvwxyz23456789"
		b := make([]byte, 10)
		rand.Read(b)
		for i := range b {
			b[i] = letters[int(b[i])%len(letters)]
		}
		return string(b[:5]) + "-" + string(b[5:])
	})
	api.Set("hash", func(s string) string {
		return p.hash(s)
	})
	api.Set("static", func(name string) string {
		if m.Static == nil {
			return "/static/" + name
		}
		return m.Static(name, in.lang)
	})
	api.Set("asset", func(name string) string {
		if strings.ContainsAny(name, `/\`) {
			fail("give only the name of a file in assets")
		}
		b, err := fs.ReadFile(p.FS, "assets/"+name)
		if err != nil {
			fail("there is no file %q in assets", name)
		}
		return string(b)
	})
	api.Set("page", func(c goja.FunctionCall) goja.Value {
		pg := Page{Path: "/" + strings.Trim(c.Argument(0).String(), "/"), Title: p.Name}
		if o, ok := c.Argument(1).Export().(map[string]any); ok {
			if t := str(o["title"]); t != "" {
				pg.Title = t
			}
			pg.Nav, _ = o["nav"].(bool)
			pg.Offline, _ = o["offline"].(bool)
			pg.Carry, pg.About = str(o["carry"]), str(o["about"])
			list, _ := o["keep"].([]any)
			for _, x := range list {
				if k := str(x); strings.HasPrefix(k, "/") && !strings.ContainsAny(k, " \t\n") && len(pg.Keep) < 10 {
					pg.Keep = append(pg.Keep, k)
				}
			}
			if a := c.Argument(1).ToObject(vm).Get("also"); a != nil && !goja.IsUndefined(a) {
				pg.also = fnArg(a)
			}
		}
		in.handlers[pg.Path] = handler{pg, fnArg(c.Argument(2))}
		in.pages = append(in.pages, pg)
		return goja.Undefined()
	})
	api.Set("on", func(c goja.FunctionCall) goja.Value {
		name := c.Argument(0).String()
		if name != "post.created" {
			fail("unknown event %q", name)
		}
		need("board.read")
		in.events[name] = append(in.events[name], fnArg(c.Argument(1)))
		return goja.Undefined()
	})

	board := vm.NewObject()
	board.Set("list", func(c goja.FunctionCall) goja.Value {
		need("board.read")
		return in.js(m.host.PluginPosts(limit(c.Argument(0))))
	})
	board.Set("create", func(c goja.FunctionCall) goja.Value {
		need("board.write")
		o, _ := c.Argument(0).Export().(map[string]any)
		id, err := m.host.PluginCreatePost(p.Name, str(o["title"]), str(o["body"]), str(o["category"]))
		if err != nil {
			fail("%v", err)
		}
		return vm.ToValue(id)
	})
	api.Set("board", board)

	lib := vm.NewObject()
	lib.Set("search", func(c goja.FunctionCall) goja.Value {
		need("library.search")
		return in.js(m.host.PluginSearch(c.Argument(0).String(), limit(c.Argument(1))))
	})
	api.Set("library", lib)

	search := vm.NewObject()
	search.Set("provide", func(c goja.FunctionCall) goja.Value {
		need("search.provide")
		in.search = fnArg(c.Argument(0))
		return goja.Undefined()
	})
	api.Set("search", search)

	provide := func(perm string, to *goja.Callable) func(goja.FunctionCall) goja.Value {
		return func(c goja.FunctionCall) goja.Value {
			need(perm)
			*to = fnArg(c.Argument(0))
			return goja.Undefined()
		}
	}
	news, soon := vm.NewObject(), vm.NewObject()
	news.Set("provide", provide("news.provide", &in.news))
	soon.Set("provide", provide("news.provide", &in.soon))
	api.Set("news", news)
	api.Set("upcoming", soon)
	api.Set("places", func() goja.Value {
		need("map.read")
		return in.js(m.host.PluginPlaces())
	})

	share := vm.NewObject()
	share.Set("provide", func(c goja.FunctionCall) goja.Value {
		need("share")
		in.share = fnArg(c.Argument(0))
		return goja.Undefined()
	})
	share.Set("others", func(c goja.FunctionCall) goja.Value {
		need("share")
		l := m.host.PluginShared(p.ID)
		if len(in.hide) > 0 {
			l = slices.DeleteFunc(l, func(e map[string]any) bool { return in.hide[str(e["code"])] })
		}
		return in.js(l)
	})
	api.Set("share", share)

	links := vm.NewObject()
	links.Set("provide", func(c goja.FunctionCall) goja.Value {
		need("links")
		o, ok := c.Argument(0).(*goja.Object)
		if !ok {
			fail("expected an object")
		}
		if err := p.provideLink(in, o); err != nil {
			fail("%v", err)
		}
		return goja.Undefined()
	})
	api.Set("link", links)
	api.Set("sound", soundTools(vm))

	if p.Can("accounts") {
		v, err := vm.RunScript("owner.js", ownerCode())
		if err != nil {
			return nil, err
		}
		host := vm.NewObject()
		host.Set("find", func(names string) goja.Value {
			ids, err := m.host.PluginAccounts(names)
			if err != nil {
				return in.js(map[string]string{"error": strings.ToUpper(err.Error()[:1]) + err.Error()[1:] + "."})
			}
			return in.js(map[string]any{"ids": append([]string{}, ids...)})
		})
		host.Set("usernames", func(ids []string) string { return m.host.PluginUsernames(ids) })
		host.Set("person", func(id string) goja.Value {
			u := m.host.PluginPerson(id)
			if u == nil {
				return goja.Null()
			}
			return in.js(u)
		})
		host.Set("nameFree", func(name string, user, operator bool) string {
			if err := m.host.PluginNameFree(name, user, operator); err != nil {
				return strings.ToUpper(err.Error()[:1]) + err.Error()[1:] + "."
			}
			return ""
		})
		setup, _ := goja.AssertFunction(v)
		if _, err := setup(goja.Undefined(), api, host); err != nil {
			return nil, err
		}
		api.Get("owner").ToObject(vm).Set("list", func(c goja.FunctionCall) goja.Value {
			in.mine = fnArg(c.Argument(0))
			return goja.Undefined()
		})
	}

	if p.Can("storage") {
		if b, err := os.ReadFile(in.dataFile); err == nil {
			if err := json.Unmarshal(b, &in.data); err != nil {
				return nil, fmt.Errorf("saved data is damaged (%s): %w", in.dataFile, err)
			}
		}
	}
	save := func() {
		b, err := json.Marshal(in.data)
		if err == nil && len(b) > maxStorage {
			err = errors.New("storage is full (8 MB)")
		}
		if err == nil {
			err = os.MkdirAll(m.dataDir, 0o755)
		}
		if err == nil {
			err = store.WriteFile(in.dataFile, b, 0o644)
		}
		if err != nil {
			fail("%v", err)
		}
	}
	// put undoes the change in memory if it could not be saved.
	put := func(key string, v json.RawMessage) {
		old, had := in.data[key]
		defer func() {
			if r := recover(); r != nil {
				delete(in.data, key)
				if had {
					in.data[key] = old
				}
				panic(r)
			}
		}()
		if v == nil {
			delete(in.data, key)
		} else {
			in.data[key] = v
		}
		save()
	}
	st := vm.NewObject()
	st.Set("get", func(c goja.FunctionCall) goja.Value {
		need("storage")
		if v, ok := in.data[c.Argument(0).String()]; ok {
			return in.js(v)
		}
		if len(c.Arguments) > 1 {
			return c.Argument(1)
		}
		return goja.Null()
	})
	st.Set("set", func(c goja.FunctionCall) goja.Value {
		need("storage")
		v, err := stringify(goja.Undefined(), c.Argument(1))
		if err != nil {
			panic(err)
		}
		if goja.IsUndefined(v) {
			fail("that value cannot be stored")
		}
		put(c.Argument(0).String(), json.RawMessage(v.String()))
		return goja.Undefined()
	})
	st.Set("remove", func(c goja.FunctionCall) goja.Value {
		need("storage")
		put(c.Argument(0).String(), nil)
		return goja.Undefined()
	})
	st.Set("keys", func(c goja.FunctionCall) goja.Value {
		need("storage")
		keys := []string{}
		for k := range in.data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return in.js(keys)
	})
	api.Set("storage", st)
	vm.Set("outpost", api)

	if _, err := in.limited(func() (goja.Value, error) { return vm.RunProgram(prog) }); err != nil {
		return nil, err
	}
	return in, nil
}

// Scaffold writes a small working plugin to start from.
func Scaffold(dir, id string) error {
	if !validID.MatchString(id) {
		return errors.New("plugin names use a-z, 0-9 and -, and start with a letter")
	}
	dir = filepath.Join(dir, id)
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s already exists", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	man, _ := json.MarshalIndent(Manifest{ID: id, Name: id, Version: "0.1.0", Description: "What this plugin does.", API: APIVersion, Permissions: []string{"storage"}}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), append(man, '\n'), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "main.js"), []byte(`// See docs/PLUGINS.md for everything the "outpost" object can do.

outpost.page("/", { title: "Hello", nav: true }, function (req) {
  if (req.method === "POST") {
    outpost.storage.set("name", req.form.name);
    return { redirect: "/" };
  }
  var name = outpost.storage.get("name", "traveller");
  return "<h1>Hello, " + outpost.escape(name) + "</h1>" +
    '<form method="post" class="form"><label>Your name <input name="name"></label>' +
    "<button>Save</button></form>";
});
`), 0o644)
}
