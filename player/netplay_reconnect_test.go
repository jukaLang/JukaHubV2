package main

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Reconnect goes back to the room that was joined, with its game and password,
// even after another game has been played.
func TestNetplayReconnectRejoinsTheJoinedRoom(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script stand-in for RetroArch")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "args")
	ra := filepath.Join(dir, "retroarch")
	if err := os.WriteFile(ra, []byte("#!/bin/sh\necho \"$@\" >> "+out+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rom := filepath.Join(dir, "first.gba")
	if err := os.WriteFile(rom, []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	core := filepath.Join(dir, "mgba_libretro.so")
	t.Setenv("JUKAHUB_RETROARCH_CFG", filepath.Join(dir, "none.cfg"))

	host, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	go func() {
		for {
			c, err := host.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	netplayNoteJoined(netplayPlan{Session: netplaySession{Tunnel: "x"}}) // forget
	cfg := &Config{}
	setNetplayEnabled(cfg, true)
	if err := netplayReconnectLast(cfg); err == nil {
		t.Fatal("reconnect with nothing joined should fail")
	}

	plan := netplayPlan{RetroArch: ra, Core: core, Nick: "me", Session: netplaySession{
		Role: netplayJoin, Host: "127.0.0.1", Port: host.Addr().(*net.TCPAddr).Port,
		Game: libraryGame{Path: rom, Title: "First", System: "GBA"}, Password: "sesame",
	}}
	wait := func(n int) []string {
		deadline := time.Now().Add(5 * time.Second)
		for {
			b, _ := os.ReadFile(out)
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			if len(b) > 0 && len(lines) >= n {
				return lines
			}
			if time.Now().After(deadline) {
				t.Fatalf("RetroArch was started %d times, want %d", len(lines), n)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if err := netplayLaunch(plan, cfg); err != nil {
		t.Fatal(err)
	}
	wait(1)
	time.Sleep(200 * time.Millisecond)
	if err := netplayReconnectLast(cfg); err != nil {
		t.Fatal(err)
	}
	lines := wait(2)
	if lines[0] != lines[1] {
		t.Fatalf("reconnect launched differently:\n%s\n%s", lines[0], lines[1])
	}
	if !strings.Contains(lines[1], "first.gba") || strings.Count(lines[1], "--appendconfig") != 1 {
		t.Fatalf("wrong reconnect command: %s", lines[1])
	}
	time.Sleep(200 * time.Millisecond)
}
