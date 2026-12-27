package main

// chargereminder_test.go — the 80% charge reminder: one toast per charge when
// the charger passes 80%, the memory resets off the cable, and the Settings
// switch turns it off.

import (
	"strings"
	"testing"
)

func TestChargeReminderStep(t *testing.T) {
	cases := []struct {
		name      string
		shown     bool
		percent   int
		charging  bool
		wantFire  bool
		wantShown bool
	}{
		{"unplugged keeps quiet and clears", false, 90, false, false, false},
		{"unplugged clears a shown reminder", true, 90, false, false, false},
		{"charging below the line", false, 79, true, false, false},
		{"charging at 80 is not past it", false, 80, true, false, false},
		{"charging past 80 fires once", false, 81, true, true, true},
		{"already shown stays quiet", true, 85, true, false, true},
		{"full stays quiet", true, 100, true, false, true},
		{"unknown level leaves the memory", true, -1, true, false, true},
		{"unknown level unplugged leaves the memory", true, -1, false, false, true},
	}
	for _, c := range cases {
		fire, shown := chargeReminderStep(c.shown, c.percent, c.charging)
		if fire != c.wantFire || shown != c.wantShown {
			t.Errorf("%s: step(%v, %d, %v) = %v, %v; want %v, %v",
				c.name, c.shown, c.percent, c.charging, fire, shown, c.wantFire, c.wantShown)
		}
	}
}

func TestChargeReminderMessage(t *testing.T) {
	// The 80% toast stays as it was; the full toast has its own text.
	msg := chargeReminderMessage(81)
	if !strings.Contains(msg, "81%") || !strings.Contains(msg, "unplug") {
		t.Fatalf("message = %q, want the level and the unplug advice", msg)
	}
}

func TestChargeFullStep(t *testing.T) {
	cases := []struct {
		name      string
		shown     bool
		percent   int
		charging  bool
		wantFire  bool
		wantShown bool
	}{
		{"unplugged keeps quiet and clears", false, 100, false, false, false},
		{"unplugged clears a shown full toast", true, 100, false, false, false},
		{"charging at 99 is not full", false, 99, true, false, false},
		{"charging at 100 fires once", false, 100, true, true, true},
		{"already shown stays quiet", true, 100, true, false, true},
		{"unknown level leaves the memory", true, -1, true, false, true},
	}
	for _, c := range cases {
		fire, shown := chargeFullStep(c.shown, c.percent, c.charging)
		if fire != c.wantFire || shown != c.wantShown {
			t.Errorf("%s: step(%v, %d, %v) = %v, %v; want %v, %v",
				c.name, c.shown, c.percent, c.charging, fire, shown, c.wantFire, c.wantShown)
		}
	}
	if msg := chargeFullMessage(); !strings.Contains(msg, "100%") || !strings.Contains(msg, "unplug") {
		t.Fatalf("message = %q, want the level and the unplug advice", msg)
	}
}

func TestChargeFullToastOncePerCharge(t *testing.T) {
	prev := chargeReminderState
	t.Cleanup(func() { chargeReminderState = prev })
	chargeReminderState = struct {
		shown     bool
		fullShown bool
	}{}
	c := &Config{Variables: Variables{Custom: map[string]interface{}{}}}

	// A device that starts on the charger at 100% gets the full toast, not the
	// 80% one, and the memory stays set on later readings.
	chargeReminderTick(c, 100, true)
	if !chargeReminderState.fullShown || !chargeReminderState.shown {
		t.Fatalf("after 100%%: shown=%v fullShown=%v, want both true",
			chargeReminderState.shown, chargeReminderState.fullShown)
	}
	chargeReminderTick(c, 100, true)
	if !chargeReminderState.fullShown {
		t.Fatal("full memory cleared while still charging")
	}
	// Taking the cable out clears both memories for the next charge.
	chargeReminderTick(c, 100, false)
	if chargeReminderState.fullShown || chargeReminderState.shown {
		t.Fatal("unplugged reading did not clear the memories")
	}
}

func TestChargeReminderSettingsRow(t *testing.T) {
	prev := chargeReminderState
	t.Cleanup(func() { chargeReminderState = prev })
	chargeReminderState = struct {
		shown     bool
		fullShown bool
	}{}

	if !chargeReminderEnabled(nil) {
		t.Fatal("nil config must keep the reminder on")
	}
	c := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	if !chargeReminderEnabled(c) {
		t.Fatal("a fresh config must keep the reminder on")
	}
	row := chargeReminderSettingsRow()
	if row.ID != "chargeReminder" || row.Label != "Unplug reminder at 80%" || row.Kind != setKindToggle {
		t.Fatalf("row = %+v", row)
	}
	if !row.Get(c) {
		t.Fatal("row Get off by default")
	}
	row.Set(c, false)
	if row.Get(c) || chargeReminderEnabled(c) {
		t.Fatal("row Set(false) did not store the switch off")
	}
	if !strings.Contains(row.Detail(c), "80%") {
		t.Fatalf("row detail = %q", row.Detail(c))
	}

	// A charge past 80% with the switch off stays quiet.
	chargeReminderTick(c, 85, true)
	if chargeReminderState.shown {
		t.Fatal("disabled reminder marked itself shown")
	}
	// With the switch on, one reading past 80% marks it shown; a second does not
	// clear it, and an unplugged reading clears it for the next charge.
	row.Set(c, true)
	chargeReminderTick(c, 82, true)
	if !chargeReminderState.shown {
		t.Fatal("enabled reminder did not mark itself shown at 82%")
	}
	chargeReminderTick(c, 86, true)
	if !chargeReminderState.shown {
		t.Fatal("shown memory cleared while still charging")
	}
	chargeReminderTick(c, 50, false)
	if chargeReminderState.shown {
		t.Fatal("unplugged reading did not clear the shown memory")
	}
}
