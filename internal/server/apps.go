package server

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/content"
	"openoutpost/internal/library"
)

// The app shelf keeps installers for phones and computers, so that they can be
// handed out when there is no Internet. The files are part of the library.

// shelfApp is an Android app worth having offline. All are free software, and
// come from F-Droid, which builds or checks them itself.
type shelfApp struct {
	Package, Title, About, Group string
	Start                        bool // in the first selection
}

var ShelfApps = []shelfApp{
	{"app.organicmaps", "Organic Maps", "Offline maps with walking, cycling and driving directions", "Maps and outdoors", true},
	{"net.osmand.plus", "OsmAnd", "Detailed offline maps with contour lines and waypoints. Opens .gpx files", "Maps and outdoors", false},
	{"com.kylecorry.trail_sense", "Trail Sense", "Compass, weather, tides, sun times and survival guides, using only the phone's sensors", "Maps and outdoors", true},
	{"de.dennisguse.opentracks", "OpenTracks", "Records where you walk, and saves it as .gpx", "Maps and outdoors", false},
	{"org.briarproject.briar.android", "Briar", "Messages between phones over Bluetooth and Wi-Fi, without the Internet", "Staying in touch", true},
	{"com.geeksville.mesh", "Meshtastic", "Text messages over long-range LoRa radios", "Staying in touch", false},
	{"com.github.catfriend1.syncthingfork", "Syncthing-Fork", "Keeps folders the same on several devices, directly between them", "Staying in touch", false},
	{"org.koreader.launcher.fdroid", "KOReader", "Reads e-books, PDFs and scans, on phones and e-readers", "Reading and watching", true},
	{"org.videolan.vlc", "VLC", "Plays nearly any video or sound file", "Reading and watching", true},
	{"org.mozilla.fennec_fdroid", "Fennec", "A Firefox web browser, for phones whose own browser is too old", "Reading and watching", false},
	{"com.kunzisoft.keepass.libre", "KeePassDX", "Keeps passwords and notes in a locked file", "Tools", false},
	{"org.sufficientlysecure.keychain", "OpenKeychain", "Signs posts and checks signatures with PGP", "Tools", false},
	{"com.vrem.wifianalyzer", "WiFi Analyzer", "Finds the clearest Wi-Fi channel, for setting up an outpost", "Tools", false},
	{"name.boyle.chris.sgtpuzzles", "Simon Tatham's Puzzles", "Forty logic puzzles, small enough for any phone", "Tools", true},
	{"org.fdroid.fdroid", "F-Droid", "The app store for free software, for when there is Internet again", "Tools", false},
}

// Platforms, with the file types that belong to them.
var Platforms = []struct{ ID, Name string }{{"android", "Android"}, {"windows", "Windows"}, {"mac", "Mac"}, {"linux", "Linux"}, {"other", "Other"}}

func platformOf(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".apk":
		return "android"
	case ".exe", ".msi":
		return "windows"
	case ".dmg", ".pkg":
		return "mac"
	case ".appimage", ".deb", ".rpm", ".flatpak":
		return "linux"
	}
	return "other"
}

// deviceOf guesses what a visitor is holding, to show the right apps first.
func deviceOf(agent string) string {
	for _, x := range [][2]string{{"iphone", "ios"}, {"ipad", "ios"}, {"android", "android"}, {"windows", "windows"}, {"macintosh", "mac"}, {"linux", "linux"}} {
		if strings.Contains(strings.ToLower(agent), x[0]) {
			return x[1]
		}
	}
	return ""
}

type appRow struct {
	library.Doc
	Platform, Sum string
	Prov          library.Provenance
}

func (s *Server) apps() []appRow {
	var out []appRow
	for _, d := range s.lib.Docs() {
		if d.Kind != "app" {
			continue
		}
		p := d.Info.Platform
		if p == "" {
			p = platformOf(d.Path)
		}
		out = append(out, appRow{d, p, d.Info.SHA256, d.Prov})
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

func (s *Server) appsPage(w http.ResponseWriter, r *http.Request) {
	device := deviceOf(r.UserAgent())
	type group struct {
		ID, Name string
		Apps     []appRow
	}
	var groups []group
	all := s.apps()
	for _, p := range Platforms {
		g := group{ID: p.ID, Name: p.Name}
		for _, a := range all {
			if a.Platform == p.ID {
				g.Apps = append(g.Apps, a)
			}
		}
		if g.Apps == nil {
			continue
		}
		if p.ID == device {
			groups = append([]group{g}, groups...)
		} else {
			groups = append(groups, g)
		}
	}
	s.render(w, r, 200, "apps", "Apps", "apps", map[string]any{"Groups": groups, "Device": device})
}

func (s *Server) apiApps(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	for _, a := range s.apps() {
		out = append(out, map[string]any{"title": a.Title, "platform": a.Platform, "about": a.Info.About, "version": a.Info.Version, "package": a.Info.Package, "bytes": a.Size, "sha256": a.Sum, "url": "/files/" + escapePath(a.Path), "provenance": a.Prov})
	}
	reply(w, r, 200, map[string]any{"apps": out})
}

// --- Fetching -------------------------------------------------------------

type appJob struct {
	Name, State, Error string // State is waiting, downloading, done or failed
	Got, Total         int64
	run                func(ctx context.Context, j *appJob) error
}

func (j appJob) Percent() int64 {
	if j.Total <= 0 {
		return 0
	}
	return j.Got * 100 / j.Total
}

type appQueue struct {
	mu     sync.Mutex
	jobs   []*appJob
	busy   bool
	cancel context.CancelFunc
}

func (q *appQueue) view() (out []appJob, busy bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		out = append(out, *j)
	}
	return out, q.busy
}

func (q *appQueue) add(l ...*appJob) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.busy {
		q.jobs = nil
	}
	for _, j := range l {
		if !slices.ContainsFunc(q.jobs, func(x *appJob) bool { return x.Name == j.Name && x.State != "failed" }) {
			j.State = "waiting"
			q.jobs = append(q.jobs, j)
		}
	}
	if !q.busy && len(q.jobs) > 0 {
		q.busy = true
		ctx, cancel := context.WithCancel(context.Background())
		q.cancel = cancel
		go q.work(ctx)
	}
}

func (q *appQueue) work(ctx context.Context) {
	for {
		q.mu.Lock()
		var j *appJob
		for _, x := range q.jobs {
			if x.State == "waiting" {
				j = x
				break
			}
		}
		if j == nil || ctx.Err() != nil {
			for _, x := range q.jobs {
				if x.State == "waiting" {
					x.State, x.Error = "failed", "stopped"
				}
			}
			q.busy = false
			q.cancel()
			q.mu.Unlock()
			return
		}
		j.State = "downloading"
		q.mu.Unlock()
		err := j.run(ctx, j)
		q.mu.Lock()
		if j.State = "done"; err != nil {
			j.State, j.Error = "failed", err.Error()
			if ctx.Err() != nil {
				j.Error = "stopped"
			}
		}
		q.mu.Unlock()
	}
}

func (q *appQueue) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.busy {
		q.cancel()
	}
}

// fdroid is where Android apps come from.
var fdroid = "https://f-droid.org"

var webClient = &http.Client{Timeout: 2 * time.Hour, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) > 8 || r.URL.Scheme != "https" && via[0].URL.Scheme == "https" {
		return errors.New("the address leads somewhere unsafe")
	}
	return nil
}}

func webGet(ctx context.Context, u, bytes string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, errors.New("that is not an address")
	}
	r.Header.Set("User-Agent", "OpenOutpost")
	if bytes != "" {
		r.Header.Set("Range", "bytes="+bytes)
	}
	res, err := webClient.Do(r)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("could not reach " + r.URL.Host + ". This needs an Internet connection")
	}
	if res.StatusCode != 200 && res.StatusCode != 206 {
		res.Body.Close()
		return nil, fmt.Errorf("%s answered %s", r.URL.Host, res.Status)
	}
	return res, nil
}

// remote reads parts of a file on a web server.
type remote struct {
	ctx  context.Context
	url  string
	tail []byte // the end of the file, where a zip keeps its list of contents
	from int64
	size int64
}

func openRemote(ctx context.Context, u string) (*remote, error) {
	res, err := webGet(ctx, u, "-131072")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	r := &remote{ctx: ctx, url: u}
	if _, err := fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-", &r.from); err != nil {
		return nil, errors.New("the server cannot send parts of a file")
	}
	if r.tail, err = io.ReadAll(io.LimitReader(res.Body, 131072)); err != nil {
		return nil, err
	}
	r.size = r.from + int64(len(r.tail))
	return r, nil
}

func (r *remote) ReadAt(p []byte, off int64) (int, error) {
	if off >= r.size {
		return 0, io.EOF
	}
	if off >= r.from {
		n := copy(p, r.tail[off-r.from:])
		if n < len(p) {
			return n, io.EOF
		}
		return n, nil
	}
	res, err := webGet(r.ctx, r.url, fmt.Sprintf("%d-%d", off, min(off+int64(len(p)), r.size)-1))
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != 206 {
		return 0, errors.New("the server cannot send parts of a file")
	}
	n, err := io.ReadFull(res.Body, p[:min(int64(len(p)), r.size-off)])
	if err == nil && n < len(p) {
		err = io.EOF
	}
	return n, err
}

// processors lists what an Android app was built for. None means any.
func processors(r io.ReaderAt, size int64) ([]string, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, errors.New("the app is damaged")
	}
	var out []string
	for _, f := range z.File {
		if p := strings.Split(f.Name, "/"); len(p) > 2 && p[0] == "lib" && !slices.Contains(out, p[1]) {
			out = append(out, p[1])
		}
	}
	return out, nil
}

type apk struct {
	url, version, file string
	size               int64
	old                bool // for phones from before about 2017
}

var versionCode = regexp.MustCompile(`^[a-zA-Z0-9._]+$`)

// findAPK picks the files of the newest version that suit phones: one for all
// if there is one, or else one for current and one for older phones.
func findAPK(ctx context.Context, pkg string) ([]apk, error) {
	if !versionCode.MatchString(pkg) {
		return nil, errors.New("that is not a package name")
	}
	res, err := webGet(ctx, fdroid+"/api/v1/packages/"+pkg, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var l struct {
		SuggestedVersionCode int64
		Packages             []struct {
			VersionName string
			VersionCode int64
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&l); err != nil {
		return nil, errors.New("F-Droid sent something this version cannot read")
	}
	version := ""
	for _, p := range l.Packages {
		if p.VersionCode == l.SuggestedVersionCode {
			version = p.VersionName
		}
	}
	var modern, old *apk
	for i, p := range l.Packages {
		if p.VersionName != version || i > 12 && modern != nil {
			continue
		}
		a := apk{url: fmt.Sprintf("%s/repo/%s_%d.apk", fdroid, pkg, p.VersionCode), version: p.VersionName, file: fmt.Sprintf("%s_%d.apk", pkg, p.VersionCode)}
		r, err := openRemote(ctx, a.url)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			continue // not every listed version is still there
		}
		a.size = r.size
		on, err := processors(r, r.size)
		if err != nil {
			return nil, err
		}
		v8, v7 := slices.Contains(on, "arm64-v8a"), slices.Contains(on, "armeabi-v7a") || slices.Contains(on, "armeabi")
		switch {
		case len(on) == 0 || v8 && v7:
			return []apk{a}, nil
		case v8 && modern == nil:
			modern = &a
		case v7 && old == nil:
			a.old = true
			old = &a
		}
	}
	var out []apk
	for _, a := range []*apk{modern, old} {
		if a != nil {
			out = append(out, *a)
		}
	}
	if out == nil {
		return nil, errors.New("F-Droid has no version for ordinary phones")
	}
	return out, nil
}

const maxApp = 4 << 30

// keepApp stores a file on the shelf once all of it has arrived. An older
// version of the same app makes way for it.
func (s *Server) keepApp(from io.Reader, name string, size int64, info library.SourceInfo, progress func(int64)) error {
	name = appFile(name)
	if name == "" {
		return errors.New("the file must be an app, ending in .apk, .exe, .msi, .dmg, .pkg, .appimage, .deb, .rpm or .flatpak")
	}
	if free, ok := content.Free(s.opt.LibraryDir); ok && size > 0 && free < size+keepFree {
		return errors.New("there is not enough space")
	}
	tmpDir, dir := filepath.Join(s.opt.LibraryDir, ".downloads"), filepath.Join(s.opt.LibraryDir, "Apps")
	for _, d := range []string{tmpDir, dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(tmpDir, "app-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(&counting{r: from, tell: progress}, maxApp+1))
	if err == nil && (n > maxApp || size > 0 && n != size) {
		err = errors.New("the file did not arrive whole")
	}
	if err == nil && platformOf(name) == "android" {
		if _, zerr := processors(f, n); zerr != nil {
			err = zerr
		}
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		return err
	}
	f.Close()
	if info.SHA256, err = library.HashFile(f.Name()); err != nil {
		return err
	}
	rel := "Apps/" + name
	if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
		if d, ok := s.lib.Doc(rel); !ok || d.Info.Package == "" || d.Info.Package != info.Package {
			return errors.New("a file called " + name + " is already on the shelf")
		}
	}
	var before []library.Doc
	for _, d := range s.lib.Docs() {
		if info.Package != "" && d.Info.Package == info.Package && d.Info.Outpost == "" && d.Title == info.Title && d.Path != rel {
			before = append(before, d)
		}
	}
	if err := os.Chmod(f.Name(), 0o644); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	if err := s.lib.Record(rel, info); err != nil {
		return err
	}
	for _, d := range before {
		if err := os.Remove(d.File()); err != nil {
			log.Printf("old version of %s: %v", d.Title, err)
		}
	}
	return s.lib.Rescan()
}

type counting struct {
	r    io.Reader
	n    int64
	tell func(int64)
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if c.tell != nil {
		c.tell(c.n)
	}
	return n, err
}

var oddInName = regexp.MustCompile(`[^A-Za-z0-9._+-]+`)

// appFile makes a safe file name, or none if it is not an app.
func appFile(name string) string {
	name = strings.Trim(oddInName.ReplaceAllString(path.Base(strings.ReplaceAll(name, `\`, "/")), "-"), "-.")
	if len(name) > 120 {
		name = name[len(name)-120:]
	}
	if platformOf(name) == "other" || strings.TrimSuffix(name, path.Ext(name)) == "" {
		return ""
	}
	return name
}

func (s *Server) appProgress(j *appJob) func(int64) {
	return func(n int64) { s.shelf.mu.Lock(); j.Got = n; s.shelf.mu.Unlock() }
}

func (s *Server) fetchApp(ctx context.Context, j *appJob, u, name string, size int64, info library.SourceInfo) error {
	res, err := webGet(ctx, u, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if size == 0 {
		size = max(res.ContentLength, 0)
	}
	s.shelf.mu.Lock()
	j.Got, j.Total = 0, size
	s.shelf.mu.Unlock()
	return s.keepApp(res.Body, name, size, info, s.appProgress(j))
}

func (s *Server) appsFetch(w http.ResponseWriter, r *http.Request) {
	back := func() { http.Redirect(w, r, "/operator/apps", http.StatusSeeOther) }
	if r.FormValue("do") == "stop" {
		s.shelf.stop()
		back()
		return
	}
	today := time.Now().Format(time.DateOnly)
	if link := strings.TrimSpace(r.FormValue("link")); link != "" {
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			s.message(w, r, 400, "That address cannot be used", "Give the full address of the file, starting with https://.")
			return
		}
		name := appFile(u.Path)
		if name == "" {
			s.message(w, r, 400, "That is not an app file", "The address must lead to a file ending in .apk, .exe, .msi, .dmg, .pkg, .appimage, .deb, .rpm or .flatpak.")
			return
		}
		title := clip(r.FormValue("title"), 80)
		if title == "" {
			title = name
		}
		u.Fragment = ""
		info := library.SourceInfo{Title: title, About: clip(r.FormValue("about"), 200), Origin: "https://" + u.Host, Download: u.Scheme + "://" + u.Host + u.EscapedPath(), Retrieved: today, Platform: platformOf(name)}
		s.shelf.add(&appJob{Name: title, run: func(ctx context.Context, j *appJob) error {
			return s.fetchApp(ctx, j, u.String(), name, 0, info)
		}})
		back()
		return
	}
	r.ParseForm()
	var jobs []*appJob
	for _, a := range ShelfApps {
		if !slices.Contains(r.Form["app"], a.Package) {
			continue
		}
		jobs = append(jobs, &appJob{Name: a.Title, run: func(ctx context.Context, j *appJob) error {
			files, err := findAPK(ctx, a.Package)
			if err != nil {
				return err
			}
			for _, f := range files {
				title := a.Title
				if f.old {
					title += " for older phones"
				}
				have := false
				for _, d := range s.lib.Docs() {
					have = have || d.Info.Package == a.Package && d.Info.Version == f.version && d.Title == title
				}
				if have {
					continue
				}
				if err := s.fetchApp(ctx, j, f.url, f.file, f.size, library.SourceInfo{Title: title, About: a.About, Version: f.version, Package: a.Package, Platform: "android",
					Origin: fdroid + "/packages/" + a.Package + "/", Download: f.url, Retrieved: today, License: "Free software"}); err != nil {
					return err
				}
			}
			return nil
		}})
	}
	s.shelf.add(jobs...)
	back()
}

// appsUpload takes a file from the operator's own device. It is read as it
// arrives, since installers can be large.
func (s *Server) appsUpload(w http.ResponseWriter, r *http.Request) {
	fail := func(err error) { s.message(w, r, 400, "The app was not added", capital(err.Error())+".") }
	m, err := r.MultipartReader()
	if err != nil {
		fail(errors.New("choose a file first"))
		return
	}
	info := library.SourceInfo{Retrieved: time.Now().Format(time.DateOnly)}
	for {
		p, err := m.NextPart()
		if err != nil {
			fail(errors.New("choose a file first"))
			return
		}
		if p.FormName() != "file" {
			b, _ := io.ReadAll(io.LimitReader(p, 2000))
			switch p.FormName() {
			case "title":
				info.Title = clip(string(b), 80)
			case "about":
				info.About = clip(string(b), 200)
			case "origin":
				info.Origin = clip(string(b), 200)
			}
			continue
		}
		if info.Title == "" {
			info.Title = appFile(p.FileName())
		}
		info.Platform = platformOf(p.FileName())
		if err := s.keepApp(p, p.FileName(), 0, info, nil); err != nil {
			fail(err)
			return
		}
		http.Redirect(w, r, "/apps", http.StatusSeeOther)
		return
	}
}

func (s *Server) appsRemove(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lib.Doc(r.FormValue("path"))
	if !ok || d.Kind != "app" {
		s.notFound(w, r)
		return
	}
	if err := os.Remove(d.File()); err != nil {
		s.message(w, r, 500, "The app could not be removed", err.Error())
		return
	}
	s.lib.Rescan()
	http.Redirect(w, r, "/operator/apps", http.StatusSeeOther)
}

func (s *Server) appsOperator(w http.ResponseWriter, r *http.Request) {
	jobs, busy := s.shelf.view()
	have := map[string]string{}
	for _, a := range s.apps() {
		if a.Info.Package != "" {
			have[a.Info.Package] = a.Info.Version
		}
	}
	type group struct {
		Name string
		Apps []shelfApp
	}
	var groups []group
	for _, a := range ShelfApps {
		if n := len(groups); n == 0 || groups[n-1].Name != a.Group {
			groups = append(groups, group{Name: a.Group})
		}
		groups[len(groups)-1].Apps = append(groups[len(groups)-1].Apps, a)
	}
	s.render(w, r, 200, "appshelf", "App shelf", "operator", map[string]any{"Groups": groups, "Have": have, "Jobs": jobs, "Busy": busy, "Apps": s.apps(), "First": len(have) == 0})
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
