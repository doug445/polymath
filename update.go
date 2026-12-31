package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	releases    = "https://github.com/doug445/polymath/releases"
	updateDir   = ".polymath-update-" // next to the program, so that the last step is a rename
	exitUpdated = 75                  // tells the Mac app to open its new version
)

var errUpdated = errors.New("updated")

// updater finds a newer release and puts it in the place of this program. It
// looks by itself, but installs only when the player says so.
type updater struct {
	base    string // where the releases are
	version string // that runs now
	target  string // what gets replaced: the program's file, or the whole Mac app
	file    string // the download for this computer
	ready   chan struct{}

	mu     sync.Mutex
	latest string // "" until we know
	step   string // "", "load", "install" or "restart"
	got    int64
	size   int64
	err    string
}

// newUpdater is nil for a program that did not come from a release.
func newUpdater() *updater {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return nil
	}
	u := &updater{base: releases, version: strings.TrimPrefix(version, "v"), target: exe, ready: make(chan struct{})}
	if b := os.Getenv("POLYMATH_RELEASES"); b != "" { // for tests
		u.base = b
	}
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		u.file = "polymath-linux-x64"
	case "linux/arm64":
		u.file = "polymath-linux-arm64"
	case "windows/amd64":
		u.file = "polymath-windows.exe"
	case "darwin/amd64", "darwin/arm64":
		u.file = "polymath-macos.dmg"
		app, ok := strings.CutSuffix(exe, "/Contents/Helpers/polymath")
		if !ok {
			return nil
		}
		u.target = app
	}
	if u.file == "" || numbers(u.version) == nil {
		return nil
	}
	return u
}

var versionForm = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)

// numbers takes a version apart. It is nil for anything but a release's.
func numbers(v string) []int {
	m := versionForm.FindStringSubmatch(v)
	if m == nil {
		return nil
	}
	var n []int
	for _, s := range m[1:] {
		i, _ := strconv.Atoi(s)
		n = append(n, i)
	}
	return n
}

// watch looks for a newer release now and then.
func (u *updater) watch(ctx context.Context) {
	u.tidy()
	for {
		wait := 6 * time.Hour
		if u.check(ctx) != nil {
			wait = 5 * time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// check asks which release is the latest. The answer is where the page of the
// latest release leads to, so it needs no account and has no small limit.
func (u *updater) check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u.base+"/latest", nil)
	if err != nil {
		return err
	}
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	to, err := resp.Location()
	if err != nil {
		return err
	}
	v := strings.TrimPrefix(path.Base(to.Path), "v")
	if numbers(v) == nil {
		return fmt.Errorf("no version in %s", to)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.step == "" {
		u.latest = v
	}
	return nil
}

// program is the file to start after the update.
func (u *updater) program() string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(u.target, "Contents/Helpers/polymath")
	}
	return u.target
}

func (u *updater) newer() bool { return slices.Compare(numbers(u.latest), numbers(u.version)) > 0 }

// view is what the start screen shows. It is nil until we know something.
func (u *updater) view() map[string]any {
	if u == nil {
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.latest == "" {
		return nil
	}
	return map[string]any{"latest": u.latest, "newer": u.newer(), "step": u.step, "got": u.got, "size": u.size, "error": u.err}
}

// start begins the update, and returns before it is done.
func (u *updater) start(ctx context.Context) error {
	if u == nil {
		return errors.New("this Polymath cannot update itself")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.step != "" {
		return nil
	}
	if !u.newer() {
		return errors.New("you have the newest version already")
	}
	u.step, u.got, u.size, u.err = "load", 0, 0, ""
	go func() {
		err := u.install(ctx)
		u.mu.Lock()
		defer u.mu.Unlock()
		if err != nil {
			u.step, u.err = "", "The update did not work: "+err.Error()+". Your present version is unchanged. You can also get the new one from https://github.com/doug445/polymath"
			return
		}
		u.step = "restart"
		time.AfterFunc(2*time.Second, func() { close(u.ready) }) // the page looks every 1.5 seconds
	}()
	return nil
}

// install replaces the program. If anything fails, the old one stays.
func (u *updater) install(ctx context.Context) error {
	if strings.Contains(u.target, "/AppTranslocation/") || strings.HasPrefix(u.target, "/Volumes/") {
		return errors.New("first drag Polymath onto Applications, and open it there")
	}
	tmp, err := os.MkdirTemp(filepath.Dir(u.target), updateDir)
	if err != nil {
		return fmt.Errorf("Polymath may not change its own folder: %w", err)
	}
	defer os.RemoveAll(tmp) // Windows keeps the old program until it ends; tidy does the rest
	hide(tmp)

	var list bytes.Buffer
	if err := u.fetch(ctx, "SHA256SUMS", &list); err != nil {
		return err
	}
	file := filepath.Join(tmp, u.file)
	if err := u.download(ctx, u.file, list.String(), file); err != nil {
		return err
	}
	u.mu.Lock()
	u.step = "install"
	u.mu.Unlock()

	fresh, program := file, file
	if runtime.GOOS == "darwin" {
		if fresh, err = unpackApp(ctx, file, tmp); err != nil {
			return err
		}
		program = filepath.Join(fresh, "Contents/Helpers/polymath")
	}
	// It has to run here before it may take over.
	test, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(test, program, "-version").Output()
	if err != nil {
		return fmt.Errorf("the new version does not run on this computer: %w", err)
	}
	if got := strings.TrimPrefix(strings.TrimSpace(string(out)), "polymath "); strings.TrimPrefix(got, "v") != u.latest {
		return fmt.Errorf("the download is version %q instead of %s", got, u.latest)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := swapIn(fresh, u.target, filepath.Join(tmp, "old")); err != nil {
		return err
	}
	u.manual(ctx, list.String())
	return nil
}

// swapIn puts fresh in the place of target, which moves to old. Only Linux can
// do that in one step.
func swapIn(fresh, target, old string) error {
	if runtime.GOOS == "linux" {
		return os.Rename(fresh, target)
	}
	if err := os.Rename(target, old); err != nil {
		return err
	}
	if err := os.Rename(fresh, target); err != nil {
		return errors.Join(err, os.Rename(old, target))
	}
	return nil
}

// unpackApp takes the app out of the .dmg.
func unpackApp(ctx context.Context, dmg, tmp string) (string, error) {
	disk, app := filepath.Join(tmp, "disk"), filepath.Join(tmp, "Polymath.app")
	run := func(name string, args ...string) error {
		if out, err := exec.CommandContext(ctx, name, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %w: %s", filepath.Base(name), err, bytes.TrimSpace(out))
		}
		return nil
	}
	if err := run("/usr/bin/hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", disk, dmg); err != nil {
		return "", err
	}
	err := run("/usr/bin/ditto", filepath.Join(disk, "Polymath.app"), app)
	_ = exec.Command("/usr/bin/hdiutil", "detach", "-quiet", "-force", disk).Run()
	if err != nil {
		return "", err
	}
	return app, run("/usr/bin/codesign", "--verify", "--deep", "--strict", app)
}

// download gets a file of the release and compares it with the list of checksums.
func (u *updater) download(ctx context.Context, name, list, to string) error {
	want := ""
	for line := range strings.Lines(list) {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			want = f[0]
		}
	}
	if want == "" {
		return fmt.Errorf("the release has no %s", name)
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	sum := sha256.New()
	err = errors.Join(u.fetch(ctx, name, io.MultiWriter(f, sum)), f.Sync(), f.Close())
	if err != nil {
		return err
	}
	if hex.EncodeToString(sum.Sum(nil)) != strings.ToLower(want) {
		return errors.New("the download was damaged. Please try again")
	}
	return nil
}

// fetch gets a file of the new release. It gives up when nothing comes for a while.
func (u *updater) fetch(ctx context.Context, name string, w io.Writer) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	const patience = 30 * time.Second
	stall := time.AfterFunc(patience, func() { cancel(errors.New("the download stopped coming")) })
	defer stall.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.base+"/download/v"+u.latest+"/"+name, nil)
	if err != nil {
		return err
	}
	c := http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 9 || via[0].URL.Scheme == "https" && r.URL.Scheme != "https" {
			return errors.New("the download leads somewhere strange")
		}
		return nil
	}}
	resp, err := c.Do(req)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: %s", name, resp.Status)
		}
		u.mu.Lock()
		u.got, u.size = 0, resp.ContentLength
		u.mu.Unlock()
		_, err = io.Copy(io.MultiWriter(w, writer(func(b []byte) {
			stall.Reset(patience)
			u.mu.Lock()
			u.got += int64(len(b))
			u.mu.Unlock()
		})), io.LimitReader(resp.Body, 1<<30))
	}
	if err != nil && context.Cause(ctx) != nil {
		return context.Cause(ctx)
	}
	return err
}

type writer func([]byte)

func (w writer) Write(b []byte) (int, error) { w(b); return len(b), nil }

// manual renews the manual pages that install.sh put there. The Mac app has them inside.
func (u *updater) manual(ctx context.Context, list string) {
	home, err := os.UserHomeDir()
	if err != nil || runtime.GOOS != "linux" || filepath.Dir(u.target) != filepath.Join(home, ".local/bin") {
		return
	}
	for _, page := range []string{"polymath.6", "polymath-questions.5"} {
		file := filepath.Join(home, ".local/share/man/man"+path.Ext(page)[1:], page)
		if _, err := os.Stat(file); err != nil {
			continue
		}
		_ = os.Remove(file + ".new")
		if err = u.download(ctx, page, list, file+".new"); err == nil {
			err = errors.Join(os.Chmod(file+".new", 0o644), os.Rename(file+".new", file))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "could not update the manual:", err)
			_ = os.Remove(file + ".new")
		}
	}
}

// tidy removes what earlier updates left, but not one that may still be running.
func (u *updater) tidy() {
	dir := filepath.Dir(u.target)
	all, _ := os.ReadDir(dir)
	for _, e := range all {
		if i, err := e.Info(); err == nil && e.IsDir() && strings.HasPrefix(e.Name(), updateDir) && time.Since(i.ModTime()) > time.Hour {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

// resume is what the old version hands to the new one, so that it goes on in
// the same window: the address of the start screen, and the window's process.
type resume struct {
	port  int
	token string
	pid   int
}

const resumeVar = "POLYMATH_RESUME"

func (r resume) String() string { return fmt.Sprint(resumeVar, "=", r.port, " ", r.token, " ", r.pid) }

func resumed() (r resume) {
	if _, err := fmt.Sscan(os.Getenv(resumeVar), &r.port, &r.token, &r.pid); err != nil {
		r = resume{}
	}
	_ = os.Unsetenv(resumeVar)
	return r
}
