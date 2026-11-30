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
