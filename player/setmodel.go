package main

// setmodel.go — what Settings contains: its sections, every row, and what each
// row reads and changes.
//
// The old Settings was four config pages of absolutely placed inputs and
// buttons. Each feature that wanted a switch injected one more button into
// whichever corner of General was still free (snaps, cookies, the screensaver,
// vibration, the OSD, the tour), which is how rows ended up cut off on the
// 1024-wide canvas, and why half the device's settings (Quick Settings' power
// mode, the battery saver, accessibility, the keyboard, Wi-Fi) could not be
// found from Settings at all.
//
// Here every setting is one declarative row in one section. A row does not own
// its logic: it calls the code path the feature already has (Quick Settings'
// toggles and levels, the accessibility store, the haptics, cookie and snap
// setters, the Settings triggers), so there is still exactly one place where
// each value becomes live state and is saved. Every change applies at once and
// goes through the shared debounced user-config writer; there is no Save
// button to forget.

import (
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// setRowKind is how a row is drawn and what A does on it.
type setRowKind int

const (
	setKindToggle setRowKind = iota // a switch; A flips it, Left/Right set off/on
	setKindChoice                   // a carousel; Left/Right step, A steps or opens a list
	setKindAction                   // opens a screen or a panel
	setKindText                     // a text value; A opens the keyboard
	setKindInfo                     // a read-out
)

// setOption is one stop of a choice row.
type setOption struct {
	Value string
	Label string
	// Note is the second line the list sheet shows under Label.
	Note string
	// Swatch is a #rrggbb chip drawn before the label (the colour rows).
	Swatch string
}

// setRow is one setting. Only the fields its Kind uses are set.
type setRow struct {
	ID    string
	Label string
	Kind  setRowKind
	// Group is the heading the row sits under on its page ("Weather",
	// "Low battery"). The rail's plan sets it (setplan.go); a row never names
	// its own group, so the page's order and headings live in one place.
	Group string
	// Detail is the line under the label: what the setting does, or why it is
	// unavailable.
	Detail func(c *Config) string
	// Visible hides a row that means nothing here (no motor, a desktop-only
	// switch on the handheld). nil is always visible.
	Visible func(c *Config) bool
	// Disabled greys a row out; Detail says why. nil is enabled.
	Disabled func(c *Config) bool
	// WhenUsable takes a disabled row off the page instead of greying it: the
	// rows that only wait for the switch above them (setRowsHiddenWhenOff sets
	// it). Voice and Juka still read Disabled and Detail, so they can say why.
	WhenUsable bool

	// Toggle.
	Get func(c *Config) bool
	Set func(c *Config, on bool)

	// Choice: the stops, the index of the current one (-1 when the stored value
	// is not a stop) and how a stop is applied. Sheet, when set, makes A open a
	// list of these options instead of stepping (every subtitle language), with
	// SheetValue's answer marked as the stored one.
	Options    func(c *Config) []setOption
	Current    func(c *Config) int
	Choose     func(c *Config, value string)
	Sheet      func(c *Config) []setOption
	SheetValue func(c *Config) string
	SheetTitle string
	// SheetChecked, with Sheet, makes the list a set (several boot
	// animations): a check on every option it returns, and A on one calls
	// SheetToggle, which adds or takes it out, and leaves the list open on it,
	// so several can be changed in one visit (setSheetOpenSet). SheetNote is
	// the line under the list's title.
	SheetChecked func(c *Config) map[string]bool
	SheetToggle  func(c *Config, value string)
	SheetNote    string
	// Clamp makes a choice stop at its ends instead of wrapping: a level
	// (volume, brightness, a delay) must not jump from 100% to 0% on one more
	// Right, or from the dimmest backlight to full on one more Left.
	Clamp bool

	// Quiet rows give their own feedback (the Quick Settings paths play their
	// sound), so the hub does not play a second one.
	Quiet bool

	// Value is the right-hand read-out of an action, text or info row, and the
	// label a choice row shows when its value is not one of the stops.
	Value func(c *Config) string
	// Open is an action row's press.
	Open func(c *Config)
	// Field is the input variable a text row edits with the keyboard; a choice
	// row with a Field opens the keyboard on A (a custom colour).
	Field string
	// Pick, when set, is what A does on a choice row before Sheet and Field:
	// the colour rows open the RGB colour picker (colourpick.go).
	Pick func(c *Config)
	// Secret masks a text row's value (API keys).
	Secret bool
}

// setSection is one entry of the rail and the page of rows it opens.
type setSection struct {
	ID       string
	Title    string
	Subtitle string
	Glyph    string
	Rows     []setRow
	// Dynamic builds the rows from live data (the installed plugins). It is
	// called when the section is refreshed, not every frame.
	Dynamic func(c *Config) []setRow
	// Cluster is the run of related sections this one belongs to on the rail
	// (the device, look and input, play, apps, the system): the rail leaves a
	// little air and a hairline between two clusters (setplan.go).
	Cluster int
}

// setSectionsCache is built once: rows hold functions, not values, so the
// catalogue itself never changes.
var setSectionsCache []setSection

// setSections is the Settings catalogue as the rail shows it: the sections in
// the plan's order, each page's rows under their headings (setessentials.go,
// setplan.go). setBuildSections below is only where the rows are made.
func setSections() []setSection {
	if setSectionsCache == nil {
		setSectionsCache = jukaosFilterSections(setArrangeSections(setBuildSections()))
	}
	// Kiosk and Kid mode show one small page (uimode_settings.go).
	return uiModeSettingsSections(setSectionsCache)
}

// setSectionIndex finds a section by id (-1 when unknown).
func setSectionIndex(id string) int {
	for i, s := range setSections() {
		if s.ID == id {
			return i
		}
	}
	return -1
}

// setSectionRows is a section's rows as they stand: the static list, or the
// dynamic one built from live data.
func setSectionRows(c *Config, s setSection) []setRow {
	if s.Dynamic != nil {
		return s.Dynamic(c)
	}
	return s.Rows
}

// ── Small helpers ─────────────────────────────────────────────────────────

func setStatic(text string) func(*Config) string {
	return func(*Config) string { return text }
}

func setOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// setToast is the confirmation a change shows.
func setToast(msg string) { ShowToast(msg, ToastKindInfo) }

// setOnOff is the word a toast uses for a switch.
func setOnOff(on bool) string {
	if on {
		return "On"
	}
	return "Off"
}

// setStoreString writes a setting the way the old Settings fields did: under
// its exact key, so it wins over the capitalised mirror the shipped configs
// carry ("PlaybackResolution"), then through the shared override-and-save path
// that also refreshes the typed field.
func setStoreString(c *Config, key, value string) {
	if c == nil {
		return
	}
	if c.Variables.Custom == nil {
		c.Variables.Custom = map[string]interface{}{}
	}
	c.Variables.Custom[key] = value
	syncVariableOverrides(c)
}

// setStoreBool is setStoreString for a switch, in the "true"/"false" form the
// toggle element writes.
func setStoreBool(c *Config, key string, on bool) {
	setStoreString(c, key, boolString(on))
}

// setOpenScene returns an action that opens a config scene by name.
func setOpenScene(name string) func(*Config) {
	return func(c *Config) {
		if c == nil {
			return
		}
		idx := sceneIndexExact(c, name)
		if idx < 0 {
			setToast("That screen is not part of this setup")
			return
		}
		if idx != currentSceneIndex {
			changeSceneTo(c, idx)
		}
	}
}

// setHandheld reports whether this is the handheld build's platform.
func setHandheld() bool { return P().IsHandheld() }

// ── Quick Settings rows ───────────────────────────────────────────────────

// setQSToggle finds a Quick Settings switch by what it does.
func setQSToggle(action qsAction) (int, bool) {
	for i := range qs.toggles {
		if qs.toggles[i].Action == action {
			return i, true
		}
	}
	return -1, false
}

// setQSAvailable shows a row only where its Quick Settings backend exists.
func setQSAvailable(action qsAction) func(*Config) bool {
	return func(*Config) bool {
		i, ok := setQSToggle(action)
		return ok && qs.toggles[i].Available
	}
}

// setQSRead is the switch's state as Quick Settings last probed it (radios).
func setQSRead(action qsAction) func(*Config) bool {
	return func(*Config) bool {
		i, ok := setQSToggle(action)
		return ok && qs.toggles[i].Value
	}
}

// setQSWrite flips a Quick Settings switch to on through the panel's own path,
// which applies it, explains a switch the power mode manages, and saves. The
// panel flips relative to what it last knew, so it is primed with the opposite
// of the wanted state first.
func setQSWrite(action qsAction) func(*Config, bool) {
	return func(_ *Config, on bool) {
		i, ok := setQSToggle(action)
		if !ok {
			return
		}
		qs.toggles[i].Value = !on
		qsToggleRow(i)
	}
}

// setLevelOptions are the stops of a level row, from lowest to 100%.
func setLevelOptions(lowest int) []setOption {
	out := make([]setOption, 0, 11)
	for pct := 0; pct <= 100; pct += 10 {
		if pct < lowest {
			continue
		}
		out = append(out, setOption{Value: strconv.Itoa(pct), Label: strconv.Itoa(pct) + "%"})
	}
	return out
}

// setNearestStop is the index of the level stop closest to want (percent), or
// -1 when there are no stops.
func setNearestStop(options []setOption, want int) int {
	best, bestD := -1, 1000
	for i, o := range options {
		v, err := strconv.Atoi(o.Value)
		if err != nil {
			continue
		}
		d := v - want
		if d < 0 {
			d = -d
		}
		if d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

// notifSoundOptions are the stops of the notification-sound and trophy-sound
// choices: every built-in sound of the family the app renders, quiet variants
// included (soundpack.go).
func notifSoundOptions() []setOption {
	out := make([]setOption, 0, len(soundPackNames()))
	for _, name := range soundPackNames() {
		score, err := soundPackScore(name)
		if err != nil {
			continue
		}
		out = append(out, setOption{Value: name, Label: score.Name})
	}
	return out
}

// notifSoundOptionIndex is the current stop of a stored sound name, or -1
// when it is not a stop (the by-event answer or an unknown name).
func notifSoundOptionIndex(name string) int {
	want := strings.ToLower(strings.TrimSpace(name))
	for i, o := range notifSoundOptions() {
		if o.Value == want {
			return i
		}
	}
	return -1
}

// notifSoundOptionLabel is the row's answer for a stored sound name: its stop
// label, or the fallback when nothing is stored (the by-event notification
// tocks, the tier chime).
func notifSoundOptionLabel(name, fallback string) string {
	if strings.TrimSpace(name) == "" {
		return fallback
	}
	// A track from the user's music is shown by its own name.
	if track := soundMusicLabel(name); track != "" {
		return track
	}
	for _, o := range notifSoundOptions() {
		if strings.EqualFold(o.Value, strings.ToLower(strings.TrimSpace(name))) {
			return o.Label
		}
	}
	return fallback
}

// setSliderRow builds a level row over one Quick Settings slider (0 volume,
// 1 brightness), so the device is set through the panel's own writer.
func setSliderRow(id, label, detail string, idx int) setRow {
	lowest := func() int {
		if idx < 0 || idx >= len(qs.sliders) {
			return 0
		}
		lo := int(qs.sliders[idx].Min*100 + 0.5)
		return ((lo + 9) / 10) * 10
	}
	current := func() int {
		if idx < 0 || idx >= len(qs.sliders) {
			return 0
		}
		return int(qs.sliders[idx].Value*100 + 0.5)
	}
	return setRow{
		ID: id, Label: label, Kind: setKindChoice, Quiet: true, Clamp: true,
		Detail: setStatic(detail),
		Visible: func(*Config) bool {
			return idx >= 0 && idx < len(qs.sliders) && qs.sliders[idx].Available
		},
		Options: func(*Config) []setOption { return setLevelOptions(lowest()) },
		Current: func(*Config) int { return setNearestStop(setLevelOptions(lowest()), current()) },
		Choose: func(_ *Config, value string) {
			target, err := strconv.Atoi(value)
			if err != nil {
				return
			}
			if delta := target - current(); delta != 0 {
				qsStepSlider(idx, delta)
			}
		},
	}
}

// ── Interface sounds ──────────────────────────────────────────────────────

// setUISoundsOn is the interface-sounds switch as stored: on unless the user
// turned it off (sound.go reads the same key once a second).
func setUISoundsOn(c *Config) bool {
	if c != nil {
		if v, ok := customValue(c.Variables.Custom, bootSfxEnabledKey); ok {
			return bootSfxParseBool(v, true)
		}
	}
	return true
}

// setUISoundLevel is the interface-sound volume as stored, in percent.
func setUISoundLevel(c *Config) int {
	if c != nil {
		if v, ok := customValue(c.Variables.Custom, bootSfxVolumeKey); ok {
			if n, ok := bootSfxParsePercent(v); ok {
				return n
			}
		}
	}
	return 100
}

// ── Weather, video and language rows ──────────────────────────────────────

func setWeatherUnitOptions(*Config) []setOption {
	auto := "C"
	if weatherCountryUsesFahrenheit(weatherCountryCode()) {
		auto = "F"
	}
	return []setOption{
		{Value: "", Label: "Auto · °" + auto},
		{Value: "C", Label: "Celsius · °C"},
		{Value: "F", Label: "Fahrenheit · °F"},
	}
}

func setWeatherUnitCurrent(c *Config) int {
	switch strings.ToUpper(strings.TrimSpace(c.Variables.WeatherUnit)) {
	case "C":
		return 1
	case "F":
		return 2
	}
	return 0
}

// setResolutionOptions are the ceilings playbackMaxHeight understands; empty is
// Auto, which it reads as 720p.
func setResolutionOptions(*Config) []setOption {
	return []setOption{
		{Value: "", Label: "Auto · 720p", Note: "Starts at 720p and drops when the connection cannot keep up."},
		{Value: "360", Label: "360p", Note: "Smallest and easiest to play; best on a slow Wi-Fi link."},
		{Value: "480", Label: "480p", Note: "A middle ground for handheld screens and weaker decoders."},
		{Value: "720", Label: "720p", Note: "Sharp enough for most videos; the usual handheld choice."},
		{Value: "1080", Label: "1080p", Note: "Sharpest, but uses more data and may stutter on long videos."},
	}
}

func setResolutionCurrent(c *Config) int {
	value := strings.TrimSpace(c.Variables.PlaybackResolution)
	if strings.EqualFold(value, "best") {
		value = ""
	}
	for i, o := range setResolutionOptions(c) {
		if o.Value == value {
			return i
		}
	}
	return -1
}

func setSubtitleCurrent(c *Config) int {
	code := strings.TrimSpace(c.Variables.SubtitleLanguage)
	for i, o := range setSubtitleQuickOptions() {
		if strings.EqualFold(o.Value, code) {
			return i
		}
	}
	return -1
}

// ── Appearance rows ───────────────────────────────────────────────────────

// setColourPalette is the curated swatches each colour row steps through,
// after "Theme colour". They suit the dark glass and keep their label legible.
var setColourPalette = map[string][]setOption{
	"buttonColor": {
		{Value: "#2E4061", Label: "Slate", Swatch: "#2E4061"},
		{Value: "#1F4E79", Label: "Ocean", Swatch: "#1F4E79"},
		{Value: "#0F5C5C", Label: "Teal", Swatch: "#0F5C5C"},
		{Value: "#1E5631", Label: "Forest", Swatch: "#1E5631"},
		{Value: "#4B2A6B", Label: "Plum", Swatch: "#4B2A6B"},
		{Value: "#7A2E4A", Label: "Rose", Swatch: "#7A2E4A"},
		{Value: "#8A3B12", Label: "Ember", Swatch: "#8A3B12"},
		{Value: "#333842", Label: "Graphite", Swatch: "#333842"},
	},
	"labelColor": {
		{Value: "#F8FAFC", Label: "Snow", Swatch: "#F8FAFC"},
		{Value: "#CBD5E1", Label: "Mist", Swatch: "#CBD5E1"},
		{Value: "#BAE6FD", Label: "Sky", Swatch: "#BAE6FD"},
		{Value: "#BBF7D0", Label: "Mint", Swatch: "#BBF7D0"},
		{Value: "#FEF08A", Label: "Lemon", Swatch: "#FEF08A"},
		{Value: "#FED7AA", Label: "Peach", Swatch: "#FED7AA"},
		{Value: "#FECDD3", Label: "Blush", Swatch: "#FECDD3"},
		{Value: "#0F172A", Label: "Ink", Swatch: "#0F172A"},
	},
	"inputColor": {
		{Value: "#1C2839", Label: "Deep", Swatch: "#1C2839"},
		{Value: "#0F172A", Label: "Night", Swatch: "#0F172A"},
		{Value: "#1E293B", Label: "Slate", Swatch: "#1E293B"},
		{Value: "#0B3B3B", Label: "Lagoon", Swatch: "#0B3B3B"},
		{Value: "#2A1838", Label: "Plum", Swatch: "#2A1838"},
		{Value: "#E8EAEF", Label: "Paper", Swatch: "#E8EAEF"},
	},
}

// setColourRow is a theme colour as a swatch carousel: the theme's own colour
// first, then the curated swatches; A opens the RGB colour picker, whose X
// types any #rrggbb with the keyboard (colourpick.go).
func setColourRow(name, label, detail string) setRow {
	options := func(c *Config) []setOption {
		theme := rgbHex(themePresetColor(c, name))
		out := make([]setOption, 0, len(setColourPalette[name])+1)
		out = append(out, setOption{Value: "", Label: "Theme colour", Swatch: theme})
		return append(out, setColourPalette[name]...)
	}
	choose := func(c *Config, value string) {
		if value == "" {
			value = rgbHex(themePresetColor(c, name))
		}
		applyColorVar(c, name, value)
		saveUserConfigDebounced(userConfigFromVariables(c))
	}
	return setRow{
		ID: name, Label: label, Kind: setKindChoice, Field: name,
		Detail:  setStatic(detail),
		Options: options,
		Pick: func(c *Config) {
			colourPickOpen(c, setColourPickSlot(name, label, detail, options, choose))
		},
		Current: func(c *Config) int {
			hex := rgbHex(effectiveThemeColor(c, name))
			if strings.EqualFold(hex, rgbHex(themePresetColor(c, name))) {
				return 0
			}
			for i, o := range options(c) {
				if i > 0 && strings.EqualFold(o.Value, hex) {
					return i
				}
			}
			return -1
		},
		Value: func(c *Config) string {
			return "Custom · " + rgbHex(effectiveThemeColor(c, name))
		},
		Choose: choose,
	}
}

// setTextSizeOptions are the accessibility panel's text scale steps.
func setTextSizeOptions(*Config) []setOption {
	out := make([]setOption, 0, len(a11yFontScaleSteps))
	for _, step := range a11yFontScaleSteps {
		label := strconv.Itoa(int(step*100+0.5)) + "%"
		if step > 0.99 && step < 1.01 {
			label += " · default"
		}
		out = append(out, setOption{Value: strconv.FormatFloat(step, 'f', 2, 64), Label: label})
	}
	return out
}

// setPowerModeRow is Power & battery's first row and Accessibility's Power
// mode row: one setting, answered by the same helper both pages use.
func setPowerModeRow() setRow {
	return setRow{
		ID: "powerMode", Label: "Power mode", Kind: setKindChoice,
		Detail: setStatic("One setting for battery vs speed: Battery Saver slows the frame and cuts motion, Performance keeps both full, Default lets the Low Power and Reduced Motion toggles decide."),
		Options: func(*Config) []setOption {
			out := make([]setOption, 0, len(powerModeOrder))
			for _, m := range powerModeOrder {
				out = append(out, setOption{Value: m, Label: powerModeLabel(m)})
			}
			return out
		},
		Current: func(c *Config) int { return powerModeIndex(currentPowerMode(c)) },
		Choose: func(c *Config, value string) {
			label := cyclePowerModeTo(c, value)
			if len(qs.cycles) > qsCycleRowPowerMode {
				qs.cycles[qsCycleRowPowerMode].Value = qsPowerModeRowIndex()
			}
			setToast("Power mode: " + label)
		},
	}
}

// setVibrationLevelRow is Sound & haptics' strength row, shared with
// Accessibility: feedback strength reads as one value wherever it is set.
func setVibrationLevelRow() setRow {
	return setRow{
		ID: "vibrationLevel", Label: "Vibration strength", Kind: setKindChoice,
		Detail:   setStatic("How hard the motor pulses. Soft is for playing in bed, Strong is easier to feel through a case. The Vibration switch in Settings still turns feedback off entirely."),
		Visible:  func(*Config) bool { return hapticsAvailable() },
		Disabled: func(c *Config) bool { return !hapticsConfiguredOn(c) },
		Options: func(*Config) []setOption {
			out := make([]setOption, 0, len(hapticLevels))
			for _, level := range hapticLevels {
				out = append(out, setOption{Value: level.key, Label: level.label})
			}
			return out
		},
		Current: func(*Config) int { return hapticsLevelIndex(hapticsLevelNow().key) },
		Choose: func(c *Config, value string) {
			hapticsSetLevel(c, hapticsLevelIndex(value))
			saveUserConfigDebounced(userConfigFromVariables(c))
			playHaptic(hapticActivatePulse)
		},
	}
}

// setHomeLayoutOptions are the stops of Display & theme → Home layout, in the
// order Home's edit strip lists them, each with the line the list sheet shows.
func setHomeLayoutOptions(*Config) []setOption {
	out := make([]setOption, 0, len(homeArrangementChoiceList))
	for _, name := range homeArrangementChoiceList {
		note := "Your config's dashboard"
		switch name {
		case homeArrangementTabs:
			note = "Tabs for Recent, Main, Games, Entertainment and more"
		case homeArrangementGrid:
			note = "The same cards as equal tiles"
		case homeArrangementCarousel:
			note = "Big cards in a row"
		case homeArrangementWidgets:
			note = "Move, resize, add and remove tiles"
		case homeArrangementDock:
			note = "Content first, with the system tools in a quiet dock"
		}
		out = append(out, setOption{Value: name, Label: homeArrangementChoiceLabel(name), Note: note})
	}
	return out
}

// setHomeLayoutValue is the stop the list sheet marks: the stored arrangement,
// with the Dashboard reading as Standard.
func setHomeLayoutValue(c *Config) string {
	if i := homeArrangementChoiceIndex(homeArrangement(c)); i >= 0 && i < len(homeArrangementChoiceList) {
		return homeArrangementChoiceList[i]
	}
	return homeArrangementCustom
}

// setHighContrast switches the accessibility palette through the panel's own
// helpers. Turning it off with no earlier theme to return to clears the
// preset, so the switch never leaves the black-and-yellow palette behind.
func setHighContrast(c *Config, on bool) {
	a11y.highContrast = on
	a11yApplyPalette(c)
	if !on && themePresetName(c) == "highcontrast" {
		clearThemePreset(c)
	}
	a11ySave(c)
	setToast("High contrast: " + setOnOff(on))
}

// setReduceTransparency flips the shared glass token. The token itself is read
// every frame, so no screen needs to be told to repaint.
func setReduceTransparency(c *Config, on bool) {
	a11y.reduceTransparency = on
	a11ySave(c)
	setToast("Reduce transparency: " + setOnOff(on))
}

// setIncreaseContrast flips the shared contrast tokens and resizes the focus
// ring. a11yApplyVision also runs at launch and at the panel's Reset row.
func setIncreaseContrast(c *Config, on bool) {
	a11y.increaseContrast = on
	a11yApplyVision()
	a11ySave(c)
	setToast("Increase contrast: " + setOnOff(on))
}

// setBoldText swaps the shared UI face and drops every font-dependent cache.
func setBoldText(c *Config, on bool) {
	a11y.boldText = on
	a11yRefreshFonts()
	a11ySave(c)
	if on {
		boldFontTried = map[string]bool{}
		boldFontEnsure(c)
	}
	setToast("Bold text: " + setOnOff(on))
}

// setThemeName is the active theme's display name.
func setThemeName(c *Config) string {
	name := themePresetName(c)
	if name == "" {
		return "Hub · default"
	}
	return GetThemePreset(name).Name
}

// setWallpaperName is the wallpaper's file name, or None for the backdrop (and
// in screenshot mode, which draws no wallpaper).
func setWallpaperName(c *Config) string {
	path := c.Variables.BackgroundImage
	if appWallpaperIsShippedDefault(path) || shotModeOn() {
		return "None"
	}
	return filepath.Base(path)
}

// ── The catalogue ─────────────────────────────────────────────────────────

func setBuildSections() []setSection {
	return []setSection{
		{
			ID: "general", Title: "General", Glyph: "settings",
			Subtitle: "You, your AI provider and key, the weather and everyday basics",
			Rows: []setRow{
				{
					ID: "name", Label: "Your name", Kind: setKindText, Field: "tspUsername",
					Detail: setStatic("Home greets you with it · Chat signs with it"),
					Value: func(c *Config) string {
						return setOr(userName(c), "Not set")
					},
				},
				// Everyone's own saves, Continue list and trophies, and Guest
				// (profiles_ui.go).
				profilesSettingsRow(),
				{
					// The whole trophy system's switch (trophy_events.go): no
					// celebration card, no cup count and no new awards. What was
					// earned stays in the room, and the celebration style and the
					// cup's place in the top bar keep their own settings.
					ID: "trophies", Label: "Trophies", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if trophiesEnabledFor(c) {
							return "Celebration cards, the cup's count and new awards"
						}
						return "Off: no new trophies or cards · the ones you earned stay in Trophies"
					},
					Get: trophiesEnabledFor,
					Set: func(c *Config, on bool) {
						setStoreBool(c, trophiesEnabledKey, on)
						trophiesBind(c)
						setToast("Trophies: " + setOnOff(on))
					},
				},
				{
					// The interface language (i18n.go); each stop is named in
					// its own language so it can be found from any of them.
					ID: "uiLanguage", Label: "Language", Kind: setKindChoice,
					Detail:     setStatic("Menus, hints and messages · A lists them all"),
					Options:    uiLanguageOptions,
					Current:    uiLanguageCurrent,
					Choose:     uiLanguageChoose,
					Sheet:      uiLanguageOptions,
					SheetValue: func(*Config) string { return uiLanguageCode() },
					SheetTitle: "Language",
				},
				// Which service answers Juka AI (Groq, OpenAI, Claude, Gemini,
				// Qwen, OpenRouter, DeepSeek, Mistral) and its key, with a sheet
				// that takes the key from the phone or the keyboard
				// (aiproviders.go, groqkey_sheet.go). The stored key is never
				// shown.
				aiProviderRow(),
				groqKeyRow(),
				aiModelRow(),
				aiTestRow(),
				chatAIIconRow(),
				{
					// The release check near the top of General, where a new
					// version is looked for; the System page keeps its own row
					// with the channel and the download switches (upch.go).
					ID: "generalUpdatesCheck", Label: "Check for updates", Kind: setKindAction,
					Detail: func(*Config) string { return upchLastCheckLine() },
					Open:   func(c *Config) { upchSettingsCheckFn(c) },
				},
				{
					ID: "weather", Label: "Weather", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if weatherEnabledFor(c) {
							return "Forecast in the header, on Home and on the dock"
						}
						return "Off: nothing is fetched and the forecast is hidden"
					},
					Get: weatherEnabledFor,
					Set: func(c *Config, on bool) {
						weatherSetEnabled(c, on)
						setToast("Weather: " + setOnOff(on))
					},
				},
				{
					ID: "weatherUnit", Label: "Temperature unit", Kind: setKindChoice,
					Detail: func(c *Config) string {
						if !weatherEnabledFor(c) {
							return "Turn Weather on to use it"
						}
						return "Auto follows the country your connection is in"
					},
					Disabled: func(c *Config) bool { return !weatherEnabledFor(c) },
					Options:  setWeatherUnitOptions,
					Current:  setWeatherUnitCurrent,
					Choose: func(c *Config, value string) {
						weatherSetUnit(c, value)
						setToast("Temperature unit: " + weatherUnitSettingLabel(c))
					},
				},
				// Where the forecast is for: the internet address's place, or
				// a city chosen by name (weather_location.go).
				weatherLocationRow(),
				{
					ID: "autostart", Label: "Start JukaHub at login", Kind: setKindToggle,
					Detail: func(*Config) string {
						if jukaosNativeActive() {
							return "JukaHub OS always starts when this device powers on"
						}
						if setHandheld() {
							return "Open JukaHub when the device starts"
						}
						return "Adds JukaHub to your startup folder"
					},
					Disabled: func(*Config) bool { return jukaosNativeActive() },
					Get: func(c *Config) bool {
						return jukaosNativeActive() || autoStartEnabled(c)
					},
					Set: func(c *Config, on bool) {
						setStoreBool(c, "autoStart", on)
						widgetToggleSideEffect(c, "autoStart", on)
						jukaosStockFastBootReport(on)
					},
				},
				{
					// The TrimUI boot hook starts JukaHub in place of the
					// stock menu, or lets the menu open first (autostart.go).
					ID: "autostartSkipMenu", Label: "Skip the stock menu at boot", Kind: setKindToggle,
					Detail:   autoStartSkipMenuDetail,
					Visible:  autoStartSkipMenuVisible,
					Disabled: func(c *Config) bool { return !autoStartEnabled(c) },
					Get:      autoStartSkipMenuOn,
					Set:      autoStartSetSkipMenu,
				},
				{
					// The full boot at power-on, on every start, or never
					// (bootos.go).
					ID: "startupAnimation", Label: "Startup animation", Kind: setKindChoice,
					Detail:   bootOSAnimationDetail,
					Options:  bootOSAnimationOptions,
					Current:  bootOSAnimationCurrent,
					Choose:   bootOSAnimationChoose,
					Disabled: bootStyleOff,
				},
				{
					// What the logo does: the cinematic crash, the roll, the
					// still image, the classic glass light, a random one or
					// none (bootstyles.go). A lists them to pick several,
					// one of which plays each start.
					ID: "bootStyle", Label: "Boot animation", Kind: setKindChoice,
					Detail:       bootStyleDetail,
					Options:      bootStyleOptions,
					Current:      bootStyleCurrent,
					Choose:       bootStyleChoose,
					Sheet:        bootStyleSheetOptions,
					SheetTitle:   "Boot animations",
					SheetChecked: bootStyleChecked,
					SheetToggle:  bootStyleToggle,
					SheetNote:    "Pick one or more: each start plays one of them, never the same one twice running",
				},
				{
					// The firmware's power-on picture (bootlogo.go): A twice
					// installs JukaHub's, A twice again puts the previous one back.
					ID: "bootLogo", Label: "Boot logo", Kind: setKindAction,
					Detail:  bootLogoRowDetail,
					Visible: bootLogoRowVisible,
					Value:   bootLogoRowValue,
					Open:    bootLogoRowOpen,
				},
				{
					// The bootloader starts Linux without printing to the
					// unused serial port (bootenv.go): A twice sets its log
					// level to 1, A twice again puts the original back.
					ID: "silentBoot", Label: "Silent boot", Kind: setKindAction,
					Detail:  bootEnvRowDetail,
					Visible: bootEnvRowVisible,
					Value:   bootEnvRowValue,
					Open:    bootEnvRowOpen,
				},
				{
					// The patched boot chain for the Brick family (fastboot.go).
					ID: "brickFastBoot", Label: "Fast boot", Kind: setKindAction,
					Detail:  fastBootRowDetail,
					Visible: fastBootRowVisible,
					Value:   fastBootRowValue,
					Open:    fastBootRowOpen,
				},
				{
					// Pair the boot animation with the active theme
					// (bootthemelink.go): A links it or removes the link.
					ID: "bootStyleThemeLink", Label: "Link boot animation to theme", Kind: setKindAction,
					Detail: bootStyleThemeLinkDetail,
					Value:  bootStyleThemeLinkValue,
					Open:   bootStyleThemeLinkOpen,
				},
				{
					ID: "bootPreview", Label: "Watch the boot animation", Kind: setKindAction,
					Detail: bootStylePreviewDetail,
					Open:   bootOSPreviewOpen,
				},
				// Start the newest recent game after a countdown (resumelast.go).
				resumeLastRow(),
				{
					ID: "fileRoot", Label: "Files start folder", Kind: setKindText, Field: "fileExplorerRoot",
					Detail: setStatic("Where Files opens; empty uses the card"),
					Value: func(c *Config) string {
						return setOr(strings.TrimSpace(c.Variables.FileExplorerRoot), "Default")
					},
				},
				// When toasts wait in the bell: a nightly window, and what
				// happens to them while a game runs (notifications_actions.go).
				notifQuietHoursRow(),
				notifWhilePlayingRow(),
				chatNotifyInGameRow(),
			},
		},
		{
			// The screen itself: backlight, lock-screen time, the panel's picture,
			// the LED lights and the typeface (displaysettings.go).
			ID: displaySettingsSection, Title: "Display", Glyph: "sun",
			Subtitle: "Brightness, lock screen, picture, lights and font",
			Rows: setJoinRows(
				[]setRow{
					setSliderRow("brightness", "Brightness", "The screen's backlight", 1),
					// A nightly cap that restores the user's level afterwards.
					brightnessScheduleRow(),
					brightnessScheduleLevelRow(),
					// Menu + volume steps it, in games too (brightkeys.go).
					brightKeysSettingsRow(),
					lockScreenAfterRow(),
					// Dim the backlight after idle time on JukaHub's screens (idle_dim.go).
					idleDimSettingsRow(),
					// The panel's own picture: the display driver's enhancement,
					// or JukaHub's layer where the driver has none (displaytune.go).
					displayTunePresetRow(),
					displayTuneRow("display_contrast"),
					displayTuneRow("display_saturation"),
					displayTuneRow("display_exposure"),
					displayTuneRow("display_colortemp"),
					displayTuneResetRow(),
					// A warmer screen on a daily window, beside the FN Night
					// mode's warm picture (nightlight.go).
					nightLightScheduleRow(),
					// Turn the picture 180° for a handheld held the other way.
					screenFlipSettingsRow(),
					// Each game's own brightness and colour temperature
					// (game_display_profile.go).
					gameDisplayProfileSettingsRow(),
					// The screen recorder's quality, countdown and microphone
					// (screenrec_quality.go, screenrec_countdown.go).
					screenRecQualitySettingsRow(),
					screenRecCountdownSettingsRow(),
					screenRecMicSettingsRow(),
				},
				// The LED lights: the Stick lights page's rows under their own ids.
				displayLEDRows(),
				// TV mode: the Brick Pro's USB-C video out (tvmode.go).
				tvModeSettingsRows(),
				// The typeface: Inter, or a font downloaded on request (uifont.go).
				uiFontSettingsRows(),
				[]setRow{
					{
						ID: "textSize", Label: "Text size", Kind: setKindChoice, Clamp: true,
						Detail:  setStatic("Every label in JukaHub, Home included"),
						Options: setTextSizeOptions,
						Current: func(*Config) int { return a11yScaleIndex() },
						// The Accessibility page's setter (a11y_settings.go): it
						// confirms the size with a toast, like every other row
						// here, and skips the save when nothing changed.
						Choose: func(c *Config, value string) {
							f, err := strconv.ParseFloat(value, 64)
							if err != nil {
								return
							}
							if a11ySetScale(f) {
								a11ySave(c)
							}
						},
					},
					{
						ID: "boldText", Label: "Bold text", Kind: setKindToggle,
						Detail: setStatic("Draws every menu, list and Home label in the font's bold cut (Inter SemiBold by default). Captions stay at the 14 px legibility floor."),
						Get:    func(*Config) bool { return a11y.boldText },
						Set:    setBoldText,
					},
					{
						ID: "fullscreen", Label: "Full screen", Kind: setKindToggle, Quiet: true,
						Detail:  setStatic("Fill the monitor instead of a window"),
						Visible: func(*Config) bool { return !setHandheld() },
						Get:     func(c *Config) bool { return c.Variables.Fullscreen },
						Set:     setQSWrite(qsActionFullscreen),
					},
					{
						// DESK-3: the borderless window remembers its state with
						// the rest of the geometry; Alt+Enter still reaches full
						// screen from it.
						ID: "windowBorderless", Label: "Borderless window", Kind: setKindToggle,
						Detail:  setStatic("Hide the title bar while keeping the window's size and position"),
						Visible: func(*Config) bool { return IsWindows() },
						Get:     func(*Config) bool { return windowBorderlessNowFn() },
						Set:     func(_ *Config, on bool) { setWindowBorderlessFn(on) },
					},
					{
						ID: "windowMonitor", Label: "Monitor", Kind: setKindChoice,
						Detail:  setStatic("Which monitor the window opens on"),
						Visible: func(*Config) bool { return IsWindows() && len(desktopDisplayBoundsFn()) > 1 },
						Options: windowMonitorOptions,
						Current: func(*Config) int { return windowDisplayIndexFn() },
						Choose: func(_ *Config, value string) {
							if n, err := strconv.Atoi(value); err == nil {
								setWindowMonitorFn(n)
							}
						},
					},
				},
			),
		},
		{
			// Network time, the zone, 12/24 h and the date format
			// (datetime.go). The 12-hour switch lived under Display & theme.
			ID: "datetime", Title: "Date & time", Glyph: "clock",
			Subtitle: "The clock, your time zone and how dates read",
			Rows:     dateTimeSettingsRows(),
		},
		{
			// The looks: themes, Home, wallpaper, glass, colours and motion. Its
			// id stays "display" for the old links; the screen itself has its
			// own Display page above (displaysettings.go).
			ID: "display", Title: "Theme & look", Glyph: "palette",
			Subtitle: "Themes, Home, wallpaper, colours and motion",
			Rows: []setRow{
				{
					ID: "themes", Label: "Theme presets", Kind: setKindAction,
					// Its last tab is the Experience packs screen (themetabs.go),
					// which also has a Quick Settings tile and a Tools entry; the
					// separate "Experience pack" row it replaced was a second door
					// to the same place.
					Detail: setStatic("Colours, total conversions, consoles and themes"),
					Value:  setThemeName,
					Open:   setOpenScene("ThemePresets"),
				},
				// The accent alone, over any theme (menucolour.go).
				menuColourRow(),
				// One press takes the accent from the Home wallpaper (wallpaper_accent.go).
				matchWallpaperRow(),
				// Palettes, the page / surface / text / ring colours over any
				// theme, and Reset colours; A on each opens the RGB picker
				// (colourpick_theme.go, colourpick.go).
				colourPaletteRow(),
				colourOverrideRow(colourSlotBackground),
				colourOverrideRow(colourSlotSurface),
				colourOverrideRow(colourSlotText),
				colourOverrideRow(colourSlotFocus),
				themeContrastRow(),
				colourResetRow(),
				// Console names by region and icon packs from the card
				// (consolenames.go, iconpacks.go).
				consoleNamesRow(),
				iconPackRow(),
				{
					// Which Home: the shipped dashboard, the Hero grid, or one of
					// the two that read the homeTiles list — a carousel and the
					// widgets you arrange (home_edit.go). A opens the list with a
					// line on each; Left/Right step through them.
					ID: "homeLayout", Label: "Home layout", Kind: setKindChoice,
					Detail:     setStatic("Tabs, Standard, Hero grid, a carousel or widgets you arrange"),
					Options:    setHomeLayoutOptions,
					Current:    func(c *Config) int { return homeArrangementChoiceIndex(homeArrangement(c)) },
					Sheet:      setHomeLayoutOptions,
					SheetValue: setHomeLayoutValue,
					Choose: func(c *Config, value string) {
						homeSetArrangement(c, value)
						setToast("Home layout: " + homeArrangementChoiceLabel(value))
					},
				},
				// The Tabs Home's own rows: its arranging sheet and whether it
				// opens on the tab it was left on (hometabs_edit.go). Shown only
				// on that layout, where they stand in for Edit Home.
				homeTabsSettingsRow(),
				// Start on: last used or a fixed tab; it replaced Remember
				// last tab here (hometabs_start.go).
				homeTabsStartRow(),
				// The main-menu look (homelook.go): the tab strip's
				// place, greyed covers but the selected one, edge fades.
				homeTabsPositionRow(),
				homeDimArtRow(),
				listEdgeFadeRow(),
				homeTabsGridRingRow(), // hometabs_tools.go
				{
					// Home's edit mode from here (home_edit.go): it opens Home
					// first, switching to Widgets when Home is not a tile layout.
					ID: "homeEdit", Label: "Edit Home", Kind: setKindAction,
					Visible: func(c *Config) bool { return !homeTabsOnTabs(c) },
					Detail: func(*Config) string {
						if hintsUseKeyboard() {
							return "Move, resize, add and remove Home tiles — Q on Home"
						}
						return "Move, resize, add and remove Home tiles — L2 on Home"
					},
					Open: homeEditOpen,
				},
				{
					ID: "community", Label: "Community themes", Kind: setKindAction,
					Detail: setStatic("Browse and install themes from the gallery"),
					Open:   openThemeCommunityPanel,
				},
				// Installed gallery themes follow new versions (themeupdate.go).
				themeAutoUpdateRow(),
				{
					ID: "wallpaper", Label: "Wallpaper", Kind: setKindAction,
					Detail: setStatic("A picture under the glass on every screen"),
					Value:  setWallpaperName,
					Open: func(*Config) {
						wpOpen = true
						initWallpaperPicker()
					},
				},
				// A GIF wallpaper plays unless this is off (gifwall.go).
				wallpaperAnimateRow(),
				// Show an FPS counter overlay (fps_counter.go).
				fpsCounterRow(),
				// The Home clock widget's digital or analog face (home_clock_face.go).
				homeClockFaceRow(),
				// A theme brings the wallpaper made for it (themewallpapers.go).
				themeWallpapersRow(),
				// Glass or a picture as the device powers off (shutdownscreen.go).
				shutdownScreenRow(),
				shutdownPictureRow(),
				{
					ID: "contrast", Label: "High contrast", Kind: setKindToggle,
					Detail: setStatic("Black and white with a yellow focus ring"),
					Get:    func(*Config) bool { return a11y.highContrast },
					Set:    setHighContrast,
				},
				{
					ID: "reduceTransparency", Label: "Reduce transparency", Kind: setKindToggle,
					Detail: setStatic("Makes every glass tile, row, sheet and chip opaque, so wallpaper and background motion cannot show through them."),
					Get:    func(*Config) bool { return a11y.reduceTransparency },
					Set:    setReduceTransparency,
				},
				{
					ID: "increaseContrast", Label: "Increase contrast", Kind: setKindToggle,
					Detail: setStatic("Strengthens glass edges, widens focus outlines and keeps text at 7:1 or better on the surfaces it sits on."),
					Get:    func(*Config) bool { return a11y.increaseContrast },
					Set:    setIncreaseContrast,
				},
				{
					ID: "motion", Label: "Reduce motion", Kind: setKindToggle, Quiet: true,
					Detail: setStatic("Calmer transitions; easier on the battery"),
					Get:    effectiveReducedMotion,
					Set:    setQSWrite(qsActionReducedMotion),
				},
				// Comfy / Snappy / Off; Off is Reduce motion (motionspeed.go).
				animSpeedRow(),
				// None / Fade in / Swipe up / Swipe down / TV static
				// (screentransition.go).
				screenTransitionRow(),
				{
					ID: "livebg", Label: "Living background", Kind: setKindToggle,
					Detail: setStatic("Colours drift with the time of day and the weather"),
					Get:    func(c *Config) bool { return c.Variables.DynamicBg },
					Set: func(c *Config, on bool) {
						setStoreBool(c, "dynamicBg", on)
						setToast("Living background: " + setOnOff(on))
					},
				},
				// Classic or realistic, Liquid Glass-style panes (glass_real.go).
				glassStyleRow(),
				// How solid the glass and the selection pill are (colourpick_theme.go).
				glassOpacityRow(),
				// The water under the glass, and tilt where the device can feel
				// it (liquidbg.go).
				liquidLevelRow(),
				liquidTiltRow(),
				// How the focus ring slides and swings to the next button, on
				// every screen (homefocusglide.go).
				focusBounceRow(),
				// Light & dark by time of day: the switch, the two themes and the
				// two times they start (themeschedule.go).
				themeScheduleToggleRow(),
				seasonalThemeRow(),
				themeScheduleThemeRow(true),
				themeScheduleThemeRow(false),
				themeScheduleTimeRow(true),
				themeScheduleTimeRow(false),
				// The panel's picture (contrast, saturation, exposure, colour
				// temperature) moved to Display (displaysettings.go).
				// The 12-hour clock moved to Date & time (datetime.go).
				setColourRow("buttonColor", "Button colour", "A tint under every button · A picks any colour"),
				setColourRow("labelColor", "Label colour", "Text on buttons and labels · A picks any colour"),
				setColourRow("inputColor", "Input colour", "The wash under text fields · A picks any colour"),
				{
					ID: "a11y", Label: "More accessibility", Kind: setKindAction,
					Detail: setStatic("Button remapping, one-handed mode, colour filters"),
					Open:   openAccessibilityPanel,
				},
			},
		},
		{
			// Every accessibility setting as an ordinary page, so the modal is
			// no longer the only way in (a11y_settings.go).
			ID: a11ySettingsSection, Title: "Accessibility", Glyph: "user",
			Subtitle: "Text, contrast, audio and controls, on every screen",
			Rows:     a11ySettingsRows(),
		},
		{
			ID: "sound", Title: "Sound & haptics", Glyph: "music",
			Subtitle: "Volume, interface sounds and vibration",
			Rows: []setRow{
				setSliderRow("volume", "Volume", "The device's speaker and headphone level", 0),
				volumeLimitRow(),
				volumeNightCapRow(),
				// Virtual surround for what JukaHub plays (spatial_ui.go).
				spatialSettingsRow(),
				{
					// The keys and the setter are sound.go's; the switch plays
					// its own click once the sounds are back on, so the hub
					// stays quiet.
					ID: "uiSounds", Label: "Interface sounds", Kind: setKindToggle, Quiet: true,
					Detail: setStatic("Soft clicks as you move and press"),
					Get:    setUISoundsOn,
					Set: func(c *Config, on bool) {
						pct := setUISoundLevel(c)
						if on && pct == 0 {
							pct = 100
						}
						bootSfxSetPrefs(c, on, pct)
						saveUserConfigDebounced(userConfigFromVariables(c))
						if on {
							PlayToggleSound()
						}
					},
				},
				{
					ID: "uiSoundLevel", Label: "Interface sound level", Kind: setKindChoice, Quiet: true,
					Detail: func(c *Config) string {
						if !setUISoundsOn(c) {
							return "Turn Interface sounds on to use it"
						}
						return "How loud the clicks are; media keeps its own volume"
					},
					Disabled: func(c *Config) bool { return !setUISoundsOn(c) },
					Options:  func(*Config) []setOption { return setLevelOptions(10) },
					Current:  func(c *Config) int { return setNearestStop(setLevelOptions(10), setUISoundLevel(c)) },
					Choose: func(c *Config, value string) {
						pct, err := strconv.Atoi(value)
						if err != nil {
							return
						}
						bootSfxSetPrefs(c, setUISoundsOn(c), pct)
						saveUserConfigDebounced(userConfigFromVariables(c))
						// A click at the new level, so the step can be heard.
						PlayNavSound()
					},
				},
				{
					// The sound a notification plays: the sound family's choice, or
					// the by-event error/success tocks when nothing is stored.
					ID: "notifSound", Label: "Notification sound", Kind: setKindChoice, Quiet: true,
					Detail: func(c *Config) string {
						if !setUISoundsOn(c) {
							return "Turn Interface sounds on to use it"
						}
						return "Which sound a notification plays: a preset, a track of your own, or by event for the error and success tocks"
					},
					Disabled: func(c *Config) bool { return !setUISoundsOn(c) },
					Options:  func(*Config) []setOption { return notifSoundOptions() },
					Current:  func(c *Config) int { return notifSoundOptionIndex(notifSoundIn(c)) },
					Value:    func(c *Config) string { return notifSoundOptionLabel(notifSoundIn(c), "By event") },
					// A opens the whole list, music included; Left/Right keeps
					// stepping the presets.
					Sheet:      func(*Config) []setOption { return soundChoiceSheetOptions("By event") },
					SheetValue: func(c *Config) string { return soundChoiceSheetValue(notifSoundIn(c)) },
					Choose: func(c *Config, value string) {
						if value == soundMusicPickID {
							soundMusicPickOpen(c, notifSoundKey)
							return
						}
						notifSoundSet(c, value)
						saveUserConfigDebounced(userConfigFromVariables(c))
					},
				},
				{
					// Its own level, so a message is heard over a game's music
					// without the interface clicks getting louder as well
					// (sound.go's notifVolumeKey).
					ID: "notifVolume", Label: "Notification volume", Kind: setKindChoice, Quiet: true,
					Detail: func(c *Config) string {
						if !setUISoundsOn(c) {
							return "Turn Interface sounds on to use it"
						}
						return "How loud a notification is; the interface clicks keep their own level"
					},
					Disabled: func(c *Config) bool { return !setUISoundsOn(c) },
					Options:  func(*Config) []setOption { return setLevelOptions(0) },
					Current:  func(c *Config) int { return setNearestStop(setLevelOptions(0), notifVolumePercent()) },
					Choose: func(c *Config, value string) {
						pct, err := strconv.Atoi(value)
						if err != nil {
							return
						}
						notifVolumeSetPrefs(c, pct)
						saveUserConfigDebounced(userConfigFromVariables(c))
						// Heard at the new level, with the sound a notification
						// would use.
						notifPlayChatNote(c)
					},
				},
				{
					ID: "trophySound", Label: "Trophy sound", Kind: setKindChoice, Quiet: true,
					Detail: func(c *Config) string {
						if !setUISoundsOn(c) {
							return "Turn Interface sounds on to use it"
						}
						return "Which sound the trophy chime plays: a preset, a track of your own, or empty for the tier chime"
					},
					Disabled:   func(c *Config) bool { return !setUISoundsOn(c) },
					Options:    func(*Config) []setOption { return notifSoundOptions() },
					Current:    func(c *Config) int { return notifSoundOptionIndex(trophySoundIn(c)) },
					Value:      func(c *Config) string { return notifSoundOptionLabel(trophySoundIn(c), "Tier chime") },
					Sheet:      func(*Config) []setOption { return soundChoiceSheetOptions("Tier chime") },
					SheetValue: func(c *Config) string { return soundChoiceSheetValue(trophySoundIn(c)) },
					Choose: func(c *Config, value string) {
						if value == soundMusicPickID {
							soundMusicPickOpen(c, trophySoundKey)
							return
						}
						trophySoundSet(c, value)
						saveUserConfigDebounced(userConfigFromVariables(c))
					},
				},
				{
					ID: "startupSound", Label: "Startup & shutdown sound", Kind: setKindToggle, Quiet: true,
					Detail: func(c *Config) string {
						if !setUISoundsOn(c) {
							return "Turn Interface sounds on to use it"
						}
						if quietModeOn() || quietModeFromConfig(c) {
							return "Quiet Mode is on: no chimes until it is off"
						}
						return "A chime when JukaHub starts and closes"
					},
					// bootChimeOn also answers false under Quiet Mode, so the
					// row is greyed then too: a live switch reading Off that
					// cannot be turned on (every press stored "on" and still
					// showed Off) looked broken.
					Disabled: func(c *Config) bool {
						return !setUISoundsOn(c) || quietModeOn() || quietModeFromConfig(c)
					},
					Get: bootChimeOn,
					Set: func(c *Config, on bool) {
						setStoreBool(c, bootChimeEnabledKey, on)
						saveUserConfigDebounced(userConfigFromVariables(c))
						if on {
							bootChimePreview(c)
						}
					},
				},
				// Music under the menus (bgmusic.go): the switch, which music,
				// a chosen file or folder, how loud, and a skip for the library.
				{
					ID: "bgMusic", Label: "Background music", Kind: setKindToggle,
					Detail: bgmStatus,
					Get:    bgmEnabledIn,
					Set: func(c *Config, on bool) {
						bgmSetPrefs(c, on, bgmSourceIn(c), bgmVolumeIn(c))
					},
				},
				{
					ID: "bgMusicSource", Label: "Music", Kind: setKindChoice,
					Detail: func(c *Config) string {
						if !bgmEnabledIn(c) {
							return "Turn Background music on to use it"
						}
						return "Built-in songs, your Synth song or music you choose"
					},
					Disabled: func(c *Config) bool { return !bgmEnabledIn(c) },
					Options:  bgmSourceOptions,
					Current:  bgmSourceIndex,
					Choose: func(c *Config, value string) {
						if value == bgmSrcSelected && bgmSelectedPathIn(c) == "" {
							bgmPickBegin(c)
							return
						}
						bgmSetPrefs(c, true, value, bgmVolumeIn(c))
					},
					Sheet:      bgmSourceOptions,
					SheetValue: bgmSourceIn,
					SheetTitle: "Background music",
				},
				{
					ID: "bgMusicPick", Label: "Choose music file or folder", Kind: setKindAction,
					Detail: func(c *Config) string {
						if path := bgmSelectedPathIn(c); path != "" {
							return path
						}
						return "Use a song or shuffle a folder, including its subfolders"
					},
					Value: func(c *Config) string {
						if path := bgmSelectedPathIn(c); path != "" {
							return filepath.Base(path)
						}
						return "Choose"
					},
					Open: func(c *Config) { bgmPickBegin(c) },
				},
				{
					ID: "bgMusicVolume", Label: "Music level", Kind: setKindChoice, Clamp: true,
					Detail: func(c *Config) string {
						if !bgmEnabledIn(c) {
							return "Turn Background music on to use it"
						}
						return "Kept low under the menus; media keeps its own volume"
					},
					Disabled: func(c *Config) bool { return !bgmEnabledIn(c) },
					Options:  func(*Config) []setOption { return setLevelOptions(10) },
					Current:  func(c *Config) int { return setNearestStop(setLevelOptions(10), bgmVolumeIn(c)) },
					Choose: func(c *Config, value string) {
						if pct, err := strconv.Atoi(value); err == nil {
							bgmSetPrefs(c, true, bgmSourceIn(c), pct)
						}
					},
				},
				{
					ID: "bgMusicSkip", Label: "Next song", Kind: setKindAction,
					Detail: func(c *Config) string {
						if bgmSourceIn(c) == bgmSrcSelected {
							return "Next folder song, or restart the selected file"
						}
						return "Skip to another song from your library"
					},
					Visible: func(c *Config) bool {
						src := bgmSourceIn(c)
						return bgmEnabledIn(c) && (src == bgmSrcLibrary || src == bgmSrcSelected)
					},
					Open: func(*Config) {
						bgmSkip()
						setToast("Next song")
					},
				},
				{
					ID: "vibration", Label: "Vibration", Kind: setKindToggle,
					Detail:  setStatic("A short buzz when you navigate and press"),
					Visible: func(*Config) bool { return hapticsAvailable() },
					Get:     hapticsConfiguredOn,
					Set: func(c *Config, on bool) {
						setStoreBool(c, hapticsVariable, on)
						hapticsSetEnabled(on)
						if on {
							playHaptic(hapticTogglePulse)
						}
					},
				},
				setVibrationLevelRow(),
				// The stick lights (and their mic mode) have their own section
				// now: Stick lights, below Controls (ledsettings.go).
				{
					ID: "audio", Label: "Audio output & equalizer", Kind: setKindAction,
					Detail: setStatic("Output device, EQ presets and loudness"),
					Open:   openMusicSettingsPanel,
				},
			},
		},
		{
			ID: "network", Title: "Network", Glyph: "wifi",
			Subtitle: "Wi-Fi, VPN, radios and your phone",
			Rows: []setRow{
				{
					ID: "wifi", Label: "Wi-Fi", Kind: setKindAction,
					Detail: setStatic("Networks, passwords and signal"),
					Open:   wifiScrOpen,
				},
				// The handheld's own Wi-Fi network (hotspot.go): Tools → Hotspot.
				hotspotSettingsRow(),
				// The WireGuard VPN (vpn.go): the switch, the configuration,
				// what goes through it, and how the tunnel is doing.
				vpnToggleRow(),
				vpnProfileRow(),
				vpnRouteRow(),
				vpnStatusRow(),
				// Tailscale (tailscaled.go): reach the handheld from anywhere.
				tailscaledSettingsRow(),
				// Which servers turn names into addresses (dnschanger.go): the
				// network's own, a public service or servers of your own, and
				// a timing of each from here.
				dnsChoiceRow(),
				dnsCustomRow(),
				dnsFastestRow(),
				{
					ID: "bluetooth", Label: "Bluetooth", Kind: setKindToggle, Quiet: true,
					Detail:  setStatic("Headphones and controllers"),
					Visible: setQSAvailable(qsActionBluetooth),
					Get:     setQSRead(qsActionBluetooth),
					Set:     setQSWrite(qsActionBluetooth),
				},
				{
					// Pairing, connecting and forgetting (bluetooth_devices_ui.go).
					ID: "btdevices", Label: "Bluetooth devices", Kind: setKindAction,
					Detail:  setStatic("Pair controllers for games and Remote Play, and headphones"),
					Visible: func(*Config) bool { return btDevicesAvailable() },
					Value:   btSettingsValue,
					Open:    btScreenOpen,
				},
				{
					ID: "airplane", Label: "Airplane mode", Kind: setKindToggle, Quiet: true,
					Detail:  setStatic("Turns every radio off; back on as you left them"),
					Visible: setQSAvailable(qsActionAirplane),
					Get:     setQSRead(qsActionAirplane),
					Set:     setQSWrite(qsActionAirplane),
				},
				{
					ID: "lanplay", Label: "LAN play", Kind: setKindToggle, Quiet: true,
					Detail: setStatic("Offer local multiplayer in the game library"),
					Get:    netplayEnabled,
					Set:    setQSWrite(qsActionNetplay),
				},
				{
					ID: "companion", Label: "Phone companion", Kind: setKindAction,
					Detail: setStatic("Type, send files and control JukaHub from your phone"),
					Open:   func(*Config) { openCompanionOverlay() },
				},
				companionAddressRow(),
				{
					// Mail accounts and calendar links (mailcal_ui.go): the
					// same page as Tools → Email & calendar.
					ID: "mailcal", Label: "Email & calendar", Kind: setKindAction,
					Detail: setStatic("Mail accounts, calendars and reminders"),
					Open:   mailcalOpenSettings,
				},
				// Games on a NAS or a PC at home (nas_ui.go).
				nasSettingsRow(),
				// The other way round: the card as a drive on a computer,
				// over WebDAV (davshare_ui.go).
				davShareSettingsRow(),
				// A cable to a computer opens the SD card there (MTP,
				// usbmtp.go). Handheld only.
				usbMtpSettingRow(),
				// The same cable carries a little network to the Phone
				// Companion page (usbnet.go); shown while file transfer is on.
				usbNetSettingRow(),
				// Or lends it the card as a plain USB drive, with JukaHub
				// closed meanwhile (usbstorage.go). Handheld only.
				usbStorageSettingRow(),
				// Or turns the handheld into a USB controller for it
				// (usbpad_ui.go). Handheld only.
				usbPadSettingRow(),
				{
					ID: "nettools", Label: "Servers & network tools", Kind: setKindAction,
					Detail: setStatic("FTP and SSH servers, speed test and lookups"),
					Open:   netToolsOpen,
				},
				// The web builder's receiver (livebuilder.go): off on the
				// handheld until switched on, off again after 30 idle minutes.
				// The pairing code is shown here and nowhere else.
				{
					ID: "liveBuilder", Label: "Live Builder", Kind: setKindToggle,
					Detail: liveBuilderSettingDetail,
					Get:    liveBuilderSettingOn,
					Set:    liveBuilderSettingSet,
				},
				{
					ID: "liveBuilderNewCode", Label: "New pairing code", Kind: setKindAction,
					Detail:  setStatic("The current code stops working; type the new one into the builder"),
					Visible: liveBuilderSettingOn,
					Open:    liveBuilderNewCode,
				},
				{
					ID: "liveBuilderPending", Label: "Design waiting for approval", Kind: setKindAction,
					Detail:  liveBuilderPendingDetail,
					Visible: liveBuilderPendingVisible,
					Open:    liveBuilderShowApproval,
				},
				// Every device and cloud the saves follow, set up with one
				// code (synchub.go).
				{
					ID: "syncHub", Label: "Sync", Kind: setKindAction,
					Detail: setStatic("Your saves on every JukaHub and cloud — one code sets them up"),
					Value:  syncHubSettingValue,
					Open:   ssyncOpenScreen,
				},
				// Your other JukaHubs on this Wi-Fi (peer.go): pairing, save
				// sync, handoff and Nearby. Everything is off until switched on
				// (pairing from Sync switches it on).
				{
					ID: "peerDevices", Label: "Nearby devices", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if peerSettingEnabled(c) {
							return "Visible on this Wi-Fi as " + peerDeviceName() + " · pair, sync saves, continue games"
						}
						return "Off: invisible on the network, except while Sync is open or pairing"
					},
					Get: peerSettingEnabled,
					Set: peerSettingSetEnabled,
				},
				{
					ID: "peerName", Label: "Device name", Kind: setKindAction,
					Detail: setStatic("How your other JukaHubs see this one"),
					Value:  func(*Config) string { return peerDeviceName() },
					Open:   peerOpenRenamePrompt,
				},
				{
					ID: "peerPaired", Label: "Paired devices", Kind: setKindAction,
					Detail: setStatic("Pair with a code shown on both screens, or forget a device"),
					Value:  peerPairedSummary,
					Open:   peerDevicesOpen,
				},
				{
					ID: "nearbyShare", Label: "Share what I'm playing", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if !peerSettingEnabled(c) {
							return "Turn Nearby devices on to use it"
						}
						return "Others on this Wi-Fi see your game and can check which of theirs you have — not your list"
					},
					Disabled: func(c *Config) bool { return !peerSettingEnabled(c) },
					Get:      nearbySettingShare,
					Set:      nearbySettingSetShare,
				},
				{
					// Greyed with Nearby devices off, so the line says why, as
					// Share what I'm playing does.
					ID: "hoffOffers", Label: "Continue from other devices", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if !peerSettingEnabled(c) {
							return "Turn Nearby devices on to use it"
						}
						return "Home offers to pick up what you were doing on a paired device"
					},
					Disabled: func(c *Config) bool { return !peerSettingEnabled(c) },
					Get:      hoffSettingOffers,
					Set:      hoffSettingSetOffers,
				},
				{
					ID: "hoffSettings", Label: "Bring my settings along", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if !peerSettingEnabled(c) {
							return "Turn Nearby devices on to use it"
						}
						return "Theme, text size and clock travel with a handoff when both devices allow it"
					},
					Disabled: func(c *Config) bool { return !peerSettingEnabled(c) },
					Get:      hoffSettingShareSettings,
					Set:      hoffSettingSetShareSettings,
				},
			},
		},
		{
			ID: "keyboard", Title: "Keyboard", Glyph: "keyboard",
			Subtitle: "The on-screen keyboard",
			Rows: []setRow{
				{
					ID: "vk", Label: "On-screen keyboard", Kind: setKindAction,
					Detail: setStatic("Languages, word suggestions and voice typing"),
					Open:   vkOpenSettings,
				},
				{
					ID: "slowRepeat", Label: "Slower key repeat", Kind: setKindToggle,
					Detail: setStatic("A held direction moves across the keys more calmly"),
					Get:    func(*Config) bool { return a11y.slowRepeat },
					Set: func(c *Config, on bool) {
						a11y.slowRepeat = on
						a11ySave(c)
						setToast("Slower key repeat: " + setOnOff(on))
					},
				},
			},
		},
		{
			// Juka's voice, voice shortcuts, the game assistant and voice
			// typing (voiceai_settings.go).
			ID: voiceAISettingsSection, Title: "Voice & AI", Glyph: "mic",
			Subtitle: "Juka's voice, voice shortcuts and the game assistant",
			Rows:     voiceAISettingsRows(),
		},
		{
			// Stick calibration, control profiles, D-pad modes and Local play
			// (inmap_settings.go), with the game hotkeys after the in-game
			// chords (gamehotkeys.go).
			ID: "controls", Title: "Controls", Glyph: "gamepad",
			Subtitle: "Stick calibration, profiles and D-pad modes",
			Rows:     gameHotkeysInsertRows(inmapSettingsRows()),
		},
		{
			// The LEDs around the analog sticks: on/off, what they show, colour,
			// effect and brightness (ledsettings.go).
			ID: ledSettingsSection, Title: "Stick lights", Glyph: "sparkles",
			Subtitle: "Colour, effect and brightness of the stick LEDs",
			Rows:     ledSettingsRows(),
		},
		{
			ID: "media", Title: "Media & playback", Glyph: "video",
			Subtitle: "Video quality, content blocking and downloads",
			Rows: append([]setRow{
				{
					ID: "resolution", Label: "Playback resolution", Kind: setKindChoice,
					Detail:  setStatic("The highest quality a stream starts at"),
					Options: setResolutionOptions,
					Current: setResolutionCurrent,
					Choose: func(c *Config, value string) {
						setStoreString(c, "playbackResolution", value)
					},
				},
				{
					ID: "subtitles", Label: "Subtitle language", Kind: setKindChoice,
					Detail:     setStatic("Used when CC is on · A lists them all"),
					Options:    func(*Config) []setOption { return setSubtitleQuickOptions() },
					Current:    setSubtitleCurrent,
					Sheet:      func(*Config) []setOption { return setSubtitleAllOptions() },
					SheetValue: func(c *Config) string { return strings.TrimSpace(c.Variables.SubtitleLanguage) },
					SheetTitle: "Subtitle language",
					Value: func(c *Config) string {
						return setSubtitleLabel(c.Variables.SubtitleLanguage)
					},
					Choose: func(c *Config, value string) {
						setStoreString(c, "subtitleLanguage", value)
					},
				},
				{
					// A film with several audio tracks starts in this language
					// when it has it (videotracks.go); the player's sheet still
					// switches per film.
					ID: "audioLanguage", Label: "Audio language", Kind: setKindChoice,
					Detail:     setStatic("Films with several tracks start in it · A lists them all"),
					Options:    func(*Config) []setOption { return setAudioQuickOptions() },
					Current:    func(*Config) int { return setAudioCurrent(videoAudioLanguage()) },
					Sheet:      func(*Config) []setOption { return setAudioAllOptions() },
					SheetValue: func(*Config) string { return videoAudioLanguage() },
					SheetTitle: "Audio language",
					Value: func(*Config) string {
						return setAudioLabel(videoAudioLanguage())
					},
					Choose: func(c *Config, value string) {
						videoSetAudioLanguage(c, value)
						setToast("Audio language: " + setAudioLabel(value))
					},
				},
				{
					ID: "downloads", Label: "Downloads", Kind: setKindAction,
					Detail: setStatic("Videos and music saved for offline"),
					Open:   mediaOpenDownloads,
				},
				// Cap download bandwidth (downloadthrottle.go).
				downloadSpeedLimitSettingsRow(),
				{
					ID: "videoSites", Label: "Video sites", Kind: setKindInfo,
					Detail: setStatic("Sites yt-dlp is known to read. Links to other sites work too; this is just what JukaHub recognises for labels."),
					Value:  videoSiteSummary,
				},
				{
					// A lists the built-in sites not yet added; the list is a sheet,
					// so no press adds or removes an entry without showing it first.
					ID: "videoSiteAdd", Label: "Add a video site", Kind: setKindAction,
					Detail: func(c *Config) string {
						if len(videoSiteAddOptions(c)) == 0 {
							return "Every built-in site is already in your list · type a domain below to add another"
						}
						return "A lists the built-in sites; pick one to remember it. Plugins can add their own sites in plugin.json."
					},
					Value: func(c *Config) string {
						if n := len(videoSiteAddOptions(c)); n > 0 {
							return itoa(n) + " to add"
						}
						return "None left"
					},
					Disabled: func(c *Config) bool { return len(videoSiteAddOptions(c)) == 0 },
					Open:     videoSiteAddOpen,
				},
				{
					ID: "videoDomain", Label: "Type a video domain", Kind: setKindAction,
					Detail: setStatic("Enter a domain on the keyboard. It is saved in your settings and appears in Entertainment → Other Videos."),
					Open:   func(*Config) { vkOpenVideoDomain() },
				},
				{
					// Only the domains the user typed are listed, and removing one
					// happens only after it is picked from that list.
					ID: "videoSiteRemove", Label: "Remove a video domain", Kind: setKindAction,
					Detail: func(c *Config) string {
						if len(videoCustomSites(c)) == 0 {
							return "No domains of your own yet · type one above, or add a built-in site"
						}
						return "A lists the domains you typed; pick one to remove it. The built-in list stays."
					},
					Value: func(c *Config) string {
						return itoa(len(videoCustomSites(c))) + " saved"
					},
					Disabled: func(c *Config) bool { return len(videoCustomSites(c)) == 0 },
					Open:     videoSiteRemoveOpen,
				},
				{
					ID: "keepWatched", Label: "Keep fully watched videos", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if mediaKeepWatchedEnabled(c) {
							return "A video downloaded while you watch stays in Downloads"
						}
						return "Off: a watched download is deleted when it ends"
					},
					Get: mediaKeepWatchedEnabled,
					Set: func(c *Config, on bool) {
						mediaSetKeepWatched(c, on)
						setToast("Keep fully watched videos: " + setOnOff(on))
					},
				},
				{
					// Off by default: a playing full-screen video is not
					// interrupted (videonotif.go).
					ID: "notifyDuringVideo", Label: "Notifications during videos", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if videoNotifEnabled(c) {
							return "Alerts and chat messages appear over a full-screen video"
						}
						return "Off: alerts wait in the bell until the video stops"
					},
					Get: videoNotifEnabled,
					Set: func(c *Config, on bool) {
						setStoreBool(c, videoNotifKey, on)
						setToast("Notifications during videos: " + setOnOff(on))
					},
				},
				{
					// The crowd's dislike count under a YouTube player's title,
					// from Return YouTube Dislike (videodislikes.go). On by
					// default; off also stops the video id being sent there.
					ID: "showDislikes", Label: "Show dislike counts", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if videoDislikesEnabledIn(c.Variables.Custom) {
							return "The crowd's dislike count appears under a YouTube video's title (Return YouTube Dislike)"
						}
						return "Off: nothing is sent to Return YouTube Dislike"
					},
					Get: func(c *Config) bool { return videoDislikesEnabledIn(c.Variables.Custom) },
					Set: func(c *Config, on bool) {
						videoDislikesSetEnabled(c, on)
						setToast("Show dislike counts: " + setOnOff(on))
					},
				},
				// "Open books with": shown while KOReader is on the card
				// (koreader.go).
				koreaderSettingsRow(),
				{
					ID: "decoder", Label: "Audio and video decoding", Kind: setKindInfo,
					Detail: setStatic("Built into JukaHub; nothing to install"),
					Value:  setStatic("ffmpeg"),
				},
			}, append(contentBlockSettingsRows(), incognitoSettingsRows()...)...),
		},
		{
			ID: "games", Title: "Games & emulators", Glyph: "rom",
			Subtitle: "Buttons, previews and emulator care",
			Rows: []setRow{
				{
					// Accessibility's button layout swaps on top of this switch
					// (a11ySwapButton), so with both on A and B are back where
					// they were and this row alone seemed not to work; the
					// line says so.
					ID: "swapAB", Label: "Swap A and B", Kind: setKindToggle,
					Detail: func(*Config) string {
						if a11y.swapAB {
							return "Accessibility's button layout swaps A and B too; both on cancel out"
						}
						return "For pads that put confirm on the other button; ports and OldBits games that use SDL get it too"
					},
					Get: abButtonsSwapped,
					Set: func(c *Config, on bool) {
						setStoreBool(c, "swapABButtons", on)
						if on {
							setToast("A and B swapped")
						} else {
							setToast("A and B are back in their usual places")
						}
					},
				},
				{
					// The TrimUI firmware mirrors X and Y the same way it mirrors A
					// and B, so the switch starts on there (xyButtonsSwapped);
					// elsewhere it is for a pad with Nintendo-style labels.
					ID: "swapXY", Label: "Swap X and Y", Kind: setKindToggle,
					Detail: func(*Config) string {
						if a11y.swapXY {
							return "Accessibility's button layout swaps X and Y too; both on cancel out"
						}
						if P().IsHandheld() {
							return "On by default here: the firmware reports X and Y mirrored"
						}
						return "For pads that print X and Y the other way round"
					},
					Get: xyButtonsSwapped,
					Set: func(c *Config, on bool) {
						setStoreBool(c, "swapXYButtons", on)
						if on {
							setToast("X and Y swapped")
						} else {
							setToast("X and Y are back in their usual places")
						}
					},
				},
				// Recent games side by side, each where it was left (gameswitcher.go).
				gameSwitcherSettingsRow(),
				// A copy of each game's safe saves while it runs (savetimeline.go).
				saveTimelineSettingsRow(),
				// Where games, BIOS files and saves live, and one BIOS set for
				// every emulator (libfolders_ui.go); a handheld's card on a
				// computer (libportable.go).
				libFoldersSettingsRow(),
				portableCardSettingsRow(),
				// Last played, All games, genres… on Home's Collections tab (autocoll.go).
				autoCollSettingsRow(),
				// NextUI's Collections/*.txt, both ways (collections_nextui.go).
				colNextuiSettingsRow(),
				// "The Legend of Zelda" sorts under L (libsort_articles.go).
				librarySortArticlesSettingsRow(),
				{
					ID: "snaps", Label: "Video snaps", Kind: setKindToggle,
					Detail: func(*Config) string {
						with, _, known := snapClipCount()
						switch {
						case !known:
							return "A clip of the focused game · counting clips…"
						case with == 0:
							return "A clip of the focused game · none on the card yet"
						case with == 1:
							return "A clip of the focused game · 1 game has one"
						}
						return "A clip of the focused game · " + strconv.Itoa(with) + " games have one"
					},
					Get: snapPreviewEnabled,
					Set: func(c *Config, on bool) {
						applySnapPreviewEnabled(c, on)
						setToast("Video snaps: " + setOnOff(on))
					},
				},
				{
					ID: "osd", Label: "In-game overlay", Kind: setKindChoice,
					Detail: setStatic("RetroArch's on-screen notifications and counters"),
					Options: func(*Config) []setOption {
						out := make([]setOption, 0, len(osdPresetOrder))
						for _, p := range osdPresetOrder {
							label := osdPresetLabel(p)
							if label != "" {
								label = strings.ToUpper(label[:1]) + label[1:]
							}
							out = append(out, setOption{Value: p, Label: label})
						}
						return out
					},
					Current: func(c *Config) int {
						cur := osdPresetForConfig(c)
						for i, p := range osdPresetOrder {
							if p == cur {
								return i
							}
						}
						return -1
					},
					Choose: func(c *Config, value string) {
						label := setOSDPresetChoice(c, value)
						syncVariableOverrides(c)
						applyOSDPresetToFoundConfig(osdPresetForConfig(c))
						setToast("In-game overlay: " + label)
					},
				},
				// Volume, brightness, low battery and notifications drawn
				// into RetroArch and PPSSPP by JukaHub (ingamehud.go).
				ingameHUDSettingsRow(),
				{
					// RetroArch's picture for JukaHub launches; a game can
					// override it in its options sheet (videofilter.go).
					ID: "videoFilter", Label: "Video filter", Kind: setKindChoice,
					Detail:  videoFilterSettingDetail,
					Options: videoFilterSettingOptions,
					Current: videoFilterSettingIndex,
					Choose:  func(c *Config, value string) { setToast(videoFilterSettingChoose(c, value)) },
				},
				{
					ID: "coreUpdate", Label: "Emulator updates", Kind: setKindChoice,
					Detail:  coreUpdateModeDetail,
					Visible: coreUpdateModeVisible,
					Options: coreUpdateModeOptions,
					Current: coreUpdateModeIndex,
					Choose:  func(c *Config, value string) { setToast(coreUpdateModeChoose(c, value)) },
				},
				// "Download quiet hours" (background_quiet.go): pause artwork,
				// theme and emulator updates during a nightly window.
				backgroundQuietHoursRow(),
				// RetroArch on JukaHub's private glibc for the newest cores
				// (ra_glibc.go); 64-bit TrimUI handhelds only.
				raGlibcSettingsRow(),
				// "Ask which emulator" (emupicker.go) and "Get more cores"
				// (emumorecores.go).
				emuPickAskSettingsRow(),
				emuMoreCoresSettingsRow(),
				{
					// PS Remote Play's helpers, fetched in the background
					// while they are missing (psremote_helpers_bg.go).
					ID: "remotePlayAuto", Label: "Download Remote Play automatically", Kind: setKindToggle,
					Visible: func(*Config) bool { return psRemoteSupported() },
					Detail:  psBgSettingDetail,
					Get:     psBgEnabled,
					Set: func(c *Config, on bool) {
						psBgSetEnabled(c, on)
						setToast("Download Remote Play automatically: " + setOnOff(on))
					},
				},
				{
					ID: "cpuBoost", Label: "Full speed while playing", Kind: setKindToggle,
					Detail:  setStatic("Lets games use the fastest CPU clock, then backs off"),
					Visible: func(*Config) bool { return setHandheld() },
					Get:     func(c *Config) bool { return loadPowerProfileConfig(c).Enabled },
					Set: func(c *Config, on bool) {
						setStoreBool(c, "powerProfiles", on)
						setToast("Full speed while playing: " + setOnOff(on))
					},
				},
				{
					// The clock follows the app in front and learns what each
					// one needs (autoperf.go).
					ID: "autoPerformance", Label: "Automatic CPU speed", Kind: setKindToggle,
					Detail:  autoPerfSettingDetail,
					Visible: func(*Config) bool { return setHandheld() },
					Get:     autoPerfEnabled,
					Set: func(c *Config, on bool) {
						autoPerfSetEnabled(c, on)
						setToast("Automatic CPU speed: " + setOnOff(on))
					},
				},
				// "CPU frequency": Automatic or a clock set by hand, "CPU
				// frequency for" and "Slow down when idle" (cpufreq_manual.go);
				// the same rows as under Power & battery's Battery.
				cpuFreqSettingsRow(), cpuFreqUseSettingsRow(), cpuFreqIdleSettingsRow(),
				// "Faster menus": a press lifts the clock for a moment, and the
				// menus draw up to 60 fps while in use (uiboost.go).
				uiBoostSettingsRow(),
				// "Faster game starts": full clock, card read-ahead and JukaHub
				// stepped back while a game loads (faststart.go).
				fastStartSettingsRow(),
				// "Faster game loading": emulator load-time options and the
				// head of big disc images read ahead (loadboost.go).
				fastLoadSettingsRow(),
				// "CPU boost in games": heavy games hold the top clock while the
				// chip is cool (cpuboost.go); "Heat limit": where the heat guard
				// starts slowing any game down (heatguard.go).
				cpuBoostSettingsRow(),
				heatLimitSettingsRow(),
				// "Video memory (VRAM)": room kept free for a game's graphics,
				// and what Windows games see as their card's memory (vram.go).
				vramSettingsRow(),
				// "Extra memory (swap)": zram or a swap file (memswap.go).
				memSwapSettingsRow(),
				// "Free memory for apps & games": idle servers and JukaHub's
				// helpers stop while an app or game runs (launchroom.go).
				launchRoomSettingsRow(),
				// Manual Free memory action (membudget.go).
				freeMemorySettingsRow(),
				// "Heavy-game boost": the whole handheld for Xbox, GameCube, Wii and
				// PS2 games, Xbox streams, and the A133P's heavy consoles (xboxboost.go).
				xboxBoostSettingsRow(),
				// "GameCube & Wii": RetroArch's Dolphin core on the Smart Pro S,
				// Dolphin Rt:Core for GameCube on the A133P models (dolphin.go),
				// and "GameCube speed": how much of Dolphin's accuracy goes for
				// frames (dolphin_speed.go).
				dolphinSettingsRow(),
				dolphinSpeedSettingsRow(),
				// "GameCube & Wii CPU clock": Dolphin's own emulated clock
				// (dolphin_cpu_clock_rate), the one trade the levels leave to the
				// player (dolphin_speed.go).
				dolphinClockSettingsRow(),
				// "GameCube frame skipping": Dolphin's own VI Skip, the level's
				// frameskip made the player's choice (dolphin_speed.go).
				dolphinFrameskipSettingsRow(),
				// "PlayStation 2" and "PS2 emulator": RetroArch's ARMSX2 core,
				// on every TrimUI model by default (ps2.go).
				ps2SettingsRow(),
				ps2EmulatorRow(),
				// "PS2 speed": the PlayStation 2's Speed level (emuspeed.go).
				ps2SpeedSettingsRow(),
				// "PS2 CPU underclock": ARMSX2's own EE Cycle Rate, the one trade
				// the levels leave to the player (emuspeed.go).
				ps2EEClockSettingsRow(),
				// "PS2 cycle skip": the core's own answer to a game that falls
				// behind, ARMSX2's nearest trade to a frameskip (emuspeed.go).
				ps2CycleSkipSettingsRow(),
				// "Xbox speed": hakuX's display-only frame skip, in its own
				// settings file for one launch (hakux_speed.go).
				hakuxSpeedSettingsRow(),
				// "PS2 uses all cores": the Smart Pro S's A523 has eight;
				// on by default so the heavy-game boost does not pin ARMSX2
				// to the four fast ones (emuspeed.go).
				ps2AllCoresSettingsRow(),
				// "Auto-download emulators": when a game starts with a core
				// missing, fetch a compatible one and hold that launch
				// (autoemugate.go). On by default; hand installs always work.
				{
					ID: autoEmuSetting, Label: "Download emulators for games", Kind: setKindToggle,
					Visible: func(*Config) bool { return IsTrimuiDevice() && emuCoreInstallSupported() },
					Detail: func(*Config) string {
						if autoEmuEnabled(appConfig) {
							return "On · a missing core is downloaded before the game starts"
						}
						return "Off · install cores from the Emulators page"
					},
					Get: autoEmuEnabled,
					Set: func(c *Config, on bool) {
						setStoreBool(c, autoEmuSetting, on)
						setToast("Download emulators for games: " + setOnOff(on))
					},
				},
				// "PS2 renderer": Automatic, or Vulkan, OpenGL ES or Software
				// by hand (ps2_video.go).
				ps2RendererSettingsRow(),
				// "Fan": the Smart Pro S only (fan.go).
				fanSettingsRow(),
				{
					ID: "emulators", Label: "Emulators", Kind: setKindAction,
					Detail: setStatic("Install, update and check emulators and cores"),
					Open:   func(*Config) { openEmulatorPanel() },
				},
				{
					ID: "library", Label: "Game library", Kind: setKindAction,
					Detail: setStatic("Every game on the card, by system"),
					Open:   func(*Config) { openGameLibraryPanel() },
				},
				// Covers, Pixel names or Pixel cards (game_library_pixel_look.go).
				libraryConsoleLookRow(),
				// Game art: on/off, type, style, width, corners, console
				// backgrounds and the Artwork Manager (artstyle.go, artmanager.go).
				artStyleRow("gameArt"), artStyleRow("gameArtType"), artStyleRow("gameArtStyle"),
				artStyleRow("gameArtWidth"), artStyleRow("gameArtRadius"), artStyleRow("consoleBackgrounds"),
				artStyleRow("artManager"),
				// The highlighted game's emulator and ROM read ahead (gamewarm.go).
				gameWarmSettingsRow(),
				// The library index: rebuild it, and its CRC pass (libindex*.go).
				libIndexRebuildRow(), libIndexCRCRow(),
				{
					// The Tabs Home's Games tab (hometabs_games.go): consoles
					// without games left out, ones without an emulator dimmed.
					ID: "homeTabsEmuClean", Label: "Hide emulators without games", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if homeTabsEmuCleanOn(c) {
							return "Home's Games tab shows only consoles that have games"
						}
						return "Home's Games tab shows every console this device can play"
					},
					Get: homeTabsEmuCleanOn,
					Set: func(c *Config, on bool) {
						homeTabsSetEmuClean(c, on)
						setToast("Hide emulators without games: " + setOnOff(on))
					},
				},
				{
					ID: "romManager", Label: "ROM manager", Kind: setKindAction,
					Detail: setStatic("File loose games, BIOS files and duplicates"),
					Open:   rommOpen,
				},
				{
					ID: "gameInfo", Label: "Look up game details", Kind: setKindToggle,
					Detail: setStatic("Genre, year and players from the libretro database, when online"),
					Get:    gmetaAutoLookup,
					Set: func(c *Config, on bool) {
						gmetaSetAutoLookup(c, on)
						setToast("Game details lookup: " + setOnOff(on))
					},
				},
				{
					// The background box-art passes (boxart_auto.go).
					ID: "artAuto", Label: "Find box art automatically", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if boxArtAutoEnabled(c) {
							return "Covers for new games from the libretro thumbnails and LaunchBox, when online"
						}
						return "Off: covers download only from the library's Fill gaps"
					},
					Get: boxArtAutoEnabled,
					Set: func(c *Config, on bool) {
						boxArtSetAutoEnabled(c, on)
						setToast("Find box art automatically: " + setOnOff(on))
					},
				},
				// ScreenScraper sign-in, the first cover source when signed in
				// (artwork_screenscraper_ui.go).
				screenScraperAccountRow(), screenScraperSignOutRow(),
				{
					// A picture from two minutes into a game that has no cover
					// (playshot_cover.go).
					ID: "gameplayCovers", Label: "Covers from gameplay", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if playShotEnabled(c) {
							return "A game with no box art gets a picture of itself, two minutes in"
						}
						return "Off: no new pictures are taken from games"
					},
					Get: playShotEnabled,
					Set: func(c *Config, on bool) {
						setStoreBool(c, playShotKey, on)
						setToast("Covers from gameplay: " + setOnOff(on))
					},
				},
				playtimeDailyLimitRow(),
				playtimeBreakReminderRow(),
				{
					ID: "saves", Label: "Save manager", Kind: setKindAction,
					Detail: setStatic("Back up and restore save files"),
					Open:   func(*Config) { openSaveManagerPanel() },
				},
			},
		},
		{
			// RetroArch's audio quality, latency, overlay, rumble, arcade
			// rotation and PAL mode for library launches (ratuning_settings.go).
			ID: raTuneSettingsSection, Title: "Emulation", Glyph: "emulator",
			Subtitle: "Audio quality, latency, overlays, rumble and rotation",
			Rows:     raTuneSettingsRows(),
		},
		{
			// RetroArch's achievements while a game plays: sign-in, hardcore,
			// leaderboards, unlock sound (raach_settings.go); offline
			// achievements and the wait for Wi-Fi (raoffline_ui.go).
			ID: raachSettingsSection, Title: "RetroAchievements", Glyph: "trophy",
			Subtitle: "Sign-in, hardcore, leaderboards and unlock sound in games",
			Rows:     append(raachSettingsRows(), raOfflineSettingsRows()...),
		},
		{
			ID: "power", Title: "Power & battery", Glyph: "battery",
			Subtitle: "Battery life, sleep and the idle screen",
			Rows: []setRow{
				setPowerModeRow(),
				{
					// The level and how long it will last (battery_eta.go);
					// the detail says what the estimate rests on. Second, so
					// the page still opens on Power mode, where Left/Right
					// change the mode as before.
					ID: "batteryNow", Label: "Battery", Kind: setKindInfo,
					Visible: func(*Config) bool { return getBatteryPercent() >= 0 },
					Value:   batteryETASettingsValue,
					Detail:  batteryETASettingsDetail,
				},
				{
					// The level over the last hours, charging spans and the
					// screen-on drain (battgraph.go, battgraph_ui.go).
					ID: "batteryHistory", Label: "Battery history", Kind: setKindAction,
					Detail:  setStatic("A graph of the last 2, 8 or 24 hours"),
					Visible: func(*Config) bool { return getBatteryPercent() >= 0 },
					Open:    battGraphOpen,
				},
				// "CPU frequency": Automatic or a clock set by hand, and where
				// and how it holds (cpufreq_manual.go); up front with Battery
				// (setessentials.go), and under Automatic CPU speed in Games &
				// emulators too.
				cpuFreqSettingsRow(), cpuFreqUseSettingsRow(), cpuFreqIdleSettingsRow(),
				// The level in the top bar: Always, 20% or less, Never (power_options.go).
				batteryPercentSettingsRow(),
				// "Still frames": a quiet Home is drawn only when it changes
				// (stillframes.go); "Battery life check" measures it (powercheck.go).
				stillFramesSettingsRow(),
				powerCheckSettingsRow(),
				// One toast at the chosen bedtime hour (winddown.go).
				bedtimeReminderSettingsRow(),
				// "Lock screen after" (the screensaver timeout) moved to Display
				// (displaysettings.go).
				{
					// Clock dock ("ambientMode"), Starfield, Game slideshow or
					// Game videos ("idleScreenKind", saverslides.go).
					ID: "idleScreen", Label: "Idle screen", Kind: setKindChoice,
					Detail:  idleScreenDetail,
					Options: idleScreenOptions,
					Current: idleScreenIndex,
					Choose:  idleScreenChoose,
				},
				{
					// The slideshow's pictures ("idleScreenImages", saverslides.go).
					ID: "idleScreenImages", Label: "Slideshow pictures", Kind: setKindChoice,
					Visible: func(c *Config) bool { return idleScreenKindOf(c) == saverKindSlides },
					Detail:  idleImagesDetail,
					Options: idleImagesOptions,
					Current: idleImagesIndex,
					Choose:  idleImagesChoose,
				},
				{
					// The dock's Play (ambient.go): A starts the music folder and,
					// with none, internet radio. Off, it only pauses or resumes what
					// is already loaded, so an idle screen never starts audio.
					ID: "idleMusic", Label: "Music on the idle screen", Kind: setKindToggle,
					Detail: func(c *Config) string {
						if ambientMusicAllowed(c) {
							return "A on the clock dock plays your music, or internet radio when there is none"
						}
						return "A only pauses or resumes what is already playing"
					},
					Get: ambientMusicAllowed,
					Set: func(c *Config, on bool) {
						setStoreBool(c, ambientMusicKey, on)
						setToast("Music on the idle screen: " + setOnOff(on))
					},
				},
				// Off until chosen; handheld only (devpower.go).
				autoSleepSettingsRow(),
				// Idle in a game: dim, then sleep or power off (idlewatch.go).
				idleWatchDimSettingsRow(),
				idleWatchAfterSettingsRow(),
				idleWatchActionSettingsRow(),
				// A long sleep saves the game and powers off; the next power-on
				// resumes it (quickresume.go).
				sleepPowerOffSettingsRow(),
				resumeAtPowerOnSettingsRow(),
				// Home, the game switcher, a random or the last game at the first
				// start of a boot (startup_target.go).
				startInSettingsRow(),
				// What the hardware power key does (powerkey.go).
				powerButtonSettingsRow(),
				// ...and while music plays: screen off or sleep (quickresume.go).
				powerKeyMusicSettingsRow(),
				// The Power tile and a held key power off without the card (power_options.go).
				powerOffConfirmSettingsRow(),
				// What the FN switch does: the stock Fnkey setting's
				// multi-selection — CPU performance, mute, lights off, airplane
				// mode — plus Travel lock (fnswitch.go, travellock.go).
				fnSwitchSettingsRow(),
				// The GPU at full speed under heavy consoles (gpuboost.go).
				gpuBoostSettingsRow(),
				{
					ID: "batterySaver", Label: "Battery saver at 20%", Kind: setKindToggle,
					Detail: setStatic("Low battery: slower cadence, no motion, OLED theme"),
					Get:    batterySaverEnabled,
					Set: func(c *Config, on bool) {
						setStoreBool(c, "batterySaver", on)
						if !widgetToggleSideEffect(c, "batterySaver", on) {
							setToast("Battery saver: " + setOnOff(on))
						}
					},
				},
				// The warning levels: header, lights, message, in games
				// (batterywarn.go).
				batteryWarnLevelRow(),
				batteryWarnBlinkRow(),
				batteryWarnGamesRow(),
				{
					ID: "lowBattery", Label: "Save and suspend on low battery", Kind: setKindToggle,
					Detail: setStatic("While a game runs: save state, sync, then suspend"),
					Get:    lowBatteryGuardEnabled,
					Set: func(c *Config, on bool) {
						setStoreBool(c, "lowBatteryGuard", on)
						setToast("Save and suspend on low battery: " + setOnOff(on))
					},
				},
				// Its level, 3% under Auto (batterywarn.go).
				batterySaveLevelRow(),
				// One toast when charging passes 80% (chargereminder.go).
				chargeReminderSettingsRow(),
				// PPSSPP, DraStic, Flycast… at 3% and power off (sessionsafe.go).
				sessionSafeSettingsRow(),
				// Programs using the card closed, sync, read-only card (safepoweroff.go).
				safePowerOffSettingsRow(),
				// The level on RetroArch's message line during a game (gamehud.go).
				gameHudBatterySettingsRow(),
				gameHudClockSettingsRow(),
				{
					ID: "lowPower", Label: "Low power", Kind: setKindToggle, Quiet: true,
					Detail: setStatic("A slower frame rate when nothing moves"),
					Get:    effectiveLowPower,
					Set:    setQSWrite(qsActionLowPower),
				},
			},
		},
		{
			// The search engine and the home page (browser_engines.go), the
			// page-script switch (webdom_runtime.go), the full-screen layout
			// (brw_fullscreen.go), the ad and tracker filter (brw_adblock.go)
			// and the WPE browser (wpebrowser.go, a handheld only). It sits
			// beside Privacy & data, whose first rows are the Browser's
			// sign-ins.
			ID: "browser", Title: "Browser", Glyph: "browser",
			Subtitle: "Search engine, home page, JavaScript, full screen, ads and the WPE browser",
			Rows:     brwSettingsSectionRows(),
		},
		{
			ID: "privacy", Title: "Privacy & data", Glyph: "shield",
			Subtitle: "Sign-ins, diagnostics and stored data",
			Rows: append([]setRow{
				{
					ID: "cookies", Label: "Keep browser sign-ins", Kind: setKindChoice,
					Detail: func(*Config) string {
						if since, ok := browserSessionSince(); ok {
							return "The saved session began " + formatDateShort(nil, since.Local())
						}
						return "No sign-ins are saved right now"
					},
					Options: func(*Config) []setOption {
						out := make([]setOption, 0, len(cookieRetentionSteps))
						for _, d := range cookieRetentionSteps {
							label := cookieRetentionLabel(d)
							if d <= 0 {
								label = "Until I forget them"
							}
							out = append(out, setOption{Value: strconv.Itoa(d), Label: label})
						}
						return out
					},
					Current: func(c *Config) int {
						days := cookieRetentionDays(c)
						for i, d := range cookieRetentionSteps {
							if d == days {
								return i
							}
						}
						return -1
					},
					Value: func(c *Config) string { return cookieRetentionLabel(cookieRetentionDays(c)) },
					Choose: func(c *Config, value string) {
						days, err := strconv.Atoi(value)
						if err != nil {
							return
						}
						pruned := applyCookieRetention(c, days)
						msg := "Browser sign-ins are kept until you forget them"
						if days > 0 {
							msg = "Browser sign-ins expire after " + cookieRetentionLabel(days)
						}
						if pruned > 0 {
							msg += " · " + strconv.Itoa(pruned) + " removed"
						}
						setToast(msg)
					},
				},
				{
					ID: "forgetCookies", Label: "Forget browser sign-ins now", Kind: setKindAction,
					Detail: setStatic("Press twice: signs you out of every site"),
					Value: func(*Config) string {
						if n := browserCookiesCount(); n > 0 {
							return browserCookieCountLabel(n)
						}
						return "None saved"
					},
					Open: func(c *Config) { forgetSavedCookiesFromSettings(c) },
				},
				{
					ID: "diagnostics", Label: "Send anonymous diagnostics", Kind: setKindToggle,
					Detail: func(*Config) string {
						return "Public Info issue every 10 launches: anonymous device facts only"
					},
					Get: func(c *Config) bool { return telemetryOptedInFrom(c.Variables.Custom) },
					Set: func(c *Config, on bool) {
						if err := setTelemetryOptedIn(c, on); err != nil {
							ShowToast("Diagnostics: "+err.Error(), ToastKindWarning)
							return
						}
						setToast("Anonymous diagnostics: " + setOnOff(on))
					},
				},
				{
					ID: "clearCache", Label: "Clear cache", Kind: setKindAction,
					// "Saved pages" is the Browser's bookmarks list, which this
					// keeps: the old line read as if it deleted them.
					Detail: setStatic("Thumbnails and cached pages; files and saved pages stay"),
					Open: func(c *Config) {
						browserClearPageCache()
						handleTrigger(nil, c, Element{Trigger: "cache_clear"})
					},
				},
				{
					ID: "exportData", Label: "Export my data", Kind: setKindAction,
					Detail: setStatic("A zip of settings, notes, library stores, themes and saves; ROMs and media stay"),
					Value:  setStatic("Zip"),
					Open:   func(*Config) { privacyExportAllDataFn() },
				},
				// Startup lock: a button code or a password (bootlock.go).
				bootLockTypeRow(), bootLockWhenRow(), bootLockChangeRow(),
				// Voice unlock: a spoken phrase beside it (bootlock_voice.go).
				bootLockVoiceRow(), bootLockVoiceChangeRow(),
			}, privacyNetworkRows()...),
		},
		// Kiosk and Kid mode, beside the startup lock (uimode_settings.go).
		uiModeSettingsSection(),
		{
			ID: "plugins", Title: "Plugins", Glyph: "plugin",
			Subtitle: "Small scripts that add actions to JukaHub",
			Dynamic:  setPluginRows,
		},
		{
			// JukaHub OS: mode, layers and the way back (jukaos_settings.go);
			// only on the handheld (jukaosFilterSections).
			ID: jukaosSettingsSection, Title: "JukaHub OS", Glyph: "chip",
			Subtitle: "Run JukaHub as the handheld's OS, with temporary layers",
			Dynamic:  jukaosSettingsRows,
		},
		// Debug logging, Copy logs, Launch scripts (devoptions.go).
		devOptionsSettingsSection(),
		{
			ID: "about", Title: "About", Glyph: "info",
			Subtitle: "This JukaHub, updates and help",
			Rows: []setRow{
				{
					ID: "device", Label: "Device", Kind: setKindInfo,
					Detail: setStatic("The handheld or computer JukaHub found itself running on"),
					Value:  func(*Config) string { return deviceDisplayName(DetectDevice()) },
				},
				{
					// Every part of the handheld and its driver (devicedrivers_ui.go).
					ID: "drivers", Label: "Drivers & hardware", Kind: setKindAction,
					Detail: setStatic("What drives the screen, sound, radios and lights"),
					Open:   driversOpenSheet,
				},
				// What was seen to work on this model (verified_page.go).
				verifiedSettingsRow(),
				// The guided hands-on check with its report (devcheck_ui.go).
				devCheckSettingsRow(),
				{
					ID: "system", Label: "System", Kind: setKindInfo,
					Detail: setStatic("Operating system and processor type; worth quoting in a bug report"),
					Value:  setStatic(runtime.GOOS + " · " + runtime.GOARCH),
				},
				// The TrimUI firmware and its update file (fwupdate.go); the
				// card's space and the emulator versions (about_card.go).
				fwUpdateSettingsRow(), aboutCardRow(), aboutVersionsRow(),
				// Whether another firmware changed the stock start-up files (stockcheck.go).
				stockCheckAboutRow(),
				{
					// The update channel's state in one line (upch.go).
					ID: "updates", Label: "Updates", Kind: setKindAction,
					Detail: func(*Config) string { return upchStatusView().Line },
					Open:   setOpenScene("Patch"),
				},
				{
					// Stable or Beta (autoupdate_channel.go).
					ID: "updatesChannel", Label: "Update channel", Kind: setKindChoice,
					Detail:  updateChannelDetail,
					Options: func(*Config) []setOption { return updateChannelOptions() },
					Current: updateChannelIndex,
					Choose:  updateChannelChoose,
				},
				{
					ID: "updatesAuto", Label: "Download updates on Wi-Fi", Kind: setKindToggle,
					Detail: upchAutoDetail,
					Get:    upchAutoDownloadEnabled,
					Set: func(c *Config, on bool) {
						upchSetAutoDownload(c, on)
						setToast("Automatic update downloads: " + setOnOff(on))
					},
				},
				{
					ID: "updatesKeep", Label: "Keep previous versions", Kind: setKindChoice,
					Detail:  func(*Config) string { return uhistKeepDetail() },
					Options: func(*Config) []setOption { return uhistKeepOptions() },
					Current: uhistKeepIndex,
					Choose:  uhistChooseKeep,
				},
				{
					ID: "updatesCheck", Label: "Check for updates now", Kind: setKindAction,
					Detail: func(*Config) string { return upchLastCheckLine() },
					Open:   func(c *Config) { upchSettingsCheckFn(c) },
				},
				{
					ID: "aboutPage", Label: "About JukaHub", Kind: setKindAction,
					Detail: setStatic("Build, credits and licences"),
					Open:   setOpenScene("About"),
				},
				{
					// Every setting that differs from the defaults, as one
					// versioned file to diff, export, import or reset (cfgdoc.go).
					ID: "configInspector", Label: "Config", Kind: setKindAction,
					Detail: setStatic("What you changed from the defaults; export, import, reset"),
					Value:  cfgdocUpstreamLabel,
					Open:   cfgdocOpenInspector,
				},
				{
					ID: "backupRestore", Label: "Backup & restore", Kind: setKindAction,
					Detail: setStatic("Your whole setup in one file you can copy to any device"),
					Open:   bkupOpenScreen,
				},
				// Everything onto a new card, checked (sdmove_ui.go); handheld only.
				sdMoveSettingsRow(),
				// The games' card: health flags, read test, fake card test
				// (cardcheck_ui.go); handheld only.
				cardCheckSettingsRow(),
				// Mac and Windows litter off the card once per start (cardtidy.go).
				cardTidySettingsRow(),
				// Emulator resets and the tidy-up tools in one list (maint_tasks.go).
				maintTasksRow(),
				{
					// Reset settings, or erase everything JukaHub created;
					// both back up first and ask twice (factoryreset.go).
					ID: "restoreDefaults", Label: "Reset", Kind: setKindAction,
					Detail: setStatic("Reset settings, or erase everything JukaHub created; games and saves stay"),
					Open:   factoryResetOpen,
				},
				{
					ID: "bug", Label: "Report a bug", Kind: setKindAction,
					Detail: setStatic("Tell us what went wrong, with a diagnostics bundle"),
					Open:   bugrepOpenScreen,
				},
				{
					ID: "trust", Label: "Security & trust", Kind: setKindAction,
					Detail: setStatic("What JukaHub may do, and how updates are signed"),
					Open:   sectrustOpenScreen,
				},
				{
					ID: "tour", Label: "Replay the welcome tour", Kind: setKindAction,
					Detail: setStatic("The first-run walkthrough, again"),
					Open:   func(*Config) { onboardingStart() },
				},
				{
					// Help: the manual, embedded, and Home's tip of the day (helpdoc.go).
					ID: "helpControls", Label: "Controls", Kind: setKindAction,
					Detail: setStatic("Every button on every screen · works offline"),
					Open:   helpOpenControls,
				},
				{
					ID: "helpQuickStart", Label: "Quick start", Kind: setKindAction,
					Detail: setStatic("Build, run and change JukaHub · works offline"),
					Open:   helpOpenQuickStart,
				},
				{
					ID: "homeTips", Label: "Show tips", Kind: setKindToggle,
					Detail: helpTipsDetail,
					Get:    helpTipsEnabled,
					// The Essentials look keeps the tip off whatever this says;
					// Detail is where it says so (themeessentials.go).
					Disabled: func(c *Config) bool { return essentialsOn(c) },
					Set: func(c *Config, on bool) {
						helpSetTipsEnabled(c, on)
						setToast("Tips on Home: " + setOnOff(on))
					},
				},
				{
					ID: "homeTipHide", Label: "Hide today's tip", Kind: setKindAction,
					Detail: setStatic("A new one comes tomorrow"),
					Open:   helpHideTodaysTip,
				},
				{
					// The folder errors.txt and the crash reports are in
					// (logsfolder.go): a Windows release has no console, so this
					// is where a user finds what went wrong.
					ID: "helpOpenLogs", Label: "Open logs folder", Kind: setKindAction,
					Detail:  logsFolderDetail,
					Open:    func(*Config) { openLogsFolder() },
					Visible: func(*Config) bool { return IsWindows() },
				},
			},
		},
		{
			ID: "anaglyph3d", Title: "3D", Glyph: "glasses",
			Subtitle: "Red/cyan anaglyph view",
			Rows: []setRow{
				anaglyphSettingsRow(),
				videoAnaglyphSettingsRow(),
				anaglyphDepthSettingsRow(),
				threeDSAnaglyphSettingsRow(),
			},
		},
	}
}

// setPluginRows lists the installed plugins as switches, then the page with
// their actions. The scan is the one LoadPlugins keeps; the hub refreshes it
// when the section opens.
func setPluginRows(*Config) []setRow {
	entries := plugCatalogEntries()
	rows := make([]setRow, 0, len(entries)+1)
	if len(entries) == 0 {
		rows = append(rows, setRow{
			ID: "noPlugins", Label: "No plugins installed", Kind: setKindInfo,
			Detail: setStatic("Add a folder with a plugin.json to plugins/"),
		})
	}
	for _, e := range entries {
		name := e.Name
		detail := e.Description
		if e.Problem != "" {
			detail = "Can't run here: " + e.Problem
		}
		rows = append(rows, setRow{
			ID: "plugin:" + name, Label: e.Title, Kind: setKindToggle,
			Detail: setStatic(setOr(detail, "No description")),
			Get: func(*Config) bool {
				entry, ok := plugEntryNamed(name)
				return ok && entry.Enabled
			},
			Set: func(c *Config, on bool) {
				// The Plugins page's own switch path: switched on, the plugin's
				// onEnable action runs, and the toast says what it added or
				// withdrew. This row used to skip both (plughooks.go). A
				// plugin that asks for something not allowed yet asks first
				// (plugperms.go).
				if on {
					plugAskEnable(c, name, func() { plugAfterToggle(c, name, true) })
					return
				}
				plugSetEnabled(c, name, on)
				plugAfterToggle(c, name, on)
			},
		})
	}
	for _, ref := range plugSDKPages() {
		plugin, page := ref.Plugin, ref.Page
		if strings.TrimSpace(page.Title) == "" {
			continue
		}
		rows = append(rows, setRow{
			ID: "pluginUI:" + plugin + ":" + page.ID, Label: page.Title, Kind: setKindAction,
			Detail: setStatic("Settings page from " + plugTitle(plugin, "")),
			Open: func(c *Config) {
				plugSDKOpenPage(c, plugin, page.ID)
			},
		})
	}
	for _, e := range entries {
		if e.Bundled || len(e.Granted) == 0 {
			continue
		}
		name, title := e.Name, e.Title
		rows = append(rows, setRow{
			ID: "pluginRevoke:" + name, Label: "Revoke permissions for " + title, Kind: setKindAction,
			Detail: setStatic("Removes allowed permissions; the next load denies them"),
			Open: func(c *Config) {
				tbxOpenSheet(c, tbxSheetSpec{
					title: "Revoke permissions?", subtitle: title, icon: "shield",
					body: "The plugin keeps its files. Its next load starts without the allowed permissions.\n\n• " + title + ": " + strings.Join(e.Granted, ", "),
					buttons: []tbxSheetButton{
						{label: "Revoke", run: func() {
							plugPermsRevokeAll(c, name)
							setToast(title + ": permissions revoked")
						}},
						{label: "Cancel", primary: true},
					},
					focus: 1,
				})
			},
		})
	}
	rows = append(rows, setRow{
		ID: "pluginPage", Label: "Plugin actions and details", Kind: setKindAction,
		Detail: setStatic("Run a plugin, see what it printed, read about it"),
		Open:   setOpenScene("Plugins"),
	})
	return rows
}
