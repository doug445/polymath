package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// tunnelURL finds the address in what the helper prints. Most have one name in
// front, but some have more, such as some-words.z1.trycloudflare.com.
var tunnelURL = regexp.MustCompile(`https://(?:[a-z0-9-]+\.){1,3}trycloudflare\.com\b`)

// findCloudflared returns Cloudflare's tunnel helper if this computer has it:
// installed by the player, or fetched by us before.
func findCloudflared() string {
	exe := "cloudflared"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if p, err := exec.LookPath(exe); err == nil {
		return p
	}
	dirs := []string{filepath.Join(configDir(), "bin")}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if d := os.Getenv(v); d != "" {
			dirs = append(dirs, filepath.Join(d, "cloudflared"))
		}
	}
	for _, d := range dirs {
		if p, err := exec.LookPath(filepath.Join(d, exe)); err == nil {
			return p
		}
	}
	return ""
}

const cloudflaredRelease = "https://api.github.com/repos/cloudflare/cloudflared/releases/latest"

// fetchCloudflared downloads the helper from Cloudflare's own release into dir
// and checks it against the digest that GitHub publishes.
func fetchCloudflared(ctx context.Context, release, dir string, progress func(string)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	get := func(url string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			return nil, err
		}
		r, err := http.DefaultClient.Do(req)
		if err == nil && r.StatusCode != http.StatusOK {
			r.Body.Close()
			err = fmt.Errorf("%s answered %s", req.URL.Host, r.Status)
		}
		return r, err
	}
	r, err := get(release)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	var rel struct {
		Assets []struct {
			Name, Digest string
			Size         int64
			URL          string `json:"browser_download_url"`
		}
	}
	if err := json.NewDecoder(r.Body).Decode(&rel); err != nil {
		return "", err
	}
	name, exe := "cloudflared-"+runtime.GOOS+"-"+runtime.GOARCH, "cloudflared"
	switch runtime.GOOS {
	case "windows":
		name, exe = name+".exe", exe+".exe"
	case "darwin":
		name += ".tgz"
	}
	for _, a := range rel.Assets {
		want, ok := strings.CutPrefix(a.Digest, "sha256:")
		if a.Name != name || !ok {
			continue
		}
		progress(fmt.Sprintf("Downloading Cloudflare's tunnel helper (%d MB). This happens only once.", (a.Size+500_000)/1_000_000))
		f, err := get(a.URL)
		if err != nil {
			return "", err
		}
		defer f.Body.Close()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		tmp, err := os.CreateTemp(dir, "download-*")
		if err != nil {
			return "", err
		}
		defer os.Remove(tmp.Name()) // does nothing once it is renamed
		sum := sha256.New()
		_, err = io.Copy(io.MultiWriter(tmp, sum), f.Body)
		if err = errors.Join(err, tmp.Close()); err != nil {
			return "", err
		}
		if got := hex.EncodeToString(sum.Sum(nil)); got != want {
			return "", errors.New("the download was damaged")
		}
		if strings.HasSuffix(name, ".tgz") {
			if err := unpack(tmp.Name(), exe); err != nil {
				return "", err
			}
		}
		p := filepath.Join(dir, exe)
		return p, errors.Join(os.Chmod(tmp.Name(), 0o700), os.Rename(tmp.Name(), p))
	}
	return "", fmt.Errorf("Cloudflare has no download for %s on %s", runtime.GOOS, runtime.GOARCH)
}

// unpack replaces a .tgz with the one file we want from it.
func unpack(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if err != nil {
			return fmt.Errorf("no %s in the download: %w", want, err)
		}
		if h.Name != want {
			continue
		}
		b, err := io.ReadAll(t)
		if err != nil {
			return err
		}
		f.Close()
		return os.WriteFile(path, b, 0o700)
	}
}

// stopped explains why cloudflared gave up, from the last line it wrote.
func stopped(last string) error {
	if strings.Contains(last, "status 429") {
		return errors.New("Cloudflare is refusing new tunnels from your network because too many were opened. Wait a while, then host again")
	}
	return fmt.Errorf("the tunnel helper stopped: %s", last)
}

// waitForName returns once Cloudflare's own name servers know the tunnel, which
// takes about ten seconds. A guest who came earlier would be told that the name
// does not exist, and their computer would remember that for a minute. Asking
// our usual resolver would do the same to us.
func waitForName(ctx context.Context, host string) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	// The parts of trycloudflare.com have different servers.
	_, zone, _ := strings.Cut(host, ".")
	names, _ := net.DefaultResolver.LookupNS(ctx, zone+".")
	var servers []string
	for _, ns := range names {
		a, _ := net.DefaultResolver.LookupHost(ctx, ns.Host)
		servers = append(servers, a...)
	}
	if len(servers) == 0 {
		return
	}
	var n atomic.Uint32
	r := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		s := servers[int(n.Add(1))%len(servers)]
		return new(net.Dialer).DialContext(ctx, network, net.JoinHostPort(s, "53"))
	}}
	settled(ctx, 300*time.Millisecond, 14, func() error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_, err := r.LookupNetIP(ctx, "ip4", host+".")
		return err
	})
}

// settled asks until it has had enough good answers in a row, because for some
// seconds the name servers go back and forth between yes and no. A server that
// does not answer counts for neither.
func settled(ctx context.Context, every time.Duration, enough int, ask func() error) {
	for good := 0; good < enough && ctx.Err() == nil; {
		var no *net.DNSError
		if err := ask(); err == nil {
			good++
		} else if errors.As(err, &no) && no.IsNotFound {
			good = 0
		}
		sleep(ctx, every)
	}
}

// openTunnel publishes a local port at a random https address until ctx ends.
// It fetches the tunnel helper first if this computer lacks it. onExit is
// called if the tunnel stops by itself after it was up.
func openTunnel(ctx context.Context, port int, progress func(string), onExit func()) (string, error) {
	bin := findCloudflared()
	if bin == "" {
		var err error
		if bin, err = fetchCloudflared(ctx, cloudflaredRelease, filepath.Join(configDir(), "bin"), progress); err != nil {
			return "", fmt.Errorf("could not get Cloudflare's tunnel helper: %w. Check your connection and host again", err)
		}
		progress("Creating your invite link. This takes about 15 seconds.")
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
			if line != "" {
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
		return "", stopped(last)
	case <-time.After(45 * time.Second):
		cancel()
		return "", fmt.Errorf("the tunnel did not come up in 45 seconds; check your firewall or VPN, then host again. The tunnel helper's last message: %s", <-exited)
	}
}
