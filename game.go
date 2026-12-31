package main

import (
	"cmp"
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

// maxPlayers is how many can play, the host included.
const maxPlayers = 8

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
	marks  []int // one per round, see below
	choice int   // for the current question, -1 is none
	took   time.Duration
	points int
	bonus  bool // completed the pie this round
	ready  bool
	tips   int
	tip    []int // the two shown positions that the tip ruled out

	seen time.Time // when they last did anything
	gone time.Time // when they lost the connection, if send is nil
	out  bool      // nobody waits for them: they left, or do not react
	in   bool      // the current question counts for them
}

const (
	markRight  = 1
	markWrong  = 0
	markNone   = -1 // no answer
	markAbsent = -2 // not there for the question, so it does not count
)

func (p *player) reset() {
	*p = player{id: p.id, name: p.name, send: p.send, kick: p.kick, choice: -1, seen: p.seen, gone: p.gone, out: p.out}
}

// asked is how many questions this player was there for.
func (p *player) asked() (n int) {
	for _, m := range p.marks {
		if m != markAbsent {
			n++
		}
	}
	return n
}

// game holds one table. Seat 0 is the host. Every exported action takes the
// lock; timers carry the generation they were set in, so a late one is a no-op.
type game struct {
	mu       sync.Mutex
	lib      *library
	write    func(order) (string, []question, error) // asks Claude
	writing  bool
	news     string // how the last request to Claude went
	newsBad  bool
	sharing  bool               // swap added questions with the guests' apps
	share    func(bool)         // remembers that setting
	sending  credit             // whether and how Claude's questions go to Polymath
	send     func(credit)       // remembers that
	browse   func(string) error // opens a page in the player's own browser
	wrote    []pack             // by Claude since we began, and not sent yet
	gave     map[string]string  // what each guest's app got, by lower-case name
	records  *records
	seats    [maxPlayers]*player
	solo     bool     // this game is for seat 0 alone
	alone    bool     // nobody can join yet, because we are not hosting
	knock    []string // who wants to join, but has to wait for the end of a solo game
	newBest  bool     // the solo game that just ended was the best so far
	early    bool     // the game was ended before the last round
	phase    string
	rounds   int
	secs     int // per question; 0 is no limit, and then speed earns nothing
	round    int // 1-based
	picker   int
	easy     bool  // easier questions, or the hard ones
	board    []int // topics in play; boardSize of them once a game starts
	other    []int // the board for the other difficulty
	first    int   // the seat that picks first; moves on with each game
	left     [boardSize]int
	q        question
	qcat     int    // its place on the board
	order    [4]int // order[i] is the index in q.Options shown at position i
	asked    time.Time
	deadline time.Time // of the current phase; zero when there is none
	gen      int
	moved    time.Time // when somebody last brought the game forward
	watching int       // generation of the timer in watch

	invite    string // for the local network
	inviteErr string
	permanent string // the link that works for every game
	online    bool   // friends can get through to us
	offline   bool   // that is taking too long
	named     string // the name under which friends can ask to join
	requests  []requestView
	meet      *meetView  // the friend we look for
	near      []nearView // friends with a game of their own
	away      string     // where the host's window has to go: to a friend's game
	opened    time.Time  // when we last began to host
	hostLeft  time.Time  // when the host's window went away

	admit func(id string, yes bool)
	hop   func(id string) // to a friend's game
	open  func()          // lets others in after a game alone

	revealTime time.Duration
	holdFor    time.Duration // how long the game waits for a lost connection
	idleFor    time.Duration // how long for somebody who does not react
}

// What the two kinds of game start with. Our own questions are hard, except for
// those about sports and half of those about the US government.
var (
	hardBoard = []string{"History", "Science", "US Government", "Art & Music", "Literature", "Geography", "Ideas", "Sports (OTDB)"}
	easyBoard = []string{"General (OTDB)", "Film (OTDB)", "Geography (OTDB)", "Science (OTDB)",
		"Animals (OTQA)", "Music (OTQA)", "Sports", "US Government"}
)

func newGame(l *library, r *records) *game {
	g := &game{lib: l, records: r, phase: phaseLobby, rounds: 16, secs: 30, first: rand.IntN(2),
		revealTime: 60 * time.Second, holdFor: 20 * time.Second, idleFor: 90 * time.Second}
	board := func(names []string, easy bool) (topics []int) {
		for _, name := range names {
			if i, t := l.find(name); t != nil && t.count(easy) >= minQuestions {
				topics = append(topics, i)
			}
		}
		return topics
	}
	g.board, g.other = board(hardBoard, false), board(easyBoard, true)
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

const (
	tableFull = -1
	hostBusy  = -2 // with a solo game
)

// place finds the seat for a guest: their own from before, or a free one. The
// name on a player's own link is enough to move to another computer.
func (g *game) place(id, name string, own bool) int {
	free := tableFull
	for i, p := range g.seats {
		switch {
		case i == 0:
		case p == nil:
			if free == tableFull {
				free = i
			}
		case p.id == id:
			return i
		}
	}
	for i, p := range g.seats {
		if i > 0 && p != nil && strings.EqualFold(p.name, name) && (own || p.send == nil) {
			return i
		}
	}
	return free
}

// freeName tells two players with the same name apart, because records go by
// name.
func (g *game) freeName(seat int, name string) string {
	taken := func(s string) bool {
		for i, p := range g.seats {
			if i != seat && p != nil && strings.EqualFold(p.name, s) {
				return true
			}
		}
		return false
	}
	full := name
	for n := 2; taken(full); n++ {
		full = fmt.Sprintf("%s %d", name, n)
	}
	return full
}

// join seats a connection. It returns the seat, or one of the above. own says
// that the player came by their own link.
func (g *game) join(host bool, id, name string, own bool, send func(any), kick func()) (int, *player) {
	g.mu.Lock()
	defer g.mu.Unlock()
	seat := 0
	if host {
		name = cleanName(name, "Host")
	} else {
		name = cleanName(name, "Guest")
		if g.solo {
			if !slices.Contains(g.knock, name) && len(g.knock) < maxPlayers {
				g.knock = append(g.knock, name)
				g.broadcast()
			}
			return hostBusy, nil
		}
		if seat = g.place(id, name, own); seat == tableFull {
			return tableFull, nil
		}
	}
	p := g.seats[seat]
	if p != nil && p.send != nil {
		p.kick() // the same player from a newer window
	}
	if p == nil || g.phase == phaseLobby {
		p = &player{choice: -1}
		if g.phase != phaseLobby && g.phase != phaseOver { // late, but welcome
			for range g.done() {
				p.marks = append(p.marks, markAbsent)
			}
			p.ready = g.phase == phaseReveal // nothing for them to read
		}
	} else {
		// A new value, so that the old connection's leave() cannot match it.
		c := *p
		p = &c
	}
	p.id, p.name, p.send, p.kick = id, g.freeName(seat, name), send, kick
	p.seen, p.out = time.Now(), false
	g.seats[seat] = p
	g.settle()
	g.broadcast()
	return seat, p
}

// done is the number of questions already revealed in this game.
func (g *game) done() int {
	if g.phase == phaseReveal || g.phase == phaseOver {
		return g.round
	}
	return g.round - 1
}

func (g *game) leave(seat int, p *player) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seats[seat] != p {
		return
	}
	p.send, p.kick, p.ready, p.gone = nil, nil, false, time.Now()
	if seat == 0 {
		g.hostLeft = p.gone
	}
	if g.phase == phaseLobby {
		g.seats[seat] = nil
	}
	g.settle()
	g.broadcast()
}

// ---- waiting for each other, and not forever ----

// blocks reports whether the game waits for the player in this seat.
func (g *game) blocks(seat int) bool {
	p := g.seats[seat]
	if p == nil || p.out {
		return false
	}
	switch g.phase {
	case phasePick:
		return seat == g.picker
	case phaseQuestion:
		return p.choice < 0
	case phaseReveal:
		return !p.ready
	}
	return false
}

// waiting returns the seats that hold up the game.
func (g *game) waiting() []int {
	seats := []int{}
	for i := range g.seats {
		if g.blocks(i) {
			seats = append(seats, i)
		}
	}
	return seats
}

// present counts the players that the game does wait for.
func (g *game) present() (n int) {
	for _, p := range g.seats {
		if p != nil && !p.out {
			n++
		}
	}
	return n
}

// patience says until when this player counts as present without doing
// anything. It is endless while they keep nobody waiting.
func (g *game) patience(seat int) (time.Time, bool) {
	p := g.seats[seat]
	if p == nil || p.out || g.phase == phaseLobby || g.phase == phaseOver || g.present() < 2 {
		return time.Time{}, false
	}
	if p.send == nil {
		return p.gone.Add(g.holdFor), true
	}
	if !g.blocks(seat) || g.phase != phasePick && (g.secs > 0 || len(g.waiting()) == g.present()) {
		return time.Time{}, false // the clock takes care of it, or everybody is thinking
	}
	since := g.moved
	if p.seen.After(since) {
		since = p.seen
	}
	return since.Add(g.idleFor), true
}

// watch sets a timer for the next player whose time is up.
func (g *game) watch() {
	g.watching++
	gen := g.watching
	var next time.Time
	for i := range g.seats {
		if t, ok := g.patience(i); ok && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	if next.IsZero() {
		return
	}
	time.AfterFunc(max(0, time.Until(next)), func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.watching != gen {
			return
		}
		var late []*player // all at once, since each one changes who waits for whom
		for i, p := range g.seats {
			if t, ok := g.patience(i); ok && !time.Now().Before(t) {
				late = append(late, p)
			}
		}
		for _, p := range late {
			p.out = true
		}
		g.settle()
		g.broadcast()
	})
}

// settle moves the game on when nobody is left to wait for.
func (g *game) settle() {
	if g.present() == 0 {
		return
	}
	switch g.phase {
	case phasePick:
		if !g.blocks(g.picker) {
			g.picker = g.from(g.picker + 1)
			g.moved = time.Now()
		}
	case phaseQuestion:
		if len(g.waiting()) == 0 {
			g.reveal()
		}
	case phaseReveal:
		if len(g.waiting()) == 0 {
			g.next()
		}
	case phaseOver:
		here, ready := 0, 0
		for _, p := range g.seats {
			if p != nil && p.send != nil {
				here++
				if p.ready {
					ready++
				}
			}
		}
		if ready == here && (here > 1 || g.solo && here == 1) {
			g.start()
		}
	}
}

// from returns the first seat from this one on whose player is present.
func (g *game) from(seat int) int {
	for i := range maxPlayers {
		if s := (seat + i) % maxPlayers; g.seats[s] != nil && !g.seats[s].out {
			return s
		}
	}
	return 0
}

// startReveal gives the players a while to read the note, or as long as they
// like in a game without a time limit.
func (g *game) startReveal() {
	if g.secs > 0 {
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
		others := g.present()
		if others == 0 {
			g.disarm() // everybody is gone: wait
			break
		}
		for _, p := range g.seats {
			// Not a sign of life for the whole question and all this time.
			if p != nil && !p.out && !p.ready && p.seen.Before(g.asked) && others > 1 {
				p.out = true
				others--
			}
		}
		g.next()
	default:
		return
	}
	g.broadcast()
}

type action struct {
	T       string `json:"t"`
	Rounds  int    `json:"rounds"`
	Secs    int    `json:"secs"`
	Cat     int    `json:"cat"`
	Choice  int    `json:"choice"`
	Round   int    `json:"round"`
	Topic   string `json:"topic"`
	Count   int    `json:"count"`
	Seat    int    `json:"seat"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Contact string `json:"contact"`

	Quiet   bool `json:"quiet"`
	NoMusic bool `json:"noMusic"`
	On      bool `json:"on"`
}

func (g *game) act(seat int, p *player, a action) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seats[seat] != p {
		return
	}
	_, told := g.patience(seat) // their window shows how long the game waits
	back := p.out
	p.seen, p.out = time.Now(), false
	if g.apply(seat, p, a) || back || told {
		g.broadcast()
	}
}

// apply reports whether the action was legal, and so changed something.
func (g *game) apply(seat int, p *player, a action) bool {
	switch a.T {
	case "config":
		if seat != 0 || g.phase != phaseLobby || !validRounds(a.Rounds) || !validSecs(a.Secs) {
			return false
		}
		g.rounds, g.secs = a.Rounds, a.Secs
	case "level":
		if seat != 0 || g.phase != phaseLobby || g.easy == a.On {
			return false
		}
		g.easy = a.On
		g.board, g.other = g.other, g.board
	case "board": // put a category on the board, or take it off
		if seat != 0 || g.phase != phaseLobby || a.Cat < 0 || a.Cat >= len(g.lib.topics) {
			return false
		}
		if i := slices.Index(g.board, a.Cat); i >= 0 {
			g.board = slices.Delete(g.board, i, i+1)
		} else if len(g.board) < boardSize && g.lib.topics[a.Cat].count(g.easy) >= minQuestions {
			g.board = append(g.board, a.Cat)
		} else {
			return false
		}
	case "random":
		if seat != 0 || g.phase != phaseLobby {
			return false
		}
		g.board = g.deal()
	case "write": // only the host may spend the host's Claude account
		topic := shorten(a.Topic, 80)
		if seat != 0 || g.phase != phaseLobby || g.writing || g.write == nil || topic == "" || !validCount(a.Count) {
			return false
		}
		g.expand(topic, a.Count)
	case "start": // whoever is not here yet can join later
		if seat != 0 || g.alone || g.solo || g.phase != phaseLobby && g.phase != phaseOver || len(g.board) != boardSize {
			return false
		}
		g.start()
	case "skip":
		if seat != 0 || a.Seat <= 0 || a.Seat >= maxPlayers || !g.blocks(a.Seat) {
			return false
		}
		g.seats[a.Seat].out = true
		g.settle()
	case "finish": // for the host, or for the last one here
		if g.solo || g.phase == phaseLobby || g.phase == phaseOver || seat != 0 && g.present() > 1 {
			return false
		}
		g.early = g.round < g.rounds || g.phase != phaseReveal
		g.finish()
	case "admit": // or turn away
		if seat != 0 || g.admit == nil {
			return false
		}
		go g.admit(a.ID, a.On) // it needs our lock
		return false
	case "hop":
		if seat == 0 && g.hop != nil {
			go g.hop(a.ID)
		}
		return false
	case "awake": // act has noted it
		return false
	case "solo":
		if seat != 0 || g.phase != phaseLobby || g.present() > 1 || len(g.board) != boardSize {
			return false
		}
		g.solo = true
		g.start()
	case "pick":
		if g.phase != phasePick || seat != g.picker ||
			a.Cat < 0 || a.Cat >= boardSize || g.left[a.Cat] == 0 {
			return false
		}
		g.ask(a.Cat)
	case "answer":
		if g.phase != phaseQuestion || a.Round != g.round || p.choice >= 0 || a.Choice < 0 || a.Choice > 3 || slices.Contains(p.tip, a.Choice) {
			return false
		}
		p.choice, p.in, g.moved = a.Choice, true, time.Now()
		p.took = time.Since(g.asked)
		if g.secs > 0 {
			p.took = min(p.took, time.Duration(g.secs)*time.Second)
		}
		g.settle()
	case "tip":
		if g.phase != phaseQuestion || a.Round != g.round || p.choice >= 0 || p.tip != nil {
			return false
		}
		for _, i := range rand.Perm(4) {
			if i != g.correct() && len(p.tip) < 2 {
				p.tip = append(p.tip, i)
			}
		}
		p.in = true
		p.tips++
		p.score -= tipCost
	case "next":
		if g.phase != phaseReveal || a.Round != g.round || p.ready {
			return false
		}
		p.ready, g.moved = true, time.Now()
		g.settle()
	case "rematch":
		if g.phase != phaseOver || p.ready {
			return false
		}
		p.ready = true
		g.settle()
	case "share":
		if seat != 0 || g.share == nil {
			return false
		}
		g.sharing = a.On
		g.share(a.On)
	case "sending":
		if seat != 0 || g.send == nil {
			return false
		}
		g.sending = newCredit(a.On, a.Name, a.Contact)
		g.send(g.sending)
	case "send":
		i := slices.IndexFunc(g.wrote, func(p pack) bool { return p.Topic == a.Topic })
		if seat != 0 || !g.sending.On || g.browse == nil || i < 0 || len(g.wrote[i].Questions) < minToSend {
			return false
		}
		page := g.sending.form(a.Topic)
		if err := g.browse(page); err != nil {
			g.news, g.newsBad = "The form could not be opened. Open this address yourself: "+page, true
			break
		}
		g.news, g.newsBad = fmt.Sprintf("The questions on %s are copied, and a form is open in your browser. Paste them into the empty box there, and send it. You need a free GitHub account.", a.Topic), false
	case "audio":
		r := g.records.of(p.name)
		r.Quiet, r.NoMusic = a.Quiet, a.NoMusic
		g.saveRecords()
	case "lobby":
		if seat != 0 || g.phase != phaseOver && !g.solo && g.knock == nil {
			return false
		}
		if g.knock != nil && g.open != nil {
			go g.open()
		}
		g.disarm()
		g.phase = phaseLobby
		g.solo, g.knock = false, nil
		g.clear()
	default:
		return false
	}
	return true
}

// deal fills a board at random from all categories with enough questions of the
// chosen kind. Science, Science (OTDB) and Science (OTQA) are one subject, of
// which it takes a second only if there are too few others.
//
// The less the players at the table have seen of a category, the likelier it is:
// one that is new to all of them has three times the weight of one with two
// questions for each, which is what a game of 16 rounds asks.
func (g *game) deal() []int {
	var all, board, more []int
	place := map[int]float64{}
	for i, t := range g.lib.topics {
		if t.count(g.easy) < minQuestions {
			continue
		}
		asked, players := 0, 0
		for _, p := range g.seats {
			if p != nil && p.send != nil {
				asked += g.records.of(p.name).Cats[t.Name].Asked
				players++
			}
		}
		// Sorting by exponential random numbers draws by weight, here 1/(1+asked).
		place[i] = rand.ExpFloat64() * (1 + float64(asked)/float64(max(1, players)))
		all = append(all, i)
	}
	slices.SortFunc(all, func(a, b int) int { return cmp.Compare(place[a], place[b]) })
	taken := map[string]bool{}
	for _, i := range all {
		subject, _, _ := strings.Cut(g.lib.topics[i].Name, " (")
		if taken[subject] {
			more = append(more, i)
		} else {
			board = append(board, i)
		}
		taken[subject] = true
	}
	board = append(board, more...)
	return board[:min(boardSize, len(board))]
}

func validRounds(n int) bool { return n == 8 || n == 16 || n == 24 }
func validSecs(n int) bool   { return n == 0 || n == 20 || n == 30 || n == 45 || n == 60 }

func validCount(n int) bool { return n == 10 || n == 20 || n == 30 }

// setSize is how many questions Claude writes in one go. Each set is saved
// before the next begins, so a failure loses one set at most.
const setSize = 10

// maxHave is how many of a category's questions Claude is shown, latest first
// to stay. The largest categories have thousands, and each one costs money.
const maxHave = 500

// nextOrder asks for one set. It expects the lock.
func (g *game) nextOrder(topic, category string) order {
	o := order{Topic: topic, Count: setSize}
	for _, t := range g.lib.topics {
		if !strings.HasSuffix(t.Name, "(OTDB)") && !strings.HasSuffix(t.Name, "(OTQA)") && !strings.HasSuffix(t.Name, "(Claude)") { // those stay as they came, unless the player names one
			o.Categories = append(o.Categories, t.Name)
		}
	}
	if _, t := g.lib.find(category); t != nil {
		o.Category = t.Name
		for _, q := range t.Qs[max(0, len(t.Qs)-maxHave):] {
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
				g.keep(t, n)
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

// clear takes those who left off the table, and readies the rest.
func (g *game) clear() {
	for i, p := range g.seats {
		if p != nil && p.send == nil {
			g.seats[i] = nil
		} else if p != nil {
			p.reset()
		}
	}
}

func (g *game) start() {
	g.clear()
	for i := range g.left {
		g.left[i] = g.rounds / boardSize
	}
	g.gave = nil // old news by the next lobby
	g.round, g.early = 1, false
	g.picker = g.from(g.first)
	g.first = g.picker + 1
	g.phase, g.moved = phasePick, time.Now()
	g.disarm() // a pick has no time limit
}

func (g *game) ask(cat int) {
	g.left[cat]--
	g.q, g.qcat = g.lib.draw(g.board[cat], g.easy), cat
	copy(g.order[:], rand.Perm(4))
	for _, p := range g.seats {
		if p != nil {
			p.choice, p.took, p.points, p.bonus, p.ready, p.tip, p.in = -1, 0, 0, false, false, nil, !p.out
		}
	}
	g.phase = phaseQuestion
	g.asked = time.Now()
	g.moved = g.asked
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
	n := 0
	for _, p := range g.seats {
		if p != nil && p.in {
			n++
		}
	}
	for i, p := range g.seats {
		if p == nil {
			continue
		}
		if !p.in {
			p.marks = append(p.marks, markAbsent)
			continue
		}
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
			p.marks = append(p.marks, markRight)
			p.streak++
			p.best = max(p.best, p.streak)
			r.Streak = max(r.Streak, p.streak)
			p.points = basePoints
			if limit > 0 {
				p.points += int(speedPoints * (limit - p.took) / limit)
			}
			if i == g.picker && n > 1 { // alone, every pick is your own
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
			p.marks = append(p.marks, markWrong)
			p.streak = 0
		default:
			p.marks = append(p.marks, markNone)
			p.streak = 0
		}
		r.Cats[topic] = all
	}
	g.saveRecords()
	g.phase, g.moved = phaseReveal, time.Now()
	g.startReveal()
}

func (g *game) next() {
	for _, p := range g.seats {
		if p != nil {
			p.ready = false
		}
	}
	if g.round == g.rounds {
		g.finish()
		return
	}
	g.round++
	g.picker = g.from(g.picker + 1)
	g.phase, g.moved = phasePick, time.Now()
	g.disarm() // a pick has no time limit
}

// finish shows the final stats.
func (g *game) finish() {
	for _, p := range g.seats {
		if p != nil {
			p.ready = false
		}
	}
	g.phase = phaseOver
	g.disarm()
	if !g.early {
		g.keepRecords()
	}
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
	// A result needs somebody to play against, and being there for at least
	// half of the questions.
	var ps []*player
	for _, p := range g.seats {
		if p != nil && 2*p.asked() >= g.rounds {
			ps = append(ps, p)
		}
	}
	if len(ps) < 2 {
		return
	}
	top, tops := ps[0].score, 0
	for _, p := range ps {
		top = max(top, p.score)
	}
	for _, p := range ps {
		if p.score == top {
			tops++
		}
	}
	for _, p := range ps {
		r := g.records.of(p.name)
		switch {
		case p.score < top:
			r.Losses++
		case tops > 1:
			r.Ties++
		default:
			r.Wins++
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

// setOnline says whether friends can get through to us, and if not, whether
// it is time to say so.
func (g *game) setOnline(on, late bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.online != on || g.offline != late {
		g.online, g.offline = on, late
		g.broadcast()
	}
}

type requestView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Number string `json:"number"`
}

func (g *game) setRequests(list []requestView) {
	slices.SortFunc(list, func(a, b requestView) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	g.mu.Lock()
	defer g.mu.Unlock()
	if !slices.Equal(list, g.requests) {
		g.requests = list
		g.broadcast()
	}
}

func (g *game) setApp(admit func(id string, yes bool), hop func(id string), open func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.admit, g.hop, g.open = admit, hop, open
}

// company says whether the host's window is there, how many guests are, and
// whether the table is for the host alone. A short gap does not count.
func (g *game) company() (here bool, guests int, alone bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	h := g.seats[0]
	here = h != nil && h.send != nil || time.Since(g.hostLeft) < 8*time.Second || time.Since(g.opened) < 15*time.Second
	return here, g.guests(), g.solo || g.alone
}

func (g *game) guests() (n int) {
	for _, p := range g.seats[1:] {
		if p != nil && p.send != nil {
			n++
		}
	}
	return n
}

// free says whether the host can leave without letting anybody down.
func (g *game) free() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.solo && !g.alone && g.guests() == 0 && (g.phase == phaseLobby || g.phase == phaseOver)
}

// deserted names the guests who sit here while the host is elsewhere. left
// says that we know this; a browser may keep the connection of a page that the
// host has left for a while.
func (g *game) deserted(left bool) (names []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if h := g.seats[0]; !left && h != nil && h.send != nil {
		return nil
	}
	for _, p := range g.seats[1:] {
		if p != nil && p.send != nil {
			names = append(names, p.name)
		}
	}
	return names
}

// host makes this a table for others too.
func (g *game) host(sharing bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.alone, g.sharing, g.away, g.opened = false, sharing, "", time.Now()
	if !g.solo {
		g.knock = nil
	}
	g.broadcast()
}

func (g *game) isAlone() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.alone }
func (g *game) going() bool   { g.mu.Lock(); defer g.mu.Unlock(); return g.away != "" }

func (g *game) setGo(url string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.away != url {
		g.away = url
		g.broadcast()
	}
}

func (g *game) setMeet(m *meetView) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if (m == nil) != (g.meet == nil) || m != nil && *m != *g.meet {
		g.meet = m
		g.broadcast()
	}
}

func (g *game) setNear(list []nearView) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !slices.Equal(list, g.near) {
		g.near = list
		g.broadcast()
	}
}

// reach says whether friends can get through to us, or that it takes too long.
func (g *game) reach() (online, offline bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.online, g.offline
}

// knocks notes somebody who wants to join while the host plays alone.
func (g *game) knocks(name string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if (g.solo || g.alone) && !slices.Contains(g.knock, name) && len(g.knock) < maxPlayers {
		g.knock = append(g.knock, name)
		g.broadcast()
	}
}

func (g *game) setNamed(name string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.named != name {
		g.named = name
		g.broadcast()
	}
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
	Out    bool             `json:"out"` // skipped until they are back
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
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"` // of the chosen difficulty
	Slot  int    `json:"slot"`  // on the board, or -1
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
	Sending    *credit        `json:"sending"` // for the host
	Ready      []readyView    `json:"ready"`   // to be sent to Polymath
	Gave       string         `json:"gave"`    // to this guest
	Easy       bool           `json:"easy"`
	Left       [boardSize]int `json:"left"`
	Rounds     int            `json:"rounds"`
	Secs       int            `json:"secs"`
	Round      int            `json:"round"`
	Picker     int            `json:"picker"`
	RemainMs   int64          `json:"remainMs"` // -1 when no clock is running
	Waiting    []int          `json:"waiting"`  // the seats that hold up the game
	IdleMs     int64          `json:"idleMs"`   // until it goes on without you; -1 when it does not
	Early      bool           `json:"early"`
	Solo       bool           `json:"solo"`
	Alone      bool           `json:"alone"`
	Knock      string         `json:"knock"`
	NewBest    bool           `json:"newBest"`
	Question   *questionView  `json:"question"`
	Invite     string         `json:"invite"`
	InviteErr  string         `json:"inviteErr"`
	Permanent  string         `json:"permanent"`
	Online     bool           `json:"online"`
	Offline    bool           `json:"offline"`
	Named      string         `json:"named"`
	Requests   []requestView  `json:"requests"`
	Meet       *meetView      `json:"meet"`
	Near       []nearView     `json:"near"`
	Go         string         `json:"go,omitempty"`

	Players [maxPlayers]*playerView `json:"players"` // nil for a free seat
}

func (g *game) broadcast() {
	g.watch() // whatever changed may change who is waited for
	for seat, p := range g.seats {
		if p != nil && p.send != nil {
			p.send(g.view(seat))
		}
	}
}

func (g *game) view(seat int) view {
	v := view{T: "state", You: seat, Phase: g.phase, Categories: []string{}, Left: g.left,
		Rounds: g.rounds, Secs: g.secs, Round: g.round, Picker: g.picker, RemainMs: -1,
		Easy: g.easy, Waiting: g.waiting(), IdleMs: -1, Early: g.early && g.phase == phaseOver, Permanent: g.permanent,
		Solo: g.solo, Alone: g.alone, Knock: strings.Join(g.knock, ", "), NewBest: g.newBest && g.phase == phaseOver}
	if !g.deadline.IsZero() {
		v.RemainMs = max(0, time.Until(g.deadline).Milliseconds())
	}
	if t, ok := g.patience(seat); ok {
		v.IdleMs = max(0, time.Until(t).Milliseconds())
	}
	if seat == 0 {
		v.Invite, v.InviteErr = g.invite, g.inviteErr
		v.Online, v.Offline, v.Named, v.Requests = g.online, g.offline, g.named, g.requests
		v.Meet, v.Near, v.Go = g.meet, g.near, g.away
		if g.phase == phaseLobby {
			v.Writing, v.News, v.NewsBad, v.Sharing = g.writing, g.news, g.newsBad, g.sharing
			sending := g.sending
			v.Sending = &sending
			if g.sending.On && !g.writing {
				for _, p := range g.wrote {
					v.Ready = append(v.Ready, readyView{p.Topic, len(p.Questions), g.sending.pack(p)})
				}
			}
			for i, t := range g.lib.topics {
				if n := t.count(g.easy); n > 0 {
					v.Library = append(v.Library, topicView{i, t.Name, n, slices.Index(g.board, i)})
				}
			}
		}
	}
	if g.phase == phaseLobby && g.seats[seat] != nil {
		v.Gave = g.gave[strings.ToLower(g.seats[seat].name)]
	}
	for _, i := range g.board {
		v.Categories = append(v.Categories, g.lib.topics[i].Name)
	}
	open := g.phase == phaseReveal
	seated := 0
	for _, p := range g.seats {
		if p != nil {
			seated++
		}
	}
	for i, p := range g.seats {
		if p == nil {
			continue
		}
		pv := &playerView{Name: p.name, Here: p.send != nil, Out: p.out, Record: g.records.of(p.name).copy(), Tips: p.tips, Score: p.score,
			Wedges: p.wedges, Cats: p.cats, Streak: p.streak, Best: p.best,
			Marks: append([]int{}, p.marks...), Locked: p.choice >= 0, Ready: p.ready, Choice: -1}
		if seated > 2 && i != seat {
			pv.Record.Cats = nil // not shown, and long
		}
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
