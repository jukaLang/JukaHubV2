package main

// androidpak_mem_test.go — the AndroidPak memory pre-flight's decision, run
// rather than reasoned about.
//
// The card this comes from refused Penguin Dash five MiB short: "328 MiB
// available, launch needs ~333 MiB (staged 45 MiB + runtime 192 MiB, keeping
// 96 MiB for the hub itself)". The pre-flight has since measured headroom
// (MemAvailable plus the swap credit, memswap.go) and asked memFree for the
// room before refusing (androidpak.go); a launch within androidPakPreflightSlack
// of the floor now starts, the way the 2026-12-11 FlappyBird card did when the
// player chose Launch anyway. These tests execute that decision at the reported
// numbers, through the seams the /proc reads and the free-up hide behind
// (androidPakHeadroomMB, androidPakFreeRoom).

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeMemTestAPK writes an APK whose arm64 library declares size bytes, so
// the pre-flight measures the staged footprint the report had. The library is
// zeros, which deflate keeps to a few KB.
func writeMemTestAPK(t *testing.T, size int64) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mw, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatalf("create manifest entry: %v", err)
	}
	manifest := buildAXML(axTestManifest("com.example.penguindash", "Penguin Dash", false, "game"), false, false)
	if _, err := mw.Write(manifest); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	lib, err := zw.CreateHeader(&zip.FileHeader{Name: "lib/arm64-v8a/libgame.so", Method: zip.Deflate})
	if err != nil {
		t.Fatalf("create library entry: %v", err)
	}
	chunk := make([]byte, 1<<20)
	for left := size; left > 0; {
		n := int64(len(chunk))
		if left < n {
			n = left
		}
		if _, err := lib.Write(chunk[:n]); err != nil {
			t.Fatalf("write library: %v", err)
		}
		left -= n
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close APK zip: %v", err)
	}
	path := filepath.Join(t.TempDir(), "Penguin Dash.apk")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write APK: %v", err)
	}
	return path
}

// memTestMiB is the card's rendering of a byte figure (whole MiB, truncated),
// so a test can compare against the report's own numbers.
func memTestMiB(n int64) string {
	return fmt.Sprintf("%d MiB", n>>20)
}

// writeMemTestJavaAPK writes a Java-only APK with a classes.dex and no native
// library, so the pre-flight stages only its manifest — the FlappyBird card's
// "staged 0 MiB".
func writeMemTestJavaAPK(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mw, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatalf("create manifest entry: %v", err)
	}
	manifest := buildAXML(axTestManifest("com.example.flappybird", "FlappyBird", true, ""), false, false)
	if _, err := mw.Write(manifest); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	dex, err := zw.Create("classes.dex")
	if err != nil {
		t.Fatalf("create dex entry: %v", err)
	}
	if _, err := dex.Write([]byte("dex\n035\x00")); err != nil {
		t.Fatalf("write dex: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close APK zip: %v", err)
	}
	path := filepath.Join(t.TempDir(), "FlappyBird.apk")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write APK: %v", err)
	}
	return path
}

// withAndroidPakMemSeams swaps the pre-flight's side effects for one test:
// headroom answers the given MiB figures in order (the last repeats) and the
// free-up records each ask. It returns the recorded asks.
func withAndroidPakMemSeams(t *testing.T, headroom []uint64, freeOK bool) func() []uint64 {
	t.Helper()
	prevHeadroom, prevFree := androidPakHeadroomMB, androidPakFreeRoom
	asked := []uint64{}
	reads := 0
	androidPakHeadroomMB = func(uint64) uint64 {
		if len(headroom) == 0 {
			return 0
		}
		i := reads
		if i >= len(headroom) {
			i = len(headroom) - 1
		}
		reads++
		return headroom[i]
	}
	androidPakFreeRoom = func(_ context.Context, needMB uint64) bool {
		asked = append(asked, needMB)
		return freeOK
	}
	t.Cleanup(func() { androidPakHeadroomMB, androidPakFreeRoom = prevHeadroom, prevFree })
	return func() []uint64 { return asked }
}

// TestAndroidPakPreflightReportedBoundary is the card's launch, decision by
// decision: 45 MiB staged against the 192 MiB runtime budget and the 96 MiB
// hub reserve, with 328 MiB free.
func TestAndroidPakPreflightReportedBoundary(t *testing.T) {
	apk := writeMemTestAPK(t, 45<<20)
	libs, err := inspectAndroidPak(apk, "")
	if err != nil {
		t.Fatalf("triage the test APK: %v", err)
	}
	footprint, err := androidPakStageFootprint(apk, libs)
	if err != nil {
		t.Fatalf("measure the staged footprint: %v", err)
	}
	reserve := int64(androidPakHubReserve)
	floor := androidPakPreflightFloor(footprint, reserve)
	need := androidPakPreflightMB(floor)

	// The card's own figures have to survive the round trip: "staged 45 MiB"
	// and "needs ~333 MiB" (45 + 192 + 96).
	if staged := footprint >> 20; staged != 45 {
		t.Fatalf("staged footprint = %d MiB, want the report's 45 MiB", staged)
	}
	if shown := memTestMiB(floor); shown != "333 MiB" {
		t.Fatalf("floor = %s, want the card's ~333 MiB", shown)
	}
	t.Logf("the reported case: staged %s + runtime %s + reserve %s = floor %s; the free-up asks for %d MiB",
		memTestMiB(footprint), memTestMiB(androidPakRuntimeOverhead), memTestMiB(reserve), memTestMiB(floor), need)

	// The pre-flight lets a launch proceed when meminfo cannot be read at all
	// (Windows has no /proc/meminfo), so the decision these cases exercise is
	// only reached with a readable one: give it the report's reading. The
	// headroom above it still comes from the seam, since memHeadroomMB reads
	// this machine's /proc.
	meminfo := filepath.Join(t.TempDir(), "meminfo")
	if err := os.WriteFile(meminfo, []byte("MemTotal:        1012340 kB\nMemAvailable:     335872 kB\n"), 0o644); err != nil {
		t.Fatalf("write meminfo: %v", err)
	}
	prevMeminfo := androidPakMemInfoPath
	androidPakMemInfoPath = meminfo
	t.Cleanup(func() { androidPakMemInfoPath = prevMeminfo })
	// The reported floors are the default reserve; a developer's environment
	// must not change what these cases measure.
	t.Setenv("JUKAHUB_ANDROIDPAK_MEM_RESERVE_MB", "")

	t.Run("328 MiB free, and the free-up finds the room: the launch is admitted", func(t *testing.T) {
		asks := withAndroidPakMemSeams(t, []uint64{328, 512}, true)
		if err := androidPakPreflight(apk, libs, false); err != nil {
			t.Fatalf("refused a launch whose free-up found the room: %v", err)
		}
		if got := asks(); len(got) != 1 || got[0] != need {
			t.Fatalf("free-up asks = %v, want exactly one ask of %d MiB", got, need)
		}
	})

	t.Run("the FlappyBird cards: 263 MiB and 269 MiB against the 289 MiB need start", func(t *testing.T) {
		java := writeMemTestJavaAPK(t)
		javaLibs, err := inspectAndroidPak(java, "")
		if err != nil {
			t.Fatalf("triage the Java-only test APK: %v", err)
		}
		if !javaLibs.Java {
			t.Fatalf("the test APK was not read as Java-only: %+v", javaLibs)
		}
		javaFootprint, err := androidPakStageFootprint(java, javaLibs)
		if err != nil {
			t.Fatalf("measure the Java-only footprint: %v", err)
		}
		if javaFootprint >= 1<<20 {
			t.Fatalf("the Java-only stage = %d bytes, want under the report's 1 MiB", javaFootprint)
		}
		javaNeed := androidPakPreflightMB(androidPakPreflightFloor(javaFootprint, androidPakHubReserveBytes()))
		if javaNeed != 289 {
			t.Fatalf("the FlappyBird need = %d MiB, want the report's 289", javaNeed)
		}
		for _, tc := range []struct {
			name string
			free uint64
		}{
			{"the forced start: 263 MiB", 263},
			{"the filed card: 269 MiB", 269},
		} {
			t.Run(tc.name, func(t *testing.T) {
				asks := withAndroidPakMemSeams(t, []uint64{tc.free, tc.free}, false)
				if err := androidPakPreflight(java, javaLibs, false); err != nil {
					t.Fatalf("%s was refused: %v", tc.name, err)
				}
				if got := asks(); len(got) != 1 || got[0] != javaNeed {
					t.Fatalf("free-up asks = %v, want exactly one ask of %d MiB", got, javaNeed)
				}
			})
		}
		t.Run("one MiB under the measured start: 262 MiB is refused", func(t *testing.T) {
			asks := withAndroidPakMemSeams(t, []uint64{262, 262}, false)
			if err := androidPakPreflight(java, javaLibs, false); err == nil {
				t.Fatal("262 MiB, one MiB under the measured start, was admitted")
			}
			if got := asks(); len(got) != 1 {
				t.Fatalf("free-up asks = %v, want one ask before the refusal", got)
			}
		})
	})

	t.Run("a native game 34 MiB short: refused only once the free-up ran, reporting what it found", func(t *testing.T) {
		asks := withAndroidPakMemSeams(t, []uint64{328, 300}, false)
		err := androidPakPreflight(apk, libs, false)
		if err == nil {
			t.Fatal("a launch still short after freeing was not refused")
		}
		if got := asks(); len(got) != 1 {
			t.Fatalf("free-up ran %d times, want once — before the refusal", len(got))
		}
		msg := err.Error()
		for _, want := range []string{
			"300 MiB free", // the headroom after the attempt, not the 328 read first
			"launch needs ~333 MiB",
			"staged 45 MiB",
			"runtime 192 MiB",
			"keeping 96 MiB for the hub itself",
			"JukaHub already freed what it could",
		} {
			if !strings.Contains(msg, want) {
				t.Fatalf("refusal %q does not contain %q", msg, want)
			}
		}
		if strings.Contains(msg, "328 MiB free") {
			t.Fatalf("refusal reports the pre-attempt headroom instead of the post-attempt one: %q", msg)
		}

		// The launch-failure card this was filed from: its category resolves to
		// the memory advice, not the generic launcher one, and the numbers in
		// its text are the headroom measure's.
		var cause *launchFailureCause
		if !errors.As(err, &cause) || cause.kind != launchFailureMemory {
			t.Fatalf("error %v is not categorised launchFailureMemory", err)
		}
		fix := launchFailureSuggestion(err)
		if !strings.Contains(fix, "Free memory") || strings.Contains(fix, "Reinstall the emulator") {
			t.Fatalf("card suggestion = %q, want the memory fix, not the launcher advice", fix)
		}
	})

	t.Run("room already there: nothing is given up for it", func(t *testing.T) {
		asks := withAndroidPakMemSeams(t, []uint64{500}, false)
		if err := androidPakPreflight(apk, libs, false); err != nil {
			t.Fatalf("refused a launch with 500 MiB free: %v", err)
		}
		if got := asks(); len(got) != 0 {
			t.Fatalf("freed memory for a launch that already fit: asks = %v", got)
		}
	})

	t.Run("Launch anyway: the player's choice starts it without another free-up", func(t *testing.T) {
		asks := withAndroidPakMemSeams(t, []uint64{288, 288}, false)
		if err := androidPakPreflight(apk, libs, true); err != nil {
			t.Fatalf("the card's Launch anyway was refused: %v", err)
		}
		if got := asks(); len(got) != 0 {
			t.Fatalf("spent the free-up on a launch already chosen to go ahead: asks = %v", got)
		}
	})

	t.Run("JUKAHUB_ANDROIDPAK_MEM_RESERVE_MB=0 still opts out", func(t *testing.T) {
		t.Setenv("JUKAHUB_ANDROIDPAK_MEM_RESERVE_MB", "0")
		asks := withAndroidPakMemSeams(t, []uint64{0, 0}, false)
		if err := androidPakPreflight(apk, libs, false); err != nil {
			t.Fatalf("the documented opt-out was refused: %v", err)
		}
		if got := asks(); len(got) != 0 {
			t.Fatalf("freed memory for an opted-out launch: asks = %v", got)
		}
	})

	t.Run("no meminfo: the launch proceeds", func(t *testing.T) {
		prev := androidPakMemInfoPath
		androidPakMemInfoPath = filepath.Join(t.TempDir(), "meminfo")
		t.Cleanup(func() { androidPakMemInfoPath = prev })
		asks := withAndroidPakMemSeams(t, []uint64{0, 0}, false)
		if err := androidPakPreflight(apk, libs, false); err != nil {
			t.Fatalf("a launch with no readable meminfo was refused: %v", err)
		}
		if got := asks(); len(got) != 0 {
			t.Fatalf("freed memory without a memory reading: asks = %v", got)
		}
	})
}

// TestAndroidPakHeadroomOnReportedDevice is the measure itself on the card's
// device: 328 MiB of MemAvailable with no swap is 328 MiB of headroom, and the
// same RAM with zram enabled is enough — which is why the pre-flight counts the
// swap credit the way every other start gate does.
func TestAndroidPakHeadroomOnReportedDevice(t *testing.T) {
	// A 1 GB handheld at the moment of the report: 328 MiB available and 96
	// MiB of inactive anonymous pages that swap could take.
	info := parseProcMeminfo([]byte("MemTotal:        1012340 kB\n" +
		"MemFree:           41200 kB\n" +
		"MemAvailable:     335872 kB\n" +
		"Inactive(anon):    98304 kB\n"))
	need := uint64(334) // the floor above, in the MiB the free-up counts
	if got := info.MemAvail / 1024; got != 328 {
		t.Fatalf("MemAvailable = %d MiB, want the report's 328 MiB", got)
	}
	headroom := func(zramFreeKB, otherFreeKB uint64) uint64 {
		return info.MemAvail/1024 + memSwapCreditMB(info, zramFreeKB, otherFreeKB, need)
	}
	if got := headroom(0, 0); got != 328 {
		t.Fatalf("headroom without swap = %d MiB, want 328: the raw figure must not be pessimistic", got)
	}
	// 96 MiB of inactive pages in 200 MiB of free zram: a third of them counts
	// (zram keeps what it takes compressed), so 32 MiB — past the floor, on
	// the same RAM that was refused with plain MemAvailable.
	if got := headroom(200<<10, 0); got != 328+32 {
		t.Fatalf("headroom with 200 MiB of free zram = %d MiB, want %d", got, 328+32)
	}
	if got := headroom(200<<10, 0); got < need {
		t.Fatalf("the reported launch would still be refused with swap on (%d MiB of headroom for %d MiB)", got, need)
	}
}
