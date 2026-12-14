package main

// A port that is already held by another program must not leave a server off:
// fsListenNext moves to the next port, and the servers use it.

import (
	"net"
	"strconv"
	"testing"
)

// TestFsListenNextSkipsABusyPort holds a port, then asks for it.
func TestFsListenNextSkipsABusyPort(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := fsListenPort(busy)

	ln, err := fsListenNext("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("fsListenNext on a busy port: %v", err)
	}
	defer ln.Close()
	if got := fsListenPort(ln); got == port || got == 0 {
		t.Fatalf("port = %d, want a free port beside %d", got, port)
	}
}

// TestFsListenNextTakesAnyPortWhenTheRangeIsFull asks for the last port there
// is: there is no port above it to try, so the kernel's own choice must be the
// answer rather than a failure.
func TestFsListenNextTakesAnyPortWhenTheRangeIsFull(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:65535")
	if err != nil {
		t.Skipf("port 65535 is taken: %v", err)
	}
	defer busy.Close()
	ln, err := fsListenNext("tcp", "127.0.0.1:65535")
	if err != nil {
		t.Fatalf("fsListenNext with the last port held: %v", err)
	}
	defer ln.Close()
	if got := fsListenPort(ln); got == 0 || got == 65535 {
		t.Fatalf("port = %d, want a free port", got)
	}
}

// TestFTPStartsOnAnotherPortWhenBusy starts the FTP server where a program
// already listens.
func TestFTPStartsOnAnotherPortWhenBusy(t *testing.T) {
	prev := ftpAuthFailDelay
	ftpAuthFailDelay = 0
	t.Cleanup(func() { ftpAuthFailDelay = prev })

	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := fsListenPort(busy)

	dir := t.TempDir()
	srv := &ftpService{conns: make(map[net.Conn]struct{})}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if err := srv.startShares(dir, []ftpShare{{name: "Roms", dir: dir}}, addr); err != nil {
		t.Fatalf("FTP did not start on a busy port: %v", err)
	}
	t.Cleanup(srv.Stop)
	if srv.Port() == port {
		t.Fatalf("FTP kept port %d, which another program holds", port)
	}
	c := newFTPTestClient(t, net.JoinHostPort("127.0.0.1", strconv.Itoa(srv.Port())))
	defer c.close()
	c.login(srv)
	if resp := c.cmd("PWD"); len(resp) < 3 || resp[:3] != "257" {
		t.Fatalf("PWD on the new port = %q", resp)
	}
}
