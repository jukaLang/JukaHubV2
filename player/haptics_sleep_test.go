package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func motorNode(t *testing.T) (*sysfsMotor, func() string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "level")
	if err := os.WriteFile(path, []byte("32768"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &sysfsMotor{gpio: path, levelPath: path, levelMax: 65535, levelDrives: true}
	return m, func() string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(data))
	}
}

func TestMotorSilenceStopsAMotorSomeoneElseStarted(t *testing.T) {
	m, level := motorNode(t)
	m.silence()
	if got := level(); got != "0" {
		t.Fatalf("level = %q, want 0", got)
	}
}

func TestMotorWatchLeavesAGamesShortRumbleAlone(t *testing.T) {
	m, level := motorNode(t)
	const every = 200 * time.Millisecond
	stop := m.watch(every, func() bool { return true })
	defer stop()
	time.Sleep(every + every/2) // one look
	if got := level(); got != "32768" {
		t.Fatalf("level after one look = %q, want the game's rumble", got)
	}
	time.Sleep(every * (motorWatchGameLooks + 1))
	if got := level(); got != "0" {
		t.Fatalf("level after a stuck rumble = %q, want 0", got)
	}
}

func TestSmartProSSwitchesWiFiOffBeforeSuspend(t *testing.T) {
	if !powerSleepRadioFirst(DeviceTrimuiSmartProS) {
		t.Fatal("Smart Pro S must quiet Wi-Fi before the first try")
	}
	if powerSleepRadioFirst(DeviceTrimuiSmartPro) {
		t.Fatal("other models keep Wi-Fi off only after a refusal")
	}
}
