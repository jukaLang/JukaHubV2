package main

// androidatl_test.go — the Android Translation Layer launch path and the
// shared pre-launch notice that offers it. The fake "ATL" here is a recording
// stub for the spawn seam: JukaHub ships no translation layer, so what is
// proven is the decision, the announcement and the exact argv handed to ATL —
// not an Android app on screen.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestATLCommandLineActivityAndDetection(t *testing.T) {
	if got := atlActivityArg("com.liskovsoft.smarttubetv.browser.MainActivity"); got != "com/liskovsoft/smarttubetv/browser/MainActivity" {
		t.Fatalf("activity argument %q, want dots as slashes", got)
	}
	if got := atlActivityArg("   "); got != "" {
		t.Fatalf("blank launcher produced %q, want no -l flag", got)
	}
	bin, args := atlCommandLine("/x/atl", "/card/App.apk", "org.example.Main")
	if bin != "/x/atl" {
		t.Fatalf("binary %q", bin)
	}
	if got := strings.Join(args, " "); got != "/card/App.apk -l org/example/Main" {
		t.Fatalf("argv %q, want ATL's own <apk> -l <activity> form", got)
	}
	_, args = atlCommandLine("/x/atl", "/card/App.apk", "")
	if got := strings.Join(args, " "); got != "/card/App.apk" {
		t.Fatalf("argv without a launcher %q, want the APK alone", got)
	}

	// JUKAHUB_ATL pointing at nothing means "no ATL", not a PATH fallback.
	t.Setenv("JUKAHUB_ATL", filepath.Join(t.TempDir(), "missing", atlBinaryName))
	if got := atlRuntimeFind(); got != "" {
		t.Fatalf("a missing JUKAHUB_ATL resolved to %q", got)
	}
}

func TestATLFromLibraryAndStoreSheets(t *testing.T) {
	atlDir := t.TempDir()
	atl := filepath.Join(atlDir, atlBinaryName)
	if err := os.WriteFile(atl, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JUKAHUB_ATL", atl)
	if got := atlRuntimeFind(); got != atl {
		t.Fatalf("JUKAHUB_ATL resolved to %q, want %q", got, atl)
	}
	// A Linux desktop with a window system: the tests run on hosts without
	// one (and on Windows at all), so the display check is stood in for.
	prevDisplay := atlDisplayStack
	atlDisplayStack = func() bool { return true }
	t.Cleanup(func() { atlDisplayStack = prevDisplay })

	type call struct {
		atl  string
		args []string
		dir  string
	}
	var mu sync.Mutex
	var calls []call
	prevSpawn := atlSpawn
	atlSpawn = func(binary string, args []string, dir string) ([]byte, error) {
		mu.Lock()
		calls = append(calls, call{binary, append([]string(nil), args...), dir})
		mu.Unlock()
		return []byte("fake ATL started\n"), nil
	}
	t.Cleanup(func() {
		atlSpawn = prevSpawn
		tbxCloseSheet()
	})
	spawnCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(calls)
	}

	dir := t.TempDir()
	writeSmartTubeFixtureAPK(t, dir, smartTubeFixturePackage, "SmartTube")
	info := scanFixture(t, dir, "smarttube.apk")
	profile, err := apkStoreBuildProfile(info, []string{dir})
	if err != nil {
		t.Fatalf("build the SmartTube profile: %v", err)
	}

	config := &Config{Scenes: []SceneConfig{{Name: apkStoreSceneName}}}
	tbxCloseSheet()
	started := false
	if !apkStoreLaunchAsk(config, profile, func() { started = true }) {
		t.Fatal("the shared library/panel gate did not ask before launching a Java-tier APK")
	}
	if got := sheetButtonLabels(); got != "Close|Run with ATL|Start it anyway" {
		t.Fatalf("gate sheet buttons %q, want Close, Run with ATL and Start it anyway", got)
	}
	if !strings.Contains(tbxSheet.spec.body, atlLaunchNotice) {
		t.Fatalf("gate sheet does not say ATL can start it:\n%s", tbxSheet.spec.body)
	}
	if spawnCount() != 0 || started {
		t.Fatalf("something started before a button was pressed: spawns=%d started=%v", spawnCount(), started)
	}

	// Only the button starts it, with ATL's own argv.
	for _, b := range tbxSheet.spec.buttons {
		if b.label == "Run with ATL" {
			if b.run == nil {
				t.Fatal("Run with ATL has no action")
			}
			b.run()
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for spawnCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	got := append([]call(nil), calls...)
	mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("ATL spawns = %d, want exactly one after the press", len(got))
	}
	if got[0].atl != atl {
		t.Fatalf("spawned %q, want the found ATL %q", got[0].atl, atl)
	}
	wantArgv := info.Path + " -l " + atlActivityArg(info.Manifest.Launcher)
	if argv := strings.Join(got[0].args, " "); argv != wantArgv {
		t.Fatalf("ATL argv %q, want %q", argv, wantArgv)
	}
	if started {
		t.Fatal("Run with ATL also ran the AndroidRT startup path")
	}

	// The Store's APK sheet offers the same button and the same sentence.
	tbxCloseSheet()
	apkStoreOpenAPK(config, info)
	if !strings.Contains(sheetButtonLabels(), "Run with ATL") {
		t.Fatalf("the APK sheet does not offer Run with ATL: %q", sheetButtonLabels())
	}
	if !strings.Contains(tbxSheet.spec.body, atlLaunchNotice) {
		t.Fatalf("the APK sheet does not explain ATL:\n%s", tbxSheet.spec.body)
	}
}

// TestATLWithoutADisplayIsNotOffered is the handheld case: an ATL binary is
// present but the device has no Wayland or X11 (TrimUI's fbdev/PowerVR stack),
// so no button may be offered and the sheet says why and what does run Android.
func TestATLWithoutADisplayIsNotOffered(t *testing.T) {
	atlDir := t.TempDir()
	atl := filepath.Join(atlDir, atlBinaryName)
	if err := os.WriteFile(atl, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JUKAHUB_ATL", atl)
	prevDisplay := atlDisplayStack
	atlDisplayStack = func() bool { return false }
	t.Cleanup(func() { atlDisplayStack = prevDisplay; tbxCloseSheet() })

	if atlUsable() {
		t.Fatal("ATL was called usable without a display stack")
	}

	dir := t.TempDir()
	writeSmartTubeFixtureAPK(t, dir, smartTubeFixturePackage, "SmartTube")
	info := scanFixture(t, dir, "smarttube.apk")
	profile, err := apkStoreBuildProfile(info, []string{dir})
	if err != nil {
		t.Fatalf("build the SmartTube profile: %v", err)
	}

	config := &Config{Scenes: []SceneConfig{{Name: apkStoreSceneName}}}
	tbxCloseSheet()
	if !apkStoreLaunchAsk(config, profile, func() {}) {
		t.Fatal("the gate stopped asking for a Java-tier APK with ATL installed")
	}
	if got := sheetButtonLabels(); got != "Close|Start it anyway" {
		t.Fatalf("buttons %q, want no Run with ATL without a display stack", got)
	}
	if !strings.Contains(tbxSheet.spec.body, atlNoDisplayNotice) {
		t.Fatalf("gate sheet does not explain the missing display:\n%s", tbxSheet.spec.body)
	}

	tbxCloseSheet()
	apkStoreOpenAPK(config, info)
	if strings.Contains(sheetButtonLabels(), "Run with ATL") {
		t.Fatalf("the APK sheet offered Run with ATL without a display stack: %q", sheetButtonLabels())
	}
	if !strings.Contains(tbxSheet.spec.body, atlNoDisplayNotice) {
		t.Fatalf("APK sheet does not explain the missing display:\n%s", tbxSheet.spec.body)
	}
}

// sheetButtonLabels joins the open sheet's button labels with "|".
func sheetButtonLabels() string {
	labels := make([]string, len(tbxSheet.spec.buttons))
	for i, b := range tbxSheet.spec.buttons {
		labels[i] = b.label
	}
	return strings.Join(labels, "|")
}
