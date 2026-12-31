package main

// azahar_handheld_test.go — the Nintendo 3DS route on a handheld: an installed
// Azahar libretro core makes the shelf playable, and the core's own Fastest
// trades reach the options file RetroArch reads for it.
//
// The core is not installed by JukaHub (azahar_handheld.go), so what is
// checked here is the seam: with azahar_libretro.so in the cores folder the
// "Nintendo 3DS" console stops being desktop-only (emuDesktopSystemFor), its
// shelf's launcher candidates name the core, and a launch at Fastest writes
// citra_cpu_clock_percentage = 75 and citra_shaders_accurate_mul = disabled
// for that launch and puts the file back when RetroArch exits.

import (
	"path/filepath"
	"strings"
	"testing"
)

// azaharTestCores points the core lookup at a temporary cores folder and
// returns it. Both the folder override and the lookup's cache are restored.
func azaharTestCores(t *testing.T) string {
	t.Helper()
	cores := t.TempDir()
	azaharTestCoresDir(t, cores)
	return cores
}

// azaharTestCoresDir is azaharTestCores for a folder the test laid out itself
// (the one inside its own RetroArch install).
func azaharTestCoresDir(t *testing.T, cores string) {
	t.Helper()
	prev := compatCoreDirsOverride
	compatCoreDirsOverride = []string{cores}
	azaharForgetCoreCache()
	t.Cleanup(func() {
		compatCoreDirsOverride = prev
		azaharForgetCoreCache()
	})
}

// TestAzaharInstalledCoreMakesThe3DSShelfPlayable is the gate: no core, no
// shelf; a core on the card, and the 3DS is a console this machine plays.
func TestAzaharInstalledCoreMakesThe3DSShelfPlayable(t *testing.T) {
	cores := azaharTestCores(t)

	if azaharPlaysHere() || azaharPlaysSystemHere(emu3DSSystem) {
		t.Fatal("the 3DS is playable with no Azahar core in the cores folder")
	}
	if _, desktop := emuDesktopSystemFor(emu3DSSystem); !desktop {
		t.Fatalf("with no core the 3DS is not the desktop-only console emuDesktopSystems names")
	}

	raScopeWrite(t, filepath.Join(cores, azaharCoreFile), "not a real core file")
	azaharForgetCoreCache()

	if !azaharPlaysHere() {
		t.Fatalf("azahar_libretro.so in the cores folder did not make the core playable")
	}
	if _, desktop := emuDesktopSystemFor(emu3DSSystem); desktop {
		t.Fatalf("with the core installed the 3DS is still desktop-only")
	}
	// The library finds the core for the shelf's games: the candidates name
	// it, so findGameLaunchersFor can answer the entry whose file is "azahar".
	found := false
	for _, alias := range gameLauncherCandidates(emu3DSSystem) {
		if alias == azaharCoreName {
			found = true
		}
	}
	if !found {
		t.Fatalf("the 3DS launcher candidates %v do not name the Azahar core", gameLauncherCandidates(emu3DSSystem))
	}
}

// TestAzaharSpeedTableIsTheCoresOwnOptions: the values are the core's own
// spellings, the recompiler switches are in every level that changes anything,
// and only Fastest takes a picture or clock trade.
func TestAzaharSpeedTableIsTheCoresOwnOptions(t *testing.T) {
	// A 3DS on the interpreter is not a slow game but a stopped one, so the
	// CPU JIT, the shader JIT and hardware shaders are written at Fast too,
	// whatever the options file holds, with the core's fallback interpreter
	// beside them.
	if fast := emuSpeedTableFor(azaharCoreName, emuSpeedFast); len(fast) != 4 {
		t.Fatalf("Fast's Azahar table has %d entries, want the CPU JIT, the shader JIT, hardware shaders and the fallback interpreter: %+v", len(fast), fast)
	}
	recompiler := map[string]bool{
		"citra_use_cpu_jit":    true,
		"citra_use_shader_jit": true,
		"citra_use_hw_shader":  true,
	}
	// The interpreter the core falls back to when the JIT cannot run: the
	// core's own default, so it is written where the file holds the default
	// (and into a fresh file) and a player's choice stays.
	fallback := map[string]bool{"citra_use_fastinterp": true}
	fastestOnly := map[string]string{
		"citra_cpu_clock_percentage": "75",
		"citra_shaders_accurate_mul": "disabled",
		"citra_texture_sampling":     "NearestNeighbor",
	}
	for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
		seen := map[string]bool{}
		for _, o := range emuSpeedTableFor(azaharCoreName, level) {
			seen[o.Key] = true
			switch {
			case recompiler[o.Key]:
				if o.Value != "enabled" || !o.Always {
					t.Errorf("%s writes %s = %q (Always %v), want enabled, written whatever the file holds", level, o.Key, o.Value, o.Always)
				}
				if o.Fastest {
					t.Errorf("%s is marked Fastest, but the recompiler is every level's", o.Key)
				}
			case fallback[o.Key]:
				if o.Value != "enabled" || o.Always || o.Fastest {
					t.Errorf("%s writes %s = %q (Always %v, Fastest %v), want the core's default enabled, not forced", level, o.Key, o.Value, o.Always, o.Fastest)
				}
			default:
				value, known := fastestOnly[o.Key]
				if !known {
					t.Errorf("%s writes %s = %q, which this test does not know", level, o.Key, o.Value)
					continue
				}
				if !o.Fastest {
					t.Errorf("%s is in the Fastest table but is not marked Fastest", o.Key)
				}
				if level != emuSpeedFastest {
					t.Errorf("%s reached %s; it is Fastest's trade", o.Key, level)
					continue
				}
				if o.Value != value {
					t.Errorf("Fastest writes %s = %q, want %q", o.Key, o.Value, value)
				}
			}
		}
		for key := range recompiler {
			if !seen[key] {
				t.Errorf("%s does not turn %s on", level, key)
			}
		}
		for key := range fallback {
			if !seen[key] {
				t.Errorf("%s does not write %s", level, key)
			}
		}
	}
	for key := range fastestOnly {
		found := false
		for _, o := range emuSpeedTableFor(azaharCoreName, emuSpeedFastest) {
			if o.Key == key {
				found = true
			}
		}
		if !found {
			t.Errorf("Fastest does not write %s", key)
		}
	}
	// The older Citra core registers the same citra_* options, so a
	// hand-installed Citra build gets the same table.
	if got, want := emuSpeedTableFor("citra", emuSpeedFastest), emuSpeedTableFor(azaharCoreName, emuSpeedFastest); len(got) != len(want) {
		t.Errorf("a Citra core got %+v, want the same table as Azahar", got)
	}
	// The core's options folder is known: that is where a launch finds (or
	// makes) the file it writes.
	if folders := raTuneCoreFolders[azaharCoreName]; len(folders) == 0 || folders[0] != "Azahar" {
		t.Errorf("Azahar's options folder is %v, want Azahar", folders)
	}
}

// TestAzaharFastestReachesTheOptionsFile is the launch path: Fastest on the
// A133P writes the core's clock and shader multiply into the file RetroArch
// hands to Azahar, for that launch only.
func TestAzaharFastestReachesTheOptionsFile(t *testing.T) {
	raScopeTestSetup(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)

	dir := t.TempDir()
	launcher := filepath.Join(dir, "retroarch")
	raScopeWrite(t, launcher, azaharCoreFile+"\n")
	raScopeWrite(t, filepath.Join(dir, "retroarch.cfg"), "global_core_options = \"false\"\n")
	opt := filepath.Join(dir, "config", "Azahar", "Azahar.opt")
	// A stale file: the recompiler was left off (an old build's fallback, a
	// hand edit) and the CPU clock is the core's own. The launch has to turn
	// the JIT back on as well as take Fastest's trades.
	raScopeWrite(t, opt, "citra_cpu_clock_percentage = \"100\"\ncitra_shaders_accurate_mul = \"enabled\"\n"+
		"citra_use_cpu_jit = \"disabled\"\ncitra_use_shader_jit = \"disabled\"\ncitra_use_hw_shader = \"disabled\"\n")
	prevCandidates := raTuneCandidates
	raTuneCandidates = func() []string { return nil }
	t.Cleanup(func() { raTuneCandidates = prevCandidates })

	appConfig = &Config{}
	game := libraryGame{
		Title:  "A 3DS game",
		System: emu3DSSystem,
		Path:   filepath.Join(filepath.Dir(opt), "game.3ds"),
	}
	if level := emuSpeedLevelFor(appConfig, emu3DSSystem); level != emuSpeedFastest {
		t.Fatalf("Automatic picked %q for the 3DS on an A133P, want Fastest", level)
	}
	pre := raScopeRead(t, opt)

	emuSpeedPrepare(launcher, game)

	applied := raScopeRead(t, opt)
	for key, value := range map[string]string{
		"citra_cpu_clock_percentage": "75",
		"citra_shaders_accurate_mul": "disabled",
		// The recompiler, over the stale off in the file: this is the setting
		// the launch exists to repair.
		"citra_use_cpu_jit":    "enabled",
		"citra_use_shader_jit": "enabled",
		"citra_use_hw_shader":  "enabled",
	} {
		if got, _ := raConfigGet(applied, key); !raValueEqual(got, value) {
			t.Errorf("the launch left %s = %q, want %q", key, got, value)
		}
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote settings but the restore restored nothing")
	}
	if got := raScopeRead(t, opt); got != pre {
		t.Errorf("after the launch the file is\n%q\nwant its pre-launch bytes\n%q", got, pre)
	}
}

// TestAzaharCoreIsTheShelvesLauncher drives the path a hand-installed core
// really takes. The Emulators catalog's core rows carry no launcher of their
// own (emulators.go); emuCoreChoices (emuchoices.go) turns an installed core
// into the direct-launch row the library offers, and gameLaunchCommandArgs
// starts the RetroArch that owns its folder with -L. That is the handheld's
// list (findGameLaunchersFor asks emuWithExtras with cores=true when it is not
// Windows), driven here directly because the tests run on a PC.
func TestAzaharCoreIsTheShelvesLauncher(t *testing.T) {
	root := t.TempDir()
	ra := filepath.Join(root, "RetroArch")
	cores := filepath.Join(ra, "cores")
	core := filepath.Join(cores, azaharCoreFile)
	raScopeWrite(t, filepath.Join(ra, "retroarch"), "#!/bin/sh\n")
	raScopeWrite(t, filepath.Join(ra, "retroarch.cfg"), "global_core_options = \"false\"\n")
	raScopeWrite(t, core, "not a real core file")
	azaharTestCoresDir(t, cores)

	rows, _ := emuCoreEntries(cores)
	list := emuWithExtras(emu3DSSystem, nil, rows, true)
	var offered *emuEntry
	for i := range list {
		if filepath.Clean(list[i].Launch) == filepath.Clean(core) {
			offered = &list[i]
		}
	}
	if offered == nil {
		t.Fatalf("the 3DS shelf's core list does not offer %s: %+v", core, list)
	}
	if offered.Status != emuAvailable || strings.TrimSpace(offered.Name) == "" {
		t.Errorf("the core's row is %+v, want an available, named choice", *offered)
	}

	// The launch: the RetroArch beside the core, loading it with -L.
	rom := filepath.Join(root, "Roms", "3DS", "game.3ds")
	name, args := gameLaunchCommandArgs(core, rom, nil)
	if filepath.Clean(name) != filepath.Join(ra, "retroarch") {
		t.Fatalf("a core launch starts %q, want the RetroArch beside it (%q)", name, filepath.Join(ra, "retroarch"))
	}
	if len(args) != 3 || args[0] != "-L" || filepath.Clean(args[1]) != filepath.Clean(core) || args[2] != rom {
		t.Fatalf("a core launch runs %v, want -L %s %s", args, core, rom)
	}

	// The 3DS speed level reaches that same launch: a directly started core is
	// a RetroArch start (retroArchLauncher), and its config is the one beside
	// the binary. Fastest's CPU clock and shader multiply land in the core's
	// options file and are put back when RetroArch exits.
	raScopeTestSetup(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	prevCandidates := raTuneCandidates
	raTuneCandidates = func() []string { return nil }
	t.Cleanup(func() { raTuneCandidates = prevCandidates })
	opt := filepath.Join(ra, "config", "Azahar", "Azahar.opt")
	raScopeWrite(t, opt, "citra_cpu_clock_percentage = \"100\"\ncitra_shaders_accurate_mul = \"enabled\"\n")
	pre := raScopeRead(t, opt)
	appConfig = &Config{}

	emuSpeedPrepare(core, libraryGame{Title: "A 3DS game", System: emu3DSSystem, Path: rom})

	applied := raScopeRead(t, opt)
	if got, _ := raConfigGet(applied, "citra_cpu_clock_percentage"); !raValueEqual(got, "75") {
		t.Errorf("the core launch left the emulated CPU at %q, want Fastest's 75", got)
	}
	if got, _ := raConfigGet(applied, "citra_shaders_accurate_mul"); !raValueEqual(got, "disabled") {
		t.Errorf("the core launch left the shader multiply %q, want disabled", got)
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote settings but the restore restored nothing")
	}
	if got := raScopeRead(t, opt); got != pre {
		t.Errorf("after the launch the file is\n%q\nwant its pre-launch bytes\n%q", got, pre)
	}
}

// TestAzaharInstallHintNamesTheCoreAndTheRelease: the hint a 3DS game with no
// launcher shows says what to copy and where from.
func TestAzaharInstallHintNamesTheCoreAndTheRelease(t *testing.T) {
	hint := azaharInstallHint()
	for _, want := range []string{azaharCoreFile, coreFixReleaseBase, "cores-aarch64", "2 GB"} {
		if !strings.Contains(hint, want) {
			t.Errorf("the Azahar hint does not name %q: %s", want, hint)
		}
	}
}
