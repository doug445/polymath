//go:build !windows

package main

import (
	"os"
	"syscall"
)

// restart becomes the new version, in the same terminal.
func restart(exe string, env string) error {
	return syscall.Exec(exe, append([]string{exe}, os.Args[1:]...), append(os.Environ(), env))
}

func hide(string) {}
