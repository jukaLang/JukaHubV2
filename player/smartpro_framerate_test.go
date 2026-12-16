package main

// smartpro_framerate_test.go — the Smart Pro launch proven on the process the
// firmware starts, for all three consoles the mission is about.
//
// The card is a CrossMix-style one: Emus/<console>/default.sh is a stub that
// only sources load_launcher.sh, the loader's launchlist names the card's own
// script (<core>.sh), and that script names the RetroArch install it starts
// (HOME= and -c) — while the card also holds a stale RetroArch the device's
// scan finds first. The core's options file is seeded the way an older level or
// a hand edit leaves it, and the core override config (the file RetroArch reads
// after retroarch.cfg) is seeded with slower values — run-ahead on, preemptive
// frames on, rewind on — that would silently win if the launch wrote only
// retroarch.cfg.
//
// Each test drives the production pre-flight (productionLaunchSteps, the same
// gameLaunchPrepareAll launchLibraryGameRun calls before it builds the command),
// builds the real child for the launch (gameLaunchChild), walks it through the
// firmware loader, and then reads back what the emulator would read at that
// moment: the child names the stub and the game, the loader resolves it to the
// card's own script, that script names the install the options were written to,
// the options file holds the level's trades, and the override holds the level's
// RetroArch values instead of the slower seeded ones.
//
// The archive test then proves the same launch path still turns a .zip or .7z
// holding a GameCube, Wii, PS2 or 3DS image into the image it starts, once, and
// reuses the cache on the second launch.

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// spConsole is one console's row of the card.
type spConsole struct {
	system  string
	folder  string // Roms/ and Emus/ folder name
	core    string // core file stem
	coreDir string // RetroArch's config folder for the core
	script  string // the card's launch script
	ext     string // the image's extension
	prefix  string // the core's option-key prefix
}

var spConsoles = []spConsole{
	{system: "GameCube", folder: "GC", core: dolphinCoreName, coreDir: dolphinCoreConfigName, script: "dolphin.sh", ext: ".iso", prefix: "dolphin_"},
	{system: ps2SystemName, folder: "PS2", core: ps2CoreName, coreDir: ps2CoreConfigName, script: "armsx2.sh", ext: ".iso", prefix: "armsx2_"},
	{system: emu3DSSystem, folder: "3DS", core: azaharCoreName, coreDir: "Azahar", script: "azahar.sh", ext: ".3ds", prefix: "citra_"},
}

// spCard is the card a launch sees: one real install, the stale install the
// scan finds first, the stubs the package starts, and the files each core
// reads.
type spCard struct {
	root      string
	ra        string
	raCfg     string
	cores     string
	stub      map[string]string // console → Emus/<folder>/default.sh
	script    map[string]string // console → the card's own <core>.sh
	rom       map[string]string
	opt       map[string]string // console → the core's .opt
	override  map[string]string // console → the core's override .cfg
	decoyCfg  string
	decoyOpt  map[string]string
	decoyText map[string]string
}

func newSPCard(t *testing.T) spCard {
	t.Helper()
	card := spCard{
		root: t.TempDir(),
		stub: map[string]string{}, script: map[string]string{}, rom: map[string]string{},
		opt: map[string]string{}, override: map[string]string{},
		decoyOpt: map[string]string{}, decoyText: map[string]string{},
	}
	card.ra = filepath.Join(card.root, "RetroArch")
	card.raCfg = filepath.Join(card.ra, "retroarch.cfg")
	card.cores = filepath.Join(card.ra, ".retroarch", "cores")
	raScopeWrite(t, card.raCfg, "global_core_options = \"false\"\n")
	cardWrite(t, filepath.Join(card.ra, "ra64.trimui"), "retroarch")

	// The active cores are the ones this card's RetroArch loads.
	prevDirs := compatCoreDirsOverride
	compatCoreDirsOverride = []string{card.cores}
	t.Cleanup(func() { compatCoreDirsOverride = prevDirs })

	// The stale install the device scan finds first: its config is not the one
	// the launched script hands RetroArch.
	decoy := filepath.Join(card.root, "Apps", "RetroArch")
	card.decoyCfg = filepath.Join(decoy, "retroarch.cfg")
	raScopeWrite(t, card.decoyCfg, "global_core_options = \"false\"\n")

	for _, c := range spConsoles {
		goodCore(t, filepath.Join(card.cores, c.core+"_libretro.so"))

		card.rom[c.system] = filepath.Join(card.root, "Roms", c.folder, "A Game (USA)"+c.ext)
		cardWrite(t, card.rom[c.system], "rom")

		card.stub[c.system] = filepath.Join(card.root, "Emus", c.folder, "default.sh")
		cardWrite(t, card.stub[c.system], psOneStub)
		cardWrite(t, filepath.Join(card.root, "Emus", c.folder, "config.json"),
			`{"label":"`+c.folder+`","launch":"default.sh","launchlist":[{"name":"`+c.core+`","launch":"`+c.script+`"}]}`)
		card.script[c.system] = filepath.Join(card.root, "Emus", c.folder, c.script)
		cardWrite(t, card.script[c.system],
			"#!/bin/sh\nHOME="+card.ra+"/ "+filepath.Join(card.ra, "ra64.trimui")+" -c "+card.raCfg+
				" -L "+filepath.Join(card.cores, c.core+"_libretro.so")+" \"$@\"\n")

		card.opt[c.system] = filepath.Join(card.ra, "config", c.coreDir, c.coreDir+".opt")
		card.override[c.system] = filepath.Join(card.ra, "config", c.coreDir, c.coreDir+".cfg")

		card.decoyOpt[c.system] = filepath.Join(decoy, "config", c.coreDir, c.coreDir+".opt")
		card.decoyText[c.system] = speedTestOptionText(t, c.prefix)
		raScopeWrite(t, card.decoyOpt[c.system], card.decoyText[c.system])
	}

	// The device's scan finds the stale install before the launched one.
	prevCand := raTuneCandidates
	raTuneCandidates = func() []string { return []string{card.decoyCfg, card.raCfg} }
	t.Cleanup(func() { raTuneCandidates = prevCand })

	return card
}

// spSeedOverride is the slower RetroArch config a core override can hold: the
// file is read after retroarch.cfg, so these win unless the launch writes there
// too.
func spSeedOverride(t *testing.T, path string) string {
	t.Helper()
	text := "global_core_options = \"false\"\n" +
		"run_ahead_enabled = \"true\"\n" +
		"run_ahead_frames = \"2\"\n" +
		"preemptive_frames_enable = \"true\"\n" +
		"rewind_enable = \"true\"\n" +
		"video_vsync = \"true\"\n" +
		"audio_sync = \"true\"\n" +
		"video_threaded = \"true\"\n"
	raScopeWrite(t, path, text)
	return text
}

// spCheckChild is the process proof: the launch starts the stub with the game,
// the loader resolves it to the card's own script, and that script names the
// config the launch wrote to — so the file read back below is the one the core
// gets.
func spCheckChild(t *testing.T, card spCard, c spConsole, rom string) {
	t.Helper()
	child := gameLaunchChild(t, card.stub[c.system], rom)
	joined := strings.Join(child.Args, " ")
	if !strings.Contains(joined, card.stub[c.system]) || !strings.Contains(joined, rom) {
		t.Fatalf("the launch builds %q, want the stub and %q", child.Args, rom)
	}
	script := firmwareLoaderInspect(child.Args[1], child.Args[len(child.Args)-1])
	if filepath.Clean(script) != filepath.Clean(card.script[c.system]) {
		t.Fatalf("the child runs %q, want the card's %s", script, c.script)
	}
	body := raScopeRead(t, script)
	for _, want := range []string{"-c " + card.raCfg, c.core + "_libretro.so"} {
		if !strings.Contains(body, want) {
			t.Fatalf("the child's script does not name %q:\n%s", want, body)
		}
	}
	if opt := raTuneCoreOptionFile(card.raCfg, c.core, rom); filepath.Clean(opt) != filepath.Clean(card.opt[c.system]) {
		t.Fatalf("the config the child's script names reads its options from %q, want %q", opt, card.opt[c.system])
	}
}

// spDiagOnFailure logs the gates the launch's writers saw, so a failure in a
// wide run says which link dropped the level instead of only that it did.
func spDiagOnFailure(t *testing.T, card spCard, c spConsole, game libraryGame) {
	t.Helper()
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		script := scriptForLaunch(card.stub[c.system], game.Path)
		level := emuSpeedLevelFor(appConfig, c.system)
		core := gameCoreFromLauncher(script, c.system)
		t.Logf("diagnosis %s: supported=%v seam=%q cfg=%v level=%q script=%q ra=%v targets=%v core=%q table=%d",
			c.system, emuSpeedSupported(), emuSpeedTestSoC, appConfig != nil, level,
			script, retroArchLauncher(script), raLaunchTargets(script), core, len(emuSpeedTableFor(core, level)))
	})
}

// spCheckLevel writes the console's level values into the files and reads them
// back: the options file at the level's trades, the override at the level's
// RetroArch values.
func spCheckLevel(t *testing.T, card spCard, c spConsole, opt map[string]string, override map[string]string) {
	t.Helper()
	text := raScopeRead(t, card.opt[c.system])
	for key, want := range opt {
		if got, _ := raConfigGet(text, key); !raValueEqual(got, want) {
			t.Errorf("the core's options hold %s = %q, want the level's %q", key, got, want)
		}
	}
	over := raScopeRead(t, card.override[c.system])
	for key, want := range override {
		if got, _ := raConfigGet(over, key); !raValueEqual(got, want) {
			t.Errorf("the core override holds %s = %q, want the level's %q (it is read last and must not win)", key, got, want)
		}
	}
	// The install the launch does not start is left alone.
	if got := raScopeRead(t, card.decoyOpt[c.system]); got != card.decoyText[c.system] {
		t.Errorf("the stale install's options were changed:\n%s", got)
	}
}

func spConsoleRow(system string) (spConsole, bool) {
	for _, c := range spConsoles {
		if c.system == system {
			return c, true
		}
	}
	return spConsole{}, false
}

func spConsoleNamed(t *testing.T, system string) spConsole {
	t.Helper()
	if c, ok := spConsoleRow(system); ok {
		return c
	}
	t.Fatalf("no console row for %s", system)
	return spConsole{}
}

// TestSmartProFramerateLaunchHandsGameCubeAggressiveToDolphin: on a Smart Pro
// card, a GameCube start through a CrossMix stub gets the Aggressive level's VI
// Skip, 10% emulated CPU clock, JITARM64 and hardware renderer in the options
// file the child's script makes Dolphin read, and the level's RetroArch values
// in the core override that is read last.
func TestSmartProFramerateLaunchHandsGameCubeAggressiveToDolphin(t *testing.T) {
	raScopeTestSetup(t)
	card := newSPCard(t)
	clockTestHandheld(t, smartProSoC(t))
	clockTestLaunch(t)
	appConfig = &Config{}

	c := spConsoleNamed(t, "GameCube")
	smartProSeed(t, card.opt[c.system], speedTestOptionText(t, "dolphin_"), map[string]string{
		"dolphin_vi_skip":            "disabled",
		"dolphin_cpu_clock_rate":     "1.00",
		"dolphin_cpu_core":           "0",
		"dolphin_renderer":           "Software",
		"dolphin_early_presentation": "disabled",
	})
	spSeedOverride(t, card.override[c.system])
	game := libraryGame{Title: "A GameCube game", System: c.system, Path: card.rom[c.system]}

	if level := emuSpeedLevelFor(appConfig, c.system); level != dolphinSpeedAggressive {
		t.Fatalf("Auto picked %q for the GameCube on a Smart Pro, want Aggressive", level)
	}
	spDiagOnFailure(t, card, c, game)
	productionLaunchSteps(card.stub[c.system], game)

	spCheckChild(t, card, c, game.Path)
	spCheckLevel(t, card, c,
		map[string]string{
			"dolphin_vi_skip":            "enabled",  // the aggressive level's frame trade
			"dolphin_cpu_clock_rate":     "0.10",     // 10% emulated CPU
			"dolphin_cpu_core":           "4",        // JITARM64
			"dolphin_renderer":           "Hardware", // not the software renderer
			"dolphin_early_presentation": "enabled",
		},
		map[string]string{
			"run_ahead_enabled":        "false",
			"preemptive_frames_enable": "false",
			"rewind_enable":            "false",
			"video_vsync":              "false",
			"audio_sync":               "false",
		})
}

// TestSmartProFramerateLaunchHandsPS2FastestToARMSX2: the PS2 start through the
// same stub card gets Fastest's EE underclock, MTVU, Instant VU1, the
// no-interlacing patches and four software threads, and not one of the override
// file's run-ahead, preemptive-frame, rewind or threaded-video values survives.
func TestSmartProFramerateLaunchHandsPS2FastestToARMSX2(t *testing.T) {
	raScopeTestSetup(t)
	card := newSPCard(t)
	clockTestHandheld(t, smartProSoC(t))
	clockTestLaunch(t)
	appConfig = &Config{}

	c := spConsoleNamed(t, ps2SystemName)
	smartProSeed(t, card.opt[c.system], speedTestOptionText(t, "armsx2_"), map[string]string{
		"armsx2_mtvu":                   "disabled",
		"armsx2_instant_vu1":            "disabled",
		"armsx2_no_interlacing_patches": "disabled",
		"armsx2_sw_threads":             "2",
		"armsx2_ee_cycle_rate":          "100%",
	})
	spSeedOverride(t, card.override[c.system])
	game := libraryGame{Title: "A PS2 game", System: c.system, Path: card.rom[c.system]}

	if level := emuSpeedLevelFor(appConfig, c.system); level != emuSpeedFastest {
		t.Fatalf("Auto picked %q for the PS2 on a Smart Pro, want Fastest", level)
	}
	spDiagOnFailure(t, card, c, game)
	productionLaunchSteps(card.stub[c.system], game)

	spCheckChild(t, card, c, game.Path)
	spCheckLevel(t, card, c,
		map[string]string{
			"armsx2_mtvu":                   "enabled", // VU1 on its own thread
			"armsx2_instant_vu1":            "enabled",
			"armsx2_no_interlacing_patches": "enabled",
			"armsx2_sw_threads":             "4",       // four software-renderer threads
			"armsx2_ee_cycle_rate":          "50%",     // the EE half-clock
			"armsx2_ee_cycle_skip":          "maximum", // the core's top cycle skip
		},
		map[string]string{
			"run_ahead_enabled":        "false",
			"preemptive_frames_enable": "false",
			"rewind_enable":            "false",
			"video_threaded":           "false", // ps2LaunchPrepare's own rule
			"video_vsync":              "false",
			"audio_sync":               "false",
		})
}

// TestSmartProFramerateLaunchHands3DSRecompilerToAzahar: the 3DS start through
// the same stub card turns the CPU JIT, shader JIT and hardware shaders back on,
// clocks the emulated CPU at 75%, drops accurate multiplication and the
// bilinear sampler, keeps the fastinterp fallback on, and clears the override's
// run-ahead, preemptive-frame and rewind switches.
func TestSmartProFramerateLaunchHands3DSRecompilerToAzahar(t *testing.T) {
	raScopeTestSetup(t)
	card := newSPCard(t)
	clockTestHandheld(t, smartProSoC(t))
	clockTestLaunch(t)
	appConfig = &Config{}

	c := spConsoleNamed(t, emu3DSSystem)
	smartProSeed(t, card.opt[c.system], speedTestOptionText(t, "citra_"), map[string]string{
		"citra_use_cpu_jit":          "disabled",
		"citra_use_shader_jit":       "disabled",
		"citra_use_hw_shader":        "disabled",
		"citra_use_fastinterp":       "enabled", // the core's own default
		"citra_cpu_clock_percentage": "100",
		"citra_shaders_accurate_mul": "enabled",
		"citra_texture_sampling":     "GameControlled",
	})
	spSeedOverride(t, card.override[c.system])
	game := libraryGame{Title: "A 3DS game", System: c.system, Path: card.rom[c.system]}

	if level := emuSpeedLevelFor(appConfig, c.system); level != emuSpeedFastest {
		t.Fatalf("Auto picked %q for the 3DS on a Smart Pro, want Fastest", level)
	}
	spDiagOnFailure(t, card, c, game)
	productionLaunchSteps(card.stub[c.system], game)

	spCheckChild(t, card, c, game.Path)
	spCheckLevel(t, card, c,
		map[string]string{
			"citra_use_cpu_jit":          "enabled", // the recompiler
			"citra_use_shader_jit":       "enabled",
			"citra_use_hw_shader":        "enabled",
			"citra_use_fastinterp":       "enabled", // the fallback interpreter
			"citra_cpu_clock_percentage": "75",
			"citra_shaders_accurate_mul": "disabled",
			"citra_texture_sampling":     "NearestNeighbor",
		},
		map[string]string{
			"run_ahead_enabled":        "false",
			"preemptive_frames_enable": "false",
			"rewind_enable":            "false",
			"video_threaded":           "true", // the A133P's threaded video
		})
}

// TestSmartProFramerateLaunchWritesFastinterpOnAFreshCard: the first 3DS start
// on a card RetroArch has not written an options file on yet. The launch makes
// the file and writes every Fastest row into it, the fastinterp fallback among
// them — the row is filled into a fresh file only, so a player who turned it
// off keeps it off.
func TestSmartProFramerateLaunchWritesFastinterpOnAFreshCard(t *testing.T) {
	raScopeTestSetup(t)
	card := newSPCard(t)
	clockTestHandheld(t, smartProSoC(t))
	clockTestLaunch(t)
	appConfig = &Config{}

	c := spConsoleNamed(t, emu3DSSystem)
	spSeedOverride(t, card.override[c.system])
	game := libraryGame{Title: "A 3DS game", System: c.system, Path: card.rom[c.system]}
	if _, err := os.Stat(card.opt[c.system]); !os.IsNotExist(err) {
		t.Fatalf("the card starts with %s already there: %v", card.opt[c.system], err)
	}
	spDiagOnFailure(t, card, c, game)
	productionLaunchSteps(card.stub[c.system], game)

	path := raTuneCoreOptionFile(card.raCfg, c.core, game.Path)
	if filepath.Clean(path) != filepath.Clean(card.opt[c.system]) {
		t.Fatalf("the launch made %q, want %q", path, card.opt[c.system])
	}
	text := raScopeRead(t, card.opt[c.system])
	spCheckLevel(t, card, c,
		map[string]string{
			"citra_use_cpu_jit":          "enabled",
			"citra_use_shader_jit":       "enabled",
			"citra_use_hw_shader":        "enabled",
			"citra_use_fastinterp":       "enabled",
			"citra_cpu_clock_percentage": "75",
		},
		map[string]string{
			"run_ahead_enabled":        "false",
			"preemptive_frames_enable": "false",
			"rewind_enable":            "false",
		})
	if !strings.Contains(text, "citra_use_fastinterp =") {
		t.Errorf("the made options file does not hold the fastinterp row:\n%s", text)
	}
}

// writeSPZip puts data under name in a .zip at path.
func writeSPZip(t *testing.T, path, name string, data []byte) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The three 7-Zip archives below were made with 7-Zip 26.00 (-mx=5, the
// directory packed the way that encoder writes it) and embed one 4,096-byte
// image each: a Wii disc (RZDE01 and the disc magic at 0x18), a PS2 disc (SLUS
// at 0) and a 3DS image (NCSD at 0). They are embedded the way
// gamecube_handheld_launch_test.go embeds its GameCube one, so the .7z path is
// proved for these consoles without a 7-Zip install on the test machine.
const (
	spWii7zFixture = `N3q8ryccAAQXqzJXLwAAAAAAAAByAAAAAAAAAKO4tV/gD/8AJ10AKRaEiqIrzyA8eX1QFpoJNGuDyZW+h9OBme5FR/AX0KqMkNjZ
WJYAAAEEBgABCS8ABwsBAAEhIQEADJAAAAgKARw/taAAAAUBGQsAAAAAAAAAAAAAABErAEEAIABXAGkAaQAgAEcAYQBtAGUAIAAo
AFUAUwBBACkALgBpAHMAbwAAABkAFAoBACxMmqnUh90BFQYBACAAAAAAAA==`
	spPS27zFixture = `N3q8ryccAARFZQylJgAAAAAAAAByAAAAAAAAADmwQfrgD/8AHl0AKZMG8Mjmeiz2xJgs/oJwl8k69hqqnZ3Q1l0ImSbYAAEEBgAB
CSYABwsBAAEhIQEADJAAAAgKAbz9vZ4AAAUBGQsAAAAAAAAAAAAAABErAEEAIABQAFMAMgAgAEcAYQBtAGUAIAAoAFUAUwBBACkA
LgBpAHMAbwAAABkAFAoBAA5YqKnUh90BFQYBACAAAAAAAA==`
	sp3DS7zFixture = `N3q8ryccAASmTBhGJgAAAAAAAAByAAAAAAAAANFIiufgD/8AHl0AJxDGq59PQNr5ZKaNaaJ7+WsKWBE3O9qnVhk/duLkAAEEBgAB
CSYABwsBAAEhIQEADJAAAAgKATbLE6oAAAUBGQsAAAAAAAAAAAAAABErAEEAIAAzAEQAUwAgAEcAYQBtAGUAIAAoAFUAUwBBACkA
LgAzAGQAcwAAABkAFAoBAEvGt6nUh90BFQYBACAAAAAAAA==`

	spWiiISOName   = "A Wii Game (USA).iso"
	spPS2ISOName   = "A PS2 Game (USA).iso"
	sp3DSImageName = "A 3DS Game (USA).3ds"
	spPackedSize   = 4096
)

// spPackedImage is the small image the three embedded archives hold.
func spPackedImage(system string) []byte {
	img := make([]byte, spPackedSize)
	switch system {
	case "Wii":
		copy(img[0:6], "RZDE01")
		copy(img[0x18:0x1C], []byte{0x5D, 0x1C, 0x9E, 0xA3})
	case ps2SystemName:
		copy(img[0:4], "SLUS")
	case emu3DSSystem:
		copy(img[0:4], "NCSD")
	}
	return img
}

// spWrite7zFixture writes one embedded archive.
func spWrite7zFixture(t *testing.T, path, fixture string) {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(fixture, "\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSmartProArchiveLaunchUnpacksGameCubeWiiPS2And3DS: the four consoles whose
// cores refuse an archive list .zip and .7z, and the same launch path turns the
// packed game into the image it starts — once, then from the cache. Every
// console is covered in both formats: GameCube with the real 7-Zip fixture the
// handheld test embeds, Wii, PS2 and 3DS with the ones above.
func TestSmartProArchiveLaunchUnpacksGameCubeWiiPS2And3DS(t *testing.T) {
	prev := romPackedCacheDir
	cacheDir := t.TempDir()
	romPackedCacheDir = func() string { return cacheDir }
	t.Cleanup(func() { romPackedCacheDir = prev })

	root := t.TempDir()
	stamp := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

	type packed struct {
		system string
		ext    string
		inner  string
		size   int
		write  func(t *testing.T, path string)
	}
	zipOf := func(system, inner string) func(*testing.T, string) {
		body := spPackedImage(system)
		return func(t *testing.T, path string) { writeSPZip(t, path, inner, body) }
	}
	cases := []packed{
		{system: "GameCube", ext: ".7z", inner: gameCubeISOName, size: 65536, write: writeGameCube7z},
		{system: "GameCube", ext: ".zip", inner: gameCubeISOName, size: 65536, write: writeGameCubeZip},
		{system: "Wii", ext: ".zip", inner: spWiiISOName, size: spPackedSize, write: zipOf("Wii", spWiiISOName)},
		{system: "Wii", ext: ".7z", inner: spWiiISOName, size: spPackedSize, write: func(t *testing.T, p string) { spWrite7zFixture(t, p, spWii7zFixture) }},
		{system: ps2SystemName, ext: ".zip", inner: spPS2ISOName, size: spPackedSize, write: zipOf(ps2SystemName, spPS2ISOName)},
		{system: ps2SystemName, ext: ".7z", inner: spPS2ISOName, size: spPackedSize, write: func(t *testing.T, p string) { spWrite7zFixture(t, p, spPS27zFixture) }},
		{system: emu3DSSystem, ext: ".zip", inner: sp3DSImageName, size: spPackedSize, write: zipOf(emu3DSSystem, sp3DSImageName)},
		{system: emu3DSSystem, ext: ".7z", inner: sp3DSImageName, size: spPackedSize, write: func(t *testing.T, p string) { spWrite7zFixture(t, p, sp3DS7zFixture) }},
	}

	folderOf := func(system string) string {
		if c, ok := spConsoleRow(system); ok {
			return c.folder
		}
		return "Wii"
	}

	for _, p := range cases {
		t.Run(p.system+" "+p.ext, func(t *testing.T) {
			folder := folderOf(p.system)
			path := filepath.Join(root, "Roms", folder, strings.ReplaceAll(p.system, " ", "")+" pack"+p.ext)
			p.write(t, path)
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Dir(path)
			// The shelf lists both formats: this console's core refuses an
			// archive, so the launch path is what makes either start.
			for _, ext := range []string{".zip", ".7z"} {
				if !romListsFile(p.system, dir, path, ext) {
					t.Errorf("%s does not list a game in a %s", p.system, ext)
				}
			}
			game := libraryGame{Title: "Packed " + p.system, System: p.system, Path: path}
			stub := filepath.Join(root, "Emus", folder, "default.sh")
			rec := launchRecordForGame(game, stub)

			image, cleanup := romArgForLaunch(path, p.system, rec)
			if image == path || image == "" {
				cleanup()
				t.Fatalf("the launcher was handed %q; nothing was unpacked", image)
			}
			if filepath.Base(image) != p.inner {
				t.Errorf("unpacked %q, want the archive's %q", filepath.Base(image), p.inner)
			}
			info, err := os.Stat(image)
			if err != nil || !info.Mode().IsRegular() || info.Size() != int64(p.size) {
				t.Errorf("the unpacked image is not the archive's %d-byte one: %v", p.size, err)
			}
			// The real child the launch builds carries that image path.
			child := gameLaunchChild(t, stub, image)
			if !strings.Contains(strings.Join(child.Args, " "), image) {
				t.Errorf("the launch child does not start the unpacked image: %q", child.Args)
			}
			if !notesHave(rec.Notes, "unpacked", filepath.Base(path), image) {
				t.Errorf("the launch record does not say it unpacked: %v", rec.Notes)
			}
			cleanup()

			// Second launch: same size and time, unreadable bytes. A fresh
			// extraction would fail; the cache answers the image instead.
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, make([]byte, len(raw)), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			notesBefore := len(rec.Notes)
			again, cleanup2 := romArgForLaunch(path, p.system, rec)
			if again != image {
				t.Errorf("the second launch resolved %q, want the cached %q", again, image)
			}
			if !notesHave(rec.Notes[notesBefore:], "unpacked earlier", image) {
				t.Errorf("the second launch does not say it reused the image: %v", rec.Notes[notesBefore:])
			}
			cleanup2()
		})
	}
}
