package serial

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

// A pseudo-terminal keeps the settings of a serial port, so they can be checked
// without one.
func TestOpen(t *testing.T) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no pseudo-terminals here: ", err)
	}
	defer m.Close()
	var n, unlock int32
	for req, p := range map[uintptr]*int32{syscall.TIOCGPTN: &n, syscall.TIOCSPTLCK: &unlock} {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, m.Fd(), req, uintptr(unsafe.Pointer(p))); e != 0 {
			t.Skip("no pseudo-terminals here: ", e)
		}
	}
	name := fmt.Sprint("/dev/pts/", n)
	for speed, flag := range speeds {
		f, err := Open(name, speed)
		if err != nil {
			t.Fatal(speed, err)
		}
		var got syscall.Termios
		syscall.Syscall(syscall.SYS_IOCTL, f.(*os.File).Fd(), getTermios, uintptr(unsafe.Pointer(&got)))
		if got.Cflag != flag|syscall.CS8|syscall.CREAD|syscall.CLOCAL || got.Lflag != 0 || got.Oflag != 0 {
			t.Errorf("%d: flags %#x", speed, got.Cflag)
		}
		f.Close()
	}
	f, err := Open(name, 9600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sent := "\x00\x03\x04\r\n\x11\x13\xc0\xff" // what a terminal would change
	m.WriteString(sent)
	b := make([]byte, 50)
	if k, err := f.Read(b); err != nil || string(b[:k]) != sent {
		t.Errorf("%q %v", b[:k], err)
	}
	if _, err := Open(name, 1234); err == nil {
		t.Error("took a speed that does not exist")
	}
}
