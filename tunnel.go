package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var tunnelURL = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)

const tunnelHelp = "Internet play needs Cloudflare's free tunnel helper, cloudflared, on the host's computer. " +
	"Windows: winget install --id Cloudflare.cloudflared. Linux: ./get-cloudflared.sh. Then host again."

var errNoCloudflared = errors.New(tunnelHelp)

func findCloudflared() (string, error) {
	exe := "cloudflared"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if p, err := exec.LookPath(exe); err == nil {
		return p, nil
	}
	var dirs []string
	if self, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(self))
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if d := os.Getenv(v); d != "" {
			dirs = append(dirs, filepath.Join(d, "cloudflared"))
		}
	}
	for _, d := range dirs {
		p := filepath.Join(d, exe)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", errNoCloudflared
}

// waitForName returns once Cloudflare's own name server knows the tunnel, about
// two seconds after it is up. A guest who came earlier would be told that the
// name does not exist, and their computer would remember that for a minute.
// Asking our usual resolver would do the same to us.
func waitForName(ctx context.Context, host string) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	r := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, "kevin.ns.cloudflare.com:53")
	}}
	for ctx.Err() == nil {
		if a, err := r.LookupHost(ctx, host+"."); err == nil && len(a) > 0 {
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// openTunnel publishes a local port at a random https address until ctx ends.
// onExit is called if the tunnel stops by itself after it was up.
func openTunnel(ctx context.Context, port int, onExit func()) (string, error) {
	bin, err := findCloudflared()
	if err != nil {
		return "", err
	}
	// An empty config keeps a config.yml of the user's own out of it.
	conf := filepath.Join(configDir(), "cloudflared-empty.yml")
	if err := os.WriteFile(conf, []byte("{}\n"), 0o600); err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, bin, "tunnel", "--config", conf, "--no-autoupdate",
		"--url", fmt.Sprintf("http://127.0.0.1:%d", port))
	log, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return "", err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return "", err
	}
	up := make(chan string, 1)
	exited := make(chan string, 1)
	go func() {
		defer cancel()
		url, last, sent := "", "", false
		sc := bufio.NewScanner(log)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			line := sc.Text()
			if strings.Contains(line, " ERR ") {
				last = line
			}
			if url == "" {
				url = tunnelURL.FindString(line)
			}
			if url != "" && !sent && strings.Contains(line, "Registered tunnel connection") {
				sent = true
				up <- url
			}
		}
		_ = cmd.Wait()
		if sent && ctx.Err() == nil {
			onExit()
		}
		exited <- last
	}()
	select {
	case url := <-up:
		waitForName(ctx, strings.TrimPrefix(url, "https://"))
		return url, nil // it runs on until the caller's ctx ends
	case last := <-exited:
		cancel()
		return "", fmt.Errorf("cloudflared stopped: %s", last)
	case <-time.After(45 * time.Second):
		cancel()
		return "", errors.New("the tunnel did not come up in 45 seconds; check your firewall or VPN, then host again")
	}
}
