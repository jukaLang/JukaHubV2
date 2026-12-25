package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The app starts games itself, and each writes its own log: a start through
// "Pocket Native.sh" carries the game's log beside the app's.
func TestPocketNativeAppLaunchCarriesTheGameLog(t *testing.T) {
	ports := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(ports, "Pocket Native")
	app := filepath.Join(ports, "Pocket Native.sh")
	write(app, "#!/bin/bash\nd=\"$(dirname \"$0\")/Pocket Native\"\nexec bash \"$d/engine/run\" manage\n")
	write(filepath.Join(root, "engine", "run"), "#!/bin/bash\n")
	write(filepath.Join(root, "config", "manage", "log.txt"), strings.Repeat("app line\n", 100))
	long := strings.Repeat("é", 2000)
	write(filepath.Join(root, "saves", "0004000000000001", "log.txt"),
		strings.Repeat("game line\n", 100)+long+"\nexit status 139\n")
	stale := filepath.Join(root, "saves", "0004000000000002", "log.txt")
	write(stale, "an earlier run\n")
	hourAgo := time.Now().Add(-time.Hour)
	if err := os.Chtimes(stale, hourAgo, hourAgo); err != nil {
		t.Fatal(err)
	}
	portLog := filepath.Join(t.TempDir(), "port.log")
	write(portLog, "header\n")

	pocketNativeDiagAppend(portLog, app, time.Now().Add(-time.Second))

	data, err := os.ReadFile(portLog)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{"app line", "game line", "exit status 139", "saves/0004000000000001/log.txt"} {
		if !strings.Contains(got, want) {
			t.Errorf("port log lacks %q", want)
		}
	}
	if strings.Contains(got, "an earlier run") {
		t.Error("an earlier run's log was added")
	}
	if n := strings.Count(got, "\n"); n > pocketNativeDiagLogMaxLines+8 {
		t.Errorf("port log has %d lines, more than the shared budget", n)
	}
	if !utf8.ValidString(got) || strings.Contains(got, long) {
		t.Error("a very long line was not cut cleanly")
	}
}
