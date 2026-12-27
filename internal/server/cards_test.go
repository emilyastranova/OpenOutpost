package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ulikunitz/xz"
	"openoutpost/internal/card"
	"openoutpost/internal/host"
)

// tinySystem is an image with nothing but the file that shows that it can be
// set up from files.
func tinySystem(t *testing.T, name string) []byte {
	const start, total, fat, reserved = 8, 70000, 547, 32
	le := binary.LittleEndian
	b := make([]byte, (start+total)*512)
	b[450], b[510], b[511] = 0x0c, 0x55, 0xaa
	le.PutUint32(b[454:], start)
	le.PutUint32(b[458:], total)
	v := b[start*512:]
	v[12], v[13], v[14], v[16] = 2, 1, reserved, 2
	le.PutUint32(v[32:], total)
	le.PutUint32(v[36:], fat)
	le.PutUint32(v[44:], 2)
	for i := range 2 {
		le.PutUint32(v[(reserved+i*fat)*512+8:], 0x0fffffff)
	}
	copy(v[(reserved+2*fat)*512:], name)
	var z bytes.Buffer
	w, err := xz.NewWriter(&z)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(b)
	w.Close()
	return z.Bytes()
}

// Entries of a folder on such a card.
const (
	newEntry = "\x41u\x00s\x00e\x00r\x00-\x00\x0f\x00\x00d\x00a\x00t\x00a\x00\x00\x00\xff\xff\x00\x00\xff\xff\xff\xff" + "USER-D~1   \x20"
	oldEntry = "CONFIG  TXT\x20"
)

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for range 400 {
		if f() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("waited in vain: " + what)
}

func TestCards(t *testing.T) {
	x := start(t)
	x.s.opt.Version = "0.1.5"
	os.MkdirAll(x.s.kitDir(), 0o755)
	os.WriteFile(filepath.Join(x.s.kitDir(), "openoutpost-0.1.5-linux-arm"), []byte("a program"), 0o644)
	form := []string{"mode", "own", "own", "Moab", "own_password", "desertrock", "country", "US", "code", "abcd-efgh-2345"}
	p := x.get("/pi")
	has(t, p, "bootfs", "Download the files for the card")
	hasNot(t, p, "Without the Internet", "finished image", "at this outpost")

	// Getting the system, with a connection that breaks in the middle.
	good := tinySystem(t, newEntry)
	name := "2026-12-25-raspios-trixie-armhf-lite.img.xz"
	serve, cut := good, true
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			http.Redirect(w, r, "/images/"+name, http.StatusFound)
		case "/images/" + name + ".sha256":
			fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(serve), name)
		case "/images/" + name:
			if r.Header.Get("Range") == "" && cut {
				w.Header().Set("Content-Length", fmt.Sprint(len(serve)))
				w.Write(serve[:len(serve)/2])
				return
			}
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(serve))
		case "/SHA256SUMS":
			for _, n := range []string{"imager_2.1.0.exe", "imager_2.1.0.dmg", "imager_2.1.0_amd64.AppImage", "imager_2.1.0_arm64.AppImage", "imager_2.1.0.exe.spdx.json"} {
				fmt.Fprintf(w, "%x  %s\n", sha256.Sum256([]byte(n)), n)
			}
		default:
			io.WriteString(w, strings.TrimPrefix(r.URL.Path, "/"))
		}
	}))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := x.s.getSystem(ctx, ts.URL+"/latest"); err != nil {
		t.Fatal(err)
	}
	if err := x.s.getTools(ctx, ts.URL+"/"); err != nil {
		t.Fatal(err)
	}
	if f, tools := x.s.cardFiles(); f == nil || f.Name != name || f.Size != int64(len(good)) || len(tools) != 3 {
		t.Fatal(f, tools)
	}
	name, cut = "2026-01-01-old.img.xz", false
	serve = tinySystem(t, oldEntry)
	if err := x.s.getSystem(ctx, ts.URL+"/latest"); err == nil || !strings.Contains(err.Error(), "December 2025") {
		t.Error("an old system was accepted", err)
	}
	if l, _ := filepath.Glob(filepath.Join(x.s.cardsDir(), ".*")); len(l) > 0 {
		t.Error("left over", l)
	}

	// Visitors get the parts, and people with an account a whole image.
	p = x.get("/pi")
	has(t, p, "finished image", "For Windows", "imager_2.1.0.exe", "Sign in")
	hasNot(t, p, `value="image"`, `value="write"`)
	if x.get("/pi/files/imager_2.1.0.dmg") != "imager_2.1.0.dmg" {
		t.Error("files")
	}
	for _, n := range []string{"..%2fconfig.json", ".x.part", "other"} {
		if r, _ := x.do("GET", "/pi/files/"+n, "", ""); r.StatusCode != 404 {
			t.Error(n, r.StatusCode)
		}
	}
	if c, b := x.form("/pi", append(form, "do", "image")...); c != 403 || strings.HasPrefix(b, "\x1f\x8b") {
		t.Error("an image for a visitor", c)
	}
	if c, _ := x.form("/operator/card", "do", "write"); c != 403 {
		t.Error("a visitor can write cards", c)
	}
	x.login()
	c, b := x.form("/pi", append(form, "do", "image")...)
	if c != 200 {
		t.Fatal(c, b)
	}
	z, err := gzip.NewReader(strings.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	image, err := io.ReadAll(z)
	if err != nil || len(image) != 70008*512 || !bytes.Contains(image, []byte("desertrock")) || !bytes.Contains(image, []byte("a program")) || !bytes.Contains(image, []byte("#cloud-config")) {
		t.Error("the image is wrong", err, len(image))
	}
	hasNot(t, x.get("/pi"), `value="write"`) // nobody here can

	// Writing one here.
	f := x.onPi()
	f.disks = []host.Disk{{ID: "small", Model: "Tiny", Size: 1000}, {ID: "card", Model: "Card Reader", Size: 32e9, Has: []string{"PHOTOS <b>"}}}
	var wrote bytes.Buffer
	hold := make(chan bool)
	fail := error(nil)
	x.s.opt.WriteDisk = func(id string, size int64, fill func(io.Writer) error, checking func()) error {
		wrote.Reset()
		if id != "card" || size != 70008*512 {
			t.Error(id, size)
		}
		<-hold
		if err := fill(&wrote); err != nil {
			return err
		}
		checking()
		return fail
	}
	has(t, x.get("/pi"), `value="write"`)
	_, b = x.form("/pi", append(form, "do", "write")...)
	has(t, b, "Card Reader", "PHOTOS &lt;b&gt;", "abcd-efgh-2345", "cannot be undone")
	hasNot(t, b, "desertrock")
	for _, v := range [][]string{{"do", "write", "disk", "card"}, {"do", "write", "sure", "1"}, {"do", "write", "sure", "1", "disk", "gone"}, {"do", "write", "sure", "1", "disk", "small"}} {
		if c, _ := x.form("/operator/card", v...); c != 400 {
			t.Error("took", v, c)
		}
	}
	_, b = x.form("/operator/card", "do", "write", "sure", "1", "disk", "card")
	has(t, b, "are written", "data-refresh")
	if c, _ := x.form("/pi", append(form, "do", "image")...); c != 503 {
		t.Error("two at a time", c)
	}
	hold <- true
	waitFor(t, "the card", func() bool { return strings.Contains(x.get("/operator/card"), "The card is ready") })
	if err := card.Check(bytes.NewReader(wrote.Bytes())); err != nil || !bytes.Contains(wrote.Bytes(), []byte("desertrock")) {
		t.Error("the card is wrong", err)
	}
	has(t, x.get("/operator/card"), "abcd-efgh-2345", "<strong>Moab</strong>")
	x.form("/operator/card", "do", "forget")
	hasNot(t, x.get("/operator/card"), "abcd-efgh-2345")

	x.form("/pi", append(form, "do", "write")...) // one that is stopped
	x.form("/operator/card", "do", "write", "sure", "1", "disk", "card")
	x.form("/operator/card", "do", "stop")
	hold <- true
	waitFor(t, "the stop", func() bool { return strings.Contains(x.get("/operator/card"), "It was stopped") })
	fail = fmt.Errorf("the card is too small")
	x.form("/operator/card", "do", "write", "sure", "1", "disk", "card")
	hold <- true
	waitFor(t, "the problem", func() bool { return strings.Contains(x.get("/operator/card"), "The card is too small.") })

	x.form("/operator/pi", "do", "remove-system")
	x.form("/operator/pi", "do", "remove-tools")
	if f, l := x.s.cardFiles(); f != nil || len(l) > 0 {
		t.Error("still here", f, l)
	}
	hasNot(t, x.get("/pi"), `value="image"`)

	// From someone's own device.
	up := func(name string, data []byte) (int, string) {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		p, _ := w.CreateFormFile("file", name)
		p.Write(data)
		w.Close()
		r, page := x.do("POST", "/operator/pi/upload", w.FormDataContentType(), b.String())
		return r.StatusCode, page
	}
	for name, data := range map[string][]byte{"photo.jpg": good, "half.img.xz": good[:len(good)/2], "old.img.xz": serve} {
		if c, _ := up(name, data); c != 400 {
			t.Error("took", name, c)
		}
	}
	if c, b := up("raspios.img.xz", good); c != 200 || !strings.Contains(b, "is here now") {
		t.Error(c)
	}
	if l, _ := os.ReadDir(x.s.cardsDir()); len(l) != 1 {
		t.Error("left over", l)
	}
}
