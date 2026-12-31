package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHapticScalePercent(t *testing.T) {
	for _, c := range []struct {
		on    bool
		level string
		want  int
	}{{false, "strong", 0}, {true, "soft", 50}, {true, "normal", 75}, {true, "strong", 100}} {
		if got := hapticScalePercent(c.on, c.level); got != c.want {
			t.Errorf("hapticScalePercent(%v, %q) = %d, want %d", c.on, c.level, got, c.want)
		}
	}
}

func TestStrengthLimitIsSetAndPutBack(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, trimuiMotorMaxScale)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("90\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &sysfsMotor{levelMax: 65535, levelDrives: true}
	m.attachStrengthLimit(root)
	m.setStrengthLimit(50)
	if got := saverReadTrimmed(path); got != "50" || !m.strengthLimited() {
		t.Fatalf("limit %q, limited %v", got, m.strengthLimited())
	}
	// Half the limit: the floor doubles so the motor still starts.
	if got := motorLevelFor(m, 0.4); got < 39000 {
		t.Errorf("level under a 50%% limit = %d", got)
	}
	m.restoreStrengthLimit()
	if got := saverReadTrimmed(path); got != "90" {
		t.Fatalf("limit after restore %q", got)
	}
}
