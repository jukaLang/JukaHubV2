package main

// tile_launch_arg_test.go — JH-4BGXN8: A on the NDS tile handed the firmware's
// default.sh the PPSSPP menu argument --fullscreen, which NDS took for its
// game, and the card then named --fullscreen as a missing file.

import (
	"testing"
)

func TestPPSSPPTileStartNDSKeepsLauncher(t *testing.T) {
	oldName := ppssppTileName.Load()
	ppssppTileName.Store(nil)
	t.Cleanup(func() { ppssppTileName.Store(oldName) })

	launcher := "/mnt/SDCARD/Emus/NDS/default.sh"
	e := emuEntry{Name: "NDS", Launch: launcher}
	start, args, menu := ppssppTileStart(e, launcher)
	if start != launcher || len(args) != 0 || menu {
		t.Fatalf("NDS tile start = %q args=%v menu=%v, want %q with no args", start, args, menu, launcher)
	}
}

func TestPPSSPPTileStartPSPGetsMenuArg(t *testing.T) {
	oldName := ppssppTileName.Load()
	ppssppTileName.Store(nil)
	t.Cleanup(func() { ppssppTileName.Store(oldName) })

	launcher := "/mnt/SDCARD/Emus/PSP/default.sh"
	e := emuEntry{Name: "PSP", Launch: launcher}
	start, args, _ := ppssppTileStart(e, launcher)
	if start != launcher || len(args) != 1 || args[0] != ppssppMenuArg {
		t.Fatalf("PSP tile start = %q args=%v, want %q with %q", start, args, launcher, ppssppMenuArg)
	}
}

func TestLauncherOutputIgnoresOptionAsMissingFile(t *testing.T) {
	lines := []string{"realpath: --fullscreen: No such file or directory"}
	issues, _ := launcherOutputFindings(lines, "/mnt/SDCARD/Emus/NDS/default.sh")
	if len(issues) != 0 {
		t.Fatalf("option reported as missing file: %+v", issues)
	}
}
