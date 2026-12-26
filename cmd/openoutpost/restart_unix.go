//go:build !windows

package main

import (
	"os"
	"syscall"

	"openoutpost/internal/self"
)

// startAgain replaces this process with the program now on disk.
func startAgain() error {
	program, err := self.Path()
	if err != nil {
		return err
	}
	name, args := self.Line(program, self.Args()...)
	return syscall.Exec(name, append([]string{name}, args...), os.Environ())
}
