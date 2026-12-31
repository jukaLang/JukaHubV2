package main

// chargertoast_test.go — one short toast when the charger is plugged in or
// taken out, with the battery level.

import "testing"

func TestChargerToastStep(t *testing.T) {
	// The first reading after a start sets the state without a toast.
	show, msg, have, cable := chargerToastStep(false, false, 64, true)
	if show || msg != "" || !have || !cable {
		t.Fatalf("first reading: show=%v msg=%q have=%v cable=%v", show, msg, have, cable)
	}
	// No change: quiet.
	if show, msg, _, _ = chargerToastStep(true, true, 65, true); show || msg != "" {
		t.Fatalf("unchanged charging: show=%v msg=%q", show, msg)
	}
	// Plugged in.
	show, msg, have, cable = chargerToastStep(true, false, 64, true)
	if !show || msg != "Charging · 64%" || !have || !cable {
		t.Fatalf("plugged in: show=%v msg=%q have=%v cable=%v", show, msg, have, cable)
	}
	// Taken out.
	show, msg, have, cable = chargerToastStep(true, true, 64, false)
	if !show || msg != "Charger removed · 64%" || !have || cable {
		t.Fatalf("removed: show=%v msg=%q have=%v cable=%v", show, msg, have, cable)
	}
	// Unknown battery level: the toast still says the cable changed.
	show, msg, _, _ = chargerToastStep(true, false, -1, true)
	if !show || msg != "Charging" {
		t.Fatalf("plugged in, unknown level: show=%v msg=%q", show, msg)
	}
	if show, msg, _, _ = chargerToastStep(true, true, -1, false); !show || msg != "Charger removed" {
		t.Fatalf("removed, unknown level: show=%v msg=%q", show, msg)
	}
}
