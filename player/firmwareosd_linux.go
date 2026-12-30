//go:build linux

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// firmwareOSDRecord names the quick menu JukaHub closed; launch.sh reads it.
// The temp directory is empty at every boot.
const firmwareOSDRecord = "/tmp/jukahub-osd-stopped"

const (
	// firmwareOSDStockGrace is how long the stock quick menu may stay up after
	// the in-game menu's Stock menu row opened it, before the display guard
	// closes it again. A physical Menu press closes it at once.
	firmwareOSDStockGrace = 20 * time.Second
	// firmwareOSDStartWait bounds the wait for a started trimui_osdd to show
	// in /proc.
	firmwareOSDStartWait = 800 * time.Millisecond
)

var firmwareOSDNoted atomic.Bool

// firmwareOSDStockUntil is while the stock quick menu is wanted on screen.
var firmwareOSDStockUntil atomic.Int64

// firmwareOSDClose stops every running firmware quick menu, unless the
// in-game menu's Stock menu row opened it and its grace is still running.
func firmwareOSDClose() {
	if until := firmwareOSDStockUntil.Load(); until != 0 && time.Now().UnixNano() < until {
		return
	}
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

// firmwareOSDCloseNow closes the firmware quick menu even while the Stock
// menu row's grace is running: a physical Menu press owns the screen again.
func firmwareOSDCloseNow() {
	firmwareOSDStockUntil.Store(0)
	firmwareOSDClose()
}

// firmwareOSDExecutablePath is the trimui_osdd program to start: the one
// JukaHub last closed, else the firmware's usual folders.
func firmwareOSDExecutablePath() string {
	var candidates []string
	if raw, err := os.ReadFile(firmwareOSDRecord); err == nil {
		if p := strings.TrimSpace(string(raw)); p != "" {
			candidates = append(candidates, p)
		}
	}
	candidates = append(candidates,
		"/usr/trimui/osd/trimui_osdd",
		"/mnt/SDCARD/trimui/osd/trimui_osdd",
		"/mnt/UDISK/trimui/osd/trimui_osdd",
	)
	for _, p := range candidates {
		if !firmwareOSDExecutable(p) {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
			continue
		}
		return filepath.Clean(p)
	}
	return ""
}

// firmwareOSDEnsure starts trimui_osdd when the display guard closed it and
// waits for it to appear in /proc.
func firmwareOSDEnsure() error {
	if len(firmwareOSDProcs("/proc")) > 0 {
		return nil
	}
	exe := firmwareOSDExecutablePath()
	if exe == "" {
		return errors.New("no trimui_osdd program found")
	}
	cmd := hiddenCommand(exe)
	cmd.Dir = filepath.Dir(exe)
	processGroupConfigure(cmd)
	cmd.Env = screenChildEnv(os.Environ())
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	deadline := time.Now().Add(firmwareOSDStartWait)
	for time.Now().Before(deadline) {
		if len(firmwareOSDProcs("/proc")) > 0 {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return errors.New("trimui_osdd did not start")
}

// firmwareOSDOpenMenu shows the stock quick menu: it keeps trimui_osdd alive
// for its grace, starts it when needed, and writes a Menu tap into the pad
// for the daemon to answer.
func firmwareOSDOpenMenu() error {
	firmwareOSDStockUntil.Store(time.Now().Add(firmwareOSDStockGrace).UnixNano())
	if err := firmwareOSDEnsure(); err != nil {
		firmwareOSDStockUntil.Store(0)
		return err
	}
	// A daemon just started needs a moment to open the pad before the tap.
	time.Sleep(250 * time.Millisecond)
	if err := injectPadMenuTap(); err != nil {
		return err
	}
	return nil
}
