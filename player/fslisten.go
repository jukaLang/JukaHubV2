package main

// fslisten.go — one bind for the file servers and the remote screens.
//
// A handheld can already have the port a server wants: the firmware's own
// SFTP or Samba, a second JukaHub left running after an update, or another
// program that likes 2222. Until now SFTP and the WebDAV share moved to the
// next port and FTP, VNC and Telnet stayed off with "address already in use".
// fsListenNext does what SFTP does for all of them: it tries the port asked
// for, then the ones just above it, then any free port, and the caller reads
// the real port back from the listener, so the sheet and the address shown to
// the user carry the port that is actually open.

import (
	"net"
	"strconv"
)

// fsListenTries is how many ports above the one asked for are tried before the
// kernel is asked for any free port.
const fsListenTries = 8

// fsListenNext listens on addr, moving to the next free port when it is taken.
// It returns the listener; the port actually used comes from its address.
func fsListenNext(network, addr string) (net.Listener, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		// Port 0 or a name: the kernel's own choice is already what is asked.
		return net.Listen(network, addr)
	}
	var firstErr error
	for i := 0; i < fsListenTries; i++ {
		next := port + i
		if next > 65535 {
			break
		}
		ln, err := net.Listen(network, net.JoinHostPort(host, strconv.Itoa(next)))
		if err == nil {
			return ln, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	// Every port near it is taken: take whatever the kernel offers, so the
	// server is on rather than off.
	ln, err := net.Listen(network, net.JoinHostPort(host, "0"))
	if err == nil {
		return ln, nil
	}
	return nil, firstErr
}

// fsListenPort is the port a listener took, for the sheet and the address.
func fsListenPort(ln net.Listener) int {
	if ln == nil {
		return 0
	}
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
		return tcp.Port
	}
	return 0
}
