package server

import (
	"cmp"
	"net/http"
	"slices"

	"openoutpost/internal/content"
	"openoutpost/internal/library"
)

// Everyone can see how full the outpost is, so that nobody brings a large file
// for nothing, and someone notices before there is no room.

type space struct {
	Known       bool
	Free, Total int64  // Free is what can still be added
	Percent     int    // of the drive that is in use
	Level       string // empty, "low" or "full"
}

func spaceOf(dir string) space {
	free, total, ok := content.Disk(dir)
	if !ok || total <= 0 {
		return space{}
	}
	return fill(free, total)
}

func fill(free, total int64) space {
	// Nothing may take the last bit, which the outpost needs to go on working.
	x := space{Known: true, Free: max(0, free-keepFree), Total: total}
	x.Percent = int(100 * float64(total-x.Free) / float64(total))
	switch {
	case x.Free == 0:
		x.Percent, x.Level = 100, "full"
	case x.Percent >= 90 && x.Free < 20e9: // a tenth of a large drive is plenty
		x.Level = "low"
	}
	return x
}

func (s *Server) space() space { return spaceOf(s.opt.LibraryDir) }

type spaceUse struct {
	Title, URL string
	Size       int64
	Percent    int // of the drive
}

func (s *Server) spacePage(w http.ResponseWriter, r *http.Request) {
	if s.DemoEvery() != "" {
		s.notFound(w, r)
		return
	}
	x := s.space()
	sizes := map[string]int64{}
	for _, d := range s.lib.Docs() {
		switch d.Kind {
		case "app":
			sizes["apps"] += d.Size
		case "map":
			sizes["maps"] += d.Size
		default:
			sizes[d.Class] += d.Size
		}
	}
	for _, z := range s.lib.Archives() {
		sizes["reference"] += z.Size
	}
	var uses []spaceUse
	var sum int64
	add := func(title, url string, n int64) {
		if n > 0 {
			sum += n
			u := spaceUse{Title: title, URL: url, Size: n}
			if x.Known {
				u.Percent = int(min(100, 100*float64(n)/float64(x.Total)))
			}
			uses = append(uses, u)
		}
	}
	for _, k := range kinds {
		title := k.Title
		if k.ID == library.Pages {
			title = "Pages in the library"
		}
		add(title, "/shelf/"+k.ID, sizes[k.ID])
	}
	add("Apps", "/apps", sizes["apps"])
	add("Maps", "/maps", sizes["maps"])
	// With the library on a drive of its own, the rest has room elsewhere.
	data := spaceOf(s.opt.DataDir)
	apart := x.Known && data.Known && data.Total != x.Total
	if !apart {
		add("Pictures in posts", "/board", s.imageUse())
	}
	slices.SortStableFunc(uses, func(a, b spaceUse) int { return cmp.Compare(b.Size, a.Size) })
	v := map[string]any{"Space": x, "Uses": uses, "Rest": int64(0), "Data": data, "Apart": apart}
	if x.Known {
		free, total, _ := content.Disk(s.opt.LibraryDir)
		v["Rest"] = max(0, total-free-sum)
	}
	s.render(w, r, 200, "space", "Storage", "space", v)
}
