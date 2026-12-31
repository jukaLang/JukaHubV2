package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFirmwareOSDProcsOnlyMatchesTheFirmwareBinary(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("symlinked /proc fixture")
	}
	root := t.TempDir()
	add := func(pid, comm, exe string) {
		dir := filepath.Join(root, pid)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "comm"), []byte(comm+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(exe, filepath.Join(dir, "exe")); err != nil {
			t.Fatal(err)
		}
	}
	add("10", "trimui_osdd", "/usr/trimui/osd/trimui_osdd")
	add("11", "trimui_osdd", "/tmp/other")
	add("12", "keymon", "/usr/trimui/osd/trimui_osdd")
	add("13", "trimui_osdd", "/usr/trimui/osd/trimui_osdd (deleted)")

	got := firmwareOSDProcs(root)
	if len(got) != 2 || got[10] == "" || got[13] != "/usr/trimui/osd/trimui_osdd" {
		t.Fatalf("firmwareOSDProcs = %v, want pids 10 and 13", got)
	}
}
