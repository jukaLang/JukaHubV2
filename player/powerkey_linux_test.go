//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPowerKeyStockKeymonRunningAt(t *testing.T) {
	for _, tc := range []struct {
		name string
		comm string
		exe  string
		want bool
	}{
		{name: "stock keymon", comm: "keymon\n", exe: "/usr/trimui/bin/keymon", want: true},
		{name: "stock keymon after update", comm: "keymon\n", exe: "/usr/trimui/bin/keymon (deleted)", want: true},
		{name: "community keymon", comm: "keymon.elf\n", exe: "/mnt/SDCARD/System/bin/keymon.elf"},
		{name: "stock named copy", comm: "keymon\n", exe: "/tmp/keymon"},
		{name: "wrong process name", comm: "other\n", exe: "/usr/trimui/bin/keymon"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			procRoot := t.TempDir()
			pidDir := filepath.Join(procRoot, "123")
			if err := os.Mkdir(pidDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(pidDir, "comm"), []byte(tc.comm), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(tc.exe, filepath.Join(pidDir, "exe")); err != nil {
				t.Fatal(err)
			}
			if got := powerKeyStockKeymonRunningAt(procRoot); got != tc.want {
				t.Fatalf("stock keymon present = %v, want %v (comm %q, exe %q)", got, tc.want, tc.comm, tc.exe)
			}
		})
	}
}
