package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"
)

// window is the browser's process that shows the game, as far as we know it.
type window struct {
	gone chan struct{} // closes when the window does; nil when we cannot tell
	pid  atomic.Int64  // 0 when we cannot tell
}

// watchWindow is for a window that the version before an update opened.
func watchWindow(pid int) *window {
	w := &window{}
	if pid == 0 {
		return w
	}
	w.gone = make(chan struct{})
	w.pid.Store(int64(pid))
	go func() {
		if p, err := os.FindProcess(pid); err == nil {
			_, _ = p.Wait()
		}
		close(w.gone)
	}()
	return w
}

// openWindow shows url in its own app-style window, or failing that in the
// default browser.
func openWindow(url string) (*window, error) {
	args := []string{"--app=" + url, "--window-size=1240,860", "--no-first-run", "--no-default-browser-check",
		"--autoplay-policy=no-user-gesture-required"} // the game starts with music
	// A profile of its own makes the process live exactly as long as the window.
	own := append([]string{"--user-data-dir=" + filepath.Join(configDir(), "window")}, args...)

	var bins []string
	if runtime.GOOS == "windows" {
		for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			if d := os.Getenv(v); d != "" {
				bins = append(bins, filepath.Join(d, `Microsoft\Edge\Application\msedge.exe`),
					filepath.Join(d, `Google\Chrome\Application\chrome.exe`))
			}
		}
	} else {
		bins = []string{"chromium-browser", "chromium", "google-chrome", "brave-browser", "microsoft-edge"}
	}
	for _, b := range bins {
		p, err := exec.LookPath(b)
		if err != nil {
			continue
		}
		cmd := exec.Command(p, own...)
		if cmd.Start() != nil {
			continue
		}
		go ownWindow(cmd.Process.Pid)
		w := &window{gone: make(chan struct{})}
		w.pid.Store(int64(cmd.Process.Pid))
		started := time.Now()
		go func() {
			_ = cmd.Wait()
			// A quick exit means a Polymath window that was already open took
			// over, so this says nothing about when the player is done.
			if time.Since(started) > 10*time.Second {
				close(w.gone)
			} else {
				w.pid.Store(0)
			}
		}()
		return w, nil
	}
	if runtime.GOOS == "windows" {
		return &window{}, exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	for _, id := range []string{"org.chromium.Chromium", "com.google.Chrome", "com.brave.Browser"} {
		if exec.Command("flatpak", "info", id).Run() == nil {
			return &window{}, exec.Command("flatpak", append([]string{"run", id}, args...)...).Start()
		}
	}
	if runtime.GOOS == "darwin" { // only without the Mac app, which has its own window
		return &window{}, exec.Command("open", url).Start()
	}
	return &window{}, exec.Command("xdg-open", url).Start()
}
