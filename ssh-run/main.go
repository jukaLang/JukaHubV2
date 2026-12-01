//go:build ignore
// +build ignore

// ssh-run reads the SSH password from TRIMUI_SSH_PASSWORD (or -password) and
// runs one command on the device, printing stdout and stderr. It uses
// golang.org/x/crypto/ssh, the same library JukaHub already links, so nothing
// new is brought in. Interactive prompting is left to the Terminal app; this
// is a headless one-shot runner for the automation task.

package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	defaultUser = "root"
	defaultPort = 22
	dialTimeout = 15 * time.Second
)

func main() {
	host := flag.String("host", "", "device IP, e.g. 192.168.68.62")
	user := flag.String("user", defaultUser, "SSH user")
	port := flag.Int("port", defaultPort, "SSH port")
	password := flag.String("password", "", "SSH password (or set TRIMUI_SSH_PASSWORD)")
	command := flag.String("cmd", "", "command to run on the device")
	insecure := flag.Bool("insecure-host-key", false, "accept any host key")
	flag.Parse()

	if *host == "" || *command == "" {
		fmt.Fprintf(os.Stderr, "usage: ssh-run -host 192.168.68.62 -cmd 'uname -a'\n\n")
		fmt.Fprintf(os.Stderr, "  password: -password ROOT_PASS  or  TRIMUI_SSH_PASSWORD env\n")
		fmt.Fprintf(os.Stderr, "  user:    -user root  (default)\n")
		fmt.Fprintf(os.Stderr, "  port:    -port 22   (default)\n")
		flag.Usage()
		os.Exit(2)
	}
	if *password == "" {
		*password = os.Getenv("TRIMUI_SSH_PASSWORD")
	}
	if *password == "" {
		fmt.Fprintf(os.Stderr, "error: no password; pass -password or set TRIMUI_SSH_PASSWORD\n")
		os.Exit(2)
	}

	cfg := &ssh.ClientConfig{
		User:            *user,
		Auth:            []ssh.AuthMethod{ssh.Password(*password)},
		HostKeyCallback: hostKeyCallback(*insecure),
		Timeout:         dialTimeout,
	}

	addr := net.JoinHostPort(*host, strconv.Itoa(*port))
	conn, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(context.Background(), "tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "dial %s: %v\n", addr, err)
		os.Exit(2)
	}
	defer conn.Close()

	client, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ssh handshake to %s: %v\n", addr, err)
		os.Exit(2)
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		fmt.Fprintf(os.Stderr, "session: %v\n", err)
		os.Exit(2)
	}
	defer session.Close()

	var stdoutBuf, stderrBuf bytes.Buffer
	session.Stdout = &stdoutBuf
	session.Stderr = &stderrBuf

	err = session.Run(*command)
	if err != nil {
		fmt.Fprintf(os.Stderr, "command: exit %d: %v\n", session.ExitStatus(), err)
	}
	os.Stdout.Write(stdoutBuf.Bytes())
	if stderrBuf.Len() > 0 {
		os.Stderr.Write(stderrBuf.Bytes())
	}
	if err != nil {
		os.Exit(1)
	}
}

func hostKeyCallback(insecure bool) ssh.HostKeyCallback {
	if insecure {
		return ssh.InsecureIgnoreHostKey()
	}
	return ssh.HostKeyCallback(func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		fmt.Fprintf(os.Stderr, "device host key fingerprint (SHA-256): %s\n", fp)
		fmt.Fprintf(os.Stderr, "trusting on first use (headless one-shot runner).\n")
		return nil
	})
}
