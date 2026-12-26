package serial

import (
	"io"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	kernel      = syscall.NewLazyDLL("kernel32.dll")
	getState    = kernel.NewProc("GetCommState")
	setState    = kernel.NewProc("SetCommState")
	setTimeouts = kernel.NewProc("SetCommTimeouts")
)

// dcb is how Windows describes a serial port.
type dcb struct {
	Length, Baud, Flags        uint32
	reserved, XonLim, XoffLim  uint16
	ByteSize, Parity, StopBits byte
	chars                      [5]byte
	reserved1                  uint16
}

type port struct {
	f      *os.File
	closed atomic.Bool
}

// Open opens a port at one of the Speeds, and passes bytes on as they are.
func Open(name string, speed int) (io.ReadWriteCloser, error) {
	if !strings.HasPrefix(name, `\\.\`) {
		name = `\\.\` + name
	}
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	h := f.Fd()
	d := dcb{}
	d.Length = uint32(unsafe.Sizeof(d))
	ok, _, err := getState.Call(h, uintptr(unsafe.Pointer(&d)))
	if ok != 0 {
		d.Baud, d.ByteSize, d.Parity, d.StopBits = uint32(speed), 8, 0, 0
		d.Flags = 1 | 1<<4 | 1<<12 // binary, with DTR and RTS on
		ok, _, err = setState.Call(h, uintptr(unsafe.Pointer(&d)))
	}
	if ok != 0 {
		// Reads return soon even if there is nothing, so that writes get a turn.
		t := [5]uint32{0xffffffff, 0xffffffff, 50, 0, 2000}
		ok, _, err = setTimeouts.Call(h, uintptr(unsafe.Pointer(&t)))
	}
	if ok == 0 {
		f.Close()
		return nil, &os.PathError{Op: "set up", Path: name, Err: err}
	}
	return &port{f: f}, nil
}

func (p *port) Read(b []byte) (int, error) {
	for {
		n, err := p.f.Read(b)
		if n > 0 || err != nil && err != io.EOF || p.closed.Load() {
			return n, err
		}
	}
}

func (p *port) Write(b []byte) (int, error) { return p.f.Write(b) }
func (p *port) Close() error                { p.closed.Store(true); return p.f.Close() }

func Ports() []string { return nil }
