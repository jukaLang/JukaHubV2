package main

// emuspeed_coverage.go — the answer to "did we cover all emulators?".
//
// The authoritative list of cores this app supports is the shipped catalogue in
// emusystems.go (emuCoreSystems): the table the Emulators page and the Core
// builds page read to say which console a core runs and which family it belongs
// to. Its rows are core-name *prefixes* (a core whose name starts with one is
// that core: yabasanshiro_a133p is YabaSanshiro), so this file expands them to
// the concrete core stems the app ships for each family and requires every one
// of them to be in exactly one of two states:
//
//   - in emuSpeedCoreTables (emuspeed.go): a speed level writes options there,
//     each value the core's own registration with the core's own semantics;
//   - in emuSpeedExamined below: a written reason why no level changes it.
//
// emuSpeedExamined is not a dumping ground: emuspeed_coverage_test.go requires
// every catalogue stem to be covered, every reason to say what was checked, and
// every row of emuCoreSystems to reach the catalogue (a new core added to the
// app fails that test until its speed decision is written down here).

import (
	"sort"
	"strings"
)

// emuSpeedCoreAliases expands a catalogue prefix to the concrete core stems the
// app ships for it. A prefix with no entry is its own stem.
var emuSpeedCoreAliases = map[string][]string{
	// The DS cores: melonDS's libretro build and the newer "melonDS DS".
	"melonds": {"melonds", "melondsds"},
	// DeSmuME and its 2015 fork.
	"desmume": {"desmume", "desmume2015"},
	// The MAME cores the app knows: current MAME, the frozen-romset builds the
	// arcade tables name, and MAME 2003's Midway build.
	"mame": {"mame", "mame2000", "mame2003", "mame2003_midway", "mame2003_plus",
		"mame2010", "mame2015", "mame2016"},
	// Mupen64Plus-Next and the GLES builds listed apart by the catalogue.
	"mupen64plus": {"mupen64plus_next", "mupen64plus_next_gles2", "mupen64plus_next_gles3"},
	// The Snes9x family spells its frameskip keys per fork.
	"snes9x": {"snes9x", "snes9x2002", "snes9x2005", "snes9x2010"},
	// Mednafen's libretro builds carry both the mednafen_ and beetle_ names
	// (beetle_* is the current spelling, mednafen_* the older one).
	"beetle_lynx":     {"beetle_lynx", "mednafen_lynx"},
	"mednafen_lynx":   {"mednafen_lynx", "beetle_lynx"},
	"beetle_ngp":      {"beetle_ngp", "mednafen_ngp"},
	"mednafen_ngp":    {"mednafen_ngp", "beetle_ngp"},
	"beetle_pce":      {"beetle_pce", "mednafen_pce"},
	"mednafen_pce":    {"mednafen_pce", "beetle_pce"},
	"beetle_psx":      {"beetle_psx", "mednafen_psx"},
	"mednafen_psx":    {"mednafen_psx", "beetle_psx"},
	"beetle_saturn":   {"beetle_saturn", "mednafen_saturn"},
	"mednafen_saturn": {"mednafen_saturn", "beetle_saturn"},
	"beetle_vb":       {"beetle_vb", "mednafen_vb"},
	"mednafen_vb":     {"mednafen_vb", "beetle_vb"},
	"beetle_wswan":    {"beetle_wswan", "mednafen_wswan"},
	"mednafen_wswan":  {"mednafen_wswan", "beetle_wswan"},
	// SupaFaust is installed under both names (see emuSpeedCoreFamilies).
	"beetle_supafaust": {"supafaust", "beetle_supafaust"},
	// FB Alpha's older spellings, and the 2012 fork.
	"fbalpha":  {"fbalpha", "fbalpha2012"},
	"fb_alpha": {"fb_alpha", "fbalpha", "fbalpha2012"},
	// Dreamcast: Flycast and its GLES build (reicast keeps its own row).
	"flycast": {"flycast", "flycast_gles2"},
	// Atari 2600: Stella and the 2014 fork the firmware ships.
	"stella": {"stella", "stella2014"},
}

// emuSpeedExamined records, per core stem, why no speed level writes for it.
// The text is what a reader gets instead of a table, so it says what was
// checked (the core's own registration, or the app's own rule) and what a level
// would have had to change.
var emuSpeedExamined = map[string]string{
	// ── 8/16-bit consoles and handhelds: Automatic leaves them alone ────────
	"a5200":          emuSpeedOwnLight,
	"beetle_lynx":    emuSpeedOwnLight,
	"mednafen_lynx":  emuSpeedOwnLight,
	"beetle_ngp":     emuSpeedOwnLight,
	"mednafen_ngp":   emuSpeedOwnLight,
	"race":           emuSpeedOwnLight,
	"beetle_wswan":   emuSpeedOwnLight,
	"mednafen_wswan": emuSpeedOwnLight,
	"beetle_vb":      emuSpeedOwnLight,
	"mednafen_vb":    emuSpeedOwnLight,
	"pokemini":       emuSpeedOwnLight,
	"gearboy":        emuSpeedOwnLight,
	"tgbdual":        emuSpeedOwnLight,
	"vbam":           emuSpeedOwnLight,
	"meteor":         emuSpeedOwnLight,
	"smsplus":        emuSpeedOwnLight,
	"gearsystem":     emuSpeedOwnLight,
	"blastem":        emuSpeedOwnLight,
	"bsnes":          emuSpeedOwnLight,
	"quicknes":       emuSpeedOwnLight,
	"mesen":          emuSpeedOwnLight,
	"mesen-s":        emuSpeedOwnLight,
	"beetle_pce":     emuSpeedOwnLight,
	"mednafen_pce":   emuSpeedOwnLight,
	// Checked in their own option tables (docs/DEVICE_TUNING.md, "Audited core
	// by core"): FCEUmm's sound quality is already Low and its NTSC filter off;
	// Stella and Stella 2014 are 16-bit with both filters off; ProSystem is
	// 16-bit with its low-pass filter off; vecx runs its software renderer at
	// 1x with no bloom.
	"fceumm":     emuSpeedOwnLight + " FCEUmm's own table (libretro-fceumm, src/drivers/libretro/libretro_core_options.h) already defaults `fceumm_sndquality` to `Low` and `fceumm_ntsc_filter` to `disabled`.",
	"stella":     emuSpeedOwnLight + " Stella 2014 (stella-libretro, libretro_core_options.h): `stella2014_color_depth` `16bit`, `stella2014_low_pass_filter` `disabled`, `stella2014_mix_frames` `disabled`.",
	"stella2014": emuSpeedOwnLight + " Stella 2014 (stella-libretro, libretro_core_options.h): `stella2014_color_depth` `16bit`, `stella2014_low_pass_filter` `disabled`, `stella2014_mix_frames` `disabled`.",
	"prosystem":  emuSpeedOwnLight + " ProSystem (prosystem-libretro, core/libretro_core_options.h): `prosystem_color_depth` `16bit` and `prosystem_low_pass_filter` `disabled`.",
	"vecx":       emuSpeedOwnLight + " vecx (libretro/libretro-vecx): `vecx_use_hw` `Software`, `vecx_res_multi` `1`, `vecx_bloom_brightness` `0`.",

	// ── Not a RetroArch core the handheld's levels launch ────────────────
	"duckstation":   "Standalone PlayStation emulator (emubest.go lists it for the desktop). The speed levels write only through RetroArch's core options (emuSpeedPrepare needs retroArchLauncher), so a DuckStation launch keeps its own settings.",
	"pcsx2":         "Standalone PlayStation 2 emulator for Windows (emuDesktopSystems). The handheld plays PS2 in ARMSX2, whose trade is ps2CoreName's table; a PCSX2 launch is not a RetroArch launch and emuSpeedPrepare returns before any write.",
	"lrps2":         "Another PlayStation 2 core. The app's PS2 launches pick ps2CoreName (ARMSX2, ps2.go), so emuSpeedPrepare never selects this core and its own options are untouched.",
	"play":          "Another PlayStation 2 core (the Play! core). The app launches PS2 in ARMSX2 (ps2CoreName), so emuSpeedTableFor is never asked for this core and no level reaches its options.",
	"dolphin":       "GameCube and Wii speed is dolphin_speed.go's setting, not this page's: emuSpeedPrepare returns for dolphinLauncherPlays and the Emulation page's row shows GameCube speed instead.",
	"wasm4":         "The WASM-4 fantasy-console core (libretro/wasm4) runs a cartridge's own fixed 60 Hz loop and registers no frameskip or filter option, so there is nothing per frame for emuSpeedTableFor to write.",
	"freej2me_plus": "J2ME games run in FreeJ2ME-Plus, a bridge to Java: the core registers no frameskip or speed option for emuSpeedTableFor to write, so JukaHub's speed levels leave it alone.",
	"freej2me":      "The older FreeJ2ME core has the same bridge shape as FreeJ2ME-Plus (libretro/FreeJ2ME): it registers no frameskip or quality option, so emuSpeedTableFor has none to write.",

	// ── Arcade cores with no frameskip key of their own ───────────────────
	"fbalpha2012":     "FB Alpha 2012 (libretro/fbalpha2012, svn-current/trunk/src/burner/libretro/libretro.cpp) registers only the loaded game's DIP switches as variables — there is no frameskip key to write, and writing one it does not have would be a line no core reads.",
	"fbalpha":         "The older FB Alpha builds keep the same shape as FB Alpha 2012 (libretro/fbalpha2012, libretro.cpp), which sets only the game's DIP switches: no frameskip variable is registered, so emuSpeedTableFor has nothing to write.",
	"fb_alpha":        "The older FB Alpha builds keep the same shape as FB Alpha 2012 (libretro/fbalpha2012, libretro.cpp), which sets only the game's DIP switches: no frameskip variable is registered, so emuSpeedTableFor has nothing to write.",
	"mame":            "Current MAME (libretro/mame) configures the machine through its options; its throttle is the emulator's own timing, and the app's arcade trades are the frozen-romset frameskip keys above. Disabling throttle would run every game too fast, a correctness change rather than a frame saved, so emuSpeedTableFor writes nothing here.",
	"mame2003_midway": "MAME 2003's Midway build, pinned with the other frozen-romset MAME cores (coreArcadeFrozenRomsets). The frameskip emuSpeedTableFor writes is `mame2003_frameskip`, read from the mame2003 core's own table (libretro/mame2003-libretro); a key this build may not carry is never guessed, so it is left at its own defaults.",
	"mame2015":        "MAME 2015 (libretro/mame2015-libretro, src/osd/retro/libretro.c) registers no frameskip at all: its vars[] are read configuration, auto save/load, throttle, cheats, the nag/gameinfo/warning screens, the alternate render method and boot to OSD/CLI. Its throttle is the emulator's own timing, so turning it off would change correctness, not save a frame.",
	"mame2016":        "MAME 2016 (libretro/mame2016-libretro, src/osd/retro/libretro.cpp) registers no frameskip either: the same vars[] as 2015 plus \"Main CPU Overclock\" whose default is `default` (no overclock), and the throttle is the emulator's own timing.",

	// ── Other cores with no cheap per-frame trade ─────────────────────────
	"swanstation":  "SwanStation (libretro/swanstation, src/libretro/libretro_core_options.h) already ships the cheap side of every trade: `swanstation_GPU_ResolutionScale` `1`, `swanstation_GPU_TextureFilter` `Nearest`, PGXP off, `WidescreenHack` off and the software renderer's `UseThread` `true`; it has no frameskip option to take.",
	"beetle_psx":   "Beetle PSX (libretro/beetle-psx-libretro, libretro_core_options.h) registers no frameskip key (the words \"frame skipping\" appear only in a category description); its internal resolution and PGXP defaults are already the cheap ones, so there is nothing per frame for a level to turn off.",
	"mednafen_psx": "Mednafen's PlayStation core is the same core as Beetle PSX under its older name (libretro/beetle-psx-libretro registers no frameskip key); its defaults are already the cheap ones.",
	"parallel_n64": "ParaLLEl N64 registers no frameskip (libretro/parallel-n64, libretro/libretro_core_options.h); its cheap trade is the graphics plugin and accuracy setting, which n64light.go already takes at Light and at Fastest, so this page writes no table of its own for it.",
	"neocd":        "NeoCD (libretro/neocd_libretro) configures the CD image and the machine; it registers no per-frame filter or frameskip the app has read, and its CD speed lever changes load timing (correctness) rather than saving a drawn frame, so emuSpeedTableFor writes nothing.",
	"melondsds":    "The newer melonDS DS core. The threaded-renderer trade emuSpeedTableFor takes is registered under the melonDS core's key (`melonds_threaded_renderer`, libretro/melonDS); melonDS DS keeps its options in a different table this app has not read, so it is left entirely at its own defaults rather than written with a guessed key.",
	"bluemsx":      "blueMSX (libretro/blueMSX-libretro, libretro_core_options.h) has no frameskip key; its options are machine type, cartridge mapper and sound cartridges, and its only video switch (VDP sync) already defaults to `Auto`.",
	"fmsx":         "fMSX (libretro/fmsx-libretro) configures the emulated MSX machine (model, memory, disk ROM); none of its options is a per-frame filter or frameskip, so emuSpeedTableFor has nothing to turn off.",
	"fuse":         "Fuse (libretro/fuse-libretro) configures the emulated Spectrum (model, peripherals, tape/disk); the core registers no frameskip or quality default, so emuSpeedTableFor has nothing per frame to trade.",
	"vice":         "VICE's libretro core (libretro/vice-libretro, libretro/libretro-core.c) registers no frameskip variable at all; its options are machine and media settings, so a level has nothing per frame to turn off.",
	"atari800":     "Atari800 (libretro-atari800) configures the emulated machine (video standard, memory, OS ROM); none of its options is a per-frame filter or frameskip, and turning one off would change what the emulated machine is, not how fast a frame is drawn, so emuSpeedTableFor writes nothing.",
	"dosbox":       "DOSBox-pure's speed lever is the emulated CPU's cycle count, which changes what software runs correctly (a correctness change, not a frame saved); it registers no frameskip the app has read, so emuSpeedTableFor writes nothing.",
	"scummvm":      "The ScummVM core (libretro/scummvm) hands frames to the engine's own pacing; it registers no frameskip or quality option for emuSpeedTableFor to take.",
	"tic80":        "The TIC-80 core (libretro/tic80) runs the cartridge's own loop with no frameskip or filter option, so there is nothing per frame for emuSpeedTableFor to turn off.",
	"easyrpg":      "The EasyRPG core (libretro/easyrpg) runs the game's own engine loop with no frameskip or quality option, so emuSpeedTableFor has nothing to trade.",
}

// emuSpeedOwnLight is the reason for a core of an 8/16-bit console or handheld:
// Automatic gives those the emulator's own settings, and the levels' per-frame
// machinery is Medium/Heavy only.
const emuSpeedOwnLight = "8/16-bit or handheld console: Automatic keeps this core's own settings " +
	"(emuSpeedAutoLevel is raTuneOwn for every Light-tier console) and the levels' per-frame machinery — " +
	"run-ahead, preemptive frames and rewind off, the 64 ms audio-buffer floor, threaded video — is " +
	"Medium/Heavy only (emuSpeedConfigValues returns nil for Light). The console plays at full speed on " +
	"this chip, so there is nothing per frame to trade, and its latency settings (ratuning.go) matter more. " +
	"Its own option table has no frameskip or quality default a level would turn off."

// emuSpeedHasTable reports a core with a speed table of its own, through its
// family when it has one.
func emuSpeedHasTable(core string) bool {
	core = normalizeCoreName(core)
	if family, ok := emuSpeedCoreFamilies[core]; ok {
		core = family
	}
	return len(emuSpeedCoreTables[core]) > 0
}

// emuSpeedCatalogue is the app's shipped core catalogue as concrete stems,
// sorted: every row of emuCoreSystems, expanded through emuSpeedCoreAliases.
func emuSpeedCatalogue() []string {
	seen := map[string]bool{}
	var out []string
	add := func(core string) {
		core = normalizeCoreName(core)
		if core == "" || seen[core] {
			return
		}
		seen[core] = true
		out = append(out, core)
	}
	for _, row := range emuCoreSystems {
		if stems, ok := emuSpeedCoreAliases[row.prefix]; ok {
			for _, core := range stems {
				add(core)
			}
			continue
		}
		add(row.prefix)
	}
	sort.Strings(out)
	return out
}

// emuSpeedCatalogueHas reports whether a catalogue prefix reaches the catalogue
// (its own stem, or the stems its alias names).
func emuSpeedCatalogueHas(prefix string) bool {
	have := map[string]bool{}
	for _, core := range emuSpeedCatalogue() {
		have[core] = true
	}
	if have[normalizeCoreName(prefix)] {
		return true
	}
	stems := emuSpeedCoreAliases[prefix]
	if len(stems) == 0 {
		return false
	}
	for _, core := range stems {
		if !have[normalizeCoreName(core)] {
			return false
		}
	}
	return true
}

// emuSpeedReasonSaysWhatWasChecked rejects a reason that is a placeholder: it
// must name the app rule or the core source behind it.
func emuSpeedReasonSaysWhatWasChecked(reason string) bool {
	if len(strings.TrimSpace(reason)) < 80 {
		return false
	}
	for _, want := range []string{"libretro/", "emuSpeed", "dolphin_speed", "n64light", "raTuneOwn"} {
		if strings.Contains(reason, want) {
			return true
		}
	}
	return false
}
