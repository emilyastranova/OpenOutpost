package server

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/backup"
	"openoutpost/internal/store"
)

func TestBackupPage(t *testing.T) {
	a, b := start(t).named("Cedar"), start(t).named("Birch")
	form := "application/x-www-form-urlencoded"
	a.post(map[string]string{"title": "Before the flood", "body": "x"})
	sam := a.join("Sam")
	for _, x := range []*site{start(t), sam} { // guests and members
		for _, p := range []string{"/operator/backup", "/operator/backup/upload", "/operator/backup/do"} {
			if r, _ := x.do("POST", p, form, "do=restore"); r.StatusCode != http.StatusForbidden {
				t.Error(p, r.StatusCode)
			}
		}
	}
	a.login()
	b.login()
	has(t, a.get("/operator"), "This outpost has no backup yet")
	if r, _ := a.do("POST", "/operator/backup", form, "password=one&again=two"); r.StatusCode != 400 {
		t.Error("two different passwords:", r.StatusCode)
	}
	r, file := a.do("POST", "/operator/backup", form, "password=one&again=one")
	if r.StatusCode != 200 || !strings.Contains(r.Header.Get("Content-Disposition"), ".backup.zip.gpg") {
		t.Fatal(r.StatusCode, r.Header)
	}
	if strings.Contains(a.get("/operator"), "no backup yet") {
		t.Error("the backup was not noted")
	}
	send := func(pass string) (*http.Response, string) {
		var o bytes.Buffer
		w := multipart.NewWriter(&o)
		w.WriteField("password", pass)
		f, _ := w.CreateFormFile("file", "x.backup.zip.gpg")
		f.Write([]byte(file))
		w.Close()
		return b.do("POST", "/operator/backup/upload", w.FormDataContentType(), o.String())
	}
	if r, page := send("two"); r.StatusCode != 400 || !strings.Contains(page, "does not open this backup") {
		t.Error("wrong password:", r.StatusCode)
	}
	send("one")
	has(t, b.get("/operator/backup"), "Restore this backup?", "<strong>Cedar</strong>", a.s.ownCode(), "a different outpost")
	again := make(chan bool, 1)
	b.s.opt.Restart = func() { again <- true }
	if r, page := b.do("POST", "/operator/backup/do", form, "do=restore"); r.StatusCode != 200 {
		t.Fatal(r.StatusCode, page)
	}
	select {
	case <-again:
	case <-time.After(5 * time.Second):
		t.Fatal("it did not restart")
	}
	n, err := New(Options{DataDir: b.dir, LibraryDir: b.dir + "/library", PluginDirs: []string{"../../plugins"}, Idle: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	if n.config().Name != "Cedar" || n.ownCode() != a.s.ownCode() || len(n.db.List(func(i store.Item) bool { return i.Title == "Before the flood" })) != 1 {
		t.Error("the backup is not in place:", n.config().Name)
	}
	if e := backup.Earliers(b.dir); len(e) != 1 || e[0].Name != "Birch" {
		t.Error(e)
	}
}

// People go on writing while a backup is made.
func TestBackupWhileWriting(t *testing.T) {
	a := start(t)
	os.MkdirAll(filepath.Join(a.dir, "community", "images"), 0o755)
	for i := range 1500 { // so that copying them takes a while
		os.WriteFile(filepath.Join(a.dir, "community", "images", "a"+strconv.Itoa(i)), []byte("x"), 0o644)
	}
	stop, ended := make(chan bool), make(chan int)
	go func() {
		n := 0
		for ; ; n++ {
			select {
			case <-stop:
				ended <- n
				return
			default:
			}
			p := "p" + strconv.Itoa(n)
			if err := os.WriteFile(filepath.Join(a.dir, "community", "images", p), []byte(p), 0o644); err != nil {
				t.Error(err)
			}
			if _, err := a.s.db.Add(store.Record{Kind: "post", Title: p, Body: strings.Repeat("x", 3000), Author: "Dee"}); err != nil {
				t.Error(err)
			}
			time.Sleep(time.Millisecond)
		}
	}()
	last := 0
	time.Sleep(50 * time.Millisecond)
	for range 4 {
		var o bytes.Buffer
		if _, err := backup.Write(&o, backup.Options{Data: a.dir, Library: a.dir + "/library"}); err != nil {
			t.Fatal(err)
		}
		to := t.TempDir()
		if _, err := backup.Unpack(&o, to, ""); err != nil {
			t.Fatal(err)
		}
		d, err := store.Open(to + "/restore/data/community/log.jsonl")
		if err != nil {
			t.Fatal(err)
		}
		list := d.List(func(store.Item) bool { return true })
		for _, i := range list {
			if _, err := os.Stat(to + "/restore/data/community/images/" + i.Title); err != nil {
				t.Error("a post without its picture:", i.Title)
			}
		}
		if d.Skipped != 0 || len(list) < last {
			t.Error("damaged lines:", d.Skipped, "posts:", len(list), "after", last)
		}
		last = len(list)
		d.Close()
	}
	close(stop)
	if n := <-ended; last == 0 || n <= last {
		t.Error("nothing was written meanwhile", n, last)
	} else {
		t.Log(n, "posts written,", last, "in the last backup")
	}
}
