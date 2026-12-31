package main

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// person is a player with the whole app, except that nobody draws its window.
type person struct {
	*app
	t    *testing.T
	name string
}

func newPerson(t *testing.T, name string, relays ...*service) *person {
	return newPersonWith(t, name, open(t, ""), relays...)
}

func newPersonWith(t *testing.T, name string, lib *library, relays ...*service) *person {
	a := &app{ctx: t.Context(), token: "x", relays: listed(relays...), me: loadMe(""), lib: lib, records: loadRecords("")}
	p := &person{a, t, name}
	if _, err := a.launcher(); err != nil {
		t.Fatal(err)
	}
	a.setName(name)
	go func() { // the start screen gives a sign of life
		for t.Context().Err() == nil {
			a.mu.Lock()
			if a.start {
				a.atStart = time.Now()
			}
			a.mu.Unlock()
			time.Sleep(200 * time.Millisecond)
		}
	}()
	return p
}

// window opens the page of our own game, like a browser would after a click.
func (p *person) window(_ string, err error) {
	if err != nil {
		p.t.Error(p.name, err)
		return
	}
	g := p.game()
	p.arrive()
	var seat int
	var me *player
	moved := false
	ready := make(chan bool)
	seat, me = g.join(true, "h", p.name, false, func(m any) {
		if v := m.(view); v.Go != "" && !moved {
			moved = true
			go func() { <-ready; g.leave(seat, me) }()
		}
	}, func() {})
	close(ready)
}

func (p *person) at() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.away
}

func (p *person) sees(name string) *requestView {
	for _, r := range p.desk.waiting() {
		if r.Name == name {
			return &r
		}
	}
	return nil
}

// together says whether exactly one of the two is in the other's game.
func together(a, b *person) bool {
	x, y := a.at() == b.me.code(), b.at() == a.me.code()
	return x != y
}

func meets(t *testing.T, d time.Duration, a, b *person) {
	t.Helper()
	within(t, d, "together", func() bool { return together(a, b) })
	time.Sleep(3 * time.Second) // and it stays that way
	if !together(a, b) {
		t.Fatal("they went past each other")
	}
	guest, host := a, b
	if b.at() != "" {
		guest, host = b, a
	}
	if !host.lets() {
		w, _ := host.where()
		t.Fatal("no way in:", w)
	}
	_ = guest
}

func friends(a, b *person) {
	a.me.remember(friend{b.name, b.me.code()})
	b.me.remember(friend{a.name, a.me.code()})
}

// Both click on each other's name, one after the other or at the same moment.
func TestBothPlay(t *testing.T) {
	for i := range 12 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			s, z := newService(t), newService(t)
			s.lose, z.lose = 3, 4
			a, b := newPerson(t, "Ada", s, z), newPerson(t, "Bob", s, z)
			friends(a, b)
			a.window(a.play(b.me.code(), ""))
			if i%3 != 0 {
				time.Sleep(time.Duration(rand.IntN(4000)) * time.Millisecond)
			}
			b.window(b.play(a.me.code(), ""))
			meets(t, 25*time.Second, a, b)
		})
	}
}

// The other one is at the start screen, and is told.
func TestCallAtStart(t *testing.T) {
	t.Parallel()
	s := newService(t)
	a, b := newPerson(t, "Ada", s), newPerson(t, "Bob", s)
	a.me.remember(friend{"Bob", b.me.code()}) // Bob does not know Ada yet
	a.window(a.play(b.me.code(), ""))
	within(t, 9*time.Second, "Bob is told", func() bool { r := b.sees("Ada"); return r != nil && r.Number == "" })
	within(t, 9*time.Second, "Ada is told", func() bool {
		g := a.game()
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.meet != nil && g.meet.Where == whereIdle && g.meet.Name == "Bob"
	})
	b.window(b.host()) // what the button does
	within(t, 12*time.Second, "Ada comes", func() bool { return a.at() == b.me.code() })
	meets(t, time.Second, a, b)
}

// Both chose to host, which is the wrong thing to do for two.
func TestBothHost(t *testing.T) {
	t.Parallel()
	s := newService(t)
	a, b := newPerson(t, "Ada", s), newPerson(t, "Bob", s)
	friends(a, b)
	a.window(a.host())
	b.window(b.host())
	near := func(p *person) []nearView { g := p.game(); g.mu.Lock(); defer g.mu.Unlock(); return g.near }
	within(t, 15*time.Second, "they see each other", func() bool { return len(near(a)) == 1 && len(near(b)) == 1 })
	a.hop(near(a)[0].ID)
	meets(t, 9*time.Second, a, b)

	// One hosts for everybody, the other looks for them.
	c := newPerson(t, "Cy", s)
	c.me.remember(friend{"Bob", b.me.code()})
	c.window(c.play(b.me.code(), ""))
	within(t, 9*time.Second, "Cy comes", func() bool { return c.at() == b.me.code() })
}

func TestPlayByName(t *testing.T) {
	for _, both := range []bool{false, true} {
		t.Run(fmt.Sprint("both ", both), func(t *testing.T) {
			t.Parallel()
			s := newService(t)
			a, b := newPerson(t, "Ada", s), newPerson(t, "Bob  C", s)
			b.name = "Bob C"
			a.window(a.play("", "bob c"))
			if !both {
				within(t, 9*time.Second, "a request", func() bool { return b.sees("Ada") != nil })
				r := b.sees("Ada")
				if r.Number == "" {
					t.Fatal("no number")
				}
				b.window(b.host())
				b.welcome(r.ID, true)
			} else {
				b.window(b.play("", "ADA"))
				within(t, 9*time.Second, "requests", func() bool { return b.sees("Ada") != nil && a.sees("Bob C") != nil })
				x, y := a.sees("Bob C").ID, b.sees("Ada").ID
				a.welcome(x, true)
				b.welcome(y, true)
			}
			meets(t, 25*time.Second, a, b)
			if f := a.me.friends(); a.at() != "" && (len(f) != 1 || f[0] != friend{"Bob C", b.me.code()}) {
				t.Fatal("not remembered:", f)
			}
		})
	}
}

// The friend started afresh, so the code that we know is dead.
func TestNewCode(t *testing.T) {
	t.Parallel()
	s := newService(t)
	a, b := newPerson(t, "Ada", s), newPerson(t, "Bob", s)
	a.me.remember(friend{"Bob", loadMe("").Code})
	a.window(a.play(a.me.friends()[0].Code, ""))
	within(t, 25*time.Second, "a request", func() bool { return b.sees("Ada") != nil })
	r := b.sees("Ada")
	b.window(b.host())
	b.welcome(r.ID, true)
	meets(t, 20*time.Second, a, b)
	if f := a.me.friends(); len(f) != 1 || f[0].Code != b.me.code() {
		t.Fatal("the dead code is still there:", f)
	}
}

// Somebody without the app waits at our link, or has a 2.0 that waits there.
func TestPageWaits(t *testing.T) {
	t.Parallel()
	s := newService(t)
	a := newPerson(t, "Ada", s)
	b := newBrowser(t, s)
	b.say("connect", a.me.code(), "Bob")
	within(t, 9*time.Second, "a call", func() bool { return a.sees("Bob") != nil })
	if b.last("state") != "" {
		t.Fatal("sat down at a table that is not open")
	}
	a.window(a.host())
	within(t, 9*time.Second, "at the table", func() bool { return b.state().You == 1 })

	// The host goes back to the start screen, and sees who still sits there.
	g := a.game()
	g.mu.Lock()
	h := g.seats[0]
	g.mu.Unlock()
	g.leave(0, h)
	a.home()
	if a.sees("Bob") == nil {
		t.Fatal("Bob was forgotten")
	}
}

// Playing alone: whoever wants to join is announced, and let in afterwards.
func TestCallWhileAlone(t *testing.T) {
	t.Parallel()
	s := newService(t)
	a, b := newPerson(t, "Ada", s), newPerson(t, "Bob", s)
	friends(a, b)
	a.window(a.solo())
	g := a.game()
	g.mu.Lock()
	h := g.seats[0]
	g.mu.Unlock()
	g.act(0, h, action{T: "solo"})
	b.window(b.play(a.me.code(), ""))
	within(t, 9*time.Second, "a knock", func() bool { g.mu.Lock(); defer g.mu.Unlock(); return len(g.knock) == 1 })
	if b.at() != "" {
		t.Fatal("walked in on a game alone")
	}
	g.act(0, h, action{T: "lobby"})
	within(t, 12*time.Second, "Bob comes", func() bool { return b.at() == a.me.code() })
}

// An app whose window is closed does not take guests, so they do not get stuck.
func TestNobodyLooks(t *testing.T) {
	t.Parallel()
	s := newService(t)
	a, b := newPerson(t, "Ada", s), newPerson(t, "Bob", s)
	friends(a, b)
	a.mu.Lock()
	a.start = false
	a.hosts = true
	a.mu.Unlock()
	if w, _ := a.where(); w != whereGone || a.lets() {
		t.Fatal(w)
	}
	if on := b.whoIsThere(t.Context()); len(on) != 0 {
		t.Fatal(on)
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	a := &app{me: loadMe("")}
	a.me.setName("Bob")
	a.me.remember(friend{"Ada", loadMe("").Code})
	err := a.checkName(" ada ", false)
	if _, ok := err.(sameName); !ok || !strings.Contains(err.Error(), "Ada") {
		t.Fatal(err)
	}
	if a.checkName("Bob", false) != nil || a.checkName("ada", true) != nil || a.checkName("ada", false) != nil {
		t.Fatal("no way to insist")
	}
	if _, err := a.play(a.me.code(), ""); err != errSelf {
		t.Fatal(err)
	}
}

// Whoever starts without waiting stays there, and the friend comes.
func TestStartedAlready(t *testing.T) {
	for i := range 4 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			s := newService(t)
			a, b := newPerson(t, "Ada", s), newPerson(t, "Bob", s)
			friends(a, b)
			a.window(a.play(b.me.code(), ""))
			g := a.game()
			g.mu.Lock()
			h := g.seats[0]
			g.mu.Unlock()
			g.act(0, h, action{T: "start"})
			b.window(b.play(a.me.code(), ""))
			within(t, 15*time.Second, "Bob comes", func() bool { return b.at() == a.me.code() })
			if a.at() != "" {
				t.Fatal("Ada left a running game")
			}
		})
	}
}
