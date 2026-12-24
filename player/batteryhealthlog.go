package main

// batteryhealthlog.go — charge-cycle and capacity log for the battery.
//
// The Diagnostics report (batteryhealth.go) shows the pack's state right now.
// This file remembers it: a small rolling log of charge readings so a slow
// loss of capacity shows up as a trend, plus a helper that says when the
// handheld has been sitting at 100% on the charger long enough to mention.
//
// Everything is read-only against the kernel and writes only to the app's own
// data folder, so stock firmware and Roms/BIOS/Saves are never touched.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// batteryHealthLogEntry is one remembered reading.
type batteryHealthLogEntry struct {
	At            time.Time `json:"at"`
	Percent       int       `json:"percent"`
	Charging      bool      `json:"charging"`
	FullCapacity  int       `json:"fullCapacity"`
	DesignCapacity int      `json:"designCapacity"`
	Cycles        int       `json:"cycles"`
}

// batteryHealthLog keeps the last batteryHealthLogMax entries.
const batteryHealthLogMax = 200

// batteryHealthLogPath is the log file in the app's data folder.
func batteryHealthLogPath() string {
	return filepath.Join(bkupDataDir(), "battery-health-log.json")
}

// batteryHealthLogRead returns the remembered readings (oldest first).
func batteryHealthLogRead() []batteryHealthLogEntry {
	data, err := os.ReadFile(batteryHealthLogPath())
	if err != nil {
		return nil
	}
	var entries []batteryHealthLogEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil
	}
	return entries
}

// batteryHealthLogRecord appends a reading when enough time has passed since the
// last one, or the charging state or capacity changed. It never grows beyond
// batteryHealthLogMax entries.
func batteryHealthLogRecord(percent int, charging bool, full, design, cycles int) bool {
	entries := batteryHealthLogRead()
	now := time.Now()
	if len(entries) > 0 {
		last := entries[len(entries)-1]
		if now.Sub(last.At) < time.Hour && last.Charging == charging &&
			last.FullCapacity == full && last.Percent == percent {
			return false
		}
	}
	entries = append(entries, batteryHealthLogEntry{
		At:             now,
		Percent:        percent,
		Charging:       charging,
		FullCapacity:   full,
		DesignCapacity: design,
		Cycles:         cycles,
	})
	if len(entries) > batteryHealthLogMax {
		entries = entries[len(entries)-batteryHealthLogMax:]
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(batteryHealthLogPath()), 0755); err != nil {
		return false
	}
	return os.WriteFile(batteryHealthLogPath(), data, 0644) == nil
}

// batteryHealthChargingReminder reports whether the handheld has been sitting at
// 100% on the charger long enough to mention. It uses the log: the last three
// readings must all be 100% and charging, spanning at least 30 minutes.
func batteryHealthChargingReminder() bool {
	entries := batteryHealthLogRead()
	if len(entries) < 3 {
		return false
	}
	n := len(entries)
	for i := n - 3; i < n; i++ {
		if entries[i].Percent < 99 || !entries[i].Charging {
			return false
		}
	}
	if entries[n-1].At.Sub(entries[n-3].At) < 30*time.Minute {
		return false
	}
	return true
}
