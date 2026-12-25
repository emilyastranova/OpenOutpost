//go:build !windows

package main

import (
	"os"
	"syscall"
)

// startAgain replaces this process with the program now on disk.
func startAgain() error {
	if programErr != nil {
		return programErr
	}
	return syscall.Exec(program, append([]string{program}, os.Args[1:]...), os.Environ())
}
