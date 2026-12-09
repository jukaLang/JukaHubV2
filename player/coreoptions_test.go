package main

// coreoptions_test.go checks every emulator core option this app can write for
// the PlayStation 2 and the GameCube/Wii against the cores' own declarations.
//
// The ground truth is player/testdata/coreoptions.json, extracted mechanically
// from the cores the app installs — ARMSX2's pcsx2-libretro/Main.cpp
// (kCoreVariables, the retro_variable list the core registers), the Dolphin
// libretro core's DolphinLibretro/Common/Options.{h,cpp} (option_defs, with the
// key strings from Options.h) and Azahar's citra_libretro/core_settings.cpp
// (option_definitions, whose keys are "citra_" + the HKeys name) — at the
// commits the JSON names. The
// extractor is tools/core-options/extract.py; regenerate with the commands in
// tools/core-options/README.md after a core update.
//
// Three things are checked:
//
//  1. Every option the app writes — the speed-level preset tables for all
//     three consoles, the CPU clock and frame-skipping rows, the PS2 cycle
//     skip, the accurate-timing retry, the GameCube crash fallback and the
//     boost options — names a key the core declares and a value in that key's
//     own accepted set. A typo, a wrong case, a renamed value or a value from
//     an older build fails here (Azahar's texture sampling is the one this
//     check has already caught: the core accepts NearestNeighbor, and its
//     shown label "Nearest Neighbor" is not a value it matches).
//  2. Every core-prefixed option literal anywhere in the package's sources is
//     a declared option (a small, documented list of non-core identifiers is
//     exempt), so a write path the test does not call cannot slip through.
//  3. Values the app treats as "nobody's choice" (Defaults, and the older
//     builds' spellings Old/Numeric) are either accepted by the core today or
//     named in legacyCoreSpellings, so an unsupported spelling has to be
//     declared as a legacy one rather than assumed.
//
// It also reports the inverse: every declared option that looks like a
// performance lever and is neither written by the app nor listed in
// intentionallyNotWritten fails, so a lever the core grows is a decision, not
// an omission.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type declaredCoreOption struct {
	Values  []string `json:"values"`
	Default string   `json:"default"`
}

type declaredCores struct {
	GeneratedFrom map[string]struct {
		Repo   string `json:"repo"`
		Commit string `json:"commit"`
	} `json:"generated_from"`
	Cores map[string]map[string]declaredCoreOption `json:"cores"`
}

// coreOptionPrefixes are each declared core's key prefix. Azahar is the Citra
// fork: every option it registers is citra_*, so its table's keys carry that
// prefix rather than the core's stem.
var coreOptionPrefixes = map[string]string{
	"armsx2":  "armsx2",
	"azahar":  "citra",
	"dolphin": "dolphin",
}

// coreDeclarations reads the cores' declarations, as extracted from their own
// sources at the commits the file names.
func coreDeclarations(t *testing.T) map[string]declaredCoreOption {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "coreoptions.json"))
	if err != nil {
		t.Fatalf("the cores' declarations are missing: %v (regenerate with tools/core-options/extract.py)", err)
	}
	var parsed declaredCores
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("testdata/coreoptions.json is not the extractor's output: %v", err)
	}
	// The file is only ground truth if it was extracted from pinned sources and
	// covers every core's whole table.
	for core := range coreOptionPrefixes {
		src, ok := parsed.GeneratedFrom[core]
		if !ok || len(src.Commit) != 40 {
			t.Errorf("testdata/coreoptions.json does not name a pinned %s commit; regenerate it", core)
		}
		if len(parsed.Cores[core]) < 20 {
			t.Errorf("only %d %s options in the declarations; the extraction is incomplete", len(parsed.Cores[core]), core)
		}
	}
	flat := map[string]declaredCoreOption{}
	for core, opts := range parsed.Cores {
		for key, opt := range opts {
			if prefix, ok := coreOptionPrefixes[core]; !ok || !strings.HasPrefix(key, prefix+"_") {
				t.Errorf("declared %s option %q does not carry its core's prefix", core, key)
			}
			if len(opt.Values) == 0 {
				t.Errorf("declared %s option %q has no accepted values", core, key)
			}
			flat[key] = opt
		}
	}
	return flat
}

// TestDolphinDeclarationsCarryTheAarch64JIT pins the one declaration whose
// values and default come from a preprocessor branch in Options.cpp. The
// extractor used not to expand `#if defined(_M_ARM_64)`, so the file described
// the 32-bit/else build: values 0 and 5 and the label "Cached Interpreter
// (slower)" as the default. Every handheld this app installs a core on is
// aarch64, where the core declares "4" (JITARM64) and defaults to it; without
// that entry the app's JIT write would be rejected as undeclared and the check
// would push every card towards an interpreter.
func TestDolphinDeclarationsCarryTheAarch64JIT(t *testing.T) {
	declared := coreDeclarations(t)
	opt, ok := declared["dolphin_cpu_core"]
	if !ok {
		t.Fatal("dolphin_cpu_core is not declared")
	}
	if opt.Default != "4" {
		t.Errorf("dolphin_cpu_core's declared default = %q, want 4 (JITARM64 on aarch64)", opt.Default)
	}
	if !slices.Contains(opt.Values, "4") {
		t.Errorf("dolphin_cpu_core's declared values %v do not include 4 (JITARM64)", opt.Values)
	}
	if slices.Contains(opt.Values, "1") {
		t.Errorf("dolphin_cpu_core's declarations include 1 (JIT64), which the aarch64 core does not offer: %v", opt.Values)
	}
}

func coreOfOption(key string) string {
	for core, prefix := range coreOptionPrefixes {
		if strings.HasPrefix(key, prefix+"_") {
			return core
		}
	}
	return ""
}

type coreWrite struct {
	Key   string
	Value string
	From  string
}

// appCoreWrites is every PS2 and GameCube option value the app can write: each
// preset table at each level that applies it, and every per-launch writer.
func appCoreWrites() []coreWrite {
	var out []coreWrite
	push := func(from, key, value string) {
		if coreOfOption(key) == "" {
			return
		}
		out = append(out, coreWrite{Key: key, Value: value, From: from})
	}
	pushAll := func(from string, values []raScopeValue) {
		for _, v := range values {
			push(from, v.Key, v.Value)
		}
	}

	// The console preset tables, resolved per level (Fastest-only entries are
	// skipped by emuSpeedTableFor at Fast).
	for core := range emuSpeedCoreTables {
		for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
			for _, o := range emuSpeedTableFor(core, level) {
				push("the "+core+" "+level+" table", o.Key, o.Value)
			}
		}
	}
	// GameCube speed levels carry their own table (Dolphin's VI Skip, GPU and
	// disc trades), separate from the console tables above.
	for _, level := range []string{dolphinSpeedFast, dolphinSpeedFastest, dolphinSpeedExtreme, dolphinSpeedAggressive} {
		for _, o := range dolphinSpeedTable(level) {
			push("GameCube speed "+level, o.Key, o.Value)
		}
	}
	// The GameCube crash fallback writes a fixed table when a start crashed.
	for _, level := range []string{dolphinSpeedFastest, dolphinSpeedExtreme, dolphinSpeedFast} {
		for _, o := range dolphinCrashTable(level) {
			push("the GameCube crash fallback", o.Key, o.Value)
		}
	}

	// The player's own rows, at every stop that writes.
	for _, rate := range []string{"75%", "50%"} {

		pushAll("PS2 CPU underclock "+rate, ps2EEClockValue(clockConfig(ps2EEClockKey, rate)))
	}
	for _, rate := range []string{"mild", "moderate", "maximum"} {
		pushAll("PS2 cycle skip "+rate, ps2CycleSkipValue(clockConfig(ps2CycleSkipKey, rate)))
	}
	for _, rate := range []string{"0.80", "0.50"} {
		if opt := dolphinClockOpt(clockConfig(dolphinClockKey, rate)); opt != nil {
			push("GameCube & Wii CPU clock "+rate, opt.Key, opt.Value)
		}
	}
	for _, mode := range []string{dolphinFrameskipOn, dolphinFrameskipOff} {
		if opt := dolphinFrameskipOpt(clockConfig(dolphinFrameskipKey, mode)); opt != nil {
			push("GameCube frame skipping "+mode, opt.Key, opt.Value)
		}
	}

	// The PS2 accurate-timing retry of a broken picture.
	pushAll("the PS2 accurate-timing retry", ps2AccurateOptionValues())

	// The first-start boost options.
	ps2Opts := map[string]string{}
	ps2BoostOptions(ps2Opts)
	for k, v := range ps2Opts {
		push("the PS2 boost options", k, v)
	}
	dolphinOpts := map[string]string{}
	dolphinBoostOptions(dolphinOpts)
	for k, v := range dolphinOpts {
		push("the GameCube boost options", k, v)
	}

	// The renderer choice and the FPS counter the launch sets.
	push("the PS2 renderer choice", ps2RendererKey, ps2RendererVulkan)
	push("the PS2 renderer choice", ps2RendererKey, ps2RendererGL)
	push("the PS2 renderer choice", ps2RendererKey, ps2RendererSoftware)
	push("the PS2 launch's FPS counter", ps2ShowFPSKey, "enabled")

	return out
}

// legacyCoreSpellings names the values an older build of a core accepted for
// the key, where the app still treats them as its own (Defaults) or writes them
// for such a build (Old/Numeric). A value here is deliberately not rejected;
// one not here and not accepted today fails the test instead.
var legacyCoreSpellings = map[string][]string{
	// The Dolphin libretro core before the 2025 rebase spelled the CPU clock
	// as a percentage and the shader mode's first stop by name.
	"dolphin_cpu_clock_rate":          {"100%", "75%", "50%"},
	"dolphin_shader_compilation_mode": {"a-sync Skip Rendering"},
	"dolphin_efb_scale":               {"x1 (640 x 528)", "0"},
	"dolphin_texture_cache_accuracy":  {"Fast", "Middle"},
}

// TestCoreOptionWritesAreDeclared is the mechanical check: every key and value
// in appCoreWrites exists in the cores' declarations.
func TestCoreOptionWritesAreDeclared(t *testing.T) {
	declared := coreDeclarations(t)
	writes := appCoreWrites()
	if len(writes) < 60 {
		t.Fatalf("only %d writes collected; the preset tables were not walked", len(writes))
	}
	seen := map[string]bool{}
	for _, w := range writes {
		if seen[w.Key+"\x00"+w.Value] {
			continue
		}
		seen[w.Key+"\x00"+w.Value] = true
		opt, ok := declared[w.Key]
		if !ok {
			t.Errorf("%s writes %q, which %s does not declare", w.From, w.Key, coreOfOption(w.Key))
			continue
		}
		if !slices.Contains(opt.Values, w.Value) {
			t.Errorf("%s writes %s = %q; %s accepts %q", w.From, w.Key, w.Value, coreOfOption(w.Key), opt.Values)
		}
	}
}

// TestCoreOptionDefaultsAndLegacySpellingsAreDeclared covers the values the app
// treats as nobody's choice and the older builds' spellings.
func TestCoreOptionDefaultsAndLegacySpellingsAreDeclared(t *testing.T) {
	declared := coreDeclarations(t)
	check := func(from, key, value, kind string) {
		if value == "" || coreOfOption(key) == "" {
			return
		}
		opt, ok := declared[key]
		if !ok {
			t.Errorf("%s names %s (%s), which %s does not declare", from, key, kind, coreOfOption(key))
			return
		}
		if slices.Contains(opt.Values, value) {
			return
		}
		if slices.Contains(legacyCoreSpellings[key], value) {
			return
		}
		t.Errorf("%s treats %q as %s for %s, but %s accepts %q and legacyCoreSpellings does not name it",
			from, value, kind, key, coreOfOption(key), opt.Values)
	}
	for core := range emuSpeedCoreTables {
		for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
			for _, o := range emuSpeedTableFor(core, level) {
				for _, d := range o.Defaults {
					check("the "+core+" "+level+" table", o.Key, d, "a default")
				}
				check("the "+core+" "+level+" table", o.Key, o.Numeric, "a numeric spelling")
			}
		}
	}
	for _, level := range []string{dolphinSpeedFast, dolphinSpeedFastest, dolphinSpeedExtreme, dolphinSpeedAggressive} {
		for _, o := range dolphinSpeedTable(level) {
			for _, d := range o.Defaults {
				check("GameCube speed "+level, o.Key, d, "a default")
			}
			check("GameCube speed "+level, o.Key, o.Old, "an older build's spelling")
		}
	}
	for _, o := range dolphinCrashTable(dolphinSpeedFastest) {
		check("the GameCube crash fallback", o.Key, o.Old, "an older build's spelling")
	}
	// Every declared legacy spelling must still be a spelling some build used:
	// a key the core dropped entirely would hide a stale writer.
	for key, values := range legacyCoreSpellings {
		opt, ok := declared[key]
		if !ok {
			t.Errorf("legacyCoreSpellings names %s, which %s no longer declares", key, coreOfOption(key))
			continue
		}
		for _, v := range values {
			if slices.Contains(opt.Values, v) {
				t.Errorf("legacyCoreSpellings calls %q an older spelling of %s, but the core accepts it today", v, key)
			}
			if v == "" {
				t.Errorf("legacyCoreSpellings has an empty spelling for %s", key)
			}
		}
	}
}

// nonCoreLiterals are the "armsx2_"/"dolphin_" strings in the package that are
// not core options: they name a launcher or a source file, never a key written
// to a core's options file.
var nonCoreLiterals = map[string]string{
	"dolphin_launcher": "a launcher kind in coretrimui.go's descriptions, not a core option",
	"dolphin_speed":    "a source file name listed by emuspeed_coverage.go",
}

// TestEveryCoreOptionLiteralIsDeclared walks the package's own sources: every
// armsx2_/dolphin_ option literal in code must be a declared option, so a
// writer this test does not call cannot write an unknown key.
func TestEveryCoreOptionLiteralIsDeclared(t *testing.T) {
	declared := coreDeclarations(t)
	literal := regexp.MustCompile(`"(armsx2_[a-z0-9_]+|dolphin_[a-z0-9_]+|citra_[a-z0-9_]+)"`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("cannot list the package: %v", err)
	}
	found := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("cannot read %s: %v", name, err)
		}
		for _, m := range literal.FindAllStringSubmatch(string(raw), -1) {
			key := m[1]
			if _, exempt := nonCoreLiterals[key]; exempt {
				continue
			}
			found++
			if _, ok := declared[key]; !ok {
				t.Errorf("%s names %q, which %s does not declare", name, key, coreOfOption(key))
			}
		}
	}
	if found < 40 {
		t.Fatalf("only %d core option literals found in the package sources", found)
	}
	for key, why := range nonCoreLiterals {
		if strings.HasPrefix(key, "armsx2_") {
			t.Errorf("nonCoreLiterals exempts %s (%s), but ARMSX2 has no such thing", key, why)
		}
	}
}

// perfOption matches the declared option names that are levers for frames.
var perfOption = regexp.MustCompile(`cycle|skip|thread|vu|disc|scale|resolution|texture|mipmap|filter|blend|dither|xfb|efb|shader|fps|speed|accuracy|anisotrop|fog|interlac|copy|xfb|mem`)

// intentionallyNotWritten are the declared performance levers the app leaves
// alone on purpose, each with the reason. The check below fails on a lever that
// is neither written nor here, so a new core option is a decision.
var intentionallyNotWritten = map[string]string{
	"armsx2_upscale":                     "the internal resolution stays at the core's 1x: a picture choice, and 1x is already the cheapest",
	"armsx2_anisotropic_filtering":       "0 by default; a texture-quality choice, not frames",
	"armsx2_fxaa":                        "off by default; a picture choice",
	"dolphin_emulation_speed":            "the core's 0.0 (unlimited) is its own default and the fastest answer",
	"dolphin_main_load_game_into_memory": "needs the disc image to fit in RAM; on a 1 GB handheld it fails for the games this matters for",
	"dolphin_widescreen_hack":            "a picture choice, not frames",
	"dolphin_efb_access_tile_size":       "64 by default; only used when EFB access is on (written enabled by the crash fallback)",
	// Already the core's own fast value, so writing it would change nothing.
	"dolphin_skip_gc_bios":                      "enabled by default: the BIOS intro is already skipped",
	"dolphin_xfb_to_texture_enable":             "enabled by default; the app leaves the core's own XFB path alone",
	"dolphin_early_xfb_output":                  "enabled by default",
	"dolphin_fastmem_arena":                     "enabled by default",
	"dolphin_fast_texture_sampling":             "enabled by default",
	"dolphin_disable_copy_filter":               "enabled by default: the copy filter is already off",
	"dolphin_efb_to_texture":                    "enabled by default: frame buffers already stay on the GPU",
	"dolphin_disc_based_games_boot_to_wii_menu": "disabled by default: a disc game boots straight into it",
	// Off by default and not a frames win from that state.
	"dolphin_load_custom_textures":  "off by default; custom textures would only add work",
	"dolphin_cache_custom_textures": "off by default; it exists to serve custom textures",
	"dolphin_mipmap_detection":      "off by default; turning it on adds a detection pass",
	// Not performance options at all.
	"dolphin_log_memmap_enabled":      "a logging switch, not a performance option",
	"dolphin_supports_copy_sub_image": "a frontend capability flag, not a setting the app can write",
	// Azahar's picture options. Native resolution is already the core's
	// default (citra_resolution_factor "1"), the texture filter is a
	// preset's look, and custom/dumped textures and the disk shader cache
	// are not frames levers on this chip: the shader cache is a start-up
	// saving the app cannot rely on with a hand-installed core whose cache
	// folder the card may not be able to write.
	"citra_resolution_factor":     "1x (the core's Native default) is already the cheapest picture; the app does not raise it",
	"citra_texture_filter":        "a filter preset changes the look and costs work; the app leaves the core's none",
	"citra_custom_textures":       "off by default; custom textures would only add work",
	"citra_dump_textures":         "off by default; dumping textures is a debugging job, not frames",
	"citra_use_disk_shader_cache": "a start-up saving, not a frame lever, and a hand-installed core may not have a writable cache folder",
}

// TestPerformanceLeversAreDecided is the inverse check: every declared
// performance-looking option is either written by the app or has a stated
// reason to be left alone.
func TestPerformanceLeversAreDecided(t *testing.T) {
	declared := coreDeclarations(t)
	written := map[string]bool{}
	for _, w := range appCoreWrites() {
		written[w.Key] = true
	}
	for key := range declared {
		if !perfOption.MatchString(key) {
			continue
		}
		if written[key] {
			continue
		}
		if _, ok := intentionallyNotWritten[key]; ok {
			continue
		}
		t.Errorf("%s is a performance lever the app neither writes nor lists in intentionallyNotWritten; decide and say why", key)
	}
	for key, why := range intentionallyNotWritten {
		if _, ok := declared[key]; !ok {
			t.Errorf("intentionallyNotWritten names %q (%s), which %s does not declare", key, why, coreOfOption(key))
			continue
		}
		if written[key] {
			t.Errorf("intentionallyNotWritten names %q, but the app writes it", key)
		}
	}
}
