package main

// frameskip_probe_test.go — the governor's own measurement, end to end.
//
// The probe no longer counts /dev/fb0's page flips: it asks RetroArch's command
// port for its pace, which works on ARMSX2's Vulkan output and on a KMS/DRM
// panel. This test runs the production hook (prepareFrameskipProbe) against a
// fake RetroArch whose GET_STATUS answers are one frame apart at the mission's
// 2.39 FPS, and then the next launch's own decision. No reading is written by
// hand: the probe saves the reading under its key, a cancelled probe saves
// nothing and raises no toast, and an older full-speed record does not hide a
// short session's fresh reading. A newer full-speed look still wins.

import (
	"encoding/json"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeRetroArchPace is a RetroArch command port that answers GET_STATUS
// PLAYING one frame apart at fps. Its answers are the production probe's only
// input.
func fakeRetroArchPace(t *testing.T, fps float64) int {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	delay := time.Duration(float64(time.Second) / fps)
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if !strings.Contains(string(buf[:n]), "GET_STATUS") {
				continue
			}
			time.Sleep(delay)
			_, _ = conn.WriteToUDP([]byte("GET_STATUS PLAYING ps2,game.iso,crc32=00000000"), addr)
		}
	}()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

func activeShaderSpeedRun(t *testing.T) *shaderSpeedRun {
	t.Helper()
	shaderSpeedStore.Lock()
	defer shaderSpeedStore.Unlock()
	return shaderSpeedStore.active
}

// waitShaderSpeedRun waits for a probe's goroutine to return. A cancelled run
// may be inside one GET_STATUS wait; the fake port answers it promptly.
func waitShaderSpeedRun(t *testing.T, run *shaderSpeedRun) {
	t.Helper()
	if run == nil {
		return
	}
	select {
	case <-run.done:
	case <-time.After(6 * time.Second):
		t.Fatal("the measurement goroutine did not stop")
	}
}

func currentToastMessage() string {
	currentToastMu.Lock()
	defer currentToastMu.Unlock()
	return currentToast.Message
}

// TestFrameskipProbeMeasuresTheCommandPort gets a 2.39 FPS reading from the
// production probe without a framebuffer and without a seeded reading, shows a
// cancelled probe is silent, and has the next PS2 launch write the core's
// maximum cycle skip. The session is shorter than frameskipAutoMinRun: the exit
// log is not folded in, but the probe's fresh reading still outranks the
// hour-old full-speed record. A newer full-speed look then wins.
func TestFrameskipProbeMeasuresTheCommandPort(t *testing.T) {
	raScopeTestSetup(t)
	launcher, opt, _, raCfg := speedTestInstall(t)
	record := frameskipAutoTempStore(t)
	shaderPath := filepath.Join(t.TempDir(), "shader-speed.json")
	prevPath := shaderSpeedPath
	shaderSpeedPath = func() string { return shaderPath }
	t.Cleanup(func() { shaderSpeedPath = prevPath })
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = clockConfig(raTuneConsoleKey(ps2SystemName, "speed"), emuSpeedFast)
	game := speedTestPS2Game(opt)

	// An older released record at full speed: the fresh reading must beat it
	// even though this session is too short for frameskipAutoMeasure's log.
	raw, err := json.Marshal(map[string]frameskipAutoState{frameskipAutoKey(game.Path): {
		Engaged: false, FPS: 60, Target: 60, At: time.Now().Add(-time.Hour),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	// The fake RetroArch answers one frame apart at the reported 2.39 FPS.
	port := fakeRetroArchPace(t, 2.39)
	raScopeWrite(t, raCfg, "global_core_options = \"false\"\nnetwork_cmd_port = \""+strconv.Itoa(port)+"\"\n")

	// The game owns the screen for the probe's checks. The probe starts
	// measuring at once rather than after its real loading wait; every run is
	// waited for before those knobs go back.
	runningGameChildren.Store(1)
	t.Cleanup(func() { runningGameChildren.Store(0) })
	shaderSpeedStore.Lock()
	prevStart, prevEvery := shaderSpeedProbeStart, shaderSpeedProbeEvery
	shaderSpeedProbeStart, shaderSpeedProbeEvery = 0, time.Hour
	shaderSpeedStore.Unlock()
	var runs []*shaderSpeedRun
	t.Cleanup(func() {
		shaderSpeedCancel()
		for _, r := range runs {
			if r == nil {
				continue
			}
			select {
			case <-r.done:
			case <-time.After(6 * time.Second):
			}
		}
		shaderSpeedStore.Lock()
		shaderSpeedProbeStart, shaderSpeedProbeEvery = prevStart, prevEvery
		shaderSpeedStore.Unlock()
	})
	toastBefore := currentToastMessage()

	// A cancelled probe saves nothing and says nothing.
	prepareFrameskipProbe(launcher, game)
	first := activeShaderSpeedRun(t)
	runs = append(runs, first)
	if first == nil || !first.quiet || first.mode != frameskipProbeMode ||
		first.key != frameskipProbeKey(game.Path) || first.port != port {
		t.Fatalf("the production launch did not start the quiet command-port probe: %+v", first)
	}
	shaderSpeedCancel()
	waitShaderSpeedRun(t, first)
	if r, ok := shaderSpeedCached(frameskipProbeKey(game.Path)); ok && r.Available {
		t.Fatalf("a cancelled probe saved a reading: %+v", r)
	}
	if got := currentToastMessage(); got != toastBefore {
		t.Fatalf("a cancelled probe raised a toast: %q", got)
	}

	// The real probe: the production hook, a fake RetroArch's pace, and its
	// own key in data/shader-speed.json.
	prepareFrameskipProbe(launcher, game)
	second := activeShaderSpeedRun(t)
	runs = append(runs, second)
	if second == nil || second.port != port {
		t.Fatalf("the production launch did not start the probe again: %+v", second)
	}
	deadline := time.Now().Add(8 * time.Second)
	var reading shaderSpeedResult
	for {
		if r, ok := shaderSpeedCached(frameskipProbeKey(game.Path)); ok && r.Available {
			reading = r
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the production probe did not save a reading from the command port")
		}
		time.Sleep(25 * time.Millisecond)
	}
	if reading.Method != "ping" || reading.Mode != frameskipProbeMode {
		t.Fatalf("the probe's reading is %+v, want a ping under %q", reading, frameskipProbeMode)
	}
	if math.Abs(reading.FPS-2.39) > 0.35 {
		t.Fatalf("the command port's pace read as %.2f FPS, want about 2.39", reading.FPS)
	}
	if reading.Target != 60 {
		t.Fatalf("the reading's target is %.0f, want 60", reading.Target)
	}
	if got := currentToastMessage(); got != toastBefore {
		t.Fatalf("the quiet probe raised a toast: %q", got)
	}
	shaderSpeedCancel()
	waitShaderSpeedRun(t, second)

	// A session under frameskipAutoMinRun: the exit measurement refuses to
	// fold the log into the record, but the probe's reading is already there
	// and is newer than the hour-old full-speed record.
	frameskipAutoMeasure(game, launcher, frameskipAutoLog(t, 2.39), 5*time.Second)
	if got := frameskipAutoLevel(game.Path); got != frameskipAutoLevels {
		t.Fatalf("the short session's fresh 2.39 FPS reading gave level %d, want %d", got, frameskipAutoLevels)
	}

	// The next launch writes the core's maximum cycle skip.
	productionLaunchSteps(launcher, game)
	if got, _ := raConfigGet(raScopeRead(t, opt), "armsx2_ee_cycle_skip"); got != "maximum" {
		t.Fatalf("the next PS2 launch left cycle skip = %q, want maximum", got)
	}
	raScopeRestoreNow(t)

	// A newer full-speed look is the newest word and takes the level back to
	// none (the record was released, so this is not the two-run release).
	shaderSpeedSave(game.Path, shaderSpeedResult{
		Mode: "scanlines", FPS: 60, Target: 60, Available: true, Method: "frames",
		At: time.Now().Add(time.Minute),
	})
	if got := frameskipAutoLevel(game.Path); got != 0 {
		t.Fatalf("a newer full-speed look left level %d, want 0", got)
	}
}
