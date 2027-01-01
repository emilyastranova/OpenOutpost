package server

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	ebook "openoutpost/internal/epub"
	"openoutpost/internal/library"
	"openoutpost/internal/picture"
	"openoutpost/internal/store"
)

// The library is sorted by what things are: books, videos and so on. Each kind
// has a page of its own, so that the front page stays short.

const shelfPage = 48

// thing is anything that a shelf can hold.
type thing struct {
	Title, URL  string
	By, Text    string
	Class, Kind string
	Cover       string
	Subjects    []string
	Series      string
	Size        int64
	Articles    uint32
	Time        int64 // since when it is here
	Prov        library.Provenance
	text        string // to search in, lower case
}

// kind describes one page of the library.
type kind struct{ ID, Title string }

var kinds = []kind{
	{library.Books, "Books"},
	{"reference", "Wikis and reference"},
	{library.Videos, "Videos"},
	{library.Sound, "Music and sound"},
	{library.Documents, "Documents"},
	{library.Pictures, "Pictures"},
	{library.Pages, "Pages"},
	{library.Others, "Other files"},
}

func thingOf(d library.Doc) thing {
	t := thing{Title: d.Title, URL: "/library/" + escapePath(d.Path), By: d.Author, Class: d.Class, Kind: d.Kind,
		Subjects: d.Subjects, Series: d.Series, Size: d.Size, Time: d.Modified().Unix(), Prov: d.Prov}
	if d.HasCover() {
		t.Cover = coverURL(d)
	}
	return t
}

// things lists everything in the library, or one class of it. Apps and maps
// have pages of their own.
func (s *Server) things(class, folder string, h hiding) (out []thing) {
	for _, d := range s.lib.Docs() {
		if d.Kind == "app" || d.Kind == "map" && folder == "" || class != "" && d.Class != class || folder != "" && d.Shelf != folder {
			continue
		}
		t := thingOf(d)
		t.text = d.Text()
		out = append(out, t)
	}
	if folder != "" {
		return
	}
	if class == "" || class == "reference" {
		for _, z := range s.lib.Archives() {
			out = append(out, thing{Title: z.Title, URL: "/read/" + z.Name + "/", Text: z.Summary, Class: "reference", Size: z.Size, Articles: z.Articles,
				Time: z.Modified().Unix(), Prov: z.Prov, text: strings.ToLower(z.Title + "\n" + z.Summary + "\n" + z.Name)})
		}
	}
	if class == "" || class == library.Pages {
		for _, p := range h.posts(s.communityPages()) {
			if !p.Collection() {
				out = append(out, thing{Title: p.Title, URL: p.URL, By: p.Author, Class: library.Pages, Kind: "page", Time: p.Time, Prov: p.Prov,
					text: strings.ToLower(p.Title + "\n" + p.Author + "\n" + p.Body)})
			}
		}
	}
	return
}

type tile struct {
	kind
	URL   string
	N     int
	Saved bool // the app keeps it for offline use
}

// tiles are the ways into the library. What is empty is left out.
func (s *Server) ways(h hiding, cols []collection, demo bool) (out []tile) {
	n, apps, maps := map[string]int{}, 0, 0
	for _, d := range s.lib.Docs() {
		switch d.Kind {
		case "app":
			apps++
		case "map":
			maps++
		default:
			n[d.Class]++
		}
	}
	n["reference"] = len(s.lib.Archives())
	for _, p := range h.posts(s.communityPages()) {
		if !p.Collection() {
			n[library.Pages]++
		}
	}
	for _, k := range kinds {
		if n[k.ID] > 0 {
			out = append(out, tile{k, "/shelf/" + k.ID, n[k.ID], true})
		}
	}
	if len(cols) > 0 {
		out = append(out, tile{kind{"collections", "Collections"}, "/shelf/collections", len(cols), true})
	}
	out = append(out, tile{kind{"basics", "Basic skills"}, "/shelf/basics", len(basics), true})
	if apps > 0 {
		out = append(out, tile{kind{"apps", "Apps"}, "/apps", apps, false})
	}
	if maps > 0 {
		out = append(out, tile{kind{"maps", "Maps"}, "/maps", maps, false})
	}
	if !demo {
		out = append(out, tile{kind: kind{"resources", "Sheets to print"}, URL: "/resources"})
	}
	return
}

func (s *Server) libraryIndex(w http.ResponseWriter, r *http.Request) {
	h := s.hides(r)
	_, loose, cols := s.arranged(h)
	books := s.things(library.Books, "", nil)
	slices.SortStableFunc(books, func(a, b thing) int { return cmp.Compare(b.Time, a.Time) })
	var x space
	if s.DemoEvery() == "" {
		x = s.space()
	}
	s.render(w, r, 200, "library", "Library", "library", map[string]any{
		"Tiles": s.ways(h, cols, s.DemoEvery() != ""), "New": books[:min(len(books), 8)], "AllBooks": len(books), "Books": s.takesBooks(),
		"Collections": cols[:min(len(cols), 5)], "AllCols": len(cols), "Community": loose[:min(len(loose), 5)], "AllLoose": len(loose), "Space": x,
	})
}

// shelfView is one page of a kind of thing.
type shelfView struct {
	kind
	Q, Cat, Sort, Folder string
	Subjects             []string
	Things               []thing
	Covers, Filters      bool
	N, All               int // after filtering, and before
	Page, Pages          int
	Prev, Next           string
	Cols                 []collection
	Basics               any
	Books                bool // visitors can add some
}

func (s *Server) shelfPage(w http.ResponseWriter, r *http.Request) {
	id, f := r.PathValue("kind"), r.URL.Query()
	v := shelfView{Q: clip(f.Get("q"), 200), Cat: clip(f.Get("cat"), 80), Sort: f.Get("sort"), Folder: clip(f.Get("folder"), 200), Books: s.takesBooks()}
	h := s.hides(r)
	class := id
	switch id {
	case "basics":
		v.kind, v.Basics = kind{id, "Basic skills"}, basics
		s.render(w, r, 200, "shelf", v.Title, "library", v)
		return
	case "collections":
		v.kind = kind{id, "Collections"}
		_, _, v.Cols = s.arranged(h)
		s.render(w, r, 200, "shelf", v.Title, "library", v)
		return
	case "all":
		v.kind, class = kind{id, "Everything"}, ""
	default:
		i := slices.IndexFunc(kinds, func(k kind) bool { return k.ID == id })
		if i < 0 {
			s.notFound(w, r)
			return
		}
		v.kind = kinds[i]
	}
	if id != "all" {
		v.Folder = ""
	}
	list := s.things(class, v.Folder, h)
	v.All, v.Covers = len(list), id == library.Books || id == library.Pictures
	seen := map[string]string{}
	for _, t := range list {
		for _, x := range t.Subjects {
			if k := strings.ToLower(x); seen[k] == "" {
				seen[k] = x
			}
		}
	}
	for _, x := range seen {
		v.Subjects = append(v.Subjects, x)
	}
	slices.SortFunc(v.Subjects, func(a, b string) int { return cmp.Compare(strings.ToLower(a), strings.ToLower(b)) })
	words := library.Terms(v.Q)
	score := map[string]int{}
	list = slices.DeleteFunc(list, func(t thing) bool {
		if v.Cat != "" && !slices.ContainsFunc(t.Subjects, func(x string) bool { return strings.EqualFold(x, v.Cat) }) {
			return true
		}
		if len(words) > 0 {
			score[t.URL] = library.Score(t.text, len(t.Title), words)
			return score[t.URL] == 0
		}
		return false
	})
	byTitle := func(a, b thing) int { return cmp.Compare(sortTitle(a.Title), sortTitle(b.Title)) }
	slices.SortStableFunc(list, func(a, b thing) int {
		switch v.Sort {
		case "author":
			// Those without an author come last.
			return cmp.Or(cmp.Compare(btoi(a.By == ""), btoi(b.By == "")), cmp.Compare(strings.ToLower(a.By), strings.ToLower(b.By)), byTitle(a, b))
		case "new":
			return cmp.Or(cmp.Compare(b.Time, a.Time), byTitle(a, b))
		case "title":
			return byTitle(a, b)
		}
		return cmp.Or(cmp.Compare(score[b.URL], score[a.URL]), byTitle(a, b)) // the best match first
	})
	v.N, v.Filters = len(list), v.All > 1
	v.Pages = max(1, (v.N+shelfPage-1)/shelfPage)
	v.Page, _ = strconv.Atoi(f.Get("page"))
	v.Page = max(1, min(v.Page, v.Pages))
	v.Things = list[(v.Page-1)*shelfPage : min(v.N, v.Page*shelfPage)]
	to := func(n int) string {
		u := url.Values{}
		for k, x := range map[string]string{"q": v.Q, "cat": v.Cat, "sort": v.Sort, "folder": v.Folder} {
			if x != "" {
				u.Set(k, x)
			}
		}
		if n > 1 {
			u.Set("page", fmt.Sprint(n))
		}
		if len(u) == 0 {
			return "/shelf/" + id
		}
		return "/shelf/" + id + "?" + u.Encode()
	}
	if v.Page > 1 {
		v.Prev = to(v.Page - 1)
	}
	if v.Page < v.Pages {
		v.Next = to(v.Page + 1)
	}
	title := v.Title
	if v.Folder != "" {
		title = v.Folder
	}
	s.render(w, r, 200, "shelf", title, "library", v)
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// sortTitle sets a title as a shelf would: “The Martian” is under M.
func sortTitle(t string) string {
	t = inOrder(t)
	for _, a := range []string{"the ", "a ", "an ", "el ", "la ", "los ", "las "} {
		if x, ok := strings.CutPrefix(t, a); ok && x != "" {
			return x
		}
	}
	return t
}

// Small covers are made once and kept, because a page shows many of them.

func (s *Server) coverDir() string { return filepath.Join(s.opt.DataDir, "covers") }

func coverURL(d library.Doc) string {
	return "/cover/" + escapePath(d.Path) + "?v=" + coverID(d)[:10]
}

func coverID(d library.Doc) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "1 %s %d %d", d.Path, d.Size, d.Modified().UnixNano()))
	return hex.EncodeToString(sum[:12])
}

// makeCover gives the file with the small cover of a document. An empty file
// means that there can be none, so that nobody tries over and over.
func (s *Server) makeCover(d library.Doc) (string, error) {
	to := filepath.Join(s.coverDir(), coverID(d)+".jpg")
	if _, err := os.Stat(to); err == nil {
		return to, nil
	}
	var data []byte
	var err error
	const most = 40 << 20
	if d.Kind == "book" {
		var b *ebook.Book
		if b, err = ebook.Open(d.File()); err == nil {
			data, err = b.Read(b.Cover, most)
			b.Close()
		}
	} else {
		var f *os.File
		if f, err = os.Open(d.File()); err == nil {
			data, err = io.ReadAll(io.LimitReader(f, most))
			f.Close()
		}
	}
	var small []byte
	if err == nil {
		small, err = picture.Small(data, 360)
	}
	if err != nil {
		log.Printf("cover of %s: %v", d.Path, err)
		small = nil
	}
	if err := os.MkdirAll(s.coverDir(), 0o755); err != nil {
		return "", err
	}
	return to, store.WriteFile(to, small, 0o644)
}

func (s *Server) cover(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lib.Doc(r.PathValue("path"))
	if !ok || !d.HasCover() {
		http.NotFound(w, r)
		return
	}
	file, err := s.makeCover(d)
	if err == nil {
		if st, err := os.Stat(file); err == nil && st.Size() > 0 {
			w.Header().Set("Content-Type", "image/jpeg")
			if r.FormValue("v") == coverID(d)[:10] {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFile(w, r, file)
			return
		}
	}
	http.NotFound(w, r)
}

// makeCovers makes those that are missing, in the background, and clears out
// those of files that are gone.
func (s *Server) makeCovers(lib *library.Library, stopped func() bool) {
	keep := map[string]bool{}
	for _, d := range lib.Docs() {
		if !d.HasCover() {
			continue
		}
		if stopped() {
			return
		}
		keep[coverID(d)+".jpg"] = true
		if _, err := s.makeCover(d); err != nil {
			log.Print("covers: ", err)
			return
		}
	}
	old, _ := os.ReadDir(s.coverDir())
	for _, f := range old {
		// A file that was just added may have been too late for the list.
		if st, err := f.Info(); err == nil && !keep[f.Name()] && strings.HasSuffix(f.Name(), ".jpg") && time.Since(st.ModTime()) > time.Hour {
			os.Remove(filepath.Join(s.coverDir(), f.Name()))
		}
	}
}
