package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// party is a table with several players. saw(i) is what player i last got.
type party struct {
	*game
	t  *testing.T
	ps []*player
	vs []view
}

func gather(t *testing.T, n int) *party {
	p := &party{game: newGame(open(t, ""), loadRecords("")), t: t, ps: make([]*player, n), vs: make([]view, n)}
	for i := range n {
		p.sit(i, false)
	}
	return p
}

// sit seats player i, or brings them back.
func (p *party) sit(i int, own bool) {
	p.t.Helper()
	seat, q := p.join(i == 0, fmt.Sprint("id", i), fmt.Sprint("P", i), own, func(m any) { p.vs[i] = m.(view) }, func() {})
	if seat != i {
		p.t.Fatalf("player %d got seat %d", i, seat)
	}
	p.ps[i] = q
}

func (p *party) do(i int, a action) { p.act(i, p.ps[i], a) }

func (p *party) saw(i int) view {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.vs[i]
}

// until waits for something that a timer brings about.
func (p *party) until(what string, is func(view) bool) {
	p.t.Helper()
	for range 400 {
		if is(p.saw(0)) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	p.t.Fatal("never: ", what)
}

// round plays one question. Those in right know the answer, the rest do not.
func (p *party) round(who []int, right ...int) {
	p.t.Helper()
	v := p.saw(0)
	if v.Phase != phasePick || !slices.Contains(who, v.Picker) {
		p.t.Fatalf("round %d: %s, picker %d", v.Round, v.Phase, v.Picker)
	}
	p.do(v.Picker, action{T: "pick", Cat: slices.IndexFunc(v.Left[:], func(n int) bool { return n > 0 })})
	c := p.correct()
	for _, i := range who {
		if slices.Contains(right, i) {
			p.do(i, action{T: "answer", Round: v.Round, Choice: c})
		} else {
			p.do(i, action{T: "answer", Round: v.Round, Choice: (c + 1) % 4})
		}
	}
	if got := p.saw(0).Phase; got != phaseReveal {
		p.t.Fatalf("round %d is still at %s", v.Round, got)
	}
	for _, i := range who {
		p.do(i, action{T: "next", Round: v.Round})
	}
}

func TestEightPlayers(t *testing.T) {
	p := gather(t, maxPlayers)
	if seat, _ := p.join(false, "ninth", "Nina", false, func(any) {}, func() {}); seat != tableFull {
		t.Fatal("a ninth player got seat", seat)
	}
	p.do(0, action{T: "config", Rounds: 8, Secs: 0})
	p.do(0, action{T: "start"})
	all := []int{0, 1, 2, 3, 4, 5, 6, 7}
	picks := map[int]int{}
	for range 8 {
		picks[p.saw(0).Picker]++
		p.round(all, 3, 5)
	}
	if len(picks) != 8 {
		t.Fatal("not everybody got to pick:", picks)
	}
	v := p.saw(2)
	if v.Phase != phaseOver || v.Early {
		t.Fatal(v.Phase, v.Early)
	}
	// Both know everything, and each picked once, so they share the win.
	for i, q := range v.Players {
		want := [3]int{0, 1, 0}
		if i == 3 || i == 5 {
			want = [3]int{0, 0, 1}
		}
		if got := [3]int{q.Record.Wins, q.Record.Losses, q.Record.Ties}; got != want {
			t.Errorf("player %d: %v, want %v", i, got, want)
		}
		if (q.Record.Cats == nil) != (i != 2) {
			t.Error("the long statistics went to somebody who does not see them", i)
		}
	}
}

func TestStartEarlyAndJoinLate(t *testing.T) {
	p := gather(t, 1)
	p.do(0, action{T: "config", Rounds: 8, Secs: 0})
	p.do(0, action{T: "start"})
	p.round([]int{0}, 0)
	if got := p.ps[0].score; got != basePoints {
		t.Fatal("points for a pick that nobody could compete with:", got)
	}
	p.do(0, action{T: "pick", Cat: 1})
	p.ps, p.vs = append(p.ps, nil), append(p.vs, view{})
	p.sit(1, false) // in the middle of a question, which they can still answer
	p.do(0, action{T: "answer", Round: 2, Choice: p.correct()})
	if p.saw(0).Phase != phaseQuestion {
		t.Fatal("did not wait for the newcomer")
	}
	p.do(1, action{T: "answer", Round: 2, Choice: p.correct()})
	if m := p.saw(1).Players[1].Marks; !slices.Equal(m, []int{markAbsent, markRight}) {
		t.Fatal("marks", m)
	}
	p.do(0, action{T: "next", Round: 2})
	p.do(1, action{T: "next", Round: 2})
	if v := p.saw(0); v.Phase != phasePick || v.Picker != 1 {
		t.Fatal("the newcomer should pick next:", v.Phase, v.Picker)
	}
	for range 6 {
		p.round([]int{0, 1}, 1)
	}
	if v := p.saw(0); v.Phase != phaseOver || v.Players[1].Record.Wins != 1 || v.Players[0].Record.Losses != 1 {
		t.Fatalf("%s %+v", v.Phase, v.Players[1].Record)
	}
}

// Whoever leaves is skipped after a moment, in every phase, and may come back.
func TestLeaving(t *testing.T) {
	for _, secs := range []int{0, 30} {
		p := gather(t, 3)
		p.holdFor = 30 * time.Millisecond
		p.do(0, action{T: "config", Rounds: 8, Secs: secs})
		p.do(0, action{T: "start"})
		for p.saw(0).Picker != 2 {
			p.round([]int{0, 1, 2}, 0, 1, 2)
		}
		r := p.saw(0).Round
		p.leave(2, p.ps[2]) // on their own pick
		if v := p.saw(0); v.Picker != 2 || !slices.Equal(v.Waiting, []int{2}) {
			t.Fatal("gave up at once")
		}
		p.until("the pick moves on", func(v view) bool { return v.Picker != 2 })
		p.round([]int{0, 1}, 0)
		if m := p.saw(0).Players[2].Marks; m[r-1] != markAbsent {
			t.Fatal("a question they did not see counts:", m)
		}
		score := p.ps[2].score
		p.sit(2, false)
		if p.ps[2].score != score || p.ps[2].out {
			t.Fatal("came back as somebody else")
		}
		// In the middle of a question.
		p.do(p.saw(0).Picker, action{T: "pick", Cat: slices.IndexFunc(p.left[:], func(n int) bool { return n > 0 })})
		r = p.saw(0).Round
		p.do(0, action{T: "answer", Round: r, Choice: 0})
		p.do(1, action{T: "answer", Round: r, Choice: 0})
		p.leave(2, p.ps[2])
		p.until("the reveal comes", func(v view) bool { return v.Phase == phaseReveal })
		if m := p.saw(0).Players[2].Marks; m[r-1] != markNone {
			t.Fatal("leaving saved them from a miss:", m)
		}
		// While the others read the note.
		p.sit(2, false)
		p.do(0, action{T: "next", Round: r})
		p.do(1, action{T: "next", Round: r})
		p.leave(2, p.ps[2])
		p.until("the next round", func(v view) bool { return v.Round == r+1 })
		// Now everybody else goes too, and the last one ends it.
		p.leave(1, p.ps[1])
		p.until("the host is alone", func(v view) bool { return v.Picker == 0 && v.Players[1].Out })
		p.do(0, action{T: "finish"})
		v := p.saw(0)
		if v.Phase != phaseOver || !v.Early || v.Players[1] == nil || v.Players[2] == nil || v.Players[0].Record.Wins != 0 {
			t.Fatalf("%s, early %v, %+v", v.Phase, v.Early, v.Players)
		}
		p.do(0, action{T: "rematch"})
		if p.saw(0).Phase != phaseOver {
			t.Fatal("a rematch against nobody")
		}
		p.do(0, action{T: "lobby"})
		if v := p.saw(0); v.Phase != phaseLobby || v.Players[1] != nil || v.Players[2] != nil {
			t.Fatal("the lobby still shows those who left")
		}
	}
}

// Somebody who is connected but gone from the keyboard is skipped as well.
func TestWalkingAway(t *testing.T) {
	p := gather(t, 3)
	p.idleFor = 60 * time.Millisecond
	p.do(0, action{T: "config", Rounds: 8, Secs: 0})
	p.do(0, action{T: "start"})
	alive := func(i int, d time.Duration) {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			p.do(i, action{T: "awake"})
		}
	}
	for p.saw(0).Picker != 1 {
		p.do(p.saw(0).Picker, action{T: "pick", Cat: 0})
		r := p.saw(0).Round
		for i := range 3 {
			p.do(i, action{T: "answer", Round: r, Choice: 0})
		}
		for i := range 3 {
			p.do(i, action{T: "next", Round: r})
		}
	}
	if v := p.saw(1); v.IdleMs < 0 || p.saw(0).IdleMs >= 0 {
		t.Fatal("the wrong one is warned")
	}
	alive(1, 150*time.Millisecond)
	if p.saw(0).Picker != 1 {
		t.Fatal("skipped somebody who was only thinking")
	}
	p.until("the pick moves on", func(v view) bool { return v.Picker == 2 && v.Players[1].Out })
	r := p.saw(0).Round
	p.do(2, action{T: "pick", Cat: slices.IndexFunc(p.left[:], func(n int) bool { return n > 0 })})
	time.Sleep(120 * time.Millisecond)
	if v := p.saw(0); v.Phase != phaseQuestion || v.Players[0].Out || v.Players[2].Out {
		t.Fatal("while everybody is thinking, nobody is late")
	}
	p.do(1, action{T: "awake"})
	if p.saw(0).Players[1].Out {
		t.Fatal("did not notice that they are back")
	}
	p.do(0, action{T: "answer", Round: r, Choice: 0})
	p.do(1, action{T: "skip", Seat: 2})
	if p.saw(0).Players[2].Out {
		t.Fatal("a guest skipped somebody")
	}
	p.do(0, action{T: "skip", Seat: 2})
	p.do(0, action{T: "skip", Seat: 1})
	if v := p.saw(0); v.Phase != phaseReveal || !v.Players[2].Out {
		t.Fatal("the host could not skip:", v.Phase)
	}
	p.do(1, action{T: "finish"}) // they are back by this, so two are left
	if p.saw(0).Phase != phaseReveal {
		t.Fatal("a guest ended the game for the host")
	}
}

// In a game with a clock, only two players and no sign of life from one.
func TestWalkingAwayFromTheClock(t *testing.T) {
	p := gather(t, 2)
	p.do(0, action{T: "start"})
	p.do(p.saw(0).Picker, action{T: "pick", Cat: 0})
	p.mu.Lock()
	p.ps[1].seen = p.asked.Add(-time.Second)
	p.timeout() // of the question
	p.mu.Unlock()
	p.do(0, action{T: "next", Round: 1})
	p.mu.Lock()
	p.timeout() // of the reveal
	p.broadcast()
	p.mu.Unlock()
	if v := p.saw(0); v.Phase != phasePick || v.Picker != 0 || !v.Players[1].Out || v.Players[0].Out {
		t.Fatalf("%s, picker %d", v.Phase, v.Picker)
	}
}

func TestLevels(t *testing.T) {
	p := gather(t, 2)
	own := question{Text: "Mine?", Options: [4]string{"a", "b", "c", "d"}, Note: "n"}
	if _, _, err := p.lib.add("My own", []question{own, {Text: "2", Options: own.Options, Note: "n"}, {Text: "3", Options: own.Options, Note: "n"}}); err != nil {
		t.Fatal(err)
	}
	has := func(name string) bool {
		return slices.ContainsFunc(p.saw(0).Library, func(v topicView) bool { return v.Name == name && v.Count >= minQuestions })
	}
	p.do(1, action{T: "level", On: true})
	if p.saw(1).Easy {
		t.Fatal("the guest switched the difficulty")
	}
	p.do(0, action{T: "config", Rounds: 8, Secs: 0})
	if !has("My own") || !has("History") || has("Movies (OTQA)") || has("Sports") || !slices.Equal(p.saw(0).Categories, hardBoard) {
		t.Fatal("wrong categories in the hard game")
	}
	hard := p.saw(0).Categories
	p.do(0, action{T: "level", On: true})
	v := p.saw(1)
	if !v.Easy || !slices.Equal(v.Categories, easyBoard) || !has("My own") || has("History") || !has("Movies (OTQA)") {
		t.Fatal("wrong categories in the easier game:", v.Categories)
	}
	p.do(0, action{T: "level", On: false})
	if !slices.Equal(p.saw(0).Categories, hard) {
		t.Fatal("the hard board was lost")
	}
	// Whatever comes up is of the chosen difficulty.
	i, film := p.lib.find("Film (OTDB)")
	for _, easy := range []bool{false, true} {
		for range film.count(easy) {
			if q := p.lib.draw(i, easy); !q.in(easy) || strings.HasPrefix(q.Note, "Rated easy") != easy {
				t.Fatalf("easy is %v, but got %+v", easy, q)
			}
		}
	}
}

func TestOwnLink(t *testing.T) {
	const code = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	for link, want := range map[string]string{"": "", "/": "", "/Ann": "Ann", "/J%C3%B8rgen%20B": "Jørgen B", "/a/b": "no", "/%zz": "no"} {
		c, name, ok := readLink(" " + permanentSite + "#" + code + link + "\n")
		if ok != (want != "no") || ok && (c != code || name != want) {
			t.Error(link, c, name, ok)
		}
	}

	// Ann moves to another computer in the middle of a game, first with the
	// window still open on the old one.
	p := gather(t, 2)
	p.do(0, action{T: "start"})
	p.ps[1].score = 70
	kicked := false
	p.ps[1].kick = func() { kicked = true }
	seat, q := p.join(false, "elsewhere", "p1", true, func(any) {}, func() {})
	if seat != 1 || q.score != 70 || !kicked {
		t.Fatal("not recognised:", seat, q.score, kicked)
	}
	// Without the link it could be anybody, unless the seat is empty.
	if seat, q := p.join(false, "third", "P1", false, func(any) {}, func() {}); seat != 2 || q.name != "P1 2" {
		t.Fatal(seat, q.name)
	}
	p.leave(1, q)
	if seat, _ := p.join(false, "fourth", "P1", false, func(any) {}, func() {}); seat != 1 {
		t.Fatal("an empty seat was kept from its owner:", seat)
	}
	// Nobody gets the host's seat that way.
	if seat, q := p.join(false, "fifth", "P0", true, func(any) {}, func() {}); seat != 3 || q.name != "P0 2" {
		t.Fatal(seat, q.name)
	}
}

// A host with a second computer takes the link along, and the friends who only
// know the second computer's link still find it.
func TestAdopt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "me.json")
	first, second := loadMe(""), loadMe(path)
	second.setName("Will")
	before := second.Code
	second.remember(friend{"Ann", loadMe("").Code})
	ann := second.friends()[0].Code
	if err := second.adopt(permanentSite + "#" + ann); err == nil || !strings.Contains(err.Error(), "Ann") {
		t.Fatal("took a friend's link:", err)
	}
	if second.adopt("https://example.com/") == nil || second.adopt(permanentSite+"#"+before) == nil {
		t.Fatal("took a useless link")
	}
	if err := second.adopt(permanentSite + "#" + first.Code + "/Will"); err != nil {
		t.Fatal(err)
	}
	again := loadMe(path)
	tb := newTable(open(t, ""), loadRecords(""), again)
	if again.Code != first.Code || !tb.accepts(first.Code) || !tb.accepts(before) || tb.accepts(ann) || tb.accepts("") {
		t.Fatalf("%+v", again)
	}
}

func TestViewIsSmall(t *testing.T) {
	p := gather(t, maxPlayers)
	for i := range p.ps {
		for _, tp := range p.lib.topics {
			p.records.of(fmt.Sprint("P", i)).Cats[tp.Name] = tally{100, 50}
		}
	}
	p.do(0, action{T: "start"})
	b, err := json.Marshal(p.saw(1))
	if err != nil || len(b) > 12_000 {
		t.Fatal("each change sends", len(b), "bytes to each player", err)
	}
}
