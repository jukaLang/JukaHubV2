package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sessionpkg "jukahub/JukaHub/internal/session"
)

func resetSessionTestGlobals(t *testing.T) (markerPath string) {
	t.Helper()
	oldRoot := cpufreqRoot
	oldConfig := appConfig
	oldMarker := sessionMarkerPathFn
	oldNotif := sessionNotifMuted.Swap(false)
	oldRec := sessionRecMuted.Swap(false)
	sessionPolicy.mu.Lock()
	oldTimeout, oldSuspend := sessionPolicy.screenTimeout, sessionPolicy.suspendPolicy
	sessionPolicy.screenTimeout, sessionPolicy.suspendPolicy = "", ""
	sessionPolicy.mu.Unlock()
	sessionSvc.mu.Lock()
	oldPaused := map[string]bool{}
	for k, v := range sessionSvc.paused {
		oldPaused[k] = v
	}
	for k := range sessionSvc.paused {
		sessionSvc.paused[k] = false
	}
	sessionSvc.mu.Unlock()
	sessionGameOverrides.mu.Lock()
	oldHooks := append([]sessionGameProfileOverrideFunc(nil), sessionGameOverrides.hooks...)
	sessionGameOverrides.hooks = nil
	sessionGameOverrides.mu.Unlock()
	sessionManagerState.mu.Lock()
	oldMgr := sessionManagerState.m
	sessionManagerState.m = nil
	sessionManagerState.mu.Unlock()
	sessionMediaCheckAt = time.Time{}

	dir := t.TempDir()
	cpufreq := filepath.Join(dir, "sys", "cpu0", "cpufreq")
	if err := os.MkdirAll(cpufreq, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cpufreq, "scaling_governor"), []byte("powersave\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cpufreq, "scaling_available_governors"), []byte("powersave schedutil ondemand performance\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cpufreqRoot = filepath.Join(dir, "sys")
	markerPath = filepath.Join(dir, "session-state.json")
	sessionMarkerPathFn = func() string { return markerPath }
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	appConfig = cfg

	t.Cleanup(func() {
		cpufreqRoot = oldRoot
		appConfig = oldConfig
		sessionMarkerPathFn = oldMarker
		sessionNotifMuted.Store(oldNotif)
		sessionRecMuted.Store(oldRec)
		sessionPolicy.mu.Lock()
		sessionPolicy.screenTimeout, sessionPolicy.suspendPolicy = oldTimeout, oldSuspend
		sessionPolicy.mu.Unlock()
		sessionSvc.mu.Lock()
		sessionSvc.paused = oldPaused
		sessionSvc.mu.Unlock()
		sessionGameOverrides.mu.Lock()
		sessionGameOverrides.hooks = oldHooks
		sessionGameOverrides.mu.Unlock()
		sessionManagerState.mu.Lock()
		sessionManagerState.m = oldMgr
		sessionManagerState.mu.Unlock()
	})
	return markerPath
}

func sessionTestGovernor(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(cpufreqRoot, "cpu0", "cpufreq", "scaling_governor"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func TestGameModeMainIntegrationAppliesAndReversesWithFakeSysfs(t *testing.T) {
	markerPath := resetSessionTestGlobals(t)
	game := libraryGame{Path: "/roms/gba/Test.gba", Title: "Test", System: "GBA"}

	sessionGameStarted(game)
	if got := sessionTestGovernor(t); got != "performance" {
		t.Fatalf("governor in game = %q, want performance", got)
	}
	if !sessionNotificationsMuted() || !sessionRecordingMuted() {
		t.Fatal("game profile did not mute notifications and recording")
	}
	for _, svc := range []string{"indexing", "updates", "sync", "zeroconf"} {
		if !sessionServiceIsPaused(svc) {
			t.Errorf("service %s not paused by game profile", svc)
		}
	}
	if _, err := os.Stat(markerPath); err != nil {
		t.Fatalf("dirty marker missing during game: %v", err)
	}
	if !sessionSuspendBlocked() {
		t.Error("game profile did not block automatic suspend")
	}
	if _, never, ok := sessionScreenTimeoutOverride(); !ok || !never {
		t.Errorf("game screen timeout = never:%v ok:%v, want never", never, ok)
	}

	sessionGameExited(game)
	if got := sessionTestGovernor(t); got != "powersave" {
		t.Fatalf("governor after game = %q, want powersave", got)
	}
	if sessionNotificationsMuted() || sessionRecordingMuted() {
		t.Fatal("game profile mutes not reversed")
	}
	for _, svc := range []string{"indexing", "updates", "sync", "zeroconf"} {
		if sessionServiceIsPaused(svc) {
			t.Errorf("service %s still paused after game", svc)
		}
	}
	if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
		t.Fatalf("marker left after clean game exit: %v", err)
	}
	if sessionSuspendBlocked() {
		t.Error("suspend policy still blocked after browse")
	}
	m := sessionManagerFor(appConfig)
	if m.Active() != sessionpkg.ProfileBrowse {
		t.Errorf("active = %q, want browse", m.Active())
	}
	snap := m.Snapshot()
	if len(snap.LastUndo) == 0 || !strings.Contains(strings.Join(snap.LastUndo, ","), "mute_recording") {
		t.Errorf("last undo set = %v, want game actions", snap.LastUndo)
	}
	diag := DiagnosticsText(appConfig)
	for _, want := range []string{"Session      : active=browse", "Session acts :", "Session undo :"} {
		if !strings.Contains(diag, want) {
			t.Errorf("diagnostics missing %q:\n%s", want, diag)
		}
	}
	if !strings.Contains(diag, "mute_recording=true") {
		t.Errorf("diagnostics does not show last undo set:\n%s", diag)
	}
}

func TestGameModeStartupReconcilesDirtyMarkerToBrowse(t *testing.T) {
	markerPath := resetSessionTestGlobals(t)
	game := libraryGame{Path: "/roms/psp/Test.iso", Title: "Test", System: "PSP"}
	sessionGameStarted(game)
	if got := sessionTestGovernor(t); got != "performance" {
		t.Fatalf("governor before simulated crash = %q", got)
	}
	// Simulate a crash: forget the manager without calling the exit hook and
	// leave the marker in place, then start a fresh manager.
	sessionManagerState.mu.Lock()
	sessionManagerState.m = nil
	sessionManagerState.mu.Unlock()
	if _, err := os.Stat(markerPath); err != nil {
		t.Fatalf("marker not left by crashed session: %v", err)
	}
	sessionStartup(appConfig)
	if got := sessionTestGovernor(t); got != "powersave" {
		t.Fatalf("governor after startup reconcile = %q, want powersave", got)
	}
	if sessionNotificationsMuted() || sessionRecordingMuted() {
		t.Error("startup reconcile did not clear mutes")
	}
	for _, svc := range []string{"indexing", "updates", "sync", "zeroconf"} {
		if sessionServiceIsPaused(svc) {
			t.Errorf("service %s still paused after startup reconcile", svc)
		}
	}
	if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
		t.Fatalf("marker left after startup reconcile: %v", err)
	}
	if m := sessionManagerFor(appConfig); m.Active() != sessionpkg.ProfileBrowse {
		t.Errorf("active = %q, want browse", m.Active())
	}
}

func TestGameModeToggleAndPerGameOverrideHook(t *testing.T) {
	resetSessionTestGlobals(t)
	game := libraryGame{Path: "/roms/snes/Test.sfc", Title: "Test", System: "SNES"}

	row := sessionGameModeSettingsRow()
	row.Set(appConfig, false)
	if sessionGameModeEnabled(appConfig) {
		t.Fatal("Game Mode toggle off not stored")
	}
	sessionGameStarted(game)
	if m := sessionManagerFor(appConfig); m.Active() != sessionpkg.ProfileBrowse {
		t.Fatalf("Game Mode off still entered %q", m.Active())
	}

	row.Set(appConfig, true)
	sessionRegisterGameProfileOverride(func(g libraryGame) (string, bool) {
		if g.Path == game.Path {
			return sessionpkg.ProfileMedia, true
		}
		return "", false
	})
	sessionGameStarted(game)
	if m := sessionManagerFor(appConfig); m.Active() != sessionpkg.ProfileMedia {
		t.Fatalf("per-game override yielded %q, want media", m.Active())
	}
	// Restore for cleanup.
	if g := sessionManagerFor(appConfig); g.Active() != sessionpkg.ProfileBrowse {
		if err := g.Enter(sessionpkg.ProfileBrowse); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGameModeProfilesReadFromExistingConfigFormat(t *testing.T) {
	resetSessionTestGlobals(t)
	appConfig.Variables.Custom[sessionpkg.ServicesKey] = map[string]interface{}{
		"profiles": map[string]interface{}{
			"game": map[string]interface{}{
				"actions": []interface{}{
					map[string]interface{}{"kind": "cpu_governor", "value": "performance"},
				},
			},
		},
	}
	m := sessionManagerFor(appConfig)
	if m == nil {
		t.Fatal("manager nil")
	}
	p := m.Profiles()
	if len(p[sessionpkg.ProfileGame].Actions) != 1 || p[sessionpkg.ProfileGame].Actions[0].Kind != "cpu_governor" {
		t.Fatalf("config profile override not used: %+v", p[sessionpkg.ProfileGame])
	}
	if len(p[sessionpkg.ProfileBrowse].Actions) == 0 {
		t.Fatal("missing browse default after partial config override")
	}
}
