package serial

import (
	"io"
	"net"
	"strings"
	"time"
)

// Speeds are the usual ones, in bits a second.
var Speeds = []int{1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200}

// Dial opens a serial port, or something on the network that behaves like one.
// The latter is a name or number with an optional port.
func Dial(addr string, speed int, port string) (io.ReadWriteCloser, error) {
	if IsPort(addr) {
		return Open(addr, speed)
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(strings.Trim(addr, "[]"), port)
	}
	return net.DialTimeout("tcp", addr, 10*time.Second)
}

// IsPort tells a serial port from an address on the network.
func IsPort(addr string) bool {
	return strings.ContainsAny(addr, `/\`) || len(addr) > 3 && len(addr) < 7 && strings.EqualFold(addr[:3], "com") && addr[3] >= '0' && addr[3] <= '9'
}
