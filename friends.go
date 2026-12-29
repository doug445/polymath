package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// A tunnel gets a new address each time. The host leaves it, encrypted, in a
// mailbox at a public message service, where guests from earlier games look.
// Mailbox name and key both come from the invite code, so the service learns
// neither the address nor the code.
const relay = "https://ntfy.sh"

// The permanent link opens docs/index.html, which finds the game from there.
// Browsers do not send what follows the #, so the site never sees the code.
const permanentSite = "https://doug445.github.io/polymath/"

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

var tunnelBase = regexp.MustCompile(`^https://(?:[a-z0-9-]+\.){1,3}trycloudflare\.com$`)

func derive(code, use string) []byte {
	b, err := hkdf.Key(sha256.New, []byte(code), nil, "polymath "+use, 32)
	if err != nil {
		panic(err) // only for impossible lengths
	}
	return b
}

func mailbox(code string) string { return hex.EncodeToString(derive(code, "mailbox")[:20]) }

func sealer(code string) cipher.AEAD {
	b, err := aes.NewCipher(derive(code, "key"))
	if err != nil {
		panic(err)
	}
	g, err := cipher.NewGCMWithRandomNonce(b)
	if err != nil {
		panic(err)
	}
	return g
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
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	return b, r.StatusCode, err
}

// announce leaves the address of our game in the mailbox.
func announce(ctx context.Context, relay, code, base string) error {
	msg := base64.StdEncoding.EncodeToString(sealer(code).Seal(nil, nil, []byte(base), nil))
	_, status, err := fetch(ctx, "POST", relay+"/"+mailbox(code), []byte(msg))
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("the message service answered %d", status)
	}
	return err
}

// lookup returns the newest address in the mailbox, or "" when there is none.
func lookup(ctx context.Context, relay, code string) (string, error) {
	b, status, err := fetch(ctx, "GET", relay+"/"+mailbox(code)+"/json?poll=1&since=all", nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("the message service answered %d", status)
	}
	base := ""
	for sc := bufio.NewScanner(bytes.NewReader(b)); sc.Scan(); {
		var m struct{ Event, Message string }
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Event != "message" {
			continue
		}
		sealed, err := base64.StdEncoding.DecodeString(m.Message)
		if err != nil {
			continue
		}
		if p, err := sealer(code).Open(nil, nil, sealed, nil); err == nil && tunnelBase.Match(p) {
			base = string(p)
		}
	}
	return base, nil
}

var (
	errWrongCode = errors.New("the host no longer accepts this invite; ask for a new one")
	errOldHost   = errors.New("the host has an older Polymath")
)

// hello asks a host for their name, which also shows that the game is up and
// that the code is good.
func hello(ctx context.Context, base, code string) (string, error) {
	b, status, err := fetch(ctx, "GET", base+"/hello?"+url.Values{"code": {code}}.Encode(), nil)
	if err != nil {
		return "", err
	}
	switch status {
	case http.StatusOK:
		var m struct{ Name string }
		err := json.Unmarshal(b, &m)
		return m.Name, err
	case http.StatusForbidden:
		return "", errWrongCode
	case http.StatusNotFound:
		return "", errOldHost
	}
	return "", fmt.Errorf("the game's address answered %d", status)
}

// accept checks an invite link and remembers its host. Links to a game on the
// local network are not kept: their code is for one session.
func (m *me) accept(ctx context.Context, link string) (string, error) {
	link, err := checkInvite(link)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(link)
	base, code := u.Scheme+"://"+u.Host, u.Query().Get("code")
	var name string
	for try := range 3 {
		if try > 0 {
			sleep(ctx, time.Second)
		}
		if name, err = hello(ctx, base, code); err == nil || err == errWrongCode || err == errOldHost {
			break
		}
	}
	switch {
	case err == errOldHost:
		return link, nil
	case err == errWrongCode:
		return "", err
	case err != nil:
		return "", errors.New("cannot reach this game. Check that the host is still running it and that this is the newest link")
	}
	if tunnelBase.MatchString(base) {
		m.remember(friend{name, code})
	}
	return link, nil
}

// find waits until a remembered host has a game up, and returns its link.
func (m *me) find(ctx context.Context, relay string, code string, every time.Duration) (string, error) {
	for failed := 0; ctx.Err() == nil; sleep(ctx, every) {
		base, err := lookup(ctx, relay, code)
		if err != nil {
			if failed++; failed == 4 {
				return "", errors.New("cannot look up your friend's game right now. Ask for the invite link instead")
			}
			continue
		}
		failed = 0
		if base == "" {
			continue
		}
		// The newest address may be from a game that is over.
		if name, err := hello(ctx, base, code); err == nil {
			m.remember(friend{name, code})
			return base + "/?" + url.Values{"code": {code}}.Encode(), nil
		}
	}
	return "", ctx.Err()
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// keepAnnouncing repeats the address while we host, because the service
// forgets it after twelve hours. told hears after each try whether friends can
// find us.
func keepAnnouncing(ctx context.Context, relay, code, base string, told func(ok bool)) {
	for ctx.Err() == nil {
		wait := 4 * time.Hour
		err := announce(ctx, relay, code, base)
		if err != nil {
			fmt.Println("The permanent link cannot find this game yet:", strings.ReplaceAll(err.Error(), mailbox(code), "…"))
			wait = time.Minute
		}
		told(err == nil)
		sleep(ctx, wait)
	}
}
