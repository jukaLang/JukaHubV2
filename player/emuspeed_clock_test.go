package main

// emuspeed_clock_test.go pins the two CPU clock settings the speed levels do
// not take: ARMSX2's EE Cycle Rate (armsx2_ee_cycle_rate) and Dolphin's CPU
// Clock Rate (dolphin_cpu_clock_rate). Both are the cores' own options, both
// default to the stock clock, and both are written for one launch only — so
// what is checked here is that the values are the cores' own spellings, that
// stock writes nothing at all, that the accurate-timing retry resets the PS2's
// clock with the rest of the picture, and — through the real settings model and
// the real launch hooks — that each row is where a player finds it and that its
// value reaches the options file a launch reads and is put back when it ends.
//
// The hooks are the device's: emuSpeedTestSoC stands in for a TrimUI's chip,
// because a PC running these tests cannot present one, and clockTestInstall
// makes an install the launch path accepts (a launcher whose first bytes name
// the cores, its config, and each core's options file).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clockConfig(key, value string) *Config {
	return &Config{Variables: Variables{Custom: map[string]interface{}{key: value}}}
}

// ── The options themselves ───────────────────────────────────────────────

// ARMSX2's own table (pcsx2-libretro/Main.cpp): 50%|60%|75%|100%|130%|180%|300%,
// default 100%. A value outside it is one RetroArch drops.
func TestPS2EEClockRatesAreArmsx2sOwn(t *testing.T) {
	own := map[string]bool{"50%": true, "60%": true, "75%": true, "100%": true, "130%": true, "180%": true, "300%": true}
	if ps2EEClockStock != "100%" {
		t.Fatalf("the stock clock is %q, want ARMSX2's default 100%%", ps2EEClockStock)
	}
	for _, rate := range ps2EEClockRates {
		if !own[rate] {
			t.Errorf("the row offers %q, which armsx2_ee_cycle_rate does not take", rate)
		}
	}
	if ps2EEClockRates[0] != ps2EEClockStock {
		t.Errorf("the row starts at %q, want the stock clock first", ps2EEClockRates[0])
	}
}

func TestPS2EEClockWritesOnlyWhenUnderclocked(t *testing.T) {
	if v := ps2EEClockValue(&Config{}); len(v) != 0 {
		t.Fatalf("an unset setting wrote %v, want nothing", v)
	}
	if v := ps2EEClockValue(clockConfig(ps2EEClockKey, ps2EEClockStock)); len(v) != 0 {
		t.Fatalf("the stock clock wrote %v, want nothing", v)
	}
	if got := ps2EEClockFrom(clockConfig(ps2EEClockKey, "66%")); got != ps2EEClockStock {
		t.Fatalf("an unknown rate read as %q, want the stock clock", got)
	}
	values := ps2EEClockValue(clockConfig(ps2EEClockKey, "75%"))
	if len(values) != 1 || values[0].Key != "armsx2_ee_cycle_rate" || values[0].Value != "75%" {
		t.Fatalf("75%% wrote %v, want armsx2_ee_cycle_rate = 75%%", values)
	}
	// What RetroArch reads: the option lands in ARMSX2's options text.
	text, changed := raScopeApplyText(ps2DefaultOptions, values)
	if !changed || !strings.Contains(text, `armsx2_ee_cycle_rate = "75%"`) {
		t.Fatalf("the underclock did not reach the options text:\n%s", text)
	}
	// The levels still never carry it: a game's own timing is not theirs.
	for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
		for _, o := range emuSpeedTableFor(ps2CoreName, level) {
			if o.Key == "armsx2_ee_cycle_rate" || o.Key == "armsx2_ee_cycle_skip" {
				t.Errorf("level %q writes the cycle hack %s", level, o.Key)
			}
		}
	}
}

// The accurate-timing retry exists to answer one question — were JukaHub's
// speed trades what crashed the start? — so it must hand the PS2 its own CPU
// clock back too.
func TestPS2AccurateRetryKeepsTheStockClock(t *testing.T) {
	var clock string
	for _, v := range ps2AccurateOptionValues() {
		if v.Key == "armsx2_ee_cycle_rate" {
			clock = v.Value
		}
	}
	if clock != ps2EEClockStock {
		t.Fatalf("the accurate retry wrote the CPU clock as %q, want %q", clock, ps2EEClockStock)
	}
}

// Dolphin's own table (Options.cpp): CPU Clock Rate 0.05–3.00, default 1.00;
// builds before the 2025 rebase spelled it "100%".
func TestDolphinClockOptUsesDolphinsSpellings(t *testing.T) {
	if opt := dolphinClockOpt(&Config{}); opt != nil {
		t.Fatalf("an unset setting wrote %+v, want nothing", *opt)
	}
	if opt := dolphinClockOpt(clockConfig(dolphinClockKey, dolphinClockStock)); opt != nil {
		t.Fatalf("the stock clock wrote %+v, want nothing", *opt)
	}
	for rate, old := range map[string]string{"0.80": "", "0.50": "50%"} {
		opt := dolphinClockOpt(clockConfig(dolphinClockKey, rate))
		if opt == nil {
			t.Fatalf("%s wrote nothing", rate)
		}
		if opt.Key != "dolphin_cpu_clock_rate" || opt.Value != rate || opt.Old != old || !opt.Always {
			t.Fatalf("%s wrote %+v, want dolphin_cpu_clock_rate = %s (old %q, always)", rate, *opt, rate, old)
		}
		values, _ := dolphinSpeedValues("", []dolphinSpeedOpt{*opt})
		text, changed := raScopeApplyText("", values)
		if !changed || !strings.Contains(text, `dolphin_cpu_clock_rate = "`+rate+`"`) {
			t.Fatalf("%s did not reach the options text:\n%s", rate, text)
		}
		// The player chose this in Settings, so it wins over the file — even
		// over a clock they set by hand in RetroArch's Core Options.
		again, kept := dolphinSpeedValues("dolphin_cpu_clock_rate = \"1.00\"\n", []dolphinSpeedOpt{*opt})
		if len(kept) != 0 || dolphinSpeedOptValue(again, "dolphin_cpu_clock_rate") != rate {
			t.Fatalf("%s left the file's own clock in place: %v (kept %v)", rate, again, kept)
		}
	}
	// An older build's spelling is followed when the file holds one.
	opt := dolphinClockOpt(clockConfig(dolphinClockKey, "0.50"))
	values, _ := dolphinSpeedValues("dolphin_cpu_clock_rate = \"100%\"\n", []dolphinSpeedOpt{*opt})
	if got := dolphinSpeedOptValue(values, "dolphin_cpu_clock_rate"); got != "50%" {
		t.Fatalf("an older build got %q, want its own 50%% spelling", got)
	}
}

// Both rows start at the stock clock, and both say so in their own words.
func TestClockRowsStartAtStock(t *testing.T) {
	rows := map[string]setRow{
		"PS2":      ps2EEClockSettingsRow(),
		"GameCube": dolphinClockSettingsRow(),
	}
	for name, row := range rows {
		opts := row.Options(&Config{})
		if len(opts) == 0 || opts[0].Label != "100%" {
			t.Errorf("%s row: first option = %+v, want 100%%", name, opts)
		}
		if got := row.Current(&Config{}); got != 0 {
			t.Errorf("%s row: unset setting shows option %d, want 0 (100%%)", name, got)
		}
	}
}

// ── In the real settings model ───────────────────────────────────────────

// clockTestHandheld makes the app believe it runs on a TrimUI with chip soc
// (the seam emuSpeedTestSoC), and returns a function that restores it.
func clockTestHandheld(t *testing.T, soc string) {
	t.Helper()
	prev := emuSpeedTestSoC
	emuSpeedTestSoC = soc
	t.Cleanup(func() { emuSpeedTestSoC = prev })
}

// TestClockRowsAreRegisteredAndVisible is the settings model itself: both rows
// are in Settings → Games & emulators (the real setSections), carry the labels
// the model shows, offer their rates in order, and are visible exactly where
// their console plays — and hidden on a PC, where neither emulator is offered.
func TestClockRowsAreRegisteredAndVisible(t *testing.T) {
	type found struct {
		row     setRow
		section string
	}
	scan := func() map[string]found {
		out := map[string]found{}
		for _, sec := range setSections() {
			for _, row := range sec.Rows {
				switch row.ID {
				case ps2EEClockKey, dolphinClockKey:
					out[row.ID] = found{row: row, section: sec.ID}
				}
			}
		}
		return out
	}

	clockTestHandheld(t, socA133P)
	rows := scan()
	want := map[string]string{
		ps2EEClockKey:   "PS2 CPU underclock",
		dolphinClockKey: "GameCube & Wii CPU clock",
	}
	for id, label := range want {
		f, ok := rows[id]
		if !ok {
			t.Fatalf("the settings model has no row %q", id)
		}
		if f.section != "games" {
			t.Errorf("row %q sits in section %q, want the Games & emulators page", id, f.section)
		}
		if f.row.Label != label {
			t.Errorf("row %q is labelled %q, want %q", id, f.row.Label, label)
		}
		if !f.row.Visible(&Config{}) {
			t.Errorf("row %q is hidden on the handheld that plays it", id)
		}
		// Both cores accept the middle stop as written: ARMSX2's own 75%, and
		// Dolphin's 0.80 — 0.75 is not a stop its clock enum has.
		opts := f.row.Options(&Config{})
		mid := "75%"
		if id == dolphinClockKey {
			mid = "80%"
		}
		if len(opts) != 3 || opts[0].Label != "100%" || opts[1].Label != mid || opts[2].Label != "50%" {
			t.Errorf("row %q offers %+v, want 100%% / %s / 50%%", id, opts, mid)
		}
		// The middle stop is stored in its own core's spelling ("75%" for
		// ARMSX2, "0.80" for Dolphin) and is the one the row shows.
		if got, want := opts[f.row.Current(clockConfig(id, opts[1].Value))].Label, opts[1].Label; got != want {
			t.Errorf("row %q shows %q for a chosen %s, want %q", id, got, opts[1].Value, want)
		}
	}

	// PS2 off hides its row and only its row; GameCube & Wii has no switch
	// here that is off by default.
	ps2Off := &Config{Variables: Variables{Custom: map[string]interface{}{ps2Setting: false}}}
	if rows[ps2EEClockKey].row.Visible(ps2Off) {
		t.Errorf("the PS2 CPU underclock row is visible with PlayStation 2 switched off")
	}
	if !rows[dolphinClockKey].row.Visible(ps2Off) {
		t.Errorf("switching PlayStation 2 off hid the GameCube & Wii CPU clock row")
	}

	// Off the handheld neither console is played, so neither row is shown.
	clockTestHandheld(t, "")
	for id := range want {
		if rows[id].row.Visible(&Config{}) {
			t.Errorf("row %q is visible on a PC, where the console is not offered", id)
		}
	}
}

// ── Around a real launch ─────────────────────────────────────────────────

// clockTestInstall makes an install the launch hooks accept: a launcher named
// "retroarch" whose first bytes name both cores (gameCoreFromLauncher reads
// those to tell which core a start runs), its config, and each core's options
// file at the stock clock. It also isolates the config candidates, so a real
// RetroArch on the test machine is never read or written.
func clockTestInstall(t *testing.T) (launcher, ps2Opt, dolphinOpt string) {
	t.Helper()
	dir := t.TempDir()
	launcher = filepath.Join(dir, "retroarch")
	raScopeWrite(t, launcher, "armsx2_libretro.so\ndolphin_libretro.so\n")
	raScopeWrite(t, filepath.Join(dir, "retroarch.cfg"), "global_core_options = \"false\"\n")
	ps2Opt = filepath.Join(dir, "config", "ARMSX2", "ARMSX2.opt")
	raScopeWrite(t, ps2Opt, ps2DefaultOptions+"armsx2_ee_cycle_rate = \"100%\"\n")
	dolphinOpt = filepath.Join(dir, "config", "dolphin-emu", "dolphin-emu.opt")
	raScopeWrite(t, dolphinOpt, "dolphin_cpu_clock_rate = \"1.00\"\n")
	prev := raTuneCandidates
	raTuneCandidates = func() []string { return nil }
	t.Cleanup(func() { raTuneCandidates = prev })
	return launcher, ps2Opt, dolphinOpt
}

// clockTestLaunch restores the global config the hooks read after the test.
func clockTestLaunch(t *testing.T) {
	t.Helper()
	prev := appConfig
	t.Cleanup(func() { appConfig = prev })
}

func TestPS2EEClockAppliesAndRevertsAroundALaunch(t *testing.T) {
	for _, rate := range []string{"75%", "50%"} {
		t.Run(rate, func(t *testing.T) {
			raScopeTestSetup(t)
			launcher, opt, _ := clockTestInstall(t)
			clockTestHandheld(t, socA133P)
			clockTestLaunch(t)
			appConfig = clockConfig(ps2EEClockKey, rate)
			pre := raScopeRead(t, opt)
			game := libraryGame{Title: "A PS2 game", System: ps2SystemName, Path: filepath.Join(filepath.Dir(opt), "game.iso")}

			ps2CPUTradesPrepare(launcher, game)

			applied := raScopeRead(t, opt)
			if want := `armsx2_ee_cycle_rate = "` + rate + `"`; !strings.Contains(applied, want) {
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

func TestPS2EEClockAtStockLeavesEverythingAlone(t *testing.T) {
	dir := raScopeTestSetup(t)
	launcher, opt, _ := clockTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = clockConfig(ps2EEClockKey, ps2EEClockStock)
	pre := raScopeRead(t, opt)
	game := libraryGame{Title: "A PS2 game", System: ps2SystemName, Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	ps2CPUTradesPrepare(launcher, game)

	if got := raScopeRead(t, opt); got != pre {
		t.Fatalf("the stock clock changed the file:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, raScopeJournalName)); err == nil {
		t.Errorf("the stock clock wrote a launch journal")
	}
}

func TestDolphinClockAppliesAndRevertsAroundALaunch(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt := clockTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = clockConfig(dolphinClockKey, "0.80")
	pre := raScopeRead(t, opt)
	game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	dolphinSpeedPrepare(launcher, game)

	applied := raScopeRead(t, opt)
	if !strings.Contains(applied, `dolphin_cpu_clock_rate = "0.80"`) {
		t.Fatalf("the launch did not write the chosen clock:\n%s", applied)
	}
	// The level's own trades are still written beside it (Automatic is
	// Extreme on this chip), so the clock is added to the launch, not instead
	// of it — and VI Skip is still nobody's trade.
	if !strings.Contains(applied, `dolphin_main_cpu_thread = "enabled"`) {
		t.Fatalf("the GameCube speed level did not reach the launch:\n%s", applied)
	}
	if strings.Contains(applied, `dolphin_vi_skip = "enabled"`) {
		t.Fatalf("the GameCube speed level turned VI Skip on:\n%s", applied)
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatalf("the launch wrote settings but the restore restored nothing")
	}
	if got := raScopeRead(t, opt); got != pre {
		t.Fatalf("after the launch the file is\n%q\nwant its pre-launch bytes\n%q", got, pre)
	}
}

// On a chip with the cores to spare, the stock clock row means Dolphin's own
// clock: Automatic there is Fastest, which writes no clock at all.
func TestDolphinClockAtStockWritesNoClock(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt := clockTestInstall(t)
	clockTestHandheld(t, socA523)
	clockTestLaunch(t)
	appConfig = &Config{}
	game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	dolphinSpeedPrepare(launcher, game)

	applied := raScopeRead(t, opt)
	if !strings.Contains(applied, `dolphin_cpu_clock_rate = "1.00"`) {
		t.Fatalf("the stock clock did not leave Dolphin's own clock in place:\n%s", applied)
	}
	if strings.Contains(applied, `dolphin_cpu_clock_rate = "0.80"`) {
		t.Fatalf("the stock setting wrote an underclock:\n%s", applied)
	}
	raScopeRestoreNow(t)
}

// On the A133P, Automatic is Extreme (2026-12-06: "for gamecube core is way too
// slow....we need to do advanced hacks that can run on Trimui Smart pro"), so
// the level's own 80% clock is written even though the player's CPU clock row
// is at its stock setting: the underclock is the level's trade there, and the
// row itself still overrides it (TestDolphinClockAppliesAndRevertsAroundALaunch).
func TestDolphinClockAtStockIsExtremesUnderclockOnTheSlowChip(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt := clockTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{}
	game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	dolphinSpeedPrepare(launcher, game)

	applied := raScopeRead(t, opt)
	if !strings.Contains(applied, `dolphin_cpu_clock_rate = "0.80"`) {
		t.Fatalf("Automatic on the A133P did not write Extreme's clock:\n%s", applied)
	}
	if !strings.Contains(applied, `dolphin_main_cpu_thread = "enabled"`) {
		t.Fatalf("Extreme did not reach the launch:\n%s", applied)
	}
	if strings.Contains(applied, `dolphin_vi_skip = "enabled"`) {
		t.Fatalf("Automatic on the A133P turned VI Skip on; the intro-stop option must stay out of every level:\n%s", applied)
	}
	raScopeRestoreNow(t)
}
