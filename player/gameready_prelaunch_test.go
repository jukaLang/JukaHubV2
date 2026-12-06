package main

// gameready_prelaunch_test.go — a launch that ends at once still reports the
// BIOS the gate found missing. JH-HK4GC8 and JH-ZV9QVA: Shin Megami Tensei was
// held twice with "PlayStation BIOS is missing (scph1001.bin …)", the player
// started it anyway, and the card said "JukaHub found no missing BIOS, core or
// game file" while the launcher.log showed RetroArch starting and shutting down
// without a core. The launch diagnosis reads the command JukaHub ran
// (Emus/PS/default.sh, a stub) through the card's loader (gamediag_loader.go),
// which named PCSX-ReArmed — a core without a BIOS — while the gate had checked
// DuckStation, the emulator the game is set to. The BIOS check therefore ran for
// the wrong core and found nothing missing.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func preLaunchWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func preLaunchBIOSTitles(issues []launchIssue) []string {
	var out []string
	for _, is := range issues {
		if strings.Contains(strings.ToLower(is.Title), "bios") {
			out = append(out, is.Title)
		}
	}
	return out
}

func TestPreLaunchBIOSFindingReachesTheLaunchReport(t *testing.T) {
	root := t.TempDir()
	rom := filepath.Join(root, "Roms", "PS", "Shin Megami Tensei (English v1.1).cue")
	preLaunchWrite(t, rom, "FILE \"Shin Megami Tensei (English v1.1).bin\" BINARY\n")
	preLaunchWrite(t, filepath.Join(filepath.Dir(rom), "Shin Megami Tensei (English v1.1).bin"), "disc data")
	stub := filepath.Join(root, "Emus", "PS", "default.sh")
	preLaunchWrite(t, stub, "#!/bin/ash\n\nsource /mnt/SDCARD/System/usr/trimui/scripts/load_launcher.sh\n")
	// The loader's first entry: PCSX-ReArmed, which needs no BIOS.
	preLaunchWrite(t, filepath.Join(root, "Emus", "PS", "pcsx.sh"),
		"#!/bin/sh\nHOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -v "+
			"-L /mnt/SDCARD/RetroArch/.retroarch/cores/pcsx_rearmed_libretro.so \"$@\"\n")
	// The emulator the game is set to: DuckStation, which needs one.
	chosen := filepath.Join(root, "Emus", "PS", "duckstation.sh")
	preLaunchWrite(t, chosen, "#!/bin/sh\nexec ./duckstation \"$@\"\n")
	// CrossMix's own config.json: the stub MainUI starts, and the loaders it
	// picks from, PCSX-ReArmed first.
	preLaunchWrite(t, filepath.Join(root, "Emus", "PS", "config.json"),
		`{"label":"PS","launch":"default.sh","launchlist":[`+
			`{"name":"PCSX-ReArmed","launch":"pcsx.sh"},{"name":"Duckstation","launch":"duckstation.sh"}]}`)

	saved := gameReadyLatest
	gameReadyLatest = map[string]gameReadyResult{}
	defer func() { gameReadyLatest = saved }()

	game := libraryGame{System: "PlayStation", Path: rom, Title: "Shin Megami Tensei"}
	gameReadyLatest[game.Path] = gameReadyResult{
		path: game.Path, launcher: chosen, system: "PlayStation", at: time.Now(), core: "duckstation",
	}
	d := &gameDiagLaunch{game: game, launcher: stub}

	report, _ := diagnoseLibraryGame(game, stub, "")
	if got := preLaunchBIOSTitles(report.Issues); len(got) > 0 {
		t.Fatalf("the launch's own checks should find no BIOS for PCSX-ReArmed: %v", got)
	}
	d.addPreLaunchBIOS(&report)
	got := preLaunchBIOSTitles(report.Issues)
	if len(got) != 1 || !strings.Contains(got[0], "PlayStation BIOS") {
		t.Fatalf("the launch report lacks the gate's missing BIOS; issues: %+v", report.Issues)
	}
	for _, is := range report.Issues {
		if strings.Contains(is.Title, "PlayStation BIOS") {
			if is.Level != int(gameDiagSure) {
				t.Errorf("the finding is level %d, want sure: %+v", is.Level, is)
			}
			if len(is.Files) == 0 || !strings.HasPrefix(is.Files[0], "scph1001.bin") {
				t.Errorf("the finding names %v, want scph1001.bin", is.Files)
			}
		}
	}
	// The card the player reads says what stops it, not "nothing is missing".
	body := launchCardText(t, report)
	if !strings.Contains(body, "PlayStation BIOS") {
		t.Errorf("the card does not name the missing BIOS:\n%s", body)
	}

	// A second call adds nothing.
	before := len(report.Issues)
	d.addPreLaunchBIOS(&report)
	if len(report.Issues) != before {
		t.Errorf("the finding was added twice: %d issues before, %d after", before, len(report.Issues))
	}

	// The wiring: exited runs the re-check for every library launch that ends
	// at once, which is the card JH-HK4GC8 was filed from.
	gameDiagState.mu.Lock()
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	live := &gameDiagLaunch{game: game, launcher: stub, started: time.Now().Add(-1200 * time.Millisecond)}
	live.ended = time.Now()
	live.exited(errors.New("exit status 1"))
	gameDiagState.mu.Lock()
	pending := gameDiagState.pending
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	if pending == nil {
		t.Fatal("the quick exit posted no card")
	}
	if got := preLaunchBIOSTitles(pending.Issues); len(got) != 1 {
		t.Fatalf("the launch card lacks the gate's missing BIOS; issues: %+v", pending.Issues)
	}
	if !strings.Contains(pending.Summary, "This is what stops it") {
		t.Errorf("the card says %q, want what stops it", pending.Summary)
	}

	// A gate answer older than gameReadyRemember is not what explains a start
	// now: the player may have copied the BIOS since.
	gameReadyLatest[game.Path] = gameReadyResult{
		path: game.Path, launcher: chosen, system: "PlayStation",
		at: time.Now().Add(-gameReadyRemember - time.Minute), core: "duckstation",
	}
	stale, _ := diagnoseLibraryGame(game, stub, "")
	d.addPreLaunchBIOS(&stale)
	if got := preLaunchBIOSTitles(stale.Issues); len(got) > 0 {
		t.Fatalf("an old gate answer added a BIOS finding: %v", got)
	}
}
