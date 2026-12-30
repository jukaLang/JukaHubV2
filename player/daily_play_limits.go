package main

// daily_play_limits.go — Daily play time limits (ROADMAP_LOG.md).
//
// Lets the user set a daily play time limit with a toast warning before it
// is reached.

import (
	"fmt"
)

// dailyPlayLimitKey stores the limit in minutes (0 = off).
const dailyPlayLimitKey = "daily_play_limit_minutes"

// dailyPlayLimitMinutes reads the configured limit.
func dailyPlayLimitMinutes(config *Config) int {
	if config == nil || config.Variables.Custom == nil {
		return 0
	}
	if v, ok := config.Variables.Custom[dailyPlayLimitKey]; ok {
		switch t := v.(type) {
		case float64:
			return int(t)
		case int:
			return t
		}
	}
	return 0
}

// dailyPlayLimitEnabled reports whether a limit is set.
func dailyPlayLimitEnabled(config *Config) bool {
	return dailyPlayLimitMinutes(config) > 0
}

// dailyPlayLimitRemaining computes minutes left given played seconds.
func dailyPlayLimitRemaining(limitMinutes int, playedSeconds int64) int {
	if limitMinutes <= 0 {
		return 0
	}
	played := int(playedSeconds / 60)
	left := limitMinutes - played
	if left < 0 {
		left = 0
	}
	return left
}

// dailyPlayLimitWarning reports whether a warning should show (5 min left).
func dailyPlayLimitWarning(limitMinutes int, playedSeconds int64) bool {
	if limitMinutes <= 0 {
		return false
	}
	left := dailyPlayLimitRemaining(limitMinutes, playedSeconds)
	return left > 0 && left <= 5
}

// dailyPlayLimitExceeded reports whether the limit is reached.
func dailyPlayLimitExceeded(limitMinutes int, playedSeconds int64) bool {
	if limitMinutes <= 0 {
		return false
	}
	return playedSeconds >= int64(limitMinutes)*60
}

// dailyPlayLimitToast returns a toast message.
func dailyPlayLimitToast(minutes int) string {
	if minutes <= 0 {
		return "Daily play limit: off"
	}
	return fmt.Sprintf("Daily play limit: %d min", minutes)
}

// dailyPlayLimitWarningToast returns a warning toast.
func dailyPlayLimitWarningToast(left int) string {
	return fmt.Sprintf("Daily play limit: %d min left", left)
}
