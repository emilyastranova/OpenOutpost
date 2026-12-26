package server

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"strings"

	"openoutpost/internal/plugins"
)

// The operator's page for plugins. Each can be added, updated, turned off and
// removed by itself, while the outpost and the others keep running.

type pluginView struct {
	*plugins.Plugin
	Opens string   // its first page
	Links []string // names of the kinds of links it adds
}

func (s *Server) pluginsPage(w http.ResponseWriter, r *http.Request) {
	s.plug.Look() // someone may have put one into the folder
	s.showPlugins(w, r, 200, "")
}

func (s *Server) showPlugins(w http.ResponseWriter, r *http.Request, status int, problem string) {
	var added, bundled []pluginView
	for _, p := range s.plug.List() {
		v := pluginView{Plugin: p, Opens: p.Front()}
		for _, k := range p.LinkKinds() {
			v.Links = append(v.Links, k.Name)
		}
		if p.Installed {
			added = append(added, v)
		} else {
			bundled = append(bundled, v)
		}
	}
	s.render(w, r, status, "plugins", "Plugins", "operator", map[string]any{"Added": added, "Bundled": bundled, "Error": problem, "Done": r.URL.Query().Get("done"), "Folder": s.opt.PluginDirs})
}

// pluginToggle does what the buttons on the page say.
func (s *Server) pluginToggle(w http.ResponseWriter, r *http.Request) {
	id, do, done := r.FormValue("id"), r.FormValue("do"), ""
	if e := r.FormValue("enable"); e == "1" {
		do = "on"
	} else if e != "" {
		do = "off"
	}
	p := s.plug.Find(id)
	if p == nil {
		s.notFound(w, r)
		return
	}
	name := p.Name
	s.withPluginLinks(id, func() {
		var err error
		switch do {
		case "on", "off":
			s.plug.Set(id, do == "on")
		case "reload":
			s.plug.Set(id, p.Enabled)
			done = name + " was started again."
		case "back":
			if err = s.plug.Back(id); err == nil {
				done = name + " is back to version " + s.plug.Find(id).Version + "."
			}
		case "remove":
			if err = s.plug.Uninstall(id, r.FormValue("data") != ""); err == nil {
				done = name + " was removed."
			}
		}
		if err == nil {
			err = s.notePlugin(id)
		}
		if err != nil {
			done = ""
			s.showPlugins(w, r, 500, sentence(err))
			do = "failed"
		}
	})
	if do == "failed" {
		return
	}
	to := "/operator/plugins"
	if done != "" {
		to += "?done=" + url.QueryEscape(done)
	}
	http.Redirect(w, r, to+"#p-"+id, http.StatusSeeOther)
}

// notePlugin saves whether a plugin is on, for the next start.
func (s *Server) notePlugin(id string) error {
	p := s.plug.Find(id)
	return s.update(func(c *Config) error {
		c.Plugins = maps.Clone(c.Plugins)
		delete(c.Plugins, id)
		if p != nil && p.Enabled {
			c.Plugins[id] = true
		}
		return nil
	})
}

func (s *Server) pluginInstall(w http.ResponseWriter, r *http.Request) {
	fail := func(t string) { s.showPlugins(w, r, 400, t) }
	f, _, err := r.FormFile("file")
	if err != nil {
		fail("Choose a zip file first")
		return
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		fail("The file did not arrive in one piece")
		return
	}
	var c plugins.Change
	id := plugins.ZipID(b)
	s.withPluginLinks(id, func() { c, err = s.plug.Install(bytes.NewReader(b), int64(len(b))) })
	if err != nil {
		fail(sentence(err))
		return
	}
	if err := s.notePlugin(c.ID); err != nil {
		fail(sentence(err))
		return
	}
	done := ""
	switch {
	case c.Was == "":
		done = c.Name + " was added. See below what it can do, then turn it on."
	case c.Asks:
		done = fmt.Sprintf("%s was updated from version %s to %s. It asks for more than before, so it is off. See below what it can do, then turn it on.", c.Name, c.Was, c.Version)
	default:
		done = fmt.Sprintf("%s was updated from version %s to %s.", c.Name, c.Was, c.Version)
	}
	log.Print("plugins: ", done)
	http.Redirect(w, r, "/operator/plugins?done="+url.QueryEscape(done)+"#p-"+c.ID, http.StatusSeeOther)
}

func (s *Server) pluginDownload(w http.ResponseWriter, r *http.Request) {
	p := s.plug.Find(r.URL.Query().Get("id"))
	if p == nil {
		s.notFound(w, r)
		return
	}
	var b bytes.Buffer
	if err := p.Zip(&b); err != nil {
		s.message(w, r, 500, "The plugin could not be packed", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", p.ID+"-"+strings.Trim(fileName(p.Version), "-")+".zip"))
	w.Write(b.Bytes())
}
