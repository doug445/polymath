package main

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Only what Claude wrote here can be sent, only when the host wants it, and
// the name goes with it.
func TestSend(t *testing.T) {
	g, ps, states := seated(t)
	var saved credit
	var pages []string
	g.send = func(c credit) { saved = c }
	g.browse = func(page string) error { pages = append(pages, page); return nil }
	sets := 0
	g.write = func(order) (string, []question, error) {
		sets++
		return "Jazz", made("Jazz", sets*10, 10), nil
	}
	last := func() view { g.mu.Lock(); defer g.mu.Unlock(); return states[0] }
	if _, _, err := g.lib.add("Wine", made("Wine", 0, 5)); err != nil { // the player's own
		t.Fatal(err)
	}
	if _, _, err := g.lib.add("Jazz", made("Mine", 0, 4)); err != nil { // and this too
		t.Fatal(err)
	}
	g.act(0, ps[0], action{T: "write", Topic: "jazz", Count: 20})
	for i := 0; last().Writing; i++ {
		if i > 200 {
			t.Fatal("the writing never ended")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if v := last(); v.Sending == nil || v.Sending.On || len(v.Ready) != 0 {
		t.Fatal("offered without being asked:", v.Ready)
	}
	g.act(0, ps[0], action{T: "send", Topic: "Jazz"})
	g.act(1, ps[1], action{T: "sending", On: true, Name: "Bob"})
	if len(pages) != 0 || saved.On || states[1].Sending != nil {
		t.Fatal("sent without the box, or by a guest")
	}
	g.act(0, ps[0], action{T: "sending", On: true, Name: " Ann [x](y)*", Contact: "github.com/ann"})
	if saved != (credit{true, "Ann x(y)", "github.com/ann"}) {
		t.Fatalf("saved %+v", saved)
	}
	v := last()
	if len(v.Ready) != 1 || v.Ready[0].Topic != "Jazz" || v.Ready[0].Count != 20 {
		t.Fatalf("ready: %+v", v.Ready)
	}
	text := v.Ready[0].Text
	if strings.Contains(text, "Mine") || !strings.Contains(text, "# By: Ann x(y)\n# Contact: github.com/ann\n# Written by Claude in Polymath ") {
		t.Fatal(text)
	}
	lines := strings.SplitAfter(text, "\n")
	sum := ""
	for i, l := range lines {
		if strings.HasPrefix(l, "# Checksum: ") {
			sum, lines[i] = strings.TrimSpace(l[12:]), ""
		}
	}
	if sum != fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(lines, "")))) {
		t.Error("the checksum is not that of the other lines")
	}
	if name, qs, err := parsePack(text); err != nil || name != "Jazz" || len(qs) != 20 {
		t.Fatal(name, len(qs), err)
	}
	g.act(0, ps[0], action{T: "send", Topic: "Wine"})
	g.act(1, ps[1], action{T: "send", Topic: "Jazz"})
	if len(pages) != 0 {
		t.Fatal("sent the player's own questions, or for a guest")
	}
	g.act(0, ps[0], action{T: "send", Topic: "Jazz"})
	if len(pages) != 1 {
		t.Fatal(pages)
	}
	u, err := url.Parse(pages[0])
	if err != nil || u.Query().Get("category") != "Jazz" || u.Query().Get("credit") != "Ann x(y)" || u.Query().Get("contact") != "github.com/ann" || len(pages[0]) > 1000 {
		t.Fatal(pages[0], err)
	}
	form, err := os.ReadFile(".github/ISSUE_TEMPLATE/" + u.Query().Get("template"))
	if err != nil {
		t.Fatal(err)
	}
	lines = strings.Split(string(form), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i]) // Windows has other line ends
	}
	for field := range u.Query() {
		if field != "template" && field != "title" && !slices.Contains(lines, "id: "+field) {
			t.Error("the form has no field", field)
		}
	}
}
