package main

// nightmode_schedule_test.go — Night mode by time of day: the warm screen
// follows the light & dark times, a manual switch stands until the next
// switch time, the FN switch keeps hold, and the Settings row and Quick
// Settings switch reach it.

import (
	"strings"
	"testing"
	"time"
)

func nightModeScheduleTestConfig(custom map[string]interface{}) *Config {
	m := map[string]interface{}{
		"timeOfDayTheme":   "true",
		"nightModeByTime":  "true",
		themeWallpapersKey: "false", // keep themeWallpaperFollow away from the card
	}
	for k, v := range custom {
		m[k] = v
	}
	return &Config{Variables: Variables{Custom: m}}
}

// nightModeScheduleScope puts the globals back after a test.
func nightModeScheduleScope(t *testing.T) {
	t.Helper()
	oldPhase := lastNightSchedulePhase
	oldHeld := fnSwitch.held.actions
	oldApp := appConfig
	oldQS := qs
	lastNightSchedulePhase = nightScheduleUnknown
	fnSwitch.held.actions = nil
	t.Cleanup(func() {
		nightModeReset()
		lastNightSchedulePhase = oldPhase
		fnSwitch.held.actions = oldHeld
		appConfig = oldApp
		qs = oldQS
	})
}

// nightModeAt is a wall clock for the pure decisions.
func nightModeAt(hour, minute int) time.Time {
	return time.Date(2026, time.December, 27, hour, minute, 0, 0, time.UTC)
}

func TestNightModeScheduleStep(t *testing.T) {
	nightModeScheduleScope(t)
	cfg := nightModeScheduleTestConfig(nil)

	off := nightModeScheduleTestConfig(map[string]interface{}{"nightModeByTime": "false"})
	if _, _, act := nightModeScheduleStep(off, nightModeAt(21, 0), nightScheduleUnknown); act {
		t.Fatal("a disabled schedule acted")
	}
	noTimes := nightModeScheduleTestConfig(map[string]interface{}{"timeOfDayTheme": "false"})
	if _, _, act := nightModeScheduleStep(noTimes, nightModeAt(21, 0), nightScheduleUnknown); act {
		t.Fatal("acted with Light & dark by time of day off")
	}
	equal := nightModeScheduleTestConfig(map[string]interface{}{"themeDayStart": "08:00", "themeNightStart": "08:00"})
	if _, _, act := nightModeScheduleStep(equal, nightModeAt(21, 0), nightScheduleUnknown); act {
		t.Fatal("acted with equal day and night times")
	}

	on, phase, act := nightModeScheduleStep(cfg, nightModeAt(21, 0), nightScheduleUnknown)
	if !act || !on || phase != nightScheduleNight {
		t.Fatalf("21:00 = on %v, phase %d, act %v; want on at night", on, phase, act)
	}
	if _, _, act := nightModeScheduleStep(cfg, nightModeAt(23, 0), nightScheduleNight); act {
		t.Fatal("the same night acted again")
	}
	on, phase, act = nightModeScheduleStep(cfg, nightModeAt(7, 0), nightScheduleNight)
	if !act || on || phase != nightScheduleDay {
		t.Fatalf("07:00 = on %v, phase %d, act %v; want off at day", on, phase, act)
	}
	if on, _, act := nightModeScheduleStep(cfg, nightModeAt(12, 0), nightScheduleUnknown); !act || on {
		t.Fatal("noon did not turn the warm screen off")
	}

	// A window that wraps midnight: day from 21:00 to 06:00.
	wrap := nightModeScheduleTestConfig(map[string]interface{}{"themeDayStart": "21:00", "themeNightStart": "06:00"})
	if on, phase, act := nightModeScheduleStep(wrap, nightModeAt(23, 0), nightScheduleUnknown); !act || on || phase != nightScheduleDay {
		t.Fatalf("23:00 in a wrapped window = on %v, phase %d, act %v; want day", on, phase, act)
	}
	if on, phase, act := nightModeScheduleStep(wrap, nightModeAt(12, 0), nightScheduleUnknown); !act || !on || phase != nightScheduleNight {
		t.Fatalf("12:00 in a wrapped window = on %v, phase %d, act %v; want night", on, phase, act)
	}

	// While the FN switch holds Night mode the schedule leaves it alone.
	fnSwitch.held.actions = []string{fnSwitchNight}
	if _, _, act := nightModeScheduleStep(cfg, nightModeAt(7, 0), nightScheduleNight); act {
		t.Fatal("the schedule overrode the FN switch")
	}
}

func TestNightModeScheduleTick(t *testing.T) {
	nightModeScheduleScope(t)
	cfg := nightModeScheduleTestConfig(nil)

	if !nightModeScheduleTick(cfg, nightModeAt(21, 0)) || !nightModeActive() {
		t.Fatal("21:00 did not turn Night mode on")
	}
	if lastNightSchedulePhase != nightScheduleNight {
		t.Fatalf("phase after 21:00 = %d, want night", lastNightSchedulePhase)
	}
	if nightModeScheduleTick(cfg, nightModeAt(22, 30)) {
		t.Fatal("22:30 turned Night mode again")
	}

	// A manual off in the evening stands until the next switch.
	nightModeLeave(cfg, false)
	nightModeNoteManualAt(cfg, nightModeAt(23, 0))
	if nightModeActive() {
		t.Fatal("the manual off did not clear Night mode")
	}
	if nightModeScheduleTick(cfg, nightModeAt(23, 0)) || nightModeActive() {
		t.Fatal("the schedule undid a manual off before morning")
	}
	if !nightModeScheduleTick(cfg, nightModeAt(7, 0)) {
		t.Fatal("07:00 did not act")
	}
	if lastNightSchedulePhase != nightScheduleDay {
		t.Fatalf("phase after 07:00 = %d, want day", lastNightSchedulePhase)
	}
}

func TestNightModeScheduleRow(t *testing.T) {
	nightModeScheduleScope(t)
	cfg := nightModeScheduleTestConfig(map[string]interface{}{"nightModeByTime": "false"})
	row := nightModeScheduleRow()
	if row.ID != nightModeByTimeKey || row.Label != "Night mode by time of day" || row.Kind != setKindToggle {
		t.Fatalf("row = %+v", row)
	}
	if row.Get(cfg) {
		t.Fatal("the row reads on by default")
	}
	if row.Disabled(cfg) {
		t.Fatal("the row is disabled with the schedule on")
	}
	if got := row.Detail(cfg); !strings.Contains(got, "19:00") || !strings.Contains(got, "07:00") {
		t.Fatalf("off detail = %q", got)
	}

	dark := nightModeScheduleTestConfig(map[string]interface{}{"timeOfDayTheme": "false"})
	if !row.Disabled(dark) || !strings.Contains(row.Detail(dark), "Light & dark by time of day") {
		t.Fatalf("without the theme schedule: disabled %v, detail %q", row.Disabled(dark), row.Detail(dark))
	}
	equal := nightModeScheduleTestConfig(map[string]interface{}{"themeDayStart": "08:00", "themeNightStart": "08:00"})
	if !row.Disabled(equal) || !strings.Contains(row.Detail(equal), "different") {
		t.Fatalf("with equal times: disabled %v, detail %q", row.Disabled(equal), row.Detail(equal))
	}

	// Turning the switch off while the warm screen is on puts the saved
	// picture back.
	row.Set(cfg, true)
	if !nightModeByTimeEnabled(cfg) {
		t.Fatal("the switch did not store nightModeByTime")
	}
	nightModeEnter(cfg, false)
	row.Set(cfg, false)
	if nightModeByTimeEnabled(cfg) || nightModeActive() {
		t.Fatal("turning the switch off left Night mode on")
	}
}

func TestQuickSettingsNightModeSwitch(t *testing.T) {
	nightModeScheduleScope(t)
	qsInit()
	cfg := nightModeScheduleTestConfig(nil)
	appConfig = cfg

	idx := -1
	for i := range qs.toggles {
		if qs.toggles[i].Action == qsActionNightMode {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("Quick Settings has no Night mode switch")
	}
	if qs.toggles[idx].Label != "Night mode" || !qs.toggles[idx].Available {
		t.Fatalf("switch = %+v", qs.toggles[idx])
	}
	if err := qsApplyToggle(&qs.toggles[idx], true); err != nil || !nightModeActive() {
		t.Fatalf("turn on: err %v, active %v", err, nightModeActive())
	}
	if err := qsApplyToggle(&qs.toggles[idx], false); err != nil || nightModeActive() {
		t.Fatalf("turn off: err %v, active %v", err, nightModeActive())
	}
	if spec, ok := qsSpecFor("nightmode"); !ok || spec.Kind != qsKindToggle || spec.Toggle != qsActionNightMode {
		t.Fatalf("tile spec: %+v, %v", spec, ok)
	}
}
