package plugins

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Every change here concerns one plugin. The others keep running, and so does
// the outpost.

const (
	maxFiles = 500
	maxSize  = 32 << 20 // of an unpacked plugin
	oldMark  = ".old-"  // the version before an update, kept to go back to
	newMark  = ".new-"
)

var errStopped = errors.New("this plugin was just changed or turned off. Try again")

// stop waits for what the plugin is doing, and lets nothing more in. So an old
// version can never write over what a new one has stored.
func (p *Plugin) stop() {
	if p.run != nil {
		p.run.mu.Lock()
		p.run.closed = true
		p.run.mu.Unlock()
	}
}

// find reads what is in the plugin folders, without starting anything.
func (m *Manager) find() (list []*Plugin) {
	seen := map[string]bool{}
	for i, dir := range m.dirs {
		entries, _ := fs.ReadDir(dir, ".")
		for _, e := range entries {
			if seen[e.Name()] || e.Name()[0] == '.' {
				continue
			}
			pdir, err := fs.Sub(dir, e.Name())
			if err != nil {
				continue
			}
			if _, err := fs.Stat(pdir, "plugin.json"); err != nil {
				continue
			}
			seen[e.Name()] = true
			man, err := readManifest(pdir, e.Name())
			p := &Plugin{Manifest: man, FS: pdir, Installed: i == 0 && m.home != ""}
			if err != nil {
				p.ID, p.Name, p.Error = e.Name(), e.Name(), err.Error()
			}
			if p.Installed {
				if old, err := readManifest(os.DirFS(filepath.Join(m.home, oldMark+p.ID)), p.ID); err == nil {
					p.Previous = old.Version
				}
			}
			list = append(list, p)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

func (m *Manager) begin(p *Plugin) {
	if p.Error != "" {
		return
	}
	var err error
	p.Enabled = true
	if p.run, err = m.start(p); err != nil {
		p.Error = err.Error()
		log.Printf("plugin %s: %v", p.ID, err)
	}
}

// Load finds plugins and starts those in enabled.
func (m *Manager) Load(enabled map[string]bool) {
	m.change.Lock()
	defer m.change.Unlock()
	for _, p := range m.List() {
		p.stop()
	}
	list := m.find()
	for _, p := range list {
		if enabled[p.ID] {
			m.begin(p)
		}
	}
	m.set(list)
}

func (m *Manager) set(list []*Plugin) {
	m.mu.Lock()
	m.list = list
	m.mu.Unlock()
}

// Look notices plugins that were put into the folder or taken out by hand. It
// leaves those that run alone.
func (m *Manager) Look() {
	m.change.Lock()
	defer m.change.Unlock()
	m.refresh("", false)
}

// refresh reads the folders again. Only the plugin with the given ID is
// restarted, if on is set.
func (m *Manager) refresh(id string, on bool) {
	old := map[string]*Plugin{}
	for _, p := range m.List() {
		old[p.ID] = p
	}
	list := m.find()
	for i, p := range list {
		o := old[p.ID]
		delete(old, p.ID)
		switch {
		case p.ID == id:
			if o != nil {
				o.stop()
			}
			if on {
				m.begin(p)
			}
		case o != nil && o.Enabled:
			list[i] = o
		}
	}
	for _, o := range old {
		o.stop()
	}
	m.set(list)
}

// Set starts, restarts or stops one plugin.
func (m *Manager) Set(id string, on bool) {
	m.change.Lock()
	defer m.change.Unlock()
	m.refresh(id, on)
}

func (m *Manager) Find(id string) *Plugin {
	for _, p := range m.List() {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// Change says what installing something did.
type Change struct {
	Manifest
	Was  string // version it replaced
	Asks bool   // it wants more than the version before, so it was turned off
}

// Install adds or updates a plugin from a zip file. A new one stays off until
// the operator has seen what it can do. If an update does not start, the
// version before it comes back.
func (m *Manager) Install(r io.ReaderAt, size int64) (c Change, err error) {
	if m.home == "" {
		return c, errors.New("this outpost has no folder for plugins")
	}
	z, err := zip.NewReader(r, size)
	if err != nil {
		return c, errors.New("this is not a zip file")
	}
	root, id, err := pluginRoot(z)
	if err != nil {
		return c, err
	}
	m.change.Lock()
	defer m.change.Unlock()
	if err := os.MkdirAll(m.home, 0o755); err != nil {
		return c, err
	}
	tmp, err := os.MkdirTemp(m.home, newMark)
	if err != nil {
		return c, err
	}
	defer os.RemoveAll(tmp)
	if err := unpack(z, root, tmp); err != nil {
		return c, err
	}
	if c.Manifest, err = readManifest(os.DirFS(tmp), id); err != nil {
		return c, err
	}
	if _, err := os.Stat(filepath.Join(tmp, "main.js")); err != nil {
		return c, errors.New("the plugin has no main.js")
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return c, err
	}
	old, here, before := m.Find(id), filepath.Join(m.home, id), filepath.Join(m.home, oldMark+id)
	on := false
	if old != nil {
		c.Was, on = old.Version, old.Enabled
		c.Asks = on && slices.ContainsFunc(c.Permissions, func(p string) bool { return !old.Can(p) })
	}
	replaced := old != nil && old.Installed
	// The version before the last one stays until it is clear that the new one
	// works.
	older := filepath.Join(m.home, newMark+"older-"+id)
	os.RemoveAll(older)
	undo := func() {
		os.RemoveAll(here)
		if replaced {
			os.Rename(before, here)
			os.Rename(older, before)
		}
	}
	if replaced {
		if err := os.Rename(before, older); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return c, err
		}
		if err := os.Rename(here, before); err != nil {
			os.Rename(older, before)
			return c, err
		}
	}
	if err := os.Rename(tmp, here); err != nil {
		undo()
		return c, err
	}
	m.refresh(id, on && !c.Asks)
	if p := m.Find(id); on && !c.Asks && p.Error != "" {
		why := p.Error
		p.stop()
		undo()
		m.refresh(id, true)
		return c, fmt.Errorf("version %s does not start, so version %s runs again: %s", c.Version, c.Was, why)
	}
	os.RemoveAll(older)
	return c, nil
}

// pluginRoot finds plugin.json, which may be in a folder of its own.
func pluginRoot(z *zip.Reader) (root, id string, err error) {
	var found *zip.File
	for _, f := range z.File {
		if path.Base(f.Name) == "plugin.json" && strings.Count(f.Name, "/") <= 1 {
			if found != nil {
				return "", "", errors.New("there is more than one plugin in this file")
			}
			found = f
		}
	}
	if found == nil {
		return "", "", errors.New("there is no plugin.json in this file")
	}
	in, err := found.Open()
	if err != nil {
		return "", "", err
	}
	defer in.Close()
	b, err := io.ReadAll(io.LimitReader(in, 64<<10))
	if err != nil {
		return "", "", err
	}
	if id, err = manifestID(b); err != nil {
		return "", "", err
	}
	return strings.TrimSuffix(found.Name, "plugin.json"), id, nil
}

func unpack(z *zip.Reader, root, to string) error {
	left := int64(maxSize)
	for n, f := range z.File {
		name, ok := strings.CutPrefix(f.Name, root)
		if !ok || name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		if n >= maxFiles {
			return errors.New("there are too many files in it")
		}
		if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) || !f.Mode().IsRegular() {
			return fmt.Errorf("it has a file that is not allowed: %q", f.Name)
		}
		if path.Base(name)[0] == '.' {
			continue // left behind by editors and file managers
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		p := filepath.Join(to, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			in.Close()
			return err
		}
		out, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			in.Close()
			return err
		}
		n, err := io.Copy(out, io.LimitReader(in, left+1))
		in.Close()
		if err2 := out.Close(); err == nil {
			err = err2
		}
		if err != nil {
			return err
		}
		if left -= n; left < 0 {
			return fmt.Errorf("it is larger than %d MB", maxSize>>20)
		}
	}
	return nil
}

// Back swaps an updated plugin with the version before it.
func (m *Manager) Back(id string) error {
	m.change.Lock()
	defer m.change.Unlock()
	p := m.Find(id)
	if p == nil || !p.Installed || p.Previous == "" {
		return errors.New("there is no earlier version")
	}
	here, before, tmp := filepath.Join(m.home, id), filepath.Join(m.home, oldMark+id), filepath.Join(m.home, newMark+id)
	os.RemoveAll(tmp)
	for _, mv := range [][2]string{{here, tmp}, {before, here}, {tmp, before}} {
		if err := os.Rename(mv[0], mv[1]); err != nil {
			return err
		}
	}
	m.refresh(id, p.Enabled)
	return nil
}

// Uninstall removes a plugin's files. One of the same name that is part of the program
// takes its place again. With data set, what it stored goes too.
func (m *Manager) Uninstall(id string, data bool) error {
	m.change.Lock()
	defer m.change.Unlock()
	p := m.Find(id)
	if p == nil || !p.Installed {
		return errors.New("only plugins that were added can be removed")
	}
	p.stop()
	if err := os.RemoveAll(filepath.Join(m.home, id)); err != nil {
		return err
	}
	os.RemoveAll(filepath.Join(m.home, oldMark+id))
	m.refresh(id, false)
	if data && m.Find(id) == nil {
		if err := os.Remove(filepath.Join(m.dataDir, id+".json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Zip packs a plugin, to install it at another outpost or to change it.
func (p *Plugin) Zip(w io.Writer) error {
	z := zip.NewWriter(w)
	err := fs.WalkDir(p.FS, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return err
		}
		b, err := fs.ReadFile(p.FS, name)
		if err != nil {
			return err
		}
		f, err := z.Create(p.ID + "/" + name)
		if err == nil {
			_, err = f.Write(b)
		}
		return err
	})
	if err != nil {
		return err
	}
	return z.Close()
}

// ZipID says which plugin a zip file holds, or "" if it is none.
func ZipID(b []byte) string {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return ""
	}
	_, id, _ := pluginRoot(z)
	return id
}

// Front is the address of the plugin's first page, if it has any.
func (p *Plugin) Front() string {
	if p.run == nil || len(p.run.pages) == 0 {
		return ""
	}
	return p.link(p.run.pages[0].Path)
}
