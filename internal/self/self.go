// Package self finds the running program and what it was started with.
//
// Newer versions of Android do not let an app run a program from its own
// folder. Termux gets around that by having the system's linker load it, as in
// "/system/bin/linker64 /path/to/openoutpost -http :8080". The program then
// sees its own path as the first argument, and the linker as the program.
package self

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
)

var path, linker, args, problem = find()

func find() (string, string, []string, error) {
	exe, err := os.Executable()
	p, l, a := split(exe, os.Args)
	return p, l, a, err
}

func split(exe string, argv []string) (path, linker string, args []string) {
	if len(argv) > 0 {
		args = argv[1:]
	}
	if b := filepath.Base(exe); (b == "linker64" || b == "linker") && len(args) > 0 && filepath.IsAbs(args[0]) {
		return args[0], exe, args[1:]
	}
	return exe, "", args
}

// Path is where the program was when it started, as an update renames it.
func Path() (string, error) { return path, problem }

// Args are the arguments after the name of the program.
func Args() []string { return args }

// Line is what starts a program in the way this one was started.
func Line(program string, args ...string) (string, []string) {
	if linker != "" {
		return linker, append([]string{program}, args...)
	}
	return program, args
}

// Command is like exec.CommandContext, for copies of this program.
func Command(ctx context.Context, program string, args ...string) *exec.Cmd {
	name, args := Line(program, args...)
	return exec.CommandContext(ctx, name, args...)
}
