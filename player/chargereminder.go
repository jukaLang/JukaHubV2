package main

// chargereminder.go — the 80% charge reminder.
//
// Li-ion packs last longest when they are not held at 100%. When the charger
// takes the battery past 80%, JukaHub shows one short toast — "Battery 81% —
// unplug to keep the battery healthy" — once per charge, and stays quiet until
// the cable is out and a later charge passes 80% again. The switch in
// Settings → Power & battery ("Unplug reminder at 80%", chargeReminder in
// jukauser.json, on by default) turns it off.
//
// The once-a-second reading in widgetsTick feeds it; everything else is
// arithmetic and one toast on the render thread.

import (
	"fmt"
)

const (
	// chargeReminderKey is the custom config key behind the Settings switch.
	chargeReminderKey = "chargeReminder"
	// chargeReminderPct is the level the reminder fires above: "past 80%".
	chargeReminderPct = 80
)

// chargeReminderState remembers that this charge already showed the reminder.
// Render thread only.
var chargeReminderState struct {
	shown     bool
	fullShown bool
}

// chargeReminderEnabled reads the Settings switch: on unless it is stored off.
func chargeReminderEnabled(c *Config) bool {
	if c == nil || c.Variables.Custom == nil {
		return true
	}
	return customBool(c.Variables.Custom, chargeReminderKey, true)
}

// chargeReminderStep decides whether the reminder fires on this reading and
// what the memory becomes. Pure. It fires once per charge: while charging, on
// the first reading above chargeReminderPct when the reminder has not shown
// yet. A reading off the cable clears the memory so the next charge can remind
// again, while an unknown level (-1) leaves it alone, so a read glitch neither
// repeats the toast nor re-arms it.
func chargeReminderStep(shown bool, percent int, charging bool) (fire, next bool) {
	if percent < 0 {
		return false, shown
	}
	if !charging {
		return false, false
	}
	if shown || percent <= chargeReminderPct {
		return false, shown
	}
	return true, true
}

// chargeReminderMessage is the toast text: the level and the advice.
func chargeReminderMessage(percent int) string {
	return fmt.Sprintf("Battery %d%% — unplug to keep the battery healthy", percent)
}

// chargeFullStep decides whether the battery-full toast fires on this reading
// and what the memory becomes. Pure. It fires once per charge, on the first
// reading at 100% while charging; a reading off the cable clears the memory,
// while an unknown level (-1) leaves it alone.
func chargeFullStep(shown bool, percent int, charging bool) (fire, next bool) {
	if percent < 0 {
		return false, shown
	}
	if !charging {
		return false, false
	}
	if shown || percent < 100 {
		return false, shown
	}
	return true, true
}

// chargeFullMessage is the toast text when the charger has filled the battery.
func chargeFullMessage() string {
	return "Battery full · 100% — unplug to keep the battery healthy"
}

// chargeReminderTick feeds one reading from widgetsTick's once-a-second look.
// Turning the switch off forgets a shown reminder, so switching it back on
// part-way through a charge can still remind once. Render thread.
func chargeReminderTick(c *Config, percent int, charging bool) {
	if !chargeReminderEnabled(c) {
		chargeReminderState.shown = false
		chargeReminderState.fullShown = false
		return
	}
	fullFire, fullNext := chargeFullStep(chargeReminderState.fullShown, percent, charging)
	chargeReminderState.fullShown = fullNext
	if fullFire {
		// The full toast replaces the 80% one when a device starts the day
		// already full on the charger.
		chargeReminderState.shown = true
		ShowToast(chargeFullMessage(), ToastKindInfo)
		logInfo("battery", "battery full at %d%%", percent)
		return
	}
	fire, next := chargeReminderStep(chargeReminderState.shown, percent, charging)
	chargeReminderState.shown = next
	if !fire {
		return
	}
	ShowToast(chargeReminderMessage(percent), ToastKindInfo)
	logInfo("battery", "charge reminder at %d%%", percent)
}

// chargeReminderSettingsRow is Settings → Power & battery → "Unplug reminder
// at 80%".
func chargeReminderSettingsRow() setRow {
	return setRow{
		ID: "chargeReminder", Label: "Unplug reminder at 80%", Kind: setKindToggle,
		Detail:  setStatic("One toast when charging passes 80%, plus one at full: unplug to keep the battery healthy"),
		Visible: batteryWarnRowVisible,
		Get:     chargeReminderEnabled,
		Set: func(c *Config, on bool) {
			setStoreBool(c, chargeReminderKey, on)
			chargeReminderState.shown = false
			chargeReminderState.fullShown = false
			setToast("Unplug reminder at 80%: " + setOnOff(on))
		},
	}
}
