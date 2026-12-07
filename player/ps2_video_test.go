package main

// ps2_video_test.go — the ARMSX2 log reading the launch card trusts
// (ps2_video.go), against the log of a quit that was not a failed start.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file the core looks for and goes on without is not why a start failed.
// JH-N9PNBM's log had ARMSX2 probe its resources folder before booting
// Bust-A-Bloc, and the probe was read as "the core never drew": a quit after
// 2m55s opened a "didn't start" card.
func TestPs2LogProbeBeforeTheGameDoesNotCount(t *testing.T) {
	probe := "[libretro INFO] Failed to open ./.retroarch/system/pcsx2/resources/patches.zip: No such file"
	write := func(lines ...string) string {
		path := filepath.Join(t.TempDir(), "retroarch.log")
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if got := ps2LogLastLineUnplayed(write(probe, "[libretro INFO] Game changed: Bust-A-Bloc (serial SLES-51713, CRC 00000000)"), ps2ResourcesFailureLine); got != "" {
		t.Errorf("a probe the game booted after counted: %q", got)
	}
	if got := ps2LogLastLineUnplayed(write(probe, "PerfLog: 28.9 fps | EE 62% GS 75% VU 26% GPU 93% | frame 3496"), ps2ResourcesFailureLine); got != "" {
		t.Errorf("a probe the core played after counted: %q", got)
	}
	if got := ps2LogLastLineUnplayed(write(probe), ps2ResourcesFailureLine); got == "" {
		t.Error("a probe with nothing after it did not count")
	}
	if got := ps2LogLastLineUnplayed(write("[libretro INFO] Game changed: Bust-A-Bloc", probe), ps2ResourcesFailureLine); got == "" {
		t.Error("a probe after the game changed did not count")
	}
	// A core that never drew still counts the way ps2QuietFailure reads it.
	if got := ps2LogLastLine(write(probe, "[libretro INFO] Frontend refused Vulkan HW context; falling back to Null GS."), ps2NullGSLine); got == "" {
		t.Error("the Null GS fall back did not count")
	}
}

// A core that ended on its Null GS had no graphics API at all: the fall-back
// attempt at a context above it in the same log is not "this build needs
// desktop OpenGL", and the renderer — not the resources folder — is what the
// start card has to name. JH-CCTGN6: ARMSX2, a Vulkan core, ran 2m14s on a
// black screen, was called a desktop OpenGL build, was blacklisted for that,
// and the card sent the player to fetch the resources folder.
func TestPs2NullHostDeviceIsNotADesktopGLBuild(t *testing.T) {
	lines := []string{
		"[INFO] [Video]: Requesting OpenGL context, but RetroArch is compiled against OpenGLES.",
		"[libretro INFO] Font resource 'promptfont.otf' is missing, continuing without it.",
		"[libretro INFO] None Graphics Driver Info:",
		"[libretro INFO] Null host device (no graphics API)",
		"[libretro INFO] EE ARM64: Entering recompiled code (pc=0xBFC00000)",
	}
	if !ps2NullGSLine(lines[3]) || !ps2NullGSIn(lines) {
		t.Fatal("the Null GS device line was not read as the core with no graphics API")
	}
	if issue, ok := gameDiagGPULogIssue(lines); ok {
		t.Fatalf("a core on its Null GS was called a desktop OpenGL build: %+v", issue)
	}
	// Without that line the same refusal is still the desktop OpenGL finding.
	if _, ok := gameDiagGPULogIssue(lines[:2]); !ok {
		t.Fatal("a desktop OpenGL refusal with no Null GS was not reported")
	}
	// And the renderer line, not the font probe, is what ps2AfterGame reads.
	if line, resources := ps2AfterGameLine(ps2TestLog(t, lines...)); resources || !strings.Contains(line, "Null host device") {
		t.Fatalf("ps2AfterGameLine = %q, resources %v; want the Null host device line", line, resources)
	}
}

// ps2TestLog writes RetroArch log lines to a temporary file and returns it.
func ps2TestLog(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "retroarch.log")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
