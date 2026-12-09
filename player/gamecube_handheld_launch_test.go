package main

// gamecube_handheld_launch_test.go — the GameCube low-end profile and the
// packed-game extraction, on a card laid out as the report's is.
//
// JH-29TKQ4 (and the mission behind it: "gamecube core is way too slow … 1.87
// fps … stuck at the intro") is a card where JukaHub starts Emus/GC/default.sh,
// a CrossMix stub that only sources load_launcher.sh, and the loader names
// dolphin.sh. The profile was written by dolphinSpeedPrepare only when the
// launcher it was handed looked like RetroArch, so on this card it never ran:
// the core options were Dolphin's own. And the game was a .7z, which RetroArch
// hands to a core that reads .iso — no core, no frame, exit status 1.
//
// The tests here drive the production hooks and the production rom resolver
// (productionLaunchSteps is the list launchLibraryGameRun runs, in its order;
// romArgForLaunch is the exact call that decides what the launcher is given),
// on a TG5040 fixture: a card under Roms/GC and Emus/GC, a RetroArch install
// whose config is the file the hooks write, a real 7-Zip archive holding a
// GameCube image (gameCube7zFixture, made with 7-Zip 26.00 -mx=5 and embedded
// the way sevenzip_test.go embeds its own), and the extracted image cache.

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// gameCube7zFixture is a 569-byte 7-Zip archive holding one file:
// "Animal Crossing - City Folk (USA) (En,Fr,Es).iso", 65,536 bytes, whose
// GameCube disc header carries GAFE at 0 and the disc magic at 0x1C. 7-Zip
// wrote its directory packed (kEncodedHeader), the way it does by default.
const gameCube7zFixture = `N3q8ryccAAQ8notpbwEAAAAAAACqAAAAAAAAAAIhgoTg//8BZ10AI5BE5Tz1QWzMM+XSaQUiI6Ydyh7XguW0ywHdZws58Z87GqaH
uduTC/npzHPaNb73Hru0v5LQJcSvsNitJYcisHGE+OUAoUVhhQAVPZkTZCDg7VRK4Ujji/MR7+EbUtwaQiaK9FRVY3eN87h0jj/f
RLGsMrZ7A4G/4/U1WAFgnoydlBNg3nyZCHnU9h9+/IM6H6dRu2dO5GvkNPCP7QfEXXRnzVmIgyFr/1ZLf1PLTL6DXZpczbUqXXrR
vyuW28pUtOvm8kBza7YEcJoAwEOkP4+UAtE/Zz7qXWzY/7hnJ5uvmziNcjMTL3VG5kJbSWcIxmQXZmbgvc1xKq1JX2qEIV74g3JP
rIKAKHzyjyYIl9/haycfJmmBJKDlcPt0yWZ7pDLG8XapWm3P1e67AXoHu3EHVlm7PU12/PerJPNDOPNwstZlq4Rg/EG5c2emTitW
C8exwXsvEsXzqJK4/fjJUNLqnA3ZLKAAAQQGAAEJgW8ABwsBAAEhIQEIDMEAAAAICgH1Ah34AAAFARkJAAAAAAAAAAAAEWMAQQBu
AGkAbQBhAGwAIABDAHIAbwBzAHMAaQBuAGcAIAAtACAAQwBpAHQAeQAgAEYAbwBsAGsAIAAoAFUAUwBBACkAIAAoAEUAbgAsAEYA
cgAsAEUAcwApAC4AaQBzAG8AAAAZABQKAQBVjhY63IXdARUGAQAgAAAAAAA=`

const gameCubeISOName = "Animal Crossing - City Folk (USA) (En,Fr,Es).iso"

func writeGameCube7z(t *testing.T, path string) {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(gameCube7zFixture, "\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// handheldCard is the reported card's layout: a GameCube and an N64 stub whose
// loaders name their scripts, with a game each.
type handheldCard struct {
	root    string
	gcRom   string
	n64Rom  string
	gcStub  string
	n64Stub string
}

func newHandheldCard(t *testing.T) handheldCard {
	t.Helper()
	root := t.TempDir()
	gcDir := filepath.Join(root, "Roms", "GC")
	n64Dir := filepath.Join(root, "Roms", "N64")
	cardWrite(t, filepath.Join(gcDir, "A Game (USA).iso"), "disc")
	cardWrite(t, filepath.Join(n64Dir, "A Game (USA).z64"), "cart")
	gcStub := filepath.Join(root, "Emus", "GC", "default.sh")
	cardWrite(t, gcStub, psOneStub)
	cardWrite(t, filepath.Join(root, "Emus", "GC", "config.json"),
		`{"label":"GC","launch":"default.sh","launchlist":[{"name":"Dolphin","launch":"dolphin.sh"}]}`)
	cores := filepath.Join(root, "RetroArch", ".retroarch", "cores")
	gcCore := filepath.Join(cores, "dolphin_libretro.so")
	goodCore(t, gcCore)
	cardWrite(t, filepath.Join(root, "Emus", "GC", "dolphin.sh"),
		"#!/bin/sh\nHOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -L "+
			gcCore+" \"$@\"\n")
	n64Stub := filepath.Join(root, "Emus", "N64", "default.sh")
	cardWrite(t, n64Stub, psOneStub)
	cardWrite(t, filepath.Join(root, "Emus", "N64", "config.json"),
		`{"label":"N64","launch":"default.sh","launchlist":[{"name":"Mupen64Plus-Next","launch":"mupen64plus.sh"}]}`)
	n64Core := filepath.Join(cores, "mupen64plus_next_libretro.so")
	goodCore(t, n64Core)
	cardWrite(t, filepath.Join(root, "Emus", "N64", "mupen64plus.sh"),
		"#!/bin/sh\nHOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -L "+
			n64Core+" \"$@\"\n")
	return handheldCard{root: root, gcRom: filepath.Join(gcDir, "A Game (USA).iso"),
		n64Rom: filepath.Join(n64Dir, "A Game (USA).z64"), gcStub: gcStub, n64Stub: n64Stub}
}

func (c handheldCard) gameCube() libraryGame {
	return libraryGame{System: "GameCube", Path: c.gcRom, Title: "A Game"}
}

func (c handheldCard) n64() libraryGame {
	return libraryGame{System: "Nintendo 64", Path: c.n64Rom, Title: "A Game"}
}

// handheldRetroArch lays out the RetroArch install the hooks write: its config
// (the file a CrossMix launch reads) and Dolphin's options file at every
// option's own default, as RetroArch writes it after the core's first run.
func handheldRetroArch(t *testing.T) (raCfg, dolphinOpt string) {
	t.Helper()
	dir := t.TempDir()
	raCfg = filepath.Join(dir, "retroarch.cfg")
	raScopeWrite(t, raCfg, "global_core_options = \"false\"\n")
	dolphinOpt = filepath.Join(dir, "config", "dolphin-emu", "dolphin-emu.opt")
	raScopeWrite(t, dolphinOpt, speedTestOptionText(t, "dolphin_"))
	prev := raTuneCandidates
	raTuneCandidates = func() []string { return []string{raCfg} }
	t.Cleanup(func() { raTuneCandidates = prev })
	return raCfg, dolphinOpt
}

func notesHave(notes []string, parts ...string) bool {
	for _, note := range notes {
		all := true
		for _, part := range parts {
			if !strings.Contains(note, part) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// TestGameCubeHandheldLaunchWritesTheProfile: the profile is written to the
// options file RetroArch reads and to its own config, through the stub the
// launch really starts, on a TG5040 with Automatic speed — and an N64 launch on
// the same card writes neither.
func TestGameCubeHandheldLaunchWritesTheProfile(t *testing.T) {
	raScopeTestSetup(t)
	raCfg, opt := handheldRetroArch(t)
	clockTestHandheld(t, socA133P) // the Smart Pro (TG5040): A133P
	clockTestLaunch(t)
	appConfig = &Config{} // Automatic → Aggressive on this chip

	card := newHandheldCard(t)
	game := card.gameCube()
	rec := launchRecordForGame(game, card.gcStub)
	prevAttempt := launchAttempt
	launchAttempt = rec
	t.Cleanup(func() { launchAttempt = prevAttempt })

	productionLaunchSteps(card.gcStub, game)

	if got := raTuneCoreOptionFile(raCfg, dolphinCoreName, game.Path); got != opt {
		t.Fatalf("the launch writes %q, but RetroArch reads the core's options from %q", opt, got)
	}
	text := raScopeRead(t, opt)
	for _, o := range dolphinSpeedTable(dolphinSpeedAggressive) {
		if got, _ := raConfigGet(text, o.Key); !raValueEqual(got, o.Value) {
			t.Errorf("the core's options hold %s = %q, want the level's %q", o.Key, got, o.Value)
		}
	}
	// The low-end profile, value by value, as the mission names it.
	for key, want := range map[string]string{
		"dolphin_efb_scale":              "1",        // native internal resolution
		"dolphin_efb_access_enable":      "disabled", // EFB access off for the Mali driver
		"dolphin_defer_efb_copies":       "enabled",
		"dolphin_efb_to_vram":            "enabled", // EFB copies kept out of emulated VRAM
		"dolphin_efb_scaled_copy":        "disabled",
		"dolphin_texture_cache_accuracy": "128",      // Fast
		"dolphin_anti_aliasing":          "0",        // no MSAA
		"dolphin_max_anisotropy":         "0",        // no anisotropic filtering
		"dolphin_main_cpu_thread":        "enabled",  // dual core
		"dolphin_sync_gpu":               "disabled", // GPU sync off
		"dolphin_dsp_hle":                "enabled",  // fast (HLE) DSP
		"dolphin_call_back_audio_method": "2",        // async audio
		"dolphin_cpu_clock_rate":         "0.50",
		"dolphin_cpu_core":               "4", // JITARM64
		"dolphin_renderer":               "Hardware",
		"dolphin_vi_skip":                "enabled", // aggressive frame skipping
	} {
		if got, _ := raConfigGet(text, key); got != want {
			t.Errorf("the core's options hold %s = %q, want the profile's %q", key, got, want)
		}
	}
	// Aggressive turns VI Skip on.
	if got, _ := raConfigGet(text, "dolphin_vi_skip"); !raValueEqual(got, "enabled") {
		t.Errorf("VI Skip reached the core as %q, want enabled", got)
	}
	raText := raScopeRead(t, raCfg)
	for key, want := range map[string]string{"audio_sync": "false", "video_vsync": "false"} {
		if got, _ := raConfigGet(raText, key); got != want {
			t.Errorf("RetroArch's %s = %q, want the level's %q", key, got, want)
		}
	}
	// The record names the profile, its level and the file it landed in.
	if !notesHave(rec.Notes, "GameCube speed profile", "Aggressive", filepath.Base(opt)) {
		t.Fatalf("the launch record does not name the profile it applied: %v", rec.Notes)
	}

	// No other system's settings: the N64 launch on the same card writes no
	// GameCube option and adds no GameCube note.
	before := raScopeRead(t, opt)
	notesBefore := len(rec.Notes)
	productionLaunchSteps(card.n64Stub, card.n64())
	if got := raScopeRead(t, opt); got != before {
		t.Errorf("an N64 launch changed the GameCube core's options:\n%s", got)
	}
	if len(rec.Notes) != notesBefore {
		t.Errorf("an N64 launch added GameCube profile notes: %v", rec.Notes[notesBefore:])
	}
	raScopeRestoreNow(t)
}

// TestPackedGameUnpacksOnceAndTheImageStarts: the reported .7z reaches an
// emulator: the resolver the launch uses unpacks it once into the cache, the
// image is what the launcher is given, and the second launch reuses it without
// reading the archive again.
func TestPackedGameUnpacksOnceAndTheImageStarts(t *testing.T) {
	prev := romPackedCacheDir
	cache := t.TempDir()
	romPackedCacheDir = func() string { return cache }
	t.Cleanup(func() { romPackedCacheDir = prev })

	root := t.TempDir()
	archive := filepath.Join(root, "Roms", "GC", strings.TrimSuffix(gameCubeISOName, ".iso")+".7z")
	writeGameCube7z(t, archive)
	// A fixed modification time, set again after the archive is replaced below:
	// the cache folder follows name, size and time, so this is what makes the
	// second launch the same cache entry as the first.
	stamp := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(archive, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	game := libraryGame{System: "GameCube", Path: archive, Title: "Animal Crossing - City Folk"}
	rec := launchRecordForGame(game, filepath.Join(root, "Emus", "GC", "default.sh"))

	image, cleanup := romArgForLaunch(archive, "GameCube", rec)
	defer cleanup()
	if image == archive || image == "" {
		t.Fatalf("the packed game was handed to the launcher as %q; nothing was unpacked", image)
	}
	info, err := os.Stat(image)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("the unpacked image is not a file: %v", err)
	}
	if info.Size() != 65536 {
		t.Fatalf("the unpacked image is %d bytes, want the archive's 65536", info.Size())
	}
	body, err := os.ReadFile(image)
	if err != nil {
		t.Fatal(err)
	}
	if string(body[0:4]) != "GAFE" || !bytes.Equal(body[0x1C:0x20], []byte{0xC2, 0x33, 0x9F, 0x3D}) {
		t.Fatalf("the unpacked image is not the GameCube disc the archive holds: %x %x", body[0:4], body[0x1C:0x20])
	}
	if rec.ROM != image {
		t.Errorf("the launch record names %q, want the image it starts (%q)", rec.ROM, image)
	}
	if !notesHave(rec.Notes, "unpacked", filepath.Base(archive), image) {
		t.Fatalf("the launch record does not say the archive was unpacked: %v", rec.Notes)
	}

	// Second launch: the archive is replaced with bytes no 7-Zip reader could
	// unpack, at the same size and time. A re-extraction would fail and hand
	// the archive back; a reused cache answers the image.
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	garbage := bytes.Repeat([]byte{0x5A}, len(raw))
	copy(garbage, "7z¼¯'")
	if err := os.WriteFile(archive, garbage, 0o644); err != nil {
		t.Fatal(err)
	}
	// Same size, same time: only a real re-extraction (which fails on these
	// bytes) could answer anything but the cached image.
	if err := os.Chtimes(archive, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	again, cleanup2 := romArgForLaunch(archive, "GameCube", rec)
	defer cleanup2()
	if again != image {
		t.Fatalf("the second launch resolved %q, want the cached image %q", again, image)
	}
	if !notesHave(rec.Notes, "unpacked earlier", image) {
		t.Errorf("the second launch does not say it reused the image: %v", rec.Notes)
	}
}

// TestGameCubeLaunchReportNamesProfileAndExtraction: both facts are on the
// card, and an extraction that worked is not also called a packed-archive
// stopper.
func TestGameCubeLaunchReportNamesProfileAndExtraction(t *testing.T) {
	raScopeTestSetup(t)
	_, _ = handheldRetroArch(t)
	prev := romPackedCacheDir
	cache := t.TempDir()
	romPackedCacheDir = func() string { return cache }
	t.Cleanup(func() { romPackedCacheDir = prev })
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{}

	card := newHandheldCard(t)
	archive := filepath.Join(card.root, "Roms", "GC", strings.TrimSuffix(gameCubeISOName, ".iso")+".7z")
	writeGameCube7z(t, archive)
	game := libraryGame{System: "GameCube", Path: archive, Title: "Animal Crossing - City Folk"}
	rec := launchRecordForGame(game, card.gcStub)
	prevAttempt := launchAttempt
	launchAttempt = rec
	t.Cleanup(func() { launchAttempt = prevAttempt })

	// launchLibraryGameRun's order: the prepare hooks, then the content
	// resolver.
	productionLaunchSteps(card.gcStub, game)
	image, cleanup := romArgForLaunch(game.Path, game.System, rec)
	defer cleanup()
	if image == game.Path {
		t.Fatalf("the fixture archive was not unpacked")
	}

	gameDiagState.mu.Lock()
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	d := &gameDiagLaunch{game: game, launcher: card.gcStub, rec: rec,
		started: time.Now().Add(-1200 * time.Millisecond)}
	d.ended = time.Now()
	d.exited(errors.New("exit status 1"))
	gameDiagState.mu.Lock()
	pending := gameDiagState.pending
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	if pending == nil {
		t.Fatal("the quick exit posted no card")
	}

	if !notesHave(pending.Notes, "GameCube speed profile", "Aggressive") {
		t.Fatalf("the report does not name the profile: %v", pending.Notes)
	}
	if !notesHave(pending.Notes, "unpacked", filepath.Base(archive)) {
		t.Fatalf("the report does not name the extraction: %v", pending.Notes)
	}
	body := launchCardText(t, *pending)
	for _, want := range []string{"What JukaHub did", "GameCube speed profile", "unpacked", filepath.Base(archive)} {
		if !strings.Contains(body, want) {
			t.Errorf("the card does not name %q:\n%s", want, body)
		}
	}
	if is := issueWithTitle(pending.Issues, "packed in a .7z archive"); is != nil {
		t.Fatalf("the card blames the archive although its image was launched: %+v", is)
	}
	raScopeRestoreNow(t)
}

// TestPackedGameStillBlamedWhenExtractionFails: an archive JukaHub cannot
// unpack keeps the packed-archive finding (the diagnosis work stays intact).
func TestPackedGameStillBlamedWhenExtractionFails(t *testing.T) {
	prev := romPackedCacheDir
	cache := t.TempDir()
	romPackedCacheDir = func() string { return cache }
	t.Cleanup(func() { romPackedCacheDir = prev })

	card := newHandheldCard(t)
	archive := filepath.Join(card.root, "Roms", "N64", "Animal Crossing - City Folk (USA) (En,Fr,Es).7z")
	// The 7z signature, then bytes that are not a directory.
	cardWrite(t, archive, "7z\xbc\xaf\x27\x1c\x00\x04"+strings.Repeat("nope", 16))
	game := libraryGame{System: "Nintendo 64", Path: archive, Title: "Animal Crossing - City Folk"}
	rec := launchRecordForGame(game, card.n64Stub)

	if image, _, ok := romPackedImage(archive, game.System); ok || image != "" {
		t.Fatalf("a damaged archive resolved to %q", image)
	}
	if got, _ := romArgForLaunch(game.Path, game.System, rec); got != archive {
		t.Fatalf("an unpackable archive was handed to the launcher as %q", got)
	}

	gameDiagState.mu.Lock()
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	d := &gameDiagLaunch{game: game, launcher: card.n64Stub,
		rec: rec, started: time.Now().Add(-1200 * time.Millisecond)}
	d.ended = time.Now()
	d.exited(errors.New("exit status 1"))
	gameDiagState.mu.Lock()
	pending := gameDiagState.pending
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	if pending == nil {
		t.Fatal("the quick exit posted no card")
	}
	if is := issueWithTitle(pending.Issues, "packed in a .7z archive"); is == nil {
		t.Fatalf("an archive that could not be unpacked got no finding: %+v", pending.Issues)
	}
}

// ── The child the launch builds ─────────────────────────────────────────────

// retroCard is the reported card again, this time with the RetroArch install the
// launch script itself starts (named by the script's HOME= and -c), a second,
// stale RetroArch on the same card that the script does not start, and the N64
// folder beside the GameCube one.
type retroCard struct {
	root    string
	gcRom   string
	n64Rom  string
	gcStub  string
	n64Stub string
	raCfg   string // the config the GameCube script hands RetroArch (-c)
	raOpt   string // the Dolphin options file that config's folder implies
	// Another RetroArch the card holds (a stale Apps copy): the device's scan
	// finds its config before the launched install's.
	decoyCfg  string
	decoyOpt  string
	decoyText string
}

func newRetroCard(t *testing.T) retroCard {
	t.Helper()
	root := t.TempDir()
	gcDir := filepath.Join(root, "Roms", "GC")
	n64Dir := filepath.Join(root, "Roms", "N64")
	cardWrite(t, filepath.Join(gcDir, "A Game (USA).iso"), "disc")
	cardWrite(t, filepath.Join(n64Dir, "A Game (USA).z64"), "cart")

	// The install the loader's script starts, at a path the script names.
	ra := filepath.Join(root, "RetroArch")
	raCfg := filepath.Join(ra, "retroarch.cfg")
	raScopeWrite(t, raCfg, "global_core_options = \"false\"\n")
	raOpt := filepath.Join(ra, "config", "dolphin-emu", "dolphin-emu.opt")
	raScopeWrite(t, raOpt, speedTestOptionText(t, "dolphin_"))
	for _, core := range []string{"dolphin_libretro.so", "mupen64plus_next_libretro.so"} {
		goodCore(t, filepath.Join(ra, ".retroarch", "cores", core))
	}

	// The stale install the card also holds, not the one the script starts.
	decoy := filepath.Join(root, "Apps", "RetroArch")
	decoyCfg := filepath.Join(decoy, "retroarch.cfg")
	raScopeWrite(t, decoyCfg, "global_core_options = \"false\"\n")
	decoyOpt := filepath.Join(decoy, "config", "dolphin-emu", "dolphin-emu.opt")
	decoyText := speedTestOptionText(t, "dolphin_")
	raScopeWrite(t, decoyOpt, decoyText)

	gcStub := filepath.Join(root, "Emus", "GC", "default.sh")
	cardWrite(t, gcStub, psOneStub)
	cardWrite(t, filepath.Join(root, "Emus", "GC", "config.json"),
		`{"label":"GC","launch":"default.sh","launchlist":[{"name":"Dolphin","launch":"dolphin.sh"}]}`)
	cardWrite(t, filepath.Join(root, "Emus", "GC", "dolphin.sh"),
		"#!/bin/sh\nHOME="+ra+"/ "+filepath.Join(ra, "ra64.trimui")+" -c "+raCfg+" -L "+
			filepath.Join(ra, ".retroarch", "cores", "dolphin_libretro.so")+" \"$@\"\n")

	n64Stub := filepath.Join(root, "Emus", "N64", "default.sh")
	cardWrite(t, n64Stub, psOneStub)
	cardWrite(t, filepath.Join(root, "Emus", "N64", "config.json"),
		`{"label":"N64","launch":"default.sh","launchlist":[{"name":"Mupen64Plus-Next","launch":"mupen64plus.sh"}]}`)
	cardWrite(t, filepath.Join(root, "Emus", "N64", "mupen64plus.sh"),
		"#!/bin/sh\nHOME="+ra+"/ "+filepath.Join(ra, "ra64.trimui")+" -c "+raCfg+" -L "+
			filepath.Join(ra, ".retroarch", "cores", "mupen64plus_next_libretro.so")+" \"$@\"\n")

	return retroCard{root: root, gcRom: filepath.Join(gcDir, "A Game (USA).iso"),
		n64Rom: filepath.Join(n64Dir, "A Game (USA).z64"), gcStub: gcStub, n64Stub: n64Stub,
		raCfg: raCfg, raOpt: raOpt, decoyCfg: decoyCfg, decoyOpt: decoyOpt, decoyText: decoyText}
}

func (c retroCard) gameCube() libraryGame {
	return libraryGame{System: "GameCube", Path: c.gcRom, Title: "A Game"}
}

func (c retroCard) n64() libraryGame {
	return libraryGame{System: "Nintendo 64", Path: c.n64Rom, Title: "A Game"}
}

// gameLaunchChild is the process the launch builds for a launcher and a ROM: the
// command line gameLaunchCommandArgs and the shebang step give it.
func gameLaunchChild(t *testing.T, launcher, rom string) *exec.Cmd {
	t.Helper()
	name, args := gameLaunchCommandArgs(launcher, rom, nil)
	if !IsWindows() {
		name, args = firmwareScriptCommand(launcher, name, args)
	}
	return &exec.Cmd{Path: name, Args: append([]string{name}, args...), Dir: filepath.Dir(launcher)}
}

// TestGameCubeLaunchChildCarriesTheProfileItsScriptReads: the profile is written
// into the config folder of the RetroArch the launched child's own script starts
// — not the other install the card holds — and that is the file the Dolphin core
// reads its options from. The child is the one the launch builds (`sh <stub>
// <game>`), walked through the loader the way the firmware does. On the same
// card, an N64 launch changes nothing of it.
func TestGameCubeLaunchChildCarriesTheProfileItsScriptReads(t *testing.T) {
	raScopeTestSetup(t)
	card := newRetroCard(t)
	clockTestHandheld(t, socA133P) // the Smart Pro (TG5040): A133P
	clockTestLaunch(t)
	appConfig = &Config{} // Automatic → Aggressive on this chip
	// The device scan finds the stale install first: the launch must still write
	// into the one its own script starts.
	prevCand := raTuneCandidates
	raTuneCandidates = func() []string { return []string{card.decoyCfg, card.raCfg} }
	t.Cleanup(func() { raTuneCandidates = prevCand })

	game := card.gameCube()
	rec := launchRecordForGame(game, card.gcStub)
	prevAttempt := launchAttempt
	launchAttempt = rec
	t.Cleanup(func() { launchAttempt = prevAttempt })

	// The real pre-flight and the real config write, in the production order.
	productionLaunchSteps(card.gcStub, game)

	// The real child process for this launch.
	child := gameLaunchChild(t, card.gcStub, game.Path)
	if len(child.Args) < 3 || child.Args[1] != card.gcStub || child.Args[2] != game.Path {
		t.Fatalf("the launch builds %q, want the stub and the game after it", child.Args)
	}
	script := firmwareLoaderInspect(child.Args[1], child.Args[len(child.Args)-1])
	if filepath.Base(script) != "dolphin.sh" {
		t.Fatalf("the child runs %q, want the card's dolphin.sh", script)
	}
	// That script names the install it starts: HOME= and -c. The profile must be
	// in that install's Dolphin options file, which is the file the core reads.
	if own := raScriptConfigCandidates(script); !slices.Contains(own, card.raCfg) {
		t.Fatalf("the launched script's own config is not among %v", own)
	}
	if opt := raTuneCoreOptionFile(card.raCfg, dolphinCoreName, game.Path); opt != card.raOpt {
		t.Fatalf("the config the child's script names reads its options from %q, want %q", opt, card.raOpt)
	}
	body := raScopeRead(t, script)
	if !strings.Contains(body, "-c "+card.raCfg) {
		t.Fatalf("the child's script does not name %s as its config:\n%s", card.raCfg, body)
	}
	text := raScopeRead(t, card.raOpt)
	for key, want := range map[string]string{
		"dolphin_efb_scale":         "1",        // native internal resolution
		"dolphin_sync_gpu":          "disabled", // GPU thread not synchronised
		"dolphin_dsp_hle":           "enabled",  // HLE DSP instead of LLE
		"dolphin_cpu_clock_rate":    "0.50",     // Aggressive's emulated clock
		"dolphin_cpu_core":          "4",        // JITARM64
		"dolphin_efb_access_enable": "disabled",
	} {
		if got, _ := raConfigGet(text, key); got != want {
			t.Errorf("the file the core reads holds %s = %q, want the profile's %q", key, got, want)
		}
	}
	// The other install on the card is not this launch's: it was left alone.
	if got := raScopeRead(t, card.decoyOpt); got != card.decoyText {
		t.Errorf("the install the launch does not start was changed:\n%s", got)
	}
	if !notesHave(rec.Notes, "GameCube speed profile", "Aggressive", filepath.Base(card.raOpt)) {
		t.Fatalf("the launch record does not name the file the profile landed in: %v", rec.Notes)
	}

	// Control: the N64 launch on the same card runs through the same hooks and
	// leaves the GameCube options, and the record's GameCube notes, untouched.
	before := raScopeRead(t, card.raOpt)
	notesBefore := len(rec.Notes)
	productionLaunchSteps(card.n64Stub, card.n64())
	if got := raScopeRead(t, card.raOpt); got != before {
		t.Errorf("an N64 launch changed the GameCube core's options:\n%s", got)
	}
	if len(rec.Notes) != notesBefore {
		t.Errorf("an N64 launch added GameCube notes: %v", rec.Notes[notesBefore:])
	}
	raScopeRestoreNow(t)
}

// writeGameCubeZip puts the same GameCube image in a .zip, the archive shape a
// game copied down from a computer usually has.
func writeGameCubeZip(t *testing.T, path string) {
	t.Helper()
	iso := make([]byte, 65536)
	copy(iso[0:4], "GAFE")
	copy(iso[0x1C:0x20], []byte{0xC2, 0x33, 0x9F, 0x3D})
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(gameCubeISOName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(iso); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestGameCubeZipIsUnpackedForTheLaunch: the consoles whose cores refuse an
// archive list .zip and .7z, and a zipped game starts from the image the
// launch unpacks — once, from the cache after that.
func TestGameCubeZipIsUnpackedForTheLaunch(t *testing.T) {
	prev := romPackedCacheDir
	cache := t.TempDir()
	romPackedCacheDir = func() string { return cache }
	t.Cleanup(func() { romPackedCacheDir = prev })

	root := t.TempDir()
	archive := filepath.Join(root, "Roms", "GC", strings.TrimSuffix(gameCubeISOName, ".iso")+".zip")
	writeGameCubeZip(t, archive)
	// A fixed time: the cache folder follows name, size and time, so the second
	// launch below is the same cache entry as the first.
	stamp := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(archive, stamp, stamp); err != nil {
		t.Fatal(err)
	}

	// The shelves a packed game is listed on now: Dolphin's and Azahar's. The
	// PS2's is the same map entry, and its own test covers the general list.
	for _, tc := range []struct{ system, base string }{
		{"GameCube", filepath.Join(root, "Roms", "GC", "A Game (USA)")},
		{"Nintendo 3DS", filepath.Join(root, "Roms", "3DS", "A Game (USA)")},
	} {
		for _, ext := range []string{".zip", ".7z"} {
			path := tc.base + ext
			if !romListsFile(tc.system, filepath.Dir(path), path, ext) {
				t.Errorf("%s does not list a game in a %s", tc.system, ext)
			}
		}
	}

	game := libraryGame{System: "GameCube", Path: archive, Title: "Animal Crossing - City Folk"}
	rec := launchRecordForGame(game, filepath.Join(root, "Emus", "GC", "default.sh"))
	image, cleanup := romArgForLaunch(archive, game.System, rec)
	defer cleanup()
	if image == archive || image == "" {
		t.Fatalf("the zipped game was handed to the launcher as %q; nothing was unpacked", image)
	}
	info, err := os.Stat(image)
	if err != nil || !info.Mode().IsRegular() || info.Size() != 65536 {
		t.Fatalf("the unpacked image is not the zip's 65536-byte disc: %v", err)
	}
	body, err := os.ReadFile(image)
	if err != nil {
		t.Fatal(err)
	}
	if string(body[0:4]) != "GAFE" || !bytes.Equal(body[0x1C:0x20], []byte{0xC2, 0x33, 0x9F, 0x3D}) {
		t.Fatalf("the unpacked image is not the GameCube disc the zip holds: %x %x", body[0:4], body[0x1C:0x20])
	}
	if rec.ROM != image {
		t.Errorf("the launch record names %q, want the image it starts (%q)", rec.ROM, image)
	}
	if !notesHave(rec.Notes, "unpacked", filepath.Base(archive), image) {
		t.Fatalf("the launch record does not say the archive was unpacked: %v", rec.Notes)
	}

	// Second launch: the zip is replaced with bytes no reader could unpack, at
	// the same size and time. A re-extraction would fail and hand the archive
	// back; the cache answers the image.
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, bytes.Repeat([]byte{0x5A}, len(raw)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(archive, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	again, cleanup2 := romArgForLaunch(archive, game.System, rec)
	defer cleanup2()
	if again != image {
		t.Fatalf("the second launch resolved %q, want the cached image %q", again, image)
	}
	if !notesHave(rec.Notes, "unpacked earlier", image) {
		t.Errorf("the second launch does not say it reused the image: %v", rec.Notes)
	}
}
