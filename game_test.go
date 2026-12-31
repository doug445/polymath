package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func open(t *testing.T, dir string) *library {
	t.Helper()
	packs, memory := "", ""
	if dir != "" {
		packs, memory = filepath.Join(dir, "questions"), filepath.Join(dir, "seen.json")
	}
	l, err := openLibrary(packs, memory)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestBuiltinQuestions(t *testing.T) {
	l := open(t, "")
	if len(l.topics) < boardSize {
		t.Fatalf("only %d categories", len(l.topics))
	}
	seen := map[string]bool{}
	longest, total, hard, easy := 0, 0, 0, 0
	claude := 0
	for _, tp := range l.topics {
		// Enough for the longest game, or none at all.
		h, e := tp.count(false), tp.count(true)
		if h > 0 && h < 20 || e > 0 && e < 8 {
			t.Errorf("%s has only %d hard and %d easy questions", tp.Name, h, e)
		}
		// Packs that players sent come by themselves, so the README does not count them.
		sent := strings.HasSuffix(tp.Name, " (Claude)")
		if sent {
			claude++
		} else {
			hard, easy, total = hard+h, easy+e, total+len(tp.Qs)
		}
		for _, q := range tp.Qs {
			if seen[q.Text] {
				t.Errorf("asked twice: %s", q.Text)
			}
			seen[q.Text] = true
			if len(q.Options[0]) == max(len(q.Options[0]), len(q.Options[1]), len(q.Options[2]), len(q.Options[3])) {
				longest++
			}
		}
	}
	t.Logf("the right answer is the longest one in %d of %d questions", longest, total)
	if total != 41282 || len(l.topics)-claude != 53 || hard != 5478 || easy != 35804 {
		t.Errorf("%d questions in %d categories, %d hard and %d easy, but the README says 41,282 in 53, 5,478 and 35,804", total, len(l.topics), hard, easy)
	}
	for easy, board := range map[bool][]string{false: hardBoard, true: easyBoard} {
		if len(board) != boardSize {
			t.Errorf("a game starts with %d categories", len(board))
		}
		for _, name := range board {
			if _, tp := l.find(name); tp == nil || tp.count(easy) < 20 {
				t.Error("no category, or too few questions:", name)
			}
		}
	}
	files, _ := fs.Glob(builtin, "questions/*.txt")
	for _, f := range files {
		b, _ := builtin.ReadFile(f)
		// Those from elsewhere came without sources. Their license asks for credit.
		want := "\nS: https://"
		if strings.HasPrefix(f, "questions/otdb-") {
			want = "From Open Trivia DB (opentdb.com), CC BY-SA 4.0."
		} else if strings.HasPrefix(f, "questions/otqa-") {
			want = "From OpenTriviaQA (github.com/uberspot/OpenTriviaQA), CC BY-SA 4.0."
		} else if strings.HasPrefix(f, "questions/claude-") {
			want = "\nN: "
		}
		for _, block := range strings.Split(string(b), "\n\n")[1:] {
			if !strings.HasPrefix(block, "# level: ") && !strings.Contains(block, want) {
				t.Errorf("%s: no source or credit for %s", f, strings.SplitN(strings.TrimSpace(block), "\n", 2)[0])
			}
		}
	}
	// "Pick the longest answer" must not be a winning strategy.
	if longest*100 > total*45 {
		t.Error("that is too many")
	}
}

func TestPackErrors(t *testing.T) {
	const c = "# category: X\n"
	if _, qs, err := parsePack(c + "# a remark\nQ: a\nA: b\n- c\n- d\n- e\nN: n\nS: https://example.com\n"); err != nil || len(qs) != 1 {
		t.Fatal("refused a good pack:", err)
	}
	for _, src := range []string{
		"Q: a\nA: b\n- c\n- d\n- e\nN: n",          // no category
		c + "Q: a\nA: b\n- c\n- d\nN: n",           // an option short
		c + "Q: a\nA: b\n- c\n- d\n- B\nN: n",      // the same option twice
		c + "Q: a\nA: b\n- c\n- d\n- e",            // no note
		c + "A: b\n- c\n- d\n- e\nN: n",            // no question
		c + "Q: a\nA: b\n- c\n- d\n- e\n- f\nN: n", // one too many
		c + "Q: a\nX: b",
		c + "# level: silly\n\nQ: a\nA: b\n- c\n- d\n- e\nN: n",
		c + "Q: a\n# level: easy\nA: b\n- c\n- d\n- e\nN: n", // in the middle of a question
	} {
		if _, _, err := parsePack(src); err == nil {
			t.Errorf("accepted %q", src)
		}
	}
}

func TestOwnPacks(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	before, history := len(l.topics), len(l.topics[0].Qs)
	q := func(s string) question { return question{Text: s, Options: [4]string{"a", "b", "c", "d"}, Note: "n"} }
	if _, n, err := l.add("Roman Law / II", []question{q("one"), q("two"), q("ONE")}); err != nil || n != 2 {
		t.Fatalf("added %d, %v", n, err)
	}
	if _, n, err := l.add("history", []question{q("three")}); err != nil || n != 1 {
		t.Fatalf("widened by %d, %v", n, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "questions", "broken.txt"), []byte("nonsense"), 0o600); err != nil {
		t.Fatal(err)
	}
	l = open(t, dir) // after a restart
	if len(l.topics) != before+1 {
		t.Fatalf("%d categories, want %d", len(l.topics), before+1)
	}
	if _, tp := l.find("roman law / ii"); tp == nil || len(tp.Qs) != 2 || tp.Qs[0] != q("one") {
		t.Fatal("the new category did not survive")
	}
	if _, tp := l.find("History"); len(tp.Qs) != history+1 {
		t.Fatalf("History has %d questions", len(tp.Qs))
	}
}

func TestNoRepeats(t *testing.T) {
	dir := t.TempDir()
	got := map[string]bool{}
	n := open(t, "").topics[0].count(false)
	for i := range n {
		q := open(t, dir).draw(0, false) // reopened each time: the memory is on disk
		if got[q.Text] {
			t.Fatalf("repeat after %d of %d", i, n)
		}
		got[q.Text] = true
	}
	open(t, dir).draw(0, false) // used up: starts over instead of failing
}

// seated returns a game with two players; states[i] is what seat i last saw.
func seated(t *testing.T) (*game, [2]*player, *[2]view) {
	t.Helper()
	g := newGame(open(t, ""), loadRecords(""))
	var states [2]view
	var ps [2]*player
	for i := range ps {
		_, ps[i] = g.join(i == 0, []string{"h", "g"}[i], []string{"Ann", "Bob"}[i], false, func(m any) { states[i] = m.(view) }, func() {})
	}
	return g, ps, &states
}

func TestFullGame(t *testing.T) {
	g, ps, states := seated(t)
	do := func(seat int, a action) { g.act(seat, ps[seat], a) }
	do(1, action{T: "start"})
	if g.phase != phaseLobby {
		t.Fatal("the guest started the game")
	}
	do(0, action{T: "config", Rounds: 8, Secs: 20})
	do(0, action{T: "start"})
	for r := 1; r <= 8; r++ {
		if g.phase != phasePick || g.round != r {
			t.Fatalf("round %d: phase %s, round %d", r, g.phase, g.round)
		}
		do(1-g.picker, action{T: "pick", Cat: r - 1})
		if g.phase != phasePick {
			t.Fatal("picked out of turn")
		}
		if r > 1 {
			do(g.picker, action{T: "pick", Cat: 0})
			if g.phase != phasePick {
				t.Fatal("picked a used-up category")
			}
		}
		picker := g.picker
		do(picker, action{T: "pick", Cat: r - 1})
		for i := range states {
			if b, _ := json.Marshal(states[i]); states[i].Question.Correct != -1 || strings.Contains(string(b), g.q.Note) {
				t.Fatal("the answer leaked before the reveal")
			}
		}
		right := g.correct()
		do(0, action{T: "answer", Choice: right, Round: r - 1})
		if ps[0].choice != -1 {
			t.Fatal("accepted an answer meant for another round")
		}
		before := ps[0].score
		do(0, action{T: "answer", Choice: right, Round: r})
		do(0, action{T: "answer", Choice: (right + 1) % 4, Round: r})
		if states[1].Players[0].Choice != -1 || !states[1].Players[0].Locked {
			t.Fatal("the opponent should see only that the answer is locked in")
		}
		do(1, action{T: "answer", Choice: (right + 1) % 4, Round: r})
		want := basePoints + speedPoints - 1 // answered within milliseconds
		if picker == 0 {
			want += pickPoints
		}
		if r == 8 {
			want += pieBonus
		}
		if got := ps[0].score - before; got < want || got > want+1 {
			t.Fatalf("round %d scored %d, want about %d", r, got, want)
		}
		if states[0].Question.Correct != right || states[0].Question.Note == "" {
			t.Fatal("the reveal does not show the answer")
		}
		do(0, action{T: "next", Round: r})
		do(1, action{T: "next", Round: r})
	}
	if g.phase != phaseOver {
		t.Fatalf("phase %s after the last round", g.phase)
	}
	a, b := states[0].Players[0], states[0].Players[1]
	if a.Record.Wins != 1 || a.Record.Losses != 0 || a.Record.Best != a.Score || b.Record.Losses != 1 || b.Score != 0 {
		t.Fatalf("records: %+v, %+v", a.Record, b.Record)
	}
	if a.Record.Cats["US Government"] != (tally{1, 1}) || b.Record.Cats["US Government"] != (tally{1, 0}) {
		t.Fatal("categories were not recorded")
	}
	do(0, action{T: "rematch"})
	do(1, action{T: "rematch"})
	if g.phase != phasePick || ps[0].score != 0 || states[0].Players[0].Record.Wins != 1 {
		t.Fatal("the rematch did not start clean")
	}
}

func TestBoardAndWriting(t *testing.T) {
	g, ps, states := seated(t)
	last := func() view { g.mu.Lock(); defer g.mu.Unlock(); return states[0] }
	release := make(chan struct{})
	var asked []order
	jazz := len(g.lib.topics) // where the new category will be
	g.write = func(o order) (string, []question, error) {
		asked = append(asked, o)
		<-release
		var qs []question
		for _, s := range []string{"x", "y", "z"} {
			qs = append(qs, question{Text: fmt.Sprint(s, len(asked)), Options: [4]string{"1", "2", "3", "4"}, Note: "n"})
		}
		return "Jazz", qs, nil
	}
	g.act(1, ps[1], action{T: "write", Topic: "jazz", Count: 20})
	if g.writing {
		t.Fatal("the guest spent the host's account")
	}
	g.act(0, ps[0], action{T: "write", Topic: " jazz ", Count: 20})
	if !last().Writing || states[1].News != "" || states[1].Library != nil {
		t.Fatal("only the host should see the work on the library")
	}
	g.act(0, ps[0], action{T: "board", Cat: g.board[7]})
	g.act(0, ps[0], action{T: "start"})
	if g.phase != phaseLobby {
		t.Fatal("started with seven categories")
	}
	close(release)
	for i := 0; last().Writing; i++ {
		if i > 100 {
			t.Fatal("the writing never ended")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if v := last(); v.NewsBad || v.Library[len(v.Library)-1] != (topicView{jazz, "Jazz", 6, -1}) || len(asked) != 2 || len(asked[0].Categories) != 9 ||
		asked[0].Topic != "jazz" || asked[0].Category != "" || asked[0].Count != 10 || asked[1].Category != "Jazz" || len(asked[1].Have) != 3 {
		t.Fatalf("library %+v, news %q, order %+v", v.Library, v.News, asked)
	}
	g.act(0, ps[0], action{T: "board", Cat: jazz})
	g.act(0, ps[0], action{T: "start"})
	if g.phase != phasePick || states[1].Categories[7] != "Jazz" {
		t.Fatalf("phase %s with %v", g.phase, states[1].Categories)
	}
}

// Eight different subjects, all with questions of the chosen kind, and only when
// the host asks in the lobby.
func TestRandomBoard(t *testing.T) {
	g, ps, states := seated(t)
	for _, easy := range []bool{false, true} {
		g.act(0, ps[0], action{T: "level", On: easy})
		seen := map[int]bool{}
		for range 300 {
			g.act(0, ps[0], action{T: "random"})
			subjects := map[string]bool{}
			for _, i := range g.board {
				seen[i] = true
				if g.lib.topics[i].count(easy) < minQuestions {
					t.Fatal(g.lib.topics[i].Name, "has too few questions, easy:", easy)
				}
				name, _, _ := strings.Cut(g.lib.topics[i].Name, " (")
				subjects[name] = true
			}
			if len(g.board) != boardSize || len(subjects) != boardSize {
				t.Fatal("not eight subjects:", states[0].Categories)
			}
		}
		for i, topic := range g.lib.topics {
			if seen[i] != (topic.count(easy) >= minQuestions) {
				t.Error(topic.Name, "came up:", seen[i], "easy:", easy)
			}
		}
	}
	same := func(what string, seat int) {
		t.Helper()
		before := slices.Clone(g.board)
		for range 5 {
			g.act(seat, ps[seat], action{T: "random"})
		}
		if !slices.Equal(before, g.board) {
			t.Error("new categories", what)
		}
	}
	same("for a guest", 1)
	g.act(0, ps[0], action{T: "config", Rounds: 24, Secs: 60})
	g.act(0, ps[0], action{T: "start"})
	same("in the middle of a game", 0)
	g.act(g.picker, ps[g.picker], action{T: "pick", Cat: 0})
	if v := states[1]; v.Phase != phaseQuestion || v.Secs != 60 || v.RemainMs < 59000 || v.RemainMs > 60000 {
		t.Error("not a minute:", v.Phase, v.Secs, v.RemainMs)
	}
}

// What the players have not had yet comes up more often, and the rest still does.
func TestRandomPrefersUnplayed(t *testing.T) {
	g, ps, _ := seated(t)
	share := func(easy bool) (played, fresh float64) {
		g.act(0, ps[0], action{T: "level", On: easy})
		count := map[int]int{}
		for range 3000 {
			for _, i := range g.deal() {
				count[i]++
			}
		}
		var sum, n [2]float64
		for i, topic := range g.lib.topics {
			if topic.count(easy) >= minQuestions && !strings.Contains(topic.Name, "Science") { // one of three
				k := 0
				if i%2 == 0 {
					k = 1
				}
				sum[k] += float64(count[i])
				n[k]++
			}
		}
		return sum[1] / n[1] / 3000, sum[0] / n[0] / 3000
	}
	for _, asked := range []int{0, 2, 40} {
		for i, topic := range g.lib.topics {
			if i%2 == 0 {
				for _, p := range ps[:2] {
					g.records.of(p.name).Cats[topic.Name] = tally{Asked: asked}
				}
			}
		}
		for _, easy := range []bool{true, false} {
			played, fresh := share(easy)
			t.Logf("%d questions each, easy %v: played %.3f, new %.3f", asked, easy, played, fresh)
			if ratio := played / fresh; asked == 2 && (ratio < 0.25 || ratio > 0.65) || asked == 40 && (ratio == 0 || ratio > 0.2) {
				t.Errorf("after %d questions each, easy %v, the played ones come up %.2f times as often", asked, easy, ratio)
			}
		}
	}
}

func TestFailureKeepsFinishedSets(t *testing.T) {
	g, ps, states := seated(t)
	calls, jazz := 0, len(g.lib.topics)
	g.write = func(o order) (string, []question, error) {
		if calls++; calls == 2 {
			return "", nil, errors.New("the line went dead")
		}
		return "Jazz", []question{{Text: "x", Options: [4]string{"1", "2", "3", "4"}, Note: "n"}}, nil
	}
	g.act(0, ps[0], action{T: "write", Topic: "jazz", Count: 30})
	last := func() view { g.mu.Lock(); defer g.mu.Unlock(); return states[0] }
	for i := 0; last().Writing; i++ {
		if i > 100 {
			t.Fatal("the writing never ended")
		}
		time.Sleep(5 * time.Millisecond)
	}
	v := last()
	if calls != 2 || !v.NewsBad || v.Library[len(v.Library)-1].ID != jazz || v.Library[len(v.Library)-1].Count != 1 ||
		v.News != "Added 1 of 30 questions to Jazz, and then it stopped: the line went dead" {
		t.Fatalf("%d calls, library %+v, news %q", calls, v.Library, v.News)
	}
}

func TestTip(t *testing.T) {
	g, ps, states := seated(t)
	g.act(0, ps[0], action{T: "start"})
	g.act(g.picker, ps[g.picker], action{T: "pick", Cat: 2})
	g.act(0, ps[0], action{T: "tip", Round: 1})
	g.act(0, ps[0], action{T: "tip", Round: 1})
	tip := states[0].Players[0].Tip
	if len(tip) != 2 || tip[0] == tip[1] || tip[0] == g.correct() || tip[1] == g.correct() {
		t.Fatalf("tip %v with the answer at %d", tip, g.correct())
	}
	if ps[0].score != -tipCost || ps[0].tips != 1 {
		t.Fatalf("score %d after %d tips", ps[0].score, ps[0].tips)
	}
	if states[1].Players[0].Tip != nil {
		t.Fatal("the opponent can see the tip")
	}
	g.act(0, ps[0], action{T: "answer", Choice: tip[0], Round: 1})
	if ps[0].choice != -1 {
		t.Fatal("accepted an answer that the tip had ruled out")
	}
	g.act(0, ps[0], action{T: "answer", Choice: g.correct(), Round: 1})
	g.act(0, ps[0], action{T: "tip", Round: 1})
	if ps[0].tips != 1 {
		t.Fatal("sold a tip after the answer")
	}
}

func TestClockAndDisconnect(t *testing.T) {
	g, ps, _ := seated(t)
	phase := func() string { g.mu.Lock(); defer g.mu.Unlock(); return g.phase }
	g.act(0, ps[0], action{T: "start"})
	g.leave(1, ps[1])
	_, ps[1] = g.join(false, "g", "Bob", false, func(any) {}, func() {})
	if phase() != phasePick || g.view(0).RemainMs != -1 {
		t.Fatal("the first pick should have no time limit")
	}
	g.act(g.picker, ps[g.picker], action{T: "pick"})
	if v := g.view(0); phase() != phaseQuestion || v.RemainMs <= 0 {
		t.Fatal("the clock should start with the first question")
	}
	g.leave(1, ps[1])
	g.act(0, ps[0], action{T: "answer", Choice: 0, Round: 1})
	g.mu.Lock()
	g.timeout()
	g.mu.Unlock()
	if phase() != phaseReveal || ps[1].marks[0] != -1 {
		t.Fatal("no answer should count as a miss")
	}
	_, p := g.join(false, "g", "Bob", false, func(any) {}, func() {})
	if len(p.marks) != 1 {
		t.Fatal("the guest lost their game by reconnecting")
	}
	g.leave(1, ps[1]) // the old connection ends late
	g.mu.Lock()
	if g.seats[1] != p || p.send == nil {
		t.Fatal("the old connection took the new one with it")
	}
	g.timeout() // nobody pressed Next
	g.mu.Unlock()
	if v := g.view(0); v.Phase != phasePick || v.Round != 2 || v.RemainMs != -1 {
		t.Fatal("later picks should have no time limit either")
	}
}

func TestNoTimeLimit(t *testing.T) {
	g, ps, states := seated(t)
	g.act(0, ps[0], action{T: "config", Rounds: 8, Secs: 0})
	g.act(0, ps[0], action{T: "start"})
	noClock := func(phase string) {
		t.Helper()
		if v := states[0]; v.Phase != phase || v.RemainMs != -1 {
			t.Fatalf("want %s without a clock, got %s with %d ms", phase, v.Phase, v.RemainMs)
		}
	}
	for r := 1; r <= 8; r++ {
		noClock(phasePick)
		picker := g.picker
		g.act(picker, ps[picker], action{T: "pick", Cat: r - 1})
		noClock(phaseQuestion)
		before, right := ps[0].score, g.correct()
		g.act(0, ps[0], action{T: "answer", Choice: right, Round: r})
		noClock(phaseQuestion) // waits for the other player
		send := ps[1].send
		g.leave(1, ps[1])
		_, ps[1] = g.join(false, "g", "Bob", false, send, func() {})
		g.act(1, ps[1], action{T: "answer", Choice: (right + 1) % 4, Round: r})
		noClock(phaseReveal)
		want := basePoints
		if picker == 0 {
			want += pickPoints
		}
		if r == 8 {
			want += pieBonus
		}
		if got := ps[0].score - before; got != want {
			t.Fatalf("round %d scored %d, want %d: speed should earn nothing", r, got, want)
		}
		g.act(0, ps[0], action{T: "next", Round: r})
		g.act(1, ps[1], action{T: "next", Round: r})
	}
	if v := states[0]; v.Phase != phaseOver || v.Players[0].AvgMs != 0 {
		t.Fatal("the game did not end well:", v.Phase, v.Players[0].AvgMs)
	}
}

// What a player has done counts even if the game is never played out and the
// program quits, and the sound settings come back with them.
func TestStatsPersistMidGame(t *testing.T) {
	path := filepath.Join(t.TempDir(), "records.json")
	play := func(r *records) (record, record) {
		g := newGame(open(t, ""), r)
		var last view
		_, a := g.join(true, "a", "Ann", false, func(m any) { last = m.(view) }, func() {})
		_, b := g.join(false, "b", "Bob", false, func(any) {}, func() {})
		g.act(1, b, action{T: "audio", NoMusic: true})
		g.act(0, a, action{T: "start"})
		for round := 1; round <= 2; round++ {
			p := []*player{a, b}[g.picker]
			g.act(g.picker, p, action{T: "pick", Cat: round})
			g.act(1, b, action{T: "tip", Round: round})
			right := g.correct()
			g.act(0, a, action{T: "answer", Round: round, Choice: right})
			wrong := 0
			for wrong == right || slices.Contains(b.tip, wrong) {
				wrong++
			}
			g.act(1, b, action{T: "answer", Round: round, Choice: wrong})
			g.act(0, a, action{T: "next", Round: round})
			g.act(1, b, action{T: "next", Round: round})
		}
		return last.Players[0].Record, last.Players[1].Record
	}
	play(loadRecords(path))
	a, b := play(loadRecords(path))
	sum := func(r record) (t tally) {
		for _, c := range r.Cats {
			t.Asked += c.Asked
			t.Right += c.Right
		}
		return t
	}
	if sum(a) != (tally{4, 4}) || a.Streak != 2 || a.Timed != 4 || a.Tips != 0 || a.Wins != 0 || a.NoMusic {
		t.Errorf("Ann: %+v", a)
	}
	if sum(b) != (tally{4, 0}) || b.Streak != 0 || b.Timed != 4 || b.Tips != 2+2 || b.Losses != 0 || !b.NoMusic {
		t.Errorf("Bob: %+v", b)
	}
}

func TestMusic(t *testing.T) {
	js, err := webFS.ReadFile("web/sound.js")
	if err != nil {
		t.Fatal(err)
	}
	files, err := webFS.ReadDir("web/music")
	if err != nil || len(files) != 18 {
		t.Fatal(len(files), "tracks", err)
	}
	for _, f := range files {
		w := httptest.NewRecorder()
		staticFiles().ServeHTTP(w, httptest.NewRequest("GET", "/music/"+f.Name(), nil))
		if w.Code != 200 || w.Header().Get("Content-Type") != "audio/ogg" || !strings.HasPrefix(w.Body.String(), "OggS") {
			t.Error(f.Name(), w.Code, w.Header())
		}
		if !strings.Contains(string(js), `"`+strings.TrimSuffix(f.Name(), ".ogg")+`"`) {
			t.Error(f.Name(), "is never played")
		}
	}
}

func TestRecordsPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "records.json")
	r := loadRecords(path)
	r.of("Will").Wins = 3
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	if loadRecords(path).of("will").Wins != 3 {
		t.Fatal("the record was lost")
	}
}

func TestSocket(t *testing.T) {
	tb := newTable(open(t, ""), loadRecords(""), loadMe(""))
	srv := httptest.NewServer(tb.handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dial := func(code, host, id, name string) (*websocket.Conn, error) {
		q := url.Values{"code": {code}, "host": {host}, "id": {id}, "name": {name}}
		c, _, err := websocket.Dial(ctx, srv.URL+"/ws?"+q.Encode(), nil)
		return c, err
	}
	if _, err := dial("nope", "", "x", "x"); err == nil {
		t.Fatal("accepted a wrong code")
	}
	if _, err := dial(tb.code, "nope", "x", "x"); err == nil {
		t.Fatal("accepted a wrong host key")
	}
	h, err := dial(tb.code, tb.hostKey, "h", "Same")
	if err != nil {
		t.Fatal(err)
	}
	defer h.CloseNow()
	gst, err := dial(tb.code, "", "g", "same")
	if err != nil {
		t.Fatal(err)
	}
	defer gst.CloseNow()
	_, b, err := gst.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var v view
	if json.Unmarshal(b, &v) != nil || v.You != 1 || v.Invite != "" || v.Players[1].Name != "same 2" {
		t.Fatalf("the guest saw %s", b)
	}
	for i := 2; i <= maxPlayers; i++ {
		c, err := dial(tb.code, "", fmt.Sprint(i), fmt.Sprint("Eve ", i))
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		if _, _, err = c.Read(ctx); (websocket.CloseStatus(err) == 4002) != (i == maxPlayers) {
			t.Fatalf("player %d got %v", i+1, err)
		}
	}
}

func TestIdleConnectionStaysUp(t *testing.T) {
	tb := newTable(open(t, ""), loadRecords(""), loadMe(""))
	tb.pingEvery = 100 * time.Millisecond
	srv := httptest.NewServer(tb.handler())
	defer srv.Close()
	c, _, err := websocket.Dial(context.Background(), srv.URL+"/ws?id=g&code="+tb.code, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); err != nil {
		t.Fatal(err)
	}
	// Nothing more is due, so this read should last until our own time limit.
	if _, _, err := c.Read(ctx); ctx.Err() == nil {
		t.Fatal("the server dropped a quiet connection:", err)
	}
}

func TestCheckInvite(t *testing.T) {
	if _, err := checkInvite(" http://192.168.1.5:4000/?code=ABC \n"); err != nil {
		t.Error(err)
	}
	for _, s := range []string{"", "hello", "https://a-b.trycloudflare.com/?code=ABC", "javascript:alert(1)//?code=1", "https://x.com/", "file:///etc/passwd?code=1"} {
		if _, err := checkInvite(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestSolo(t *testing.T) {
	r := loadRecords("")
	g := newGame(open(t, ""), r)
	var v view
	_, p := g.join(true, "a", "Ann", false, func(m any) { v = m.(view) }, func() {})
	do := func(a action) { g.act(0, p, a) }
	do(action{T: "config", Rounds: 8, Secs: 30})
	play := func(right int) {
		t.Helper()
		for round := 1; round <= 8; round++ {
			if v.Phase != phasePick || v.Picker != 0 {
				t.Fatalf("round %d: %s, picker %d", round, v.Phase, v.Picker)
			}
			do(action{T: "pick", Cat: round - 1})
			c := g.correct()
			if round > right {
				c = (c + 1) % 4
			}
			do(action{T: "answer", Round: round, Choice: c})
			if v.Phase != phaseReveal {
				t.Fatal("waits for somebody else:", v.Phase)
			}
			do(action{T: "next", Round: round})
		}
		if v.Phase != phaseOver {
			t.Fatal(v.Phase)
		}
	}
	do(action{T: "solo"})
	play(2)
	if s := v.Players[0].Score; !v.NewBest || s < 298 || s > 300 { // two right, at full speed, no points for the pick
		t.Fatal("first game:", s, v.NewBest)
	}
	do(action{T: "rematch"})
	play(1)
	rec := v.Players[0].Record
	if v.NewBest || rec.Alone != 2 || rec.BestAlone < 298 || rec.Best != 0 || rec.Wins+rec.Losses+rec.Ties != 0 || rec.Timed != 16 {
		t.Fatalf("second game: %v %+v", v.NewBest, rec)
	}

	// A friend who comes in the middle has to wait, and then gets in.
	do(action{T: "rematch"})
	if seat, _ := g.join(false, "b", "Bob", false, func(any) {}, func() {}); seat != hostBusy || v.Knock != "Bob" || v.Players[1] != nil {
		t.Fatal(seat, v.Knock)
	}
	do(action{T: "lobby"})
	if v.Phase != phaseLobby || v.Solo || v.Knock != "" {
		t.Fatal("could not leave:", v.Phase)
	}
	if seat, _ := g.join(false, "b", "Bob", false, func(any) {}, func() {}); seat != 1 {
		t.Fatal(seat)
	}
	do(action{T: "solo"})
	if g.phase != phaseLobby {
		t.Fatal("left the friend out")
	}
	do(action{T: "start"})
	if g.phase != phasePick || g.solo {
		t.Fatal("no game for two after playing alone")
	}
}
