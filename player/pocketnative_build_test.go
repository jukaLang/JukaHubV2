package main

// pocketnative_build_test.go covers the PC side of Pocket Native
// (pocketnative_build.go): which dumps need aes_keys.txt, where a build goes,
// the build scripts' command line, and a real run of a stub kit through the
// same exec path the production build uses.

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func pocketNativeTestNCSD(t *testing.T, path string, ncchFlags byte) {
	t.Helper()
	data := make([]byte, 0x200+0x200)
	copy(data[0x100:0x104], "NCSD")
	binary.LittleEndian.PutUint32(data[0x120:0x124], 1) // first partition at 0x200
	data[0x200+0x18F] = ncchFlags
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPocketNativeRomEncryptedMatchesTheKit(t *testing.T) {
	dir := t.TempDir()
	encrypted := filepath.Join(dir, "encrypted.3ds")
	decrypted := filepath.Join(dir, "decrypted.3ds")
	short := filepath.Join(dir, "short.3ds")
	pocketNativeTestNCSD(t, encrypted, 0x00)
	pocketNativeTestNCSD(t, decrypted, 0x04)
	if err := os.WriteFile(short, []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !pocketNativeRomEncrypted(encrypted) {
		t.Fatal("an image without the no-crypto flag was not seen as encrypted")
	}
	if pocketNativeRomEncrypted(decrypted) {
		t.Fatal("a decrypted image was seen as encrypted")
	}
	if pocketNativeRomEncrypted(short) {
		t.Fatal("a short file was seen as encrypted")
	}
}

func TestPocketNativeBuildNeedsKeys(t *testing.T) {
	dir := t.TempDir()
	encrypted := filepath.Join(dir, "encrypted.3ds")
	pocketNativeTestNCSD(t, encrypted, 0x00)
	decrypted := filepath.Join(dir, "decrypted.3ds")
	pocketNativeTestNCSD(t, decrypted, 0x04)
	write := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if !pocketNativeBuildNeedsKeys([]string{write("Game.cia")}) {
		t.Fatal("a .cia did not need keys (the kit's picker would open)")
	}
	if !pocketNativeBuildNeedsKeys([]string{write("Game.ZCIA")}) {
		t.Fatal("a .zcia did not need keys")
	}
	if !pocketNativeBuildNeedsKeys([]string{encrypted}) {
		t.Fatal("an encrypted .3ds did not need keys")
	}
	if pocketNativeBuildNeedsKeys([]string{decrypted, write("Game.cci"), write("Packed.zcci")}) {
		t.Fatal("a decrypted dump or .zcci was refused without keys")
	}
}

func TestPocketNativeKeysForFindsTheFileBesideTheDump(t *testing.T) {
	dir := t.TempDir()
	rom := filepath.Join(dir, "Game.3ds")
	if err := os.WriteFile(rom, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := pocketNativeKeysForIn([]string{rom}, nil); got != "" {
		t.Fatalf("found keys with none there: %q", got)
	}
	keys := filepath.Join(dir, "aes_keys.txt")
	if err := os.WriteFile(keys, []byte("slot0x3DKeyX=00\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := pocketNativeKeysForIn([]string{rom}, nil); got != keys {
		t.Fatalf("keys beside the dump = %q, want %q", got, keys)
	}
	other := filepath.Join(t.TempDir(), "Other.3ds")
	if got := pocketNativeKeysForIn([]string{other}, []string{dir}); got != keys {
		t.Fatalf("keys in an extra folder = %q, want %q", got, keys)
	}
}

func TestPocketNativeBuildOutUsesTheCardThatHoldsTheDump(t *testing.T) {
	card := t.TempDir()
	rom := filepath.Join(card, "Roms", "3DS", "Game (USA).3ds")
	if err := os.MkdirAll(filepath.Dir(rom), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rom, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(card, "Roms", "Ports")
	if got := pocketNativeBuildOutForIn(rom, []string{t.TempDir(), card}, "/local/builds"); got != want {
		t.Fatalf("output for a card dump = %q, want %q", got, want)
	}
	localRom := filepath.Join(t.TempDir(), "Roms", "3DS", "Local.3ds")
	if got := pocketNativeBuildOutForIn(localRom, []string{card}, "/local/builds"); got != "/local/builds" {
		t.Fatalf("output for a local dump = %q, want the local build folder", got)
	}
}

func pocketNativeArgsHave(args []string, want ...string) bool {
	for i := 0; i+len(want) <= len(args); i++ {
		ok := true
		for j := range want {
			if args[i+j] != want[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestPocketNativeBuildCommandLine(t *testing.T) {
	kit := filepath.Join("/kit", "pocket-native-kit-0.6.6")
	out := filepath.Join("/card", "Roms", "Ports")
	keys := filepath.Join("/card", "Roms", "3DS", "aes_keys.txt")
	rom := filepath.Join("/card", "Roms", "3DS", "Game (USA).3ds")

	win := pocketNativeBuildCommandFor("windows", context.Background(), kit, out, keys, true, []string{rom})
	for _, want := range [][]string{
		{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(kit, "scripts", "build.ps1")},
		{"-Out", out},
		{"-Keys", keys},
		{"-Precache"},
		{rom},
	} {
		if !pocketNativeArgsHave(win.Args, want...) {
			t.Fatalf("Windows args %v lack %v", win.Args, want)
		}
	}
	if win.Dir != kit {
		t.Fatalf("Windows build dir = %q, want %q", win.Dir, kit)
	}

	linux := pocketNativeBuildCommandFor("linux", context.Background(), kit, out, keys, false, []string{rom})
	for _, want := range [][]string{
		{filepath.Join(kit, "scripts", "build.sh")},
		{"--out", out},
		{"--keys", keys},
		{rom},
	} {
		if !pocketNativeArgsHave(linux.Args, want...) {
			t.Fatalf("Linux args %v lack %v", linux.Args, want)
		}
	}
	if pocketNativeArgsHave(linux.Args, "--precache") {
		t.Fatalf("Linux args %v have --precache though it was false", linux.Args)
	}
}

func TestPocketNativeKitBuildReadyRefusesEmptyAndIncompleteKit(t *testing.T) {
	if err := pocketNativeKitBuildReady(""); err == nil {
		t.Fatal("an empty kit folder was accepted")
	}
	if err := pocketNativeKitBuildReady(t.TempDir()); err == nil {
		t.Fatal("a folder with no build scripts was accepted")
	}
}

// TestPocketNativeRunBuildWithStubKit runs the same exec path a real build
// uses against a stub of the kit's build script and checks the output layout it
// leaves is discovered by the Ports route and matched to the dump by title ID.
func TestPocketNativeRunBuildWithStubKit(t *testing.T) {
	kit := t.TempDir()
	out := t.TempDir()
	rom := filepath.Join(t.TempDir(), "Test Game (USA).3ds")
	pocketNativeRomWithID(t, rom, 0x000400000011E000)
	keys := filepath.Join(t.TempDir(), "aes_keys.txt")
	if err := os.WriteFile(keys, []byte("slot0x3DKeyX=00\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "build.log")
	scripts := filepath.Join(kit, "scripts")
	if err := os.MkdirAll(scripts, 0o755); err != nil {
		t.Fatal(err)
	}

	var keyword string
	if runtime.GOOS == "windows" {
		stub := `param(
    [Parameter(Position = 0, ValueFromRemainingArguments = $true)][string[]]$Rom = @(),
    [string]$Keys = "",
    [string]$Out = "",
    [switch]$Precache
)
$dir = Join-Path $Out "Pocket Native"
New-Item -ItemType Directory -Force -Path (Join-Path $dir "pocket-native") | Out-Null
$sh = @(
    '#!/bin/bash'
    '# pocket-native/run.sh 000400000011E000'
    'exec ./pocket-native/pocket-native'
)
Set-Content -LiteralPath (Join-Path $dir "Test Game.sh") -Value $sh
$lines = @("roms=" + ($Rom -join "|"), "keys=" + $Keys, "precache=" + [string]$Precache)
Set-Content -LiteralPath (Join-Path $Out "args.txt") -Value $lines
exit 0
`
		if err := os.WriteFile(filepath.Join(scripts, "build.ps1"), []byte(stub), 0o644); err != nil {
			t.Fatal(err)
		}
		keyword = "precache=True"
	} else {
		stub := `#!/bin/bash
set -e
out=""; keys=""; precache=0; roms=()
while [ $# -gt 0 ]; do
    case "$1" in
        --out) out="$2"; shift 2 ;;
        --keys) keys="$2"; shift 2 ;;
        --precache) precache=1; shift ;;
        *) roms+=("$1"); shift ;;
    esac
done
dir="$out/Pocket Native"
mkdir -p "$dir/pocket-native"
printf '%s\n' '#!/bin/bash' '# pocket-native/run.sh 000400000011E000' 'exec ./pocket-native/pocket-native' > "$dir/Test Game.sh"
joined="$(IFS='|'; echo "${roms[*]}")"
printf 'roms=%s\nkeys=%s\nprecache=%s\n' "$joined" "$keys" "$precache" > "$out/args.txt"
`
		if err := os.WriteFile(filepath.Join(scripts, "build.sh"), []byte(stub), 0o755); err != nil {
			t.Fatal(err)
		}
		keyword = "precache=1"
	}

	if err := pocketNativeRunBuild(context.Background(), kit, out, keys, true, []string{rom}, logPath); err != nil {
		t.Fatalf("stub build failed: %v", err)
	}
	argsData, err := os.ReadFile(filepath.Join(out, "args.txt"))
	if err != nil {
		t.Fatal(err)
	}
	argsText := string(argsData)
	for _, want := range []string{"roms=" + rom, "keys=" + keys, keyword} {
		if !strings.Contains(argsText, want) {
			t.Fatalf("build script got:\n%s\nwant %q", argsText, want)
		}
	}
	if info, err := os.Stat(logPath); err != nil || info.Size() == 0 {
		t.Fatalf("build log = %v, %v; want a non-empty log", info, err)
	}

	rows := pocketNativeLaunchers([]string{out})
	if len(rows) != 1 || rows[0].Name != "Test Game" {
		t.Fatalf("built output listed %+v, want one Test Game row", rows)
	}
	if problem := pocketNativeLaunchProblem(rows[0].Launch); problem != "" {
		t.Fatalf("built game cannot start: %s", problem)
	}
	if got := pocketNativeBuildForRomIn(rom, []string{out}); got != rows[0].Launch {
		t.Fatalf("dump matched build %q, want %q", got, rows[0].Launch)
	}
}

func TestPocketNativeBuildErrorNamesTheKitOutput(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "build.log")
	body := "Pocket Native build\nkit: /kit\nout: /out\nrom: /rom/Game.3ds\n----\n== these did not build:\n   /rom/Game.3ds\n"
	if err := os.WriteFile(logPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := pocketNativeLogLastLine(logPath); got != "/rom/Game.3ds" {
		t.Fatalf("last log line = %q, want the failed file", got)
	}
}
