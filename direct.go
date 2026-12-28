package main

import (
	"context"
	"net"
	"net/http"
	"time"
)

// directClient sends requests around a VPN tunnel where it can. Writing
// questions keeps one connection open for minutes, and a tunnel that
// reconnects in that time cuts it off.
func directClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = dialDirect
	return &http.Client{Transport: t}
}

// dialDirect connects past the tunnel, if there is one. Some VPNs block that,
// and then the connection goes through the tunnel as usual.
func dialDirect(ctx context.Context, network, addr string) (net.Conn, error) {
	if link := linkPastTunnel(ctx, addr); link != "" {
		d := net.Dialer{Timeout: 3 * time.Second, Control: bindTo(link)}
		if c, err := d.DialContext(ctx, network, addr); err == nil {
			return c, nil
		}
	}
	d := net.Dialer{Timeout: 30 * time.Second}
	return d.DialContext(ctx, network, addr)
}
