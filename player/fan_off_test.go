package main

// fan_off_test.go — the Fan row's Off mode: the mode a Smart Pro S tester
// needs when the firmware, not JukaHub, should drive the fan (2026-12).
//
// What is pinned here is the promise the Settings note makes: in Off, JukaHub
// writes neither cur_state nor user_max_state — not for the curve, not for the
// 85 °C emergency, not as a hand-back. The test builds a fake cooling device in
// a temp folder and marks the fan as JukaHub's with a hot chip, which is the
// state every write path would otherwise fire from.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fanTestDevice writes a fake pwm-fan cooling device and returns it with the
// paths the test reads back.
func fanTestDevice(t *testing.T) (fanDevice, string, string) {
	t.Helper()
	dir := t.TempDir()
	cur := filepath.Join(dir, "cur_state")
	cap := filepath.Join(dir, "user_max_state")
	for _, f := range []struct{ path, text string }{
		{filepath.Join(dir, "max_state"), "31"},
		{cur, "12"},
		{cap, "9"},
	} {
		if err := os.WriteFile(f.path, []byte(f.text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return fanDevice{dir: dir, kind: "pwm-fan", maxState: 31, userMax: true}, cur, cap
}

// fanCtlReset puts the controller's globals back after a test that drives
// fanStep without a goroutine.
func fanCtlReset(taken bool, wrote, fights, step int) func() {
	fanCtl.mu.Lock()
	fanCtl.taken, fanCtl.wrote, fanCtl.fights, fanCtl.step = taken, wrote, fights, step
	fanCtl.mu.Unlock()
	return func() {
		fanCtl.mu.Lock()
		fanCtl.taken, fanCtl.wrote, fanCtl.fights, fanCtl.step = false, -1, 0, 0
		fanCtl.mu.Unlock()
	}
}

func TestFanOffNeverWritesTheFan(t *testing.T) {
	dev, cur, cap := fanTestDevice(t)
	// JukaHub had taken the fan and was fighting something over it; the chip is
	// past the emergency limit. Off must still write nothing.
	defer fanCtlReset(true, 31, 3, 6)()

	if !fanStep(dev, fanModeOff, "", 90, true, true) {
		t.Fatal("fanStep stopped the fan goroutine")
	}
	if got, _ := fanReadInt(cur); got != 12 {
		t.Errorf("cur_state = %d, want the firmware's 12 (Off wrote it)", got)
	}
	if got, _ := fanReadInt(cap); got != 9 {
		t.Errorf("user_max_state = %d, want the firmware's 9 (Off raised the cap)", got)
	}
	fanCtl.mu.Lock()
	taken, wrote := fanCtl.taken, fanCtl.wrote
	fanCtl.mu.Unlock()
	if taken {
		t.Error("Off left the fan marked as JukaHub's; an exit would hand it back with a write")
	}
	if wrote != -1 {
		t.Errorf("Off remembered writing %d", wrote)
	}
}

// A fan JukaHub had taken is left where it is on the way into Off: putting the
// old level back would be a write too.
func TestFanOffDoesNotHandBackEither(t *testing.T) {
	dev, cur, cap := fanTestDevice(t)
	if err := os.WriteFile(cur, []byte("31"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cap, []byte("31"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer fanCtlReset(true, 31, 0, 6)()

	if !fanStep(dev, fanModeOff, "hardwareservice", 55, true, false) {
		t.Fatal("fanStep stopped the fan goroutine")
	}
	if got, _ := fanReadInt(cur); got != 31 {
		t.Errorf("cur_state = %d, want it left at 31", got)
	}
	if got, _ := fanReadInt(cap); got != 31 {
		t.Errorf("user_max_state = %d, want it left at 31", got)
	}
}

// Auto's curve with nobody else driving the fan stays under the firmware's
// user_max_state (TrimUI's own fan setting); only the emergency lifts it, and
// once it has, the cap the fan had when JukaHub took it still bounds the curve.
func TestFanCurveStaysUnderTheFirmwareCap(t *testing.T) {
	dev, cur, cap := fanTestDevice(t)
	defer fanCtlReset(false, -1, 0, 0)()

	if !fanStep(dev, fanModeAuto, "", 72, true, false) {
		t.Fatal("fanStep stopped the fan goroutine")
	}
	if got, _ := fanReadInt(cur); got != 9 {
		t.Errorf("cur_state = %d, want the firmware cap 9", got)
	}
	if got, _ := fanReadInt(cap); got != 9 {
		t.Errorf("user_max_state = %d, want 9 (the curve raised the cap)", got)
	}

	if !fanStep(dev, fanModeAuto, "", 90, true, true) {
		t.Fatal("fanStep stopped the fan goroutine")
	}
	if got, _ := fanReadInt(cur); got != 31 {
		t.Errorf("emergency cur_state = %d, want 31", got)
	}

	if !fanStep(dev, fanModeAuto, "", 72, true, false) {
		t.Fatal("fanStep stopped the fan goroutine")
	}
	if got, _ := fanReadInt(cur); got != 9 {
		t.Errorf("after the emergency cur_state = %d, want the saved cap 9", got)
	}
}

func TestFanOffIsAStoredMode(t *testing.T) {
	for _, in := range []string{"off", "OFF", " Off ", "firmware", "leave", "leave alone", "none"} {
		if got := fanNormaliseMode(in); got != fanModeOff {
			t.Errorf("fanNormaliseMode(%q) = %q, want %q", in, got, fanModeOff)
		}
	}
	for _, in := range []string{"", "auto", "quiet", "max", "full", "something else"} {
		if got := fanNormaliseMode(in); got == fanModeOff {
			t.Errorf("fanNormaliseMode(%q) read as Off", in)
		}
	}
	if fanModeLabel(fanModeOff) != "Off (firmware)" {
		t.Errorf("label = %q", fanModeLabel(fanModeOff))
	}
}

// The report has to say who has the fan, because that is the question a fan
// that "spins incredibly fast" leaves open.
func TestFanReportNamesTheDriver(t *testing.T) {
	base := fanReport{
		Model: DeviceTrimuiSmartProS, HasFan: true, Present: true, Kind: "pwm-fan",
		Dir: "/sys/class/thermal/cooling_device3", MaxState: 31, UserMax: 12, Cur: 12,
		TempC: 61, TempOK: true,
	}
	cases := []struct {
		name string
		r    fanReport
		want []string
	}{
		{"off with a firmware owner", func() fanReport {
			r := base
			r.Mode, r.Owner = fanModeOff, "thermal.sh"
			return r
		}(), []string{"thermal.sh", "never writes"}},
		{"off with nobody", func() fanReport {
			r := base
			r.Mode = fanModeOff
			return r
		}(), []string{"the firmware", "never writes"}},
		{"juka driving", func() fanReport {
			r := base
			r.Mode, r.Writing = fanModeQuiet, true
			return r
		}(), []string{"JukaHub (Quiet)"}},
		{"auto left to the firmware", func() fanReport {
			r := base
			r.Mode, r.Owner = fanModeAuto, "hardwareservice"
			return r
		}(), []string{"hardwareservice (the firmware)"}},
	}
	for _, c := range cases {
		joined := strings.Join(fanReportLines(c.r), " | ")
		for _, want := range c.want {
			if !strings.Contains(joined, want) {
				t.Errorf("%s: %q is not in %q", c.name, want, joined)
			}
		}
	}
	if got := strings.Join(fanReportLines(fanReport{Model: DeviceTrimuiBrick}), " | "); !strings.Contains(got, "none on") {
		t.Errorf("a model without a fan reported %q", got)
	}
}
