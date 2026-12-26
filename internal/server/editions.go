package server

import (
	"context"
	"sync"
	"time"

	"openoutpost/internal/content"
	"openoutpost/internal/library"
)

// edition is what Kiwix offers now for an archive in the library.
type edition struct {
	content.Entry
	Newer bool
	Error string
}

// editions remembers the last check for updates. Kiwix is only asked when an
// operator wants to know.
type editions struct {
	mu            sync.Mutex
	busy, checked bool
	m             map[string]edition // by name of the archive
}

func (e *editions) get(name string) *edition {
	e.mu.Lock()
	defer e.mu.Unlock()
	if x, ok := e.m[name]; ok {
		return &x
	}
	return nil
}

func (e *editions) state(rows []archiveRow) (busy, checked bool, newer, failed int) {
	for _, r := range rows {
		if r.Check != nil && r.Check.Newer {
			newer++
		} else if r.Check != nil && r.Check.Error != "" {
			failed++
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.busy, e.checked, newer, failed
}

func (s *Server) newest(ctx context.Context, z library.Archive) edition {
	e, err := s.down.Client.Newest(ctx, z.Path(), z.Zim.Meta("Name"))
	if err != nil {
		return edition{Error: err.Error()}
	}
	_, have := content.Edition(z.Path())
	return edition{Entry: e, Newer: e.Edition() > have}
}

func (s *Server) checkEditions() {
	s.kiwix.mu.Lock()
	defer s.kiwix.mu.Unlock()
	if s.kiwix.busy {
		return
	}
	s.kiwix.busy, s.kiwix.checked, s.kiwix.m = true, false, map[string]edition{}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		var wg sync.WaitGroup
		turn := make(chan struct{}, 3) // go easy on Kiwix
		for _, z := range s.lib.Archives() {
			if _, date := content.Edition(z.Path()); date == "" {
				continue // not from Kiwix, or renamed
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				turn <- struct{}{}
				defer func() { <-turn }()
				e := s.newest(ctx, z)
				s.kiwix.mu.Lock()
				s.kiwix.m[z.Name] = e
				s.kiwix.mu.Unlock()
			}()
		}
		wg.Wait()
		s.kiwix.mu.Lock()
		s.kiwix.busy, s.kiwix.checked = false, true
		s.kiwix.mu.Unlock()
	}()
}

// fetchAgain downloads the edition on offer now, to take the place of this one.
func (s *Server) fetchAgain(ctx context.Context, z library.Archive) error {
	e, err := s.down.Client.Newest(ctx, z.Path(), z.Zim.Meta("Name"))
	if err != nil {
		return err
	}
	title := z.Title
	if e.Flavour != "" {
		title += " (" + e.Flavour + ")"
	}
	s.down.Replace(e.ID(), title, e.Bytes, s.idx.use(z, nil), z.Path())
	return nil
}

func (s *Server) removeArchive(z library.Archive) error {
	s.idx.cancel(z.Name)
	if err := s.lib.Remove(z); err != nil {
		return err
	}
	s.down.Forget(z.Path())
	s.kiwix.mu.Lock()
	delete(s.kiwix.m, z.Name)
	s.kiwix.mu.Unlock()
	return s.idx.remove(z)
}

// Frees is the space that removing it gives back.
func (r archiveRow) Frees() int64 { return r.Size + r.IndexUse }
