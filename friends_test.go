package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
}

// A permanent link is kept from the moment it is pasted, whether or not the
// friend is there. Meanwhile, we have a game of our own.
func TestPermanentLinkIsKept(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	path := filepath.Join(t.TempDir(), "me.json")
	a := &app{ctx: ctx, me: loadMe(path), lib: open(t, ""), records: loadRecords("")}
	code := loadMe("").Code
	page, err := a.join(" " + permanentSite + "#" + code + "\n")
	if err != nil || !strings.HasPrefix(page, "http://127.0.0.1:") || !strings.Contains(page, "code="+a.me.code()+"&host=") {
		t.Fatal(page, err)
	}
	if f := loadMe(path).friends(); len(f) != 1 || f[0].Code != code {
		t.Fatal("kept", f)
	}
	a.me.remember(friend{"Ada", code})
	a.me.remember(friend{"", code}) // the host has not typed a name yet
	if f := a.me.friends(); len(f) != 1 || f[0].Name != "Ada" {
		t.Fatal("the name was lost:", f)
	}
	a.me.forget(code)
	if len(loadMe(path).friends()) != 0 {
		t.Fatal("not forgotten")
	}
}
