package main

// musicpeq.go — the 31-band parametric equaliser and the bit-perfect path.
//
// The bands are the ISO one-third-octave centres, so a preset written down for
// a hardware EQ (or copied from a review) maps straight onto the sliders. The
// gains become one ffmpeg filter graph, which means the equaliser costs nothing
// in Go: ffmpeg already decodes the file, so it also shapes it.
//
// Bit-perfect is the opposite switch: it throws the filter graph away (no EQ,
// no tempo change) and hands the decoded samples to the device untouched. The
// two cannot be on at once, because an equaliser by definition rewrites the
// samples.

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	musicPEQBands   = 31
	musicPEQMaxGain = 12.0 // dB either way, like the hardware EQs this mirrors
	musicPEQMinGain = -12.0
)

// musicPEQFrequencies are the ISO 1/3-octave centre frequencies, low to high.
var musicPEQFrequencies = [musicPEQBands]float64{
	20, 25, 31.5, 40, 50, 63, 80, 100, 125, 160,
	200, 250, 315, 400, 500, 630, 800, 1000, 1250, 1600,
	2000, 2500, 3150, 4000, 5000, 6300, 8000, 10000, 12500, 16000,
	20000,
}

// musicBandLabel is the short axis label: "20", "31.5", "1k", "16k".
func musicBandLabel(freq float64) string {
	if freq >= 1000 {
		v := freq / 1000
		if v == math.Trunc(v) {
			return strconv.Itoa(int(v)) + "k"
		}
		return strconv.FormatFloat(v, 'f', 1, 64) + "k"
	}
	if freq == math.Trunc(freq) {
		return strconv.Itoa(int(freq))
	}
	return strconv.FormatFloat(freq, 'f', 1, 64)
}

// musicPEQState is the live equaliser. The panel is closed on leaving the
// player, but the gains and the on/off switch are user settings.
type musicPEQState struct {
	enabled    bool
	bitPerfect bool
	gains      [musicPEQBands]float64
	preset     string
	panel      bool
	sel        int
}

var musicEQ = musicPEQState{preset: "Flat"}

// musicPEQLoaded keeps the config read once per run: every edit writes back
// immediately, so a later read would only undo an unsaved experiment.
var musicPEQLoaded bool

// musicPEQEnsureLoaded restores the saved curve the first time the player or
// the decoder needs it.
func musicPEQEnsureLoaded() {
	if musicPEQLoaded {
		return
	}
	musicPEQLoaded = true
	musicPEQLoad(appConfig)
}

// musicPEQFilterGraph renders the gains as an ffmpeg filter chain. Bands within
// 0.2 dB of flat are skipped: an untouched equaliser should cost nothing, and
// a long chain of 0 dB shelf filters is not free on a handheld CPU.
func musicPEQFilterGraph(gains [musicPEQBands]float64) string {
	parts := make([]string, 0, musicPEQBands)
	for i, g := range gains {
		if math.Abs(g) < 0.2 {
			continue
		}
		if g > musicPEQMaxGain {
			g = musicPEQMaxGain
		}
		if g < musicPEQMinGain {
			g = musicPEQMinGain
		}
		parts = append(parts, fmt.Sprintf("equalizer=f=%s:t=q:w=1:g=%.1f",
			strconv.FormatFloat(musicPEQFrequencies[i], 'f', -1, 64), g))
	}
	return strings.Join(parts, ",")
}

// musicAudioFilterChain is the whole -af argument: the equaliser first, then
// the tempo change so the EQ works on the original timing. It returns "" when
// nothing should be processed, which is exactly the bit-perfect case.
func musicAudioFilterChain(speed float64, enabled, bitPerfect bool, gains [musicPEQBands]float64) string {
	if bitPerfect {
		return ""
	}
	parts := make([]string, 0, 2)
	if enabled {
		if graph := musicPEQFilterGraph(gains); graph != "" {
			parts = append(parts, graph)
		}
	}
	if tempo := musicAtempoChain(speed); tempo != "" {
		parts = append(parts, tempo)
	}
	return strings.Join(parts, ",")
}

// musicAtempoChain is the atempo filters for a speed. One atempo takes 0.5 to
// 2 on every ffmpeg this runs with, so 1/16x is four halvings. "" at 1x. Pure.
func musicAtempoChain(speed float64) string {
	if speed <= 0 || math.Abs(speed-1) <= 0.01 {
		return ""
	}
	var parts []string
	for speed < 0.5-1e-9 && len(parts) < 8 {
		parts = append(parts, "atempo=0.5")
		speed /= 0.5
	}
	for speed > 2+1e-9 && len(parts) < 8 {
		parts = append(parts, "atempo=2")
		speed /= 2
	}
	if math.Abs(speed-1) > 0.001 {
		parts = append(parts, fmt.Sprintf("atempo=%s", strconv.FormatFloat(speed, 'f', 4, 64)))
	}
	return strings.Join(parts, ",")
}

// musicPEQCurrentChain reads the live state for the decoder: the AutoEQ
// headphone profile (musicautoeq.go), the 31-band curve, the speed, and
// Tape Mode's tape speed (musicfx.go). rate is the output rate the tape speed
// is worked out at.
func musicPEQCurrentChain(speed float64, rate int32) string {
	musicPEQEnsureLoaded()
	chain := musicAudioFilterChain(speed, musicEQ.enabled, musicEQ.bitPerfect, musicEQ.gains)
	if musicEQ.bitPerfect {
		return chain
	}
	var parts []string
	if auto := musicAutoEQChain(); auto != "" {
		parts = append(parts, auto)
	}
	if chain != "" {
		parts = append(parts, chain)
	}
	if tape := musicTapeFilter(musicFXTapeFactor(), rate); tape != "" {
		parts = append(parts, tape)
	}
	return strings.Join(parts, ",")
}

// ──────────────────────────────────────────────────────────────────────
// Presets
// ──────────────────────────────────────────────────────────────────────

// musicPEQPresetGains builds a curve from per-band rules so each preset reads
// as an intent rather than 31 magic numbers.
func musicPEQPresetGains(name string) [musicPEQBands]float64 {
	var g [musicPEQBands]float64
	// The iPod's own presets are ten-band curves: they go on the octave bands
	// (31.5 Hz … 16 kHz, every third ISO band), whose Q of 1 overlaps them into
	// one smooth curve the way a ten-band graphic EQ does.
	for _, p := range musicPEQIPodPresets {
		if strings.EqualFold(p.name, name) {
			for i, v := range p.gains {
				g[2+3*i] = v
			}
			return g
		}
	}
	for i, f := range musicPEQFrequencies {
		switch strings.ToLower(name) {
		case "bass":
			switch {
			case f <= 80:
				g[i] = 5
			case f <= 250:
				g[i] = 2
			case f >= 8000:
				g[i] = -1
			}
		case "vocal":
			if f >= 1000 && f <= 4000 {
				g[i] = 3
			}
			if f <= 63 {
				g[i] = -4
			}
		case "rock":
			switch {
			case f <= 100:
				g[i] = 5
			case f >= 200 && f <= 500:
				g[i] = -2
			case f >= 2000 && f <= 5000:
				g[i] = 3
			}
		case "night":
			// Quiet listening: lift the quiet details, tame the peaks.
			if f <= 100 {
				g[i] = -4
			}
			if f >= 1000 && f <= 6300 {
				g[i] = 2
			}
		}
	}
	return g
}

// musicPEQIPodPresets are the iPod's EQ list, as ten octave gains (31.5 Hz to
// 16 kHz) in dB.
var musicPEQIPodPresets = []struct {
	name  string
	gains [10]float64
}{
	{"Acoustic", [10]float64{5, 4.9, 4, 1, 2.2, 1.8, 3.5, 4.1, 3.6, 2.2}},
	{"Bass Booster", [10]float64{5.5, 4.4, 3.5, 2.5, 1.3, 0, 0, 0, 0, 0}},
	{"Bass Reducer", [10]float64{-5.5, -4.4, -3.5, -2.5, -1.3, 0, 0, 0, 0, 0}},
	{"Classical", [10]float64{4.8, 3.8, 3, 2.5, -1.5, -1.5, 0, 2.3, 3.3, 3.8}},
	{"Dance", [10]float64{3.6, 6.6, 5, 0, 1.9, 3.7, 5.2, 4.5, 3.6, 0}},
	{"Deep", [10]float64{5, 3.6, 1.8, 1, 2.9, 2.5, 1.5, -2.2, -3.6, -4.6}},
	{"Electronic", [10]float64{4.3, 3.8, 1.2, 0, -2.2, 2.3, 0.9, 1.3, 4, 4.8}},
	{"Hip-Hop", [10]float64{5, 4.3, 1.5, 3, -1, -1, 1.5, -0.5, 2, 3}},
	{"Jazz", [10]float64{4, 3, 1.5, 2.3, -1.5, -1.5, 0, 1.5, 3, 3.8}},
	{"Latin", [10]float64{4.5, 3, 0, 0, -1.5, -1.5, -1.5, 0, 3, 4.5}},
	{"Loudness", [10]float64{6, 4, 0, 0, -2, 0, -1, -5, 5, 1}},
	{"Lounge", [10]float64{-3, -1.5, -0.5, 1.5, 4, 2.5, 0, -1.5, 2, 1}},
	{"Piano", [10]float64{3, 2, 0, 2.5, 3, 1.5, 3.5, 4.5, 3, 3.5}},
	{"Pop", [10]float64{-1.5, -1, 0, 2, 4, 4, 2, 0, -1, -1.5}},
	{"R&B", [10]float64{2.6, 6.9, 5.7, 1.3, -2.2, -1.5, 2.3, 2.7, 3, 3.8}},
	{"Small Speakers", [10]float64{5.5, 4.3, 3.5, 2.5, 1.3, 0, -1.3, -2.5, -3.5, -4.3}},
	{"Spoken Word", [10]float64{-3.5, -0.5, 0, 0.7, 3.5, 4.6, 4.8, 4.3, 2.5, 0}},
	{"Treble Booster", [10]float64{0, 0, 0, 0, 0, 1.3, 2.5, 3.5, 4.3, 5.5}},
	{"Treble Reducer", [10]float64{0, 0, 0, 0, 0, -1.3, -2.5, -3.5, -4.3, -5.5}},
	{"Vocal Booster", [10]float64{-1.5, -3, -3, 1.5, 3.8, 3.8, 3, 1.5, 0, -1.5}},
}

// musicPEQPresetNames is the order Y steps through: JukaHub's five, then the
// iPod's list.
var musicPEQPresetNames = func() []string {
	names := []string{"Flat", "Bass", "Vocal", "Rock", "Night"}
	for _, p := range musicPEQIPodPresets {
		names = append(names, p.name)
	}
	return names
}()

// musicPEQCyclePreset returns the next preset and its curve.
func musicPEQCyclePreset(current string) (string, [musicPEQBands]float64) {
	next := musicPEQPresetNames[0]
	for i, name := range musicPEQPresetNames {
		if strings.EqualFold(name, current) {
			next = musicPEQPresetNames[(i+1)%len(musicPEQPresetNames)]
			break
		}
	}
	return next, musicPEQPresetGains(next)
}

// musicPEQClampGain keeps one band inside the slider range.
func musicPEQClampGain(g float64) float64 {
	if g > musicPEQMaxGain {
		return musicPEQMaxGain
	}
	if g < musicPEQMinGain {
		return musicPEQMinGain
	}
	return g
}

// musicPEQMoveSelection wraps the band cursor across the whole scale.
func musicPEQMoveSelection(sel, delta int) int {
	sel += delta
	if sel < 0 {
		sel = musicPEQBands - 1
	}
	if sel >= musicPEQBands {
		sel = 0
	}
	return sel
}

// ──────────────────────────────────────────────────────────────────────
// Persistence
// ──────────────────────────────────────────────────────────────────────

const (
	musicPEQOnKey      = "musicPEQOn"
	musicPEQGainsKey   = "musicPEQGains"
	musicBitPerfectKey = "musicBitPerfect"
)

// musicPEQLoad restores the equaliser from the config. A malformed gain string
// leaves the curve flat instead of failing to start the player.
func musicPEQLoad(config *Config) {
	if config == nil {
		return
	}
	musicEQ.enabled = customBool(config.Variables.Custom, musicPEQOnKey, false)
	musicEQ.bitPerfect = customBool(config.Variables.Custom, musicBitPerfectKey, false)
	if musicEQ.bitPerfect {
		musicEQ.enabled = false
	}
	gains, ok := parseMusicPEQGains(customStringValue(config.Variables.Custom, musicPEQGainsKey))
	if ok {
		musicEQ.gains = gains
	}
	musicEQ.preset = musicPEQMatchPreset(musicEQ.gains)
	musicPEQLoaded = true
	// The AutoEQ headphone profile sits in front of the curve (musicautoeq.go),
	// and the proxy's song cache reads its size cap (musicproxy.go).
	musicAutoEQLoad(config)
	musicCacheBind(config)
}

// musicPEQSave writes the equaliser back into the config's custom variables.
func musicPEQSave(config *Config) {
	if config == nil {
		return
	}
	musicPEQLoaded = true
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[musicPEQOnKey] = musicEQ.enabled
	config.Variables.Custom[musicBitPerfectKey] = musicEQ.bitPerfect
	config.Variables.Custom[musicPEQGainsKey] = formatMusicPEQGains(musicEQ.gains)
}

// formatMusicPEQGains is the config form: 31 comma-separated dB values.
func formatMusicPEQGains(gains [musicPEQBands]float64) string {
	parts := make([]string, 0, musicPEQBands)
	for _, g := range gains {
		parts = append(parts, strconv.FormatFloat(math.Round(g*10)/10, 'f', -1, 64))
	}
	return strings.Join(parts, ",")
}

// parseMusicPEQGains accepts exactly 31 numbers; anything else is rejected so a
// half-written config cannot bend a user's audio.
func parseMusicPEQGains(raw string) ([musicPEQBands]float64, bool) {
	var gains [musicPEQBands]float64
	if strings.TrimSpace(raw) == "" {
		return gains, false
	}
	fields := strings.Split(raw, ",")
	if len(fields) != musicPEQBands {
		return gains, false
	}
	for i, field := range fields {
		v, err := strconv.ParseFloat(strings.TrimSpace(field), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return [musicPEQBands]float64{}, false
		}
		gains[i] = musicPEQClampGain(v)
	}
	return gains, true
}

// musicPEQMatchPreset names a curve, so the panel can show "Bass" after a
// restart instead of pretending the user built it by hand.
func musicPEQMatchPreset(gains [musicPEQBands]float64) string {
	for _, name := range musicPEQPresetNames {
		if musicPEQGainsEqual(gains, musicPEQPresetGains(name)) {
			return name
		}
	}
	return "Custom"
}

func musicPEQGainsEqual(a, b [musicPEQBands]float64) bool {
	for i := range a {
		if math.Abs(a[i]-b[i]) > 0.05 {
			return false
		}
	}
	return true
}

// formatCustomValue turns one custom config value into its string form.
// Config values are almost always a JSON string or bool; fmt.Sprintf("%v") on
// one boxes and reflects on every call (and every frame of the menu).
func formatCustomValue(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return boolString(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	}
	return fmt.Sprintf("%v", v)
}

// customStringValue is customString without the case-insensitive fallbacks a
// player setting does not need.
func customStringValue(m map[string]interface{}, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok {
		return ""
	}
	return formatCustomValue(v)
}

// customBool reads a bool that may have been stored as JSON true/false or as
// the string "true"/"false".
// customIntValue reads an integer stored as JSON number or string.
func customIntValue(m map[string]interface{}, key string, fallback int) int {
	if m == nil {
		return fallback
	}
	raw := strings.TrimSpace(customStringValue(m, key))
	if raw == "" {
		return fallback
	}
	var n int
	if _, err := fmt.Sscanf(raw, "%d", &n); err != nil {
		return fallback
	}
	return n
}

func customBool(m map[string]interface{}, key string, fallback bool) bool {
	raw := strings.ToLower(strings.TrimSpace(customStringValue(m, key)))
	switch raw {
	case "":
		return fallback
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	}
	return fallback
}

// ──────────────────────────────────────────────────────────────────────
// Actions
// ──────────────────────────────────────────────────────────────────────

// musicPEQRestart re-opens the decoder so a new curve is heard immediately
// instead of at the next track.
func musicPEQRestart() {
	music.mu.Lock()
	cur := music.current
	playing := music.playing
	pos := music.position
	var path string
	if cur >= 0 && cur < len(music.tracks) {
		path = music.tracks[cur].Path
	}
	music.mu.Unlock()
	if path == "" || !playing {
		return
	}
	musicStartDecode(path, pos)
}

// musicSetPEQEnabled turns the equaliser on or off. Enabling it switches the
// bit-perfect path off, because the two are mutually exclusive.
func musicSetPEQEnabled(on bool, config *Config) {
	if on {
		musicEQ.bitPerfect = false
	}
	musicEQ.enabled = on
	musicPEQSave(config)
	musicPEQRestart()
}

// musicSetBitPerfect switches the unprocessed path on or off. It forces the
// listening speed back to 1: a tempo filter would defeat the whole point.
func musicSetBitPerfect(on bool, config *Config) {
	musicEQ.bitPerfect = on
	if on {
		musicEQ.enabled = false
		music.mu.Lock()
		music.speed = 1
		music.mu.Unlock()
	}
	musicPEQSave(config)
	musicPEQRestart()
}

// musicPEQAdjust changes one band and remembers the curve as Custom.
func musicPEQAdjust(band int, delta float64, config *Config) {
	if band < 0 || band >= musicPEQBands {
		return
	}
	musicEQ.gains[band] = musicPEQClampGain(musicEQ.gains[band] + delta)
	musicEQ.preset = musicPEQMatchPreset(musicEQ.gains)
	if musicEQ.enabled {
		musicPEQSave(config)
	}
}

// musicPEQStatus is the one-line summary used by the panel and the player's
// status line.
func musicPEQStatus() string {
	if musicEQ.bitPerfect {
		return "Bit-perfect"
	}
	if !musicEQ.enabled {
		return "EQ off"
	}
	return "PEQ " + musicEQ.preset
}

// ──────────────────────────────────────────────────────────────────────
// Panel
// ──────────────────────────────────────────────────────────────────────

// musicPEQLayout is the panel's measured hint and slider geometry, kept for
// the real-font containment tests. Render thread only.
var musicPEQLayout struct {
	panel, hint sdl.Rect
	bandTop     int32
}

// musicPEQPanelRect is where the panel sits, kept here so the click handler and
// the renderer agree.
func musicPEQPanelRect() sdl.Rect {
	w := screenWidth - 96
	if w > 1100 {
		w = 1100
	}
	h := int32(336)
	return sdl.Rect{X: (screenWidth - w) / 2, Y: (screenHeight - h) / 2, W: w, H: h}
}

// musicPEQLabelShown reports whether a band gets a frequency label. Every
// fifth band is labelled, plus the selection; a fifth band next to the
// selection is dropped, because on the 1024 canvas its label and the selected
// band's label overlap ("160" and "200" were painted as "160200"). The
// selected frequency is still shown in the panel header either way.
func musicPEQLabelShown(band, selected int) bool {
	if band == selected {
		return true
	}
	if band%5 != 0 {
		return false
	}
	if selected >= 0 {
		d := band - selected
		if d < 0 {
			d = -d
		}
		// Two bands away is still too close on the 1024 canvas: its selected
		// labels are up to 58px wide and the band step is 25px.
		if d <= 2 {
			return false
		}
	}
	return true
}

// musicPEQBandRect returns the slider hit box for one band, so dragging or
// tapping a band selects it.
func musicPEQBandRect(panel sdl.Rect, band int) sdl.Rect {
	inner := panel.W - 64
	step := inner / musicPEQBands
	x := panel.X + 32 + int32(band)*step
	return sdl.Rect{X: x, Y: panel.Y + 96, W: step - 4, H: 168}
}

func musicPEQTogglePanel(config *Config) {
	musicEQ.panel = !musicEQ.panel
	if musicEQ.panel {
		musicCloseSearch()
	}
}

// handleMusicPEQKey drives the panel. It reports whether the key was consumed,
// so the player's own bindings stay quiet while the panel is up.
func handleMusicPEQKey(e *sdl.KeyboardEvent) bool {
	if !musicEQ.panel || e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	config := appConfig
	switch e.Keysym.Sym {
	case sdl.K_ESCAPE, sdl.K_b:
		musicEQ.panel = false
	case sdl.K_LEFT, sdl.K_a:
		musicEQ.sel = musicPEQMoveSelection(musicEQ.sel, -1)
	case sdl.K_RIGHT, sdl.K_d:
		musicEQ.sel = musicPEQMoveSelection(musicEQ.sel, 1)
	case sdl.K_UP, sdl.K_w:
		// Shaping a band is an explicit "I want the equaliser": switch it on
		// rather than changing a curve nobody can hear.
		musicEQ.enabled = true
		musicEQ.bitPerfect = false
		musicPEQAdjust(musicEQ.sel, 1, config)
		musicPEQSave(config)
		musicPEQRestart()
	case sdl.K_DOWN, sdl.K_s:
		musicEQ.enabled = true
		musicEQ.bitPerfect = false
		musicPEQAdjust(musicEQ.sel, -1, config)
		musicPEQSave(config)
		musicPEQRestart()
	case sdl.K_y:
		name, gains := musicPEQCyclePreset(musicEQ.preset)
		musicEQ.preset = name
		musicEQ.gains = gains
		if !musicEQ.enabled && !musicEQ.bitPerfect {
			musicEQ.enabled = true
		}
		musicPEQSave(config)
		musicPEQRestart()
		showToast("EQ: "+name, ToastInfo())
	case sdl.K_x:
		musicEQ.gains[musicEQ.sel] = 0
		musicEQ.preset = musicPEQMatchPreset(musicEQ.gains)
		musicPEQSave(config)
		musicPEQRestart()
	default:
		return false
	}
	PlayNavSound()
	return true
}

// renderMusicPEQPanel draws the equaliser over whatever is behind it. The bars
// are the gains, the line across the middle is 0 dB.
func renderMusicPEQPanel(renderer *sdl.Renderer, config *Config) {
	if !musicEQ.panel || renderer == nil {
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	panel := musicPEQPanelRect()

	// Dim the player so the panel reads as modal without hiding context.
	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, panel)

	// The panel opens with the shared page header. The selected band's readout,
	// which used to float on the title line, is the header's status so the two
	// cannot overlap on a wide frequency label.
	header := overlayPageHeader(panel, "31-band PEQ", musicPEQStatus(), "media")
	if musicEQ.sel >= 0 && musicEQ.sel < musicPEQBands {
		header.Status = fmt.Sprintf("%s Hz   %+.1f dB", musicBandLabel(musicPEQFrequencies[musicEQ.sel]),
			musicEQ.gains[musicEQ.sel])
		header.StatusColor = ColorTextSecondary()
	}
	band := UIPanelHeaderBand(config, header, 6)
	UIPageHeaderDraw(renderer, config, header)

	hint := hintLine(FooterHint{"Left/Right", "Band"}, FooterHint{"Up/Down", "Gain"},
		FooterHint{"Y", "Preset"}, FooterHint{"X", "Flatten Band"}, FooterHint{"B / G", "Close"})
	hw, _, _ := measureUIText(font, hint)
	// The band sliders begin 96px down the card. The hint used to be drawn at
	// the end of the header band, which is below that: on both canvases the
	// selected slider's outline ran through "Band". Sit the line fully above
	// the sliders instead, still under the header's subtitle.
	hintY := panel.Y + band - int32(font.Height()) - SpaceXS
	renderText(renderer, config, font, hint, ColorTextTertiary(),
		panel.X+(panel.W-int32(hw))/2, hintY)
	musicPEQLayout.panel = panel
	musicPEQLayout.bandTop = panel.Y + 96
	musicPEQLayout.hint = sdl.Rect{X: panel.X, Y: hintY, W: panel.W, H: int32(font.Height())}

	midY := panel.Y + 96 + 84
	renderer.SetDrawColor(ColorTextPrimary().R, ColorTextPrimary().G, ColorTextPrimary().B, 26)
	renderer.FillRect(&sdl.Rect{X: panel.X + 24, Y: midY, W: panel.W - 48, H: 1})

	for band := 0; band < musicPEQBands; band++ {
		rect := musicPEQBandRect(panel, band)
		half := rect.H / 2
		gain := musicEQ.gains[band]
		h := int32(math.Abs(gain) / musicPEQMaxGain * float64(half))
		y := midY
		if gain >= 0 {
			y = midY - h
		}
		col := WithAlpha(accentColor, 200)
		if band == musicEQ.sel {
			col = accentColor
		}
		if !musicEQ.enabled || musicEQ.bitPerfect {
			col = WithAlpha(ColorTextTertiary(), 120)
		}
		if h > 0 {
			fillRoundedRect(renderer, rect.X+4, y, rect.W-8, h, 3, col)
		}
		// A 1 dB tick per band, so an untouched band still shows its place.
		if gain == 0 {
			renderer.SetDrawColor(col.R, col.G, col.B, 120)
			renderer.FillRect(&sdl.Rect{X: rect.X + 4, Y: midY - 1, W: rect.W - 8, H: 2})
		}
		if band == musicEQ.sel {
			strokeRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, 6, 1, accentColor)
		}
		// Label every fifth band, plus the selection, so 31 labels do not
		// collide on a small screen. The helper also drops the fifth band
		// beside a selected one, whose wider label would touch it.
		if musicPEQLabelShown(band, musicEQ.sel) {
			label := musicBandLabel(musicPEQFrequencies[band])
			lw, _, _ := measureUIText(font, label)
			renderText(renderer, config, font, label, ColorTextTertiary(),
				rect.X+(rect.W-int32(lw))/2, panel.Y+96+rect.H+8)
		}
	}

	footer := "EQ off — press G to open, Y to pick a preset, or Up/Down to start shaping"
	if musicEQ.enabled {
		footer = "Saved to Settings · playback restarts when the curve changes"
	}
	if musicEQ.bitPerfect {
		footer = "Bit-perfect on: EQ, tempo and spatial audio are bypassed until it is turned off"
	}
	fw, _, _ := measureUIText(font, footer)
	renderText(renderer, config, font, footer, ColorTextTertiary(),
		panel.X+(panel.W-int32(fw))/2, panel.Y+panel.H-34)
}

// HandleMusicPEQClick selects a band from a tap on its slider.
func HandleMusicPEQClick(mx, my int32) bool {
	if !musicEQ.panel {
		return false
	}
	panel := musicPEQPanelRect()
	for band := 0; band < musicPEQBands; band++ {
		if pointInRect(mx, my, musicPEQBandRect(panel, band)) {
			musicEQ.sel = band
			return true
		}
	}
	// The panel is modal: a tap outside it closes it instead of reaching the
	// transport underneath.
	if !pointInRect(mx, my, panel) {
		musicEQ.panel = false
	}
	return true
}
