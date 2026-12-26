package main

import (
	"os"
	"os/exec"

	"openoutpost/internal/self"
)

// startAgain starts the program now on disk and lets this process end.
func startAgain() error {
	program, err := self.Path()
	if err != nil {
		return err
	}
	c := exec.Command(program, self.Args()...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Start()
}
