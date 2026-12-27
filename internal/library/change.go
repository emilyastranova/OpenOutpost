package library

import (
	"errors"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// Path is where the archive is in the library folder.
func (a Archive) Path() string { return a.rel }

// Indexed files can be open for reading. Most systems let them be replaced or
// deleted all the same, but Windows does not, so there the archive is closed
// first. Someone reading it at that moment gets an error.
func (l *Library) freeing(rel string, f func() error) error {
	err := f()
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return err
	}
	z, ok := l.ArchiveAt(rel)
	if !ok {
		return err
	}
	l.hide(rel)
	z.Zim.Close()
	if err = f(); err != nil { // still there, so open it again
		l.background(l.rescan)
	}
	return err
}

func (l *Library) hide(rel string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.zims = slices.DeleteFunc(slices.Clone(l.zims), func(z *Archive) bool { return z.rel == rel })
}

func (l *Library) rescan() {
	if err := l.Rescan(); err != nil {
		log.Print("library: ", err)
	}
}

// Replace moves a finished download to its place in the library.
func (l *Library) Replace(from, rel string) error {
	return l.freeing(rel, func() error { return os.Rename(from, filepath.Join(l.dir, filepath.FromSlash(rel))) })
}

// Remove deletes an archive. It is gone from the library at once. The notes
// about it follow, as a check of a large file may have to end first.
func (l *Library) Remove(z Archive) error {
	if err := l.freeing(z.rel, func() error { return os.Remove(z.file) }); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	l.hide(z.rel)
	l.background(func() {
		if err := l.unrecord(z.rel); err != nil {
			log.Print("library: ", err)
		}
		l.rescan()
	})
	return nil
}

func (l *Library) unrecord(rel string) error {
	l.scan.Lock()
	defer l.scan.Unlock()
	if _, err := os.Stat(filepath.Join(l.dir, filepath.FromSlash(rel))); err == nil {
		return nil // it has come back meanwhile
	}
	m, err := ReadSources(l.dir)
	if err != nil {
		return err
	}
	if _, ok := m[rel]; !ok {
		return nil
	}
	delete(m, rel)
	return WriteSources(l.dir, m)
}

// Describe changes what is known about where a file came from.
func (l *Library) Describe(rel string, info SourceInfo) error {
	l.scan.Lock()
	m, err := ReadSources(l.dir)
	if err == nil {
		m[rel] = info
		err = WriteSources(l.dir, m)
	}
	l.scan.Unlock()
	if err != nil {
		return err
	}
	return l.Rescan()
}

// Gather puts files that are here already in a collection.
func (l *Library) Gather(docs []Doc, collection string) error {
	l.scan.Lock()
	m, err := ReadSources(l.dir)
	if err == nil {
		for _, d := range docs {
			i := m[d.Path]
			i.Collection = collection
			m[d.Path] = i
		}
		err = WriteSources(l.dir, m)
	}
	l.scan.Unlock()
	if err != nil {
		return err
	}
	return l.Rescan()
}

// RemoveDoc deletes a file that is not an archive.
func (l *Library) RemoveDoc(d Doc) error {
	if err := os.Remove(d.file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	l.mu.Lock()
	docs := maps.Clone(l.docs)
	delete(docs, d.Path)
	l.docs, l.list = docs, slices.DeleteFunc(slices.Clone(l.list), func(x *Doc) bool { return x.Path == d.Path })
	l.mu.Unlock()
	l.background(func() {
		if err := l.unrecord(d.Path); err != nil {
			log.Print("library: ", err)
		}
		l.rescan()
	})
	return nil
}
