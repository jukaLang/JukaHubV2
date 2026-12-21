package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSysfsBackend is a Backend backed by a small fake sysfs file (the CPU
// governor) and in-memory state for the other capabilities.
type fakeSysfsBackend struct {
	mu           sync.Mutex
	governorFile string
	logs         []string
	calls        []string
	undos        []string
	state        map[string]string

	// Capabilities and a failure injection.
	hasFan     bool
	hasLED     bool
	failOnKind string
	failErr    error
	skipKinds  map[string]bool
}

func newFakeSysfs(t *testing.T, governor string) (*fakeSysfsBackend, string) {
	t.Helper()
	dir := t.TempDir()
	cpufreq := filepath.Join(dir, "cpu0", "cpufreq")
	if err := os.MkdirAll(cpufreq, 0o755); err != nil {
		t.Fatal(err)
	}
	govPath := filepath.Join(cpufreq, "scaling_governor")
	if err := os.WriteFile(govPath, []byte(governor+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cpufreq, "scaling_available_governors"), []byte("powersave schedutil ondemand performance\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &fakeSysfsBackend{
		governorFile: govPath,
		state: map[string]string{
			"indexing": "active", "updates": "active", "sync": "active", "zeroconf": "active",
			"notifications": "unmuted", "recording": "enabled",
			"screen_timeout": "default", "suspend_policy": "allow",
			"led_mode": "on", "fan_profile": "auto",
		},
		hasFan: true, hasLED: true,
	}
	return b, dir
}

func (b *fakeSysfsBackend) ApplyAction(a Action) (func() error, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, SummarizeAction(a))
	if b.skipKinds[a.Kind] {
		return nil, fmt.Errorf("%s: %w", a.Kind, ErrUnsupported)
	}
	if b.failOnKind == a.Kind {
		if b.failErr != nil {
			return nil, b.failErr
		}
		return nil, errors.New("injected failure")
	}
	switch a.Kind {
	case ActionCPUGovernor:
		old, err := os.ReadFile(b.governorFile)
		if err != nil {
			return nil, ErrUnsupported
		}
		prev := strings.TrimSpace(string(old))
		want := a.Value
		switch want {
		case "battery":
			want = "powersave"
		case "balanced":
			want = "schedutil"
		}
		if prev == want {
			return nil, nil
		}
		if err := os.WriteFile(b.governorFile, []byte(want+"\n"), 0o644); err != nil {
			return nil, err
		}
		return func() error {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.undos = append(b.undos, SummarizeAction(a))
			return os.WriteFile(b.governorFile, []byte(prev+"\n"), 0o644)
		}, nil
	case ActionBackground:
		// Pause/resume the listed services in order.
		var undos []func() error
		for _, svc := range a.Services {
			key := svc
			if _, ok := b.state[key]; !ok {
				continue // missing capability/service: skip
			}
			want := "active"
			if strings.EqualFold(a.Value, "pause") {
				want = "paused"
			}
			prev := b.state[key]
			if prev == want {
				continue
			}
			b.state[key] = want
			svcCopy := svc
			prevCopy := prev
			undos = append(undos, func() error {
				b.mu.Lock()
				defer b.mu.Unlock()
				b.state[svcCopy] = prevCopy
				b.undos = append(b.undos, SummarizeAction(Action{Kind: "service:" + svcCopy}))
				return nil
			})
		}
		if len(undos) == 0 {
			return nil, nil
		}
		return func() error {
			for i := len(undos) - 1; i >= 0; i-- {
				if err := undos[i](); err != nil {
					return err
				}
			}
			return nil
		}, nil
	case ActionNotifications:
		return b.toggle(a, "notifications", "muted", "unmuted")
	case ActionRecording:
		return b.toggle(a, "recording", "muted", "enabled")
	case ActionScreenTimeout:
		return b.set(a, "screen_timeout")
	case ActionSuspendPolicy:
		return b.set(a, "suspend_policy")
	case ActionLEDMode:
		if !b.hasLED {
			return nil, fmt.Errorf("no LEDs: %w", ErrUnsupported)
		}
		if strings.EqualFold(a.Value, "default") || strings.EqualFold(a.Value, "auto") {
			return b.set(a, "led_mode", "on")
		}
		return b.set(a, "led_mode")
	case ActionFanProfile:
		if !b.hasFan {
			return nil, fmt.Errorf("no fan: %w", ErrUnsupported)
		}
		return b.set(a, "fan_profile")
	}
	return nil, fmt.Errorf("unknown action %q: %w", a.Kind, ErrUnsupported)
}

func (b *fakeSysfsBackend) toggle(a Action, key, on, off string) (func() error, error) {
	want := off
	if strings.EqualFold(a.Value, "true") {
		want = on
	}
	return b.set(a, key, want)
}

func (b *fakeSysfsBackend) set(a Action, key string, want ...string) (func() error, error) {
	target := a.Value
	if len(want) > 0 {
		target = want[0]
	}
	prev := b.state[key]
	if prev == target {
		return nil, nil
	}
	b.state[key] = target
	return func() error {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.state[key] = prev
		b.undos = append(b.undos, SummarizeAction(a))
		return nil
	}, nil
}

func newTestManager(t *testing.T, b Backend) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "session-state.json")
	m, err := New(Options{Backend: b, MarkerPath: marker})
	if err != nil {
		t.Fatal(err)
	}
	return m, marker
}

func TestEnterGameAppliesAllActionsAndReversesOnBrowse(t *testing.T) {
	b, _ := newFakeSysfs(t, "powersave")
	m, marker := newTestManager(t, b)

	if err := m.Enter(ProfileGame); err != nil {
		t.Fatalf("Enter(game): %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("marker missing while game is active: %v", err)
	}
	gov, _ := os.ReadFile(b.governorFile)
	if got := strings.TrimSpace(string(gov)); got != "performance" {
		t.Fatalf("governor = %q, want performance", got)
	}
	for _, svc := range []string{"indexing", "updates", "sync", "zeroconf"} {
		if b.state[svc] != "paused" {
			t.Errorf("service %s = %q, want paused", svc, b.state[svc])
		}
	}
	wantState := map[string]string{
		"notifications": "muted", "recording": "muted",
		"screen_timeout": "never", "suspend_policy": "block",
		"led_mode": "off", "fan_profile": "max",
	}
	for k, want := range wantState {
		if got := b.state[k]; got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if m.Active() != ProfileGame {
		t.Fatalf("active = %q, want game", m.Active())
	}
	wantCalls := []string{}
	for _, a := range DefaultProfiles()[ProfileGame].Actions {
		wantCalls = append(wantCalls, SummarizeAction(a))
	}
	if !reflect.DeepEqual(b.calls, wantCalls) {
		t.Errorf("apply order = %v, want %v", b.calls, wantCalls)
	}

	if err := m.Enter(ProfileBrowse); err != nil {
		t.Fatalf("Enter(browse): %v", err)
	}
	// Every game action must have been undone in reverse order.
	if len(b.undos) == 0 || b.undos[0] != wantCalls[len(wantCalls)-1] || b.undos[len(b.undos)-1] != wantCalls[0] {
		t.Fatalf("undo order = %v, want reverse of %v", b.undos, wantCalls)
	}
	for _, call := range wantCalls {
		if call == SummarizeAction(DefaultProfiles()[ProfileGame].Actions[1]) {
			continue // services action expands to one undo per service
		}
		found := false
		for _, u := range b.undos {
			if u == call {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("undo missing %q in %v", call, b.undos)
		}
	}
	for _, svc := range []string{"indexing", "updates", "sync", "zeroconf"} {
		if b.state[svc] != "active" {
			t.Errorf("service %s after undo = %q, want active", svc, b.state[svc])
		}
	}
	if b.state["notifications"] != "unmuted" || b.state["recording"] != "enabled" {
		t.Errorf("mutes not reversed: %v", b.state)
	}
	if b.state["fan_profile"] != "auto" || b.state["led_mode"] != "on" {
		t.Errorf("fan/LED not reversed: %v", b.state)
	}
	gov, _ = os.ReadFile(b.governorFile)
	if got := strings.TrimSpace(string(gov)); got != "powersave" {
		t.Fatalf("governor after undo = %q, want powersave", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker left after clean browse switch: %v", err)
	}
	snap := m.Snapshot()
	if snap.Active != ProfileBrowse {
		t.Errorf("active = %q, want browse", snap.Active)
	}
	// Last undo set is in reverse application order.
	reversed := make([]string, len(wantCalls))
	for i := range wantCalls {
		reversed[i] = wantCalls[len(wantCalls)-1-i]
	}
	if !reflect.DeepEqual(snap.LastUndo, reversed) {
		t.Errorf("last undo = %v, want %v", snap.LastUndo, reversed)
	}
}

func TestPartialFailureUnwindsAppliedAndReturnsError(t *testing.T) {
	b, _ := newFakeSysfs(t, "powersave")
	b.failOnKind = ActionFanProfile
	b.failErr = errors.New("fan write refused")
	m, marker := newTestManager(t, b)
	if err := m.Enter(ProfileGame); err == nil {
		t.Fatal("Enter(game) succeeded despite fan failure")
	} else if !strings.Contains(err.Error(), "fan write refused") {
		t.Fatalf("error = %v, want fan failure", err)
	}
	// Actions before fan_profile must be reversed, including the sysfs governor.
	gov, _ := os.ReadFile(b.governorFile)
	if got := strings.TrimSpace(string(gov)); got != "powersave" {
		t.Fatalf("governor after failed game = %q, want powersave", got)
	}
	if b.state["notifications"] != "unmuted" || b.state["recording"] != "enabled" || b.state["indexing"] != "active" {
		t.Errorf("state not unwound on failure: %v", b.state)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker left after successful failure unwind: %v", err)
	}
	if m.Active() != "" {
		t.Errorf("active = %q, want empty after failed entry", m.Active())
	}
	if len(m.Snapshot().LastUndo) == 0 {
		t.Error("last undo set empty after failure unwind")
	}
}

func TestMissingCapabilitiesAreSkippedAndLogged(t *testing.T) {
	b, _ := newFakeSysfs(t, "powersave")
	b.hasFan = false
	b.hasLED = false
	var logs []string
	m, err := New(Options{
		Backend:    b,
		MarkerPath: filepath.Join(t.TempDir(), "state.json"),
		Logger: func(level, format string, args ...any) {
			logs = append(logs, fmt.Sprintf(format, args...))
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Enter(ProfileGame); err != nil {
		t.Fatalf("Enter(game) with missing fan/LED: %v", err)
	}
	snap := m.Snapshot()
	skipped := 0
	for _, r := range snap.LastApplied {
		if r.Status == "skipped" {
			skipped++
		}
	}
	if skipped != 2 {
		t.Errorf("skipped = %d, want 2 (fan and LED); records=%+v", skipped, snap.LastApplied)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "skip fan_profile") || !strings.Contains(joined, "skip led_mode") {
		t.Errorf("skip logs missing: %s", joined)
	}
}

func TestIdempotentEnterAndUnchangedActions(t *testing.T) {
	b, _ := newFakeSysfs(t, "powersave")
	// Pre-set the game state so every action is already in its wanted state.
	b.state["indexing"], b.state["updates"], b.state["sync"], b.state["zeroconf"] = "paused", "paused", "paused", "paused"
	b.state["notifications"], b.state["recording"] = "muted", "muted"
	b.state["screen_timeout"], b.state["suspend_policy"] = "never", "block"
	b.state["led_mode"], b.state["fan_profile"] = "off", "max"
	if err := os.WriteFile(b.governorFile, []byte("performance\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ := newTestManager(t, b)
	if err := m.Enter(ProfileGame); err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Snapshot().LastApplied {
		if r.Status != "unchanged" {
			t.Errorf("action %s status = %q, want unchanged", r.Kind, r.Status)
		}
	}
	calls := len(b.calls)
	if err := m.Enter(ProfileGame); err != nil {
		t.Fatal(err)
	}
	if len(b.calls) != calls {
		t.Errorf("re-entering same profile applied actions again: %d -> %d", calls, len(b.calls))
	}
}

func TestReconcileCleanStartupIsNoOp(t *testing.T) {
	b, _ := newFakeSysfs(t, "powersave")
	m, _ := newTestManager(t, b)
	rep, err := m.Reconcile()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Reconciled {
		t.Fatalf("clean startup reconciled: %+v", rep)
	}
	if len(b.calls) != 0 {
		t.Fatalf("clean startup applied actions: %v", b.calls)
	}
	if m.Active() != ProfileBrowse {
		t.Errorf("active = %q, want browse", m.Active())
	}
}

// TestCrashRecoveryKillsProcessMidSession starts a child process, enters game
// in it, kills the child without cleanup, and verifies the marker survives
// and the next start reconciles to browse.
func TestCrashRecoveryKillsProcessMidSession(t *testing.T) {
	if os.Getenv("JUKAHUB_SESSION_CRASH_HELPER") == "1" {
		runCrashHelper(t)
		return
	}
	dir := t.TempDir()
	sysfsDir := filepath.Join(dir, "sys")
	cpufreq := filepath.Join(sysfsDir, "cpu0", "cpufreq")
	if err := os.MkdirAll(cpufreq, 0o755); err != nil {
		t.Fatal(err)
	}
	govPath := filepath.Join(cpufreq, "scaling_governor")
	if err := os.WriteFile(govPath, []byte("powersave\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	markerPath := filepath.Join(dir, "session-state.json")

	cmd := exec.Command(os.Args[0], "-test.run=TestCrashRecoveryKillsProcessMidSession")
	cmd.Env = append(os.Environ(),
		"JUKAHUB_SESSION_CRASH_HELPER=1",
		"JUKAHUB_SESSION_GOV="+govPath,
		"JUKAHUB_SESSION_MARKER="+markerPath,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "ready" {
		_ = cmd.Process.Kill()
		t.Fatalf("helper did not become ready: %q %v", line, err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill helper: %v", err)
	}
	_, _ = cmd.Process.Wait()

	if data, err := os.ReadFile(markerPath); err != nil {
		t.Fatalf("crash left no marker: %v", err)
	} else {
		var mk marker
		if err := json.Unmarshal(data, &mk); err != nil || mk.Active != ProfileGame {
			t.Fatalf("marker = %s (err %v), want active game", data, err)
		}
	}
	if gov, _ := os.ReadFile(govPath); strings.TrimSpace(string(gov)) != "performance" {
		t.Fatalf("governor after crash = %q, want performance", gov)
	}

	// Next start: same marker and fake sysfs, fresh manager/backend.
	b := &fakeSysfsBackend{
		governorFile: govPath,
		state: map[string]string{
			"indexing": "paused", "updates": "paused", "sync": "paused", "zeroconf": "paused",
			"notifications": "muted", "recording": "muted",
			"screen_timeout": "never", "suspend_policy": "block",
			"led_mode": "off", "fan_profile": "max",
		},
		hasFan: true, hasLED: true,
	}
	m, err := New(Options{Backend: b, MarkerPath: markerPath})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := m.Reconcile()
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if !rep.Reconciled || rep.Dirty != ProfileGame || rep.Target != ProfileBrowse {
		t.Fatalf("report = %+v, want reconciled game -> browse", rep)
	}
	if got := strings.TrimSpace(readFile(t, govPath)); got != "powersave" {
		t.Errorf("governor after reconcile = %q, want powersave", got)
	}
	for _, svc := range []string{"indexing", "updates", "sync", "zeroconf"} {
		if b.state[svc] != "active" {
			t.Errorf("service %s after reconcile = %q, want active", svc, b.state[svc])
		}
	}
	if b.state["notifications"] != "unmuted" || b.state["recording"] != "enabled" {
		t.Errorf("mutes after reconcile: %v", b.state)
	}
	if b.state["screen_timeout"] != "default" || b.state["suspend_policy"] != "allow" {
		t.Errorf("policies after reconcile: %v", b.state)
	}
	if b.state["led_mode"] != "on" || b.state["fan_profile"] != "auto" {
		t.Errorf("LED/fan after reconcile: %v", b.state)
	}
	if m.Active() != ProfileBrowse {
		t.Errorf("active = %q, want browse", m.Active())
	}
	if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
		t.Errorf("marker remains after reconcile: %v", err)
	}
}

func runCrashHelper(t *testing.T) {
	t.Helper()
	govPath := os.Getenv("JUKAHUB_SESSION_GOV")
	markerPath := os.Getenv("JUKAHUB_SESSION_MARKER")
	b := &fakeSysfsBackend{
		governorFile: govPath,
		state: map[string]string{
			"indexing": "active", "updates": "active", "sync": "active", "zeroconf": "active",
			"notifications": "unmuted", "recording": "enabled",
			"screen_timeout": "default", "suspend_policy": "allow",
			"led_mode": "on", "fan_profile": "auto",
		},
		hasFan: true, hasLED: true,
	}
	m, err := New(Options{Backend: b, MarkerPath: markerPath})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := m.Enter(ProfileGame); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Println("ready")
	// Wait to be killed; no cleanup, no marker removal.
	for {
		time.Sleep(time.Hour)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDecodeProfilesAcceptsExistingConfigShape(t *testing.T) {
	raw := []byte(`{"profiles":{"game":{"actions":[{"kind":"cpu_governor","value":"performance"},{"kind":"background_services","value":"pause"}]}}}`)
	p, err := DecodeProfiles(raw)
	if err != nil {
		t.Fatal(err)
	}
	game := p[ProfileGame]
	if len(game.Actions) != 2 || len(game.Actions[1].Services) != 4 {
		t.Fatalf("decoded = %+v", game)
	}
	merged := MergeProfiles(DefaultProfiles(), p)
	if len(merged[ProfileGame].Actions) != 2 {
		t.Errorf("override not applied: %+v", merged[ProfileGame])
	}
	if len(merged[ProfileBrowse].Actions) == 0 {
		t.Error("browse default lost when only game is overridden")
	}
}

func TestEnterGameIsFastEnoughForLaunchPath(t *testing.T) {
	b, _ := newFakeSysfs(t, "powersave")
	m, _ := newTestManager(t, b)
	// Warm up once, then measure entering the game profile on fake sysfs.
	if err := m.Enter(ProfileGame); err != nil {
		t.Fatal(err)
	}
	if err := m.Enter(ProfileBrowse); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := m.Enter(ProfileGame); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 20*time.Millisecond {
		t.Errorf("game profile entry took %v, budget is 20ms", d)
	}
}
