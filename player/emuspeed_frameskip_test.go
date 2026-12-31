package main

// emuspeed_frameskip_test.go pins the two "drop the work when the game falls
// behind" settings: Dolphin's own VI Skip (dolphin_vi_skip — every shipped
// level writes it off, because on this chip every frame is behind and the VI
// update it drops is one a boot sequence can wait on, which is the intro-screen
// stop; the player's row On is merged afterwards and can still enable it for a
// game that needs it; see dolphin_speed.go) and ARMSX2's EE Cycle Skip
// (armsx2_ee_cycle_skip — the core's nearest trade to a frameskip, since ARMSX2
// has no frame-skip option at all). Both default to the cores' own "off", both
// are written for one launch only, and both rows are checked through the real
// settings model and the real launch hooks.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ── The options themselves ───────────────────────────────────────────────

// ARMSX2's own table (pcsx2-libretro/Main.cpp): disabled|mild|moderate|maximum,
// disabled the default. A value outside it is one RetroArch drops.
func TestPS2CycleSkipRatesAreArmsx2sOwn(t *testing.T) {
	own := map[string]bool{"disabled": true, "mild": true, "moderate": true, "maximum": true}
	if ps2CycleSkipOff != "disabled" {
		t.Fatalf("the off value is %q, want ARMSX2's default %q", ps2CycleSkipOff, "disabled")
	}
	if len(ps2CycleSkipRates) != 4 {
		t.Errorf("the row offers %d stops, want the core's 4", len(ps2CycleSkipRates))
	}
	for _, rate := range ps2CycleSkipRates {
		if !own[rate] {
			t.Errorf("the row offers %q, which armsx2_ee_cycle_skip does not take", rate)
		}
	}
	if !slices.Equal(ps2CycleSkipRates, []string{"disabled", "mild", "moderate", "maximum"}) {
		t.Errorf("the row's order is %v, want off first then the core's own order", ps2CycleSkipRates)
	}
}

func TestPS2CycleSkipWritesOnlyWhenChosen(t *testing.T) {
	if v := ps2CycleSkipValue(&Config{}); len(v) != 0 {
		t.Fatalf("an unset setting wrote %+v, want nothing", v)
	}
	if v := ps2CycleSkipValue(clockConfig(ps2CycleSkipKey, "nonsense")); len(v) != 0 {
		t.Fatalf("an unknown value wrote %+v, want nothing", v)
	}
	if got := ps2CycleSkipFrom(clockConfig(ps2CycleSkipKey, " MODERATE ")); got != "moderate" {
		t.Fatalf("a stored %q read back as %q, want moderate", " MODERATE ", got)
	}
	for _, rate := range []string{"mild", "moderate", "maximum"} {
		v := ps2CycleSkipValue(clockConfig(ps2CycleSkipKey, rate))
		if len(v) != 1 || v[0].Key != "armsx2_ee_cycle_skip" || v[0].Value != rate {
			t.Fatalf("%s wrote %+v, want armsx2_ee_cycle_skip = %s", rate, v, rate)
		}
		text, changed := raScopeApplyText("", v)
		if !changed || !strings.Contains(text, `armsx2_ee_cycle_skip = "`+rate+`"`) {
			t.Fatalf("%s did not reach the options text:\n%s", rate, text)
		}
	}
}

// No speed level writes either CPU trade — the player's rows are the only
// writers — so a level can never carry a cycle hack.
func TestNoSpeedLevelCarriesACycleTrade(t *testing.T) {
	for core, table := range emuSpeedCoreTables {
		for _, o := range table {
			if strings.Contains(o.Key, "ee_cycle") {
				t.Errorf("core %q's level table carries %s: a level must not change the EE's timing", core, o.Key)
			}
		}
	}
}

// The accurate-timing retry exists because the fast options broke the picture,
// so it resets the cycle skip with the stock clock.
func TestPS2AccurateRetryAlsoDropsCycleSkip(t *testing.T) {
	found := false
	for _, v := range ps2AccurateOptionValues() {
		if v.Key == "armsx2_ee_cycle_skip" {
			found = true
			if v.Value != "disabled" {
				t.Fatalf("the accurate retry sets %s = %q, want disabled", v.Key, v.Value)
			}
		}
	}
	if !found {
		t.Fatal("the accurate retry leaves the cycle skip as it was; a broken picture would get the hack back")
	}
}

// ── Dolphin's VI Skip, the levels' frame skipping made the player's ───────

func TestDolphinFrameskipOpts(t *testing.T) {
	for name, c := range map[string]*Config{
		"unset":     {},
		"automatic": clockConfig(dolphinFrameskipKey, dolphinFrameskipAuto),
		"unknown":   clockConfig(dolphinFrameskipKey, "sometimes"),
	} {
		if opt := dolphinFrameskipOpt(c); opt != nil {
			t.Errorf("%s frame skipping wrote %+v, want the level's own", name, *opt)
		}
	}
	on := dolphinFrameskipOpt(clockConfig(dolphinFrameskipKey, "ON"))
	if on == nil || on.Key != "dolphin_vi_skip" || on.Value != "enabled" || !on.Always {
		t.Fatalf("On wrote %+v, want dolphin_vi_skip = enabled (always)", on)
	}
	off := dolphinFrameskipOpt(clockConfig(dolphinFrameskipKey, dolphinFrameskipOff))
	if off == nil || off.Key != "dolphin_vi_skip" || off.Value != "disabled" || !off.Always {
		t.Fatalf("Off wrote %+v, want dolphin_vi_skip = disabled (always)", off)
	}

	// Every shipped level writes Dolphin's VI Skip off. Fastest used to turn
	// it on, and that is the option that stopped games at their intro here; a
	// level that merely omitted the key would leave an old enabled value in the
	// core's options file.
	viSkip := func(table []dolphinSpeedOpt) (string, int) {
		val, n := "", 0
		for _, o := range table {
			if o.Key == "dolphin_vi_skip" {
				val, n = o.Value, n+1
			}
		}
		return val, n
	}
	for _, level := range []string{dolphinSpeedFast, dolphinSpeedFastest, dolphinSpeedExtreme} {
		if val, n := viSkip(dolphinSpeedTable(level)); n != 1 || val != "disabled" {
			t.Fatalf("%s carries %d VI Skip entries (%q), want one disabled", dolphinSpeedLabel(level), n, val)
		}
	}

	// The player's choice replaces the level's entry rather than writing twice,
	// so On can still enable it and Off really is off under Fastest.
	onMerged := dolphinSpeedMerge(dolphinSpeedTable(dolphinSpeedFastest), on)
	if val, n := viSkip(onMerged); n != 1 || val != "enabled" {
		t.Fatalf("On under Fastest gave %d entries (%q), want one enabled", n, val)
	}
	merged := dolphinSpeedMerge(dolphinSpeedTable(dolphinSpeedFastest), off)
	if val, n := viSkip(merged); n != 1 || val != "disabled" {
		t.Fatalf("Off under Fastest gave %d entries (%q), want one disabled", n, val)
	}
	text, _ := raScopeApplyText("", []raScopeValue{{Key: "dolphin_vi_skip", Value: "disabled"}})
	if strings.Count(text, "dolphin_vi_skip") != 1 {
		t.Fatalf("the options text holds more than one VI Skip line:\n%s", text)
	}

	// Automatic keeps the level's off: no measured frame rate turns it on.
	if val, n := viSkip(dolphinSpeedMerge(dolphinSpeedTable(dolphinSpeedFastest), nil)); n != 1 || val != "disabled" {
		t.Fatalf("Automatic wrote %d VI Skip entries (%q), want one disabled", n, val)
	}
}

// ── In the real settings model ───────────────────────────────────────────

func TestFrameskipRowsAreRegisteredAndVisible(t *testing.T) {
	type found struct {
		row     setRow
		section string
	}
	scan := func() map[string]found {
		out := map[string]found{}
		for _, sec := range setSections() {
			for _, row := range sec.Rows {
				switch row.ID {
				case dolphinFrameskipKey, ps2CycleSkipKey:
					out[row.ID] = found{row: row, section: sec.ID}
				}
			}
		}
		return out
	}

	clockTestHandheld(t, socA133P)
	rows := scan()
	want := map[string]struct {
		label   string
		labels  []string
		mid     string
		hasHint string
	}{
		dolphinFrameskipKey: {"GameCube frame skipping", []string{"Automatic", "On", "Off"}, "on", "VI Skip"},
		ps2CycleSkipKey:     {"PS2 cycle skip", []string{"Automatic", "Off", "Mild", "Moderate", "Maximum"}, "moderate", "frameskip"},
	}
	for id, w := range want {
		f, ok := rows[id]
		if !ok {
			t.Fatalf("the settings model has no row %q", id)
		}
		if f.section != raTuneSettingsSection {
			t.Errorf("row %q sits in section %q, want the Emulation page", id, f.section)
		}
		if f.row.Label != w.label {
			t.Errorf("row %q is labelled %q, want %q", id, f.row.Label, w.label)
		}
		if !f.row.Visible(&Config{}) {
			t.Errorf("row %q is hidden on the handheld that plays it", id)
		}
		opts := f.row.Options(&Config{})
		if len(opts) != len(w.labels) {
			t.Fatalf("row %q offers %d stops, want %d", id, len(opts), len(w.labels))
		}
		for i, label := range w.labels {
			if opts[i].Label != label {
				t.Errorf("row %q stop %d is %q, want %q", id, i, opts[i].Label, label)
			}
		}
		if got := opts[f.row.Current(clockConfig(id, w.mid))].Value; got != w.mid {
			t.Errorf("row %q shows %q for a chosen %s", id, got, w.mid)
		}
		if detail := f.row.Detail(&Config{}); !strings.Contains(detail, w.hasHint) {
			t.Errorf("row %q's own words do not mention %q: %q", id, w.hasHint, detail)
		}
	}

	// The PS2 row follows the PlayStation 2 switch, as its speed and clock rows
	// do; the GameCube row follows the console being offered at all, as its
	// clock row does.
	ps2Off := &Config{Variables: Variables{Custom: map[string]interface{}{ps2Setting: false}}}
	if rows[ps2CycleSkipKey].row.Visible(ps2Off) {
		t.Errorf("the PS2 cycle skip row is visible with PlayStation 2 switched off")
	}
	if !rows[dolphinFrameskipKey].row.Visible(ps2Off) {
		t.Errorf("switching PlayStation 2 off hid the GameCube frame skipping row")
	}

	// Off the handheld neither console is played, so neither row is shown.
	clockTestHandheld(t, "")
	for id := range want {
		if rows[id].row.Visible(&Config{}) {
			t.Errorf("row %q is visible on a PC, where the console is not offered", id)
		}
	}
}

// On/Off is a choice with no third state: choosing Automatic again is the only
// way back to the level's answer, and the toast says which one was taken.
func TestFrameskipRowChoices(t *testing.T) {
	row := dolphinFrameskipSettingsRow()
	for _, value := range []string{"on", "off", "automatic"} {
		c := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
		row.Choose(c, value)
		stored, _ := customString(c.Variables.Custom, dolphinFrameskipKey)
		want := value
		if value == "automatic" {
			want = dolphinFrameskipAuto
		}
		if stored != want {
			t.Errorf("choosing %q stored %q, want %q", value, stored, want)
		}
	}
	c := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	row.Choose(c, "nonsense")
	if stored, _ := customString(c.Variables.Custom, dolphinFrameskipKey); stored != dolphinFrameskipAuto {
		t.Errorf("an unknown choice stored %q, want Automatic", stored)
	}
}

// ── Around a real launch ─────────────────────────────────────────────────

func TestDolphinFrameskipAppliesAndRevertsAroundALaunch(t *testing.T) {
	t.Run("On at Dolphin's own", func(t *testing.T) {
		raScopeTestSetup(t)
		launcher, _, opt := clockTestInstall(t)
		clockTestHandheld(t, socA133P)
		clockTestLaunch(t)
		appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
			dolphinSpeedSetting: dolphinSpeedOwn, dolphinFrameskipKey: dolphinFrameskipOn,
		}}}
		pre := raScopeRead(t, opt)
		game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

		dolphinSpeedPrepare(launcher, game)

		applied := raScopeRead(t, opt)
		if !strings.Contains(applied, `dolphin_vi_skip = "enabled"`) {
			t.Fatalf("the launch did not turn Dolphin's VI Skip on:\n%s", applied)
		}
		if n := raScopeRestoreNow(t); n == 0 {
			t.Fatal("the launch wrote VI Skip but the restore restored nothing")
		}
		if got := raScopeRead(t, opt); got != pre {
			t.Fatalf("after the launch the file is\n%q\nwant its pre-launch bytes\n%q", got, pre)
		}
	})

	t.Run("Off under Fastest", func(t *testing.T) {
		raScopeTestSetup(t)
		launcher, _, opt := clockTestInstall(t)
		clockTestHandheld(t, socA133P)
		clockTestLaunch(t)
		appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
			dolphinSpeedSetting: dolphinSpeedFastest, dolphinFrameskipKey: dolphinFrameskipOff,
		}}}
		pre := raScopeRead(t, opt)
		game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

		dolphinSpeedPrepare(launcher, game)

		applied := raScopeRead(t, opt)
		if n := strings.Count(applied, "dolphin_vi_skip"); n != 1 {
			t.Fatalf("the file has %d VI Skip lines, want one:\n%s", n, applied)
		}
		if !strings.Contains(applied, `dolphin_vi_skip = "disabled"`) {
			t.Fatalf("Off under Fastest left VI Skip on:\n%s", applied)
		}
		// Fastest's other trades are still there.
		if !strings.Contains(applied, `dolphin_fast_disc_speed = "enabled"`) {
			t.Fatalf("turning skipping off dropped Fastest's other trades:\n%s", applied)
		}
		raScopeRestoreNow(t)
		if got := raScopeRead(t, opt); got != pre {
			t.Fatalf("after the launch the file is\n%q\nwant its pre-launch bytes\n%q", got, pre)
		}
	})
}

// TestDolphinFrameskipAutomaticAtOwn: at Dolphin's own speed level with frame
// skipping Automatic, the launch writes no speed trade or clock of its own.
// With Faster game loading on (the default) it does write Dolphin's loading
// options; with that setting off it writes nothing at all.
func TestDolphinFrameskipAutomaticAtOwn(t *testing.T) {
	game := func(opt string) libraryGame {
		return libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}
	}

	t.Run("Faster loading writes only the loading options", func(t *testing.T) {
		raScopeTestSetup(t)
		launcher, _, opt := clockTestInstall(t)
		clockTestHandheld(t, socA133P)
		clockTestLaunch(t)
		appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
			dolphinSpeedSetting: dolphinSpeedOwn, dolphinFrameskipKey: dolphinFrameskipAuto,
		}}}
		pre := raScopeRead(t, opt)

		dolphinSpeedPrepare(launcher, game(opt))

		applied := raScopeRead(t, opt)
		for _, want := range []string{
			`dolphin_fast_disc_speed = "enabled"`,
			`dolphin_skip_gc_bios = "enabled"`,
			`dolphin_disc_based_games_boot_to_wii_menu = "disabled"`,
		} {
			if !strings.Contains(applied, want) {
				t.Errorf("Faster game loading at Dolphin's own did not write %s:\n%s", want, applied)
			}
		}
		for _, notWant := range []string{"dolphin_vi_skip", "dolphin_cpu_core", "dolphin_efb_scale"} {
			if strings.Contains(applied, notWant) {
				t.Errorf("Dolphin's own speed level wrote a speed trade %s:\n%s", notWant, applied)
			}
		}
		// The clock line in the file is the one clockTestInstall wrote; the
		// launch must not add or rewrite it.
		if strings.Count(applied, "dolphin_cpu_clock_rate") != strings.Count(pre, "dolphin_cpu_clock_rate") {
			t.Errorf("Dolphin's own speed level changed the CPU clock line:\n%s", applied)
		}
		if n := raScopeRestoreNow(t); n == 0 {
			t.Fatal("the launch wrote loading options but the restore restored nothing")
		}
		if got := raScopeRead(t, opt); got != pre {
			t.Fatalf("after the launch the file is\n%q\nwant its pre-launch bytes\n%q", got, pre)
		}
	})

	t.Run("With Faster loading off writes nothing", func(t *testing.T) {
		dir := raScopeTestSetup(t)
		launcher, _, opt := clockTestInstall(t)
		clockTestHandheld(t, socA133P)
		clockTestLaunch(t)
		appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
			dolphinSpeedSetting: dolphinSpeedOwn, dolphinFrameskipKey: dolphinFrameskipAuto, fastLoadKey: false,
		}}}
		pre := raScopeRead(t, opt)

		dolphinSpeedPrepare(launcher, game(opt))

		if got := raScopeRead(t, opt); got != pre {
			t.Fatalf("Automatic at Dolphin's own with Faster loading off changed the file:\n%s", got)
		}
		if _, err := os.Stat(filepath.Join(dir, raScopeJournalName)); err == nil {
			t.Error("Automatic at Dolphin's own with Faster loading off wrote a launch journal")
		}
	})
}

func TestPS2CycleSkipAppliesAndRevertsAroundALaunch(t *testing.T) {
	for _, rate := range []string{"mild", "maximum"} {
		t.Run(rate, func(t *testing.T) {
			raScopeTestSetup(t)
			launcher, opt, _ := clockTestInstall(t)
			clockTestHandheld(t, socA133P)
			clockTestLaunch(t)
			appConfig = clockConfig(ps2CycleSkipKey, rate)
			pre := raScopeRead(t, opt)
			game := libraryGame{Title: "A PS2 game", System: ps2SystemName, Path: filepath.Join(filepath.Dir(opt), "game.iso")}

			ps2CPUTradesPrepare(launcher, game)

			applied := raScopeRead(t, opt)
			if want := `armsx2_ee_cycle_skip = "` + rate + `"`; !strings.Contains(applied, want) {
				t.Fatalf("the launch did not write %s; the file is\n%s", want, applied)
			}
			if n := raScopeRestoreNow(t); n == 0 {
				t.Fatalf("the launch wrote %s but the restore restored nothing", rate)
			}
			if got := raScopeRead(t, opt); got != pre {
				t.Fatalf("after the launch the file is\n%q\nwant its pre-launch bytes\n%q", got, pre)
			}
		})
	}
}

func TestPS2CycleSkipOffPinsTheCoreOff(t *testing.T) {
	dir := raScopeTestSetup(t)
	launcher, opt, _ := clockTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = clockConfig(ps2CycleSkipKey, ps2CycleSkipOff)
	pre := raScopeRead(t, opt)
	game := libraryGame{Title: "A PS2 game", System: ps2SystemName, Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	ps2CPUTradesPrepare(launcher, game)

	// A pinned Off writes the core's disabled value, so it beats Fastest's
	// automatic maximum. The launch is still Fastest on this chip, so the
	// level's own CPU underclock is written (50%, see emuspeed_clock_test.go).
	applied := raScopeRead(t, opt)
	if got, had := raConfigGet(applied, "armsx2_ee_cycle_skip"); !had || got != ps2CycleSkipOff {
		t.Fatalf("Off left cycle skip = %q (had=%v), want %q:\n%s", got, had, ps2CycleSkipOff, applied)
	}
	if got, _ := raConfigGet(applied, "armsx2_ee_cycle_rate"); !raValueEqual(got, ps2EEClockFastest) {
		t.Fatalf("the launch left armsx2_ee_cycle_rate = %q, want Fastest's %s", got, ps2EEClockFastest)
	}
	if _, err := os.Stat(filepath.Join(dir, raScopeJournalName)); err != nil {
		t.Error("the launch wrote the clock but no launch journal")
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote the clock but the restore restored nothing")
	}
	if got := raScopeRead(t, opt); got != pre {
		t.Fatalf("after the launch the file is\n%q\nwant its pre-launch bytes\n%q", got, pre)
	}
}
