package main

// pocketnative_kit_test.go — the Pocket Native card's picks and words
// (pocketnative_kit.go): which release file is the kit, what the card already
// holds, which 3DS files are listed, and the text a player reads.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPocketNativeKitFilePicksAPCKit(t *testing.T) {
	rel := githubRelease{
		TagName: "v0.6.5",
		Assets: []githubAsset{
			{Name: "SHA256SUMS.txt"},
			{Name: "pocket-native.apk"},
			{Name: "pocket-native-kit.exe"},
			{Name: "Pocket_Native_Kit-0.6.5-x86_64.AppImage"},
		},
	}
	asset, note, ok := pocketNativeKitFile(rel)
	if !ok {
		t.Fatal("no kit picked out of a release that has both")
	}
	if asset.Name != "Pocket_Native_Kit-0.6.5-x86_64.AppImage" {
		t.Fatalf("picked %q, want the Linux AppImage first", asset.Name)
	}
	if !strings.Contains(note, "Linux kit") {
		t.Fatalf("note does not say which kit: %q", note)
	}

	// A release with only the Windows kit still yields a kit.
	asset, _, ok = pocketNativeKitFile(githubRelease{Assets: []githubAsset{{Name: "pocket-native-kit.exe"}}})
	if !ok || asset.Name != "pocket-native-kit.exe" {
		t.Fatalf("Windows-only release: %v %q", ok, asset.Name)
	}

	// The Android app and the source archives are not a kit a PC runs.
	if _, _, ok := pocketNativeKitFile(githubRelease{Assets: []githubAsset{
		{Name: "pocket-native.apk"}, {Name: "Source code (zip)"}, {Name: "SHA256SUMS.txt"},
	}}); ok {
		t.Fatal("the Android app was taken for the PC kit")
	}
}

func TestPocketNativeKitOnCardFindsTheDownloadedKit(t *testing.T) {
	dir := t.TempDir()
	if got := pocketNativeKitOnCard(dir); got != "" {
		t.Fatalf("an empty folder holds a kit: %q", got)
	}
	kit := filepath.Join(dir, "Pocket_Native_Kit-0.6.5-x86_64.AppImage")
	if err := os.WriteFile(kit, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := pocketNativeKitOnCard(dir); got != kit {
		t.Fatalf("kit = %q, want %q", got, kit)
	}
	if got := pocketNativeKitOnCard(""); got != "" {
		t.Fatalf("no folder answered with a kit: %q", got)
	}
}

func TestPocketNativeRomsLists3DSFilesOnly(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "Sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alpha.3ds", "Beta.CCI", "notes.txt", ".hidden.3ds"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sub, "Gamma.cxi"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	roms := pocketNativeRoms([]string{filepath.Join(dir, "missing"), dir})
	var names []string
	for _, rom := range roms {
		names = append(names, filepath.Base(rom))
	}
	if got, want := strings.Join(names, ","), "Alpha.3ds,Beta.CCI,Gamma.cxi"; got != want {
		t.Fatalf("roms = %q, want %q", got, want)
	}
}

func TestPocketNativeSheetSaysTheBuildIsOnThePC(t *testing.T) {
	empty := pocketNativeSheetText("", nil, 0)
	for _, want := range []string{
		"Not on the card yet",
		"this handheld cannot run it",
		"Converting a game",
		"Build a game",
		"None found in Roms/3DS",
	} {
		if !strings.Contains(empty, want) {
			t.Fatalf("the card without a kit does not say %q:\n%s", want, empty)
		}
	}

	kit := "/mnt/SDCARD/Apps/JukaHub/data/pocket-native-kit/Pocket_Native_Kit-0.6.5-x86_64.AppImage"
	text := pocketNativeSheetText(kit, []string{"/mnt/SDCARD/Roms/3DS/Alpha.3ds"}, 2)
	for _, want := range []string{kit, "Alpha.3ds", "Roms/Ports", "2 Pocket Native games are"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the card does not say %q:\n%s", want, text)
		}
	}
}

func TestPocketNativeSheetCapsTheFileList(t *testing.T) {
	var roms []string
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		roms = append(roms, "/mnt/SDCARD/Roms/3DS/"+name+".3ds")
	}
	text := pocketNativeSheetText("", roms, 0)
	if !strings.Contains(text, "8 files") {
		t.Fatalf("the count of files is not stated:\n%s", text)
	}
	if !strings.Contains(text, "…and 2 more") {
		t.Fatalf("the list was not capped with what is left:\n%s", text)
	}
	if strings.Contains(text, "h.3ds") {
		t.Fatalf("the list went past its cap:\n%s", text)
	}
}

// The tile's hints are drawn every frame, and each used to walk every Ports
// root on the card (pocketnative.go). One read answers a second of frames, and
// a page opened asks for a fresh one.
func TestPocketNativeHintsDoNotReadTheCardEveryFrame(t *testing.T) {
	pocketNativeGameCountInvalidate()
	before := pocketNativeCardReads()
	tile := emuEntry{Name: pocketNativeTileName}
	for i := 0; i < 60; i++ {
		pocketNativeHintA(tile)
		pocketNativeHintX(tile)
	}
	if got := pocketNativeCardReads() - before; got != 1 {
		t.Fatalf("the card was read %d times for 60 frames of the tile's hints, want 1", got)
	}
	pocketNativeGameCountInvalidate()
	_ = pocketNativeGameCount()
	if got := pocketNativeCardReads() - before; got != 2 {
		t.Fatalf("after a refresh the card was read %d times, want 2", got)
	}
}

func TestPocketNativeEntryNamesItself(t *testing.T) {
	e := pocketNativeEntry()
	if e.Name != pocketNativeTileName {
		t.Fatalf("name = %q", e.Name)
	}
	if e.Detail == "" {
		t.Fatal("the tile has nothing to say")
	}
	if !pocketNativeTile(e) {
		t.Fatal("the tile is not recognised as itself")
	}
	if pocketNativeHintA(e) == "" || pocketNativeHintX(e) == "" {
		t.Fatalf("hints = %q / %q", pocketNativeHintA(e), pocketNativeHintX(e))
	}
}
