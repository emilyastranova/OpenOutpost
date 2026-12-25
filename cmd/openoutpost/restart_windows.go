package main

import (
	"os"
	"os/exec"
)

// startAgain starts the program now on disk and lets this process end.
func startAgain() error {
	if programErr != nil {
		return programErr
	}
	c := exec.Command(program, os.Args[1:]...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Start()
}
