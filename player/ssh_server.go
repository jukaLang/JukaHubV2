package main

// ssh_server.go — an SFTP-only SSH server so a laptop can browse the console's
// file system with any SFTP client (WinSCP, FileZilla, `sftp`, Cyberduck…).
//
// Design notes:
//   - Only the "sftp" subsystem is served. Shell, exec, pty, agent forwarding,
//     port forwarding and X11 are refused, so the service cannot be turned into
//     a remote shell or a tunnel into the LAN.
//   - Authentication is a password kept in <data>/ssh_password (made on first
//     use, shown in Tools; "New password" replaces it) plus any OpenSSH
//     public keys in <data>/ssh_authorized_keys. Password auth is rate
//     limited by MaxAuthTries and the connection cap.
//   - The host key is an Ed25519 key persisted in the app data folder, so the
//     laptop sees the same fingerprint on every launch and can detect a
//     changed host. It is generated on first start.
//   - Paths are confined by sftp_root.go: ".." cannot escape and symlinks that
//     point outside the root are refused.
//   - The default root is the SD card on the handheld and the user's home
//     directory on a computer. The whole Linux file system is shared only
//     behind the "advanced" switch on the SFTP sheet (for this run), or with
//     ssh_full_root / JUKAHUB_SSH_FULL_ROOT=1 for a developer who wants it
//     every time. JUKAHUB_SSH_ROOT names a root outright;
//     JUKAHUB_SSH_READONLY=1 makes every session read-only.
//   - The server stops itself after 15 idle minutes and when the device
//     changes network (fileserver_guard.go); the Network tools page lists who
//     is connected and what they are transferring.

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const (
	sshDefaultPort     = 2222
	sshMaxConns        = 4
	sshHandshakeLimit  = 15 * time.Second
	sshUserName        = "juka"
	sshHostKeyFileName = "ssh_host_ed25519_key"
	sshKeysFileName    = "ssh_authorized_keys"
	sshServePassFile   = "ssh_password"
)

// sshService is the running SSH server. Use the package-level sshSrv.
type sshService struct {
	mu          sync.Mutex
	ln          net.Listener
	root        string
	port        int
	password    string
	fingerprint string
	readOnly    bool
	lastErr     string
	startNote   string
	conns       map[net.Conn]struct{}
	gen         uint64
	netBase     fsNetIdentity
	clients     fsClients
	activity    fsActivity
}

var sshSrv = &sshService{conns: make(map[net.Conn]struct{})}

// Running reports whether the listener is open.
func (s *sshService) Running() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ln != nil
}

func (s *sshService) Root() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root != "" {
		return s.root
	}
	return sshRootDir()
}

func (s *sshService) Port() int {
	if s == nil {
		return sshDefaultPort
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.port > 0 {
		return s.port
	}
	return sshPort()
}

// User is the fixed account name. There is one account, not a system user.
func (s *sshService) User() string { return sshUserName }

// Password is the password for this share. It is made on first use and kept
// in the app data folder (0600), like the SMB share's, so it stays the same
// across starts and can be changed with NewPassword. It is shown on the device
// only: never logged or published.
func (s *sshService) Password() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.password == "" {
		pw, err := sshServeLoadPassword()
		if err != nil {
			logWarn("ssh", "password: %v", err)
			return ""
		}
		s.password = pw
	}
	return s.password
}

// NewPassword replaces the password and ends every connection, so a client that
// remembered the old one has to sign in again.
func (s *sshService) NewPassword() error {
	pw, err := generateSSHPassword()
	if err != nil {
		return err
	}
	if err := AtomicWrite(sshServePassPath(), []byte(pw+"\n"), 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	s.password = pw
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
	return nil
}

// SetPassword stores a custom password (at least 4 characters) in place of the
// generated one, and ends every connection so a client that remembered the
// old one has to sign in again.
func (s *sshService) SetPassword(pw string) error {
	pw = strings.TrimSpace(pw)
	if len(pw) < 4 {
		return errors.New("password must be at least 4 characters")
	}
	if len(pw) > 64 {
		return errors.New("password must be at most 64 characters")
	}
	if err := AtomicWrite(sshServePassPath(), []byte(pw+"\n"), 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	s.password = pw
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
	return nil
}

// sshServePassPath is where the password lives (next to the host key).
func sshServePassPath() string { return filepath.Join(sshKeyDir(), sshServePassFile) }

// sshServeLoadPassword reads the kept password, making one when there is none
// (or the file holds something that is not one of ours).
func sshServeLoadPassword() (string, error) {
	if b, err := os.ReadFile(sshServePassPath()); err == nil {
		if pw := strings.TrimSpace(string(b)); len(pw) >= 4 && len(pw) <= 64 {
			return pw, nil
		}
	}
	pw, err := generateSSHPassword()
	if err != nil {
		return "", err
	}
	if err := AtomicWrite(sshServePassPath(), []byte(pw+"\n"), 0o600); err != nil {
		return "", err
	}
	return pw, nil
}

// Fingerprint is the SHA256 fingerprint of the host key, for the user to
// compare with the warning their SFTP client shows on first connect.
func (s *sshService) Fingerprint() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fingerprint
}

// ReadOnly reports whether the current session policy refuses writes.
func (s *sshService) ReadOnly() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readOnly
}

func (s *sshService) LastError() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

// Address is what a user types into an SFTP client. It follows WiFi changes.
func (s *sshService) Address() string {
	if !s.Running() {
		return ""
	}
	host := localIPv4()
	if host == "" {
		return ""
	}
	return fmt.Sprintf("sftp://%s@%s:%d", sshUserName, host, s.Port())
}

// Clients lists the open connections for the Network tools page.
func (s *sshService) Clients() []fsClient {
	if s == nil {
		return nil
	}
	return s.clients.list()
}

// watchTarget is the server as the watchdog sees it.
func (s *sshService) watchTarget() fsWatchTarget {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fsWatchTarget{running: s.ln != nil, gen: s.gen, base: s.netBase, lastUsed: s.activity.lastUsed()}
}

// stopRun stops the server if it is still run gen: one restarted since the
// watchdog looked is left alone. The check and the stop share one critical
// section, so a start between them cannot be stopped in the old run's place.
func (s *sshService) stopRun(gen uint64) bool {
	s.mu.Lock()
	if s.ln == nil || s.gen != gen {
		s.mu.Unlock()
		return false
	}
	s.stopLocked()
	return true
}

// StartNote explains a start that had to take another port ("" normally).
func (s *sshService) StartNote() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.startNote
}

func (s *sshService) setStartNote(note string) {
	s.mu.Lock()
	s.startNote = note
	s.mu.Unlock()
}

// Start serves the configured root on all interfaces. The watchdog that
// stops it again starts with it.
//
// When the port is already held — the firmware's SFTPGo or SSH, or a JukaHub
// left running from an update — the server takes the next free port instead of
// staying off, and StartNote says which port was busy and who held it.
func (s *sshService) Start() error {
	if s.Running() {
		return nil
	}
	s.setStartNote("")
	port := sshPort()
	err := s.startAt(sshRootDir(), fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil && sshAddrInUse(err) {
		for _, next := range sshNextPorts(port) {
			if retry := s.startAt(sshRootDir(), fmt.Sprintf("0.0.0.0:%d", next)); retry != nil {
				if !sshAddrInUse(retry) {
					break
				}
				continue
			}
			note := fmt.Sprintf("port %d is busy", port)
			if holder := sshPortHolder(port); holder != "" {
				note += " (" + holder + ")"
			}
			s.setStartNote(note)
			logWarn("ssh", "%s; SFTP listens on port %d instead", note, next)
			err = nil
			break
		}
	}
	if err != nil && sshAddrInUse(err) {
		// Every port near the usual one is taken too: take whatever the
		// kernel offers, so SFTP is on rather than off.
		if retry := s.startAt(sshRootDir(), "0.0.0.0:0"); retry == nil {
			note := fmt.Sprintf("port %d is busy", port)
			if holder := sshPortHolder(port); holder != "" {
				note += " (" + holder + ")"
			}
			s.setStartNote(note)
			logWarn("ssh", "%s; SFTP listens on port %d instead", note, s.Port())
			err = nil
		}
	}
	if err != nil {
		return err
	}
	if s == sshSrv {
		fileServerWatchStart()
	}
	return nil
}

// startAt is Start with an explicit root and listen address (used by tests).
func (s *sshService) startAt(root, addr string) error {
	if s.Running() {
		return nil
	}
	if strings.TrimSpace(root) == "" {
		return errors.New("SSH shared root is unavailable")
	}
	confined, err := newSFTPRoot(root, sshReadOnly())
	if err != nil {
		return fmt.Errorf("SSH root %s is not available: %w", root, err)
	}

	keyDir := sshKeyDir()
	signer, fingerprint, err := loadOrCreateSSHHostKey(keyDir)
	if err != nil {
		return fmt.Errorf("SSH host key: %w", err)
	}
	password := s.Password()
	if password == "" {
		return fmt.Errorf("generate SSH password: %w", errors.New("could not make or load the password"))
	}
	authorized, err := loadSSHAuthorizedKeys(sshAuthorizedKeysPath(keyDir))
	if err != nil {
		return fmt.Errorf("SSH authorized keys: %w", err)
	}
	config := buildSSHServerConfig(signer, func() string { return s.Password() }, authorized)

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		s.mu.Lock()
		s.lastErr = err.Error()
		s.mu.Unlock()
		if s == sshSrv {
			publishSSHState()
		}
		return fmt.Errorf("start SSH server on %s: %w", addr, err)
	}

	netBase := fsNetIdentity{ip: localIPv4()}
	s.mu.Lock()
	if s.conns == nil {
		s.conns = make(map[net.Conn]struct{})
	}
	s.ln = ln
	s.root = confined.root
	s.password = password
	s.fingerprint = fingerprint
	s.readOnly = confined.readOnly
	s.lastErr = ""
	s.gen++
	s.netBase = netBase
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
		s.port = tcp.Port
	}
	s.mu.Unlock()
	s.activity.touch()

	if s == sshSrv {
		publishSSHState()
	}
	logDebug("ssh", "SFTP serving %q on %s (user %s, host key %s, keys %d)",
		confined.root, ln.Addr(), sshUserName, fingerprint, len(authorized))
	go s.acceptLoop(ln, config, confined)
	return nil
}

// Stop closes the listener and every open SSH connection.
func (s *sshService) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.stopLocked()
}

// stopLocked is Stop for a caller holding s.mu, which it releases. The run is
// taken apart inside the lock — a start right after gets a free port and its
// own client list — and its connections are closed after it, since their
// goroutines take the lock to deregister.
func (s *sshService) stopLocked() {
	ln := s.ln
	s.ln = nil
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.conns = make(map[net.Conn]struct{})
	if ln != nil {
		_ = ln.Close()
	}
	s.clients.clear()
	s.mu.Unlock()

	for _, c := range conns {
		_ = c.Close()
	}
	if ln != nil {
		logDebug("ssh", "stopped")
	}
	if s == sshSrv {
		publishSSHState()
	}
}

func (s *sshService) acceptLoop(ln net.Listener, config *ssh.ServerConfig, root *sftpRoot) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.ln == nil {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		if len(s.conns) >= sshMaxConns {
			s.mu.Unlock()
			_ = conn.Close()
			continue
		}
		s.conns[conn] = struct{}{}
		s.mu.Unlock()

		go func(conn net.Conn) {
			defer func() {
				s.mu.Lock()
				delete(s.conns, conn)
				s.mu.Unlock()
				_ = conn.Close()
			}()
			s.serveConn(conn, config, root)
		}(conn)
	}
}

func (s *sshService) serveConn(conn net.Conn, config *ssh.ServerConfig, root *sftpRoot) {
	_ = conn.SetDeadline(time.Now().Add(sshHandshakeLimit))
	serverConn, chans, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	_ = conn.SetDeadline(time.Time{})
	defer serverConn.Close()
	logDebug("ssh", "%s connected from %s", serverConn.User(), conn.RemoteAddr())
	// Listed only once signed in: the page shows who is in, not who knocked.
	clientID := s.clients.add(conn.RemoteAddr().String())
	defer s.clients.remove(clientID)
	s.clients.setUser(clientID, serverConn.User())
	s.activity.touch()

	// Answer keepalives so clients that rely on them stay connected, and refuse
	// every other global request (tcpip-forward, agent forwarding).
	go serveSSHGlobalRequests(reqs)

	for newCh := range chans {
		if newCh.ChannelType() != "session" {
			_ = newCh.Reject(ssh.UnknownChannelType, "only the sftp subsystem is enabled")
			continue
		}
		channel, channelReqs, err := newCh.Accept()
		if err != nil {
			continue
		}
		go s.serveSession(channel, channelReqs, root, clientID)
	}
}

// sshActivityChannel counts every SFTP packet as use, for the idle stop. SSH
// keepalives are global requests and never pass through a channel, so a
// client left open on a desk does not keep the server up.
type sshActivityChannel struct {
	ssh.Channel
	act *fsActivity
}

func (c sshActivityChannel) Read(p []byte) (int, error) {
	n, err := c.Channel.Read(p)
	if n > 0 {
		c.act.touch()
	}
	return n, err
}

func (c sshActivityChannel) Write(p []byte) (int, error) {
	c.act.touch()
	return c.Channel.Write(p)
}

func serveSSHGlobalRequests(reqs <-chan *ssh.Request) {
	for req := range reqs {
		ok := req.Type == "keepalive@openssh.com"
		_ = req.Reply(ok, nil)
	}
}

// serveSession accepts exactly one "subsystem: sftp" request per channel and
// rejects shell/exec/pty/env requests, then hands the channel to pkg/sftp.
func (s *sshService) serveSession(channel ssh.Channel, reqs <-chan *ssh.Request, root *sftpRoot, clientID uint64) {
	defer channel.Close()
	for req := range reqs {
		if req.Type != "subsystem" {
			_ = req.Reply(false, nil)
			continue
		}
		var payload struct{ Name string }
		if err := ssh.Unmarshal(req.Payload, &payload); err != nil || payload.Name != "sftp" {
			_ = req.Reply(false, nil)
			continue
		}
		_ = req.Reply(true, nil)
		handlers := &sftpRootHandlers{
			root: root,
			opened: func(what string) func() {
				s.clients.setTransfer(clientID, what)
				return func() { s.clients.clearTransfer(clientID, what) }
			},
		}
		server := sftp.NewRequestServer(sshActivityChannel{Channel: channel, act: &s.activity}, sftp.Handlers{
			FileGet:  handlers,
			FilePut:  handlers,
			FileCmd:  handlers,
			FileList: handlers,
		})
		if err := server.Serve(); err != nil && !errors.Is(err, io.EOF) {
			logWarn("ssh", "sftp session ended: %v", err)
		}
		_ = server.Close()
		return
	}
}

// ──────────────────────────────────────────────────────────────────────
// Authentication and host key
// ──────────────────────────────────────────────────────────────────────

// sshPasswordSalt is a per-process random key for the password digest. The
// password is generated for this run and never written to disk, so there is no
// stored hash to attack offline; salting it here also means a digest that leaks
// out of one session cannot be replayed against the next one.
//
// It is drawn on first use, not at package init: crypto/rand blocks until the
// kernel's random pool is ready, and on a fast power-on (JukaHub OS starts it
// about a second after the kernel) that wait came before main() even ran.
var (
	sshPasswordSalt     [32]byte
	sshPasswordSaltOnce sync.Once
)

func sshPasswordSaltKey() []byte {
	sshPasswordSaltOnce.Do(func() {
		if sshPasswordSalt != ([32]byte{}) {
			return // set by a test
		}
		if _, err := rand.Read(sshPasswordSalt[:]); err != nil {
			// rand.Read only fails on a broken system RNG. Keep the service
			// usable by deriving the salt from the clock instead of zeros.
			binary.BigEndian.PutUint64(sshPasswordSalt[:8], uint64(time.Now().UnixNano()))
		}
	})
	return sshPasswordSalt[:]
}

// sshPasswordDigest is HMAC-SHA256 of the password under that salt. An
// unsalted SHA-256 of a password is the weak-password-hash pattern static
// analysis flags, and it is also useless here: nothing is persisted, and the
// digest is only ever compared inside this process.
func sshPasswordDigest(password string) []byte {
	mac := hmac.New(sha256.New, sshPasswordSaltKey())
	mac.Write([]byte(password))
	return mac.Sum(nil)
}

func buildSSHServerConfig(hostKey ssh.Signer, passwordFn func() string, authorized []ssh.PublicKey) *ssh.ServerConfig {
	authorizedSet := make(map[string]struct{}, len(authorized))
	for _, key := range authorized {
		if key != nil {
			authorizedSet[string(key.Marshal())] = struct{}{}
		}
	}

	config := &ssh.ServerConfig{
		ServerVersion: "SSH-2.0-JukaHub",
		MaxAuthTries:  3,
		PasswordCallback: func(meta ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if meta.User() != sshUserName {
				return nil, fmt.Errorf("unknown user")
			}
			password := ""
			if passwordFn != nil {
				password = passwordFn()
			}
			// A server started without a password must not accept an empty
			// one: every unauthenticated client would match.
			if password == "" {
				logWarn("ssh", "password auth refused for %s: no password configured", meta.RemoteAddr())
				return nil, fmt.Errorf("password auth disabled")
			}
			if subtle.ConstantTimeCompare(sshPasswordDigest(string(pass)), sshPasswordDigest(password)) != 1 {
				logWarn("ssh", "password rejected for %s from %s", meta.User(), meta.RemoteAddr())
				return nil, fmt.Errorf("password rejected")
			}
			return nil, nil
		},
	}
	if len(authorizedSet) > 0 {
		config.PublicKeyCallback = func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if meta.User() != sshUserName {
				return nil, fmt.Errorf("unknown user")
			}
			if _, ok := authorizedSet[string(key.Marshal())]; !ok {
				return nil, fmt.Errorf("key not authorized")
			}
			return nil, nil
		}
	}
	config.AddHostKey(hostKey)
	return config
}

// generateSSHPassword returns a 16-character password grouped for reading off
// a small screen, e.g. "k7fm-2qxa-9rte-w3hd". The alphabet avoids characters
// that are easy to confuse (0/O, 1/l/I).
func generateSSHPassword() (string, error) {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	var b strings.Builder
	for i, v := range raw {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(alphabet[int(v)%len(alphabet)])
	}
	return b.String(), nil
}

// loadOrCreateSSHHostKey returns the persistent Ed25519 host key, generating
// and saving one when the file is absent or unreadable. A failure to save the
// new key is not fatal: the service keeps the in-memory key for this run.
func loadOrCreateSSHHostKey(dir string) (ssh.Signer, string, error) {
	path := filepath.Join(dir, sshHostKeyFileName)
	if data, err := os.ReadFile(path); err == nil {
		if signer, err := ssh.ParsePrivateKey(data); err == nil {
			return signer, ssh.FingerprintSHA256(signer.PublicKey()), nil
		}
		logWarn("ssh", "host key %s is unreadable; generating a new one", path)
	}

	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", err
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		return nil, "", err
	}
	block, err := ssh.MarshalPrivateKey(private, "JukaHub host key")
	if err != nil {
		return nil, "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		logWarn("ssh", "cannot create key folder %s: %v", dir, err)
	} else if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		logWarn("ssh", "cannot save host key %s: %v", path, err)
	} else {
		_ = os.Chmod(path, 0o600)
	}
	return signer, ssh.FingerprintSHA256(signer.PublicKey()), nil
}

// sshKeyDir is the writable folder that holds the host key and the optional
// authorized_keys file. The app data folder survives updates.
func sshKeyDir() string {
	if custom := strings.TrimSpace(os.Getenv("JUKAHUB_SSH_KEY_DIR")); custom != "" {
		return custom
	}
	if dir, err := P().DataDir(); err == nil && dir != "" {
		return dir
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Dir(exe)
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

func sshAuthorizedKeysPath(keyDir string) string {
	if custom := strings.TrimSpace(os.Getenv("JUKAHUB_SSH_AUTHORIZED_KEYS")); custom != "" {
		return custom
	}
	return filepath.Join(keyDir, sshKeysFileName)
}

// loadSSHAuthorizedKeys parses an OpenSSH authorized_keys file. A missing file
// simply means "password only".
func loadSSHAuthorizedKeys(path string) ([]ssh.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var keys []ssh.PublicKey
	for len(data) > 0 {
		key, _, _, rest, err := ssh.ParseAuthorizedKey(data)
		if err != nil {
			// Skip malformed lines but keep going, matching sshd's tolerant
			// behaviour for comments and blank lines.
			if idx := strings.IndexByte(string(data), '\n'); idx >= 0 {
				data = data[idx+1:]
				continue
			}
			break
		}
		keys = append(keys, key)
		data = rest
	}
	return keys, nil
}

// ──────────────────────────────────────────────────────────────────────
// Configuration
// ──────────────────────────────────────────────────────────────────────

// sshPort returns the configured port. A numeric "ssh_port" custom variable
// wins over JUKAHUB_SSH_PORT, which wins over 2222.
func sshPort() int {
	if appConfig != nil {
		if raw, ok := customString(appConfig.Variables.Custom, "ssh_port"); ok {
			if p, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && p > 0 && p < 65536 {
				return p
			}
		}
	}
	if raw := strings.TrimSpace(os.Getenv("JUKAHUB_SSH_PORT")); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && p > 0 && p < 65536 {
			return p
		}
	}
	return sshDefaultPort
}

// sshRootDir picks the folder exposed to SFTP clients: the SD card on the
// handheld, the user's home directory on a computer. The whole Linux file
// system — /etc, the firmware, every other app's data — only behind the
// advanced switch (sshWholeSystemOn). Reads the config: call it from the
// render thread (Start, the terminal), as every caller does.
func sshRootDir() string {
	// Return the override even when it does not exist: starting then fails
	// loudly instead of silently widening the share back to the whole system.
	if custom := sshRootOverride(); custom != "" {
		return custom
	}
	if sshWholeSystemOn() {
		return "/"
	}
	if card := fileServerCardRoot(); card != "" {
		return card
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if info, err := os.Stat(home); err == nil && info.IsDir() {
			return home
		}
	}
	return ftpRootDir()
}

// sshRootOverride is JUKAHUB_SSH_ROOT, the root named outright ("" for none).
// It wins over every other choice, the advanced switch included.
func sshRootOverride() string {
	return strings.TrimSpace(os.Getenv("JUKAHUB_SSH_ROOT"))
}

// sshWholeSystemNext reports whether the next start shares the whole file
// system, as sshRootDir will decide, without looking at the card: the override
// counts only when it names "/" itself.
func sshWholeSystemNext() bool {
	if custom := sshRootOverride(); custom != "" {
		return sshWholeSystemSupported() && filepath.Clean(custom) == string(filepath.Separator)
	}
	return sshWholeSystemOn()
}

// sshWholeSystemSession is the advanced switch on the SFTP sheet. It lasts for
// this run only, so a share of the whole system cannot outlive the moment it
// was wanted for by accident.
var sshWholeSystemSession atomic.Bool

// sshWholeSystemSupported reports whether "the whole file system" means
// something here: one "/" on Linux. Windows has drives, not one root.
func sshWholeSystemSupported() bool { return runtime.GOOS == "linux" }

// sshWholeSystemOn reports whether SFTP shares "/": the sheet's switch for this
// run, or ssh_full_root in the config / JUKAHUB_SSH_FULL_ROOT=1 for a
// developer who wants it every time. Reads the config (render thread only).
func sshWholeSystemOn() bool {
	if !sshWholeSystemSupported() {
		return false
	}
	if sshWholeSystemSession.Load() {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("JUKAHUB_SSH_FULL_ROOT"))) {
	case "1", "true", "yes", "on":
		return true
	}
	if appConfig != nil {
		return customBool(appConfig.Variables.Custom, "ssh_full_root", false)
	}
	return false
}

// WholeSystem reports whether the running server shares the whole file system.
func (s *sshService) WholeSystem() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ln != nil && filepath.Clean(s.root) == string(filepath.Separator) && runtime.GOOS != "windows"
}

func sshReadOnly() bool {
	if appConfig != nil {
		if raw, ok := customString(appConfig.Variables.Custom, "ssh_readonly"); ok {
			if enabled, err := strconv.ParseBool(strings.TrimSpace(raw)); err == nil {
				return enabled
			}
		}
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("JUKAHUB_SSH_READONLY"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// ──────────────────────────────────────────────────────────────────────
// UI helpers
// ──────────────────────────────────────────────────────────────────────

// publishSSHState mirrors the server state into custom variables so config
// scenes can display it. The password and host key are deliberately excluded:
// custom variables are saved into the user config and shown in scene text.
func publishSSHState() {
	status := "stopped"
	addr := ""
	if sshSrv.Running() {
		status = "running"
		addr = sshSrv.Address()
	}
	publishCustom("ssh_status", status)
	publishCustom("ssh_address", addr)
	publishCustom("ssh_user", sshUserName)
	publishCustom("ssh_fingerprint", sshSrv.Fingerprint())
	publishCustom("ssh_root", sshSrv.Root())
	publishCustom("ssh_port", strconv.Itoa(sshSrv.Port()))
	publishCustom("local_ip", localIPv4())
}

// toggleSSHServer starts or stops the server and reports the result. It is used
// by the Tools panel, the "ssh_toggle" trigger and the terminal.
func toggleSSHServer() {
	if sshSrv.Running() {
		sshSrv.Stop()
		ShowToast("SSH/SFTP server stopped", ToastKindInfo)
		return
	}
	// A LAN address is the only requirement; SFTP works on a WiFi network with
	// no internet route, so this deliberately does not probe connectivity.
	if toolsIPAddress() == "" {
		ShowToast("Connect WiFi first — SFTP needs a network address", ToastKindWarning)
		return
	}
	if err := sshSrv.Start(); err != nil {
		ShowToast("SSH failed: "+firstLine(err.Error()), ToastKindError)
		return
	}
	PlaySuccessSound()
	if note := sshSrv.StartNote(); note != "" {
		ShowToast("SFTP on "+sshSrv.Address()+" — "+note, ToastKindWarning)
		return
	}
	ShowToast("SFTP on "+sshSrv.Address(), ToastKindSuccess)
}
