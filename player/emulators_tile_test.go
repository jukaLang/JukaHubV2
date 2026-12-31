package main

// emulators_tile_test.go — both ways into the N64 emulator on a CrossMix card.
//
// JH-6799WY: A on the N64 tile started Emus/N64/default.sh, a CrossMix stub
// that only sources load_launcher.sh. The stub names no emulator, so the tile
// started it as a program; the loader ran the console's RetroArch script with
// no game, and RetroArch quit: "[ERROR] [Content]: Libretro core requires
// content, but nothing was provided."
//
// Two ways must work:
//
//   - the tile opens the console's games instead of starting the script, and
//     says why; with no games it says so and names the folder (emuSystemGames);
//   - a game from the Games list starts the stub with its ROM as one argument,
//     which the loader hands to the script and RetroArch as the content
//     (gameLaunchArgv), spaces and all. A loader entry that is a standalone
//     still starts directly, as before.

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const emuTileStub = "#!/bin/ash\n\nsource /mnt/SDCARD/System/usr/trimui/scripts/load_launcher.sh\n"

const emuTileRetroArchScript = "#!/bin/sh\n" +
	"HOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui " +
	"-L /mnt/SDCARD/RetroArch/.retroarch/cores/mupen64plus_next_libretro.so \"$@\"\n"

func emuTileWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

// emuTileCard is the reported card, in a folder whose name has spaces: the N64
// stub, the script its loader runs, the console's config.json, and one game in
// Roms/N64 whose own name has spaces.
type emuTileCard struct {
	root   string
	emu    string
	stub   string
	script string
	core   string
	rom    string
}

const emuTileROMName = "Legend of Zelda, The - Ocarina of Time (USA).z64"

func newEmuTileCard(t *testing.T) emuTileCard {
	t.Helper()
	root := filepath.Join(t.TempDir(), "SD Card (my copy)")
	emu := filepath.Join(root, "Emus", "N64")
	card := emuTileCard{
		root:   root,
		emu:    emu,
		stub:   filepath.Join(emu, "default.sh"),
		script: filepath.Join(emu, "mupen64plus.sh"),
		core:   filepath.Join(root, "RetroArch", ".retroarch", "cores", "mupen64plus_next_libretro.so"),
		rom:    filepath.Join(root, "Roms", "N64", emuTileROMName),
	}
	emuTileWrite(t, card.stub, emuTileStub)
	goodCore(t, card.core)
	emuTileWrite(t, card.script,
		"#!/bin/sh\nHOME="+filepath.ToSlash(filepath.Join(root, "RetroArch"))+"/ "+
			filepath.ToSlash(filepath.Join(root, "RetroArch", "ra64.trimui"))+" -L "+
			filepath.ToSlash(card.core)+" \"$@\"\n")
	emuTileWrite(t, filepath.Join(emu, "config.json"),
		`{"label":"N64","launch":"default.sh","launchlist":[{"name":"Mupen64Plus-Next","launch":"mupen64plus.sh"}]}`)
	emuTileWrite(t, card.rom, "cart")
	return card
}

func TestEmuTileStartsRetroArch(t *testing.T) {
	card := newEmuTileCard(t)
	if !emuTileStartsRetroArch(card.stub) {
		t.Fatal("the N64 stub does not count as a RetroArch start: the tile would start it with no game (JH-6799WY)")
	}

	// The console's launchers.cfg picks the script the loader runs, as it does
	// for a game with no preset of its own.
	other := filepath.Join(card.root, "Emus", "PS")
	stub2 := filepath.Join(other, "default.sh")
	emuTileWrite(t, stub2, emuTileStub)
	emuTileWrite(t, filepath.Join(other, "pcsx.sh"), emuTileRetroArchScript)
	emuTileWrite(t, filepath.Join(other, "duckstation.sh"), "#!/bin/sh\nexec ./duckstation \"$@\"\n")
	emuTileWrite(t, filepath.Join(other, "config.json"),
		`{"label":"PS","launch":"default.sh","launchlist":[`+
			`{"name":"Duckstation","launch":"duckstation.sh"},{"name":"PCSX-ReArmed","launch":"pcsx.sh"}]}`)
	emuTileWrite(t, filepath.Join(other, "launchers.cfg"), "PCSX-ReArmed\n")
	if !emuTileStartsRetroArch(stub2) {
		t.Fatal("the PS stub does not follow launchers.cfg to the RetroArch script")
	}

	// A stub whose loader runs a standalone is started as before: it is not
	// RetroArch, so opening the games would be a guess.
	solo := filepath.Join(card.root, "Emus", "GC")
	stub3 := filepath.Join(solo, "default.sh")
	emuTileWrite(t, stub3, emuTileStub)
	emuTileWrite(t, filepath.Join(solo, "dolphin.sh"), "#!/bin/sh\nexec ./dolphin-emu \"$@\"\n")
	emuTileWrite(t, filepath.Join(solo, "config.json"),
		`{"label":"GC","launch":"default.sh","launchlist":[{"name":"Dolphin","launch":"dolphin.sh"}]}`)
	if emuTileStartsRetroArch(stub3) {
		t.Fatal("a stub whose loader runs a standalone is read as a RetroArch start")
	}

	// A script that names RetroArch itself, with no stub, is the earlier rule.
	plain := filepath.Join(card.root, "Emus", "GBA", "launch.sh")
	emuTileWrite(t, plain, emuTileRetroArchScript)
	if !emuTileStartsRetroArch(plain) {
		t.Fatal("a RetroArch launch script is not counted")
	}
	quiet := filepath.Join(card.root, "Emus", "GBA", "other.sh")
	emuTileWrite(t, quiet, "#!/bin/sh\nexec ./mgba \"$@\"\n")
	if emuTileStartsRetroArch(quiet) {
		t.Fatal("a plain standalone script is counted as RetroArch")
	}
	if emuTileStartsRetroArch(filepath.Join(card.root, "Emus", "GBA", "missing.sh")) {
		t.Fatal("a missing script is counted as a RetroArch start")
	}
}

// TestEmuTileRedirectsToTheGamesList is the tile side of JH-6799WY: the press
// on the N64 tile must land on the N64 games, with a toast that says why the
// script itself is not started, and it must say plainly that there are no
// games — never start default.sh with no game.
func TestEmuTileRedirectsToTheGamesList(t *testing.T) {
	prevPlatform := platform
	platform = &trimuiLinuxPlatform{} // the tile's redirect is the handheld's rule
	t.Cleanup(func() { platform = prevPlatform })

	card := newEmuTileCard(t)
	e := emuEntry{Name: "N64", Folder: card.emu, Launch: card.stub, Status: emuAvailable}

	// Precondition: this is the tile the failure came from, so launchEmulatorEntry
	// takes the redirect branch for it, and not for a standalone loader entry.
	if !emuTileOpensGames(card.stub) {
		t.Fatal("the N64 tile would start default.sh with no game")
	}
	standalone := filepath.Join(card.emu, "mupen64plus_standalone.sh")
	emuTileWrite(t, standalone, "#!/bin/sh\nexec ./mupen64plus \"$@\"\n")
	if emuTileOpensGames(standalone) {
		t.Fatal("a standalone loader entry would be redirected to the games list")
	}

	if got := emuSystemGamesTarget(e, card.stub); got != "Nintendo 64" {
		t.Fatalf("the N64 tile opens %q, want the N64 games", got)
	}

	// The reason the tile shows when the console's games are there.
	if got, want := emuSystemGamesToast("Nintendo 64"), "Nintendo 64 games · the launch script starts RetroArch with the game you pick"; got != want {
		t.Fatalf("toast = %q, want %q", got, want)
	}

	// And what the library says when they are not, with the folder to fill.
	prevRoot := deviceRomsRoot
	deviceRomsRoot = filepath.ToSlash(filepath.Join(card.root, "Roms"))
	t.Cleanup(func() { deviceRomsRoot = prevRoot })
	got := emuSystemGamesNoGames(e, card.stub, "Nintendo 64")
	want := "No Nintendo 64 games yet — default.sh starts RetroArch with a game: put N64 games in " +
		filepath.ToSlash(filepath.Join(card.root, "Roms", "N64")) + ", then press Y to rescan"
	if got != want {
		t.Fatalf("no-games message = %q\nwant %q", got, want)
	}
	if !strings.Contains(got, "default.sh") {
		t.Error("the no-games message does not say which script needs the game")
	}

	// The library picks the console from its own list. With a game it opens on
	// it; with an empty console it does not, which is the branch that shows the
	// message above instead of a blank list.
	prevLib, prevRecents := gameLib.lib, gameLib.recents
	prevScanning, prevQuery := gameLib.scanning, gameLib.query
	t.Cleanup(func() {
		gameLib.lib, gameLib.recents = prevLib, prevRecents
		gameLib.scanning, gameLib.query = prevScanning, prevQuery
		invalidateGameLibrarySystemsCache()
	})
	gameLib.recents, gameLib.query, gameLib.scanning = nil, "", false
	game := libraryGame{Path: card.rom, System: "Nintendo 64", Title: "The Legend of Zelda"}
	gameLib.lib = gameLibraryReport{Total: 1, Systems: []librarySystem{{Name: "Nintendo 64", Games: []libraryGame{game}}}}
	invalidateGameLibrarySystemsCache()
	if !gameLibrarySelectSystem("Nintendo 64") {
		t.Fatal("the library did not open on the N64 games it lists")
	}
	gameLib.lib = gameLibraryReport{Total: 0, Systems: []librarySystem{{Name: "Nintendo 64"}}}
	invalidateGameLibrarySystemsCache()
	if gameLibrarySelectSystem("Nintendo 64") {
		t.Fatal("the library opened on an N64 console with no games: the empty message would be lost")
	}
}

// TestN64CrossMixLaunchArgv is the Games-list side of JH-6799WY: the exact argv
// JukaHub starts carries the ROM path, spaces included, as one argument to the
// CrossMix stub, and the scene does the same for a standalone loader entry.
func TestN64CrossMixLaunchArgv(t *testing.T) {
	prevPlatform := platform
	platform = &trimuiLinuxPlatform{} // the handheld's argument rules
	t.Cleanup(func() { platform = prevPlatform })

	card := newEmuTileCard(t)
	game := libraryGame{System: "Nintendo 64", Path: card.rom, Title: "The Legend of Zelda"}
	if !strings.Contains(card.rom, " ") {
		t.Fatalf("the fixture path has no spaces: %q", card.rom)
	}
	// On a host with POSIX paths the start rewrites the game into MainUI's form,
	// the emulator folder joined with ../../Roms/…, which is what a CrossMix
	// launcher reads its folders from. A Windows drive letter is not a POSIX
	// absolute path (firmwareROMArg is the handheld's rule), so there the path
	// arrives as it is. Either way it is one argument and it has the spaces.
	wantROM := card.rom
	if path.IsAbs(filepath.ToSlash(card.stub)) {
		// Not filepath.Join, which would clean the ".." away.
		wantROM = filepath.ToSlash(card.emu) + "/../../Roms/N64/" + emuTileROMName
	}
	if !strings.Contains(wantROM, " ") {
		t.Fatalf("the expected argument has no spaces: %q", wantROM)
	}

	t.Run("CrossMix stub", func(t *testing.T) {
		// The launch call's own resolution first: the core the loader's script
		// names is on the card, so the stub stays the launcher.
		launcher := launchCoreFallback(game, card.stub)
		if launcher != card.stub {
			t.Fatalf("launchCoreFallback swapped the stub for %q", launcher)
		}
		name, args := gameLaunchArgv(launcher, card.rom, game, nil)
		if !slices.Equal(args, []string{card.stub, wantROM}) {
			t.Fatalf("args = %q\nwant [%q %q]", args, card.stub, wantROM)
		}
		// The ROM is one argv element, not a joined command line.
		if strings.Contains(args[1], " ") == false || args[1] != wantROM {
			t.Fatalf("the ROM argument is not the whole path: %q", args[1])
		}
		cmd, err := gameLaunchExec(launcher, name, args)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cmd.Args[1:], []string{card.stub, wantROM}) {
			t.Fatalf("exec argv = %q", cmd.Args)
		}
		if cmd.Args[0] != name {
			t.Fatalf("exec argv[0] = %q, the program is %q", cmd.Args[0], name)
		}
		if _, err := os.Stat("/bin/ash"); err == nil {
			// The stub's "#!/bin/ash" line, the interpreter the report shows.
			if name != "/bin/ash" {
				t.Fatalf("the stub runs under %q, want /bin/ash", name)
			}
		} else if name != "sh" && name != "/bin/ash" {
			t.Fatalf("the stub runs under %q", name)
		}
		// The loader would run the script that takes the game: the same path.
		if resolved, want, stub := firmwareLoaderResolve(card.stub, card.rom); !stub || resolved != card.script || want != "mupen64plus.sh" {
			t.Fatalf("the loader resolves to %q (%q), stub=%v", resolved, want, stub)
		}
	})

	t.Run("standalone loader entry", func(t *testing.T) {
		// A console whose own launcher is a standalone: its games still start
		// it directly, with the ROM as one argument.
		standalone := filepath.Join(card.emu, "mupen64plus_standalone.sh")
		emuTileWrite(t, standalone, "#!/bin/sh\nexec ./mupen64plus \"$@\"\n")
		if emuTileStartsRetroArch(standalone) {
			t.Fatal("the standalone entry is read as RetroArch: its games would not start it")
		}
		name, args := gameLaunchArgv(standalone, card.rom, game, nil)
		if !slices.Equal(args, []string{standalone, wantROM}) {
			t.Fatalf("args = %q\nwant [%q %q]", args, standalone, wantROM)
		}
		cmd, err := gameLaunchExec(standalone, name, args)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cmd.Args[1:], []string{standalone, wantROM}) {
			t.Fatalf("exec argv = %q", cmd.Args)
		}
	})
}
