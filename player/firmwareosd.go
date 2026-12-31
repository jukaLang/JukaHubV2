package main

// firmwareosd.go — the stock quick menu (trimui_osdd) stays closed while
// JukaHub runs.
//
// The daemon listens to the pad and draws its menu over whatever has the
// screen, while the presses still reach JukaHub too, so the menu cannot be
// closed. launch.sh closes it and watches for it, but that is not enough: a
// restart after an update can still be running the older script the shell had
// open, and other ways of starting JukaHub have no watcher at all. So JukaHub
// closes it itself, once a second (displayguard_linux.go).
//
// Only a binary named trimui_osdd is touched (the rule launch.sh follows).
// The one closed is written down in the temp directory, and launch.sh starts it
// again when it gives the screen back to the stock menu. Only the script knows
// that moment: JukaHub also quits to restart, or to hand the screen to a stream,
// a game or USB storage, and the menu must stay closed then.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const firmwareOSDName = "trimui_osdd"

// firmwareOSDExecutable is launch.sh's firmware_osd_executable.
func firmwareOSDExecutable(exe string) bool {
	return filepath.Base(exe) == firmwareOSDName
}

// firmwareOSDProcs is the pid and executable of every running firmware quick
// menu under procRoot.
func firmwareOSDProcs(procRoot string) map[int]string {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}
	found := map[int]string{}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 1 {
			continue
		}
		dir := filepath.Join(procRoot, entry.Name())
		comm, err := os.ReadFile(filepath.Join(dir, "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != firmwareOSDName {
			continue
		}
		exe, err := os.Readlink(filepath.Join(dir, "exe"))
		exe = strings.TrimSuffix(exe, " (deleted)")
		if err == nil && firmwareOSDExecutable(exe) {
			found[pid] = exe
		}
	}
	return found
}
