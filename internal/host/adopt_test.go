//go:build !windows

package host

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEarlier(t *testing.T) {
	for _, c := range []struct {
		args          []string
		data, library string
	}{
		{[]string{"./openoutpost"}, "/home/ana/data", ""},
		{[]string{"openoutpost", "serve", "-data", "/srv/o", "-http", ":80"}, "/srv/o", ""},
		{[]string{"openoutpost", "--data=x", "-library=/mnt/books"}, "/home/ana/x", "/mnt/books"},
		{[]string{"openoutpost", "-library", "data/library"}, "/home/ana/data", ""},
	} {
		if e := fromArgs(c.args, "/home/ana"); e.data != c.data || e.library != c.library {
			t.Errorf("%v: %+v", c.args, e)
		}
	}
	for in, want := range map[string]string{"0::/system.slice/outpost.service\n": "outpost.service", "0::/user.slice/user-1000.slice/session-3.scope\n": "",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/x.service\n": ""} {
		if got := unitOf(in); got != want {
			t.Error(in, got)
		}
	}
}

func TestCopyData(t *testing.T) {
	from, to, out := t.TempDir(), filepath.Join(t.TempDir(), "new"), t.TempDir()
	put := func(p string, n int) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(from+"/config.json", 10)
	put(from+"/community/big", 2<<20)
	put(from+"/library/wiki.zim", 2<<20)
	put(out+"/a.md", 5)
	os.Symlink(out, from+"/library/more")
	os.Symlink("/nowhere/at/all", from+"/library/gone")
	if err := copyData(from, to); err != nil {
		t.Fatal(err)
	}
	same := func(p string) bool {
		a, _ := os.Stat(from + p)
		b, err := os.Stat(to + p)
		if err != nil {
			t.Fatal(err)
		}
		return os.SameFile(a, b)
	}
	if !same("/library/wiki.zim") || same("/community/big") || same("/config.json") {
		t.Error("only the library may be shared")
	}
	if st, err := os.Lstat(to + "/library/more/a.md"); err != nil || st.Size() != 5 {
		t.Error("behind a link", err)
	}
}
