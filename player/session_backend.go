package main

// session_backend.go — the player's implementations of Game Mode actions.
//
// The session manager itself (internal/session) knows nothing about Linux,
// sysfs or JukaHub's globals. This file adapts each declared action to the
// helpers the rest of the repo already uses: the cpufreq governor helpers in
// powerprofile.go, the fan controller in fan.go, the LED loop in ledsync.go,
// the recorder and notification flags, and the background service gate.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	sessionpkg "jukahub/JukaHub/internal/session"
)

type sessionMainBackend struct{}

func (sessionMainBackend) ApplyAction(a sessionpkg.Action) (func() error, error) {
	switch a.Kind {
	case sessionpkg.ActionCPUGovernor:
		return sessionApplyCPUGovernor(a.Value)
	case sessionpkg.ActionBackground:
		return sessionApplyBackgroundServices(a)
	case sessionpkg.ActionNotifications:
		return sessionApplyNotificationsMuted(a.Value)
	case sessionpkg.ActionRecording:
		return sessionApplyRecordingMuted(a.Value)
	case sessionpkg.ActionScreenTimeout:
		return sessionApplyScreenTimeout(a.Value)
	case sessionpkg.ActionSuspendPolicy:
		return sessionApplySuspendPolicy(a.Value)
	case sessionpkg.ActionLEDMode:
		return sessionApplyLEDMode(a.Value)
	case sessionpkg.ActionFanProfile:
		return sessionApplyFanProfile(a.Value)
	}
	return nil, fmt.Errorf("unknown action %q: %w", a.Kind, sessionpkg.ErrUnsupported)
}

// ── CPU governor (existing powerprofile.go sysfs helpers) ─────────────────

func sessionApplyCPUGovernor(value string) (func() error, error) {
	want := strings.ToLower(strings.TrimSpace(value))
	if want == "" {
		return nil, fmt.Errorf("empty cpu_governor: %w", sessionpkg.ErrUnsupported)
	}
	paths := dedupPolicyPaths(cpuGovernorPaths(cpufreqRoot))
	if len(paths) == 0 {
		return nil, fmt.Errorf("no cpufreq governor nodes: %w", sessionpkg.ErrUnsupported)
	}
	cfg := loadPowerProfileConfig(appConfig)
	type savedGovernor struct {
		path    string
		prev    string
		written string
	}
	var changed []savedGovernor
	offered := 0
	for _, path := range paths {
		avail := availableGovernors(path)
		if len(avail) == 0 {
			continue
		}
		target := ""
		switch want {
		case "battery", "balanced", "performance", "powersave":
			prof := powerProfileBattery
			switch want {
			case "performance":
				prof = powerProfilePerformance
			case "balanced":
				prof = powerProfileBalanced
			}
			if want == "powersave" && sessionHasGovernor(avail, "powersave") {
				target = "powersave"
			} else {
				target = powerProfileTarget(prof, path, cfg)
			}
			if target == "" {
				target = chooseGovernor(prof, avail)
			}
		default:
			if sessionHasGovernor(avail, want) {
				target = want
			}
		}
		if target == "" {
			continue
		}
		offered++
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		prev := strings.TrimSpace(string(raw))
		if prev == "" || prev == target {
			continue
		}
		if err := writeGovernor(path, target); err != nil {
			// Put back any policy already changed before surfacing the error.
			for _, s := range changed {
				_ = writeGovernor(s.path, s.prev)
			}
			if errors.Is(err, os.ErrPermission) || os.IsPermission(err) {
				return nil, fmt.Errorf("governor is not writable on this firmware: %w", sessionpkg.ErrUnsupported)
			}
			return nil, fmt.Errorf("write governor %s: %w", filepath.Base(filepath.Dir(filepath.Dir(path))), err)
		}
		changed = append(changed, savedGovernor{path: path, prev: prev, written: target})
	}
	if offered == 0 {
		return nil, fmt.Errorf("no %s governor offered: %w", want, sessionpkg.ErrUnsupported)
	}
	if len(changed) == 0 {
		return nil, nil
	}
	return func() error {
		var first error
		for i := len(changed) - 1; i >= 0; i-- {
			s := changed[i]
			// Only put back values still as this session wrote them: a manual
			// or launch-script change meanwhile wins, as everywhere else.
			if cur, err := os.ReadFile(s.path); err != nil || strings.TrimSpace(string(cur)) != s.written {
				continue
			}
			if err := writeGovernor(s.path, s.prev); err != nil && first == nil {
				first = err
			}
		}
		return first
	}, nil
}

func sessionHasGovernor(avail []string, name string) bool {
	for _, g := range avail {
		if g == name {
			return true
		}
	}
	return false
}

// ── Registered background services ────────────────────────────────────────

type sessionBackgroundService struct {
	pause  func()
	resume func()
}

var sessionSvc struct {
	mu         sync.Mutex
	registered map[string]sessionBackgroundService
	paused     map[string]bool
}

func init() {
	// The service loops consult sessionServicePaused(name); these closures are
	// the registry's control points (indexing: libindex.go, updates:
	// autoupdate.go, sync: syncthing.go, zeroconf: companion_mdns.go).
	for _, name := range []string{"indexing", "updates", "sync", "zeroconf"} {
		n := name
		sessionRegisterBackgroundService(n,
			func() { sessionServiceMarkPaused(n, true) },
			func() { sessionServiceMarkPaused(n, false) })
	}
}

func sessionRegisterBackgroundService(name string, pause, resume func()) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return
	}
	sessionSvc.mu.Lock()
	if sessionSvc.registered == nil {
		sessionSvc.registered = map[string]sessionBackgroundService{}
	}
	if sessionSvc.paused == nil {
		sessionSvc.paused = map[string]bool{}
	}
	sessionSvc.registered[name] = sessionBackgroundService{pause: pause, resume: resume}
	sessionSvc.mu.Unlock()
}

func sessionServiceMarkPaused(name string, paused bool) {
	sessionSvc.mu.Lock()
	if sessionSvc.paused == nil {
		sessionSvc.paused = map[string]bool{}
	}
	was := sessionSvc.paused[name]
	sessionSvc.paused[name] = paused
	sessionSvc.mu.Unlock()
	if was != paused {
		if paused {
			logInfo("session", "background service %s paused", name)
		} else {
			logInfo("session", "background service %s resumed", name)
		}
	}
}

func sessionServiceIsPaused(name string) bool {
	sessionSvc.mu.Lock()
	defer sessionSvc.mu.Unlock()
	return sessionSvc.paused[strings.ToLower(strings.TrimSpace(name))]
}

func sessionServiceControls(name string) (sessionBackgroundService, bool) {
	sessionSvc.mu.Lock()
	defer sessionSvc.mu.Unlock()
	svc, ok := sessionSvc.registered[name]
	return svc, ok
}

func sessionApplyBackgroundServices(a sessionpkg.Action) (func() error, error) {
	action := strings.ToLower(strings.TrimSpace(a.Value))
	if action != "pause" && action != "resume" {
		return nil, fmt.Errorf("background_services value %q is not pause or resume", a.Value)
	}
	services := a.Services
	if len(services) == 0 {
		services = []string{"indexing", "updates", "sync", "zeroconf"}
	}
	want := action == "pause"
	var undos []func() error
	registered := 0
	for _, raw := range services {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		svc, ok := sessionServiceControls(name)
		if !ok {
			logInfo("session", "skip background service %s: not registered on this build", name)
			continue
		}
		registered++
		prior := sessionServiceIsPaused(name)
		if prior == want {
			continue
		}
		if want {
			if svc.pause == nil {
				continue
			}
			svc.pause()
		} else {
			if svc.resume == nil {
				continue
			}
			svc.resume()
		}
		s, p := svc, prior
		undos = append(undos, func() error {
			if p {
				if s.pause != nil {
					s.pause()
				}
			} else if s.resume != nil {
				s.resume()
			}
			return nil
		})
	}
	if registered == 0 {
		return nil, fmt.Errorf("none of the requested background services are registered: %w", sessionpkg.ErrUnsupported)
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
}

// ── Notifications and recording mute ─────────────────────────────────────

var sessionNotifMuted atomic.Bool
var sessionRecMuted atomic.Bool

func sessionNotificationsMuted() bool { return sessionNotifMuted.Load() }
func sessionRecordingMuted() bool     { return sessionRecMuted.Load() }

func sessionActionBool(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "on", "yes", "1", "mute", "muted":
		return true, nil
	case "false", "off", "no", "0", "unmute", "unmuted", "":
		return false, nil
	}
	return false, fmt.Errorf("invalid boolean %q", value)
}

func sessionApplyNotificationsMuted(value string) (func() error, error) {
	want, err := sessionActionBool(value)
	if err != nil {
		return nil, fmt.Errorf("mute_notifications: %w", err)
	}
	prior := sessionNotifMuted.Load()
	if prior == want {
		return nil, nil
	}
	sessionNotifMuted.Store(want)
	return func() error {
		sessionNotifMuted.Store(prior)
		return nil
	}, nil
}

func sessionApplyRecordingMuted(value string) (func() error, error) {
	want, err := sessionActionBool(value)
	if err != nil {
		return nil, fmt.Errorf("mute_recording: %w", err)
	}
	prior := sessionRecMuted.Load()
	if prior == want {
		return nil, nil
	}
	sessionRecMuted.Store(want)
	if want && screenRecActive() {
		screenRecStop("recording muted by the active session profile")
	}
	return func() error {
		sessionRecMuted.Store(prior)
		return nil
	}, nil
}

// ── Screen timeout and suspend policy ─────────────────────────────────────

var sessionPolicy struct {
	mu            sync.Mutex
	screenTimeout string // "", "default", "never" or a Go duration
	suspendPolicy string // "", "allow" or "block"
}

func sessionNormaliseScreenTimeout(value string) (string, error) {
	raw := strings.ToLower(strings.TrimSpace(value))
	switch raw {
	case "", "default", "user":
		return "default", nil
	case "never", "off", "none", "0":
		return "never", nil
	}
	if d, err := time.ParseDuration(raw); err == nil {
		if d <= 0 {
			return "never", nil
		}
		return d.String(), nil
	}
	if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
		if n == 0 {
			return "never", nil
		}
		return (time.Duration(n) * time.Second).String(), nil
	}
	return "", fmt.Errorf("invalid screen_timeout %q", value)
}

func sessionNormaliseSuspendPolicy(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "default", "allow", "normal", "on":
		return "allow", nil
	case "block", "never", "prevent", "off":
		return "block", nil
	}
	return "", fmt.Errorf("invalid suspend_policy %q", value)
}

func sessionApplyScreenTimeout(value string) (func() error, error) {
	want, err := sessionNormaliseScreenTimeout(value)
	if err != nil {
		return nil, err
	}
	sessionPolicy.mu.Lock()
	prior := sessionPolicy.screenTimeout
	if prior == want {
		sessionPolicy.mu.Unlock()
		return nil, nil
	}
	sessionPolicy.screenTimeout = want
	sessionPolicy.mu.Unlock()
	return func() error {
		sessionPolicy.mu.Lock()
		sessionPolicy.screenTimeout = prior
		sessionPolicy.mu.Unlock()
		return nil
	}, nil
}

func sessionApplySuspendPolicy(value string) (func() error, error) {
	want, err := sessionNormaliseSuspendPolicy(value)
	if err != nil {
		return nil, err
	}
	sessionPolicy.mu.Lock()
	prior := sessionPolicy.suspendPolicy
	if prior == want {
		sessionPolicy.mu.Unlock()
		return nil, nil
	}
	sessionPolicy.suspendPolicy = want
	sessionPolicy.mu.Unlock()
	return func() error {
		sessionPolicy.mu.Lock()
		sessionPolicy.suspendPolicy = prior
		sessionPolicy.mu.Unlock()
		return nil
	}, nil
}

// sessionScreenTimeoutOverride returns the active override. ok is false when
// the user's configured timeout applies.
func sessionScreenTimeoutOverride() (d time.Duration, never bool, ok bool) {
	sessionPolicy.mu.Lock()
	raw := sessionPolicy.screenTimeout
	sessionPolicy.mu.Unlock()
	switch raw {
	case "", "default":
		return 0, false, false
	case "never":
		return 0, true, true
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, false, false
	}
	return d, d <= 0, true
}

// sessionEffectiveScreensaverTimeout applies the session screen-timeout action
// to the configured base timeout. allow=false means no timeout (never).
func sessionEffectiveScreensaverTimeout(base time.Duration) (time.Duration, bool) {
	d, never, ok := sessionScreenTimeoutOverride()
	if !ok {
		return base, base > 0
	}
	if never || d <= 0 {
		return 0, false
	}
	return d, true
}

func sessionSuspendBlocked() bool {
	sessionPolicy.mu.Lock()
	defer sessionPolicy.mu.Unlock()
	return sessionPolicy.suspendPolicy == "block"
}

// ── LED mode and fan profile ──────────────────────────────────────────────

func sessionApplyLEDMode(value string) (func() error, error) {
	mode := strings.ToLower(strings.TrimSpace(value))
	if mode == "" {
		mode = "default"
	}
	if !ledSyncAvailable() {
		return nil, fmt.Errorf("no addressable LEDs: %w", sessionpkg.ErrUnsupported)
	}
	var wantOn bool
	switch mode {
	case "off", "false":
		wantOn = false
	case "on", "true":
		wantOn = true
	case "default", "auto":
		wantOn = appConfig != nil && appConfig.Variables.LEDSync
	default:
		return nil, fmt.Errorf("unknown led_mode %q", value)
	}
	wasOn := LEDSyncRunning()
	if wasOn == wantOn {
		return nil, nil
	}
	if wantOn {
		if err := SetLEDSync(true); err != nil {
			return nil, err
		}
	} else {
		_ = SetLEDSync(false)
	}
	return func() error {
		if wasOn {
			return SetLEDSync(true)
		}
		_ = SetLEDSync(false)
		return nil
	}, nil
}

func sessionApplyFanProfile(value string) (func() error, error) {
	if !fanAvailable() {
		return nil, fmt.Errorf("no controllable fan: %w", sessionpkg.ErrUnsupported)
	}
	mode := strings.ToLower(strings.TrimSpace(value))
	switch mode {
	case "performance", "full", "max":
		mode = fanModeMax
	case "silent", "low", "quiet":
		mode = fanModeQuiet
	case "auto", "default", "":
		mode = fanModeAuto
	case "off", "firmware", "leave":
		mode = fanModeOff
	default:
		return nil, fmt.Errorf("unknown fan_profile %q", value)
	}
	prior := fanModeLoad()
	if prior == mode {
		return nil, nil
	}
	fanModeNow.Store(mode)
	return func() error {
		fanModeNow.Store(prior)
		return nil
	}, nil
}
