package main

// winddown.go — the bedtime wind-down reminder.
//
// Settings → Power & battery → "Bedtime wind-down reminder" with Off, 21:00,
// 22:00 and 23:00. At the chosen hour the reminder fires once a day: one
// toast — "It's 22:00 — time to stop playing" — and the tick's memory keeps
// it from repeating for that hour. Off stores "" and does nothing.
//
// The choice lives in the custom settings under bedtimeReminder (stored with
// setStoreString). The current hour comes from time.Now each tick; a pure
// step decides fire, so the rule is testable.

import (
	"fmt"
	"strings"
	"time"
)

const (
	// bedtimeReminderKey is the custom config key behind the row.
	bedtimeReminderKey = "bedtimeReminder"
)

// bedtimeReminderOptions are the stops: Off, then the evening hours.
func bedtimeReminderOptions(c *Config) []setOption {
	return []setOption{
		{Value: "", Label: "Off", Note: "No reminder"},
		{Value: "21:00", Label: "21:00", Note: "One toast at 21:00"},
		{Value: "22:00", Label: "22:00", Note: "One toast at 22:00"},
		{Value: "23:00", Label: "23:00", Note: "One toast at 23:00"},
	}
}

// bedtimeReminderHour parses a stored value into the chosen hour (0 = off).
func bedtimeReminderHour(v string) int {
	v = strings.TrimSpace(v)
	switch v {
	case "21:00":
		return 21
	case "22:00":
		return 22
	case "23:00":
		return 23
	}
	return 0
}

// bedtimeReminderStep decides whether the reminder fires on this hour and
// what the memory becomes. Pure. It fires once per chosen hour; an hour
// other than the chosen one resets the memory, so a later hour can still
// fire.
func bedtimeReminderStep(shown bool, hour, chosen int) (fire, next bool) {
	if chosen <= 0 || hour != chosen {
		return false, false
	}
	if shown {
		return false, true
	}
	return true, true
}

// bedtimeReminderState remembers that this hour already showed the toast.
var bedtimeReminderState struct {
	shown bool
}

// bedtimeReminderDetail is the row's line.
func bedtimeReminderDetail(c *Config) string {
	if c == nil {
		return "Off: no reminder"
	}
	v, _ := customString(c.Variables.Custom, bedtimeReminderKey)
	if h := bedtimeReminderHour(v); h > 0 {
		return fmt.Sprintf("One toast at %02d:00 — time to stop playing", h)
	}
	return "Off: no reminder"
}

// bedtimeReminderSettingsRow is Settings → Power & battery →
// "Bedtime wind-down reminder".
func bedtimeReminderSettingsRow() setRow {
	return setRow{
		ID:      bedtimeReminderKey,
		Label:   "Bedtime wind-down reminder",
		Kind:    setKindChoice,
		Detail:  bedtimeReminderDetail,
		Options: bedtimeReminderOptions,
		Current: func(c *Config) int {
			if c == nil {
				return 0
			}
			v, _ := customString(c.Variables.Custom, bedtimeReminderKey)
			v = strings.TrimSpace(v)
			for i, o := range bedtimeReminderOptions(c) {
				if o.Value == v {
					return i
				}
			}
			return 0
		},
		Choose: func(c *Config, value string) {
			value = strings.TrimSpace(value)
			setStoreString(c, bedtimeReminderKey, value)
			label := "Off"
			for _, o := range bedtimeReminderOptions(c) {
				if o.Value == value {
					label = o.Label
				}
			}
			setToast("Bedtime wind-down reminder: " + label)
		},
	}
}

// bedtimeReminderTick feeds one look from widgetsTick. It shows the toast
// once, at the chosen hour.
func bedtimeReminderTick(c *Config) {
	if c == nil {
		return
	}
	v, _ := customString(c.Variables.Custom, bedtimeReminderKey)
	chosen := bedtimeReminderHour(v)
	if chosen <= 0 {
		return
	}
	hour := time.Now().Hour()
	fire, next := bedtimeReminderStep(bedtimeReminderState.shown, hour, chosen)
	bedtimeReminderState.shown = next
	if fire {
		bedtimeReminderState.shown = true
		ShowToast(fmt.Sprintf("It's %02d:00 — time to stop playing", chosen), ToastKindInfo)
		logInfo("winddown", "bedtime reminder at %02d:00", chosen)
	}
}
