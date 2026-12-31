package main

// gamediag_nocore_test.go — JH-TR9NMQ: the PlayStation card that said "JukaHub
// found no missing BIOS, core or game file" about a launch that ended in 1.5 s
// with exit status 1, while the emulator's own log showed it opening, drawing
// its frontend and shutting down with no core line at all.
//
// The card is rebuilt the way that report describes it: a flat
// Roms/PS/MTV Music Generator (USA).cue with both tracks the sheet names on the
// card, the CrossMix stub, config.json listing DuckStation first, the console's
// launchers.cfg choosing PCSX-ReArmed, and the launcher log the report pasted.
// The rules these tests pin:
//
//   - every file JukaHub can check being there is not the same as the game
//     reaching a core: a log that shows RetroArch opening and shutting down
//     without loading one is a finding, not a clean bill of health;
//   - a log that does load a core is never called coreless;
//   - a certain cause (a track the copy left empty, a packed archive) keeps its
//     own finding, and the coreless finding does not pile on beside it.

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// noCoreReportCard is the reported card: the .cue and both tracks are there.
func noCoreReportCard(t *testing.T) (libraryGame, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "Roms", "PS")
	cue := filepath.Join(dir, "MTV Music Generator (USA).cue")
	cardWrite(t, cue, "FILE \"MTV Music Generator (USA) (Track 1).bin\" BINARY\n"+
		"  TRACK 01 MODE2/2352\n"+
		"    INDEX 01 00:00:00\n"+
		"FILE \"MTV Music Generator (USA) (Track 2).bin\" BINARY\n"+
		"  TRACK 02 AUDIO\n"+
		"    INDEX 01 00:00:00\n")
	cardWrite(t, filepath.Join(dir, "MTV Music Generator (USA) (Track 1).bin"), "disc data")
	cardWrite(t, filepath.Join(dir, "MTV Music Generator (USA) (Track 2).bin"), "audio data")
	emu := filepath.Join(root, "Emus", "PS")
	stub := filepath.Join(emu, "default.sh")
	cardWrite(t, stub, psOneStub)
	cardWrite(t, filepath.Join(emu, "config.json"),
		`{"label":"PS","launch":"default.sh","launchlist":[`+
			`{"name":"Duckstation","launch":"duckstation.sh"},`+
			`{"name":"PCSX-ReArmed","launch":"pcsx.sh"},`+
			`{"name":"SwanStation","launch":"swanstation.sh"}]}`)
	cardWrite(t, filepath.Join(emu, "launchers.cfg"), "PCSX-ReArmed\n")
	cores := filepath.Join(root, "RetroArch", ".retroarch", "cores")
	for script, so := range map[string]string{
		"duckstation.sh": "duckstation_libretro.so",
		"pcsx.sh":        "pcsx_rearmed_libretro.so",
		"swanstation.sh": "swanstation_libretro.so",
	} {
		// This card's cores are on it: the finding under test is the launcher
		// log, not a missing core.
		goodCore(t, filepath.Join(cores, so))
		cardWrite(t, filepath.Join(emu, script),
			"#!/bin/sh\nHOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -L "+
				filepath.Join(cores, so)+" \"$@\"\n")
	}
	return libraryGame{System: "PlayStation", Path: cue, Title: "MTV Music Generator"}, stub
}

// corelessLog is what the report's launcher.log held: the frontend drawing
// itself and shutting down, with no line loading a core.
const corelessLog = "LIBGL: Current folder is:/mnt/SDCARD/RetroArch\n" +
	"TRIMUI Build:Mar 31 2024 14:22:13\n" +
	"save cpu governor:ondemand\n" +
	"default_image\n" +
	"default bg:1280x720@4chn\n" +
	"default dot:72x57@4chn\n" +
	"g_defaults.path_config: ./retroarch.cfg\n" +
	"LIBGL: Shuting down\n"

// exitCardWith runs the reaper's diagnosis for a launch of the test's own,
// the way launchLibraryGameRun's reaper does for a launch that ended itself.
func exitCardWith(t *testing.T, d *gameDiagLaunch) gameDiagReport {
	t.Helper()
	gameDiagState.mu.Lock()
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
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

// exitCardWithLog runs the reaper's diagnosis with RetroArch's own log of the
// test's own.
func exitCardWithLog(t *testing.T, game libraryGame, launcher, logText string) gameDiagReport {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "launcher.log")
	cardWrite(t, logPath, logText)
	return exitCardWith(t, &gameDiagLaunch{game: game, launcher: launcher, logPath: logPath,
		started: time.Now().Add(-1500 * time.Millisecond)})
}

// exitCardWithOutput runs the reaper's diagnosis with the launch script's
// captured output, and no RetroArch log of its own.
func exitCardWithOutput(t *testing.T, game libraryGame, launcher, outText string) gameDiagReport {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "launcher.log")
	cardWrite(t, outPath, outText)
	return exitCardWith(t, &gameDiagLaunch{game: game, launcher: launcher, outPath: outPath,
		started: time.Now().Add(-1500 * time.Millisecond)})
}

// TestCardLayoutCorelessStartIsNotClean: every file is there, the emulator's
// own log shows it never loaded a core, and the card says that instead of
// "JukaHub found no missing BIOS, core or game file".
func TestCardLayoutCorelessStartIsNotClean(t *testing.T) {
	game, stub := noCoreReportCard(t)
	report := exitCardWithLog(t, game, stub, corelessLog)

	is := issueWithTitle(report.Issues, "quit without loading a core")
	if is == nil {
		t.Fatalf("a card whose emulator never loaded a core was called clean: %+v", report.Issues)
	}
	if is.Level != int(gameDiagLikely) {
		t.Fatalf("the finding is level %d, want likely: %+v", is.Level, is)
	}
	for _, want := range []string{"no line in it loads a core", "core file", "Game options"} {
		if !strings.Contains(is.Detail, want) {
			t.Errorf("the finding does not mention %q: %s", want, is.Detail)
		}
	}
	if len(is.Files) != 1 || is.Files[0] != "default.sh" || is.Where != filepath.Dir(stub) {
		t.Errorf("the finding points at %v in %q, want the launcher and its folder", is.Files, is.Where)
	}

	if strings.Contains(report.Summary, "found no missing BIOS, core or game file") {
		t.Fatalf("the card still claims nothing is missing: %q", report.Summary)
	}
	if !strings.Contains(report.Summary, "This is what stops it") {
		t.Fatalf("the card says %q, want what stops it", report.Summary)
	}
	if body := launchCardText(t, report); !strings.Contains(body, "quit without loading a core") {
		t.Fatalf("the card does not name the coreless start:\n%s", body)
	}
}

// TestCardLayoutCorelessFromLauncherOutput: JH-RPQSVP's shape — RetroArch's
// own log was empty, and the launch script's captured output was the only
// place it said it had opened and shut down. The card must read that too.
func TestCardLayoutCorelessFromLauncherOutput(t *testing.T) {
	game, stub := noCoreReportCard(t)
	report := exitCardWithOutput(t, game, stub, corelessLog)

	is := issueWithTitle(report.Issues, "quit without loading a core")
	if is == nil {
		t.Fatalf("a coreless start seen only in the launcher's output was called clean: %+v", report.Issues)
	}
	if len(report.LogLines) == 0 || report.LogPath == "" {
		t.Fatalf("the card did not keep the launcher's output: %d lines, path %q", len(report.LogLines), report.LogPath)
	}
	if strings.Contains(report.Summary, "found no missing BIOS, core or game file") {
		t.Fatalf("the card still claims nothing is missing: %q", report.Summary)
	}
	if !strings.Contains(report.Summary, "This is what stops it") {
		t.Fatalf("the card says %q, want what stops it", report.Summary)
	}
}

// TestCardLayoutCoreInLauncherOutputIsNotCalledCoreless: the launch script's
// output shows RetroArch loading the core, so the finding must not appear.
func TestCardLayoutCoreInLauncherOutputIsNotCalledCoreless(t *testing.T) {
	game, stub := noCoreReportCard(t)
	log := "LIBGL: Current folder is:/mnt/SDCARD/RetroArch\n" +
		"[INFO] Loading dynamic libretro core from: \"/mnt/SDCARD/RetroArch/.retroarch/cores/pcsx_rearmed_libretro.so\"\n" +
		"g_defaults.path_config: ./retroarch.cfg\n"
	report := exitCardWithOutput(t, game, stub, log)
	if is := issueWithTitle(report.Issues, "quit without loading a core"); is != nil {
		t.Fatalf("a launcher log that loads a core was called coreless: %+v", is)
	}
}

// TestCardLayoutCoreThatFailedToOpenIsStillCoreless: a failed core line is not
// a core that loaded (JH-RPQSVP: the core that needed the glibc wrapper never
// opened, and the card must not call that a clean launch).
func TestCardLayoutCoreThatFailedToOpenIsStillCoreless(t *testing.T) {
	game, stub := noCoreReportCard(t)
	log := "LIBGL: Current folder is:/mnt/SDCARD/RetroArch\n" +
		"g_defaults.path_config: ./retroarch.cfg\n" +
		"[ERROR] Failed to open libretro core from: \"/mnt/SDCARD/RetroArch/.retroarch/cores/pcsx_rearmed_libretro.so\": No such file or directory\n"
	report := exitCardWithOutput(t, game, stub, log)
	if is := issueWithTitle(report.Issues, "quit without loading a core"); is == nil {
		t.Fatalf("a core that failed to open was called loaded: %+v", report.Issues)
	}
}

// TestCardLayoutCorelessFindingSortsBeforeMaybe: the finding that stops the
// launch comes before a "may be why" line, whichever order they were added.
func TestCardLayoutCorelessFindingSortsBeforeMaybe(t *testing.T) {
	game, stub := noCoreReportCard(t)
	outPath := filepath.Join(t.TempDir(), "launcher.log")
	cardWrite(t, outPath, corelessLog)
	d := &gameDiagLaunch{game: game, launcher: stub, outPath: outPath,
		started: time.Now().Add(-1500 * time.Millisecond)}
	report := gameDiagReport{Issues: []launchIssue{{Level: int(gameDiagMaybe), Title: "A may-be-why line"}}}
	d.addNoCoreLoadedStopper(&report)
	if len(report.Issues) != 2 {
		t.Fatalf("the finding was not added: %+v", report.Issues)
	}
	if report.Issues[0].Level != int(gameDiagLikely) || !strings.Contains(report.Issues[0].Title, "quit without loading a core") {
		t.Fatalf("the may-be-why line comes first: %+v", report.Issues)
	}
}

// TestCardLayoutLoadedCoreWithErrorInItsPathIsNotCoreless: a core that loaded
// is loaded even when its path holds a failure word.
func TestCardLayoutLoadedCoreWithErrorInItsPathIsNotCoreless(t *testing.T) {
	game, stub := noCoreReportCard(t)
	log := "g_defaults.path_config: ./retroarch.cfg\n" +
		"[INFO] Loading dynamic libretro core from: \"/mnt/SDCARD/RetroArch/.retroarch/cores/error/pcsx_rearmed_libretro.so\"\n"
	report := exitCardWithOutput(t, game, stub, log)
	if is := issueWithTitle(report.Issues, "quit without loading a core"); is != nil {
		t.Fatalf("a loaded core whose path holds a failure word was called coreless: %+v", is)
	}
}

// TestCardLayoutBracketedStandaloneErrorIsNotCoreless: a standalone emulator's
// [ERROR] about a file under RetroArch is not a RetroArch coreless start.
func TestCardLayoutBracketedStandaloneErrorIsNotCoreless(t *testing.T) {
	game, stub := noCoreReportCard(t)
	log := "[ERROR] Could not open /mnt/SDCARD/RetroArch/cheats/Quake II.cht\n"
	report := exitCardWithOutput(t, game, stub, log)
	if is := issueWithTitle(report.Issues, "quit without loading a core"); is != nil {
		t.Fatalf("a standalone [ERROR] naming a RetroArch file was called coreless: %+v", is)
	}
}

// TestCardLayoutStandaloneLogNamingRetroArchIsNotCoreless: a launcher that
// prints a RetroArch folder but starts another emulator must not be read as a
// coreless RetroArch start.
func TestCardLayoutStandaloneLogNamingRetroArchIsNotCoreless(t *testing.T) {
	game, stub := noCoreReportCard(t)
	log := "DuckStation 0.1 (git)\n" +
		"LIBGL: Current folder is:/mnt/SDCARD/RetroArch\n" +
		"HOME=/mnt/SDCARD/RetroArch/\n" +
		"Failed to open the PlayStation BIOS\n"
	report := exitCardWithOutput(t, game, stub, log)
	if is := issueWithTitle(report.Issues, "quit without loading a core"); is != nil {
		t.Fatalf("a standalone emulator's log that names the RetroArch folder was called coreless: %+v", is)
	}
}

// TestCardLayoutCoreInTheLogIsNotCalledCoreless: the same card, and the log
// shows RetroArch loading the core — so the finding must not appear.
func TestCardLayoutCoreInTheLogIsNotCalledCoreless(t *testing.T) {
	game, stub := noCoreReportCard(t)
	log := "LIBGL: Current folder is:/mnt/SDCARD/RetroArch\n" +
		"[INFO] Loading dynamic libretro core from: \"/mnt/SDCARD/RetroArch/.retroarch/cores/pcsx_rearmed_libretro.so\"\n" +
		"[INFO] [Content]: Content loading skipped. Implementation will load it on its own.\n" +
		"g_defaults.path_config: ./retroarch.cfg\n"
	report := exitCardWithLog(t, game, stub, log)
	if is := issueWithTitle(report.Issues, "quit without loading a core"); is != nil {
		t.Fatalf("a log that loads a core was called coreless: %+v", is)
	}
}

// TestCardLayoutTruncatedCopyKeepsTheTrackFinding: the reported card's other
// branch — the copy left a track empty — is a certain cause, and the coreless
// finding does not pile on beside it.
func TestCardLayoutTruncatedCopyKeepsTheTrackFinding(t *testing.T) {
	game, stub := noCoreReportCard(t)
	track2 := filepath.Join(filepath.Dir(game.Path), "MTV Music Generator (USA) (Track 2).bin")
	cardWrite(t, track2, "")
	report := exitCardWithLog(t, game, stub, corelessLog)

	if is := issueWithTitle(report.Issues, "empty (0 bytes)"); is == nil {
		t.Fatalf("the empty track got no finding: %+v", report.Issues)
	}
	if is := issueWithTitle(report.Issues, "quit without loading a core"); is != nil {
		t.Fatalf("the coreless finding piled on a certain cause: %+v", is)
	}
	if !strings.Contains(report.Summary, "This is what stops it") {
		t.Fatalf("the card says %q, want what stops it", report.Summary)
	}
}

// TestCardLayoutPackedArchiveKeepsItsOwnFinding: the archive finding already
// says the core could not read the file, so the card says it once.
func TestCardLayoutPackedArchiveKeepsItsOwnFinding(t *testing.T) {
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
	game := libraryGame{System: "Nintendo 64", Path: rom, Title: "Animal Crossing - City Folk"}

	for _, tc := range []struct {
		name   string
		report gameDiagReport
	}{
		{"RetroArch's own log", exitCardWithLog(t, game, stub, corelessLog)},
		{"the launcher's output", exitCardWithOutput(t, game, stub, corelessLog)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			is := issueWithTitle(tc.report.Issues, "packed in a .7z archive")
			if is == nil {
				t.Fatalf("the packed archive got no finding: %+v", tc.report.Issues)
			}
			if !strings.Contains(is.Detail, "without loading a core") {
				t.Errorf("the packed finding does not mention the coreless log: %s", is.Detail)
			}
			if is := issueWithTitle(tc.report.Issues, "quit without loading a core"); is != nil {
				t.Fatalf("the coreless finding piled on the archive finding: %+v", is)
			}
		})
	}
}
