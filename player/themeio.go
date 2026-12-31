package main

// themeio.go — export the active theme to a JSON file and import one from the
// card, without touching the shipped themes in themes/.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// themeExport writes the active theme preset to path as a theme JSON file.
// It rebuilds the file from the in-memory preset, so a theme edited in
// Settings is exported as it looks now.
func themeExport(path string) error {
	name := themePresetName(appConfig)
	if name == "" {
		name = "custom"
	}
	preset := GetThemePreset(name)
	file := map[string]interface{}{
		"name":          preset.Name,
		"background":    preset.Background,
		"buttonColor":   preset.ButtonColor,
		"labelColor":    preset.LabelColor,
		"inputColor":    preset.InputColor,
		"surface":       preset.Surface,
		"surfaceAlt":    preset.SurfaceAlt,
		"surfaceRaised": preset.SurfaceRaised,
		"textPrimary":   preset.TextPrimary,
		"textSecondary": preset.TextSecondary,
		"textTertiary":  preset.TextTertiary,
		"borderSubtle":  preset.BorderSubtle,
		"borderDefault": preset.BorderDefault,
		"borderFocus":   preset.BorderFocus,
		"success":       preset.Success,
		"warning":       preset.Warning,
		"danger":        preset.Danger,
		"info":          preset.Info,
		"overlay":       preset.Overlay,
		"bloom":         preset.Bloom,
		"bloom2":        preset.Bloom2,
		"summary":       preset.Summary,
		"arrangement":   preset.Arrangement,
		"carouselStyle": preset.CarouselStyle,
		"tileRadius":    preset.TileRadius,
		"focusRing":     preset.FocusRing,
		"focusRing2":    preset.FocusRing2,
		"pattern":       preset.Pattern,
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

// themeImport reads a theme JSON file from path and registers it as a user
// theme (placed in themeDir) so it shows up in the gallery. It refuses to
// overwrite a shipped theme id.
func themeImport(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var file themeFile
	if err := json.Unmarshal(data, &file); err != nil {
		return "", fmt.Errorf("not a theme file: %w", err)
	}
	preset, err := file.toPreset()
	if err != nil {
		return "", err
	}
	id := strings.ToLower(strings.TrimSpace(file.Name))
	id = strings.ReplaceAll(id, " ", "-")
	if id == "" {
		id = "imported"
	}
	if _, exists := themePresets[id]; exists {
		// avoid clobbering shipped themes
		id = id + "-imported"
	}
	// write into themeDir so LoadThemeFiles picks it up on next scan
	dest := filepath.Join(themeDir, id+".json")
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return "", err
	}
	themePresets[id] = preset
	themePresetOrder = append(themePresetOrder, id)
	return id, nil
}