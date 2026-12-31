package main

// uiprofile.go — per-device UI canvas selection.
//
// The shipped design is authored at 1280x720. The Smart Pro and Smart Pro S
// are 16:9, so that canvas maps 1:1. The Brick, Brick Pro and Hammer are 4:3
// (1024x768); rendering the 16:9 canvas there either letterboxes the UI into a
// short strip or, when a config declares 1024x768 without scaling, clips
// elements authored past x=1024.
//
// For the 4:3 devices JukaHub draws into the panel's own 1024x768 canvas.
// Scene geometry is mapped into it once at load (x by 0.8, y by 1.0667), so
// the 16:9 design fills the 4:3 screen without clipping or a letterbox. Text
// is scaled by the same 0.8 and rasterised at that size: every glyph lands on
// a panel pixel, with no resample between the canvas and the screen.
//
// The canvas used to be 960x720, which SDL then upscaled 1.0667x to the
// panel. That put every UI pixel between two panel pixels: horizontal and
// vertical strokes stepped, and small labels read as pixelated. The effective
// layout and type size are the same at 1024x768 (0.8 of the design maps to
// 0.8 of the panel), so nothing moves; the picture is simply sharp.

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	uiCanvasWideWidth   int32 = 1280
	uiCanvasWideHeight  int32 = 720
	uiCanvasCompactW    int32 = 1024
	uiCanvasCompactH    int32 = 768
	uiNativeBrickWidth  int32 = 1024
	uiNativeBrickHeight int32 = 768
)

// deviceScreenProfile describes a supported panel and the logical canvas the
// UI is drawn into. ok is false for development/unknown devices, which keep
// whatever canvas the config declares.
type deviceScreenProfile struct {
	NativeW int32
	NativeH int32
	CanvasW int32
	CanvasH int32
	Compact bool // 4:3 compact canvas
}

func deviceScreenProfileFor(device DeviceModel) (deviceScreenProfile, bool) {
	switch device {
	case DeviceTrimuiSmartPro, DeviceTrimuiSmartProS:
		return deviceScreenProfile{
			NativeW: uiCanvasWideWidth, NativeH: uiCanvasWideHeight,
			CanvasW: uiCanvasWideWidth, CanvasH: uiCanvasWideHeight,
		}, true
	case DeviceTrimuiBrick, DeviceTrimuiBrickPro, DeviceTrimuiHammer:
		return deviceScreenProfile{
			NativeW: uiNativeBrickWidth, NativeH: uiNativeBrickHeight,
			CanvasW: uiCanvasCompactW, CanvasH: uiCanvasCompactH,
			Compact: true,
		}, true
	default:
		return deviceScreenProfile{}, false
	}
}

// applyDeviceUIProfile applies the detected device's canvas. It is a no-op on
// development builds and unknown hardware. A 4:3 model whose screen is 16:9
// at start (a TV on the Brick Pro's USB-C port) gets the wide canvas instead
// (tvmode.go); that choice is made once, so a hot reload keeps it.
func applyDeviceUIProfile(config *Config) bool {
	device := DetectDevice()
	if profile, label, ok := tvModeStartProfile(config, device); ok {
		return applyScreenProfile(config, profile, label)
	}
	if applyPanelShapeProfile(config, device) {
		return true
	}
	return applyUIProfileForDevice(config, device)
}

// applyPanelShapeProfile reconciles the model's canvas with the shape of the
// display SDL actually draws on. A canvas whose aspect differs from the panel
// is letterboxed: black bars above and below, or on the left and right. The
// model can name the wrong family (a shared launcher image, JUKAHUB_DEVICE_MODEL)
// while the display cannot lie about its own size, so the panel's family wins
// here. TV mode Off on a model with a video output deliberately keeps its 4:3
// canvas on a 16:9 screen (tvmode.go), and is left alone.
func applyPanelShapeProfile(config *Config, device DeviceModel) bool {
	modelProfile, ok := deviceScreenProfileFor(device)
	if !ok || config == nil {
		return false
	}
	// The framebuffer's own mode is the hardware answer; SDL's display mode
	// is the fallback where there is no fbdev node (KMSDRM on the Smart Pro S).
	panelW, panelH := readPanelSize()
	if panelW <= 0 || panelH <= 0 {
		if mode, err := sdl.GetCurrentDisplayMode(0); err == nil {
			panelW, panelH = mode.W, mode.H
		}
	}
	if panelW <= 0 || panelH <= 0 {
		return false
	}
	if modelProfile.Compact && deviceHardware(device).VideoOut != "" && tvModeSetting(config) == tvModeOff {
		return false
	}
	profile, ok := profileForPanelShape(modelProfile, panelW, panelH)
	if !ok {
		return false
	}
	label := fmt.Sprintf("display %dx%d does not match %s", panelW, panelH, deviceDisplayName(device))
	return applyScreenProfile(config, profile, label)
}

// profileForPanelShape returns the canvas profile for the display's own shape
// when it contradicts the model's profile: a 4:3 panel gets the compact canvas
// and a 16:9 panel the wide one. It is false when both already agree.
func profileForPanelShape(modelProfile deviceScreenProfile, panelW, panelH int32) (deviceScreenProfile, bool) {
	if modelProfile.Compact {
		if !panelIsSixteenNine(panelW, panelH) {
			return deviceScreenProfile{}, false
		}
		return deviceScreenProfile{
			NativeW: panelW, NativeH: panelH,
			CanvasW: uiCanvasWideWidth, CanvasH: uiCanvasWideHeight,
		}, true
	}
	if !panelIsFourThree(panelW, panelH) {
		return deviceScreenProfile{}, false
	}
	return deviceScreenProfile{
		NativeW: panelW, NativeH: panelH,
		CanvasW: uiCanvasCompactW, CanvasH: uiCanvasCompactH,
		Compact: true,
	}, true
}

// applyUIProfileForDevice is the testable core of applyDeviceUIProfile.
func applyUIProfileForDevice(config *Config, device DeviceModel) bool {
	profile, ok := deviceScreenProfileFor(device)
	if !ok {
		return false
	}
	return applyScreenProfile(config, profile, deviceDisplayName(device))
}

// applyPanelCanvas gives a 4:3 panel the compact canvas when the device could
// not be named. The panel is the one fact a launcher always has: drawing the
// 16:9 design into it letterboxes the whole UI into a strip with bars above and
// below, which is what a Brick whose hostname and device tree name no TrimUI
// model did. Only the shipped 16:9 design is remapped — a canvas that is
// already 4:3 or narrower is left exactly as authored.
func applyPanelCanvas(config *Config, panelW, panelH int32) bool {
	if config == nil {
		return false
	}
	// A 16:9 panel (Smart Pro / Smart Pro S, or a TV on a Brick Pro's
	// USB-C port) gets the wide canvas instead of staying on a saved compact
	// one: otherwise the UI is letterboxed with black bars on the sides.
	if panelIsSixteenNine(panelW, panelH) {
		profile, ok := deviceScreenProfileFor(DeviceTrimuiSmartPro)
		if !ok {
			return false
		}
		return applyScreenProfile(config, profile,
			fmt.Sprintf("panel %dx%d (16:9, device not identified)", panelW, panelH))
	}
	if !panelIsFourThree(panelW, panelH) {
		return false
	}
	if designW, designH := canvasDimensionsOf(config); designW > 0 && designH > 0 {
		if float64(designW)/float64(designH) <= 4.0/3.0+0.01 {
			return false
		}
	}
	profile, ok := deviceScreenProfileFor(DeviceTrimuiBrick)
	if !ok {
		return false
	}
	return applyScreenProfile(config, profile,
		fmt.Sprintf("panel %dx%d (device not identified)", panelW, panelH))
}

// panelIsFourThree reports whether a panel is 4:3 within 1% of rounding, which
// is the aspect the shipped 16:9 design cannot fill without letterboxing. An
// unknown size is not 4:3: a zero would otherwise match every comparison.
func panelIsFourThree(w, h int32) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	diff := float64(w)/float64(h) - 4.0/3.0
	return diff > -0.0134 && diff < 0.0134
}

// panelIsSixteenNine reports whether a panel is 16:9 within 1% of rounding.
func panelIsSixteenNine(w, h int32) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	diff := float64(w)/float64(h) - 16.0/9.0
	return diff > -0.018 && diff < 0.018
}

// canvasDimensionsOf is the design size the config declares, falling back to
// the built-in 1280x720 the shipped configs are authored at.
func canvasDimensionsOf(config *Config) (int32, int32) {
	designW, designH := canvasDimension(config.Width), canvasDimension(config.Height)
	if designW <= 0 {
		designW = canvasDimension(config.Variables.ScreenWidth)
	}
	if designH <= 0 {
		designH = canvasDimension(config.Variables.ScreenHeight)
	}
	if designW <= 0 {
		designW = uiCanvasWideWidth
	}
	if designH <= 0 {
		designH = uiCanvasWideHeight
	}
	return designW, designH
}

// applyScreenProfile squeezes the authored geometry into one profile's canvas
// and records which panel it chose. label names the device in the log line.
func applyScreenProfile(config *Config, profile deviceScreenProfile, label string) bool {
	if config == nil {
		return false
	}

	designW, designH := canvasDimension(config.Width), canvasDimension(config.Height)
	if designW <= 0 {
		designW = canvasDimension(config.Variables.ScreenWidth)
	}
	if designH <= 0 {
		designH = canvasDimension(config.Variables.ScreenHeight)
	}
	if designW <= 0 {
		designW = uiCanvasWideWidth
	}
	if designH <= 0 {
		designH = uiCanvasWideHeight
	}

	if designW != profile.CanvasW || designH != profile.CanvasH {
		scaleSceneGeometry(config, designW, designH, profile.CanvasW, profile.CanvasH)
	}
	config.Width = int(profile.CanvasW)
	config.Height = int(profile.CanvasH)
	config.Variables.ScreenWidth = int(profile.CanvasW)
	config.Variables.ScreenHeight = int(profile.CanvasH)
	setConfigDimension(config, "screenWidth", int(profile.CanvasW))
	setConfigDimension(config, "screenHeight", int(profile.CanvasH))

	mode := "wide"
	if profile.Compact {
		mode = "compact"
	}
	logDebug("ui", "%s: %dx%d panel, %s canvas %dx%d",
		label, profile.NativeW, profile.NativeH,
		mode, profile.CanvasW, profile.CanvasH)
	return true
}

// maxCanvasDimension bounds a canvas dimension read from the config. The
// renderer works in int32, so a larger JSON number would wrap negative — and a
// negative design size is what scaleSceneGeometry then refuses to use at all.
const maxCanvasDimension = 8192

// canvasDimension converts a config-declared dimension to the int32 the
// renderer uses. Values that are absent, negative or absurd return 0 so the
// caller falls back to the built-in canvas instead of drawing into a wrapped
// (and therefore negative) coordinate space.
func canvasDimension(v int) int32 {
	if v <= 0 || v > maxCanvasDimension {
		return 0
	}
	return int32(v)
}

// scaleSceneGeometry maps the authored scene coordinates into the target
// canvas. On the Brick family that is 1024x768: x and widths shrink by 20% so
// nothing runs off the 4:3 panel, and y and heights grow by 6.7% so the design
// fills the panel's extra height. That is the same mapping the old 960x720
// canvas got after SDL upscaled it, but performed before rasterisation.
func scaleSceneGeometry(config *Config, designW, designH, targetW, targetH int32) {
	if config == nil || designW <= 0 || designH <= 0 || targetW <= 0 || targetH <= 0 {
		return
	}
	sx := float64(targetW) / float64(designW)
	sy := float64(targetH) / float64(designH)
	scale := func(v int32, factor float64) int32 {
		return int32(math.Round(float64(v) * factor))
	}
	scaleSize := func(raw StringOrInt, factor float64) StringOrInt {
		text := strings.TrimSpace(string(raw))
		if text == "" {
			return raw
		}
		v, ok := parsePosInt(text)
		if !ok || v == 0 {
			return raw
		}
		n := int32(math.Round(float64(v) * factor))
		if n < 1 {
			n = 1
		}
		return StringOrInt(strconv.Itoa(int(n)))
	}
	for si := range config.Scenes {
		for ei := range config.Scenes[si].Elements {
			e := &config.Scenes[si].Elements[ei]
			e.X = scale(e.X, sx)
			e.Y = scale(e.Y, sy)
			e.Width = scaleSize(e.Width, sx)
			e.Height = scaleSize(e.Height, sy)
		}
	}
}

// uiTextScaleFactor returns how far logical font sizes shrink when the
// authored 1280-wide design is mapped into a narrower canvas. The compact
// panel loses a fifth of the design width (1024 of 1280), so text has to give
// the same 20% or every row of labels overflows: at the 1280 type scale a
// 1024-wide panel truncates "Play Link" to "Play …" and clips the whole
// right end of the controller hint bar. Wide canvases are unscaled.
func uiTextScaleFactor() float64 {
	if screenWidth <= 0 || screenWidth >= uiCanvasWideWidth {
		return 1
	}
	scale := float64(screenWidth) / float64(uiCanvasWideWidth)
	if scale < 0.6 {
		scale = 0.6
	}
	return scale
}

// uiScaleFontSize applies uiTextScaleFactor to a logical font size. The
// result never grows past the requested size and never drops below a legible
// floor, so tiny captions stay readable on the 4:3 panels.
func uiScaleFontSize(size int) int {
	if size <= 0 {
		return size
	}
	scale := uiTextScaleFactor()
	if scale >= 0.999 {
		return size
	}
	scaled := int(math.Round(float64(size) * scale))
	if scaled < 9 {
		scaled = 9
	}
	if scaled > size {
		scaled = size
	}
	return scaled
}

// setConfigDimension updates the typed screen size and every Custom spelling
// of it. syncVariableOverrides reads Custom case-insensitively, so leaving the
// authored 1280 there would let a later settings save restore the wrong canvas.
func setConfigDimension(config *Config, name string, value int) {
	if config == nil {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = make(map[string]interface{})
	}
	found := false
	for key := range config.Variables.Custom {
		if strings.EqualFold(key, name) {
			config.Variables.Custom[key] = value
			found = true
		}
	}
	if !found {
		config.Variables.Custom[name] = value
	}
}
