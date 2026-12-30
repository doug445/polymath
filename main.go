// Polymath is a trivia game for up to eight over the internet. One player
// hosts; the others join with an invite link. See README.md.
package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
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
	a := &app{ctx: ctx, lan: lan, token: rand.Text(), relays: relays,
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
		open, err = a.join(args[1])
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
			if strings.Contains(open, "#") {
				open += "&" + who.Encode()
			} else {
				open += "#" + who.Encode()
			}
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
	return nil
}

// app is the local side: the start screen, and the table once we host.
type app struct {
	ctx   context.Context
	lan   bool
	token string
	me    *me
	lib   *library

	relays []relay
	site   string // the address of our own pages

	records *records

	mu       sync.Mutex
	table    *table // for a game on this computer, once there is one
	port     int
	hostURL  string  // the host's own address for it
	hosts    bool    // others can join
	lookout  *caller // knows which friends are hosting, for the start screen
	lookFor  int
	stopLook func()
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
			friends = append(friends, map[string]string{"id": friendID(f.Code), "name": f.Name})
		}
		writeJSON(w, map[string]any{"name": a.me.name(), "friends": friends, "sharing": a.me.sharing()})
	})
	mux.HandleFunc("GET /"+a.token+"/online", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.whoHosts(r.Context())) })
	// friendCode finds the friend that the page means.
	friendCode := func(r *http.Request) string {
		for _, f := range a.me.friends() {
			if friendID(f.Code) == r.FormValue("friend") {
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
	action("join", func(r *http.Request) (string, error) { return a.join(r.FormValue("link")) })
	action("find", func(r *http.Request) (string, error) {
		code := friendCode(r)
		if code == "" {
			return "", errors.New("that friend is no longer saved")
		}
		return a.join(permanentSite + "#" + code)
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
	if err := a.serve(mux); err != nil {
		return "", err
	}
	return a.site + "start.html#" + a.token, nil
}

func (a *app) serve(h http.Handler) error {
	port, err := listen("127.0.0.1:0", secure(h))
	a.site = fmt.Sprintf("http://127.0.0.1:%d/", port)
	return err
}

func friendID(code string) string { return hex.EncodeToString(derive(code, "friend")[:16]) }

// whoHosts asks all saved friends at once, and returns who answered.
func (a *app) whoHosts(ctx context.Context) map[string]string {
	friends := a.me.friends()
	a.mu.Lock()
	if a.lookout == nil || a.lookFor != len(friends) {
		if a.stopLook != nil {
			a.stopLook()
		}
		var codes []string
		for _, f := range friends {
			codes = append(codes, f.Code)
		}
		var look context.Context
		look, a.stopLook = context.WithCancel(a.ctx)
		a.lookout, a.lookFor = newCaller(look, a.relays, codes...), len(friends)
		go a.lookout.air.learn(moreRelays)
	}
	c := a.lookout
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	here := map[string]string{}
	for _, f := range friends {
		wg.Go(func() {
			if got, err := c.ask(ctx, f.Code, nil); err == nil {
				mu.Lock()
				defer mu.Unlock()
				here[friendID(f.Code)] = cmp.Or(got.Name, f.Name)
			}
		})
	}
	wg.Wait()
	return here
}

// leaveStart ends what only the start screen needs. It expects the lock.
func (a *app) leaveStart() {
	if a.stopLook != nil {
		a.stopLook()
	}
	a.lookout, a.stopLook = nil, nil
}

// join returns the page of a friend's game. With the permanent link, the page
// waits there until the friend hosts.
func (a *app) join(link string) (string, error) {
	code, _, ok := readLink(link)
	if !ok {
		link, err := checkInvite(link) // on the local network
		if err == nil {
			a.swapWith("", link)
		}
		return link, err
	}
	a.me.remember(friend{Code: code})
	a.mu.Lock()
	a.leaveStart()
	a.mu.Unlock()
	if a.site == "" {
		if err := a.serve(staticFiles()); err != nil {
			return "", err
		}
	}
	a.swapWith(code, "")
	return a.site + "#" + url.Values{"code": {code}}.Encode(), nil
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
	if strings.HasSuffix(u.Hostname(), ".trycloudflare.com") {
		return "", errors.New("that link was for one game of an older Polymath. Ask for the permanent link, or ask to join by name")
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
	a.leaveStart()
	if !a.hosts {
		a.table.game.setAlone(true)
	}
	return a.hostURL, nil
}

// host opens a table to friends and returns the host's own address for it.
func (a *app) host() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.openTable(); err != nil || a.hosts {
		return a.hostURL, err
	}
	a.hosts = true
	a.leaveStart()
	t := a.table
	t.game.setAlone(false)

	if a.lan {
		ip, err := lanIP()
		if err != nil {
			fmt.Println("No invite link:", err)
			t.game.setInvite("", err.Error())
			return a.hostURL, nil
		}
		link := fmt.Sprintf("http://%s:%d/?code=%s", ip, a.port, t.code)
		fmt.Println("Link for this game only:", link)
		t.game.setInvite(link, "")
		return a.hostURL, nil
	}
	link := permanentSite + "#" + t.code
	t.game.setPermanent(link)
	fmt.Println("Permanent link, for every game:", link)
	var first sync.Once
	late := time.AfterFunc(15*time.Second, func() { t.game.setOnline(false, true) })
	d := t.receive(a.ctx, a.relays, func(up int) {
		late.Stop()
		t.game.setOnline(up > 0, up == 0)
		if up > 0 {
			first.Do(func() { fmt.Println("Friends can join now.") })
		}
	})
	t.desk.Store(d)
	d.rename(t.me.name()) // it may have changed since
	go d.air.learn(moreRelays)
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
