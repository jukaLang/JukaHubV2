package main

// pocketnative_engine_test.go covers the headless handheld build
// (pocketnative_engine.go): the recompiler command and its environment, the
// progress lines, and the app's ROM folder setting.

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// pocketNativeEngineTestRoot writes a fake 0.7.5 Pocket Native install with the
// recompiler, its llvm helper and the engine's launcher pieces.
func pocketNativeEngineTestRoot(t *testing.T) (card, root string) {
	t.Helper()
	card = t.TempDir()
	root = filepath.Join(card, pocketNativeAppName)
	tools := filepath.Join(root, pocketNativeEngineFolder, "tools")
	if err := os.MkdirAll(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(tools, pocketNativeRecompilerName),
		filepath.Join(tools, "llvm"),
		filepath.Join(root, pocketNativeEngineFolder, "run"),
		filepath.Join(root, pocketNativeEngineFolder, "pocket-native"),
	} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return card, root
}

func TestPocketNativeEngineRootFound(t *testing.T) {
	card, root := pocketNativeEngineTestRoot(t)
	roots := []string{filepath.Join(card, "Roms", "Ports"), card}
	if got := pocketNativeEngineRootIn(roots); got != root {
		t.Fatalf("engine root = %q, want %q", got, root)
	}
	if err := pocketNativeEngineBuildReady(root); err != nil {
		t.Fatalf("ready = %v, want nil", err)
	}
	// Without the recompiler the engine cannot build here.
	if err := os.Remove(filepath.Join(root, pocketNativeEngineFolder, "tools", pocketNativeRecompilerName)); err != nil {
		t.Fatal(err)
	}
	if got := pocketNativeEngineRootIn(roots); got != "" {
		t.Fatalf("engine root without recompiler = %q, want none", got)
	}
	if err := pocketNativeEngineBuildReady(root); err == nil || !strings.Contains(err.Error(), pocketNativeRecompilerName) {
		t.Fatalf("ready without recompiler = %v, want it naming %s", err, pocketNativeRecompilerName)
	}
}

func TestPocketNativeEngineCommand(t *testing.T) {
	_, root := pocketNativeEngineTestRoot(t)
	rom := filepath.Join(filepath.Dir(root), "Roms", "3DS", "Pokémon Omega Ruby.3ds")
	tools := filepath.Join(root, pocketNativeEngineFolder, "tools")
	cmd := pocketNativeEngineCommand(root, rom)
	if cmd.Path != filepath.Join(tools, pocketNativeRecompilerName) {
		t.Fatalf("command = %q, want the engine's 3dsrecomp", cmd.Path)
	}
	if cmd.Dir != tools {
		t.Fatalf("command dir = %q, want the tools folder %q", cmd.Dir, tools)
	}
	wantArgs := []string{filepath.Join(tools, pocketNativeRecompilerName), "add", root, rom}
	if len(cmd.Args) != len(wantArgs) {
		t.Fatalf("args = %v, want %v", cmd.Args, wantArgs)
	}
	for i, want := range wantArgs {
		if cmd.Args[i] != want {
			t.Fatalf("args[%d] = %q, want %q", i, cmd.Args[i], want)
		}
	}
	env := map[string]string{}
	for _, kv := range cmd.Env {
		key, value, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if _, twice := env[key]; twice && strings.HasPrefix(key, "RECOMP_") || twice && (key == "CC" || key == "POCKET_NATIVE_TITLES") {
			t.Fatalf("%s appears twice in the environment", key)
		}
		env[key] = value
	}
	want := map[string]string{
		"RECOMP_DIRECT": "1",
		"CC":            filepath.Join(tools, "llvm"),
		"RECOMP_LD":     filepath.Join(tools, "llvm"),
		"RECOMP_TARGET": "aarch64-linux-gnu",
		"RECOMP_A64":    "1",
		"RECOMP_CFLAGS": "-DRECOMP_FASTMEM -ffreestanding -nostdlibinc -isystem include",
	}
	for key, value := range want {
		if env[key] != value {
			t.Fatalf("%s = %q, want %q", key, env[key], value)
		}
	}
	if env["RECOMP_FAR"] != "0" && env["RECOMP_FAR"] != "1" {
		t.Fatalf("RECOMP_FAR = %q, want 0 or 1", env["RECOMP_FAR"])
	}
}

func TestPocketNativeEngineProgressText(t *testing.T) {
	cases := map[string]string{
		"compiled 12 of 300":          "Compiling 12 of 300",
		"shaders 3 of 10":             "Building shaders 3 of 10",
		"copied 1 of 2":               "Copying 1 of 2",
		"== recompiling the game's C": "Recompiling",
		"== linking":                  "Linking",
		"== finding the shaders":      "Finding shaders",
		"== copying the game in":      "Copying the ROM",
		"== decrypting":               "Decrypting",
		"== decompressing":            "Unpacking",
		"compiled not a count":        "",
		"== done":                     "",
		"":                            "",
	}
	for line, want := range cases {
		if got := pocketNativeEngineProgressText(line); got != want {
			t.Fatalf("progress(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestPocketNativeEngineRomFolderSetting(t *testing.T) {
	// No file yet: the key goes in on its own.
	if got := pocketNativeSetRomFolderSetting("", "/mnt/SDCARD/Roms/3DS"); got != "rom_folder = \"/mnt/SDCARD/Roms/3DS\"" {
		t.Fatalf("empty settings = %q", got)
	}
	// An old top-level value is replaced, and a section stays after the key.
	old := "rom_folder = \"/mnt/SDCARD/Data/ports\"\nlanguage = \"en\"\n[screens]\nscale = 1\n"
	got := pocketNativeSetRomFolderSetting(old, "/mnt/SDCARD/Roms/3DS")
	if strings.Contains(got, "Data/ports") {
		t.Fatalf("settings still name the old folder: %q", got)
	}
	if !strings.Contains(got, "language = \"en\"") || strings.Index(got, "rom_folder = ") > strings.Index(got, "[screens]") {
		t.Fatalf("settings = %q, want rom_folder top level before [screens]", got)
	}
	// With sections but no rom_folder yet, the key goes before the first table.
	got = pocketNativeSetRomFolderSetting("[screens]\nscale = 1\n", "/mnt/SDCARD/Roms/3DS")
	if !strings.HasPrefix(got, "rom_folder = \"/mnt/SDCARD/Roms/3DS\"\n[screens]\n") {
		t.Fatalf("settings = %q, want rom_folder before the section table", got)
	}
	// Already set: the text does not change.
	if again := pocketNativeSetRomFolderSetting(got, "/mnt/SDCARD/Roms/3DS"); again != got {
		t.Fatalf("setting the same folder changed the text: %q", again)
	}
}

func TestPocketNativeEnsureRomFolderWritesAppSettings(t *testing.T) {
	_, root := pocketNativeEngineTestRoot(t)
	folder := "/mnt/SDCARD/Roms/3DS"
	if got := pocketNativeEnsureRomFolderIn(root, folder); got != folder {
		t.Fatalf("set folder = %q, want %q", got, folder)
	}
	path := filepath.Join(root, "config", "settings.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "rom_folder = \""+folder+"\"") {
		t.Fatalf("settings = %q, want rom_folder = %q", data, folder)
	}
	// An existing file with other settings keeps them.
	if err := os.WriteFile(path, []byte("language = \"en\"\n[screens]\nscale = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pocketNativeEnsureRomFolderIn(root, folder)
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "language = \"en\"") || !strings.Contains(text, "[screens]") ||
		!strings.Contains(text, "rom_folder = \""+folder+"\"") ||
		strings.Index(text, "rom_folder = ") > strings.Index(text, "[screens]") {
		t.Fatalf("settings after rewrite = %q, want the old keys kept and rom_folder top level before [screens]", data)
	}
}

// writePocketNativeEngineAt lays out the engine files under dir.
func writePocketNativeEngineAt(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, rel := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPocketNativeEngineRootFindsUnpackedCopy(t *testing.T) {
	card := t.TempDir()
	ports := filepath.Join(card, "Data", "ports")
	good := filepath.Join(ports, "Custom Pocket Engine") // another name
	writePocketNativeEngineAt(t, good,
		"engine/tools/3dsrecomp",
		"engine/tools/llvm",
		"engine/run",
		"engine/pocket-native",
	)
	// A half-installed copy at the usual name must not hide the working one.
	writePocketNativeEngineAt(t, filepath.Join(ports, pocketNativeAppName), "engine/tools/3dsrecomp")
	if got := pocketNativeEngineRootIn([]string{ports}); got != good {
		t.Fatalf("engine root = %q, want the working copy %q", got, good)
	}
	// Its launcher is found and its game rows list from that folder.
	game := filepath.Join(good, "Pokémon Omega Ruby.sh")
	if err := os.WriteFile(game, []byte(pocketNativeLauncherBody("000400000011E000")), 0o755); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(ports, pocketNativeAppName+".sh")
	if err := os.WriteFile(app, []byte(pocketNativeLauncherBody("manage")), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := pocketNativeAppLauncher([]string{ports}); got != app {
		t.Fatalf("app launcher = %q, want %q", got, app)
	}
	rows := pocketNativeLaunchers([]string{ports})
	if len(rows) != 1 || rows[0].Launch != game {
		t.Fatalf("rows = %+v, want the game in the differently named folder", rows)
	}
}

func TestPocketNativeEngineRequiresLLVM(t *testing.T) {
	card, root := pocketNativeEngineTestRoot(t)
	if err := os.Remove(filepath.Join(root, pocketNativeEngineFolder, "tools", "llvm")); err != nil {
		t.Fatal(err)
	}
	err := pocketNativeEngineBuildReady(root)
	if err == nil || !strings.Contains(err.Error(), "tools/llvm") {
		t.Fatalf("ready without llvm = %v, want it naming tools/llvm", err)
	}
	// The partial copy is still returned so the caller can fall back to the
	// app or name the missing file.
	if got := pocketNativeEngineRootIn([]string{card}); got != root {
		t.Fatalf("engine root = %q, want the partial copy %q", got, root)
	}
}

func TestPocketNativeBuildLauncherCreatedWhenBuildLeftNone(t *testing.T) {
	card, root := pocketNativeEngineTestRoot(t)
	rom := filepath.Join(card, "Roms", "3DS", "Some Game (USA).3ds")
	if err := os.MkdirAll(filepath.Dir(rom), 0o755); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 512)
	const id = "0004000000123400"
	binary.LittleEndian.PutUint64(data[264:], 0x0004000000123400)
	if err := os.WriteFile(rom, data, 0o644); err != nil {
		t.Fatal(err)
	}
	before := pocketNativeGameDirs(root)
	// The recompiler made games/<id>/title.so but no launcher script.
	if err := os.MkdirAll(filepath.Join(root, "games", id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "games", id, "title.so"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := pocketNativeEnsureBuildLauncher(root, rom, before)
	want := filepath.Join(root, "Some Game (USA).sh")
	if got != want {
		t.Fatalf("launcher = %q, want %q", got, want)
	}
	body, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != pocketNativeLauncherBody(id) {
		t.Fatalf("launcher body = %q, want %q", body, pocketNativeLauncherBody(id))
	}
	// JukaHub then finds it by the dump's title ID and starts it.
	if found := pocketNativeBuildForRomIn(rom, []string{filepath.Dir(root)}); found != want {
		t.Fatalf("build for rom = %q, want the launcher %q", found, want)
	}
	// Running it again does not make a second launcher.
	if again := pocketNativeEnsureBuildLauncher(root, rom, before); again != want {
		t.Fatalf("second ensure = %q, want %q", again, want)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range entries {
		if strings.EqualFold(filepath.Ext(e.Name()), ".sh") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("launcher files = %d, want one", count)
	}
}

func TestPocketNativeBuildLauncherNamesAndIDs(t *testing.T) {
	card, root := pocketNativeEngineTestRoot(t)
	rom := filepath.Join(card, "Roms", "3DS", "Dump copy.3ds")
	if err := os.MkdirAll(filepath.Dir(rom), 0o755); err != nil {
		t.Fatal(err)
	}
	const id = "0004000000ABCD00"
	data := make([]byte, 512)
	binary.LittleEndian.PutUint64(data[264:], 0x0004000000ABCD00)
	if err := os.WriteFile(rom, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "games", id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "titles", id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "titles", id, "profile.toml"), []byte("name = \"Pokémon: Test/Game\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := pocketNativeEnsureBuildLauncher(root, rom, map[string]bool{})
	want := filepath.Join(root, "Pokémon - TestGame.sh")
	if got != want {
		t.Fatalf("launcher = %q, want the profile-named %q", got, want)
	}
	// A launcher the build named after the title ID alone is found by name.
	card2, root2 := pocketNativeEngineTestRoot(t)
	rom2 := filepath.Join(card2, "Roms", "3DS", "Other.3ds")
	if err := os.MkdirAll(filepath.Dir(rom2), 0o755); err != nil {
		t.Fatal(err)
	}
	binary.LittleEndian.PutUint64(data[264:], 0x0004000000ABCD00)
	if err := os.WriteFile(rom2, data, 0o644); err != nil {
		t.Fatal(err)
	}
	idLauncher := filepath.Join(root2, id+".sh")
	if err := os.WriteFile(idLauncher, []byte("#!/bin/bash\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := pocketNativeEnsureBuildLauncher(root2, rom2, map[string]bool{}); got != idLauncher {
		t.Fatalf("launcher = %q, want the build's ID-named %q", got, idLauncher)
	}
}

func TestPocketNativeMakeExecutable(t *testing.T) {
	_, root := pocketNativeEngineTestRoot(t)
	tools := filepath.Join(root, pocketNativeEngineFolder, "tools")
	if err := os.Chmod(filepath.Join(tools, pocketNativeRecompilerName), 0o644); err != nil {
		t.Fatal(err)
	}
	pocketNativeMakeExecutable(root)
	info, err := os.Stat(filepath.Join(tools, pocketNativeRecompilerName))
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no run bits to set; the handheld's Linux file system does.
	if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		t.Fatalf("recompiler mode = %v, want it executable", info.Mode())
	}
}
