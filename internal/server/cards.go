package server

import (
	"compress/gzip"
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
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openoutpost/internal/accounts"
	"openoutpost/internal/card"
	"openoutpost/internal/content"
	"openoutpost/internal/host"
	"openoutpost/internal/library"
)

// An outpost can keep Raspberry Pi OS and the programs that write cards, so
// that it can prepare another one without the Internet. Both are large, so
// nothing of this is there until a technician asks for it.

const (
	systemAt = "https://downloads.raspberrypi.com/raspios_lite_armhf_latest"
	toolsAt  = "https://github.com/raspberrypi/rpi-imager/releases/latest/download/"
)

var (
	isSystem = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}\.img\.xz$`).MatchString
	toolFile = regexp.MustCompile(`^imager_([0-9.]+[0-9])(_amd64)?\.(exe|dmg|AppImage)$`)
)

func (s *Server) cardsDir() string { return filepath.Join(s.opt.DataDir, "cards") }

type cardFile struct {
	Name, Label string
	Size        int64
	path        string
}

// cardFiles lists what is here: the newest system, and the tools.
func (s *Server) cardFiles() (system *cardFile, tools []cardFile) {
	l, _ := os.ReadDir(s.cardsDir())
	var last time.Time
	for _, e := range l {
		i, err := e.Info()
		if err != nil || !i.Mode().IsRegular() {
			continue
		}
		f := cardFile{Name: e.Name(), Size: i.Size(), path: filepath.Join(s.cardsDir(), e.Name())}
		if isSystem(f.Name) && (system == nil || i.ModTime().After(last)) {
			system, last = &f, i.ModTime()
		}
		if m := toolFile.FindStringSubmatch(f.Name); m != nil {
			f.Label = map[string]string{"exe": "For Windows", "dmg": "For Mac", "AppImage": "For Linux"}[m[3]]
			tools = append(tools, f)
		}
	}
	return
}

func (s *Server) cardFile(w http.ResponseWriter, r *http.Request) {
	system, tools := s.cardFiles()
	if system != nil {
		tools = append(tools, *system)
	}
	for _, f := range tools {
		if f.Name == r.PathValue("name") {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", f.Name))
			http.ServeFile(w, r, f.path)
			return
		}
	}
	s.notFound(w, r)
}

// --- Getting them ------------------------------------------------------------

// getting is a download for the page about cards. There is one at a time.
type getting struct {
	mu         sync.Mutex
	busy       bool
	what       string // programs, system or tools
	fault      string
	got, total int64
	stop       context.CancelFunc
}

type gettingNow struct {
	Busy       bool
	What       string
	Fault      string
	Got, Total int64
}

func (g gettingNow) Percent() int64 {
	if g.Total < 1 {
		return 0
	}
	return min(100, 100*g.Got/g.Total)
}

func (g *getting) state() gettingNow {
	g.mu.Lock()
	defer g.mu.Unlock()
	return gettingNow{g.busy, g.what, g.fault, g.got, g.total}
}

func (g *getting) progress(got, total int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.got, g.total = got, total
}

// tell is an error that says what a person can do.
type tell struct{ error }

func (s *Server) cardGet(w http.ResponseWriter, r *http.Request) {
	do := r.FormValue("do")
	system, tools := s.cardFiles()
	switch do {
	case "stop":
		s.getting.mu.Lock()
		if s.getting.stop != nil {
			s.getting.stop()
		}
		s.getting.mu.Unlock()
	case "remove-system":
		if !s.packing.TryLock() {
			s.message(w, r, http.StatusConflict, "That did not work", "A card is being made from it right now.")
			return
		}
		if system != nil {
			warn("cards", os.Remove(system.path))
		}
		s.packing.Unlock()
	case "remove-tools":
		for _, f := range tools {
			warn("cards", os.Remove(f.path))
		}
	case "system":
		s.fetch(do, 6*time.Hour, func(ctx context.Context) error { return s.getSystem(ctx, systemAt) })
	case "tools":
		s.fetch(do, 2*time.Hour, func(ctx context.Context) error { return s.getTools(ctx, toolsAt) })
	default:
		if !s.released() {
			s.message(w, r, 400, "That did not work", "This is not a published version, so there is nothing to download. Make a kit, or copy the programs into the kit folder.")
			return
		}
		s.fetch("programs", 30*time.Minute, func(ctx context.Context) error { return s.getPrograms(ctx, releases+s.opt.Version+"/") })
	}
	http.Redirect(w, r, "/pi", http.StatusSeeOther)
}

func (s *Server) fetch(what string, limit time.Duration, do func(context.Context) error) {
	g := &s.getting
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	g.busy, g.what, g.fault, g.got, g.total, g.stop = true, what, "", 0, 0, cancel
	go func() {
		defer cancel()
		go func() {
			select {
			case <-s.quit:
				cancel()
			case <-ctx.Done():
			}
		}()
		err := do(ctx)
		g.mu.Lock()
		defer g.mu.Unlock()
		g.busy, g.stop = false, nil
		var t tell
		switch {
		case err == nil || errors.Is(err, context.Canceled):
		case errors.As(err, &t):
			g.fault = sentence(t.error) + "."
		default:
			g.fault = "The download did not work. Check that this computer is on the Internet, and try again."
		}
		if err != nil {
			log.Print("for a Raspberry Pi: ", err)
		}
	}()
}

func ask(ctx context.Context, from string, have int64) (*http.Response, error) {
	q, err := http.NewRequestWithContext(ctx, "GET", from, nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("User-Agent", "OpenOutpost")
	if have > 0 {
		q.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	a, err := http.DefaultClient.Do(q)
	if err != nil {
		return nil, err
	}
	if a.StatusCode != 200 && a.StatusCode != http.StatusPartialContent {
		a.Body.Close()
		return nil, fmt.Errorf("%s: %s", path.Base(from), a.Status)
	}
	return a, nil
}

// askSums reads a list of checksums, by the name of the file.
func askSums(ctx context.Context, from string) (map[string]string, error) {
	a, err := ask(ctx, from, 0)
	if err != nil {
		return nil, err
	}
	defer a.Body.Close()
	list, err := io.ReadAll(io.LimitReader(a.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	sums := map[string]string{}
	for l := range strings.Lines(string(list)) {
		if f := strings.Fields(l); len(f) == 2 && len(f[0]) == 64 {
			sums[path.Base(strings.TrimPrefix(f[1], "*"))] = strings.ToLower(f[0])
		}
	}
	return sums, nil
}

// getFile downloads one file, goes on where it was cut off, and keeps it only
// if the checksum is right.
func (s *Server) getFile(ctx context.Context, from, to, sum string, limit int64) error {
	if len(sum) != 64 {
		return errors.New(path.Base(from) + " has no checksum")
	}
	if have, err := library.HashFile(to); err == nil && have == sum {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	part := filepath.Join(filepath.Dir(to), "."+filepath.Base(to)+".part")
	defer os.Remove(part)
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	defer f.Close()
	got := int64(0)
	for tries := 0; ; tries++ {
		n, err := s.getPart(ctx, from, f, got, limit)
		if n > got {
			tries = 0
		}
		got = n
		if err == nil {
			break
		}
		var t tell
		if tries == 4 || errors.As(err, &t) || ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(tries+1) * 2 * time.Second):
		}
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	if have, err := library.HashFile(part); err != nil || have != sum {
		return tell{errors.New("the file was damaged on the way. Try again")}
	}
	return os.Rename(part, to)
}

func (s *Server) getPart(ctx context.Context, from string, f *os.File, have, limit int64) (int64, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stall := time.AfterFunc(time.Minute, cancel)
	defer stall.Stop()
	a, err := ask(ctx, from, have)
	if err != nil {
		return have, err
	}
	defer a.Body.Close()
	if a.StatusCode == 200 || !strings.HasPrefix(a.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", have)) {
		if a.StatusCode != 200 {
			return have, errors.New("the server sent the wrong part")
		}
		have = 0
		if err := f.Truncate(0); err != nil {
			return 0, tell{err}
		}
	}
	total := have + a.ContentLength
	if a.ContentLength < 0 {
		total = 0
	}
	if total > limit {
		return have, tell{errors.New("the file is larger than expected")}
	}
	if free, ok := content.Free(filepath.Dir(f.Name())); ok && free < total-have+keepFree {
		return have, tell{fmt.Errorf("there is not enough space. %s are needed", sizeText(total-have+keepFree))}
	}
	buf := make([]byte, 256<<10)
	for {
		n, err := a.Body.Read(buf)
		if n > 0 {
			stall.Reset(time.Minute)
			if have+int64(n) > limit {
				return have, tell{errors.New("the file is larger than expected")}
			}
			if _, err := f.WriteAt(buf[:n], have); err != nil {
				return have, tell{errors.New("the file could not be saved. Is there enough space?")}
			}
			have += int64(n)
			s.getting.progress(have, total)
		}
		if err == io.EOF && (total == 0 || have == total) {
			return have, nil
		}
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		if err != nil {
			return have, err
		}
	}
}

func (s *Server) getSystem(ctx context.Context, from string) error {
	a, err := ask(ctx, from, 0) // which leads to the newest one
	if err != nil {
		return err
	}
	a.Body.Close()
	at := a.Request.URL
	name := path.Base(at.Path)
	if u, err := url.Parse(from); err != nil || u.Host != at.Host || u.Scheme != at.Scheme || !isSystem(name) {
		return fmt.Errorf("the system is somewhere else now: %s", at)
	}
	sums, err := askSums(ctx, at.String()+".sha256")
	if err != nil {
		return err
	}
	// It is tried under another name first, so that one that does not work
	// never takes the place of one that does.
	part := filepath.Join(s.cardsDir(), "."+name+".new")
	defer os.Remove(part)
	if have, err := library.HashFile(filepath.Join(s.cardsDir(), name)); err == nil && have == sums[name] {
		return nil
	}
	if err := s.getFile(ctx, at.String(), part, sums[name], 3<<30); err != nil {
		return err
	}
	return s.keepSystem(part, name)
}

// keepSystem checks an image, and lets it take the place of the one before.
func (s *Server) keepSystem(part, name string) error {
	f, err := os.Open(part)
	if err != nil {
		return err
	}
	_, err = card.Size(f)
	f.Close()
	if err == nil {
		var in io.ReadCloser
		if in, err = card.Unpack(part); err == nil {
			err = card.Check(in)
			in.Close()
		}
	}
	if err != nil {
		return tell{err}
	}
	s.packing.Lock()
	defer s.packing.Unlock()
	old, _ := s.cardFiles()
	if err := os.Rename(part, filepath.Join(s.cardsDir(), name)); err != nil {
		return err
	}
	if old != nil && old.Name != name {
		warn("cards", os.Remove(old.path))
	}
	return nil
}

func (s *Server) getTools(ctx context.Context, from string) error {
	sums, err := askSums(ctx, from+"SHA256SUMS")
	if err != nil {
		return err
	}
	_, old := s.cardFiles()
	now := map[string]bool{}
	for name, sum := range sums {
		if m := toolFile.FindStringSubmatch(name); m == nil || (m[3] == "AppImage") != (m[2] != "") {
			continue
		}
		if err := s.getFile(ctx, from+name, filepath.Join(s.cardsDir(), name), sum, 300<<20); err != nil {
			return err
		}
		now[name] = true
	}
	if len(now) == 0 {
		return errors.New("no tools are listed")
	}
	for _, f := range old {
		if !now[f.Name] {
			warn("cards", os.Remove(f.path))
		}
	}
	return nil
}

// cardUpload takes the system from someone's device.
func (s *Server) cardUpload(w http.ResponseWriter, r *http.Request) {
	fail := func(t string) {
		w.Header().Set("Connection", "close")
		s.message(w, r, 400, "Nothing was added", t)
	}
	m, err := r.MultipartReader()
	if err != nil {
		fail("Choose a file first.")
		return
	}
	for {
		p, err := m.NextPart()
		if err != nil {
			fail("Choose a file first.")
			return
		}
		if p.FormName() != "file" || p.FileName() == "" {
			continue
		}
		name := filepath.Base(p.FileName())
		if !isSystem(name) {
			fail("Choose the file with Raspberry Pi OS as it was downloaded. Its name ends in .img.xz.")
			return
		}
		if free, ok := content.Free(s.opt.DataDir); ok && r.ContentLength > 0 && free < r.ContentLength+keepFree {
			fail("There is not enough space. " + sizeText(r.ContentLength+keepFree) + " are needed.")
			return
		}
		if err := os.MkdirAll(s.cardsDir(), 0o755); err != nil {
			fail(sentence(err) + ".")
			return
		}
		f, err := os.CreateTemp(s.cardsDir(), ".upload-*.part")
		if err != nil {
			fail(sentence(err) + ".")
			return
		}
		defer os.Remove(f.Name())
		_, err = io.Copy(f, p)
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			log.Print("cards: ", err)
			fail("The file did not arrive whole. Send it again.")
			return
		}
		if err := s.keepSystem(f.Name(), name); err != nil {
			fail(sentence(err) + ".")
			return
		}
		http.Redirect(w, r, "/pi?done=system", http.StatusSeeOther)
		return
	}
}

// --- Making cards ------------------------------------------------------------

// cardFilesFor lists what goes on a card, besides the system itself.
func cardFilesFor(c host.Card, key string, programs map[string]string) ([]card.File, error) {
	settings, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return nil, err
	}
	l := []card.File{
		card.Text("user-data", cardUserData(key)),
		// A new number makes the system read its settings again, also on a card
		// that was used before.
		card.Text("meta-data", "dsmode: local\ninstance_id: openoutpost-"+randomHex(6)+"\n"),
		card.Text("openoutpost/start.sh", cardStart),
		card.Text("openoutpost/settings.json", string(settings)+"\n"),
	}
	for _, arch := range []string{piAll, pi64} {
		file := programs[arch]
		if file == "" {
			continue
		}
		st, err := os.Stat(file)
		if err != nil {
			return nil, err
		}
		l = append(l, card.File{Name: "openoutpost/openoutpost-linux-" + arch, Size: st.Size(), Open: func() (io.ReadCloser, error) { return os.Open(file) }})
	}
	return l, nil
}

// makeImage writes the system with these files in it.
func makeImage(out io.Writer, system string, files []card.File) error {
	in, err := card.Unpack(system)
	if err != nil {
		return err
	}
	defer in.Close()
	return card.Write(out, in, files)
}

func (s *Server) sendImage(w http.ResponseWriter, r *http.Request, system *cardFile, files []card.File) {
	if !s.packing.TryLock() {
		s.message(w, r, http.StatusServiceUnavailable, "One moment", "Another large download is being made. Try again in a few minutes.")
		return
	}
	defer s.packing.Unlock()
	h := w.Header()
	h.Set("Content-Type", "application/gzip")
	h.Set("Content-Disposition", `attachment; filename="outpost-card.img.gz"`)
	h.Set("Cache-Control", "no-store")
	http.NewResponseController(w).SetWriteDeadline(time.Time{})
	z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	if err := errors.Join(makeImage(z, system.path, files), r.Context().Err()); err != nil {
		log.Print("card: ", err)
		panic(http.ErrAbortHandler) // so that the browser sees it is not whole
	}
	if z.Close() != nil {
		panic(http.ErrAbortHandler)
	}
}

// writing is a card that this computer writes itself.
type writing struct {
	mu       sync.Mutex
	plan     *cardPlan
	busy     bool
	checking bool
	done     bool
	fault    string
	disk     host.Disk
	size     int64
	stop     context.CancelFunc
	got      atomic.Int64
}

type cardPlan struct {
	card  host.Card
	files []card.File
	made  time.Time
}

func (s *Server) cardPage(w http.ResponseWriter, r *http.Request) { s.showCard(w, r, 200, "") }

func (s *Server) showCard(w http.ResponseWriter, r *http.Request, status int, problem string) {
	c := &s.writing
	c.mu.Lock()
	if c.plan != nil && !c.busy && time.Since(c.plan.made) > time.Hour { // it holds passwords
		c.plan, c.done, c.fault = nil, false, ""
	}
	d := map[string]any{"Error": problem, "Busy": c.busy, "Checking": c.checking, "Done": c.done, "Fault": c.fault, "Disk": c.disk, "Got": c.got.Load(), "Size": c.size}
	if c.size > 0 {
		d["Percent"] = 100 * c.got.Load() / c.size
	}
	plan := c.plan
	choose := plan != nil && !c.busy && !c.done
	c.mu.Unlock()
	if plan == nil {
		http.Redirect(w, r, "/pi", http.StatusSeeOther)
		return
	}
	d["Code"], d["Name"], d["Net"] = plan.card.Code, plan.card.Name, plan.card.Network
	if choose {
		if a, err := s.ask(host.Request{Do: "disks"}); err != nil {
			d["Error"] = sentence(err) + "."
		} else {
			d["Disks"] = a.Disks
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, status, "card", "Write a card", "resources", d)
}

func (s *Server) cardWrite(w http.ResponseWriter, r *http.Request) {
	c := &s.writing
	switch r.FormValue("do") {
	case "stop":
		c.mu.Lock()
		if c.stop != nil {
			c.stop()
		}
		c.mu.Unlock()
	case "forget":
		c.mu.Lock()
		if !c.busy {
			c.plan, c.done, c.fault = nil, false, ""
		}
		c.mu.Unlock()
	case "write":
		if r.FormValue("sure") == "" {
			s.showCard(w, r, 400, "Tick the box to confirm.")
			return
		}
		if problem := s.startCard(r.FormValue("disk")); problem != "" {
			s.showCard(w, r, 400, problem)
			return
		}
	}
	http.Redirect(w, r, "/operator/card", http.StatusSeeOther)
}

func (s *Server) startCard(id string) (problem string) {
	system, _ := s.cardFiles()
	if system == nil {
		return "Raspberry Pi OS is not here any more."
	}
	f, err := os.Open(system.path)
	if err != nil {
		return sentence(err) + "."
	}
	size, err := card.Size(f)
	f.Close()
	if err != nil {
		return sentence(err) + "."
	}
	a, err := s.ask(host.Request{Do: "disks"})
	if err != nil {
		return sentence(err) + "."
	}
	var disk host.Disk
	for _, d := range a.Disks {
		if d.ID == id {
			disk = d
		}
	}
	if id == "" || disk.ID == "" {
		return "That card is not there any more. Choose again."
	}
	if disk.Size < size {
		return "The card is too small. It has to have " + sizeText(size) + " or more."
	}
	c := &s.writing
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy || c.plan == nil {
		return ""
	}
	if !s.packing.TryLock() {
		return "A large download is being made. Try again in a few minutes."
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.busy, c.done, c.checking, c.fault, c.disk, c.size, c.stop = true, false, false, "", disk, size, cancel
	c.got.Store(0)
	plan := c.plan
	go func() {
		defer s.packing.Unlock()
		defer cancel()
		go func() {
			select {
			case <-s.quit:
				cancel()
			case <-ctx.Done():
			}
		}()
		err := s.opt.WriteDisk(id, size, func(w io.Writer) error {
			return makeImage(&counted{ctx, w, &c.got}, system.path, plan.files)
		}, func() {
			c.mu.Lock()
			c.checking = true
			c.mu.Unlock()
		})
		c.mu.Lock()
		defer c.mu.Unlock()
		stopped := ctx.Err() != nil && !c.checking
		c.busy, c.checking, c.stop = false, false, nil
		c.plan.made = time.Now()
		switch {
		case err == nil:
			c.done = true
		case stopped:
			c.fault = "It was stopped. The card is empty now."
		default:
			log.Print("card: ", err)
			c.fault = sentence(err) + "."
		}
	}()
	return ""
}

// counted keeps track of how far it is, and stops when it is told to.
type counted struct {
	ctx context.Context
	io.Writer
	n *atomic.Int64
}

func (c *counted) Write(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.Writer.Write(b)
	c.n.Add(int64(n))
	return n, err
}

// canWrite says if this visitor may let the computer write cards.
func (s *Server) canWrite(r *http.Request) bool {
	return s.opt.WriteDisk != nil && s.duty(r)&accounts.Technician != 0
}
