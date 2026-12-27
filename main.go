// Polymath is a trivia game for two over the internet. One player hosts; the
// other joins with an invite link. See README.md.
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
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

const usage = `Polymath, a trivia game for two over the internet

  polymath               open the game: host or join from the window
  polymath host          host right away and print the invite link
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
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	if *showVersion {
		fmt.Println("polymath", version)
		return
	}
	if err := run(*lan, *noWindow, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "polymath:", err)
		os.Exit(1)
	}
}

func run(lan, noWindow bool, args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	lib, err := openLibrary(filepath.Join(configDir(), "questions"), filepath.Join(configDir(), "seen.json"))
	if err != nil {
		return err
	}
	a := &app{ctx: ctx, lan: lan, token: rand.Text(),
		lib:     lib,
		records: loadRecords(filepath.Join(configDir(), "records.json"))}

	var open string
	switch {
	case len(args) == 0:
		open, err = a.launcher()
	case len(args) == 1 && args[0] == "host":
		open, err = a.host()
	case len(args) == 2 && args[0] == "join":
		open, err = checkInvite(args[1])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		return err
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
	lib   *library

	records *records

	mu      sync.Mutex
	hostURL string
}

func (a *app) hosting() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hostURL != ""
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

// launcher serves the start screen, on this computer only. Its two actions sit
// behind a random path so that other local pages cannot trigger them.
func (a *app) launcher() (string, error) {
	mux := http.NewServeMux()
	mux.Handle("GET /", staticFiles())
	mux.HandleFunc("POST /"+a.token+"/host", func(w http.ResponseWriter, r *http.Request) {
		u, err := a.host()
		reply(w, u, err)
	})
	mux.HandleFunc("POST /"+a.token+"/join", func(w http.ResponseWriter, r *http.Request) {
		u, err := checkInvite(r.FormValue("link"))
		reply(w, u, err)
	})
	port, err := listen("127.0.0.1:0", secure(mux))
	return fmt.Sprintf("http://127.0.0.1:%d/start.html#%s", port, a.token), err
}

func reply(w http.ResponseWriter, u string, err error) {
	w.Header().Set("Content-Type", "application/json")
	m := map[string]string{"url": u}
	if err != nil {
		m = map[string]string{"error": err.Error()}
	}
	_ = json.NewEncoder(w).Encode(m)
}

// checkInvite accepts only something that looks like one of our invite links.
func checkInvite(s string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Query().Get("code") == "" {
		return "", fmt.Errorf("that is not an invite link; it should look like https://some-words.trycloudflare.com/?code=ABC123")
	}
	return u.String(), nil
}

// host starts a table and returns the host's own address for it. The invite
// follows when the tunnel is up.
func (a *app) host() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.hostURL != "" {
		return a.hostURL, nil
	}
	t := newTable(a.lib, a.records)
	t.game.write = func(o order) (string, []question, error) { return askClaude(a.ctx, o) }
	addr := "127.0.0.1:0"
	if a.lan {
		addr = ":0"
	}
	port, err := listen(addr, t.handler())
	if err != nil {
		return "", err
	}
	a.hostURL = fmt.Sprintf("http://127.0.0.1:%d/?code=%s&host=%s", port, t.code, t.hostKey)

	invite := func(base string, err error) {
		if err != nil {
			fmt.Println("No invite link:", err)
			t.game.setInvite("", err.Error())
			return
		}
		link := base + "/?code=" + t.code
		fmt.Println("Invite link: ", link)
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
		invite(openTunnel(a.ctx, port, progress, func() {
			invite("", fmt.Errorf("the tunnel stopped; quit and host again"))
		}))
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
