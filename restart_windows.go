package main

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// restart runs the new version in the same console, and waits for it: otherwise
// a command prompt would take the console back.
func restart(exe string, env string) error {
	signal.Ignore(os.Interrupt) // Ctrl+C reaches the new one too
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Env = append(os.Environ(), env)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); cmd.ProcessState == nil {
		return err
	}
	os.Exit(cmd.ProcessState.ExitCode())
	return nil
}

// hide keeps a folder that is gone soon out of sight.
func hide(dir string) {
	if p, err := syscall.UTF16PtrFromString(dir); err == nil {
		_ = syscall.SetFileAttributes(p, syscall.FILE_ATTRIBUTE_HIDDEN)
	}
}
