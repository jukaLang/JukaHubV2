package main

// gamediag.go — "why didn't my game start?", answered with file names and
// folders.
//
// A game that cannot start on the handheld usually shows a black screen for
// a second and drops back to JukaHub with no word of why: RetroArch quits when
// a core refuses the content, and its own message is gone with it. The cause
// is almost always one of a handful of things the hub can check itself:
//
//   - a BIOS the core requires is not in the folder this RetroArch reads
//     (gamediag_bios.go: per-core table, folder from retroarch.cfg);
//   - the core the launch script names is not installed, or cannot load on
//     this device (a 32-bit build, a missing library);
//   - the game file is gone, empty, a damaged or empty zip, a .cue/.m3u/.gdi
//     whose tracks are missing, or a file type the system's cores do not read;
//   - an arcade set is incomplete or wants a parent/BIOS set (neogeo.zip) —
//     named from the core's own log lines;
//   - a PortMaster port whose original game data was never copied in.
//
// How it runs. Every RetroArch launch from the library gets five logging
// keys for that launch only (log_verbosity, log_to_file,
// log_to_file_timestamp, log_dir, the two log levels) through the scoped
// retroarch.cfg edit (racfgscope.go), so RetroArch writes retroarch.log into
// JukaHub's data folder; the file is emptied before every launch, so it is one
// game's log and stays small. RetroArch writes no file at all unless
// log_verbosity is on — release builds drop even errors without it.
//
// When the game's process group is gone within gameDiagQuickExit of the
// launch, the diagnosis runs on the reaper goroutine (never the render
// thread), and when it has something to say — a finding, a non-zero exit, or
// a log line that says loading failed — the result is handed to the main
// thread (gameDiagShowPending, called by the main loop each frame) and shown
// in the launch-failure card (launch_errors.go) once JukaHub is on screen
// again. A player who quits a working game after five seconds sees nothing:
// a clean exit with a quiet log is not a failure. When nothing concrete is
// found the card says so and shows the emulator's last relevant log lines.
// A PortMaster port has its own rule (gamediag_port.go): one that ends by
// itself within gameDiagQuickExit always gets the card, and one within
// gameDiagPortQuickExit when its logs name a cause.
//
// The same checks run on demand from the game's options sheet ("Check why
// it won't start"), before the first launch.

import (
	"archive/zip"
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	// gameDiagQuickExit is how soon after the launch an exit counts as "did
	// not start". A core refusing its content quits in one or two seconds; a
	// slow card and a CD image's first read can stretch that.
	gameDiagQuickExit = 8 * time.Second
	// gameDiagLogDirName is the folder under JukaHub's data folder RetroArch
	// writes retroarch.log into for JukaHub's launches.
	gameDiagLogDirName = "gamediag"
	// gameDiagLogTail bounds how much of a log is read.
	gameDiagLogTail = 96 << 10
	// gameDiagExcerptMax is how many log lines the card shows.
	gameDiagExcerptMax = 8
	// gameDiagStartupNoteWindow is how soon after a launch an empty RetroArch
	// log still means the emulator stopped in its own startup
	// (gameDiagStartupNote).
	gameDiagStartupNoteWindow = 3 * time.Second
	// gameDiagListFileMax bounds a .cue/.m3u/.gdi/launch script read.
	gameDiagListFileMax = 64 << 10
)

// gameDiagReport is what the card shows.
type gameDiagReport struct {
	Title    string
	Summary  string
	Issues   []launchIssue
	LogLines []string
	LogPath  string
	// TryDirect is a port the card offers to start again under JukaHub's own
	// bash: set when its diagnosis found it ran under BusyBox through the
	// firmware's Ports launcher (ports_env.go, launch_errors.go).
	TryDirect *gameDiagTryDirect
	// Launch is the launch that failed, for the card's bug report
	// (launchreport.go), and Details that report's text, written on the
	// goroutine that diagnosed it. A check the player asked for has neither:
	// its card offers no report.
	Launch  *launchRecord
	Details string
	// Notes are what the launch path did for this start before the emulator
	// ran (a speed profile written, a game unpacked out of its archive), as
	// launchRecord.Notes holds them, so the card shows them too.
	Notes []string
}

// gameDiagTryDirect is a port the launch card can start again under JukaHub's
// bash: the name the card shows and the script to start.
type gameDiagTryDirect struct {
	Name   string
	Script string
}

// gameDiagState hands a finished report to the main thread and remembers
// which game the RetroArch log belongs to.
var gameDiagState struct {
	mu       sync.Mutex
	pending  *gameDiagReport
	lastGame string // the ROM path of the launch the log is from
}

// gameDiagLaunch is one launch being watched.
type gameDiagLaunch struct {
	game     libraryGame
	launcher string
	logPath  string // RetroArch's log for this launch, "" when not set up
	outPath  string // the launch script's stdout/stderr (gamelaunch_firmware.go)
	port     string // a PortMaster script, instead of a library game
	portName string
	started  time.Time
	// ended, stopped and memMB (gamelaunch_watch.go; a port's too): when its
	// process group was gone, whether JukaHub had asked it to stop, and the
	// memory free (MB) when it started.
	ended   time.Time
	stopped bool
	memMB   int
	// rec is the launch as it ran, for the card's bug report
	// (launchreport.go); nil when nothing recorded it.
	rec *launchRecord
	// captureAny keeps the output of any launcher, not only a shell script's:
	// an Emulators-page start of a program (emuTileWatch).
	captureAny bool
	// issues are the diagnosis's findings, kept for the after-game emulator
	// recovery (emurepair.go); set by exited on the reaper before it returns.
	issues []launchIssue
}

// gameDiagLogDir is JukaHub's own folder for emulator logs.
func gameDiagLogDir() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, gameDiagLogDirName)
}

// gameDiagRetroArchLogValues are the keys that make RetroArch write
// <dir>/retroarch.log (names from RetroArch's config_file / verbosity.c: a
// file is written only when log_verbosity is on; with the timestamp off the
// name is always retroarch.log and each start overwrites it; 1 = info).
func gameDiagRetroArchLogValues(dir string) []raScopeValue {
	return []raScopeValue{
		{Key: "log_verbosity", Value: "true"},
		{Key: "log_to_file", Value: "true"},
		{Key: "log_to_file_timestamp", Value: "false"},
		{Key: "log_dir", Value: dir},
		{Key: "frontend_log_level", Value: "1"},
		{Key: "libretro_log_level", Value: "1"},
	}
}

// prepareGameDiag is the launch-time hook (game_library.go, beside the OSD
// preset): for a RetroArch launcher it empties JukaHub's retroarch.log and
// points RetroArch at it for this launch. It never blocks a launch. The
// returned watch goes to the reaper goroutine (exited).
func prepareGameDiag(game libraryGame, launcher string) *gameDiagLaunch {
	d := &gameDiagLaunch{game: game, launcher: launcher, started: time.Now(), memMB: gameLaunchMemFreeMB()}
	// A stub that only sources the card's loader names no emulator: the
	// RetroArch hooks read the script it will run (gamediag_loader.go).
	inspect := firmwareLoaderInspect(launcher, game.Path)
	if !retroArchLauncher(inspect) {
		return d
	}
	dir := gameDiagLogDir()
	if dir == "" || os.MkdirAll(dir, 0o755) != nil {
		return d
	}
	logPath := filepath.Join(dir, "retroarch.log")
	// One game's log: what an earlier launch wrote must not be read as this
	// one's when RetroArch never gets far enough to write.
	_ = os.WriteFile(logPath, nil, 0o644)
	values := gameDiagRetroArchLogValues(dir)
	// A heavy console's core that already played here this run logs warnings
	// only: each line is a write to the card while the game plays (emuspeed.go).
	if emuSpeedQuietCoreLog(game, inspect) {
		values = gameDiagQuietCoreLog(values)
	}
	configured := false
	for _, path := range raScopeTargets(raLaunchCandidates(inspect, retroArchConfigCandidates())) {
		if _, err := raScopeApply(path, values); err != nil {
			logWarn("gamediag", "cannot turn on RetroArch's log in %s: %v", path, err)
			continue
		}
		configured = true
	}
	if configured {
		d.logPath = logPath
		gameDiagState.mu.Lock()
		gameDiagState.lastGame = game.Path
		gameDiagState.mu.Unlock()
	}
	return d
}

// gameDiagPortStart watches a PortMaster port launch (ports.go). PortMaster's
// own menu is not a game and is not watched.
func gameDiagPortStart(name, script string) *gameDiagLaunch {
	if name == portMasterAppName {
		return nil
	}
	return &gameDiagLaunch{port: script, portName: name, started: time.Now(), memMB: gameLaunchMemFreeMB()}
}

// gameDiagExitCode is the launcher's exit status: 0 for a clean exit, -1
// when it was killed by a signal or the status is unknown.
func gameDiagExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		// JukaHub's own quit (in-game menu, exit) interrupts or kills the
		// group; that is the player leaving, not a failed start. A shell that
		// reports its child's signal says 128+N.
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			switch ws.Signal() {
			case syscall.SIGINT, syscall.SIGTERM, syscall.SIGKILL, syscall.SIGHUP:
				return 0
			}
		}
		switch code := exitErr.ExitCode(); code {
		case 128 + 1, 128 + 2, 128 + 9, 128 + 15:
			return 0
		default:
			return code
		}
	}
	return -1
}

// exited runs on the reaper goroutine once the game's process group is gone
// (after screenChildReaped). A long session is never diagnosed.
func (d *gameDiagLaunch) exited(waitErr error) {
	if d == nil {
		return
	}
	// The shader speed check reads this launch's log now (shader_speed.go).
	shaderSpeedGameEnded(d.game.Path, d.logPath, d.started)
	ran := time.Since(d.started)
	if !d.ended.IsZero() {
		// When the game's process group was gone, by the reaper's clock: the
		// profile restore and the time-lapse that run before this are not the
		// game's time.
		ran = d.ended.Sub(d.started)
	}
	// The same log's frame timing, kept per game: two late runs turn that
	// core's frameskip on for its next start (frameskip_auto.go).
	frameskipAutoMeasure(d.game, d.launcher, d.logPath, ran)
	quick := gameDiagQuickExit
	if d.port != "" {
		quick = gameDiagPortQuickExit
	}
	// A PS2 start is looked at past that (ps2_video.go): ARMSX2 takes a while
	// to start on these chips, so a crash in its first half minute (ps2Crash:
	// the signal) is its renderer's as likely as anything, and a core that
	// never drew keeps RetroArch on a black screen until the player leaves
	// (ps2Quiet).
	ps2Crash, ps2Taken, ps2Quiet := 0, 0, false
	if d.port == "" {
		ps2Crash, ps2Taken, ps2Quiet = ps2StartTrouble(d.game, d.launcher, d.logPath, waitErr, ran, d.stopped)
	}
	if ran > quick+screenSettleDelay && ps2Crash == 0 && !ps2Quiet {
		// A game that got going proves the core build it ran: a build on
		// probation stays (corebuilds_probation.go). Unless RetroArch's log
		// says the core never started it: RetroArch can sit in its own menu
		// after a core it could not open, and a player who leaves that menu
		// late has not proven anything.
		if d.port == "" {
			if core, path := d.coreUsed(); core != "" {
				if outcome, why := d.longRunOutcome(core); outcome != coreRunUnclear {
					coreProbationJudge(core, path, outcome, why)
				}
			}
		}
		return
	}
	code := gameDiagExitCode(waitErr)
	// For a library game JukaHub did not ask to stop (gamelaunch_watch.go), a
	// signal JukaHub did not send is not the player leaving, and a game over
	// within gameDiagBriefRun never got going, whatever its status: a Brick
	// Pro on CrossMix showed "Playing …" and nothing else because its launch
	// scripts ended at once with status 0. A port has its own rule below; a
	// Windows launcher is judged as before, as it may hand its game on and
	// return at once.
	_, sig := gameLaunchExitStatus(waitErr)
	ownGame := d.port == "" && !d.stopped
	// A core can abort in its own teardown after RetroArch has already
	// unloaded the game and the core. That is not the crash that stopped the
	// game, and the card must not say nothing JukaHub checks is the cause
	// (JH-FEA989: ARMSX2 printed its normal unload lines, then SIGABRT).
	cleanShutdown := d.port == "" && retroArchCleanShutdown(d.logPath)
	killed := ownGame && sig > 0 && !cleanShutdown
	brief := ownGame && !IsWindows() && ran <= gameDiagBriefRun+screenSettleDelay
	var report gameDiagReport
	var failed bool
	if d.port != "" {
		report, failed = gameDiagPortLaunchReport(d.portName, d.port, d.started)
	} else {
		report, failed = diagnoseLibraryGame(d.game, d.launcher, d.logPath)
		// The core ran, but never drew a picture (its Null GS), and the
		// player left it after a long black screen. "Didn't start" is wrong:
		// the game booted and ran; it had no picture (JH-FEA989).
		if ps2Quiet && ran > quick+screenSettleDelay {
			report.Title = d.game.Label() + " stopped"
		}
		// What the launch script itself said: "ra64.trimui: not found".
		d.addLauncherOutput(&report)
		// A script that throws its output away may keep its own account in
		// its folder: read the log files it wrote during this launch when
		// JukaHub's capture stayed empty (JH-X82E5R's placeholder).
		d.addLauncherFolderLogs(&report, d.started)
		// A script that throws its output away leaves the log empty: read the
		// script for the program exit code 127 means (gamediag_script.go,
		// JH-3H2QK9).
		d.addLauncherScriptIssue(&report, code)
		// A game still packed in an archive JukaHub cannot look inside: the
		// card must not say nothing is missing when the file the core was
		// handed was never checked (JH-29TKQ4, a .7z in Roms/N64).
		d.addPackedGameStopper(&report)
		d.addNoCoreLoadedStopper(&report)
		// The emulator's own log shows it opening and shutting down without
		// loading a core: nothing JukaHub can check is missing, and the launch
		// still never reached a core (JH-TR9NMQ, MTV Music Generator on
		// PlayStation).
	}

	// What the launch path did before the emulator ran: the GameCube profile it
	// wrote, the image it unpacked. The card shows them, so a start whose
	// profile never landed cannot read as though nothing was wrong.
	if d.rec != nil {
		report.Notes = append(report.Notes, d.rec.Notes...)
	}

	// A fatal signal JukaHub did not send: the emulator's own program ended,
	// and that is a finding of its own — a launch like that used to reach the
	// card with nothing to say (gamediag_crash.go: JH-N8NGPX, JH-RW63TU).
	// The Dolphin hook below (dolphin_crash.go) hands its crash-prone trades
	// back for the game that crashed.
	if killed {
		d.gameDiagCrashAdd(&report, sig)
	}
	// Only a finding that stops a game counts on its own: a "may be needed"
	// (Flycast's built-in BIOS, an unusual file type) is true of games that
	// run fine, and a player who quits one within seconds must not get a
	// "didn't start" card for it.
	strong := false
	for _, is := range report.Issues {
		if is.Level < int(gameDiagMaybe) {
			strong = true
			break
		}
	}
	// A port has its own rule (gamediag_port.go). One that ended by itself
	// within gameDiagQuickExit never got going, whatever it printed: the card
	// always opens. Later, up to gameDiagPortQuickExit — and at any time for
	// a cloud-gaming client, which may be left that soon on purpose — only a
	// cause in its own output (failed) opens it. One JukaHub stopped (Select +
	// Start, the in-game menu) is the player leaving.
	portGone := false
	if d.port != "" {
		// PortMaster scripts often end on a command that returns non-zero
		// after a normal quit, so a port's exit code proves nothing.
		code = 0
		early := ran <= gameDiagQuickExit+screenSettleDelay
		if (!early || x1PortName(filepath.Base(d.port))) && (d.stopped || !failed) {
			return
		}
		portGone = !d.stopped
		if !early {
			report.Title = d.portName + " stopped"
		}
		// A port that ran and then ended by itself, with nothing in its
		// output to point at, says so instead of "JukaHub found nothing"
		// (JH-SW7ZNV: Celeste Classic, exit status 0 after 4 s).
		if portGone {
			if is := gameDiagPortSelfEndIssue(ran, d.stopped, failed, report.Issues, report.LogLines); is != nil {
				report.Issues = append(report.Issues, *is)
			}
			// A port that printed its own line did start, so the title must
			// not say "didn't start" whatever the finding is (JH-D8RETD: Nazi
			// Zombies lost its controller and closed itself 6.8 s in, and its
			// card still opened as "didn't start").
			if gameDiagPortOwnLine(report.LogLines) != "" {
				report.Title = d.portName + " stopped"
			}
		}
	}
	// The first game of a core build JukaHub just activated: a build that
	// could not start it is put back (corebuilds_probation.go), and the card
	// says so first.
	probation := false
	// A Dolphin start that RetroArch's video driver could not draw proves
	// nothing about the core build: the driver is switched below instead of
	// the build being put back (dolphin_video.go). The same for ARMSX2's
	// renderer (ps2_video.go).
	if ownGame && !dolphinVideoFailedStart(d.game, d.launcher, d.logPath) && !ps2VideoFailedStart(d.game, d.launcher, d.logPath, ps2Crash, ps2Taken) {
		if outcome, why := gameDiagCoreOutcome(report, failed, code, sig); outcome != coreRunUnclear {
			core, path := d.coreUsed()
			if note := coreProbationJudge(core, path, outcome, why); note != "" {
				report.Issues = append([]launchIssue{{Level: int(gameDiagSure), Title: "A core build JukaHub just installed could not start it", Detail: note}}, report.Issues...)
				strong = true
				// A rollback that failed (coreProbationFailedNote) leaves the
				// build in place, and the fix below may still replace it.
				probation = !strings.Contains(note, "putting the build before it back failed")
			}
		}
	}
	// A core build that asks for desktop OpenGL is remembered as refused even
	// when no probation watched it (it was installed by an older JukaHub or by
	// hand, or its watch already ended): no automatic pass fetches that build
	// again, and the Dolphin setup skips it, so the next start is not another
	// eight seconds of black screen (JH-ET64GD, Animal Crossing).
	if ownGame && gameDiagIssuesNeedDesktopGL(report.Issues) {
		if core, path := d.coreUsed(); core != "" && coreNeedsGPU(core) && strings.TrimSpace(path) != "" {
			if crc, err := emuCachedCRC32(path); err == nil {
				if _, refused := coreBuildRefused(core, crc); !refused {
					coreRefusalRecord(core, crc, "", "it asks for desktop OpenGL, which this device's RetroArch cannot give it")
					logWarn("emulators", "core %s (crc %s) asks for desktop OpenGL on this device; no automatic pass installs it again", core, crc)
				}
			}
		}
	}
	// A core build this firmware cannot open at all (RetroArch's own core
	// updater installs such nightlies): JukaHub puts one that runs here in its
	// place (corefix.go), and the card says so first.
	if ownGame && !probation {
		if fix, ok := coreFixAfterGame(report.Issues); ok {
			report.Issues = append([]launchIssue{fix}, report.Issues...)
			strong = true
		}
		// The Dolphin core with a video driver that could not draw for it:
		// the other driver next time (dolphin_video.go). Only for a start
		// that failed, not a player who quit within seconds.
		if code != 0 || failed || killed || brief {
			if fix, ok := dolphinAfterGame(d.game, d.launcher, d.logPath); ok {
				report.Issues = append([]launchIssue{fix}, report.Issues...)
				strong = true
			}
		}
		// A GameCube or Wii game that crashed in Dolphin gets the trades
		// JukaHub made for it handed back, for that game only
		// (dolphin_crash.go). A signal JukaHub sent, or a crash while it
		// held the screen, is not the game's doing and is the hook's own
		// test.
		if killed {
			if fix, ok := dolphinCrashAfterGame(d.game, d.launcher, d.logPath, sig, d.stopped, ran); ok {
				report.Issues = append([]launchIssue{fix}, report.Issues...)
				strong = true
			}
		}
	}
	// ARMSX2's renderer that could not draw: the next one next time
	// (ps2_video.go). Also after a start that crashed while ARMSX2 started,
	// and after one the player left — by RetroArch's menu or JukaHub's —
	// whose core never drew (its Null GS keeps RetroArch on a black screen)
	// or looked for its resources folder on disk.
	if d.port == "" && !probation && ((ownGame && (code != 0 || failed || killed || brief)) || ps2Quiet || ps2Crash != 0 || ps2Taken != 0) {
		if fix, ok := ps2AfterGame(d.game, d.launcher, d.logPath, ps2Crash, ps2Taken); ok {
			report.Issues = append([]launchIssue{fix}, report.Issues...)
			strong = true
		}
	}
	if !strong && (code == 0 || (d.port == "" && d.stopped)) && !failed && !killed && !brief && !portGone {
		// A clean exit with a quiet log: the player quit. So did a start
		// JukaHub stopped, whatever signal the emulator's own shutdown ended
		// in — ARMSX2's core dies of SIGSEGV on the way out (JH-N9PNBM).
		return
	}
	secs := int(ran.Round(time.Second) / time.Second)
	if secs < 1 {
		secs = 1
	}
	when := "It closed after " + pluralizeCount(secs, "second", "seconds")
	switch {
	case killed:
		when += ": " + gameDiagSignalNote(sig)
	case code > 0:
		when += " (exit code " + strconv.Itoa(code) + ")"
	}
	// The memory free at the start, when it may be the answer: the system
	// killed the game, or there was little to begin with.
	memory := ""
	if d.memMB > 0 && ((killed && sig == 9) || d.memMB < gameDiagLowMemMB) {
		memory = " Free memory when it started: " + strconv.Itoa(d.memMB) + " MB."
	}
	switch {
	case len(report.Issues) > 0 && d.port != "" && !strong:
		report.Summary = when + "." + memory + " These may be why:"
	case len(report.Issues) > 0:
		report.Summary = when + "." + memory + " This is what stops it:"
	case d.port != "":
		report.Summary = when + ". JukaHub found nothing missing that it can check." + memory
		if len(report.LogLines) > 0 {
			report.Summary += " The last lines the port printed are below; PortMaster's Discord (#port-help) can read the full log."
		} else {
			report.Summary += " The port printed nothing before it stopped."
		}
	default:
		report.Summary = when + ". JukaHub found no missing BIOS, core or game file." + memory
		// A hand-over launcher whose RetroArch log stayed empty: the emulator
		// stopped in its own startup, which nothing else on the card explains.
		if note := d.gameDiagStartupNote(report, code, ran); note != "" {
			report.Summary += " " + note
		}
		if len(report.LogLines) > 0 {
			report.Summary += " The emulator's own last words are below."
		} else {
			report.Summary += " The emulator wrote nothing useful to its log."
		}
	}
	// The launch as it ran, written up for the card's bug report here, off the
	// main thread (launchreport.go).
	if d.rec != nil {
		at := d.ended
		if at.IsZero() {
			at = time.Now()
		}
		d.rec.noteEnd(at, waitErr, d.stopped)
		if d.rec.OutPath == "" {
			d.rec.OutPath = d.outPath
		}
		if d.rec.RALog == "" {
			d.rec.RALog = d.logPath
		}
		report.Launch = d.rec
		report.Details = launchReportDetails(d.rec, report.Summary, report.Issues)
	}
	d.issues = append([]launchIssue(nil), report.Issues...)
	logInfoDiag(report)
	gameDiagPost(report)
}

// retroArchCleanShutdown reports whether the end of RetroArch's log is its own
// unload sequence: the content timer stopped, then the game and the core were
// unloaded. A core that aborts during that teardown did not stop the game; the
// card must not offer another emulator for it (JH-FEA989).
func retroArchCleanShutdown(logPath string) bool {
	lines := gameDiagReadTail(logPath, time.Time{})
	content, game, core := -1, -1, -1
	for i, line := range lines {
		lower := strings.ToLower(strings.TrimSpace(line))
		switch {
		case strings.Contains(lower, "[core]: content ran for a total of:"):
			content = i
		case strings.Contains(lower, "[core]: unloading game.."):
			game = i
		case strings.Contains(lower, "[core]: unloading core.."):
			core = i
		}
	}
	return content >= 0 && game > content && core > game
}

// gameDiagStartupNote explains a quick exit nothing else explains: the launch
// script runs RetroArch (by hand-over to the card's loader or directly), this
// launch set up RetroArch's log, and that log stayed empty — the emulator
// stopped in its own startup, before it named a core or a game (the shape of
// JH-TR9NMQ: a CrossMix stub, exit status 1 after 1.5 s). "" when any of that
// does not hold, so a standalone emulator, a player leaving, a log that names
// the core and a launch with a finding of its own get no note.
func (d *gameDiagLaunch) gameDiagStartupNote(report gameDiagReport, code int, ran time.Duration) string {
	if d == nil || d.port != "" || d.stopped || code <= 0 || len(report.Issues) > 0 {
		return ""
	}
	if ran > gameDiagStartupNoteWindow || d.logPath == "" {
		return ""
	}
	if len(gameDiagReadTail(d.logPath, time.Time{})) > 0 {
		return ""
	}
	script := firmwareLoaderInspect(d.launcher, d.game.Path)
	if script == "" || !retroArchLauncher(script) {
		return ""
	}
	base := filepath.Base(script)
	lead := "The emulator stopped during its own startup, before it named a core or a game: "
	if script == d.launcher {
		return lead + base + " runs RetroArch, and RetroArch's own log for this launch is empty. " +
			"Try another emulator for this game (Game options → Emulator)."
	}
	return lead + "this launcher only hands over to the card's loader, which starts " + base +
		", and RetroArch's own log for this launch is empty. Try another emulator for this game (Game options → Emulator)."
}

// logInfoDiag puts the findings in JukaHub's own log too, for bug reports.
func logInfoDiag(report gameDiagReport) {
	titles := make([]string, 0, len(report.Issues))
	for _, is := range report.Issues {
		titles = append(titles, is.Title)
	}
	Log().Info("game diagnosis", "title", report.Title, "issues", strings.Join(titles, "; "))
}

// gameDiagPost hands a report to the main thread.
func gameDiagPost(report gameDiagReport) {
	gameDiagState.mu.Lock()
	gameDiagState.pending = &report
	gameDiagState.mu.Unlock()
}

// gameDiagShowPending opens the card for a finished diagnosis once JukaHub is
// drawing again and no other launch card is up. The main loop calls it every
// frame (main.go, beside wineShowProfileFailure).
func gameDiagShowPending() {
	if launchFailure.open || gameScreenSuspended() {
		return
	}
	gameDiagState.mu.Lock()
	report := gameDiagState.pending
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	if report == nil {
		return
	}
	// A launch that failed offers its bug report (launchreport.go), and a port
	// that ran under BusyBox offers "Try it directly" (launch_errors.go).
	showLaunchDiagnosisReport(*report)
	// A library game that did not get going: closing this card asks which
	// emulator to start it in instead, never the one that failed (emupicker.go).
	emuPickScheduleRetry(report.Launch)
}

// gameDiagRunManual is the options sheet's "Check why it won't start": the
// same checks for the highlighted game, before or after a launch, on a
// goroutine. The launcher is resolved here on the main thread, as the
// library's own launch does.
func gameDiagRunManual(game libraryGame) {
	if game.System == androidLibrarySystem {
		ShowToast("Android games start through their game profile; nothing to check here", ToastKindInfo)
		return
	}
	if game.System == portsLibrarySystem || game.System == oldBitsLibrarySystem {
		// A port's own checks: PortMaster, runtimes, game files, its log
		// (ports_manage.go). The OldBits row's stand-in path is not the
		// launcher once the hub is installed (oldbits_install.go).
		if game.System == oldBitsLibrarySystem {
			script := oldBitsPortScript()
			if script == "" {
				ShowToast("OldBits Hub is not installed yet — "+hintSentence("press %s to install it", "A", "install"), ToastKindInfo)
				return
			}
			game.Path = script
		}
		ShowToast("Checking "+game.Label()+"…", ToastKindInfo)
		portWhyRun(game.Label(), game.Path)
		return
	}
	launcher := resolveGameLauncherFor(game)
	ShowToast("Checking "+game.Label()+"…", ToastKindInfo)
	go func() {
		gameDiagState.mu.Lock()
		sameGame := gameDiagState.lastGame == game.Path
		gameDiagState.mu.Unlock()
		logPath := ""
		if sameGame {
			if dir := gameDiagLogDir(); dir != "" {
				logPath = filepath.Join(dir, "retroarch.log")
			}
		}
		report, _ := diagnoseLibraryGame(game, launcher, logPath)
		d := &gameDiagLaunch{game: game, launcher: launcher}
		// A launcher script that names a missing program by path: the
		// pre-launch check says so before the first start (gamediag_script.go).
		d.addLauncherScriptIssue(&report, -1)
		// The launcher's own folder may keep a past attempt's account: the
		// manual check reads it whatever its age, since no launch is running.
		d.addLauncherFolderLogs(&report, time.Time{})
		switch {
		case len(report.Issues) == 0:
			report.Title = game.Label() + " looks ready"
			report.Summary = "Nothing is missing: the game file, the core and the BIOS this core needs were checked."
			if len(report.LogLines) > 0 {
				report.Summary += " The last launch's log is below."
			}
		default:
			report.Title = "Before you play " + game.Label()
			report.Summary = "Found " + pluralizeCount(len(report.Issues), "thing", "things") + " that can stop it from starting:"
		}
		gameDiagPost(report)
	}()
}

// ── Library games ────────────────────────────────────────────────────────

// diagnoseLibraryGame runs every check for one game. failed reports a log
// line that says loading failed.
func diagnoseLibraryGame(game libraryGame, launcher, logPath string) (gameDiagReport, bool) {
	report := gameDiagReport{Title: game.Label() + " didn't start"}
	var issues []launchIssue
	issues = append(issues, gameDiagROMIssues(game.System, game.Path)...)
	// A Godot pack that is none, or of an engine the port lacks (godot.go).
	issues = append(issues, godotDiagIssues(game.System, game.Path, launcher)...)
	raLauncher, loaderWant := launcher, ""
	if path, want, stub := firmwareLoaderResolve(launcher, game.Path); stub {
		raLauncher = path
		if path == "" {
			loaderWant = want
		}
	}
	if strings.TrimSpace(launcher) == "" {
		issues = append(issues, launchIssue{
			Level:  int(gameDiagSure),
			Title:  "No emulator for " + game.System,
			Detail: "Install or enable an emulator for this system on the Emulators screen.",
		})
	} else if !regularFile(launcher) {
		issues = append(issues, launchIssue{
			Level:  int(gameDiagSure),
			Title:  "The emulator's launcher is gone",
			Files:  []string{filepath.Base(launcher)},
			Where:  filepath.Dir(launcher),
			Detail: "Reinstall the emulator, then rescan the Emulators screen.",
		})
	} else if loaderWant != "" {
		// The launcher hands over to the card's loader, which names a script
		// that is not there: nothing else can be the reason.
		issues = append(issues, gameDiagLoaderMissingIssue(launcher, loaderWant))
	} else if retroArchLauncher(raLauncher) {
		// A stub that only sources the firmware's loader names no core: the
		// checks read the script the loader will really run (gamediag_loader.go).
		//
		// The exact core file that script names is checked first: a card can
		// hold a build of the core somewhere and still fail every start whose
		// script points at a path that is not there (emucore_target.go).
		corePath := launchScriptCorePath(raLauncher)
		targetIssue := false
		if problem := coreFileProblem(corePath); problem != "" {
			issues = append(issues, gameDiagCoreTargetIssue(raLauncher, corePath, problem,
				firmwareLoaderAlternative(launcher, game.Path)))
			targetIssue = true
		}
		core, known, coreIssues := gameDiagCoreIssues(raLauncher, game.System)
		if targetIssue {
			// The finding above already says the core is not there; a second
			// "is not installed" for the same file would only repeat it.
			kept := coreIssues[:0]
			for _, is := range coreIssues {
				if strings.Contains(is.Title, "core is not installed") {
					continue
				}
				kept = append(kept, is)
			}
			coreIssues = kept
		}
		issues = append(issues, coreIssues...)
		if core != "" {
			issues = append(issues, gameDiagBIOSIssues(game.System, game.Path, raLauncher, core, known)...)
		}
	}
	failed := false
	if logPath != "" {
		if lines := gameDiagReadTail(logPath, time.Time{}); len(lines) > 0 {
			sysDir, _, _ := gameDiagSystemDir(raLauncher, game.Path)
			logIssues, excerpt, logFailed := gameDiagLogFindings(lines, game.Path, sysDir)
			issues = gameDiagMergeIssues(issues, logIssues)
			report.LogLines = excerpt
			report.LogPath = logPath
			failed = logFailed
		}
	}
	sort.SliceStable(issues, func(i, j int) bool { return issues[i].Level < issues[j].Level })
	report.Issues = issues
	return report, failed
}

// gameDiagPackedExts are the archives no core here reads directly and JukaHub
// cannot open: listing their contents needs a 7-Zip/RAR decoder the app does
// not carry, so a game inside one was never checked. A .zip is not here:
// gameDiagZipIssues reads it.
var gameDiagPackedExts = map[string]bool{
	".7z": true, ".rar": true, ".tar": true, ".gz": true, ".tgz": true, ".bz2": true, ".xz": true,
}

// addNoCoreLoadedStopper says a launch whose emulator log shows RetroArch
// opening and shutting down without a line loading a core: every file JukaHub
// can check is there, and the game still never reached a core. It is the
// reported PlayStation start JH-TR9NMQ (MTV Music Generator, exit status 1
// after 1.5 s, the launcher's log drawing the frontend and then "LIBGL:
// Shuting down" with no core line), which reached the player as "JukaHub found
// no missing BIOS, core or game file". JH-RPQSVP (Quake II, the same outcome)
// had the frontend's startup only in the launch script's captured output,
// with RetroArch's own log empty, so both are read. The finding is likely, not
// sure: it reports what the emulator's own log shows and what that looks
// like, and the card still shows the log itself. A packed archive keeps its
// own finding, which already says the core could not read the file.
func (d *gameDiagLaunch) addNoCoreLoadedStopper(report *gameDiagReport) {
	if d == nil || report == nil || d.port != "" || d.game.Path == "" || d.stopped {
		return
	}
	for _, is := range report.Issues {
		if is.Level == int(gameDiagSure) {
			return // the card already names a certain cause
		}
		if strings.Contains(is.Title, "packed in a ") {
			return // the archive finding says the same thing, about a known cause
		}
	}
	if !d.gameDiagCorelessStart() {
		return
	}
	report.Issues = append(report.Issues, launchIssue{
		Level: int(gameDiagLikely),
		Title: "The emulator quit without loading a core",
		Files: []string{filepath.Base(d.launcher)},
		Where: filepath.Dir(d.launcher),
		Detail: "RetroArch's log for this launch — its own, or the launch script's output — shows it opening and shutting " +
			"down, and no line in it loads a core: " +
			"the game was never handed to one. That is what a core RetroArch could not open looks like — a core file that is " +
			"missing from its cores folder, one built for another CPU or needing a newer C library than this firmware's, " +
			"or a launch script naming a core that is not on the card. " +
			"Try another emulator for this game (Game options → Emulator); the log is below.",
	})
	sort.SliceStable(report.Issues, func(i, j int) bool { return report.Issues[i].Level < report.Issues[j].Level })
}

// gameDiagCorelessStart reports whether a launch's logs show RetroArch opening
// and shutting down without a line loading a core. It reads both the
// frontend's own log and the launch script's captured output: on some cards
// (the CrossMix stub) the frontend writes its startup to stdout and leaves its
// own log empty, so the launcher's output is the only evidence (JH-RPQSVP).
func (d *gameDiagLaunch) gameDiagCorelessStart() bool {
	if d == nil {
		return false
	}
	var lines []string
	for _, path := range []string{d.logPath, d.outPath} {
		if strings.TrimSpace(path) != "" {
			lines = append(lines, gameDiagReadTail(path, d.started)...)
		}
	}
	coreLoaded, mentionsRA, frontend := false, false, false
	for _, line := range lines {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "libretro core") && !gameDiagCoreLoadFailed(lower) {
			coreLoaded = true
		}
		if strings.Contains(lower, "retroarch") {
			mentionsRA = true
			// A frontend marker on that line, not just a folder called
			// RetroArch: a standalone emulator's log may name that folder (a
			// GL shim's current-folder line, HOME, a path, even an [ERROR] about
			// a file under it) without being RetroArch at all.
			if strings.Contains(lower, "g_defaults.") || strings.Contains(lower, "retroarch.cfg") {
				frontend = true
			}
		}
	}
	return mentionsRA && frontend && !coreLoaded
}

// gameDiagCoreLoadFailed reports whether a line that names a libretro core says
// the core did not load: RetroArch's own "Failed to open libretro core from"
// and the loader's "cannot open". Such a line is not proof that a core ran
// (JH-RPQSVP: the core that needed the glibc wrapper never opened).
func gameDiagCoreLoadFailed(lower string) bool {
	for _, phrase := range []string{
		"failed to open libretro core", "failed to load libretro core",
		"could not open libretro core", "could not load libretro core",
		"cannot open libretro core", "cannot load libretro core",
		"unable to open libretro core", "unable to load libretro core",
		"error loading libretro core", "error opening libretro core",
	} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

// addPackedGameStopper says a launch that ended at once was handed an archive
// JukaHub could not look inside. Nothing else on the card is wrong when it
// fires (files present, magic right), so without it the card said "JukaHub
// found no missing BIOS, core or game file" about a launch whose game file was
// never checked (JH-29TKQ4: Animal Crossing - City Folk, a 53.3 MB .7z in
// Roms/N64, exit status 1 after 4.2 s, RetroArch's log showing its menu and
// then shutdown with no core). The finding is likely, not sure: whether the
// core can read what the archive holds depends on the archive. It says what
// was not checked, what the console's cores read, and what to do, so the card
// never claims a clean bill of health for it.
func (d *gameDiagLaunch) addPackedGameStopper(report *gameDiagReport) {
	if d == nil || report == nil || d.port != "" || d.game.Path == "" {
		return
	}
	for _, is := range report.Issues {
		if is.Level == int(gameDiagSure) {
			return // the card already names a certain cause
		}
	}
	// An image was unpacked out of the archive and that image is what ran
	// (rompacked.go): there is nothing packed left to blame.
	if d.rec != nil && d.rec.ROM != "" && d.rec.ROM != d.game.Path {
		return
	}
	ext := strings.ToLower(filepath.Ext(d.game.Path))
	if !gameDiagPackedExts[ext] || gameDiagFileIsEmpty(d.game.Path) {
		return
	}
	exts, known := gameDiagSystemExts(d.game.System, d.game.Path)
	if !known || gameDiagHasExt(exts, ext) {
		return
	}
	detail := filepath.Base(d.game.Path) + " is a compressed archive, and JukaHub cannot look inside " + ext +
		" files, so it could not check that the game in it is one this console's core reads (" + strings.Join(exts, " ") + ")."
	// A log that names no core: what a content file the core cannot read
	// looks like.
	if d.gameDiagCorelessStart() {
		detail += " RetroArch's log for this launch (its own, or the launch script's output) shows it opening and shutting down without loading a core, which is what a file it cannot read looks like."
	}
	detail += " Unpack the archive on a computer and copy the game file itself into " + filepath.Dir(d.game.Path) + "."
	report.Issues = append(report.Issues, launchIssue{
		Level:  int(gameDiagLikely),
		Title:  "The game is still packed in a " + ext + " archive",
		Files:  []string{filepath.Base(d.game.Path)},
		Where:  d.game.Path,
		Detail: detail,
	})
	sort.SliceStable(report.Issues, func(i, j int) bool { return report.Issues[i].Level < report.Issues[j].Level })
}

// gameDiagMergeIssues adds the log's findings, skipping a file the static
// checks already named.
func gameDiagMergeIssues(issues, more []launchIssue) []launchIssue {
	named := map[string]bool{}
	for _, is := range issues {
		for _, f := range is.Files {
			named[strings.ToLower(strings.Fields(f + " x")[0])] = true
		}
	}
	for _, is := range more {
		var files []string
		for _, f := range is.Files {
			if !named[strings.ToLower(strings.Fields(f + " x")[0])] {
				files = append(files, f)
			}
		}
		if len(is.Files) > 0 && len(files) == 0 {
			continue
		}
		is.Files = files
		issues = append(issues, is)
	}
	return issues
}

// ── The core ─────────────────────────────────────────────────────────────

// gameDiagCoreIssues names the core the launcher starts and checks it is
// installed and loadable. known is false when the launcher names no core and
// the system's usual core is assumed.
func gameDiagCoreIssues(launcher, system string) (core string, known bool, issues []launchIssue) {
	ext := strings.ToLower(filepath.Ext(launcher))
	if ext == ".so" || ext == ".dll" {
		core = gameCoreFromLauncher(launcher, system)
		if problem := coreLoadProblemFile(launcher, launcher); problem != "" {
			issues = append(issues, gameDiagCoreLoadIssue(core, launcher, problem))
		}
		if is, ok := coreReplacedIssue(core, launcher); ok {
			issues = append(issues, is)
		}
		return core, true, issues
	}
	head, err := gameDiagReadHead(launcher)
	if err != nil {
		return gameCoreFromLauncher(launcher, system), false, nil
	}
	names := coreNamesIn(string(head))
	core = gameCoreFromLauncher(launcher, system)
	if len(names) == 0 || core == "" {
		return core, false, nil
	}
	known = len(names) == 1
	dirs := retroArchCoreDirs()
	if len(dirs) == 0 {
		return core, known, nil
	}
	path := coreActiveBinary(core, dirs)
	if path == "" {
		issues = append(issues, launchIssue{
			Level: int(gameDiagSure),
			Title: "The " + coreConfigDisplayName(core) + " core is not installed",
			Files: []string{coreBuildFileName(core)},
			Where: dirs[0],
			Detail: filepath.Base(launcher) + " starts RetroArch with this core and it is in none of RetroArch's cores folders. " +
				"Copy the core file there, or install it with RetroArch's core downloader.",
		})
		return core, known, issues
	}
	if problem := coreLoadProblemFile(path, path); problem != "" {
		issues = append(issues, gameDiagCoreLoadIssue(core, path, problem))
	}
	// A GPU core JukaHub's update replaced: said as a "maybe", so a report
	// shows it beside whatever else stopped the game.
	if is, ok := coreReplacedIssue(core, path); ok {
		issues = append(issues, is)
	}
	return core, known, issues
}

// gameDiagCoreOutcome is what a quick exit says about the core build the game
// ran, for its probation (corebuilds_probation.go): failed when a finding names
// the core, or — with nothing else (a missing game file or BIOS) to explain it
// — when it crashed, its log says loading failed, or it exited with an error.
// A quick, clean, quiet exit is unclear: a player who changed their mind.
func gameDiagCoreOutcome(report gameDiagReport, failed bool, code, sig int) (coreRunOutcome, string) {
	// RetroArch's own words about the GPU context or libGL name the build
	// whatever else is wrong. Any other finding about the core counts only
	// when nothing else (a missing game file or BIOS, a launch script that
	// failed) explains the exit: the issues are sorted by level, so a missing
	// ROM can come before it.
	other, coreTitle := false, ""
	for _, is := range report.Issues {
		if is.Level >= int(gameDiagMaybe) {
			continue
		}
		switch {
		case strings.Contains(strings.ToLower(is.Title), "needs desktop opengl"):
			return coreRunFailed, is.Title
		case gameDiagCoreIssueTitle(is.Title):
			if coreTitle == "" {
				coreTitle = is.Title
			}
		default:
			other = true
		}
	}
	if other {
		return coreRunUnclear, ""
	}
	if coreTitle != "" {
		return coreRunFailed, coreTitle
	}
	switch {
	case sig == 4 || sig == 5 || sig == 6 || sig == 7 || sig == 8 || sig == 11:
		return coreRunFailed, "it crashed (signal " + strconv.Itoa(sig) + ")"
	case failed:
		return coreRunFailed, "RetroArch's log says loading failed"
	case code > 0:
		return coreRunFailed, "it exited with code " + strconv.Itoa(code)
	}
	return coreRunUnclear, ""
}

// gameDiagCoreIssueTitle reports a finding about the core build itself (not
// its absence, not the game file). The core's own crash is one (gamediag_crash.go):
// a build on probation that ends on a signal must still be put back.
func gameDiagCoreIssueTitle(title string) bool {
	lower := strings.ToLower(title)
	for _, mark := range []string{"cannot load on this device", "could not open the core", "needs desktop opengl", " crashed (signal "} {
		if strings.Contains(lower, mark) {
			return true
		}
	}
	return false
}

// gameDiagLogCoreRe finds the core RetroArch loaded, or could not open, in its
// log: `Loading dynamic libretro core from: "/…/mupen64plus_next_libretro.so"`.
var gameDiagLogCoreRe = lazyRegexp(`(?i)(?:loading dynamic libretro core from|failed to open libretro core)[^"/\\\r\n]*"?([^"\r\n]*?_libretro\.(?:so|dll))`)

// coreUsed is the core a library launch ran, and its file when that is known:
// the one RetroArch's log names, else the core file itself, else — only when
// no log was set up for the launch — the one core a RetroArch launch script
// names; "" when it cannot be told (a script naming several cores). A log that
// was set up and names no core means RetroArch never loaded one: a launch
// script that runs a standalone emulator (CrossMix's N64 script can run either)
// or failed before RetroArch started says nothing about the core it names.
func (d *gameDiagLaunch) coreUsed() (core, path string) {
	if d == nil {
		return "", ""
	}
	launcher := d.launcher
	if d.logPath != "" {
		if head, err := gameDiagReadHead(d.logPath); err == nil {
			if m := gameDiagLogCoreRe.FindSubmatch(head); m != nil {
				file := strings.TrimSpace(string(m[1]))
				if name, _ := parseCoreFile(filepath.Base(strings.ReplaceAll(file, `\`, "/"))); name != "" {
					if !filepath.IsAbs(file) {
						file = ""
					}
					return name, file
				}
			}
		}
	}
	if ext := strings.ToLower(filepath.Ext(launcher)); ext == ".so" || ext == ".dll" {
		name, _ := parseCoreFile(filepath.Base(launcher))
		return name, launcher
	}
	if d.logPath != "" || !retroArchLauncher(launcher) {
		return "", ""
	}
	if head, err := gameDiagReadHead(launcher); err == nil {
		if names := coreNamesIn(string(head)); len(names) == 1 {
			return names[0], ""
		}
	}
	return "", ""
}

// longRunOutcome is what a game that stayed past the quick-exit window says
// about core, the build it ran: proven, unless RetroArch's log says that core
// was never opened or could not get its GPU context (failed), or that loading
// failed for a reason that may be the game's (unclear). A core the player
// loaded later from RetroArch's menu is not this one.
func (d *gameDiagLaunch) longRunOutcome(core string) (coreRunOutcome, string) {
	if d.logPath == "" {
		return coreRunProven, ""
	}
	lines := gameDiagReadTail(d.logPath, time.Time{})
	if gpu, ok := gameDiagGPULogIssue(lines); ok {
		return coreRunFailed, gpu.Title
	}
	for _, line := range lines {
		if !strings.Contains(strings.ToLower(line), "failed to open libretro core") {
			continue
		}
		if m := gameDiagLogCoreRe.FindStringSubmatch(line); m != nil {
			if name, _ := parseCoreFile(filepath.Base(strings.ReplaceAll(m[1], `\`, "/"))); name != "" && name != normalizeCoreName(core) {
				continue
			}
		}
		return coreRunFailed, "RetroArch could not open the core"
	}
	if _, failed := gameDiagExcerpt(lines); failed {
		return coreRunUnclear, ""
	}
	return coreRunProven, ""
}

// gameDiagGPULogIssue reads RetroArch's log for the two ways a core built for
// desktop OpenGL fails under this device's OpenGL ES RetroArch: the core cannot
// be opened at all (it links libGL.so.1, which the firmware does not have), or
// it opens and asks for a desktop OpenGL context RetroArch cannot make. Dolphin
// tries several APIs in order; a later accepted OpenGL ES or Vulkan context
// makes the earlier rejected candidates irrelevant.
//
// A refused context is only RetroArch's desktop-OpenGL answer when desktop
// OpenGL is what the core asked for: RetroArch refuses a Vulkan or a newer
// OpenGL ES one in the same words ("Cannot use HW context"), and ARMSX2, a
// Vulkan core, reads the refusal as its Null GS (JH-KAZ2G3).
func gameDiagGPULogIssue(lines []string) (launchIssue, bool) {
	// ARMSX2 on its Null GS had no graphics API at all: the fall-back attempt
	// at a context earlier in the same log is not this build asking for desktop
	// OpenGL, and ps2_video.go names the renderer problem instead (JH-CCTGN6
	// called ARMSX2, a Vulkan core, a desktop OpenGL build after 2m14s of a
	// black screen, told the player to roll it back and remembered the build
	// as refused).
	if ps2NullGSIn(lines) {
		return launchIssue{}, false
	}
	const fix = " The firmware's own build of this core draws with OpenGL ES: roll the core back on the Emulators page (R1) or in Core builds."
	desktopIssue := launchIssue{
		Level:  int(gameDiagSure),
		Title:  "This core build needs desktop OpenGL",
		Detail: "RetroArch on this device draws with OpenGL ES only, and the core asked it for a desktop OpenGL context, so the game could not start." + fix,
	}
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if dolphinVideoSelectedContextLine(line) {
			return launchIssue{}, false
		}
		lower := strings.ToLower(line)
		switch {
		case strings.Contains(lower, "compiled against opengles"):
			return desktopIssue, true
		case gameDiagCoreNeedsDesktopGL(lower):
			// The core was given a context and answered that it needs desktop
			// OpenGL (Dolphin's own "OGL ERROR: Need OpenGL version 3" after
			// RetroArch made an OpenGL ES one): a build problem, not the driver
			// and not this game's.
			return desktopIssue, true
		case strings.Contains(lower, "cannot use hw context") ||
			strings.Contains(lower, "verification of hw context failed") || strings.Contains(lower, "verify hw context failed"):
			// The refusal names the context asked for, on its own line or the
			// one before it. Anything else — Vulkan, a newer OpenGL ES — is not
			// a core built for desktop OpenGL, and a core like ARMSX2 that falls
			// back to its Null GS has its own finding (ps2_video.go).
			if gameDiagHWContextRequested(lines, i) == "desktop" {
				return desktopIssue, true
			}
			// Not this refusal: another attempt earlier in the log may still
			// be the desktop OpenGL one (Dolphin tries several APIs in order).
		case strings.Contains(lower, "libgl.so") && (strings.Contains(lower, "cannot open shared object") || strings.Contains(lower, "no such file")):
			return launchIssue{
				Level:  int(gameDiagSure),
				Title:  "This core build needs desktop OpenGL (libGL.so.1)",
				Detail: "This device has OpenGL ES only, so RetroArch could not open the core at all." + fix,
			}, true
		}
	}
	return launchIssue{}, false
}

// gameDiagCoreNeedsDesktopGL reports a log line where the core itself says the
// context RetroArch gave it is not the desktop OpenGL it was built for.
// Dolphin's GPU check prints it after RetroArch has already made an OpenGL ES
// context ("GPU: OGL ERROR: Need OpenGL version 3."), which is why it is the
// build that cannot run here and not RetroArch's video driver.
func gameDiagCoreNeedsDesktopGL(lower string) bool {
	for _, mark := range []string{
		"need opengl version", "needs opengl version",
		"requires opengl version", "requires opengl 3",
	} {
		if strings.Contains(lower, mark) {
			return true
		}
	}
	return false
}

// gameDiagIssuesNeedDesktopGL reports the desktop OpenGL finding among a
// report's issues: the build asks for a context this device's RetroArch cannot
// make.
func gameDiagIssuesNeedDesktopGL(issues []launchIssue) bool {
	for _, is := range issues {
		if strings.Contains(strings.ToLower(is.Title), "needs desktop opengl") {
			return true
		}
	}
	return false
}

// gameDiagHWContextRequested is the context a core asked RetroArch for at or
// just before its refusal at lines[i] ("desktop" or "other"); "" when the log
// does not say.
func gameDiagHWContextRequested(lines []string, i int) string {
	for j := i; j >= 0 && j > i-4; j-- {
		if isRequest, desktop := gameDiagHWContextRequest(strings.ToLower(lines[j])); isRequest {
			if desktop {
				return "desktop"
			}
			return "other"
		}
	}
	return ""
}

// gameDiagHWContextRequest reads a line that says which HW context a core asked
// RetroArch for ("Requesting OpenGL context, but RetroArch is compiled against
// OpenGLES", "Requesting Vulkan context", "Requesting OpenGLES3.2 context, but
// …"): isRequest, and desktop for a desktop OpenGL one (not OpenGL ES).
func gameDiagHWContextRequest(lower string) (isRequest, desktop bool) {
	i := strings.Index(lower, "requesting ")
	if i < 0 || !strings.Contains(lower[i:], "context") {
		return false, false
	}
	rest := strings.TrimLeft(lower[i+len("requesting "):], " ")
	for _, kind := range []string{"opengl es", "opengles", "opengl"} {
		if strings.HasPrefix(rest, kind) {
			return true, kind == "opengl"
		}
	}
	return false, false
}

func gameDiagCoreLoadIssue(core, path, problem string) launchIssue {
	// A storage read error is the card, not the core build. No replacement is
	// promised: a failing card cannot be repaired by putting another file in
	// the core's place (JH-PBPVMC: mgba read with input/output error while the
	// card also failed its swap write and many cores were unreadable).
	if coreProblemCardRead(problem) {
		return launchIssue{
			Level: int(gameDiagSure),
			Title: "The SD card could not read the " + coreConfigDisplayName(core) + " core",
			Where: path,
			Detail: problem + ". RetroArch stops as soon as it opens the core — every game this core plays, not only this one. " +
				"Check the SD card on a computer (repair its filesystem, or copy its files to another card), then start the game again.",
		}
	}
	// A core file that is not the whole program is certain, and it is not a
	// build made for another device: it is a copy that stopped halfway
	// (JH-YV9AEC, swanstation). The title keeps its "cannot load on this
	// device" wording, which is what corefix.go's after-game repair looks
	// for: JukaHub fetches a build for this device as soon as the game is
	// started again.
	if strings.Contains(problem, "its file is damaged") {
		return launchIssue{
			Level: int(gameDiagSure),
			Title: "The " + coreConfigDisplayName(core) + " core cannot load on this device",
			Where: path,
			Detail: problem + ". The file on the card is not the whole program, so RetroArch stops as soon as it opens it — " +
				"every game this core plays, not only this one. Starting the game again lets JukaHub put a build for this device in " +
				"its place; the Emulators page installs one too (L1 to update, or Get more cores).",
		}
	}
	// A file that is not a program this device can run at all — the Windows
	// build of a core saved under a .so name (JH-H5Q37R: pcsx2_libretro.so),
	// an empty copy — is as certain as a damaged one: nothing here can open it,
	// so every game the core plays stops the moment it loads, not only this
	// one. The title keeps the wording corefix.go's after-game repair looks
	// for: starting the game again fetches a build for this device.
	if strings.Contains(problem, "not a program this device can run") {
		return launchIssue{
			Level: int(gameDiagSure),
			Title: "The " + coreConfigDisplayName(core) + " core cannot load on this device",
			Where: path,
			Detail: problem + ". RetroArch stops as soon as it opens the core — " +
				"every game this core plays, not only this one. Starting the game again lets JukaHub put a build for this device in " +
				"its place; the Emulators page installs one too (L1 to update, or Get more cores).",
		}
	}
	return launchIssue{
		Level:  int(gameDiagLikely),
		Title:  "The " + coreConfigDisplayName(core) + " core cannot load on this device",
		Where:  path,
		Detail: problem + ". Replace it with a build for this device (64-bit ARM on the Smart Pro).",
	}
}

// gameDiagReadHead reads the start of a small text file.
func gameDiagReadHead(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, gameDiagListFileMax))
}

// ── The game file ────────────────────────────────────────────────────────

// gameDiagSystemExtTable lists the file types each system's cores read
// (besides .zip and .7z). A system missing here gets no
// file-type check.
var gameDiagSystemExtTable = []struct {
	keys []string
	exts []string
}{
	{[]string{"nes", "fc", "famicom"}, []string{".nes", ".fds", ".unf", ".unif"}},
	{[]string{"snes", "sfc", "super nintendo"}, []string{".smc", ".sfc", ".swc", ".fig", ".bs", ".st"}},
	{[]string{"game boy", "gb"}, []string{".gb", ".gbc", ".sgb", ".dmg"}},
	{[]string{"game boy color", "gbc"}, []string{".gbc", ".gb", ".sgb"}},
	{[]string{"game boy advance", "gba"}, []string{".gba", ".agb", ".bin", ".mb"}},
	{[]string{"mega drive", "md", "megadrive", "genesis"}, []string{".md", ".gen", ".smd", ".bin", ".68k", ".sgd", ".mdx"}},
	{[]string{"master system", "ms", "sms"}, []string{".sms", ".bin", ".sg"}},
	{[]string{"game gear", "gg"}, []string{".gg", ".sms", ".bin"}},
	{[]string{"32x", "sega 32x"}, []string{".32x", ".bin", ".md"}},
	{[]string{"atari 2600", "a2600", "atari2600"}, []string{".a26", ".bin"}},
	{[]string{"atari 7800", "a7800", "atari7800"}, []string{".a78", ".bin"}},
	{[]string{"atari lynx", "lynx"}, []string{".lnx", ".o", ".lyx"}},
	{[]string{"wonderswan", "ws"}, []string{".ws", ".wsc", ".pc2"}},
	{[]string{"wonderswan color", "wsc"}, []string{".wsc", ".ws", ".pc2"}},
	// GameCube and Wii before the Neo Geo Pocket rows: Roms/NGC is a GameCube
	// folder (romsetup.go), and its .ngc is the Pocket's file type.
	{[]string{"gamecube", "gc", "nintendo - gamecube"}, []string{".iso", ".gcm", ".gcz", ".rvz", ".ciso", ".wia", ".tgc", ".dol", ".elf", ".m3u"}},
	{[]string{"wii", "nintendo - wii"}, []string{".iso", ".wbfs", ".rvz", ".wia", ".gcz", ".ciso", ".wad", ".dol", ".elf", ".m3u"}},
	{[]string{"neo geo pocket", "ngp"}, []string{".ngp", ".ngc", ".ngpc", ".npc"}},
	{[]string{"neo geo pocket color", "ngpc", "ngc"}, []string{".ngc", ".ngp", ".ngpc", ".npc"}},
	{[]string{"nintendo 64", "n64"}, []string{".n64", ".v64", ".z64", ".ndd", ".bin", ".u1"}},
	{[]string{"nintendo ds", "nds"}, []string{".nds", ".dsi", ".ids", ".srl"}},
	// The 3DS shelf (emu_azahar.go): the files Azahar opens, so a packed
	// game's image is recognised and a stray file in the folder is named.
	{[]string{"nintendo 3ds", "3ds", "n3ds"}, []string{".3ds", ".cci", ".cxi", ".app", ".3dsx", ".elf", ".axf", ".zcci", ".zcxi", ".z3dsx"}},
	{[]string{"pc engine", "pce", "tg16"}, []string{".pce", ".sgx", ".cue", ".chd", ".ccd", ".m3u", ".toc", ".iso"}},
	{[]string{"sega cd", "segacd", "mega cd", "megacd"}, []string{".cue", ".chd", ".iso", ".m3u", ".bin", ".img", ".ccd"}},
	{[]string{"playstation 2", "ps2", "sony - playstation 2"}, []string{".iso", ".chd", ".cso", ".zso", ".cue", ".bin", ".m3u", ".elf", ".gz", ".mdf", ".img"}},
	{[]string{"playstation", "ps", "ps1", "psx"}, []string{".cue", ".bin", ".img", ".chd", ".pbp", ".m3u", ".iso", ".ccd", ".mdf", ".toc", ".exe", ".cbn", ".ecm"}},
	{[]string{"dreamcast", "dc"}, []string{".gdi", ".cdi", ".chd", ".cue", ".m3u", ".iso", ".elf", ".lst"}},
	{[]string{"saturn", "ss"}, []string{".cue", ".chd", ".ccd", ".m3u", ".iso", ".mds", ".toc"}},
	{[]string{"playstation portable", "psp"}, []string{".iso", ".cso", ".pbp", ".chd", ".elf", ".prx"}},
	{[]string{"neo geo cd", "neogeocd"}, []string{".cue", ".chd"}},
}

// gameDiagSystemExts is the file types for a game's system; known is false
// for a system the table does not list.
func gameDiagSystemExts(system, romPath string) (exts []string, known bool) {
	keys := gameDiagSystemKeys(system, romPath)
	for _, row := range gameDiagSystemExtTable {
		for _, k := range row.keys {
			if keys[k] {
				return row.exts, true
			}
		}
	}
	return nil, false
}

// gameDiagIsArcade reports a system whose zips are ROM sets, not one game file.
func gameDiagIsArcade(system, romPath string) bool {
	for k := range gameDiagSystemKeys(system, romPath) {
		switch k {
		case "arcade", "mame", "fbneo", "fba", "fbalpha", "cps1", "cps2", "cps3", "neo geo", "neogeo",
			"naomi", "atomiswave", "mvs", "cps", "snk - neo geo":
			return true
		}
	}
	return false
}

// gameDiagROMIssues checks the game file itself.
func gameDiagROMIssues(system, romPath string) []launchIssue {
	base, dir := filepath.Base(romPath), filepath.Dir(romPath)
	info, err := os.Stat(romPath)
	switch {
	case err != nil && os.IsNotExist(err):
		return []launchIssue{{
			Level:  int(gameDiagSure),
			Title:  "The game file is gone",
			Files:  []string{base},
			Where:  dir,
			Detail: "It was moved, renamed or deleted after the library was scanned. Put it back, or rescan the library.",
		}}
	case err != nil:
		return []launchIssue{{
			Level:  int(gameDiagSure),
			Title:  "The game file cannot be read",
			Where:  romPath,
			Detail: err.Error() + ". The card may need a check on a computer.",
		}}
	case info.IsDir():
		return nil
	case info.Size() == 0:
		return []launchIssue{{
			Level:  int(gameDiagSure),
			Title:  "The game file is empty (0 bytes)",
			Where:  romPath,
			Detail: "The copy did not finish. Copy the game onto the card again.",
		}}
	}
	f, err := os.Open(romPath)
	if err != nil {
		return []launchIssue{{Level: int(gameDiagSure), Title: "The game file cannot be opened", Where: romPath, Detail: err.Error()}}
	}
	f.Close()
	ext := strings.ToLower(filepath.Ext(romPath))
	exts, known := gameDiagSystemExts(system, romPath)
	arcade := gameDiagIsArcade(system, romPath)
	var out []launchIssue
	switch ext {
	case ".zip":
		out = append(out, gameDiagZipIssues(romPath, exts, known && !arcade)...)
	case ".7z":
		if !gameDiagHasMagic(romPath, 0, []byte("7z\xbc\xaf\x27\x1c")) {
			out = append(out, gameDiagDamaged(romPath, "7-Zip archive"))
		}
	case ".chd":
		if !gameDiagHasMagic(romPath, 0, []byte("MComprHD")) {
			out = append(out, gameDiagDamaged(romPath, "CHD disc image"))
		}
	case ".pbp":
		if !gameDiagHasMagic(romPath, 0, []byte("\x00PBP")) {
			out = append(out, gameDiagDamaged(romPath, "PBP file"))
		}
	case ".cue", ".gdi":
		out = append(out, gameDiagSheetIssues(romPath)...)
	case ".ccd":
		img := strings.TrimSuffix(base, filepath.Ext(base)) + ".img"
		if found, ok := gameDiagFileIn(dir, img); !ok {
			out = append(out, gameDiagTracksIssue(romPath, []string{img}))
		} else if gameDiagFileIsEmpty(found) {
			out = append(out, gameDiagEmptyTracksIssue(romPath, []string{img}))
		}
	case ".m3u":
		out = append(out, gameDiagM3UIssues(romPath)...)
	}
	if azaharIsSystem(system) && pocketNativeRomEncrypted(romPath) {
		out = append(out, gameDiagEncrypted3DSIssue(romPath))
	}
	if known && !arcade && ext != "" && ext != ".zip" && ext != ".7z" && !gameDiagHasExt(exts, ext) {
		out = append(out, launchIssue{
			Level:  int(gameDiagMaybe),
			Title:  ext + " files may not load as " + system + " games",
			Where:  romPath,
			Detail: "This system's cores usually read " + strings.Join(exts, " ") + ". The file may belong to another system's folder.",
		})
	}
	return out
}

// gameDiagEncrypted3DSIssue names a 3DS dump whose NCSD header still says
// encrypted, so Azahar refuses it at once. The file's name ("Decrypted") is
// only a hint: the header decides.
func gameDiagEncrypted3DSIssue(romPath string) launchIssue {
	return launchIssue{
		Level: int(gameDiagSure),
		Title: "The 3DS ROM is still encrypted",
		Files: []string{filepath.Base(romPath)},
		Where: filepath.Dir(romPath),
		Detail: "Its NCSD header marks the dump as encrypted, so Azahar refuses it at once. " +
			"A file name that says \"Decrypted\" does not change the header: decrypt the dump, " +
			"or use a dump whose header is really decrypted. " + pocketNativeAppName +
			" can build an encrypted dump when aes_keys.txt is beside it.",
	}
}

func gameDiagHasExt(exts []string, ext string) bool {
	for _, e := range exts {
		if e == ext {
			return true
		}
	}
	return false
}

// gameDiagHasMagic reports whether the file has magic at offset.
func gameDiagHasMagic(path string, offset int64, magic []byte) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, len(magic))
	if _, err := f.ReadAt(buf, offset); err != nil {
		return false
	}
	return bytes.Equal(buf, magic)
}

func gameDiagDamaged(path, kind string) launchIssue {
	return launchIssue{
		Level:  int(gameDiagSure),
		Title:  "The game file is damaged",
		Where:  path,
		Detail: "It does not start like a " + kind + " does. The download or copy was cut short: copy it again.",
	}
}

// gameDiagZipIssues checks a zip opens and, for a cartridge system, holds a
// game file of a type the system reads.
func gameDiagZipIssues(path string, exts []string, checkContent bool) []launchIssue {
	r, err := zip.OpenReader(path)
	if err != nil {
		return []launchIssue{gameDiagDamaged(path, "zip archive")}
	}
	defer r.Close()
	var names []string
	ok := false
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		names = append(names, f.Name)
		if gameDiagHasExt(exts, strings.ToLower(filepath.Ext(f.Name))) {
			ok = true
		}
	}
	if len(names) == 0 {
		return []launchIssue{{
			Level:  int(gameDiagSure),
			Title:  "The zip is empty",
			Where:  path,
			Detail: "There is no game inside it. Copy the game again.",
		}}
	}
	if !checkContent || ok {
		return nil
	}
	shown := names
	if len(shown) > 5 {
		shown = append(append([]string(nil), shown[:5]...), "and "+strconv.Itoa(len(names)-5)+" more")
	}
	return []launchIssue{{
		Level:  int(gameDiagLikely),
		Title:  "The zip holds no game this system reads",
		Where:  path,
		Detail: "Inside: " + strings.Join(shown, ", ") + ". Expected a " + strings.Join(exts, " ") + " file. Unzip it on a computer and copy the game file itself, or put it in the right system's folder.",
	}}
}

// gameDiagTracksIssue reports files a disc's index lists but the folder lacks,
// with the full path each one is expected at: a .cue that says
// "Shin Megami Tensei (English v1.1).bin" finds nothing if the copy left the
// image out or named it differently, and the core then quits without a word.
func gameDiagTracksIssue(path string, missing []string) launchIssue {
	dir := filepath.Dir(path)
	var expected []string
	for i, name := range missing {
		if i == 3 {
			expected = append(expected, "and "+strconv.Itoa(len(missing)-i)+" more")
			break
		}
		expected = append(expected, filepath.Join(dir, filepath.FromSlash(name)))
	}
	return launchIssue{
		Level: int(gameDiagSure),
		Title: "Files the " + strings.ToLower(filepath.Ext(path)) + " lists are missing",
		Files: missing,
		Where: filepath.Dir(path),
		Detail: filepath.Base(path) + " only describes the disc; the files it names must sit beside it with exactly these names. " +
			"Expected: " + strings.Join(expected, ", ") + ". Renaming a .bin without editing the .cue breaks it.",
	}
}

// gameDiagSheetNoFilesIssue is a disc sheet that names no disc image at all:
// no FILE line in a .cue, no track line in a .gdi. No core can find a disc in
// it, so every launch of it ends the same way.
func gameDiagSheetNoFilesIssue(path string) launchIssue {
	ext := strings.ToLower(filepath.Ext(path))
	want := `FILE "<name>.bin" BINARY`
	if ext == ".gdi" {
		want = "a track line (track, LBA, type, sector size, file name)"
	}
	return launchIssue{
		Level:  int(gameDiagSure),
		Title:  "The " + ext + " names no disc image",
		Files:  []string{filepath.Base(path)},
		Where:  path,
		Detail: filepath.Base(path) + " holds no " + want + " line, so there is no disc image for a core to read and this launch cannot start. Copy the game onto the card again, or write a sheet that names the image.",
	}
}

// gameDiagEmptyTracksIssue reports files a disc's index lists that are there but
// hold nothing: a copy that stopped partway, which a core then fails to read.
func gameDiagEmptyTracksIssue(path string, empty []string) launchIssue {
	return launchIssue{
		Level: int(gameDiagSure),
		Title: "Files the " + strings.ToLower(filepath.Ext(path)) + " lists are empty (0 bytes)",
		Files: empty,
		Where: filepath.Dir(path),
		Detail: filepath.Base(path) + " names these files, and they hold nothing: the copy onto the card stopped before the data " +
			"was written, and no core can read a disc from them. Copy the game onto the card again.",
	}
}

// gameDiagFileIsEmpty reports an existing regular file of 0 bytes.
func gameDiagFileIsEmpty(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() == 0
}

var (
	gameDiagCueFileRe = lazyRegexp(`(?i)^\s*FILE\s+(?:"([^"]+)"|(\S+))`)
	gameDiagGdiLineRe = lazyRegexp(`^\s*\d+\s+\d+\s+\d+\s+\d+\s+(?:"([^"]+)"|(\S+))`)
)

// gameDiagListedProblems reads an index file and returns the files it names
// that are not in its folder, the ones that are there but empty, and how many
// it named at all (0: no disc image is named, which no core can read).
func gameDiagListedProblems(path string, re *regexp.Regexp) (missing, empty []string, named int) {
	data, err := gameDiagReadHead(path)
	if err != nil {
		return nil, nil, -1 // unreadable is not a sheet with nothing in it
	}
	dir := filepath.Dir(path)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		m := re.FindStringSubmatch(scanner.Text())
		if m == nil {
			continue
		}
		name := m[1]
		if name == "" {
			name = m[2]
		}
		name = filepath.FromSlash(strings.ReplaceAll(name, `\`, "/"))
		named++
		found, ok := gameDiagFileIn(filepath.Join(dir, filepath.Dir(name)), filepath.Base(name))
		if !ok {
			missing = append(missing, name)
			continue
		}
		if gameDiagFileIsEmpty(found) {
			empty = append(empty, name)
		}
	}
	return missing, empty, named
}

// gameDiagSheetIssues checks a disc sheet (.cue, .gdi): the tracks it names
// that are not there, and the ones that are there but empty.
func gameDiagSheetIssues(path string) []launchIssue {
	re := gameDiagCueFileRe
	if strings.EqualFold(filepath.Ext(path), ".gdi") {
		re = gameDiagGdiLineRe
	}
	missing, empty, named := gameDiagListedProblems(path, re.Regexp())
	var out []launchIssue
	if len(missing) > 0 {
		out = append(out, gameDiagTracksIssue(path, missing))
	}
	if len(empty) > 0 {
		out = append(out, gameDiagEmptyTracksIssue(path, empty))
	}
	if named == 0 && len(missing) == 0 && len(empty) == 0 {
		out = append(out, gameDiagSheetNoFilesIssue(path))
	}
	return out
}

// gameDiagM3UIssues checks every disc a playlist names, and each disc's own
// track list.
func gameDiagM3UIssues(path string) []launchIssue {
	data, err := gameDiagReadHead(path)
	if err != nil {
		return nil
	}
	dir := filepath.Dir(path)
	var missing []string
	var out []launchIssue
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// "disc.cue|Label" is the M3U label syntax some cores read.
		if i := strings.IndexByte(line, '|'); i >= 0 {
			line = line[:i]
		}
		name := filepath.FromSlash(strings.ReplaceAll(line, `\`, "/"))
		full := name
		if !filepath.IsAbs(full) {
			full = filepath.Join(dir, name)
		}
		found, ok := gameDiagFileIn(filepath.Dir(full), filepath.Base(full))
		if !ok {
			missing = append(missing, name)
			continue
		}
		switch strings.ToLower(filepath.Ext(found)) {
		case ".cue", ".gdi":
			out = append(out, gameDiagSheetIssues(found)...)
		}
	}
	if len(missing) > 0 {
		out = append([]launchIssue{{
			Level:  int(gameDiagSure),
			Title:  "Discs the playlist lists are missing",
			Files:  missing,
			Where:  dir,
			Detail: filepath.Base(path) + " names these discs; each must be in this folder under exactly this name.",
		}}, out...)
	}
	return out
}

// ── Logs ─────────────────────────────────────────────────────────────────

// gameDiagReadTail reads the end of a log, as lines. A log older than since
// (when set) is from an earlier run and is ignored.
func gameDiagReadTail(path string, since time.Time) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return nil
	}
	if !since.IsZero() && info.ModTime().Before(since.Add(-2*time.Second)) {
		return nil
	}
	start := info.Size() - gameDiagLogTail
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, gameDiagLogTail))
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n")
	if start > 0 && len(lines) > 0 {
		lines = lines[1:] // a cut first line
	}
	return lines
}

// gameDiagLauncherOwnLogs finds the log files a library game's launch script
// keeps in its own folder (the port reader is gameDiagPortOwnLogs): a script
// that throws its output away still writes its own account beside itself
// ("wii-placeholder.log" beside launch.sh, JH-X82E5R). At most four, newest
// first. since is the launch's start: a file last written earlier belongs to
// an older run, not this one. A zero since reads any age (the manual check).
func gameDiagLauncherOwnLogs(dir string, since time.Time) []string {
	if dir == "" {
		return nil
	}
	type launcherLogFile struct {
		path string
		mod  time.Time
	}
	var found []launcherLogFile
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		name := strings.ToLower(e.Name())
		if e.IsDir() || !strings.HasSuffix(name, ".log") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if !since.IsZero() && info.ModTime().Before(since.Add(-2*time.Second)) {
			continue
		}
		found = append(found, launcherLogFile{filepath.Join(dir, e.Name()), info.ModTime()})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].mod.After(found[j].mod) })
	out := make([]string, 0, min(len(found), 4))
	for _, f := range found {
		if len(out) == 4 {
			break
		}
		out = append(out, f.path)
	}
	return out
}

// gameDiagExcerptMarkers pick the log lines worth showing.
var gameDiagExcerptMarkers = []string{
	"error", "fail", "missing", "not found", "required", "could not", "couldn't", "cannot", "can't",
	"unable", "bios", "firmware", "no such file", "segmentation", "abort",
}

// gameDiagExcerptNoise are error lines RetroArch logs on every start of a
// working game, so the card leaves them out: TrimUI's stock retroarch.cfg asks
// for an "sdl" input driver its ra64.trimui does not have, and RetroArch then
// goes on with the first input driver it does have.
var gameDiagExcerptNoise = []string{
	"couldn't find any input driver named",
}

// gameDiagFailMarkers are lines that mean loading failed outright.
var gameDiagFailMarkers = []string{
	"failed to load content", "failed to open libretro core", "failed to load core", "could not load content",
	"unable to load content", "some files are missing", "is required", "failed to load game",
	"bios missing", "missing bios", "segmentation fault", "failed to load rom",
}

var (
	gameDiagFBNeoNamedRe = lazyRegexp(`(?i)with name (\S+) and CRC 0x([0-9a-f]+) is required`)
	gameDiagFBNeoIndexRe = lazyRegexp(`(?i)ROM at index (\d+) with CRC 0x([0-9a-f]+) is required`)
	gameDiagFBNeoSearch  = lazyRegexp(`(?i)index (\d+) with CRC 0x([0-9a-f]+) and name (\S+)`)
	gameDiagMAMEMissRe   = lazyRegexp(`(\S+)\s+NOT FOUND(?:\s*\(tried in ([^)]*)\))?`)
	gameDiagFirmwareRe   = lazyRegexp(`(?i)[A-Za-z0-9_\-+.]+\.(?:bin|rom|zip|img|pce|bios|dat|zim)\b`)
	gameDiagPathTokenRe  = lazyRegexp(`[^\s'"\[\]()<>,;]+\.[A-Za-z0-9]{1,5}\b`)
)

// gameDiagHasAny reports whether lower contains one of the markers.
func gameDiagHasAny(lower string, markers []string) bool {
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

// gameDiagExcerpt keeps the last relevant lines, trimmed for the card.
func gameDiagExcerpt(lines []string) ([]string, bool) {
	var out []string
	failed := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if gameDiagHasAny(lower, gameDiagFailMarkers) || strings.Contains(line, "NOT FOUND") {
			failed = true
		}
		if !gameDiagHasAny(lower, gameDiagExcerptMarkers) || gameDiagHasAny(lower, gameDiagExcerptNoise) {
			continue
		}
		if r := []rune(line); len(r) > 220 {
			line = string(r[:220]) + "…"
		}
		out = append(out, line)
	}
	if len(out) > gameDiagExcerptMax {
		out = out[len(out)-gameDiagExcerptMax:]
	}
	return out, failed
}

// gameDiagResourcesProbe reports a log line about a core's own resources
// folder under pcsx2/resources (patches.zip, fonts, GameIndex.yaml), whose
// path can contain "BIOS" as RetroArch's system-folder name.
func gameDiagResourcesProbe(lower string) bool {
	l := strings.ReplaceAll(lower, `\`, "/")
	return strings.Contains(l, "pcsx2/resources/")
}

// gameDiagListFiles caps a file list for the card.
func gameDiagListFiles(names []string, max int) []string {
	if len(names) <= max {
		return names
	}
	return append(append([]string(nil), names[:max]...), "and "+strconv.Itoa(len(names)-max)+" more")
}

// gameDiagArchiveMemberRe finds the archive and the member RetroArch names when
// a core wants the game uncompressed and it could not be extracted: the log
// writes them as one quoted path, "…/[日]… .zip#J ħ… .sfc".
var gameDiagArchiveMemberRe = lazyRegexp(`"([^"]+\.(?:zip|7z|rar|zipx))#([^"]*)"`)

// gameDiagLogFindings reads RetroArch's log: an arcade core's missing ROM
// files and parent/BIOS sets, firmware a core reports missing, a core
// RetroArch could not open, and a game it could not unpack from its archive.
func gameDiagLogFindings(lines []string, romPath, sysDir string) (issues []launchIssue, excerpt []string, failed bool) {
	excerpt, failed = gameDiagExcerpt(lines)
	romDir := filepath.Dir(romPath)
	romStem := strings.ToLower(strings.TrimSuffix(filepath.Base(romPath), filepath.Ext(romPath)))
	searched := map[string]string{} // CRC → file name, from FBNeo's search lines
	var chips, sets, firmware []string
	seen := map[string]bool{}
	addTo := func(list *[]string, name string) {
		key := strings.ToLower(name)
		if name == "" || seen[key] {
			return
		}
		seen[key] = true
		*list = append(*list, name)
	}
	coreProblem := ""
	var unpack, unpackArchive, unpackMember string
	encrypted3DS := false
	for _, line := range lines {
		if m := gameDiagFBNeoSearch.FindStringSubmatch(line); m != nil {
			searched[strings.ToLower(m[2])] = m[3]
		}
	}
	for _, line := range lines {
		lower := strings.ToLower(line)
		switch {
		case gameDiagFBNeoNamedRe.MatchString(line):
			addTo(&chips, gameDiagFBNeoNamedRe.FindStringSubmatch(line)[1])
		case gameDiagFBNeoIndexRe.MatchString(line):
			m := gameDiagFBNeoIndexRe.FindStringSubmatch(line)
			idx, _ := strconv.Atoi(m[1])
			name := searched[strings.ToLower(m[2])]
			switch {
			case idx >= 128 && name != "":
				// FBNeo numbers BIOS and parent-set files from 128.
				addTo(&chips, name+" (from a BIOS or parent set)")
			case idx >= 128:
				addTo(&chips, "a BIOS or parent-set file with CRC 0x"+m[2])
			case name != "":
				addTo(&chips, name)
			default:
				addTo(&chips, "a file with CRC 0x"+m[2])
			}
		case strings.Contains(line, "NOT FOUND"):
			m := gameDiagMAMEMissRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			addTo(&chips, strings.Trim(m[1], `"':`))
			for _, set := range strings.Fields(m[2]) {
				if strings.ToLower(set) != romStem {
					addTo(&sets, set+".zip")
				}
			}
		case strings.Contains(lower, "neogeo bios missing") || strings.Contains(lower, "neo geo bios missing"):
			addTo(&sets, "neogeo.zip")
		case strings.Contains(lower, "failed to open libretro core") || strings.Contains(lower, "failed to load core"):
			// Not any "dlopen" line: a graphics or audio back end probing an
			// optional library logs one in a game that runs.
			if coreProblem == "" {
				coreProblem = strings.TrimSpace(line)
			}
		case strings.Contains(lower, "[error]") && gameDiagArchiveMemberRe.MatchString(line):
			// A core that wants the game uncompressed and a zip RetroArch
			// could not unpack: nothing the core's build can be blamed for
			// (JH-2NGU95: bsnes, rolled back over this).
			if unpack == "" {
				unpack = line
				if m := gameDiagArchiveMemberRe.FindStringSubmatch(line); m != nil {
					unpackArchive, unpackMember = m[1], m[2]
				}
			}
		case strings.Contains(lower, "encrypted and must be decrypted"):
			encrypted3DS = true
		case (strings.Contains(lower, "bios") || strings.Contains(lower, "firmware")) &&
			gameDiagHasAny(lower, []string{"missing", "not found", "required", "fail", "could not", "cannot", "unable", "error"}):
			// ARMSX2's resources folder lives under RetroArch's system/BIOS
			// folder (pcsx2/resources), so a failed probe for patches.zip or
			// a font matches "bios" only through the path: it is the core's
			// own optional resources, not BIOS firmware to copy into BIOS
			// (JH-MGJR8F named patches.zip as missing firmware).
			if gameDiagResourcesProbe(lower) {
				continue
			}
			for _, tok := range gameDiagFirmwareRe.FindAllString(line, -1) {
				base := filepath.Base(strings.ReplaceAll(tok, `\`, "/"))
				if strings.Contains(strings.ToLower(base), "_libretro") || strings.EqualFold(base, filepath.Base(romPath)) {
					continue
				}
				addTo(&firmware, base)
			}
		}
	}
	if len(chips) > 0 {
		issues = append(issues, launchIssue{
			Level: int(gameDiagSure),
			Title: "The arcade ROM set is incomplete",
			Files: gameDiagListFiles(chips, 12),
			Where: romPath,
			Detail: "These files belong inside the game's zip. The usual cause is a set made for another MAME/FBNeo version: " +
				"use a set that matches the core (FBNeo wants a current FBNeo set; MAME 2003-Plus a 0.78-based one).",
		})
	}
	if len(sets) > 0 {
		detail := "The game also loads files from these sets. Copy each zip as it is, beside the game."
		for _, s := range sets {
			if strings.EqualFold(s, "neogeo.zip") {
				detail += " neogeo.zip may also go in the BIOS folder: " + sysDir
				break
			}
		}
		issues = append(issues, launchIssue{
			Level:  int(gameDiagSure),
			Title:  "A parent or BIOS set is missing",
			Files:  sets,
			Where:  romDir,
			Detail: detail,
		})
	}
	if len(firmware) > 0 {
		// Cores with a built-in BIOS log the missing file and boot anyway, so
		// without a line that says loading failed this is only a "maybe".
		level := gameDiagLikely
		if !failed {
			level = gameDiagMaybe
		}
		issues = append(issues, launchIssue{
			Level:  int(level),
			Title:  "The core reports missing firmware",
			Files:  gameDiagListFiles(firmware, 8),
			Where:  sysDir,
			Detail: "Named by the core in RetroArch's log. Copy the files into RetroArch's BIOS folder with exactly these names.",
		})
	}
	if unpack != "" {
		// A non-core finding, so a core build on probation is not put back
		// for it (gameDiagCoreOutcome reads it as another cause).
		files, where := []string{}, ""
		if unpackArchive != "" {
			files = append(files, filepath.Base(unpackArchive))
			where = filepath.Dir(unpackArchive)
		}
		detail := "The core needs the game uncompressed, and RetroArch could not extract it from this archive, so the core was given no game at all. "
		if !utf8.ValidString(unpackMember) {
			detail += "The game's name inside the archive is not UTF-8 (the zip was written by a Windows set to a Chinese or Japanese code page, and the card's tools cannot carry that name): "
		} else {
			detail += "The usual cause is a name inside the archive the extraction cannot write (a code page other than UTF-8): "
		}
		detail += "unzip it on a PC and copy the game file beside the archive, then start that file. The core build is not at fault."
		issues = append(issues, launchIssue{
			Level:  int(gameDiagSure),
			Title:  "The game cannot be unpacked from its zip",
			Files:  files,
			Where:  where,
			Detail: detail,
		})
	}
	if coreProblem != "" {
		issues = append(issues, launchIssue{
			Level:  int(gameDiagSure),
			Title:  "RetroArch could not open the core",
			Detail: coreProblem,
		})
	}
	if encrypted3DS {
		issues = append(issues, gameDiagEncrypted3DSIssue(romPath))
		failed = true
	}
	// A core built for desktop OpenGL, named first: it is the whole answer.
	if gpu, ok := gameDiagGPULogIssue(lines); ok {
		issues = append([]launchIssue{gpu}, issues...)
		failed = true
	}
	return issues, excerpt, failed
}

// ── PortMaster ports ─────────────────────────────────────────────────────

var gameDiagGameDirRe = lazyRegexp(`(?m)^\s*(?:export\s+)?(?i:gamedir)\s*=\s*["']?([^"'\s]+)`)

// gameDiagPortSelfDirRe finds the folder a port's script looks for beside
// itself: `for p in "$SELF_DIR/grimvalor" …`. Such a script builds GAMEDIR in
// a loop and has no literal GAMEDIR= assignment (Grimvalor, JH-6V9CXX).
var gameDiagPortSelfDirRe = lazyRegexp(`(?m)^\s*for\s+\w+\s+in\b[^\n]*["']?\$SELF_DIR/([A-Za-z0-9][A-Za-z0-9._-]*)`)

// gameDiagPortSelfDirFolder is that folder's name, or "".
func gameDiagPortSelfDirFolder(head []byte) string {
	m := gameDiagPortSelfDirRe.FindSubmatch(head)
	if m == nil {
		return ""
	}
	rel := strings.TrimSpace(string(m[1]))
	if rel == "" || rel == "." || rel == ".." || strings.ContainsAny(rel, "$\\") {
		return ""
	}
	return rel
}

// gameDiagPortSelfDir is the folder a loop-built GAMEDIR names beside the
// script (for p in "$SELF_DIR/grimvalor" …), or the relative name when no
// folder is there (the failed launch may have made an empty one).
func gameDiagPortSelfDir(script string, head []byte) (dir, rel string) {
	rel = gameDiagPortSelfDirFolder(head)
	if rel == "" {
		return "", ""
	}
	roots := append([]string{filepath.Dir(script)}, portRoots(portMasterSDRoot)...)
	for _, root := range roots {
		if found, ok := gameDiagFileIn(root, filepath.FromSlash(rel)); ok {
			if info, err := os.Stat(found); err == nil && info.IsDir() {
				return found, rel
			}
		}
	}
	return "", rel
}

// gameDiagPortDir is the folder a port's script keeps its files in
// (GAMEDIR="/$directory/ports/<name>"): the part after "ports/" is looked
// up under every ports folder PortMaster uses. rel is that part, for the
// card when the folder is missing.
func gameDiagPortDir(script string) (dir, rel string) {
	head, err := gameDiagReadHead(script)
	if err != nil {
		return "", ""
	}
	m := gameDiagGameDirRe.FindSubmatch(head)
	if m == nil {
		return gameDiagPortSelfDir(script, head)
	}
	value := filepath.ToSlash(string(m[1]))
	// A port that builds GAMEDIR from another variable names its folder only
	// once that is filled in: Half-Life sets PORTDIR="/$directory/ports/"
	// and GAMEDIR="${PORTDIR}/Half-Life" (JH-AGE2UH).
	if strings.Contains(value, "$") {
		value = gameDiagPortExpand(value, gameDiagPortVars(head))
	}
	lower := strings.ToLower(value)
	i := strings.LastIndex(lower, "/ports/")
	switch {
	case i >= 0:
		rel = value[i+len("/ports/"):]
	case strings.HasPrefix(lower, "ports/"):
		rel = value[len("ports/"):]
	case filepath.IsAbs(value) && !strings.Contains(value, "$"):
		if info, err := os.Stat(value); err == nil && info.IsDir() {
			return value, filepath.Base(value)
		}
		return "", filepath.Base(value)
	default:
		// Grimvalor sets GAMEDIR="" and then GAMEDIR="$p" in a loop over
		// "$SELF_DIR/grimvalor": no literal folder is left (JH-6V9CXX).
		return gameDiagPortSelfDir(script, head)
	}
	rel = strings.Trim(rel, "/")
	if rel == "" || strings.Contains(rel, "$") || strings.Contains(rel, "..") {
		return gameDiagPortSelfDir(script, head)
	}
	roots := append([]string{filepath.Dir(script)}, portRoots(portMasterSDRoot)...)
	for _, root := range roots {
		candidate := filepath.Join(root, filepath.FromSlash(rel))
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate, rel
		}
		// FAT ignores case; an ext4 card does not.
		if found, ok := gameDiagFileIn(root, filepath.FromSlash(rel)); ok {
			if info, err := os.Stat(found); err == nil && info.IsDir() {
				return found, rel
			}
		}
	}
	return "", rel
}

// gameDiagPortVarRe finds a variable reference in a script line;
// gameDiagPortVarNameRe is a variable's own name.
var (
	gameDiagPortVarRe     = lazyRegexp(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)
	gameDiagPortVarNameRe = lazyRegexp(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// gameDiagPortVars reads a port script's simple assignments (NAME="value",
// with no command substitution) so a value built from one of them — GAMEDIR
// from PORTDIR — can be read.
func gameDiagPortVars(head []byte) map[string]string {
	vars := map[string]string{}
	for _, raw := range strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		line = strings.TrimPrefix(line, "export ")
		name, val, ok := strings.Cut(line, "=")
		val = strings.TrimSpace(val)
		if !ok || !gameDiagPortVarNameRe.MatchString(name) {
			continue
		}
		if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
			val = val[1 : len(val)-1]
		} else if strings.ContainsAny(val, "\"' \t;") {
			continue
		}
		if strings.Contains(val, "$(") || strings.ContainsRune(val, '`') {
			continue // a command's output, not a path
		}
		vars[name] = val
	}
	return vars
}

// gameDiagPortExpand fills in the variables of vars, a few levels deep.
func gameDiagPortExpand(value string, vars map[string]string) string {
	for i := 0; i < 5 && strings.Contains(value, "$"); i++ {
		next := gameDiagPortVarRe.ReplaceAllStringFunc(value, func(ref string) string {
			name := strings.Trim(ref[1:], "{}")
			if v, ok := vars[name]; ok {
				return v
			}
			return ref
		})
		if next == value {
			return value
		}
		value = next
	}
	return value
}

// gameDiagDirHasGameFiles reports whether dir holds a file other than notes
// (README, *.txt, *.md, .gitkeep), two levels deep.
func gameDiagDirHasGameFiles(dir string, depth int) bool {
	items, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, it := range items {
		name := strings.ToLower(it.Name())
		if it.IsDir() {
			if depth > 0 && gameDiagDirHasGameFiles(filepath.Join(dir, it.Name()), depth-1) {
				return true
			}
			continue
		}
		if strings.HasPrefix(name, "readme") || strings.HasPrefix(name, ".") ||
			strings.HasSuffix(name, ".txt") || strings.HasSuffix(name, ".md") {
			continue
		}
		return true
	}
	return false
}

// diagnosePort checks a PortMaster port that quit at once: its folder, the
// game data folder many ports need filled with the original game's files,
// and what it printed — JukaHub's log of the launch and the port's log.txt,
// sorted into causes by gameDiagPortLogFindings (gamediag_port.go).
func diagnosePort(name, script string, started time.Time) (gameDiagReport, bool) {
	report := gameDiagReport{Title: name + " didn't start"}
	// JukaHub's log has the launch notes and everything the script printed,
	// also before it sent its output to log.txt: a script that died under
	// BusyBox's sh or sourcing control.txt never wrote log.txt.
	jukaLog := portLogPath(name, script)
	notes, output := gameDiagPortJukaLog(jukaLog, started)
	// The full log the card names: JukaHub's when the script printed there,
	// else log.txt (below), else JukaHub's notes alone (finish).
	if len(output) > 0 {
		report.LogPath = jukaLog
	}
	// GreenOvercast also writes a log of its own, in the settings folder the
	// launch notes name (greenovercast_store.go).
	if goLog := goLogFromNotes(script, notes); goLog != "" {
		if lines := gameDiagReadTail(goLog, started); len(lines) > 0 {
			output = gameDiagPortMergeOutput(output, lines)
			if report.LogPath == "" {
				report.LogPath = goLog
			}
		}
	}
	finish := func(dir string) (gameDiagReport, bool) {
		if issue := gameDiagPortReadOnlyIssue(script, dir); issue != nil {
			report.Issues = append(report.Issues, *issue)
		}
		failed := gameDiagPortAddOutput(&report, notes, output, script, dir)
		if report.LogPath == "" && len(notes) > 0 {
			report.LogPath = jukaLog
		}
		// A port the firmware's launcher started with BusyBox's sh: the card
		// can start it again under JukaHub's bash ("Try it directly").
		if gameDiagPortOffersDirect(report.Issues, notes) {
			report.TryDirect = &gameDiagTryDirect{Name: name, Script: script}
		}
		return report, failed
	}
	dir, rel := gameDiagPortDir(script)
	// The folder is somewhere else than the script looks. A launch that bound
	// it there is diagnosed in the folder that holds the files; otherwise the
	// two folders are the finding (gameDiagPortAddOutput), and what that
	// folder lacks is beside the point.
	wanted, elsewhere, moved := gameDiagPortFolderElsewhere(script)
	if moved && gameDiagPortBound(output) {
		dir, moved = elsewhere, false
	}
	if moved {
		logWarn("portmaster", "%s looks for %s; its folder is %s", filepath.Base(script), wanted, elsewhere)
		return finish(elsewhere)
	}
	if dir == "" {
		if rel != "" {
			report.Issues = append(report.Issues, launchIssue{
				Level:  int(gameDiagSure),
				Title:  "The port's folder is missing",
				Files:  []string{rel},
				Where:  filepath.Dir(script),
				Detail: filepath.Base(script) + " runs the port from this folder. Reinstall the port from PortMaster.",
			})
		}
		return finish("")
	}
	// A port that checks its own game data and stops when it is not there
	// (gameDiagPortNeededFile): the message it prints for that goes to the
	// screen, not to any log, so the file it wants is read from its script.
	// Half-Life is one (a Smart Pro report, JH-AGE2UH).
	need, needDir := gameDiagPortNeededFile(script, dir)
	if need != "" {
		report.Issues = append(report.Issues, launchIssue{
			Level:  int(gameDiagLikely),
			Title:  gameDiagPortDataTitle(name),
			Files:  []string{need},
			Where:  dir,
			Detail: gameDiagPortDataDetail(dir, need, needDir),
		})
	}
	for _, sub := range []string{"gamedata", "data", "assets", "game"} {
		if need != "" {
			break // the script already named the file it wants
		}
		data, ok := gameDiagFileIn(dir, sub)
		if !ok {
			continue
		}
		if info, err := os.Stat(data); err != nil || !info.IsDir() || gameDiagDirHasGameFiles(data, 2) {
			continue
		}
		report.Issues = append(report.Issues, launchIssue{
			Level:  int(gameDiagLikely),
			Title:  gameDiagPortDataTitle(name),
			Where:  data,
			Detail: gameDiagPortDataDetail(data, "", false),
		})
		break
	}
	if logPath, ok := gameDiagFileIn(dir, "log.txt"); ok {
		if lines := gameDiagReadTail(logPath, started); len(lines) > 0 {
			output = gameDiagPortMergeOutput(output, lines)
			if report.LogPath == "" {
				report.LogPath = logPath
			}
		}
	}
	// Some ports redirect their own output to a log of their own inside the
	// port's folder (OldBits Hub writes data/hub.log): JukaHub's capture of the
	// script's stdout/stderr is then empty and the real cause hides there.
	// Read every *.log under the port's data/ folder the same way.
	if dataDir := filepath.Join(dir, "data"); dirExists(dataDir) {
		if entries, err := os.ReadDir(dataDir); err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".log") {
					continue
				}
				logPath := filepath.Join(dataDir, e.Name())
				if lines := gameDiagReadTail(logPath, started); len(lines) > 0 {
					output = gameDiagPortMergeOutput(output, lines)
					if report.LogPath == "" {
						report.LogPath = logPath
					}
				}
			}
		}
	}
	// A port may redirect its own output to a log it names: Grimvalor writes
	// .grimvalor-running.log and archives a failed run as logs/last-error.log.
	// JukaHub's capture of the script's stdout/stderr is then empty, and the
	// real cause is only in that file (JH-6V9CXX).
	for _, logPath := range gameDiagPortOwnLogs(dir) {
		if logPath == jukaLog {
			continue
		}
		if lines := gameDiagReadTail(logPath, started); len(lines) > 0 {
			output = gameDiagPortMergeOutput(output, lines)
			if report.LogPath == "" {
				report.LogPath = logPath
			}
		}
	}
	// The port's own log names a file it needs and its folder does not have
	// ("ERROR: ua_host64 is missing"): a certain cause, not a silent end.
	if missing := gameDiagPortLogMissingFile(script, dir, output); missing != "" {
		report.Issues = append(report.Issues, gameDiagPortMissingFileIssue(missing, dir, script))
	}
	return finish(dir)
}

// gameDiagPortOwnLogs lists a port's own logs, newest first: *.log in its
// folder (a script may redirect its output to .<name>-running.log) and in its
// logs/ folder (the same script archives a failed run as last-error.log).
// PortMaster's log.txt is read by name already; this finds the names a port
// chooses for itself. At most four are read.
func gameDiagPortOwnLogs(dir string) []string {
	if dir == "" {
		return nil
	}
	type portLogFile struct {
		path string
		mod  time.Time
	}
	var found []portLogFile
	seenDir := map[string]bool{}
	addDir := func(folder string) {
		folder = filepath.Clean(folder)
		key := strings.ToLower(folder)
		if seenDir[key] {
			return
		}
		seenDir[key] = true
		entries, err := os.ReadDir(folder)
		if err != nil {
			return
		}
		for _, e := range entries {
			name := strings.ToLower(e.Name())
			if e.IsDir() || !strings.HasSuffix(name, ".log") || name == "log.txt" {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			found = append(found, portLogFile{filepath.Join(folder, e.Name()), info.ModTime()})
		}
	}
	addDir(dir)
	addDir(filepath.Join(dir, "logs"))
	// OldBits Hub keeps its own log inside its program folder: the script runs
	// ./lbhub >> data/hub.log, so a Hub that fails before its menu opens has
	// its reason there and nowhere in JukaHub's capture of the script.
	addDir(filepath.Join(dir, "oldbits-hub", "data"))
	for _, hub := range oldBitsSplitProgramDirs(dir) {
		addDir(filepath.Join(hub, "data"))
	}
	sort.Slice(found, func(i, j int) bool { return found[i].mod.After(found[j].mod) })
	out := make([]string, 0, min(len(found), 4))
	for _, f := range found {
		if len(out) == 4 {
			break
		}
		out = append(out, f.path)
	}
	return out
}

// gameDiagPortMissingNameRe finds a file a port's log says is missing:
// "ERROR: ua_host64 is missing" or "ua_host64 not found".
var gameDiagPortMissingNameRe = lazyRegexp(`(?i)\b([A-Za-z0-9][A-Za-z0-9._-]*)\s+(?:(?:is|are)\s+)?(?:missing|not found)\b`)

// gameDiagPortScriptStopsOn reports whether the script tests name at the port
// root and stops when it is not there: `[ -f "$GAMEDIR/ua_host64" ] || … exit 1`
// or a `[ ! -f … ]` line that exits. A warning (an if without exit) does not
// count: the card only calls the file certain when the port itself stops.
func gameDiagPortScriptStopsOn(scriptText, name string) bool {
	q := regexp.QuoteMeta(name)
	re := regexp.MustCompile(`(?m)(?:!\s*-\s*[efrx]\s+["']?\$\{?GAMEDIR\}?/` + q + `["']?[^\n]*\bexit\b|-\s*[efrx]\s+["']?\$\{?GAMEDIR\}?/` + q + `["']?\s*\]\s*\|\|)`)
	return re.MatchString(scriptText)
}

// gameDiagPortLogMissingFile is a file the port's own log says is missing, its
// folder does not have, and the script tests at the root and stops on. The
// file mark (. _ or -) keeps a game's sentence ("the save is missing") out; a
// file under lib/ or a name in a warning is not a certain cause.
func gameDiagPortLogMissingFile(script, dir string, lines []string) string {
	if dir == "" || script == "" {
		return ""
	}
	head, err := gameDiagReadHead(script)
	if err != nil {
		return ""
	}
	scriptText := string(head)
	for _, raw := range lines {
		m := gameDiagPortMissingNameRe.FindStringSubmatch(raw)
		if m == nil {
			continue
		}
		name := m[1]
		if !strings.ContainsAny(name, "._-") || !gameDiagPortScriptStopsOn(scriptText, name) {
			continue
		}
		if found, ok := gameDiagFileIn(dir, name); ok {
			if info, err := os.Stat(found); err == nil && !info.IsDir() {
				continue
			}
		}
		return name
	}
	return ""
}

// gameDiagPortFileCopies lists the other folders of the same port on the card
// that hold name: the same folder beside the script and in the card's other
// ports folders, PortMaster's Data/ports among them. Empty when the file is
// nowhere JukaHub can see.
func gameDiagPortFileCopies(name, dir, script string) []string {
	var out []string
	for _, cand := range portDataDirCandidates(script) {
		if cand == "" || (dir != "" && strings.EqualFold(filepath.Clean(cand), filepath.Clean(dir))) {
			continue
		}
		found, ok := gameDiagFileIn(cand, name)
		if !ok {
			continue
		}
		if info, err := os.Stat(found); err == nil && !info.IsDir() {
			out = append(out, found)
		}
	}
	return out
}

// gameDiagPortMissingFileIssue is the finding for a file the port's own log
// names and its folder does not have. The card draws the file, the copy on the
// card when there is one (From) and the folder it goes in (Where) as their own
// lines, so the detail says only what to do, in short sentences: a paragraph
// that named both folders again was the longest text on the card.
func gameDiagPortMissingFileIssue(name, dir, script string) launchIssue {
	return launchIssue{
		Level:  int(gameDiagSure),
		Title:  "The port is missing a file it needs",
		Files:  []string{name},
		From:   gameDiagPortFileCopies(name, dir, script),
		Where:  dir,
		Detail: gameDiagPortMissingFileDetail(name, dir, script),
	}
}

// gameDiagPortMissingFileDetail says what to do about a file the port's own
// log names and its folder does not have. A copy elsewhere on the card is
// named first: copying it needs no Wi-Fi, and the port's script stops in the
// first folder its search finds — a copy left in Data/ports while Roms/Ports
// holds the empty folder is a usual reason (JH-N3AB2E was told only to
// reinstall, though the file was on the card). With no copy the port has to be
// installed again, which PortMaster downloads.
func gameDiagPortMissingFileDetail(name, dir, script string) string {
	if copies := gameDiagPortFileCopies(name, dir, script); len(copies) > 0 {
		return "Copy the file from the first folder into the second with Files, then start the port again. " +
			"A copy in another folder does not help, because the port's script stops only in its own folder."
	}
	return "Press Update on this port's row in the Ports panel to install the port again. PortMaster downloads it, " +
		"so Wi-Fi must be on. Or copy " + name + " in with Files, from a backup of the port."
}

// gameDiagPortDataTitle is the finding about game files that are not there
// yet, naming the port so the card says whose data is missing (Half-Life's
// game files are not there yet) instead of a bare "The game's own files".
func gameDiagPortDataTitle(name string) string {
	if name == "" {
		return "Game files are not there yet"
	}
	return name + "'s game files are not there yet"
}

// gameDiagIsPortDataTitle says a title is gameDiagPortDataTitle's, whatever
// port it names: the port's checks use it to keep one such finding only.
func gameDiagIsPortDataTitle(title string) bool {
	return strings.HasSuffix(title, "game files are not there yet")
}

// gameDiagPortDataDetail says what a port that runs the original game's data
// needs, and exactly where the files go: the folder named beside it, as the
// card shows it with the card in a PC (Data/ports/<port>, or the port's
// gamedata folder inside it). need is the file or folder the port's script
// itself stops without (gameDiagPortNeededFile), "" when the script checks
// nothing; needDir says it is a folder.
func gameDiagPortDataDetail(dir, need string, needDir bool) string {
	where := gameDiagPortCardPath(dir)
	onCard := where != "" && where != filepath.ToSlash(dir)
	detail := "PortMaster cannot ship the game's own data. Copy the game's files from a copy of the game you own"
	switch {
	case where != "" && onCard:
		detail += " into " + where + " on the card"
	case where != "":
		detail += " into " + where
	default:
		detail += " into this folder"
	}
	detail += ", keeping the folders as they are in that copy."
	if need != "" {
		need = filepath.ToSlash(need)
		detail += " The port's startup script stops until " + need + " is there."
		if folder, _, nested := strings.Cut(need, "/"); nested {
			what := "file"
			if needDir {
				what = "folder"
			}
			detail += " Copy the whole " + folder + " folder"
			if where != "" {
				detail += "; the " + what + " must be at " + strings.TrimSuffix(where, "/") + "/" + need
			}
			detail += ", not one folder deeper."
		} else if needDir {
			detail += " Copy all the game's files"
			if where != "" {
				dest := strings.TrimSuffix(where, "/")
				detail += " into " + dest + ", so that its " + need + " folder is at " + dest + "/" + need
			} else {
				detail += ", keeping its " + need + " folder"
			}
			detail += " (copy the folder itself, not only the files inside it)."
		} else {
			detail += " Copy the file there."
		}
	}
	if p, ok := gameDiagFileIn(dir, "README.md"); ok {
		detail += " Its README lists every file it needs: " + p + "."
	}
	detail += " Start the port again when the files are in place."
	return detail
}

// gameDiagPortInstructionsMax bounds the port's own note on the launch card;
// the manage screen always has the whole of it.
const gameDiagPortInstructionsMax = 2000

// gameDiagPortRetargetNote points a PortMaster note's generic ports folder at
// the folder this card shows: the catalogue writes roms/ports/<name> (some
// notes /roms/ports/<name>) for every firmware, which is another device's
// path. dir "" and a note that already names the card's folder are left as
// they are.
func gameDiagPortRetargetNote(inst, dir string) string {
	if inst == "" || dir == "" {
		return inst
	}
	where := gameDiagPortCardPath(dir)
	base := filepath.Base(dir)
	if where == "" || base == "" || base == "." || base == string(filepath.Separator) || gameDiagPortRetargetContains(inst, where) {
		return inst
	}
	const mark = "\x00"
	// Longer, more specific prefixes come first so a folder such as
	// romsData/ports/<name> is replaced whole instead of being split by the
	// shorter generic "/ports/<name>" pattern (which would leave a broken
	// path such as "romsDataData/ports/<name>"). A generic pattern is only
	// applied where it is not part of a longer path name: the character before
	// it must not be a path-name character, so "romsData/ports/<name>" is
	// never touched by the "/ports/<name>" rule.
	patterns := []string{
		"/romsData/ports/" + base,
		"romsData/ports/" + base,
		"/roms/ports/" + base,
		"roms/ports/" + base,
		"/roms2/ports/" + base,
		"roms2/ports/" + base,
		"/ports/" + base,
		"ports/" + base,
	}
	for _, p := range patterns {
		inst = gameDiagPortRetargetReplace(inst, p, mark)
	}
	return strings.ReplaceAll(inst, mark, where)
}

// gameDiagPortRetargetContains reports whether path already appears in inst as
// a standalone path token, so an already-retargeted note is not retargeted
// again. A boundary check keeps "Data/ports/gta3" from matching inside
// "romsData/ports/gta3".
func gameDiagPortRetargetContains(inst, path string) bool {
	if path == "" {
		return false
	}
	i := 0
	for {
		j := strings.Index(inst[i:], path)
		if j < 0 {
			return false
		}
		j += i
		// Left boundary: start or a non-path-name character before.
		leftBoundary := j == 0
		if !leftBoundary {
			prev := inst[j-1]
			if prev == ' ' || prev == '"' || prev == '\'' || prev == '(' || prev == ',' ||
				prev == '\n' || prev == '\t' || prev == ':' {
				leftBoundary = true
			}
		}
		// Right boundary: end or a non-path-name character after.
		rightIdx := j + len(path)
		rightBoundary := rightIdx >= len(inst)
		if !rightBoundary {
			c := inst[rightIdx]
			if c == ' ' || c == '"' || c == '\'' || c == ')' || c == ',' || c == '.' ||
				c == '\n' || c == '\t' || c == ':' {
				rightBoundary = true
			}
		}
		if leftBoundary && rightBoundary {
			return true
		}
		i = j + 1
	}
}

// gameDiagPortRetargetReplace replaces every occurrence of p in inst with
// repl, but only where p is not embedded in a longer path token: the byte
// before p must not be a letter, digit, underscore or hyphen. This keeps a
// generic "/ports/<name>" rule from corrupting "romsData/ports/<name>".
func gameDiagPortRetargetReplace(inst, p, repl string) string {
	if p == "" || !strings.Contains(inst, p) {
		return inst
	}
	var b strings.Builder
	i := 0
	for {
		j := strings.Index(inst[i:], p)
		if j < 0 {
			b.WriteString(inst[i:])
			break
		}
		j += i
		// Boundary check: do not replace inside a longer token.
		if j > 0 {
			prev := inst[j-1]
			if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') ||
				(prev >= '0' && prev <= '9') || prev == '_' || prev == '-' || prev == '/' {
				b.WriteString(inst[i : j+len(p)])
				i = j + len(p)
				continue
			}
		}
		b.WriteString(inst[i:j])
		b.WriteString(repl)
		i = j + len(p)
	}
	return b.String()
}

// gameDiagPortLaunchReport is the launch card's report for a port: the
// diagnosis plus the port's own note, which only a launch card shows.
func gameDiagPortLaunchReport(name, script string, started time.Time) (gameDiagReport, bool) {
	report, failed := diagnosePort(name, script, started)
	gameDiagPortAddInstructions(&report, script)
	return report, failed
}

// gameDiagPortAddInstructions puts the port's own port.json note on the
// launch card's game-data finding: GTA III's says all files of the classic
// 2001 release, not the Definitive Edition, which the generic advice cannot
// know (JH-WACRN2). The manage screen shows the same note as "What this port
// needs from you", so only a launch card calls this. Every paragraph stays —
// for some ports the placement step is the second one — and the note's
// generic ports path is pointed at this card's folder. A pathological note is
// capped. The restart step stays last.
func gameDiagPortAddInstructions(report *gameDiagReport, script string) {
	if report == nil || script == "" {
		return
	}
	inst := strings.TrimSpace(portMetaFor(script).Inst)
	if inst == "" {
		return
	}
	inst = strings.Join(strings.Fields(inst), " ")
	if dir, _ := gameDiagPortDir(script); dir != "" {
		inst = gameDiagPortRetargetNote(inst, dir)
	}
	if r := []rune(inst); len(r) > gameDiagPortInstructionsMax {
		inst = strings.TrimSpace(string(r[:gameDiagPortInstructionsMax])) + "…"
	}
	const restartPrefix = " Start the port again when "
	for i := range report.Issues {
		if !gameDiagIsPortDataTitle(report.Issues[i].Title) {
			continue
		}
		detail := report.Issues[i].Detail
		if strings.Contains(detail, inst) {
			return
		}
		note := " PortMaster's instructions for this port: " + inst
		// The finding may name the missing file in its restart sentence
		// ("... when Celeste.exe is there."), so keep the whole sentence last.
		if idx := strings.LastIndex(detail, restartPrefix); idx >= 0 && strings.HasSuffix(detail, ".") {
			detail = detail[:idx] + note + detail[idx:]
		} else {
			detail += note
		}
		report.Issues[i].Detail = detail
		return
	}
}

// gameDiagPortCardPath is a port folder as the card shows it: relative to the
// SD card, so the path on the handheld matches the card read in a PC's file
// manager (/mnt/SDCARD/Data/ports/Half-Life → Data/ports/Half-Life). A folder
// outside the card is left as it is.
func gameDiagPortCardPath(dir string) string {
	if dir == "" {
		return ""
	}
	if strings.TrimSpace(portMasterSDRoot) != "" {
		if rel, err := filepath.Rel(portMasterSDRoot, dir); err == nil && rel != "." &&
			rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(dir)
}

// gameDiagPortAddOutput adds what a port printed to its report: the causes
// its lines show, else the files they name as missing, and the log lines to
// read. failed: the port's own output names a cause — a line says loading
// failed, or a finding rests on one of its lines (the launch notes and the
// folder checks do not count). dir is the port's folder ("" when missing).
func gameDiagPortAddOutput(report *gameDiagReport, notes, output []string, script, dir string) bool {
	// What every launch on a card without TRIMUI_EX prints (ex_config, the
	// splash tool) is neither a cause, a missing file nor a line to read.
	if kept := gameDiagPortDropHarmless(output); len(kept) > 0 {
		output = kept
	}
	excerpt, failed := gameDiagExcerpt(output)
	found, evidence, fromOutput := gameDiagPortLogFindings(notes, output, script)
	failed = failed || fromOutput
	missingAssembly, dataMissing := gameDiagPortAssemblyFinding(report, output, script, dir)
	if dataMissing {
		failed = true
		evidence = append(evidence, missingAssembly)
		kept := found[:0]
		for _, is := range found {
			if is.Title != "Its graphics did not start" {
				kept = append(kept, is)
			}
		}
		found = kept
	}
	// The log's causes go first, so within a level they come before a data
	// folder that may only look empty.
	report.Issues = append(found, report.Issues...)
	strong := false
	for _, is := range report.Issues {
		if is.Level < int(gameDiagMaybe) {
			strong = true
			break
		}
	}
	if files := gameDiagPortMissingFiles(output); len(files) > 0 && !strong {
		report.Issues = append(report.Issues, launchIssue{
			Level:  int(gameDiagLikely),
			Title:  "The port is missing files",
			Files:  gameDiagListFiles(files, 8),
			Where:  dir,
			Detail: "Named in the port's log. If they are the game's own files, copy them into the folder above (a port with a gamedata folder wants them in it), keeping the game's folders; a missing .so library means this build does not suit the device.",
		})
	}
	// Last: a card never says JukaHub found nothing while the port's own log
	// holds an error (JH-AN6U7W: `export: illegal option -f`, which no cause
	// above knew). The line it printed is shown below.
	if len(report.Issues) == 0 {
		if line := gameDiagPortErrorLine(output); line != "" {
			report.Issues = append(report.Issues, launchIssue{
				Level:  int(gameDiagMaybe),
				Title:  "It stopped on an error it printed",
				Detail: "No cause JukaHub knows matched, and this line is the port's own report of what went wrong. Send the log below with a bug report; PortMaster's Discord (#port-help) can read it.",
			})
			evidence = append(evidence, line)
		}
	}
	// The surest first.
	sort.SliceStable(report.Issues, func(i, j int) bool { return report.Issues[i].Level < report.Issues[j].Level })
	report.LogLines = gameDiagPortExcerpt(evidence, excerpt, output)
	return failed
}

// gameDiagPortMissingFiles pulls file names out of "No such file", "cannot
// open" and "not found" lines.
func gameDiagPortMissingFiles(lines []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range lines {
		lower := strings.ToLower(line)
		if !gameDiagHasAny(lower, []string{"no such file", "cannot open", "can't open", "couldn't open", "could not open",
			"unable to open", "failed to open", "not found", "missing"}) {
			continue
		}
		for _, tok := range gameDiagPathTokenRe.FindAllString(line, -1) {
			base := filepath.Base(strings.ReplaceAll(tok, `\`, "/"))
			ext := strings.ToLower(filepath.Ext(base))
			if ext == ".sh" || ext == ".txt" || base == "" || seen[strings.ToLower(base)] {
				continue
			}
			if _, err := strconv.ParseFloat(base, 64); err == nil {
				continue // "1.0" is a version, not a file
			}
			seen[strings.ToLower(base)] = true
			out = append(out, base)
		}
	}
	return out
}
