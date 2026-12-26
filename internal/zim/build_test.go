package zim

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

type src struct {
	ns               byte
	url, title, mime string
	data             string
	to               string // redirect target URL
}

// build writes a ZIM file following the published format description.
func build(t *testing.T, comp byte, wide, modern bool, in []src) string {
	t.Helper()
	le := binary.LittleEndian
	mimes := []string{"text/html", "text/plain", "image/png", "application/octet-stream+zimlisting"}
	key := func(s src) string { return string(s.ns) + s.url }
	title := func(s src) string {
		if s.title == "" {
			return s.url
		}
		return s.title
	}
	if modern {
		in = append(in, src{ns: 'X', url: "listing/titleOrdered/v1", mime: mimes[3]})
	}
	sort.Slice(in, func(i, j int) bool { return key(in[i]) < key(in[j]) })
	index := map[string]uint32{}
	var order, front []uint32
	for i, s := range in {
		index[key(s)] = uint32(i)
		order = append(order, uint32(i))
		if s.ns == 'C' && (s.mime == "text/html" || s.to != "") {
			front = append(front, uint32(i))
		}
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := in[order[i]], in[order[j]]
		return string(a.ns)+title(a) < string(b.ns)+title(b)
	})
	sort.Slice(front, func(i, j int) bool { return title(in[front[i]]) < title(in[front[j]]) })
	u32s := func(v []uint32) []byte {
		var b []byte
		for _, x := range v {
			b = le.AppendUint32(b, x)
		}
		return b
	}
	// Cluster 0 holds ordinary content, cluster 1 the uncompressed listing.
	blobs := [2][][]byte{}
	where := map[int][2]uint32{}
	for i, s := range in {
		if s.to != "" {
			continue
		}
		c, d := 0, []byte(s.data)
		if s.ns == 'X' {
			c, d = 1, u32s(front)
		}
		where[i] = [2]uint32{uint32(c), uint32(len(blobs[c]))}
		blobs[c] = append(blobs[c], d)
	}
	cluster := func(list [][]byte, comp byte) []byte {
		w := 4
		if wide {
			w = 8
		}
		put := func(b []byte, v int) []byte {
			if wide {
				return le.AppendUint64(b, uint64(v))
			}
			return le.AppendUint32(b, uint32(v))
		}
		var body []byte
		off := (len(list) + 1) * w
		for _, d := range list {
			body = put(body, off)
			off += len(d)
		}
		body = put(body, off)
		for _, d := range list {
			body = append(body, d...)
		}
		var out bytes.Buffer
		info := comp
		if wide {
			info |= 0x10
		}
		out.WriteByte(info)
		var zw io.WriteCloser
		switch comp {
		case 4:
			zw, _ = xz.NewWriter(&out)
		case 5:
			zw, _ = zstd.NewWriter(&out)
		default:
			out.Write(body)
			return out.Bytes()
		}
		zw.Write(body)
		zw.Close()
		return out.Bytes()
	}
	f := make([]byte, headerSize)
	mimePos := len(f)
	for _, m := range mimes {
		f = append(append(f, m...), 0)
	}
	f = append(f, 0)
	var ptrs []uint64
	for i, s := range in {
		ptrs = append(ptrs, uint64(len(f)))
		if s.to != "" {
			f = le.AppendUint16(f, mimeRedirect)
			f = append(f, 0, s.ns, 0, 0, 0, 0)
			f = le.AppendUint32(f, index[s.to])
		} else {
			m := 0
			for k := range mimes {
				if mimes[k] == s.mime {
					m = k
				}
			}
			f = le.AppendUint16(f, uint16(m))
			f = append(f, 0, s.ns, 0, 0, 0, 0)
			f = le.AppendUint32(le.AppendUint32(f, where[i][0]), where[i][1])
		}
		f = append(append(f, s.url...), 0)
		f = append(append(f, s.title...), 0)
	}
	urlPtr := len(f)
	for _, p := range ptrs {
		f = le.AppendUint64(f, p)
	}
	titlePtr := len(f)
	f = append(f, u32s(order)...)
	var cl []uint64
	for i, b := range blobs {
		if len(b) == 0 {
			continue
		}
		cl = append(cl, uint64(len(f)))
		c := comp
		if i == 1 {
			c = 1
		}
		f = append(f, cluster(b, c)...)
	}
	cluPtr := len(f)
	for _, p := range cl {
		f = le.AppendUint64(f, p)
	}
	le.PutUint32(f, magic)
	le.PutUint16(f[4:], 6)
	if modern {
		le.PutUint16(f[6:], 1)
	}
	le.PutUint32(f[24:], uint32(len(in)))
	le.PutUint32(f[28:], uint32(len(cl)))
	le.PutUint64(f[32:], uint64(urlPtr))
	le.PutUint64(f[40:], uint64(titlePtr))
	if modern {
		le.PutUint64(f[40:], ^uint64(0))
	}
	le.PutUint64(f[48:], uint64(cluPtr))
	le.PutUint64(f[56:], uint64(mimePos))
	main := uint32(noIndex)
	for i, s := range in {
		if s.url == "Main" {
			main = uint32(i)
		}
	}
	le.PutUint32(f[64:], main)
	le.PutUint32(f[68:], noIndex)
	le.PutUint64(f[72:], uint64(len(f)))
	sum := md5.Sum(f)
	f = append(f, sum[:]...)
	p := filepath.Join(t.TempDir(), "test.zim")
	if err := os.WriteFile(p, f, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func sample(ns byte) []src {
	return []src{
		{ns: ns, url: "Main", title: "Front page", mime: "text/html", data: "<h1>Front page</h1>"},
		{ns: ns, url: "Burn", title: "Burn", mime: "text/html", data: "<p>Cool it " + strings.Repeat("with water ", 500) + "</p>"},
		{ns: ns, url: "Burn_care", title: "Burn care", mime: "text/html", data: "care"},
		{ns: ns, url: "Scald", title: "Scald", to: string(ns) + "Burn"},
		{ns: 'M', url: "Title", mime: "text/plain", data: "Test wiki"},
	}
}

func TestFormats(t *testing.T) {
	for _, modern := range []bool{false, true} {
		for _, comp := range []byte{1, 4, 5} {
			for _, wide := range []bool{false, true} {
				ns := byte('A')
				if modern {
					ns = 'C'
				}
				a, err := Open(build(t, comp, wide, modern, sample(ns)))
				if err != nil {
					t.Fatal(modern, comp, wide, err)
				}
				if got := a.Meta("Title"); got != "Test wiki" {
					t.Errorf("title %q", got)
				}
				if m, err := a.Main(); err != nil || m.URL != "Main" {
					t.Errorf("main %v %v", m, err)
				}
				e, err := a.Find(ns, "Scald")
				if err != nil {
					t.Fatal(err)
				}
				if e, err = a.Resolve(e); err != nil || e.URL != "Burn" {
					t.Fatalf("redirect %v %v", e, err)
				}
				for range 2 { // second read comes from the cache
					r, err := a.Content(e)
					if err != nil {
						t.Fatal(err)
					}
					b, _ := io.ReadAll(r)
					if !strings.HasPrefix(string(b), "<p>Cool it") || !strings.HasSuffix(string(b), "</p>") {
						t.Errorf("content %.20q", b)
					}
				}
				var got []string
				for _, s := range a.Suggest("burn", 10) {
					got = append(got, s.Title)
				}
				if strings.Join(got, ",") != "Burn,Burn care" {
					t.Errorf("modern=%v suggest %v", modern, got)
				}
				if _, err := a.Find(ns, "Missing"); err != ErrNotFound {
					t.Errorf("missing: %v", err)
				}
				if err := a.Check(); err != nil {
					t.Error(err)
				}
				a.Close()
			}
		}
	}
}

// Damaged files must produce errors, never a crash.
func TestDamaged(t *testing.T) {
	good, err := os.ReadFile(build(t, 5, false, true, sample('C')))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "bad.zim")
	use := func(b []byte) {
		os.WriteFile(p, b, 0o644)
		a, err := Open(p)
		if err != nil {
			return
		}
		defer a.Close()
		a.Main()
		a.Meta("Title")
		a.Check()
		for _, e := range a.Suggest("b", 10) {
			if r, err := a.Content(e); err == nil {
				io.Copy(io.Discard, r)
			}
		}
	}
	for i := range good {
		for _, v := range []byte{0, 0xff, good[i] ^ 0x40} {
			b := bytes.Clone(good)
			b[i] = v
			use(b)
		}
	}
	for n := 0; n < len(good); n += 7 {
		use(good[:n])
	}
}

// Run with UPDATE_FIXTURE=1 to rebuild the archive used by the server tests.
func TestFixture(t *testing.T) {
	if os.Getenv("UPDATE_FIXTURE") == "" {
		t.Skip()
	}
	b, err := os.ReadFile(build(t, 5, false, true, []src{
		{ns: 'C', url: "Main", title: "Front page", mime: "text/html", data: `<html><head><title>Front page</title></head><body><a href="Burn">Burn</a></body></html>`},
		{ns: 'C', url: "Burn", title: "Burn", mime: "text/html", data: `<div><div><h1>Burn</h1></div></div><script>alert(1)</script><p onclick="x()">Cool with <a href="Water_(cold)#how">water</a>.</p><img src="img/a%3Fb.png"><img src="https://tracker.example/x.png">`},
		{ns: 'C', url: "Water_(cold)", title: "Water (cold)", mime: "text/html", data: "<p>Wet.</p>"},
		{ns: 'C', url: "Scald", title: "Scald", mime: "text/html", data: `<html><head><title>Scald</title><meta http-equiv="refresh" content="0;URL='./Water_(cold)#how'" /></head><body><a href="./Water_(cold)#how">Scald</a></body></html>`},
		{ns: 'C', url: "img/a?b.png", mime: "image/png", data: "\x89PNG\r\n\x1a\n"},
		{ns: 'M', url: "Title", mime: "text/plain", data: "Test wiki"},
		{ns: 'M', url: "Source", mime: "text/plain", data: "https://www.wiki.example/"},
		{ns: 'M', url: "Date", mime: "text/plain", data: "2026-01-02"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("../server/testdata/wiki.zim", b, 0o644); err != nil {
		t.Fatal(err)
	}
	// A shelf of PDFs, whose list only a script would show.
	b, err = os.ReadFile(build(t, 5, false, true, []src{
		{ns: 'C', url: "Main", title: "Water shelf", mime: "text/html", data: `<html><head><title>Water shelf</title><script src="nautilus.js"></script></head><body><div>Loading…</div><ul id="doc-list" class="x"></ul><div><p>No result for this search request.</p></div><p>About this shelf</p></body></html>`},
		{ns: 'C', url: "database.js", mime: "text/plain", data: "var DATABASE = [\n{'_id': '00000', 'ti': 'Giardia: a \\'factsheet\\'', 'dsc': 'Parasites <b>in</b> water', 'aut': 'An agency', 'fp': ['Water (1).pdf']},\n{\"_id\": \"00001\", \"ti\": \"Safe Water School\", \"dsc\": null, \"aut\": \"Various\", \"fp\": [\"a.pdf\", \"b.pdf\"]},\n];"},
		{ns: 'C', url: "files/Water (1).pdf", mime: "text/plain", data: "%PDF-1.4 one"},
		{ns: 'C', url: "files/a.pdf", mime: "text/plain", data: "%PDF-1.4 a"},
		{ns: 'C', url: "files/b.pdf", mime: "text/plain", data: "%PDF-1.4 b"},
		{ns: 'M', url: "Title", mime: "text/plain", data: "Water shelf"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("../server/testdata/shelf.zim", b, 0o644); err != nil {
		t.Fatal(err)
	}
}
