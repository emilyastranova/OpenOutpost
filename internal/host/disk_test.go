//go:build !windows

package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestPickDisks(t *testing.T) {
	var all []rawDisk
	err := json.Unmarshal([]byte(`[
	{"path":"/dev/nvme0n1","type":"disk","tran":"nvme","size":500000000000,"rm":false,"ro":false,"mountpoints":[null]},
	{"path":"/dev/sda","type":"disk","tran":"usb","model":"Backup  Drive","size":500000000000,"rm":false,"ro":false,"mountpoints":[null]},
	{"path":"/dev/sdb","type":"disk","tran":"usb","model":"Card  Reader ","ptuuid":"aa","size":32000000000,"rm":true,"ro":false,"mountpoints":[null],"children":[{"path":"/dev/sdb1","type":"part","label":"PHOTOS","uuid":"1234-5678","size":31000000000,"rm":true,"ro":false,"mountpoints":["/run/media/ana/PHOTOS"]}]},
	{"path":"/dev/sdc","type":"disk","tran":"usb","size":32000000000,"rm":true,"ro":false,"mountpoints":[null],"children":[{"path":"/dev/sdc1","type":"part","uuid":"BOOKS","size":31000000000,"rm":true,"mountpoints":[null]}]},
	{"path":"/dev/sdd","type":"disk","tran":"usb","size":32000000000,"rm":true,"ro":false,"mountpoints":[null],"children":[{"path":"/dev/sdd1","type":"part","size":31000000000,"rm":true,"mountpoints":["/srv"]}]},
	{"path":"/dev/sde","type":"disk","tran":"usb","size":0,"rm":true,"ro":false,"mountpoints":[null]},
	{"path":"/dev/sdf","type":"disk","tran":"usb","size":32000000000,"rm":true,"ro":true,"mountpoints":[null]},
	{"path":"/dev/sdg","type":"disk","tran":"usb","size":32000000000,"rm":true,"ro":false,"mountpoints":[null],"children":[{"path":"/dev/sdg1","type":"part","size":31000000000,"rm":true,"mountpoints":[null],"children":[{"path":"/dev/mapper/x","type":"crypt","size":31000000000,"mountpoints":[null]}]}]},
	{"path":"/dev/mmcblk0","type":"disk","tran":"mmc","size":32000000000,"rm":false,"ro":false,"mountpoints":[null],"children":[{"path":"/dev/mmcblk0p2","type":"part","size":31000000000,"rm":false,"mountpoints":["/"]}]},
	{"path":"/dev/mmcblk1","type":"disk","tran":"mmc","size":16000000000,"rm":false,"ro":false,"mountpoints":[null]},
	{"path":"/dev/mmcblk2","type":"disk","tran":"mmc","size":16000000000,"rm":false,"ro":false,"mountpoints":[null]}]`), &all)
	if err != nil {
		t.Fatal(err)
	}
	l := pickDisks(all, "BOOKS", func(p string) bool { return p != "/dev/mmcblk2" }) // which is soldered in
	if len(l) != 2 || l[0].path != "/dev/sdb" || l[1].path != "/dev/mmcblk1" {
		t.Fatalf("%+v", l)
	}
	if l[0].Model != "Card Reader" || len(l[0].Has) != 1 || l[0].Has[0] != "PHOTOS" || len(l[0].mount) != 1 {
		t.Errorf("%+v", l[0])
	}
	all[2].Children[0].UUID = "8765-4321" // another card in the same reader
	if m := pickDisks(all, "BOOKS", func(string) bool { return true }); m[0].ID == l[0].ID {
		t.Error("two cards look the same")
	}
}

func TestFillDisk(t *testing.T) {
	file := filepath.Join(t.TempDir(), "card")
	os.WriteFile(file, bytes.Repeat([]byte("old "), 3<<20), 0o600)
	f, err := os.OpenFile(file, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	text := bytes.Repeat([]byte("A new image. "), 700000) // more than two pieces
	none := func() error { return nil }
	if err := fillDisk(f, bytes.NewReader(text[:5<<20]), int64(len(text)), none, func() {}); err == nil {
		t.Error("half an image was accepted")
	}
	if b, _ := os.ReadFile(file); !bytes.Equal(b[:4<<20], make([]byte, 4<<20)) {
		t.Error("an unfinished card looks like one that works")
	}
	written := false
	if err := fillDisk(f, bytes.NewReader(text), int64(len(text)), none, func() { written = true }); err != nil || !written {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); !bytes.Equal(b[:len(text)], text) {
		t.Error("something else is on the card")
	}
	if err := fillDisk(f, bytes.NewReader(text), int64(len(text)), func() error { _, err := f.WriteAt([]byte("x"), 6<<20); return err }, func() {}); err == nil {
		t.Error("a card that forgets was accepted")
	}
}

func TestWriteDisk(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	var got bytes.Buffer
	say := make(chan []Reply, 1)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			var q Request
			json.NewDecoder(c).Decode(&q)
			r := <-say
			json.NewEncoder(c).Encode(r[0])
			if len(r) > 1 {
				got.Reset()
				io.CopyN(&got, c, q.Size)
				for _, r := range r[1:] {
					json.NewEncoder(c).Encode(r)
				}
			}
			c.Close()
		}
	}()
	text := bytes.Repeat([]byte("x"), 3<<20)
	fill := func(w io.Writer) error { _, err := w.Write(text); return err }
	checked := 0
	do := func(size int64, r ...Reply) error {
		say <- r
		return writeDisk(sock, "id", size, fill, func() { checked++ })
	}
	if err := do(int64(len(text)), Reply{}, Reply{}, Reply{}); err != nil || got.Len() != len(text) || checked != 1 {
		t.Error(err, got.Len(), checked)
	}
	if err := do(int64(len(text)), Reply{Error: "too small"}); err == nil || err.Error() != "too small" {
		t.Error(err)
	}
	if err := do(int64(len(text)), Reply{}, Reply{}, Reply{Error: "broken"}); err == nil || err.Error() != "broken" {
		t.Error(err)
	}
	if err := do(100, Reply{}, Reply{Error: "the card is broken"}); err == nil || errors.Is(err, io.EOF) {
		t.Error(err)
	}
}
