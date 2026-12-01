package main

// iconpacks_test.go — console icon packs as a card really carries them: a
// stock TrimUI set (nco-design's TSPS-emu-set-flat) is a flat folder of
// ic-<emu>.png next to bg-<emu>.png background sheets, and the firmware's own
// Emus/_theme is where such a set is installed. A picture may stand in for a
// console glyph, or for the cartridge glyph the homebrew engines draw.

import (
	"os"
	"path/filepath"
	"testing"
)

// iconPackStockSet is TSPS-emu-set-flat's own file list, ic- and bg- pairs.
var iconPackStockSet = []string{
	"ic-atari2600.png", "ic-atari7800.png", "ic-cps1.png", "ic-cps2.png",
	"ic-dc.png", "ic-easyrpg.png", "ic-fbneo.png", "ic-fc.png", "ic-gb.png",
	"ic-gba.png", "ic-gbc.png", "ic-gg.png", "ic-gw.png", "ic-lynx.png",
	"ic-mame.png", "ic-md.png", "ic-ms.png", "ic-n64.png", "ic-nds.png",
	"ic-neogeo.png", "ic-ngp.png", "ic-pce.png", "ic-pgm.png", "ic-pico8.png",
	"ic-ppsspp.png", "ic-ps.png", "ic-saturn.png", "ic-sfc.png", "ic-wsc.png",
	"bg-arcade.png", "bg-gw.png", "bg-md.png", "bg-pico8.png", "bg-wsc.png",
	"preview.png",
}

// A stock set maps console by console, reads a background sheet as no icon at
// all, and leaves the hardware JukaHub has no glyph for alone instead of
// borrowing a neighbour's tile.
func TestIconPackReadStockFlatSet(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "TSPS-emu-set-flat")
	for _, name := range iconPackStockSet {
		lookTestPNG(t, filepath.Join(dir, name), 2, 2)
	}
	info, files := iconPackRead(dir, "TSPS-emu-set-flat")
	for _, want := range []struct{ glyph, file string }{
		{"emu-nes", "ic-fc.png"},
		{"emu-snes", "ic-sfc.png"},
		{"emu-genesis", "ic-md.png"},
		{"emu-gb", "ic-gb.png"},
		{"emu-gbc", "ic-gbc.png"},
		{"emu-gba", "ic-gba.png"},
		{"emu-gg", "ic-gg.png"},
		{"emu-sms", "ic-ms.png"},
		{"emu-n64", "ic-n64.png"},
		{"emu-nds", "ic-nds.png"},
		{"emu-ps1", "ic-ps.png"},
		{"emu-psp", "ic-ppsspp.png"},
		{"emu-saturn", "ic-saturn.png"},
		{"emu-dc", "ic-dc.png"},
		{"emu-pce", "ic-pce.png"},
		{"emu-neogeo", "ic-neogeo.png"},
		{"emu-atari", "ic-atari2600.png"}, // not ic-atari7800 or ic-lynx
		{"emu-arcade", "ic-fbneo.png"},    // not ic-mame, ic-pgm or ic-cps1
		{"rom", "ic-pico8.png"},           // the cartridge glyph PICO-8 draws
	} {
		if got := filepath.Base(files[want.glyph]); got != want.file {
			t.Errorf("%s: got %q, want %q", want.glyph, got, want.file)
		}
	}
	if info.Count != 19 || info.Count != len(files) {
		t.Fatalf("count %d, files %d; want 19", info.Count, len(files))
	}
	for glyph, path := range files {
		switch base := filepath.Base(path); base {
		case "ic-gw.png", "ic-wsc.png", "bg-arcade.png", "bg-gw.png", "bg-md.png",
			"bg-pico8.png", "bg-wsc.png", "preview.png":
			t.Errorf("%s took %s", glyph, base)
		}
	}
}

// The firmware's theme folder is a pack without being copied into Icons/: it is
// listed, it resolves to its own folder, and a folder of the same name inside
// Icons/ wins.
func TestIconPackScanFindsEmusTheme(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Icons")
	theme := filepath.Join(t.TempDir(), "Emus", "_theme")
	lookTestPNG(t, filepath.Join(theme, "ic-gba.png"), 2, 2)
	lookTestPNG(t, filepath.Join(theme, "bg-gba.png"), 2, 2)
	oldRoot, oldTheme := iconPackRootOverride, iconPackThemeRootOverride
	iconPackRootOverride, iconPackThemeRootOverride = root, theme
	t.Cleanup(func() { iconPackRootOverride, iconPackThemeRootOverride = oldRoot, oldTheme })

	if got := iconPackFolderDir(iconPackThemeFolder); got != theme {
		t.Fatalf("theme pack folder: %q, want %q", got, theme)
	}
	packs := iconPackScan(root) // Icons/ need not exist for the theme to show
	if len(packs) != 1 || packs[0].Folder != iconPackThemeFolder || packs[0].Name != iconPackThemeName {
		t.Fatalf("packs %+v", packs)
	}
	if packs[0].Count != 1 {
		t.Fatalf("count %d: a background sheet is not an icon", packs[0].Count)
	}

	if err := os.MkdirAll(filepath.Join(root, iconPackThemeFolder), 0o755); err != nil {
		t.Fatal(err)
	}
	lookTestPNG(t, filepath.Join(root, iconPackThemeFolder, "ic-snes.png"), 2, 2)
	packs = iconPackScan(root)
	if len(packs) != 1 || packs[0].Folder != iconPackThemeFolder || packs[0].Count != 1 {
		t.Fatalf("the Icons copy must win and be listed once: %+v", packs)
	}
	if got := iconPackFolderDir(iconPackThemeFolder); got != theme {
		t.Fatalf("a stored _theme still resolves to the firmware folder: %q", got)
	}
}

// A pack's picture replaces system glyphs and the cartridge glyph, never the
// generic fallback or RetroArch's own glyph.
func TestIconPackTakesGlyph(t *testing.T) {
	for _, glyph := range []string{"emu-gba", "emu-psp", "rom"} {
		if !iconPackTakesGlyph(glyph) {
			t.Errorf("%s should take a pack picture", glyph)
		}
	}
	for _, glyph := range []string{"", "emu-generic", "emu-retroarch", "youtube", "home"} {
		if iconPackTakesGlyph(glyph) {
			t.Errorf("%s should keep its vector glyph", glyph)
		}
	}
	if !iconPackBackdrop("bg-gba") || iconPackBackdrop("gba") || iconPackBackdrop("ic-gba") {
		t.Error("only a bg- file is a backdrop")
	}
}
