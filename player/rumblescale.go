package main

// rumblescale.go — the Smart Pro S motor's strength limit.
//
// The TG5050 motor driver has /sys/class/motor/max_scale (percent) beside its
// level node. It limits every writer of that node, running games included, and
// JukaHub used to leave whatever was last written there. Now the Vibration
// setting owns it while JukaHub runs: Off is 0, so games are silent too, and
// Soft, Normal and Strong are 50, 75 and 100. The value found is put back when
// JukaHub exits.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const trimuiMotorMaxScale = "sys/class/motor/max_scale"

// hapticScalePercent is max_scale for a setting. Pure.
func hapticScalePercent(on bool, level string) int {
	if !on {
		return 0
	}
	switch level {
	case "soft":
		return 50
	case "strong":
		return 100
	}
	return 75
}

// attachStrengthLimit gives m the max_scale node under root, when there is one
// that can be written.
func (m *sysfsMotor) attachStrengthLimit(root string) {
	path := filepath.Join(root, trimuiMotorMaxScale)
	if !canWriteFile(path) {
		return
	}
	m.scalePath = path
	if raw, err := os.ReadFile(path); err == nil {
		m.scaleWas = strings.TrimSpace(string(raw))
		logInfo("haptic", "motor strength limit found at %q", m.scaleWas)
	}
}

// setStrengthLimit writes the limit. A refused write leaves the motor to the
// software scale, as on a board without the node.
func (m *sysfsMotor) setStrengthLimit(percent int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.scalePath == "" {
		return
	}
	if err := writeSysfsInt(m.scalePath, percent); err != nil {
		logWarn("haptic", "motor strength limit is not writable: %v", err)
		m.scalePath, m.scalePct = "", 0
		return
	}
	m.scalePct = percent
}

// restoreStrengthLimit puts back the value attachStrengthLimit found.
func (m *sysfsMotor) restoreStrengthLimit() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, err := strconv.Atoi(m.scaleWas); err == nil && m.scalePath != "" {
		_ = writeSysfsInt(m.scalePath, v)
	}
}

// strengthLimited reports whether the hardware limit carries the setting, so a
// pulse is not scaled a second time in software.
func (m *sysfsMotor) strengthLimited() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.scalePct > 0
}

// strengthLimitAttached reports whether the writable max_scale node was found,
// so a running game's strength can be limited on this motor.
func (m *sysfsMotor) strengthLimitAttached() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.scalePath != ""
}

// hapticStrengthLimitAvailable reports whether this handheld's motor has the
// writable strength limit node (rumblescale.go): the only way a running game's
// own strength can be limited, because other motors cannot be throttled while
// a game drives them. Any goroutine.
func hapticStrengthLimitAvailable() bool {
	hapticsMu.Lock()
	dev := hapticDev
	hapticsMu.Unlock()
	m, ok := dev.(*sysfsMotor)
	return ok && m.strengthLimitAttached()
}

// hapticsSyncStrength applies the current setting to the motor's limit.
func hapticsSyncStrength() {
	hapticsMu.Lock()
	dev := hapticDev
	hapticsMu.Unlock()
	if m, ok := dev.(*sysfsMotor); ok {
		m.setStrengthLimit(hapticScalePercent(hapticOn.Load(), hapticsLevelNow().key))
	}
}
