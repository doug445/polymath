package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// openWindow shows url in its own app-style window, or failing that in the
// default browser. The channel closes when that window is known to be gone; it
// is nil when we cannot tell.
func openWindow(url string) (<-chan struct{}, error) {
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
		gone := make(chan struct{})
		started := time.Now()
		go func() {
			_ = cmd.Wait()
			// A quick exit means a Polymath window that was already open took
			// over, so this says nothing about when the player is done.
			if time.Since(started) > 10*time.Second {
				close(gone)
			}
		}()
		return gone, nil
	}
	if runtime.GOOS == "windows" {
		return nil, exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	for _, id := range []string{"org.chromium.Chromium", "com.google.Chrome", "com.brave.Browser"} {
		if exec.Command("flatpak", "info", id).Run() == nil {
			return nil, exec.Command("flatpak", append([]string{"run", id}, args...)...).Start()
		}
	}
	if runtime.GOOS == "darwin" { // only without the Mac app, which has its own window
		return nil, exec.Command("open", url).Start()
	}
	return nil, exec.Command("xdg-open", url).Start()
}
