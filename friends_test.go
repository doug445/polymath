package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRelay behaves like ntfy as far as we use it.
func fakeRelay(t *testing.T) (string, *[]string) {
	var mu sync.Mutex
	box := map[string][]string{}
	var seen []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			box[r.URL.Path] = append(box[r.URL.Path], string(b))
			seen = append(seen, r.URL.Path+" "+string(b))
			return
		}
		fmt.Fprintln(w, `{"event":"open"}`)
		for _, m := range box[strings.TrimSuffix(r.URL.Path, "/json")] {
			_ = json.NewEncoder(w).Encode(map[string]string{"event": "message", "message": m})
		}
	}))
	t.Cleanup(s.Close)
	return s.URL, &seen
}

func TestMailbox(t *testing.T) {
	ctx := context.Background()
	relay, seen := fakeRelay(t)
	const code = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if got, err := lookup(ctx, relay, code); got != "" || err != nil {
		t.Fatal("an empty mailbox gave", got, err)
	}
	for _, base := range []string{"https://old-one.trycloudflare.com", "https://new-one.trycloudflare.com"} {
		if err := announce(ctx, relay, code, base); err != nil {
			t.Fatal(err)
		}
	}
	// None of these may lead a guest anywhere: other sites, and rubbish.
	for _, base := range []string{"https://example.com", "http://a.trycloudflare.com", "https://a.trycloudflare.com.example.com", "https://a.trycloudflare.com/x"} {
		if err := announce(ctx, relay, code, base); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := fetch(ctx, "POST", relay+"/"+mailbox(code), []byte("rubbish")); err != nil {
		t.Fatal(err)
	}
	if got, err := lookup(ctx, relay, code); got != "https://new-one.trycloudflare.com" || err != nil {
		t.Fatal("got", got, err)
	}
	const deeper = "https://some-words.z1.trycloudflare.com" // Cloudflare gives out these, too
	if err := announce(ctx, relay, code, deeper); err != nil {
		t.Fatal(err)
	}
	if got, err := lookup(ctx, relay, code); got != deeper || err != nil {
		t.Fatal("got", got, err)
	}
	if got, _ := lookup(ctx, relay, code+"X"); got != "" {
		t.Fatal("another code found", got)
	}
	for _, s := range *seen {
		if strings.Contains(s, code) || strings.Contains(s, "trycloudflare") {
			t.Fatal("the message service can read", s)
		}
	}
}

func TestInviteOnlyOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	host := loadMe("")
	host.setName("Ada")
	tb := newTable(open(t, ""), loadRecords(""), host)
	srv := httptest.NewServer(tb.handler())
	defer srv.Close()

	// Send the tunnel's address to the test server, and fail for any other.
	const base = "https://some-words.trycloudflare.com"
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Host, ".trycloudflare.com") {
			if "https://"+r.URL.Host != base {
				return nil, fmt.Errorf("that game is over")
			}
			r.URL.Scheme, r.URL.Host = "http", strings.TrimPrefix(srv.URL, "http://")
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	defer func() { http.DefaultClient.Transport = old }()

	path := filepath.Join(t.TempDir(), "me.json")
	guest := loadMe(path)
	if _, err := guest.accept(ctx, base+"/?code=WRONG"); err != errWrongCode {
		t.Fatal("a wrong code gave", err)
	}
	if _, err := guest.accept(ctx, srv.URL+"/?code="+tb.code); err != nil || len(guest.friends()) != 0 {
		t.Fatal("a local game should open but not be kept:", err, guest.friends())
	}
	link := base + "/?code=" + tb.code
	if u, err := guest.accept(ctx, link); u != link || err != nil {
		t.Fatal(u, err)
	}

	// Another day: the guest starts looking first, and finds only an old game.
	guest = loadMe(path)
	if f := guest.friends(); len(f) != 1 || f[0] != (friend{"Ada", host.Code}) {
		t.Fatal("remembered", f)
	}
	relay, _ := fakeRelay(t)
	if err := announce(ctx, relay, host.Code, "https://last-week.trycloudflare.com"); err != nil {
		t.Fatal(err)
	}
	found := make(chan string, 1)
	go func() {
		u, err := guest.find(ctx, relay, guest.friends()[0].Code, 20*time.Millisecond)
		if err != nil {
			u = err.Error()
		}
		found <- u
	}()
	select {
	case u := <-found:
		t.Fatal("found a game that is over:", u)
	case <-time.After(100 * time.Millisecond):
	}
	up := make(chan bool, 1)
	go keepAnnouncing(ctx, relay, host.Code, base, func(ok bool) { up <- ok })
	if !<-up {
		t.Fatal("not announced")
	}
	if u := <-found; u != link {
		t.Fatal("found", u)
	}

	guest.remember(friend{"", host.Code}) // the host has not typed a name yet
	if f := guest.friends(); len(f) != 1 || f[0].Name != "Ada" {
		t.Fatal("the name was lost:", f)
	}
	guest.forget(host.Code)
	if len(loadMe(path).friends()) != 0 {
		t.Fatal("not forgotten")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "me.json")
	a := loadMe(path)
	a.setName("  Ada\x00  ")
	b := loadMe(path)
	if b.Code != a.Code || len(b.Code) < 26 || b.Name != "Ada" {
		t.Fatal("not kept:", b.Name, len(b.Code))
	}
	if err := os.WriteFile(path, []byte("{damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := loadMe(path); c.Code == "" || c.Code == a.Code {
		t.Fatal("a damaged file should give a new code")
	}
	if _, err := os.Stat(path + ".damaged"); err != nil {
		t.Fatal("the damaged file was not set aside")
	}
}

func TestSettled(t *testing.T) {
	no, silent := error(&net.DNSError{IsNotFound: true}), error(&net.DNSError{IsTimeout: true})
	answers := []error{no, nil, nil, no, nil, silent, nil, nil}
	asked := 0
	settled(context.Background(), 0, 3, func() error { asked++; return answers[asked-1] })
	if asked != len(answers) {
		t.Fatal("stopped after answer", asked)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	settled(ctx, time.Millisecond, 3, func() error { return no }) // must give up in the end
}

func TestPermanentLink(t *testing.T) {
	code := loadMe("").Code
	if m := permanentLink.FindStringSubmatch(permanentSite + "#" + code); m == nil || m[1] != code {
		t.Fatal("our own permanent link is not recognised")
	}
	for _, s := range []string{permanentSite, permanentSite + "#", permanentSite + "?code=" + code, "https://example.com/polymath/#" + code} {
		if permanentLink.MatchString(s) {
			t.Error("took", s)
		}
	}
	// The page behind the link must look in the same place in the same way.
	js, err := os.ReadFile("docs/join.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), `const relay = "`+relay+`"`) {
		t.Error("docs/join.js looks elsewhere")
	}
	if !strings.Contains(string(js), "/"+strings.ReplaceAll(strings.ReplaceAll(tunnelBase.String(), "?:", ""), "/", `\/`)+"/") {
		t.Error("docs/join.js accepts other addresses")
	}
}

// A permanent link is kept from the moment it is pasted, game or no game.
func TestPermanentLinkIsKept(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	path := filepath.Join(t.TempDir(), "me.json")
	a := &app{me: loadMe(path)}
	code := loadMe("").Code
	if _, err := a.join(ctx, " "+permanentSite+"#"+code+"\n"); err == nil {
		t.Fatal("joined a game that does not exist")
	}
	if f := loadMe(path).friends(); len(f) != 1 || f[0].Code != code {
		t.Fatal("kept", f)
	}
}
