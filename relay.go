package main

import (
	"bufio"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// The host and the guests meet at public message services. The host listens
// there under a name that comes from the invite code, so there is no address
// that could change, and nobody needs an open port. Everybody uses all of the
// services at once: any single one that works is enough. The messages are
// encrypted with a key from the code, so the services learn neither the code
// nor what is said. web/wire.js is the guests' side.

type relay struct {
	URL string `json:"url"` // of an MQTT server that speaks WebSocket
	Max int    `json:"max"` // bytes in one message; more would break the connection
}

// The same list is in web/wire.js.
var relays = []relay{
	{"wss://broker.emqx.io:8084/mqtt", 900_000},
	{"wss://broker.hivemq.com:8884/mqtt", 900_000},
	{"wss://public:public@public.cloud.shiftr.io/mqtt", 60_000},
}

// moreRelays is where new services can be announced to every Polymath out
// there, in case one of the above ever closes.
const moreRelays = permanentSite + "relays.json"

const maxRelays = 6

func derive(code, use string) []byte {
	b, err := hkdf.Key(sha256.New, []byte(code), nil, "polymath "+use, 32)
	if err != nil {
		panic(err) // only for impossible lengths
	}
	return b
}

// place is the public name of a topic to leave messages at.
func place(code, use string) string {
	return "polymath/" + hex.EncodeToString(derive(code, "topic "+use)[:20])
}

type key struct{ cipher.AEAD }

func newKey(secret []byte) key {
	b, err := aes.NewCipher(secret)
	if err != nil {
		panic(err)
	}
	g, err := cipher.NewGCMWithRandomNonce(b)
	if err != nil {
		panic(err)
	}
	return key{g}
}

// seal ties the message to its topic, so that it cannot be replayed elsewhere.
func (k key) seal(topic string, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return k.Seal(nil, nil, b, []byte(topic))
}

func (k key) open(topic string, b []byte, v any) bool {
	p, err := k.Open(nil, nil, b, []byte(topic))
	return err == nil && json.Unmarshal(p, v) == nil
}

// air is our connection to all the services.
type air struct {
	ctx    context.Context
	in     func(topic string, b []byte) // called from several goroutines
	change func(up int)                 // how many services we are connected to; may be nil

	mu     sync.Mutex
	topics []string
	links  []*link
	up     int
	seen   map[[12]byte]bool // each message arrives once from each service
	order  [][12]byte
}

type link struct {
	relay
	out chan []byte
}

// newAir needs an add to get going.
func newAir(ctx context.Context, topics []string, in func(string, []byte), change func(int)) *air {
	return &air{ctx: ctx, topics: topics, in: in, change: change, seen: map[[12]byte]bool{}}
}

// limit gives a way to hang up before our context ends. It goes before add.
func (a *air) limit() func() {
	ctx, end := context.WithCancel(a.ctx)
	a.ctx = ctx
	return end
}

func (a *air) add(list []relay) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range list {
		u, err := url.Parse(r.URL)
		if err != nil || u.Scheme != "wss" && u.Hostname() != "127.0.0.1" || len(a.links) >= maxRelays ||
			slices.ContainsFunc(a.links, func(l *link) bool { return l.URL == r.URL }) {
			continue
		}
		l := &link{r, make(chan []byte, 256)}
		a.links = append(a.links, l)
		go a.keep(l)
	}
}

// learn adds the services that we were not born with.
func (a *air) learn(from string) {
	if from == "" {
		return
	}
	b, status, err := fetch(a.ctx, "GET", from, nil)
	var more []relay
	if err == nil && status == http.StatusOK && json.Unmarshal(b, &more) == nil {
		a.add(more)
	}
}

// listen adds a topic.
func (a *air) listen(topic string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if slices.Contains(a.topics, topic) {
		return
	}
	a.topics = append(a.topics, topic)
	for _, l := range a.links {
		select {
		case l.out <- packet(0x82, []byte{0, 2}, text(topic), []byte{0}):
		default:
		}
	}
}

// send leaves a message at every service. Nobody confirms it: whoever needs
// an answer repeats the message until it comes.
func (a *air) send(topic string, b []byte) {
	p := packet(0x30, text(topic), b)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, l := range a.links {
		if len(b) <= l.Max {
			select {
			case l.out <- p:
			default: // too slow, or not connected
			}
		}
	}
}

func (a *air) heard(topic string, b []byte) {
	if len(b) < 12 {
		return
	}
	nonce := [12]byte(b)
	a.mu.Lock()
	if a.seen[nonce] {
		a.mu.Unlock()
		return
	}
	a.seen[nonce] = true
	if a.order = append(a.order, nonce); len(a.order) > 4096 {
		delete(a.seen, a.order[0])
		a.order = a.order[1:]
	}
	a.mu.Unlock()
	a.in(topic, b)
}

func (a *air) count(d int) {
	a.mu.Lock()
	a.up += d
	up := a.up
	a.mu.Unlock()
	if a.change != nil {
		a.change(up)
	}
}

// keep stays connected to one service for as long as we live.
func (a *air) keep(l *link) {
	for wait := time.Second; a.ctx.Err() == nil; {
		began := time.Now()
		_ = a.connect(l)
		if time.Since(began) > time.Minute {
			wait = time.Second
		}
		sleep(a.ctx, wait)
		wait = min(2*wait, 20*time.Second)
	}
}

// ---- just enough MQTT 3.1.1 ----

const (
	pingEvery  = 20 * time.Second
	silentFor  = 50 * time.Second // then the connection is dead, whatever it says
	maxMessage = 1 << 20
)

func text(s string) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(s))), s...)
}

func packet(kind byte, parts ...[]byte) []byte {
	body := slices.Concat(parts...)
	return append(binary.AppendUvarint([]byte{kind}, uint64(len(body))), body...)
}

func readPacket(r *bufio.Reader) (kind byte, body []byte, err error) {
	if kind, err = r.ReadByte(); err != nil {
		return
	}
	n, err := binary.ReadUvarint(r)
	if err != nil {
		return
	}
	if n > maxMessage {
		return 0, nil, errors.New("message too long")
	}
	body = make([]byte, n)
	_, err = io.ReadFull(r, body)
	return
}

// connect returns when the connection has ended.
func (a *air) connect(l *link) error {
	u, err := url.Parse(l.URL)
	if err != nil {
		return err
	}
	who := u.User
	u.User = nil
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	dial, done := context.WithTimeout(ctx, 15*time.Second)
	defer done()
	ws, _, err := websocket.Dial(dial, u.String(), &websocket.DialOptions{Subprotocols: []string{"mqtt"}})
	if err != nil {
		return err
	}
	defer ws.CloseNow()
	ws.SetReadLimit(2 * maxMessage)
	c := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	r := bufio.NewReader(c)

	flags, login := byte(2), []byte(nil) // a clean session
	if who != nil {
		pass, _ := who.Password()
		flags, login = flags|0xC0, slices.Concat(text(who.Username()), text(pass))
	}
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := c.Write(packet(0x10, text("MQTT"), []byte{4, flags, 0, 60}, text("pm"+rand.Text()[:18]), login)); err != nil {
		return err
	}
	if kind, b, err := readPacket(r); err != nil || kind != 0x20 || len(b) != 2 || b[1] != 0 {
		return fmt.Errorf("%s refused us: %w", u.Host, err)
	}
	sub := []byte{0, 1}
	a.mu.Lock()
	topics := slices.Clone(a.topics)
	a.mu.Unlock()
	for _, t := range topics {
		sub = append(append(sub, text(t)...), 0)
	}
	if len(topics) > 0 { // asking for nothing is an error, and they hang up
		if _, err := c.Write(packet(0x82, sub)); err != nil {
			return err
		}
	}
	for ready := len(topics) == 0; !ready; {
		kind, b, err := readPacket(r)
		if err != nil {
			return err
		}
		if ready = kind == 0x90; ready && slices.Contains(b[min(2, len(b)):], 0x80) {
			return fmt.Errorf("%s does not let us listen", u.Host)
		}
	}
	_ = c.SetDeadline(time.Time{})
	for len(l.out) > 0 {
		<-l.out // from before; it has been repeated since, or nobody cares
	}
	a.mu.Lock()
	late := len(a.topics) > len(topics)
	a.mu.Unlock()
	if late { // the request for the new topic may have been thrown away just now
		return errors.New("one more topic")
	}
	a.count(1)
	defer a.count(-1)

	go func() {
		defer cancel()
		ping := time.NewTicker(pingEvery)
		defer ping.Stop()
		for {
			p := []byte{0xC0, 0}
			select {
			case <-ctx.Done():
				return
			case p = <-l.out:
			case <-ping.C:
			}
			_ = c.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if _, err := c.Write(p); err != nil {
				return
			}
		}
	}()
	for {
		_ = c.SetReadDeadline(time.Now().Add(silentFor))
		kind, b, err := readPacket(r)
		if err != nil {
			return err
		}
		if kind>>4 != 3 || kind&6 != 0 || len(b) < 2 {
			continue
		}
		n := 2 + int(binary.BigEndian.Uint16(b))
		if n <= len(b) && strings.HasPrefix(string(b[2:n]), "polymath/") {
			a.heard(string(b[2:n]), b[n:])
		}
	}
}
