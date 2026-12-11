package main

// portmaster_report_test.go — the port folder's own log.txt is the file
// PortMaster's FAQ says to read when a port closes at once. The bug report
// finds it from the "# script:" path its launch log records (JH-XTAFXJ).

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPortOwnLogPathFromLaunchLog(t *testing.T) {
	dir := t.TempDir()
	port := filepath.Join(dir, "Port Folder")
	if err := os.MkdirAll(port, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(port, "Grimvalor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(port, "log.txt")
	if err := os.WriteFile(want, []byte("game output\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	launch := filepath.Join(dir, "Grimvalor.log")
	header := "# JukaHub port launch 2026-12-10T20:14:44+03:00\r\n" +
		"# script: " + script + "\r\n" +
		"# command: /bin/bash -- " + script + " (in " + port + ")\r\n"
	if err := os.WriteFile(launch, []byte(header), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := pmPortOwnLogPath(launch); got != want {
		t.Fatalf("port log = %q, want %q", got, want)
	}
}

func TestPortOwnLogPathNeedsHeaderAndFile(t *testing.T) {
	dir := t.TempDir()
	port := filepath.Join(dir, "Grimvalor")
	if err := os.MkdirAll(port, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(port, "Grimvalor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	launch := filepath.Join(dir, "Grimvalor.log")

	if err := os.WriteFile(launch, []byte("# JukaHub port launch\n# command: sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := pmPortOwnLogPath(launch); got != "" {
		t.Fatalf("a launch log with no script line gave port log %q", got)
	}

	if err := os.WriteFile(launch, []byte("# JukaHub port launch\n# script: "+script+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := pmPortOwnLogPath(launch); got != "" {
		t.Fatalf("a port with no log.txt gave %q", got)
	}

	if err := os.WriteFile(filepath.Join(port, "log.txt"), []byte("game output\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := pmPortOwnLogPath(launch); got != filepath.Join(port, "log.txt") {
		t.Fatalf("port log = %q after log.txt appeared", got)
	}
}
