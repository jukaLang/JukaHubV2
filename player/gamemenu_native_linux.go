//go:build linux

package main

// gamemenu_native_linux.go — the Linux half of the in-game menu's native-menu
// row: finding a running PPSSPP, sending its pause menu signal, and opening
// the stock quick menu by writing a Menu tap into the built-in pad.

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// nativeMenuInjectUntil is while the pad watcher must ignore Menu events:
// the native row injects a Menu tap into the pad, and JukaHub must not take
// that as a physical press opening its own in-game menu.
var nativeMenuInjectUntil atomic.Int64

const nativeMenuInjectWindow = 600 * time.Millisecond

// nativeMenuInjectingNow reports whether a Menu event on the pad is the one
// the native row wrote.
func nativeMenuInjectingNow() bool {
	until := nativeMenuInjectUntil.Load()
	return until != 0 && time.Now().UnixNano() < until
}

// ppssppMenuProbe reports whether a PPSSPP process runs and whether it is
// JukaHub's PPSSPP 2.0 build (the one that takes SIGUSR2 for its pause menu).
func ppssppMenuProbe() (running, fork bool) {
	binary, _ := ppssppMenuSignalBinary(ppssppSnapshot())
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, false
	}
	for _, e := range entries {
		pid, perr := strconv.Atoi(e.Name())
		if perr != nil || pid <= 1 {
			continue
		}
		exe, rerr := os.Readlink("/proc/" + e.Name() + "/exe")
		if rerr == nil {
			if binary != "" && ppssppProcIsProgram(exe, binary) {
				fork = true
			}
			base := filepath.Base(strings.TrimSuffix(strings.TrimSpace(exe), " (deleted)"))
			if strings.HasPrefix(strings.ToLower(base), "ppsspp") {
				running = true
			}
		}
		if !running {
			if comm, cerr := os.ReadFile("/proc/" + e.Name() + "/comm"); cerr == nil &&
				strings.HasPrefix(strings.ToLower(strings.TrimSpace(string(comm))), "ppsspp") {
				running = true
			}
		}
		if running && fork {
			break
		}
	}
	return running, fork
}

// nativeMenuPPSSPPOpen opens PPSSPP's own pause menu: SIGUSR2 for JukaHub's
// PPSSPP 2.0 build, else a Menu tap in the pad (a build whose controls.ini
// still maps Menu to Pause).
func nativeMenuPPSSPPOpen(fork bool) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("gamemenu", "opening PPSSPP's menu failed: %v", r)
		}
	}()
	time.Sleep(nativeMenuSettle)
	if fork && ppssppPauseMenuSignal() {
		logInfo("gamemenu", "opened PPSSPP's own pause menu")
		return
	}
	if err := injectPadMenuTap(); err != nil {
		logWarn("gamemenu", "PPSSPP menu tap failed: %v", err)
		return
	}
	logInfo("gamemenu", "wrote a Menu tap for PPSSPP's own menu")
}

// stockMenuAvailable reports whether the stock quick menu can be started or
// is already running, on a TrimUI handheld.
func stockMenuAvailable() bool {
	if !IsTrimuiDevice() {
		return false
	}
	if len(firmwareOSDProcs("/proc")) > 0 {
		return true
	}
	return firmwareOSDExecutablePath() != ""
}

// nativeMenuStockOpen opens the stock quick menu once the game runs again.
func nativeMenuStockOpen() {
	defer func() {
		if r := recover(); r != nil {
			logWarn("gamemenu", "opening the stock quick menu failed: %v", r)
		}
	}()
	time.Sleep(nativeMenuSettle)
	if err := firmwareOSDOpenMenu(); err != nil {
		logWarn("gamemenu", "opening the stock quick menu failed: %v", err)
		return
	}
	logInfo("gamemenu", "opened the stock quick menu")
}

// injectPadMenuTap writes a Menu press and release into the built-in pad's
// evdev node, so every reader (the stock quick menu, a game) sees it.
func injectPadMenuTap() error {
	data, err := os.ReadFile(evdevDevicesPath)
	if err != nil {
		return err
	}
	dev, ok := evdevPickPad(evdevParseDevices(string(data)))
	if !ok {
		return errors.New("no gamepad in " + evdevDevicesPath)
	}
	path := "/dev/input/" + dev.Handler
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		fd, err = syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
	}
	defer syscall.Close(fd)
	evs := []evdevEvent{
		{Type: evdevEvKey, Code: evdevBtnMode, Value: 1},
		{Type: evdevEvSyn, Code: evdevSynReport},
		{Type: evdevEvKey, Code: evdevBtnMode, Value: 0},
		{Type: evdevEvSyn, Code: evdevSynReport},
	}
	buf := make([]byte, 0, len(evs)*evdevEventSize)
	for _, ev := range evs {
		buf = evdevEncode(buf, ev)
	}
	nativeMenuInjectUntil.Store(time.Now().Add(nativeMenuInjectWindow).UnixNano())
	for {
		_, err := syscall.Write(fd, buf)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		return err
	}
}
