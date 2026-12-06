package main

// frameskip_auto.go — the measured shortfall, carried to the next launch.
//
// A libretro frontend gives the core its options when the core is loaded; no
// command in RetroArch's network interface changes Dolphin's VI Skip or
// ARMSX2's EE cycle skip in a core that is already running (checked against
// the commands the app's own in-game menu uses: PAUSE_TOGGLE, SAVE_STATE,
// SCREENSHOT, SHOW_MSG, RESET — none of them a core option). So the app's
// runtime answer is a loop across launches: RetroArch's own frame-timing line,
// which the app already reads when a game ends (shaderSpeedParseLog and
// shaderSpeedLogFPS, shader_speed.go), says whether the game held its rate.
// Two runs late in a row engage that core's frameskip lever for this game on
// its next launch; two full-speed runs take it back off. The measurement is
// the app's own: the line is RetroArch's mean over its last 2048 presented
// frames, and it is the same reading the Shader speed row shows.
//
// Which lever that is, per core (both are launch-time settings, so the loop is
// the honest mechanism):
//
//   - GameCube/Wii: dolphin_vi_skip on. Dolphin then decides within the run
//     when to skip a VI update (VI Skip is adaptive in the core); JukaHub only
//     leaves it on for a game that measured late.
//   - PS2: armsx2_ee_cycle_skip at its gentlest value, "mild". ARMSX2 has no
//     adaptive cycle skip — the value is the core's setting for the run — so
//     this is the nearest trade the core has to a frameskip (emuspeed.go's
//     table comment), engaged only for a game that measured late.
//
// The rows stay the player's: a non-default choice (GameCube frame skipping
// On or Off, PS2 cycle skip Mild, Moderate or Maximum) is never overridden and
// is not even measured against, and at "Emulators' own" speed the app leaves
// the core alone. A reading that says little (a run under frameskipAutoMinRun,
// the threaded-video "no estimate" case, RetroArch's "uneven" pause correction,
// fast-forward) changes nothing. The lever is written through raScopeApply, so
// it is this launch's only and the file goes back when RetroArch exits.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// frameskipAutoName is the record in JukaHub's data folder.
	frameskipAutoName = "frameskip-auto.json"
	// frameskipAutoEngageRuns and frameskipAutoReleaseRuns are consecutive
	// readings needed to change the lever: one late run can be a loading-heavy
	// scene, one full-speed run a menu the player left the game on.
	frameskipAutoEngageRuns  = 2
	frameskipAutoReleaseRuns = 2
	// frameskipAutoMinRun is the shortest play a reading is taken from: a game
	// that quit in its first half minute never settled into its frame rate.
	frameskipAutoMinRun = 30 * time.Second
	// frameskipAutoPS2Value is the cycle skip engaged for a late PS2 game: the
	// gentlest one ARMSX2 offers, since the core's own warning is that a higher
	// setting can break a game.
	frameskipAutoPS2Value = "mild"
)

// frameskipAutoState is one game's reading, kept between launches. Engaged is
// what the next launch writes; SlowRuns and FastRuns are the consecutive
// readings behind it.
type frameskipAutoState struct {
	Engaged  bool      `json:"engaged,omitempty"`
	SlowRuns int       `json:"slowRuns,omitempty"`
	FastRuns int       `json:"fastRuns,omitempty"`
	FPS      float64   `json:"fps,omitempty"`
	Target   float64   `json:"target,omitempty"`
	At       time.Time `json:"at,omitempty"`
}

// frameskipAutoStore is where the record lives; a test points it at a
// temporary folder. "" when the data folder is not known (no readings then).
var frameskipAutoStore = func() string {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, frameskipAutoName)
}

var frameskipAutoMu sync.Mutex

// frameskipAutoKey is a game's key: its ROM path, cleaned.
func frameskipAutoKey(gamePath string) string {
	gamePath = strings.TrimSpace(gamePath)
	if gamePath == "" {
		return ""
	}
	return filepath.Clean(gamePath)
}

// frameskipAutoReadLocked loads the record. A file that cannot be read is
// treated as no record: a measurement is not worth failing a launch over.
func frameskipAutoReadLocked(path string) map[string]frameskipAutoState {
	out := map[string]frameskipAutoState{}
	if path == "" {
		return out
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		out = map[string]frameskipAutoState{}
	}
	return out
}

func frameskipAutoWriteLocked(path string, m map[string]frameskipAutoState) error {
	if path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return AtomicWrite(path, append(raw, '\n'), 0o644)
}

// frameskipAutoEngaged reports whether this game's last measured runs were
// late, so its next launch turns the core's frameskip lever on. Main thread.
func frameskipAutoEngaged(gamePath string) bool {
	key := frameskipAutoKey(gamePath)
	if key == "" {
		return false
	}
	frameskipAutoMu.Lock()
	defer frameskipAutoMu.Unlock()
	st, ok := frameskipAutoReadLocked(frameskipAutoStore())[key]
	return ok && st.Engaged
}

// frameskipAutoAllowed reports whether the lever is the app's to move for this
// launch: a RetroArch start of that console on the handheld, a speed level
// that is not "Emulators' own", and the player's frameskip row at its default
// (Automatic for the GameCube, Off for the PS2). A non-default row is the
// player's choice and is never measured against or overridden.
func frameskipAutoAllowed(launcher string, game libraryGame) bool {
	if appConfig == nil {
		return false
	}
	switch {
	case game.System == ps2SystemName:
		return ps2SoC() != "" && retroArchLauncher(launcher) && !nextuiIsPakLauncher(launcher) &&
			ps2LauncherPlays(launcher, game.System) &&
			emuSpeedLevelFor(appConfig, game.System) != emuSpeedOwn &&
			ps2CycleSkipFrom(appConfig) == ps2CycleSkipOff &&
			!ps2AccurateChosen(game.Path)
	case dolphinIsSystem(game.System):
		return dolphinSoC() != "" && retroArchLauncher(launcher) && !nextuiIsPakLauncher(launcher) &&
			dolphinLauncherPlays(launcher, game.System) &&
			dolphinSpeedLevel(appConfig) != dolphinSpeedOwn &&
			dolphinFrameskipFrom(appConfig) == dolphinFrameskipAuto
	}
	return false
}

// frameskipAutoMeasure folds one finished game's RetroArch log into the
// record (gameDiagLaunch.exited, reaper goroutine). It changes nothing when
// the log has no usable frame-timing line, the game ran too briefly, or the
// frameskip row is the player's own.
func frameskipAutoMeasure(game libraryGame, launcher, logPath string, ranFor time.Duration) {
	if strings.TrimSpace(logPath) == "" || ranFor < frameskipAutoMinRun || !frameskipAutoAllowed(launcher, game) {
		return
	}
	text, ok := frameskipAutoReadTail(logPath)
	if !ok {
		return
	}
	reading, found := shaderSpeedParseLog(text)
	if !found || reading.Hz <= 0 {
		return
	}
	guess := shaderSpeedTarget(game.Path)
	fps, target, why := shaderSpeedLogFPS(reading, found, guess)
	if why != "" || fps <= 0 || target <= 0 {
		return
	}
	late := fps < target*shaderSpeedFullShare

	key := frameskipAutoKey(game.Path)
	if key == "" {
		return
	}
	frameskipAutoMu.Lock()
	defer frameskipAutoMu.Unlock()
	path := frameskipAutoStore()
	all := frameskipAutoReadLocked(path)
	st := all[key]
	st.FPS, st.Target, st.At = fps, target, time.Now()
	if late {
		st.SlowRuns++
		st.FastRuns = 0
	} else {
		st.FastRuns++
		st.SlowRuns = 0
	}
	was := st.Engaged
	switch {
	case !st.Engaged && st.SlowRuns >= frameskipAutoEngageRuns:
		st.Engaged = true
	case st.Engaged && st.FastRuns >= frameskipAutoReleaseRuns:
		st.Engaged = false
	}
	all[key] = st
	if err := frameskipAutoWriteLocked(path, all); err != nil {
		logWarn("emulation", "frameskip: cannot keep this game's reading: %v", err)
		return
	}
	switch {
	case st.Engaged && !was:
		logInfo("emulation", "frameskip: %s measured %.1f of %.0f FPS over %d runs; its next start turns frameskip on", filepath.Base(game.Path), fps, target, st.SlowRuns)
	case !st.Engaged && was:
		logInfo("emulation", "frameskip: %s measured %.1f of %.0f FPS; frameskip goes back to your setting", filepath.Base(game.Path), fps, target)
	}
}

// frameskipAutoReadTail reads the end of a RetroArch log, where its frame
// timing is written when the game closes. ok is false when the file cannot be
// read.
func frameskipAutoReadTail(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", false
	}
	const tail = 64 << 10
	if size := info.Size(); size > tail {
		if _, err := f.Seek(size-tail, 0); err != nil {
			return "", false
		}
	}
	buf := make([]byte, tail)
	n, err := f.Read(buf)
	if n <= 0 && err != nil {
		return "", false
	}
	return string(buf[:n]), true
}
