package main

// spatial_alsa_sink_test.go — the honest fallback JH-TCCM73 needed: the route
// is handed to a game only when the output a launch ends in opens through it.
//
// The probe used to prove the plugin chain only to ALSA's "null" PCM, which
// says nothing about the card's own output. A port then got
// AUDIODEV=jhspatial and ALSA_CONFIG_PATH pointing at a chain whose last PCM
// could not open, and it stopped right after its window opened (Openmrac,
// JH-TCCM73). The probe now opens a chain shaped like a launch's, ending in
// the PCM the launch would use, and a failure takes the route away from every
// child: they play through the firmware's own default, as they did before
// spatial audio existed.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSpatialALSASinkAnswer(t *testing.T) {
	if ok, why, passing := spatialALSASinkAnswer(nil, "the speakers"); !ok || why != "" || passing {
		t.Fatalf("a chain that opened answered ok=%v why=%q passing=%v", ok, why, passing)
	}
	ok, why, passing := spatialALSASinkAnswer(errors.New("ALSA lib pcm.c: cannot open slave"), "the system default (defined in /etc/asound.conf; SDL programs only)")
	if ok {
		t.Fatal("an output that did not open was still offered to games")
	}
	for _, want := range []string{"the output a launch ends in", "the system default", "cannot open slave"} {
		if !strings.Contains(why, want) {
			t.Errorf("the reason does not say %q: %q", want, why)
		}
	}
	if passing {
		t.Error("an output that cannot open was called a passing failure to retry")
	}
	// A device another program holds right now may open later: the probe
	// tries again after its interval instead of giving the route up for the run.
	for _, msg := range []string{"Device or resource busy", "device is in use", "temporarily unavailable"} {
		if _, _, again := spatialALSASinkAnswer(errors.New(msg), "the speakers"); !again {
			t.Errorf("%q was not marked worth another try", msg)
		}
	}
}

// TestPortKeepsTheFirmwareDefaultWhenTheOutputDoesNotOpen: a port is the child
// JH-TCCM73 started (a shell script, not RetroArch). When the output probe
// failed, the launch must hand it neither AUDIODEV nor ALSA_CONFIG_PATH, and
// must not even write the launch's ALSA files.
func TestPortKeepsTheFirmwareDefaultWhenTheOutputDoesNotOpen(t *testing.T) {
	prevApplies, prevState, prevConf := spatialRouteAppliesFor, spatialRouteStateFor, spatialLaunchConfFor
	prevSettings := spatialSettingsLive.Load()
	t.Cleanup(func() {
		spatialRouteAppliesFor, spatialRouteStateFor, spatialLaunchConfFor = prevApplies, prevState, prevConf
		spatialSettingsLive.Store(prevSettings)
	})
	spatialRouteAppliesFor = func() bool { return true }
	// The answer the probe gives when the launch's output does not open.
	spatialRouteStateFor = func() (bool, string, bool) {
		ok, why, _ := spatialALSASinkAnswer(errors.New("ALSA lib pcm.c: cannot open slave"), "the system default")
		return ok, why, true
	}
	spatialLaunchConfFor = func(mode, room int, strength float64) (string, error) {
		t.Fatal("the launch wrote spatial files although the output did not open")
		return "", nil
	}
	spatialSettingsLive.Store(&spatialSettings{Mode: "headphones", Strength: 0.5, Room: "medium", Games: true})
	spatialDSPArm("")

	dir := t.TempDir()
	script := filepath.Join(dir, "Openmrac.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\n./openmrac-es2.${DEVICE_ARCH} ./openmrac.dat --skip-settings\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := &exec.Cmd{Path: "sh", Args: []string{"sh", script}, Dir: dir}
	if spatialLaunchRunsRetroArch(cmd) {
		t.Fatal("the port script was read as RetroArch; this test is about an SDL port")
	}
	// The firmware's own launch environment for a port (the report's header,
	// with the pair JukaHub used to add).
	base := []string{
		"HOME=/",
		"PATH=/usr/trimui/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"LD_LIBRARY_PATH=/usr/trimui/lib:/mnt/SDCARD/System/lib",
		"SDL_AUDIODRIVER=alsa",
	}

	env := spatialChildEnv(cmd, base)
	if v, set := childEnvLookup(env, "AUDIODEV"); set {
		t.Fatalf("the port was handed AUDIODEV=%s after the output probe failed", v)
	}
	if v, set := childEnvLookup(env, "ALSA_CONFIG_PATH"); set {
		t.Fatalf("the port was handed ALSA_CONFIG_PATH=%s after the output probe failed", v)
	}
	if !slices.Equal(env, base) {
		t.Fatalf("the port's environment changed: %q, want %q", env, base)
	}
}
