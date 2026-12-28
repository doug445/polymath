package main

import (
	"context"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

// linkPastTunnel names the network link to use instead of the tunnel that
// leads to addr. It is "" if no tunnel does, or if there is no other way.
func linkPastTunnel(ctx context.Context, addr string) string {
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.DialContext(ctx, "udp", addr) // sends nothing, but picks the route
	if err != nil {
		return ""
	}
	defer c.Close()
	local, ok := c.LocalAddr().(*net.UDPAddr)
	if !ok {
		return ""
	}
	links, err := net.Interfaces()
	if err != nil {
		return ""
	}
	tunnel := map[string]bool{}
	through := ""
	for _, l := range links {
		tunnel[l.Name] = l.Flags&net.FlagPointToPoint != 0
		addrs, _ := l.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(local.IP) {
				through = l.Name
			}
		}
	}
	if !tunnel[through] {
		return ""
	}
	routes, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	for _, name := range defaultLinks(string(routes)) {
		if isTunnel, known := tunnel[name]; known && !isTunnel {
			return name
		}
	}
	return ""
}

// defaultLinks reads the links that have a default route from /proc/net/route.
// The columns are Iface Destination Gateway Flags RefCnt Use Metric Mask.
func defaultLinks(routes string) []string {
	var names []string
	for line := range strings.Lines(routes) {
		if f := strings.Fields(line); len(f) > 7 && f[1] == "00000000" && f[7] == "00000000" {
			names = append(names, f[0])
		}
	}
	return names
}

// bindTo keeps a connection on one link, whatever the routes say.
func bindTo(link string) func(network, addr string, c syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) error {
		var err error
		if e := c.Control(func(fd uintptr) {
			err = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, link)
		}); e != nil {
			return e
		}
		return err
	}
}
