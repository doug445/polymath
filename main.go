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
	"strconv"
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
  polymath check FILE    check a file with your own questions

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
	if err := run(*lan, *noWindow || *inApp, *inApp, flag.Args()); err == errUpdated {
		os.Exit(exitUpdated)
	} else if err != nil {
		fmt.Fprintln(os.Stderr, "polymath:", err)
		os.Exit(1)
	}
}

func run(lan, noWindow, inApp bool, args []string) error {
	if len(args) > 1 && len(args) < 4 && args[0] == "check" {
		return checkFile(os.Stdout, args[1], strings.Join(args[2:], ""))
	}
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
	before := resumed()
	a := &app{ctx: ctx, lan: lan, headless: noWindow && !inApp, token: cmp.Or(before.token, rand.Text()), port0: before.port, relays: relays, more: moreRelays,
		me:      loadMe(filepath.Join(configDir(), "me.json")),
		lib:     lib,
		records: loadRecords(filepath.Join(configDir(), "records.json"))}

	var open string
	switch {
	case len(args) == 0:
		if !lan {
			a.up = newUpdater()
		}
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
	win := &window{}
	if before.token != "" && a.kept { // the page moves on by itself
		win = watchWindow(before.pid)
	} else if !noWindow {
		if win, err = openWindow(open); err != nil {
			fmt.Println("Could not open a window. Open the address above in a browser.")
		}
	}
	fmt.Println("Leave this running while you play. Press Ctrl+C to quit.")
	var updated <-chan struct{}
	if a.up != nil {
		updated = a.up.ready
	}
	select {
	case <-ctx.Done():
	case <-updated:
		stop()
		_ = a.server.Close()
		if inApp {
			return errUpdated
		}
		fmt.Println("Updated. Starting the new version.")
		_, port, _ := net.SplitHostPort(strings.Trim(strings.TrimPrefix(a.site, "http://"), "/"))
		n, _ := strconv.Atoi(port)
		return restart(a.up.program(), resume{n, a.token, int(win.pid.Load())}.String())
	case <-win.gone:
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
	ctx      context.Context
	lan      bool
	headless bool // no window of ours, so we cannot tell whether anybody looks
	token    string
	me       *me
	lib      *library

	relays []relay
	more   string // where to look for newer ones; tests have none, or they would meet each other
	site   string // the address of our own pages
	server *http.Server
	port0  int      // the one to use for them, if not 0
	kept   bool     // and we got it
	up     *updater // nil if this program cannot update itself

	records *records

	mu       sync.Mutex
	table    *table // for a game on this computer
	port     int
	hostURL  string  // the host's own address for it
	hosts    bool    // others can join
	desk     *desk   // where friends reach us
	out      *caller // and we them
	stopDesk func()
	start    bool      // the player is at the start screen
	atStart  time.Time // when it last gave a sign of life
	target   *meeting  // the friend we look for
	away     string    // the code of the friend whose game we are in
	letIn    time.Time // when we last let somebody in by name
	told     bool      // the link was printed, and mingle runs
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
	port, _ := serve(l, h)
	return port, nil
}

func serve(l net.Listener, h http.Handler) (int, *http.Server) {
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(l) }()
	return l.Addr().(*net.TCPAddr).Port, srv
}

// launcher serves the start screen, on this computer only. Its actions sit
// behind a random path so that other local pages cannot trigger them.
func (a *app) launcher() (string, error) {
	mux := http.NewServeMux()
	mux.Handle("GET /", staticFiles())
	mux.HandleFunc("GET /"+a.token+"/me", func(w http.ResponseWriter, r *http.Request) {
		a.home() // only the start screen asks this, when it loads
		friends := []map[string]string{}
		for _, f := range a.me.friends() {
			friends = append(friends, map[string]string{"id": friendID(f.Code), "name": f.Name})
		}
		writeJSON(w, map[string]any{"name": a.me.name(), "friends": friends, "sharing": a.me.sharing()})
	})
	mux.HandleFunc("GET /"+a.token+"/online", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.look(r.Context())) })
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
			err := a.checkName(r.FormValue("name"), r.FormValue("sure") != "")
			var u string
			if err == nil {
				a.setName(r.FormValue("name"))
				u, err = do(r)
			}
			m := map[string]string{"url": u}
			if err != nil {
				m = map[string]string{"error": err.Error()}
				if same, ok := err.(sameName); ok {
					m["same"] = string(same)
				}
			}
			writeJSON(w, m)
		})
	}
	action("host", func(*http.Request) (string, error) { return a.host() })
	action("solo", func(*http.Request) (string, error) { return a.solo() })
	action("join", func(r *http.Request) (string, error) { return a.join(r.FormValue("link")) })
	action("ask", func(r *http.Request) (string, error) {
		name := cleanName(r.FormValue("friend"), "")
		switch {
		case name == "":
			return "", errors.New("type your friend's name first")
		case strings.EqualFold(name, a.me.name()):
			return "", errors.New("that is your own name. Type your friend's name there")
		case a.lan:
			return "", errors.New("with -lan, paste your friend's link")
		}
		for _, f := range a.me.friends() {
			if strings.EqualFold(f.Name, name) {
				return a.play(f.Code, f.Name)
			}
		}
		return a.play("", name)
	})
	action("welcome", func(r *http.Request) (string, error) {
		u, err := a.host()
		if id := r.FormValue("id"); err == nil && id != "" {
			a.welcome(id, true)
		}
		return u, err
	})
	action("refuse", func(r *http.Request) (string, error) { a.welcome(r.FormValue("id"), false); return "", nil })
	action("find", func(r *http.Request) (string, error) {
		code := friendCode(r)
		if code == "" {
			return "", errors.New("that friend is no longer saved")
		}
		return a.join(permanentSite + "#" + code)
	})
	action("forget", func(r *http.Request) (string, error) { a.me.forget(friendCode(r)); return "", nil })
	action("mine", func(r *http.Request) (string, error) {
		if err := a.me.adopt(r.FormValue("link")); err != nil {
			return "", err
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.stopDesk != nil {
			a.stopDesk()
		}
		a.table, a.desk = nil, nil // they had the other code
		return "", a.front()
	})
	action("update", func(*http.Request) (string, error) {
		a.mu.Lock()
		t := a.table
		a.mu.Unlock()
		if t != nil {
			if _, guests, _ := t.game.company(); guests > 0 {
				return "", errors.New("friends are at your table. Update after the game")
			}
		}
		return "", a.up.start(a.ctx)
	})
	action("sharing", func(r *http.Request) (string, error) { a.me.setSharing(r.FormValue("on") == "1"); return "", nil })
	if err := a.serve(mux); err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.start, a.atStart = true, time.Now()
	if a.up != nil {
		go a.up.watch(a.ctx)
	}
	if err := a.front(); err != nil {
		return "", err
	}
	return a.site + "start.html#" + a.token, nil
}

func (a *app) serve(h http.Handler) error {
	var l net.Listener
	err := errors.New("no port asked for")
	for i := 0; a.port0 != 0 && err != nil && i < 20; i++ { // the old version may still hold it
		if l, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", a.port0)); err != nil {
			time.Sleep(100 * time.Millisecond)
		}
	}
	a.kept = err == nil
	if err != nil {
		if l, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return err
		}
	}
	var port int
	port, a.server = serve(l, secure(h))
	a.site = fmt.Sprintf("http://127.0.0.1:%d/", port)
	return nil
}

func friendID(code string) string { return hex.EncodeToString(derive(code, "friend")[:16]) }

// look is what the start screen shows about others: friends who are there, and
// whoever wants to play with us.
func (a *app) look(ctx context.Context) map[string]any {
	a.mu.Lock()
	a.atStart = time.Now()
	d := a.desk
	a.mu.Unlock()
	if d == nil {
		return map[string]any{"online": true, "version": version, "update": a.up.view()}
	}
	calls := d.waiting()
	online, offline := d.t.game.reach()
	return map[string]any{"friends": a.whoIsThere(ctx), "calls": calls, "online": online, "offline": offline, "version": version, "update": a.up.view()}
}

func (a *app) setName(s string) {
	a.me.setName(s)
	a.mu.Lock()
	d := a.desk
	a.mu.Unlock()
	if d != nil {
		d.rename(a.me.name())
	}
}

// join takes a link. A permanent one is the same as choosing that friend.
func (a *app) join(link string) (string, error) {
	code, name, ok := readLink(link)
	if !ok {
		link, err := checkInvite(link) // on the local network
		if err == nil {
			a.swapWith("", link)
		}
		return link, err
	}
	if a.lan {
		return "", errors.New("that link needs the internet: start Polymath without -lan")
	}
	u, err := a.play(code, "")
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.target != nil { // a link of their own moves them here from another computer
		a.target.own = name != "" && strings.EqualFold(name, a.me.name())
	}
	return u, err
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

// solo is a table without any way in for others. They can knock, though.
func (a *app) solo() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.openTable(); err != nil {
		return "", err
	}
	a.settle()
	a.start, a.away = false, ""
	if _, guests, _ := a.table.game.company(); guests == 0 {
		a.hosts = false
		a.table.game.setAlone(true)
	}
	return a.hostURL, nil
}

// host opens a table to friends and returns the host's own address for it.
func (a *app) host() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.front(); err != nil {
		return "", err
	}
	t := a.table
	a.start, a.away, a.hosts = false, "", true
	t.game.host(a.me.sharing())
	if a.told {
		return a.hostURL, nil
	}
	a.told = true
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
	fmt.Println("Permanent link, for every game:", permanentSite+"#"+t.code)
	go a.mingle()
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
