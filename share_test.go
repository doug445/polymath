package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func made(topic string, from, n int) []question {
	var qs []question
	for i := from; i < from+n; i++ {
		qs = append(qs, question{Text: fmt.Sprintf("%s question %d?", topic, i), Options: [4]string{"a", "b", "c", "d"}, Note: "A note."})
	}
	return qs
}

func count(l *library, topic string) int {
	if _, t := l.find(topic); t != nil {
		return len(t.Qs)
	}
	return 0
}

func home(t *testing.T, dir string) *library {
	l, err := openLibrary(filepath.Join(dir, "questions"), filepath.Join(dir, "seen.json"))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestSwap(t *testing.T) {
	ctx := context.Background()
	hostDir, guestDir := t.TempDir(), t.TempDir()
	hostLib, guestLib := home(t, hostDir), home(t, guestDir)
	history := count(hostLib, "History")
	for _, err := range []error{
		func() error { _, _, err := hostLib.add("Jazz", made("Jazz", 0, 500)); return err }(),
		func() error { _, _, err := hostLib.add("History", made("History", 0, 3)); return err }(),
		func() error { _, _, err := guestLib.add("jazz", made("Jazz", 490, 20)); return err }(),
		func() error { _, _, err := guestLib.add("Wine", made("Wine", 0, 5)); return err }(),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	tb := newTable(hostLib, loadRecords(""), loadMe(""))
	srv := httptest.NewServer(tb.handler())
	defer srv.Close()
	link := srv.URL + "/?code=" + tb.code
	use := func(do func(*library)) bool { do(guestLib); return true }
	rounds := func() (n int) {
		var theirs []string
		for more := true; more; n++ {
			var err error
			if theirs, more, err = swapOnce(func(s swap) (swap, error) { return post(ctx, link, s) }, "Bob", theirs, use); err != nil || n > 9 {
				t.Fatal(n, err)
			}
		}
		return n
	}

	// Switched off, nothing moves and nothing breaks.
	tb.game.sharing = false
	if rounds(); count(guestLib, "Jazz") != 20 || count(hostLib, "Wine") != 0 {
		t.Fatal("shared although switched off")
	}
	tb.game.sharing = true
	rounds()
	check := func(who string, l *library) {
		t.Helper()
		if j, h, w := count(l, "Jazz"), count(l, "History"), count(l, "Wine"); j != 510 || h != history+3 || w != 5 {
			t.Errorf("%s has %d, %d, %d", who, j, h, w)
		}
	}
	check("host", hostLib)
	check("guest", guestLib)
	if n := rounds(); n != 1 {
		t.Error("there was more to swap after everything was swapped")
	}
	if !strings.HasPrefix(tb.game.gave["bob"], "Jazz (") && !strings.HasPrefix(tb.game.gave["bob"], "History (") {
		t.Errorf("the guest is not told what they got: %q", tb.game.gave)
	}
	check("host, reopened", home(t, hostDir))
	check("guest, reopened", home(t, guestDir))

	// The guest deletes the wine questions. They stay away.
	packs, _ := filepath.Glob(filepath.Join(guestDir, "questions", "wine-*.txt"))
	if len(packs) != 1 {
		t.Fatal(packs)
	}
	if err := os.Remove(packs[0]); err != nil {
		t.Fatal(err)
	}
	guestLib = home(t, guestDir)
	rounds()
	if count(guestLib, "Wine") != 0 || count(hostLib, "Wine") != 5 {
		t.Error("deleted questions came back, or went from the friend too")
	}

	// Only with the code.
	r, err := http.Post(srv.URL+"/swap?code=WRONG", "", strings.NewReader("{}"))
	if err != nil || r.StatusCode != http.StatusForbidden {
		t.Error(r.StatusCode, err)
	}
}

// What a friend sends must not be able to break the pack files.
func TestTakeRubbish(t *testing.T) {
	dir := t.TempDir()
	l := home(t, dir)
	good := question{Text: "Is this\n\n# category: Evil\nQ: fine?", Options: [4]string{"a\n- x", "b", "c", "d"}, Note: "N\r\nS: x"}
	got, err := l.take([]pack{
		{"../../etc\n/passwd", []question{good, good}},
		{"", made("x", 0, 1)},
		{"Empty", []question{{}, {Text: "Same?", Options: [4]string{"a", "a", "b", "c"}, Note: "n"}}},
	})
	if err != nil || got != "../../etc /passwd (1)" {
		t.Fatal(got, err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "questions", "*"))
	again := home(t, dir)
	if len(files) != 1 || count(again, "../../etc /passwd") != 1 || count(again, "Evil") != 0 || len(again.own) != 1 {
		t.Fatal(files, len(again.own))
	}
}
