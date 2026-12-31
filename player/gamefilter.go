package main

// gamefilter.go — per-game colour filters. A filter is a 4x5 colour matrix of
// the kind SVG uses: each output channel is a weighted sum of R, G, B, A and
// a constant, with the alpha row left alone for every built-in preset. The
// matrix algebra is pure; config keeps one named filter per game key, and the
// CLI applies one to an image file. Nothing here changes a renderer.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const gameFilterConfigKey = "gameColorFilters"

// colorMatrix has one row per output channel (R, G, B, A) and five terms:
// input R, G, B, A and a constant, all in 0..1.
type colorMatrix [4][5]float64

func identityColorMatrix() colorMatrix {
	return colorMatrix{{1, 0, 0, 0, 0}, {0, 1, 0, 0, 0}, {0, 0, 1, 0, 0}, {0, 0, 0, 1, 0}}
}

var gameFilterPresets = map[string]colorMatrix{
	"grayscale": {
		{0.2126, 0.7152, 0.0722, 0, 0}, {0.2126, 0.7152, 0.0722, 0, 0},
		{0.2126, 0.7152, 0.0722, 0, 0}, {0, 0, 0, 1, 0},
	},
	"sepia": {
		{0.393, 0.769, 0.189, 0, 0}, {0.349, 0.686, 0.168, 0, 0},
		{0.272, 0.534, 0.131, 0, 0}, {0, 0, 0, 1, 0},
	},
	"protanopia": {
		{0.567, 0.433, 0, 0, 0}, {0.558, 0.442, 0, 0, 0},
		{0, 0.242, 0.758, 0, 0}, {0, 0, 0, 1, 0},
	},
	"deuteranopia": {
		{0.625, 0.375, 0, 0, 0}, {0.7, 0.3, 0, 0, 0},
		{0, 0.3, 0.7, 0, 0}, {0, 0, 0, 1, 0},
	},
	"tritanopia": {
		{0.95, 0.05, 0, 0, 0}, {0, 0.433, 0.567, 0, 0},
		{0, 0.475, 0.525, 0, 0}, {0, 0, 0, 1, 0},
	},
	"vivid": {
		{1.2, -0.1, -0.1, 0, 0}, {-0.1, 1.2, -0.1, 0, 0},
		{-0.1, -0.1, 1.2, 0, 0}, {0, 0, 0, 1, 0},
	},
}

// parseColorMatrix reads 20 comma- or space-separated numbers. A custom
// matrix lets a user tune a display without shipping a new build.
func parseColorMatrix(value string) (colorMatrix, error) {
	var m colorMatrix
	fields := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' })
	if len(fields) != 20 {
		return m, fmt.Errorf("a colour matrix needs 20 numbers, got %d", len(fields))
	}
	for i, field := range fields {
		v, err := strconv.ParseFloat(field, 64)
		if err != nil || v < -4 || v > 4 {
			return m, fmt.Errorf("matrix term %d (%q) is not a number in -4..4", i, field)
		}
		m[i/5][i%5] = v
	}
	return m, nil
}

// colorFilterMatrix resolves a preset name or a literal matrix. An empty
// name is the identity, so callers can apply the helper unconditionally.
func colorFilterMatrix(name string) (colorMatrix, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || name == "none" || name == "off" {
		return identityColorMatrix(), nil
	}
	if m, ok := gameFilterPresets[name]; ok {
		return m, nil
	}
	return parseColorMatrix(name)
}

func clampUnit(v float64) uint16 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 0xffff
	}
	return uint16(v*0xffff + 0.5)
}

// applyColorMatrix filters one pixel. The input alpha participates in the
// maths, so a filter cannot invent colour in a transparent pixel.
func applyColorMatrix(c color.Color, m colorMatrix) color.Color {
	r, g, b, a := c.RGBA()
	in := [4]float64{
		float64(r) / 0xffff, float64(g) / 0xffff,
		float64(b) / 0xffff, float64(a) / 0xffff,
	}
	var out color.RGBA64
	for row := 0; row < 4; row++ {
		sum := float64(0)
		for col := 0; col < 4; col++ {
			sum += m[row][col] * in[col]
		}
		sum += m[row][4]
		v := clampUnit(sum)
		switch row {
		case 0:
			out.R = v
		case 1:
			out.G = v
		case 2:
			out.B = v
		case 3:
			out.A = v
		}
	}
	return out
}

// gameFilterImage applies a filter to a decoded image and encodes it back in
// the same format (PNG or JPEG). The output is written atomically.
func gameFilterImage(srcPath, dstPath, filter string) error {
	m, err := colorFilterMatrix(filter)
	if err != nil {
		return err
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	src, _, err := image.Decode(f)
	_ = f.Close()
	if err != nil {
		return err
	}
	bounds := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			dst.Set(x-bounds.Min.X, y-bounds.Min.Y, applyColorMatrix(src.At(x, y), m))
		}
	}
	var buf bytes.Buffer
	switch strings.ToLower(filepath.Ext(dstPath)) {
	case ".jpg", ".jpeg":
		err = jpeg.Encode(&buf, dst, nil)
	default:
		err = png.Encode(&buf, dst)
	}
	if err != nil {
		return err
	}
	return AtomicWrite(dstPath, buf.Bytes(), 0o644)
}

// gameColorFilter reads one game's named filter from config. A value written
// by an older build as map[string]interface{} is accepted too.
func gameColorFilter(config *Config, gameKey string) string {
	if config == nil || gameKey == "" {
		return ""
	}
	raw, ok := config.Variables.Custom[gameFilterConfigKey]
	if !ok {
		return ""
	}
	switch filters := raw.(type) {
	case map[string]string:
		return filters[gameKey]
	case map[string]interface{}:
		if value, ok := filters[gameKey].(string); ok {
			return value
		}
	}
	return ""
}

// setGameColorFilter stores or clears a game's filter ("" or "none" clears).
func setGameColorFilter(config *Config, gameKey, filter string) {
	if config == nil || gameKey == "" {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	filters := map[string]interface{}{}
	if raw, ok := config.Variables.Custom[gameFilterConfigKey]; ok {
		if old, ok := raw.(map[string]interface{}); ok {
			for key, value := range old {
				filters[key] = value
			}
		} else if old, ok := raw.(map[string]string); ok {
			for key, value := range old {
				filters[key] = value
			}
		}
	}
	if filter == "" || filter == "none" || filter == "off" {
		delete(filters, gameKey)
	} else {
		filters[gameKey] = strings.TrimSpace(filter)
	}
	config.Variables.Custom[gameFilterConfigKey] = filters
}

// handleGameFilterCommand handles `JukaHub --game-filter <game key>` (print
// the stored filter) and `... <preset|20 numbers|none>` (store or clear one)
// without opening the UI.
func handleGameFilterCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--game-filter" {
		return false, 0
	}
	if len(args) < 2 || len(args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --game-filter <game key> [preset|20 numbers|none]")
		return true, 2
	}
	if len(args) == 2 {
		user, err := readUserConfigFile("jukauser.json")
		if err != nil && !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, "JukaHub: game filter:", err)
			return true, 1
		}
		config := &Config{}
		if user != nil {
			config.Variables.Custom = user.Variables.Custom
		}
		fmt.Println(gameColorFilter(config, args[1]))
		return true, 0
	}
	if _, err := colorFilterMatrix(args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: game filter:", err)
		return true, 1
	}
	user, err := readUserConfigFile("jukauser.json")
	if err != nil {
		if !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, "JukaHub: game filter:", err)
			return true, 1
		}
		user = &UserConfig{}
	}
	if user.Variables.Custom == nil {
		user.Variables.Custom = map[string]interface{}{}
	}
	config := &Config{Variables: Variables{Custom: user.Variables.Custom}}
	setGameColorFilter(config, args[1], args[2])
	user.Variables.Custom = config.Variables.Custom
	saveUserConfigToDir("", user)
	return true, 0
}

// handleColorFilterCommand handles
// `JukaHub --color-filter <preset|20 numbers> <input> <output>`.
func handleColorFilterCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--color-filter" {
		return false, 0
	}
	if len(args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --color-filter <preset|20 numbers> <input image> <output image>")
		return true, 2
	}
	if err := gameFilterImage(args[2], args[3], args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: colour filter:", err)
		return true, 1
	}
	return true, 0
}
