//go:build !linux

package main

import (
	"context"
	"syscall"
)

// linkPastTunnel works only on Linux.
func linkPastTunnel(context.Context, string) string { return "" }

func bindTo(string) func(network, addr string, c syscall.RawConn) error { return nil }
