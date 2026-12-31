package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// me is what this computer remembers, so that an invite is needed only once.
type me struct {
	mu   sync.Mutex
	path string // "" keeps it in RAM only

	Name    string   `json:"name"`
	Code    string   `json:"code"`    // in all our invites; whoever has it can join
	Old     []string `json:"old"`     // codes from before adopt, which still work
	Friends []friend `json:"friends"` // hosts we have joined, latest first

	NoSharing bool `json:"noSharing"` // of added questions

	Send credit `json:"send"` // of Claude's questions to Polymath
}

type friend struct {
	Name string `json:"name"`
	Code string `json:"code"` // from their invite
}

func loadMe(path string) *me {
	m := &me{path: path}
	if !loadJSON(path, m) {
		m = &me{path: path}
	}
	if m.Code == "" {
		m.Code = rand.Text()
		m.save()
	}
	return m
}

// save expects the lock. A failure costs only convenience the next time.
func (m *me) save() {
	if err := saveJSON(m.path, m); err != nil {
		fmt.Fprintln(os.Stderr, "could not save", m.path+":", err)
	}
}

func (m *me) code() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Code
}

func (m *me) old() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.Old)
}

// owns says whether this code is one of ours.
func (m *me) owns(code string) bool { return code == m.code() || slices.Contains(m.old(), code) }

func (m *me) name() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Name
}

func (m *me) setName(s string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s = cleanName(s, ""); s != "" && s != m.Name {
		m.Name = s
		m.save()
	}
}

func (m *me) sharing() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.NoSharing
}

func (m *me) setSharing(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.NoSharing == on {
		m.NoSharing = !on
		m.save()
	}
}

func (m *me) sending() credit {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Send
}

func (m *me) setSending(c credit) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Send != c {
		m.Send = c
		m.save()
	}
}

func (m *me) friends() []friend {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.Friends)
}

// remember puts a host first in the list. An empty name keeps the known one.
func (m *me) remember(f friend) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f.Name = cleanName(f.Name, "")
	m.Friends = slices.DeleteFunc(m.Friends, func(o friend) bool {
		if o.Code == f.Code && f.Name == "" {
			f.Name = o.Name
		}
		return o.Code == f.Code
	})
	m.Friends = slices.Insert(m.Friends, 0, f)
	m.save()
}

// replace remembers a friend who has a new code, in place of the old one.
func (m *me) replace(name string, f friend) {
	m.mu.Lock()
	m.Friends = slices.DeleteFunc(m.Friends, func(o friend) bool { return o.Name != "" && strings.EqualFold(o.Name, name) })
	m.mu.Unlock()
	m.remember(f)
}

// rename notes a friend's present name, without moving them up in the list.
func (m *me) rename(code, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, f := range m.Friends {
		if f.Code == code && cleanName(name, "") != "" {
			m.Friends[i].Name = cleanName(name, "")
			m.save()
		}
	}
}

// unname forgets that a friend has this name, because it is ours. They may
// have typed it by mistake; the next time we meet them, we learn the right one.
func (m *me) unname(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, f := range m.Friends {
		if strings.EqualFold(f.Name, name) {
			m.Friends[i].Name = ""
			m.save()
		}
	}
}

// adopt makes this computer answer to the player's own permanent link from
// another one. The link that this computer had until now keeps working.
func (m *me) adopt(link string) error {
	code, name, ok := readLink(link)
	if !ok {
		return fmt.Errorf("that is not a permanent link; it should start with %s#", permanentSite)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if code == m.Code {
		return errors.New("this computer already uses that link")
	}
	m.Name = cmp.Or(m.Name, name)
	for _, f := range m.Friends {
		if f.Code == code && f.Name != "" && !strings.EqualFold(f.Name, m.Name) {
			return fmt.Errorf("that is %s's link, for joining their games. Paste your own one here", f.Name)
		}
	}
	m.Friends = slices.DeleteFunc(m.Friends, func(o friend) bool { return o.Code == code })
	m.Old = append(slices.DeleteFunc(m.Old, func(o string) bool { return o == code }), m.Code)
	m.Code = code
	m.save()
	return nil
}

func (m *me) forget(code string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Friends = slices.DeleteFunc(m.Friends, func(o friend) bool { return o.Code == code })
	m.save()
}

// The permanent link opens docs/index.html, which goes on to docs/play.
// Browsers do not send what follows the #, so the site never sees the code.
const (
	siteOrigin    = "https://doug445.github.io"
	permanentSite = siteOrigin + "/polymath/"
)

// A player's own link has their name at the end. It works on any computer.
var permanentLink = regexp.MustCompile(`^` + regexp.QuoteMeta(permanentSite) + `#([A-Z2-7]{26})(?:/([^/#]*))?$`)

// readLink takes a permanent link apart. The name is "" when it has none.
func readLink(s string) (code, name string, ok bool) {
	m := permanentLink.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", "", false
	}
	name, err := url.PathUnescape(m[2])
	return m[1], cleanName(name, ""), err == nil
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
