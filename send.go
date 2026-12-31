package main

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"slices"
	"strings"
)

// Players can send what Claude wrote for them to Polymath, so that everybody
// gets it. A program that anybody can download cannot hold a key to the
// repository, so it opens a form on GitHub, and the player sends that.

// minToSend is what the longest game needs of one category.
const minToSend = 20

const claudeForm = "https://github.com/doug445/polymath/issues/new"

// credit is who wants to be thanked for the questions, and how. Both can be empty.
type credit struct {
	On      bool   `json:"on"`
	Name    string `json:"name"`
	Contact string `json:"contact"` // a GitHub name or address, or an e-mail address
}

// newCredit leaves out what would mean something in the README.
func newCredit(on bool, name, contact string) credit {
	plain := func(s string, n int) string {
		return clean(strings.Map(func(r rune) rune {
			if strings.ContainsRune("[]<>*_`|\\", r) {
				return -1
			}
			return r
		}, s), n)
	}
	return credit{on, plain(name, 60), plain(contact, 100)}
}

type readyView struct {
	Topic string `json:"topic"`
	Count int    `json:"count"`
	Text  string `json:"text"`
}

func (c credit) form(topic string) string {
	return claudeForm + "?" + url.Values{"template": {"claude.yml"}, "title": {"Claude's questions: " + topic},
		"category": {topic}, "credit": {c.Name}, "contact": {c.Contact}}.Encode()
}

// pack is what the player pastes into the form. contribute/accept.sh reads it.
// The checksum shows when something got lost or changed on the way. It cannot
// prove who wrote the questions, because anybody can run this program.
func (c credit) pack(p pack) string {
	name, rest, _ := strings.Cut(formatPack(p.Topic, p.Questions), "\n")
	head := name + "\n# By: " + cmp.Or(c.Name, "anonymous") + "\n"
	if c.Contact != "" {
		head += "# Contact: " + c.Contact + "\n"
	}
	head += "# Written by Claude in Polymath " + version + "\n"
	return fmt.Sprintf("%s# Checksum: %x\n%s", head, sha256.Sum256([]byte(head+rest)), rest)
}

// keep notes the n questions that Claude has just added to a category.
func (g *game) keep(t *topic, n int) {
	if n == 0 {
		return
	}
	qs := slices.Clone(t.Qs[len(t.Qs)-n:])
	if i := slices.IndexFunc(g.wrote, func(p pack) bool { return p.Topic == t.Name }); i >= 0 {
		g.wrote[i].Questions = append(g.wrote[i].Questions, qs...)
		return
	}
	g.wrote = append(g.wrote, pack{Topic: t.Name, Questions: qs})
}

// browse opens a page in the browser that the player normally uses, where they
// are signed in, and not in the game's own window.
func browse(page string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", page).Start()
	case "darwin":
		return exec.Command("open", page).Start()
	}
	return exec.Command("xdg-open", page).Start()
}
