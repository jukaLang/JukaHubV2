package main

// cast_tunnel.go — a public Screen Share link that needs no account.
//
// The Tailscale Funnel (cast_internet.go) publishes the watch link on the
// tailnet's own name, but only where Tailscale is installed and signed in and
// the admin console has switched Funnel on. On a PC with neither, the Share
// chip used to fall back to the local Wi-Fi address, which a viewer in another
// home cannot open.
//
// A Cloudflare Quick Tunnel needs no account and no setup: cloudflared is one
// program, and `cloudflared tunnel --url http://127.0.0.1:<port>` prints a
// public https address of the form https://<random>.trycloudflare.com. It
// serves the very same companion server, so the watch page and its token are
// unchanged. The address is temporary: it lives while the share lives, and it
// closes with sharing, the companion server or JukaHub exiting.
//
// cloudflared is downloaded from Cloudflare's GitHub release the first time it
// is needed (the same release-asset path the other helper tools use), and its
// path is kept beside them.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// cloudflaredAssetName is the release asset for one platform, or false when
// Cloudflare publishes no single-file program for it. Pure.
func cloudflaredAssetName(goos, goarch string) (string, bool) {
	switch goos {
	case "windows":
		switch goarch {
		case "amd64":
			return "cloudflared-windows-amd64.exe", true
		case "386":
			return "cloudflared-windows-386.exe", true
		case "arm64":
			return "cloudflared-windows-arm64.exe", true
		}
	case "linux":
		switch goarch {
		case "amd64":
			return "cloudflared-linux-amd64", true
		case "386":
			return "cloudflared-linux-386", true
		case "arm64":
			return "cloudflared-linux-arm64", true
		case "arm":
			return "cloudflared-linux-arm", true
		}
	}
	return "", false
}

// castTunnelInstallName is the file name cloudflared is installed under: the
// name getToolPath looks for, not the release file name, so the downloaded
// program is found on the next run. Pure.
func castTunnelInstallName(goos string) string {
	if goos == "windows" {
		return "cloudflared.exe"
	}
	return "cloudflared"
}

// castTunnelCLI is the cloudflared program to run, or "" when there is none.
// getToolPath answers with the bare name when the program is nowhere, so the
// answer is only used when it names a real file.
func castTunnelCLI() string {
	p := getToolPath("cloudflared", nil)
	if p == "" {
		return ""
	}
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return ""
	}
	return p
}

// castTunnelSupported reports whether a quick tunnel can be had here: the
// program is installed, or Cloudflare publishes one for this platform.
func castTunnelSupported() bool {
	if castTunnelCLI() != "" {
		return true
	}
	_, ok := cloudflaredAssetName(runtime.GOOS, runtime.GOARCH)
	return ok
}

// castTunnelURL finds the public address of a quick tunnel in one line of
// cloudflared's output ("" when the line carries none). Pure.
func castTunnelURL(line string) string {
	const suffix = ".trycloudflare.com"
	lower := strings.ToLower(line)
	at := strings.Index(lower, "https://")
	if at < 0 {
		return ""
	}
	rest := line[at:]
	if end := strings.IndexAny(rest, " \t\r\n\"'`│|"); end >= 0 {
		rest = rest[:end]
	}
	if !strings.HasSuffix(strings.ToLower(rest), suffix) {
		return ""
	}
	host := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(rest), "https://"), suffix)
	if host == "" || strings.ContainsAny(host, "/\\?&#") {
		return ""
	}
	for _, r := range host {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return ""
		}
	}
	return rest
}

// castTunnelEnsure downloads cloudflared when it is missing and returns the
// program's path. It reports through the log and a toast; the caller is a
// background goroutine.
func castTunnelEnsure() (string, error) {
	if bin := castTunnelCLI(); bin != "" {
		return bin, nil
	}
	asset, ok := cloudflaredAssetName(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return "", fmt.Errorf("no Cloudflare tunnel program for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if !IsOnline() {
		return "", errors.New("no internet — connect to a network, then try again")
	}
	dir := P().ToolsDir()
	if dir == "" {
		return "", errors.New("tools folder is unavailable")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(dir, castTunnelInstallName(runtime.GOOS))
	logWarn("cast", "downloading cloudflared (%s) into %s", asset, dir)
	ShowToast("Installing the internet tunnel program — this takes a minute", ToastKindInfo)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	rel, err := resolveToolAsset(ctx, "cloudflare/cloudflared", "", asset)
	if err != nil {
		return "", err
	}
	if err := downloadFileWithProgressCtx(ctx, rel.URL, target, nil); err != nil {
		return "", err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(target, PermExec)
	}
	if _, err := os.Stat(target); err != nil {
		return "", err
	}
	return target, nil
}

// castTunnelProc is the running cloudflared, kept so the funnel and the quick
// tunnel can be closed the same way.
var castTunnelProc struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	url    string
	pid    int
	// gen is the switch generation the running program belongs to, so a
	// superseded attempt never takes the slot away from a newer one.
	gen int
}

// castTunnelProcReplace records the running tunnel program, closing one an
// older attempt left registered: one public link carries one program. A newer
// attempt that registered meanwhile keeps the slot, and this one stands down.
func castTunnelProcReplace(cancel context.CancelFunc, url string, pid, gen int) {
	castTunnelProc.mu.Lock()
	if castTunnelProc.gen > gen {
		castTunnelProc.mu.Unlock()
		cancel()
		return
	}
	old := castTunnelProc.cancel
	castTunnelProc.cancel, castTunnelProc.url, castTunnelProc.pid, castTunnelProc.gen = cancel, url, pid, gen
	castTunnelProc.mu.Unlock()
	if old != nil {
		old()
	}
}

// castTunnelOpen starts a quick tunnel onto port and returns its public base
// address. It waits up to castTunnelWait for cloudflared to print the address,
// claims the link for the attempt's generation, and registers the program.
func castTunnelOpen(port, gen int) (string, error) {
	return castTunnelOpenHooks(port, gen, publicLinkHooks{ready: castTunnelReady})
}

// castTunnelOpenHooks opens a Cloudflare quick tunnel for whichever feature
// owns the hooks (Screen Share by default).
func castTunnelOpenHooks(port, gen int, h publicLinkHooks) (string, error) {
	bin, err := castTunnelEnsure()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := hiddenCommandContext(ctx, bin, "tunnel", "--no-autoupdate", "--url", castInternetTarget(port))
	stderr, pipeErr := cmd.StderrPipe()
	if pipeErr != nil {
		cancel()
		return "", pipeErr
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return "", err
	}
	found := make(chan string, 1)
	gone := make(chan struct{})
	// lastLine is cloudflared's last word before it exits: "exit status 1"
	// alone said nothing about why the program stopped on a handheld.
	var lastMu sync.Mutex
	lastLine := ""
	go func() {
		defer close(gone)
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line != "" {
				lastMu.Lock()
				lastLine = line
				lastMu.Unlock()
				logWarn("cast", "cloudflared: %s", firstLine(line))
			}
			if u := castTunnelURL(line); u != "" {
				select {
				case found <- u:
				default:
				}
			}
		}
	}()
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()

	timer := time.NewTimer(castTunnelWait)
	defer timer.Stop()
	select {
	case u := <-found:
		// The printed address is not a working link yet: Cloudflare's DNS
		// record has taken minutes or never appeared at all. Ask the public
		// address for the companion page before the link is handed out, so a
		// dead name is an error here and not a broken link in the chat.
		if err := h.readyLink(u, castTunnelReadyWait); err != nil {
			cancel()
			return "", errors.New("Cloudflare printed " + u + " but the address does not answer: " + err.Error())
		}
		if !h.claimLink(gen, "cloudflare", u, port) {
			// A newer switch owns the link now: this tunnel closes instead of
			// running on beside it.
			cancel()
			return "", errors.New("a newer switch superseded this one")
		}
		pid := 0
		if cmd.Process != nil {
			pid = cmd.Process.Pid
		}
		h.replaceLink(cancel, u, pid, gen)
		return u, nil
	case err := <-waited:
		// The stderr reader may still be holding the last lines; give it a
		// moment so the reason cloudflared printed is in the error.
		select {
		case <-gone:
		case <-time.After(300 * time.Millisecond):
		}
		cancel()
		lastMu.Lock()
		reason := lastLine
		lastMu.Unlock()
		if err != nil {
			msg := "the tunnel program stopped: " + firstLine(err.Error())
			if reason != "" {
				msg += " — " + firstLine(reason)
			}
			return "", errors.New(msg)
		}
		if reason != "" {
			return "", errors.New("the tunnel program stopped before it had an address — " + firstLine(reason))
		}
		return "", errors.New("the tunnel program stopped before it had an address")
	case <-timer.C:
		cancel()
		return "", errors.New("the internet link did not answer in time")
	}
}

// castTunnelWait bounds how long cloudflared may take to name its address.
const castTunnelWait = 60 * time.Second

// castTunnelReadyWait bounds how long a printed address may take to answer the
// companion page through the public edge.
const castTunnelReadyWait = 25 * time.Second

// castTunnelReady asks a public base address for the companion's front page
// until it answers 200, so a tunnel is only called ready when a viewer could
// already open it. A name that does not resolve (Cloudflare's NXDOMAIN case)
// or an edge error page is reported with its own words.
func castTunnelReady(base string, wait time.Duration) error {
	client := &http.Client{Timeout: 10 * time.Second}
	deadline := time.Now().Add(wait)
	last := "no answer"
	// Ask for the viewer page with the share token: the companion's own front
	// page wants the PIN and answers 401, while the watch link is what a
	// viewer actually opens. This also proves the token validates through the
	// public host.
	target := castWatchURLOn(base, castShareToken())
	if target == "" {
		target = strings.TrimSuffix(base, "/") + "/"
	}
	for time.Now().Before(deadline) {
		resp, err := client.Get(target)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			last = resp.Status
		} else {
			last = firstLine(err.Error())
		}
		time.Sleep(2 * time.Second)
	}
	return errors.New(last)
}

// castReadyBlocked reports whether a readiness failure says the device's own
// network answered for the tunnel address instead of the tunnel: a DNS filter,
// a captive portal or an ad-blocker sinkholes fresh tunnel names (its own page
// on 443, a refusal, or no name at all), while the tunnel program itself is
// connected and healthy. Pure.
func castReadyBlocked(last string) bool {
	lower := strings.ToLower(last)
	for _, s := range []string{
		"does not look like a tls handshake", // something that is not the tunnel answered on 443
		"no such host",                       // the name does not resolve here at all
		"server misbehaving",                 // the resolver refused the name
		"connection refused",                 // a sinkhole address with no listener
	} {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

// castTunnelClose stops the quick tunnel, if one is running.
func castTunnelClose() {
	castTunnelProc.mu.Lock()
	cancel := castTunnelProc.cancel
	castTunnelProc.cancel = nil
	castTunnelProc.url = ""
	castTunnelProc.pid = 0
	castTunnelProc.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// castTunnelPID is the running tunnel program's process id, 0 when none is
// recorded. The live test uses it to prove the process is gone after a stop.
func castTunnelPID() int {
	castTunnelProc.mu.Lock()
	defer castTunnelProc.mu.Unlock()
	return castTunnelProc.pid
}

// castTunnelOpenURL is the address of the running quick tunnel ("" when off).
func castTunnelOpenURL() string {
	castTunnelProc.mu.Lock()
	defer castTunnelProc.mu.Unlock()
	return castTunnelProc.url
}
