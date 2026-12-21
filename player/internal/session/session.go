// Package session implements JukaHub's reversible performance profiles
// ("Game Mode"): idle, browse, media and game.
//
// A profile declares a list of Actions. Entering a profile asks the Backend
// for each action in order; every action that changes something returns an
// undo closure, and leaving the profile runs those closures in reverse order.
// A capability the device lacks is reported with ErrUnsupported and skipped
// (with a log line), never treated as a failure. A real failure while a
// profile is being applied unwinds the actions already applied and returns
// the error.
//
// While a non-browse profile is active a small marker file records the dirty
// profile. A clean exit removes it; a crash leaves it behind, and the next
// start's Reconcile applies browse and clears the marker.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Profile names.
const (
	ProfileIdle   = "idle"
	ProfileBrowse = "browse"
	ProfileMedia  = "media"
	ProfileGame   = "game"
)

// Action kinds.
const (
	ActionCPUGovernor   = "cpu_governor"
	ActionBackground    = "background_services"
	ActionNotifications = "mute_notifications"
	ActionRecording     = "mute_recording"
	ActionScreenTimeout = "screen_timeout"
	ActionSuspendPolicy = "suspend_policy"
	ActionLEDMode       = "led_mode"
	ActionFanProfile    = "fan_profile"
)

// ServicesKey is the existing config format's key under Variables.Custom
// that holds the session profile declarations. The web builder preserves and
// edits variables, so users can change profiles there or in jukaconfig.json.
const ServicesKey = "sessionProfiles"

// ErrUnsupported reports that the device or backend lacks the capability for
// an action. The manager logs it and skips the action.
var ErrUnsupported = errors.New("session: capability not available")

// Action is one declared step of a profile.
type Action struct {
	Kind     string   `json:"kind"`
	Value    string   `json:"value,omitempty"`
	Services []string `json:"services,omitempty"`
}

// Profile is an ordered list of actions.
type Profile struct {
	Actions []Action `json:"actions"`
}

// Profiles maps a profile name to its declaration.
type Profiles map[string]Profile

// Backend applies one action. It must return ErrUnsupported (possibly wrapped)
// when the device cannot perform the action. An action that is already in the
// requested state is idempotent and returns (nil, nil). Otherwise it returns
// an undo closure.
type Backend interface {
	ApplyAction(a Action) (undo func() error, err error)
}

// ActionRecord is the diagnostics record of one action attempt.
type ActionRecord struct {
	Kind     string    `json:"kind"`
	Value    string    `json:"value,omitempty"`
	Services []string  `json:"services,omitempty"`
	Status   string    `json:"status"` // applied, unchanged, skipped, failed
	Detail   string    `json:"detail,omitempty"`
	At       time.Time `json:"at,omitempty"`
}

// Snapshot is the manager's state for Settings and diagnostics.
type Snapshot struct {
	Active      string
	Dirty       bool
	DirtyFrom   string
	LastApplied []ActionRecord
	LastUndo    []string
	LastUndoAt  time.Time
	LastError   string
}

// ReconcileReport describes what startup reconciliation found and did.
type ReconcileReport struct {
	Reconciled bool
	Dirty      string
	Target     string
	Actions    []ActionRecord
}

// Options configures a Manager.
type Options struct {
	Backend    Backend
	Profiles   Profiles
	MarkerPath string
	Logger     func(level, format string, args ...any)
	Now        func() time.Time
}

type appliedAction struct {
	summary string
	undo    func() error
}

// Manager serializes profile changes. Safe for concurrent use.
type Manager struct {
	mu             sync.Mutex
	backend        Backend
	profiles       Profiles
	marker         string
	log            func(level, format string, args ...any)
	now            func() time.Time
	active         string
	applied        []appliedAction
	last           []ActionRecord
	lastUndo       []string
	lastUndoFailed []string
	lastUndoAt     time.Time
	lastErr        string
	dirty          bool
	dirtyFrom      string
}

// marker is the on-disk crash marker. It is written before the first action
// of a non-browse profile and updated after the profile is applied.
type marker struct {
	Version   int            `json:"version"`
	Active    string         `json:"active"`
	Target    string         `json:"target,omitempty"`
	Previous  string         `json:"previous,omitempty"`
	PID       int            `json:"pid"`
	StartedAt time.Time      `json:"started_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	Actions   []ActionRecord `json:"actions,omitempty"`
}

// New creates a Manager. Missing built-in profiles are filled from the
// defaults, so a partial user declaration still yields all four profiles.
func New(opts Options) (*Manager, error) {
	if opts.Backend == nil {
		return nil, errors.New("session: nil backend")
	}
	profiles := MergeProfiles(DefaultProfiles(), opts.Profiles)
	for _, name := range []string{ProfileIdle, ProfileBrowse, ProfileMedia, ProfileGame} {
		if _, ok := profiles[name]; !ok {
			return nil, fmt.Errorf("session: profile %q is missing", name)
		}
	}
	m := &Manager{
		backend:  opts.Backend,
		profiles: profiles,
		marker:   opts.MarkerPath,
		log:      opts.Logger,
		now:      opts.Now,
		active:   ProfileBrowse,
	}
	if m.log == nil {
		m.log = func(string, string, ...any) {}
	}
	if m.now == nil {
		m.now = time.Now
	}
	if m.marker != "" {
		if data, err := os.ReadFile(m.marker); err == nil {
			m.dirty = true
			var mk marker
			if json.Unmarshal(data, &mk) == nil {
				m.dirtyFrom = mk.Active
			} else {
				m.dirtyFrom = "unknown"
			}
		}
	}
	return m, nil
}

// DefaultProfiles are the built-in declarations. They are also the template
// users (and the web builder) can override under Variables.Custom.sessionProfiles.
func DefaultProfiles() Profiles {
	return Profiles{
		ProfileIdle: {Actions: []Action{
			{Kind: ActionCPUGovernor, Value: "battery"},
			{Kind: ActionBackground, Value: "resume", Services: []string{"indexing", "updates", "sync", "zeroconf"}},
			{Kind: ActionNotifications, Value: "false"},
			{Kind: ActionRecording, Value: "false"},
			{Kind: ActionScreenTimeout, Value: "60s"},
			{Kind: ActionSuspendPolicy, Value: "allow"},
			{Kind: ActionLEDMode, Value: "default"},
			{Kind: ActionFanProfile, Value: "quiet"},
		}},
		ProfileBrowse: {Actions: []Action{
			{Kind: ActionCPUGovernor, Value: "battery"},
			{Kind: ActionBackground, Value: "resume", Services: []string{"indexing", "updates", "sync", "zeroconf"}},
			{Kind: ActionNotifications, Value: "false"},
			{Kind: ActionRecording, Value: "false"},
			{Kind: ActionScreenTimeout, Value: "default"},
			{Kind: ActionSuspendPolicy, Value: "allow"},
			{Kind: ActionLEDMode, Value: "default"},
			{Kind: ActionFanProfile, Value: "auto"},
		}},
		ProfileMedia: {Actions: []Action{
			{Kind: ActionCPUGovernor, Value: "balanced"},
			{Kind: ActionBackground, Value: "pause", Services: []string{"indexing", "updates"}},
			{Kind: ActionNotifications, Value: "false"},
			{Kind: ActionRecording, Value: "false"},
			{Kind: ActionScreenTimeout, Value: "never"},
			{Kind: ActionSuspendPolicy, Value: "block"},
			{Kind: ActionLEDMode, Value: "default"},
			{Kind: ActionFanProfile, Value: "auto"},
		}},
		ProfileGame: {Actions: []Action{
			{Kind: ActionCPUGovernor, Value: "performance"},
			{Kind: ActionBackground, Value: "pause", Services: []string{"indexing", "updates", "sync", "zeroconf"}},
			{Kind: ActionNotifications, Value: "true"},
			{Kind: ActionRecording, Value: "true"},
			{Kind: ActionScreenTimeout, Value: "never"},
			{Kind: ActionSuspendPolicy, Value: "block"},
			{Kind: ActionLEDMode, Value: "off"},
			{Kind: ActionFanProfile, Value: "max"},
		}},
	}
}

// DecodeProfiles parses profile declarations from the existing JSON config
// format. It accepts either {"profiles":{"game":{"actions":[...]}}} or the
// profile map itself {"game":{"actions":[...]}}.
func DecodeProfiles(data []byte) (Profiles, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return Profiles{}, nil
	}
	var wrapper struct {
		Profiles Profiles `json:"profiles"`
	}
	if err := json.Unmarshal(data, &wrapper); err != nil {
		return nil, fmt.Errorf("session profiles: %w", err)
	}
	out := wrapper.Profiles
	if len(out) == 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("session profiles: %w", err)
		}
	}
	for name, p := range out {
		for i, a := range p.Actions {
			if strings.TrimSpace(a.Kind) == "" {
				return nil, fmt.Errorf("session profiles: %s action %d has no kind", name, i)
			}
			if a.Kind == ActionBackground && len(a.Services) == 0 && strings.TrimSpace(a.Value) != "" {
				// A pause/resume action with no explicit list means all
				// registered services of the default list.
				a.Services = []string{"indexing", "updates", "sync", "zeroconf"}
				p.Actions[i] = a
			}
		}
		out[name] = p
	}
	return out, nil
}

// MergeProfiles overlays override onto base. A profile present in override
// replaces that profile's whole action list, so users can reorder or clear it.
func MergeProfiles(base, override Profiles) Profiles {
	out := make(Profiles, len(base)+len(override))
	for name, p := range base {
		out[name] = cloneProfile(p)
	}
	for name, p := range override {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		out[name] = cloneProfile(p)
	}
	return out
}

func cloneProfile(p Profile) Profile {
	actions := make([]Action, len(p.Actions))
	for i, a := range p.Actions {
		a.Services = append([]string(nil), a.Services...)
		actions[i] = a
	}
	return Profile{Actions: actions}
}

// HasProfile reports whether name is declared.
func (m *Manager) HasProfile(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hasProfileLocked(name)
}

func (m *Manager) hasProfileLocked(name string) bool {
	_, ok := m.profiles[strings.ToLower(strings.TrimSpace(name))]
	return ok
}

// Profiles returns a copy of the effective declarations.
func (m *Manager) Profiles() Profiles {
	m.mu.Lock()
	defer m.mu.Unlock()
	return MergeProfiles(m.profiles, nil)
}

// SetProfiles replaces the effective declarations (for a config hot reload)
// without disturbing the active profile or its undo closures.
func (m *Manager) SetProfiles(profiles Profiles) error {
	p := MergeProfiles(DefaultProfiles(), profiles)
	for _, name := range []string{ProfileIdle, ProfileBrowse, ProfileMedia, ProfileGame} {
		if _, ok := p[name]; !ok {
			return fmt.Errorf("session: profile %q is missing", name)
		}
	}
	m.mu.Lock()
	m.profiles = p
	m.mu.Unlock()
	return nil
}

// Active is the current profile name.
func (m *Manager) Active() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active
}

// Enter switches to profile name: the previous profile's applied actions are
// unwound in reverse order, then the new profile's actions are applied in
// declared order. A failure while applying unwinds what was applied and
// returns the error.
func (m *Manager) Enter(name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasProfileLocked(name) {
		return fmt.Errorf("session: unknown profile %q", name)
	}
	// Entering the already-active profile is an idempotent no-op, including
	// the initial browse state whose actions were never applied.
	if name == m.active {
		return nil
	}
	var undoErr error
	if len(m.applied) > 0 {
		m.unwindLocked()
		if len(m.lastUndoFailed) > 0 {
			undoErr = fmt.Errorf("session: could not undo %s", strings.Join(m.lastUndoFailed, ", "))
		}
	}
	m.lastErr = ""
	err := m.applyLocked(name, m.active, m.dirty || m.markerExists())
	if err != nil {
		m.lastErr = err.Error()
		m.log("error", "session: profile %s failed: %v", name, err)
		if undoErr != nil {
			return errors.Join(err, undoErr)
		}
		return err
	}
	if undoErr != nil {
		m.lastErr = undoErr.Error()
		m.log("warn", "session: %v", undoErr)
		return undoErr
	}
	return nil
}

// Leave unwinds the active profile's actions in reverse order and removes the
// marker on success. It is used when no profile applies (for example when the
// user turns Game Mode off). The active profile becomes "".
func (m *Manager) Leave() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var err error
	if len(m.applied) > 0 {
		m.unwindLocked()
		if len(m.lastUndoFailed) > 0 {
			err = fmt.Errorf("session: could not undo %s", strings.Join(m.lastUndoFailed, ", "))
			m.lastErr = err.Error()
		}
	}
	m.active = ""
	m.applied = nil
	if err == nil {
		m.removeMarkerLocked()
	} else {
		m.writeMarkerLocked(marker{Active: "", Target: "", Previous: m.dirtyFrom, PID: os.Getpid(), StartedAt: m.now(), UpdatedAt: m.now()})
	}
	return err
}

// Reconcile is the startup check. If a crash marker exists, it applies the
// browse profile (setting the device back to the UI state) and removes the
// marker. A missing marker is a no-op. If markerPath is empty, there is
// nothing to reconcile.
func (m *Manager) Reconcile() (ReconcileReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rep := ReconcileReport{Target: ProfileBrowse}
	if m.marker == "" {
		return rep, nil
	}
	data, err := os.ReadFile(m.marker)
	if errors.Is(err, os.ErrNotExist) {
		m.clearDirtyLocked()
		return rep, nil
	}
	if err != nil {
		return rep, fmt.Errorf("session: read marker: %w", err)
	}
	m.dirty = true
	rep.Reconciled = true
	var mk marker
	if json.Unmarshal(data, &mk) == nil && mk.Active != "" {
		m.dirtyFrom = mk.Active
		rep.Dirty = mk.Active
	} else {
		m.dirtyFrom = "unknown"
		rep.Dirty = "unknown"
	}
	m.log("warn", "session: dirty profile %q found at startup; restoring %s", rep.Dirty, ProfileBrowse)
	// There are no in-memory undo closures after a crash: apply browse from
	// the current device state. Keep the dirty marker until browse succeeds.
	err = m.applyLocked(ProfileBrowse, rep.Dirty, true)
	if err != nil {
		m.lastErr = err.Error()
		return rep, err
	}
	m.removeMarkerLocked()
	rep.Actions = append([]ActionRecord(nil), m.last...)
	return rep, nil
}

// applyLocked applies a profile's actions in order. Caller holds m.mu.
func (m *Manager) applyLocked(name, previous string, keepMarker bool) error {
	start := m.now()
	writeDirty := m.marker != "" && (keepMarker || name != ProfileBrowse)
	if writeDirty {
		m.writeMarkerLocked(marker{
			Version: 1, Active: name, Target: name, Previous: previous,
			PID: os.Getpid(), StartedAt: start, UpdatedAt: start,
		})
		m.dirty = true
		m.dirtyFrom = name
	}
	records := make([]ActionRecord, 0, len(m.profiles[name].Actions))
	var undos []appliedAction
	fail := func(idx int, err error) error {
		records = append(records, ActionRecord{
			Kind: m.profiles[name].Actions[idx].Kind, Value: m.profiles[name].Actions[idx].Value,
			Services: append([]string(nil), m.profiles[name].Actions[idx].Services...),
			Status:   "failed", Detail: err.Error(), At: m.now(),
		})
		m.last = records
		// Unwind already-applied actions in reverse.
		for i := len(undos) - 1; i >= 0; i-- {
			if undos[i].undo != nil {
				if uerr := undos[i].undo(); uerr != nil {
					m.log("error", "session: undo %s after failure: %v", undos[i].summary, uerr)
					m.lastUndoFailed = append(m.lastUndoFailed, undos[i].summary)
				}
				m.lastUndo = append([]string{undos[i].summary}, m.lastUndo...)
			}
		}
		m.lastUndoAt = m.now()
		m.applied = nil
		m.active = ""
		// A failed browse apply/restore (including startup recovery) keeps the
		// marker so the next start retries browse. Other failed transitions
		// unwound cleanly back to the base state and can clear it.
		if len(m.lastUndoFailed) == 0 && name != ProfileBrowse {
			m.removeMarkerLocked()
		} else if m.marker != "" {
			m.writeMarkerLocked(marker{Version: 1, Active: "", Target: ProfileBrowse, Previous: previous, PID: os.Getpid(), StartedAt: start, UpdatedAt: m.now(), Actions: records})
			m.dirty = true
			m.dirtyFrom = previous
			if m.dirtyFrom == "" {
				m.dirtyFrom = name
			}
		}
		return fmt.Errorf("session: apply %s/%s: %w", name, m.profiles[name].Actions[idx].Kind, err)
	}
	for i, a := range m.profiles[name].Actions {
		undo, err := m.backend.ApplyAction(a)
		if err != nil {
			if errors.Is(err, ErrUnsupported) {
				m.log("info", "session: skip %s (%s): %v", a.Kind, SummarizeAction(a), err)
				records = append(records, ActionRecord{
					Kind: a.Kind, Value: a.Value, Services: append([]string(nil), a.Services...),
					Status: "skipped", Detail: err.Error(), At: m.now(),
				})
				continue
			}
			return fail(i, err)
		}
		if undo == nil {
			records = append(records, ActionRecord{
				Kind: a.Kind, Value: a.Value, Services: append([]string(nil), a.Services...),
				Status: "unchanged", At: m.now(),
			})
			continue
		}
		summary := SummarizeAction(a)
		undos = append(undos, appliedAction{summary: summary, undo: undo})
		records = append(records, ActionRecord{
			Kind: a.Kind, Value: a.Value, Services: append([]string(nil), a.Services...),
			Status: "applied", At: m.now(),
		})
		m.log("info", "session: applied %s -> %s", name, summary)
	}
	m.active = name
	m.applied = undos
	m.last = records
	m.lastUndoFailed = nil
	if m.marker != "" {
		if name == ProfileBrowse {
			m.removeMarkerLocked()
		} else {
			// The dirty marker was written before the first action (so a
			// crash mid-apply is detected); it already names this profile.
			m.dirty = true
			m.dirtyFrom = name
		}
	}
	return nil
}

// unwindLocked runs the active undo closures in reverse order. Caller holds m.mu.
func (m *Manager) unwindLocked() {
	m.lastUndo = nil
	m.lastUndoFailed = nil
	for i := len(m.applied) - 1; i >= 0; i-- {
		item := m.applied[i]
		m.lastUndo = append(m.lastUndo, item.summary)
		if item.undo != nil {
			if err := item.undo(); err != nil {
				m.log("warn", "session: undo %s: %v", item.summary, err)
				m.lastUndoFailed = append(m.lastUndoFailed, item.summary)
			}
		}
	}
	m.lastUndoAt = m.now()
	m.applied = nil
}

func (m *Manager) markerExists() bool {
	if m.marker == "" {
		return false
	}
	_, err := os.Stat(m.marker)
	return err == nil
}

func (m *Manager) clearDirtyLocked() {
	m.dirty = false
	m.dirtyFrom = ""
}

func (m *Manager) writeMarkerLocked(mk marker) {
	if m.marker == "" {
		return
	}
	data, err := json.MarshalIndent(mk, "", "  ")
	if err != nil {
		m.log("warn", "session: could not encode marker: %v", err)
		return
	}
	if dir := filepath.Dir(m.marker); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			m.log("warn", "session: could not create marker folder: %v", err)
			return
		}
	}
	tmp := m.marker + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		m.log("warn", "session: could not write marker: %v", err)
		return
	}
	if err := os.Rename(tmp, m.marker); err != nil {
		// Windows rename cannot replace an existing file on some versions.
		_ = os.Remove(m.marker)
		if err2 := os.Rename(tmp, m.marker); err2 != nil {
			_ = os.Remove(tmp)
			m.log("warn", "session: could not replace marker: %v", err2)
		}
	}
}

func (m *Manager) removeMarkerLocked() {
	if m.marker != "" {
		if err := os.Remove(m.marker); err != nil && !errors.Is(err, os.ErrNotExist) {
			m.log("warn", "session: could not remove marker: %v", err)
		}
		_ = os.Remove(m.marker + ".tmp")
	}
	m.clearDirtyLocked()
}

// Snapshot returns the current profile, last applied actions and last undo set.
func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Snapshot{
		Active:      m.active,
		Dirty:       m.dirty,
		DirtyFrom:   m.dirtyFrom,
		LastApplied: append([]ActionRecord(nil), m.last...),
		LastUndo:    append([]string(nil), m.lastUndo...),
		LastUndoAt:  m.lastUndoAt,
		LastError:   m.lastErr,
	}
}

// SummarizeAction renders one action as a short diagnostics token.
func SummarizeAction(a Action) string {
	kind := strings.TrimSpace(a.Kind)
	if kind == "" {
		kind = "unknown"
	}
	val := strings.TrimSpace(a.Value)
	if kind == ActionBackground && len(a.Services) > 0 {
		if val != "" {
			return kind + "=" + val + "(" + strings.Join(a.Services, ",") + ")"
		}
		return kind + "(" + strings.Join(a.Services, ",") + ")"
	}
	if val == "" {
		return kind
	}
	return kind + "=" + val
}

func summarizeRecord(r ActionRecord) string {
	a := Action{Kind: r.Kind, Value: r.Value, Services: r.Services}
	s := SummarizeAction(a)
	if r.Status != "" && r.Status != "applied" {
		s += " [" + r.Status + "]"
	}
	return s
}

// DiagnosticsLines renders the active profile and the last applied/undo sets.
func (m *Manager) DiagnosticsLines() []string {
	s := m.Snapshot()
	active := s.Active
	if active == "" {
		active = "none"
	}
	line := "Session      : active=" + active
	if s.Dirty {
		line += " (dirty marker from " + s.DirtyFrom + ")"
	}
	lines := []string{line}
	if len(s.LastApplied) == 0 {
		lines = append(lines, "Session acts : none")
	} else {
		parts := make([]string, 0, len(s.LastApplied))
		for _, r := range s.LastApplied {
			parts = append(parts, summarizeRecord(r))
		}
		lines = append(lines, "Session acts : "+strings.Join(parts, ", "))
	}
	if len(s.LastUndo) == 0 {
		lines = append(lines, "Session undo : none")
	} else {
		lines = append(lines, "Session undo : "+strings.Join(s.LastUndo, ", "))
	}
	if s.LastError != "" {
		lines = append(lines, "Session err  : "+s.LastError)
	}
	return lines
}

// LastUndoSummary is the compact one-line form Settings shows.
func (s Snapshot) LastUndoSummary() string {
	if len(s.LastUndo) == 0 {
		return ""
	}
	return strings.Join(s.LastUndo, ", ")
}
