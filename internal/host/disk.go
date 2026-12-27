//go:build !windows

package host

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Writing a whole memory card, for the next outpost. This erases it, so only
// cards and sticks that nothing on this computer uses are ever offered.

type disk struct {
	Disk
	path  string
	mount []string // to let go of first
}

type rawDisk struct {
	Path, Type, Tran, Model, Serial, UUID, PTUUID, Label, Fstype string
	Size                                                         int64
	RM, RO                                                       bool
	Mountpoints                                                  []string
	Children                                                     []rawDisk
}

const (
	leastDisk = 1 << 30
	mostDisk  = 2 << 40 // more is hardly a card
)

func disks(library string) ([]disk, error) {
	out, err := run(10*time.Second, "lsblk", "-J", "-b", "-o", "PATH,TYPE,TRAN,MODEL,SERIAL,UUID,PTUUID,LABEL,FSTYPE,SIZE,RM,RO,MOUNTPOINTS")
	if err != nil {
		return nil, err
	}
	var all struct{ Blockdevices []rawDisk }
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		return nil, err
	}
	return pickDisks(all.Blockdevices, library, func(path string) bool {
		return read("/sys/block/"+strings.TrimPrefix(path, "/dev/")+"/device/type") == "SD"
	}), nil
}

// pickDisks leaves out everything that could be missed: disks that are built
// in, drives that do not count as removable, and whatever is in use.
func pickDisks(all []rawDisk, library string, isCard func(path string) bool) (l []disk) {
	for _, d := range all {
		if d.Type != "disk" || d.RO || d.Size < leastDisk || d.Size > mostDisk || !strings.HasPrefix(d.Path, "/dev/") {
			continue
		}
		if !(d.RM && d.Tran == "usb") && !(strings.HasPrefix(d.Path, "/dev/mmcblk") && isCard(d.Path)) {
			continue
		}
		o := disk{Disk: Disk{Model: strings.Join(strings.Fields(d.Model), " "), Size: d.Size}, path: d.Path}
		h := sha256.New()
		busy := false
		var walk func(rawDisk)
		walk = func(p rawDisk) {
			fmt.Fprintf(h, "%q", []string{p.Path, p.Serial, p.UUID, p.PTUUID, p.Label, fmt.Sprint(p.Size)})
			if p.UUID != "" && p.UUID == library || p.Type != "disk" && p.Type != "part" {
				busy = true // the library, or part of something larger
			}
			if p.Label != "" {
				o.Has = append(o.Has, p.Label)
			} else if p.Fstype != "" {
				o.Has = append(o.Has, p.Fstype)
			}
			for _, m := range p.Mountpoints {
				if strings.HasPrefix(m, "/media/") || strings.HasPrefix(m, "/run/media/") {
					o.mount = append(o.mount, m)
				} else if m != "" {
					busy = true
				}
			}
			for _, c := range p.Children {
				walk(c)
			}
		}
		walk(d)
		if !busy {
			o.ID = hex.EncodeToString(h.Sum(nil))[:24]
			l = append(l, o)
		}
	}
	return
}

// write takes the contents of a card from the connection.
func (h *helper) write(c net.Conn, q Request) {
	say := func(err error) {
		var r Reply
		if err != nil {
			r.Error = err.Error()
		}
		c.SetWriteDeadline(time.Now().Add(time.Minute))
		json.NewEncoder(c).Encode(r)
	}
	if !h.card.TryLock() {
		say(errors.New("a card is being written already"))
		return
	}
	defer h.card.Unlock()
	h.mu.Lock()
	used := h.set.Drive
	h.mu.Unlock()
	l, err := disks(used)
	if err != nil {
		say(err)
		return
	}
	i := slices.IndexFunc(l, func(d disk) bool { return d.ID == q.Disk })
	if i < 0 {
		say(errors.New("that card is not there any more. Choose again"))
		return
	}
	d := l[i]
	if q.Size < 1 || q.Size > d.Size {
		say(errors.New("the card is too small"))
		return
	}
	for _, m := range d.mount {
		if _, err := run(time.Minute, "umount", "--", m); err != nil {
			say(errors.New("the card is in use on this computer"))
			return
		}
	}
	// The system refuses this if anything still uses the card.
	f, err := os.OpenFile(d.path, os.O_RDWR|syscall.O_EXCL, 0)
	if err != nil {
		say(errors.New("the card is in use on this computer"))
		return
	}
	defer f.Close()
	log.Printf("Writing %d bytes to the card %s (%s), as asked.", q.Size, d.path, d.Model)
	say(nil)
	c.SetDeadline(time.Now().Add(diskWait))
	err = fillDisk(f, wait{c}, q.Size, func() error { _, err := run(time.Minute, "blockdev", "--flushbufs", d.path); return err }, func() { say(nil) })
	if err != nil {
		log.Print("card: ", err)
	} else {
		log.Print("The card is ready.")
	}
	run(time.Minute, "blockdev", "--rereadpt", d.path)
	say(err)
}

type wait struct{ net.Conn }

func (w wait) Read(b []byte) (int, error) {
	w.SetReadDeadline(time.Now().Add(diskWait))
	return w.Conn.Read(b)
}

type store interface {
	io.ReaderAt
	io.WriterAt
	Sync() error
}

// fillDisk writes everything and reads it again. The beginning comes last, so
// that a card that was not finished does not look like one that works.
func fillDisk(f store, in io.Reader, size int64, forget func() error, written func()) error {
	const piece = 4 << 20
	bad := func(err error) error {
		log.Print("card: ", err)
		if errors.Is(err, syscall.ENOSPC) {
			return errors.New("the card is smaller than it says")
		}
		return errors.New("the card could not be written. It may be worn out or write protected")
	}
	first, buf := make([]byte, min(piece, size)), make([]byte, piece)
	if _, err := f.WriteAt(first, 0); err != nil {
		return bad(err)
	}
	if err := f.Sync(); err != nil {
		return bad(err)
	}
	if _, err := io.ReadFull(in, first); err != nil {
		return errors.New("it was stopped. The card is empty now")
	}
	sum := crc32.NewIEEE()
	sum.Write(first)
	for at := int64(len(first)); at < size; {
		b := buf[:min(piece, size-at)]
		if _, err := io.ReadFull(in, b); err != nil {
			return errors.New("it was stopped. The card is empty now")
		}
		sum.Write(b)
		if _, err := f.WriteAt(b, at); err != nil {
			return bad(err)
		}
		// Otherwise all of it waits in memory, which small computers lack.
		if at += int64(len(b)); at/piece%16 == 0 {
			if err := f.Sync(); err != nil {
				return bad(err)
			}
		}
	}
	if _, err := f.WriteAt(first, 0); err != nil {
		return bad(err)
	}
	if err := f.Sync(); err != nil {
		return bad(err)
	}
	if err := forget(); err != nil { // or it would only read its own memory
		return err
	}
	written()
	again := crc32.NewIEEE()
	if _, err := io.CopyBuffer(struct{ io.Writer }{again}, io.NewSectionReader(f, 0, size), buf); err != nil {
		return bad(err)
	}
	if again.Sum32() != sum.Sum32() {
		return errors.New("the card gives back something else than was written. It is broken or a fake. Use another one")
	}
	return nil
}
