package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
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
}

// arrivals remembers the last files that were sent, for the page that follows.
type arrivals struct {
	mu   sync.Mutex
	n    int
	list []arrival
}

func (a *arrivals) set(l []arrival) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n++
	a.list = l
	return a.n
}

func (a *arrivals) get(n string) []arrival {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n != fmt.Sprint(a.n) {
		return nil
	}
	return slices.Clone(a.list)
}

const mostListed = 200

func (s *Server) filesPage(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.FormValue("q"))
	words := strings.Fields(strings.ToLower(q))
	var docs []library.Doc
	more := 0
	for _, d := range s.lib.Docs() {
		if d.Kind == "app" || len(words) > 0 && library.Score(strings.ToLower(d.Title+"\n"+d.Author+"\n"+d.Path), 0, words) == 0 {
			continue
		}
		if len(docs) == mostListed {
			more++
			continue
		}
		docs = append(docs, d)
	}
	var shelves []string
	for _, x := range s.shelves() {
		if x.Name != "Apps" {
			shelves = append(shelves, x.Name)
		}
	}
	came := s.arrivals.get(r.FormValue("done"))
	for i, a := range came {
		if d, ok := s.lib.Doc(a.Rel); ok {
			came[i].URL, came[i].Name = "/library/"+escapePath(d.Path), d.Title
			if d.Kind == "app" {
				came[i].URL = "/apps"
			}
		} else if z, ok := s.lib.ArchiveAt(a.Rel); ok {
			came[i].URL, came[i].Name = "/read/"+z.Name+"/", z.Title
		}
	}
	free, known := content.Free(s.opt.LibraryDir)
	s.render(w, r, 200, "files", "Files", "operator", map[string]any{"Docs": docs, "More": more, "Q": q, "Shelves": shelves, "Shelf": r.FormValue("shelf"),
		"Came": came, "Free": max(0, free-keepFree), "FreeKnown": known})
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

// shelfFolder gives the folder of a shelf, which may be a new one.
func (s *Server) shelfFolder(name string) string {
	name = strings.Join(strings.Fields(name), " ")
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
	title, shelf string
	info         library.SourceInfo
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
			case "shelf":
				d.shelf = clip(v, 60)
			case "origin":
				d.info.Origin = clip(v, 300)
			case "license":
				d.info.License = clip(v, 100)
			}
			continue
		}
		if p.FileName() == "" {
			continue
		}
		a := arrival{Name: p.FileName()}
		info := d.info
		if rel, err := s.takeUpload(p, d.shelf, &info); err != nil {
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
	if i, ok := keep[came[0].Rel]; ok && len(came) == 1 { // a title only fits one file
		i.Title = d.title
		keep[came[0].Rel] = i
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for rel, i := range keep {
			if err := s.lib.Record(rel, i); err != nil {
				log.Print("library: ", err)
			}
		}
		if err := s.lib.Rescan(); err != nil {
			log.Print("library: ", err)
		}
		s.idx.refresh()
		s.books.wake(s.lib)
	}()
	select { // a check of a very large file may have to end first
	case <-done:
	case <-time.After(10 * time.Second):
	}
	http.Redirect(w, r, fmt.Sprintf("/operator/files?done=%d", s.arrivals.set(came)), http.StatusSeeOther)
}

// takeUpload puts a file in the library as it arrives.
func (s *Server) takeUpload(p *multipart.Part, shelf string, info *library.SourceInfo) (string, error) {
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
		folder = s.shelfFolder(shelf)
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
	if err := s.copyWithRoom(io.MultiWriter(f, h), p); err != nil {
		return "", err
	}
	if err = f.Sync(); err == nil {
		err = f.Chmod(0o644)
	}
	if err != nil {
		return "", err
	}
	f.Close()
	if isZim {
		z, err := zim.Open(f.Name())
		if err != nil {
			return "", errors.New("this archive is damaged or incomplete, so it was not kept")
		}
		z.Close()
	}
	info.SHA256 = hex.EncodeToString(h.Sum(nil))
	if !isZim { // archives say so themselves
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
				return "", errors.New("the same file is on this shelf already")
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
	v := map[string]any{"Doc": d, "Title": d.Title, "Info": d.Info}
	switch do := r.FormValue("do"); {
	case do == "remove" && (r.Method != http.MethodPost || r.FormValue("sure") == ""):
		s.render(w, r, 200, "removefile", "Remove this file?", "operator", v)
	case r.Method != http.MethodPost:
		s.render(w, r, 200, "editfile", "Edit details", "operator", v)
	case do == "remove":
		if err := s.lib.RemoveDoc(d); err != nil {
			s.message(w, r, 500, "The file could not be removed", err.Error())
			return
		}
		http.Redirect(w, r, "/operator/files", http.StatusSeeOther)
	default:
		i := d.Info
		i.Title, i.Origin = clip(r.FormValue("title"), 200), clip(r.FormValue("origin"), 300)
		i.License, i.Retrieved = clip(r.FormValue("license"), 100), strings.TrimSpace(r.FormValue("retrieved"))
		if i.Retrieved != "" && !isDate.MatchString(i.Retrieved) {
			v["Title"], v["Info"], v["Error"] = i.Title, i, "Write the date as year, month and day, such as 2026-12-26"
			s.render(w, r, 400, "editfile", "Edit details", "operator", v)
			return
		}
		if err := s.lib.Describe(d.Path, i); err != nil {
			s.message(w, r, 500, "The details could not be saved", err.Error())
			return
		}
		http.Redirect(w, r, "/library/"+(&url.URL{Path: d.Path}).EscapedPath(), http.StatusSeeOther)
	}
}
