package main

// gamediag_loader_test.go — the checks follow a launcher that only sources
// the card's load_launcher.sh to the script it really runs
// (gamediag_loader.go): the loader's own order (the game's .games_config
// preset, then the console's launchers.cfg, then config.json's first
// launchlist entry, then launch.sh), the card's missing-script answer, and the
// core a stub's launch is then known to have.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const gamediagLoaderStub = "#!/bin/ash\n\nsource /mnt/SDCARD/System/usr/trimui/scripts/load_launcher.sh\n"

// gamediagLoaderCfg is CrossMix's PlayStation config.json: "launch" names the
// stub MainUI starts, and the launchlist names the emulators the loader picks
// from.
const gamediagLoaderCfg = `{"label":"PS","launch":"default.sh","launchlist":[` +
	`{"name":"PCSX-ReArmed","launch":"pcsx.sh"},{"name":"Duckstation","launch":"duckstation.sh"}]}`

type gamediagLoaderCard struct {
	root string
	emu  string
	stub string
	game string
}

// gamediagLoaderPath is the script firmwareLoaderResolve names, "" when it
// names none.
func gamediagLoaderPath(t *testing.T, stub, game string) string {
	t.Helper()
	path, _, _ := firmwareLoaderResolve(stub, game)
	return path
}

func gamediagLoaderWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gamediagLoaderCardAt writes a CrossMix-shaped card: the PS emulator folder
// with the stub, a RetroArch script and a standalone one, its config.json when
// given, and one game whose .bin the cue names.
func gamediagLoaderCardAt(t *testing.T, config string) gamediagLoaderCard {
	t.Helper()
	root := t.TempDir()
	card := gamediagLoaderCard{
		root: root,
		emu:  filepath.Join(root, "Emus", "PS"),
		stub: filepath.Join(root, "Emus", "PS", "default.sh"),
		game: filepath.Join(root, "Roms", "PS", "MTV Music Generator (USA).cue"),
	}
	gamediagLoaderWrite(t, card.stub, gamediagLoaderStub)
	gamediagLoaderWrite(t, filepath.Join(card.emu, "pcsx.sh"),
		"#!/bin/sh\nsource /mnt/SDCARD/System/usr/trimui/scripts/common_launcher.sh\n"+
			"HOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -v "+
			"-L /mnt/SDCARD/RetroArch/.retroarch/cores/pcsx_rearmed_libretro.so \"$@\"\n")
	gamediagLoaderWrite(t, filepath.Join(card.emu, "duckstation.sh"), "#!/bin/sh\nexec ./duckstation \"$@\"\n")
	gamediagLoaderWrite(t, card.game, "FILE \"MTV Music Generator (USA).bin\" BINARY\n")
	gamediagLoaderWrite(t, filepath.Join(filepath.Dir(card.game), "MTV Music Generator (USA).bin"), "disc data")
	if config != "" {
		gamediagLoaderWrite(t, filepath.Join(card.emu, "config.json"), config)
	}
	return card
}

func TestFirmwareLoaderLauncherFollowsTheLoader(t *testing.T) {
	t.Run("first launchlist entry", func(t *testing.T) {
		card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
		if got := gamediagLoaderPath(t, card.stub, card.game); got != filepath.Join(card.emu, "pcsx.sh") {
			t.Fatalf("resolved %q, want %q (the loader's first launchlist entry)", got, filepath.Join(card.emu, "pcsx.sh"))
		}
	})
	t.Run("console preset", func(t *testing.T) {
		card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
		gamediagLoaderWrite(t, filepath.Join(card.emu, "launchers.cfg"), "Duckstation\n")
		if got := gamediagLoaderPath(t, card.stub, card.game); got != filepath.Join(card.emu, "duckstation.sh") {
			t.Fatalf("resolved %q, want duckstation.sh (the console's launchers.cfg)", got)
		}
	})
	t.Run("the saved preset form", func(t *testing.T) {
		card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
		// save_launcher.sh writes key=value, and the loader's ${x#*=} keeps the value.
		gamediagLoaderWrite(t, filepath.Join(card.emu, "launchers.cfg"), "launcher=Duckstation\n")
		if got := gamediagLoaderPath(t, card.stub, card.game); got != filepath.Join(card.emu, "duckstation.sh") {
			t.Fatalf("resolved %q, want duckstation.sh (a saved launcher=… file)", got)
		}
	})
	t.Run("the game's preset wins", func(t *testing.T) {
		card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
		gamediagLoaderWrite(t, filepath.Join(card.emu, "launchers.cfg"), "PCSX-ReArmed\n")
		gamediagLoaderWrite(t, filepath.Join(filepath.Dir(card.game), ".games_config", "MTV Music Generator (USA).cfg"), "Duckstation\n")
		if got := gamediagLoaderPath(t, card.stub, card.game); got != filepath.Join(card.emu, "duckstation.sh") {
			t.Fatalf("resolved %q, want duckstation.sh (the game's .games_config preset)", got)
		}
	})
	t.Run("a preset the config no longer lists starts nothing", func(t *testing.T) {
		card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
		gamediagLoaderWrite(t, filepath.Join(card.emu, "launchers.cfg"), "PPSSPP\n")
		if got := gamediagLoaderPath(t, card.stub, card.game); got != "" {
			t.Fatalf("resolved %q, want nothing: the loader runs no script for that preset", got)
		}
	})
	t.Run("an empty game preset takes the first entry", func(t *testing.T) {
		// The loader reads the game's own file whenever it exists, empty or
		// not, and never falls back to the console's launchers.cfg.
		card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
		gamediagLoaderWrite(t, filepath.Join(card.emu, "launchers.cfg"), "Duckstation\n")
		gamediagLoaderWrite(t, filepath.Join(card.root, "Roms", "PS", ".games_config", "MTV Music Generator (USA).cfg"), "")
		if got := gamediagLoaderPath(t, card.stub, card.game); got != filepath.Join(card.emu, "pcsx.sh") {
			t.Fatalf("resolved %q, want pcsx.sh (the game's own empty preset means the first entry)", got)
		}
	})
	t.Run("a preset is matched as written", func(t *testing.T) {
		card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
		// jq compares the saved name exactly: "duckstation" is not "Duckstation".
		gamediagLoaderWrite(t, filepath.Join(card.emu, "launchers.cfg"), "duckstation\n")
		if got := gamediagLoaderPath(t, card.stub, card.game); got != "" {
			t.Fatalf("resolved %q for a name the launchlist does not carry", got)
		}
	})
	t.Run("an empty launchlist starts nothing", func(t *testing.T) {
		// jq -e succeeds on [], so the loader iterates no entry and runs
		// nothing — not its launch.sh fallback.
		card := gamediagLoaderCardAt(t, `{"launch":"default.sh","launchlist":[]}`)
		gamediagLoaderWrite(t, filepath.Join(card.emu, "launch.sh"), "#!/bin/sh\nexec ./pcsx \"$@\"\n")
		if got := gamediagLoaderPath(t, card.stub, card.game); got != "" {
			t.Fatalf("resolved %q for an empty launchlist", got)
		}
	})
	t.Run("a null launchlist falls back to launch.sh", func(t *testing.T) {
		// jq -e is false for null: the loader's own fallback, not "nothing".
		card := gamediagLoaderCardAt(t, `{"launch":"default.sh","launchlist":null}`)
		gamediagLoaderWrite(t, filepath.Join(card.emu, "launch.sh"), "#!/bin/sh\nexec ./pcsx \"$@\"\n")
		if got := gamediagLoaderPath(t, card.stub, card.game); got != filepath.Join(card.emu, "launch.sh") {
			t.Fatalf("resolved %q for a null launchlist", got)
		}
	})
	t.Run("a plain-string launchlist entry is skipped", func(t *testing.T) {
		// jq -r '.launch' of a string is null, so the loader runs nothing; the
		// entry is not a launcher.
		card := gamediagLoaderCardAt(t, `{"launch":"default.sh","launchlist":["pcsx.sh"]}`)
		if got := gamediagLoaderPath(t, card.stub, card.game); got != "" {
			t.Fatalf("resolved %q for a launchlist of plain strings", got)
		}
	})
}

// TestGameLaunchPrepLauncherFollowsTheLoader: a CrossMix stub names no
// emulator, and the script its loader runs does (JH-RPQSVP): the launch's
// one-launch prep and glibc plan read that script, not the stub.
func TestGameLaunchPrepLauncherFollowsTheLoader(t *testing.T) {
	card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
	if retroArchLauncher(card.stub) {
		t.Fatalf("the stub reads as RetroArch on its own; the resolution below would not be tested")
	}
	prep := gameLaunchPrepLauncher(card.stub, card.game)
	if prep != filepath.Join(card.emu, "pcsx.sh") {
		t.Fatalf("the prep reads %q, want pcsx.sh (the loader's first launchlist entry)", prep)
	}
	if !retroArchLauncher(prep) {
		t.Fatalf("the script the loader runs is not seen as a RetroArch launcher: %q", prep)
	}
}

func TestFirmwareLoaderLauncherLeavesOtherScriptsAlone(t *testing.T) {
	card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
	if got := gamediagLoaderPath(t, filepath.Join(card.emu, "pcsx.sh"), card.game); got != "" {
		t.Fatalf("a script that names its own emulator resolved to %q", got)
	}
	// No config.json and no launch.sh: the loader has nothing to run.
	bare := gamediagLoaderCardAt(t, "")
	if got := gamediagLoaderPath(t, bare.stub, bare.game); got != "" {
		t.Fatalf("a stub with no config.json resolved to %q", got)
	}
	// No config.json but launch.sh beside it: the loader's own fallback.
	gamediagLoaderWrite(t, filepath.Join(bare.emu, "launch.sh"), "#!/bin/sh\nexec ./pcsx \"$@\"\n")
	if got := gamediagLoaderPath(t, bare.stub, bare.game); got != filepath.Join(bare.emu, "launch.sh") {
		t.Fatalf("resolved %q, want launch.sh (the loader's fallback)", got)
	}
	// A launchlist that names the stub itself must not make the diagnosis
	// read the stub again.
	loop := gamediagLoaderCardAt(t, `{"launch":"default.sh","launchlist":[{"name":"Default","launch":"default.sh"}]}`)
	if got := gamediagLoaderPath(t, loop.stub, loop.game); got != "" {
		t.Fatalf("a launchlist naming the stub resolved to itself: %q", got)
	}
}

func TestFirmwareLoaderRomsDir(t *testing.T) {
	cases := []struct{ rom, want string }{
		{"/mnt/SDCARD/Roms/PS/MTV Music Generator (USA).cue", "/mnt/SDCARD/Roms/PS"},
		{"/mnt/SDCARD/Roms/PS/Final Fantasy VII/FF7 (Disc 1).cue", "/mnt/SDCARD/Roms/PS"},
		{"C:\\roms\\PS\\Game.cue", "C:\\roms\\PS"},
	}
	for _, c := range cases {
		if got := firmwareLoaderRomsDir(c.rom); got != c.want {
			t.Errorf("firmwareLoaderRomsDir(%q) = %q, want %q", c.rom, got, c.want)
		}
	}
}

// TestDiagnoseFindsTheLoaderEmulatorGone is the wiring: the diagnosis reads the
// stub's answer (gamediag_loader.go), and a script the loader would run that is
// not on the card becomes the finding instead of "nothing is missing".
func TestDiagnoseFindsTheLoaderEmulatorGone(t *testing.T) {
	card := gamediagLoaderCardAt(t, `{"launch":"default.sh","launchlist":[{"name":"PCSX-ReArmed","launch":"pcsx.sh"}]}`)
	if err := os.Remove(filepath.Join(card.emu, "pcsx.sh")); err != nil {
		t.Fatal(err)
	}
	report, _ := diagnoseLibraryGame(libraryGame{System: "PlayStation", Path: card.game}, card.stub, "")
	for _, is := range report.Issues {
		if strings.Contains(is.Title, "this launcher starts is gone") {
			if len(is.Files) != 1 || is.Files[0] != "pcsx.sh" {
				t.Fatalf("the finding names %v, want pcsx.sh", is.Files)
			}
			if is.Where != card.emu {
				t.Fatalf("the finding points at %q, want %q", is.Where, card.emu)
			}
			return
		}
	}
	t.Fatalf("no finding for the missing pcsx.sh; issues: %v", report.Issues)
}

// TestStartupNoteForALoaderLaunchThatWroteNoLog is this report's card with the
// fix: the stub's RetroArch was set up to log, wrote nothing, and the launch
// ended quickly with an error — the card says where it stopped and names the
// script the loader started.
func TestStartupNoteForALoaderLaunchThatWroteNoLog(t *testing.T) {
	card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
	game := libraryGame{System: "PlayStation", Path: card.game}
	log := filepath.Join(t.TempDir(), "retroarch.log")
	if err := os.WriteFile(log, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	d := &gameDiagLaunch{game: game, launcher: card.stub, logPath: log}
	note := d.gameDiagStartupNote(gameDiagReport{}, 1, 1500*time.Millisecond)
	if !strings.Contains(note, "stopped during its own startup") || !strings.Contains(note, "pcsx.sh") {
		t.Fatalf("note = %q, want the startup explanation naming pcsx.sh", note)
	}
	// A log that names the core means RetroArch got past its startup.
	if err := os.WriteFile(log, []byte("Loading dynamic libretro core from: \"/mnt/SDCARD/RetroArch/.retroarch/cores/pcsx_rearmed_libretro.so\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if note := d.gameDiagStartupNote(gameDiagReport{}, 1, 1500*time.Millisecond); note != "" {
		t.Fatalf("a log naming the core still got the startup note: %q", note)
	}
	// A direct RetroArch launcher gets the same note, naming the script.
	direct := &gameDiagLaunch{game: game, launcher: filepath.Join(card.emu, "pcsx.sh"), logPath: log}
	if err := os.WriteFile(log, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if note := direct.gameDiagStartupNote(gameDiagReport{}, 1, 1500*time.Millisecond); !strings.Contains(note, "runs RetroArch") || !strings.Contains(note, "pcsx.sh") {
		t.Fatalf("direct launcher note = %q, want it to name pcsx.sh running RetroArch", note)
	}
	// No note when a finding already explains it, when the player left, when it
	// ran past startup, and for a launcher that is not RetroArch.
	empty := filepath.Join(t.TempDir(), "empty.log")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	d = &gameDiagLaunch{game: game, launcher: card.stub, logPath: empty}
	if note := d.gameDiagStartupNote(gameDiagReport{Issues: []launchIssue{{}}}, 1, 1500*time.Millisecond); note != "" {
		t.Fatalf("a report with a finding got the startup note: %q", note)
	}
	if note := d.gameDiagStartupNote(gameDiagReport{}, 1, 5*time.Second); note != "" {
		t.Fatalf("a five-second launch got the startup note: %q", note)
	}
	d.stopped = true
	if note := d.gameDiagStartupNote(gameDiagReport{}, 1, 1500*time.Millisecond); note != "" {
		t.Fatalf("a launch JukaHub stopped got the startup note: %q", note)
	}
	other := &gameDiagLaunch{game: game, launcher: filepath.Join(card.emu, "duckstation.sh"), logPath: empty}
	if note := other.gameDiagStartupNote(gameDiagReport{}, 1, 1500*time.Millisecond); note != "" {
		t.Fatalf("a standalone emulator got the startup note: %q", note)
	}
}

func TestCrashFindingFollowsTheLoader(t *testing.T) {
	card := gamediagLoaderCardAt(t, gamediagLoaderCfg)
	game := libraryGame{System: "PlayStation", Path: card.game}
	d := &gameDiagLaunch{game: game, launcher: card.stub}
	// The launch itself names no core: nothing new for a probation to judge.
	if core, _ := d.coreUsed(); core != "" {
		t.Fatalf("the stub alone named core %q", core)
	}
	if core := d.gameDiagCrashCore(); core != "pcsx_rearmed" {
		t.Fatalf("the crash finding names core %q, want pcsx_rearmed (the loader's script)", core)
	}
}
