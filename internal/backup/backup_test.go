package backup

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openoutpost/internal/carry"
)

func put(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for n, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func outpost(t *testing.T, name, post string) string {
	t.Helper()
	dir := t.TempDir()
	put(t, dir, map[string]string{"config.json": `{"name":"` + name + `"}`, "community/log.jsonl": post + "\nhalf a li", "community/images/a.jpg": "pic",
		"library/book.txt": name + " book", "library/own-" + name + ".txt": "x", "library/sources.json": `{"own-` + name + `.txt":{"origin":"https://` + name + `.example"}}`,
		"index/big": "i", "kit/big": "k", "incoming/x.parcel": "p", "verified.json": "{}", "x.tmp": "t"})
	if _, err := carry.Load(filepath.Join(dir, "identity.json")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func read(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		return "-"
	}
	return string(b)
}

func write(t *testing.T, dir, pass string, lib bool) []byte {
	t.Helper()
	var b bytes.Buffer
	if _, err := Write(&b, Options{Data: dir, Library: filepath.Join(dir, "library"), WithLibrary: lib, Password: pass, Version: "1"}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestBackupAndRestore(t *testing.T) {
	a, b := outpost(t, "cedar", "old post"), outpost(t, "birch", "other post")
	_, codeA, _ := Whose(a)
	_, codeB, _ := Whose(b)
	lib := filepath.Join(b, "library")

	locked := write(t, a, "a long password", true)
	if bytes.Contains(locked, []byte("identity.json")) {
		t.Error("the encrypted file can be read")
	}
	if _, err := Unpack(bytes.NewReader(locked), b, ""); !errors.Is(err, ErrLocked) {
		t.Error("no password:", err)
	}
	if _, err := Unpack(bytes.NewReader(locked), b, "wrong"); !errors.Is(err, ErrPassword) {
		t.Error("wrong password:", err)
	}
	if _, ok := Staged(b); ok || read(b, "community/log.jsonl") != "other post\nhalf a li" {
		t.Error("a file that was refused left something behind")
	}
	about, err := Unpack(bytes.NewReader(locked), b, "a long password")
	if err != nil || about.Name != "cedar" || about.Code != codeA || about.Contributions != 1 {
		t.Fatal(about, err)
	}
	if did, err := Finish(b, lib); did || err != nil {
		t.Error("it did not wait for a decision", err)
	}
	if err := Take(b); err != nil {
		t.Fatal(err)
	}
	if err := Cancel(b); err == nil {
		t.Error("a restore under way was cancelled")
	}
	if did, err := Finish(b, lib); !did || err != nil {
		t.Fatal(did, err)
	}
	if _, code, _ := Whose(b); code != codeA || read(b, "community/log.jsonl") != "old post\n" || read(b, "community/images/a.jpg") != "pic" {
		t.Error("the backup is not in place")
	}
	if read(b, "library/book.txt") != "birch book" || read(b, "library/own-cedar.txt") != "x" || !strings.Contains(read(b, "library/sources.json"), "cedar.example") || !strings.Contains(read(b, "library/sources.json"), "birch.example") {
		t.Error("library:", read(b, "library/book.txt"), read(b, "library/sources.json"))
	}
	if read(b, "index/big") != "i" || read(b, "incoming/x.parcel") != "p" {
		t.Error("what only matters here was moved")
	}
	if _, err := os.Stat(filepath.Join(b, staging)); err == nil {
		t.Error("the unpacked files were left behind")
	}

	// And back.
	e := Earliers(b)
	if len(e) != 1 || e[0].Code != codeB || e[0].Name != "birch" {
		t.Fatal(e)
	}
	if err := GoBack(b, e[0].Folder); err != nil {
		t.Fatal(err)
	}
	if _, err := Finish(b, lib); err != nil {
		t.Fatal(err)
	}
	if _, code, _ := Whose(b); code != codeB || read(b, "community/log.jsonl") != "other post\nhalf a li" {
		t.Error("going back did not work")
	}
	if e = Earliers(b); len(e) != 1 || e[0].Code != codeA {
		t.Fatal(e)
	}
	for _, bad := range []string{"..", "", "library", Before + "/../library"} {
		if Forget(b, bad) == nil {
			t.Error("deleted", bad)
		}
	}
	if err := Forget(b, e[0].Folder); err != nil || len(Earliers(b)) != 0 {
		t.Error(err)
	}

	// Into an empty folder, on a new computer.
	n := filepath.Join(t.TempDir(), "data")
	if _, err := Unpack(bytes.NewReader(write(t, a, "", false)), n, ""); err != nil {
		t.Fatal(err)
	}
	Take(n)
	if _, err := Finish(n, filepath.Join(n, "library")); err != nil {
		t.Fatal(err)
	}
	if l, _ := filepath.Glob(filepath.Join(n, Before+"*")); len(l) != 0 || read(n, "library/book.txt") != "-" || read(n, "config.json") == "-" {
		t.Error("a new folder is not as expected", l)
	}
}

// The power can fail between any two steps.
func TestRestoreInterrupted(t *testing.T) {
	whole := write(t, outpost(t, "cedar", "old post"), "", false)
	for _, moved := range [][]string{nil, {"config.json"}, {"config.json", "community", "identity.json"}} {
		for _, back := range [][]string{nil, {"identity.json"}, {"community", "config.json", "identity.json"}} {
			b := outpost(t, "birch", "other post")
			if _, err := Unpack(bytes.NewReader(whole), b, ""); err != nil {
				t.Fatal(err)
			}
			p := plan{From: staging + "/data", Before: Before + "20260101-000000"}
			p.save(b)
			os.Mkdir(filepath.Join(b, p.Before), 0o700)
			for _, n := range moved {
				os.Rename(filepath.Join(b, n), filepath.Join(b, p.Before, n))
			}
			if len(moved) == 3 { // everything was moved away, and some is back
				p.Half = true
				p.save(b)
				for _, n := range back {
					os.Rename(filepath.Join(b, staging, "data", n), filepath.Join(b, n))
				}
			}
			if _, err := Finish(b, filepath.Join(b, "library")); err != nil {
				t.Fatal(moved, back, err)
			}
			if read(b, "community/log.jsonl") != "old post\n" || !strings.Contains(read(b, "config.json"), "cedar") || !strings.Contains(read(b, p.Before+"/config.json"), "birch") || read(b, p.Before+"/community/log.jsonl") != "other post\nhalf a li" {
				t.Error(moved, back, "something is lost or mixed up")
			}
		}
	}
}

func TestBadBackups(t *testing.T) {
	b := outpost(t, "birch", "other post")
	good := write(t, outpost(t, "cedar", "old post"), "", false)
	locked := write(t, outpost(t, "cedar", "old post"), "pw", false)
	try := func(what string, x []byte, pass string) {
		t.Helper()
		if _, err := Unpack(bytes.NewReader(x), b, pass); err == nil {
			t.Error(what, "was accepted")
		}
		if _, ok := Staged(b); ok || Take(b) == nil {
			t.Fatal(what, "can be restored")
		}
	}
	flip := func(x []byte, at int) []byte { x = bytes.Clone(x); x[at] ^= 1; return x }
	try("nothing", nil, "")
	try("text", []byte("hello there"), "")
	try("half a file", good[:len(good)/2], "")
	try("half an encrypted file", locked[:len(locked)/2], "pw")
	try("a changed encrypted file", flip(locked, len(locked)-60), "pw")
	made := func(names ...string) []byte {
		var o bytes.Buffer
		w := zip.NewWriter(&o)
		r, _ := zip.NewReader(bytes.NewReader(good), int64(len(good)))
		for _, f := range r.File {
			w.Copy(f)
		}
		for _, n := range names {
			f, _ := w.Create(n)
			f.Write([]byte("x"))
		}
		w.Close()
		return o.Bytes()
	}
	try("a file that is not listed", made("data/extra.json"), "")
	try("a file outside", made("../evil"), "")
	try("a file in data that is left out", made("data/restore/plan.json"), "")
	if read(b, "community/log.jsonl") != "other post\nhalf a li" {
		t.Error("the data was changed")
	}
}
