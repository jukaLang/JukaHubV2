package main

// bootlogo_anim_speed.go — Boot logo animation speed (ROADMAP_LOG.md).
//
// Lets the user pick how fast the boot logo animation plays.

import (
	"fmt"
	"strings"
)

// bootLogoAnimSpeed is one of slow/normal/fast.
type bootLogoAnimSpeed string

const (
	bootLogoAnimSlow   bootLogoAnimSpeed = "slow"
	bootLogoAnimNormal bootLogoAnimSpeed = "normal"
	bootLogoAnimFast   bootLogoAnimSpeed = "fast"
)

// bootLogoAnimSpeedKey stores the choice.
const bootLogoAnimSpeedKey = "boot_logo_anim_speed"

// bootLogoAnimSpeeds lists the choices in order.
var bootLogoAnimSpeeds = []bootLogoAnimSpeed{bootLogoAnimSlow, bootLogoAnimNormal, bootLogoAnimFast}

// normaliseBootLogoAnimSpeed returns a valid speed.
func normaliseBootLogoAnimSpeed(s string) bootLogoAnimSpeed {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case string(bootLogoAnimSlow):
		return bootLogoAnimSlow
	case string(bootLogoAnimFast):
		return bootLogoAnimFast
	}
	return bootLogoAnimNormal
}

// bootLogoAnimSpeedMultiplier returns the playback multiplier.
func bootLogoAnimSpeedMultiplier(s bootLogoAnimSpeed) float64 {
	switch s {
	case bootLogoAnimSlow:
		return 0.5
	case bootLogoAnimFast:
		return 2.0
	}
	return 1.0
}

// bootLogoAnimSpeedFromConfig reads the choice.
func bootLogoAnimSpeedFromConfig(config *Config) bootLogoAnimSpeed {
	if config == nil || config.Variables.Custom == nil {
		return bootLogoAnimNormal
	}
	if v, ok := config.Variables.Custom[bootLogoAnimSpeedKey]; ok {
		if s, ok := v.(string); ok {
			return normaliseBootLogoAnimSpeed(s)
		}
	}
	return bootLogoAnimNormal
}

// bootLogoAnimSpeedLabel is the display label.
func bootLogoAnimSpeedLabel(s bootLogoAnimSpeed) string {
	switch s {
	case bootLogoAnimSlow:
		return "Slow"
	case bootLogoAnimFast:
		return "Fast"
	}
	return "Normal"
}

// bootLogoAnimSpeedCycle moves to the next choice.
func bootLogoAnimSpeedCycle(cur bootLogoAnimSpeed) bootLogoAnimSpeed {
	for i, s := range bootLogoAnimSpeeds {
		if s == cur {
			return bootLogoAnimSpeeds[(i+1)%len(bootLogoAnimSpeeds)]
		}
	}
	return bootLogoAnimNormal
}

// bootLogoAnimSpeedToast returns a toast message.
func bootLogoAnimSpeedToast(s bootLogoAnimSpeed) string {
	return fmt.Sprintf("Boot logo animation: %s", bootLogoAnimSpeedLabel(s))
}