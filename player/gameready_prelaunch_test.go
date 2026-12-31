package main

// gameready_prelaunch_test.go — both launch-failure cards built the way the
// cards' own reports describe, so the verdict is proven against the layout that
// failed, not against a guess.
//
// JH-HK4GC8 / JH-ZV9QVA (Shin Megami Tensei, PS1, exit status 1 after 1.2 s) and
// JH-29TKQ4 (Animal Crossing - City Folk, Nintendo 64, exit status 1 after
// 4.2 s) both reached a player with "JukaHub found no missing BIOS, core or game
// file", and one of them had the player sent after a BIOS for a core that never
// ran. The rules these tests pin:
//
//   - the script and core checked are the ones the card's loader names, read
//     from the loader's own files (.games_config, launchers.cfg, config.json's
//     launchlist) and from the script's own core name — never from the order
//     config.json lists emulators in when a preset names one;
//   - a disc sheet's tracks are checked, and a track the sheet names that is
//     not there is the card's stopper, with the path it is expected at;
//   - a BIOS is reported only for the core that runs: PCSX-ReArmed needs none,
//     DuckStation needs one;
//   - a game still inside an archive JukaHub cannot open is never a clean bill
//     of health, because the file the core was handed was never checked.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cardWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// psOneCard is the folder layout of the reported Shin Megami Tensei start:
// a stub emulator, the loader's config, the emulator scripts, and a 99-byte
// .cue in a doubly nested game folder.
type psOneCard struct {
	root string
	rom  string
	stub string
	bin  string
}

const psOneStub = "#!/bin/ash\n\nsource /mnt/SDCARD/System/usr/trimui/scripts/load_launcher.sh\n"

func newPSOneCard(t *testing.T) psOneCard {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "Roms", "PS",
		"Shin Megami Tensei (English v1.1)", "Shin Megami Tensei (English v1.1)")
	cue := filepath.Join(dir, "Shin Megami Tensei (English v1.1).cue")
	cardWrite(t, cue, "FILE \"Shin Megami Tensei (English v1.1).bin\" BINARY\n"+
		"  TRACK 01 MODE2/2352\n"+
		"    INDEX 01 00:00:00\n")
	emu := filepath.Join(root, "Emus", "PS")
	stub := filepath.Join(emu, "default.sh")
	cardWrite(t, stub, psOneStub)
	// The card's folder lists DuckStation first: the order a check that read
	// config.json alone would take.
	cardWrite(t, filepath.Join(emu, "config.json"),
		`{"label":"PS","launch":"default.sh","launchlist":[`+
			`{"name":"Duckstation","launch":"duckstation.sh"},`+
			`{"name":"PCSX-ReArmed","launch":"pcsx.sh"}]}`)
	cores := filepath.Join(root, "RetroArch", ".retroarch", "cores")
	core := func(script, so string) {
		// The core file the script names is on the fixture's card: a card whose
		// checks should find nothing missing has the core it starts.
		goodCore(t, filepath.Join(cores, so))
		cardWrite(t, filepath.Join(emu, script),
			"#!/bin/sh\nHOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -L "+
				filepath.Join(cores, so)+" \"$@\"\n")
	}
	core("duckstation.sh", "duckstation_libretro.so")
	core("pcsx.sh", "pcsx_rearmed_libretro.so")
	core("swanstation.sh", "swanstation_libretro.so")
	return psOneCard{
		root: root,
		rom:  cue,
		stub: stub,
		bin:  filepath.Join(dir, "Shin Megami Tensei (English v1.1).bin"),
	}
}

// preset writes the game's own .games_config file, as the firmware's launcher
// keeps it for a game whose emulator the player changed.
func (c psOneCard) preset(t *testing.T, name string) {
	t.Helper()
	cardWrite(t, filepath.Join(c.root, "Roms", "PS", ".games_config",
		"Shin Megami Tensei (English v1.1).cfg"), name+"\n")
}

// consolePreset writes the console's launchers.cfg.
func (c psOneCard) consolePreset(t *testing.T, name string) {
	t.Helper()
	cardWrite(t, filepath.Join(c.root, "Emus", "PS", "launchers.cfg"), name+"\n")
}

func (c psOneCard) discardPresets(t *testing.T) {
	t.Helper()
	for _, path := range []string{
		filepath.Join(c.root, "Roms", "PS", ".games_config", "Shin Megami Tensei (English v1.1).cfg"),
		filepath.Join(c.root, "Emus", "PS", "launchers.cfg"),
	} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func (c psOneCard) writeBin(t *testing.T) {
	t.Helper()
	cardWrite(t, c.bin, "disc data")
}

func (c psOneCard) game() libraryGame {
	return libraryGame{System: "PlayStation", Path: c.rom, Title: "Shin Megami Tensei"}
}

func quickExitCard(t *testing.T, game libraryGame, launcher, logPath string) gameDiagReport {
	t.Helper()
	writeTestLog(t, logPath)
	gameDiagState.mu.Lock()
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	d := &gameDiagLaunch{game: game, launcher: launcher, logPath: logPath,
		started: time.Now().Add(-1200 * time.Millisecond)}
	d.ended = time.Now()
	d.exited(errors.New("exit status 1"))
	gameDiagState.mu.Lock()
	pending := gameDiagState.pending
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	if pending == nil {
		t.Fatal("the quick exit posted no card")
	}
	return *pending
}

// writeTestLog writes the emulator log a failed start leaves: RetroArch's own
// menu, no core. An empty path is left alone.
func writeTestLog(t *testing.T, path string) {
	t.Helper()
	if path == "" {
		return
	}
	cardWrite(t, path, "LIBGL: Current folder is:/mnt/SDCARD/RetroArch\n"+
		"TRIMUI Build:Mar 31 2024 14:22:13\ndefault_image\ndefault bg:1280x720@4chn\n"+
		"g_defaults.path_config: ./retroarch.cfg\nLIBGL: Shuting down\n")
}

func issueWithTitle(issues []launchIssue, part string) *launchIssue {
	for i := range issues {
		if strings.Contains(issues[i].Title, part) {
			return &issues[i]
		}
	}
	return nil
}

func biosTitles(issues []launchIssue) []string {
	var out []string
	for _, is := range issues {
		if strings.Contains(strings.ToLower(is.Title), "bios") {
			out = append(out, is.Title)
		}
	}
	return out
}

// TestCardLayoutResolvesTheScriptTheLoaderRuns: the script and core checked are
// the loader's answer, and the game's own preset wins over the order
// config.json happens to list the emulators in.
func TestCardLayoutResolvesTheScriptTheLoaderRuns(t *testing.T) {
	card := newPSOneCard(t)
	card.consolePreset(t, "PCSX-ReArmed")

	script, want, stub := firmwareLoaderResolve(card.stub, card.rom)
	if !stub || want != "pcsx.sh" || filepath.Base(script) != "pcsx.sh" {
		t.Fatalf("the loader resolves to %q (want %q, stub %v), not the console's pcsx.sh",
			script, want, stub)
	}
	if core, known, _ := gameDiagCoreIssues(script, "PlayStation"); core != "pcsx_rearmed" || !known {
		t.Fatalf("the script's core is %q (known %v), want pcsx_rearmed", core, known)
	}

	// The game's own preset beats the console's, whatever config.json lists
	// first.
	card.preset(t, "Duckstation")
	script, want, _ = firmwareLoaderResolve(card.stub, card.rom)
	if want != "duckstation.sh" || filepath.Base(script) != "duckstation.sh" {
		t.Fatalf("the game's preset resolved to %q (want duckstation.sh), not the loader's answer", want)
	}
	if core, known, _ := gameDiagCoreIssues(script, "PlayStation"); core != "duckstation" || !known {
		t.Fatalf("the DuckStation script's core is %q (known %v)", core, known)
	}

	// With no preset at all the loader takes config.json's first entry: also
	// DuckStation here, so the check follows the loader rather than assuming
	// the emulator the player once chose.
	card.discardPresets(t)
	if _, want, _ := firmwareLoaderResolve(card.stub, card.rom); want != "duckstation.sh" {
		t.Fatalf("with no preset the loader names %q, want config.json's first entry", want)
	}
}

// TestCardLayoutMissingTrackIsTheStopper: the .cue's image is not on the card,
// and the card says so with the name and path it was expected at — no BIOS
// invention (PCSX-ReArmed needs none) and no "nothing is missing".
func TestCardLayoutMissingTrackIsTheStopper(t *testing.T) {
	card := newPSOneCard(t)
	card.consolePreset(t, "PCSX-ReArmed")
	game := card.game()

	report, _ := diagnoseLibraryGame(game, card.stub, "")
	is := issueWithTitle(report.Issues, "lists are missing")
	if is == nil {
		t.Fatalf("the missing track got no finding: %+v", report.Issues)
	}
	if len(is.Files) != 1 || is.Files[0] != filepath.Base(card.bin) {
		t.Fatalf("the finding names %v, want %s", is.Files, filepath.Base(card.bin))
	}
	if !strings.Contains(is.Detail, card.bin) {
		t.Fatalf("the finding does not say where the track was expected (%s): %s", card.bin, is.Detail)
	}
	if got := biosTitles(report.Issues); len(got) > 0 {
		t.Fatalf("PCSX-ReArmed needs no BIOS, yet the launch reports %v", got)
	}

	cardReport := quickExitCard(t, game, card.stub, "")
	if !strings.Contains(cardReport.Summary, "This is what stops it") {
		t.Fatalf("the card says %q, want what stops it", cardReport.Summary)
	}
	if strings.Contains(cardReport.Summary, "found no missing BIOS, core or game file") {
		t.Fatalf("the card claims nothing is missing while the .cue's track is: %q", cardReport.Summary)
	}
	body := launchCardText(t, cardReport)
	if !strings.Contains(body, filepath.Base(card.bin)) || !strings.Contains(body, "missing") {
		t.Fatalf("the card does not name the missing track:\n%s", body)
	}

	// Once the image is there, the same start has nothing to say about it.
	card.writeBin(t)
	report, _ = diagnoseLibraryGame(game, card.stub, "")
	if is := issueWithTitle(report.Issues, "lists are missing"); is != nil {
		t.Fatalf("a present track is still reported missing: %+v", is)
	}
}

// TestCardLayoutBIOSFollowsTheCoreThatRuns: the same game and the same files
// get a BIOS finding only when the loader starts a core that needs one.
func TestCardLayoutBIOSFollowsTheCoreThatRuns(t *testing.T) {
	card := newPSOneCard(t)
	card.writeBin(t)
	game := card.game()

	card.consolePreset(t, "PCSX-ReArmed")
	report, _ := diagnoseLibraryGame(game, card.stub, "")
	if got := biosTitles(report.Issues); len(got) > 0 {
		t.Fatalf("the running core is PCSX-ReArmed, which needs no BIOS, yet the launch reports %v", got)
	}

	card.preset(t, "Duckstation")
	report, _ = diagnoseLibraryGame(game, card.stub, "")
	got := biosTitles(report.Issues)
	if len(got) == 0 {
		t.Fatalf("DuckStation needs a PlayStation BIOS; the launch found none: %+v", report.Issues)
	}
	is := issueWithTitle(report.Issues, "BIOS")
	if is == nil || !strings.Contains(strings.ToLower(is.Detail), "duckstation") {
		t.Fatalf("the BIOS finding does not name the core that runs: %+v", is)
	}
	if len(is.Files) == 0 || !strings.HasPrefix(is.Files[0], "scph1001.bin") {
		t.Fatalf("the BIOS finding names %v, want scph1001.bin", is.Files)
	}
	// And that is the card's stopper: no "nothing is missing" for a core that
	// cannot start without its firmware.
	cardReport := quickExitCard(t, game, card.stub, "")
	if !strings.Contains(cardReport.Summary, "This is what stops it") {
		t.Fatalf("the card says %q, want what stops it", cardReport.Summary)
	}
	if body := launchCardText(t, cardReport); !strings.Contains(body, "BIOS is missing") {
		t.Fatalf("the card does not name the BIOS its running core needs:\n%s", body)
	}

	// Both stoppers at once stay honest: the card names the missing image and
	// the BIOS its running core needs.
	if err := os.Remove(card.bin); err != nil {
		t.Fatal(err)
	}
	report, _ = diagnoseLibraryGame(game, card.stub, "")
	if issueWithTitle(report.Issues, "lists are missing") == nil {
		t.Fatalf("the missing image is gone from the findings: %+v", report.Issues)
	}
	if len(biosTitles(report.Issues)) == 0 {
		t.Fatalf("the BIOS stopped being reported for DuckStation: %+v", report.Issues)
	}
}

// TestGameReadyFollowsTheLoaderForItsCoreAndBIOS: the pre-launch check reads
// the script the loader starts, so a stub whose loader runs PCSX-ReArmed is
// never held for a PlayStation BIOS, while the same card with DuckStation
// chosen is.
func TestGameReadyFollowsTheLoaderForItsCoreAndBIOS(t *testing.T) {
	card := newPSOneCard(t)
	card.writeBin(t)
	// The gate also checks that RetroArch and the core are on the card: give it
	// a card-shaped copy it can stat, beside the scripts.
	emu := filepath.Join(card.root, "Emus", "PS")
	cores := filepath.Join(emu, "cores")
	cardWrite(t, filepath.Join(emu, "ra64.trimui"), "#!/bin/sh\n")
	for _, so := range []string{"pcsx_rearmed_libretro.so", "duckstation_libretro.so"} {
		cardWrite(t, filepath.Join(cores, so), "core")
		cardWrite(t, filepath.Join(emu, strings.TrimSuffix(so, "_libretro.so")+".sh"),
			"#!/bin/sh\n./ra64.trimui -L ./cores/"+so+" \"$@\"\n")
	}
	savedDirs := compatCoreDirsOverride
	compatCoreDirsOverride = []string{cores}
	defer func() { compatCoreDirsOverride = savedDirs }()
	game := card.game()

	card.consolePreset(t, "PCSX-ReArmed")
	res := gameReadyCompute(game, card.stub, false)
	if got := biosTitles(readyIssues(res)); len(got) > 0 {
		t.Fatalf("the loader starts PCSX-ReArmed, which needs no BIOS; Game Ready reports %v", got)
	}
	named := false
	for _, line := range res.checked {
		if strings.Contains(strings.ToLower(line), "pcsx_rearmed") {
			named = true
		}
	}
	if !named && !strings.Contains(strings.ToLower(res.emulator), "pcsx") {
		t.Fatalf("the check did not resolve the loader's script and core: emulator %q, checked %v", res.emulator, res.checked)
	}

	card.preset(t, "Duckstation")
	res = gameReadyCompute(game, card.stub, false)
	if got := biosTitles(readyIssues(res)); len(got) == 0 {
		t.Fatalf("DuckStation is the running core and needs a BIOS, but Game Ready reports none: %v", res.checked)
	}
}

// readyIssues is a gate answer's findings as the diagnosis's own type, so both
// checks read the same titles.
func readyIssues(res gameReadyResult) []launchIssue {
	out := make([]launchIssue, 0, len(res.issues))
	for _, is := range res.issues {
		out = append(out, is.launchIssue)
	}
	return out
}

// TestCardLayoutCueThatNamesNoImageIsNotClean: a sheet with no FILE line holds
// no disc for a core to read, which used to pass every check in silence.
func TestCardLayoutCueThatNamesNoImageIsNotClean(t *testing.T) {
	dir := t.TempDir()
	cue := filepath.Join(dir, "Game.cue")
	cardWrite(t, cue, "  TRACK 01 MODE2/2352\n    INDEX 01 00:00:00\n")
	is := issueWithTitle(gameDiagROMIssues("PlayStation", cue), "names no disc image")
	if is == nil {
		t.Fatal("a .cue with no FILE line got no finding")
	}
	if is.Level != int(gameDiagSure) {
		t.Fatalf("the finding is level %d, want sure: %+v", is.Level, is)
	}

	// A track under another name is missing, and the sheet says which name.
	other := filepath.Join(t.TempDir(), "Game.cue")
	cardWrite(t, other, "FILE \"Game (Track 1).bin\" BINARY\n  TRACK 01 MODE2/2352\n")
	cardWrite(t, filepath.Join(filepath.Dir(other), "game-track-1.bin"), "data")
	is = issueWithTitle(gameDiagROMIssues("PlayStation", other), "lists are missing")
	if is == nil || len(is.Files) != 1 || is.Files[0] != "Game (Track 1).bin" {
		t.Fatalf("a wrong-named track was not reported by the name the sheet uses: %+v", is)
	}

	// The card's FAT is case-insensitive: a track that differs only in case is
	// there, and must not be called missing.
	same := filepath.Join(t.TempDir(), "Game.cue")
	cardWrite(t, same, "FILE \"Game.BIN\" BINARY\n  TRACK 01 MODE2/2352\n")
	cardWrite(t, filepath.Join(filepath.Dir(same), "game.bin"), "data")
	if is := issueWithTitle(gameDiagROMIssues("PlayStation", same), "missing"); is != nil {
		t.Fatalf("a track present under another case is reported missing: %+v", is)
	}
}

// TestCardLayoutPackedGameIsNeverCalledClean: the reported Nintendo 64 start is
// a .7z JukaHub cannot open, so the card says the game file was never checked
// instead of blessing it.
func TestCardLayoutPackedGameIsNeverCalledClean(t *testing.T) {
	root := t.TempDir()
	rom := filepath.Join(root, "Roms", "N64", "Animal Crossing - City Folk (USA) (En,Fr,Es).7z")
	cardWrite(t, rom, "7z\xbc\xaf\x27\x1c\x00\x04"+strings.Repeat("x", 64))
	emu := filepath.Join(root, "Emus", "N64")
	stub := filepath.Join(emu, "default.sh")
	cardWrite(t, stub, psOneStub)
	cardWrite(t, filepath.Join(emu, "config.json"),
		`{"label":"N64","launch":"default.sh","launchlist":[`+
			`{"name":"Mupen64Plus-Next","launch":"mupen64plus.sh"}]}`)
	mupenCore := filepath.Join(root, "RetroArch", ".retroarch", "cores", "mupen64plus_next_libretro.so")
	goodCore(t, mupenCore)
	cardWrite(t, filepath.Join(emu, "mupen64plus.sh"),
		"#!/bin/sh\nHOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -L "+
			mupenCore+" \"$@\"\n")
	logPath := filepath.Join(root, "launcher.log")
	game := libraryGame{System: "Nintendo 64", Path: rom, Title: "Animal Crossing - City Folk"}

	cardReport := quickExitCard(t, game, stub, logPath)
	is := issueWithTitle(cardReport.Issues, "packed in a .7z archive")
	if is == nil {
		t.Fatalf("a launch handed a .7z it could not open was called clean: %+v", cardReport.Issues)
	}
	if is.Level != int(gameDiagLikely) {
		t.Fatalf("the finding is level %d, want likely: %+v", is.Level, is)
	}
	for _, want := range []string{filepath.Base(rom), ".n64", filepath.Dir(rom), "without loading a core"} {
		if !strings.Contains(is.Detail, want) {
			t.Errorf("the finding does not mention %q: %s", want, is.Detail)
		}
	}
	if !strings.Contains(cardReport.Summary, "This is what stops it") {
		t.Fatalf("the card says %q, want what stops it", cardReport.Summary)
	}
	if strings.Contains(cardReport.Summary, "found no missing BIOS, core or game file") {
		t.Fatalf("the card claims nothing is missing while the game file was never checked: %q", cardReport.Summary)
	}
	if body := launchCardText(t, cardReport); !strings.Contains(body, "packed") {
		t.Fatalf("the card does not mention the archive:\n%s", body)
	}
}
