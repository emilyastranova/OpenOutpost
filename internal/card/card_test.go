package card

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ulikunitz/xz"
)

// blank makes an image like the real one: a small partition that every
// computer can read, and something else after it.
func blank(t *testing.T, names ...string) []byte {
	const start, total, fatSize, reserved = 2048, 70000, 547, 32
	b := make([]byte, (start+total)*sector+3<<20)
	p := b[446:]
	p[4] = 0x0c
	le.PutUint32(p[8:], start)
	le.PutUint32(p[12:], total)
	b[510], b[511] = 0x55, 0xaa
	v := b[start*sector:]
	copy(v, "\xeb\x58\x90mkfs.fat")
	le.PutUint16(v[11:], sector)
	v[13], v[16], v[21] = 1, 2, 0xf8
	le.PutUint16(v[14:], reserved)
	le.PutUint32(v[32:], total)
	le.PutUint32(v[36:], fatSize)
	le.PutUint32(v[44:], 2)
	le.PutUint16(v[48:], 1)
	v[66] = 0x29
	copy(v[71:], "NO NAME    FAT32   ")
	v[510], v[511] = 0x55, 0xaa
	i := v[sector:]
	le.PutUint32(i, 0x41615252)
	le.PutUint32(i[484:], 0x61417272)
	i[510], i[511] = 0x55, 0xaa
	le.PutUint16(v[50:], 6)
	copy(v[6*sector:], v[:2*sector])
	r := rand.New(rand.NewPCG(1, 2))
	for k := (start + total) * sector; k < len(b); k++ {
		b[k] = byte(r.Uint32())
	}
	folder := 0
	for _, n := range names {
		folder += len(names32(n, 0, 0, 0)) * 32
	}
	folder = folder/sector + 1
	place := func(k int) int { return 2 + folder + 1 + 2*k } // with holes between them
	for f := range 2 {
		fat := v[(reserved+f*fatSize)*sector:]
		le.PutUint32(fat, 0x0ffffff8)
		le.PutUint32(fat[4:], lastOne)
		for c := range folder {
			le.PutUint32(fat[8+4*c:], uint32(3+c))
		}
		le.PutUint32(fat[4+4*folder:], lastOne)
		for k := range names {
			le.PutUint32(fat[place(k)*4:], lastOne)
		}
	}
	data := (reserved + 2*fatSize) * sector
	at := data
	for k, n := range names {
		copy(v[data+(place(k)-2)*sector:], "old "+n)
		for _, s := range names32(n, k, uint32(place(k)), int64(len("old "+n))) {
			copy(v[at:], s)
			at += 32
		}
	}
	return b
}

var fixed = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func twice(b []byte) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }
}

// scatter moves the end of the first folder to the last cluster, as on the
// real system, where it grew after most files were there.
func scatter(b []byte) {
	v := b[2048*sector:]
	data := (32 + 2*547) * sector
	at := func(c uint32) []byte { return v[data+int(c-2)*sector:][:sector] }
	last, before := uint32(2), uint32(0)
	for {
		n := le.Uint32(v[32*sector+4*last:])
		if n == lastOne {
			break
		}
		before, last = last, n
	}
	const far = 68000
	copy(at(far), at(last))
	for f := range 2 {
		fat := v[(32+f*547)*sector:]
		le.PutUint32(fat[4*before:], far)
		le.PutUint32(fat[4*last:], 0)
		le.PutUint32(fat[4*far:], lastOne)
	}
	clear(at(last))
}

func names32(n string, number int, first uint32, size int64) [][]byte {
	return names(n, fmt.Sprintf("OLD%03d", number), 1, 0x20, first, size, fixed)
}

func contents(t *testing.T, b []byte) map[string]string {
	t.Helper()
	m, err := open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(m.head[m.fat:m.fat+m.fatSize], m.head[m.fat+m.fatSize:m.fat+2*m.fatSize]) {
		t.Error("the two tables differ")
	}
	l := map[string]string{}
	used := map[uint32]string{}
	var walk func(in string, slots [][]byte)
	walk = func(in string, slots [][]byte) {
		each(slots, func(name string, _, at int) {
			if name == "." || name == ".." {
				return
			}
			s := slots[at]
			c, err := m.chain(uint32(le.Uint16(s[20:]))<<16 | uint32(le.Uint16(s[26:])))
			if err != nil {
				t.Fatal(err)
			}
			var text []byte
			for _, c := range c {
				if used[c] != "" {
					t.Errorf("%s and %s share a place", used[c], in+name)
				}
				used[c] = in + name
				text = append(text, b[m.at(c):m.at(c)+m.cluster]...)
			}
			if s[11]&isFolder != 0 {
				var sub [][]byte
				for len(text) > 0 {
					sub, text = append(sub, text[:32]), text[32:]
				}
				walk(name+"/", sub)
				return
			}
			l[in+name] = string(text[:le.Uint32(s[28:])])
		})
	}
	walk("", m.slots())
	return l
}

func TestWrite(t *testing.T) {
	large := strings.Repeat("A program. ", 90000)
	files := []File{Text("user-data", "#cloud-config\n"), Text("meta-data", "x"), Text("openoutpost/settings.json", "{}"), Text("openoutpost/openoutpost-linux-arm64", large), Text("openoutpost/a-name-13.xyz", ""), Text("openoutpost/start.sh", "#!/bin/sh\n")}
	for _, more := range []int{1, 4, 12, 40} { // with room in the first folder, and without
		old := []string{"config.txt", "user-data", "cmdline.txt"}
		for i := range more {
			old = append(old, fmt.Sprintf("kernel-with-a-long-name-%d.img", i))
		}
		b := blank(t, old...)
		if more == 40 {
			scatter(b)
		}
		var out bytes.Buffer
		if err := Write(&out, twice(b), files); err != nil {
			t.Fatal(more, err)
		}
		if out.Len() != len(b) || !bytes.Equal(out.Bytes()[72048*sector:], b[72048*sector:]) {
			t.Fatal("the rest of the image changed")
		}
		got := contents(t, out.Bytes())
		want := map[string]string{"config.txt": "old config.txt", "cmdline.txt": "old cmdline.txt", "user-data": "#cloud-config\n", "meta-data": "x", "openoutpost/settings.json": "{}", "openoutpost/openoutpost-linux-arm64": large, "openoutpost/a-name-13.xyz": "", "openoutpost/start.sh": "#!/bin/sh\n"}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%d: %s is %.40q", more, k, got[k])
			}
		}
		if len(got) != len(want)+more {
			t.Error(more, len(got))
		}
		if tool, err := exec.LookPath("fsck.vfat"); err == nil { // another opinion, where there is one
			f := filepath.Join(t.TempDir(), "boot")
			os.WriteFile(f, out.Bytes()[2048*sector:72048*sector], 0o600)
			if said, err := exec.Command(tool, "-n", f).CombinedOutput(); err != nil {
				t.Errorf("%s", said)
			}
		}
		if err := Write(io.Discard, twice(out.Bytes()), files); err == nil {
			t.Error("a prepared image was taken as a fresh one")
		}
		if err := Check(bytes.NewReader(b)); err != nil {
			t.Error(err)
		}
	}
	b := blank(t, "config.txt")
	if Check(bytes.NewReader(b)) == nil {
		t.Error("an old system was accepted")
	}
	for _, n := range []int{100, 2 << 20, 20 << 20} {
		if Write(io.Discard, twice(b[:n]), files) == nil {
			t.Error("half an image was accepted")
		}
	}
	if Write(io.Discard, twice(b), []File{Text("big", strings.Repeat("x", 36<<20))}) == nil {
		t.Error("too much was accepted")
	}
	if Check(bytes.NewReader(make([]byte, 1<<20))) == nil {
		t.Error("an empty image was accepted")
	}
}

func FuzzWrite(f *testing.F) {
	f.Add(uint16(13), byte(0))
	b := blank(&testing.T{}, "user-data")
	f.Fuzz(func(t *testing.T, at uint16, v byte) { // damaged tables must not stop the outpost
		c := bytes.Clone(b)
		c[2048*sector+int(at)] = v
		Write(io.Discard, twice(c), []File{Text("user-data", "x"), Text("a/b", "y")})
	})
}

func TestUnpack(t *testing.T) {
	var z bytes.Buffer
	b := bytes.Repeat([]byte("An image. "), 300000)
	c := xz.WriterConfig{BlockSize: 1 << 20}
	w, err := c.NewWriter(&z)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(b)
	w.Close()
	file := filepath.Join(t.TempDir(), "-x.img.xz")
	os.WriteFile(file, z.Bytes(), 0o600)
	for _, path := range []string{os.Getenv("PATH"), ""} { // with the system's own program, and without
		t.Setenv("PATH", path)
		r, err := Unpack(file)
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.New()
		if _, err := io.Copy(h, r); err != nil || [32]byte(h.Sum(nil)) != sha256.Sum256(b) {
			t.Error("not the same", err)
		}
		r.Close()
	}
	f, _ := os.Open(file)
	defer f.Close()
	if n, err := Size(f); n != int64(len(b)) || err != nil {
		t.Error(n, err)
	}
	os.WriteFile(file, z.Bytes()[:z.Len()/2], 0o600)
	g, _ := os.Open(file)
	defer g.Close()
	if _, err := Size(g); err == nil {
		t.Error("half a file has a size")
	}
}
