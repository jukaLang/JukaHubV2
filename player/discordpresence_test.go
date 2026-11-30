package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDiscordIPCFrameRoundTrip(t *testing.T) {
	payload := []byte(`{"cmd":"DISPATCH"}`)
	frame := discordIPCFrame(discordOpFrame, payload)
	if len(frame) != 8+len(payload) {
		t.Fatalf("frame length = %d", len(frame))
	}
	op, got, rest, err := discordReadFrame(frame)
	if err != nil || op != discordOpFrame || !bytes.Equal(got, payload) || len(rest) != 0 {
		t.Fatalf("read = %d, %q, %q, %v", op, got, rest, err)
	}
	// Two frames on one stream are read in order, with the remainder kept.
	stream := append(append([]byte(nil), frame...), discordIPCFrame(discordOpClose, []byte("{}"))...)
	op, _, rest, err = discordReadFrame(stream)
	if err != nil || op != discordOpFrame {
		t.Fatalf("first frame = %d, %v", op, err)
	}
	op, _, rest, err = discordReadFrame(rest)
	if err != nil || op != discordOpClose || len(rest) != 0 {
		t.Fatalf("second frame = %d, %q, %v", op, rest, err)
	}
}

func TestDiscordReadFrameRefusesBrokenInput(t *testing.T) {
	for _, data := range [][]byte{
		[]byte{1, 2, 3},
		{0, 0, 0, 0, 8, 0, 0, 0, 1}, // length says 8, only 1 byte follows
		{0, 0, 0, 0, 0, 0, 1, 0},    // length well past the cap
	} {
		if _, _, _, err := discordReadFrame(data); err == nil {
			t.Fatalf("broken frame %v was accepted", data)
		}
	}
}

func TestDiscordCommands(t *testing.T) {
	var handshake map[string]interface{}
	if err := json.Unmarshal(discordHandshakeCommand("123456789012345678"), &handshake); err != nil {
		t.Fatal(err)
	}
	if handshake["cmd"] != "DISPATCH" {
		t.Fatalf("handshake cmd = %v", handshake["cmd"])
	}
	args := handshake["args"].(map[string]interface{})
	if args["client_id"] != "123456789012345678" || args["version"] != float64(1) {
		t.Fatalf("handshake args = %v", args)
	}

	var activity map[string]interface{}
	long := strings.Repeat("x", 300)
	if err := json.Unmarshal(discordActivityCommand(42, "  "+long+"  ", " Playing ", "nonce"), &activity); err != nil {
		t.Fatal(err)
	}
	if activity["cmd"] != "SET_ACTIVITY" || activity["nonce"] != "nonce" {
		t.Fatalf("activity command = %v", activity)
	}
	inner := activity["args"].(map[string]interface{})
	if inner["pid"] != float64(42) {
		t.Fatalf("pid = %v", inner["pid"])
	}
	fields := inner["activity"].(map[string]interface{})
	if len(fields["details"].(string)) != 128 || fields["state"] != "Playing" {
		t.Fatalf("activity = %v", fields)
	}
}

func TestDiscordPresenceEnabled(t *testing.T) {
	for _, id := range []string{"", "123", "1234567890123456", "1234567890123456789x"} {
		if discordPresenceEnabled(id, true) {
			t.Fatalf("client id %q was accepted", id)
		}
	}
	if !discordPresenceEnabled("123456789012345678", true) {
		t.Fatal("a valid client id with the switch on was refused")
	}
	if discordPresenceEnabled("123456789012345678", false) {
		t.Fatal("the switch off enabled presence")
	}
}

// fakeDiscordConn answers the handshake and records every frame sent to it.
type fakeDiscordConn struct {
	written [][]byte
	reply   []byte
	read    bool
}

func (f *fakeDiscordConn) Read(p []byte) (int, error) {
	if f.read {
		return 0, nil
	}
	f.read = true
	return copy(p, f.reply), nil
}

func (f *fakeDiscordConn) Write(p []byte) (int, error) {
	f.written = append(f.written, append([]byte(nil), p...))
	return len(p), nil
}

func (*fakeDiscordConn) SetDeadline(time.Time) error { return nil }
func (f *fakeDiscordConn) Close() error              { return nil }

func TestDiscordPresenceSendExchange(t *testing.T) {
	oldPaths, oldDial := discordIPCPaths, dialDiscordIPC
	defer func() { discordIPCPaths, dialDiscordIPC = oldPaths, oldDial }()
	discordIPCPaths = func() []string { return []string{"fake"} }
	fake := &fakeDiscordConn{reply: discordIPCFrame(discordOpFrame, []byte(`{"cmd":"DISPATCH","evt":"READY"}`))}
	dialDiscordIPC = func(string) (discordConn, error) { return fake, nil }

	if err := discordPresenceSend("123456789012345678", "A game", "Playing on JukaHub"); err != nil {
		t.Fatal(err)
	}
	if len(fake.written) != 3 {
		t.Fatalf("sent %d frames, want handshake, activity and close", len(fake.written))
	}
	op, payload, _, err := discordReadFrame(fake.written[0])
	if err != nil || op != discordOpHandshake || !bytes.Contains(payload, []byte("123456789012345678")) {
		t.Fatalf("handshake = %d, %q, %v", op, payload, err)
	}
	op, payload, _, err = discordReadFrame(fake.written[1])
	if err != nil || op != discordOpFrame || !bytes.Contains(payload, []byte("A game")) || !bytes.Contains(payload, []byte("Playing on JukaHub")) {
		t.Fatalf("activity = %d, %q, %v", op, payload, err)
	}
	if op, _, _, err := discordReadFrame(fake.written[2]); err != nil || op != discordOpClose {
		t.Fatalf("close = %d, %v", op, err)
	}
}
