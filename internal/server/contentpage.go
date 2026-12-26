package server

import (
	"log"
	"net/http"
	"strconv"
	"strings"

	"openoutpost/internal/content"
	"openoutpost/internal/library"
	"openoutpost/internal/search"
)

type archiveRow struct {
	library.Archive
	Indexed  bool
	IndexUse int64 // size of the index, or an estimate of it
	Job      *indexJob
	Kiwix    bool // it can be downloaded again
	Broken   bool // not what was downloaded
	Check    *edition
}

func (s *Server) archiveRows() []archiveRow {
	var out []archiveRow
	for _, z := range s.lib.Archives() {
		r := archiveRow{Archive: z, Job: s.idx.job(z.Name), IndexUse: search.Estimate(z.Articles, z.Size)}
		_, date := content.Edition(z.Path())
		r.Kiwix, r.Broken, r.Check = date != "", z.Prov.Integrity == library.Changed, s.kiwix.get(z.Name)
		r.Indexed = s.idx.use(z, func(x *search.Index) { r.IndexUse = x.Size })
		out = append(out, r)
	}
	return out
}

type choice struct {
	content.Item
	Picked bool
	Have   bool
	Index  int64
}

type choices struct {
	Title string
	Items []choice
}

// have reports whether some edition of an archive is in the library.
func (s *Server) have(i content.Item) bool {
	prefix := i.Name
	if i.Flavour != "" {
		prefix += "_" + i.Flavour
	}
	for _, z := range s.lib.Archives() {
		// File names end in the edition, such as _2026-10.
		if rest, ok := strings.CutPrefix(z.Name, prefix+"_"); ok && len(rest) >= 7 && rest[0] == '2' {
			return true
		}
	}
	return false
}

func (s *Server) contentData(r *http.Request) map[string]any {
	picked := map[string]bool{}
	preset := r.URL.Query().Get("preset")
	for _, p := range content.Presets {
		if p.ID == preset {
			for _, id := range p.Items {
				picked[id] = true
			}
		}
	}
	for _, id := range r.Form["item"] {
		picked[id] = true
	}
	var groups []choices
	var total, index int64
	for _, g := range content.Essentials {
		c := choices{Title: g.Title}
		for _, i := range g.Items {
			x := choice{Item: i, Picked: picked[i.ID()], Have: s.have(i), Index: search.Estimate(i.Titles, i.Bytes)}
			if x.Picked && !x.Have {
				total += i.Bytes
				index += x.Index
			}
			c.Items = append(c.Items, x)
		}
		groups = append(groups, c)
	}
	free, known := content.Free(s.opt.LibraryDir)
	d := map[string]any{"Groups": groups, "Presets": content.Presets, "Preset": preset, "Total": total, "IndexTotal": index,
		"Distances": []int{5, 10, 25, 50, 100, 200, 400}, "Free": free, "FreeKnown": known, "Jobs": s.down.Jobs(), "Pending": s.down.Pending(), "Archives": s.archiveRows(),
		"LibraryDir": s.opt.LibraryDir, "Docs": len(s.lib.Docs()), "Tight": known && total+s.down.Pending() > free}
	busy := false
	for _, j := range s.down.Jobs() {
		busy = busy || j.Active() || j.State == content.Waiting // it starts any moment
	}
	for _, a := range d["Archives"].([]archiveRow) {
		busy = busy || a.Job != nil && a.Job.State != "failed"
	}
	checking, checked, newer, failed := s.kiwix.state(d["Archives"].([]archiveRow))
	d["Checking"], d["Checked"], d["Newer"], d["Unchecked"] = checking, checked, newer, failed
	busy = busy || checking
	d["Cut"], d["Map"] = s.cut.view(), mapForm{Km: 25, Detail: 14}
	d["Busy"] = busy || s.cut.view().State == "downloading"
	return d
}

func (s *Server) contentPage(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	d := s.contentData(r)
	q, lang := strings.TrimSpace(r.URL.Query().Get("q")), strings.TrimSpace(r.URL.Query().Get("lang"))
	if q != "" || lang != "" {
		found, err := s.down.Client.Search(r.Context(), q, lang)
		if err != nil {
			d["SearchError"] = err.Error()
		}
		d["Found"], d["Searched"] = found, true
	}
	d["Q"], d["Lang"] = q, lang
	s.render(w, r, 200, "content", "Library content", "operator", d)
}

func (s *Server) contentAdd(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	if r.FormValue("do") == "estimate" {
		s.render(w, r, 200, "content", "Library content", "operator", s.contentData(r))
		return
	}
	index := r.FormValue("index") != ""
	for _, id := range r.Form["item"] {
		if i, ok := content.Find(id); ok {
			if !s.have(i) {
				t := i.Title
				if i.Edition != "" {
					t += " (" + strings.ToLower(i.Edition) + ")"
				}
				s.down.Add(id, t, i.Bytes, index)
			}
		} else if size, err := strconv.ParseInt(r.FormValue("size"), 10, 64); err == nil && size > 0 {
			s.down.Add(id, r.FormValue("title"), size, index)
		}
	}
	http.Redirect(w, r, "/operator/content#downloads", http.StatusSeeOther)
}

func (s *Server) contentJob(w http.ResponseWriter, r *http.Request) {
	id := r.FormValue("id")
	switch r.FormValue("do") {
	case "pause":
		s.down.Pause(id)
	case "resume":
		s.down.Resume(id)
	case "remove":
		s.down.Remove(id)
	}
	http.Redirect(w, r, "/operator/content#downloads", http.StatusSeeOther)
}

func (s *Server) contentIndex(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("do") == "check" {
		s.checkEditions()
		http.Redirect(w, r, "/operator/content#archives", http.StatusSeeOther)
		return
	}
	z, ok := s.lib.Archive(r.FormValue("archive"))
	if !ok {
		s.notFound(w, r)
		return
	}
	switch r.FormValue("do") {
	case "build":
		s.idx.build(z)
	case "stop":
		s.idx.cancel(z.Name)
	case "delete":
		if err := s.idx.remove(z); err != nil {
			s.message(w, r, 500, "The index could not be deleted", err.Error())
			return
		}
	case "again", "update":
		if err := s.fetchAgain(r.Context(), z); err != nil {
			s.message(w, r, 502, "It cannot be downloaded now", capital(say(r, err.Error()))+".")
			return
		}
		http.Redirect(w, r, "/operator/content#downloads", http.StatusSeeOther)
		return
	case "remove":
		if r.FormValue("sure") == "" {
			d := archiveRow{Archive: z}
			_, date := content.Edition(z.Path())
			d.Kiwix = date != ""
			s.idx.use(z, func(x *search.Index) { d.IndexUse = x.Size })
			s.render(w, r, 200, "removearchive", "Remove this archive?", "operator", d)
			return
		}
		if err := s.removeArchive(z); err != nil {
			s.message(w, r, 500, "The archive could not be removed", err.Error())
			return
		}
	}
	http.Redirect(w, r, "/operator/content#archives", http.StatusSeeOther)
}

// downloaded builds a search index for a new archive if that was asked for.
func (s *Server) downloaded(j content.Job, rel string) {
	log.Printf("added %s to the library", rel)
	index := j.Index
	if old, ok := s.lib.ArchiveAt(j.Replaces); ok && j.Replaces != rel {
		index = index || s.idx.use(old, nil)
		if err := s.removeArchive(old); err != nil {
			log.Printf("remove %s: %v", old.Name, err)
		}
	}
	if z, ok := s.lib.ArchiveAt(rel); ok && index && !s.idx.use(z, nil) {
		s.idx.build(z)
	}
}
