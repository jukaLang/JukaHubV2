package main

// ps_core_launch_test.go — JH-TR9NMQ, rebuilt: the PlayStation start that ended
// in RetroArch's own menu with no core.
//
// The card's folder is the report's: a flat Roms/PS/MTV Music Generator (USA)
// .cue whose named tracks are there, the CrossMix default.sh stub, config.json
// listing DuckStation first (PCSX-ReArmed, SwanStation and SwanStation wide
// after it), launchers.cfg choosing PCSX-ReArmed, and each script naming the
// core file it hands RetroArch with -L. The rules these tests pin:
//
//   - the core checked is the file the script the loader really runs names —
//     not any build of that core somewhere in RetroArch's folders, and not a
//     hardcoded default: with launchers.cfg present it is pcsx.sh's switch, with
//     it gone it is config.json's first entry's;
//   - a core file that is not there (or is not a loadable aarch64 core) is a
//     certain finding naming its full path;
//   - a card whose core file is there gets no such finding;
//   - when the chosen script's core cannot be opened and another configured
//     emulator's can, the launch uses that one and the record says so.
//
// The spatial ALSA question is pinned in the same file, twice: in the "SDL
// programs only" shape the report's log names, the generated config holds no
// pcm.!default and no hook, so it cannot change what RetroArch's ALSA driver
// opens — and the code that builds the child environment hands the override to
// an SDL start on this card and withholds it from the RetroArch start the
// report made. Both come from the launch's own environment, not from the
// "system audio route works" log line.

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// psReportCard is the reported folder. corePaths maps a launch script's name to
// the core file it passes to RetroArch; a name absent from it gets the path a
// real card would use (absolute, under /mnt/SDCARD).
type psReportCard struct {
	root    string
	rom     string
	stub    string
	sdl     string            // a standalone (SDL) PS emulator on the same card
	scripts map[string]string // script name → core file path it names
}

func newPSReportCard(t *testing.T, corePaths map[string]string) psReportCard {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "Roms", "PS")
	cue := filepath.Join(dir, "MTV Music Generator (USA).cue")
	cardWrite(t, cue, "FILE \"MTV Music Generator (USA) (Track 1).bin\" BINARY\n"+
		"  TRACK 01 MODE2/2352\n"+
		"    INDEX 01 00:00:00\n"+
		"FILE \"MTV Music Generator (USA) (Track 2).bin\" BINARY\n"+
		"  TRACK 02 AUDIO\n"+
		"    INDEX 01 00:00:00\n")
	cardWrite(t, filepath.Join(dir, "MTV Music Generator (USA) (Track 1).bin"), "disc data")
	cardWrite(t, filepath.Join(dir, "MTV Music Generator (USA) (Track 2).bin"), "audio data")
	emu := filepath.Join(root, "Emus", "PS")
	stub := filepath.Join(emu, "default.sh")
	cardWrite(t, stub, psOneStub)
	cardWrite(t, filepath.Join(emu, "config.json"),
		`{"label":"PS","launch":"default.sh","launchlist":[`+
			`{"name":"Duckstation","launch":"duckstation.sh"},`+
			`{"name":"PCSX-ReArmed","launch":"pcsx.sh"},`+
			`{"name":"SwanStation","launch":"swanstation.sh"},`+
			`{"name":"SwanStation wide","launch":"swanstation_wide.sh"},`+
			`{"name":"Duckstation standalone","launch":"duckstation-standalone.sh"}]}`)
	// The other kind of emulator the same card holds: DuckStation's standalone
	// build, which plays through SDL and so reads AUDIODEV, instead of handing a
	// core to RetroArch. It names no core file, so the core-target checks leave
	// it alone (launchScriptCorePath returns "").
	sdl := filepath.Join(emu, "duckstation-standalone.sh")
	cardWrite(t, sdl, "#!/bin/sh\nHOME=/mnt/SDCARD/Emus/PS/ /mnt/SDCARD/Emus/PS/duckstation-nogui \"$@\"\n")
	cardWrite(t, filepath.Join(emu, "launchers.cfg"), "PCSX-ReArmed\n")
	scripts := map[string]string{"duckstation.sh": "duckstation_libretro.so",
		"pcsx.sh": "pcsx_rearmed_libretro.so", "swanstation.sh": "swanstation_libretro.so",
		"swanstation_wide.sh": "swanstation_libretro.so"}
	for script := range scripts {
		corePath, ok := corePaths[script]
		if !ok {
			corePath = "/mnt/SDCARD/RetroArch/.retroarch/cores/" + scripts[script]
		}
		cardWrite(t, filepath.Join(emu, script),
			"#!/bin/sh\nHOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -L "+
				corePath+" \"$@\"\n")
	}
	return psReportCard{root: root, rom: cue, stub: stub, sdl: sdl, scripts: scripts}
}

func (c psReportCard) game() libraryGame {
	return libraryGame{System: "PlayStation", Path: c.rom, Title: "MTV Music Generator"}
}

func (c psReportCard) script(name string) string {
	return filepath.Join(c.root, "Emus", "PS", name)
}

// goodCore writes the header of an aarch64 libretro core: a 64-bit
// little-endian ELF shared object for EM_AARCH64, which is all the check reads.
func goodCore(t *testing.T, path string) {
	t.Helper()
	var head [64]byte
	copy(head[0:], "\x7fELF")
	head[4] = elfClass64 // EI_CLASS: 64-bit
	head[5] = 1          // EI_DATA: little-endian
	head[6] = 1          // EI_VERSION
	binary.LittleEndian.PutUint16(head[16:], elfTypeDyn)
	binary.LittleEndian.PutUint16(head[18:], elfMachineARM64)
	binary.LittleEndian.PutUint16(head[20:], 1) // e_version
	cardWriteBytes(t, path, head[:])
}

func cardWriteBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestPSReportResolvesTheCoreTheChosenScriptLoads: the path is the one the
// script the loader runs names, and it follows the loader's choice rather than
// a default.
func TestPSReportResolvesTheCoreTheChosenScriptLoads(t *testing.T) {
	card := newPSReportCard(t, nil)
	script, corePath := launchCoreTarget(card.stub, card.rom)
	if filepath.Base(script) != "pcsx.sh" {
		t.Fatalf("the loader resolves %q, want pcsx.sh (launchers.cfg)", script)
	}
	want := "/mnt/SDCARD/RetroArch/.retroarch/cores/pcsx_rearmed_libretro.so"
	if corePath != want {
		t.Fatalf("the core path read from the script is %q, want %q", corePath, want)
	}

	// With no launchers.cfg the loader takes config.json's first entry, and the
	// core check follows it there.
	if err := os.Remove(filepath.Join(card.root, "Emus", "PS", "launchers.cfg")); err != nil {
		t.Fatal(err)
	}
	script, corePath = launchCoreTarget(card.stub, card.rom)
	if filepath.Base(script) != "duckstation.sh" {
		t.Fatalf("without a preset the loader resolves %q, want config.json's duckstation.sh", script)
	}
	if want := "/mnt/SDCARD/RetroArch/.retroarch/cores/duckstation_libretro.so"; corePath != want {
		t.Fatalf("the core path is %q, want the DuckStation script's %q", corePath, want)
	}
}

// TestPSReportMissingCoreIsASureFindingWithItsPath: the script's core file is
// not on the card and no other emulator's is either, so the card names the full
// path as a certain cause instead of a hedge.
func TestPSReportMissingCoreIsASureFindingWithItsPath(t *testing.T) {
	card := newPSReportCard(t, nil)
	wantPath := "/mnt/SDCARD/RetroArch/.retroarch/cores/pcsx_rearmed_libretro.so"

	report, _ := diagnoseLibraryGame(card.game(), card.stub, "")
	is := issueWithTitle(report.Issues, "core file this emulator loads")
	if is == nil {
		t.Fatalf("a launch whose core file is absent got no finding: %+v", report.Issues)
	}
	if is.Level != int(gameDiagSure) {
		t.Fatalf("the finding is level %d, want sure: %+v", is.Level, is)
	}
	if len(is.Files) != 1 || is.Files[0] != wantPath {
		t.Fatalf("the finding names %v, want the full path %q", is.Files, wantPath)
	}
	if !strings.Contains(is.Detail, wantPath) || !strings.Contains(is.Detail, "not on the card") {
		t.Fatalf("the finding does not say what is missing at that path: %s", is.Detail)
	}
	// Exactly one core finding: "is not installed" for the same file would be
	// the same fact twice.
	if dup := issueWithTitle(report.Issues, "core is not installed"); dup != nil {
		t.Fatalf("the card repeats the missing core: %+v", report.Issues)
	}

	// The card itself: the report's launcher log, a 1.5 s exit.
	body := exitCardWithLog(t, card.game(), card.stub, corelessLog)
	is = issueWithTitle(body.Issues, "core file this emulator loads")
	if is == nil {
		t.Fatalf("the quick-exit card does not name the core file: %+v", body.Issues)
	}
	if !strings.Contains(body.Summary, "This is what stops it") {
		t.Fatalf("the card says %q, want what stops it", body.Summary)
	}
	if !strings.Contains(launchCardText(t, body), wantPath) {
		t.Fatalf("the card does not show the core path:\n%s", launchCardText(t, body))
	}
}

// TestPSReportCorePresentIsNoFinding: the control. The same card with the
// script's core file present and loadable gets no core-target finding, and the
// launch keeps the emulator the loader chose.
func TestPSReportCorePresentIsNoFinding(t *testing.T) {
	card := newPSReportCard(t, nil)
	corePath := filepath.Join(card.root, "cores", "pcsx_rearmed_libretro.so")
	goodCore(t, corePath)
	cardWrite(t, card.script("pcsx.sh"),
		"#!/bin/sh\nHOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -L "+
			corePath+" \"$@\"\n")

	report, _ := diagnoseLibraryGame(card.game(), card.stub, "")
	if is := issueWithTitle(report.Issues, "core file this emulator loads"); is != nil {
		t.Fatalf("a core file that is there was called broken: %+v", is)
	}

	rec := launchRecordForGame(card.game(), card.stub)
	prev := launchAttempt
	launchAttempt = rec
	t.Cleanup(func() { launchAttempt = prev })
	if got := launchCoreFallback(card.game(), card.stub); got != card.stub {
		t.Fatalf("a launch with its core present was moved to %q", got)
	}
	if len(rec.Notes) != 0 {
		t.Fatalf("a launch with its core present recorded %v", rec.Notes)
	}
}

// TestPSReportCoreThatCannotBeOpenedIsSure: a core file that is there but is
// not what this device can load (a Windows copy, a 32-bit build, another CPU)
// is still a certain cause, with the reason and the path.
func TestPSReportCoreThatCannotBeOpenedIsSure(t *testing.T) {
	for _, c := range []struct {
		name string
		data []byte
		want string
	}{
		{"windows", append([]byte("MZ\x90\x00"), make([]byte, 60)...), "Windows program"},
		{"empty", nil, "empty"},
		{"other-cpu", func() []byte {
			var head [64]byte
			copy(head[0:], "\x7fELF")
			head[4], head[5] = elfClass64, 1
			binary.LittleEndian.PutUint16(head[16:], elfTypeDyn)
			binary.LittleEndian.PutUint16(head[18:], 62) // EM_X86_64
			return head[:]
		}(), "another CPU"},
	} {
		t.Run(c.name, func(t *testing.T) {
			card := newPSReportCard(t, nil)
			corePath := filepath.Join(card.root, "cores", "pcsx_rearmed_libretro.so")
			cardWriteBytes(t, corePath, c.data)
			cardWrite(t, card.script("pcsx.sh"),
				"#!/bin/sh\nHOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -L "+
					corePath+" \"$@\"\n")
			report, _ := diagnoseLibraryGame(card.game(), card.stub, "")
			is := issueWithTitle(report.Issues, "core file this emulator loads")
			if is == nil {
				t.Fatalf("a core file that cannot be loaded got no finding: %+v", report.Issues)
			}
			if is.Level != int(gameDiagSure) || !strings.Contains(is.Detail, corePath) || !strings.Contains(is.Detail, c.want) {
				t.Fatalf("the finding does not name the path and the reason %q: %+v", c.want, is)
			}
		})
	}
}

// TestPSReportFallsBackToAnEmulatorWhoseCoreIsThere: the chosen script's core is
// absent, DuckStation's is present and loadable — the start uses DuckStation and
// the record says why, and the diagnosis of the emulator that runs has no core
// finding.
func TestPSReportFallsBackToAnEmulatorWhoseCoreIsThere(t *testing.T) {
	card := newPSReportCard(t, nil)
	duckCore := filepath.Join(card.root, "cores", "duckstation_libretro.so")
	goodCore(t, duckCore)
	cardWrite(t, card.script("duckstation.sh"),
		"#!/bin/sh\nHOME=/mnt/SDCARD/RetroArch/ /mnt/SDCARD/RetroArch/ra64.trimui -L "+
			duckCore+" \"$@\"\n")

	rec := launchRecordForGame(card.game(), card.stub)
	prev := launchAttempt
	launchAttempt = rec
	t.Cleanup(func() { launchAttempt = prev })

	got := launchCoreFallback(card.game(), card.stub)
	if filepath.Base(got) != "duckstation.sh" {
		t.Fatalf("the launch kept %q, want the emulator whose core file is there", got)
	}
	if !notesHave(rec.Notes, "Started duckstation.sh instead of pcsx.sh", "pcsx_rearmed_libretro.so") {
		t.Fatalf("the record does not say why the emulator changed: %v", rec.Notes)
	}

	// What actually runs is diagnosed, and it has no core-target finding.
	report, _ := diagnoseLibraryGame(card.game(), got, "")
	if is := issueWithTitle(report.Issues, "core file this emulator loads"); is != nil {
		t.Fatalf("the emulator that runs was called coreless: %+v", is)
	}
	// The loader's own choice is still explained as a certain cause.
	report, _ = diagnoseLibraryGame(card.game(), card.stub, "")
	if is := issueWithTitle(report.Issues, "core file this emulator loads"); is == nil {
		t.Fatalf("the loader's missing core went unmentioned: %+v", report.Issues)
	} else if !strings.Contains(is.Detail, "duckstation.sh") {
		t.Fatalf("the finding does not say which emulator is used instead: %s", is.Detail)
	}
}

// TestSpatialALSASdlOnlyFileLeavesDefaultAlone: in the shape the report's log
// names ("the system default (defined in /etc/asound.conf; SDL programs
// only)"), no pcm.!default and no hook are written, so a program that opens
// ALSA's "default" — RetroArch's ALSA driver — reads the firmware's own
// definition. With the chain able to take "default" over, both appear.
func TestSpatialALSASdlOnlyFileLeavesDefaultAlone(t *testing.T) {
	dir := t.TempDir()
	prev := spatialALSAConfDirNow
	spatialALSAConfDirNow = func() string { return dir }
	t.Cleanup(func() { spatialALSAConfDirNow = prev })

	conf, err := spatialALSAWriteFiles(spatialALSAConfName, spatialALSADefaultName, "/tmp/plugins", "default", false, 1, 0, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	text := raScopeRead(t, conf)
	for _, want := range []string{"pcm." + spatialALSAPCM + "_out", `slave.pcm "default"`, "type ladspa"} {
		if !strings.Contains(text, want) {
			t.Errorf("the SDL-only file does not define the chain (%q):\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"!default", "@hooks"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("the SDL-only file writes %q, which would change ALSA's default for every program:\n%s", unwanted, text)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, spatialALSADefaultName)); !os.IsNotExist(err) {
		t.Errorf("a default override file was written for the SDL-only route (err=%v)", err)
	}

	// The same call when the chain ends in a PCM of its own: the override is
	// written, so the difference above is the decision and not the writer.
	conf, err = spatialALSAWriteFiles(spatialALSAConfName, spatialALSADefaultName, "/tmp/plugins", "sysdefault", true, 1, 0, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	text = raScopeRead(t, conf)
	if !strings.Contains(text, "@hooks") {
		t.Fatalf("a chain that can take default over did not write the hook:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(dir, spatialALSADefaultName)); err != nil {
		t.Fatalf("no default override file was written when the chain takes default over: %v", err)
	}
}

// ── The launch's environment ────────────────────────────────────────────────

// psReportSpatialPath is the ALSA_CONFIG_PATH JH-TR9NMQ recorded for its child:
// the card's own alsa.conf, then the chain JukaHub generated.
const psReportSpatialPath = "/usr/share/alsa/alsa.conf:/tmp/jukahub-audio/asound-spatial.conf"

// psReportLaunchEnv is the environment the report recorded for the start. The
// spatial pair is what the launch path added; the rest is what the firmware's
// own menu gives a script.
var psReportLaunchEnv = []string{
	"HOME=/mnt/SDCARD/RetroArch/",
	"PATH=/usr/bin:/bin:/usr/sbin:/sbin",
	"LD_LIBRARY_PATH=/usr/lib:/usr/local/lib",
	"JUKAHUB_PAUSED_RECORD=1",
	"JUKAHUB_LAUNCH_ID=JH-TR9NMQ",
	"ALSA_CONFIG_PATH=" + psReportSpatialPath,
	"AUDIODEV=jhspatial",
}

// psReportBaseEnv is the same list as it was before the launch path touched it:
// what the child inherits, with neither spatial name in it.
func psReportBaseEnv() []string {
	return spatialEnvWithout(psReportLaunchEnv, "ALSA_CONFIG_PATH", "AUDIODEV")
}

// psReportChild is the process the launch path builds for launcher: the same
// command line gameLaunchCommandArgs and the shebang step give it, so the code
// that builds the child environment sees the arguments a real start passes.
func psReportChild(t *testing.T, launcher, rom string) *exec.Cmd {
	t.Helper()
	name, args := gameLaunchCommandArgs(launcher, rom, nil)
	if !IsWindows() {
		name, args = firmwareScriptCommand(launcher, name, args)
	}
	return &exec.Cmd{Path: name, Args: append([]string{name}, args...), Dir: filepath.Dir(launcher)}
}

// spatialALSAForTest puts the spatial system route where a handheld that passed
// its probe has it, with the chain the report recorded, and restores every name
// it replaced.
func spatialALSAForTest(t *testing.T) {
	t.Helper()
	prevApplies, prevState, prevConf := spatialRouteAppliesFor, spatialRouteStateFor, spatialLaunchConfFor
	prevSettings := spatialSettingsLive.Load()
	t.Cleanup(func() {
		spatialRouteAppliesFor, spatialRouteStateFor, spatialLaunchConfFor = prevApplies, prevState, prevConf
		spatialSettingsLive.Store(prevSettings)
	})
	spatialRouteAppliesFor = func() bool { return true }
	spatialRouteStateFor = func() (bool, string, bool) { return true, "", true }
	spatialLaunchConfFor = func(mode, room int, strength float64) (string, error) {
		return psReportSpatialPath, nil
	}
	spatialSettingsLive.Store(&spatialSettings{Mode: "headphones", Strength: 0.5, Room: "medium", Games: true})
	// The reported start has no filter of its own: its log shows RetroArch never
	// loading one, so the system route is the only spatial path in play.
	spatialDSPArm("")
}

// envWithoutRecordedSpatialPair is env as it would be with neither spatial name,
// so the two lists can be compared for everything else.
func envWithoutRecordedSpatialPair(env []string) []string {
	return spatialEnvWithout(env, "ALSA_CONFIG_PATH", "AUDIODEV")
}

func envSet(env []string) map[string]bool {
	set := map[string]bool{}
	for _, kv := range env {
		set[kv] = true
	}
	return set
}

// TestPSReportLaunchEnvWithholdsTheSpatialOverrideFromRetroArch: the launch
// JH-TR9NMQ recorded selects pcsx.sh, and the child it starts is RetroArch. The
// code that builds that child's environment must not hand it the SDL-only
// spatial override — not because of what the log says, but because the child is
// RetroArch and the two names it would get cannot address its ALSA init. The
// rest of the recorded environment is passed through untouched.
func TestPSReportLaunchEnvWithholdsTheSpatialOverrideFromRetroArch(t *testing.T) {
	card := newPSReportCard(t, nil) // the reported state: the core file is not on the card
	spatialALSAForTest(t)

	launcher := launchCoreFallback(card.game(), card.stub)
	if script, _ := launchCoreTarget(launcher, card.rom); filepath.Base(script) != "pcsx.sh" {
		t.Fatalf("the card's launch resolves %s, want pcsx.sh (the report's emulator)", filepath.Base(script))
	}
	cmd := psReportChild(t, launcher, card.rom)
	env := spatialChildEnv(cmd, psReportBaseEnv())

	if v, set := childEnvLookup(env, "ALSA_CONFIG_PATH"); set {
		t.Fatalf("RetroArch's child environment carries ALSA_CONFIG_PATH=%s, want none", v)
	}
	if v, set := childEnvLookup(env, "AUDIODEV"); set {
		t.Fatalf("RetroArch's child environment carries AUDIODEV=%s, want none", v)
	}
	have := envSet(env)
	for _, want := range []string{"HOME=/mnt/SDCARD/RetroArch/", "JUKAHUB_PAUSED_RECORD=1", "JUKAHUB_LAUNCH_ID=JH-TR9NMQ"} {
		if !have[want] {
			t.Fatalf("RetroArch's child environment lost %q; it has %v", want, env)
		}
	}
}

// TestPSReportLaunchEnvHandsTheRecordedSpatialOverrideToAnSDLStart: an SDL
// emulator on the same card still gets the pair, with the exact values the
// report recorded — so the withhold above is a decision about the program, not
// the spatial route being off.
func TestPSReportLaunchEnvHandsTheRecordedSpatialOverrideToAnSDLStart(t *testing.T) {
	card := newPSReportCard(t, nil)
	spatialALSAForTest(t)

	cmd := psReportChild(t, card.sdl, card.rom)
	if spatialLaunchRunsRetroArch(cmd) {
		t.Fatalf("%s was read as a RetroArch start; the control is an SDL emulator", filepath.Base(card.sdl))
	}
	env := spatialChildEnv(cmd, psReportBaseEnv())

	if v, set := childEnvLookup(env, "ALSA_CONFIG_PATH"); !set || v != psReportSpatialPath {
		t.Fatalf("the SDL start's ALSA_CONFIG_PATH is %q (set=%v), want %q", v, set, psReportSpatialPath)
	}
	if v, set := childEnvLookup(env, "AUDIODEV"); !set || v != "jhspatial" {
		t.Fatalf("the SDL start's AUDIODEV is %q (set=%v), want jhspatial", v, set)
	}
	// Adding the recorded pair back to the base list is exactly the list the
	// report shows: the fixture's environment is the recorded one, not a stand-in.
	rest := envWithoutRecordedSpatialPair(env)
	base := envSet(psReportBaseEnv())
	for _, kv := range rest {
		if !base[kv] {
			t.Fatalf("the child environment gained %q, which the report did not record", kv)
		}
	}
	for _, kv := range psReportBaseEnv() {
		if !envSet(rest)[kv] {
			t.Fatalf("the child environment lost %q, which the report recorded", kv)
		}
	}
}
