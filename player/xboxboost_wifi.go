package main

// xboxboost_wifi.go — a boosted stream's radios: Wi-Fi power saving off for
// the length of the stream, on again after it. Linux's iw, else iwconfig, on
// every wireless interface found under /sys/class/net — but with the
// interfaces folder, the tool lookup and the command run behind seams, so the
// whole category can be driven by a fake filesystem and a fake command runner
// without touching the machine's radios (xboxboost_background_test.go).
//
// The two ways this does nothing both say so: no wireless interface (and
// where it looked), or a radio whose power saving is already off. A category
// that quietly switches nothing is what used to make a boost that found no
// interface look like one that had switched it off.

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// xboxBoostCmdTimeout bounds one iw / iwconfig run.
const xboxBoostCmdTimeout = 3 * time.Second

var (
	// xboxBoostNetRoot is where the wireless interfaces are listed: one
	// directory per interface, with a "wireless" entry in the ones that are
	// wireless.
	xboxBoostNetRoot = "/sys/class/net"
	// xboxBoostLookPath finds iw or iwconfig.
	xboxBoostLookPath = exec.LookPath
	// xboxBoostRunCmd runs one radio command with a time limit and returns
	// its combined output.
	xboxBoostRunCmd = func(name string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), xboxBoostCmdTimeout)
		defer cancel()
		out, err := hiddenCommandContext(ctx, name, args...).CombinedOutput()
		return string(out), err
	}
)

// xboxBoostIface reports a network interface name safe to hand to iw.
func xboxBoostIface(name string) bool {
	if name == "" || len(name) > 15 || strings.HasPrefix(name, "-") {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}

// xboxBoostWiFiOff switches power saving off on every wireless interface that
// has it on — iw where the firmware has it, else iwconfig — and returns what
// it switched ("iw:wlan0", "iwconfig:wlan0") for xboxBoostWiFiOn, plus what
// it did not switch and why ("" when every wireless interface was switched
// off).
func xboxBoostWiFiOff() ([]string, string) {
	matches, _ := filepath.Glob(filepath.Join(xboxBoostNetRoot, "*", "wireless"))
	if len(matches) == 0 {
		return nil, "no wireless interface to unpause (looked in " + xboxBoostNetRoot + ")"
	}
	iw, _ := xboxBoostLookPath("iw")
	iwconfig, _ := xboxBoostLookPath("iwconfig")
	var done, notes []string
	for _, m := range matches {
		name := filepath.Base(filepath.Dir(m))
		if !xboxBoostIface(name) {
			notes = append(notes, "wireless interface "+name+" not usable as a name")
			continue
		}
		switch {
		case iw != "":
			out, err := xboxBoostRunCmd(iw, "dev", name, "get", "power_save")
			if err != nil {
				notes = append(notes, "Wi-Fi power saving on "+name+" not readable by iw ("+err.Error()+")")
				continue
			}
			if !strings.Contains(strings.ToLower(out), "save: on") {
				notes = append(notes, "Wi-Fi power saving already off on "+name)
				continue
			}
			if _, err := xboxBoostRunCmd(iw, "dev", name, "set", "power_save", "off"); err != nil {
				notes = append(notes, "Wi-Fi power saving on "+name+" not switched off ("+err.Error()+")")
				continue
			}
			done = append(done, "iw:"+name)
		case iwconfig != "":
			out, err := xboxBoostRunCmd(iwconfig, name)
			if err != nil {
				notes = append(notes, "Wi-Fi power saving on "+name+" not readable by iwconfig ("+err.Error()+")")
				continue
			}
			if !strings.Contains(out, "Management:on") {
				notes = append(notes, "Wi-Fi power saving already off on "+name)
				continue
			}
			if _, err := xboxBoostRunCmd(iwconfig, name, "power", "off"); err != nil {
				notes = append(notes, "Wi-Fi power saving on "+name+" not switched off ("+err.Error()+")")
				continue
			}
			done = append(done, "iwconfig:"+name)
		default:
			return nil, "no iw or iwconfig to switch Wi-Fi power saving off (looked for both on PATH)"
		}
	}
	return done, strings.Join(notes, "; ")
}

// xboxBoostWiFiOn puts power saving back on the radios xboxBoostWiFiOff
// switched. Entries come back from the crash marker too, so each is checked.
func xboxBoostWiFiOn(radios []string) {
	for _, r := range radios {
		tool, name, ok := strings.Cut(r, ":")
		if !ok || !xboxBoostIface(name) {
			continue
		}
		var err error
		switch tool {
		case "iw":
			_, err = xboxBoostRunCmd("iw", "dev", name, "set", "power_save", "on")
		case "iwconfig":
			_, err = xboxBoostRunCmd("iwconfig", name, "power", "on")
		default:
			continue
		}
		if err != nil {
			logInfo("xbox", "Wi-Fi %s: power saving not put back (%v)", name, err)
		}
	}
}
