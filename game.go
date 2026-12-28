package main

import (
	"fmt"
	"log"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

// boardSize is the number of categories in a game, and of wedges in the wheel.
const boardSize = 8

const (
	basePoints  = 100 // a right answer
	speedPoints = 50  // on top, shrinking to 0 as the clock runs out
	pickPoints  = 50  // on top, when it was your pick
	pieBonus    = 200 // once per game, for all eight wedges
	tipCost     = 30  // for taking away two wrong answers

	grace = 600 * time.Millisecond // network delay allowed after 0:00
)

const (
	phaseLobby    = "lobby"
	phasePick     = "pick"
	phaseQuestion = "question"
	phaseReveal   = "reveal"
	phaseOver     = "over"
)

type tally struct {
	Asked int `json:"asked"`
	Right int `json:"right"`
}

type player struct {
	id     string
	name   string
	send   func(any) // nil while disconnected
	kick   func()
	score  int
	wedges [boardSize]bool
	cats   [boardSize]tally
	streak int
	best   int
	timeMs int64 // total over answered questions
	timed  int   // number of answered questions
	marks  []int // one per round: 1 right, 0 wrong, -1 no answer
	choice int   // for the current question, -1 is none
	took   time.Duration
	points int
	bonus  bool // completed the pie this round
	ready  bool
	tips   int
	tip    []int // the two shown positions that the tip ruled out
}

func (p *player) reset() {
	*p = player{id: p.id, name: p.name, send: p.send, kick: p.kick, choice: -1}
}

// game holds one table for two. Seat 0 is the host. Every exported action takes
// the lock; timers carry the generation they were set in, so a late one is a
// no-op.
type game struct {
	mu       sync.Mutex
	lib      *library
	write    func(order) (string, []question, error) // asks Claude
	writing  bool
	news     string // how the last request to Claude went
	newsBad  bool
	sharing  bool       // swap added questions with a guest's app
	share    func(bool) // remembers that setting
	gave     string     // what the guest's app got
	records  *records
	seats    [2]*player
	solo     bool   // this game is for seat 0 alone
	alone    bool   // nobody can join yet, because we are not hosting
	knock    string // who wants to join, but has to wait for the end of a solo game
	newBest  bool   // the solo game that just ended was the best so far
	phase    string
	rounds   int
	secs     int // per question; 0 is no limit, and then speed earns nothing
	round    int // 1-based
	picker   int
	board    []int // topics in play; boardSize of them once a game starts
	first    int   // who picks first; alternates between games
	left     [boardSize]int
	q        question
	qcat     int    // its place on the board
	order    [4]int // order[i] is the index in q.Options shown at position i
	asked    time.Time
	deadline time.Time // of the current phase; zero when there is none
	gen      int

	invite     string
	inviteErr  string
	inviteNews string // what is happening until there is one
	permanent  string // the link that works for every game, once friends can find this one

	revealTime time.Duration
}

func newGame(l *library, r *records) *game {
	g := &game{inviteNews: "Creating your invite link. This takes about 15 seconds.", lib: l, records: r, phase: phaseLobby, rounds: 16, secs: 30, first: rand.IntN(2),
		revealTime: 60 * time.Second}
	for i, t := range l.topics {
		if len(g.board) < boardSize && len(t.Qs) >= minQuestions {
			g.board = append(g.board, i)
		}
	}
	return g
}

func cleanName(s, fallback string) string {
	if s = clean(s, 18); s == "" {
		return fallback
	}
	return s
}

// clean makes one line of at most n printable characters.
func clean(s string, n int) string {
	return shorten(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s), n)
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = strings.TrimSpace(string(r[:n]))
	}
	return s
}

// playing is everyone in the current game.
func (g *game) playing() []*player {
	if g.solo {
		return g.seats[:1]
	}
	return g.seats[:]
}

func (g *game) all(is func(*player) bool) bool {
	return !slices.ContainsFunc(g.playing(), func(p *player) bool { return p == nil || !is(p) })
}

func ready(p *player) bool { return p.ready }

const (
	tableFull = -1
	hostBusy  = -2 // with a solo game
)

// join seats a connection. It returns the seat, or one of the above.
func (g *game) join(host bool, id, name string, send func(any), kick func()) (int, *player) {
	g.mu.Lock()
	defer g.mu.Unlock()
	seat, fallback := 1, "Guest"
	if host {
		seat, fallback = 0, "Host"
	}
	if !host && g.solo {
		if name = cleanName(name, fallback); g.knock != name {
			g.knock = name
			g.broadcast()
		}
		return hostBusy, nil
	}
	p := g.seats[seat]
	if p != nil && p.send != nil {
		if !host && p.id != id {
			return tableFull, nil
		}
		p.kick() // the same player from a newer window
	}
	if p == nil || g.phase == phaseLobby {
		p = &player{choice: -1}
	} else {
		// A new value, so that the old connection's leave() cannot match it.
		c := *p
		p = &c
	}
	name = cleanName(name, fallback)
	if o := g.seats[1-seat]; o != nil && strings.EqualFold(o.name, name) {
		name += " 2" // records go by name
	}
	p.id, p.name, p.send, p.kick = id, name, send, kick
	g.seats[seat] = p
	if g.phase == phaseReveal {
		g.startReveal()
	}
	g.broadcast()
	return seat, p
}

func (g *game) leave(seat int, p *player) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seats[seat] != p {
		return
	}
	p.send, p.kick, p.ready = nil, nil, false
	if g.phase == phaseLobby {
		g.seats[seat] = nil
	}
	if g.phase == phaseReveal {
		g.disarm() // wait for them to come back
	}
	g.broadcast()
}

func (g *game) allHere() bool {
	return g.all(func(p *player) bool { return p.send != nil })
}

// startReveal gives the players a while to read the note, or as long as they
// like in a game without a time limit.
func (g *game) startReveal() {
	if g.secs > 0 && g.allHere() {
		g.arm(g.revealTime)
	} else {
		g.disarm()
	}
}

func (g *game) arm(d time.Duration) {
	g.gen++
	gen := g.gen
	g.deadline = time.Now().Add(d)
	wait := d
	if g.phase == phaseQuestion {
		wait += grace
	}
	time.AfterFunc(wait, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.gen == gen {
			g.timeout()
		}
	})
}

func (g *game) disarm() {
	g.gen++
	g.deadline = time.Time{}
}

func (g *game) timeout() {
	switch g.phase {
	case phaseQuestion:
		g.reveal()
	case phaseReveal:
		g.next()
	default:
		return
	}
	g.broadcast()
}

type action struct {
	T      string `json:"t"`
	Rounds int    `json:"rounds"`
	Secs   int    `json:"secs"`
	Cat    int    `json:"cat"`
	Choice int    `json:"choice"`
	Round  int    `json:"round"`
	Topic  string `json:"topic"`
	Count  int    `json:"count"`

	Quiet   bool `json:"quiet"`
	NoMusic bool `json:"noMusic"`
	On      bool `json:"on"`
}

func (g *game) act(seat int, p *player, a action) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seats[seat] != p || !g.apply(seat, p, a) {
		return
	}
	g.broadcast()
}

// apply reports whether the action was legal, and so changed something.
func (g *game) apply(seat int, p *player, a action) bool {
	switch a.T {
	case "config":
		if seat != 0 || g.phase != phaseLobby || !validRounds(a.Rounds) || !validSecs(a.Secs) {
			return false
		}
		g.rounds, g.secs = a.Rounds, a.Secs
	case "board": // put a category on the board, or take it off
		if seat != 0 || g.phase != phaseLobby || a.Cat < 0 || a.Cat >= len(g.lib.topics) {
			return false
		}
		if i := slices.Index(g.board, a.Cat); i >= 0 {
			g.board = slices.Delete(g.board, i, i+1)
		} else if len(g.board) < boardSize && len(g.lib.topics[a.Cat].Qs) >= minQuestions {
			g.board = append(g.board, a.Cat)
		} else {
			return false
		}
	case "write": // only the host may spend the host's Claude account
		topic := shorten(a.Topic, 80)
		if seat != 0 || g.phase != phaseLobby || g.writing || g.write == nil || topic == "" || !validCount(a.Count) {
			return false
		}
		g.expand(topic, a.Count)
	case "start":
		if seat != 0 || g.phase != phaseLobby || !g.allHere() || len(g.board) != boardSize {
			return false
		}
		g.start()
	case "solo":
		if seat != 0 || g.phase != phaseLobby || g.seats[1] != nil || len(g.board) != boardSize {
			return false
		}
		g.solo = true
		g.start()
	case "pick":
		if g.phase != phasePick || seat != g.picker || !g.allHere() ||
			a.Cat < 0 || a.Cat >= boardSize || g.left[a.Cat] == 0 {
			return false
		}
		g.ask(a.Cat)
	case "answer":
		if g.phase != phaseQuestion || a.Round != g.round || p.choice >= 0 || a.Choice < 0 || a.Choice > 3 || slices.Contains(p.tip, a.Choice) {
			return false
		}
		p.choice = a.Choice
		p.took = time.Since(g.asked)
		if g.secs > 0 {
			p.took = min(p.took, time.Duration(g.secs)*time.Second)
		}
		if g.all(func(p *player) bool { return p.choice >= 0 }) {
			g.reveal()
		}
	case "tip":
		if g.phase != phaseQuestion || a.Round != g.round || p.choice >= 0 || p.tip != nil {
			return false
		}
		for _, i := range rand.Perm(4) {
			if i != g.correct() && len(p.tip) < 2 {
				p.tip = append(p.tip, i)
			}
		}
		p.tips++
		p.score -= tipCost
	case "next":
		if g.phase != phaseReveal || a.Round != g.round || p.ready {
			return false
		}
		p.ready = true
		if g.all(ready) {
			g.next()
		}
	case "rematch":
		if g.phase != phaseOver || p.ready {
			return false
		}
		p.ready = true
		if g.all(ready) {
			g.start()
		}
	case "share":
		if seat != 0 || g.share == nil {
			return false
		}
		g.sharing = a.On
		g.share(a.On)
	case "audio":
		r := g.records.of(p.name)
		r.Quiet, r.NoMusic = a.Quiet, a.NoMusic
		g.saveRecords()
	case "lobby":
		if seat != 0 || g.phase != phaseOver && !g.solo {
			return false
		}
		g.disarm()
		g.phase = phaseLobby
		g.solo, g.knock = false, ""
		for i, s := range g.seats {
			if s == nil || s.send == nil {
				g.seats[i] = nil
			} else {
				s.ready = false
			}
		}
	default:
		return false
	}
	return true
}

func validRounds(n int) bool { return n == 8 || n == 16 || n == 24 }
func validSecs(n int) bool   { return n == 0 || n == 20 || n == 30 || n == 45 }

func validCount(n int) bool { return n == 10 || n == 20 || n == 30 }

// setSize is how many questions Claude writes in one go. Each set is saved
// before the next begins, so a failure loses one set at most.
const setSize = 10

// nextOrder asks for one set. It expects the lock.
func (g *game) nextOrder(topic, category string) order {
	o := order{Topic: topic, Count: setSize}
	for _, t := range g.lib.topics {
		if !strings.HasSuffix(t.Name, "(OTDB)") { // those stay as they came, unless the player names one
			o.Categories = append(o.Categories, t.Name)
		}
	}
	if _, t := g.lib.find(category); t != nil {
		o.Category = t.Name
		for _, q := range t.Qs {
			o.Have = append(o.Have, q.Text)
		}
	}
	return o
}

// expand asks Claude for questions in the background; play can go on meanwhile.
func (g *game) expand(topic string, count int) {
	g.writing, g.newsBad = true, false
	g.news = fmt.Sprintf("Claude is writing %d questions on %s and checking the facts. This takes a few minutes, and you can play meanwhile.", count, topic)
	o := g.nextOrder(topic, topic)
	go func() {
		added := 0
		for left := count - setSize; ; left -= setSize {
			name, qs, err := g.write(o)
			g.mu.Lock()
			if err != nil {
				g.news, g.newsBad = err.Error(), true
				if added > 0 {
					g.news = fmt.Sprintf("Added %d of %d questions to %s, and then it stopped: %s", added, count, o.Category, err)
				}
			} else {
				t, n, err := g.lib.add(name, qs)
				added += n
				g.news = fmt.Sprintf("Added %d questions to %s, which now has %d.", added, t.Name, len(t.Qs))
				if err != nil {
					g.news, g.newsBad = g.news+" They could not be saved, so they last only until you quit: "+err.Error(), true
				} else if left > 0 {
					g.news += fmt.Sprintf(" Claude is writing %d more.", left)
					o = g.nextOrder(topic, t.Name)
				}
			}
			g.writing = !g.newsBad && left > 0
			more := g.writing
			g.broadcast()
			g.mu.Unlock()
			if !more {
				return
			}
		}
	}()
}

func (g *game) start() {
	for _, p := range g.playing() {
		p.reset()
	}
	for i := range g.left {
		g.left[i] = g.rounds / boardSize
	}
	g.gave = "" // old news by the next lobby
	g.round = 1
	g.picker = 0
	if !g.solo {
		g.picker = g.first
		g.first = 1 - g.first
	}
	g.phase = phasePick
	g.disarm() // a pick has no time limit
}

func (g *game) ask(cat int) {
	g.left[cat]--
	g.q, g.qcat = g.lib.draw(g.board[cat]), cat
	copy(g.order[:], rand.Perm(4))
	for _, p := range g.playing() {
		p.choice, p.took, p.points, p.bonus, p.ready, p.tip = -1, 0, 0, false, false, nil
	}
	g.phase = phaseQuestion
	g.asked = time.Now()
	if g.secs > 0 {
		g.arm(time.Duration(g.secs) * time.Second)
	} else {
		g.disarm()
	}
}

func (g *game) correct() int {
	for i, o := range g.order {
		if o == 0 {
			return i
		}
	}
	panic("order is not a permutation")
}

func (g *game) reveal() {
	limit := time.Duration(g.secs) * time.Second
	for i, p := range g.playing() {
		c, r, topic := &p.cats[g.qcat], g.records.of(p.name), g.lib.topics[g.board[g.qcat]].Name
		c.Asked++
		all := r.Cats[topic]
		all.Asked++
		if p.choice >= 0 && limit > 0 {
			p.timed++
			p.timeMs += p.took.Milliseconds()
			r.Timed++
			r.TimeMs += p.took.Milliseconds()
		}
		if p.tip != nil {
			r.Tips++
		}
		switch {
		case p.choice == g.correct():
			c.Right++
			all.Right++
			p.marks = append(p.marks, 1)
			p.streak++
			p.best = max(p.best, p.streak)
			r.Streak = max(r.Streak, p.streak)
			p.points = basePoints
			if limit > 0 {
				p.points += int(speedPoints * (limit - p.took) / limit)
			}
			if i == g.picker && !g.solo { // alone, every pick is your own
				p.points += pickPoints
			}
			if !p.wedges[g.qcat] {
				p.wedges[g.qcat] = true
				if p.wedges == [boardSize]bool{true, true, true, true, true, true, true, true} {
					p.points += pieBonus
					p.bonus = true
				}
			}
			p.score += p.points
		case p.choice >= 0:
			p.marks = append(p.marks, 0)
			p.streak = 0
		default:
			p.marks = append(p.marks, -1)
			p.streak = 0
		}
		r.Cats[topic] = all
	}
	g.saveRecords()
	g.phase = phaseReveal
	g.startReveal()
}

func (g *game) next() {
	for _, p := range g.playing() {
		p.ready = false
	}
	if g.round == g.rounds {
		g.phase = phaseOver
		g.disarm()
		g.keepRecords()
		return
	}
	g.round++
	if !g.solo {
		g.picker = 1 - g.picker
	}
	g.phase = phasePick
	g.disarm() // a pick has no time limit
}

func (g *game) keepRecords() {
	if g.solo {
		p := g.seats[0]
		r := g.records.of(p.name)
		g.newBest = r.Alone == 0 || p.score > r.BestAlone
		if g.newBest {
			r.BestAlone = p.score
		}
		r.Alone++
		g.saveRecords()
		return
	}
	for i, p := range g.seats {
		r, other := g.records.of(p.name), g.seats[1-i].score
		switch {
		case p.score > other:
			r.Wins++
		case p.score < other:
			r.Losses++
		default:
			r.Ties++
		}
		r.Best = max(r.Best, p.score)
	}
	g.saveRecords()
}

func (g *game) saveRecords() {
	if err := g.records.save(); err != nil {
		log.Println("could not save the records:", err)
	}
}

func (g *game) setProgress(s string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.inviteNews = s
	g.broadcast()
}

// setAlone says whether this table is only for playing alone.
func (g *game) setAlone(on bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.alone = on
	g.broadcast()
}

func (g *game) setPermanent(link string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.permanent != link {
		g.permanent = link
		g.broadcast()
	}
}

func (g *game) setInvite(url, problem string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.invite, g.inviteErr = url, problem
	g.broadcast()
}

// ---- what the clients see ----

type playerView struct {
	Name   string           `json:"name"`
	Here   bool             `json:"here"`
	Record record           `json:"record"`
	Tips   int              `json:"tips"`
	Tip    []int            `json:"tip"` // your own only, until the reveal
	Score  int              `json:"score"`
	Wedges [boardSize]bool  `json:"wedges"`
	Cats   [boardSize]tally `json:"cats"`
	Streak int              `json:"streak"`
	Best   int              `json:"best"`
	AvgMs  int64            `json:"avgMs"`
	Marks  []int            `json:"marks"`
	Locked bool             `json:"locked"`
	Ready  bool             `json:"ready"`
	// Reveal only:
	Choice int   `json:"choice"`
	TookMs int64 `json:"tookMs"`
	Points int   `json:"points"`
	Bonus  bool  `json:"bonus"`
}

type questionView struct {
	Cat     int       `json:"cat"`
	Text    string    `json:"text"`
	Options [4]string `json:"options"`
	Correct int       `json:"correct"` // -1 until the reveal
	Note    string    `json:"note"`
}

type topicView struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	Slot  int    `json:"slot"` // on the board, or -1
}

type view struct {
	T          string         `json:"t"`
	You        int            `json:"you"`
	Phase      string         `json:"phase"`
	Categories []string       `json:"categories"` // the board
	Library    []topicView    `json:"library"`    // lobby only, for the host
	Writing    bool           `json:"writing"`
	News       string         `json:"news"`
	NewsBad    bool           `json:"newsBad"`
	Sharing    bool           `json:"sharing"`
	Gave       string         `json:"gave"` // to the guest
	Left       [boardSize]int `json:"left"`
	Rounds     int            `json:"rounds"`
	Secs       int            `json:"secs"`
	Round      int            `json:"round"`
	Picker     int            `json:"picker"`
	RemainMs   int64          `json:"remainMs"` // -1 when no clock is running
	Players    [2]*playerView `json:"players"`
	Solo       bool           `json:"solo"`
	Alone      bool           `json:"alone"`
	Knock      string         `json:"knock"`
	NewBest    bool           `json:"newBest"`
	Question   *questionView  `json:"question"`
	Invite     string         `json:"invite"`
	InviteErr  string         `json:"inviteErr"`
	InviteNews string         `json:"inviteNews"`
	Permanent  string         `json:"permanent"`
}

func (g *game) broadcast() {
	for seat, p := range g.seats {
		if p != nil && p.send != nil {
			p.send(g.view(seat))
		}
	}
}

func (g *game) view(seat int) view {
	v := view{T: "state", You: seat, Phase: g.phase, Categories: []string{}, Left: g.left,
		Rounds: g.rounds, Secs: g.secs, Round: g.round, Picker: g.picker, RemainMs: -1,
		Solo: g.solo, Alone: g.alone, Knock: g.knock, NewBest: g.newBest && g.phase == phaseOver}
	if !g.deadline.IsZero() {
		v.RemainMs = max(0, time.Until(g.deadline).Milliseconds())
	}
	if seat == 0 {
		v.Invite, v.InviteErr, v.InviteNews, v.Permanent = g.invite, g.inviteErr, g.inviteNews, g.permanent
		if g.phase == phaseLobby {
			v.Writing, v.News, v.NewsBad, v.Sharing = g.writing, g.news, g.newsBad, g.sharing
			for i, t := range g.lib.topics {
				v.Library = append(v.Library, topicView{t.Name, len(t.Qs), slices.Index(g.board, i)})
			}
		}
	}
	if seat == 1 && g.phase == phaseLobby {
		v.Gave = g.gave
	}
	for _, i := range g.board {
		v.Categories = append(v.Categories, g.lib.topics[i].Name)
	}
	open := g.phase == phaseReveal
	for i, p := range g.seats {
		if p == nil {
			continue
		}
		pv := &playerView{Name: p.name, Here: p.send != nil, Record: g.records.of(p.name).copy(), Tips: p.tips, Score: p.score,
			Wedges: p.wedges, Cats: p.cats, Streak: p.streak, Best: p.best,
			Marks: append([]int{}, p.marks...), Locked: p.choice >= 0, Ready: p.ready, Choice: -1}
		if p.timed > 0 {
			pv.AvgMs = p.timeMs / int64(p.timed)
		}
		if open || i == seat {
			pv.Choice, pv.Tip = p.choice, p.tip
		}
		if open {
			pv.TookMs, pv.Points, pv.Bonus = p.took.Milliseconds(), p.points, p.bonus
		}
		v.Players[i] = pv
	}
	if g.phase == phaseQuestion || open {
		q := &questionView{Cat: g.qcat, Text: g.q.Text, Correct: -1}
		for i, o := range g.order {
			q.Options[i] = g.q.Options[o]
		}
		if open {
			q.Correct, q.Note = g.correct(), g.q.Note
		}
		v.Question = q
	}
	return v
}
