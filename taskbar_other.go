//go:build !windows

package main

// ownWindow is needed only on Windows.
func ownWindow(int) {}
