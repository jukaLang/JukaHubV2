package main

// cast_tunnel_lhr.go — a second public Screen Share link that needs no account.
//
// Cloudflare's Quick Tunnel is tried first, but its DNS record has been seen to
// never appear (the tunnel registers, then every resolver answers NXDOMAIN for
// the printed name), and it can be unavailable. localhost.run is a free SSH
// relay that needs no account and no key: one outbound ssh session with a
// remote forward publishes http://127.0.0.1:<port> at a random
// https://<id>.app.lhr.life address. The same watch page and token are served,
// so a viewer anywhere opens the link exactly as through a funnel.
//
// The session lives exactly as long as the ssh process, and it ends with the
// share: castTunnelClose stops whichever tunnel is up.

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// castLHRSuffix is the domain localhost.run hands out free hostnames on.
const castLHRSuffix = ".lhr.life"

// castLRHURL finds the public address in one line of the relay's output ("" when
// the line carries none). Pure.
func castLHRURL(line string) string {
	lower := strings.ToLower(line)
	at := strings.Index(lower, "https://")
	if at < 0 {
		return ""
	}
	rest := line[at:]
	if end := strings.IndexAny(rest, " \t\r\n\"'`"); end >= 0 {
		rest = rest[:end]
	}
	if !strings.HasSuffix(strings.ToLower(rest), castLHRSuffix) {
		return ""
	}
	host := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(rest), "https://"), castLHRSuffix)
	if host == "" || strings.ContainsAny(host, "/\\?&#@") {
		return ""
	}
	for _, r := range host {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '.' {
			return ""
		}
	}
	return rest
}

// castSSHCLI is the ssh program the relay session runs through, or "" when the
// machine has none (the handhelds ship no ssh client).
func castSSHCLI() string {
	for _, name := range []string{"ssh", "ssh.exe"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	for _, p := range []string{
		filepath.Join(os.Getenv("SystemRoot"), "System32", "OpenSSH", "ssh.exe"),
		filepath.Join(P().ToolsDir(), "ssh"),
		filepath.Join(P().ToolsDir(), "ssh.exe"),
	} {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return p
		}
	}
	return ""
}

// castLHRSupported reports whether this device can publish through the relay.
func castLHRSupported() bool { return castSSHCLI() != "" }

// castLHRArgs is the ssh command that publishes port. The known-hosts file is
// JukaHub's own, so the relay's key is remembered without touching the user's
// ssh setup, and a first run never stops at a prompt. Pure.
func castLHRArgs(port int, knownHosts string) []string {
	return []string{
		"-o", "StrictHostKeyChecking=no",
		"-o", "UserKnownHostsFile=" + knownHosts,
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ServerAliveInterval=20",
		"-o", "ServerAliveCountMax=3",
		"-o", "ConnectTimeout=20",
		// No -N here: the relay only opens the tunnel and prints its address
		// when the session has a shell channel. With -N it stayed silent and
		// the app timed out waiting for a link.
		"-R", "80:localhost:" + strconv.Itoa(port),
		"nokey@localhost.run",
	}
}

// castLHRKnownHosts is the known-hosts file the relay session uses.
func castLHRKnownHosts() string {
	dir := os.TempDir()
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "jukahub-localhost-run.known_hosts")
}

// castLHROpen starts the relay session onto port and returns its public base
// address once the address answers. It claims the link for the attempt's
// generation and registers the ssh program.
func castLHROpen(port, gen int) (string, error) {
	return castLHROpenHooks(port, gen, publicLinkHooks{ready: castTunnelReady})
}

// castLHROpenHooks opens the ssh relay for whichever feature owns the hooks
// (Screen Share by default).
func castLHROpenHooks(port, gen int, h publicLinkHooks) (string, error) {
	ssh := castSSHCLI()
	if ssh == "" {
		return "", errors.New("no ssh program here")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := hiddenCommandContext(ctx, ssh, castLHRArgs(port, castLHRKnownHosts())...)
	stdout, pipeErr := cmd.StdoutPipe()
	if pipeErr != nil {
		cancel()
		return "", pipeErr
	}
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
	scan := func(r io.Reader) {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for sc.Scan() {
			if u := castLHRURL(sc.Text()); u != "" {
				select {
				case found <- u:
				default:
				}
			}
		}
	}
	go scan(stdout)
	go scan(stderr)
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()

	timer := time.NewTimer(castLHRWait)
	defer timer.Stop()
	select {
	case u := <-found:
		// The relay prints the address before the route is live, so the link
		// is only handed out once it answers the companion page.
		if err := h.readyLink(u, castTunnelReadyWait); err != nil {
			cancel()
			return "", errors.New("the relay printed " + u + " but the address does not answer: " + err.Error())
		}
		if !h.claimLink(gen, "localhostrun", u, port) {
			// A newer switch owns the link now: this relay closes instead of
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
		cancel()
		if err != nil {
			return "", errors.New("the ssh relay stopped: " + firstLine(err.Error()))
		}
		return "", errors.New("the ssh relay stopped before it had an address")
	case <-timer.C:
		cancel()
		return "", errors.New("the ssh relay did not answer in time")
	}
}

// castLHRWait bounds how long the relay may take to name its address.
const castLHRWait = 45 * time.Second
