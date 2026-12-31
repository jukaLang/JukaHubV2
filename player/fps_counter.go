package main

// fps_counter.go — Show FPS counter (ROADMAP_LOG.md).
//
// Toggle an FPS counter overlay.

import (
	"fmt"
)

// fpsCounterKey stores the toggle.
const fpsCounterKey = "fps_counter_enabled"

// fpsCounterEnabled reads the toggle.
func fpsCounterEnabled(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return false
	}
	if v, ok := config.Variables.Custom[fpsCounterKey]; ok {
		switch t := v.(type) {
		case bool:
			return t
		case float64:
			return t != 0
		}
	}
	return false
}

// fpsCounterSet stores the toggle.
func fpsCounterSet(config *Config, on bool) {
	if config == nil {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[fpsCounterKey] = on
}

// fpsCounterLabel returns a display label.
func fpsCounterLabel(on bool) string {
	if on {
		return "FPS counter: on"
	}
	return "FPS counter: off"
}

// fpsCounterFormat formats the FPS value.
func fpsCounterFormat(fps float64) string {
	return fmt.Sprintf("%.0f FPS", fps)
}

// fpsCounterRow is the Settings row for the FPS counter.
func fpsCounterRow() setRow {
	return setRow{
		ID: "fpsCounter", Label: "FPS counter", Kind: setKindToggle,
		Detail: setStatic("Show an FPS counter overlay"),
		Get:    func(c *Config) bool { return fpsCounterEnabled(c) },
		Set: func(c *Config, on bool) {
			fpsCounterSet(c, on)
			setStoreBool(c, fpsCounterKey, on)
			setToast(fpsCounterLabel(on))
		},
	}
}

// applyFPSCounter toasts the FPS counter state on launch.
func applyFPSCounter(game libraryGame) {
	if appConfig == nil {
		return
	}
	ShowToast(fpsCounterLabel(fpsCounterEnabled(appConfig)), ToastKindInfo)
}

func init() {
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		applyFPSCounter(game)
	})
}