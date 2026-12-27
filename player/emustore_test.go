package main

import (
	"strings"
	"testing"
)

func TestEmuStoreCatalogGroupsAndDedupes(t *testing.T) {
	entries := []emuEntry{
		// A bare core row and the console tile that installs the same core:
		// the console tile must win, with both install states merged.
		{Name: "mgba", Core: "mgba", Status: emuMissing},
		{Name: "Game Boy Advance", Core: "mgba", Status: emuMissing, Detail: "Games in Roms/GBA — no emulator yet"},
		// An installed core stays in the store as Installed.
		{Name: "snes9x", Core: "snes9x", Status: emuAvailable, CorePath: "snes9x_libretro.so"},
		// Pinned tools, unsupported tiles and tool-only rows never become offers.
		{Name: emuStoreEntryName, Pinned: true, Status: emuAvailable},
		{Name: "PlayStation 3", Status: emuUnsupported, Core: "rpcs3", Note: "not here"},
		{Name: "Recovery", Status: emuAvailable},
	}
	offers := emuStoreCatalog(entries)
	if len(offers) != 2 {
		t.Fatalf("got %d offers, want 2: %+v", len(offers), offers)
	}
	byKey := map[string]emuStoreOffer{}
	for _, o := range offers {
		byKey[o.Key] = o
	}
	gba, ok := byKey["core:mgba"]
	if !ok {
		t.Fatalf("no mgba offer: %+v", offers)
	}
	if gba.Name != "Game Boy Advance" {
		t.Errorf("console tile did not win over the bare core row: name %q", gba.Name)
	}
	if gba.Platform != "Game Boy Advance" {
		t.Errorf("platform = %q, want Game Boy Advance", gba.Platform)
	}
	if gba.Installed {
		t.Errorf("mgba should be missing: %+v", gba)
	}
	if !strings.Contains(gba.Subtitle, "mGBA") && !strings.Contains(gba.Subtitle, "RetroArch") {
		t.Errorf("subtitle does not name the core: %q", gba.Subtitle)
	}
	snes, ok := byKey["core:snes9x"]
	if !ok {
		t.Fatalf("no snes9x offer: %+v", offers)
	}
	if !snes.Installed || snes.Name != "Snes9x" {
		t.Errorf("installed core not marked: %+v", snes)
	}
}

func TestEmuStoreFilterPlatformAndQuery(t *testing.T) {
	offers := []emuStoreOffer{
		{Key: "core:mgba", Name: "Game Boy Advance", Platform: "Game Boy Advance", Core: "mgba", Subtitle: "mGBA core · RetroArch", Source: "libretro buildbot"},
		{Key: "core:snes9x", Name: "Snes9x", Platform: "SNES", Core: "snes9x", Subtitle: "SNES · RetroArch core", Source: "libretro buildbot"},
		{Key: "core:mupen64plus_next", Name: "Mupen64Plus-Next", Platform: "Nintendo 64", Core: "mupen64plus_next", Subtitle: "Nintendo 64 · RetroArch core", Source: "libretro buildbot"},
	}
	if got := emuStoreFilter(offers, "", ""); len(got) != 3 {
		t.Fatalf("empty filter got %d, want 3", len(got))
	}
	if got := emuStoreFilter(offers, "SNES", ""); len(got) != 1 || got[0].Key != "core:snes9x" {
		t.Fatalf("platform filter: %+v", got)
	}
	if got := emuStoreFilter(offers, "", "gba"); len(got) != 1 || got[0].Key != "core:mgba" {
		t.Fatalf("gba search: %+v", got)
	}
	if got := emuStoreFilter(offers, "", "nintendo 64"); len(got) != 1 || got[0].Key != "core:mupen64plus_next" {
		t.Fatalf("nintendo 64 search: %+v", got)
	}
	if got := emuStoreFilter(offers, "", "retroarch"); len(got) != 3 {
		t.Fatalf("source search got %d, want 3", len(got))
	}
	if got := emuStoreFilter(offers, "", "dreamcast"); len(got) != 0 {
		t.Fatalf("unknown search gave %+v", got)
	}
}

func TestEmuStorePlatformsOrder(t *testing.T) {
	offers := []emuStoreOffer{
		{Platform: "SNES"},
		{Platform: "Windows emulators"},
		{Platform: "Game Boy Advance"},
		{Platform: "SNES"},
		{Platform: "Other cores"},
	}
	got := emuStorePlatforms(offers)
	want := []string{"SNES", "Windows emulators", "Game Boy Advance", "Other cores"}
	if len(got) != len(want) {
		t.Fatalf("platforms = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("platforms = %v, want %v", got, want)
		}
	}
}

func TestEmuStoreOfferPillAndInstallRules(t *testing.T) {
	o := emuStoreOffer{Name: "Snes9x", Entry: emuEntry{Name: "Snes9x"}, Installable: true}
	if pill, _ := emuStoreOfferPill(o, ""); pill != "Install" {
		t.Errorf("missing pill = %q", pill)
	}
	if !emuStoreCanInstall(o) {
		t.Errorf("missing offer should be installable")
	}
	o.Installed = true
	if pill, _ := emuStoreOfferPill(o, ""); pill != "Installed" {
		t.Errorf("installed pill = %q", pill)
	}
	if emuStoreCanInstall(o) {
		t.Errorf("installed current offer should not offer another install")
	}
	o.Update = true
	if pill, _ := emuStoreOfferPill(o, ""); pill != "Update" {
		t.Errorf("update pill = %q", pill)
	}
	if !emuStoreCanInstall(o) {
		t.Errorf("update should be installable")
	}
	if pill, _ := emuStoreOfferPill(o, "Snes9x"); pill != "Installing…" {
		t.Errorf("installing pill = %q", pill)
	}
	unavailable := emuStoreOffer{Name: "X", Installable: false}
	if emuStoreCanInstall(unavailable) {
		t.Errorf("non-installable offer accepted")
	}
}
