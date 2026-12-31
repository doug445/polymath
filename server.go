package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

//go:embed web
var webFS embed.FS

// table is one hosted game plus the two secrets that guard it. The code is in
// the invite; the host key never leaves the host's computer.
type table struct {
	game    *game
	me      *me
	code    string
	old     []string // codes that this player had on other computers
	hostKey string
	desk    atomic.Pointer[desk] // for guests from the internet
	arrive  func()               // called when the host's window connects; may be nil

	// pingEvery is how often a connection is checked, and how long it has to answer.
	pingEvery time.Duration
}

func newTable(l *library, r *records, m *me) *table {
	g := newGame(l, r)
	g.sharing, g.share = m.sharing(), m.setSharing
	g.sending, g.send = m.sending(), m.setSending
	g.browse = browse
	return &table{game: g, me: m, code: m.Code, old: m.Old, hostKey: rand.Text(), pingEvery: 8 * time.Second}
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// accepts checks the code of a guest.
func (t *table) accepts(code string) bool {
	return same(code, t.code) || slices.ContainsFunc(t.old, func(o string) bool { return same(code, o) })
}

func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' wss: "+siteOrigin+"; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

func staticFiles() http.Handler {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	// Windows may not know this type.
	if err := mime.AddExtensionType(".ogg", "audio/ogg"); err != nil {
		panic(err)
	}
	files := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/music/") {
			w.Header().Set("Cache-Control", "max-age=86400") // spare the host's upload
		}
		files.ServeHTTP(w, r)
	})
}

// handler is for this computer, and for the local network with -lan. Guests
// from the internet come to the desk instead.
func (t *table) handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", staticFiles())
	mux.HandleFunc("GET /ws", t.socket)
	mux.HandleFunc("POST /swap", t.swapHandler)
	return secure(mux)
}

func (t *table) socket(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !t.accepts(q.Get("code")) {
		http.Error(w, "wrong code", http.StatusForbidden)
		return
	}
	host := q.Get("host") != ""
	if host && !same(q.Get("host"), t.hostKey) {
		http.Error(w, "wrong host key", http.StatusForbidden)
		return
	}
	if host {
		t.me.setName(q.Get("name"))
		if d := t.desk.Load(); d != nil {
			d.rename(t.me.name())
		}
		if t.arrive != nil {
			t.arrive()
		}
	}
	// Accept also refuses pages from other origins.
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1024)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// The game calls send while holding its lock, so it must never block. A
	// client too slow to drain 32 messages is dropped, and reconnects.
	out := make(chan any, 32)
	send := func(m any) {
		select {
		case out <- m:
		default:
			cancel()
		}
	}
	kick := func() {
		go func() {
			_ = c.Close(4001, "opened in another window")
			cancel()
		}()
	}
	seat, p := t.game.join(host, q.Get("id"), q.Get("name"), q.Get("own") != "", send, kick)
	switch seat {
	case tableFull:
		_ = c.Close(4002, "table is full")
		return
	case hostBusy:
		_ = c.Close(4003, "the host is playing alone")
		return
	}
	defer t.game.leave(seat, p)

	go func() {
		defer cancel()
		ping := time.NewTicker(t.pingEvery)
		defer ping.Stop()
		for {
			var step func(context.Context) error
			select {
			case <-ctx.Done():
				return
			case m := <-out:
				step = func(ctx context.Context) error { return wsjson.Write(ctx, c, m) }
			case <-ping.C:
				step = c.Ping
			}
			// The time limit is for the step alone, not for the wait before it.
			sctx, done := context.WithTimeout(ctx, t.pingEvery)
			err := step(sctx)
			done()
			if err != nil {
				return
			}
		}
	}()

	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		var a action
		if json.Unmarshal(b, &a) == nil {
			t.game.act(seat, p, a)
		}
	}
}
