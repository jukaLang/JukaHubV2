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
// A late run engages that core's frameskip lever for this game on its next
// launch, as hard as the shortfall asks for; two full-speed runs take it back
// off. A run below 60% of the game's rate engages at once — a game that slow
// is not a loading screen — while a milder dip still needs two runs in a row.
// The measurement is the app's own: the line is RetroArch's mean over its last
// 2048 presented frames, and it is the same reading the Shader speed row
// shows. On a PS2 or GameCube start the Shader speed check is not measuring,
// the governor takes a reading itself (prepareFrameskipProbe): it times
// RetroArch's command-port answers while the game plays, because that port is
// polled once per emulated frame, so it works on ARMSX2's Vulkan output and on
// a driver that never pans /dev/fb0. The probe starts about nine seconds after
// the launch and samples again every ten, so a game as slow as 2.39 FPS has a
// reading from one ordinary play session; RetroArch's own line, which needs
// 4096 frames, stays the fallback when the port cannot answer. A game with no
// run recorded yet also takes the Shader speed row's last reading, so a game
// measured there gets the lever on its very next start instead of after one
// more run.
//
// Which lever that is, per core (both are launch-time settings, so the loop is
// the honest mechanism):
//
//   - GameCube/Wii: nothing. The governor used to leave dolphin_vi_skip on for
//     a game that measured late, and on this chip every frame is late: Dolphin
//     then skips the VI update on every frame (CoreTiming.cpp's GetVISkip, a
//     20 ms threshold against a 535 ms frame at 1.9 FPS), and a boot sequence
//     that waits on the VI stops at its intro (dolphin_speed.go's file
//     comment). The lever is the player's own row now — Settings → GameCube
//     frame skipping → On — and no measured reading can turn it on for them.
//   - PS2: armsx2_ee_cycle_skip, the core's own value for the shortfall:
//     "mild" below full speed, "moderate" under 60% of the rate, "maximum"
//     under 30%. ARMSX2 has no adaptive cycle skip — the value is the core's
//     setting for the run — so this is the nearest trade the core has to a
//     frameskip (emuspeed.go's table comment), engaged only for a game that
//     measured late.
//
// The rows stay the player's: a non-default choice (GameCube frame skipping
// On or Off, PS2 cycle skip Mild, Moderate or Maximum) is never overridden and
// is not even measured against, and at "Emulators' own" speed the app leaves
// the core alone. A reading that says little (a run under frameskipAutoMinRun,
// the threaded-video "no estimate" case when the Shader speed row has nothing
// either, RetroArch's "uneven" pause correction, fast-forward) changes
// nothing. The lever is written through raScopeApply, so it is this launch's
// only and the file goes back when RetroArch exits.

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
	// scene, one full-speed run a menu the player left the game on. A run far
	// below the rate (frameskipAutoModerateShare) is not a loading scene and
	// engages on its own.
	frameskipAutoEngageRuns  = 2
	frameskipAutoReleaseRuns = 2
	// frameskipAutoMinRun is the shortest play a reading is taken from: a game
	// that quit in its first half minute never settled into its frame rate.
	frameskipAutoMinRun = 30 * time.Second
	// frameskipAutoModerateShare and frameskipAutoMaximumShare are how far
	// below the game's rate a reading has to be for the higher values of the
	// lever: under 60% asks for moderate, under 30% for the core's maximum.
	frameskipAutoModerateShare = 0.60
	frameskipAutoMaximumShare  = 0.30
	// frameskipAutoLevels is the top of the shortfall scale: 1 is a mild dip,
	// 3 the core's maximum. The PS2 names a value for each
	// (ps2CycleSkipForLevel, emuspeed.go); the GameCube gets no level, because
	// its VI Skip is written off by every level and is the player's row alone.
	frameskipAutoLevels = 3
)

// frameskipAutoState is one game's reading, kept between launches. Engaged is
// what the next launch writes; Level is how much of the lever it gets (1 to
// frameskipAutoLevels), and SlowRuns and FastRuns are the consecutive
// readings behind it.
type frameskipAutoState struct {
	Engaged  bool      `json:"engaged,omitempty"`
	Level    int       `json:"level,omitempty"`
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

// frameskipProbeMode marks the governor's own command-port reading in the
// Shader speed results (it is not a look, so no look's name is ever put on it).
const frameskipProbeMode = "frameskip"

// frameskipProbeKey is where the governor's own reading lives in
// data/shader-speed.json: a key no ROM path has, so the Shader speed row,
// which looks up the ROM path, never shows it and a look's result for the game
// is never overwritten.
func frameskipProbeKey(gamePath string) string {
	key := frameskipAutoKey(gamePath)
	if key == "" {
		return ""
	}
	return key + "\x00frameskip"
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

// frameskipAutoWantedLevel is how hard a reading at fps of target asks for:
// 0 at full speed, 1 for a dip, 2 under frameskipAutoModerateShare and 3 (the
// core's maximum) under frameskipAutoMaximumShare.
func frameskipAutoWantedLevel(fps, target float64) int {
	if fps <= 0 || target <= 0 {
		return 0
	}
	share := fps / target
	switch {
	case share >= shaderSpeedFullShare:
		return 0
	case share < frameskipAutoMaximumShare:
		return frameskipAutoLevels
	case share < frameskipAutoModerateShare:
		return 2
	}
	return 1
}

// frameskipAutoRecordLevel is the level an engaged record asks for: its own
// level, or — for a record written before levels — the level its numbers ask
// for.
func frameskipAutoRecordLevel(st frameskipAutoState) int {
	if st.Level >= frameskipAutoLevels {
		return frameskipAutoLevels
	}
	if st.Level > 0 {
		return st.Level
	}
	if lvl := frameskipAutoWantedLevel(st.FPS, st.Target); lvl > 1 {
		return lvl
	}
	return 1
}

// frameskipAutoLevel is how much of the lever this game's next launch gets: 0
// for none, up to frameskipAutoLevels. The newest of its record, the governor's
// own frame count and the Shader speed row's reading decides: a short session's
// fresh reading is not thrown away because an older record said otherwise, and
// an older probe cannot hide a newer full-speed look. A reading can hold or
// raise the lever, never release it — that still takes two full-speed runs
// through frameskipAutoMeasure. Main thread.
func frameskipAutoLevel(gamePath string) int {
	key := frameskipAutoKey(gamePath)
	if key == "" {
		return 0
	}
	var reading shaderSpeedResult
	have := false
	for _, rk := range []string{frameskipProbeKey(key), key} {
		if r, ok := shaderSpeedCached(rk); ok && r.FPS > 0 && r.Target > 0 && (!have || r.At.After(reading.At)) {
			reading, have = r, true
		}
	}
	frameskipAutoMu.Lock()
	st, ok := frameskipAutoReadLocked(frameskipAutoStore())[key]
	frameskipAutoMu.Unlock()
	if ok && (!have || !st.At.Before(reading.At)) {
		// The record is the newest word on this game.
		if !st.Engaged {
			return 0
		}
		return frameskipAutoRecordLevel(st)
	}
	level := 0
	if ok && st.Engaged {
		level = frameskipAutoRecordLevel(st)
	}
	if have {
		if want := frameskipAutoWantedLevel(reading.FPS, reading.Target); want > level {
			level = want
		}
	}
	if level >= 2 || (ok && st.Engaged) {
		return level
	}
	return 0
}

// frameskipAutoEngaged reports whether this game's next launch turns the
// core's frameskip lever on. Main thread.
func frameskipAutoEngaged(gamePath string) bool {
	return frameskipAutoLevel(gamePath) > 0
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
			ps2CycleSkipFrom(appConfig) == ps2CycleSkipAuto &&
			!ps2AccurateChosen(game.Path)
	case dolphinIsSystem(game.System):
		// Never: VI Skip is what stops a GameCube game at its intro on this
		// chip, and a game that measures 1.9 FPS is exactly the one it would
		// engage for. The frame-skipping row is the player's opt-in.
		return false
	}
	return false
}

// prepareFrameskipProbe runs on a PS2 or GameCube start the Shader speed check
// is not measuring (no look): the governor needs to know how far below its rate
// the game runs, and RetroArch's own log line needs 4096 frames — half an hour
// at 2.39 FPS. It starts a quiet run that times the command port's answers
// (shaderSpeedPingFPS) and keeps the result under frameskipProbeKey, for the
// next launch. The port needs no framebuffer, so this measures the PS2's
// Vulkan output and a KMS/DRM panel too. Main thread.
func prepareFrameskipProbe(launcher string, game libraryGame) {
	if !frameskipProbeWanted(launcher, game) {
		return
	}
	if videoFilterIsLook(videoFilterLaunchMode(game.Path)) {
		return // the Shader speed check is already measuring this launch
	}
	port := scopeRetroArchCommandPort(launcher, true)
	if port == 0 {
		return // no command port: no frame pace to take
	}
	shaderSpeedStartKey(game.Path, frameskipProbeKey(game.Path), frameskipProbeMode, port, true)
}

// frameskipProbeWanted reports whether a start gets the command-port reading.
// The PS2 gets it because its governor needs the number to pick a cycle skip;
// a GameCube start gets it because the number is the only way anyone can say
// how far from playable the chip is — the governor writes no lever for the
// GameCube (frameskipAutoAllowed is false there), so the reading is all the
// launch leaves behind: data/shader-speed.json under frameskipProbeKey and a
// "shader:" log line with the title's FPS. Pure.
func frameskipProbeWanted(launcher string, game libraryGame) bool {
	if appConfig == nil || !retroArchLauncher(launcher) {
		return false
	}
	if frameskipAutoAllowed(launcher, game) {
		return true
	}
	// The GameCube's own levers are the player's; the measurement is not a
	// lever, so it is taken anyway, but only from a Dolphin launch JukaHub
	// really starts (a NextUI pak's launch.sh is not one).
	return dolphinIsSystem(game.System) && dolphinLauncherPlays(launcher, game.System)
}

// frameskipAutoMeasure folds one finished game's RetroArch log into the
// record (gameDiagLaunch.exited, reaper goroutine). It changes nothing when
// neither the log nor one of the app's own readings (the governor's frame
// count, the Shader speed row) has a usable value, the game ran too briefly,
// or the frameskip row is the player's own.
func frameskipAutoMeasure(game libraryGame, launcher, logPath string, ranFor time.Duration) {
	if strings.TrimSpace(logPath) == "" || ranFor < frameskipAutoMinRun || !frameskipAutoAllowed(launcher, game) {
		return
	}
	text, ok := frameskipAutoReadTail(logPath)
	if !ok {
		return
	}
	key := frameskipAutoKey(game.Path)
	if key == "" {
		return
	}
	// The governor's own command-port reading for the game, or the Shader
	// speed row's (a look's frame count or an earlier log line): the launch
	// may have taken one, and the log may have no estimate of its own.
	values := shaderSpeedReadFile()
	var shader shaderSpeedResult
	hasShader := false
	for _, rk := range []string{frameskipProbeKey(key), key} {
		if r, ok := values[rk]; ok && r.FPS > 0 && r.Target > 0 && (!hasShader || r.At.After(shader.At)) {
			shader, hasShader = r, true
		}
	}
	shaderOK := hasShader && shader.FPS > 0 && shader.Target > 0
	reading, found := shaderSpeedParseLog(text)
	guess := shaderSpeedTarget(game.Path)
	fps, target, why := shaderSpeedLogFPS(reading, found, guess)
	if fps <= 0 || target <= 0 {
		// RetroArch has no estimate to give (threaded video turns its monitor
		// line off, and a run can end before it has one): the row's reading is
		// the same measurement, taken by the other reader. A reading that
		// exists but cannot be trusted (a pause, fast-forward) is not replaced
		// by an older one.
		if shaderOK {
			fps, target, why = shader.FPS, shader.Target, ""
		}
	}
	if why != "" || fps <= 0 || target <= 0 {
		return
	}
	late := fps < target*shaderSpeedFullShare
	want := frameskipAutoWantedLevel(fps, target)

	frameskipAutoMu.Lock()
	defer frameskipAutoMu.Unlock()
	path := frameskipAutoStore()
	all := frameskipAutoReadLocked(path)
	st, had := all[key]
	if !had && shaderOK {
		// No run recorded yet, so this launch may have applied the lever from
		// the row's reading (frameskipAutoLevel): keep that state, and let the
		// runs below decide when two full-speed ones take it back off.
		if lvl := frameskipAutoWantedLevel(shader.FPS, shader.Target); lvl > 0 {
			st.Engaged, st.Level = true, lvl
		}
	}
	was, wasLevel := st.Engaged, st.Level
	st.FPS, st.Target, st.At = fps, target, time.Now()
	if late {
		st.SlowRuns++
		st.FastRuns = 0
		if want > st.Level {
			st.Level = want
		}
	} else {
		st.FastRuns++
		st.SlowRuns = 0
	}
	switch {
	case !st.Engaged && (want >= 2 || st.SlowRuns >= frameskipAutoEngageRuns):
		st.Engaged = true
	case st.Engaged && st.FastRuns >= frameskipAutoReleaseRuns:
		st.Engaged = false
		st.Level = 0
	}
	all[key] = st
	if err := frameskipAutoWriteLocked(path, all); err != nil {
		logWarn("emulation", "frameskip: cannot keep this game's reading: %v", err)
		return
	}
	switch {
	case st.Engaged && !was, st.Engaged && was && st.Level > wasLevel:
		logInfo("emulation", "frameskip: %s measured %.1f of %.0f FPS (%.0f%% of its rate); its next start turns frameskip on", filepath.Base(game.Path), fps, target, fps/target*100)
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
