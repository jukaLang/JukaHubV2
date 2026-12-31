package main

// pad_battery_alert.go — low controller battery alert (ROADMAP_LOG.md, ZyperOS).
//
// Settings → Controls → "Controller battery alert" picks Off or the level at
// which a connected wireless controller warns: 10%, 15%, 20% or 30% (default
// 15%, the level the old fixed warning used). The battery is read with the
// badge refresh (padbadge.go, once a minute) so there is no extra sysfs work
// on the render path.
//
// A pad warns once per low episode, by MAC when the kernel gives one and by
// name otherwise. Charging or climbing at least three points above the chosen
// level re-arms it; unplugging or leaving the pad disconnected also re-arms it
// on the next connection. The toast is posted to the main loop with tbxPost,
// because the refresh runs on the background Bluetooth loop.

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	padBatteryAlertKey   = "padBatteryAlert"
	padBatteryAlertDef   = 15
	padBatteryAlertRearm = 3
)

// padBatteryAlertLevel is the configured percentage to alert at, 0 for Off.
// It is published from config on the main thread and read by the background
// battery refresh.
var padBatteryAlertLevel atomic.Int32

// padBatteryAlertLoaded says the published copy has been filled at least once.
var padBatteryAlertLoaded atomic.Bool

// padBatteryAlertState remembers the pads already warned in this low episode.
var padBatteryAlertState struct {
	mu     sync.Mutex
	warned map[string]bool
}

// padBatteryAlertParse turns a stored value into a percentage, 0 for Off, or
// the default for a missing or unreadable value. Pure.
func padBatteryAlertParse(raw string) int {
	raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if raw == "" {
		return padBatteryAlertDef
	}
	if strings.EqualFold(raw, "off") || raw == "0" {
		return 0
	}
	n := 0
	for _, r := range raw {
		if r < '0' || r > '9' {
			return padBatteryAlertDef
		}
		n = n*10 + int(r-'0')
		if n > 100 {
			return padBatteryAlertDef
		}
	}
	if n <= 0 {
		return padBatteryAlertDef
	}
	return n
}

// padBatteryAlertFromConfig reads the setting from config. Main thread.
func padBatteryAlertFromConfig(c *Config) int {
	if c == nil || c.Variables.Custom == nil {
		return padBatteryAlertDef
	}
	raw, ok := customString(c.Variables.Custom, padBatteryAlertKey)
	if !ok {
		return padBatteryAlertDef
	}
	return padBatteryAlertParse(raw)
}

// padBatteryAlertPublish hands the setting to the background refresh. Main
// thread (Settings Choose, a tick, or startup wiring).
func padBatteryAlertPublish(c *Config) int {
	level := padBatteryAlertFromConfig(c)
	padBatteryAlertLevel.Store(int32(level))
	padBatteryAlertLoaded.Store(true)
	return level
}

// padBatteryAlertCurrent is the level the background refresh uses. Any
// goroutine; the first call before main publishes it reads the loaded config.
func padBatteryAlertCurrent() int {
	if !padBatteryAlertLoaded.Load() {
		padBatteryAlertPublish(appConfig)
	}
	return int(padBatteryAlertLevel.Load())
}

// padBatteryAlertLabel is a level's text: "Off" or "15%".
func padBatteryAlertLabel(level int) string {
	if level <= 0 {
		return "Off"
	}
	return fmt.Sprintf("%d%%", level)
}

// padBatteryAlertSettingsRow is Settings → Controls → "Controller battery
// alert".
func padBatteryAlertSettingsRow() setRow {
	stops := []int{0, 10, 15, 20, 30}
	options := func(*Config) []setOption {
		out := make([]setOption, 0, len(stops))
		for _, n := range stops {
			note := ""
			if n == 0 {
				note = "No controller battery warnings"
			}
			out = append(out, setOption{Value: padBatteryAlertLabel(n), Label: padBatteryAlertLabel(n), Note: note})
		}
		return out
	}
	return setRow{
		ID:      padBatteryAlertKey,
		Label:   "Controller battery alert",
		Kind:    setKindChoice,
		Clamp:   true,
		Visible: func(*Config) bool { return btDevicesAvailable() },
		Options: options,
		Detail: func(c *Config) string {
			level := padBatteryAlertFromConfig(c)
			if level <= 0 {
				return "Off: connected controllers do not show a low battery warning"
			}
			return fmt.Sprintf("Warns once when a connected controller's battery is at %d%% or lower", level)
		},
		Current: func(c *Config) int {
			level := padBatteryAlertFromConfig(c)
			for i, n := range stops {
				if n == level {
					return i
				}
			}
			return 2
		},
		Choose: func(c *Config, value string) {
			if c == nil {
				return
			}
			level := padBatteryAlertParse(value)
			setStoreString(c, padBatteryAlertKey, padBatteryAlertLabel(level))
			padBatteryAlertPublish(c)
			setToast("Controller battery alert: " + padBatteryAlertLabel(level))
		},
	}
}

// padBatteryAlertScan checks one battery snapshot and queues a warning for a
// pad that just fell to or below the chosen level. Safe on the background
// refresh goroutine.
func padBatteryAlertScan(bats []btPadBattery) {
	level := padBatteryAlertCurrent()
	st := &padBatteryAlertState
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.warned == nil {
		st.warned = map[string]bool{}
	}
	seen := make(map[string]bool, len(bats))
	for _, b := range bats {
		key := strings.TrimSpace(b.MAC)
		if key == "" {
			key = strings.TrimSpace(b.Name)
		}
		if key == "" || b.Percent < 0 {
			continue
		}
		key = strings.ToLower(key)
		seen[key] = true
		if level <= 0 {
			delete(st.warned, key)
			continue
		}
		low := b.Percent <= level && !b.Charging
		warned := st.warned[key]
		switch {
		case low && !warned:
			st.warned[key] = true
			name := strings.TrimSpace(b.Name)
			if name == "" {
				name = "A controller"
			}
			msg := fmt.Sprintf("%s battery is low (%d%%) — charge it soon", name, b.Percent)
			logInfo("bluetooth", "controller battery alert: %s at %d%%", name, b.Percent)
			tbxPost(func() { ShowToast(msg, ToastKindWarning) })
		case warned && (b.Charging || b.Percent >= level+padBatteryAlertRearm):
			delete(st.warned, key)
		}
	}
	for key := range st.warned {
		if !seen[key] {
			delete(st.warned, key)
		}
	}
}

// padBatteryAlertCheck reads the kernel's controller batteries and runs one
// scan. The battery refresh in padbadge.go calls this once a minute; tests or
// other callers can use it directly.
func padBatteryAlertCheck() {
	padBatteryAlertScan(btPadBatteries())
}
