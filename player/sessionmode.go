package main

// sessionmode.go — the Game Mode session manager's player integration.
//
// The core state machine lives in internal/session. This file loads the
// profile declarations from the existing config format
// (variables.sessionProfiles in jukaconfig.json, editable in the web builder),
// owns the manager, hooks it into the launch path (game started/exited),
// media playback and the Settings toggle, exposes the per-game override hook,
// and adds the session lines to the diagnostics report.
//
// A clean game exit restores browse through the launch hook; a game crash is
// handled by that same exit hook when its process group ends. If JukaHub
// itself dies mid-session the marker file in the data folder stays behind and
// sessionStartup's Reconcile applies browse on the next start.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	sessionpkg "jukahub/JukaHub/internal/session"
)

const (
	sessionGameModeKey     = "gameMode"
	sessionGameProfilesKey = "sessionGameProfiles"
	sessionStateFileName   = "session-state.json"
)

// sessionMarkerPathFn is a var so tests can point the marker at a temp dir.
var sessionMarkerPathFn = sessionDefaultMarkerPath

func sessionDefaultMarkerPath() string {
	if dir, err := P().DataDir(); err == nil && dir != "" {
		return filepath.Join(dir, sessionStateFileName)
	}
	return filepath.Join(os.TempDir(), "jukahub-"+sessionStateFileName)
}

var sessionManagerState struct {
	mu sync.Mutex
	m  *sessionpkg.Manager
}

func sessionGameModeEnabled(c *Config) bool {
	if c != nil {
		if v, ok := customValue(c.Variables.Custom, sessionGameModeKey); ok {
			return coerceBool(v)
		}
	}
	return true
}

// sessionProfilesFromConfig reads the user's profile declarations from the
// existing config format. A missing or malformed block falls back to defaults.
func sessionProfilesFromConfig(c *Config) sessionpkg.Profiles {
	if c == nil {
		return nil
	}
	v, ok := customValue(c.Variables.Custom, sessionpkg.ServicesKey)
	if !ok || v == nil {
		return nil
	}
	var data []byte
	switch t := v.(type) {
	case string:
		data = []byte(t)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			logWarn("session", "sessionProfiles ignored: %v", err)
			return nil
		}
		data = b
	}
	p, err := sessionpkg.DecodeProfiles(data)
	if err != nil {
		logWarn("session", "sessionProfiles ignored: %v", err)
		return nil
	}
	return p
}

func sessionLog(level, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	switch level {
	case "warn", "error":
		logWarn("session", "%s", msg)
	default:
		logInfo("session", "%s", msg)
	}
}

// sessionEnter changes the active profile and emits session.profile_changed
// for SDK plugins when the active profile actually changed.
func sessionEnter(m *sessionpkg.Manager, profile string) error {
	before := m.Active()
	err := m.Enter(profile)
	if err == nil {
		if after := m.Active(); after != before {
			plugSDKEmitSessionProfile(before, after)
		}
	}
	return err
}

func sessionManagerFor(c *Config) *sessionpkg.Manager {
	sessionManagerState.mu.Lock()
	defer sessionManagerState.mu.Unlock()
	if sessionManagerState.m != nil {
		return sessionManagerState.m
	}
	if c == nil {
		c = appConfig
	}
	m, err := sessionpkg.New(sessionpkg.Options{
		Backend:    sessionMainBackend{},
		Profiles:   sessionProfilesFromConfig(c),
		MarkerPath: sessionMarkerPathFn(),
		Logger:     sessionLog,
	})
	if err != nil {
		logWarn("session", "Game Mode unavailable: %v", err)
		return nil
	}
	sessionManagerState.m = m
	return m
}

// sessionStartup creates the manager and reconciles a dirty profile left by a
// crash. Called from main after the other startup recoveries.
func sessionStartup(c *Config) {
	m := sessionManagerFor(c)
	if m == nil {
		return
	}
	rep, err := m.Reconcile()
	if err != nil {
		logWarn("session", "startup reconciliation failed: %v", err)
		return
	}
	if rep.Reconciled {
		logInfo("session", "restored %s after dirty profile %q from an earlier run", rep.Target, rep.Dirty)
	}
}

// sessionShutdown restores browse on a clean quit so no marker is left behind.
func sessionShutdown() {
	m := sessionManagerFor(nil)
	if m == nil {
		return
	}
	if m.Active() != sessionpkg.ProfileBrowse {
		if err := sessionEnter(m, sessionpkg.ProfileBrowse); err != nil {
			logWarn("session", "could not restore browse on exit: %v", err)
		}
	}
}

// ── Per-game override hook ────────────────────────────────────────────────

// sessionGameProfileOverrideFunc is the per-game override hook. It returns
// the profile to apply for game, or ok=false to use the default (game).
// No per-game UI calls this yet; features and tests can register one.
type sessionGameProfileOverrideFunc func(game libraryGame) (profile string, ok bool)

var sessionGameOverrides struct {
	mu    sync.RWMutex
	hooks []sessionGameProfileOverrideFunc
}

func sessionRegisterGameProfileOverride(fn sessionGameProfileOverrideFunc) {
	if fn == nil {
		return
	}
	sessionGameOverrides.mu.Lock()
	sessionGameOverrides.hooks = append(sessionGameOverrides.hooks, fn)
	sessionGameOverrides.mu.Unlock()
}

// sessionGameProfileConfigOverrides reads the optional
// variables.sessionGameProfiles map (path or system -> profile).
func sessionGameProfileConfigOverride(c *Config, game libraryGame) string {
	if c == nil {
		return ""
	}
	v, ok := customValue(c.Variables.Custom, sessionGameProfilesKey)
	if !ok || v == nil {
		return ""
	}
	var data []byte
	switch t := v.(type) {
	case string:
		data = []byte(t)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		data = b
	}
	raw := map[string]string{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return ""
	}
	for key, profile := range raw {
		if strings.EqualFold(strings.TrimSpace(key), strings.TrimSpace(game.Path)) {
			return strings.TrimSpace(profile)
		}
	}
	for key, profile := range raw {
		if game.System != "" && strings.EqualFold(strings.TrimSpace(key), strings.TrimSpace(game.System)) {
			return strings.TrimSpace(profile)
		}
	}
	return ""
}

// sessionGameProfileFor resolves the profile for a game: config override,
// then registered hooks, then the default game profile. Unknown profile names
// fall back to game with a log line.
func sessionGameProfileFor(game libraryGame, m *sessionpkg.Manager, c *Config) string {
	profile := ""
	if p := sessionGameProfileConfigOverride(c, game); p != "" {
		profile = p
	}
	if profile == "" {
		sessionGameOverrides.mu.RLock()
		hooks := append([]sessionGameProfileOverrideFunc(nil), sessionGameOverrides.hooks...)
		sessionGameOverrides.mu.RUnlock()
		for _, fn := range hooks {
			if p, ok := fn(game); ok && strings.TrimSpace(p) != "" {
				profile = strings.TrimSpace(p)
				break
			}
		}
	}
	if profile == "" {
		profile = sessionpkg.ProfileGame
	}
	profile = strings.ToLower(profile)
	if m != nil && !m.HasProfile(profile) {
		logWarn("session", "profile %q for %s is not declared; using game", profile, game.Path)
		return sessionpkg.ProfileGame
	}
	return profile
}

// ── Launch / media hooks ──────────────────────────────────────────────────

func sessionGameStarted(game libraryGame) {
	if !sessionGameModeEnabled(appConfig) {
		return
	}
	m := sessionManagerFor(appConfig)
	if m == nil {
		return
	}
	profile := sessionGameProfileFor(game, m, appConfig)
	if err := sessionEnter(m, profile); err != nil {
		logWarn("session", "Game Mode could not enter %s for %s: %v", profile, game.Title, err)
	}
}

func sessionGameExited(game libraryGame) {
	m := sessionManagerFor(appConfig)
	if m == nil {
		return
	}
	if m.Active() == sessionpkg.ProfileBrowse {
		return
	}
	if err := sessionEnter(m, sessionpkg.ProfileBrowse); err != nil {
		logWarn("session", "Game Mode could not restore browse after %s: %v", game.Title, err)
	}
}

var sessionMediaCheckAt time.Time

// ── Settings ──────────────────────────────────────────────────────────────

func sessionGameModeDetail(c *Config) string {
	if !sessionGameModeEnabled(c) {
		return "Off: no session profile is applied for games or media"
	}
	m := sessionManagerFor(c)
	if m == nil {
		return "Game Mode unavailable"
	}
	snap := m.Snapshot()
	active := snap.Active
	if active == "" {
		active = "none"
	}
	line := "On · Active: " + active
	if undo := snap.LastUndoSummary(); undo != "" {
		line += " · Last undo: " + undo
	}
	if snap.Dirty {
		line += " · Pending recovery from " + snap.DirtyFrom
	}
	return line
}

// sessionGameModeSettingsRow is Settings → Games & emulators → Game Mode.
func sessionGameModeSettingsRow() setRow {
	return setRow{
		ID: sessionGameModeKey, Label: "Game Mode", Kind: setKindToggle,
		Detail: sessionGameModeDetail,
		Get:    sessionGameModeEnabled,
		Set: func(c *Config, on bool) {
			setStoreBool(c, sessionGameModeKey, on)
			if !on {
				if m := sessionManagerFor(c); m != nil && m.Active() != sessionpkg.ProfileBrowse {
					if err := sessionEnter(m, sessionpkg.ProfileBrowse); err != nil {
						logWarn("session", "could not restore browse when Game Mode turned off: %v", err)
					}
				}
			}
			setToast("Game Mode: " + setOnOff(on))
		},
	}
}

// ── Diagnostics ───────────────────────────────────────────────────────────

// sessionDiagnosticsLines are Game Mode's lines in the diagnostics report: the
// active profile, what was last applied and what was last undone.
func sessionDiagnosticsLines(c *Config) []string {
	m := sessionManagerFor(c)
	if m == nil {
		return nil
	}
	s := m.Snapshot()
	line := "Session      : active=" + setOr(s.Active, "none")
	if s.Dirty {
		line += " (dirty marker from " + s.DirtyFrom + ")"
	}
	var acts []string
	for _, r := range s.LastApplied {
		a := sessionpkg.SummarizeAction(sessionpkg.Action{Kind: r.Kind, Value: r.Value, Services: r.Services})
		if r.Status != "applied" {
			a += " [" + r.Status + "]"
		}
		acts = append(acts, a)
	}
	lines := []string{line,
		"Session acts : " + setOr(strings.Join(acts, ", "), "none"),
		"Session undo : " + setOr(s.LastUndoSummary(), "none")}
	if s.LastError != "" {
		lines = append(lines, "Session err  : "+s.LastError)
	}
	return lines
}
