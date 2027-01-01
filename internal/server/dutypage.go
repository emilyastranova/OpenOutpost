package server

import (
	"fmt"
	"net/http"
	"slices"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/library"
	"openoutpost/internal/load"
	"openoutpost/internal/store"
)

// The Duties page starts with what needs someone. Below are all the tools, in
// groups, and each says what it is for and how it is set.

type dutyTool struct {
	URL, Title, About string
	State             string // how it is now, or empty
	Bad               bool   // the state needs a look
}

type dutyGroup struct {
	Title string
	Tools []dutyTool
}

func some(n int, one, many string) string {
	switch n {
	case 0:
		return "None yet"
	case 1:
		return fmt.Sprintf(one, n)
	}
	return fmt.Sprintf(many, n)
}

func (s *Server) dutyTools(r *http.Request, duty accounts.Duty) (out []dutyGroup) {
	c, demo := s.config(), s.DemoEvery() != ""
	var list []dutyTool
	add := func(may bool, t dutyTool) {
		if may {
			list = append(list, t)
		}
	}
	group := func(title string) {
		if len(list) > 0 {
			out = append(out, dutyGroup{title, list})
		}
		list = nil
	}

	if duty.Steward() {
		posting := "Everyone can post"
		if c.AccountsOnly {
			posting = "Only people with an account can post"
		}
		if c.NoSignUp {
			posting = "Nobody can make a new account"
		}
		n := len(s.acc.List())
		add(true, dutyTool{"/operator/accounts", "Accounts and roles", "Share the work, and help someone who cannot sign in.", some(n, "%d account", "%d accounts"), false})
		add(true, dutyTool{"/operator/accounts#posting", "Who can post", "Let guests post or only people with an account, and allow new accounts.", posting, false})
	}
	if duty.Sees() {
		n := len(s.db.List(func(i store.Item) bool { return i.Hidden }))
		state := ""
		if n > 0 {
			state = some(n, "%d is hidden", "%d are hidden")
		}
		add(true, dutyTool{"/operator/posts", "Hidden and removed posts", "Show something again that was hidden.", state, false})
	}
	group("People and posts")

	if duty.Librarian() {
		add(true, dutyTool{"/operator/files", "Add files", "Books, videos, PDFs and anything else from your device.", "", false})
		who := "Only librarians add books"
		switch c.Books {
		case booksByMembers:
			who = "People with an account can add books"
		case booksByAll:
			if who = "Everyone can add books"; c.AccountsOnly {
				who = "People with an account can add books"
			}
		}
		add(true, dutyTool{"/operator/books", "Books from visitors", "Choose who may add e-books, and look through what they added.", who, false})
		add(true, dutyTool{"/operator/content", "Library content", "Download Wikipedia, guides and maps, and remove them.", some(len(s.lib.Archives()), "%d archive", "%d archives"), false})
	}
	n := 0
	for _, d := range s.lib.Docs() {
		if d.Kind == "app" {
			n++
		}
	}
	add(duty.Technician(), dutyTool{"/operator/apps", "Apps", "Programs that people can install from here without Internet.", some(n, "%d app", "%d apps"), false})
	group("Library")

	add(duty.Announcer(), dutyTool{"/bulletins#write", "Write a bulletin", "Official news, shown first on the home page.", "", false})
	named := c.Name
	add(duty.Steward() || duty.Announcer(), dutyTool{"/operator/branding", "Name and contacts", "The name, colour and seal of this outpost, and whom people can call.", named, false})
	add(!demo && (duty.Steward() || duty.Technician()), dutyTool{"/resources", "Sheets to print", "How to connect, cards to hand out and the contacts, on paper.", "", false})
	group("What people see")

	if duty.Liaison() {
		n := 0
		s.net.mu.Lock()
		for _, x := range s.net.Outposts {
			if x.Trust == trusted {
				n++
			}
		}
		s.net.mu.Unlock()
		add(true, dutyTool{"/operator/outposts", "Other outposts", "Decide whom to trust, and what to do with their parcels.", some(n, "%d is trusted", "%d are trusted"), false})
		add(true, dutyTool{"/operator/links", "Links", "Exchange news by radio, cable or sound, without a runner.", some(s.linkCount(), "%d link", "%d links"), false})
		add(true, dutyTool{"/operator/keys", "Signing keys", "Confirm that a key belongs to the person who says so.", some(len(s.allKeys()), "%d key", "%d keys"), false})
	}
	group("Connections")

	if duty.Technician() {
		last, due := s.needsBackup()
		state := "There is none yet"
		if last > 0 {
			state = "The last one is from " + time.Unix(last, 0).Format("2 Jan 2006")
		}
		add(true, dutyTool{"/operator/backup", "Backup", "Save everything that people wrote, or bring it back.", state, due})
	}
	if x := s.space(); x.Known && !demo {
		add(duty.Technician() || duty.Librarian(), dutyTool{"/space", "Storage", "How full the drive is, and what takes up the room.", fmt.Sprintf("%d%% full", x.Percent), x.Level != ""})
	}
	if duty.Technician() {
		on := 0
		for _, p := range s.plug.List() {
			if p.Enabled {
				on++
			}
		}
		add(true, dutyTool{"/operator/plugins", "Plugins", "Turn on a calendar, market, games and more, or add your own.", some(on, "%d is on", "%d are on"), false})
		memory := ""
		used, known := load.Memory()
		if known && used >= 90 {
			memory = "The memory is nearly full"
		}
		add(!demo, dutyTool{"/operator/load", "Load", "How busy the processor, the memory and the network are.", memory, memory != ""})
		add(true, dutyTool{"/operator/host", "This computer", "Wi-Fi, clock, restarting and turning off.", "", false})
		add(true, dutyTool{"/operator/certificate", "Certificate", "The secure address, and sharing a certificate in a town.", "", false})
		add(!demo, dutyTool{"/pi", "Set up a Raspberry Pi", "Make a memory card for another outpost.", "", false})
	}
	group("This machine")
	return
}

// postsPage lists what was hidden here, and what was removed for good.
func (s *Server) postsPage(w http.ResponseWriter, r *http.Request) {
	d := map[string]any{"Hidden": s.presentAll(s.db.List(func(i store.Item) bool { return i.Hidden }))}
	if s.duty(r).Steward() {
		d["Removed"], d["Accepted"] = s.db.Removed(), r.URL.Query().Get("accepted") != ""
	}
	s.render(w, r, 200, "dutyposts", "Hidden and removed posts", "operator", d)
}

func (s *Server) keysDuty(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, 200, "dutykeys", "Signing keys", "operator", map[string]any{"Keys": s.allKeys()})
}

// booksDuty is where librarians decide who may add books, and look through
// those that visitors added. The newest come first.
func (s *Server) booksDuty(w http.ResponseWriter, r *http.Request) {
	c := s.config()
	one, all := c.bookLimits()
	n, used := s.booksAdded()
	list := slices.DeleteFunc(s.lib.Docs(), func(d library.Doc) bool { return d.Info.By == "" || d.Info.Code != "" })
	slices.SortStableFunc(list, func(a, b library.Doc) int { return b.Modified().Compare(a.Modified()) })
	s.render(w, r, 200, "dutybooks", "Books from visitors", "operator", map[string]any{"Who": c.Books, "BookSize": one >> 20, "BookRoom": all >> 20,
		"Added": n, "Used": used, "Members": c.AccountsOnly, "Saved": r.FormValue("saved") != "", "Books": list, "Demo": s.DemoEvery() != ""})
}

func (s *Server) linkCount() int {
	s.links.mu.Lock()
	defer s.links.mu.Unlock()
	return len(s.links.List)
}
