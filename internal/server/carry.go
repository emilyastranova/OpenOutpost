package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"openoutpost/internal/accounts"
	"openoutpost/internal/carry"
	"openoutpost/internal/content"
	"openoutpost/internal/library"
	"openoutpost/internal/pgp"
	"openoutpost/internal/store"
)

const (
	maxStranger = 64 << 20  // largest parcel kept from an outpost nobody here vouched for
	maxWaiting  = 512 << 20 // and all of them together
	keepFree    = 200 << 20 // never fill the disk completely
)

func (s *Server) kitDir() string      { return filepath.Join(s.opt.DataDir, "kit") }
func (s *Server) incomingDir() string { return filepath.Join(s.opt.DataDir, "incoming") }

// --- Packing -----------------------------------------------------------

// order says what should go into a parcel.
type order struct {
	For      string // key of the receiving outpost, or "" for any
	Pictures bool
	Files    []string // library paths
	Program  bool
	Tools    bool  // the dev kit too
	All      bool  // even what the receiver is known to have
	Since    int64 // only what changed after this point
}

type packing struct {
	carry.Manifest
	disk  map[string]string
	items []byte
}

func (p *packing) open(f carry.File) (io.ReadCloser, error) {
	if f.Kind == carry.Items {
		return io.NopCloser(bytes.NewReader(p.items)), nil
	}
	return os.Open(p.disk[f.Path])
}

func (p *packing) add(f carry.File, disk string) error {
	st, err := os.Stat(disk)
	if err != nil {
		return err
	}
	if f.SHA256 == "" {
		if f.SHA256, err = library.HashFile(disk); err != nil {
			return err
		}
	}
	f.Size = st.Size()
	p.Files = append(p.Files, f)
	p.disk[f.Path] = disk
	return nil
}

// lines gathers signed contributions that changed after a point in this
// outpost's log.
func (s *Server) lines(since int64) ([]carry.Line, []store.Image, int64, error) {
	var out []carry.Line
	var images []store.Image
	sign := func(i carry.Item) error {
		s.signFrom(&i)
		x, err := s.net.id.Sign("item", i)
		out = append(out, carry.Line{Signed: x})
		return err
	}
	ids, cursor := s.db.Changes(since)
	sample := s.samples()
	// Signing keys always go along, so signatures can be checked on arrival.
	var all []store.Item
	for _, k := range s.allKeys() {
		all = append(all, k)
	}
	for _, id := range ids {
		if it, ok := s.db.Raw(id); ok && it.Kind != store.Key && !sample[id] && (it.Kind == store.Page || !sample[it.Parent]) && !sample[it.Replaces] {
			all = append(all, it)
		}
	}
	for _, it := range all {
		switch {
		case it.Expired():
		case it.From != nil && it.Hidden:
		case it.From != nil:
			out = append(out, carry.Line{Signed: carry.Signed{Data: it.From.Data, Key: it.From.Key, Sig: it.From.Sig}, Path: it.From.Path})
			images = append(images, it.Images...)
		case it.Hidden:
			if err := sign(carry.Item{Type: carry.Withdraw, Stamp: it.Touched, Target: it.ID}); err != nil {
				return nil, nil, 0, err
			}
		default:
			r := it.Record
			r.Seq = 0
			if err := sign(carry.Item{Type: carry.Contribution, Stamp: it.Touched, Endorsed: it.Endorsed, Record: &r}); err != nil {
				return nil, nil, 0, err
			}
			images = append(images, it.Images...)
		}
	}
	for _, g := range s.db.GoneSince(since) {
		if !g.Foreign {
			if err := sign(carry.Item{Type: carry.Withdraw, Stamp: g.Touched, Target: g.ID}); err != nil {
				return nil, nil, 0, err
			}
		}
	}
	return out, images, cursor, nil
}

func (s *Server) pack(o order) (*packing, error) {
	p := &packing{disk: map[string]string{}}
	to := s.net.get(o.For)
	since := to.Acked
	if o.For == "" || o.All {
		since = max(o.Since, 0)
	}
	own := s.ownEntries()
	lines, images, cursor, err := s.lines(since)
	if err != nil {
		return nil, err
	}
	lines = append(lines, own...)
	people, faces := s.peopleLines()
	got := map[string]int64{}
	s.net.mu.Lock()
	for _, e := range s.net.Entries {
		if x := s.net.find(e.Key, carry.Code(e.Key)); x == nil || x.Trust != blocked {
			lines = append(lines, e.Line)
		}
	}
	for _, x := range s.net.Outposts {
		if x.Key != "" {
			got[x.Key] = x.Got
		}
	}
	s.net.mu.Unlock()
	count := len(lines)
	lines = append(lines, people...)
	if p.items, err = carry.EncodeLines(lines); err != nil {
		return nil, err
	}
	if len(p.items) > carry.MaxItems {
		return nil, errors.New("there is too much for one parcel")
	}
	p.Manifest = carry.Manifest{ID: randomHex(10), Outpost: s.config().Name, Short: s.config().Short, About: s.config().Branding.Tagline, Version: s.opt.Version, Address: s.ownURL(), Made: time.Now().Unix(), For: o.For,
		Since: since, Through: cursor, Got: got, Have: s.lib.Sums(), Count: count, Town: s.townNote(o.For, false)}
	p.Files = []carry.File{{Path: "items.jsonl", Kind: carry.Items, Size: int64(len(p.items)), SHA256: sumOf(p.items)}}
	if o.Pictures {
		seen := map[string]bool{}
		for _, im := range images {
			if seen[im.ID] {
				continue
			}
			seen[im.ID] = true
			names := []string{im.ID + ".jpg"}
			if im.Full != "" {
				names = append(names, im.ID+"-full."+im.Full)
			}
			for _, n := range names {
				if err := p.add(carry.File{Path: "pictures/" + n, Kind: carry.Picture}, filepath.Join(s.imageDir(), n)); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
			}
		}
	}
	if o.Pictures {
		for _, id := range slices.Sorted(maps.Keys(faces)) {
			if err := p.add(carry.File{Path: "faces/" + id + ".jpg", Kind: carry.Face}, faces[id]); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	for _, f := range s.lib.Files() {
		if !slices.Contains(o.Files, f.Path) || !carry.Safe("library/"+f.Path) {
			continue
		}
		sum, err := s.lib.Sum(f)
		if err != nil {
			return nil, err
		}
		if !o.All && slices.Contains(to.Have, sum) {
			continue
		}
		info := f.Info
		x := carry.File{Path: "library/" + f.Path, Kind: carry.Library, SHA256: sum, Proof: s.proof(f.Path, sum, info)}
		if err := p.add(x, f.Disk); err != nil {
			return nil, err
		}
	}
	if o.Program {
		kit := s.opt.Version // for files that do not say, such as the licenses
		for _, k := range s.kitFiles() {
			kit = versionIn(k.Name, kit)
		}
		for _, k := range s.kitFiles() {
			if k.isTool() && !o.Tools {
				continue
			}
			info := library.SourceInfo{Version: versionIn(k.Name, kit)}
			disk := filepath.Join(s.kitDir(), k.Name)
			sum, err := s.lib.Sum(library.File{Path: "kit:" + k.Name, Disk: disk})
			if err != nil {
				return nil, err
			}
			if b, err := os.ReadFile(filepath.Join(s.kitDir(), ".proof-"+k.Name)); err == nil {
				info.Proof = b
			}
			if err := p.add(carry.File{Path: "program/" + k.Name, Kind: carry.Program, SHA256: sum, Proof: s.proof(k.Name, sum, info)}, disk); err != nil {
				return nil, err
			}
		}
	}
	return p, nil
}

// proof passes on the signature of the outpost that first added a file. If
// there is none, or the file changed since, this outpost signs for it.
func (s *Server) proof(name, sum string, info library.SourceInfo) *carry.Signed {
	var old carry.Signed
	if json.Unmarshal(info.Proof, &old) == nil {
		if _, _, ok := (carry.File{SHA256: sum, Proof: &old}).Origin(); ok {
			return &old
		}
	}
	info.Proof, info.Outpost, info.Code, info.Adder = nil, "", "", "" // accounts mean nothing elsewhere
	x, err := s.net.id.Sign("file", carry.Claim{Outpost: s.config().Name, Path: name, SHA256: sum, Info: info})
	if err != nil {
		return nil
	}
	return &x
}

// --- Unpacking ---------------------------------------------------------

// receipt tells a runner what became of a parcel.
type receipt struct {
	Outpost   string   `json:"outpost"`
	Code      string   `json:"code"`
	Runner    bool     `json:"runner,omitempty"` // put together on a runner's device
	Trust     string   `json:"trust"`            // "trusted", or "" if nobody here has vouched for it
	Made      int64    `json:"made"`
	Added     int      `json:"added"`
	Updated   int      `json:"updated"`
	Withdrawn int      `json:"withdrawn"`
	Known     int      `json:"known"`
	Refused   int      `json:"refused"`
	Waiting   int      `json:"waiting"` // until the operator decides
	Files     []string `json:"files"`
	Skipped   []string `json:"skipped"` // files that were not taken, and why
	Program   string   `json:"program,omitempty"`
	Held      bool     `json:"held"`
	Posted    []posted `json:"posted,omitempty"` // written away from an outpost, and brought along
	notes     notes
}

// Summary puts a receipt into words for the log.
func (r receipt) Summary() string {
	var l []string
	for _, x := range []struct {
		n    int
		word string
	}{{r.Added, "new"}, {r.Updated, "updated"}, {r.Withdrawn, "taken back"}, {r.Waiting, "waiting for someone here"}, {len(r.Files), "files"}, {r.New(), "posted for others"}} {
		if x.n > 0 {
			l = append(l, fmt.Sprintf("%d %s", x.n, x.word))
		}
	}
	if r.Program != "" {
		l = append(l, "OpenOutpost "+r.Program)
	}
	if len(l) == 0 {
		return "nothing new"
	}
	return strings.Join(l, ", ")
}

var parcelID = regexp.MustCompile(`^[0-9a-f]{20}$`)

// receive unpacks a parcel as it arrives. Everything in it is checked against
// signatures, so it does not matter who carried it. With approved set, the
// operator has looked at the parcel and agreed to take it in.
func (s *Server) receive(in io.Reader, runner string, approved bool, then ...func(*receipt)) (rc receipt, err error) {
	var hold *os.File
	head := &bytes.Buffer{}
	tee := &switchWriter{w: head}
	p, err := carry.Open(io.TeeReader(in, tee))
	if err != nil {
		return rc, err
	}
	rc.Outpost, rc.Code, rc.Made = clip(p.Outpost, 80), carry.Code(p.Key), p.Made
	if rc.Runner = p.ByRunner(); rc.Runner {
		rc.Outpost, rc.Code = "a runner", ""
	}
	if p.Key == s.net.id.Key {
		return rc, errors.New("this parcel was packed here. It is meant for another outpost")
	}
	var from neighbour
	if !rc.Runner {
		from = s.net.get(p.Key)
	}
	rc.Trust = from.Trust
	if from.Trust == blocked {
		return rc, errors.New("this outpost has blocked " + rc.Outpost)
	}
	ok := from.Trust == trusted || approved
	free, known := content.Free(s.opt.DataDir)
	if known && p.Size()+keepFree > free {
		return rc, fmt.Errorf("there is not enough space here. The parcel holds %s and %s is free", sizeText(p.Size()), sizeText(max(0, free-keepFree)))
	}
	if ok {
		tee.w = io.Discard
	} else {
		if rc.Runner && p.Size() > maxStranger {
			return rc, fmt.Errorf("a parcel made on a runner's device can only be up to %s", sizeText(maxStranger))
		}
		if p.Size() > maxStranger {
			return rc, fmt.Errorf("nobody here has vouched for %s yet, so its parcels can only be up to %s. Ask a liaison here to add its code, %s", rc.Outpost, sizeText(maxStranger), rc.Code)
		}
		if s.waitingSize()+p.Size() > maxWaiting {
			return rc, errors.New("too many parcels are waiting here already")
		}
		if !parcelID.MatchString(p.ID) {
			return rc, carry.ErrFormat
		}
		if err := os.MkdirAll(s.incomingDir(), 0o755); err != nil {
			return rc, err
		}
		if hold, err = os.CreateTemp(s.incomingDir(), ".part-*"); err != nil {
			return rc, err
		}
		defer func() {
			hold.Close()
			os.Remove(hold.Name())
		}()
		if _, err := hold.Write(head.Bytes()); err != nil {
			return rc, err
		}
		tee.w = hold
	}

	placed, pictures := false, 0
	for {
		f, r, err := p.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return rc, err
		}
		switch f.Kind {
		case carry.Items:
			if f.Size > carry.MaxItems {
				return rc, carry.ErrFormat
			}
			if err := s.takeItems(r, p, ok, &rc); err != nil {
				return rc, err
			}
		case carry.Picture:
			if !ok && !s.pictureWanted(f) {
				break // it comes again when the operator accepts the parcel
			}
			err = s.takePicture(f, r)
			if errors.Is(err, errNoRoom) {
				rc.Skipped, err = append(rc.Skipped, path.Base(f.Path)+": no room for more pictures"), nil
			}
			pictures++
		case carry.Notes:
			if !rc.Runner || f.Size > carry.MaxItems {
				break // outposts have none of these
			}
			b, err := io.ReadAll(r)
			if err != nil {
				return rc, err
			}
			if rc.notes.list, err = carry.DecodeNotes(b); err != nil {
				return rc, err
			}
		case carry.NotePicture:
			if rc.Runner {
				err = rc.notes.picture(f, r)
			}
		case carry.Face:
			err = s.takeFace(f, r)
		case carry.Library:
			if !ok {
				rc.Waiting++
				break
			}
			var note string
			if note, err = s.takeFile(f, r, p); err == nil && note != "" {
				rc.Files, placed = append(rc.Files, note), true
			}
		case carry.Program:
			c, key, signed := f.Origin()
			if !signed || !s.net.get(key).Software || s.net.get(key).Trust != trusted {
				if len(rc.Skipped) == 0 || !strings.HasPrefix(rc.Skipped[len(rc.Skipped)-1], "New version") {
					rc.Skipped = append(rc.Skipped, "New version of OpenOutpost: this outpost has not agreed to updates from "+rc.Outpost)
				}
				break
			}
			if err = s.takeProgram(f, r, c); err == nil {
				rc.Program = c.Info.Version
			}
		}
		if err != nil {
			return rc, err
		}
		if _, err := io.Copy(io.Discard, r); err != nil { // checks the rest of it
			return rc, err
		}
	}
	io.Copy(io.Discard, io.LimitReader(in, 1<<20)) // padding at the end

	if placed {
		if err := s.lib.Rescan(); err != nil {
			log.Print("library: ", err)
		}
		s.idx.refresh()
	}
	if hold != nil && rc.Waiting > 0 {
		if err := hold.Close(); err != nil {
			return rc, err
		}
		if err := os.Rename(hold.Name(), filepath.Join(s.incomingDir(), p.ID+".parcel")); err != nil {
			return rc, err
		}
		rc.Held = true
	}
	for _, f := range then {
		f(&rc)
	}
	s.net.change(func() {
		s.net.Log = append(s.net.Log, delivery{Time: time.Now().Unix(), Outpost: rc.Outpost, Code: rc.Code, Runner: clip(runner, 60), Size: p.Size(), Note: rc.Summary()})
		if rc.Runner {
			return
		}
		n := s.net.meet(p.Key, rc.Outpost)
		n.call(p.Short, p.Made)
		if p.Made >= n.Seen {
			n.About, n.Address = clip(p.About, 140), ownAddress(p.Address)
		}
		if rc.Waiting == 0 && p.Since <= n.Got {
			n.Got = max(n.Got, p.Through)
		}
		if p.Made >= n.Seen {
			n.Seen, n.Acked, n.Have = p.Made, p.Got[s.net.id.Key], p.Have[:min(len(p.Have), 20000)]
		}
	})
	if p.Town != nil && !rc.Runner && p.Town.Key == p.Key {
		if _, err := s.takeTown(*p.Town, false); err != nil {
			log.Print("the town's certificate, from ", rc.Outpost, ": ", err)
		}
	}
	return rc, nil
}

type switchWriter struct{ w io.Writer }

func (s *switchWriter) Write(b []byte) (int, error) { return s.w.Write(b) }

// clip tidies a short text from elsewhere.
func clip(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " "))
	return string(r[:min(len(r), n)])
}

// takeItems stores the contributions whose origin is trusted. With all set,
// it takes the others too, because the outpost that packed them is trusted.
func (s *Server) takeItems(in io.Reader, p *carry.Parcel, all bool, rc *receipt) error {
	type arrival struct {
		l carry.Line
		i carry.Item
	}
	var entries, who []arrival
	var list []store.Arrival
	var keys []string
	said := map[string]string{} // short names, by key
	seen := map[string]bool{}   // the same thing over and over would only fill the memory
	err := carry.EachLine(in, func(l carry.Line) error {
		if l.Key == s.net.id.Key {
			return nil // our own words coming home
		}
		var i carry.Item
		if err := l.Open("item", &i); err != nil {
			if p.ByRunner() { // nobody vouched for the whole, so judge one by one
				rc.Refused++
				return nil
			}
			return fmt.Errorf("something in this parcel is not genuine: %w", err)
		}
		switch t := s.net.get(l.Key).Trust; {
		case t == blocked:
			rc.Refused++
			return nil
		case t != trusted && !all && !s.vouched(l):
			if i.Type != carry.Someone && i.Plugin != carried {
				rc.Waiting++
			}
			return nil
		}
		if seen[l.Sig] {
			return nil
		}
		seen[l.Sig] = true
		if l.Key != p.Key && !p.ByRunner() && len(l.Path) < 20 { // the packer passed it on
			l.Path = append(l.Path[:len(l.Path):len(l.Path)], store.Hop{Key: p.Key, Outpost: clip(p.Outpost, 80), Time: p.Made})
		}
		if i.Type == carry.Someone {
			if fitPerson(i) {
				who = append(who, arrival{l, i})
			}
			return nil
		}
		if i.Plugin != "" {
			if i.Target == "" || len(i.Target) > 100 || len(i.Plugin) > 40 || len(i.Value) > 32<<10 {
				rc.Refused++
				return nil
			}
			entries = append(entries, arrival{l, i})
			return nil
		}
		a := store.Arrival{Target: i.Target, From: store.From{Key: l.Key, Outpost: clip(i.Outpost, 80), Data: l.Data, Sig: l.Sig, Stamp: i.Stamp, Endorsed: i.Endorsed, Path: l.Path}}
		if i.Type == carry.Contribution {
			if i.Record == nil || s.unfit(*i.Record, &keys) != nil {
				rc.Refused++
				return nil
			}
			a.Record, said[l.Key] = i.Record, i.Short
		} else if i.Type != carry.Withdraw || !imageID.MatchString(i.Target) {
			rc.Refused++
			return nil
		}
		list = append(list, a)
		return nil
	})
	if err != nil {
		return err
	}
	defer s.beats.Add(1)
	did, err := s.db.Import(list)
	if err != nil {
		return err
	}
	s.net.change(func() {
		for _, e := range entries {
			if x := s.net.takeEntry(e.l, e.i); e.i.Plugin != carried { // a runner need not hear of every like
				did = append(did, x)
			}
		}
		for _, a := range who {
			s.net.takePerson(a.l, a.i)
		}
		for _, a := range list { // so that every outpost named on a page can be looked up
			n := s.net.meet(a.From.Key, a.From.Outpost)
			if short, ok := said[a.From.Key]; ok {
				n.call(short, 0)
			}
		}
		for _, e := range entries {
			s.net.meet(e.l.Key, clip(e.i.Outpost, 80))
		}
		for _, a := range who {
			if n := s.net.find(a.l.Key, carry.Code(a.l.Key)); n != nil && !a.i.Person.Gone {
				n.call(a.i.Short, a.i.Stamp)
			}
		}
	})
	for _, d := range did {
		switch d {
		case store.Added:
			rc.Added++
		case store.Updated:
			rc.Updated++
		case store.Withdrawn:
			rc.Withdrawn++
		case store.Refused:
			rc.Refused++
		default:
			rc.Known++
		}
	}
	return nil
}

// vouched reports whether an outpost that is trusted here handed on an item.
func (s *Server) vouched(l carry.Line) bool {
	k := l.PassedBy()
	return k != "" && s.net.get(k).Trust == trusted
}

// unfit applies the same limits to arrivals as to things written here.
func (s *Server) unfit(r store.Record, keys *[]string) error {
	bad := errors.New("not a valid contribution")
	if !imageID.MatchString(r.ID) || r.Target != "" || r.Time <= 0 || len(r.Images) > maxImages || len(r.Body) > 100<<10 ||
		!utf8.ValidString(r.Title+r.Body+r.Author) || utf8.RuneCountInString(r.Title) > 140 || utf8.RuneCountInString(r.Author) > 60 || r.User != "" && !accounts.IsUsername(r.User) {
		return bad
	}
	for _, im := range r.Images {
		if !imageID.MatchString(im.ID) || im.Full != "" && im.Full != "jpg" && im.Full != "png" || im.Width < 1 || im.Height < 1 || utf8.RuneCountInString(im.Caption) > 200 {
			return bad
		}
	}
	if len(r.Without) > mostOut {
		return bad
	}
	for _, id := range append([]string{r.Parent, r.Replaces}, r.Without...) {
		if id != "" && !imageID.MatchString(id) {
			return bad
		}
	}
	switch r.Kind {
	case store.Post, store.Page, store.Bulletin:
	case store.Reply:
		if r.Parent == "" {
			return bad
		}
	case store.Place:
		if !onEarth(r.Geo) || !fairLine(r.Line) {
			return bad
		}
	case store.Key:
		k, err := pgp.ParseKey(r.PublicKey)
		if err != nil || k.Fingerprint != r.Fingerprint {
			return bad
		}
		*keys = append(*keys, r.PublicKey)
		return nil
	default:
		return bad
	}
	if r.Fingerprint != "" || r.Signed != "" {
		all := *keys
		for _, k := range s.allKeys() {
			all = append(all, k.PublicKey)
		}
		sig, err := pgp.Verify(r.Signed, all)
		if err != nil || sig.Fingerprint != r.Fingerprint {
			return bad
		}
		// The shown text must be the signed text.
		if t := strings.TrimSpace(strings.ReplaceAll(sig.Text, "\r\n", "\n")); r.Kind == store.Reply && t != r.Body || r.Kind != store.Reply && (!strings.Contains(t, r.Title) || !strings.HasSuffix(t, r.Body)) {
			return bad
		}
	}
	return nil
}

func onEarth(g *store.Geo) bool {
	return g != nil && g.Lat >= -90 && g.Lat <= 90 && g.Lon >= -180 && g.Lon <= 180
}

var (
	pictureName = regexp.MustCompile(`^pictures/([0-9a-f]{20})(\.jpg|-full\.jpg|-full\.png)$`)
	errNoRoom   = errors.New("no room")
)

// pictureWanted reports whether something that is already here uses a picture.
func (s *Server) pictureWanted(f carry.File) bool {
	m := pictureName.FindStringSubmatch(f.Path)
	return m != nil && s.imageVisible(m[1], true)
}

// takePicture stores a picture under the ID it had. Pictures that nothing
// uses are swept away later.
func (s *Server) takePicture(f carry.File, r io.Reader) error {
	m := pictureName.FindStringSubmatch(f.Path)
	if m == nil || f.Size > maxUpload {
		return carry.ErrFormat
	}
	file := filepath.Join(s.imageDir(), path.Base(f.Path))
	if _, err := os.Stat(file); err == nil {
		return nil
	}
	limit := int64(s.config().ImageLimit)
	if limit <= 0 {
		limit = defaultMax
	}
	if s.imageUse()+f.Size > limit<<20 {
		return errNoRoom
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if _, kind, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || kind != "jpeg" && kind != "png" {
		return carry.ErrFormat
	}
	if err := os.MkdirAll(s.imageDir(), 0o755); err != nil {
		return err
	}
	return store.WriteFile(file, b, 0o644)
}

// takeFile puts a file in the library, next to anything of the same name that
// was added here. It says where, or "" if there was nothing to do.
func (s *Server) takeFile(f carry.File, r io.Reader, p *carry.Parcel) (string, error) {
	rel := strings.TrimPrefix(f.Path, "library/")
	if rel == f.Path || rel == "sources.json" || slices.Contains(s.lib.Sums(), f.SHA256) {
		return "", nil
	}
	claim, key, signed := f.Origin()
	if !signed {
		claim, key = carry.Claim{Outpost: p.Outpost}, p.Key
	} else if s.net.get(key).Trust == blocked {
		return "", nil
	}
	code := carry.Code(key)
	sources, err := library.ReadSources(s.opt.LibraryDir)
	if err != nil {
		return "", err
	}
	// Only a file that came from the same outpost is replaced by a new version.
	mayTake := func(rel string) bool {
		_, err := os.Stat(filepath.Join(s.opt.LibraryDir, filepath.FromSlash(rel)))
		return os.IsNotExist(err) || sources[rel].Code == code
	}
	if !mayTake(rel) {
		ext := path.Ext(rel)
		rel = strings.TrimSuffix(rel, ext) + " (" + fileName(claim.Outpost) + ")" + ext
		if !mayTake(rel) {
			return "", fmt.Errorf("%s could not be stored, because a different file has that name", rel)
		}
	}
	info := claim.Info
	info.By, info.Adder = clip(info.By, 60), ""
	info.Tidy()
	info.SHA256, info.Outpost, info.Code = f.SHA256, clip(claim.Outpost, 80), code
	info.Proof, _ = json.Marshal(f.Proof)
	if err := s.place(r, filepath.Join(s.opt.LibraryDir, ".downloads"), filepath.Join(s.opt.LibraryDir, filepath.FromSlash(rel)), 0o644); err != nil {
		return "", err
	}
	return rel, s.lib.Record(rel, info)
}

// place writes a file under a temporary name and moves it into position only
// once all of it has arrived and passed its check.
func (s *Server) place(r io.Reader, tmpDir, final string, mode os.FileMode) error {
	for _, d := range []string{tmpDir, filepath.Dir(final)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	t, err := os.CreateTemp(tmpDir, "parcel-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = io.Copy(t, r)
	if err == nil {
		err = t.Sync()
	}
	if cerr := t.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(t.Name(), mode)
	}
	if err != nil {
		return err
	}
	return os.Rename(t.Name(), final)
}

// --- Waiting for the operator -------------------------------------------

type waitingParcel struct {
	File     string
	Outpost  string
	Code     string
	Runner   bool // put together on a runner's device
	Trust    string
	Made     int64
	Arrived  int64
	Count    int
	Size     int64
	Pictures int
	Files    []string
	Program  bool
	Error    string
}

func (s *Server) waitingSize() (n int64) {
	l, _ := os.ReadDir(s.incomingDir())
	for _, e := range l {
		if i, err := e.Info(); err == nil {
			n += i.Size()
		}
	}
	return n
}

func (s *Server) waitingCount() (n int) {
	l, _ := os.ReadDir(s.incomingDir())
	for _, e := range l {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".parcel") && e.Name()[0] != '.' {
			n++
		}
	}
	return n
}

// waiting lists parcels in the incoming folder: held ones, and any that an
// operator copied there from a USB stick.
func (s *Server) waiting() []waitingParcel {
	var out []waitingParcel
	l, _ := os.ReadDir(s.incomingDir())
	for _, e := range l {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".parcel") || e.Name()[0] == '.' {
			continue
		}
		w := waitingParcel{File: e.Name()}
		if i, err := e.Info(); err == nil {
			w.Arrived = i.ModTime().Unix()
		}
		f, err := os.Open(filepath.Join(s.incomingDir(), e.Name()))
		if err == nil {
			var p *carry.Parcel
			if p, err = carry.Open(f); err == nil {
				w.Outpost, w.Code, w.Made, w.Count, w.Size, w.Trust = clip(p.Outpost, 80), carry.Code(p.Key), p.Made, p.Count, p.Size(), s.net.get(p.Key).Trust
				if w.Runner = p.ByRunner(); w.Runner {
					w.Outpost, w.Code, w.Trust = "Made by a runner", "", ""
				}
				w.Pictures, _ = p.Sum(carry.Picture)
				for _, x := range p.Files {
					if x.Kind == carry.Library {
						w.Files = append(w.Files, strings.TrimPrefix(x.Path, "library/"))
					}
					w.Program = w.Program || x.Kind == carry.Program
				}
			}
			f.Close()
		}
		if err != nil {
			w.Error = err.Error()
		}
		out = append(out, w)
	}
	return out
}

// accept takes in a parcel from the incoming folder.
func (s *Server) accept(name string) (receipt, error) {
	if name != filepath.Base(name) || !strings.HasSuffix(name, ".parcel") || name[0] == '.' {
		return receipt{}, os.ErrNotExist
	}
	file := filepath.Join(s.incomingDir(), name)
	f, err := os.Open(file)
	if err != nil {
		return receipt{}, err
	}
	rc, err := s.receive(f, "", true)
	f.Close()
	if err == nil {
		err = os.Remove(file)
	}
	return rc, err
}
