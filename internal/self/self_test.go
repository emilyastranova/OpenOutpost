package self

import (
	"slices"
	"testing"
)

func TestSplit(t *testing.T) {
	const at = "/data/data/com.termux/files/home/openoutpost"
	for _, c := range []struct {
		exe          string
		argv         []string
		path, linker string
		args         []string
	}{
		{"/home/a/openoutpost", []string{"./openoutpost", "-http", ":80"}, "/home/a/openoutpost", "", []string{"-http", ":80"}},
		{"/home/a/openoutpost", []string{"./openoutpost", "verify", "/tmp/a.parcel"}, "/home/a/openoutpost", "", []string{"verify", "/tmp/a.parcel"}},
		{"/apex/com.android.runtime/bin/linker64", []string{"./openoutpost", at, "-http", ":80"}, at, "/apex/com.android.runtime/bin/linker64", []string{"-http", ":80"}},
		{"/system/bin/linker64", []string{"/system/bin/linker64", at}, at, "/system/bin/linker64", nil},
		{at, []string{"./openoutpost", "password"}, at, "", []string{"password"}},
	} {
		p, l, a := split(c.exe, c.argv)
		if p != c.path || l != c.linker || !slices.Equal(a, c.args) {
			t.Errorf("%s %q gave %s, %s, %q", c.exe, c.argv, p, l, a)
		}
	}
}
