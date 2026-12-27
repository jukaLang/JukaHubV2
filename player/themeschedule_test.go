package main

// themeschedule_test.go — light & dark by time of day, checked as plain data:
// pairing a day theme and a night theme, switching at the two chosen times and
// back in the morning, manual picks standing between switches, and the rows
// that set it up.

import (
	"strings"
	"testing"
	"time"
)

func themeScheduleTestConfig() *Config {
	return &Config{Variables: Variables{Custom: map[string]interface{}{
		"timeOfDayTheme":   "true",
		themeWallpapersKey: "false", // keep themeWallpaperFollow away from the card
	}}}
}

// themeScheduleAt is a wall clock for the pure decisions.
func themeScheduleAt(hour, minute int) time.Time {
	return time.Date(2026, time.December, 27, hour, minute, 0, 0, time.UTC)
}

// themeScheduleTestScope hands the global palette and the last tick's phase
// back after a test that applies a theme.
func themeScheduleTestScope(t *testing.T) {
	t.Helper()
	prevPalette := capturePalette()
	oldPhase := lastTimeOfDayBucket
	lastTimeOfDayBucket = themePhaseUnknown
	t.Cleanup(func() {
		restorePalette(prevPalette)
		glassThemeCache.valid = false
		lastTimeOfDayBucket = oldPhase
		ClearTextCache()
		ClearShapeCache()
		ClearIconAtlas()
		clearHomeTextCache()
	})
}

// themeScheduleAddTestConversion registers a total conversion for a test and
// removes it afterwards.
func themeScheduleAddTestConversion(t *testing.T) string {
	t.Helper()
	const name = "testscheduleconversion"
	themePresets[name] = ThemePreset{Name: "Test conversion", Kind: themeKindConversion}
	t.Cleanup(func() { delete(themePresets, name) })
	return name
}

func TestParseThemeClock(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"07:00", 420, true},
		{"7:05", 425, true},
		{" 08:30 ", 510, true},
		{"23:59", 1439, true},
		{"00:00", 0, true},
		{"", 0, false},
		{"7", 0, false},
		{"24:00", 0, false},
		{"12:60", 0, false},
		{"-1:00", 0, false},
		{"ab:cd", 0, false},
		{"12:5:0", 0, false},
	}
	for _, c := range cases {
		got, ok := parseThemeClock(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("parseThemeClock(%q) = %d, %v; want %d, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestThemeScheduleMinutes(t *testing.T) {
	if got := themeScheduleMinutes(nil, themeDayStartKey, themeDefaultDayStart); got != themeDefaultDayStart {
		t.Errorf("nil config = %d, want the default %d", got, themeDefaultDayStart)
	}
	c := &Config{Variables: Variables{Custom: map[string]interface{}{
		"themeDayStart":   "06:30",
		"themeNightStart": float64(1290),
	}}}
	if got := themeScheduleMinutes(c, themeDayStartKey, themeDefaultDayStart); got != 390 {
		t.Errorf("stored 06:30 = %d, want 390", got)
	}
	if got := themeScheduleMinutes(c, themeNightStartKey, themeDefaultNightStart); got != 1290 {
		t.Errorf("stored 21:30 as a number = %d, want 1290", got)
	}
	if got := themeScheduleMinutes(c, "noSuchKey", 17); got != 17 {
		t.Errorf("missing key = %d, want the default 17", got)
	}
	for _, bad := range []interface{}{"25:00", "noon", float64(90.5), float64(-1), float64(1440), 1440, true} {
		c.Variables.Custom[themeDayStartKey] = bad
		if got := themeScheduleMinutes(c, themeDayStartKey, themeDefaultDayStart); got != themeDefaultDayStart {
			t.Errorf("bad value %v = %d, want the default %d", bad, got, themeDefaultDayStart)
		}
	}
	c.Variables.Custom[themeDayStartKey] = 60
	if got := themeScheduleMinutes(c, themeDayStartKey, themeDefaultDayStart); got != 60 {
		t.Errorf("stored 60 as an int = %d, want 60", got)
	}
}

func TestThemeScheduleClockValue(t *testing.T) {
	for in, want := range map[int]string{
		0:    "00:00",
		425:  "07:05",
		1140: "19:00",
		1439: "23:59",
		1440: "00:00",
		-30:  "23:30",
	} {
		if got := themeScheduleClockValue(in); got != want {
			t.Errorf("themeScheduleClockValue(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestThemeScheduleIsDay(t *testing.T) {
	cases := []struct {
		name                 string
		dayStart, nightStart int
		hour, minute         int
		want                 bool
	}{
		{"before day", 420, 1140, 6, 59, false},
		{"at day start", 420, 1140, 7, 0, true},
		{"midday", 420, 1140, 12, 0, true},
		{"before night", 420, 1140, 18, 59, true},
		{"at night start", 420, 1140, 19, 0, false},
		{"late night", 420, 1140, 23, 30, false},
		{"wrap before start", 1200, 480, 19, 59, false},
		{"wrap at start", 1200, 480, 20, 0, true},
		{"wrap at midnight", 1200, 480, 0, 0, true},
		{"wrap before end", 1200, 480, 7, 59, true},
		{"wrap at end", 1200, 480, 8, 0, false},
		{"wrap midday", 1200, 480, 12, 0, false},
		{"equal times always day", 420, 420, 3, 0, true},
	}
	for _, c := range cases {
		now := themeScheduleAt(c.hour, c.minute)
		if got := themeScheduleIsDay(now, c.dayStart, c.nightStart); got != c.want {
			t.Errorf("%s (%02d:%02d, day %d night %d) = %v, want %v",
				c.name, c.hour, c.minute, c.dayStart, c.nightStart, got, c.want)
		}
	}
}

func TestThemeScheduleWanted(t *testing.T) {
	conv := themeScheduleAddTestConversion(t)
	c := themeScheduleTestConfig()
	if got, day := themeScheduleWanted(c, themeScheduleAt(12, 0)); got != "light" || !day {
		t.Errorf("defaults at noon = %q, day=%v; want light, day", got, day)
	}
	if got, day := themeScheduleWanted(c, themeScheduleAt(20, 0)); got != "hub" || day {
		t.Errorf("defaults at 20:00 = %q, day=%v; want hub, night", got, day)
	}

	c.Variables.Custom[themeDayKey] = "sakura"
	c.Variables.Custom[themeNightKey] = "midnight"
	c.Variables.Custom[themeDayStartKey] = "08:00"
	c.Variables.Custom[themeNightStartKey] = "21:00"
	if got, day := themeScheduleWanted(c, themeScheduleAt(8, 0)); got != "sakura" || !day {
		t.Errorf("chosen day at 08:00 = %q, day=%v; want sakura, day", got, day)
	}
	if got, day := themeScheduleWanted(c, themeScheduleAt(21, 0)); got != "midnight" || day {
		t.Errorf("chosen night at 21:00 = %q, day=%v; want midnight, night", got, day)
	}
	if got, day := themeScheduleWanted(c, themeScheduleAt(7, 30)); got != "midnight" || day {
		t.Errorf("before the day time = %q, day=%v; want midnight, night", got, day)
	}

	// A slot holding a total conversion, an accessibility palette or an
	// unknown name falls back to the default for that part of the day.
	c.Variables.Custom[themeDayKey] = conv
	c.Variables.Custom[themeNightKey] = "no-such-theme"
	if got, _ := themeScheduleWanted(c, themeScheduleAt(12, 0)); got != themeDefaultDay {
		t.Errorf("conversion in the day slot = %q, want %q", got, themeDefaultDay)
	}
	if got, _ := themeScheduleWanted(c, themeScheduleAt(22, 0)); got != themeDefaultNight {
		t.Errorf("unknown night theme = %q, want %q", got, themeDefaultNight)
	}
	c.Variables.Custom[themeDayKey] = "highcontrast"
	if got, _ := themeScheduleWanted(c, themeScheduleAt(12, 0)); got != themeDefaultDay {
		t.Errorf("accessibility palette in the day slot = %q, want %q", got, themeDefaultDay)
	}
}

func TestThemeScheduleStepSwitchesAtTheChosenTimes(t *testing.T) {
	c := themeScheduleTestConfig()
	c.Variables.Custom["theme_preset"] = "light"

	// Noon, first tick of the day: the day theme is already on screen.
	if got, phase := themeScheduleStep(c, themeScheduleAt(12, 0), themePhaseUnknown); got != "" || phase != themePhaseDay {
		t.Fatalf("noon first tick = %q, phase %d; want no apply, day", got, phase)
	}
	// 19:00: the night theme takes over.
	got, phase := themeScheduleStep(c, themeScheduleAt(19, 0), themePhaseDay)
	if got != "hub" || phase != themePhaseNight {
		t.Fatalf("19:00 = %q, phase %d; want hub, night", got, phase)
	}
	c.Variables.Custom["theme_preset"] = got // what applyThemePreset writes
	if got, phase := themeScheduleStep(c, themeScheduleAt(19, 1), themePhaseNight); got != "" || phase != themePhaseNight {
		t.Errorf("19:01 = %q, phase %d; want no second apply, night", got, phase)
	}
	// 07:00 next morning: back to the day theme.
	got, phase = themeScheduleStep(c, themeScheduleAt(7, 0), themePhaseNight)
	if got != "light" || phase != themePhaseDay {
		t.Fatalf("07:00 = %q, phase %d; want light, day", got, phase)
	}
	c.Variables.Custom["theme_preset"] = got
	if got, phase := themeScheduleStep(c, themeScheduleAt(7, 1), themePhaseDay); got != "" || phase != themePhaseDay {
		t.Errorf("07:01 = %q, phase %d; want no second apply, day", got, phase)
	}

	// User-set times and themes.
	c.Variables.Custom[themeDayKey] = "sakura"
	c.Variables.Custom[themeNightKey] = "midnight"
	c.Variables.Custom[themeDayStartKey] = "09:30"
	c.Variables.Custom[themeNightStartKey] = "22:15"
	c.Variables.Custom["theme_preset"] = "hub"
	if got, phase := themeScheduleStep(c, themeScheduleAt(9, 29), themePhaseDay); got != "midnight" || phase != themePhaseNight {
		t.Errorf("09:29 = %q, phase %d; want midnight, night", got, phase)
	}
	if got, phase := themeScheduleStep(c, themeScheduleAt(9, 30), themePhaseNight); got != "sakura" || phase != themePhaseDay {
		t.Errorf("09:30 = %q, phase %d; want sakura, day", got, phase)
	}
}

func TestThemeScheduleStepManualPickStands(t *testing.T) {
	c := themeScheduleTestConfig()
	c.Variables.Custom["theme_preset"] = "ocean"
	// Same part of the day as the last tick: the theme picked by hand stands.
	if got, phase := themeScheduleStep(c, themeScheduleAt(20, 0), themePhaseNight); got != "" || phase != themePhaseNight {
		t.Fatalf("hand-picked theme = %q, phase %d; want no apply, night", got, phase)
	}
	// A window that wraps midnight (day 20:00 to 08:00) makes 21:00 the day part.
	c.Variables.Custom[themeDayStartKey] = "20:00"
	c.Variables.Custom[themeNightStartKey] = "08:00"
	c.Variables.Custom[themeDayKey] = "sakura"
	c.Variables.Custom[themeNightKey] = "midnight"
	if got, phase := themeScheduleStep(c, themeScheduleAt(21, 0), themePhaseNight); got != "sakura" || phase != themePhaseDay {
		t.Errorf("21:00 in a wrapping window = %q, phase %d; want sakura, day", got, phase)
	}
}

func TestThemeScheduleStepYieldsAndHandsOff(t *testing.T) {
	if got, phase := themeScheduleStep(nil, themeScheduleAt(19, 0), themePhaseDay); got != "" || phase != themePhaseDay {
		t.Errorf("nil config = %q, phase %d; want no apply, day", got, phase)
	}
	off := themeScheduleTestConfig()
	off.Variables.Custom["timeOfDayTheme"] = "false"
	if got, phase := themeScheduleStep(off, themeScheduleAt(19, 0), themePhaseDay); got != "" || phase != themePhaseDay {
		t.Errorf("switch off = %q, phase %d; want no apply, day", got, phase)
	}

	c := themeScheduleTestConfig()
	c.Variables.Custom["theme_preset"] = themeScheduleAddTestConversion(t)
	if got, phase := themeScheduleStep(c, themeScheduleAt(19, 0), themePhaseDay); got != "" || phase != themePhaseDay {
		t.Errorf("total conversion = %q, phase %d; want no apply, day", got, phase)
	}

	c.Variables.Custom["theme_preset"] = "highcontrast"
	if got, phase := themeScheduleStep(c, themeScheduleAt(19, 0), themePhaseDay); got != "" || phase != themePhaseDay {
		t.Errorf("accessibility palette = %q, phase %d; want no apply, day", got, phase)
	}

	// High contrast on, then a colour-blind preset: the schedule yields.
	c.Variables.Custom["theme_preset"] = "light"
	oldA11y := a11y
	t.Cleanup(func() { a11y = oldA11y })
	a11y.highContrast = true
	if got, phase := themeScheduleStep(c, themeScheduleAt(19, 0), themePhaseDay); got != "" || phase != themePhaseDay {
		t.Errorf("high contrast on = %q, phase %d; want no apply, day", got, phase)
	}
	a11y.highContrast = false
	a11y.colorblind = "deuteranopia"
	if got, phase := themeScheduleStep(c, themeScheduleAt(19, 0), themePhaseDay); got != "" || phase != themePhaseDay {
		t.Errorf("colour-blind palette on = %q, phase %d; want no apply, day", got, phase)
	}
	a11y.colorblind = ""
	if got, phase := themeScheduleStep(c, themeScheduleAt(19, 0), themePhaseDay); got != "hub" || phase != themePhaseNight {
		t.Errorf("accessibility off = %q, phase %d; want hub, night", got, phase)
	}
}

func TestThemeScheduleNoteManualPick(t *testing.T) {
	conv := themeScheduleAddTestConversion(t)
	c := themeScheduleTestConfig()
	themeScheduleNoteManualPickAt(c, "ocean", themeScheduleAt(12, 0))
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != "ocean" {
		t.Fatalf("day pick = %q, want ocean", got)
	}
	if _, ok := customValue(c.Variables.Custom, themeNightKey); ok {
		t.Fatal("a day pick wrote the night slot")
	}
	themeScheduleNoteManualPickAt(c, "midnight", themeScheduleAt(22, 0))
	if got, _ := customString(c.Variables.Custom, themeNightKey); got != "midnight" {
		t.Errorf("night pick = %q, want midnight", got)
	}
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != "ocean" {
		t.Errorf("the night pick changed the day slot to %q", got)
	}

	// A total conversion or an accessibility palette is never stored in a slot.
	themeScheduleNoteManualPickAt(c, conv, themeScheduleAt(12, 0))
	themeScheduleNoteManualPickAt(c, "highcontrast", themeScheduleAt(12, 0))
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != "ocean" {
		t.Errorf("a non-colour theme replaced the day slot: %q", got)
	}

	// Ignored while the schedule is off.
	off := themeScheduleTestConfig()
	off.Variables.Custom["timeOfDayTheme"] = "false"
	themeScheduleNoteManualPickAt(off, "ocean", themeScheduleAt(12, 0))
	if _, ok := customValue(off.Variables.Custom, themeDayKey); ok {
		t.Error("a manual pick was stored with the schedule off")
	}
}

func TestThemeScheduleSeed(t *testing.T) {
	// A dark theme on screen becomes the night theme; the day slot gets the default.
	c := themeScheduleTestConfig()
	c.Variables.Custom["theme_preset"] = "midnight"
	themeScheduleSeed(c)
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != themeDefaultDay {
		t.Errorf("day slot after seeding midnight = %q, want %q", got, themeDefaultDay)
	}
	if got, _ := customString(c.Variables.Custom, themeNightKey); got != "midnight" {
		t.Errorf("night slot after seeding midnight = %q, want midnight", got)
	}
	if got, _ := customString(c.Variables.Custom, themeDayAutoKey); got != "true" {
		t.Errorf("day slot filled by the seed is not marked automatic: %q", got)
	}

	// A light theme on screen becomes the day theme.
	c = themeScheduleTestConfig()
	c.Variables.Custom["theme_preset"] = "light"
	themeScheduleSeed(c)
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != "light" {
		t.Errorf("day slot after seeding light = %q, want light", got)
	}
	if got, _ := customString(c.Variables.Custom, themeNightKey); got != themeDefaultNight {
		t.Errorf("night slot after seeding light = %q, want %q", got, themeDefaultNight)
	}

	// Slots already set are kept.
	c = themeScheduleTestConfig()
	c.Variables.Custom[themeDayKey] = "ocean"
	c.Variables.Custom[themeNightKey] = "nord"
	c.Variables.Custom["theme_preset"] = "light"
	themeScheduleSeed(c)
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != "ocean" {
		t.Errorf("an existing day slot was replaced by %q", got)
	}
	if got, _ := customString(c.Variables.Custom, themeNightKey); got != "nord" {
		t.Errorf("an existing night slot was replaced by %q", got)
	}
	if _, ok := customValue(c.Variables.Custom, themeDayAutoKey); ok {
		t.Error("the seed marked an existing day slot as automatic")
	}

	// With no preset chosen (the built-in palette), both defaults are written.
	c = &Config{Variables: Variables{Custom: map[string]interface{}{
		themeWallpapersKey: "false",
	}}}
	themeScheduleSeed(c)
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != themeDefaultDay {
		t.Errorf("day slot with no preset = %q, want %q", got, themeDefaultDay)
	}
	if got, _ := customString(c.Variables.Custom, themeNightKey); got != themeDefaultNight {
		t.Errorf("night slot with no preset = %q, want %q", got, themeDefaultNight)
	}
}

func TestThemeScheduleDetail(t *testing.T) {
	off := themeScheduleTestConfig()
	off.Variables.Custom["timeOfDayTheme"] = "false"
	if got, want := themeScheduleDetail(off), "A day theme from 07:00, a night theme from 19:00"; got != want {
		t.Errorf("off detail = %q, want %q", got, want)
	}
	off.Variables.Custom[themeDayStartKey] = "06:30"
	off.Variables.Custom[themeNightStartKey] = "21:45"
	if got, want := themeScheduleDetail(off), "A day theme from 06:30, a night theme from 21:45"; got != want {
		t.Errorf("off detail with times = %q, want %q", got, want)
	}

	// Two equal times mean no switch: the line says the day theme runs all day.
	c := themeScheduleTestConfig()
	c.Variables.Custom[themeDayStartKey] = "07:00"
	c.Variables.Custom[themeNightStartKey] = "07:00"
	if got, want := themeScheduleDetail(c), "Light all day · day and night start at the same time"; got != want {
		t.Errorf("equal times detail = %q, want %q", got, want)
	}

	// A theme that owns the screen pauses the schedule and says so.
	c.Variables.Custom[themeDayStartKey] = "07:00"
	c.Variables.Custom[themeNightStartKey] = "19:00"
	c.Variables.Custom["theme_preset"] = "highcontrast"
	if got, want := themeScheduleDetail(c), "Paused while "+GetThemePreset("highcontrast").Name+" is on"; got != want {
		t.Errorf("hands-off detail = %q, want %q", got, want)
	}
}

func TestThemeScheduleToggleRow(t *testing.T) {
	themeScheduleTestScope(t)
	row := themeScheduleToggleRow()
	if row.ID != "timeTheme" || row.Kind != setKindToggle {
		t.Fatalf("toggle row = %q, kind %v", row.ID, row.Kind)
	}
	if row.Label != "Light & dark by time of day" {
		t.Errorf("toggle label = %q", row.Label)
	}
	c := &Config{Variables: Variables{Custom: map[string]interface{}{
		themeWallpapersKey: "false",
		"theme_preset":     "midnight",
	}}}
	if row.Get(c) {
		t.Fatal("Light & dark by time of day is on by default")
	}
	row.Set(c, true)
	if !row.Get(c) {
		t.Fatal("turning the switch on did not store timeOfDayTheme")
	}
	if got, _ := customString(c.Variables.Custom, themeNightKey); got != "midnight" {
		t.Errorf("seeded night theme = %q, want midnight", got)
	}
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != themeDefaultDay {
		t.Errorf("seeded day theme = %q, want %q", got, themeDefaultDay)
	}
	row.Set(c, false)
	if row.Get(c) {
		t.Fatal("turning the switch off did not store timeOfDayTheme")
	}
}

func TestThemeScheduleThemeRows(t *testing.T) {
	themeScheduleTestScope(t)
	conv := themeScheduleAddTestConversion(t)
	c := themeScheduleTestConfig()

	day := themeScheduleThemeRow(true)
	night := themeScheduleThemeRow(false)
	if day.ID != "timeThemeDay" || night.ID != "timeThemeNight" {
		t.Fatalf("theme row ids = %q, %q", day.ID, night.ID)
	}
	if day.Label != "Day theme" || night.Label != "Night theme" {
		t.Fatalf("theme row labels = %q, %q", day.Label, night.Label)
	}

	// The stops are colour themes only: no accessibility palettes, no total
	// conversions, and each says Light or Dark.
	for _, row := range []setRow{day, night} {
		opts := row.Options(c)
		if len(opts) == 0 {
			t.Fatalf("%s has no stops", row.ID)
		}
		for _, o := range opts {
			p, ok := themePresets[o.Value]
			if !ok {
				t.Errorf("%s offers unknown theme %q", row.ID, o.Value)
				continue
			}
			if p.Kind == themeKindConversion || a11yIsA11yPreset(o.Value) || o.Value == conv {
				t.Errorf("%s offers %q, which is not a colour theme", row.ID, o.Value)
			}
			if want := map[bool]string{true: "Light", false: "Dark"}[themePresetIsLight(o.Value)]; o.Note != want {
				t.Errorf("%s stop %q note = %q, want %q", row.ID, o.Value, o.Note, want)
			}
		}
	}

	// The day row shows and stores the picked theme.
	if got := day.Value(c); got != "Light" {
		t.Errorf("default day theme = %q, want Light", got)
	}
	if got := night.Value(c); got != "Hub" {
		t.Errorf("default night theme = %q, want Hub", got)
	}
	day.Choose(c, "ocean")
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != "ocean" {
		t.Errorf("chosen day theme stored as %q, want ocean", got)
	}
	if got := day.Value(c); got != "Ocean" {
		t.Errorf("day row value after choosing ocean = %q", got)
	}
	if got := day.SheetValue(c); got != "ocean" {
		t.Errorf("day sheet value = %q, want ocean", got)
	}
	if idx := day.Current(c); idx < 0 || day.Options(c)[idx].Value != "ocean" {
		t.Errorf("day row Current = %d, want the ocean stop", idx)
	}
	if got := night.Value(c); got != "Hub" {
		t.Errorf("choosing a day theme changed the night row to %q", got)
	}

	// A slot holding a total conversion or an accessibility palette reads as default.
	c.Variables.Custom[themeDayKey] = conv
	if got := day.Value(c); got != "Light" {
		t.Errorf("conversion in the day slot showed %q, want Light", got)
	}
	c.Variables.Custom[themeDayKey] = "highcontrast"
	if got := day.Value(c); got != "Light" {
		t.Errorf("accessibility palette in the day slot showed %q, want Light", got)
	}

	// Off, the rows are greyed and say how to turn them on.
	off := themeScheduleTestConfig()
	off.Variables.Custom["timeOfDayTheme"] = "false"
	if !day.Disabled(off) || !night.Disabled(off) {
		t.Error("theme rows are not disabled while the switch is off")
	}
	if got := day.Detail(off); !strings.Contains(got, "Turn Light & dark by time of day on") {
		t.Errorf("disabled day detail = %q", got)
	}
	if got := day.Detail(c); !strings.Contains(got, "A lists every theme") {
		t.Errorf("day detail while on = %q", got)
	}
}

func TestThemeScheduleTimeRows(t *testing.T) {
	themeScheduleTestScope(t)
	c := themeScheduleTestConfig()

	day := themeScheduleTimeRow(true)
	night := themeScheduleTimeRow(false)
	if day.ID != "timeThemeDayAt" || night.ID != "timeThemeNightAt" {
		t.Fatalf("time row ids = %q, %q", day.ID, night.ID)
	}
	if got := day.Value(c); got != "07:00" {
		t.Errorf("default day time = %q, want 07:00", got)
	}
	if got := night.Value(c); got != "19:00" {
		t.Errorf("default night time = %q, want 19:00", got)
	}

	opts := day.Options(c)
	if len(opts) != 48 {
		t.Fatalf("day time stops = %d, want 48", len(opts))
	}
	if opts[0].Value != "00:00" || opts[14].Value != "07:00" || opts[47].Value != "23:30" {
		t.Errorf("time stops = %q, %q, %q; want 00:00, 07:00, 23:30", opts[0].Value, opts[14].Value, opts[47].Value)
	}
	if idx := day.Current(c); idx != 14 {
		t.Errorf("day time Current = %d, want 14", idx)
	}

	night.Choose(c, "21:30")
	if got, _ := customString(c.Variables.Custom, themeNightStartKey); got != "21:30" {
		t.Errorf("chosen night time stored as %q, want 21:30", got)
	}
	if got := night.Value(c); got != "21:30" {
		t.Errorf("night time row value = %q, want 21:30", got)
	}
	night.Choose(c, "25:99")
	if got, _ := customString(c.Variables.Custom, themeNightStartKey); got != "21:30" {
		t.Errorf("a bad clock string was stored: %q", got)
	}

	// A hand-edited time between the half hours is a stop of its own.
	c.Variables.Custom[themeDayStartKey] = "07:10"
	opts = day.Options(c)
	if len(opts) != 49 {
		t.Fatalf("time stops with 07:10 = %d, want 49", len(opts))
	}
	if opts[14].Value != "07:00" || opts[15].Value != "07:10" || opts[16].Value != "07:30" {
		t.Errorf("stops around 07:10 = %q, %q, %q", opts[14].Value, opts[15].Value, opts[16].Value)
	}
	if got := day.Value(c); got != "07:10" {
		t.Errorf("day time value with 07:10 = %q", got)
	}
	if idx := day.Current(c); idx != 15 {
		t.Errorf("day time Current with 07:10 = %d, want 15", idx)
	}

	off := themeScheduleTestConfig()
	off.Variables.Custom["timeOfDayTheme"] = "false"
	if !day.Disabled(off) || !night.Disabled(off) {
		t.Error("time rows are not disabled while the switch is off")
	}
}

func TestThemeScheduleSeasonalPalette(t *testing.T) {
	themeScheduleTestScope(t)
	row := seasonalThemeRow()
	if row.ID != "seasonalTheme" || row.Kind != setKindToggle {
		t.Fatalf("seasonal row = %q, kind %v", row.ID, row.Kind)
	}
	if row.Label != "Seasonal palette" {
		t.Errorf("seasonal label = %q", row.Label)
	}
	off := themeScheduleTestConfig()
	off.Variables.Custom["timeOfDayTheme"] = "false"
	if row.Visible(off) || !row.Disabled(off) {
		t.Error("Seasonal palette is shown while the schedule is off")
	}

	c := themeScheduleTestConfig()
	c.Variables.Custom["theme_preset"] = "light"
	themeScheduleSeed(c) // day "light" (automatic), night "hub"
	if !row.Visible(c) || row.Disabled(c) {
		t.Error("Seasonal palette is hidden while the schedule is on")
	}
	day := themeScheduleThemeRow(true)
	seasonNow := seasonalPaletteFor(time.Now().Month())

	// Turning Seasonal palette on applies the palette for the month at once,
	// and the day row shows it while the stored day theme stays as it was.
	row.Set(c, true)
	if !row.Get(c) {
		t.Fatal("Seasonal palette was not stored")
	}
	if nowWant, nowDay := themeScheduleWanted(c, time.Now()); nowDay && nowWant != seasonNow {
		t.Errorf("day theme with Seasonal palette on = %q, want %q", nowWant, seasonNow)
	}
	if got, want := themePresetName(c), themeScheduleWantedAtNow(c); got != want {
		t.Errorf("preset after turning Seasonal palette on = %q, want %q", got, want)
	}
	if lastTimeOfDayBucket == themePhaseUnknown {
		t.Error("turning Seasonal palette on did not re-evaluate the phase")
	}
	if got, want := day.Value(c), GetThemePreset(seasonNow).Name; got != want {
		t.Errorf("day row value with Seasonal palette on = %q, want %q", got, want)
	}
	if idx := day.Current(c); idx < 0 || day.Options(c)[idx].Value != seasonNow {
		t.Errorf("day row Current = %d, want the %s stop", idx, seasonNow)
	}
	if got := day.Detail(c); !strings.Contains(got, "Seasonal palette") {
		t.Errorf("day row detail with Seasonal palette on = %q", got)
	}
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != "light" {
		t.Errorf("the stored day theme changed to %q", got)
	}

	// In December the noon switch brings the seasonal palette (lavender).
	c.Variables.Custom["theme_preset"] = "light"
	if got, phase := themeScheduleStep(c, themeScheduleAt(12, 0), themePhaseNight); got != "lavender" || phase != themePhaseDay {
		t.Errorf("noon with Seasonal palette = %q, phase %d; want lavender, day", got, phase)
	}
	if got, phase := themeScheduleStep(c, themeScheduleAt(12, 5), themePhaseDay); got != "" || phase != themePhaseDay {
		t.Errorf("same day with Seasonal palette = %q, phase %d; want no apply", got, phase)
	}

	// A day theme picked by hand on the row wins over the season.
	day.Choose(c, "ocean")
	if got, _ := customString(c.Variables.Custom, themeDayKey); got != "ocean" {
		t.Errorf("hand-picked day theme = %q, want ocean", got)
	}
	if got, _ := themeScheduleWanted(c, themeScheduleAt(12, 0)); got != "ocean" {
		t.Errorf("day theme after the hand pick = %q, want ocean", got)
	}
	if got := day.Value(c); got != "Ocean" {
		t.Errorf("day row value after the hand pick = %q, want Ocean", got)
	}
	if got := day.Detail(c); strings.Contains(got, "Seasonal palette") {
		t.Errorf("day row still says Seasonal palette after a hand pick: %q", got)
	}

	// Turning Seasonal palette off restores the hand-picked day theme; turning
	// it on again brings the season back.
	row.Set(c, false)
	if row.Get(c) {
		t.Fatal("Seasonal palette was not turned off")
	}
	if got, _ := themeScheduleWanted(c, themeScheduleAt(12, 0)); got != "ocean" {
		t.Errorf("day theme with Seasonal palette off = %q, want ocean", got)
	}
	row.Set(c, true)
	if got, _ := themeScheduleWanted(c, themeScheduleAt(12, 0)); got != "lavender" {
		t.Errorf("day theme after turning Seasonal palette on again = %q, want lavender", got)
	}
	if got, want := day.Value(c), GetThemePreset(seasonNow).Name; got != want {
		t.Errorf("day row after turning Seasonal palette on again = %q, want %q", got, want)
	}

	// A theme picked by hand from the gallery is stored as the day theme too.
	themeScheduleNoteManualPickAt(c, "sakura", themeScheduleAt(12, 0))
	if got, _ := themeScheduleWanted(c, themeScheduleAt(12, 0)); got != "sakura" {
		t.Errorf("day theme after a gallery pick = %q, want sakura", got)
	}

	// The equal-times line names the seasonal palette too.
	c2 := themeScheduleTestConfig()
	c2.Variables.Custom[themeDayStartKey] = "07:00"
	c2.Variables.Custom[themeNightStartKey] = "07:00"
	seasonalThemeRow().Set(c2, true)
	want := GetThemePreset(seasonNow).Name + " all day · day and night start at the same time"
	if got := themeScheduleDetail(c2); got != want {
		t.Errorf("equal times with Seasonal palette = %q, want %q", got, want)
	}
}

// themeScheduleWantedAtNow is the day or night theme wanted at this moment.
func themeScheduleWantedAtNow(c *Config) string {
	want, _ := themeScheduleWanted(c, time.Now())
	return want
}

func TestApplyTimeOfDayThemeSwitchesAndReturns(t *testing.T) {
	themeScheduleTestScope(t)
	c := themeScheduleTestConfig()
	c.Variables.Custom["theme_preset"] = "light"

	// 12:00: the day theme is already on screen; nothing changes.
	if got := applyTimeOfDayTheme(c, themeScheduleAt(12, 0)); got != "" {
		t.Fatalf("noon tick applied %q, want none", got)
	}
	// 19:00: night falls; the night theme is applied and becomes the preset.
	if got := applyTimeOfDayTheme(c, themeScheduleAt(19, 0)); got != "hub" {
		t.Fatalf("19:00 tick applied %q, want hub", got)
	}
	if got := themePresetName(c); got != "hub" {
		t.Fatalf("preset after the evening switch = %q, want hub", got)
	}
	if got := applyTimeOfDayTheme(c, themeScheduleAt(19, 5)); got != "" {
		t.Errorf("19:05 tick applied %q, want none", got)
	}
	// 07:00 next morning: the day theme comes back.
	if got := applyTimeOfDayTheme(c, themeScheduleAt(7, 0)); got != "light" {
		t.Fatalf("07:00 tick applied %q, want light", got)
	}
	if got := themePresetName(c); got != "light" {
		t.Fatalf("preset after the morning switch = %q, want light", got)
	}

	// A theme picked by hand at 21:00 stands and becomes the night theme.
	applyThemePreset(c, "ocean", false)
	themeScheduleNoteManualPickAt(c, "ocean", themeScheduleAt(21, 0))
	if got := applyTimeOfDayTheme(c, themeScheduleAt(21, 0)); got != "" {
		t.Fatalf("hand-picked theme was replaced by %q", got)
	}
	if got := themePresetName(c); got != "ocean" {
		t.Errorf("preset after the hand pick = %q, want ocean", got)
	}
	if got, _ := customString(c.Variables.Custom, themeNightKey); got != "ocean" {
		t.Errorf("night slot after the hand pick = %q, want ocean", got)
	}
	// The next morning still switches back to the day theme.
	if got := applyTimeOfDayTheme(c, themeScheduleAt(7, 0)); got != "light" {
		t.Errorf("morning after the hand pick applied %q, want light", got)
	}
}
