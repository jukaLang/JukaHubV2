package main

// gamelaunch_firmware.go — a firmware launch script started the way MainUI
// starts it, and what the script says when it stops.
//
// The ROM argument. MainUI hands a system's launch script the game as the
// emulator folder joined to its config.json "rompath":
// /mnt/SDCARD/Emus/GBA/../../Roms/GBA/<file>. JukaHub handed it the clean
// path, /mnt/SDCARD/Roms/GBA/<file>. The stock scripts do not care, but
// CrossMix's RetroArch launchers (every libretro system since CrossMix 1.2.1)
// source System/usr/trimui/scripts/common_launcher.sh, which works out the
// emulator and ROM folders from those arguments, and a CrossMix tester saw
// every RetroArch game from JukaHub stop with RetroArch "not found" while PSP,
// whose PPSSPP script does not use the common launcher, played. A script in a
// <card>/Emus/<system> folder now gets a game under the same card's Roms
// folder in MainUI's form. It names the same file, so nothing that opens it
// can tell the difference; only a script that reads the path's text can.
//
// The script's own words. A library launch had no stdout or stderr, so a
// line like "launch.sh: line 9: /ra64.trimui: not found" went to /dev/null
// and the launch card could only say the game closed. A shell launcher's
// output now goes to gamediag/launcher.log (emptied each launch), and when a
// game closes within seconds the card names what the script could not find
// and shows its last lines when RetroArch wrote none (gamediag.go, exited).
//
// The interpreter. MainUI's queued command runs the launch script itself, so
// the kernel starts what its "#!" line names: a "#!/bin/bash" script runs
// under bash, and a launcher that is a program runs as that program. JukaHub
// read every one with sh, where a bash script's arrays and [[ ]] fail and a
// program is read as text. firmwareScriptCommand now starts the interpreter
// the line names when it is not sh and is on the device; a plain sh script,
// a script with no such line and an interpreter the device lacks keep sh.

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	// launcherLogName is the launch script's output, in gamediag/.
	launcherLogName = "launcher.log"
	// launcherLogCap bounds that file during a long session: a RetroArch
	// started with -v whose log could not be moved to a file writes its whole
	// session to stderr.
	launcherLogCap = 1 << 20
	// launcherLogCheckEvery is how often the size is checked.
	launcherLogCheckEvery = 30 * time.Second
	// launcherExcerptMax is how many of the script's lines the card shows.
	launcherExcerptMax = 8
)

// firmwareROMArg is the ROM path a launch script is given: MainUI's form,
// <card>/Emus/<system>/../../Roms/..., when launcher is a shell script in a
// <card>/Emus/<system> folder and romPath is under the same card's Roms
// folder; romPath unchanged otherwise (another card, a desktop emulator, a
// relative path). Slash paths only: the handheld's.
func firmwareROMArg(launcher, romPath string) string {
	l := filepath.ToSlash(strings.TrimSpace(launcher))
	r := filepath.ToSlash(strings.TrimSpace(romPath))
	if ext := strings.ToLower(path.Ext(l)); ext != ".sh" && ext != "" {
		return romPath
	}
	if !path.IsAbs(l) || !path.IsAbs(r) {
		return romPath
	}
	l, r = path.Clean(l), path.Clean(r)
	emuDir := path.Dir(l)
	emus := path.Dir(emuDir)
	if emus == emuDir || !strings.EqualFold(path.Base(emus), "Emus") {
		return romPath
	}
	card := path.Dir(emus)
	prefix := card + "/"
	if card == "/" {
		prefix = "/"
	}
	rel, ok := strings.CutPrefix(r, prefix)
	if !ok {
		return romPath
	}
	top, rest, ok := strings.Cut(rel, "/")
	if !ok || rest == "" || !strings.EqualFold(top, "Roms") {
		return romPath
	}
	return emuDir + "/../../" + rel
}

// launcherShellScript reports whether launcher is a script JukaHub starts
// with sh (gameLaunchCommandArgs): the ones whose output is kept.
func launcherShellScript(launcher string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(launcher))) {
	case ".sh", "":
		return strings.TrimSpace(launcher) != ""
	}
	return false
}

// launcherOutput is one launch's launcher.log while the game runs.
type launcherOutput struct {
	file *os.File
	path string
	done chan struct{}
}

// captureLauncherOutput points a shell launcher's stdout and stderr at
// gamediag/launcher.log, emptied first, and records the path on d for the
// diagnosis. The child is given the file itself, not a pipe, so cmd.Wait
// never waits on a helper the script left running with the file open. nil
// (and every method a no-op) when there is nothing to capture.
func (d *gameDiagLaunch) captureLauncherOutput(cmd *exec.Cmd) *launcherOutput {
	// A file works as stdout/stderr on Windows too. A program that already
	// owns either stream (a Wine profile writing its own log) is left alone.
	if d == nil || cmd == nil || (!launcherShellScript(d.launcher) && !d.captureAny) ||
		cmd.Stdout != nil || cmd.Stderr != nil {
		return nil
	}
	dir := gameDiagLogDir()
	if dir == "" || os.MkdirAll(dir, 0o755) != nil {
		return nil
	}
	p := filepath.Join(dir, launcherLogName)
	// O_APPEND: the size watch can empty the file under a running game and
	// the child's next write still lands at the new end.
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|os.O_APPEND, 0o644)
	if err != nil {
		logWarn("gamediag", "cannot keep the launch script's output in %s: %v", p, err)
		return nil
	}
	cmd.Stdout = f
	cmd.Stderr = f
	d.outPath = p
	return &launcherOutput{file: f, path: p, done: make(chan struct{})}
}

// started is called once cmd.Start has returned, either way: the child has
// its own copy of the file, so JukaHub's is closed, and a started game's log
// is kept under launcherLogCap until stopped is called.
func (o *launcherOutput) started(ok bool) {
	if o == nil {
		return
	}
	_ = o.file.Close()
	if ok {
		go o.watch()
	}
}

// stopped ends the size watch once the game's process group is gone.
func (o *launcherOutput) stopped() {
	if o == nil {
		return
	}
	select {
	case <-o.done:
	default:
		close(o.done)
	}
}

func (o *launcherOutput) watch() {
	t := time.NewTicker(launcherLogCheckEvery)
	defer t.Stop()
	for {
		select {
		case <-o.done:
			return
		case <-t.C:
			if st, err := os.Stat(o.path); err == nil && st.Size() > launcherLogCap {
				_ = os.Truncate(o.path, 0)
			}
		}
	}
}

// launcherMissingRe finds what a shell could not run, open or enter:
// busybox ash's "x: not found", "can't open 'x'", "can't cd to x" and the
// kernel's "x: No such file or directory".
var launcherMissingRe = lazyRegexp(`(?i)(?:can't (?:open|cd to) '?([^'\s:]+)'?|([^\s:'"]+): (?:not found|no such file or directory))`)

// launcherLoaderRe finds the library the dynamic loader could not open.
var launcherLoaderRe = lazyRegexp(`(?i)error while loading shared libraries: ([^\s:]+)`)

// launcherPermRe is a shell's report that the program its script ran could not
// be executed: bash's "./mgba: Permission denied", busybox's
// "sh: ./mgba: Permission denied" and a script's own "launch.sh: line 9:
// ./mgba: Permission denied". The name is read by launcherRefusedProgram,
// which keeps only a program of the emulator's own (see there).
var launcherPermRe = lazyRegexp(`(?i)^(.*): permission denied$`)

// launcherExecRe is a program the kernel refused to load: a build for another
// processor, a script whose "#!" line names something that is not there, or
// an ELF whose loader this firmware lacks ("cannot execute: required file not
// found").
var launcherExecRe = lazyRegexp(`(?i)^(.+?): (?:cannot execute binary file: exec format error|cannot execute binary file|exec format error|cannot execute: required file not found)$`)

// launcherLinePrefixRe strips what a shell puts in front of the name it
// reports ("sh: ", "launch.sh: line 9: ", "line 9: ") so the rest is the path.
var launcherLinePrefixRe = lazyRegexp(`^(?:(?:sh|ash|bash|dash|busybox): |.+?: line \d+: |line \d+: )*`)

// launcherRefusedProgram is the program a shell's refusal names, when it is a
// file that is there. progOnly is set for a "Permission denied", which a shell
// also prints for a file it merely could not read: then only one of the
// emulator's own programs counts — in the launcher's folder, or with a
// program's name — so a game the emulator could not read is not called a
// program. A kernel's "exec format error" is only ever said of something it
// tried to execute, wherever it is (a RetroArch outside the system's folder),
// so that finding takes any file that exists.
func launcherRefusedProgram(named, launcher string, progOnly bool) string {
	named = strings.TrimSpace(launcherLinePrefixRe.ReplaceAllString(strings.TrimSpace(named), ""))
	named = strings.Trim(named, `'"`)
	if named == "" {
		return ""
	}
	if !filepath.IsAbs(filepath.FromSlash(named)) && !strings.HasPrefix(named, "./") && !strings.HasPrefix(named, "../") {
		return ""
	}
	p := filepath.FromSlash(named)
	if !filepath.IsAbs(p) {
		p = filepath.Join(filepath.Dir(strings.TrimSpace(launcher)), p)
	}
	p = filepath.Clean(p)
	if !regularFile(p) || p == filepath.Clean(strings.TrimSpace(launcher)) {
		return ""
	}
	if !progOnly {
		return p
	}
	dir := filepath.Dir(strings.TrimSpace(launcher))
	inside := strings.HasPrefix(strings.ToLower(p), strings.ToLower(strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator)))
	switch strings.ToLower(filepath.Ext(p)) {
	case "", ".sh", ".bash", ".elf", ".run", ".appimage":
		// A program's own name.
	default:
		if !inside {
			return ""
		}
	}
	return p
}

// launcherBootFileRe is an emulator's refusal of the game it was given:
// PPSSPP's NativeInit prints "File not found: <name>" and exits with status 1
// for an argument that does not start with "-" (it takes that for the game to
// boot) and names no file. The name is empty when a launch script started
// with no game passed "$*" or "$1" on: one empty argument.
var launcherBootFileRe = lazyRegexp(`^File not found:\s*(.*)$`)

// launcherNoGameRe is RetroArch's refusal of a start with a core and no game:
// "[ERROR] [Content]: Libretro core requires content, but nothing was
// provided." A launch script written for games makes that of no game at all:
// its "$*" is one empty argument, which RetroArch reads as the content path
// (JH-DMFR6X, the ARCADE tile).
var launcherNoGameRe = lazyRegexp(`(?i)libretro core requires content`)

// launcherNoEmulatorRe is a launcher's own line saying no emulator is
// installed: the placeholder a card maker ships for a system the device cannot
// run, which writes its note beside itself and exits 0 ("No Wii emulator is
// installed. Wii games cannot run on the Trimui Smart Pro.", JH-X82E5R). The
// positive "… emulator is installed" must not match.
var launcherNoEmulatorRe = lazyRegexp(`(?i)\bno [a-z0-9 ._-]{0,28}emulator (?:is|was) installed\b|\bno [a-z0-9 ._-]{0,28}emulator installed\b|\bemulator (?:is|was) not installed\b`)

// launcherOutputFindings reads a launch script's output: an issue for what
// it could not find (RetroArch when that is among them, else the first),
// and its last lines for the card. RetroArch's own log lines ("[ERROR] …",
// on stderr when its log could not go to a file) are shown but not read as
// the shell's: their "content: No such file" is not a missing program. A
// command the firmware lacks to no effect (gameDiagPortHarmlessCmds) is not
// one either: the firmware SDL's "setterm -cursor off" prints "sh: setterm:
// not found" at every start, and the card blamed it for a PPSSPP that had
// quit on an empty game name (2026-11-25, JH-FRF8NW). That refusal is an
// issue of its own, first: the emulator ran and said why it stopped.
func launcherOutputFindings(lines []string, launcher string) (issues []launchIssue, excerpt []string) {
	script := filepath.Base(strings.TrimSpace(launcher))
	missing, missingLine := "", ""
	bootFile, bootLine := "", ""
	noGameLine := ""
	noEmuLine := ""
	permPath, permLine := "", ""
	execPath, execLine := "", ""
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > 220 {
			line = string(r[:220]) + "…"
		}
		excerpt = append(excerpt, line)
		if m := launcherBootFileRe.FindStringSubmatch(line); m != nil {
			if bootLine == "" {
				bootFile, bootLine = strings.TrimSpace(m[1]), line
			}
			continue
		}
		if launcherNoGameRe.MatchString(line) {
			if noGameLine == "" {
				noGameLine = line
			}
			continue
		}
		if launcherNoEmulatorRe.MatchString(line) {
			if noEmuLine == "" {
				noEmuLine = line
			}
			continue
		}
		if strings.HasPrefix(line, "[") || (missing != "" && launcherRetroArchName(missing)) {
			continue
		}
		// A program the shell could not run, or the kernel would not load: the
		// emulator is there and will not start, and the card used to say only
		// that the game closed (the port reader has both findings already).
		if permLine == "" {
			if m := launcherPermRe.FindStringSubmatch(line); m != nil {
				if p := launcherRefusedProgram(m[1], launcher, true); p != "" {
					permPath, permLine = p, line
					continue
				}
			}
		}
		if execLine == "" {
			if m := launcherExecRe.FindStringSubmatch(line); m != nil {
				if p := launcherRefusedProgram(m[1], launcher, false); p != "" {
					execPath, execLine = p, line
					continue
				}
			}
		}
		if lib := launcherLoaderRe.FindStringSubmatch(line); lib != nil {
			// The dynamic loader's "error while loading shared libraries:
			// libX.so: cannot open shared object file: No such file or
			// directory" — the program is there, a library it needs is not.
			// The plain pattern below read "file" out of it.
			if missing == "" {
				missing, missingLine = lib[1], line
			}
			continue
		}
		m := launcherMissingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		found := m[1]
		if found == "" {
			found = m[2]
		}
		if gameDiagPortHarmlessCmds[strings.ToLower(path.Base(found))] {
			continue
		}
		if strings.HasPrefix(found, "-") {
			continue // an option a program took for a file (JH-4BGXN8)
		}
		if missing == "" || launcherRetroArchName(found) {
			missing, missingLine = found, line
		}
	}
	if len(excerpt) > launcherExcerptMax {
		excerpt = excerpt[len(excerpt)-launcherExcerptMax:]
	}
	if noEmuLine != "" {
		issues = append(issues, launcherNoEmulatorIssue(noEmuLine, launcher))
	}
	if noGameLine != "" {
		issues = append(issues, launcherNoGameIssue(noGameLine, launcher))
	}
	if bootLine != "" {
		issues = append(issues, launcherBootFileIssue(bootFile, bootLine, launcher))
	}
	if permLine != "" {
		issues = append(issues, launcherNotExecutableIssue(permPath, permLine, launcher))
	}
	if execLine != "" {
		issues = append(issues, launcherCantLoadIssue(execPath, execLine, launcher))
	}
	if missing == "" {
		return issues, excerpt
	}
	title := "The launch script could not find " + path.Base(missing)
	if launcherRetroArchName(missing) {
		title = "The launch script could not find RetroArch"
	}
	detail := script + " stopped with: " + missingLine
	switch {
	case strings.HasPrefix(missing, "/") && strings.Count(missing, "/") == 1:
		// "/ra64.trimui": the folder variable in front of it was empty.
		detail += " — the folder in front of it is empty, so the script did not get a setting it expected."
	case launcherLoaderRe.MatchString(missingLine):
		title = "A library the game needs is missing: " + path.Base(missing)
		detail += " — the program is there, but a library it loads is on none of the folders in LD_LIBRARY_PATH (JukaHub's log has the list it was given)."
	case path.IsAbs(missing) && regularFile(missing):
		// busybox says "x: not found" for a program that is there when its
		// loader (#! interpreter or ELF loader) is not, or it is not executable.
		detail += " — " + missing + " is there, so what is missing is the program that starts it: its #! line or its loader, or it is not executable."
	}
	if launcherRetroArchName(missing) {
		// Where JukaHub itself sees the games' RetroArch, so the report tells
		// a script that lost its folder apart from a card without RetroArch —
		// and a handheld whose games have none that can start gets TrimUI's
		// newest build for its model, now (racard.go, raget.go). JH-X6HRVE's
		// card had lost it, and "a RetroArch somewhere" kept the install off.
		detail += raLaunchMissingNote(missing)
	}
	logWarn("gamediag", "%s: %s", title, missingLine)
	issues = append(issues, launchIssue{
		Level:  int(gameDiagSure),
		Title:  title,
		Files:  []string{missing},
		Where:  filepath.Dir(launcher),
		Detail: detail,
	})
	return issues, excerpt
}

// launcherBootFileIssue is the issue for an emulator that quit on the game it
// was given (launcherBootFileRe): no name is a start with no game whose launch
// script passed one empty argument; a name is a game the emulator did not find.
func launcherBootFileIssue(name, line, launcher string) launchIssue {
	script := filepath.Base(strings.TrimSpace(launcher))
	is := launchIssue{
		Level:  int(gameDiagLikely),
		Title:  "The emulator could not find the game it was given",
		Files:  []string{name},
		Where:  filepath.Dir(launcher),
		Detail: script + " stopped with: " + line,
	}
	if name == "" {
		is = launchIssue{
			Level: int(gameDiagSure),
			Title: "The launch script gave the emulator an empty game",
			Where: filepath.Dir(launcher),
			Detail: script + ` passed an empty argument where the game goes, and the emulator quit on it ("` + line +
				`" names no file). A script written for games passes the game on as "$*" or "$1", which is one empty argument when nothing is given, and PPSSPP takes any argument that does not start with "-" for the game to boot.`,
		}
	}
	logWarn("gamediag", "%s: %s", is.Title, line)
	return is
}

// launcherNotExecutableIssue is the issue for a program the launch script ran
// that the firmware refused (launcherPermRe, "Permission denied"): a file that
// is there and will not run. It says which of the two usual causes it is — a
// lost executable mark, which copying the emulator's folder through a PC or
// unpacking it on Windows leaves, or a card that refuses to run programs at
// all — by the mark the file has now.
func launcherNotExecutableIssue(p, line, launcher string) launchIssue {
	script := filepath.Base(strings.TrimSpace(launcher))
	detail := script + " stopped with: " + line + " — " + p + " is there, so the program is installed."
	if firmwareExecutable(p) {
		detail += " It is marked executable, so this card is refusing to run programs from it (a card mounted without program permissions): move the emulator to the card's own folder, or reinstall it there, and start the game again."
	} else {
		detail += " It has lost its executable mark, which copying an emulator's folder through a PC or unpacking it on Windows does. Reinstall the emulator, or make it executable again (chmod +x \"" + p + "\") and start the game."
	}
	is := launchIssue{
		Level:  int(gameDiagSure),
		Title:  "A program the emulator starts cannot be run",
		Files:  []string{filepath.Base(p)},
		Where:  filepath.Dir(p),
		Detail: detail,
	}
	logWarn("gamediag", "%s: %s", is.Title, line)
	return is
}

// launcherCantLoadIssue is the issue for a program the kernel would not load
// (launcherExecRe): built for another processor, or needing a loader this
// firmware does not have (a desktop or 32-bit build, a broken "#!" line).
func launcherCantLoadIssue(p, line, launcher string) launchIssue {
	script := filepath.Base(strings.TrimSpace(launcher))
	detail := script + " stopped with: " + line + " — " + p + " is a build this handheld cannot load: it is made for another processor (a desktop or 32-bit build), or it needs a loader this firmware does not have. Install the build made for this device, or pick another emulator for the game."
	is := launchIssue{
		Level:  int(gameDiagLikely),
		Title:  "The emulator's program cannot run on this device",
		Files:  []string{filepath.Base(p)},
		Where:  filepath.Dir(p),
		Detail: detail,
	}
	logWarn("gamediag", "%s: %s", is.Title, line)
	return is
}

// launcherNoGameIssue is the issue for a RetroArch started with a core but no
// game (launcherNoGameRe): the launch script passed "" where the game goes.
func launcherNoGameIssue(line, launcher string) launchIssue {
	script := filepath.Base(strings.TrimSpace(launcher))
	is := launchIssue{
		Level: int(gameDiagSure),
		Title: "The launch script gave RetroArch no game",
		Where: filepath.Dir(launcher),
		Detail: script + " started RetroArch with a core but no game, and RetroArch quit on it (\"" + line +
			"\"). A script written for games passes the game on as \"$*\" or \"$1\", which is one empty argument when nothing is given: start the game from Games, where the script gets it.",
	}
	logWarn("gamediag", "%s: %s", is.Title, line)
	return is
}

// launcherNoEmulatorIssue is the issue for a launcher's own line saying no
// emulator is installed (launcherNoEmulatorRe): the placeholder a card maker
// ships for a system the device cannot run (JH-X82E5R). The launcher wrote
// the line itself, so this stands over anything the files said.
func launcherNoEmulatorIssue(line, launcher string) launchIssue {
	script := filepath.Base(strings.TrimSpace(launcher))
	is := launchIssue{
		Level:  int(gameDiagSure),
		Title:  "No emulator is installed — the launcher is a placeholder",
		Where:  filepath.Dir(launcher),
		Detail: script + " wrote: \"" + line + "\". A placeholder only writes its note and exits: no program ever starts the game, and nothing JukaHub can fix is missing. Install a working emulator for this system on the Emulators screen, or take its games off the card — a placeholder launcher does not play them.",
	}
	logWarn("gamediag", "%s: %s", is.Title, line)
	return is
}

// launcherRetroArchName reports whether a path names a RetroArch binary.
func launcherRetroArchName(p string) bool {
	base := strings.ToLower(path.Base(filepath.ToSlash(p)))
	switch base {
	case "retroarch", "retroarch64":
		return true
	}
	return strings.HasPrefix(base, "ra64.") || strings.HasPrefix(base, "ra32.")
}

// addLauncherOutput adds the launch script's findings to a quick-exit report,
// and its last lines when RetroArch's log gave none.
func (d *gameDiagLaunch) addLauncherOutput(report *gameDiagReport) {
	if d == nil || report == nil || d.outPath == "" {
		return
	}
	lines := gameDiagReadTail(d.outPath, time.Time{})
	if len(lines) == 0 {
		return
	}
	issues, excerpt := launcherOutputFindings(lines, d.launcher)
	// RetroArch started on JukaHub's private C library and stopped in the
	// loader: back on the firmware's from now on (ra_glibc.go).
	if is, ok := raGlibcLauncherIssue(lines); ok {
		issues = append([]launchIssue{is}, issues...)
	}
	if len(issues) > 0 {
		report.Issues = append(issues, report.Issues...)
	}
	if len(report.LogLines) == 0 && len(excerpt) > 0 {
		report.LogLines = excerpt
		report.LogPath = d.outPath
	}
}

// addLauncherFolderLogs reads what a launch script wrote into its own folder
// when JukaHub's capture of its output came back empty: a script that throws
// its output away often keeps its own account of why it stopped beside itself
// ("wii-placeholder.log" beside launch.sh, JH-X82E5R). Only files written
// since are read — the launch's start, so an older run's note is not read as
// this one's; a zero since reads any age (the manual check, where a past
// attempt's note is the only evidence there is). The same reader as JukaHub's
// capture reads them, so the card gets the launcher's own words instead of
// "nothing useful was written".
func (d *gameDiagLaunch) addLauncherFolderLogs(report *gameDiagReport, since time.Time) {
	if d == nil || report == nil || d.port != "" || d.stopped || len(report.LogLines) > 0 {
		return
	}
	script := firmwareLoaderInspect(d.launcher, d.game.Path)
	if script == "" || !launcherShellScript(script) {
		return
	}
	for _, p := range gameDiagLauncherOwnLogs(filepath.Dir(script), since) {
		lines := gameDiagReadTail(p, since)
		if len(lines) == 0 {
			continue
		}
		issues, excerpt := launcherOutputFindings(lines, d.launcher)
		if len(issues) > 0 {
			report.Issues = append(issues, report.Issues...)
		}
		if len(report.LogLines) == 0 && len(excerpt) > 0 {
			report.LogLines = excerpt
			report.LogPath = p
		}
	}
}

// firmwareScriptHeadMax bounds the read of a launcher's first line.
const firmwareScriptHeadMax = 256

// firmwareScriptCommand is the command MainUI's queued line would run for a
// launcher gameLaunchCommandArgs starts as `sh <launcher> …`: the interpreter
// the script's "#!" line names, with the one argument the kernel would pass it,
// when that is not sh and is on the device; the launcher itself when it is a
// program (ELF). A plain sh script, a script with no "#!" line, an interpreter
// the device lacks and a file that cannot be read keep name and args as they
// are — sh then starts more scripts than MainUI would. Handheld only.
func firmwareScriptCommand(launcher, name string, args []string) (string, []string) {
	if name != "sh" || len(args) == 0 || args[0] != launcher {
		return name, args
	}
	head := firmwareScriptHead(launcher)
	if bytes.HasPrefix(head, []byte("\x7fELF")) {
		return launcher, args[1:]
	}
	interp, arg, ok := parseShebang(head)
	if !ok {
		return name, args
	}
	if path.Base(interp) == "env" {
		// "#!/usr/bin/env bash": the program is looked up on PATH. env's own
		// options (env -S …) are not followed.
		words := strings.Fields(arg)
		if len(words) == 0 || strings.HasPrefix(words[0], "-") || words[0] == "sh" {
			return name, args
		}
		found, err := exec.LookPath(words[0])
		if err != nil {
			return name, args
		}
		return found, args
	}
	if path.Base(interp) == "sh" || !path.IsAbs(interp) || !firmwareExecutable(interp) {
		return name, args
	}
	if arg != "" {
		return interp, append([]string{arg}, args...)
	}
	return interp, args
}

// firmwareScriptHead is the start of a launcher, nil when it cannot be read.
func firmwareScriptHead(p string) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	buf := make([]byte, firmwareScriptHeadMax)
	n, _ := io.ReadFull(f, buf)
	return buf[:n]
}

// parseShebang reads a "#!" line as the kernel does: the interpreter is the
// first word after "#!" and the rest of the line, trimmed, is one argument.
// The CR a Windows editor leaves before the newline is dropped.
func parseShebang(head []byte) (interp, arg string, ok bool) {
	rest, found := bytes.CutPrefix(head, []byte("#!"))
	if !found {
		return "", "", false
	}
	if i := bytes.IndexByte(rest, '\n'); i >= 0 {
		rest = rest[:i]
	}
	line := strings.TrimSpace(string(rest))
	if line == "" {
		return "", "", false
	}
	i := strings.IndexAny(line, " \t")
	if i < 0 {
		return line, "", true
	}
	return line[:i], strings.TrimSpace(line[i+1:]), true
}

// firmwareExecutable reports whether p is a regular file with an execute bit.
func firmwareExecutable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0
}
