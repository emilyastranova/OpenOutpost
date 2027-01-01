package server

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openoutpost/internal/host"
)

type fakeHost struct {
	sync.Mutex
	asked []host.Request
	st    host.Status
	fail  string
	disks []host.Disk
}

func (f *fakeHost) ask(q host.Request) (host.Reply, error) {
	f.Lock()
	defer f.Unlock()
	f.asked = append(f.asked, q)
	if f.fail != "" && q.Do != "status" {
		return host.Reply{}, errors.New(f.fail)
	}
	switch q.Do {
	case "status":
		st := f.st
		return host.Reply{Status: &st}, nil
	case "disks":
		return host.Reply{Disks: f.disks}, nil
	case "scan":
		return host.Reply{Seen: []host.Seen{{Name: "Town <b>", Signal: 70, Locked: true}}}, nil
	case "drives":
		return host.Reply{Drives: []host.Drive{{ID: "BBBB-0002", Label: "Books", Kind: "vfat", Size: 64 << 30}}}, nil
	}
	return host.Reply{}, nil
}

func (f *fakeHost) last(do string) *host.Request {
	f.Lock()
	defer f.Unlock()
	for i := len(f.asked) - 1; i >= 0; i-- {
		if f.asked[i].Do == do {
			return &f.asked[i]
		}
	}
	return nil
}

func (x *site) onPi() *fakeHost {
	f := &fakeHost{st: host.Status{Managed: true, HasWiFi: true, CanOwn: true, CanUSB: true, Model: "Raspberry Pi Zero W Rev 1.1", Now: "own", Memory: 512 << 20,
		Network: host.Network{Mode: host.Own, Country: "US", Own: host.WiFi{Name: "Outpost", Password: host.Kept}}}}
	x.s.opt.Host = f.ask
	return f
}

func TestHostPage(t *testing.T) {
	x := start(t)
	x.login()
	has(t, x.get("/operator/host"), "started in another way")
	f := x.onPi()
	p := x.get("/operator/host?look=1")
	has(t, p, "Raspberry Pi Zero W", "Town &lt;b&gt;", "Books", `value="US" selected`, "It cannot hold files over 4 GB", "USB cable")
	if c, _ := x.form("/operator/host", "do", "off"); c != 400 || f.last("off") != nil {
		t.Error("shut down without asking", c)
	}
	c, b := x.form("/operator/host", "do", "network", "mode", "own", "country", "US", "own", "Moab Outpost", "own_password", "desertrock", "join", "Old", "join_password", "leftover")
	q := f.last("network")
	if c != 200 || q == nil || q.Network.Own.Name != "Moab Outpost" || q.Network.Join.Name != "" {
		t.Fatal(c, q)
	}
	has(t, b, "Moab Outpost", "outpost.internal")
	hasNot(t, b, "desertrock")
	if s := x.s.config().Sheets; s.WiFi != "Moab Outpost" || s.Password != "desertrock" {
		t.Error("sheets", s)
	}
	// A password that stays is not printed as dots.
	x.form("/operator/host", "do", "network", "mode", "own", "country", "US", "own", "Moab Outpost", "own_password", host.Kept)
	if x.s.config().Sheets.Password != "desertrock" {
		t.Error("lost the password on the sheets")
	}
	x.form("/operator/host", "do", "clock", "time", "1800000000000", "zone", "America/Denver")
	if q := f.last("clock"); q == nil || q.Time != 1800000000000 || q.Zone != "America/Denver" {
		t.Error(q)
	}
	f.fail = "that did not work out"
	if c, b := x.form("/operator/host", "do", "network", "mode", "join", "join", "Home", "country", "CA"); c != 400 || !strings.Contains(b, "That did not work out.") || !strings.Contains(b, `value="CA" selected`) {
		t.Error(c)
	}
	y := x.join("ana")
	if r, _ := y.do("GET", "/operator/host", "", ""); r.StatusCode == 200 {
		t.Error("anyone can change the network")
	}
	if c, _ := y.form("/operator/host", "do", "off", "sure", "1"); c == 200 && f.last("off") != nil {
		t.Error("anyone can shut it down")
	}
}

func TestFirstSetup(t *testing.T) {
	dir := t.TempDir()
	made, err := Prepare(dir, "Moab Library", "abcd-efgh-2345", Sheets{WiFi: "Moab", Password: ""})
	if err != nil || made != "" {
		t.Fatal(made, err)
	}
	s, err := New(Options{DataDir: dir, LibraryDir: filepath.Join(dir, "library"), HTTPSPort: "443", HTTPPort: "80"})
	if err != nil {
		t.Fatal(err)
	}
	if s.FirstPassword != "" || !s.config().Fresh || !strings.HasPrefix(s.config().Address, "moab-library-") {
		t.Errorf("%+v", s.config())
	}
	if u := s.secureURL("moab.local"); u != "https://moab.local" {
		t.Error(u)
	}
	s.Close()
	if again, err := Prepare(dir, "", "", Sheets{}); err != nil || again != "" {
		t.Error("made a second password", again, err)
	}

	x := start(t)
	x.onPi()
	has(t, x.get("/"), "not set up yet")
	c, b := x.form("/operator/login", "password", strings.ToUpper(x.s.FirstPassword))
	if c != 200 {
		t.Fatal(c)
	}
	has(t, b, "Set up this outpost", "Set the clock", "10 minutes")
}

func TestFirstSteps(t *testing.T) {
	x := start(t)
	x.onPi()
	x.login()
	c, b := x.form("/operator/first", "do", "name", "name", "Moab Library", "short", "moab")
	if c != 200 || x.s.unnamed() || !strings.HasPrefix(x.s.config().Address, "moab-") {
		t.Fatal(c, x.s.config().Address)
	}
	has(t, b, "This is <strong>Moab Library</strong>", "Make an account")
	x.s.update(func(c *Config) error { c.Fresh = true; return nil })
	has(t, x.get("/"), "not set up yet")
	x.form("/operator/first", "do", "done")
	if x.s.fresh() {
		t.Error("still new")
	}
	hasNot(t, x.get("/"), "not set up yet")
	if c, _ := x.form("/operator/first", "do", "mine"); c != 400 {
		t.Error("no account", c)
	}
}

func TestWelcome(t *testing.T) {
	x := start(t)
	ask := func(host, path string) *http.Response {
		q := httptest.NewRequest("GET", "http://"+host+path, nil)
		w := httptest.NewRecorder()
		x.s.Handler().ServeHTTP(w, q)
		return w.Result()
	}
	if r := ask("captive.apple.com", "/"); r.StatusCode == 302 {
		t.Error("an outpost on a normal computer answers for others")
	}
	x.onPi()
	r := ask("connectivitycheck.gstatic.com", "/generate_204")
	if r.StatusCode != 302 || !strings.HasPrefix(r.Header.Get("Location"), "http://10.73.0.1") || !strings.HasSuffix(r.Header.Get("Location"), "/welcome") {
		t.Fatal(r.StatusCode, r.Header)
	}
	has(t, x.get("/welcome"), "Stay connected", "outpost.internal", `data-copy="#address"`, "read and post without an account")
	hasNot(t, x.get("/welcome"), "data-better")
	page := func(agent string) string {
		q := httptest.NewRequest("GET", "http://10.73.0.1/welcome", nil)
		q.Header.Set("User-Agent", agent)
		w := httptest.NewRecorder()
		x.s.Handler().ServeHTTP(w, q)
		return w.Body.String()
	}
	const iPhone = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148"
	const android = "Mozilla/5.0 (Linux; Android 15; Pixel 8; wv) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Mobile Safari/537.36"
	x.s.update(func(c *Config) error { c.Name, c.Address = "Moab Library", "moab-abcd.local"; return nil })
	p := page(iPhone)
	has(t, p, `<span id="address">http://moab-abcd.local`, "http://outpost.local", "Use Without Internet", "small window")
	hasNot(t, p, "outpost.internal", "Android")
	p = page(android)
	has(t, p, `<span id="address">http://moab-abcd.local`, "http://outpost.internal", "keep using this connection without Internet")
	hasNot(t, p, "http://outpost.local", "Safari")
	hasNot(t, page("Mozilla/5.0 (Windows NT 10.0; Win64; x64)"), "small window")
	x.s.update(func(c *Config) error { c.Name, c.AccountsOnly = defaultName, true; return nil })
	p = page(iPhone)
	has(t, p, `<span id="address">http://outpost.local`, "only need one to post")
	hasNot(t, p, "moab-abcd", "If it does not open")
	q := httptest.NewRequest("POST", "http://10.73.0.1/welcome", nil)
	w := httptest.NewRecorder()
	x.s.Handler().ServeHTTP(w, q)
	has(t, w.Body.String(), `<span class="tag signed">Done</span>`)
	if r := ask("connectivitycheck.gstatic.com", "/generate_204"); r.StatusCode != 204 {
		t.Error(r.StatusCode)
	}
	b, _ := io.ReadAll(ask("captive.apple.com", "/hotspot-detect.html").Body)
	has(t, string(b), "<BODY>Success</BODY>")
}

func TestCard(t *testing.T) {
	x := start(t)
	x.s.opt.Version = "0.1.4"
	has(t, x.get("/pi"), "no copy of the program")
	x.stock(map[string]string{"openoutpost-0.1.3-linux-arm": "too old"})
	has(t, x.get("/pi"), "no copy of the program")
	x.stock(map[string]string{"openoutpost-0.1.9-linux-arm": "old", "openoutpost-0.1.10-linux-arm": "new", "openoutpost-0.1.10-linux-arm64": "new64"})
	has(t, x.get("/pi"), "bootfs", `name="code"`)
	good := []string{"mode", "own", "own", "Moab", "own_password", "desertrock", "country", "US", "code", "abcd-efgh-2345", "outpost", "Moab Library", "zone", "America/Denver", "key", "ssh-ed25519 AAAAC3Nz ana@desk"}
	c, b := x.form("/pi", good...)
	z, err := zip.NewReader(strings.NewReader(b), int64(len(b)))
	if c != 200 || err != nil {
		t.Fatal(c, err, b)
	}
	dir := t.TempDir()
	got := map[string]string{}
	for _, f := range z.File {
		o, _ := f.Open()
		d, _ := io.ReadAll(o)
		got[f.Name] = string(d)
		os.MkdirAll(filepath.Join(dir, filepath.Dir(f.Name)), 0o755)
		os.WriteFile(filepath.Join(dir, f.Name), d, 0o644)
	}
	if got["openoutpost/openoutpost-linux-arm"] != "new" || got["openoutpost/openoutpost-linux-arm64"] != "new64" {
		t.Error("programs", len(got))
	}
	has(t, got["user-data"], "#cloud-config\n", "bootcmd:", `- "ssh-ed25519 AAAAC3Nz ana@desk"`)
	has(t, got["meta-data"], "instance_id: openoutpost-")
	var card host.Card
	if json.Unmarshal([]byte(got["openoutpost/settings.json"]), &card) != nil || card.Own.Password != "desertrock" || card.Name != "Moab Library" || card.Check() != nil {
		t.Errorf("%+v", card)
	}
	if sh, err := exec.LookPath("sh"); err == nil {
		if out, err := exec.Command(sh, "-n", filepath.Join(dir, "openoutpost/start.sh")).CombinedOutput(); err != nil {
			t.Error(string(out))
		}
	}
	for i, bad := range map[int]string{3: "", 5: "short", 7: "", 9: "x' ; reboot", 15: "ssh-ed25519 AAAA\nruncmd: x"} {
		v := append([]string{}, good...)
		v[i] = bad
		if c, b := x.form("/pi", v...); c != 400 || strings.HasPrefix(b, "PK") {
			t.Error("took", v[i-1], bad)
		}
	}
	if _, b := x.form("/pi", "mode", "own", "own", "Moab", "country", "US", "code", "abcd-efgh-2345"); strings.Contains(b, "enable_ssh") {
		t.Error("SSH without a key")
	}
}

func TestGetPrograms(t *testing.T) {
	x := start(t)
	x.s.opt.Version = "0.1.4"
	files := map[string]string{"openoutpost-0.1.4-linux-arm": "a", "openoutpost-0.1.4-linux-arm64": "b"}
	bad := true
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := strings.TrimPrefix(r.URL.Path, "/")
		if n == "SHA256SUMS" {
			for f, b := range files {
				fmt.Fprintf(w, "%x  %s\n", sha256.Sum256([]byte(b)), f)
			}
			return
		}
		io.WriteString(w, files[n])
		if bad && strings.HasSuffix(n, "arm64") {
			io.WriteString(w, "damaged")
		}
	}))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := x.s.getPrograms(ctx, ts.URL+"/"); err == nil {
		t.Error("took a damaged program")
	}
	if p := x.s.piPrograms(); len(p) != 1 {
		t.Error(p)
	}
	bad = false
	if err := x.s.getPrograms(ctx, ts.URL+"/"); err != nil || len(x.s.piPrograms()) != 2 {
		t.Error(err)
	}
	if l, _ := filepath.Glob(filepath.Join(x.s.kitDir(), ".*")); len(l) > 0 {
		t.Error("left over", l)
	}
	if !newer("0.1.10", "0.1.9") || newer("0.1.9", "0.1.10") || newer("0.1.9", "0.1.9") {
		t.Error("versions")
	}
}
