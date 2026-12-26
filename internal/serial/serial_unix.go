//go:build linux || darwin

// Package serial opens serial ports without any library.
package serial

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// Open opens a port at one of the Speeds, and passes bytes on as they are.
func Open(name string, speed int) (io.ReadWriteCloser, error) {
	if speeds[speed] == 0 {
		return nil, errors.New("this port cannot run at that speed")
	}
	f, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	c, err := f.SyscallConn()
	if err == nil {
		var failed syscall.Errno
		err = c.Control(func(fd uintptr) {
			var t syscall.Termios
			if _, _, failed = syscall.Syscall(syscall.SYS_IOCTL, fd, getTermios, uintptr(unsafe.Pointer(&t))); failed != 0 {
				return
			}
			t.Iflag, t.Oflag, t.Lflag = 0, 0, 0
			t.Cflag = syscall.CS8 | syscall.CREAD | syscall.CLOCAL
			t.Cc[syscall.VMIN], t.Cc[syscall.VTIME] = 1, 0
			setSpeed(&t, speed)
			_, _, failed = syscall.Syscall(syscall.SYS_IOCTL, fd, setTermios, uintptr(unsafe.Pointer(&t)))
		})
		if err == nil && failed != 0 {
			err = &os.PathError{Op: "set up", Path: name, Err: failed}
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Ports lists what may be a device on USB.
func Ports() (out []string) {
	for _, p := range portNames {
		l, _ := filepath.Glob(p)
		if out = append(out, l...); len(l) > 0 && p == portNames[0] {
			break // names that stay the same after a restart
		}
	}
	return
}
