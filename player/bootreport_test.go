package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootReportWrite(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	oldRun, oldStart := bootReportRuntrimui, bootReportStartup
	t.Cleanup(func() { bootReportRuntrimui, bootReportStartup = oldRun, oldStart })
	bootReportRuntrimui = write("runtrimui.sh", "#!/bin/sh\n/usr/trimui/bin/keymon &\n")
	bootReportStartup = write("startup", "startup: pre-sdl=8ms total=140ms\n")
	write(trimuiAutostartLogFile, "boot times (seconds since the kernel started): Home 9.69\n")

	// The hash and the script paths are what a trim list is made from.
	hash := "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	profile := "S42thing -> ../init.d/thing sha256=" + hash + " bytes=120\n" +
		"    7.41  pid 912    wpa_supplicant -i wlan0 password=hunter2secret\n" +
		"wlan0: associated with 3c:84:6a:12:34:56 address 192.168.1.37"
	path, err := bootReportWrite(dir, "Kernel to Home 9.69 s", profile)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{"Kernel to Home 9.69 s", "total=140ms", "Home 9.69", "/usr/trimui/bin/keymon", hash, "S42thing -> ../init.d/thing"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lost %q:\n%s", want, got)
		}
	}
	for _, secret := range []string{"hunter2secret", "3c:84:6a:12:34:56", "192.168.1.37"} {
		if strings.Contains(got, secret) {
			t.Errorf("report kept %q", secret)
		}
	}
}
