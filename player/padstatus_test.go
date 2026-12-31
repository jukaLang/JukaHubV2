package main

// INP-11: the row Quick Settings shows. The data is what is tested — which
// source's battery wins, that seats come first in order, and that nothing is
// invented for a pad neither source knows. The drawing and a real pad are
// hardware-log items.

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestPadLevelBattery(t *testing.T) {
	cases := []struct {
		level int
		pct   int
		wired bool
	}{
		{padLevelUnknown, -1, false},
		{padLevelEmpty, 0, false},
		{padLevelLow, 20, false},
		{padLevelMedium, 50, false},
		{padLevelHigh, 80, false},
		{padLevelFull, 100, false},
		{padLevelWired, -1, true},
		{99, -1, false}, // a level SDL never sends is not guessed at
	}
	for _, c := range cases {
		pct, wired := padLevelBattery(c.level)
		if pct != c.pct || wired != c.wired {
			t.Errorf("level %d = %d%% wired=%v, want %d%% wired=%v", c.level, pct, wired, c.pct, c.wired)
		}
	}
}

func TestPadKernelBatteryMatchesTheNameOnly(t *testing.T) {
	bats := []btPadBattery{
		{MAC: "AA:BB:CC:DD:EE:01", Name: "Wireless Controller", Percent: 63},
		{MAC: "AA:BB:CC:DD:EE:02", Name: "8BitDo Pro 2", Percent: -1}, // no level
		{MAC: "AA:BB:CC:DD:EE:03", Name: "", Percent: 90},             // no name
	}
	if pct, ok := padKernelBattery(" wireless controller ", bats); !ok || pct != 63 {
		t.Fatalf("Wireless Controller = %d%% ok=%v, want 63", pct, ok)
	}
	if _, ok := padKernelBattery("8BitDo Pro 2", bats); ok {
		t.Fatal("a reading without a level was used")
	}
	if _, ok := padKernelBattery("Nintendo Switch Pro Controller", bats); ok {
		t.Fatal("a pad the kernel does not name got a reading")
	}
	if _, ok := padKernelBattery("", bats); ok {
		t.Fatal("an unnamed pad matched a reading")
	}
}

func TestPadStatusesSeatOrderAndBatterySource(t *testing.T) {
	scanned := []padScanRow{
		{Index: 0, ID: sdl.JoystickID(7), Name: "Wireless Controller", Level: padLevelLow},
		{Index: 1, ID: sdl.JoystickID(8), Name: "8BitDo Pro 2", Level: padLevelUnknown},
		{Index: 2, ID: sdl.JoystickID(9), Name: "Arcade Stick", Level: padLevelWired},
	}
	bats := []btPadBattery{{Name: "Wireless Controller", Percent: 63}}
	seats := map[sdl.JoystickID]int{7: 1, 8: 0} // 8 joined first: it is P1
	rows := padStatuses(scanned, bats, func(id sdl.JoystickID) int {
		if p, ok := seats[id]; ok {
			return p
		}
		return -1
	})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	want := []padStatus{
		{Name: "8BitDo Pro 2", Player: 0, Battery: -1},
		{Name: "Wireless Controller", Player: 1, Battery: 63}, // the kernel's figure, not SDL's 20%
		{Name: "Arcade Stick", Player: -1, Battery: -1, Wired: true},
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
	if got := padStatusLine(rows); got != "P1 8BitDo Pro 2 · P2 Wireless Controller 63% · Arcade Stick wired" {
		t.Fatalf("line = %q", got)
	}
}

func TestPadStatusLineNeedsNothingWhenEmpty(t *testing.T) {
	if got := padStatusLine(nil); got != "" {
		t.Fatalf("empty line = %q", got)
	}
	if got := padStatusLine([]padStatus{{Name: "", Player: -1, Battery: 100}}); got != "Controller 100%" {
		t.Fatalf("unnamed pad line = %q", got)
	}
}
