package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// What a guest's page says. It repeats everything until we confirm it, so a
// lost message does no harm.
type said struct {
	S string `json:"s"` // the page; it listens at a topic of its own
	K string `json:"k"` // this connection of the page
	E string `json:"e"` // the host it talks to; empty until it knows
	G int    `json:"g"` // the last state it got
	A []struct {
		N int    `json:"n"`
		A action `json:"a"`
	} `json:"a"` // what the player did, as far as we have not confirmed it
	ID   string `json:"id"`
	Name string `json:"name"`
	Own  bool   `json:"own"`
	Bye  bool   `json:"bye"`

	R    string `json:"r"` // instead of the above: a question from an app
	Swap *swap  `json:"swap"`
	V    int    `json:"v"`    // 2 for apps that understand all of the response
	Want string `json:"want"` // the friendID of an app whose player wants to play with us
}

// What we say to a page.
type reply struct {
	K string `json:"k"`
	E string `json:"e"`
	N int    `json:"n"` // the number of the latest state
	A int    `json:"a"` // the last action we got
	C int    `json:"c,omitempty"`
	V *view  `json:"v,omitempty"`
}

// What we answer to an app.
type response struct {
	R     string `json:"r"`
	Name  string `json:"name"`
	Swap  *swap  `json:"swap,omitempty"`
	Tag   string `json:"tag,omitempty"`   // our friendID
	Where string `json:"where,omitempty"` // what our player is doing, see meet.go
	Want  string `json:"want,omitempty"`  // the friendID of who they look for
}

// desk lets guests in who come through the message services.
type desk struct {
	t     *table
	app   *app // nil in some tests; then the table is always open
	air   *air
	epoch string
	codes map[string]string // by topic

	mu     sync.Mutex
	guests map[string]*guest
	asked  map[string]time.Time // questions we have answered
	asks   map[string]*request  // by public key: who wants to join without a link
	named  string               // the player name under which we can be asked
	calls  map[string]call      // who wants to play while our table is closed
}

const (
	guestSilent = 16 * time.Second // then they are gone
	maxGuests   = 64               // connections, not seats
)

// call is somebody who has our code and waits for us.
type call struct {
	name string
	seen time.Time
}

// receive opens the table to everybody who has one of its codes.
func (t *table) receive(ctx context.Context, list []relay, change func(up int), a *app) *desk {
	d := &desk{t: t, app: a, calls: map[string]call{}, epoch: rand.Text()[:12], codes: map[string]string{}, guests: map[string]*guest{},
		asked: map[string]time.Time{}, asks: map[string]*request{}}
	var topics []string
	for _, code := range append([]string{t.code}, t.old...) {
		d.codes[place(code, "host")] = code
		topics = append(topics, place(code, "host"))
	}
	d.air = newAir(ctx, topics, d.hear, change)
	d.air.add(list)
	t.game.setApp(d.admit, nil, nil)
	d.rename(t.me.name())
	return d
}

// rename makes us answer to requests under the player's name.
func (d *desk) rename(name string) {
	if name == "" {
		return
	}
	d.mu.Lock()
	d.named = name
	d.mu.Unlock()
	d.air.listen(askTopic(name))
	d.t.game.setNamed(name)
}

func (d *desk) hear(topic string, b []byte) {
	code := d.codes[topic]
	if code == "" {
		d.hearRequest(topic, b)
		return
	}
	k := newKey(derive(code, "wire"))
	var m said
	if !k.open(topic, b, &m) || m.S == "" || len(m.S) > 64 || len(m.K) > 64 || len(m.ID) > 64 {
		return
	}
	if m.R != "" {
		go d.answer(code, k, m)
		return
	}
	if m.E != "" && m.E != d.epoch {
		return // for our earlier self, or for another computer with this code
	}
	if d.app != nil && m.E == "" && !d.app.lets() {
		d.call(m.S, m.Name, m.Bye)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	g := d.guests[m.S]
	if g != nil && g.k == m.K {
		g.hear(m)
		return
	}
	if m.Bye || g == nil && len(d.guests) >= maxGuests {
		return
	}
	if g != nil {
		g.stop()
	}
	g = &guest{desk: d, key: k, to: topicFor(code, m.S), k: m.K, wake: make(chan struct{}, 1), seen: time.Now()}
	ctx, stop := context.WithCancel(d.air.ctx)
	g.stop = stop
	d.guests[m.S] = g
	seat, p := d.t.game.join(false, m.ID, m.Name, m.Own, g.show, func() { g.close(4001) })
	switch seat {
	case tableFull:
		g.close(4002)
	case hostBusy:
		g.close(4003)
	default:
		g.seat, g.p = seat, p
	}
	g.hear(m)
	go func() {
		g.run(ctx)
		stop()
		if p != nil {
			d.t.game.leave(seat, p)
		}
		d.mu.Lock()
		if d.guests[m.S] == g {
			delete(d.guests, m.S)
		}
		d.mu.Unlock()
	}()
}

// call notes who is waiting for us, for the start screen.
func (d *desk) call(id, name string, bye bool) {
	name = cleanName(name, "Your friend")
	d.mu.Lock()
	if bye {
		delete(d.calls, id)
	} else if _, known := d.calls[id]; known || len(d.calls) < 20 {
		d.calls[id] = call{name, time.Now()}
	}
	d.mu.Unlock()
	if !bye {
		d.t.game.knocks(name)
	}
}

// waiting lists everybody who wants to play with us right now. Those with a
// number have asked by name.
func (d *desk) waiting() []requestView {
	list := []requestView{}
	seen := map[string]bool{}
	add := func(id, name, number string) {
		if k := strings.ToLower(name) + number; !seen[k] {
			seen[k] = true
			list = append(list, requestView{ID: id, Name: name, Number: number})
		}
	}
	left := false
	if d.app != nil {
		w, _ := d.app.where()
		left = w == whereIdle
	}
	for _, name := range d.t.game.deserted(left) {
		add("", name, "")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, c := range d.calls {
		if time.Since(c.seen) > 10*time.Second {
			delete(d.calls, id)
			continue
		}
		add("", c.name, "")
	}
	for _, r := range d.asks {
		if r.done == nil && time.Since(r.seen) < 12*time.Second && !seen[strings.ToLower(r.from)] {
			add(r.id(), r.from, r.number)
		}
	}
	slices.SortFunc(list, func(a, b requestView) int { return strings.Compare(a.Name+a.Number, b.Name+b.Number) })
	return list
}

func topicFor(code, page string) string { return place(code, "guest "+page) }

// guest is one page's connection.
type guest struct {
	desk *desk
	key  key
	to   string // topic
	k    string
	seat int
	p    *player
	stop func()
	wake chan struct{}

	mu   sync.Mutex
	v    *view // the latest state
	at   time.Time
	n    int // its number
	got  int // the last one that arrived
	act  int // the last action
	ack  bool
	bye  bool
	code int // why the connection ended
	seen time.Time
}

func (g *guest) poke() {
	select {
	case g.wake <- struct{}{}:
	default:
	}
}

// show and close are called by the game while it holds its lock.
func (g *guest) show(m any) {
	v := m.(view)
	g.mu.Lock()
	g.v, g.at = &v, time.Now()
	g.n++
	g.mu.Unlock()
	g.poke()
}

func (g *guest) close(code int) {
	g.mu.Lock()
	g.code = code
	g.mu.Unlock()
	g.poke()
}

func (g *guest) hear(m said) {
	g.mu.Lock()
	g.seen, g.bye = time.Now(), g.bye || m.Bye
	g.got = max(g.got, m.G)
	g.ack = g.ack || m.E == "" || len(m.A) > 0
	var todo []action
	for _, a := range m.A {
		if a.N == g.act+1 {
			g.act = a.N
			todo = append(todo, a.A)
		}
	}
	p := g.p
	g.mu.Unlock()
	for _, a := range todo {
		if p != nil {
			g.desk.t.game.act(g.seat, p, a)
		}
	}
	g.poke()
}

// run sends what the page has not got yet, and otherwise a sign of life. The
// page answers each message at once, because browsers slow down the timers of
// pages in the background, but not their messages.
func (g *guest) run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var sent, full time.Time
	told := 0 // the latest state that went out
	for {
		select {
		case <-ctx.Done():
			return
		case <-g.wake:
		case <-tick.C:
		}
		now := time.Now()
		g.mu.Lock()
		r := reply{K: g.k, E: g.desk.epoch, N: g.n, A: g.act, C: g.code}
		if g.v != nil && (g.n > told || g.n > g.got && now.Sub(full) > 1200*time.Millisecond) {
			v := *g.v
			late := now.Sub(g.at).Milliseconds()
			if v.RemainMs > 0 {
				v.RemainMs = max(0, v.RemainMs-late)
			}
			if v.IdleMs > 0 {
				v.IdleMs = max(0, v.IdleMs-late)
			}
			r.V, told, full = &v, g.n, now
		}
		due := r.V != nil || g.ack || r.C != 0 && now.Sub(sent) > time.Second || now.Sub(sent) > 3*time.Second
		gone := g.bye || now.Sub(g.seen) > guestSilent
		g.ack = false
		g.mu.Unlock()
		if due {
			g.desk.air.send(g.to, g.key.seal(g.to, r))
			sent = now
		}
		if gone {
			return
		}
		if r.C != 0 && g.p != nil { // their seat is somebody else's now
			g.desk.t.game.leave(g.seat, g.p)
		}
	}
}

// answer serves the apps: they ask who is hosting, and swap questions.
func (d *desk) answer(code string, k key, m said) {
	d.mu.Lock()
	for r, t := range d.asked {
		if time.Since(t) > time.Minute {
			delete(d.asked, r)
		}
	}
	_, again := d.asked[m.R]
	d.asked[m.R] = time.Now()
	busy := len(d.asked) > 500
	d.mu.Unlock()
	if again || busy {
		return
	}
	a := response{R: m.R, Name: d.t.me.name()}
	if d.app != nil {
		a.Tag = friendID(d.t.me.code())
		if a.Where, a.Want = d.app.where(); a.Where == whereGone {
			return
		}
		if m.Want != "" && a.Where != whereMeet && a.Where != whereOpen {
			d.call(m.Want, m.Name, false)
		}
		if m.V < 2 && a.Where != whereMeet && a.Where != whereOpen {
			return // an older app would take us for a host
		}
	}
	if m.Swap != nil {
		if s, err := d.t.game.swap(*m.Swap); err == nil {
			a.Swap = &s
		}
	}
	to := topicFor(code, m.S)
	d.air.send(to, k.seal(to, a))
}

// ---- asking a host without having a link ----

// Somebody who knows only the host's player name leaves a request under that
// name. The host sees who it is and lets them in, which gives them the code,
// sealed for them alone. After that they have the link for life.

type request struct {
	from, number string
	pub          []byte
	seen         time.Time
	done         []byte // our answer, once there is one
}

func (r *request) id() string { return fmt.Sprintf("%x", sha256.Sum256(r.pub)) }

func askTopic(name string) string { return place(askSecret(name), "ask") }
func askSecret(name string) string {
	return "name " + strings.ToLower(strings.Join(strings.Fields(name), " "))
}

// number is shown on both screens, so that the host can tell a friend from
// somebody who only uses their name.
func number(pub []byte) string {
	h := sha256.Sum256(append([]byte("polymath number "), pub...))
	return fmt.Sprintf("%02d", (int(h[0])<<8|int(h[1]))%90+10)
}

type wish struct {
	From string `json:"from"`
	Pub  []byte `json:"pub"`
	Stop bool   `json:"stop"`
}

func answerTopic(pub []byte) string { return place(string(pub), "answer") }

func (d *desk) hearRequest(topic string, b []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.named == "" || topic != askTopic(d.named) {
		return
	}
	var w wish
	if !newKey(derive(askSecret(d.named), "wire")).open(topic, b, &w) || len(w.Pub) != 65 {
		return
	}
	id := string(w.Pub)
	r := d.asks[id]
	for i, o := range d.asks {
		if time.Since(o.seen) > 12*time.Second && i != id {
			delete(d.asks, i)
		}
	}
	switch {
	case w.Stop:
		delete(d.asks, id)
	case r == nil:
		if len(d.asks) >= 5 {
			return
		}
		d.asks[id] = &request{from: cleanName(w.From, "Somebody"), number: number(w.Pub), pub: w.Pub, seen: time.Now()}
	default:
		r.seen = time.Now()
		if r.done != nil {
			d.air.send(answerTopic(r.pub), r.done)
			return
		}
	}
	d.showRequests()
	time.AfterFunc(13*time.Second, d.forgetRequests)
}

// forgetRequests drops whoever stopped asking.
func (d *desk) forgetRequests() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, o := range d.asks {
		if time.Since(o.seen) > 12*time.Second {
			delete(d.asks, i)
		}
	}
	d.showRequests()
}

func (d *desk) showRequests() {
	var list []requestView
	for _, r := range d.asks {
		if r.done == nil {
			list = append(list, requestView{ID: r.id(), Name: r.from, Number: r.number})
		}
	}
	d.t.game.setRequests(list)
}

// admit answers a request. It is called without the game's lock.
func (d *desk) admit(id string, yes bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, r := range d.asks {
		if r.id() != id || r.done != nil {
			continue
		}
		done, err := r.answer(yes, d.t.code, d.t.me.name())
		if err != nil {
			delete(d.asks, string(r.pub))
			break
		}
		r.done = done
		d.air.send(answerTopic(r.pub), done)
	}
	d.showRequests()
}

type admission struct {
	Code string `json:"code"` // "" is a no
	Name string `json:"name"`
}

func (r *request) answer(yes bool, code, name string) ([]byte, error) {
	theirs, err := ecdh.P256().NewPublicKey(r.pub)
	if err != nil {
		return nil, err
	}
	mine, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := mine.ECDH(theirs)
	if err != nil {
		return nil, err
	}
	a := admission{Name: name}
	if yes {
		a.Code = code
	}
	sealed := newKey(derive(string(shared), "admission")).seal(answerTopic(r.pub), a)
	// The nonce comes first, where the services' copies are told apart.
	return append(sealed, mine.PublicKey().Bytes()...), nil
}

// ---- the guest's app ----

var errNoAnswer = errors.New("no answer")

// caller asks hosts questions on behalf of our own app.
type caller struct {
	page string
	air  *air

	mu   sync.Mutex
	keys map[string]key           // by the topic for their answers
	wait map[string]chan response // by question
}

func newCaller(ctx context.Context, list []relay, codes ...string) *caller {
	c := &caller{page: rand.Text(), keys: map[string]key{}, wait: map[string]chan response{}}
	c.air = newAir(ctx, nil, c.hear, nil)
	for _, code := range codes {
		c.know(code)
	}
	c.air.add(list)
	return c
}

// know makes us hear the answers of the host with this code.
func (c *caller) know(code string) {
	to := topicFor(code, c.page)
	c.mu.Lock()
	_, known := c.keys[to]
	if !known {
		c.keys[to] = newKey(derive(code, "wire"))
	}
	c.mu.Unlock()
	if !known {
		c.air.listen(to)
	}
}

func (c *caller) hear(topic string, b []byte) {
	c.mu.Lock()
	k, ok := c.keys[topic]
	c.mu.Unlock()
	var a response
	if !ok || !k.open(topic, b, &a) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ch := c.wait[a.R]; ch != nil {
		ch <- a // has room for it
		delete(c.wait, a.R)
	}
}

type query struct {
	swap *swap
	want string // our friendID, if we want to play with them
	name string
}

// ask returns what their app says about them, and their side of a swap if we
// offered one.
func (c *caller) ask(ctx context.Context, code string, q query) (response, error) {
	c.know(code)
	m := said{S: c.page, R: rand.Text(), V: 2, Swap: q.swap, Want: q.want, Name: q.name}
	ch := make(chan response, 1)
	c.mu.Lock()
	c.wait[m.R] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.wait, m.R)
		c.mu.Unlock()
	}()
	to := place(code, "host")
	b := newKey(derive(code, "wire")).seal(to, m)
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	for {
		c.air.send(to, b) // the host answers a question once, however often it comes
		select {
		case <-ctx.Done():
			return response{}, errNoAnswer
		case a := <-ch:
			return a, nil
		case <-time.After(700 * time.Millisecond):
		}
	}
}
