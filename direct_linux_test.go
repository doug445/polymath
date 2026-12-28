package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestDefaultLinks(t *testing.T) {
	const routes = `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
tun0	00000000	00000000	0001	0	0	50	00000080	0	0	0
wlan0	00000000	FE01A8C0	0003	0	0	600	00000000	0	0	0
wlan0	0001A8C0	00000000	0001	0	0	600	00FFFFFF	0	0	0
`
	if got := defaultLinks(routes); !slices.Equal(got, []string{"wlan0"}) {
		t.Fatal(got)
	}
}

func TestDirectClientWithoutTunnel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	if link := linkPastTunnel(context.Background(), srv.Listener.Addr().String()); link != "" {
		t.Fatalf("this computer is not behind a tunnel, but got %q", link)
	}
	r, err := directClient().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
}
