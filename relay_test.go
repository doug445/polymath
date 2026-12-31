package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// service is a message service on this computer. It can lose messages, and it
// can be down.
type service struct {
	url  string
	mu   sync.Mutex
	subs map[chan []byte]map[string]bool
	cut  map[chan []byte]func()
	down bool
	lose int // every so many-th message
	n    int
	saw  strings.Builder
}

func newService(t *testing.T) *service {
	s := &service{subs: map[chan []byte]map[string]bool{}, cut: map[chan []byte]func(){}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		down := s.down
		s.mu.Unlock()
		if down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"mqtt"}, InsecureSkipVerify: true})
		if err != nil {
			return
		}
		ws.SetReadLimit(1 << 21)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c := websocket.NetConn(ctx, ws, websocket.MessageBinary)
		out := make(chan []byte, 1000)
		s.mu.Lock()
		s.subs[out], s.cut[out] = map[string]bool{}, func() { cancel(); ws.CloseNow() }
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.subs, out)
			delete(s.cut, out)
			s.mu.Unlock()
		}()
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case p := <-out:
					_, _ = c.Write(p)
				}
			}
		}()
		for br := bufio.NewReader(c); ; {
			kind, b, err := readPacket(br)
			if err != nil {
				return
			}
			switch kind {
			case 0x10:
				out <- packet(0x20, []byte{0, 0})
			case 0xC0:
				out <- []byte{0xD0, 0}
			case 0x82:
				var codes []byte
				s.mu.Lock()
				if len(b) == 2 { // like the real ones
					s.mu.Unlock()
					return
				}
				for p := b[2:]; len(p) > 0; {
					n := int(binary.BigEndian.Uint16(p))
					s.subs[out][string(p[2:2+n])] = true
					p, codes = p[3+n:], append(codes, 0)
				}
				s.mu.Unlock()
				out <- packet(0x90, b[:2], codes)
			case 0x30:
				n := 2 + int(binary.BigEndian.Uint16(b))
				s.mu.Lock()
				s.saw.Write(b)
				if s.n++; s.lose == 0 || s.n%s.lose != 0 {
					for o, topics := range s.subs {
						if topics[string(b[2:n])] {
							select {
							case o <- packet(0x30, b):
							default:
							}
						}
					}
				}
				s.mu.Unlock()
			}
		}
	}))
	t.Cleanup(srv.Close)
	s.url = "ws" + strings.TrimPrefix(srv.URL, "http")
	return s
}

func (s *service) fail(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
	if down {
		for _, cut := range s.cut {
			cut()
		}
	}
}

// browser runs web/wire.js as a guest's page would.
type browser struct {
	t   *testing.T
	in  io.Writer
	mu  sync.Mutex
	got map[string]json.RawMessage
}

const page = `
const wire = require("./web/wire.js");
const tell = (what, v) => console.log(JSON.stringify([what, v]));
let s;
require("readline").createInterface({ input: process.stdin }).on("line", (l) => {
  const [what, ...a] = JSON.parse(l);
  if (what === "relays") wire.relays.splice(0, 9, ...a[0].map((url) => ({ url })));
  if (what === "connect") {
    s = wire.connect(a[0], { id: a[2] || "x", name: a[1], own: false });
    s.onmessage = (e) => tell("state", e.data);
    s.onclose = (e) => tell("closed", e.code);
    s.onwait = (on) => tell("waiting", on);
  }
  if (what === "act") s.send(JSON.stringify(a[0]));
  if (what === "leave") s.close();
  if (what === "ask") wire.ask(a[0], a[1], (n) => tell("number", n)).then((r) => tell("answer", r));
});
`

func newBrowser(t *testing.T, relays ...*service) *browser {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs Node to run the page's code")
	}
	if v, _ := exec.Command(node, "-p", "typeof WebSocket").Output(); strings.TrimSpace(string(v)) != "function" {
		t.Skip("needs a newer Node")
	}
	cmd := exec.Command(node, "-e", "globalThis.fetch = async () => ({});"+page)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	b := &browser{t: t, in: in, got: map[string]json.RawMessage{}}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var m []json.RawMessage
			var what string
			if json.Unmarshal(sc.Bytes(), &m) == nil && len(m) == 2 && json.Unmarshal(m[0], &what) == nil {
				b.mu.Lock()
				b.got[what] = m[1]
				b.mu.Unlock()
			}
		}
	}()
	var urls []string
	for _, r := range relays {
		urls = append(urls, r.url)
	}
	if urls != nil { // otherwise the real ones
		b.say("relays", urls)
	}
	return b
}

func (b *browser) say(what string, a ...any) {
	m, _ := json.Marshal(append([]any{what}, a...))
	fmt.Fprintf(b.in, "%s\n", m)
}

func (b *browser) last(what string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.got[what])
}

func (b *browser) state() (v view) {
	_ = json.Unmarshal([]byte(b.last("state")), &v)
	return
}

func within(t *testing.T, d time.Duration, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(d); !is(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never: ", what)
		}
	}
}

func listed(relays ...*service) (l []relay) {
	for _, r := range relays {
		l = append(l, relay{r.url, 1 << 20})
	}
	return
}

// A guest's page and the host play over services that lose messages, go down
// in the middle, and are replaced. Then the host's program starts again.
func TestPlayOverRelays(t *testing.T) {
	t.Parallel()
	one, two := newService(t), newService(t)
	one.lose, two.lose = 3, 4
	ctx, quit := context.WithCancel(context.Background())
	defer quit()
	host := loadMe("")
	host.setName("Ada")
	tb := newTable(open(t, ""), loadRecords(""), host)
	b := newBrowser(t, one, two)
	b.say("connect", tb.code, "Bob")
	within(t, 5*time.Second, "waiting for the host", func() bool { return b.last("waiting") == "true" })
	tb.receive(ctx, listed(one, two), nil, nil)
	within(t, 8*time.Second, "at the table", func() bool { return b.state().You == 1 && b.state().Players[1].Name == "Bob" })

	_, p := tb.game.join(true, "h", "Ada", false, func(any) {}, func() {})
	do := func(a action) { tb.game.act(0, p, a) }
	do(action{T: "config", Rounds: 8, Secs: 30})
	do(action{T: "start"})
	for round := 1; round <= 8; round++ {
		if round == 3 {
			one.fail(true) // for good
		}
		if round == 5 {
			two.fail(true)
			time.AfterFunc(300*time.Millisecond, func() { two.fail(false) })
		}
		within(t, 12*time.Second, fmt.Sprint("round ", round), func() bool { v := b.state(); return v.Round == round && v.Phase == phasePick })
		pick := action{T: "pick", Cat: round - 1}
		if b.state().Picker == 1 {
			b.say("act", pick)
		} else {
			do(pick)
		}
		within(t, 12*time.Second, "a question", func() bool { return b.state().Phase == phaseQuestion })
		if left := b.state().RemainMs; left < 10_000 || left > 30_000 {
			t.Fatal("the guest's clock says", left)
		}
		do(action{T: "answer", Round: round})
		b.say("act", action{T: "answer", Round: round, Choice: 1})
		within(t, 12*time.Second, "the answer", func() bool { v := b.state(); return v.Phase == phaseReveal && v.Players[1].Choice == 1 })
		do(action{T: "next", Round: round})
		b.say("act", action{T: "next", Round: round})
	}
	within(t, 12*time.Second, "the end", func() bool { return b.state().Phase == phaseOver })
	for _, s := range []*service{one, two} {
		s.mu.Lock()
		if saw := s.saw.String(); strings.Contains(saw, tb.code) || strings.Contains(saw, "Bob") {
			t.Error("the service can read along")
		}
		s.mu.Unlock()
	}

	// The host's program starts again. The page notices, and comes back.
	quit()
	again, stop := context.WithCancel(context.Background())
	defer stop()
	tb = newTable(open(t, ""), loadRecords(""), host)
	tb.receive(again, listed(two), nil, nil)
	within(t, 20*time.Second, "the connection ends", func() bool { return b.last("closed") == "1006" })
	b.say("connect", tb.code, "Bob")
	within(t, 8*time.Second, "back", func() bool { return b.state().Phase == phaseLobby && b.state().You == 1 })
	two.mu.Lock()
	two.lose = 0 // a goodbye is said only once; without it, they are gone after a while
	two.mu.Unlock()
	b.say("leave")
	within(t, 3*time.Second, "gone at once", func() bool { tb.game.mu.Lock(); defer tb.game.mu.Unlock(); return tb.game.seats[1] == nil })
}

func TestAskToJoin(t *testing.T) {
	t.Parallel()
	s := newService(t)
	host := loadMe("")
	host.setName("Ada  B")
	tb := newTable(open(t, ""), loadRecords(""), host)
	d := tb.receive(t.Context(), listed(s), nil, nil)
	var mu sync.Mutex
	var v view
	_, p := tb.game.join(true, "h", "Ada B", false, func(m any) { mu.Lock(); defer mu.Unlock(); v = m.(view) }, func() {})
	asks := func() []requestView { mu.Lock(); defer mu.Unlock(); return v.Requests }

	for _, yes := range []bool{false, true} {
		b := newBrowser(t, s)
		b.say("ask", " ada b ", "Bob")
		within(t, 8*time.Second, "a request", func() bool { return len(asks()) == 1 })
		r := asks()[0]
		if r.Name != "Bob" || `"`+r.Number+`"` != b.last("number") {
			t.Fatal(r, b.last("number"))
		}
		tb.game.act(0, p, action{T: "admit", ID: r.ID, On: yes})
		within(t, 8*time.Second, "an answer", func() bool { return b.last("answer") != "" })
		var a admission
		if _ = json.Unmarshal([]byte(b.last("answer")), &a); (a.Code == tb.code) != yes || a.Name != host.name() {
			t.Fatal(yes, a)
		}
		within(t, 8*time.Second, "no request", func() bool { return len(asks()) == 0 })
	}
	// Another name after the start.
	d.rename("Cy")
	b := newBrowser(t, s)
	b.say("ask", "CY", "Bob")
	within(t, 8*time.Second, "a request under the new name", func() bool { return len(asks()) == 1 })
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.Contains(s.saw.String(), tb.code) {
		t.Fatal("the code went out in the open")
	}
}

// The same over the internet, only when asked for: POLYMATH_ONLINE=1 go test
func TestOnline(t *testing.T) {
	if os.Getenv("POLYMATH_ONLINE") == "" {
		t.Skip("needs the internet")
	}
	host := loadMe("")
	host.setName("Test " + host.Code[:12])
	for _, r := range relays {
		up := make(chan int, 9)
		ctx, stop := context.WithCancel(t.Context())
		newCaller(ctx, []relay{r}, host.Code).air.change = func(n int) { up <- n }
		select {
		case <-up:
			t.Log("reached", r.URL)
		case <-time.After(15 * time.Second):
			t.Log("CANNOT REACH", r.URL) // the others have to do
		}
		stop()
	}
	tb := newTable(open(t, ""), loadRecords(""), host)
	fresh := newCaller(t.Context(), relays) // nobody is saved yet
	time.Sleep(3 * time.Second)
	fresh.air.mu.Lock()
	if fresh.air.up == 0 {
		t.Error("cannot connect before there is anybody to ask")
	}
	fresh.air.mu.Unlock()
	tb.receive(t.Context(), relays, nil, nil)
	within(t, 30*time.Second, "an answer to the new app", func() bool {
		got, err := fresh.ask(t.Context(), host.Code, query{})
		return err == nil && got.Name == host.name()
	})
	_, p := tb.game.join(true, "h", host.name(), false, func(any) {}, func() {})
	b := newBrowser(t)
	b.say("ask", host.name(), "Bob")
	var asks []requestView
	within(t, 30*time.Second, "a request", func() bool {
		tb.game.mu.Lock()
		defer tb.game.mu.Unlock()
		asks = tb.game.requests
		return len(asks) == 1
	})
	tb.game.act(0, p, action{T: "admit", ID: asks[0].ID, On: true})
	within(t, 30*time.Second, "an answer", func() bool { return strings.Contains(b.last("answer"), tb.code) })
	b.say("connect", tb.code, "Bob")
	within(t, 30*time.Second, "at the table", func() bool { return b.state().You == 1 })
	tb.game.act(0, p, action{T: "start"})
	within(t, 30*time.Second, "the game", func() bool { return b.state().Phase == phasePick })
}

// The apps find out who hosts, and swap questions the same way.
func TestAppsOverRelays(t *testing.T) {
	t.Parallel()
	s := newService(t)
	s.lose = 3
	host := loadMe("")
	host.setName("Ada")
	tb := newTable(home(t, t.TempDir()), loadRecords(""), host)
	if _, _, err := tb.game.lib.add("Jazz", made("Jazz", 0, 250)); err != nil {
		t.Fatal(err)
	}
	tb.receive(t.Context(), listed(s), nil, nil)
	away := loadMe("").Code
	p := newPersonWith(t, "Bob", home(t, t.TempDir()), s)
	a := p.app
	a.me.remember(friend{"", away})
	a.me.remember(friend{"", tb.code})
	within(t, 9*time.Second, "one friend hosting", func() bool {
		on := a.whoIsThere(t.Context())
		return len(on) == 1 && on[friendID(tb.code)] == presence{"Ada", whereOpen}
	})
	p.window(a.join(permanentSite + "#" + tb.code))
	within(t, 40*time.Second, "the questions", func() bool {
		g := a.game()
		g.mu.Lock()
		defer g.mu.Unlock()
		return count(a.lib, "Jazz") == 250
	})
	if f := a.me.friends(); f[0].Name != "Ada" {
		t.Fatal("the host's name was not kept:", f)
	}
}

// The website serves a copy of the game.
func TestWebsite(t *testing.T) {
	n := 0
	_ = fs.WalkDir(webFS, "web", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(path, "web/start.") {
			return err
		}
		n++
		ours, _ := webFS.ReadFile(path)
		theirs, err := os.ReadFile("docs/play" + strings.TrimPrefix(path, "web"))
		if err != nil || string(ours) != string(theirs) {
			t.Errorf("docs/play is out of date: run ./build.sh (%s)", path)
		}
		return nil
	})
	if n < 10 {
		t.Fatal(n)
	}
	var list []relay
	b, err := os.ReadFile("docs/relays.json")
	js, err2 := webFS.ReadFile("web/wire.js")
	if err != nil || err2 != nil || json.Unmarshal(b, &list) != nil {
		t.Fatal(err, err2)
	}
	for i, r := range relays {
		if list[i] != r || !strings.Contains(string(js), `"`+r.URL+`"`) {
			t.Error("the lists of services differ:", r.URL)
		}
	}
}
