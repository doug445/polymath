// Polymath is a trivia game for up to eight over the internet. One player
// hosts; the others join with an invite link. See README.md.
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

var version = "dev"

const usage = `Polymath, a trivia game for up to eight over the internet

  polymath               open the game: host or join from the window
  polymath host          host right away and print the invite link
  polymath solo          play alone
  polymath join LINK     join right away

Options (before the command):
  -lan          invite over the local network instead of the internet
  -no-window    do not open a window, only print the addresses
  -version      print the version
`

func configDir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	d = filepath.Join(d, "polymath")
	_ = os.MkdirAll(d, 0o700)
	return d
}

func main() {
	lan := flag.Bool("lan", false, "")
	noWindow := flag.Bool("no-window", false, "")
	showVersion := flag.Bool("version", false, "")
	inApp := flag.Bool("app", false, "") // the Mac app shows the window; we quit when it does
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	if *showVersion {
		fmt.Println("polymath", version)
		return
	}
	if err := run(*lan, *noWindow || *inApp, *inApp, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "polymath:", err)
		os.Exit(1)
	}
}

func run(lan, noWindow, inApp bool, args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if inApp {
		go func() { // ends however the app ends, even if it crashes
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}

	lib, err := openLibrary(filepath.Join(configDir(), "questions"), filepath.Join(configDir(), "seen.json"))
	if err != nil {
		return err
	}
	a := &app{ctx: ctx, lan: lan, token: rand.Text(),
		me:      loadMe(filepath.Join(configDir(), "me.json")),
		lib:     lib,
		records: loadRecords(filepath.Join(configDir(), "records.json"))}

	var open string
	switch {
	case len(args) == 0:
		open, err = a.launcher()
	case len(args) == 1 && args[0] == "host":
		open, err = a.host()
	case len(args) == 1 && args[0] == "solo":
		open, err = a.solo()
	case len(args) == 2 && args[0] == "join":
		open, err = a.join(ctx, args[1])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		return err
	}
	if len(args) > 0 {
		who := url.Values{}
		if _, name, _ := readLink(args[len(args)-1]); name != "" { // a player's own link
			who.Set("name", name)
			who.Set("own", "1")
		} else if name := a.me.name(); name != "" {
			who.Set("name", name)
		}
		if len(who) > 0 {
			open += "#" + who.Encode()
		}
	}

	fmt.Println("Polymath", version)
	fmt.Println("Your window:", open)
	var gone <-chan struct{}
	if !noWindow {
		if gone, err = openWindow(open); err != nil {
			fmt.Println("Could not open a window. Open the address above in a browser.")
		}
	}
	fmt.Println("Leave this running while you play. Press Ctrl+C to quit.")
	select {
	case <-ctx.Done():
	case <-gone:
		if a.hosting() {
			fmt.Println("Window closed, but the game is still on. Reopen it at the address above,")
			fmt.Println("or press Ctrl+C to end the game.")
			<-ctx.Done()
		}
	}
	stop()
	time.Sleep(200 * time.Millisecond) // let cloudflared go first
	return nil
}

// app is the local side: the start screen, and the table once we host.
type app struct {
	ctx   context.Context
	lan   bool
	token string
	me    *me
	lib   *library

	records *records

	mu       sync.Mutex
	table    *table // for a game on this computer, once there is one
	port     int
	hostURL  string // the host's own address for it
	hosts    bool   // others can join
	stopSwap context.CancelFunc
}

func (a *app) hosting() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hosts
}

func listen(addr string, h http.Handler) (int, error) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return 0, err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(l) }()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// launcher serves the start screen, on this computer only. Its actions sit
// behind a random path so that other local pages cannot trigger them.
func (a *app) launcher() (string, error) {
	mux := http.NewServeMux()
	mux.Handle("GET /", staticFiles())
	mux.HandleFunc("GET /"+a.token+"/me", func(w http.ResponseWriter, r *http.Request) {
		friends := []map[string]string{}
		for _, f := range a.me.friends() {
			friends = append(friends, map[string]string{"id": mailbox(f.Code), "name": f.Name})
		}
		writeJSON(w, map[string]any{"name": a.me.name(), "friends": friends, "sharing": a.me.sharing()})
	})
	// friendCode finds the friend that the page names by mailbox.
	friendCode := func(r *http.Request) string {
		for _, f := range a.me.friends() {
			if mailbox(f.Code) == r.FormValue("friend") {
				return f.Code
			}
		}
		return ""
	}
	action := func(what string, do func(r *http.Request) (string, error)) {
		mux.HandleFunc("POST /"+a.token+"/"+what, func(w http.ResponseWriter, r *http.Request) {
			a.me.setName(r.FormValue("name"))
			u, err := do(r)
			m := map[string]string{"url": u}
			if err != nil {
				m = map[string]string{"error": err.Error()}
			}
			writeJSON(w, m)
		})
	}
	action("host", func(*http.Request) (string, error) { return a.host() })
	action("solo", func(*http.Request) (string, error) { return a.solo() })
	action("join", func(r *http.Request) (string, error) { return a.join(r.Context(), r.FormValue("link")) })
	action("find", func(r *http.Request) (string, error) {
		code := friendCode(r)
		return a.join(r.Context(), permanentSite+"#"+code)
	})
	action("forget", func(r *http.Request) (string, error) { a.me.forget(friendCode(r)); return "", nil })
	action("mine", func(r *http.Request) (string, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.table != nil {
			return "", errors.New("quit Polymath and start it again first, because a game is already open")
		}
		return "", a.me.adopt(r.FormValue("link"))
	})
	action("sharing", func(r *http.Request) (string, error) { a.me.setSharing(r.FormValue("on") == "1"); return "", nil })
	port, err := listen("127.0.0.1:0", secure(mux))
	return fmt.Sprintf("http://127.0.0.1:%d/start.html#%s", port, a.token), err
}

// join takes either kind of link. With the permanent one it waits until the
// host has a game up.
func (a *app) join(ctx context.Context, link string) (string, error) {
	link, err := a.locate(ctx, link)
	if err == nil {
		a.swapWith(link)
	}
	return link, err
}

func (a *app) locate(ctx context.Context, link string) (string, error) {
	if code, _, ok := readLink(link); ok {
		fmt.Println("Looking for the game. If your friend is not hosting yet, this waits.")
		a.me.remember(friend{Code: code}) // even if nobody hosts right now
		return a.me.find(ctx, relay, code, 8*time.Second)
	}
	return a.me.accept(ctx, link)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// checkInvite accepts only something that looks like one of our invite links.
func checkInvite(s string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Query().Get("code") == "" {
		return "", fmt.Errorf("that is not an invite link; it should start with %s#", permanentSite)
	}
	return u.String(), nil
}

// openTable starts a table, unless there is one. It expects the lock.
func (a *app) openTable() error {
	if a.table != nil {
		return nil
	}
	t := newTable(a.lib, a.records, a.me)
	if a.lan {
		t.code, t.old = rand.Text(), nil // plain HTTP, so not the lasting code
	}
	t.game.write = func(o order) (string, []question, error) { return askClaude(a.ctx, o) }
	addr := "127.0.0.1:0"
	if a.lan {
		addr = ":0"
	}
	port, err := listen(addr, t.handler())
	if err != nil {
		return err
	}
	a.table, a.port = t, port
	a.hostURL = fmt.Sprintf("http://127.0.0.1:%d/?code=%s&host=%s", port, t.code, t.hostKey)
	return nil
}

// solo is a table without any way in for others.
func (a *app) solo() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.openTable(); err != nil {
		return "", err
	}
	if !a.hosts {
		a.table.game.setAlone(true)
	}
	return a.hostURL, nil
}

// host opens a table to friends and returns the host's own address for it.
// The invite follows when the tunnel is up.
func (a *app) host() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.openTable(); err != nil || a.hosts {
		return a.hostURL, err
	}
	a.hosts = true
	t, port := a.table, a.port
	t.game.setAlone(false)

	invite := func(base string, err error) {
		if err != nil {
			fmt.Println("No invite link:", err)
			t.game.setInvite("", err.Error())
			return
		}
		link := base + "/?code=" + t.code
		fmt.Println("Link for this game only:", link)
		t.game.setInvite(link, "")
	}
	if a.lan {
		ip, err := lanIP()
		invite(fmt.Sprintf("http://%s:%d", ip, port), err)
		return a.hostURL, nil
	}
	go func() {
		progress := func(s string) {
			fmt.Println(s)
			t.game.setProgress(s)
		}
		base, err := openTunnel(a.ctx, port, progress, func() {
			invite("", fmt.Errorf("the tunnel stopped; quit and host again"))
		})
		if err != nil {
			invite("", err)
			return
		}
		for _, code := range t.old {
			go keepAnnouncing(a.ctx, relay, code, base, func(bool) {})
		}
		var once sync.Once
		keepAnnouncing(a.ctx, relay, t.code, base, func(ok bool) {
			if ok {
				t.game.setPermanent(permanentSite + "#" + t.code)
			}
			once.Do(func() {
				if ok {
					fmt.Println("Permanent link, for every game:", permanentSite+"#"+t.code)
				}
				invite(base, nil)
			})
		})
	}()
	return a.hostURL, nil
}

// lanIP is the address this computer uses towards the network. Nothing is sent.
func lanIP() (string, error) {
	c, err := net.Dial("udp", "192.0.2.1:9")
	if err != nil {
		return "", fmt.Errorf("this computer is not on a network")
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String(), nil
}
