package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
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

	"openoutpost/internal/library"
	"openoutpost/internal/store"
)

// Job states.
const (
	Waiting     = "waiting"
	Downloading = "downloading"
	Checking    = "checking"
	Done        = "done"
	Failed      = "failed"
	Paused      = "paused"
)

type Job struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
	Bytes int64  `json:"bytes"`
	Got   int64  `json:"got"`
	URL   string `json:"url,omitempty"`
	Error string `json:"error,omitempty"`
	Index bool   `json:"index,omitempty"` // build a search index afterwards
	Rate  int64  `json:"-"`               // bytes per second
	// Replaces is the file in the library that this one is to take over from.
	Replaces string `json:"replaces,omitempty"`
}

func (j Job) Percent() int {
	if j.Bytes <= 0 {
		return 0
	}
	return int(min(100, j.Got*100/j.Bytes))
}

// Left describes the remaining time.
func (j Job) Left() string {
	if j.State != Downloading || j.Rate < 1 {
		return ""
	}
	d := time.Duration((j.Bytes-j.Got)/j.Rate) * time.Second
	switch {
	case d < time.Minute:
		return "less than a minute left"
	case d < 2*time.Hour:
		return fmt.Sprintf("about %d min left", int(d.Minutes())+1)
	}
	return fmt.Sprintf("about %d hours left", int(d.Hours()+.5))
}

func (j Job) Active() bool { return j.State == Downloading || j.State == Checking }

// Manager downloads one archive at a time. The queue and partial files
// survive a restart, and interrupted downloads continue where they stopped.
type Manager struct {
	Client *Client
	lib    *library.Library
	dir    string // library folder
	file   string // saved queue
	// OnDone is called after an archive has joined the library.
	OnDone func(job Job, rel string)
	// Wait is the pause before retrying. Tests shorten it.
	Wait time.Duration

	mu     sync.Mutex
	jobs   []*Job
	cancel context.CancelFunc
	wake   chan struct{}
	quit   chan struct{}
	ended  chan struct{}
}

const spare = 200 * mb // never fill the disk completely

func NewManager(c *Client, lib *library.Library, dir, file string) *Manager {
	m := &Manager{Client: c, lib: lib, dir: dir, file: file, Wait: 5 * time.Second,
		wake: make(chan struct{}, 1), quit: make(chan struct{}), ended: make(chan struct{})}
	if b, err := os.ReadFile(file); err == nil {
		json.Unmarshal(b, &m.jobs)
	}
	for _, j := range m.jobs {
		if j.Active() {
			j.State = Waiting
		}
	}
	return m
}

func (m *Manager) Start() {
	go m.run()
	m.poke()
}

func (m *Manager) Stop() {
	close(m.quit)
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Unlock()
	<-m.ended
}

func (m *Manager) poke() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) save() {
	b, _ := json.MarshalIndent(m.jobs, "", " ")
	if err := store.WriteFile(m.file, b, 0o644); err != nil {
		log.Print("downloads: ", err)
	}
}

func (m *Manager) Jobs() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, len(m.jobs))
	for i, j := range m.jobs {
		out[i] = *j
	}
	return out
}

// Pending is how much is still to be downloaded.
func (m *Manager) Pending() (n int64) {
	for _, j := range m.Jobs() {
		if j.State == Waiting || j.Active() || j.State == Paused {
			n += j.Bytes - j.Got
		}
	}
	return n
}

// Add queues an archive.
func (m *Manager) Add(id, title string, bytes int64, index bool) { m.add(id, title, bytes, index, "") }

// Replace downloads an archive even if it is there already. The file that is
// there stays until the new one was checked. OnDone deals with an older edition.
func (m *Manager) Replace(id, title string, bytes int64, index bool, rel string) {
	m.add(id, title, bytes, index, rel)
}

// Forget takes a finished download off the list, as its file was deleted.
func (m *Manager) Forget(rel string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.jobs)
	m.jobs = slices.DeleteFunc(m.jobs, func(j *Job) bool {
		return j.State == Done && j.URL != "" && "Kiwix/"+path.Base(j.URL) == rel
	})
	if len(m.jobs) != n {
		m.save()
	}
}

func (m *Manager) add(id, title string, bytes int64, index bool, replaces string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ID != id {
			continue
		}
		if j.State == Failed || j.State == Done || j.State == Paused {
			if j.State == Done || replaces != "" {
				j.Replaces = replaces
			}
			j.State, j.Error, j.Index = Waiting, "", index
			if j.Got >= j.Bytes {
				j.Got, j.URL = 0, ""
			}
		}
		m.save()
		m.poke()
		return
	}
	m.jobs = append(m.jobs, &Job{ID: id, Title: title, State: Waiting, Bytes: bytes, Index: index, Replaces: replaces})
	m.save()
	m.poke()
}

// Pause stops a job and keeps what it has. Remove also deletes that part.
func (m *Manager) Pause(id string)  { m.end(id, false) }
func (m *Manager) Resume(id string) { m.Add(id, "", 0, m.wantsIndex(id)) }
func (m *Manager) Remove(id string) { m.end(id, true) }

func (m *Manager) wantsIndex(id string) bool {
	for _, j := range m.Jobs() {
		if j.ID == id {
			return j.Index
		}
	}
	return false
}

func (m *Manager) end(id string, remove bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, j := range m.jobs {
		if j.ID != id {
			continue
		}
		active := j.Active()
		if remove {
			m.jobs = append(m.jobs[:i], m.jobs[i+1:]...)
			if !active && j.State != Done && j.URL != "" {
				os.Remove(m.part(j.URL))
			}
			j.State = "removed"
		} else if j.State != Done {
			j.State = Paused
		}
		if active && m.cancel != nil {
			m.cancel()
		}
		m.save()
		return
	}
}

func (m *Manager) part(u string) string {
	return filepath.Join(m.dir, ".downloads", path.Base(u)+".part")
}

func (m *Manager) run() {
	defer close(m.ended)
	for {
		var job *Job
		ctx, cancel := context.WithCancel(context.Background())
		m.mu.Lock()
		for _, j := range m.jobs {
			if j.State == Waiting {
				job = j
				j.State, j.Error = Downloading, ""
				m.cancel = cancel
				m.save()
				break
			}
		}
		m.mu.Unlock()
		if job == nil {
			cancel()
			select {
			case <-m.wake:
				continue
			case <-m.quit:
				return
			}
		}
		rel, err := m.fetch(ctx, job)
		cancel()
		m.mu.Lock()
		m.cancel = nil
		job.Rate = 0
		stopping := false
		select {
		case <-m.quit:
			stopping = true
		default:
		}
		switch {
		case job.State == "removed":
			if job.URL != "" {
				os.Remove(m.part(job.URL))
			}
		case job.State == Paused:
		case stopping && err != nil:
			job.State = Waiting
		case err != nil:
			job.State, job.Error = Failed, err.Error()
			log.Printf("download %s: %v", job.ID, err)
		default:
			job.State = Done
		}
		m.save()
		done := *job
		m.mu.Unlock()
		if stopping {
			return
		}
		if err == nil && done.State == Done {
			if err := m.lib.Rescan(); err != nil {
				log.Print("library: ", err)
			}
			if m.OnDone != nil {
				m.OnDone(done, rel)
			}
		}
	}
}

func (m *Manager) set(f func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f()
}

var sumLine = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (m *Manager) fetch(ctx context.Context, j *Job) (string, error) {
	e, err := m.Client.Current(ctx, j.ID)
	if err != nil {
		return "", err
	}
	if j.URL != "" && j.URL != e.URL { // a newer edition came out meanwhile
		os.Remove(m.part(j.URL))
	}
	m.set(func() {
		j.URL, j.Bytes = e.URL, e.Bytes
		if j.Title == "" {
			j.Title = e.Title
		}
		m.save()
	})
	name := path.Base(e.URL)
	rel := "Kiwix/" + name
	final := filepath.Join(m.dir, "Kiwix", name)
	if st, err := os.Stat(final); err == nil && st.Size() == e.Bytes && j.Replaces != rel {
		m.set(func() { j.Got = j.Bytes })
		return rel, nil
	}
	sum, err := m.checksum(ctx, e.URL)
	if err != nil {
		return "", err
	}
	part := m.part(e.URL)
	for _, d := range []string{filepath.Dir(part), filepath.Dir(final)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", err
		}
	}
	for tries := 0; ; {
		before := size(part)
		if before >= e.Bytes {
			break
		}
		if free, ok := Free(m.dir); ok && free < e.Bytes-before+spare {
			return "", fmt.Errorf("not enough space: this needs %d MB more than is free", (e.Bytes-before+spare-free)/mb+1)
		}
		err := m.pull(ctx, j, e, part, before)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err == nil {
			continue
		}
		var fatal permanent
		if errors.As(err, &fatal) {
			return "", err
		}
		if tries++; size(part) > before {
			tries = 0 // it is getting somewhere
		}
		if tries == 6 {
			return "", fmt.Errorf("the connection keeps failing. What has arrived is kept, so you can continue later (%v)", err)
		}
		select {
		case <-time.After(m.Wait):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	m.set(func() { j.State, j.Got = Checking, e.Bytes; m.save() })
	got, err := library.HashFile(part)
	if err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if got != sum {
		os.Remove(part)
		m.set(func() { j.Got = 0 })
		return "", errors.New("the file did not match its published checksum, so it was thrown away. Try again")
	}
	if err := m.lib.Replace(part, rel); err != nil {
		return "", err
	}
	os.Remove(filepath.Dir(part)) // only succeeds when empty
	return rel, m.lib.Record(rel, library.SourceInfo{Download: e.URL, Retrieved: e.Issued, SHA256: sum})
}

type permanent struct{ error }

func size(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return 0
}

func (m *Manager) checksum(ctx context.Context, u string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	res, err := m.Client.get(ctx, u+".sha256")
	if err != nil {
		return "", ErrOffline
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1000))
	f := strings.Fields(strings.ToLower(string(b)))
	if res.StatusCode != 200 || len(f) == 0 || !sumLine.MatchString(f[0]) {
		return "", errors.New("Kiwix has no checksum for this file, so it cannot be checked")
	}
	return f[0], nil
}

// pull continues a partial file until it is complete or the connection drops.
func (m *Manager) pull(parent context.Context, j *Job, e Entry, part string, have int64) error {
	u, err := url.Parse(e.URL)
	if err != nil || !m.Client.Allowed(u) {
		return permanent{errors.New("that address is not on Kiwix")}
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var h []string
	if have > 0 {
		h = []string{"Range", fmt.Sprintf("bytes=%d-", have)}
	}
	res, err := m.Client.get(ctx, e.URL, h...)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	flags := os.O_WRONLY | os.O_CREATE | os.O_APPEND
	switch {
	case res.StatusCode == http.StatusPartialContent && have > 0:
		if !strings.HasPrefix(res.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", have)) {
			return errors.New("the server sent the wrong part of the file")
		}
	case res.StatusCode == 200: // starts over if the server cannot continue
		flags, have = os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0
	default:
		return fmt.Errorf("the server answered %s", res.Status)
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return permanent{err}
	}
	defer f.Close()
	stall := time.AfterFunc(time.Minute, cancel)
	defer stall.Stop()
	buf := make([]byte, 256<<10)
	begun, got, saved := time.Now(), have, time.Now()
	for {
		n, rerr := res.Body.Read(buf)
		if n > 0 {
			stall.Reset(time.Minute)
			if got+int64(n) > e.Bytes {
				return errors.New("the file is larger than announced")
			}
			if _, err := f.Write(buf[:n]); err != nil {
				return permanent{err}
			}
			got += int64(n)
			m.set(func() {
				j.Got = got
				if s := time.Since(begun).Seconds(); s > 1 {
					j.Rate = int64(float64(got-have) / s)
				}
				if time.Since(saved) > 30*time.Second {
					saved = time.Now()
					m.save()
				}
			})
		}
		if rerr == io.EOF {
			if got < e.Bytes {
				return io.ErrUnexpectedEOF
			}
			return f.Sync()
		}
		if rerr != nil {
			return rerr
		}
	}
}
