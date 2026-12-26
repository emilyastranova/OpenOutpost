package serial

import "syscall"

const getTermios, setTermios = syscall.TIOCGETA, syscall.TIOCSETA

var portNames = []string{"/dev/cu.usb*", "/dev/cu.SLAB*", "/dev/cu.wchusb*"}

var speeds = map[int]uint64{1200: syscall.B1200, 2400: syscall.B2400, 4800: syscall.B4800, 9600: syscall.B9600, 19200: syscall.B19200, 38400: syscall.B38400, 57600: syscall.B57600, 115200: syscall.B115200}

func setSpeed(t *syscall.Termios, n int) { t.Ispeed, t.Ospeed = speeds[n], speeds[n] }
