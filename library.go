package main

import (
	"bufio"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// The built-in packs. The number in a file name sets its place in the list.
//
//go:embed questions/*.txt
var builtin embed.FS

// minQuestions lets a category fill its share of the longest game.
const minQuestions = 3

type question struct {
	Text    string
	Options [4]string // as written: the right answer is first
	Note    string
	level   level
}

// level says for which difficulty a question is. Those without one, such as
// the player's own, are for both.
type level int

const (
	forBoth level = iota
	forHard
	forEasy
)

var levels = map[string]level{"both": forBoth, "hard": forHard, "easy": forEasy}

func (q question) in(easy bool) bool {
	return q.level == forBoth || (q.level == forEasy) == easy
}

func (q question) key() string {
	h := sha256.Sum256([]byte(strings.ToLower(q.Text)))
	return hex.EncodeToString(h[:8])
}

func (q question) check() error {
	if q.Text == "" || q.Note == "" {
		return errors.New("a question needs a text and a note")
	}
	seen := map[string]bool{}
	for _, o := range q.Options {
		if k := strings.ToLower(o); o == "" || seen[k] {
			return errors.New("a question needs four different answers")
		} else {
			seen[k] = true
		}
	}
	return nil
}

// parsePack reads the plain-text format described in the README.
func parsePack(src string) (name string, qs []question, err error) {
	var q question
	n, line := 0, 0
	lv := forBoth
	fail := func(what any) error { return fmt.Errorf("line %d: %v", line, what) }
	flush := func() error {
		if q == (question{}) {
			return nil
		}
		if n != 4 {
			return fail("the question before this needs one A line and three '-' lines")
		}
		if err := q.check(); err != nil {
			return fail(err)
		}
		q.level = lv
		qs = append(qs, q)
		q, n = question{}, 0
		return nil
	}
	sc := bufio.NewScanner(strings.NewReader(src))
	for sc.Scan() {
		line++
		s := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if s == "" {
			if err := flush(); err != nil {
				return "", nil, err
			}
			continue
		}
		if v, ok := strings.CutPrefix(s, "# category:"); ok && name == "" {
			name = strings.TrimSpace(v)
			continue
		}
		if v, ok := strings.CutPrefix(s, "# level:"); ok { // for the questions from here on
			if lv, ok = levels[strings.TrimSpace(v)]; !ok || q != (question{}) {
				return "", nil, fail("a level is easy, hard or both, and stands between two questions")
			}
			continue
		}
		if strings.HasPrefix(s, "#") {
			continue
		}
		tag, rest, _ := strings.Cut(s, " ")
		rest = strings.TrimSpace(rest)
		switch {
		case tag == "Q:" && q.Text == "":
			q.Text = rest
		case tag == "A:" && n == 0, tag == "-" && n >= 1 && n <= 3:
			q.Options[n] = rest
			n++
		case tag == "N:" && q.Note == "":
			q.Note = rest
		case tag == "S:" && n > 0:
			// Where the facts come from: for people who check the pack.
		default:
			return "", nil, fail(fmt.Sprintf("unexpected %q", s))
		}
	}
	line++
	if err := errors.Join(sc.Err(), flush()); err != nil {
		return "", nil, err
	}
	if name == "" {
		return "", nil, errors.New("the first line must be '# category: NAME'")
	}
	return name, qs, nil
}

func formatPack(name string, qs []question) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# category: %s\n", name)
	for _, q := range qs {
		fmt.Fprintf(&b, "\nQ: %s\nA: %s\n- %s\n- %s\n- %s\nN: %s\n",
			q.Text, q.Options[0], q.Options[1], q.Options[2], q.Options[3], q.Note)
	}
	return b.String()
}

type topic struct {
	Name string
	Qs   []question
}

// count is how many questions there are for one difficulty.
func (t *topic) count(easy bool) (n int) {
	for _, q := range t.Qs {
		if q.in(easy) {
			n++
		}
	}
	return n
}

// library is all categories: the built-in packs plus the player's own. Packs
// that name the same category are joined. Topics are only ever appended, so an
// index into them stays valid. The game's lock guards it.
type library struct {
	topics []*topic
	packs  string // folder of the player's own packs; "" for none
	seen   map[string]bool
	memory string // file that remembers seen across games; "" for none

	own    map[string]bool // questions from the player's own packs, by key
	known  map[string]bool // the same, plus those deleted since
	ledger string          // file that remembers known; "" for none
}

func openLibrary(packs, memory string) (*library, error) {
	l := &library{packs: packs, memory: memory, seen: map[string]bool{}, own: map[string]bool{}, known: map[string]bool{}}
	if memory != "" {
		l.ledger = filepath.Join(filepath.Dir(memory), "known.json")
	}
	var known []string
	if loadJSON(l.ledger, &known) {
		for _, k := range known {
			l.known[k] = true
		}
	}
	files, err := fs.Glob(builtin, "questions/*.txt")
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		b, err := builtin.ReadFile(f)
		if err != nil {
			return nil, err
		}
		name, qs, err := parsePack(string(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		l.merge(name, qs)
	}
	if packs != "" {
		own, _ := filepath.Glob(filepath.Join(packs, "*.txt"))
		sheets, _ := filepath.Glob(filepath.Join(packs, "*.ods"))
		own = append(own, sheets...)
		for _, f := range own {
			b, err := os.ReadFile(f)
			var name string
			var qs []question
			var text string
			if err == nil {
				text, err = packText(f, b)
			}
			if err == nil {
				name, qs, err = parsePack(text)
			}
			if err != nil {
				log.Printf("skipped %s: %v", f, err) // one bad pack must not stop the game
				continue
			}
			_, added := l.merge(name, qs)
			l.mine(added)
		}
	}
	if b, err := os.ReadFile(memory); err == nil {
		var keys []string
		if json.Unmarshal(b, &keys) == nil {
			for _, k := range keys {
				l.seen[k] = true
			}
		}
	}
	return l, nil
}

func (l *library) find(name string) (int, *topic) {
	for i, t := range l.topics {
		if strings.EqualFold(t.Name, name) {
			return i, t
		}
	}
	return -1, nil
}

// merge adds questions to a category, new or not, and returns those that were
// not already there.
func (l *library) merge(name string, qs []question) (*topic, []question) {
	_, t := l.find(name)
	if t == nil {
		t = &topic{Name: name}
		l.topics = append(l.topics, t)
	}
	have := map[string]bool{}
	for _, q := range t.Qs {
		have[q.key()] = true
	}
	var added []question
	for _, q := range qs {
		if !have[q.key()] {
			have[q.key()] = true
			added = append(added, q)
		}
	}
	t.Qs = append(t.Qs, added...)
	return t, added
}

// mine notes that these questions are the player's own.
func (l *library) mine(qs []question) {
	n := len(l.known)
	for _, q := range qs {
		l.own[q.key()], l.known[q.key()] = true, true
	}
	if len(l.known) > n {
		if err := saveJSON(l.ledger, l.have()); err != nil {
			log.Println("could not save", l.ledger+":", err)
		}
	}
}

// add merges new questions and saves them as a pack of the player's own.
func (l *library) add(name string, qs []question) (*topic, int, error) {
	t, added := l.merge(name, qs)
	l.mine(added)
	if len(added) == 0 || l.packs == "" {
		return t, len(added), nil
	}
	if err := os.MkdirAll(l.packs, 0o700); err != nil {
		return t, len(added), err
	}
	slug := strings.Trim(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return '-'
	}, t.Name), "-")
	f, err := os.CreateTemp(l.packs, shorten(slug, 40)+"-"+time.Now().Format("20060102-150405")+"-*.txt")
	if err != nil {
		return t, len(added), err
	}
	_, err = f.WriteString(formatPack(t.Name, added))
	return t, len(added), errors.Join(err, f.Close())
}

// draw returns an unseen question of the given difficulty. When a category is
// used up, it starts over.
func (l *library) draw(i int, easy bool) question {
	var qs, fresh []question
	for _, q := range l.topics[i].Qs {
		if q.in(easy) {
			qs = append(qs, q)
		}
	}
	for _, q := range qs {
		if !l.seen[q.key()] {
			fresh = append(fresh, q)
		}
	}
	if len(fresh) == 0 {
		for _, q := range qs {
			delete(l.seen, q.key())
		}
		fresh = qs
	}
	q := fresh[rand.IntN(len(fresh))]
	l.seen[q.key()] = true
	l.remember()
	return q
}

func (l *library) remember() {
	if l.memory == "" {
		return
	}
	keys := make([]string, 0, len(l.seen))
	for k := range l.seen {
		keys = append(keys, k)
	}
	// Losing this file only means a question may repeat, so errors are ignored.
	if b, err := json.Marshal(keys); err == nil {
		_ = os.WriteFile(l.memory, b, 0o600)
	}
}
