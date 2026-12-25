package search

import (
	"runtime"

	"openoutpost/internal/clean"
	"openoutpost/internal/zim"
)

// Estimate is an upper guess at the size of an index before building it.
// Long encyclopedia articles take about 1.2 KB each.
func Estimate(titles uint32, archive int64) int64 {
	return min(int64(titles)*1200, archive*3/10)
}

type page struct {
	ref         zim.PageRef
	html        []byte
	title, text string
	done        chan struct{}
}

// BuildArchive writes a full-text index of an archive to path.
func BuildArchive(a *zim.Archive, path string, progress func(done, total int), stop func() bool) error {
	refs, err := a.Pages(stop)
	if err != nil {
		return err
	}
	b, err := NewBuilder(path, a.UUID())
	if err != nil {
		return err
	}
	defer b.Abort()

	// Cleaning HTML is most of the work, so it is shared between processors.
	// One is left free to keep serving visitors.
	workers := max(1, runtime.NumCPU()-1)
	work, order := make(chan *page), make(chan *page, workers*4)
	for range workers {
		go func() {
			for p := range work {
				if p.html != nil {
					c := clean.HTML(string(p.html), nil)
					if c.Refresh == "" {
						p.title, p.text = c.Title, c.Text
					}
					p.html = nil
				}
				close(p.done)
			}
		}()
	}
	failed := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		n := 0
		var bad error
		for p := range order {
			<-p.done
			if bad == nil && p.text != "" {
				if bad = b.Add(p.ref.Index, p.title, p.text); bad != nil {
					failed <- bad
				}
			}
			if n++; n%50 == 0 {
				progress(n, len(refs))
			}
		}
	}()
	err = a.ReadPages(refs, func(i int, html []byte) error {
		select {
		case e := <-failed:
			return e
		default:
		}
		if stop() {
			return zim.ErrStopped
		}
		p := &page{ref: refs[i], html: html, done: make(chan struct{})}
		order <- p
		work <- p
		return nil
	})
	close(work)
	close(order)
	<-finished
	if err == nil {
		select {
		case err = <-failed:
		default:
		}
	}
	if err != nil {
		return err
	}
	progress(len(refs), len(refs))
	return b.Finish()
}
