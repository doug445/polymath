package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Two friends' apps swap the questions they have added to the built-in ones.
// The guest's app asks the host's every few seconds while they are connected:
// it says which questions it knows, and each side sends what the other lacks.

type pack struct {
	Topic     string     `json:"topic"`
	Questions []question `json:"questions"`
}

type swap struct {
	From  string   `json:"from"` // the guest's name
	Have  []string `json:"have"` // keys of all added questions ever seen here
	Packs []pack   `json:"packs"`
}

const (
	maxSwap  = 100    // questions in one message; the rest follow in the next
	maxAdded = 20_000 // questions a library takes from friends
)

var errNotSharing = errors.New("your friend is not sharing questions")

// offer returns added questions that the other side does not know yet.
func (l *library) offer(have []string) []pack {
	knows := map[string]bool{}
	for _, k := range have {
		knows[k] = true
	}
	packs, n := []pack{}, 0
	for _, t := range l.topics {
		p := pack{Topic: t.Name}
		for _, q := range t.Qs {
			if k := q.key(); l.own[k] && !knows[k] && n < maxSwap {
				p.Questions = append(p.Questions, q)
				n++
			}
		}
		if len(p.Questions) > 0 {
			packs = append(packs, p)
		}
	}
	return packs
}

// take saves questions from a friend, and says what was new. Questions that
// were here before and got deleted stay away.
func (l *library) take(packs []pack) (string, error) {
	var news []string
	var problem error
	for _, p := range packs {
		name := clean(p.Topic, 80)
		if name == "" {
			continue
		}
		var qs []question
		for _, q := range p.Questions {
			q.Text, q.Note = clean(q.Text, 600), clean(q.Note, 1000)
			for i := range q.Options {
				q.Options[i] = clean(q.Options[i], 200)
			}
			if q.check() == nil && !l.known[q.key()] && len(l.own)+len(qs) < maxAdded {
				qs = append(qs, q)
			}
		}
		if len(qs) == 0 {
			continue
		}
		t, n, err := l.add(name, qs)
		problem = cmp.Or(problem, err)
		if n > 0 {
			news = append(news, fmt.Sprintf("%s (%d)", t.Name, n))
		}
	}
	return strings.Join(news, ", "), problem
}

func (l *library) have() []string { return slices.Sorted(maps.Keys(l.known)) }

// swap answers a guest's app.
func (g *game) swap(in swap) (swap, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.sharing {
		return swap{}, errNotSharing
	}
	from := cleanName(in.From, "")
	if from == "" { // an older app
		from = "a friend"
		if g.present() == 2 && g.seats[1] != nil {
			from = g.seats[1].name
		}
	}
	got, err := g.lib.take(in.Packs)
	if got != "" && !g.writing {
		g.news, g.newsBad = fmt.Sprintf("New questions from %s: %s.", from, got), false
		if err != nil {
			g.news, g.newsBad = g.news+" They could not be saved, so they last only until you quit: "+err.Error(), true
		}
	}
	out := swap{Have: g.lib.have(), Packs: g.lib.offer(in.Have)}
	var gave []string
	for _, p := range out.Packs {
		gave = append(gave, fmt.Sprintf("%s (%d)", p.Topic, len(p.Questions)))
	}
	if gave != nil {
		if g.gave == nil {
			g.gave = map[string]string{}
		}
		g.gave[strings.ToLower(from)] = strings.Join(gave, ", ")
	}
	if got != "" || gave != nil {
		g.broadcast()
	}
	return out, nil
}

func (t *table) swapHandler(w http.ResponseWriter, r *http.Request) {
	if !t.accepts(r.URL.Query().Get("code")) {
		http.Error(w, "wrong code", http.StatusForbidden)
		return
	}
	var in swap
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
		http.Error(w, "not understood", http.StatusBadRequest)
		return
	}
	out, err := t.game.swap(in)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, out)
}

// swapOnce is the guest's side. It reports whether anything changed hands, in
// which case there may be more. theirs is what the host knew the last time.
func swapOnce(post func(swap) (swap, error), name string, theirs []string, use func(func(*library)) bool) (now []string, more bool, err error) {
	out := swap{From: name}
	if !use(func(l *library) {
		out.Have = l.have()
		if theirs != nil {
			out.Packs = l.offer(theirs)
		}
	}) {
		return theirs, false, nil
	}
	in, err := post(out)
	if err == errNotSharing {
		return nil, false, nil // perhaps later
	}
	if err != nil {
		return theirs, false, err
	}
	if in.Have == nil {
		in.Have = []string{}
	}
	use(func(l *library) {
		got, err := l.take(in.Packs)
		if got != "" {
			fmt.Println("New questions from your friend:", got)
		}
		if err != nil {
			fmt.Println("They could not be saved:", err)
		}
		more = got != "" || len(l.offer(in.Have)) > 0
	})
	return in.Have, more, nil
}

// post sends our side of a swap to a host on the local network.
func post(ctx context.Context, link string, out swap) (in swap, err error) {
	u, err := url.Parse(link)
	if err != nil {
		return in, err
	}
	body, err := json.Marshal(out)
	if err != nil {
		return in, err
	}
	b, status, err := fetch(ctx, "POST", u.Scheme+"://"+u.Host+"/swap?"+url.Values{"code": {u.Query().Get("code")}}.Encode(), body)
	switch {
	case err != nil:
		return in, err
	case status == http.StatusConflict:
		return in, errNotSharing
	case status != http.StatusOK:
		return in, fmt.Errorf("the game's address answered %d", status)
	}
	return in, json.Unmarshal(b, &in)
}

func fetch(ctx context.Context, method, u string, body []byte) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "polymath")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	return b, r.StatusCode, err
}

// swapWith keeps swapping with the host of our game while we run. With a code,
// it goes through the message services, and also learns the host's name.
func (a *app) swapWith(code, link string) {
	ctx, stop := context.WithCancel(a.ctx)
	a.mu.Lock()
	if a.stopSwap != nil {
		a.stopSwap() // an earlier game
	}
	a.stopSwap = stop
	a.mu.Unlock()
	use := func(do func(*library)) bool {
		if !a.me.sharing() {
			return false
		}
		a.mu.Lock()
		t := a.table
		a.mu.Unlock()
		if t != nil { // then the library belongs to our own game
			t.game.mu.Lock()
			defer t.game.mu.Unlock()
		}
		do(a.lib)
		return true
	}
	send := func(s swap) (swap, error) { return post(ctx, link, s) }
	meet := func() {}
	if code != "" {
		c := newCaller(ctx, a.relays, code)
		go c.air.learn(moreRelays)
		known := ""
		call := func(s *swap) (response, error) {
			got, err := c.ask(ctx, code, query{swap: s})
			if err == nil && got.Name != "" && got.Name != known {
				known = got.Name
				a.me.remember(friend{known, code})
			}
			return got, err
		}
		meet = func() {
			if known == "" {
				_, _ = call(nil)
			}
		}
		send = func(s swap) (swap, error) {
			got, err := call(&s)
			if err == nil && got.Swap == nil {
				err = errNotSharing
			}
			if err != nil {
				return swap{}, err
			}
			return *got.Swap, nil
		}
	}
	go func() {
		defer stop()
		sleep(ctx, 3*time.Second) // until our player has taken their seat
		var theirs []string
		for ctx.Err() == nil {
			meet()
			now, more, _ := swapOnce(send, a.me.name(), theirs, use)
			theirs = now
			if !more {
				sleep(ctx, 15*time.Second)
			}
		}
	}()
}
