package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The .info beside the core is what keeps RetroArch's GET_STATUS answer from
// copying a NULL system id (coreinfo.go): JukaHub writes it for ARMSX2, and a
// card that had the core before this must get it repaired without a reinstall.
func TestPs2EnsureCoreInfo(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, ps2CoreFile)
	if err := os.WriteFile(core, []byte("not really an ELF"), 0o644); err != nil {
		t.Fatal(err)
	}
	info := filepath.Join(dir, "armsx2_libretro.info")

	if got := coreInfoSystemID(core); got != "" {
		t.Fatalf("system id without an .info: %q", got)
	}
	if !ps2EnsureCoreInfo(core) {
		t.Fatal("ps2EnsureCoreInfo wrote no .info")
	}
	if got := coreInfoSystemID(core); got != "playstation2" {
		t.Fatalf("system id after the write: %q", got)
	}

	// A second call leaves the file alone.
	before, err := os.ReadFile(info)
	if err != nil {
		t.Fatal(err)
	}
	ps2EnsureCoreInfo(core)
	after, err := os.ReadFile(info)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a second call rewrote the .info")
	}

	// A file an older JukaHub wrote (the marker and a system id, but no
	// hw_render) is replaced whole: RetroArch needs the core's own hardware
	// declaration to treat ARMSX2 as a Vulkan core.
	if err := os.WriteFile(info, []byte(ps2CoreInfoMark+"\ndisplay_name = \"old\"\nsystemid = \"playstation2\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !ps2EnsureCoreInfo(core) {
		t.Fatal("ps2EnsureCoreInfo did not upgrade an older JukaHub .info")
	}
	data, err := os.ReadFile(info)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `hw_render = "true"`) || !strings.Contains(text, `required_hw_api = "Vulkan >= 1.1"`) {
		t.Fatalf("upgraded .info lacks the core's hardware declaration: %q", text)
	}

	// One without a system id is given the line and keeps its own settings.
	if err := os.WriteFile(info, []byte("corename = \"ARMSX2\"\ndisplay_name = \"Mine\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !ps2EnsureCoreInfo(core) {
		t.Fatal("ps2EnsureCoreInfo could not repair an .info without a system id")
	}
	data, err = os.ReadFile(info)
	if err != nil {
		t.Fatal(err)
	}
	text = string(data)
	if !strings.Contains(text, `systemid = "playstation2"`) {
		t.Fatalf("repaired .info has no system id: %q", text)
	}
	if !strings.Contains(text, `display_name = "Mine"`) {
		t.Fatalf("repaired .info lost its own lines: %q", text)
	}
}

func TestCoreFileIsCore(t *testing.T) {
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"/mnt/SDCARD/RetroArch/.retroarch/cores/armsx2_libretro.so", true},
		{`C:\RetroArch\cores\mupen64plus_next_libretro.dll`, true},
		{"/mnt/SDCARD/Apps/game.sh", false},
		{"/mnt/SDCARD/Roms/PS2/game.iso", false},
	} {
		if got := coreFileIsCore(tc.path); got != tc.want {
			t.Errorf("coreFileIsCore(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}
