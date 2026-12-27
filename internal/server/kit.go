package server

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	manual "openoutpost"
	"openoutpost/internal/clean"
	"openoutpost/internal/library"
)

// --- Guides ---------------------------------------------------------------
// The documentation is inside the program, so every outpost has it.

type guide struct{ ID, File, Title, About string }

// basics are short lessons for beginners, so that an outpost is of use before
// anything was downloaded. They are part of the library.
var basics = []guide{
	{"DEVICE", "docs/basics/DEVICE.md", "Setting up your phone or computer", "Joining, the certificate, the app, passkeys, and what to do when it does not work"},
	{"WATER", "docs/basics/WATER.md", "Safe water", "Finding, cleaning and storing it"},
	{"ELECTRICITY", "docs/basics/ELECTRICITY.md", "Electricity basics", "Batteries, solar panels, wires and fuses, and staying safe"},
	{"RADIO", "docs/basics/RADIO.md", "Using a two-way radio", "Handhelds, CB and ham radio: a first call, bands, antennas and Morse code"},
	{"NETWORKS", "docs/basics/NETWORKS.md", "Networks and Wi-Fi", "Routers, addresses and names, reaching further, and finding faults"},
	{"LINUX", "docs/basics/LINUX.md", "Linux from the start", "The commands to look around, copy, repair and restart a computer"},
	{"CODE", "docs/basics/CODE.md", "First steps in code", "A web page, a small Go program, and a good order to learn in"},
	{"FISHING", "docs/basics/FISHING.md", "Catching and keeping fish", "Lines, bait, traps, cleaning and preserving"},
	{"HUNTING", "docs/basics/HUNTING.md", "Hunting basics", "Safety, finding animals, and turning them into safe meat"},
}

func allGuides() []guide { return append(slices.Clone(guides), basics...) }

var guides = []guide{
	{"README", "README.md", "Overview", "What OpenOutpost does, and how to run and fill one"},
	{"MAINTAINING", "docs/MAINTAINING.md", "Looking after an outpost", "Starting with the computer, backups, moving, updates, and what to do when it breaks"},
	{"RASPBERRY", "docs/RASPBERRY.md", "Outpost on a Raspberry Pi", "A card that sets itself up, its own Wi-Fi, a USB cable, and getting back in"},
	{"CARRYING", "docs/CARRYING.md", "Carrying updates", "Runners, parcels and trust between outposts"},
	{"SOUND", "docs/SOUND.md", "News by sound", "From a speaker to a microphone, for runners and outposts"},
	{"LINKS", "docs/LINKS.md", "Links between outposts", "News by radio or cable, and how to add other ways"},
	{"DEMO", "docs/DEMO.md", "On the Internet", "A public demo that starts over by itself, and running behind a web server"},
	{"ROLES", "docs/ROLES.md", "Sharing the work", "Six roles, reports, second looks, and what takes two people"},
	{"CHECKIN", "docs/CHECKIN.md", "Check-in", "Saying that you are safe, looking for someone, and who can see it"},
	{"FIELD-TEST", "docs/FIELD-TEST.md", "Field test", "A checklist for trying an outpost with real devices"},
	{"CONTRIBUTING", "CONTRIBUTING.md", "Contributing", "Ways to help, with or without writing code"},
	{"DEVELOPING", "docs/DEVELOPING.md", "Changing OpenOutpost", "The dev kit, the source code, tests and releases, with no Internet"},
	{"TRANSLATING", "docs/TRANSLATING.md", "Translating", "Adding a language, or correcting one"},
	{"PLUGINS", "docs/PLUGINS.md", "Writing plugins", "Small apps in JavaScript"},
	{"API", "docs/API.md", "HTTP API", "For apps and devices that talk to an outpost"},
	{"HOSTS", "docs/HOSTS.md", "Small and unusual hosts", "What works, and the plan for Android, ESP32, routers and others"},
	{"LICENSE", "LICENSE", "License", "MIT"},
}

func (g guide) basic() bool { return strings.HasPrefix(g.File, "docs/basics/") }

// findBasics looks for words in the lessons for beginners.
func findBasics(q string, limit int) []hit {
	var out []hit
	words := strings.Fields(strings.ToLower(q))
	for _, g := range basics {
		text := clean.HTML(g.page(func(*guide, string) string { return "" }), nil).Text
		if len(out) < limit && library.Score(strings.ToLower(g.Title+"\n"+g.About+"\n"+text), len(g.Title), words) > 0 {
			out = append(out, hit{Title: g.Title, URL: "/docs/" + g.ID, Snippet: library.Snippet(text, q), In: "Basic skills", Prov: basicsFrom})
		}
	}
	return out
}

var basicsFrom = library.Provenance{Kind: library.Source, Origin: "OpenOutpost", License: "MIT"}

func guideFor(file string) *guide {
	for _, g := range allGuides() {
		if g.File == file {
			return &g
		}
	}
	return nil
}

// page renders a guide. to gives the address of another guide or a picture.
func (g guide) page(to func(g *guide, picture string) string) string {
	b, _ := manual.Docs.ReadFile(g.File)
	if !strings.HasSuffix(g.File, ".md") {
		return "<pre>" + clean.Escape(string(b)) + "</pre>"
	}
	return dropFirst(clean.HTML(library.Manual(string(b)), func(tag, link string) string {
		u, err := url.Parse(link)
		if err != nil || u.IsAbs() || u.Path == "" {
			return link
		}
		p := path.Join(path.Dir(g.File), u.Path)
		if o := guideFor(p); o != nil {
			if l := to(o, ""); u.Fragment != "" {
				return l + "#" + u.Fragment
			} else {
				return l
			}
		}
		if strings.HasPrefix(p, "docs/images/") {
			return to(nil, path.Base(p))
		}
		return "" // part of the source code
	}).HTML)
}

// dropFirst leaves out the main heading, because pages show the title anyway.
func dropFirst(h string) string {
	if a := strings.Index(h, "<h1"); a >= 0 {
		if b := strings.Index(h, "</h1>"); b > a {
			return h[:a] + h[b+5:]
		}
	}
	return h
}

func (s *Server) guidePage(w http.ResponseWriter, r *http.Request) {
	for _, g := range allGuides() {
		if g.ID == r.PathValue("name") {
			others, nav := guides, ""
			if g.basic() {
				others, nav = basics, "library"
			}
			s.render(w, r, 200, "guide", g.Title, nav, map[string]any{"Guide": g, "Basic": g.basic(), "Guides": others, "HTML": template.HTML(g.page(func(o *guide, picture string) string {
				if o != nil {
					return "/docs/" + o.ID
				}
				return "/docs/images/" + picture
			}))})
			return
		}
	}
	s.notFound(w, r)
}

func (s *Server) guidePicture(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	b, err := manual.Docs.ReadFile("docs/images/" + name)
	if err != nil {
		s.notFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}

// --- Programs -------------------------------------------------------------

type kitFile struct {
	Name string
	Size int64
}

// kitFiles are copies of OpenOutpost and its tools for handing on.
func (s *Server) kitFiles() []kitFile {
	var out []kitFile
	list, _ := os.ReadDir(s.kitDir())
	for _, e := range list {
		if i, err := e.Info(); err == nil && i.Mode().IsRegular() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, kitFile{e.Name(), i.Size()})
		}
	}
	return out
}

var (
	kitProgram = regexp.MustCompile(`^openoutpost-(.+)-(linux|windows|darwin|android|freebsd|openbsd|netbsd)-([a-z0-9]+)(?:\.exe)?$`)
	kitSource  = regexp.MustCompile(`^openoutpost-(.+)-source\.tar\.gz$`)
	kitGo      = regexp.MustCompile(`^go[0-9.]+\.([a-z]+)-([a-z0-9]+)\.(?:tar\.gz|zip)$`)
	kitDev     = regexp.MustCompile(`^openoutpost-dev-(windows|darwin|linux)-([a-z0-9]+)\.(?:tar|zip)$`)
)

// isTool tells the large files for changing OpenOutpost from those that run it.
func (k kitFile) isTool() bool { return kitGo.MatchString(k.Name) }

var machines = map[string]string{
	"windows-amd64": "Most Windows computers", "windows-386": "Old 32-bit Windows computers", "windows-arm64": "Windows on ARM, such as Snapdragon laptops",
	"darwin-arm64": "Macs with an Apple chip, M1 or later", "darwin-amd64": "Macs with an Intel chip",
	"linux-amd64": "Most Linux computers", "linux-386": "Old 32-bit computers", "linux-arm64": "Raspberry Pi 3 or later with a 64-bit system, and other ARM boards",
	"linux-arm": "Raspberry Pi with a 32-bit system, including the first one", "linux-armv6l": "Raspberry Pi with a 32-bit system, including the first one",
	"linux-riscv64": "RISC-V boards", "linux-mipsle": "Some routers", "linux-ppc64le": "IBM POWER",
	"android-arm64": "Android phones and tablets, from a terminal app", "freebsd-amd64": "FreeBSD", "freebsd-arm64": "FreeBSD on ARM", "openbsd-amd64": "OpenBSD",
}

var systems = []struct{ ID, Name, Agent string }{{"windows", "Windows", "Windows"}, {"darwin", "Mac", "Mac OS"}, {"linux", "Linux and Raspberry Pi", "Linux"}, {"android", "Android", "Android"}, {"bsd", "BSD", "BSD"}}

type kitEntry struct {
	Name, Label string
	Size        int64
}

type kitGroup struct {
	ID, Name string
	Here     bool // probably what the visitor uses
	Files    []kitEntry
	Dev      []kitEntry
}

func (s *Server) kit(w http.ResponseWriter, r *http.Request) {
	agent, here := r.UserAgent(), ""
	for _, y := range systems { // Android also says Linux, and comes later
		if strings.Contains(agent, y.Agent) && !strings.Contains(agent, "iPhone") && !strings.Contains(agent, "iPad") {
			here = y.ID
		}
	}
	files := s.kitFiles()
	var src int64
	for _, k := range files {
		if kitSource.MatchString(k.Name) {
			src = k.Size
		}
	}
	var groups []kitGroup
	for _, y := range systems {
		g := kitGroup{ID: y.ID, Name: y.Name, Here: y.ID == here}
		for _, k := range files {
			system, arch, tool := "", "", false
			if m := kitProgram.FindStringSubmatch(k.Name); m != nil {
				system, arch = m[2], m[3]
			} else if m := kitGo.FindStringSubmatch(k.Name); m != nil {
				system, arch, tool = m[1], m[2], true
			}
			if system != y.ID && !(y.ID == "bsd" && strings.HasSuffix(system, "bsd")) {
				continue
			}
			e := kitEntry{k.Name, machines[system+"-"+arch], k.Size}
			if e.Label == "" {
				e.Label = k.Name
			}
			if !tool {
				g.Files = append(g.Files, e)
			} else if e.Name = devName(system, arch); src > 0 && kitDev.MatchString(e.Name) {
				e.Size += src
				g.Dev = append(g.Dev, e)
			}
		}
		// The most common machine first.
		common := func(a, b kitEntry) int { return rank(a.Name) - rank(b.Name) }
		slices.SortStableFunc(g.Files, common)
		slices.SortStableFunc(g.Dev, common)
		if len(g.Files)+len(g.Dev) > 0 {
			groups = append(groups, g)
		}
	}
	slices.SortStableFunc(groups, func(a, b kitGroup) int {
		if a.Here == b.Here {
			return 0
		} else if a.Here {
			return -1
		}
		return 1
	})
	s.render(w, r, 200, "kit", "Dev kit and guides", "", map[string]any{"Guides": guides, "Groups": groups, "Files": files, "Source": src > 0,
		"Dev": slices.ContainsFunc(groups, func(g kitGroup) bool { return len(g.Dev) > 0 })})
}

func rank(name string) int {
	for i, p := range []string{"windows-amd64", "darwin-arm64", "linux-amd64", "linux-arm64", "linux-arm", "windows-arm64", "darwin-amd64"} {
		if strings.Contains(name, p) {
			return i
		}
	}
	return 99
}

func devName(system, arch string) string {
	if system == "windows" {
		return "openoutpost-dev-" + system + "-" + arch + ".zip"
	}
	return "openoutpost-dev-" + system + "-" + arch + ".tar"
}

func (s *Server) kitFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if m := kitDev.FindStringSubmatch(name); m != nil && name == devName(m[1], m[2]) {
		s.devKit(w, r, name, m[1], m[2])
		return
	}
	p := filepath.Join(s.kitDir(), name)
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`) {
		s.notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	http.ServeFile(w, r, p)
}

// --- The dev kit ----------------------------------------------------------
// One download with all that is needed to change OpenOutpost on a computer
// with nothing installed. It is put together while it is sent, so the large
// parts are on the outpost's drive only once.

func (s *Server) devKit(w http.ResponseWriter, r *http.Request, name, system, arch string) {
	var golang, source, history kitFile
	sums := map[string]string{}
	for _, k := range s.kitFiles() {
		if m := kitGo.FindStringSubmatch(k.Name); m != nil && m[1] == system && m[2] == arch {
			golang = k
		} else if kitSource.MatchString(k.Name) {
			source = k
		} else if strings.HasSuffix(k.Name, "-history.bundle") {
			history = k
		}
	}
	if golang.Name == "" || source.Name == "" {
		s.notFound(w, r)
		return
	}
	parts := []kitFile{golang, source}
	if history.Name != "" {
		parts = append(parts, history)
	}
	for _, k := range parts {
		sum, err := s.lib.Sum(library.File{Path: "kit:" + k.Name, Disk: filepath.Join(s.kitDir(), k.Name)})
		if err != nil {
			s.message(w, r, 500, "The dev kit is damaged", "The outpost could not read "+k.Name+". Whoever runs it can copy the kit here again.")
			return
		}
		sums[k.Name] = sum
	}
	type entry struct {
		name string
		text []byte
		disk string
		size int64
		exec bool
	}
	var list []entry
	text := func(name, t string) {
		if system == "windows" {
			t = strings.ReplaceAll(t, "\n", "\r\n")
		}
		list = append(list, entry{name: name, text: []byte(t), exec: strings.HasSuffix(name, ".sh")})
	}
	if system == "windows" {
		text("START-HERE.txt", fmt.Sprintf(devStart, "Double-click setup.cmd.", "Double-click shell.cmd. A window opens where the commands from the guides work."))
		text("setup.cmd", devSetupWindows(golang.Name, source.Name, sums))
		text("shell.cmd", devShellWindows)
	} else {
		text("START-HERE.txt", fmt.Sprintf(devStart, "Open a terminal in this folder and run:  sh setup.sh", "Run:  sh shell.sh  and use the commands from the guides."))
		text("setup.sh", devSetupUnix(golang.Name, source.Name, sums))
		text("shell.sh", devShellUnix)
	}
	for _, g := range allGuides() {
		list = append(list, entry{name: "guides/" + g.ID + ".html", text: []byte(g.file())})
	}
	pics, _ := fs.ReadDir(manual.Docs, "docs/images")
	for _, e := range pics {
		b, _ := manual.Docs.ReadFile("docs/images/" + e.Name())
		list = append(list, entry{name: "guides/images/" + e.Name(), text: b})
	}
	for _, k := range parts {
		list = append(list, entry{name: "parts/" + k.Name, disk: filepath.Join(s.kitDir(), k.Name), size: k.Size})
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	if r.Method == http.MethodHead {
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Time{})
	now := time.Now()
	var next func(e entry) (io.Writer, error)
	var done func() error
	if system == "windows" {
		z := zip.NewWriter(w)
		next = func(e entry) (io.Writer, error) {
			return z.CreateHeader(&zip.FileHeader{Name: "openoutpost-dev/" + e.name, Method: zip.Store, Modified: now})
		}
		done = z.Close
	} else {
		t := tar.NewWriter(w)
		next = func(e entry) (io.Writer, error) {
			h := &tar.Header{Name: "openoutpost-dev/" + e.name, Mode: 0o644, Size: e.size + int64(len(e.text)), ModTime: now}
			if e.exec {
				h.Mode = 0o755
			}
			return t, t.WriteHeader(h)
		}
		done = t.Close
	}
	for _, e := range list {
		out, err := next(e)
		if err == nil && e.disk == "" {
			_, err = out.Write(e.text)
		} else if err == nil {
			var f *os.File
			if f, err = os.Open(e.disk); err == nil {
				_, err = io.CopyN(out, f, e.size)
				f.Close()
			}
		}
		if err != nil {
			panic(http.ErrAbortHandler) // so that the browser sees it is not whole
		}
	}
	if done() != nil {
		panic(http.ErrAbortHandler)
	}
}

// file is a guide as a page that opens without an outpost.
func (g guide) file() string {
	var nav strings.Builder
	for _, o := range allGuides() {
		fmt.Fprintf(&nav, `<a href="%s.html">%s</a> `, o.ID, clean.Escape(o.Title))
	}
	return `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>` + clean.Escape(g.Title) + `</title>
<style>body{max-width:46rem;margin:1rem auto;padding:0 1rem;font:1.05rem/1.55 system-ui,sans-serif}nav a{margin-right:.8rem}img{max-width:100%}pre{white-space:pre-wrap;background:#f2f4f2;padding:.8rem}table{border-collapse:collapse;display:block;overflow-x:auto}th,td{border:1px solid #bbb;padding:.3rem .6rem;text-align:left;vertical-align:top}</style>
<nav>` + nav.String() + `</nav><h1>` + clean.Escape(g.Title) + "</h1>\n" + g.page(func(o *guide, picture string) string {
		if o != nil {
			return o.ID + ".html"
		}
		return "images/" + picture
	}) + "</html>\n"
}

const devStart = `OpenOutpost dev kit

Everything to repair or change OpenOutpost is in this folder. It needs no
Internet, installs nothing outside the folder, and can be deleted any time.
It takes about 1 GB once set up.

1. Set it up, once.
   %s
   It unpacks Go and the source code, and builds OpenOutpost to see that
   everything works.

2. Work on it.
   %s

3. Read guides/DEVELOPING.html for how the code is laid out, how to test a
   change and how to pass it on. guides/MAINTAINING.html is about running an
   outpost.
`

func devSetupUnix(golang, source string, sums map[string]string) string {
	return `#!/bin/sh
# Unpacks Go and the source next to this file, then builds and checks them.
set -eu
cd "$(dirname "$0")"
check() {
  if command -v sha256sum >/dev/null 2>&1; then got=$(sha256sum "parts/$1")
  elif command -v shasum >/dev/null 2>&1; then got=$(shasum -a 256 "parts/$1")
  else echo "This computer cannot check $1 for damage. Going on."; return; fi
  [ "${got%% *}" = "$2" ] || { echo "parts/$1 is damaged. Download the kit again." >&2; exit 1; }
}
echo "Checking the files"
check '` + golang + `' ` + sums[golang] + `
check '` + source + `' ` + sums[source] + `
if [ ! -x go/bin/go ]; then
  echo "Unpacking Go"
  tar -xzf 'parts/` + golang + `'
fi
if [ -e openoutpost/go.mod ]; then
  echo "Keeping the source that is already in openoutpost/"
else
  echo "Unpacking the source"
  mkdir -p openoutpost
  tar -xzf 'parts/` + source + `' -C openoutpost
fi
PATH="$PWD/go/bin:$PATH"; export PATH
GOCACHE="$PWD/cache"; GOPATH="$PWD/gopath"; export GOCACHE GOPATH
unset GOROOT || true
echo "Building. The first time takes a few minutes."
(cd openoutpost && sh build.sh && ./openoutpost version)
echo
echo "Ready. Run  sh shell.sh  to start working."
`
}

const devShellUnix = `#!/bin/sh
# Opens a shell in the source folder, with this kit's Go.
cd "$(dirname "$0")"
PATH="$PWD/go/bin:$PATH"; export PATH
GOCACHE="$PWD/cache"; GOPATH="$PWD/gopath"; export GOCACHE GOPATH
unset GOROOT
export GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-mod=vendor
cd openoutpost || exit 1
echo "Build: sh build.sh    Run: ./openoutpost    Test: go test ./...    Leave: exit"
exec "${SHELL:-/bin/sh}"
`

func devSetupWindows(golang, source string, sums map[string]string) string {
	return `@echo off
rem Unpacks Go and the source next to this file, then builds and checks them.
setlocal
cd /d "%~dp0"
if not exist "parts\` + golang + `" (
  echo Extract the whole zip first: right-click it and choose Extract All.
  goto bad
)
echo Checking the files
certutil -hashfile "parts\` + golang + `" SHA256 | findstr /i /c:"` + sums[golang] + `" >nul || goto damaged
certutil -hashfile "parts\` + source + `" SHA256 | findstr /i /c:"` + sums[source] + `" >nul || goto damaged
if not exist go\bin\go.exe (
  echo Unpacking Go. This takes a while.
  tar -xf "parts\` + golang + `" || goto bad
)
if exist openoutpost\go.mod (
  echo Keeping the source that is already in openoutpost
) else (
  echo Unpacking the source
  if not exist openoutpost mkdir openoutpost
  tar -xzf "parts\` + source + `" -C openoutpost || goto bad
)
set "PATH=%CD%\go\bin;%PATH%"
set "GOCACHE=%CD%\cache"
set "GOPATH=%CD%\gopath"
set "GOROOT="
echo Building. The first time takes a few minutes.
cd openoutpost
call build.cmd || goto bad
openoutpost.exe version || goto bad
echo.
echo Ready. Double-click shell.cmd to start working.
pause
exit /b 0
:damaged
echo A file in parts is damaged. Download the kit again.
:bad
echo Setup did not finish.
pause
exit /b 1
`
}

const devShellWindows = `@echo off
rem Opens a window in the source folder, with this kit's Go.
cd /d "%~dp0"
set "PATH=%CD%\go\bin;%PATH%"
set "GOCACHE=%CD%\cache"
set "GOPATH=%CD%\gopath"
set "GOROOT="
set GOTOOLCHAIN=local
set GOPROXY=off
set GOFLAGS=-mod=vendor
cd openoutpost
echo Build: build    Run: openoutpost    Test: go test ./...    Leave: exit
cmd /k
`
