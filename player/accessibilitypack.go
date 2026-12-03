package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// A11yPackSettings holds accessibility preferences.
type A11yPackSettings struct {
	OneHanded       bool `json:"oneHanded"`
	HighContrast    bool `json:"highContrast"`
	LargeHitTargets bool `json:"largeHitTargets"`
	ScreenReader    bool `json:"screenReader"`
	TextScale       int  `json:"textScale"` // percent
}

var a11yPack = A11yPackSettings{TextScale: 100}
var a11yPackPath string

func a11yPackInit() {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return
	}
	a11yPackPath = filepath.Join(dir, "a11y-pack.json")
	if data, err := os.ReadFile(a11yPackPath); err == nil {
		_ = json.Unmarshal(data, &a11yPack)
	}
}

func a11yPackSave() {
	if a11yPackPath == "" {
		return
	}
	data, err := json.MarshalIndent(a11yPack, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(a11yPackPath, data, 0o644)
}

func a11yHitScale() int32 {
	if a11yPack.LargeHitTargets {
		return 2
	}
	return 1
}

// a11yPackSyncFromSettings mirrors the existing Accessibility settings into
// the feature screen's fields. Those settings are the source of truth; the
// pack is the one-screen shortcut over them.
func a11yPackSyncFromSettings() {
	a11yPack.OneHanded = a11y.oneHanded
	a11yPack.HighContrast = a11y.highContrast
	a11yPack.ScreenReader = narrOn.Load()
	a11yPack.TextScale = int(a11y.fontScale*100 + 0.5)
	if a11yPack.TextScale < 85 {
		a11yPack.TextScale = 85
	}
	if a11yPack.TextScale > 145 {
		a11yPack.TextScale = 145
	}
}

// touchTargetMinimum is the tap target floor. Large hit targets raises it so a
// finger does not need the compact drawn pill's exact pixels.
func touchTargetMinimum() int32 {
	if a11yPack.LargeHitTargets {
		return 56
	}
	return minTouchTarget
}
