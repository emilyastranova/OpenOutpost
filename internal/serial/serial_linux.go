package serial

import "syscall"

const getTermios, setTermios = syscall.TCGETS, syscall.TCSETS

var portNames = []string{"/dev/serial/by-id/*", "/dev/ttyACM*", "/dev/ttyUSB*"}

var speeds = map[int]uint32{1200: syscall.B1200, 2400: syscall.B2400, 4800: syscall.B4800, 9600: syscall.B9600, 19200: syscall.B19200, 38400: syscall.B38400, 57600: syscall.B57600, 115200: syscall.B115200}

// The speed is part of the flags. The separate fields for it are only for
// unusual speeds, and MIPS has none.
func setSpeed(t *syscall.Termios, n int) { t.Cflag |= speeds[n] }
