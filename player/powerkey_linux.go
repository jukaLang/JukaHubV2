//go:build linux

package main

// powerkey_linux.go — reading the power key from the kernel (powerkey.go has
// the rest). The devices come from /proc/bus/input/devices
// (powerKeyPickDevices: the PMIC's "axp2202-pek" on the Smart Pro); each is
// opened read-only and grabbed only during JukaHub's own sleep
// (powerkeygrab.go), so otherwise the firmware's daemon and a running game
// still see every event. Records are decoded with volumebuttons.go's
// parser, which knows both the 16- and the 24-byte input_event layouts.
//
// A device that disappears (a read error) ends its reader quietly; the
// handheld's PMIC device never does.

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// The stock TrimUI keymon reads the same axp2202-pek event node as JukaHub
// and handles KEY_POWER itself, including the LCD and suspend. Other
// firmwares can run a different keymon for volume/menu keys only, so the
// executable path matters as well as the process name.
const powerKeyStockKeymonPath = "/usr/trimui/bin/keymon"

// powerKeyStockKeymonRunning is checked at key-down, rather than relying on a
// clock jump after the press: a refused or delayed firmware suspend makes no
// jump, even though keymon has already switched the LCD and input daemon.
func powerKeyStockKeymonRunning() bool {
	return powerKeyStockKeymonRunningAt("/proc")
}

func powerKeyStockKeymonRunningAt(procRoot string) bool {
	return powerKeyStockKeymonPidAt(procRoot) != ""
}

// powerKeyStockKeymonPidAt is the pid of the stock keymon ("" when none runs).
// It opens every process's comm, which on a handheld is a few hundred reads.
func powerKeyStockKeymonPidAt(procRoot string) string {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		pid := entry.Name()
		if pid == "" || pid[0] < '0' || pid[0] > '9' {
			continue
		}
		comm, err := os.ReadFile(filepath.Join(procRoot, pid, "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != "keymon" {
			continue
		}
		if powerKeyIsStockKeymonExe(procRoot, pid) {
			return pid
		}
	}
	return ""
}

func powerKeyIsStockKeymonExe(procRoot, pid string) bool {
	exe, err := os.Readlink(filepath.Join(procRoot, pid, "exe"))
	return err == nil && (exe == powerKeyStockKeymonPath || exe == powerKeyStockKeymonPath+" (deleted)")
}

// powerKeyKeymonRescan is how long "no stock keymon" stands in the once-a-second
// snapshot before /proc is walked again.
const powerKeyKeymonRescan = 15 * time.Second

// powerKeyKeymonSnapshot remembers the keymon's pid. Main thread only.
var powerKeyKeymonSnapshot struct {
	pid    string
	scanAt time.Time
}

// powerKeyStockKeymonSnapshot answers the once-a-second UI snapshot
// (powerKeyTick) without walking /proc every time: a known pid is checked with
// one readlink, and "none" is believed for powerKeyKeymonRescan. The key-down
// paths keep asking powerKeyStockKeymonRunning, which looks every time, so a
// keymon that started a moment ago still counts when a key is pressed. The
// walk showed up in a 2026-12-18 stall trace (the main thread inside
// powerKeyStockKeymonRunningAt), and on a handheld JukaHub has stopped the
// keymon, so the walk found nothing and repeated every second for good.
func powerKeyStockKeymonSnapshot() bool {
	return powerKeyStockKeymonSnapshotAt("/proc", time.Now())
}

func powerKeyStockKeymonSnapshotAt(procRoot string, now time.Time) bool {
	c := &powerKeyKeymonSnapshot
	if c.pid != "" {
		if powerKeyIsStockKeymonExe(procRoot, c.pid) {
			return true
		}
		c.pid = ""
	} else if !c.scanAt.IsZero() && now.Sub(c.scanAt) < powerKeyKeymonRescan {
		return false
	}
	c.scanAt = now
	c.pid = powerKeyStockKeymonPidAt(procRoot)
	return c.pid != ""
}

// powerKeyFiles are the open devices, for powerKeyGrabDevices. Written once at
// start, before powerKeyLive is set.
var powerKeyFiles []*os.File

// eviocGrab is EVIOCGRAB, _IOW('E', 0x90, int).
const eviocGrab = 0x40044590

// powerKeyGrabDevices grabs or releases the power key's devices and reports
// whether any took it.
func powerKeyGrabDevices(on bool) bool {
	if !powerKeyLive.Load() {
		return false
	}
	value := 0
	if on {
		value = 1
	}
	done := false
	for _, f := range powerKeyFiles {
		// SyscallConn, not Fd: Fd would make the reader's file blocking.
		conn, err := f.SyscallConn()
		if err != nil {
			continue
		}
		var ioErr error
		err = conn.Control(func(fd uintptr) { ioErr = unix.IoctlSetInt(int(fd), eviocGrab, value) })
		if err == nil {
			err = ioErr
		}
		if err != nil {
			logWarn("power", "power key: grab %v on %s failed: %v", on, f.Name(), err)
			continue
		}
		done = true
	}
	return done
}

// powerKeyStartDevices opens every power-key device and starts a reader for
// each. It reports whether any could be opened.
func powerKeyStartDevices() bool {
	data, err := os.ReadFile(evdevDevicesPath)
	if err != nil {
		return false
	}
	opened := 0
	for _, handler := range powerKeyPickDevices(evdevParseDevices(string(data))) {
		path := filepath.Join("/dev/input", handler)
		f, err := os.Open(path)
		if err != nil {
			logDebug("power", "power key: cannot open %s: %v", path, err)
			continue
		}
		opened++
		logInfo("power", "power key: reading %s", path)
		powerKeyFiles = append(powerKeyFiles, f)
		go powerKeyDeviceLoop(f)
	}
	return opened > 0
}

// powerKeyDeviceLoop forwards KEY_POWER presses and releases from one device.
// Auto-repeat (value 2) is ignored: the hold timer covers a held key.
func powerKeyDeviceLoop(f *os.File) {
	defer f.Close()
	defer func() {
		if r := recover(); r != nil {
			logWarn("power", "power key reader stopped: %v", r)
		}
	}()
	buf := make([]byte, 24*32)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			size := inputRecordSize(len(chunk))
			for i := 0; i+size <= len(chunk); i += size {
				typ, code, value, ok := parseInputEvent(chunk[i : i+size])
				if !ok || typ != evKey || code != evdevKeyPower {
					continue
				}
				switch value {
				case 1:
					powerKeyEdge(true)
				case 0:
					powerKeyEdge(false)
				}
			}
		}
		if err != nil {
			return
		}
	}
}
