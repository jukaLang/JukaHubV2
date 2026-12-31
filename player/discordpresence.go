package main

// discordpresence.go — opt-in Rich Presence over Discord's local IPC pipe.
// Discord exposes a per-user named pipe (Windows) or Unix socket (Linux/macOS)
// on which a desktop app can handshake once and publish an activity. JukaHub
// speaks only that local protocol: no account, token, HTTP call or background
// process. The framing and payloads are pure so they can be tested without a
// running Discord; delivering them is a short, timeout-bounded write.

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

// discordConn is the small slice of net.Conn the exchange needs: a Windows
// named pipe is an *os.File, while a Unix socket is a net.Conn. Deadlines are
// a no-op on the pipe form, which is why the interface is ours.
type discordConn interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
	SetDeadline(time.Time) error
}

// discordDial opens the first live Discord IPC endpoint. Platform files own
// the address scheme; the common code only decides when to give up.
func discordDial() (discordConn, error) {
	var errs []string
	for _, address := range discordIPCPaths() {
		conn, err := dialDiscordIPC(address)
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err.Error())
	}
	if len(errs) == 0 {
		return nil, errors.New("no Discord IPC endpoint found")
	}
	return nil, errors.New(strings.Join(errs, "; "))
}

var _ discordConn = (net.Conn)(nil)

const (
	discordOpHandshake uint32 = 0
	discordOpFrame     uint32 = 1
	discordOpClose     uint32 = 2

	discordPresenceOptKey = "discordPresence"
	discordClientIDKey    = "discordClientID"
	discordMaxFrame       = 64 << 10
	discordTimeout        = 2 * time.Second
)

// discordIPCFrame wraps one JSON command: a little-endian opcode, a
// little-endian length and the UTF-8 payload. The reverse is used both to read
// Discord's handshake reply and in tests.
func discordIPCFrame(opcode uint32, payload []byte) []byte {
	if len(payload) > discordMaxFrame {
		payload = payload[:discordMaxFrame]
	}
	out := make([]byte, 8+len(payload))
	binary.LittleEndian.PutUint32(out[0:4], opcode)
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(payload)))
	copy(out[8:], payload)
	return out
}

// discordReadFrame reads one frame from a stream, refusing impossible lengths
// before they can allocate. It returns the remainder so several replies on one
// connection can be read in order.
func discordReadFrame(data []byte) (opcode uint32, payload []byte, rest []byte, err error) {
	if len(data) < 8 {
		return 0, nil, data, errors.New("Discord reply is shorter than a frame header")
	}
	opcode = binary.LittleEndian.Uint32(data[0:4])
	length := binary.LittleEndian.Uint32(data[4:8])
	if length > discordMaxFrame {
		return 0, nil, data, fmt.Errorf("Discord reply is too large (%d bytes)", length)
	}
	if uint64(length)+8 > uint64(len(data)) {
		return 0, nil, data, errors.New("Discord reply ends inside a frame")
	}
	return opcode, data[8 : 8+length], data[8+length:], nil
}

type discordCommand struct {
	Cmd   string      `json:"cmd"`
	Args  interface{} `json:"args"`
	Nonce string      `json:"nonce,omitempty"`
	Event string      `json:"evt,omitempty"`
}

type discordHandshakeArgs struct {
	ClientID string `json:"client_id"`
	Version  int    `json:"version"`
}

type discordActivity struct {
	Details string `json:"details,omitempty"`
	State   string `json:"state,omitempty"`
}

type discordSetActivityArgs struct {
	PID      int             `json:"pid"`
	Activity discordActivity `json:"activity"`
}

// discordHandshakeCommand is the first frame: Discord validates the client id
// and replies with the user and a ready event.
func discordHandshakeCommand(clientID string) []byte {
	b, _ := json.Marshal(discordCommand{
		Cmd:  "DISPATCH",
		Args: discordHandshakeArgs{ClientID: clientID, Version: 1},
	})
	return b
}

// discordActivityCommand publishes the two lines a game card can offer.
// Fields are trimmed and bounded before they leave the app.
func discordActivityCommand(pid int, details, state string, nonce string) []byte {
	clamp := func(s string) string {
		s = strings.TrimSpace(s)
		if len(s) > 128 {
			s = s[:128]
		}
		return s
	}
	b, _ := json.Marshal(discordCommand{
		Cmd:   "SET_ACTIVITY",
		Args:  discordSetActivityArgs{PID: pid, Activity: discordActivity{Details: clamp(details), State: clamp(state)}},
		Nonce: nonce,
	})
	return b
}

// discordPresenceEnabled needs an explicit switch and a numeric client id of
// an application the user registered with Discord. JukaHub ships no id of its
// own, so a config with only the switch on stays silent.
func discordPresenceEnabled(clientID string, enabled bool) bool {
	if !enabled {
		return false
	}
	id := strings.TrimSpace(clientID)
	if len(id) < 17 || len(id) > 20 {
		return false
	}
	for _, c := range id {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// discordPresenceSend performs one complete exchange: handshake, read the
// reply, publish the activity, close. It is safe to call off the main thread;
// every read and write has a deadline. A Discord that is not running, or that
// answers with an error, simply leaves the presence unchanged.
func discordPresenceSend(clientID, details, state string) error {
	if !discordPresenceEnabled(clientID, true) {
		return errors.New("no Discord application id configured")
	}
	conn, err := discordDial()
	if err != nil {
		return err
	}
	defer conn.Close()

	write := func(opcode uint32, payload []byte) error {
		_ = conn.SetDeadline(time.Now().Add(discordTimeout))
		_, err := conn.Write(discordIPCFrame(opcode, payload))
		return err
	}
	if err := write(discordOpHandshake, discordHandshakeCommand(clientID)); err != nil {
		return err
	}
	reply := make([]byte, discordMaxFrame+8)
	_ = conn.SetDeadline(time.Now().Add(discordTimeout))
	n, err := conn.Read(reply)
	if err != nil {
		return err
	}
	opcode, payload, _, err := discordReadFrame(reply[:n])
	if err != nil {
		return err
	}
	if opcode == discordOpClose {
		return fmt.Errorf("Discord refused the handshake: %s", strings.TrimSpace(string(payload)))
	}
	nonce := fmt.Sprintf("%d", time.Now().UnixNano())
	if err := write(discordOpFrame, discordActivityCommand(appPID(), details, state, nonce)); err != nil {
		return err
	}
	return write(discordOpClose, []byte("{}"))
}

// appPID is isolated so a test can check the command shape without starting
// the application.
var appPID = os.Getpid

// discordPresenceNotify applies the opt-in config and runs the exchange in the
// background: even a stalled local pipe must never hold up play.
func discordPresenceNotify(config *Config, details, state string) {
	if config == nil {
		return
	}
	id, _ := customString(config.Variables.Custom, discordClientIDKey)
	if !discordPresenceEnabled(id, customBool(config.Variables.Custom, discordPresenceOptKey, false)) {
		return
	}
	go func() { _ = discordPresenceSend(strings.TrimSpace(id), details, state) }()
}
