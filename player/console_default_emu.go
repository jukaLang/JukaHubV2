package main

// console_default_emu.go — Per-console default emulator (ROADMAP_LOG.md).
//
// Remembers the last chosen emulator for each console and uses it as the
// default on the next launch.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// consoleDefaultEmuMap maps console -> emulator path.
type consoleDefaultEmuMap map[string]string

// consoleDefaultEmuPath is the storage file.
func consoleDefaultEmuPath() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "console-default-emu.json")
}

// loadConsoleDefaultEmu reads the map.
func loadConsoleDefaultEmu() consoleDefaultEmuMap {
	path := consoleDefaultEmuPath()
	if path == "" {
		return consoleDefaultEmuMap{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return consoleDefaultEmuMap{}
	}
	var m consoleDefaultEmuMap
	if err := json.Unmarshal(data, &m); err != nil {
		return consoleDefaultEmuMap{}
	}
	return m
}

// saveConsoleDefaultEmu writes the map.
func saveConsoleDefaultEmu(m consoleDefaultEmuMap) error {
	path := consoleDefaultEmuPath()
	if path == "" {
		return os.ErrNotExist
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func init() {
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		applyConsoleDefaultEmu(game)
	})
}

// getConsoleDefaultEmu returns the stored emulator for a console.
func getConsoleDefaultEmu(console string) string {
	console = strings.TrimSpace(console)
	if console == "" {
		return ""
	}
	m := loadConsoleDefaultEmu()
	return strings.TrimSpace(m[console])
}

// setConsoleDefaultEmu stores the emulator for a console.
func setConsoleDefaultEmu(console, emulator string) error {
	console = strings.TrimSpace(console)
	emulator = strings.TrimSpace(emulator)
	if console == "" {
		return nil
	}
	m := loadConsoleDefaultEmu()
	if emulator == "" {
		delete(m, console)
	} else {
		m[console] = emulator
	}
	return saveConsoleDefaultEmu(m)
}

// applyConsoleDefaultEmu toasts the stored default on launch.
func applyConsoleDefaultEmu(game libraryGame) {
	if emu := getConsoleDefaultEmu(game.System); emu != "" {
		_ = setConsoleDefaultEmu(game.System, emu)
	}
}

// consoleDefaultEmuLabel returns a display label.
func consoleDefaultEmuLabel(console, emulator string) string {
	if emulator == "" {
		return console + ": (none)"
	}
	return console + ": " + filepath.Base(emulator)
}