//go:build linux

package main

import (
	"os"
	"sync/atomic"
	"syscall"
)

// firmwareOSDRecord names the quick menu JukaHub closed; launch.sh reads it.
// The temp directory is empty at every boot.
const firmwareOSDRecord = "/tmp/jukahub-osd-stopped"

var firmwareOSDNoted atomic.Bool

// firmwareOSDClose stops every running firmware quick menu.
func firmwareOSDClose() {
	for pid, exe := range firmwareOSDProcs("/proc") {
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			continue
		}
		if err := os.WriteFile(firmwareOSDRecord, []byte(exe+"\n"), 0o600); err != nil {
			logWarn("display", "could not record the closed quick menu: %v", err)
		}
		// A firmware that starts it again at once must not fill the log.
		if !firmwareOSDNoted.Swap(true) {
			logInfo("display", "closed the firmware's quick menu (pid %d)", pid)
		}
	}
}
