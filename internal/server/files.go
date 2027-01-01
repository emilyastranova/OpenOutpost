package server

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"openoutpost/internal/content"
	"openoutpost/internal/library"
	"openoutpost/internal/zim"
)

// Operators can add files of any kind from the device they hold, so nobody
// needs to reach the library folder itself.

// arrival is what became of one file that was sent.
type arrival struct {
	Name  string
	Rel   string // where it is in the library
	URL   string
	Error string
	Doc   *library.Doc // with what was read from it
}

// arrivals remembers what was sent lately, for the page that follows. Only who
// sent it knows the code.
type arrivals struct {
	mu    sync.Mutex
	codes []string
	lists map[string][]arrival
}

func (a *arrivals) set(l []arrival) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lists == nil {
		a.lists = map[string][]arrival{}
	}
	code := randomHex(8)
	a.codes, a.lists[code] = append(a.codes, code), l
	if len(a.codes) > 30 {
		delete(a.lists, a.codes[0])
		a.codes = a.codes[1:]
	}
	return code
}

func (a *arrivals) get(code string) []arrival {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.lists[code])
}

// came gives what was sent, as it is in the library by now.
func (s *Server) came(code string) []arrival {
	came := s.arrivals.get(code)
	for i, a := range came {
		if a.Rel == "" {
			continue
		}
		if d, ok := s.lib.Doc(a.Rel); ok {
			came[i].URL, came[i].Name, came[i].Doc = "/library/"+escapePath(d.Path), d.Title, &d
			if d.Kind == "app" {
				came[i].URL = "/apps"
			}
		} else if z, ok := s.lib.ArchiveAt(a.Rel); ok {
			came[i].URL, came[i].Name = "/read/"+z.Name+"/", z.Title
		}
	}
	return came
}

func (s *Server) filesPage(w http.ResponseWriter, r *http.Request) {
	shelves, _, cols := s.arranged(s.hides(r))
	shelves = slices.DeleteFunc(shelves, func(x shelf) bool { return x.Name == "Apps" || x.Name == "Maps" })
	var in *collection
	for i, c := range cols {
		if c.Root() == r.FormValue("in") {
			in = &cols[i]
		}
	}
	free, known := content.Free(s.opt.LibraryDir)
	s.render(w, r, 200, "files", "Add files", "library", map[string]any{"In": in, "Cols": cols, "Shelves": shelves,
		"Came": s.came(r.FormValue("done")), "Free": max(0, free-keepFree), "FreeKnown": known})
}

var (
	badInName = regexp.MustCompile(`[\x00-\x1f\x7f<>:"/\\|?*]+`)
	reserved  = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)
	zimPart   = regexp.MustCompile(`(?i)\.zim[a-z]{2}$`)
)

// plainName makes a file name that every kind of drive accepts.
func plainName(name string, most int) string {
	name = strings.Trim(badInName.ReplaceAllString(strings.ToValidUTF8(name, "-"), "-"), " .")
	if ext := path.Ext(name); len(name) > most {
		if len(ext) > 12 {
			ext = ""
		}
		name = strings.Trim(strings.ToValidUTF8(name[:most-len(ext)], ""), " .") + ext
	}
	if reserved.MatchString(name) {
		name = "_" + name
	}
	return name
}

// filesGather puts a whole shelf in a collection. That suits files that were
// copied to the drive by hand.
func (s *Server) filesGather(w http.ResponseWriter, r *http.Request) {
	c, ok := s.collectionAt(r.FormValue("in"))
	if !ok {
		s.notFound(w, r)
		return
	}
	shelves, _, _ := s.arranged(s.hides(r))
	for _, x := range shelves {
		if x.Name == r.FormValue("shelf") {
			if err := s.lib.Gather(x.Docs, c.Root()); err != nil {
				s.message(w, r, 500, "The files could not be moved", err.Error())
				return
			}
		}
	}
	http.Redirect(w, r, c.URL+"#files", http.StatusSeeOther)
}

func (s *Server) collectionAt(root string) (post, bool) {
	c, ok := s.ofPage(root)
	return c, ok && root != "" && c.Collection() && c.Root() == root
}

// folderFor gives the folder for the files of a collection. It has the name of
// the collection, so that the drive makes sense without this program too.
func (s *Server) folderFor(collection string) string {
	c, ok := s.collectionAt(collection)
	if !ok {
		return "General"
	}
	return s.folderNamed(strings.Join(strings.Fields(c.Title), " "))
}

func (s *Server) folderNamed(name string) string {
	if l := strings.ToLower(name); l == "apps" || l == "kiwix" || l == "maps" {
		name += " files"
	}
	for _, d := range s.lib.Docs() {
		if dir, _, ok := strings.Cut(d.Path, "/"); ok && strings.EqualFold(d.Shelf, name) {
			return dir
		}
	}
	if name = plainName(name, 60); name == "" {
		return "General"
	}
	return name
}

type details struct {
	title, author string // for a single file
	info          library.SourceInfo
}

func (s *Server) filesUpload(w http.ResponseWriter, r *http.Request) {
	m, err := r.MultipartReader()
	if err != nil {
		s.message(w, r, 400, "Nothing was added", "Choose a file first.")
		return
	}
	if free, ok := content.Free(s.opt.LibraryDir); ok && r.ContentLength > 0 && free < r.ContentLength+keepFree {
		w.Header().Set("Connection", "close")
		s.message(w, r, http.StatusInsufficientStorage, "Nothing was added", "There is not enough space. The files hold "+sizeText(r.ContentLength)+", and "+sizeText(max(0, free-keepFree))+" can be used.")
		return
	}
	var came []arrival
	keep := map[string]library.SourceInfo{}
	var d details
	for {
		p, err := m.NextPart()
		if err != nil {
			if err != io.EOF && (len(came) == 0 || came[len(came)-1].Error == "") {
				came = append(came, arrival{Name: say(r, "The rest"), Error: "the connection was lost before everything arrived"})
			}
			break
		}
		if p.FormName() != "file" {
			b, _ := io.ReadAll(io.LimitReader(p, 4000))
			v := string(b)
			switch p.FormName() {
			case "title":
				d.title = clip(v, 200)
			case "in":
				if _, ok := s.collectionAt(v); ok {
					d.info.Collection = v
				}
			case "origin":
				d.info.Origin = clip(v, 300)
			case "license":
				d.info.License = clip(v, 100)
			case "author":
				d.author = clip(v, 200)
			case "books":
				d.info.Class = library.Books
			}
			continue
		}
		if p.FileName() == "" {
			continue
		}
		a := arrival{Name: p.FileName()}
		info := d.info
		if rel, err := s.takeUpload(p, &info, 0, nil); err != nil {
			a.Error = err.Error()
		} else if a.Rel = rel; info.SHA256 != "" {
			keep[rel] = info
		}
		came = append(came, a)
	}
	if len(came) == 0 {
		s.message(w, r, 400, "Nothing was added", "Choose a file first.")
		return
	}
	if i, ok := keep[came[0].Rel]; ok && len(came) == 1 && d.title+d.author != "" { // a title only fits one file
		i.Title, i.Author = d.title, d.author
		keep[came[0].Rel] = i
	}
	s.arrived(keep)
	http.Redirect(w, r, fmt.Sprintf("/operator/files?done=%s&in=%s", s.arrivals.set(came), d.info.Collection), http.StatusSeeOther)
}

var errTooLarge = errors.New("this is larger than one file can be here")

// takeUpload puts a file in the library as it arrives. It can have a limit, and
// check can refuse it.
func (s *Server) takeUpload(p *multipart.Part, info *library.SourceInfo, most int64, check func(file string) error) (string, error) {
	name := plainName(p.FileName(), 150)
	switch {
	case name == "":
		return "", errors.New("this file has no name")
	case zimPart.MatchString(name):
		return "", errors.New("this is one part of a split archive. Join the parts into one .zim file first")
	case appFile(name) != "":
		i := library.SourceInfo{Title: appFile(name), Origin: info.Origin, License: info.License, Platform: platformOf(name), Retrieved: time.Now().Format(time.DateOnly)}
		return "Apps/" + appFile(name), s.keepApp(p, name, 0, i, nil)
	}
	isZim := strings.EqualFold(path.Ext(name), ".zim")
	folder := "Kiwix"
	if !isZim {
		folder = s.folderFor(info.Collection)
		if info.Collection == "" {
			if folder = library.FolderFor(name); info.Class == library.Books {
				folder = "Books"
			}
			folder = s.folderNamed(folder)
		}
	}
	tmpDir, dir := filepath.Join(s.opt.LibraryDir, ".downloads"), filepath.Join(s.opt.LibraryDir, folder)
	if isZim {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil { // before sending gigabytes
			return "", errors.New("an archive with this name is in the library already. Remove that one first")
		}
	}
	for _, x := range []string{tmpDir, dir} {
		if err := os.MkdirAll(x, 0o755); err != nil {
			return "", err
		}
	}
	f, err := os.CreateTemp(tmpDir, "file-*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h := sha256.New()
	from := io.Reader(p)
	if most > 0 {
		from = io.LimitReader(p, most+1)
	}
	if err := s.copyWithRoom(io.MultiWriter(f, h), from); err != nil {
		return "", err
	}
	if st, err := f.Stat(); err != nil || most > 0 && st.Size() > most {
		return "", cmp.Or(err, errTooLarge)
	}
	if err = f.Sync(); err == nil {
		err = f.Chmod(0o644)
	}
	if err != nil {
		return "", err
	}
	f.Close()
	if check != nil {
		if err := check(f.Name()); err != nil {
			return "", err
		}
	}
	if isZim {
		z, err := zim.Open(f.Name())
		if err != nil {
			return "", errors.New("this archive is damaged or incomplete, so it was not kept")
		}
		z.Close()
	}
	info.SHA256 = hex.EncodeToString(h.Sum(nil))
	if isZim { // archives say so themselves, and have a list of their own
		info.Collection = ""
	} else {
		info.Retrieved = time.Now().Format(time.DateOnly)
	}
	rel := folder + "/" + name
	ext := path.Ext(name)
	for n := 2; ; n++ {
		st, err := os.Stat(filepath.Join(s.opt.LibraryDir, filepath.FromSlash(rel)))
		if err != nil {
			break
		}
		if sum := ""; st.Mode().IsRegular() {
			if sum, err = library.HashFile(filepath.Join(s.opt.LibraryDir, filepath.FromSlash(rel))); err == nil && sum == info.SHA256 {
				return "", errors.New("the same file is here already")
			}
		}
		rel = fmt.Sprintf("%s/%s %d%s", folder, strings.TrimSuffix(name, ext), n, ext)
	}
	return rel, os.Rename(f.Name(), filepath.Join(s.opt.LibraryDir, filepath.FromSlash(rel)))
}

// copyWithRoom stops before the drive is full.
func (s *Server) copyWithRoom(to io.Writer, from io.Reader) error {
	for {
		if free, ok := content.Free(s.opt.LibraryDir); ok && free < keepFree {
			return errors.New("there is not enough space")
		}
		_, err := io.CopyN(to, from, 64<<20)
		if err == io.EOF {
			return nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return errors.New("the connection was lost before all of it arrived")
		}
		if err != nil {
			return err
		}
	}
}

var isDate = regexp.MustCompile(`^\d{4}(-\d\d(-\d\d)?)?$`)

func (s *Server) fileEdit(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lib.Doc(r.FormValue("path"))
	if !ok {
		s.notFound(w, r)
		return
	}
	_, _, cols := s.arranged(s.hides(r))
	v := map[string]any{"Doc": d, "Title": d.Title, "Info": d.Info, "Cols": cols, "To": "/operator/files/edit"}
	back := "/library"
	if c := s.holds(d); c != nil {
		back = c.URL
	}
	switch do := r.FormValue("do"); {
	case do == "remove" && (r.Method != http.MethodPost || r.FormValue("sure") == ""):
		s.render(w, r, 200, "removefile", "Remove this file?", "library", v)
	case r.Method != http.MethodPost:
		s.render(w, r, 200, "editfile", "Edit details", "library", v)
	case do == "remove":
		if err := s.lib.RemoveDoc(d); err != nil {
			s.message(w, r, 500, "The file could not be removed", err.Error())
			return
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
	default:
		i := d.Info
		i.Origin = clip(r.FormValue("origin"), 300)
		// Only what differs from the file itself is kept, so that the rest
		// follows if the file is replaced.
		title, author, about := d.Found()
		unless := func(name, same string, most int) string {
			if v := clip(strings.Join(strings.Fields(r.FormValue(name)), " "), most); v != same {
				return v
			}
			return ""
		}
		i.Title, i.Author = unless("title", title, 200), unless("author", author, 200)
		if r.PostForm.Has("isbn") {
			n := strings.TrimSpace(r.FormValue("isbn"))
			if i.ISBN = library.ISBN(n); n != "" && i.ISBN == "" {
				v["Title"], v["Error"] = cmp.Or(i.Title, title), "This is not a complete ISBN. Look for 10 or 13 digits near the bar code, or leave it empty"
				s.render(w, r, 400, "editfile", "Edit details", "library", v)
				return
			}
			if i.ISBN == about.ISBN {
				i.ISBN = ""
			}
			i.Series = unless("series", about.Series, 200)
			if i.Subjects = nil; unless("subjects", strings.Join(about.Subjects, ", "), 1000) != "" {
				i.Subjects = library.Subjects(strings.Split(r.FormValue("subjects"), ",")...)
			}
			i.Class = ""
			if c := r.FormValue("class"); c == library.Books || c == library.Documents || c == library.Others {
				i.Class = c
			}
		}
		i.License, i.Retrieved = clip(r.FormValue("license"), 100), strings.TrimSpace(r.FormValue("retrieved"))
		if in, sent := r.PostForm["in"]; sent {
			i.Collection = ""
			if _, ok := s.collectionAt(in[0]); ok {
				i.Collection = in[0]
			}
		}
		if i.Retrieved != "" && !isDate.MatchString(i.Retrieved) {
			v["Title"], v["Info"], v["Error"] = i.Title, i, "Write the date as year, month and day, such as 2026-12-26"
			s.render(w, r, 400, "editfile", "Edit details", "library", v)
			return
		}
		if err := s.lib.Describe(d.Path, i); err != nil {
			s.message(w, r, 500, "The details could not be saved", err.Error())
			return
		}
		http.Redirect(w, r, "/library/"+(&url.URL{Path: d.Path}).EscapedPath(), http.StatusSeeOther)
	}
}
