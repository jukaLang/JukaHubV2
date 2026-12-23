package main

// haptics_export_test.go — the vibration motor's nodes (2026-12).
//
// The Smart Pro S's /sys/class/motor/level is the motor itself: any non-zero
// value spins it and 0 stops it. JukaHub used to write a strength there and
// toggle GPIO 236 as the "switch", never putting level back to 0, so the first
// UI beep left a TG5050 vibrating flat out. These tests pin that the TG5050
// layout exports no GPIO, writes 0 at detection, after a pulse and at exit,
// and that the TG5040's GPIO 227 path is unchanged.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A Smart Pro S: the level a previous run left high is zeroed at detection, no
// GPIO is exported, and a pulse ends with level back at 0.
func TestSmartProSLevelNodeIsTheMotor(t *testing.T) {
	root := motorTestRoot(t, trimuiMotorLevel)
	level := filepath.Join(root, trimuiMotorLevel)
	if err := os.WriteFile(level, []byte("26214\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	export := motorTestExport(t, root)
	withMotorDevice(t, DeviceTrimuiSmartProS)

	m := detectSysfsMotor(root)
	if m == nil {
		t.Fatal("no motor opened on a Smart Pro S with its level node")
	}
	if !m.levelDrives || m.gpio != level {
		t.Fatalf("motor = %+v, want the level node as its own switch", m)
	}
	if got := motorTestRead(t, level); got != "0" {
		t.Errorf("level after detection = %q, want 0 (a motor left spinning must stop)", got)
	}
	if got := motorTestRead(t, export); got != "" {
		t.Errorf("a GPIO was exported on the TG5050: %q", got)
	}
	if p := motorSeenNow(); p.Pin != "" || p.GPIO != level || p.Refused != "" {
		t.Errorf("probe = %+v, want the level node, no pin, no refusal", p)
	}

	if err := m.play(1, 20); err != nil {
		t.Fatal(err)
	}
	if got := motorTestRead(t, level); got != "65535" {
		t.Errorf("level during a full pulse = %q, want 65535", got)
	}
	motorTestWaitFor(t, level, "0")

	if err := m.play(0.5, 10_000); err != nil {
		t.Fatal(err)
	}
	if err := m.stop(); err != nil {
		t.Fatal(err)
	}
	if got := motorTestRead(t, level); got != "0" {
		t.Errorf("level after stop = %q, want 0", got)
	}
}

// A board nobody identified gets the level motor too — it exports nothing, so
// there is no pin to guess — but never GPIO 236.
func TestUnidentifiedBoardLevelMotorExportsNothing(t *testing.T) {
	root := motorTestRoot(t, trimuiMotorLevel)
	export := motorTestExport(t, root)
	withMotorDevice(t, DeviceUnknown)

	m := detectSysfsMotor(root)
	if m == nil || !m.levelDrives {
		t.Fatalf("motor = %+v, want the level node", m)
	}
	if got := motorTestRead(t, export); got != "" {
		t.Errorf("export = %q, want nothing exported", got)
	}
}

// The driver's own enable switch is used beside the level: a pulse switches
// both on, and off writes 0 to both, whichever one the firmware listens to.
func TestMotorDriverSwitchAndLevelBothOff(t *testing.T) {
	root := motorTestRoot(t, trimuiMotorLevel, "sys/class/motor/enable")
	level := filepath.Join(root, trimuiMotorLevel)
	enable := filepath.Join(root, "sys/class/motor/enable")
	withMotorDevice(t, DeviceTrimuiSmartProS)

	m := detectSysfsMotor(root)
	if m == nil {
		t.Fatal("a motor with its driver's own switch was not opened")
	}
	if m.gpio != enable || !m.levelDrives {
		t.Fatalf("motor = %+v, want the enable switch and a driving level", m)
	}
	if p := motorSeenNow(); p.Switch != enable || p.Pin != "" {
		t.Errorf("probe = %+v, want the switch and no exported pin", p)
	}
	if err := m.play(1, 10_000); err != nil {
		t.Fatal(err)
	}
	if motorTestRead(t, enable) != "1" || motorTestRead(t, level) == "0" {
		t.Errorf("during a pulse: enable %q, level %q", motorTestRead(t, enable), motorTestRead(t, level))
	}
	if err := m.stop(); err != nil {
		t.Fatal(err)
	}
	if motorTestRead(t, enable) != "0" || motorTestRead(t, level) != "0" {
		t.Errorf("after stop: enable %q, level %q, want both 0", motorTestRead(t, enable), motorTestRead(t, level))
	}
}

// The TG5040 family is unchanged: its voltage node is looked for first and only
// then is GPIO 227 exported.
func TestSmartProStillExportsGPIO227(t *testing.T) {
	root := motorTestRoot(t, trimuiMotorVoltage)
	export := motorTestExport(t, root)
	withMotorDevice(t, DeviceTrimuiSmartPro)

	// The value node never appears here, so no motor is returned; what matters
	// is that the pin was exported on a board that really has it.
	if m := detectSysfsMotor(root); m != nil {
		t.Fatalf("motor = %+v without a value node", m)
	}
	if got := motorTestRead(t, export); got != trimuiMotorPin5040 {
		t.Errorf("export = %q, want %q", got, trimuiMotorPin5040)
	}
	if p := motorSeenNow(); p.Refused == "" {
		t.Error("a pin with no value node was not reported")
	}
}

// A navigation tick at Soft still reaches the level that starts a coin motor.
func TestMotorLevelFloor(t *testing.T) {
	drive := &sysfsMotor{levelMax: 65535, levelDrives: true}
	// 30% of 65535 is 19660.5: either rounding is the floor.
	if got := motorLevelFor(drive, 0.1); got < 19660 || got > 19661 {
		t.Errorf("drive level at 0.1 = %d, want the 30%% floor", got)
	}
	if got := motorLevelFor(drive, 1); got != 65535 {
		t.Errorf("drive level at 1 = %d, want 65535", got)
	}
	// A TG5040 strength node keeps its plain scale.
	volts := &sysfsMotor{levelMin: trimuiMotorMinVoltage, levelMax: trimuiMotorMaxVoltage}
	if got := motorLevelFor(volts, 0); got != trimuiMotorMinVoltage {
		t.Errorf("voltage at 0 = %d, want %d", got, trimuiMotorMinVoltage)
	}
}

// The exit hook zeroes a driving level even with no pulse running.
func TestHapticsReleaseZeroesLevel(t *testing.T) {
	root := motorTestRoot(t, trimuiMotorLevel)
	level := filepath.Join(root, trimuiMotorLevel)
	withMotorDevice(t, DeviceTrimuiSmartProS)
	m := detectSysfsMotor(root)
	if m == nil {
		t.Fatal("no motor")
	}
	if err := os.WriteFile(level, []byte("40000"), 0o644); err != nil {
		t.Fatal(err)
	}
	hapticsMu.Lock()
	oldDev, oldTried := hapticDev, hapticTried
	hapticDev, hapticTried = m, true
	hapticsMu.Unlock()
	defer func() {
		hapticsMu.Lock()
		hapticDev, hapticTried = oldDev, oldTried
		hapticsMu.Unlock()
	}()
	hapticsRelease()
	if got := motorTestRead(t, level); got != "0" {
		t.Errorf("level after the exit hook = %q, want 0", got)
	}
}

// withMotorDevice makes the detector see model for one test.
func withMotorDevice(t *testing.T, model DeviceModel) {
	t.Helper()
	old := motorDeviceFor
	motorDeviceFor = func() DeviceModel { return model }
	t.Cleanup(func() { motorDeviceFor = old })
}

// motorTestRead is a node's trimmed content.
func motorTestRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

// motorTestWaitFor waits for a pulse's timer to write want, up to a second.
func motorTestWaitFor(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if motorTestRead(t, path) == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("%s = %q after the pulse, want %q", path, motorTestRead(t, path), want)
}

// motorTestExport makes the GPIO export node a pulse would be told about, and
// returns its path.
func motorTestExport(t *testing.T, root string) string {
	t.Helper()
	export := filepath.Join(root, "sys/class/gpio/export")
	if err := os.MkdirAll(filepath.Dir(export), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(export, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return export
}

// motorTestRoot makes root with the given files (each holding "0") and the
// folders they need.
func motorTestRoot(t *testing.T, files ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, rel := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("0\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// A motor that something else left running is switched off by the watchdog,
// and a pulse of JukaHub's own is not cut short by it.
func TestMotorWatchSilencesAStrayMotor(t *testing.T) {
	root := motorTestRoot(t, trimuiMotorLevel)
	level := filepath.Join(root, trimuiMotorLevel)
	withMotorDevice(t, DeviceTrimuiSmartProS)
	m := detectSysfsMotor(root)
	if m == nil {
		t.Fatal("no motor")
	}
	stop := m.watch(10*time.Millisecond, nil)
	defer stop()

	if err := os.WriteFile(level, []byte("30000"), 0o644); err != nil {
		t.Fatal(err)
	}
	motorTestWaitFor(t, level, "0")

	if err := m.play(1, 150); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	if got := motorTestRead(t, level); got != "65535" {
		t.Errorf("level in the middle of a pulse = %q, the watchdog cut it short", got)
	}
	motorTestWaitFor(t, level, "0")
}

// stop() writes the off value of a level-driven motor even when JukaHub thinks
// nothing is running: the Vibration switch in Settings must silence it.
func TestMotorStopSilencesALevelMotorWithNoPulse(t *testing.T) {
	root := motorTestRoot(t, trimuiMotorLevel)
	level := filepath.Join(root, trimuiMotorLevel)
	withMotorDevice(t, DeviceTrimuiSmartProS)
	m := detectSysfsMotor(root)
	if m == nil {
		t.Fatal("no motor")
	}
	if err := os.WriteFile(level, []byte("30000"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.stop(); err != nil {
		t.Fatal(err)
	}
	if got := motorTestRead(t, level); got != "0" {
		t.Errorf("level after stop with no pulse = %q, want 0", got)
	}
}
