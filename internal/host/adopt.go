//go:build !windows

package host

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// An outpost that someone started by hand, or with a service of their own, has
// its data in a folder of their choice. Setting the computer up takes a copy of
// that data along, and leaves the old folder as it is.

type earlier struct {
	data, library string // library is "" if it is inside data
	unit          string // the service that runs it
	pid           int
}

func isData(dir string) bool {
	st, err := os.Stat(dir + "/config.json")
	return err == nil && st.Mode().IsRegular() && dir != home+"/data"
}

// fromArgs reads where a command line keeps its data.
func fromArgs(args []string, cwd string) (e earlier) {
	value := func(name, usual string) string {
		for i, a := range args {
			opt := strings.TrimLeft(a, "-") // one dash or two
			if opt == a {
				continue
			}
			if v, ok := strings.CutPrefix(opt, name+"="); ok {
				usual = v
			} else if opt == name && i+1 < len(args) {
				usual = args[i+1]
			}
		}
		if usual != "" && !filepath.IsAbs(usual) {
			usual = filepath.Join(cwd, usual)
		}
		return filepath.Clean(usual)
	}
	e.data = value("data", "data")
	if l := value("library", e.data+"/library"); l != e.data+"/library" {
		e.library = l
	}
	return
}

// unitOf finds the service in what the kernel says about a process.
func unitOf(cgroup string) string {
	for l := range strings.Lines(cgroup) {
		b := filepath.Base(strings.TrimSpace(l))
		if strings.HasSuffix(b, ".service") && !strings.HasPrefix(b, "user@") && !strings.Contains(l, "/user.slice/") {
			return b
		}
	}
	return ""
}

// findEarlier looks for an outpost that runs now, and then in the usual places.
func findEarlier() *earlier {
	var found *earlier
	procs, _ := filepath.Glob("/proc/[0-9]*/exe")
	for _, p := range procs {
		exe, err := os.Readlink(p)
		dir := filepath.Dir(p)
		pid, _ := strconv.Atoi(filepath.Base(dir))
		if err != nil || pid == os.Getpid() || !strings.HasPrefix(strings.ToLower(filepath.Base(exe)), "openoutpost") {
			continue
		}
		b, _ := os.ReadFile(dir + "/cmdline")
		args := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
		if len(args) > 1 && (args[1] == "setup" || args[1] == "host") {
			continue
		}
		cwd, _ := os.Readlink(dir + "/cwd")
		if e := fromArgs(args, cwd); isData(e.data) {
			e.pid, e.unit = pid, unitOf(read(dir+"/cgroup"))
			if found = &e; e.unit != "" {
				return found
			}
			break
		}
	}
	units, _ := filepath.Glob("/etc/systemd/system/*.service")
	for _, u := range units {
		t := read(u)
		if strings.HasPrefix(t, ours) {
			continue
		}
		cwd := "/"
		var cmd []string
		for l := range strings.Lines(t) {
			k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
			switch strings.TrimSpace(k) {
			case "WorkingDirectory":
				cwd = strings.TrimSpace(v)
			case "ExecStart":
				cmd = strings.Fields(v)
			}
		}
		if len(cmd) > 0 && strings.Contains(strings.ToLower(filepath.Base(cmd[0])), "openoutpost") {
			if e := fromArgs(cmd, cwd); isData(e.data) && (found == nil || found.data == e.data) {
				e.unit = filepath.Base(u)
				if found != nil {
					e.pid = found.pid
				}
				return &e
			}
		}
	}
	if found != nil {
		return found
	}
	here, _ := os.Getwd()
	places := []string{here + "/data"}
	for _, g := range []string{"/home/*/data", "/home/*/*/data", "/opt/*/data", "/root/data", "/root/*/data", "/srv/*/data"} {
		l, _ := filepath.Glob(g)
		places = append(places, l...)
	}
	if i := slices.IndexFunc(places, func(d string) bool {
		_, err := os.Stat(d + "/identity.json") // other programs have a config.json too
		return err == nil && isData(d)
	}); i >= 0 {
		return &earlier{data: places[i]}
	}
	return nil
}

func (e earlier) stop() error {
	if e.unit != "" {
		if _, err := run(time.Minute, "systemctl", "stop", e.unit); err != nil {
			return err
		}
	}
	if e.pid == 0 {
		return nil
	}
	if e.unit == "" {
		syscall.Kill(e.pid, syscall.SIGTERM)
	}
	for range 60 {
		if syscall.Kill(e.pid, 0) != nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.New("the outpost that runs now did not stop. Stop it, and try again")
}

// retire keeps the old service from starting again, and keeps its file.
func (e earlier) retire() error {
	if e.unit == "" {
		return nil
	}
	run(time.Minute, "systemctl", "disable", e.unit)
	for _, f := range []string{e.unit, e.unit + ".d"} {
		from := "/etc/systemd/system/" + f
		if _, err := os.Lstat(from); err != nil {
			continue
		}
		to := etc + "/before-setup/" + f
		os.RemoveAll(to)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.Rename(from, to); err != nil {
			return err
		}
	}
	return nil
}

// adopt asks, and copies the data of an earlier outpost to where the new one
// looks for it. If anything goes wrong, the earlier one runs again.
func adopt(in io.Reader) (err error) {
	if _, err := os.Stat(home + "/data/config.json"); err == nil {
		return nil // set up already
	}
	e := findEarlier()
	if e == nil {
		return nil
	}
	fmt.Printf("There is an outpost on this computer already, with its data in %s.\nKeep its name, accounts, posts and library? The old folder stays as it is. [Y/n]: ", e.data)
	a, _ := bufio.NewReader(in).ReadString('\n')
	fmt.Println()
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(a)), "n") {
		return errors.New("nothing was changed. To start with an empty outpost, move " + e.data + " elsewhere first, and stop the outpost that uses it")
	}
	if err := e.stop(); err != nil {
		return err
	}
	fmt.Println("Copying its data")
	next := home + "/data.new"
	defer func() {
		if err != nil {
			os.RemoveAll(next)
			if e.unit != "" {
				run(time.Minute, "systemctl", "start", e.unit)
			}
			err = fmt.Errorf("%w. The outpost that was here is unchanged", err)
		}
	}()
	os.RemoveAll(next)
	if real, err := filepath.EvalSymlinks(e.data + "/library"); err == nil && e.library == "" && real != filepath.Clean(e.data+"/library") {
		if st, err := os.Lstat(e.data + "/library"); err == nil && st.Mode()&fs.ModeSymlink != 0 {
			e.library = real // often on another drive, so it may not fit
		}
	}
	if err := copyData(e.data, next); err != nil {
		return err
	}
	if e.library != "" {
		if err := copyLibrary(e.library, next+"/library"); err != nil {
			fmt.Printf("Its library is in %s, and does not fit here: %v\nIt was not taken along. Choose a drive for it under Duties, This computer.\n", e.library, err)
			os.RemoveAll(next + "/library")
		}
	}
	os.Remove(home + "/data") // which is empty
	if err := os.Rename(next, home+"/data"); err != nil {
		return err
	}
	return e.retire()
}

// copyData copies everything. Large files that never change in place are
// linked instead if possible, so that they do not take up space twice.
func copyData(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if rel == "library" && d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		top, _, _ := strings.Cut(rel, "/")
		return copyOne(p, filepath.Join(to, rel), d, top == "library" || top == "kit" || top == "cards")
	})
}

func copyLibrary(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		return copyOne(p, filepath.Join(to, rel), d, true)
	})
}

func copyOne(from, to string, d fs.DirEntry, link bool) error {
	st, err := d.Info()
	if err != nil {
		return err
	}
	switch {
	case d.Type()&fs.ModeSymlink != 0:
		// A link may lead to a folder that the outpost cannot open any more, so
		// take what is behind it.
		real, err := filepath.EvalSymlinks(from)
		if err != nil {
			fmt.Println("Left out, as it leads nowhere:", from)
			return nil
		}
		st, err := os.Stat(real)
		if err != nil {
			return err
		}
		if st.IsDir() {
			return copyLibrary(real, to)
		}
		return copyFile(real, to, st)
	case d.IsDir():
		return os.MkdirAll(to, st.Mode().Perm()|0o700)
	case !d.Type().IsRegular():
		return nil
	}
	if link && st.Size() > 1<<20 && os.Link(from, to) == nil {
		return nil
	}
	return copyFile(from, to, st)
}

func copyFile(from, to string, st fs.FileInfo) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, st.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		os.Chtimes(to, st.ModTime(), st.ModTime()) // the library goes by these
	}
	return err
}
