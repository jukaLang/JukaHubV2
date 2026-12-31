package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cardSweepTestWrite(t *testing.T, path string, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCardSweepScanAndDelete(t *testing.T) {
	tmp := t.TempDir()
	card := filepath.Join(tmp, "SD")
	app := filepath.Join(card, "Apps", "JukaHub")
	data := filepath.Join(app, "data")
	logs := filepath.Join(tmp, "logs")
	roots := cardSweepRoots{
		AppDir:     app,
		DataDir:    data,
		CardRoot:   card,
		LogDir:     logs,
		GameLogDir: filepath.Join(data, "gamediag"),
		PatchBase:  filepath.Join(data, "patch"),
	}

	// The things that must go.
	swap := filepath.Join(data, "jukahub.swap")
	swapPart := filepath.Join(data, "jukahub.swap.part")
	bak := filepath.Join(app, "jukauser.json.bak")
	backupDir := filepath.Join(data, "backups", "safety.jkbackup")
	patchBak := filepath.Join(data, "patch", "backups", "old.bin")
	errorsTxt := filepath.Join(logs, "errors.txt")
	crash := filepath.Join(logs, "crash-20261218-120000.txt")
	gameLog := filepath.Join(data, "gamediag", "retroarch.log")
	ds := filepath.Join(card, "Roms", ".DS_Store")
	apple := filepath.Join(card, "Roms", "GBA", "._game.gba")
	thumbs := filepath.Join(card, "Roms", "GBA", "Thumbs.db")
	macFolder := filepath.Join(card, ".Trashes")
	macZip := filepath.Join(card, "Roms", "__MACOSX")
	cache := filepath.Join(data, "music-cache")
	staged := filepath.Join(data, "patch", "staging", "app-v1")
	for _, p := range []string{swap, swapPart, bak, backupDir, patchBak, errorsTxt, crash, gameLog, ds, thumbs, staged} {
		cardSweepTestWrite(t, p, "x")
	}
	cardSweepTestWrite(t, filepath.Join(macFolder, "old"), "x")
	cardSweepTestWrite(t, filepath.Join(macZip, "x"), "x")
	cardSweepTestWrite(t, filepath.Join(cache, "song.m4a"), "x")
	// AppleDouble files carry the magic; other "._" files are left alone.
	cardSweepTestWrite(t, apple, "\x00\x05\x16\x07rest")
	notAppleDouble := filepath.Join(card, "Roms", "GBA", "._notes.txt")
	cardSweepTestWrite(t, notAppleDouble, "hello")

	// The things that must stay.
	game := filepath.Join(card, "Roms", "GBA", "game.gba")
	save := filepath.Join(card, "Saves", "GBA", "game.srm")
	appExe := filepath.Join(app, "JukaHub")
	userConfig := filepath.Join(app, "jukauser.json")
	svInfo := filepath.Join(card, "System Volume Information", "tracking.log")
	session := filepath.Join(logs, crashSessionPrefix+itoaInt(os.Getpid())+crashFileExt)
	for _, p := range []string{game, save, appExe, userConfig, svInfo, session} {
		cardSweepTestWrite(t, p, "keep")
	}

	groups := cardSweepScan(roots)
	byID := map[string]cardSweepGroup{}
	for _, g := range groups {
		byID[g.ID] = g
	}
	has := func(id, path string) bool {
		for _, p := range byID[id].Paths {
			if filepath.Clean(p) == filepath.Clean(path) {
				return true
			}
		}
		return false
	}
	want := []struct{ id, path string }{
		{cardSweepSwap, swap},
		{cardSweepSwap, swapPart},
		{cardSweepBackups, bak},
		{cardSweepBackups, backupDir},
		{cardSweepBackups, patchBak},
		{cardSweepLogs, errorsTxt},
		{cardSweepLogs, crash},
		{cardSweepLogs, gameLog},
		{cardSweepJunk, ds},
		{cardSweepJunk, apple},
		{cardSweepJunk, thumbs},
		{cardSweepJunk, macFolder},
		{cardSweepJunk, macZip},
		{cardSweepCaches, cache},
		{cardSweepUpdates, staged},
	}
	for _, w := range want {
		if !has(w.id, w.path) {
			t.Errorf("group %s did not find %s; paths=%v", w.id, w.path, byID[w.id].Paths)
		}
	}
	for _, g := range groups {
		for _, p := range g.Paths {
			for _, keep := range []string{game, save, appExe, userConfig, svInfo, session, notAppleDouble} {
				if filepath.Clean(p) == filepath.Clean(keep) {
					t.Errorf("group %s must not include %s", g.ID, keep)
				}
			}
		}
		if g.Count == 0 && g.Bytes != 0 {
			t.Errorf("group %s has bytes without files", g.ID)
		}
	}

	// Default is everything on: deleting with a map of all found groups
	// removes the listed files and leaves the kept ones.
	on := map[string]bool{}
	for _, g := range groups {
		if len(g.Paths) > 0 {
			on[g.ID] = true
		}
	}
	res := cardSweepDelete(groups, on, roots)
	if res.Failed != 0 {
		t.Fatalf("delete failed %d times: %s", res.Failed, res.FirstError)
	}
	if res.Removed == 0 || res.Freed <= 0 {
		t.Fatalf("delete removed %d, freed %d", res.Removed, res.Freed)
	}
	for _, p := range []string{swap, swapPart, bak, backupDir, patchBak, errorsTxt, crash, gameLog, ds, apple, thumbs, macFolder, macZip, cache, staged} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s still exists after delete", p)
		}
	}
	for _, p := range []string{game, save, appExe, userConfig, svInfo, session, notAppleDouble} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s was removed: %v", p, err)
		}
	}

	// A second scan finds nothing in those groups.
	for _, g := range cardSweepScan(roots) {
		if len(g.Paths) > 0 {
			t.Errorf("group %s still finds %s", g.ID, strings.Join(g.Paths, ", "))
		}
	}
}

func TestCardSweepVersionsHelpersAndGuard(t *testing.T) {
	tmp := t.TempDir()
	card := filepath.Join(tmp, "SD")
	app := filepath.Join(card, "Apps", "JukaHub")
	data := filepath.Join(app, "data")
	roots := cardSweepRoots{AppDir: app, DataDir: data, CardRoot: card, PatchBase: filepath.Join(data, "patch")}

	// Old versions: the newest stays, the older ones go.
	vOld := filepath.Join(data, "patch", "versions", "v1")
	vNew := filepath.Join(data, "patch", "versions", "v2")
	cardSweepTestWrite(t, filepath.Join(vOld, "JukaHub"), "old")
	cardSweepTestWrite(t, filepath.Join(vNew, "JukaHub"), "new")
	oldTime := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(vOld, oldTime, oldTime)

	// Helper leftovers.
	bundle := filepath.Join(app, "required", ".ffmpeg-bundle.zip")
	unpack := filepath.Join(app, "required", ".tmp")
	cardSweepTestWrite(t, bundle, "part")
	cardSweepTestWrite(t, filepath.Join(unpack, "_MEI123", "x"), "x")
	helperExe := filepath.Join(app, "required", "ffmpeg")
	cardSweepTestWrite(t, helperExe, "bin")

	// Junk inside a cache folder must not be listed twice: the folder goes
	// whole under Caches only.
	cacheDir := filepath.Join(data, "music-cache")
	cardSweepTestWrite(t, filepath.Join(cacheDir, ".DS_Store"), "x")
	cardSweepTestWrite(t, filepath.Join(cacheDir, "song.m4a"), "x")

	// Exported logs folder at the card's top.
	devLogs := filepath.Join(card, "JukaHub-logs", "logs.zip")
	cardSweepTestWrite(t, devLogs, "zip")

	groups := cardSweepScan(roots)
	byID := map[string]cardSweepGroup{}
	for _, g := range groups {
		byID[g.ID] = g
	}
	has := func(id, p string) bool {
		for _, q := range byID[id].Paths {
			if filepath.Clean(q) == filepath.Clean(p) {
				return true
			}
		}
		return false
	}
	if has(cardSweepVersions, vNew) {
		t.Error("the newest kept version must stay")
	}
	if !has(cardSweepVersions, vOld) {
		t.Errorf("older version not listed: %v", byID[cardSweepVersions].Paths)
	}
	if !has(cardSweepHelpers, bundle) || !has(cardSweepHelpers, unpack) {
		t.Errorf("helper leftovers not listed: %v", byID[cardSweepHelpers].Paths)
	}
	if has(cardSweepHelpers, helperExe) {
		t.Error("the real helper tool must stay")
	}
	if has(cardSweepJunk, filepath.Join(cacheDir, ".DS_Store")) {
		t.Error("junk inside a cache folder was listed twice")
	}
	if !has(cardSweepCaches, cacheDir) {
		t.Errorf("cache folder not listed: %v", byID[cardSweepCaches].Paths)
	}
	if !has(cardSweepLogs, filepath.Dir(devLogs)) {
		t.Errorf("JukaHub-logs not listed: %v", byID[cardSweepLogs].Paths)
	}

	// The guard never allows a root folder itself.
	for _, root := range []string{app, data, card, roots.LogDir, roots.GameLogDir, roots.PatchBase} {
		if root != "" && cardSweepPathSafe(root, roots) {
			t.Errorf("guard allowed root %s", root)
		}
	}
	if !cardSweepPathSafe(bundle, roots) {
		t.Error("guard refused a normal path")
	}
}

func TestCardSweepKeepsActiveSwap(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	swap := filepath.Join(data, "jukahub.swap")
	cardSweepTestWrite(t, swap, "swap")
	prev := cardSweepActiveSwapsFn
	cardSweepActiveSwapsFn = func() map[string]bool { return map[string]bool{filepath.Clean(swap): true} }
	defer func() { cardSweepActiveSwapsFn = prev }()
	roots := cardSweepRoots{AppDir: tmp, DataDir: data}
	for _, g := range cardSweepScan(roots) {
		if g.ID != cardSweepSwap {
			continue
		}
		if len(g.Paths) != 0 {
			t.Fatalf("active swap file was listed for removal: %v", g.Paths)
		}
		if g.Note == "" {
			t.Fatal("active swap file has no note")
		}
	}
}
