package main

// lowbattery.go — the last 3% protection layer.
//
// 3% and the 5% warning are the Auto levels; Settings → Power can move both
// (batterywarn.go), and the decisions below take the levels as arguments.
//
// A handheld that dies mid-save corrupts the SD card, and RetroArch writes to
// that card constantly. So when the battery gets critical *while a game is
// running*, the guard:
//
//  1. asks RetroArch to write a save state and quit, through its network
//     command interface (UDP on 127.0.0.1, `network_cmd_enable` in
//     retroarch.cfg);
//  2. syncs the filesystems once the emulator has exited;
//  3. suspends the device (or explains why it could not).
//
// A game no state can be saved for (a port, Wine, an Android game…) is held
// instead: stopped where it is under JukaHub's own sleep, which powers the
// device off cleanly ten minutes later unless a charger comes
// (instantresume.go).
//
// The guard is deliberately conservative:
//   - it never acts while the battery is charging (a cable in and the level
//     not falling, batteryHoldingCharge), or when the level is unknown;
//   - it only auto-saves/suspends when a game is actually running, so reading a
//     note at 2% does not put the device to sleep without warning;
//   - it acts at most once per low-battery episode, which only a charger ends
//     (a failed save must not loop forever on an SD card that is about to
//     lose power); the hold does not count, but holds once;
//   - the suspend write is bounded and never powers the device off. A hard
//     shutdown at an unknown point is exactly what this file exists to avoid.
//
// Everything that decides *what* to do is pure and tested; the I/O half is
// small, bounded and platform-guarded.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// criticalBatteryPct is where the guard saves and suspends.
	criticalBatteryPct = 3
	// lowBatteryWarnPct is where the user is told to plug in.
	lowBatteryWarnPct = 5

	// retroArchDefaultNetCmdPort is RetroArch's own default for
	// `network_cmd_port`; a config that never mentions the port uses it.
	retroArchDefaultNetCmdPort = 55355

	// lowBatteryNetCmdTimeout bounds the UDP round trip. The interface is
	// local, so a missing listener fails immediately; the timeout only covers
	// a wedged emulator.
	lowBatteryNetCmdTimeout = 900 * time.Millisecond
	// lowBatteryQuitWait is how long the guard waits for the emulator to exit
	// after QUIT before syncing and suspending anyway.
	lowBatteryQuitWait = 8 * time.Second
	// lowBatterySaveDelay gives RetroArch a moment to flush the state file
	// before QUIT is sent.
	lowBatterySaveDelay = 700 * time.Millisecond
	// lowBatterySyncTimeout bounds `sync`, which can hang on a failing card.
	lowBatterySyncTimeout = 15 * time.Second
	// lowBatteryHoldGrace is how long a game the guard held asleep
	// (instantresume.go) plays on after a wake with no charger before the
	// guard acts again: time to plug one in.
	lowBatteryHoldGrace = 45 * time.Second
	// lowBatteryEpisodeClear is how far above the guard's levels the charge
	// must be to start a new low-battery episode without a charger seen.
	lowBatteryEpisodeClear = 10
)

// batteryGuardAction is what the guard wants to do at the current charge.
type batteryGuardAction int

const (
	batteryGuardIdle batteryGuardAction = iota
	batteryGuardWarn
	batteryGuardProtect
)

// batteryGuardActionFor is the whole decision, kept pure so every edge case is
// Tests call this seam directly; it is kept for their table cases.
// a table row instead of a handheld that sleeps in someone's hands.
func batteryGuardActionFor(percent int, charging, gameRunning, alreadyActed, alreadyWarned bool) batteryGuardAction {
	return batteryGuardActionAt(percent, lowBatteryWarnPct, criticalBatteryPct, charging, gameRunning, alreadyActed, alreadyWarned)
}

// batteryGuardActionAt is batteryGuardActionFor at the levels Settings picked
// (batterywarn.go): warnPct for the message, savePct for the save and
// suspend. A save level above the warning level saves a game before any
// message, and still only warns at warnPct with no game running. Pure.
func batteryGuardActionAt(percent, warnPct, savePct int, charging, gameRunning, alreadyActed, alreadyWarned bool) batteryGuardAction {
	if percent < 0 || charging {
		return batteryGuardIdle
	}
	if percent > max(warnPct, savePct) {
		return batteryGuardIdle
	}
	if percent <= savePct && gameRunning && !alreadyActed {
		return batteryGuardProtect
	}
	if alreadyWarned || alreadyActed || percent > warnPct {
		return batteryGuardIdle
	}
	return batteryGuardWarn
}

// lowBatteryGuardEnabled reads the setting; it defaults to on, like the battery
// saver, because the failure it prevents (a corrupted SD card) is not something
// most people would know to opt into.
func lowBatteryGuardEnabled(config *Config) bool {
	if config == nil {
		return false
	}
	if v, ok := customValue(config.Variables.Custom, "lowBatteryGuard"); ok {
		return coerceBool(v)
	}
	return true
}

// --- RetroArch configuration -------------------------------------------------

// networkCmdEnabled reports whether a retroarch.cfg enables the network command
// interface. RetroArch writes `key = "value"` lines; both quoted and bare
// values are accepted because hand-edited configs contain both.
func networkCmdEnabled(cfg string) bool {
	v, ok := retroArchConfigValue(cfg, "network_cmd_enable")
	return ok && strings.EqualFold(v, "true")
}

// networkCmdPort reads `network_cmd_port`, falling back to RetroArch's default
// when the key is missing, unparsable or out of range.
func networkCmdPort(cfg string) int {
	v, ok := retroArchConfigValue(cfg, "network_cmd_port")
	if ok {
		if p, err := strconv.Atoi(v); err == nil && p > 0 && p < 65536 {
			return p
		}
	}
	return retroArchDefaultNetCmdPort
}

// retroArchConfigValue finds the last occurrence of key, which is the one
// RetroArch itself would apply, and strips quotes and trailing comments.
func retroArchConfigValue(cfg, key string) (string, bool) {
	value, found := "", false
	for _, line := range strings.Split(cfg, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(line[:eq]), key) {
			continue
		}
		v := strings.TrimSpace(line[eq+1:])
		if i := strings.IndexByte(v, '#'); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		v = strings.Trim(v, `"'`)
		value, found = strings.TrimSpace(v), true
	}
	return value, found
}

// retroArchConfigCandidates lists the config locations the handheld firmwares
// and desktop builds use, best first. JUKAHUB_RETROARCH_CFG wins when set.
func retroArchConfigCandidates() []string {
	if override := strings.TrimSpace(os.Getenv("JUKAHUB_RETROARCH_CFG")); override != "" {
		return []string{override}
	}
	// The TrimUI firmware's RetroArch folder first, the config beside
	// ra64.trimui before a .retroarch/retroarch.cfg (raRetroArchConfigPaths):
	// the first file found here is the one every reader takes.
	out := append([]string(nil), raRetroArchConfigPaths...)
	home, _ := os.UserHomeDir()
	for _, base := range []string{"/mnt/SDCARD", "/mnt/sdcard"} {
		out = append(out,
			filepath.Join(base, "RetroArch", "retroarch.cfg"),
			filepath.Join(base, "retroarch", "retroarch.cfg"),
			filepath.Join(base, "Emus", "RetroArch", "retroarch.cfg"),
		)
	}
	if IsWindows() {
		// A Windows RetroArch keeps retroarch.cfg beside retroarch.exe.
		if exe := emuWinExe("RetroArch"); exe != "" {
			out = append(out, filepath.Join(filepath.Dir(exe), "retroarch.cfg"))
		}
	} else {
		// The handheld RetroArch the Emulators page found when it is not in
		// /mnt/SDCARD/RetroArch (another card, Apps/RetroArch).
		out = append(out, raConfigsIn(filepath.Dir(filepath.Dir(deviceRetroArchCoresDir())))...)
	}
	if home != "" {
		out = append(out,
			filepath.Join(home, ".config", "retroarch", "retroarch.cfg"),
			filepath.Join(home, ".retroarch", "retroarch.cfg"),
		)
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		out = append(out, filepath.Join(dir, "RetroArch", "retroarch.cfg"))
	}
	return out
}

// retroArchConfig reads the first readable candidate. It returns the text, the
// path it came from, and whether one was found at all.
func retroArchConfig() (text, path string, ok bool) {
	candidates := retroArchConfigCandidates()
	for _, candidate := range candidates {
		data, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		if raPathChanged("config", candidate) {
			logInfo("emulators", "RetroArch config: %s", candidate)
		}
		return string(data), candidate, true
	}
	if raPathChanged("config", "") {
		logWarn("emulators", "no readable retroarch.cfg in any of %s", strings.Join(candidates, ", "))
	}
	return "", "", false
}

// --- Emulator detection ------------------------------------------------------

// retroArchCmdline reports whether a /proc/<pid>/cmdline belongs to RetroArch.
// The first NUL-separated field is the executable, which keeps a ROM called
// "retroarch-demo.zip" passed as an argument from counting as the emulator.
func retroArchCmdline(cmdline []byte) bool {
	if len(cmdline) == 0 {
		return false
	}
	argv0 := string(cmdline)
	if i := strings.IndexByte(argv0, 0); i >= 0 {
		argv0 = argv0[:i]
	}
	// Split on both separators by hand: filepath.Base only knows the host OS's
	// separator, so a Windows path would keep its directory on Linux.
	name := strings.TrimSpace(argv0)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.ToLower(name)
	switch {
	case name == "retroarch", name == "retroarch.exe", name == "retroarch64":
		return true
	case strings.HasPrefix(name, "ra64."), strings.HasPrefix(name, "ra32."):
		// TrimUI's own builds are ra64.trimui (ra32.trimui on older firmware);
		// matching only "retroarch" left the guard blind to the emulator the
		// Smart Pro and the Brick actually run.
		return true
	}
	return false
}

// retroArchRunning reports whether any process is running RetroArch. Only Linux
// has /proc, and the desktop builds do not need this guard, so other platforms
// answer false.
func retroArchRunning() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	self := strconv.Itoa(os.Getpid())
	checked := 0
	for _, entry := range entries {
		name := entry.Name()
		if name == self || name[0] < '0' || name[0] > '9' {
			continue
		}
		checked++
		if checked > 512 { // bounded scan; handhelds never run this many processes
			break
		}
		data, err := os.ReadFile(filepath.Join("/proc", name, "cmdline"))
		if err != nil || len(data) > 4096 {
			continue
		}
		if retroArchCmdline(data) {
			return true
		}
	}
	return false
}

// raRunningCache backs retroArchRunningCached.
var raRunningCache struct {
	mu      sync.Mutex
	at      time.Time
	running bool
	busy    bool
}

// retroArchRunningCached is retroArchRunning for the once-a-second UI-thread
// checks (the idle screens' entry, the low-battery guard): the answer is at
// most about a second old and the /proc scan runs on a goroutine. Reading
// another process's cmdline waits on that process's memory lock, so a child
// stalled on the SD card used to stall the UI thread with it.
func retroArchRunningCached() bool {
	running, fresh := retroArchRunningCachedFresh()
	// Only a recent answer counts. The low-battery guard asks only below the
	// warning level, so the last answer can be hours old there: a "running"
	// left from a game long closed suspended the device with no game to save
	// (batteryGuardProtect). Unknown is "not running"; the next tick knows.
	return running && fresh
}

// retroArchRunningCachedFresh is the cached answer and whether it is recent
// (raRunningMaxAge); each call past a second also starts the next scan.
func retroArchRunningCachedFresh() (running, fresh bool) {
	raRunningCache.mu.Lock()
	defer raRunningCache.mu.Unlock()
	if !raRunningCache.busy && time.Since(raRunningCache.at) >= time.Second {
		raRunningCache.busy = true
		go func() {
			running := retroArchRunning()
			raRunningCache.mu.Lock()
			raRunningCache.running, raRunningCache.at, raRunningCache.busy = running, time.Now(), false
			raRunningCache.mu.Unlock()
		}()
	}
	return raRunningCache.running, time.Since(raRunningCache.at) <= raRunningMaxAge
}

// raRunningMaxAge is how old a retroArchRunningCached answer may be.
const raRunningMaxAge = 3 * time.Second

// --- Network commands --------------------------------------------------------

// sendRetroArchNetCmd writes one command per line to RetroArch's command port.
// RetroArch does not acknowledge, so a successful write is the whole contract;
// the caller verifies the effect by watching the process exit.
func sendRetroArchNetCmd(port int, commands ...string) error {
	if port <= 0 || port > 65535 {
		return fmt.Errorf("invalid RetroArch command port %d", port)
	}
	conn, err := net.DialTimeout("udp", "127.0.0.1:"+strconv.Itoa(port), lowBatteryNetCmdTimeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(lowBatteryNetCmdTimeout))
	for _, cmd := range commands {
		if _, err := conn.Write([]byte(cmd + "\n")); err != nil {
			return err
		}
	}
	return nil
}

// askRetroArchNetCmd sends one command and waits up to wait for RetroArch's
// answer, which comes back to the sending socket. Most commands never answer;
// the few that do (GET_STATUS, LOAD_STATE_SLOT since 1.15, SAVE_STATE_SLOT in
// newer builds) say so in their first word. A version that does not know the
// command ignores it, which reads here as a timeout: the in-game menu's save
// slots (gamemenu_states.go) fall back to the older commands then.
func askRetroArchNetCmd(port int, command string, wait time.Duration) (string, error) {
	if port <= 0 || port > 65535 {
		return "", fmt.Errorf("invalid RetroArch command port %d", port)
	}
	conn, err := net.DialTimeout("udp", "127.0.0.1:"+strconv.Itoa(port), lowBatteryNetCmdTimeout)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(lowBatteryNetCmdTimeout))
	if _, err := conn.Write([]byte(command + "\n")); err != nil {
		return "", err
	}
	_ = conn.SetReadDeadline(time.Now().Add(wait))
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(buf[:n])), nil
}

// --- Device actions ----------------------------------------------------------

// suspendStates lists the suspend states a Linux device may advertise, most
// efficient first. Both keep RAM alive, so the save state on disk is a backup
// rather than the only copy.
var suspendStates = []string{"mem", "freeze"}

// suspendLogOnce logs the suspend mode the kernel offers, the first time.
var suspendLogOnce sync.Once

// pickSuspendState returns the state to write into /sys/power/state, or "" when
// the device supports neither.
func pickSuspendState(available string) string {
	fields := strings.Fields(available)
	for _, want := range suspendStates {
		for _, have := range fields {
			if have == want {
				return want
			}
		}
	}
	return ""
}

// suspendDevice puts the device into the first supported suspend state. It is
// Linux-only because /sys/power/state is; other platforms report that they
// cannot suspend rather than pretending they did.
func suspendDevice() error {
	if runtime.GOOS != "linux" {
		return errors.New("suspend is only implemented on Linux")
	}
	data, err := os.ReadFile("/sys/power/state")
	if err != nil {
		return fmt.Errorf("read /sys/power/state: %w", err)
	}
	state := pickSuspendState(string(data))
	if state == "" {
		return fmt.Errorf("device supports no suspend state (available: %s)", strings.TrimSpace(string(data)))
	}
	suspendLogOnce.Do(func() {
		// On a 5.15 kernel (the Smart Pro S) "mem" is whichever of
		// /sys/power/mem_sleep's modes is bracketed: deep (RAM kept, the
		// rest off) or s2idle (frozen, more drain). Logged once, so a sleep
		// that drains is explained in the log.
		memSleep, _ := os.ReadFile("/sys/power/mem_sleep")
		logInfo("sleep", "suspend state %q (offered: %s; mem_sleep: %s)", state,
			strings.TrimSpace(string(data)), strings.TrimSpace(string(memSleep)))
	})
	if err := os.WriteFile("/sys/power/state", []byte(state), 0o644); err != nil {
		return fmt.Errorf("suspend (%s): %w", state, err)
	}
	return nil
}

// syncDisks flushes dirty pages so an interrupted save cannot leave a torn file
// behind. Failure is reported but is not fatal: the suspend still saves power.
func syncDisks() error {
	if runtime.GOOS == "windows" {
		return nil // NTFS handles this itself and `sync` does not exist
	}
	ctx, cancel := context.WithTimeout(context.Background(), lowBatterySyncTimeout)
	defer cancel()
	if err := hiddenCommandContext(ctx, "sync").Run(); err != nil {
		return fmt.Errorf("sync: %w", err)
	}
	return nil
}

// --- Guard -------------------------------------------------------------------

type lowBatteryGuardState struct {
	mu      sync.Mutex
	acted   bool
	warned  bool
	running bool
	// held: this low-battery episode's hold was spent (instantresume.go), so
	// the guard's next step saves or closes the game. An episode ends on a
	// charger (resetLowBatteryEpisode).
	held bool
	// acts counts the runs that saved or closed a game (a hold is not one),
	// for the save ledger's "how did it end" (saveledger.go).
	acts int
}

var lowBatteryGuard lowBatteryGuardState

func lowBatteryGuardFlags() (acted, warned, running bool) {
	lowBatteryGuard.mu.Lock()
	defer lowBatteryGuard.mu.Unlock()
	return lowBatteryGuard.acted, lowBatteryGuard.warned, lowBatteryGuard.running
}

func markLowBatteryWarned() bool {
	lowBatteryGuard.mu.Lock()
	defer lowBatteryGuard.mu.Unlock()
	if lowBatteryGuard.warned {
		return false
	}
	lowBatteryGuard.warned = true
	return true
}

// resetLowBatteryWarning lets the warning fire again after the charge has
// recovered, so a user who plugged in and unplugged is warned a second time.
func resetLowBatteryWarning() {
	lowBatteryGuard.mu.Lock()
	lowBatteryGuard.warned = false
	lowBatteryGuard.mu.Unlock()
}

// beginLowBatteryProtect claims the one protection run a low-battery episode
// gets; holdUnused reports that the episode's hold (instantresume.go) is still
// there to use.
func beginLowBatteryProtect() (holdUnused, ok bool) {
	lowBatteryGuard.mu.Lock()
	defer lowBatteryGuard.mu.Unlock()
	if lowBatteryGuard.acted || lowBatteryGuard.running {
		return false, false
	}
	lowBatteryGuard.running = true
	lowBatteryGuard.acted = true
	lowBatteryGuard.acts++
	return !lowBatteryGuard.held, true
}

// lowBatteryNoteHold spends the episode's hold. A hold is not the guard's
// one action: woken with the battery still at the save level and no charger,
// the game is saved or closed after lowBatteryHoldGrace.
func lowBatteryNoteHold() {
	lowBatteryGuard.mu.Lock()
	lowBatteryGuard.held = true
	lowBatteryGuard.acted = false
	lowBatteryGuard.acts--
	lowBatteryGuard.mu.Unlock()
}

// lowBatteryGuardActs is how many runs saved or closed a game so far.
func lowBatteryGuardActs() int {
	lowBatteryGuard.mu.Lock()
	defer lowBatteryGuard.mu.Unlock()
	return lowBatteryGuard.acts
}

// lowBatteryHeldNow reports a hold spent in this episode.
func lowBatteryHeldNow() bool {
	lowBatteryGuard.mu.Lock()
	defer lowBatteryGuard.mu.Unlock()
	return lowBatteryGuard.held
}

// resetLowBatteryEpisode starts over on a charger: the battery is no longer
// about to give out, so the guard may hold and act again when it is next low
// (it used to act once per JukaHub start, whatever happened in between).
func resetLowBatteryEpisode() {
	lowBatteryGuard.mu.Lock()
	lowBatteryGuard.acted = false
	lowBatteryGuard.held = false
	lowBatteryGuard.mu.Unlock()
}

func endLowBatteryProtect() {
	lowBatteryGuard.mu.Lock()
	lowBatteryGuard.running = false
	lowBatteryGuard.mu.Unlock()
}

// lowBatteryTick is called from the once-a-second widget tick. It is cheap: the
// battery read already happens for the saver, and the /proc scan only runs when
// the charge is actually low.
func lowBatteryTick(config *Config) {
	// The warning levels from Settings, and the in-game line (batterywarn.go).
	lv := batteryWarnTick(config)
	if !lowBatteryGuardEnabled(config) {
		return
	}
	percent := getBatteryPercent()
	// At 10%, an emulator that cannot save by itself is named (sessionsafe.go).
	sessionSafeLowBatteryTick(config, percent)
	warnPct, savePct := lv.messagePct(), lv.savePct()
	if percent < 0 || percent > max(warnPct, savePct)+2 {
		resetLowBatteryWarning()
		// Charged well past the levels (asleep on a charger, say): a new
		// episode. Not on the few percent a resting battery bounces back.
		if percent >= max(warnPct, savePct)+lowBatteryEpisodeClear {
			resetLowBatteryEpisode()
		}
		return
	}
	// "Charging" here means the battery is not draining (batteryHoldingCharge),
	// not just that a cable is in: a charger too weak for the load keeps the
	// cable in while the level falls, and the guard standing down for it let
	// the device lose power mid-game with no save.
	charging := batteryHoldingCharge()
	if charging {
		resetLowBatteryWarning()
		resetLowBatteryEpisode()
		return
	}
	acted, warned, _ := lowBatteryGuardFlags()
	// A standalone emulator's game counts too: it is closed cleanly (sessionsafe.go).
	gameRunning := retroArchRunningCached() || sessionSafeGameRunning(config)
	switch batteryGuardActionAt(percent, warnPct, savePct, charging, gameRunning, acted, warned) {
	case batteryGuardWarn:
		if markLowBatteryWarned() {
			trophyEvent(tkLowBattery)
			showToast(lowBatteryMessage(config, percent, getBatteryCharging()), ToastWarn())
		}
	case batteryGuardProtect:
		// Never while JukaHub's sleep runs (the guard's own hold among them),
		// nor in the moment after a hold's wake: a charger may be on its way.
		if powerSleepActive() || (lowBatteryHeldNow() && powerSleepJustWoke(lowBatteryHoldGrace)) {
			break
		}
		if holdUnused, ok := beginLowBatteryProtect(); ok {
			go func() {
				defer endLowBatteryProtect()
				protectLowBattery(holdUnused)
			}()
		}
	}
}

// lowBatteryMessage explains the warning, including the one thing the user can
// fix: RetroArch's network command interface, without which no save is possible.
// With a cable already in, "plug in now" would be no help: the charger is not
// keeping up, and the message says that instead. When battery_eta.go has a
// measured estimate (never a guess from earlier use), the time left leads:
// "Battery 5% — about 9 min left, plug in now".
func lowBatteryMessage(config *Config, percent int, cableIn bool) string {
	advice := "plug in now"
	if cableIn {
		advice = "still draining on this charger"
	}
	msg := "Battery low — " + advice
	if percent >= 0 {
		msg = fmt.Sprintf("Battery %d%% — %s", percent, advice)
		if left := batteryETALeft(); left != "" {
			msg = fmt.Sprintf("Battery %d%% — %s, %s", percent, left, advice)
		}
	}
	if cfg, _, ok := retroArchConfig(); ok && !networkCmdEnabled(cfg) {
		return msg + " (auto-save is off: enable network commands in RetroArch)"
	}
	return msg
}

// retroArchNetCmdReady reports whether RetroArch's network commands can be
// used at all, and if not, why in words for the log.
func retroArchNetCmdReady() (bool, string) {
	cfg, _, haveCfg := retroArchConfig()
	switch {
	case !haveCfg:
		return false, "no retroarch.cfg was found"
	case !networkCmdEnabled(cfg):
		return false, "network commands are off in RetroArch"
	}
	return true, ""
}

// retroArchSaveAndQuit asks the running RetroArch to write a save state and
// quit, through its network commands, and waits for it to exit. It reports
// whether the state was saved and, when not, why. A UDP write always
// succeeds, so the exit is the only proof the commands reached RetroArch.
// tag names the caller in the log. Shared by the low-battery guard and the
// sleep's power off (quickresume.go). Off the render thread: it waits.
func retroArchSaveAndQuit(tag string) (bool, string) {
	cfg, cfgPath, haveCfg := retroArchConfig()
	if !haveCfg {
		Log().Warn(tag + ": no retroarch.cfg found; skipping save state")
		return false, "no retroarch.cfg was found"
	}
	if !networkCmdEnabled(cfg) {
		Log().Warn(tag+": network commands disabled in RetroArch; skipping save state", "config", cfgPath)
		return false, "network commands are off in RetroArch"
	}
	port := networkCmdPort(cfg)
	if err := sendRetroArchNetCmd(port, "SAVE_STATE"); err != nil {
		Log().Warn(tag+": RetroArch command failed", "port", port, "err", err)
		return false, "RetroArch's command port did not take the save"
	}
	Log().Info(tag+": save state requested", "port", port, "config", cfgPath)
	time.Sleep(lowBatterySaveDelay)
	// JukaHub ends the game here, not the game itself (gamelaunch_watch.go).
	gameLaunchNoteStopAll()
	_ = sendRetroArchNetCmd(port, "QUIT")
	if !waitForRetroArchExit(lowBatteryQuitWait) {
		Log().Warn(tag + ": RetroArch did not exit after QUIT")
		return false, "RetroArch did not exit after saving"
	}
	return true, ""
}

// protectLowBattery saves, syncs and suspends — or, for a game no state can
// be saved for, holds it asleep where it is (instantresume.go); holdUnused
// reports that this episode's hold is still there to use. It runs off the
// render thread.
func protectLowBattery(holdUnused bool) {
	if plan := resumeBatteryPlanNow(holdUnused); plan.action == resumeHold {
		resumeHoldForBattery(plan)
		return
	}
	showToast("Battery critical — saving and suspending", ToastWarn())
	// RetroArch as below; a standalone emulator saves on its way out where it
	// can and is closed cleanly either way (sessionsafe.go). A saved state
	// comes back at the next power-on (resumeRetroArchSave, the record).
	saved, _ := sessionSafeProtectGame("low battery")
	if !saved {
		showToast("Could not save state — suspending without it", ToastWarn())
	}
	// Music playing with the screen dark stops first (quickresume.go).
	quickDarkLowBatteryHold()
	// The battery history's last minutes, before the battery may run out
	// asleep (battgraph.go).
	battGraphFlushNow()
	if err := syncDisks(); err != nil {
		Log().Warn("low battery: sync failed", "err", err)
	}
	// With the firmware's input daemon parked for it, as every suspend
	// (powersleep.go).
	if err := powerSleepSuspend(); err != nil {
		Log().Warn("low battery: suspend failed", "err", err)
		showToast("Plug in now — this device could not suspend", ToastWarn())
	}
}

// waitForRetroArchExit polls until RetroArch is gone or the budget runs out, so
// the sync starts after the emulator has closed its files. It reports whether
// the emulator actually exited.
func waitForRetroArchExit(budget time.Duration) bool {
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		if !retroArchRunning() {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false
}
