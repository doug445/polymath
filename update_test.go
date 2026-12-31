package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

// shop is a stand-in for the releases on GitHub.
func shop(t *testing.T, latest string, files map[string]string) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			http.Redirect(w, r, "/tag/v"+latest, http.StatusFound)
		} else if b, ok := files[strings.TrimPrefix(r.URL.Path, "/download/v"+latest+"/")]; ok {
			_, _ = io.WriteString(w, b)
		} else {
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func TestUpdateCheck(t *testing.T) {
	for _, c := range []struct {
		have, latest string
		newer        bool
	}{{"2.3.0", "2.3.0", false}, {"2.3.0", "2.3.1", true}, {"2.9.0", "2.10.0", true}, {"2.10.0", "2.9.9", false}, {"3.0.0", "2.9.9", false}} {
		u := &updater{base: shop(t, c.latest, nil).URL, version: c.have}
		if u.view() != nil {
			t.Error("says something before it knows")
		}
		if err := u.check(t.Context()); err != nil || u.view()["newer"] != c.newer {
			t.Error(c, u.view(), err)
		}
		if !c.newer && u.start(t.Context()) == nil {
			t.Error("installed", c.latest, "over", c.have)
		}
	}
	u := &updater{base: shop(t, "strange", nil).URL, version: "2.3.0"}
	if u.check(t.Context()) == nil || u.view() != nil {
		t.Error("took any address for a version")
	}
	for _, v := range []string{"dev", "2.3.0-pre", "v2.3.0", "2.3", "2.3.0-5-gabcdef0"} {
		if numbers(v) != nil {
			t.Error(v, "counts as a release")
		}
	}
	var none *updater
	if none.view() != nil || none.start(t.Context()) == nil {
		t.Error("a program without an updater offers an update")
	}
	if r := (resume{1234, "ABC", 56}); true {
		t.Setenv(resumeVar, strings.TrimPrefix(r.String(), resumeVar+"="))
		if got := resumed(); got != r || os.Getenv(resumeVar) != "" {
			t.Error("handed over", got)
		}
	}
}

// TestUpdate plays the whole story with real programs: an old one finds a new
// one, refuses it while it is damaged, and then becomes it.
func TestUpdate(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("mac/test.sh does this with the app")
	}
	u := &updater{target: "x"}
	for _, f := range []string{"linux/amd64 polymath-linux-x64", "linux/arm64 polymath-linux-arm64", "windows/amd64 polymath-windows.exe"} {
		if sys, name, _ := strings.Cut(f, " "); sys == runtime.GOOS+"/"+runtime.GOARCH {
			u.file = name
		}
	}
	if u.file == "" {
		t.Skip("no release for this computer")
	}
	dir := t.TempDir()
	home, bin := filepath.Join(dir, "home"), filepath.Join(dir, "home", ".local", "bin")
	page := filepath.Join(home, ".local", "share", "man", "man6", "polymath.6")
	for _, d := range []string{bin, filepath.Dir(page)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	exe, fresh := filepath.Join(bin, "polymath.exe"), filepath.Join(dir, "fresh.exe")
	for v, file := range map[string]string{"1.2.3": exe, "9.9.9": fresh} {
		if out, err := exec.Command("go", "build", "-ldflags", "-X main.version="+v, "-o", file, ".").CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	b, err := os.ReadFile(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("old page"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{u.file: string(b[:len(b)-1]), "polymath.6": "new page"}
	files["SHA256SUMS"] = fmt.Sprintf("%x  %s\n%x  polymath.6\n", sha256.Sum256(b), u.file, sha256.Sum256([]byte("new page")))

	cmd := exec.Command(exe, "-no-window")
	// The proxy that is not there keeps it away from the real message services.
	cmd.Env = append(os.Environ(), "HTTPS_PROXY=http://127.0.0.1:1", "POLYMATH_RELEASES="+shop(t, "9.9.9", files).URL,
		"HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "AppData="+filepath.Join(home, "AppData"))
	log, err := os.Create(filepath.Join(dir, "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if runtime.GOOS == "windows" { // the new one is a child of the old one
			_ = exec.Command("taskkill", "/T", "/F", "/PID", fmt.Sprint(cmd.Process.Pid)).Run()
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			b, _ := os.ReadFile(log.Name())
			t.Logf("the program said: %s", b)
		}
	})
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(40 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("never happened: ", what)
			}
		}
	}
	var site string
	until("the program starts", func() bool {
		b, _ := os.ReadFile(log.Name())
		if m := regexp.MustCompile(`Your window: (\S+)start\.html#(\w+)`).FindSubmatch(b); m != nil {
			site = string(m[1]) + string(m[2])
		}
		return site != ""
	})
	var now struct {
		Version string
		Online  bool
		Update  struct {
			Latest, Step, Error string
			Newer               bool
		}
	}
	look := func() bool {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", site+"/online", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		now.Update.Error = ""
		return json.NewDecoder(resp.Body).Decode(&now) == nil
	}
	press := func() {
		resp, err := http.PostForm(site+"/update", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if b, _ := io.ReadAll(resp.Body); strings.Contains(string(b), "error") {
			t.Fatal(string(b))
		}
	}
	left := func() (n int) {
		all, _ := filepath.Glob(filepath.Join(bin, updateDir+"*"))
		return len(all)
	}

	until("it finds the new version", func() bool { return look() && now.Update.Newer })
	if now.Online {
		t.Error("the test reached the real message services")
	}
	if now.Version != "1.2.3" || now.Update.Latest != "9.9.9" {
		t.Fatalf("%+v", now)
	}
	press()
	until("it notices the damage", func() bool { return look() && now.Update.Error != "" })
	if !strings.Contains(now.Update.Error, "damaged") || now.Version != "1.2.3" || left() != 0 {
		t.Fatalf("%+v, %d folders left", now, left())
	}
	if out, err := exec.Command(exe, "-version").Output(); err != nil || strings.TrimSpace(string(out)) != "polymath 1.2.3" {
		t.Fatalf("the old program was touched: %s %v", out, err)
	}

	files[u.file] = string(b)
	press()
	until("the new version answers at the old address", func() bool { return look() && now.Version == "9.9.9" })
	if out, err := exec.Command(exe, "-version").Output(); err != nil || strings.TrimSpace(string(out)) != "polymath 9.9.9" {
		t.Fatalf("on disk: %s %v", out, err)
	}
	if runtime.GOOS == "linux" {
		if b, _ := os.ReadFile(page); string(b) != "new page" {
			t.Errorf("the manual is still %q", b)
		}
		if left() != 0 {
			t.Error("the update left its folder behind")
		}
	}
	until("it knows that it is the newest", func() bool { return look() && now.Update.Latest == "9.9.9" && !now.Update.Newer })
}
