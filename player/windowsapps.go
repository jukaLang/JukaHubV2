package main

// windowsapps.go — Windows Apps: finds Windows programs and starts them, on
// the handheld through Wine and a display, on Windows directly.
//
// A launch has two halves. The runtime half — Box64 and Wine, the prefix — is
// planWineRuntime's (wine_runtime.go). The display half — WestonPack on a
// handheld with no X11 or Wayland — is prepareWineDisplay's (wine_display.go).
// This file runs the two together for Windows Apps and for Wine game profiles
// (wineStart), so both get the same launch:
//
//   - the slow part (a first run creates the prefix for minutes; later ones
//     still take tens of seconds) runs on a goroutine, its progress on the
//     app's row, and a second A on a starting app does nothing;
//   - on the handheld the pad is the program's mouse, with a few keys, from
//     before its compositor starts until the session ends (wineInputStart);
//   - the screen is handed over and back like any game's (gamesuspend.go):
//     parked while anything the launch started still runs;
//   - each app writes its own log: the runtime, the display, the exact command
//     line (secret values hidden) and the program's output;
//   - the session lasts while Windows programs remain in the prefix, so a
//     launcher that starts the real program and quits keeps WestonPack and
//     the pad for it (wineWaitScript); Select + Start held ends everything;
//   - when the session ends, `westonwrap.sh cleanup` runs, the runtime puts
//     its things away (plan.After), leftovers are stopped, the WestonPack image
//     is unmounted — each step bounded, so nothing keeps the screen parked.
//
// On Windows the same launcher starts .exe files directly, and .bat / .cmd
// files through cmd.exe, in the program's own folder.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	windowsAppsEntryName = "Windows Apps"

	windowsAppMaxScanDepth = 4
	windowsAppMaxEntries   = 200

	// wineQuickExit: a session that ends with an error sooner than this is
	// reported like a launch that failed (the program, or its display, did not
	// come up), with its log.
	wineQuickExit = 30 * time.Second
	// wineGroupGrace is how long what a program left in its process group
	// (Wine's helper processes, a compositor the clean-up missed) gets to exit
	// after the clean-up before it is stopped.
	wineGroupGrace = 6 * time.Second
	// wineAfterLimit bounds the runtime's clean-up (plan.After).
	wineAfterLimit = 45 * time.Second
	// wineUnmountLimit bounds unmounting WestonPack after a session; a lazy
	// unmount is quick, so only a kernel that hangs reaches it.
	wineUnmountLimit = 10 * time.Second
)

// errWineScreenTaken is a launch that found another game or app on screen
// once Windows was ready: that one keeps the screen and the pad.
var errWineScreenTaken = errors.New("another game or app took the screen while Windows was being prepared; close it, then start this again")

// windowsAppEntry is one program found by the scanner. Path is the real file;
// Rel keeps the row readable when several apps share a title.
type windowsAppEntry struct {
	Title string
	Path  string
	Rel   string
}

// windowsRuntimeStatus is the single "can this device launch an exe?" answer
// used by the panel, the Emulators row and the setup page. The runtime part
// comes from currentWineRuntimeFacts, the display part from
// resolveWineDisplay.
type windowsRuntimeStatus struct {
	Wine    string
	Box64   string
	Display string
	Weston  string
	DXVK    string
	Vulkan  bool
	Problem string
	// Flavor names the runtime ("Box64 + Wine 10.0", "Windows"); Prefix is
	// where the shared prefix is or would be.
	Flavor string
	Prefix string
}

func (s windowsRuntimeStatus) ready() bool { return s.Problem == "" }

func (s windowsRuntimeStatus) displayLabel() string {
	return windowsDisplayLabel(s.Display)
}

// windowsDisplayLabel names a display mode for people.
func windowsDisplayLabel(mode string) string {
	if label, ok := windowsAppDisplayNames[mode]; ok {
		return label
	}
	return mode
}

// currentWindowsRuntimeStatus resolves the runtime and the display without
// installing, mounting or starting anything. It reads files, so the panel
// keeps a copy (windowsRuntimeStatusCached) instead of calling it per frame.
func currentWindowsRuntimeStatus() windowsRuntimeStatus {
	facts := currentWineRuntimeFacts()
	status := windowsRuntimeStatus{
		Wine:   facts.Wine,
		Box64:  facts.Box64,
		Flavor: facts.Flavor,
		Prefix: facts.Prefix,
	}
	if IsWindows() {
		// Windows runs the programs itself: nothing to install, nothing missing.
		status.Display = windowsDisplayDesktop
		return status
	}
	host := currentWineHost()
	status.Weston = host.westonPath()
	if dxvk, err := resolveDXVK(); err == nil {
		status.DXVK = dxvk
	}
	status.Vulkan = resolveVulkan() != ""
	display, displayErr := resolveWineDisplay("", host)
	if displayErr == nil {
		status.Display = display
	}
	switch {
	case facts.Problem != "":
		status.Problem = facts.Problem
	case displayErr != nil:
		status.Problem = displayErr.Error()
	}
	return status
}

// executableFile is the stricter check used for wrapper scripts. A regular
// but non-executable script would otherwise be reported as ready and then
// fail at exec time.
func executableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return IsWindows() || info.Mode().Perm()&0o111 != 0
}

// ── Windows-app discovery ────────────────────────────────────────────────

var (
	windowsRuntimeDirOverride string
	windowsAppsRootsOverride  []string
)

func windowsRuntimeDir() string {
	if windowsRuntimeDirOverride != "" {
		return windowsRuntimeDirOverride
	}
	if dir, err := P().DataDir(); err == nil && dir != "" {
		return filepath.Join(dir, "windows-runtime")
	}
	return filepath.Join("data", "windows-runtime")
}

func windowsAppsDir() string {
	if dir, err := P().DataDir(); err == nil && dir != "" {
		return filepath.Join(dir, "windows-apps")
	}
	return filepath.Join("data", "windows-apps")
}

// InitWindowsApps creates the two folders users are expected to drop files
// into. It is best-effort, like InitGameProfiles: a read-only data folder must
// not stop JukaHub from booting.
func InitWindowsApps() {
	dirs := []string{windowsAppsDir()}
	if !IsWindows() {
		dirs = append(dirs, filepath.Join(windowsRuntimeDir(), "bin"))
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			logWarn("windowsapps", "setup failed: %v", err)
		}
	}
}

// windowsAppRoots lists where programs are discovered. The app folder is
// always there; on the handheld the usual PC/Windows game folders are included
// so a user does not have to copy a game twice.
func windowsAppRoots() []string {
	if len(windowsAppsRootsOverride) > 0 {
		return dedupeCleanPaths(windowsAppsRootsOverride)
	}
	roots := []string{windowsAppsDir()}
	if !IsWindows() {
		roots = append(roots,
			"/mnt/SDCARD/Roms/PC",
			"/mnt/SDCARD/Apps/Windows",
			"/mnt/SDCARD/Games/Windows",
		)
	}
	return dedupeCleanPaths(roots)
}

var windowsAppsCache struct {
	mu      sync.Mutex
	built   bool
	entries []windowsAppEntry
	issues  []string
	roots   []string
}

// invalidateWindowsAppsCache drops the scan and the panel's runtime status, so
// both are read again (after an install, on rescan, when the panel opens).
func invalidateWindowsAppsCache() {
	windowsAppsCache.mu.Lock()
	windowsAppsCache.built = false
	windowsAppsCache.entries = nil
	windowsAppsCache.issues = nil
	windowsAppsCache.roots = nil
	windowsAppsCache.mu.Unlock()
	windowsRuntimeStatusForget()
}

func windowsAppEntries() []windowsAppEntry {
	windowsAppsCache.mu.Lock()
	defer windowsAppsCache.mu.Unlock()
	if !windowsAppsCache.built {
		roots := windowsAppRoots()
		entries, issues := scanWindowsApps(roots)
		windowsAppsCache.entries = entries
		windowsAppsCache.issues = issues
		windowsAppsCache.roots = roots
		windowsAppsCache.built = true
		for _, issue := range issues {
			logDebug("windowsapps", "%s", issue)
		}
	}
	out := make([]windowsAppEntry, len(windowsAppsCache.entries))
	copy(out, windowsAppsCache.entries)
	return out
}

// windowsAppKnown reports whether path is a program the scanner found: the
// only files the launcher starts.
func windowsAppKnown(path string) bool {
	for _, entry := range windowsAppEntries() {
		if entry.Path == path {
			return true
		}
	}
	return false
}

// windowsAppRootsCached returns the roots used by the current scan, so the
// empty-state renderer does not call os.MkdirAll every frame.
func windowsAppRootsCached() []string {
	windowsAppEntries()
	windowsAppsCache.mu.Lock()
	defer windowsAppsCache.mu.Unlock()
	out := make([]string, len(windowsAppsCache.roots))
	copy(out, windowsAppsCache.roots)
	return out
}

// scanWindowsApps walks the roots without following symlinks or descending
// into Wine system folders. It stops at a bounded number of entries so a huge
// SD-card tree cannot stall the UI thread.
func scanWindowsApps(roots []string) ([]windowsAppEntry, []string) {
	var entries []windowsAppEntry
	var issues []string
	seen := map[string]bool{}
	// The sample program's two builds share one file name; their rows are
	// named after the build instead (windowsapps_sample.go).
	sampleTitles := windowsSampleTitles()
	for _, root := range dedupeCleanPaths(roots) {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				issues = append(issues, path+": "+err.Error())
				return nil
			}
			if len(entries) >= windowsAppMaxEntries {
				return fs.SkipAll
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil || rel == "." {
				return nil
			}
			depth := strings.Count(filepath.ToSlash(rel), "/") + 1
			if d.IsDir() {
				if depth >= windowsAppMaxScanDepth || skipWindowsScanDir(d.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
				return nil
			}
			if !windowsAppLaunchable(d.Name()) || skipWindowsExecutable(d.Name()) {
				return nil
			}
			real, evalErr := filepath.EvalSymlinks(path)
			if evalErr != nil {
				real = path
			}
			if seen[real] {
				return nil
			}
			seen[real] = true
			title := windowsAppTitle(d.Name())
			if sample, ok := sampleTitles[windowsSampleKey(path)]; ok {
				title = sample
			}
			entries = append(entries, windowsAppEntry{
				Title: title,
				Path:  real,
				Rel:   filepath.ToSlash(rel),
			})
			return nil
		})
		if walkErr != nil && !errors.Is(walkErr, fs.SkipAll) {
			issues = append(issues, root+": "+walkErr.Error())
		}
		if len(entries) >= windowsAppMaxEntries {
			issues = append(issues, fmt.Sprintf("more than %d programs found; only the first %d are listed", windowsAppMaxEntries, windowsAppMaxEntries))
			break
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		// The built-in Wine test stays below the user's own programs
		// (windowsapps_winetest.go).
		if ti, tj := wineTestPath(entries[i].Path), wineTestPath(entries[j].Path); ti != tj {
			return tj
		}
		left := strings.ToLower(entries[i].Title)
		right := strings.ToLower(entries[j].Title)
		if left != right {
			return left < right
		}
		return entries[i].Rel < entries[j].Rel
	})
	return entries, issues
}

// windowsAppLaunchable reports a file the launcher lists: an .exe everywhere,
// and on Windows also a batch file, which runs through cmd.exe.
func windowsAppLaunchable(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".exe":
		return true
	case ".bat", ".cmd":
		return IsWindows()
	}
	return false
}

// windowsBatchFile reports a Windows batch file (.bat, .cmd).
func windowsBatchFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".bat" || ext == ".cmd"
}

func skipWindowsScanDir(name string) bool {
	switch strings.ToLower(name) {
	case "windows", "system32", "syswow64", "winsxs", "$recycle.bin",
		"system volume information", ".git", "node_modules", "__macosx":
		return true
	}
	return strings.HasPrefix(name, ".")
}

func skipWindowsExecutable(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "unins") // uninstallers
}

func windowsAppTitle(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	base = strings.ReplaceAll(base, "_", " ")
	base = strings.ReplaceAll(base, "-", " ")
	base = strings.Join(strings.Fields(base), " ")
	if strings.TrimSpace(base) == "" {
		return name
	}
	return base
}

func windowsAppDetail(entry windowsAppEntry) string {
	if entry.Rel == "" {
		return entry.Path
	}
	return entry.Rel
}

// ── Per-app display ──────────────────────────────────────────────────────

// windowsAppPrefs remembers the apps that use WestonPack's OpenGL mode instead
// of the Windows (GDI) one (Y on a row, windowsapps_ui.go). It is kept in
// data/windows-apps/display.json as the list of those apps' paths; every
// other app uses the default.
var windowsAppPrefs struct {
	mu     sync.Mutex
	loaded bool
	openGL map[string]bool
}

// windowsAppPrefsFile is display.json.
type windowsAppPrefsFile struct {
	SchemaVersion int      `json:"schemaVersion"`
	OpenGL        []string `json:"opengl,omitempty"`
}

func windowsAppPrefsPath() string { return filepath.Join(windowsAppsDir(), "display.json") }

// windowsAppPrefsLoadLocked reads display.json once. A missing file is the
// default; one that cannot be read is logged and taken as empty, and the next
// change replaces it.
func windowsAppPrefsLoadLocked() {
	if windowsAppPrefs.loaded {
		return
	}
	windowsAppPrefs.loaded = true
	windowsAppPrefs.openGL = map[string]bool{}
	data, err := os.ReadFile(windowsAppPrefsPath())
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logWarn("windowsapps", "display choices not read: %v", err)
		}
		return
	}
	var file windowsAppPrefsFile
	if err := json.Unmarshal(stripUTF8BOM(data), &file); err != nil {
		logWarn("windowsapps", "display choices not read (%s): %v", windowsAppPrefsPath(), err)
		return
	}
	for _, path := range file.OpenGL {
		if path = strings.TrimSpace(path); path != "" {
			windowsAppPrefs.openGL[path] = true
		}
	}
}

// windowsAppOpenGL reports whether the app at path uses the OpenGL mode.
func windowsAppOpenGL(path string) bool {
	windowsAppPrefs.mu.Lock()
	defer windowsAppPrefs.mu.Unlock()
	windowsAppPrefsLoadLocked()
	return windowsAppPrefs.openGL[path]
}

// windowsAppSetOpenGL stores the app's display choice. The file is written
// whole and atomically; when that fails, the choice is not changed.
func windowsAppSetOpenGL(path string, on bool) error {
	windowsAppPrefs.mu.Lock()
	defer windowsAppPrefs.mu.Unlock()
	windowsAppPrefsLoadLocked()
	was := windowsAppPrefs.openGL[path]
	if on {
		windowsAppPrefs.openGL[path] = true
	} else {
		delete(windowsAppPrefs.openGL, path)
	}
	file := windowsAppPrefsFile{SchemaVersion: 1}
	for p := range windowsAppPrefs.openGL {
		file.OpenGL = append(file.OpenGL, p)
	}
	sort.Strings(file.OpenGL)
	data, err := json.MarshalIndent(file, "", "  ")
	if err == nil {
		err = AtomicWrite(windowsAppPrefsPath(), append(data, '\n'), 0o644)
	}
	if err != nil {
		if was {
			windowsAppPrefs.openGL[path] = true
		} else {
			delete(windowsAppPrefs.openGL, path)
		}
		return err
	}
	return nil
}

// ── Launching ────────────────────────────────────────────────────────────

// windowsAppRunning holds the pid of each Windows app that runs, by path.
var windowsAppRunning struct {
	mu   sync.Mutex
	pids map[string]int
}

func windowsAppRunningPID(path string) int {
	windowsAppRunning.mu.Lock()
	defer windowsAppRunning.mu.Unlock()
	return windowsAppRunning.pids[path]
}

func windowsAppSetRunning(path string, pid int) {
	windowsAppRunning.mu.Lock()
	defer windowsAppRunning.mu.Unlock()
	if windowsAppRunning.pids == nil {
		windowsAppRunning.pids = make(map[string]int)
	}
	if pid <= 0 {
		delete(windowsAppRunning.pids, path)
		return
	}
	windowsAppRunning.pids[path] = pid
}

func windowsAppLogPath(entry windowsAppEntry) string {
	base := strings.ToLower(windowsAppTitle(filepath.Base(entry.Path)))
	var cleaned strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			cleaned.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			cleaned.WriteByte('-')
		}
	}
	name := strings.Trim(cleaned.String(), "-")
	if name == "" {
		name = "app"
	}
	if len(name) > 80 {
		name = name[:80]
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(entry.Path))
	return filepath.Join(windowsRuntimeDir(), "logs", fmt.Sprintf("%s-%08x.log", name, h.Sum32()))
}

// wineLaunchSettings is what a launch needs from the settings. The launch runs
// on a goroutine, which must not read the config, so the main thread takes a
// copy whenever a launch may follow (wineLaunchSettingsTake): when Windows Apps
// opens, and when an app or a Wine profile is started.
type wineLaunchSettings struct {
	bridge mbridgeParams
	power  powerProfileConfig
	// binBashOff is portBinBash "off" (portmaster_binbash.go).
	binBashOff bool
}

var wineLaunchSettingsCopy atomic.Pointer[wineLaunchSettings]

// wineLaunchSettingsTake copies the settings a launch needs. Main thread only.
func wineLaunchSettingsTake(config *Config) {
	// The pad session buzzes from its goroutine: find the motor here, on the
	// main thread, as vcursorBridgeTick does.
	hapticsAvailable()
	// The video memory Wine reports, for the launch goroutine (vram.go).
	if config != nil {
		vramPublish(vramAssignedMB(config))
	}
	bridge := mbridgeDefaultParams()
	if config != nil {
		bridge = mbridgeParamsFor(config)
	}
	wineLaunchSettingsCopy.Store(&wineLaunchSettings{
		bridge:     bridge,
		power:      loadPowerProfileConfig(config),
		binBashOff: pmBinBashOff(config),
	})
}

// wineLaunchSettingsNow is the last copy, or the defaults when no screen took
// one (a launch from somewhere that never opened Windows Apps).
func wineLaunchSettingsNow() wineLaunchSettings {
	if s := wineLaunchSettingsCopy.Load(); s != nil {
		return *s
	}
	return wineLaunchSettings{bridge: mbridgeDefaultParams(), power: loadPowerProfileConfig(nil)}
}

// wineLaunch is one Windows program to start, from Windows Apps or a Wine game
// profile.
type wineLaunch struct {
	Title string
	// Key is what the starting and running state is kept under: the app's
	// path, or "profile:" and the profile's id.
	Key  string
	Exe  string
	Args []string
	Dir  string
	// Env is the caller's own environment (a profile's), which wins over the
	// runtime's defaults.
	Env map[string]string
	// Display is the requested display ("" = automatic); OpenGL picks
	// WestonPack's OpenGL mode where WestonPack is the display.
	Display string
	OpenGL  bool
	// Keyboard starts this app through the Wine-native floating Virtual
	// Keyboard. Windows Apps enables it; the built-in test and profiles do not.
	Keyboard bool
	LogPath  string
	// Started runs once the program is up, Ended once its whole session is
	// over; Failed reports a launch that did not start, or ended with an error
	// right away (wineQuickExit). All three run on the launch's goroutine:
	// none may touch config or SDL.
	Started func(pid int)
	Ended   func(err error)
	Failed  func(err error, logPath string)
}

// wineLaunches is the state of Windows programs from A to the end of their
// session: what a starting one is doing (phase, by key; gone once it runs),
// the one session that owns the screen and the pad (busy, named busyTitle),
// the last Windows Apps launch that failed after A returned, for the panel
// to show (windowsAppsTakeFailure), and the last Wine game profile launch
// that did, for the main loop to show (wineShowProfileFailure). waiting is the
// busy session's hint once its program has exited and it waits for the
// prefix's other Windows programs (wineWaitStarted), "" otherwise.
var wineLaunches struct {
	mu            sync.Mutex
	phase         map[string]string
	busy          string
	busyTitle     string
	waiting       string
	running       *exec.Cmd
	failed        *windowsAppFailure
	profileFailed *windowsAppFailure
}

// wineLaunchBusy reports a Windows program between A and the end of its
// session, the minutes it may spend preparing Windows included. Any
// goroutine.
func wineLaunchBusy() bool {
	wineLaunches.mu.Lock()
	defer wineLaunches.mu.Unlock()
	return wineLaunches.busy != ""
}

// windowsAppFailure is a Windows Apps launch that failed on its goroutine.
type windowsAppFailure struct {
	entry windowsAppEntry
	err   error
	log   string
}

// wineLaunchPhase is what a starting program is doing, "" when it is not
// starting.
func wineLaunchPhase(key string) string {
	wineLaunches.mu.Lock()
	defer wineLaunches.mu.Unlock()
	return wineLaunches.phase[key]
}

func wineSetPhase(key, phase string) {
	wineLaunches.mu.Lock()
	defer wineLaunches.mu.Unlock()
	if wineLaunches.busy != key {
		return
	}
	if phase == "" {
		delete(wineLaunches.phase, key)
		return
	}
	if wineLaunches.phase == nil {
		wineLaunches.phase = map[string]string{}
	}
	wineLaunches.phase[key] = phase
}

// wineLaunchEnded frees the launcher for the next program.
func wineLaunchEnded(key string) {
	wineLaunches.mu.Lock()
	defer wineLaunches.mu.Unlock()
	delete(wineLaunches.phase, key)
	if wineLaunches.busy == key {
		wineLaunches.busy, wineLaunches.busyTitle, wineLaunches.waiting, wineLaunches.running = "", "", "", nil
	}
}

// wineLaunchWaiting is the hint of the session under key while it waits for
// the prefix's other Windows programs, "" when it does not. Any goroutine.
func wineLaunchWaiting(key string) string {
	wineLaunches.mu.Lock()
	defer wineLaunches.mu.Unlock()
	if wineLaunches.busy != key {
		return ""
	}
	return wineLaunches.waiting
}

// wineWaitHint is what the player is told while a session waits for the
// other Windows programs title's program left running.
func wineWaitHint(title string) string {
	return "Waiting for " + title + "'s other Windows programs to finish — hold " +
		hintKeyFor("Select", "End") + " + " + hintKeyFor("Start", "End") + " to end"
}

// wineWaitStarted is called (from the output watcher's goroutine) when the
// session under key starts waiting for the prefix's other Windows programs
// (wineWaitScript): the screen may now show nothing at all, a hidden tool
// being all that is left. JukaHub draws nothing during a session, so it says
// so the way the session's pad bridge gives feedback — the vibration motor —
// and keeps the hint for every place that names the session (the busy
// answer to another launch, the app's status), and in the logs.
func wineWaitStarted(key, title string, log wineLog) {
	hint := wineWaitHint(title)
	wineLaunches.mu.Lock()
	if wineLaunches.busy == key {
		wineLaunches.waiting = hint
	}
	wineLaunches.mu.Unlock()
	log.printf("waiting: %s (at most %s)\n", hint, wineWaitLimit)
	logInfo("windowsapps", "%s", hint)
	playHaptic(hapticErrorPulse)
}

// wineStart checks a launch and runs it on a goroutine (wineRun). An error
// here means nothing started; later failures go to l.Failed. One Windows
// program runs at a time: there is one screen and one pad to lend.
func wineStart(l wineLaunch) error {
	if !regularFile(l.Exe) {
		return withLaunchFailureKind(launchFailureProfileExecutableMissing, fmt.Errorf("%s is no longer there", l.Exe))
	}
	if gameScreenSuspended() {
		return errors.New("another game or app is on screen; close it first")
	}
	wineLaunches.mu.Lock()
	if wineLaunches.busy != "" && wineLaunches.busy != l.Key {
		if wineLaunches.waiting != "" {
			hint := wineLaunches.waiting
			wineLaunches.mu.Unlock()
			return errors.New(hint)
		}
		wineLaunches.mu.Unlock()
		// Switch without blocking the caller: end the running program in
		// the background, then start this one. Failures are reported through
		// l.Failed.
		go func() {
			deadline := time.Now().Add(10 * time.Second)
			for wineLaunchBusy() && time.Now().Before(deadline) {
				wineLaunches.mu.Lock()
				cmd := wineLaunches.running
				wineLaunches.mu.Unlock()
				if cmd != nil {
					wineQuit(cmd, wineLog{})
				}
				time.Sleep(200 * time.Millisecond)
			}
			if wineLaunchBusy() {
				wineLaunches.mu.Lock()
				title := wineLaunches.busyTitle
				wineLaunches.mu.Unlock()
				if l.Failed != nil {
					l.Failed(fmt.Errorf("%s is still running; one Windows program runs at a time", title), "")
				}
				return
			}
			if err := wineStart(l); err != nil && l.Failed != nil {
				l.Failed(err, "")
			}
		}()
		return nil
	}
	if wineLaunches.busy == l.Key {
		wineLaunches.mu.Unlock()
		return fmt.Errorf("%s is already starting", l.Title)
	}
	wineLaunches.busy, wineLaunches.busyTitle = l.Key, l.Title
	if wineLaunches.phase == nil {
		wineLaunches.phase = map[string]string{}
	}
	wineLaunches.phase[l.Key] = "Preparing Windows…"
	if IsWindows() {
		wineLaunches.phase[l.Key] = "Starting…"
	}
	wineLaunches.mu.Unlock()
	go wineRun(l, wineLaunchSettingsNow())
	return nil
}

// wineRun is one launch, from planning to the screen handed back.
func wineRun(l wineLaunch, settings wineLaunchSettings) {
	log := wineOpenLog(l.LogPath, l.Title)
	defer log.close()
	restorePower := beginGamePowerProfileWith(settings.power)
	failed := func(err error) {
		restorePower()
		log.printf("launch failed: %v\n", err)
		logWarn("windowsapps", "%s did not start: %v", l.Title, err)
		wineLaunchEnded(l.Key)
		if l.Failed != nil {
			l.Failed(err, log.path)
		}
	}
	progress := func(line string) {
		if line = strings.TrimSpace(line); line != "" {
			wineSetPhase(l.Key, line)
			log.printf("runtime: %s\n", line)
		}
	}
	program := wineProgramSpec{Exe: l.Exe, Args: l.Args, Env: l.Env}
	keyboardOn := l.Keyboard && !IsWindows()
	if keyboardOn {
		helper, err := wineKeyboardEnsure()
		if err != nil {
			failed(fmt.Errorf("prepare Virtual Keyboard: %w", err))
			return
		}
		program, err = wineKeyboardWrap(l, helper)
		if err != nil {
			failed(err)
			return
		}
		log.printf("input: Virtual Keyboard enabled\n")
	}
	plan, err := planWineRuntime(context.Background(), program.Exe, program.Args, program.Env, progress)
	if err != nil {
		failed(err)
		return
	}
	after := plan.After
	if after == nil {
		after = func() {}
	}
	wineSetPhase(l.Key, "Starting…")
	// Unmounting WestonPack is bounded like every other clean-up step: the
	// screen comes back only after it.
	release := func(d wineDisplayPlan) {
		wineBounded(log, "the WestonPack unmount", wineUnmountLimit, func() { d.release(log) })
	}
	disp, err := prepareWineDisplay(l.Display, l.OpenGL, plan, l.Dir, log, func(line string) { wineSetPhase(l.Key, line) }, settings.binBashOff)
	if err == nil && gameScreenSuspended() {
		// Planning took minutes with JukaHub on screen: whatever started
		// meanwhile owns the screen and the pad now, and must keep them.
		release(disp)
		err = errWineScreenTaken
	}
	if err != nil {
		wineBounded(log, "the runtime's clean-up", wineAfterLimit, after)
		failed(err)
		return
	}

	// The pad is the mouse from before the compositor starts, so it finds the
	// device; quit is Select + Start held (wineQuit). The mouse and keys stay
	// quiet until the program has started (wineInputLive): until then
	// JukaHub's own screen is up and would take them.
	var running atomic.Pointer[exec.Cmd]
	// playerQuit: Select + Start held is ending the session, which the start
	// watch (wine_watch.go) must not take for a display that failed.
	var playerQuit atomic.Bool
	stopInput := func() {}
	if disp.lendsPad() {
		bridge := settings.bridge
		bridge.keyboardToggle = keyboardOn
		stop, inputErr := wineInputStart(bridge, func() {
			playerQuit.Store(true)
			wineQuit(running.Load(), log)
		})
		if inputErr != nil {
			log.printf("input: the pad stays a pad: %v\n", inputErr)
			ShowToast("The pad could not become a mouse: "+inputErr.Error(), ToastKindWarning)
		} else {
			stopInput = stop
			log.printf("input: the pad is the mouse; Select + L1 hands it back\n")
		}
		wineSettleInput(log)
	}
	if gameScreenSuspended() {
		// A game started during the few seconds udev took: same as above.
		stopInput()
		wineBounded(log, "the runtime's clean-up", wineAfterLimit, after)
		release(disp)
		failed(errWineScreenTaken)
		return
	}

	// watchR reads the waiting shell's error output (plan.Waits), whose
	// wineWaitMarker line says the program has exited and Windows programs
	// have kept the session waiting for wineWaitNotice.
	var watchR, watchW *os.File
	var westonLogOffset int64
	cmd, err := disp.command(l.Dir)
	if err == nil {
		log.printf("runtime: %s\n", plan.Flavor)
		if plan.Prefix != "" {
			log.printf("prefix: %s\n", plan.Prefix)
		}
		if disp.Detail != "" {
			log.printf("display: %s (%s)\n", windowsDisplayLabel(disp.Mode), disp.Detail)
		} else {
			log.printf("display: %s\n", windowsDisplayLabel(disp.Mode))
		}
		// A profile's own variables are named but their values stay out of
		// the log (a token in "env" is not copied there); the runtime's are
		// shown, and secret-looking names are hidden either way.
		hide := map[string]bool{}
		for key := range l.Env {
			if !strings.EqualFold(key, "WINEPREFIX") {
				hide[key] = true
			}
		}
		if keyboardOn {
			hide[wineKeyboardTargetEnv], hide[wineKeyboardCommandEnv] = true, true
		}
		if len(plan.Env) > 0 {
			log.printf("environment: %s\n", wineLogEnv(plan.Env, hide))
		}
		// The program's own arguments (a profile's "args") are the last words
		// in every display mode; they are not copied to the log either, since
		// one can be a password or a token.
		logArgs := append([]string{}, disp.Args...)
		for i := len(logArgs) - len(program.Args); i >= 0 && i < len(logArgs); i++ {
			logArgs[i] = "<argument>"
		}
		log.printf("command: %s\nworking dir: %s\n", wineLogCommand(disp.Command, logArgs, hide), l.Dir)
		if disp.weston() || keyboardOn {
			// WestonPack sees only the private command script; keep the app
			// itself visible in the log without copying caller arguments.
			privateArgs := make([]string, len(l.Args))
			for i := range privateArgs {
				privateArgs[i] = "<argument>"
			}
			log.printf("application: %s\n", wineLogCommand(l.Exe, privateArgs, nil))
		}
		if log.f != nil {
			cmd.Stdout, cmd.Stderr = log.f, log.f
		}
		// A pipe of JukaHub's own, not an io.Writer: exec would copy that
		// output itself and make Wait hold until every Windows program that
		// inherited it had exited. wineWatchOutput copies it to the log.
		if plan.Waits {
			if r, w, perr := os.Pipe(); perr == nil {
				watchR, watchW = r, w
				cmd.Stderr = w
			}
		}
		configureGameChild(cmd)
		// The program leads its own process group, so whatever the wrapper
		// starts in the background keeps the screen parked until it is gone.
		screenChildGroupConfigure(cmd)
		// Last, as for ports: a real /bin/bash in the session's own mount
		// namespace where the firmware's is not one (nil: nothing to do).
		disp.binbash.apply(cmd)
		// Include every line emitted by this start, even when Weston exits
		// before the watch goroutine gets its first turn.
		westonLogOffset = wineLogSize(log.path)
		err = screenChildStart(cmd)
		if watchW != nil {
			// The child has its own copy; the pipe ends when the last
			// process holding one does.
			watchW.Close()
		}
	}
	if err != nil {
		if watchR != nil {
			watchR.Close()
		}
		stopInput()
		disp.stop(log)
		wineBounded(log, "the runtime's clean-up", wineAfterLimit, after)
		release(disp)
		failed(fmt.Errorf("start %s: %w", filepath.Base(disp.Command), err))
		return
	}
	running.Store(cmd)
	wineLaunches.mu.Lock()
	wineLaunches.running = cmd
	wineLaunches.mu.Unlock()
	if watchR != nil {
		go wineWatchOutput(watchR, log.f, func() { wineWaitStarted(l.Key, l.Title, log) })
	}
	started := time.Now()
	noteGameChildStarted(cmd)
	wineInputLive()
	wineSetPhase(l.Key, "")
	if l.Started != nil {
		l.Started(cmd.Process.Pid)
	}
	logInfo("windowsapps", "started %s (pid %d, %s, %s)", l.Title, cmd.Process.Pid, plan.Flavor, windowsDisplayLabel(disp.Mode))
	// westonwrap.sh waits for Weston with no time limit: a display that never
	// comes up ends the session instead of parking the screen for good.
	stopWatch := func() error { return nil }
	if disp.weston() {
		// Stuck waiting for its display, the wrapper has nothing to save: the
		// group goes at once, and the clean-up below puts Weston's things away.
		stopWatch = wineWatchWestonStart(cmd, disp.launchScriptPath(), disp.appStatus, log.path, westonLogOffset, log, func() { _ = screenChildKill(cmd) }, playerQuit.Load)
	}

	waitErr := disp.appExit(cmd.Wait())
	if waitErr != nil {
		if cause := wineLoaderFailure(log.path, westonLogOffset); cause != nil {
			waitErr = cause
		}
	}
	if stuck := stopWatch(); stuck != nil {
		waitErr = stuck
	}
	ran := time.Since(started).Round(time.Second)
	if waitErr != nil {
		log.printf("exit after %s: %v\n", ran, waitErr)
	} else {
		log.printf("exit after %s: 0\n", ran)
	}
	// Put everything away before the launcher is free again: the next launch
	// could otherwise reuse the WestonPack mount this one is about to take
	// down. The screen comes back last, with the failure (if any) waiting.
	stopInput()
	disp.stop(log)
	wineDrainGroup(cmd, log)
	wineBounded(log, "the runtime's clean-up", wineAfterLimit, after)
	release(disp)
	if waitErr != nil {
		logWarn("windowsapps", "%s exited after %s: %v", l.Title, ran, waitErr)
		var stuck *wineDisplayStuckError
		switch {
		case l.Failed == nil:
		case errors.As(waitErr, &stuck):
			// Its display never came up, however long that took to tell.
			l.Failed(waitErr, log.path)
		case ran < wineQuickExit:
			l.Failed(fmt.Errorf("%s closed after %s (%v); the log says why", l.Title, ran, waitErr), log.path)
		}
	}
	if l.Ended != nil {
		l.Ended(waitErr)
	}
	wineLaunchEnded(l.Key)
	screenChildReaped(cmd)
	restorePower()
}

// wineOpenLog opens a launch's log (appending, rotated past its cap like a
// game profile's) and writes the start line. A log that cannot be opened is
// skipped, not a reason to refuse the launch.
func wineOpenLog(path, title string) wineLog {
	if path == "" {
		return wineLog{}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return wineLog{}
	}
	rotateGameProfileLog(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return wineLog{}
	}
	fmt.Fprintf(f, "\n=== %s start %s ===\n", title, time.Now().Format(time.RFC3339))
	return wineLog{f: f, path: path}
}

// wineBounded runs one clean-up step and waits for it at most limit: a step
// that hangs keeps running on its own, but cannot keep the screen parked.
func wineBounded(log wineLog, what string, limit time.Duration, fn func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				log.printf("%s failed: %v\n", what, r)
			}
		}()
		fn()
	}()
	select {
	case <-done:
	case <-time.After(limit):
		log.printf("%s took longer than %s; going on without it\n", what, limit)
	}
}

// wineDrainGroup gives what the program left in its process group — Wine's
// helper processes, a compositor the clean-up missed — wineGroupGrace to exit,
// then stops it: an interrupt, and a kill for what ignores that. Until the
// group is empty the screen stays parked (screenChildReaped).
func wineDrainGroup(cmd *exec.Cmd, log wineLog) {
	deadline := time.Now().Add(wineGroupGrace)
	for screenChildGroupAlive(cmd) && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	if !screenChildGroupAlive(cmd) {
		return
	}
	log.printf("processes were still running %s after the program; stopping them\n", wineGroupGrace)
	_ = screenChildSignal(cmd, screenSignalInterrupt)
	for i := 0; i < 20 && screenChildGroupAlive(cmd); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if screenChildGroupAlive(cmd) {
		_ = screenChildKill(cmd)
	}
}

// wineWatchOutput copies a session's error output from r to the log (out may
// be nil) and calls onWait once, when wineWaitMarker passes. It reads until
// every process holding the pipe has closed it, then closes r. Nothing stops
// the copy — a long line, a chatty program — so no writer ever blocks: the
// output is read in chunks and the marker looked for across their edges.
func wineWatchOutput(r, out *os.File, onWait func()) {
	defer r.Close()
	marker := []byte(wineWaitMarker)
	buf := make([]byte, 32<<10)
	var tail []byte
	seen := false
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if out != nil {
				_, _ = out.Write(buf[:n])
			}
			if !seen {
				hay := make([]byte, 0, len(tail)+n)
				hay = append(append(hay, tail...), buf[:n]...)
				if bytes.Contains(hay, marker) {
					seen = true
					onWait()
				} else {
					tail = hay[max(0, len(hay)-len(marker)+1):]
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// wineQuit ends a session's program from the pad (Select + Start held, after
// Alt+F4 did not close it): an interrupt to its process group, then a kill.
// That also ends the wait for programs a launcher left (wineWaitScript); the
// session's own goroutine does the rest of the clean-up, and its wineserver -k
// (plan.After) stops Windows programs that left the group.
func wineQuit(cmd *exec.Cmd, log wineLog) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	log.printf("Select + Start held: ending the program\n")
	_ = screenChildSignal(cmd, screenSignalInterrupt)
	for i := 0; i < 30 && screenChildGroupAlive(cmd); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if screenChildGroupAlive(cmd) || IsWindows() {
		_ = screenChildKill(cmd)
	}
}

// launchWindowsApp starts one app found by the scanner. It returns once the
// launch is under way; the slow part and its failures happen on a goroutine
// (wineStart). The provisioning chain (windows_runtime_install.go) calls it
// too, from its own goroutine, once the runtime is installed.
func launchWindowsApp(entry windowsAppEntry) error {
	if !regularFile(entry.Path) {
		return fmt.Errorf("%s is no longer present", entry.Path)
	}
	if !windowsAppKnown(entry.Path) {
		return fmt.Errorf("%s is not in the Windows Apps folders", entry.Path)
	}
	if pid := windowsAppRunningPID(entry.Path); pid > 0 {
		return fmt.Errorf("%s is already running (pid %d)", entry.Title, pid)
	}
	logPath := windowsAppLogPath(entry)
	openGL := windowsAppOpenGL(entry.Path)
	return wineStart(wineLaunch{
		Title:    entry.Title,
		Key:      entry.Path,
		Exe:      entry.Path,
		Dir:      filepath.Dir(entry.Path),
		OpenGL:   openGL,
		Keyboard: !openGL && !wineTestPath(entry.Path),
		LogPath:  logPath,
		Started: func(pid int) {
			windowsAppSetRunning(entry.Path, pid)
			trophyEvent(tkAppLaunch)
		},
		Ended: func(err error) {
			windowsAppSetRunning(entry.Path, 0)
			// The built-in Wine test says how its session went
			// (windowsapps_winetest.go).
			if wineTestPath(entry.Path) {
				wineTestVerdict(logPath, err)
			}
		},
		Failed: func(err error, failedLog string) {
			// A Wine test that drew its window worked, however quickly it was
			// closed or however Wine ended it; Ended says so.
			if wineTestPath(entry.Path) && wineTestDrew(failedLog) {
				return
			}
			windowsAppsLaunchFailed(entry, err, failedLog)
		},
	})
}

// windowsAppsLaunchFailed reports a Windows Apps launch that failed on its
// goroutine: a toast now, and the launch-failure dialog — or the setup page,
// for a missing runtime — when the panel is next drawn (windowsAppsTakeFailure;
// both are main-thread state).
func windowsAppsLaunchFailed(entry windowsAppEntry, err error, logPath string) {
	wineLaunches.mu.Lock()
	wineLaunches.failed = &windowsAppFailure{entry: entry, err: err, log: logPath}
	wineLaunches.mu.Unlock()
	ShowToast(entry.Title+": "+firstLine(err.Error()), ToastKindError)
}

// windowsAppsTakeFailure hands the panel the last failure, once.
func windowsAppsTakeFailure() (windowsAppFailure, bool) {
	wineLaunches.mu.Lock()
	defer wineLaunches.mu.Unlock()
	f := wineLaunches.failed
	wineLaunches.failed = nil
	if f == nil {
		return windowsAppFailure{}, false
	}
	return *f, true
}

// wineProfileLaunchFailed reports a Wine game profile launch that failed on
// its goroutine: a toast now, and the launch-failure dialog — the reason, the
// suggested fix, the log — on the next frame the main loop draws
// (wineShowProfileFailure): the Game Profiles panel has closed by then.
func wineProfileLaunchFailed(title string, err error, logPath string) {
	wineLaunches.mu.Lock()
	wineLaunches.profileFailed = &windowsAppFailure{entry: windowsAppEntry{Title: title}, err: err, log: logPath}
	wineLaunches.mu.Unlock()
	ShowToast(title+": "+firstLine(err.Error()), ToastKindError)
}

// wineShowProfileFailure shows, on the main thread, a Wine game profile launch
// that failed on its goroutine. The main loop calls it on every frame it
// draws, so the dialog appears once JukaHub has the screen back.
func wineShowProfileFailure() {
	wineLaunches.mu.Lock()
	f := wineLaunches.profileFailed
	wineLaunches.profileFailed = nil
	wineLaunches.mu.Unlock()
	if f != nil {
		showLaunchFailureDialog(f.entry.Title, f.err, f.log)
	}
}

func windowsAppStatus(entry windowsAppEntry, runtime windowsRuntimeStatus) string {
	if wineLaunchWaiting(entry.Path) != "" {
		return "Waiting for its other programs"
	}
	if windowsAppRunningPID(entry.Path) > 0 {
		return "Running"
	}
	if wineLaunchPhase(entry.Path) != "" {
		return "Starting…"
	}
	if !runtime.ready() {
		return "Unavailable"
	}
	return "Ready"
}
