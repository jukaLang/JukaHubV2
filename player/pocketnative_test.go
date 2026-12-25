package main

// pocketnative_test.go covers the 3DS route on the card: Pocket Native's games
// sit one folder down from a Ports root, where the Ports panel's own scan does
// not look, and their launchers must be told apart from every other port's so a
// start skips PortMaster's files (pocketnative.go).

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pocketNativeTestCard writes a Ports root with a Pocket Native install: one
// game launcher, the program folder beside it, and an ordinary port.
func pocketNativeTestCard(t *testing.T) (root, game, plain string) {
	t.Helper()
	root = t.TempDir()
	dir := filepath.Join(root, pocketNativeAppName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	game = filepath.Join(dir, "Pokémon Omega Ruby.sh")
	body := "#!/bin/sh\ncd \"$(dirname \"$0\")/pocket-native\" || exit 1\nexec ./pocket-native run\n"
	if err := os.WriteFile(game, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	// The build's notes, not a game: only the .sh files directly in the folder
	// are launchers.
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, pocketNativeProgramFolder, "games"), 0o755); err != nil {
		t.Fatal(err)
	}
	plain = filepath.Join(root, "Sonic Robo Blast 2.sh")
	if err := os.WriteFile(plain, []byte("#!/bin/bash\n./sonic\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, game, plain
}

func TestPocketNativeLaunchersArePortsRows(t *testing.T) {
	root, game, _ := pocketNativeTestCard(t)
	rows := pocketNativeLaunchers([]string{root})
	if len(rows) != 1 {
		t.Fatalf("%d rows, want the one 3DS game: %+v", len(rows), rows)
	}
	row := rows[0]
	if row.Name != "Pokémon Omega Ruby" || row.Launch != game {
		t.Fatalf("row = %q at %q, want the game's name and script", row.Name, row.Launch)
	}
	if !strings.Contains(row.Detail, "Nintendo 3DS") || strings.Contains(row.Detail, "is missing") {
		t.Fatalf("row detail = %q, want it named as a 3DS game with its program there", row.Detail)
	}
	// The scan of top-level launchers never saw it: that is why this exists.
	if got := scanPortLaunchers([]string{root}); len(got) != 1 || got[0].Name != "Sonic Robo Blast 2" {
		t.Fatalf("top-level scan = %+v, want only the ordinary port", got)
	}
}

func TestPocketNativeHalfInstallSaysWhatIsMissing(t *testing.T) {
	root, _, _ := pocketNativeTestCard(t)
	if err := os.RemoveAll(filepath.Join(root, pocketNativeAppName, pocketNativeProgramFolder)); err != nil {
		t.Fatal(err)
	}
	rows := pocketNativeLaunchers([]string{root})
	if len(rows) != 1 {
		t.Fatalf("%d rows, want the game listed anyway", len(rows))
	}
	if !strings.Contains(rows[0].Detail, "missing") || !strings.Contains(rows[0].Detail, pocketNativeProgramFolder) {
		t.Fatalf("row detail = %q, want the missing program folder named", rows[0].Detail)
	}
}

func TestPocketNativeLauncherSkipsPortMasterGates(t *testing.T) {
	root, game, plain := pocketNativeTestCard(t)
	if !pocketNativeLauncher(game) {
		t.Fatal("a launcher in the Pocket Native folder was not recognised")
	}
	if pocketNativeLauncher(plain) {
		t.Fatal("an ordinary port was taken for a Pocket Native build")
	}
	// Its START_HERE.md's fallback: the launchers moved directly into Ports,
	// beside the program. They start it, so they are told apart by the file.
	moved := filepath.Join(root, "Mario Kart 7.sh")
	body := "#!/bin/sh\nHERE=\"$(dirname \"$0\")\"\nexec \"$HERE/" + pocketNativeProgramFolder + "/pocket-native\" run\n"
	if err := os.WriteFile(moved, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if !pocketNativeLauncher(moved) {
		t.Fatal("a launcher moved into Ports was not recognised")
	}
}

// pocketNativeRomWithID writes a dump whose header carries titleID at the
// NCCH offset a build reads it from (264), in a file of any name.
func pocketNativeRomWithID(t *testing.T, path string, titleID uint64) {
	t.Helper()
	data := make([]byte, 512)
	binary.LittleEndian.PutUint64(data[264:], titleID)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPocketNativeBuildForRomMatchesByTitleID(t *testing.T) {
	root, game, _ := pocketNativeTestCard(t)
	// The build's launcher hands its game's title ID to run.sh.
	body := "#!/bin/bash\nexec \"$(dirname \"$0\")/pocket-native/run.sh\" 000400000011E000\n"
	if err := os.WriteFile(game, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	rom := filepath.Join(t.TempDir(), "Dump Copy.3ds")
	pocketNativeRomWithID(t, rom, 0x000400000011E000)
	ids := pocketNativeRomTitleIDs(rom)
	if len(ids) != 2 || ids[0] != "000400000011E000" || ids[1] != "00E0110000000400" {
		t.Fatalf("title IDs = %v, want the kit's spelling and the header bytes in file order", ids)
	}
	if got := pocketNativeBuildForRomIn(rom, []string{root}); got != game {
		t.Fatalf("build for the dump = %q, want its Pocket Native launcher %q", got, game)
	}
}

func TestPocketNativeBuildForRomFallsBackToTheName(t *testing.T) {
	root, game, _ := pocketNativeTestCard(t)
	// No readable header (a .cia, a short copy): the name decides, region
	// tags and all.
	rom := filepath.Join(t.TempDir(), "Pokémon Omega Ruby (Europe).3ds")
	if err := os.WriteFile(rom, []byte("short"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := pocketNativeBuildForRomIn(rom, []string{root}); got != game {
		t.Fatalf("build for %q = %q, want %q", filepath.Base(rom), got, game)
	}
	other := filepath.Join(t.TempDir(), "Mario Kart 7 (USA).3ds")
	if err := os.WriteFile(other, []byte("short"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := pocketNativeBuildForRomIn(other, []string{root}); got != "" {
		t.Fatalf("build for an unbuilt game = %q, want none", got)
	}
}

func TestPocketNativePreparePlanSetsThePowerVRSurface(t *testing.T) {
	_, game, plain := pocketNativeTestCard(t)
	old := pocketNativeTrimui
	defer func() { pocketNativeTrimui = old }()

	pocketNativeTrimui = func() bool { return true }
	plan := &portLaunchPlan{Env: []string{"PATH=/bin"}}
	pocketNativePreparePlan(plan, game)
	found := false
	for _, kv := range plan.Env {
		if kv == "ZAKURO_FBDEV_NULL_WINDOW=1" {
			found = true
		}
	}
	if !found || len(plan.Notes) != 1 {
		t.Fatalf("TrimUI Pocket Native plan = env %v notes %v, want the PowerVR setting and its note", plan.Env, plan.Notes)
	}
	// Another port on the same handheld is untouched.
	plan = &portLaunchPlan{Env: []string{"PATH=/bin"}}
	pocketNativePreparePlan(plan, plain)
	if len(plan.Env) != 1 || len(plan.Notes) != 0 {
		t.Fatalf("ordinary port's plan changed: env %v notes %v", plan.Env, plan.Notes)
	}
	// Off a TrimUI the setting is not added.
	pocketNativeTrimui = func() bool { return false }
	plan = &portLaunchPlan{Env: []string{"PATH=/bin"}}
	pocketNativePreparePlan(plan, game)
	if len(plan.Env) != 1 || len(plan.Notes) != 0 {
		t.Fatalf("non-TrimUI plan changed: env %v notes %v", plan.Env, plan.Notes)
	}
}

func TestPocketNativeEngineLayoutRecognised(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, pocketNativeAppName)
	if err := os.MkdirAll(filepath.Join(dir, pocketNativeEngineFolder), 0o755); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(dir, "Pokémon Omega Ruby.sh")
	body := "#!/bin/bash\nd=\"$(dirname \"$0\")\"; [ -f \"$d/engine/run\" ] || d=\"$d/Pocket Native\"\nexec bash \"$d/engine/run\" 000400000011E000\n"
	if err := os.WriteFile(game, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if !pocketNativeProgramIn(dir) {
		t.Fatal("engine folder was not recognised as the program")
	}
	rows := pocketNativeLaunchers([]string{root})
	if len(rows) != 1 || rows[0].Name != "Pokémon Omega Ruby" || rows[0].Launch != game {
		t.Fatalf("rows = %+v, want the game in the engine layout", rows)
	}
	if strings.Contains(rows[0].Detail, "missing") {
		t.Fatalf("row detail = %q, engine layout flagged as missing", rows[0].Detail)
	}
	if problem := pocketNativeLaunchProblem(game); problem != "" {
		t.Fatalf("engine layout launch problem = %q, want none", problem)
	}
	if !pocketNativeLauncher(game) {
		t.Fatal("launcher in the engine layout was not recognised")
	}
	// Its fallback: a launcher moved directly into Ports beside engine/run.
	moved := filepath.Join(root, "Mario Kart 7.sh")
	if err := os.WriteFile(moved, []byte("#!/bin/bash\nexec bash \"$(dirname \"$0\")/engine/run\" 0004000000030D00\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !pocketNativeLauncher(moved) {
		t.Fatal("a launcher calling engine/run was not recognised")
	}
}

func TestPocketNativePickRuntimeAsset(t *testing.T) {
	assets := []pocketNativeGitHubReleaseAsset{
		{Name: "pocket-native-bin-0.7.5-linux.tar.gz", BrowserDownloadURL: "https://example/bin.tgz"},
		{Name: "pocket-native-handheld-0.7.5-aarch64.zip", BrowserDownloadURL: "https://example/handheld.zip"},
		{Name: "pocket-native-kit-0.7.5.zip", BrowserDownloadURL: "https://example/kit.zip"},
	}
	got, ok := pocketNativePickRuntimeAsset(assets)
	if !ok || got != "https://example/handheld.zip" {
		t.Fatalf("asset = %q ok=%v, want the handheld zip", got, ok)
	}
	if _, ok := pocketNativePickRuntimeAsset(assets[:1]); ok {
		t.Fatal("the kit's bin tar.gz must not be chosen as the handheld runtime")
	}
}

func TestPocketNativeHandheldZipLayout(t *testing.T) {
	// The 0.7.5 handheld zip: "Pocket Native/" and "Pocket Native.sh" at its
	// top, so it unpacks straight into Ports.
	archive := filepath.Join(t.TempDir(), "handheld.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{
		"Pocket Native.sh":                    "#!/bin/bash\nd=\"$(dirname \"$0\")\"; [ ! -f \"$d/Pocket Native/engine/run\" ] || d=\"$d/Pocket Native\"\nexec bash \"$d/engine/run\" manage\n",
		"Pocket Native/engine/run":            "#!/bin/bash\n",
		"Pocket Native/engine/pocket-native":  "bin",
		"Pocket Native/Pokémon Omega Ruby.sh": "#!/bin/bash\nexec bash \"$(dirname \"$0\")/engine/run\" 000400000011E000\n",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := extractZipSafe(context.Background(), archive, root, 1000, 8<<20); err != nil {
		t.Fatal(err)
	}
	programDir := filepath.Join(root, pocketNativeAppName)
	if !pocketNativeProgramIn(programDir) {
		t.Fatal("engine folder was not recognised as the program")
	}
	app := pocketNativeAppLauncher([]string{root})
	wantApp := filepath.Join(root, pocketNativeAppName+".sh")
	if app != wantApp {
		t.Fatalf("app launcher = %q, want %q", app, wantApp)
	}
	if !pocketNativeLauncher(app) {
		t.Fatal("the app launcher was not recognised as Pocket Native")
	}
	if entry, ok := pocketNativeAppEntry([]string{root}); !ok || entry.Name != pocketNativeAppName || entry.Launch != wantApp {
		t.Fatalf("app entry = %+v ok=%v, want the app row", entry, ok)
	}
	rows := buildPortEntries("", []string{root})
	foundApp, foundGame := false, false
	for _, r := range rows {
		if r.Name == pocketNativeAppName && r.Launch == wantApp {
			foundApp = true
		}
		if r.Name == "Pokémon Omega Ruby" {
			foundGame = true
		}
	}
	if !foundApp || !foundGame {
		t.Fatalf("Ports rows = %+v, want the app row and the game row", rows)
	}
}

func TestPocketNativeOldInstallNeedsThe075App(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, pocketNativeAppName)
	if err := os.MkdirAll(filepath.Join(dir, pocketNativeProgramFolder), 0o755); err != nil {
		t.Fatal(err)
	}
	// An older install has its program folder but no 0.7.5 app or engine.
	if pocketNativeAppLauncher([]string{root}) != "" {
		t.Fatal("an older install without the 0.7.5 app was taken for the app")
	}
	if !pocketNativeDownloadOffered([]string{root}) {
		t.Fatal("an older install did not offer the 0.7.5 download")
	}
	rows := buildPortEntries("", []string{root})
	offered := false
	for _, r := range rows {
		if r.PocketNativeRuntimeDownload {
			offered = true
		}
	}
	if !offered {
		t.Fatalf("Ports rows = %+v, want the 0.7.5 download row for an older install", rows)
	}
	// The 0.7.5 zip adds engine/ and Pocket Native.sh over it.
	if err := os.MkdirAll(filepath.Join(dir, pocketNativeEngineFolder), 0o755); err != nil {
		t.Fatal(err)
	}
	appPath := filepath.Join(root, pocketNativeAppName+".sh")
	if err := os.WriteFile(appPath, []byte("#!/bin/bash\nd=\"$(dirname \"$0\")\"; [ ! -f \"$d/Pocket Native/engine/run\" ] || d=\"$d/Pocket Native\"\nexec bash \"$d/engine/run\" manage\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if app := pocketNativeAppLauncher([]string{root}); app != appPath {
		t.Fatalf("app = %q, want %q", app, appPath)
	}
	if pocketNativeDownloadOffered([]string{root}) {
		t.Fatal("the installed 0.7.5 app still offered the download")
	}
}

func TestPocketNativeHintNamesTheRouteOnTheHandheld(t *testing.T) {
	if hint := pocketNativeLauncherHint("Xbox"); hint != "" {
		t.Fatalf("another console got the 3DS hint: %q", hint)
	}
	if IsWindows() {
		// On a PC the answer is Azahar (emu_azahar.go): nothing to add.
		if hint := pocketNativeLauncherHint(emu3DSSystem); hint != "" {
			t.Fatalf("Windows got the handheld's hint: %q", hint)
		}
		return
	}
	hint := pocketNativeLauncherHint(emu3DSSystem)
	if !strings.Contains(hint, pocketNativeAppName) || !strings.Contains(hint, "Ports") {
		t.Fatalf("hint = %q, want the Pocket Native route and where its games are", hint)
	}
}
