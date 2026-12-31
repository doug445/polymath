package main

import (
	"cmp"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Two friends should not have to agree on who hosts. Whoever chooses to play
// with a friend opens a game of their own, and looks for the friend's at the
// same time. When the friend has one, or both look for each other, one of the
// two moves over: always the same one, whoever looks at it.

// What an app says about its player. An app from before says nothing.
const (
	whereIdle = "idle" // at the start screen
	whereOpen = "open" // in a game of their own that anybody can join
	whereMeet = "meet" // the same, but alone there and looking for a friend
	whereBusy = "busy" // playing alone
	whereAway = "away" // in somebody else's game
	whereGone = ""     // the program runs, but nobody is looking at it
)

type meeting struct {
	code, name string // one of them can be missing
	number     string // of our request by name
	own        bool   // came by a link of their own
	began      time.Time
	other      time.Time // since when they look for somebody else
	stop       context.CancelFunc
}

// meetView is what the lobby shows about it.
type meetView struct {
	Name   string `json:"name"`
	Where  string `json:"where"` // as above; "" is not found yet
	Number string `json:"number"`
}

// nearView is a friend who has a game of their own open.
type nearView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var errSelf = errors.New("that is your own link. Send it to your friend, or paste the one that they sent you")

// front connects us to the message services, so that friends can see us and
// call us even at the start screen. It expects the lock.
func (a *app) front() error {
	if err := a.openTable(); err != nil {
		return err
	}
	if a.lan || a.desk != nil {
		return nil
	}
	if a.site == "" { // the page for games of our friends
		if err := a.serve(staticFiles()); err != nil {
			return err
		}
	}
	t := a.table
	ctx, stop := context.WithCancel(a.ctx)
	a.stopDesk = stop
	t.game.setPermanent(permanentSite + "#" + t.code)
	late := time.AfterFunc(15*time.Second, func() { t.game.setOnline(false, true) })
	a.desk = t.receive(ctx, a.relays, func(up int) {
		late.Stop()
		t.game.setOnline(up > 0, up == 0)
	}, a)
	t.desk.Store(a.desk)
	t.arrive = a.arrive
	t.game.setApp(a.welcome, a.hop, func() { _, _ = a.host() })
	a.out = newCaller(ctx, a.relays)
	go a.desk.air.learn(moreRelays)
	go a.out.air.learn(moreRelays)
	return nil
}

func (a *app) game() *game {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.table.game
}

// where says what our player is doing, and which friend we look for.
func (a *app) where() (where, want string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.away != "" {
		return whereAway, ""
	}
	here, guests, alone := a.table.game.company()
	switch {
	case a.start && time.Since(a.atStart) < 75*time.Second: // browsers slow down pages in the background
		return whereIdle, ""
	case a.start || !here && !a.headless:
		return whereGone, ""
	case alone || !a.hosts:
		return whereBusy, ""
	case a.target != nil && guests == 0 && a.table.game.free(): // once a game runs, the friend has to come here
		if a.target.code != "" {
			want = friendID(a.target.code)
		}
		return whereMeet, want
	}
	return whereOpen, ""
}

// lets says whether guests can sit down at our table now.
func (a *app) lets() bool {
	w, _ := a.where()
	return w == whereOpen || w == whereMeet
}

// home is where the player is when the start screen loads.
func (a *app) home() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.start, a.atStart, a.hosts, a.away = true, time.Now(), false, ""
	a.settle()
	if a.stopSwap != nil {
		a.stopSwap()
		a.stopSwap = nil
	}
	if a.table != nil {
		a.table.game.setGo("")
	}
}

// settle ends the search for a friend. It expects the lock.
func (a *app) settle() {
	if a.target != nil {
		a.target.stop()
		a.target = nil
	}
	if a.table != nil {
		a.table.game.setMeet(nil)
		a.table.game.setNear(nil)
	}
}

// arrive notes that the host's own window is there, however it got there.
func (a *app) arrive() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if g := a.table.game; !g.going() {
		a.away, a.start = "", false
		a.hosts = a.hosts || !g.isAlone()
	}
}

// play opens our own game, and looks for the friend with this code, or if
// there is none, for somebody with this name.
func (a *app) play(code, name string) (string, error) {
	if code != "" && a.me.owns(code) {
		return "", errSelf
	}
	if code != "" {
		a.me.remember(friend{"", code})
		for _, f := range a.me.friends() {
			if f.Code == code {
				name = cmp.Or(f.Name, name)
			}
		}
	}
	u, err := a.host()
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ctx, stop := context.WithCancel(a.ctx)
	a.settle()
	m := &meeting{code: code, name: name, began: time.Now(), stop: stop}
	a.target = m
	a.table.game.setMeet(&meetView{Name: name})
	go a.seek(ctx, m)
	return u, nil
}

// seek looks for one friend until they are at our table, or we at theirs.
func (a *app) seek(ctx context.Context, m *meeting) {
	var answer chan admission
	g := a.game()
	for ctx.Err() == nil {
		if _, guests, _ := g.company(); guests > 0 {
			a.mu.Lock()
			if a.target == m {
				a.settle()
			}
			a.mu.Unlock()
			return
		}
		// Somebody new, or their code is not the one that we know: they may
		// have another computer, or have started afresh.
		if answer == nil && m.name != "" && (m.code == "" || time.Since(m.began) > 8*time.Second) {
			m.number, answer = a.wish(ctx, m.name)
			a.showMeet(m, whereGone)
		}
		if m.code != "" {
			short, cancel := context.WithTimeout(ctx, 3*time.Second)
			got, err := a.out.ask(short, m.code, query{want: friendID(a.me.code()), name: a.me.name()})
			cancel()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				a.showMeet(m, whereGone)
			} else {
				if got.Name != "" {
					m.name = got.Name
					a.me.remember(friend{got.Name, m.code})
				}
				m.began, m.number = time.Now(), ""
				if a.goes(m, got) && a.move(m.code, m.name, m) {
					return
				}
				a.showMeet(m, cmp.Or(got.Where, whereOpen))
			}
		}
		select {
		case <-ctx.Done():
		case got := <-answer:
			if got.Code == "" {
				a.showMeet(m, "no")
				a.mu.Lock()
				if a.target == m {
					a.target = nil
				}
				a.mu.Unlock()
				m.stop()
				return
			}
			if a.me.owns(got.Code) {
				continue
			}
			a.me.replace(m.name, friend{cmp.Or(got.Name, m.name), got.Code})
			a.mu.Lock() // where reads it
			m.code, m.name = got.Code, cmp.Or(got.Name, m.name)
			a.mu.Unlock()
			m.began = time.Now()
		case <-time.After(time.Second):
		}
	}
}

// goes decides whether we are the one who moves. The friend's app comes to the
// opposite result when it asks us.
func (a *app) goes(m *meeting, got response) bool {
	mine := friendID(a.me.code())
	first := mine > got.Tag
	switch got.Where {
	case "", whereOpen:
		return true
	case whereMeet:
		if got.Want == mine || slices.ContainsFunc(a.me.old(), func(c string) bool { return friendID(c) == got.Want }) {
			m.other = time.Time{}
			return first
		}
		// They ask for somebody by name. Unless we have let them in, they
		// cannot come here.
		if got.Want == "" && !a.admitted() {
			return true
		}
		// They look for somebody else, or for us in a way that we cannot tell.
		// Going there is right, unless they are about to come here.
		if m.other.IsZero() {
			m.other = time.Now()
		}
		patience := 3 * time.Second
		if !first {
			patience = 9 * time.Second
		}
		return time.Since(m.other) > patience
	}
	m.other = time.Time{}
	return false
}

// admitted says whether we let somebody in by name a moment ago.
func (a *app) admitted() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Since(a.letIn) < 30*time.Second
}

func (a *app) showMeet(m *meeting, where string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.target == m {
		a.table.game.setMeet(&meetView{m.name, where, m.number})
	}
}

// move takes our player to a friend's game. With m, only if we still look for
// that friend.
func (a *app) move(code, name string, m *meeting) bool {
	a.mu.Lock()
	if m != nil && a.target != m || a.away != "" || !a.table.game.free() {
		a.mu.Unlock()
		return false
	}
	who := url.Values{"code": {code}, "name": {a.me.name()}, "host": {name}}
	if m != nil && m.own {
		who.Set("own", "1")
	}
	a.settle()
	a.away, a.hosts = code, false
	g := a.table.game
	a.mu.Unlock()
	a.swapWith(code, "")
	g.setGo(a.site + "#" + who.Encode())
	return true
}

// hop is move for the player who clicks on a friend's game in the lobby.
func (a *app) hop(id string) {
	for _, f := range a.me.friends() {
		if friendID(f.Code) == id {
			a.move(f.Code, f.Name, nil)
			return
		}
	}
}

// mingle tells a host who still sits alone about friends who do the same.
func (a *app) mingle() {
	for a.ctx.Err() == nil {
		sleep(a.ctx, 4*time.Second)
		a.mu.Lock()
		look, g := a.hosts && a.away == "" && a.target == nil, a.table.game
		a.mu.Unlock()
		here, guests, alone := g.company()
		if !look || !here || guests > 0 || alone {
			continue
		}
		var near []nearView
		for id, f := range a.whoIsThere(a.ctx) {
			if f.Where == whereOpen {
				near = append(near, nearView{id, f.Name})
			}
		}
		slices.SortFunc(near, func(x, y nearView) int { return strings.Compare(x.Name+x.ID, y.Name+y.ID) })
		a.mu.Lock()
		if a.hosts && a.target == nil && a.away == "" {
			g.setNear(near)
		}
		a.mu.Unlock()
	}
}

type presence struct {
	Name  string `json:"name"`
	Where string `json:"where"`
}

// whoIsThere asks all saved friends at once, and returns who answered.
func (a *app) whoIsThere(ctx context.Context) map[string]presence {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	there := map[string]presence{}
	for _, f := range a.me.friends() {
		wg.Go(func() {
			if got, err := a.out.ask(ctx, f.Code, query{}); err == nil {
				if got.Name != "" && got.Name != f.Name {
					a.me.rename(f.Code, got.Name)
				}
				mu.Lock()
				defer mu.Unlock()
				there[friendID(f.Code)] = presence{cmp.Or(got.Name, f.Name), cmp.Or(got.Where, whereOpen)}
			}
		})
	}
	wg.Wait()
	return there
}

// welcome answers somebody who wants to play with us. If they asked by our
// name, they get our code.
func (a *app) welcome(id string, yes bool) {
	if yes {
		if _, err := a.host(); err != nil {
			return
		}
	}
	a.mu.Lock()
	d := a.desk
	if yes {
		a.letIn = time.Now()
	}
	a.mu.Unlock()
	if d != nil {
		d.admit(id, yes)
	}
}

// wish asks for somebody by name until they answer. See desk.hearRequest.
func (a *app) wish(ctx context.Context, name string) (string, chan admission) {
	answer := make(chan admission, 1)
	mine, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", answer
	}
	pub := mine.PublicKey().Bytes()
	to, back := askTopic(name), answerTopic(pub)
	k := newKey(derive(askSecret(name), "wire"))
	ctx, stop := context.WithCancel(ctx)
	var once sync.Once
	air := newAir(a.ctx, []string{back}, func(_ string, b []byte) {
		if got, err := readAdmission(mine, back, b); err == nil {
			once.Do(func() { answer <- got; stop() })
		}
	}, nil)
	quit := air.limit()
	air.add(a.relays)
	go air.learn(moreRelays)
	go func() {
		defer quit()
		for ctx.Err() == nil {
			air.send(to, k.seal(to, wish{From: a.me.name(), Pub: pub}))
			sleep(ctx, 2*time.Second)
		}
		air.send(to, k.seal(to, wish{From: a.me.name(), Pub: pub, Stop: true}))
		sleep(a.ctx, 2*time.Second) // until it has gone out
	}()
	return number(pub), answer
}

func readAdmission(mine *ecdh.PrivateKey, topic string, b []byte) (got admission, err error) {
	if len(b) < 65 {
		return got, errNoAnswer
	}
	at := len(b) - 65
	theirs, err := ecdh.P256().NewPublicKey(b[at:])
	if err != nil {
		return got, err
	}
	shared, err := mine.ECDH(theirs)
	if err != nil {
		return got, err
	}
	if !newKey(derive(string(shared), "admission")).open(topic, b[:at], &got) {
		return got, errNoAnswer
	}
	return got, nil
}

// checkName catches a player who types their friend's name as their own. It
// has happened. sure is for two friends who really have the same name.
func (a *app) checkName(name string, sure bool) error {
	name = cleanName(name, "")
	if name == "" || sure {
		if name != "" {
			a.me.unname(name)
		}
		return nil
	}
	for _, f := range a.me.friends() {
		if strings.EqualFold(f.Name, name) {
			return sameName(f.Name)
		}
	}
	return nil
}

type sameName string

func (s sameName) Error() string {
	return fmt.Sprintf("“%s” is the name of your friend. Type your own name at the top.", string(s))
}
