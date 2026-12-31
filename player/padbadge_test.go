package main

import "testing"

func TestPadSignalBarsAndText(t *testing.T) {
	cases := []struct {
		rssi int
		bars int
	}{
		{-45, 4}, {-55, 4}, {-60, 3}, {-67, 3}, {-70, 2}, {-78, 2}, {-90, 1},
	}
	for _, c := range cases {
		if got := padSignalBars(c.rssi); got != c.bars {
			t.Errorf("padSignalBars(%d) = %d, want %d", c.rssi, got, c.bars)
		}
	}
	if got := padSignalText(padStatus{Signal: -70}); got != "2/4 bars" {
		t.Errorf("padSignalText(-70) = %q", got)
	}
	if got := padSignalText(padStatus{}); got != "" {
		t.Errorf("padSignalText(no signal) = %q, want empty", got)
	}
}

func TestPadStatusLineShowsSignal(t *testing.T) {
	rows := []padStatus{{Name: "Wireless Controller", Player: 0, Battery: 80, Signal: -60}}
	if got := padStatusLine(rows); got != "P1 Wireless Controller 80% 3/4 bars" {
		t.Fatalf("padStatusLine = %q", got)
	}
	rows = []padStatus{{Name: "Arcade Stick", Player: -1, Wired: true}}
	if got := padStatusLine(rows); got != "Arcade Stick wired" {
		t.Fatalf("padStatusLine wired = %q", got)
	}
}

func TestPadKernelSignalMatchesByName(t *testing.T) {
	sigs := []btPadSignal{{Name: "Wireless Controller", RSSI: -61}}
	if rssi, ok := padKernelSignal(" wireless controller ", sigs); !ok || rssi != -61 {
		t.Fatalf("padKernelSignal = %d, %v", rssi, ok)
	}
	if _, ok := padKernelSignal("8BitDo Pro 2", sigs); ok {
		t.Fatal("unknown pad matched a signal")
	}
	if _, ok := padKernelSignal("", sigs); ok {
		t.Fatal("empty name matched a signal")
	}
}

func TestPadSignalForPrefersMAC(t *testing.T) {
	sigs := []btPadSignal{
		{MAC: "AA:BB:CC:DD:EE:01", Name: "Pad", RSSI: -50},
		{MAC: "AA:BB:CC:DD:EE:02", Name: "Pad", RSSI: -80},
	}
	b := btPadBattery{MAC: "AA:BB:CC:DD:EE:02", Name: "Pad"}
	if got := padSignalFor(b, sigs); got != -80 {
		t.Fatalf("padSignalFor = %d, want -80", got)
	}
	b = btPadBattery{Name: "Pad"}
	if got := padSignalFor(b, sigs); got != -50 {
		t.Fatalf("padSignalFor by name = %d, want -50", got)
	}
}

func TestPadBadgePrimaryPicksBatteryPad(t *testing.T) {
	old := padBadgeRows()
	t.Cleanup(func() { padBadgeStore(old) })
	padBadgeStore([]padStatus{
		{Name: "Cable Pad", Wired: true, Battery: -1},
		{Name: "Pad", Battery: 72, Signal: -64},
	})
	p, ok := padBadgePrimary()
	if !ok || p.Name != "Pad" || p.Battery != 72 {
		t.Fatalf("padBadgePrimary = %+v, %v", p, ok)
	}
	if got := padBadgeText(p); got != "72%" {
		t.Fatalf("padBadgeText = %q", got)
	}
	padBadgeStore([]padStatus{{Name: "Cable Pad", Wired: true, Battery: -1}})
	if _, ok := padBadgePrimary(); ok {
		t.Fatal("wired pad should not get a battery badge")
	}
}
