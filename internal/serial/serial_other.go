//go:build !linux && !darwin && !windows

package serial

import (
	"errors"
	"io"
)

func Open(string, int) (io.ReadWriteCloser, error) {
	return nil, errors.New("serial ports do not work on this system. Use a network address")
}

func Ports() []string { return nil }
