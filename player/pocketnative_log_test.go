package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPocketNativeEngineLogsOnlyThisLaunch(t *testing.T) {
	ports := t.TempDir()
	launcher := filepath.Join(ports, "Pocket Native.sh")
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
	write(launcher, "#!/bin/bash\nd=\"$(dirname \"$0\")\"\nexec bash \"$d/engine/run\" manage\n")
	write(filepath.Join(root, "engine", "run"), "#!/bin/bash\n")
	app := filepath.Join(root, "config", "manage", "log.txt")
	old := filepath.Join(root, "saves", "0004000000000001", "log.txt")
	write(app, "exit status 139\n")
	write(old, "an earlier run\n")
	hourAgo := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, hourAgo, hourAgo); err != nil {
		t.Fatal(err)
	}
	got := pocketNativeEngineLogs(launcher, time.Now().Add(-time.Second))
	if len(got) != 1 || got[0] != app {
		t.Fatalf("logs = %v, want only %s", got, app)
	}
	other := filepath.Join(ports, "Other.sh")
	write(other, "#!/bin/bash\necho hi\n")
	if got := pocketNativeEngineLogs(other, hourAgo); got != nil {
		t.Fatalf("another port's logs = %v", got)
	}
}
