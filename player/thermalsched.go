package main

import (
	"os"
	"strconv"
	"strings"
)

// thermalSchedState tracks whether background work is paused.
var thermalSchedPaused bool

func thermalTempC() float64 {
	data, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp")
	if err != nil {
		return -1
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(data)), 64)
	if err != nil {
		return -1
	}
	return v / 1000.0
}

// thermalTempText is the reading as the page shows it; thermalTempC answers -1
// when there is no sensor to read.
func thermalTempText(c float64) string {
	if c < 0 {
		return "Not available"
	}
	return strconv.FormatFloat(c, 'f', 1, 64) + " °C"
}

// thermalSchedDecide is the pure gate: pause background work when the
// temperature is above 80 C or the battery is below 15% and not charging.
// Charging is deliberately checked here, so a handheld on a cable keeps its
// background work even at a low percentage.
func thermalSchedDecide(temp float64, pct int, charging bool) bool {
	hot := temp >= 0 && temp > 80
	lowBat := pct >= 0 && pct < 15 && !charging
	return hot || lowBat
}

func thermalSchedTick(config *Config) {
	temp := thermalTempC()
	pct := getBatteryPercent()
	if thermalSchedDecide(temp, pct, getBatteryCharging()) {
		if !thermalSchedPaused {
			thermalSchedPaused = true
			logInfo("thermal", "pausing background work (temp=%.1f, battery=%d%%, charging=%v)", temp, pct, getBatteryCharging())
		}
	} else {
		if thermalSchedPaused {
			thermalSchedPaused = false
			logInfo("thermal", "resuming background work")
		}
	}
}

func thermalSchedShouldRun() bool {
	return !thermalSchedPaused
}
