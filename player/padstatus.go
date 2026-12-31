package main

// padstatus.go — the pads, their player numbers and their battery, in one
// place (INP-11).
//
// Local play numbers a pad when it joins a seat (hotseat.go), and the Bluetooth
// page shows a Bluetooth pad's battery from the kernel's power supply
// (bt_padinfo.go). Everywhere else — Home, a game, the Quick Settings panel —
// there was nothing to say who is P2 or how much charge P2 has left. This is
// the data behind Quick Settings' "Controllers" row: the connected pads in
// seat order, each with the number Local play gave it and a battery figure from
// whichever source knows it.
//
// The sources, in order: the kernel's BlueZ power supply, which also says
// whether the pad charges; then SDL's own power level, which needs nothing but
// SDL and so works on Windows too. A pad the kernel does not name is left with
// SDL's answer, and a pad neither source knows gets no figure at all rather
// than a made-up one.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// padStatus is one connected pad as the panel lists it.
type padStatus struct {
	Name    string
	Player  int  // 0-based seat from hotseat.go; -1 when the pad has no seat
	Battery int  // 0..100, or -1 when no source knows
	Wired   bool // no battery: the pad runs off its cable
	// Signal is the Bluetooth link's RSSI in dBm (always negative), or 0
	// when the pad is not on Bluetooth or BlueZ reports no RSSI.
	Signal int
}

// The levels SDL reports (SDL_JoystickPowerLevel). They are repeated here as
// plain integers so the mapping is a pure function the tests can call.
const (
	padLevelUnknown = -1
	padLevelEmpty   = 0
	padLevelLow     = 1
	padLevelMedium  = 2
	padLevelHigh    = 3
	padLevelFull    = 4
	padLevelWired   = 5
)

// padLevelBattery turns SDL's coarse level into a percentage. SDL reports a
// band, not a figure, so the middle of each band is used: a pad at "medium" is
// nearer half a charge than any other round number. "wired" is a pad with no
// battery at all, and "unknown" stays unknown.
func padLevelBattery(level int) (pct int, wired bool) {
	switch level {
	case padLevelEmpty:
		return 0, false
	case padLevelLow:
		return 20, false
	case padLevelMedium:
		return 50, false
	case padLevelHigh:
		return 80, false
	case padLevelFull:
		return 100, false
	case padLevelWired:
		return -1, true
	}
	return -1, false
}

// padScanRow is one pad as the scan found it, before the sources are joined.
type padScanRow struct {
	Index int // SDL's device index, for the LED and the battery query
	ID    sdl.JoystickID
	Name  string
	Level int // SDL_JoystickPowerLevel
}

// padStatuses joins the scanned pads with the kernel's readings and Local
// play's seats. A kernel reading wins where it names the pad: it carries the
// real percentage (and charging), which SDL's bands cannot. Rows come back in
// seat order with unseated pads after them, so the list reads P1, P2, … and
// then whatever else is plugged in.
func padStatuses(scanned []padScanRow, bats []btPadBattery, portOf func(sdl.JoystickID) int) []padStatus {
	return padStatusesWithSignals(scanned, bats, nil, portOf)
}

// padStatusesWithSignals is padStatuses plus the Bluetooth link readings: a
// pad's RSSI is copied from the BlueZ list where the name matches. A pad with
// no reading keeps Signal 0.
func padStatusesWithSignals(scanned []padScanRow, bats []btPadBattery, sigs []btPadSignal, portOf func(sdl.JoystickID) int) []padStatus {
	out := make([]padStatus, 0, len(scanned))
	for _, p := range scanned {
		pct, wired := padLevelBattery(p.Level)
		if k, ok := padKernelBattery(p.Name, bats); ok {
			pct, wired = k, false
		}
		signal, _ := padKernelSignal(p.Name, sigs)
		player := -1
		if portOf != nil {
			player = portOf(p.ID)
		}
		out = append(out, padStatus{Name: p.Name, Player: player, Battery: pct, Wired: wired, Signal: signal})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Player, out[j].Player
		switch {
		case a >= 0 && b >= 0:
			return a < b
		case a >= 0:
			return true
		case b >= 0:
			return false
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// padKernelBattery finds the kernel's battery reading for a pad by name — the
// HID name BlueZ publishes and SDL reports for the same device. A reading with
// no percentage is not an answer; one that does have a figure is.
func padKernelBattery(name string, bats []btPadBattery) (int, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return -1, false
	}
	for _, b := range bats {
		if b.Percent < 0 {
			continue
		}
		if b.Name != "" && strings.EqualFold(strings.TrimSpace(b.Name), name) {
			return b.Percent, true
		}
	}
	return -1, false
}

// padBatteryText is the battery as the panel writes it: "80%", "wired", or
// nothing when no source knows.
func padBatteryText(p padStatus) string {
	if p.Wired {
		return "wired"
	}
	if p.Battery >= 0 {
		return strconv.Itoa(p.Battery) + "%"
	}
	return ""
}

// padKernelSignal finds the Bluetooth link reading for a pad by name. Only a
// negative RSSI is a measurement; 0 means BlueZ had none.
func padKernelSignal(name string, sigs []btPadSignal) (int, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, false
	}
	for _, s := range sigs {
		if s.RSSI >= 0 {
			continue
		}
		if s.Name != "" && strings.EqualFold(strings.TrimSpace(s.Name), name) {
			return s.RSSI, true
		}
	}
	return 0, false
}

// padSignalBars maps a controller link's RSSI (dBm) onto four bars: 4 above
// -55 dBm, 3 down to -67, 2 down to -78, otherwise 1.
func padSignalBars(rssi int) int {
	switch {
	case rssi >= 0:
		return 0
	case rssi >= -55:
		return 4
	case rssi >= -67:
		return 3
	case rssi >= -78:
		return 2
	}
	return 1
}

// padSignalText is the signal as the panel writes it: "3/4 bars", "" when
// there is no Bluetooth reading.
func padSignalText(p padStatus) string {
	if p.Signal >= 0 {
		return ""
	}
	return strconv.Itoa(padSignalBars(p.Signal)) + "/4 bars"
}

// padStatusLine is the whole list on one line, which is what the panel's row
// has room for: "P1 Wireless Controller 80% 3/4 bars · P2 8BitDo Pro 2 wired".
func padStatusLine(rows []padStatus) string {
	parts := make([]string, 0, len(rows))
	for _, p := range rows {
		part := strings.TrimSpace(p.Name)
		if part == "" {
			part = "Controller"
		}
		if p.Player >= 0 {
			part = fmt.Sprintf("P%d %s", p.Player+1, part)
		}
		if b := padBatteryText(p); b != "" {
			part += " " + b
		}
		if s := padSignalText(p); s != "" {
			part += " " + s
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, " · ")
}
