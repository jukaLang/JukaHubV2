package main

// battery_health.go — Battery health report (ROADMAP_LOG.md).
//
// A screen showing charge cycles, estimated capacity and temperature history.
// This file holds the helpers that turn the live battery health reading and
// its rolling log into report lines; the UI lives in batterycal_ui.go.

import (
	"fmt"
	"strings"
)

// batteryHealthReportLine is one row of the report.
type batteryHealthReportLine struct {
	Label string
	Value string
}

// batteryHealthReportLines builds the report rows from the current reading.
func batteryHealthReportLines() []batteryHealthReportLine {
	h := batteryHealthReport()
	lines := []batteryHealthReportLine{}
	if h.DesignCapacity > 0 {
		lines = append(lines, batteryHealthReportLine{Label: "Design capacity", Value: fmt.Sprintf("%d mAh", h.DesignCapacity)})
	}
	if h.FullCapacity > 0 {
		lines = append(lines, batteryHealthReportLine{Label: "Full capacity", Value: fmt.Sprintf("%d mAh", h.FullCapacity)})
	}
	if h.HealthPct >= 0 {
		lines = append(lines, batteryHealthReportLine{Label: "Estimated health", Value: fmt.Sprintf("%d%%", h.HealthPct)})
	}
	if h.Cycles >= 0 {
		lines = append(lines, batteryHealthReportLine{Label: "Charge cycles", Value: fmt.Sprintf("%d", h.Cycles)})
	}
	if h.Status != "" {
		lines = append(lines, batteryHealthReportLine{Label: "Status", Value: h.Status})
	}
	for _, f := range h.Findings {
		lines = append(lines, batteryHealthReportLine{Label: "Note", Value: f})
	}
	return lines
}

// batteryHealthTemperatureHistory returns the recorded percent/cycle pairs.
func batteryHealthTemperatureHistory() []string {
	entries := batteryHealthLogRead()
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, fmt.Sprintf("%s  %d%%  cycles %d", e.At.Format("2006-01-02 15:04"), e.Percent, e.Cycles))
	}
	return out
}

// batteryHealthReportText is a plain-text summary for logs/export.
func batteryHealthReportText() string {
	lines := batteryHealthReportLines()
	parts := make([]string, 0, len(lines))
	for _, l := range lines {
		parts = append(parts, l.Label+": "+l.Value)
	}
	if len(parts) == 0 {
		return "Battery health: unknown"
	}
	return strings.Join(parts, "\n")
}
