package main

// oldbits_games_test.go — the games OldBits Hub installs are found in its own
// folder and listed with their own names; a press on one opens the Hub, which
// starts it (oldbits_games.go).

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeOldBitsELF writes a file that starts with the ELF magic, so it counts
// as the game's program.
func writeOldBitsELF(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("\x7fELF\x02\x01\x01"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestOldBitsGameTitleReadsTheFolderName(t *testing.T) {
	cases := map[string]string{
		"ninja_gaiden_black": "Ninja Gaiden Black",
		"Guitar-Hero":        "Guitar Hero",
		"silenthill2":        "Silenthill2",
		"GTA3":               "GTA3",
		"NinjaGaidenBlack":   "Ninja Gaiden Black",
		"HTTPRequest":        "HTTP Request",
	}
	for in, want := range cases {
		if got := oldBitsGameTitle(in); got != want {
			t.Fatalf("oldBitsGameTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOldBitsGameExeFindsTheProgram(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "black")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(dir, "black"))
	for _, junk := range []string{"readme.txt", "settings.json", "libSDL2-2.0.so.0"} {
		if err := os.WriteFile(filepath.Join(dir, junk), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "black") {
		t.Fatalf("oldBitsGameExe = %q, want the game's own binary", got)
	}
}

func TestOldBitsGameExePrefersTheFolderNamedProgram(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gh")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(dir, "helper"))
	writeOldBitsELF(t, filepath.Join(dir, "gh"))
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "gh") {
		t.Fatalf("oldBitsGameExe = %q, want the folder's own binary", got)
	}
}

// The Hub's manifest names the program, and it is not always the folder's
// name: the dubbed RE4 folder runs the shared re4 binary.
func TestOldBitsGameExeUsesTheManifestBinary(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "re4ptbr")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(`{"binary":"re4","id":"re4ptbr"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(dir, "helper"))
	writeOldBitsELF(t, filepath.Join(dir, "re4"))
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "re4") {
		t.Fatalf("oldBitsGameExe = %q, want the manifest's binary", got)
	}
}

func TestOldBitsGameExeFallsBackToAStartScript(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "celdamage")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "start.sh"), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "start.sh") {
		t.Fatalf("oldBitsGameExe = %q, want start.sh", got)
	}
}

// The Hub copies its intro videos and the lbintro player into "<games>/intro"
// beside the games. The player has a game program's ELF shape, so the scan
// listed it as a game called "Intro", and starting it only played a video.
func TestOldBitsIntroHelperIsNotAGame(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	if err := os.MkdirAll(ports, 0o755); err != nil {
		t.Fatal(err)
	}
	games := filepath.Join(portMasterSDRoot, "oldbits")
	writeOldBitsELF(t, filepath.Join(games, "intro", "lbintro"))
	if err := os.WriteFile(filepath.Join(games, "intro", "xbox_intro.mpg"), []byte("mpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(games, "futurama", "futurama"))
	found := oldBitsScanInstalled()
	if len(found) != 1 || found[0].Title != "Futurama" {
		t.Fatalf("scanned games = %+v, want only Futurama", found)
	}
	oldBitsRemoveLaunchers()
	if _, err := os.Stat(filepath.Join(ports, oldBitsLauncherFolder)); !os.IsNotExist(err) {
		t.Fatalf("a scan wrote a launcher folder for the games: %v", err)
	}
}

// A game's folder is the catalogue's short id ("gh"), so Games names it
// from the installed Hub's catalogue ("Guitar Hero"), not from the folder or
// one of the launcher's .sh files.
func TestOldBitsCatalogNamesGames(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	defer func() {
		oldBitsCatalogCache.mu.Lock()
		oldBitsCatalogCache.path, oldBitsCatalogCache.names = "", nil
		oldBitsCatalogCache.mu.Unlock()
	}()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	if err := os.MkdirAll(filepath.Join(hub, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	catalog := `{"games":[{"id":"gh1","title":"Guitar Hero","install":{"dir":"gh","binary":"gh","launcher_name":"Guitar Hero"}},` +
		`{"id":"futurama","title":"Futurama","install":{"dir":"futurama","binary":"futurama","launcher_name":"Futurama"}}]}`
	if err := os.WriteFile(filepath.Join(hub, "assets", "catalog_snapshot.json"), []byte(catalog), 0o644); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(portMasterSDRoot, "oldbits", "gh", "gh"))
	found := oldBitsScanInstalled()
	if len(found) != 1 || found[0].Title != "Guitar Hero" {
		t.Fatalf("scanned games = %+v, want Guitar Hero from the catalogue", found)
	}
	// The Hub writes the catalogue id ("gh1") in its sessions while the game
	// is installed in "gh": both names map to the same title.
	titles := oldBitsCatalogTitlesForHub(hub)
	if titles["gh"] != "Guitar Hero" || titles["gh1"] != "Guitar Hero" {
		t.Fatalf("catalogue titles = %q, want gh and gh1 both named Guitar Hero", titles)
	}
}

func TestOldBitsGameMissingDataNamesAnUnfinishedDownload(t *testing.T) {
	write := func(t *testing.T, manifest string) string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), "futurama")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	withDisc := `{"id":"futurama","with_disc":true,"disc_file":"disc.obd","disc_size":20}`
	dir := write(t, withDisc)
	if got := oldBitsGameMissingData(dir); !strings.Contains(got, "disc.obd is missing") {
		t.Fatalf("missing disc = %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "disc.obd"), []byte("short"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsGameMissingData(dir); !strings.Contains(got, "disc.obd is incomplete") {
		t.Fatalf("partial disc = %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "disc.obd"), []byte("01234567890123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsGameMissingData(dir); got != "" {
		t.Fatalf("complete disc = %q", got)
	}
	if got := oldBitsGameMissingData(write(t, `{"id":"black"}`)); got != "" {
		t.Fatalf("a game without a disc = %q", got)
	}
}

func TestOldBitsGameLaunchProblemNamesTheMissingDisc(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "oldbits", "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(`{"id":"futurama","with_disc":true,"disc_file":"disc.obd","disc_size":20}`), 0o644); err != nil {
		t.Fatal(err)
	}
	problem := oldBitsGameLaunchProblem(dir)
	if !strings.Contains(problem, "Futurama cannot start") || !strings.Contains(problem, "disc.obd is missing") {
		t.Fatalf("launch problem = %q", problem)
	}
	if err := os.WriteFile(filepath.Join(dir, "disc.obd"), []byte("01234567890123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsGameLaunchProblem(dir); got != "" {
		t.Fatalf("complete game still refused: %q", got)
	}
}

// A game whose download stopped is named by its catalogue title, not the
// short folder name ("gh" is Guitar Hero).
func TestOldBitsGameLaunchProblemUsesTheCatalogueTitle(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	defer func() {
		oldBitsCatalogCache.mu.Lock()
		oldBitsCatalogCache.path, oldBitsCatalogCache.names = "", nil
		oldBitsCatalogCache.mu.Unlock()
	}()
	card := portMasterSDRoot

	ports := filepath.Join(card, "Roms", "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	writeOldBitsELF(t, filepath.Join(hub, "lbhub"))
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(hub, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	catalog := `{"games":[{"id":"gh1","title":"Guitar Hero","install":{"dir":"gh","launcher_name":"Guitar Hero"}}]}`
	if err := os.WriteFile(filepath.Join(hub, "assets", "catalog_snapshot.json"), []byte(catalog), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(card, "oldbits", "gh")
	writeOldBitsELF(t, filepath.Join(dir, "gh"))
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(`{"id":"gh1","with_disc":true,"disc_file":"disc.obd","disc_size":20}`), 0o644); err != nil {
		t.Fatal(err)
	}
	problem := oldBitsGameLaunchProblem(dir)
	if !strings.Contains(problem, "Guitar Hero cannot start") {
		t.Fatalf("launch problem = %q, want the catalogue title Guitar Hero", problem)
	}
}

// The game packs carry no picture; the installed Hub has the cover under the
// game's catalogue id.
func TestOldBitsCoverComesFromTheInstalledHub(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	if err := os.MkdirAll(filepath.Join(hub, "assets", "covers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cover := filepath.Join(hub, "assets", "covers", "futurama.png")
	if err := os.WriteFile(cover, []byte("\x89PNG\r\n\x1a\n0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(portMasterSDRoot, "oldbits", "futurama")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(`{"id":"futurama"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsCoverInDir(dir); got != cover {
		t.Fatalf("oldBitsCoverInDir = %q, want %q", got, cover)
	}
}

func TestOldBitsCoverURLUsesTheCatalogID(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ngb")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(`{"id":"ninjagaidenblack"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "https://oldbits.net/media/covers/ninjagaidenblack_lb.jpg"
	if got := oldBitsCoverURL(dir); got != want {
		t.Fatalf("oldBitsCoverURL = %q, want %q", got, want)
	}
}

// A few games' posters are not named "<id>_lb.jpg" (RE4's is re4_ps2.jpg,
// JSRF's is a .png): the catalogue snapshot's own cover path is used.
func TestOldBitsCoverURLUsesTheCataloguePoster(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	defer func() {
		oldBitsCatalogCache.mu.Lock()
		oldBitsCatalogCache.path, oldBitsCatalogCache.names, oldBitsCatalogCache.covers = "", nil, nil
		oldBitsCatalogCache.mu.Unlock()
	}()
	card := portMasterSDRoot

	ports := filepath.Join(card, "Roms", "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	writeOldBitsELF(t, filepath.Join(hub, "lbhub"))
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(hub, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	catalog := `{"games":[{"id":"re4ptbr","title":"Resident Evil 4 PT-BR","cover":"/media/covers/re4_ps2.jpg?v=1","install":{"dir":"re4ptbr","launcher_name":"Resident Evil 4 PT-BR"}}]}`
	if err := os.WriteFile(filepath.Join(hub, "assets", "catalog_snapshot.json"), []byte(catalog), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(card, "oldbits", "re4ptbr")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(`{"id":"re4ptbr"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "https://oldbits.net/media/covers/re4_ps2.jpg?v=1"
	if got := oldBitsCoverURL(dir); got != want {
		t.Fatalf("oldBitsCoverURL = %q, want the catalogue poster %q", got, want)
	}
}

// The Hub row gets the Hub's own logo as its cover instead of a blank tile.
func TestOldBitsHubLogoIsTheHubRowsCover(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	oldRoot := libraryArtworkRoot
	artRoot := t.TempDir()
	libraryArtworkRoot = func() string { return artRoot }
	defer func() { libraryArtworkRoot = oldRoot }()
	card := portMasterSDRoot

	ports := filepath.Join(card, "Roms", "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	writeOldBitsELF(t, filepath.Join(hub, "lbhub"))
	if err := os.MkdirAll(filepath.Join(hub, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "assets", "logo.png"), []byte("\x89PNG\r\n\x1a\n0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(ports, oldBitsHubScriptName)
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldBitsAdoptHubCover(script)
	rom := scannedROM{Path: script, System: portsLibrarySystem}
	dst := romArtworkPath(rom, artRoot)
	if !artworkCoverPresent(dst) {
		t.Fatalf("the Hub row has no cover at %s", dst)
	}
}

func TestOldBitsFetchCoverWritesTheLibraryPicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 12, 16))
	img.Set(1, 1, color.RGBA{R: 200, G: 40, B: 10, A: 255})
	var poster bytes.Buffer
	if err := jpeg.Encode(&poster, img, nil); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/futurama_lb.jpg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(poster.Bytes())
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "art", "OldBits", "futurama.png")
	if err := oldBitsFetchCover(context.Background(), srv.URL+"/futurama_lb.jpg", dst); err != nil {
		t.Fatalf("oldBitsFetchCover: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil || !bytes.HasPrefix(raw, []byte("\x89PNG")) {
		t.Fatalf("cover was not saved as a PNG: %v", err)
	}
	if err := oldBitsFetchCover(context.Background(), srv.URL+"/missing_lb.jpg", dst); err == nil {
		t.Fatal("a 404 poster was accepted")
	}
}

// The Hub installs and removes games while it runs; its exit names what it
// changed, with one or two games by name.
func TestOldBitsGameDiffNote(t *testing.T) {
	cases := []struct {
		before, after []string
		want          string
	}{
		{nil, []string{"Black"}, "Black added to Games → OldBits"},
		{[]string{"Black"}, []string{"Black", "Ty"}, "Ty added to Games → OldBits"},
		{[]string{"Black", "Ty"}, []string{"Black"}, "Ty removed from Games → OldBits"},
		{nil, []string{"Black", "Ty"}, "Black and Ty added to Games → OldBits"},
		{nil, []string{"Black", "Ty", "Gh"}, "Black and 2 more added to Games → OldBits"},
		{[]string{"Black"}, []string{"Ty"}, "1 game added and 1 game removed in Games → OldBits"},
		{[]string{"Black"}, []string{"Black"}, ""},
		{nil, nil, ""},
	}
	for _, c := range cases {
		if got := oldBitsGameDiffNote(c.before, c.after); got != c.want {
			t.Errorf("oldBitsGameDiffNote(%v, %v) = %q, want %q", c.before, c.after, got, c.want)
		}
	}
}

// A launch of the Hub ends with the games it installed already listed: the
// launchers are written again and the new game is named.
func TestOldBitsHubExitListsTheGamesJustInstalled(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	defer func() {
		oldBitsHubSession.mu.Lock()
		oldBitsHubSession.titles, oldBitsHubSession.at = nil, time.Time{}
		oldBitsHubSession.mu.Unlock()
	}()

	ports := filepath.Join(portMasterSDRoot, "Ports")
	if err := os.MkdirAll(ports, 0o755); err != nil {
		t.Fatal(err)
	}
	games := filepath.Join(portMasterSDRoot, "oldbits")
	writeOldBitsELF(t, filepath.Join(games, "black", "black"))
	hub := filepath.Join(ports, oldBitsHubScriptName)

	oldBitsNoteHubLaunch(hub)
	writeOldBitsELF(t, filepath.Join(games, "ty", "ty"))
	if got := oldBitsHubExit(hub); got != "Ty added to Games → OldBits" {
		t.Fatalf("hub exit note = %q", got)
	}
	if _, err := os.Stat(filepath.Join(games, "ty", "ty")); err != nil {
		t.Fatalf("the new game is not on the card: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ports, oldBitsLauncherFolder)); !os.IsNotExist(err) {
		t.Fatalf("the Hub's exit wrote a launcher folder: %v", err)
	}
	if got := oldBitsHubExit(hub); got != "" {
		t.Fatalf("a second exit still reported %q", got)
	}
	if got := oldBitsHubExit(filepath.Join(ports, "Some Port.sh")); got != "" {
		t.Fatalf("a port's exit was read as the Hub's: %q", got)
	}
}

// The Hub's own intro video is not wanted on a launch JukaHub made: a game
// takes its launcher, which sets LB_NO_INTRO=1, and the Hub itself (opened to
// install or remove games) gets it in the launch environment (JH-W242BR).
func TestOldBitsHubLaunchSkipsTheIntro(t *testing.T) {
	env := oldBitsHubLaunchEnv("/mnt/SDCARD/Ports/OldBits Hub.sh")
	if env["LB_NO_INTRO"] != "1" {
		t.Fatalf("hub launch env = %v, want LB_NO_INTRO=1", env)
	}
	if env := oldBitsHubLaunchEnv("/mnt/SDCARD/Ports/OldBits/OldBits - Futurama.sh"); env != nil {
		t.Fatalf("a game launcher got the Hub's launch env: %v", env)
	}
	// mergeGameProfileEnv is how the plan carries it, and it must replace an
	// inherited value rather than add a second one.
	merged := mergeGameProfileEnv([]string{"HOME=/", "LB_NO_INTRO=0"}, env)
	found := 0
	for _, kv := range merged {
		if kv == "LB_NO_INTRO=1" {
			found++
		}
		if kv == "LB_NO_INTRO=0" {
			t.Fatalf("the inherited value survived: %v", merged)
		}
	}
	if found != 1 {
		t.Fatalf("merged env = %v, want one LB_NO_INTRO=1", merged)
	}
}

func TestOldBitsLauncherGameReadsTheTitle(t *testing.T) {
	if title, ok := oldBitsLauncherGame("/x/Ports/OldBits/OldBits - Ninja Gaiden Black.sh"); !ok || title != "Ninja Gaiden Black" {
		t.Fatalf("oldBitsLauncherGame = %q, %v", title, ok)
	}
	if _, ok := oldBitsLauncherGame("/x/Ports/OldBits Hub.sh"); ok {
		t.Fatal("the hub launcher must not be read as a game")
	}
}

// The launchers an earlier version wrote are taken off the card: a game is
// started by OldBits Hub itself now, and nothing writes a script for one
// (Juka, 2026-12-04).
func TestOldBitsRemoveLaunchersCleansTheCard(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()

	ports := filepath.Join(portMasterSDRoot, "Ports")
	dir := filepath.Join(ports, oldBitsLauncherFolder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gameDir := filepath.Join(portMasterSDRoot, "oldbits", "futurama")
	writeOldBitsELF(t, filepath.Join(gameDir, "futurama"))
	script := filepath.Join(dir, oldBitsLauncherPrefix+"Futurama.sh")
	body := "#!/bin/bash\n" + oldBitsLauncherDirMark + gameDir + "\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script+".bak", []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	// A script the player put in the folder is not this app's and stays.
	other := filepath.Join(dir, "notes.sh")
	if err := os.WriteFile(other, []byte("echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	oldBitsRemoveLaunchers()
	for _, p := range []string{script, script + ".bak"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s was left on the card: %v", filepath.Base(p), err)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("a file JukaHub did not write was removed: %v", err)
	}
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	oldBitsRemoveLaunchers()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the empty launcher folder is still there: %v", err)
	}
}

// The Hub can keep its games away from the default Roms/oldbits folder; it
// records the folder it uses in its data folder (games_root.txt, and the
// "games=" line of launcher.log). JukaHub follows it so the console lists
// those games.
func TestOldBitsHubRecordedGamesRootIsScanned(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	card := portMasterSDRoot

	ports := filepath.Join(card, "Roms", "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	writeOldBitsELF(t, filepath.Join(hub, "lbhub"))
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	games := filepath.Join(card, "OldBits Games")
	writeOldBitsELF(t, filepath.Join(games, "futurama", "futurama"))
	if err := os.MkdirAll(filepath.Join(hub, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "data", "games_root.txt"), []byte(games+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsHubRecordedGamesRoot(hub); got != games {
		t.Fatalf("recorded games root = %q, want %q", got, games)
	}
	found := oldBitsScanInstalled()
	if len(found) != 1 || found[0].Title != "Futurama" || found[0].Dir != filepath.Join(games, "futurama") {
		t.Fatalf("scanned games = %+v, want Futurama from the recorded folder", found)
	}
	// Without games_root.txt the launcher log's games= line names the same folder.
	if err := os.Remove(filepath.Join(hub, "data", "games_root.txt")); err != nil {
		t.Fatal(err)
	}
	logLine := "2026-12-30 14:50:08 script=/mnt/SDCARD/Roms/Ports/OldBits Hub.sh menu=/mnt/SDCARD/Roms/Ports hub=/mnt/SDCARD/Roms/Ports/oldbits-hub user=0 shell=\ngames=" + games + "\n"
	if err := os.WriteFile(filepath.Join(hub, "data", "launcher.log"), []byte(logLine), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsHubRecordedGamesRoot(hub); got != games {
		t.Fatalf("games root from launcher.log = %q, want %q", got, games)
	}
}

// A game's row in Games → OldBits is its own folder, so its title, cover and
// playtime stay that game's, and pressing it opens OldBits Hub instead of
// starting anything of the game (ports_library.go).
func TestOldBitsLibraryRowIsTheGameFolder(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()

	dir := filepath.Join(portMasterSDRoot, "oldbits", "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	row := oldBitsLibraryRow(oldBitsInstalledGame{Title: "Futurama", Dir: dir, Exe: filepath.Join(dir, "futurama")})
	if row.Path != dir || row.System != oldBitsLibrarySystem || row.Title != "Futurama" {
		t.Fatalf("row = %+v, want the game's own folder under OldBits", row)
	}
	if row.HasArt {
		t.Fatalf("a row without a picture says it has one: %+v", row)
	}
	// A download that stopped is named before the Hub opens for the game.
	manifest := `{"id":"futurama","with_disc":true,"disc_file":"disc.obd","disc_size":20}`
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsGameLaunchProblem(row.Path); !strings.Contains(got, "disc.obd is missing") {
		t.Fatalf("launch problem = %q", got)
	}
}
