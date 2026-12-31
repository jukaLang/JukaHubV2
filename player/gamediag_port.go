package main

// gamediag_port.go — what a PortMaster port printed, read for why it stopped
// at once.
//
// On a TrimUI Brick, Play on SuperTuxKart said "Launching SuperTuxKart" and
// the details page came straight back: no game and not a word. A port's exit
// status proves nothing (PortMaster scripts often end non-zero after a normal
// quit), and the quick-exit check spoke only when the port's log.txt had a
// line saying loading failed. A script that dies before it gets that far —
// under BusyBox's sh, sourcing a control.txt it cannot find, or on a program
// the firmware cannot load — writes nothing there.
//
// So a port JukaHub did not stop that is gone within gameDiagQuickExit always
// gets the card (gamediag.go, exited); one gone within gameDiagPortQuickExit,
// or a cloud-gaming client (GreenOvercast, which may be left at once on
// purpose), gets it when its own output names a cause. Both of its logs are
// read: JukaHub's data/gamediag/ports/<script>.log (portLogOpen: the launch
// notes, then everything the script printed, including what it printed
// before it redirected its output) and the port's own log.txt. Their lines
// are sorted into the causes seen on handheld firmware, the surest first:
//
//   - bash syntax refused by BusyBox's sh (the firmware's /bin/bash) — in a
//     PortMaster file the script sourced, or in a script a port started by its
//     own #!/bin/bash line (under a working bash only the latter counts, and
//     bash's own arithmetic errors never do);
//   - PortMaster's control.txt not found, or an empty PortMaster folder that
//     wins the script's search, or a file of PortMaster's own that
//     control.txt loads missing. An error control.txt reports about one of
//     its own lines proves it was found: PortMaster's TrimUI control.txt
//     sources TRIMUI_EX's ex_config and starts sdl2imgshow, which a card
//     without TRIMUI_EX lacks, and bash goes on past both (a Smart Pro S
//     report, JH-AT4EEE, blamed PortMaster for that);
//   - a script stopped by a variable nothing had set: with `set -u`
//     (nounset) bash ends the script at its first `$1` and says "$1: unbound
//     variable", and a port is started with no arguments — a Smart Pro
//     report, JH-ZBPUTA, was told only that JukaHub found nothing it could
//     check;
//   - the game's own data the script checks for itself and does not find
//     (gameDiagPortNeededFile: Half-Life prints "Missing game files" on the
//     screen, which no log holds, and exits — a Smart Pro report, JH-AGE2UH,
//     was told only that the firmware lacks lscpu);
//   - the program saying it could not read the sign-in it saved
//     (GreenOvercast, which then closes: greenovercast_store.go);
//   - an OldBits game failing to start: the Hub's own launcher reports the
//     game it started ended at once with a non-zero status ("[launcher] game
//     ended rc=1 after 0s"), and the game prints its own "#<code>"
//     failed-start code (JH-W242BR);
//   - the game's own engine failing to load one of its pictures (Ren'Py's
//     pygame_sdl2 "Couldn't allocate memory for PNG file or incompatible PNG
//     dll"): the picture's name may hold "window", which used to make it
//     read as the screen failing to open (JH-3FW283);
//   - a program built for a newer glibc or libstdc++, a library the handheld
//     lacks, or a program built for another processor (or missing);
//   - JukaHub's own bash (Ubuntu's, on the private C runtime) not starting;
//   - the graphics (EGL, OpenGL ES, SDL video) failing to start;
//   - a crash, the system stopping it for memory (not PortMaster's own key
//     mapper, which pm_finish stops as the port ends), a runtime (.squashfs)
//     that is missing or did not mount, a file it may not run;
//   - commands the script ran that are not on this firmware (a "maybe": some
//     are harmless).
//
// A port that ran and then ended by itself with no cause in its output at all
// is not left as "JukaHub found nothing": the launch card says it started and
// closed itself, and names its own Exit control or a stop signal from outside
// JukaHub (gameDiagPortSelfEndIssue, added when the launch ends; JH-SW7ZNV).

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// gameDiagPortQuickExit is how soon after the launch a port that ended
	// by itself is diagnosed. Longer than a library game's: a port mounts its
	// runtime and loads its data before the first frame. Between
	// gameDiagQuickExit and this, the card opens only for a cause in its logs.
	gameDiagPortQuickExit = 20 * time.Second
	// portLogOutputMarker ends the header portLogOpen writes; the script's
	// output follows it.
	portLogOutputMarker = "# ---- the script's own output follows ----"
	// gameDiagPortIssueMax caps the findings on one card.
	gameDiagPortIssueMax = 4
)

// gameDiagPortReadOnlyIssue checks the mount holding the port after a quick
// exit. Some ports print nothing when the card cannot take their setup files
// or log; a read-only mount is then a useful finding on its own (Stardew
// Valley on a Brick Pro, JH-6JMP8K). This only reads the kernel's mount list.
func gameDiagPortReadOnlyIssue(script, dir string) *launchIssue {
	data, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return nil
	}
	if real, err := filepath.EvalSymlinks(script); err == nil {
		script = real
	}
	if dir != "" {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real
		}
	}
	return gameDiagPortReadOnlyIssueFromMounts(script, dir, cardCheckParseMounts(string(data)))
}

// gameDiagPortReadOnlyIssueFromMounts prefers the data folder, then the
// launcher. It ignores the system root: a read-only firmware partition is
// normal and says nothing about the game's writable storage.
func gameDiagPortReadOnlyIssueFromMounts(script, dir string, mounts []cardCheckMount) *launchIssue {
	for _, p := range []string{dir, script} {
		if p == "" {
			continue
		}
		m, ok := cardCheckMountFor(mounts, filepath.ToSlash(p))
		if !ok || m.Target == "/" {
			continue
		}
		readOnly := false
		for _, opt := range m.Options {
			if opt == "ro" {
				readOnly = true
				break
			}
		}
		if !readOnly {
			continue
		}
		return &launchIssue{
			Level: int(gameDiagSure), Title: "The port's storage is read-only", Where: m.Target,
			Detail: "The storage holding this port is mounted read-only, so setup files, logs and saves cannot be written. " +
				"Shut down the handheld, back up the storage, repair its file system on a computer, then retry after it mounts read-write. " +
				"For an SD card, Tools → System → Card check shows its condition.",
		}
	}
	return nil
}

var (
	// BusyBox ash and dash report bash syntax as `file: line 5: syntax error:
	// unexpected "("` and `file: 5: Syntax error: "(" unexpected`; bash's own
	// form is "syntax error near unexpected token", which does not match.
	// They also refuse a bash builtin's option as `file: export: line 75:
	// illegal option -f` (bash's own form is "invalid option"), which is how a
	// bash port script ends at once when something runs it with BusyBox
	// (JH-AN6U7W: OldBits Hub).
	gameDiagPortShRe = lazyRegexp(`(?i)syntax error: |bad substitution|(?:^|[\s:])(?:\[\[|declare|shopt|mapfile|readarray|pushd|popd|typeset|compgen): (?:command )?not found|(?:^|[\s:])(?:export|readonly|local|declare|typeset|unset|shift|set|source|trap|ulimit|alias|printf|test|read): (?:line \d+: )?illegal option`)
	// gameDiagPortLineFileRe is the file a shell error names first: `file: line
	// 5: …`, `file: 5: …` and BusyBox's `file: export: line 75: …`. The name
	// may hold spaces, as a card path does ("…/OldBits Hub.sh").
	gameDiagPortLineFileRe = lazyRegexp(`^(.+?):\s*(?:(?:line\s+)?\d+:|[^\s:]+:\s*line\s+\d+:)`)
	// The loader's "version `GLIBC_2.34' not found (required by ./game)".
	gameDiagPortGlibcRe = lazyRegexp("(GLIBC(?:XX)?_[0-9][0-9.]*)['`]? not found(?: \\(required by ([^)]+)\\))?")
	gameDiagPortLibRe   = lazyRegexp(`error while loading shared libraries: ([^:\s]+):`)
	// gameDiagPortCmdRe is `name: not found` (BusyBox) or `name: command not
	// found` (bash).
	gameDiagPortCmdRe = lazyRegexp(`(?:^|[\s:])([A-Za-z0-9_.+\-/]+): (?:command )?not found`)
	// gameDiagPortKilledRe is the shell's report of a program the system
	// killed ("line 40:  1234 Killed  ./game").
	gameDiagPortKilledRe = lazyRegexp(`(?:^|\s)Killed(?:\s|$)`)
	// gameDiagPortKilledKeyMapperRe is that report about PortMaster's own key
	// mapper, which its pm_finish stops as the port ends (the shell prints the
	// command as written: "$GPTOKEYB \"game.aarch64\" -c ./game.gptk"). A
	// port that crashed still cleans up, so that line says nothing about why
	// the game stopped (JH-7RKB39: a segfault, and the card chose memory).
	// The command may be a numbered copy of the mapper, as a newer PortMaster
	// calls it ("$GPTOKEYB2 \"$BINARY\" -c ./game.ini", JH-V4AXSJ: the card
	// blamed memory for a port that started and ended with status 0), so the
	// name is matched with any suffix and no word boundary after it.
	gameDiagPortKilledKeyMapperRe = lazyRegexp(`(?i)\bKilled\b\s+\S*gptokeyb\S*`)
	// gameDiagPortEngineConfigRe is a Quake-lineage engine saying that a config
	// it writes itself is not there yet ("couldn't exec config.cfg"). The
	// engine uses its built-in defaults and writes the file, so a first run
	// prints it; it is no error (JH-D8RETD: the card offered it as the failure
	// line of a port that had started).
	gameDiagPortEngineConfigRe = lazyRegexp(`(?i)^couldn['’]?t exec \S+\.cfg$`)
	// gameDiagPortPadFoundRe / gameDiagPortPadGoneRe are a Quake-lineage
	// engine's own report of the controller it opened and then lost:
	// "Found new controller (0): Xbox 360 Controller" and
	// "Controller unplugged(0): Xbox 360 Controller" (FTE's and vril's
	// in_sdl.c; vril
	// is NZ:P's engine, source/platform/sdl/{in_sdl,sys_sdl}.c). Both handlers
	// only open or close the SDL handle — the engine's main loop goes on — so
	// the line says the pad went away, not why the game ended (JH-D8RETD).
	gameDiagPortPadFoundRe = lazyRegexp(`(?i)\bfound new (?:controller|joystick)\b`)
	gameDiagPortPadGoneRe  = lazyRegexp(`(?i)\b(?:controller|joystick) unplugged\b`)
	// gameDiagPortNoProgRe is bash failing to start a program the script runs
	// from its folder ("line 38: ./game: No such file or directory"): the
	// file, or its loader (a 32-bit one), is not there.
	gameDiagPortNoProgRe = lazyRegexp(`line \d+: (\./[^\s:]+): No such file or directory`)
	// gameDiagPortRetroArchRe is a port script starting a RetroArch the
	// firmware does not keep where it looks: `…: line 55: /usr/bin/retroarch:
	// No such file or directory` (2048 on a stock Smart Pro, JH-SGEFJ2), or
	// the same name reported as not found.
	gameDiagPortRetroArchRe = lazyRegexp(`(?i)((?:/[^\s:]*/)?(?:retroarch(?:64|32)?|ra(?:64|32)\.[a-z0-9_]+)): (?:no such file or directory|not found|command not found)`)
	// gameDiagPortUnsetRe is a shell's own report of a variable nothing had
	// set: bash's `script: line 5: $1: unbound variable` (the script runs
	// with `set -u`) and BusyBox's or dash's `script: 5: $1: parameter not
	// set`. Bash names a positional parameter with its `$` ($1) and any other
	// variable without one (XDG_DATA_HOME); the group is the name it used.
	gameDiagPortUnsetRe = lazyRegexp(`(?:^|[\s:])(\$[0-9@*#?$!-]+|\$?[A-Za-z_][A-Za-z0-9_]*): (?:unbound variable|parameter not set)`)
	// gameDiagPortMissingObjRe is a file's line that could not open
	// something: "control.txt: line 9: /x/ex_config: No such file or
	// directory" (the file, then the thing its line wanted).
	gameDiagPortMissingObjRe = lazyRegexp(`(?i)^([^\s:]+):\s*(?:line\s+)?\d+:\s*(.+?):\s*(?:no such file|cannot open|can't open)`)
	// gameDiagPortHubEndRe is OldBits Hub's own per-game launcher reporting
	// what became of the game it started: "[launcher] game ended rc=1 after
	// 0s". A non-zero status there is the game leaving by itself, not JukaHub
	// stopping it, and the card used to say the opposite (JH-W242BR).
	gameDiagPortHubEndRe = lazyRegexp(`^\[launcher\]\s+game ended rc=(-?\d+) after (\d+)s`)
	// gameDiagPortOldBitsCodeRe is an OldBits game's own failed-start code:
	// Futurama's ARM64 binary writes "#5532" to stderr when it cannot start,
	// the same "#<number>" convention the Hub's launcher documents as "#7915"
	// for LD_PRELOAD (JH-EPWS95, JH-W242BR).
	gameDiagPortOldBitsCodeRe = lazyRegexp(`^#[0-9]{2,6}$`)
	// gameDiagPortImageFailRe is a game engine's own image loader failing:
	// pygame_sdl2/Ren'Py's "Couldn't allocate memory for PNG file or
	// incompatible PNG dll" and "Could not load image 'gui/window_icon.png'"
	// (JH-3FW283). The picture's name holds "window", and the card used to
	// report this as the screen or OpenGL ES failing to open.
	gameDiagPortImageFailRe = lazyRegexp(`(?i)(?:pygame_sdl2|pygame2|sdl2?_image).*(?:image|png|jpe?g|webp)|could not load image|couldn't (?:allocate memory for|load) (?:a )?png|incompatible png`)
)

// gameDiagPortBashOwnErrors are bash's own syntax errors that also say
// "syntax error:" — an arithmetic slip in a script, not BusyBox.
var gameDiagPortBashOwnErrors = []string{"operand expected", "arithmetic", "error token is"}

var (
	// gameDiagPortFallbackWords are what a line needs to count as an error
	// when no known cause matched: the card's last resort (JH-AN6U7W was told
	// JukaHub found nothing while its log held `export: illegal option -f`).
	gameDiagPortFallbackWords = []string{"error", "failed", "failure", "fatal", "cannot", "can't",
		"could not", "couldn't", "unable to", "invalid", "denied", "no such file", "illegal option",
		"bad substitution", "syntax error", "not permitted", "aborted"}
	// gameDiagPortFailWords say something did not work.
	gameDiagPortFailWords = []string{"fail", "error", "could not", "couldn't", "cannot", "can't", "unable",
		"no available", "not available", "not supported", "unsupported", "invalid", "no such file", "not found"}
	// gameDiagPortOwnBashWords are the fail words plus the loader's own.
	gameDiagPortOwnBashWords = []string{"fail", "error", "could not", "cannot", "can't", "no such file",
		"not found", "permission denied", "exec format"}
	// gameDiagPortGfxWords name the screen and graphics start.
	gameDiagPortGfxWords = []string{"egl", "gles", "opengl", "glx", "gl context", "glcontext", "video device",
		"video mode", "video driver", "window", "kmsdrm", "framebuffer", "/dev/fb", "/dev/dri", "open display",
		"renderer", "sdl_init_video", "init video"}
	// gameDiagPortAudioWords keep a sound failure ("ALC: could not create
	// context") out of the graphics finding.
	gameDiagPortAudioWords = []string{"audio", "alsa", "openal", "alc_", "alc:", "sound", "pulse", "mixer"}
	// gameDiagPortCrashWords are a program's own fatal errors.
	gameDiagPortCrashWords = []string{"segmentation fault", "illegal instruction", "bus error", "aborted",
		"core dumped", "terminate called", "stack smashing", "double free", "fatal signal"}
	// gameDiagPortMemWords are memory running out.
	gameDiagPortMemWords = []string{"out of memory", "cannot allocate memory", "bad_alloc", "oom-killer"}
	// gameDiagPortExecWords are a program the kernel or shell would not run.
	gameDiagPortExecWords = []string{"exec format error", "cannot execute binary file", "cannot execute: required file not found"}
	// gameDiagPortHarmlessCmds are commands port scripts call that a TrimUI
	// lacks without any effect on the game (stock SDL's fbdev back end calls
	// setterm on every start; PortMaster's TrimUI control.txt shows its
	// splash with TRIMUI_EX's sdl2imgshow).
	gameDiagPortHarmlessCmds = map[string]bool{"setterm": true, "systemctl": true, "sudo": true, "dbus-send": true,
		"nmcli": true, "udevadm": true, "fbset": true, "loadkeys": true, "sdl2imgshow": true,
		// PortMaster's own device probe (device_info.txt) asks lscpu for the
		// CPU name; no port needs it.
		"lscpu": true}
	// gameDiagPortControlMissWords say a file could not be opened.
	gameDiagPortControlMissWords = []string{"no such file", "not found", "can't open", "cannot open"}
	// gameDiagPortStoreWords say a saved sign-in could not be used.
	gameDiagPortStoreWords = []string{"could not", "couldn't", "cannot", "can't", "unable", "failed", "unreadable", "corrupt"}
)

// gameDiagPortJukaNote reports a line JukaHub wrote itself (the bash or the
// mount namespace it gave the launch). It is not the port's output: the card
// once read it as proof that the game ran (JH-6V9CXX).
func gameDiagPortJukaNote(line string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "jukahub:")
}

// gameDiagPortJukaLog splits JukaHub's log of a port launch into its notes
// ("# note:" lines) and the script's output. A log older than since (when
// set) is an earlier launch's. When the header was cut off (the log grew), the
// lines that are not header lines are the output.
func gameDiagPortJukaLog(path string, since time.Time) (notes, output []string) {
	if path == "" {
		return nil, nil
	}
	lines := gameDiagReadTail(path, since)
	in := false
	for _, line := range lines {
		if strings.HasPrefix(line, portLogEndPrefix) {
			continue // JukaHub's own end line (portLogNoteEnd)
		}
		if in {
			if gameDiagPortJukaNote(line) {
				continue
			}
			output = append(output, line)
			continue
		}
		if note, ok := strings.CutPrefix(line, "# note: "); ok {
			notes = append(notes, strings.TrimSpace(note))
		}
		if strings.TrimSpace(line) == portLogOutputMarker {
			in = true
		}
	}
	if !in {
		for _, line := range lines {
			if !strings.HasPrefix(line, "# ") && !gameDiagPortJukaNote(line) {
				output = append(output, line)
			}
		}
	}
	return notes, output
}

// gameDiagPortMergeOutput adds the port's log.txt lines to the script output
// JukaHub caught; a port that tees its output into log.txt has printed them
// there already.
func gameDiagPortMergeOutput(caught, logTxt []string) []string {
	if len(caught) == 0 {
		return logTxt
	}
	seen := make(map[string]bool, len(caught))
	for _, line := range caught {
		seen[strings.TrimSpace(line)] = true
	}
	out := append([]string(nil), caught...)
	for _, line := range logTxt {
		if s := strings.TrimSpace(line); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, line)
		}
	}
	return out
}

// gameDiagPortLineFile is the file a shell error line names first ("" for a
// bare "sh:" or "bash:").
func gameDiagPortLineFile(line string) string {
	m := gameDiagPortLineFileRe.FindStringSubmatch(line)
	if m == nil {
		return ""
	}
	switch base := filepath.Base(m[1]); base {
	case "sh", "bash", "ash", "dash", "-sh":
		return ""
	}
	return m[1]
}

// gameDiagPortProgramName reports whether a "<name>: not found" names a
// program or command (no extension, or a build suffix such as .aarch64) rather
// than a data file.
func gameDiagPortProgramName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case "", ".aarch64", ".arm64", ".armhf", ".arm", ".bin", ".elf", ".sh", ".run", ".x86_64":
		return true
	}
	return false
}

// gameDiagPortFound is one cause found in a port's output: the issue and the
// output line that shows it ("" for one from the launch notes).
type gameDiagPortFound struct {
	issue launchIssue
	line  string
}

// gameDiagPortBusyBoxTitle is the finding about a port script that met
// BusyBox's sh, where its own bash commands stopped it (JH-AN6U7W).
const gameDiagPortBusyBoxTitle = "It ran under BusyBox's sh, not bash"

// gameDiagPortOffersDirect reports whether the launch card can offer "Try it
// directly": the port met BusyBox because the firmware's Ports launcher ran
// it, so starting it under JukaHub's bash can help. A port already started
// directly has no launcher note, and a script's own #!/bin/bash line under a
// working bash is a different cause the retry cannot fix.
func gameDiagPortOffersDirect(issues []launchIssue, notes []string) bool {
	busyBox := false
	for _, is := range issues {
		if is.Title == gameDiagPortBusyBoxTitle {
			busyBox = true
			break
		}
	}
	if !busyBox {
		return false
	}
	for _, n := range notes {
		if strings.HasPrefix(n, "through the firmware's Ports launcher ") {
			return true
		}
	}
	return false
}

// gameDiagPortBashMissing reports a TrimUI where no full bash can be given to
// a port right now: the firmware has none and JukaHub's is not there yet.
func gameDiagPortBashMissing() bool {
	if !pmRuntimeApplies() {
		return false
	}
	c := pmRuntimeSnapshot()
	return !c.BashOK && c.BashGood == "" && !privateGlibcBashReady()
}

// portRuntimeRenamesExplained reports that a port's own "mv: can't rename
// ...squashfs" lines are its rename of PortMaster's arch-suffixed runtime
// images to the plain names its port.json declares, with every declared
// runtime in place: Minecraft's launcher does this on every launch after the
// first, and nothing is missing (JH-TKWGE5). A port whose manifest declares no
// runtime, or one libs/ does not have, is not explained: its line stands.
func portRuntimeRenamesExplained(script string) bool {
	control := portRealControlFolder()
	runtimes := portMetaFor(script).Runtime
	if control == "" || len(runtimes) == 0 {
		return false
	}
	for _, rt := range runtimes {
		if pnRuntimeFile(rt) != "" && !portRuntimePresent(control, rt) {
			return false
		}
	}
	return true
}

// gameDiagPortGlibcAdvice is the last sentence of the "newer C library" card.
// For a library JukaHub's LÖVE bundle can replace, a build that cannot load
// here is not a dead end (JH-8XVDH2: CrossMix's libmodplug.so.1 needs
// GLIBC_2.38 and stopped Doom Engines, though a compatible copy is at hand):
// the card then says how the port gets one instead of telling the player to
// find another port or firmware. supplied says JukaHub's bundle applies to
// this device; hasC says the gap is the C library itself, not C++.
func gameDiagPortGlibcAdvice(name string, hasC, supplied bool) string {
	const deadEnd = "This build cannot load here — look for an update of the port, or a firmware with newer libraries."
	if !hasC || !supplied || !pmCodecReplaces(name) {
		return deadEnd
	}
	if fix := pmCodecFixText(name); fix != "" {
		return fix
	}
	return deadEnd
}

// gameDiagPortLogFindings sorts a port's output (and JukaHub's launch notes)
// into the causes listed at the top of this file. It returns the issues, the
// surest first and at most gameDiagPortIssueMax, the output lines that show
// them, and whether a cause stronger than a "maybe" rests on an output line.
// Off the main thread: it reads the PortMaster runtime state, and the glibc
// finding reads the firmware's libc.
func gameDiagPortLogFindings(notes, lines []string, script string) ([]launchIssue, []string, bool) {
	// The bash the launch used, from its notes: a "syntax error:" under a
	// working bash is the script's own, not BusyBox's. The launcher note
	// narrows that: a firmware launcher runs the port with its own shell
	// (stock TrimUI's launch_balanced.sh ends in `/bin/sh "$@"`), so the bash
	// note does not cover the port's own script (JH-AN6U7W: OldBits Hub's
	// `export -f`).
	goodBash, fwLauncher, handoff := false, false, false
	for _, n := range notes {
		switch {
		case strings.HasPrefix(n, "bash: the firmware's"), strings.HasPrefix(n, "bash: JukaHub's"):
			goodBash = true
		case strings.HasPrefix(n, "through the firmware's Ports launcher "):
			fwLauncher = true
		case strings.HasPrefix(n, oldBitsHandoffNote):
			handoff = true
		}
	}
	// The first line of each cause, and what the lines name.
	var sh, control, pmBroken, store, glibc, lib, execLine, ownBash, gfx, crash, mem, rt, perm, cmd, ssh string
	var unset, unsetVar string
	var ra, raPath string
	var shFile, glibcBy string
	var glibcNeeds, libs, progs, cmds []string
	// An OldBits game's launcher and the game's own codes are the game's
	// account of a failed start (JH-W242BR): a non-zero "game ended rc=" and
	// "#<code>" are causes, not a game that was told to stop.
	isOldBits := false
	if _, ok := oldBitsLauncherGame(script); ok {
		isOldBits = true
	}
	var hubEnd, hubEndCode, hubEndAfter, gameCode string
	var image string
	// A Pocket Native launcher: its own engine log and words, not PortMaster's.
	pn := pocketNativeDiagScript(script)
	var pnMissing, pnDamaged, pnCrash string
	addOnce := func(list []string, s string) []string {
		for _, have := range list {
			if strings.EqualFold(have, s) {
				return list
			}
		}
		return append(list, s)
	}
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || gameDiagPortHarmless(line) {
			continue
		}
		lower := strings.ToLower(line)
		missing, broken := gameDiagPortControlLine(line, lower)
		switch {
		case pn && pnMissing == "" && pocketNativeDiagMissingEngineLine(lower):
			pnMissing = line
		case pn && pnDamaged == "" && pocketNativeDiagDamagedLine(lower):
			pnDamaged = line
		case pn && pnCrash == "" && pocketNativeDiagEngineExitRe.MatchString(line):
			pnCrash = line
		case gameDiagPortRetroArchRe.MatchString(line):
			if ra == "" {
				ra = line
				raPath = gameDiagPortRetroArchRe.FindStringSubmatch(line)[1]
			}
		case gameDiagPortShRe.MatchString(line) && !gameDiagHasAny(lower, gameDiagPortBashOwnErrors):
			file := gameDiagPortLineFile(line)
			// Under a working bash only a script started by its own
			// #!/bin/bash line (not the port's script, not a sourced *.txt)
			// can have met BusyBox — unless the firmware's launcher ran the
			// port itself with /bin/sh, which the bash note does not cover.
			if goodBash && !fwLauncher && !gameDiagPortNestedScript(file, script) {
				continue
			}
			if sh == "" {
				sh, shFile = line, file
			}
		case missing:
			if control == "" {
				control = line
			}
		case broken:
			if pmBroken == "" {
				pmBroken = line
			}
		case gameDiagPortHubEndRe.MatchString(line):
			if m := gameDiagPortHubEndRe.FindStringSubmatch(line); m != nil && m[1] != "0" && hubEnd == "" {
				hubEnd, hubEndCode, hubEndAfter = line, m[1], m[2]
			}
		case isOldBits && gameDiagPortOldBitsCodeRe.MatchString(line):
			if gameCode == "" {
				gameCode = line
			}
		case gameDiagPortUnsetRe.MatchString(line):
			if unset == "" {
				unset, unsetVar = line, gameDiagPortUnsetRe.FindStringSubmatch(line)[1]
			}
		case strings.Contains(lower, "credential store") && gameDiagHasAny(lower, gameDiagPortStoreWords):
			if store == "" {
				store = line
			}
		case gameDiagPortImageFailRe.MatchString(line):
			if image == "" {
				image = line
			}
		case gameDiagPortGlibcRe.MatchString(line):
			m := gameDiagPortGlibcRe.FindStringSubmatch(line)
			glibcNeeds = addOnce(glibcNeeds, m[1])
			if glibc == "" {
				glibc = line
				if m[2] != "" {
					glibcBy = filepath.Base(strings.TrimSpace(m[2]))
				}
			}
		case gameDiagPortLibRe.MatchString(line):
			libs = addOnce(libs, gameDiagPortLibRe.FindStringSubmatch(line)[1])
			if lib == "" {
				lib = line
			}
		case !goodBash && !strings.Contains(lower, "is a real bash") &&
			strings.Contains(lower, "private-glibc") && strings.Contains(lower, "bash") &&
			gameDiagHasAny(lower, gameDiagPortOwnBashWords):
			// Only while the launch has no bash it could run: a note saying
			// JukaHub's (or the firmware's) bash was given, or JukaHub's own
			// "is a real bash" line, proves the bash started, so a line that
			// names its path is another program's failure (JH-4P3SMV:
			// Grimvalor's card blamed the bash on a launch that printed
			// "/bin/bash is a real bash", while the game printed a
			// Segmentation fault).
			if ownBash == "" {
				ownBash = line
			}
		case gameDiagHasAny(lower, gameDiagPortExecWords) || gameDiagPortNoProgRe.MatchString(line):
			if m := gameDiagPortNoProgRe.FindStringSubmatch(line); m != nil {
				progs = addOnce(progs, filepath.Base(m[1]))
			}
			if execLine == "" {
				execLine = line
			}
		case gameDiagHasAny(lower, gameDiagPortCrashWords):
			if crash == "" {
				crash = line
			}
		case gameDiagHasAny(lower, gameDiagPortMemWords) || gameDiagPortKilledRe.MatchString(line):
			// PortMaster's key mapper stopped by its own pm_finish is no
			// cause: the game was already over.
			if mem == "" && !gameDiagPortKilledKeyMapperRe.MatchString(line) {
				mem = line
			}
		case strings.Contains(lower, "squashfs") && gameDiagHasAny(lower, gameDiagPortFailWords),
			strings.Contains(lower, "runtime") && gameDiagHasAny(lower, []string{"missing", "not found", "no such file"}):
			if rt == "" {
				rt = line
			}
		case gameDiagHasAny(lower, gameDiagPortGfxWords) && gameDiagHasAny(lower, gameDiagPortFailWords) &&
			!gameDiagHasAny(lower, gameDiagPortAudioWords) && !gameDiagPortImageFailRe.MatchString(line):
			if gfx == "" {
				gfx = line
			}
		case strings.Contains(lower, "permission denied") && !gameDiagHasAny(lower, []string{"/sys/", "/proc/", "/dev/"}):
			if perm == "" {
				perm = line
			}
		case strings.Contains(lower, "refused") && strings.Contains(lower, "ssh"):
			if ssh == "" {
				ssh = line
			}
		default:
			for _, m := range gameDiagPortCmdRe.FindAllStringSubmatch(line, -1) {
				name := m[1]
				if !gameDiagPortProgramName(name) {
					// "data/level1.pak: not found" is a data file, left to
					// diagnosePort's missing-files finding.
					continue
				}
				if strings.Contains(name, "/") {
					// BusyBox says "./game: not found" for a program that is
					// missing or whose loader (a 32-bit one) is.
					progs = addOnce(progs, filepath.Base(name))
					if execLine == "" {
						execLine = line
					}
					continue
				}
				if gameDiagPortHarmlessCmds[strings.ToLower(name)] || strings.HasPrefix(name, "GLIBC") {
					continue
				}
				cmds = addOnce(cmds, name)
				if cmd == "" {
					cmd = line
				}
			}
		}
	}
	// The launch notes say what JukaHub found before the script ran. A note
	// read later (Why didn't it start?) may be days old: the bash one counts
	// only while no bash can be given now.
	noBash, emptyControl, controlNote := "", "", false
	for _, n := range notes {
		switch {
		case strings.Contains(n, "no PortMaster control.txt found"):
			controlNote = true
		case strings.Contains(n, "exists without control.txt"):
			emptyControl = n
		case strings.HasPrefix(n, "bash: none usable"):
			if gameDiagPortBashMissing() {
				noBash = strings.TrimSpace(strings.TrimPrefix(n, "bash: none usable"))
			}
		}
	}

	var found []gameDiagPortFound
	add := func(level gameDiagLevel, title, detail, line string, files []string) {
		found = append(found, gameDiagPortFound{issue: launchIssue{Level: int(level), Title: title, Files: files, Detail: detail}, line: line})
	}
	if ra != "" {
		add(gameDiagSure, "This port needs RetroArch, which this firmware does not have",
			gameDiagPortRetroArchDetail(raPath), ra, []string{raPath})
	}
	if sh != "" {
		add(gameDiagSure, gameDiagPortBusyBoxTitle, gameDiagPortShDetail(shFile, script, fwLauncher), sh, nil)
	} else if noBash != "" {
		why := strings.TrimSpace(strings.TrimPrefix(noBash, "—"))
		add(gameDiagLikely, "This firmware has no full bash", "The launch found no bash that runs PortMaster's scripts ("+why+
			"). JukaHub adds Ubuntu's bash on its private C runtime when a port starts with Wi-Fi on"+pmRuntimeErrSuffix()+".", "", nil)
	}
	switch {
	case emptyControl != "":
		add(gameDiagSure, "An empty PortMaster folder hides the real one", emptyControl+".", "", nil)
	case control != "" || controlNote:
		add(gameDiagSure, "The script did not find PortMaster",
			"Every port starts by loading PortMaster's control.txt. Open PortMaster once, or press Y on the PortMaster row of the Ports panel → Repair PortMaster.", control, nil)
	case pmBroken != "":
		add(gameDiagSure, "PortMaster is missing some of its own files",
			"The script found PortMaster's control.txt, but a file it loads from PortMaster's folder is not there. Press Y on the PortMaster row of the Ports panel → Repair PortMaster.", pmBroken, nil)
	}
	if unset != "" {
		add(gameDiagSure, "A script stopped on a variable that was not set", gameDiagPortUnsetDetail(unsetVar, unset), unset, nil)
	}
	if store != "" {
		// The folder this launch kept the sign-in in, from its notes
		// (greenovercast_store.go).
		folder := goSettingsFolderFromNotes(notes)
		found = append(found, gameDiagPortFound{issue: launchIssue{Level: int(gameDiagLikely), Title: "Its saved sign-in could not be read",
			Where: folder, Detail: goStoreFailDetail(script, folder)}, line: store})
	}
	if glibc != "" {
		hasC := false
		for _, need := range glibcNeeds {
			if strings.HasPrefix(need, "GLIBC_") {
				hasC = true
			}
		}
		detail := setOr(glibcBy, "The game's program") + " needs " + strings.Join(glibcNeeds, ", ")
		title := "Built for a newer C++ library than this firmware's"
		if hasC {
			title = "Built for a newer C library than this firmware's"
			if host := portCatalogHostGlibc(); host != "" {
				detail += "; this firmware has " + host
			}
		}
		add(gameDiagSure, title, detail+". "+gameDiagPortGlibcAdvice(glibcBy, hasC, pmRuntimeApplies()), glibc, nil)
	}
	if lib != "" {
		// Where each library actually is, rather than a claim that it is
		// nowhere: the card used to say neither the port's libs folder nor
		// the firmware had it without looking in either (JH-PFWRRR: Cave
		// Story-evo, libpng16.so.16).
		places, missing := gameDiagPortLibPlaces(libs, notes, script)
		switch {
		case pmRuntimeApplies() && pmCodecCoversLibs(libs):
			add(gameDiagSure, "A library it needs is not on this handheld",
				"This firmware does not have this library. "+
					"JukaHub keeps a compatible copy in its port library bundle (up to about 15 MB) when a port starts with Wi-Fi on; without a connection the port cannot start.",
				lib, gameDiagListFiles(libs, 6))
		case len(missing) == 0:
			found = append(found, gameDiagPortFound{issue: launchIssue{
				Level: int(gameDiagSure),
				Title: "A library it needs is there, but the program could not load it",
				Found: gameDiagListFiles(foundLibPaths(places, libs), 6),
				Detail: "The program stopped saying it could not open this library, and " + gameDiagPortLibPlacesText(places, libs) +
					". A copy built for the other processor (32-bit beside a 64-bit program, or the reverse), a copy cut short " +
					"when the card was written, or a folder the launch does not put on its library path are the usual reasons. " +
					"Reinstall the port (Update in its details); if it stays, this build does not suit this firmware.",
			}, line: lib})
		default:
			detail := "The port's own libs folder and the firmware's library folders do not have it. Reinstall the port (Update in its details); if it stays, this build does not suit this firmware."
			if len(places) > 0 {
				detail = "The port's own libs folder and the firmware's library folders do not have " + strings.Join(missing, ", ") +
					" (" + gameDiagPortLibPlacesText(places, libs) + "). Reinstall the port (Update in its details); if it stays, this build does not suit this firmware."
			}
			add(gameDiagSure, "A library it needs is not on this handheld", detail, lib, gameDiagListFiles(missing, 6))
		}
	}
	wanted, elsewhere, moved := gameDiagPortFolderElsewhere(script)
	if moved && (gameDiagPortBound(lines) || gameDiagPortBound(notes)) {
		moved = false
	}
	if moved {
		found = append(found, gameDiagPortFound{issue: gameDiagPortFolderIssue(wanted, elsewhere), line: execLine})
	}
	// With the folder elsewhere the program was not looked for where it is.
	if execLine != "" && !moved {
		detail := "The program is missing from the port's folder (the folder itself may be missing — check that the port was installed to its expected data folder), or it is built for another processor or C library (a 32-bit ARM build, for one), which this firmware cannot run. Reinstall the port (Update in its details); if it stays, this build does not suit this handheld."
		add(gameDiagSure, "Its game program could not be run", detail, execLine, gameDiagListFiles(progs, 4))
	}
	if hubEnd != "" || gameCode != "" {
		// The game left at once with its own non-zero status (the Hub's
		// launcher saw it) and/or printed its own "#<code>" failed-start
		// code. That is the game's program refusing to start, not a stop
		// signal from JukaHub, so the card must not guess at Exit controls.
		who := "The game's own launcher"
		if isOldBits {
			who = "OldBits Hub's launcher"
		}
		var detail string
		switch {
		case hubEnd != "" && gameCode != "":
			detail = who + " started the game and it ended at once, exiting with status " + hubEndCode +
				" after " + hubEndAfter + " s (" + hubEnd + "), and the game printed its own failed-start code " + gameCode + "."
		case hubEnd != "":
			detail = who + " started the game and it ended at once, exiting with status " + hubEndCode +
				" after " + hubEndAfter + " s (" + hubEnd + ")."
		default:
			detail = "The game printed its own failed-start code " + gameCode + " and ended before it drew a frame."
		}
		// Reinstalling is the advice for a game whose files may be bad. An
		// OldBits game that starts from the Hub's own menu is not that case:
		// the same install runs there and not from JukaHub's list, so JukaHub's
		// launch is missing something the Hub gives it, and a reinstall cannot
		// change that (JH-49UVPR: Desa started from OldBits Hub and ended at
		// once with its own code from JukaHub's list).
		detail += " That is the game's own program refusing to start, not JukaHub stopping it."
		if isOldBits {
			// OldBits ships fix builds of its games (its changelogs carry "Fixed a
			// crash", "Stability and compatibility improvements"), so an update is
			// the first thing to try — and an old build is the likelier cause than
			// a bad install, which is why this does not lead with a reinstall.
			// The game's own log travels in this report already; its own support
			// is where the code can be read (JH-BVDGYW: Futurama's "#5532").
			if handoff {
				// The launch closed JukaHub while the game ran, and that is the
				// one thing this start does that the Hub's own menu does not: the
				// player can put it aside in JukaHub itself, without OldBits Hub,
				// so the card says how (JH-R7FADN).
				detail += " This launch closed JukaHub while the game ran (the hand-off note above):" +
					" start it once more with Settings → Performance → Heavy-game boost" +
					" off, which starts it beside JukaHub. If it starts there, the hand-off is" +
					" what it refuses; if it refuses there too, OldBits Hub's own menu is the" +
					" next check."
			}
			detail += " If it starts from OldBits Hub's own menu, the Hub gives the game something" +
				" JukaHub's launch does not — send this report, whose log holds the launcher's own output." +
				" If the Hub's own menu refuses it the same way, update it in OldBits Hub first" +
				" (its Library marks a newer build of a game that was fixed), and if it still" +
				" stops, OldBits' own Report a problem screen sends the code and the game's last" +
				" logs where they can read it."
		} else {
			detail += " Reinstall the game and try it again; if it still stops, send the log below" +
				" with a bug report — PortMaster's Discord (#port-help) can read it."
		}
		line := hubEnd
		if line == "" {
			line = gameCode
		}
		add(gameDiagSure, "The game ended at once with its own error", detail, line, nil)
	}
	if ownBash != "" {
		add(gameDiagLikely, "JukaHub's full bash did not start",
			"The bash JukaHub adds for PortMaster (Ubuntu's, on its private C runtime) could not run. Delete the private-glibc folder in JukaHub's data folder and start the port again with Wi-Fi on to download it afresh.", ownBash, nil)
	}
	if image != "" {
		// The engine loaded its window and then failed on one of its own
		// pictures (JH-3FW283): the screen did open, so this must not be
		// reported as the graphics failing to start.
		add(gameDiagLikely, "Its game engine could not load a picture",
			"The game's own engine failed while loading one of its pictures (its image library says it could not decode it or the build does not match), so this is not the screen or OpenGL ES failing to open. That usually means an image library or game runtime that does not match this device: press Update on the port (or reinstall its runtime in PortMaster), then try again. If it stays, send the log below with a bug report — PortMaster's Discord (#port-help) can read it.", image, nil)
	}
	if gfx != "" {
		add(gameDiagLikely, "Its graphics did not start",
			"The game could not open the screen or start OpenGL ES. Some 3D ports need a GPU driver or display mode this firmware does not have; the line below is the game's own error.", gfx, nil)
	}
	if ssh != "" {
		add(gameDiagSure, "System SSH is on",
			"Turn off SSH in the firmware settings (or stop the SSH service) to play this port; the port refuses to start while it is on.", ssh, nil)
	}
	if pnMissing != "" {
		add(gameDiagSure, "Pocket Native's engine folder is missing",
			"The Pocket Native launcher could not find its engine folder beside it, so it cannot start. Copy the whole "+pocketNativeAppName+
				" folder to the card again (its "+pocketNativeEngineFolder+" folder was left out), or download the runtime again in Ports.", pnMissing, nil)
	}
	if pnDamaged != "" {
		add(gameDiagSure, "Pocket Native's engine files are damaged",
			"Pocket Native's own check found one of its engine files damaged, so its program stops at once. Copy the whole "+pocketNativeAppName+
				" folder to the card again, or download the runtime again in Ports.", pnDamaged, nil)
	}
	if crash != "" || pnCrash != "" {
		line := crash
		if line == "" {
			line = pnCrash
		}
		if pn {
			add(gameDiagLikely, "Pocket Native crashed", gameDiagPocketNativeCrashDetail(script), line, nil)
		} else {
			add(gameDiagLikely, "The game crashed",
				"The game's program stopped with an error of its own. A newer build of the port may fix it; PortMaster's Discord (#port-help) can read the log.", line, nil)
		}
	}
	if pad := gameDiagPortPadGone(lines); pad != "" {
		add(gameDiagLikely, gameDiagPortPadGoneTitle, gameDiagPortPadGoneDetail, pad, nil)
	}
	if mem != "" {
		add(gameDiagLikely, "The system stopped it, likely for memory",
			"The game asked for more memory than was free. Close what else is running (a video, downloads) or turn on Settings → Performance → Extra memory (swap), then try again.", mem, nil)
	}
	if rt != "" && !portRuntimeRenamesExplained(script) {
		add(gameDiagLikely, "A runtime it needs is missing or did not mount",
			"PortMaster downloads a port's runtime (Godot, Mono, LÖVE …) into its libs folder when it installs the port. Open PortMaster with Wi-Fi on, or press Update on the port.", rt, nil)
	}
	if perm != "" {
		add(gameDiagLikely, "A file it needs could not be run",
			"Permission denied: a program in the port's folder lost its executable mark (copying through a PC does that). Reinstall the port.", perm, nil)
	}
	if cmd != "" {
		add(gameDiagMaybe, "Commands this firmware does not have",
			"The script ran these and the firmware has no such command. Some are harmless; one the game needs stops it.", cmd, gameDiagListFiles(cmds, 6))
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].issue.Level < found[j].issue.Level })
	if len(found) > gameDiagPortIssueMax {
		found = found[:gameDiagPortIssueMax]
	}
	issues := make([]launchIssue, 0, len(found))
	var evidence []string
	fromOutput := false
	for _, f := range found {
		issues = append(issues, f.issue)
		if f.line != "" {
			evidence = append(evidence, f.line)
			if f.issue.Level < int(gameDiagMaybe) {
				fromOutput = true
			}
		}
	}
	return issues, evidence, fromOutput
}

// gameDiagPortLibSearchDirs are the folders a port's program looks in for a
// library, in the order the loader sees them: the folders the launch notes
// say JukaHub put first on LD_LIBRARY_PATH, the folders the script adds to
// LD_LIBRARY_PATH itself, the port's own architecture library folders
// (PortMaster scripts put libs.<arch> first, then libs and lib), its own
// folder, then the firmware's (the launch's LD_LIBRARY_PATH is /usr/trimui/lib
// on a stock TrimUI, beside the system's own library folders). Missing the
// architecture folder made a library the port shipped read as missing from
// the whole handheld (JH-FZSFHY: Morrowind's libavcodec.so.58 was looked for
// only in libs/ and lib/).
func gameDiagPortLibSearchDirs(notes []string, script string) []string {
	var dirs []string
	seen := map[string]bool{}
	add := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		clean := filepath.Clean(path)
		if seen[clean] {
			return
		}
		seen[clean] = true
		dirs = append(dirs, clean)
	}
	for _, note := range notes {
		if rest, ok := strings.CutPrefix(note, "the port's own libraries first on LD_LIBRARY_PATH: "); ok {
			for _, p := range strings.Split(rest, ", ") {
				add(p)
			}
		}
	}
	dir, _ := gameDiagPortDir(script)
	for _, p := range gameDiagPortScriptLibDirs(script, dir) {
		add(p)
	}
	for _, p := range portLibDirsIn(dir, portArchLibDirNames(script), false) {
		add(p)
	}
	add(dir)
	for _, p := range []string{"/usr/trimui/lib", filepath.Join(portMasterSDRoot, "System", "lib"),
		"/usr/lib", "/lib", "/usr/lib64", "/lib64"} {
		add(p)
	}
	return dirs
}

// gameDiagPortScriptLibDirs are the folders inside the port's own folder
// that its script adds to LD_LIBRARY_PATH itself, in the order the loader
// sees them (the last export comes first). Unresolved entries such as an
// inherited $LD_LIBRARY_PATH are left out, and so are folders outside the
// port's own, which the firmware folders already cover.
func gameDiagPortScriptLibDirs(script, dir string) []string {
	if dir == "" {
		return nil
	}
	head, err := gameDiagReadHead(script)
	if err != nil {
		return nil
	}
	vars := gameDiagPortVars(head)
	vars["GAMEDIR"] = dir
	delete(vars, "LD_LIBRARY_PATH")
	var out []string
	seen := map[string]bool{}
	lines := strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		line = strings.TrimPrefix(line, "export ")
		val, ok := strings.CutPrefix(line, "LD_LIBRARY_PATH=")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
			val = val[1 : len(val)-1]
		}
		for _, entry := range strings.Split(val, ":") {
			entry = strings.TrimSpace(entry)
			if entry == "" {
				continue
			}
			entry = gameDiagPortExpand(entry, vars)
			if strings.Contains(entry, "$") || !filepath.IsAbs(entry) {
				continue
			}
			entry = filepath.Clean(entry)
			if !isPathWithin(entry, dir) || seen[entry] {
				continue
			}
			seen[entry] = true
			out = append(out, entry)
		}
	}
	return out
}

// gameDiagPortLibPlaces looks for each library the program named: the folder
// each one was found in, and the ones not found anywhere it looks.
func gameDiagPortLibPlaces(libs, notes []string, script string) (map[string]string, []string) {
	dirs := gameDiagPortLibSearchDirs(notes, script)
	places := make(map[string]string, len(libs))
	var missing []string
	for _, name := range libs {
		found := ""
		for _, dir := range dirs {
			if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
				found = dir
				break
			}
		}
		if found == "" {
			missing = append(missing, name)
			continue
		}
		places[name] = found
	}
	return places, missing
}

// gameDiagPortLibPlacesText says what was found, for the card: "<folder> has
// libpng16.so.16".
func gameDiagPortLibPlacesText(places map[string]string, libs []string) string {
	var parts []string
	for _, name := range libs {
		if dir, ok := places[name]; ok {
			parts = append(parts, dir+" has "+name)
		}
	}
	return strings.Join(parts, ", ")
}

// foundLibPaths is the full path of each library that was found.
func foundLibPaths(places map[string]string, libs []string) []string {
	var out []string
	for _, name := range libs {
		if dir, ok := places[name]; ok {
			out = append(out, filepath.Join(dir, name))
		}
	}
	return out
}

// gameDiagPortGuardRe is a port script's own check that a file of the game's
// is there: `if [[ ! -f "${GAMEDIR}/valve/halflife.wad" ]]; then`.
var gameDiagPortGuardRe = lazyRegexp(`^\s*if\s+(?:\[\[|\[)\s*!\s+-([fde])\s+(\S+?)\s*(?:\]\]|\])\s*(?:;.*)?$`)

// gameDiagPortGameDataWords say what a script prints when such a check fails
// and the message is about the game's own files.
var gameDiagPortGameDataWords = []string{"missing", "not found", "no such", "copy", "need", "required",
	"install", "download", "extract", "files"}

// gameDiagPortNeededFile reads a port's script for a check it makes itself and
// stops on: an `if [[ ! -f "$GAMEDIR/valve/halflife.wad" ]]` block that prints
// a message about the game's files and exits. Half-Life checks its data that
// way, prints "Missing game files, see README for more info." on the screen
// (which JukaHub's log never sees), sleeps five seconds and exits 1 — a Smart
// Pro report (JH-AGE2UH) was told only that the firmware lacks lscpu. GTA III
// checks for a folder (`! -d "$GAMEDIR/data"`, JH-WACRN2), which the card has
// to call a folder. It returns the missing path inside the port's folder and
// whether the script wants a folder there (-d), or "", false.
func gameDiagPortNeededFile(script, dir string) (missing string, isDir bool) {
	if dir == "" {
		return "", false
	}
	head, err := gameDiagReadHead(script)
	if err != nil {
		return "", false
	}
	lines := strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n")
	for i, line := range lines {
		m := gameDiagPortGuardRe.FindStringSubmatch(line)
		if m == nil || !gameDiagPortGuardStops(lines[i+1:]) {
			continue
		}
		kind := m[1]
		target := strings.Trim(strings.TrimSpace(m[2]), `"'`)
		trimmed := strings.TrimPrefix(strings.TrimPrefix(target, "${GAMEDIR}"), "$GAMEDIR")
		if trimmed == target || !strings.HasPrefix(trimmed, "/") {
			continue // not the port's own folder: another program's file
		}
		path := dir + trimmed
		if kind == "d" {
			if dirExists(path) {
				continue
			}
		} else if _, err := os.Stat(path); err == nil {
			continue
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		return filepath.ToSlash(rel), kind == "d"
	}
	return "", false
}

// gameDiagPortGuardStops reports whether an if block's own body prints a
// message about the game's files and exits. A block that only makes a folder
// or prints a note goes on and is no check for the game's data; neither is an
// exit in the block's else branch.
func gameDiagPortGuardStops(body []string) bool {
	depth := 1
	message, exited := false, false
	for _, raw := range body {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch {
		case line == "fi" || strings.HasPrefix(line, "fi;") || strings.HasPrefix(line, "fi ") || strings.HasPrefix(line, "fi\t"):
			depth--
			if depth == 0 {
				return message && exited
			}
		case depth == 1 && (line == "else" || strings.HasPrefix(line, "else ") || strings.HasPrefix(line, "elif ")):
			return false
		case line == "if" || strings.HasPrefix(line, "if ") || strings.HasPrefix(line, "if\t") || strings.HasPrefix(line, "if("):
			depth++
		case depth == 1 && (strings.HasPrefix(line, "echo ") || strings.HasPrefix(line, "printf ")):
			if gameDiagHasAny(strings.ToLower(line), gameDiagPortGameDataWords) {
				message = true
			}
		case depth == 1 && (line == "exit" || strings.HasPrefix(line, "exit ") || strings.HasPrefix(line, "exit;")):
			exited = true
		}
	}
	return false
}

// gameDiagPortControlLine sorts a line that names control.txt. missing: the
// script could not open control.txt itself (bash's "GreenOvercast.sh: line
// 18: /roms/ports/PortMaster/control.txt: No such file or directory",
// BusyBox's "source: can't open '…/control.txt'"). broken: control.txt was
// read, and one of its own lines could not open a file in PortMaster's folder
// (device_info.txt, funcs.txt). A line of control.txt that could not open
// anything else — TRIMUI_EX's ex_config — is neither: PortMaster was found.
// gameDiagPortRetroArchDetail says what to do about a port that started a
// RetroArch the firmware does not keep where its script looks. JukaHub gives
// such a port the card's RetroArch in its launch's own mount namespace
// (portmaster_retroarch.go), so a card that has one needs only a new start.
func gameDiagPortRetroArchDetail(path string) string {
	if bin := portRetroArchBin(); bin != "" {
		return "Its script starts " + path + ", where a custom firmware keeps its RetroArch; this firmware has none there. " +
			"The card's RetroArch (" + bin + ") is what JukaHub gives a port at " + portRetroArchPath +
			" when it starts one — start the port again, and if its JukaHub log says the same, attach it to a bug report."
	}
	return "Its script starts " + path + ", where a custom firmware keeps its RetroArch; this firmware has none there, " +
		"and the card has no RetroArch to give it. Install RetroArch (Emulators → RetroArch, or Get more cores), then start the port again."
}

func gameDiagPortControlLine(line, lower string) (missing, broken bool) {
	if !strings.Contains(lower, "control.txt") || !gameDiagHasAny(lower, gameDiagPortControlMissWords) {
		return false, false
	}
	if !strings.EqualFold(filepath.Base(gameDiagPortLineFile(line)), "control.txt") {
		return true, false
	}
	m := gameDiagPortMissingObjRe.FindStringSubmatch(line)
	if m == nil {
		return false, false
	}
	// Shell paths, so slashes on every OS.
	obj := strings.Trim(strings.TrimSpace(m[2]), `'"`)
	i := strings.LastIndexByte(m[1], '/')
	if i < 0 || !strings.HasPrefix(obj, "/") {
		return false, false
	}
	return false, strings.HasPrefix(obj, m[1][:i+1])
}

// gameDiagPortPulseSymlink reports PulseAudio's client library failing to
// link its per-user runtime folder into /tmp:
//
//	Failed to symlink …/conf//pulse/<id>-runtime to /tmp/pulse-…: Operation not permitted
//
// A port's launch gives SDL the ALSA driver (SDL_AUDIODRIVER=alsa) and the
// game's sound comes through ALSA, so PulseAudio is not in play; the line
// appears in launches whose sound works. It is not a cause and not the game's
// own account of what happened (JH-V4AXSJ, JH-TCCM73: the card named this line
// as the error a port stopped on).
func gameDiagPortPulseSymlink(line string) bool {
	lower := strings.ToLower(line)
	return strings.Contains(lower, "symlink") && strings.Contains(lower, "pulse")
}

// gameDiagPortHarmless reports a line that changes nothing for the game: on
// a card without TRIMUI_EX, under a working bash, PortMaster's TrimUI
// control.txt cannot source ex_config and goes on; PulseAudio's refused /tmp
// link; games that log an optional mapping file they could not load and go on
// with built-in controls; and commands no port needs (gameDiagPortHarmlessCmds:
// its splash tool, setterm). Such a line is no cause, no missing file and
// nothing the card shows.
func gameDiagPortHarmless(line string) bool {
	lower := strings.ToLower(line)
	// The firmware's on-screen display slider (trimui_osd) is not the port's:
	// its rm and mkdir fail on every TrimUI launch (JH-SRTZ9V).
	if strings.Contains(lower, "/tmp/trimui_osd/") {
		return true
	}
	if gameDiagPortPulseSymlink(line) {
		return true
	}
	// OpenBlok logs this when its optional gamecontrollerdb file is missing and
	// goes on with its default mappings (JH-UZEDGW).
	if strings.Contains(lower, "failed to load gamepad mappings") {
		return true
	}
	if gameDiagPortEngineConfigRe.MatchString(strings.TrimSpace(line)) {
		return true
	}
	if strings.Contains(lower, "ex_config") &&
		strings.EqualFold(filepath.Base(gameDiagPortLineFile(line)), "control.txt") {
		return true
	}
	ms := gameDiagPortCmdRe.FindAllStringSubmatch(line, -1)
	if len(ms) == 0 {
		return false
	}
	for _, m := range ms {
		if !gameDiagPortHarmlessCmds[strings.ToLower(m[1])] {
			return false
		}
	}
	return true
}

// gameDiagPortDropHarmless is lines without the gameDiagPortHarmless ones.
func gameDiagPortDropHarmless(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if !gameDiagPortHarmless(strings.TrimSpace(line)) {
			out = append(out, line)
		}
	}
	return out
}

// gameDiagPortSelfEndTitle is the card's finding for a port that ran and then
// ended by itself with nothing in its output to point at: no missing file and
// no error JukaHub knows. JH-SW7ZNV (Celeste Classic) got as far as "picked
// controller" and was gone 4 s in with exit status 0, and the card said only
// that JukaHub found nothing missing.
const gameDiagPortSelfEndTitle = "It started, then closed itself"

// gameDiagPortOwnLine is the last line in a port's log that is the port's own
// account rather than the shell's bookkeeping: not empty, not a command this
// firmware lacks (gameDiagPortHarmless), and not a "Killed" notice for the key
// mapper a port stops as it ends. "" when the log holds nothing else.
func gameDiagPortOwnLine(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || gameDiagPortJukaNote(line) ||
			gameDiagPortHarmless(line) || gameDiagPortKilledRe.MatchString(line) {
			continue
		}
		return line
	}
	return ""
}

// gameDiagPortSelfEndIssue is what the card says about a port that JukaHub did
// not stop, that ended within gameDiagQuickExit, and whose own output names no
// cause: the card opens for such a port anyway (gamediag.go), and it used to
// answer "JukaHub found nothing missing that it can check", which is about
// files rather than about why the game stopped. A port that printed its own
// line got as far as running, so the game (or the script) ended by itself —
// its own Exit control, or a stop signal from outside JukaHub — and that is
// what the card can honestly say. nil when there is nothing to say: JukaHub
// stopped it, its output names a cause, it ran past the quick-exit window, or
// it printed only the shell's own noise (a silent port is not evidence that
// its game ran).
func gameDiagPortSelfEndIssue(ran time.Duration, stopped, failed bool, issues []launchIssue, lines []string) *launchIssue {
	if stopped || failed || ran > gameDiagQuickExit+screenSettleDelay {
		return nil
	}
	if len(issues) > 0 || gameDiagPortOwnLine(lines) == "" {
		return nil
	}
	is := launchIssue{
		Level: int(gameDiagMaybe),
		Title: gameDiagPortSelfEndTitle,
		Detail: "A game that closes at once with no error of its own was told to stop, not stopped for a missing file. " +
			"Its own Exit control is the usual way (Start + Select in many ports; in some games the pad's Guide or Menu " +
			"button quits too), and a stop signal from something outside JukaHub looks the same from here. Nothing " +
			"JukaHub can check is missing. If you did not press Exit, send the log below with a bug report — " +
			"PortMaster's Discord (#port-help) can read it.",
	}
	return &is
}

// gameDiagPortPadGoneTitle is the card's finding for a game that opened a
// controller and then reported it gone before it ended by itself (JH-D8RETD).
const gameDiagPortPadGoneTitle = "It lost its controller, then closed itself"

// gameDiagPortPadGoneDetail says what the loss means and what to try. It must
// not say the loss stopped the game: the engine only closes the handle, and the
// log shows no reason for the exit that came after it.
const gameDiagPortPadGoneDetail = "The game opened its window, found its controller, and reported it gone a second later. " +
	"It then ended with nothing in its output about why. A controller is removed by whatever created it: the port's " +
	"own key mapper (its script starts PortMaster's gptokeyb, which makes an Xbox 360 pad) or the firmware's own " +
	"virtual pad. JukaHub does not touch the pad during a run — it takes it only while Select + R1, R2, L1 or L2, or " +
	"Select + Start, is held, and a take does not remove it. Start the port again. If the pad goes again, start it " +
	"once from the firmware's Ports menu: if that log says the same, the pad is being removed below JukaHub, and " +
	"that port log is for PortMaster's Discord (#port-help)."

// gameDiagPortPadGone is the game's own line saying a controller it had opened
// went away, when the same log shows it found one first (an "unplugged" line
// with no "found" before it belongs to something else). "" when there is none.
func gameDiagPortPadGone(lines []string) string {
	found, gone := false, ""
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if gameDiagPortPadFoundRe.MatchString(line) {
			found = true
			continue
		}
		if found && gameDiagPortPadGoneRe.MatchString(line) {
			gone = line
		}
	}
	return gone
}

// gameDiagPortErrorLine is the first line of a port's output that reads as a
// failure, or "". It is the launch card's last resort: when no known cause
// matched, this line is shown instead of "JukaHub found nothing missing that
// it can check" (JH-AN6U7W: `export: illegal option -f`). A line another
// finding owns (a data file's "not found") and one that changes nothing stay
// out.
func gameDiagPortErrorLine(lines []string) string {
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || gameDiagPortHarmless(line) ||
			!gameDiagHasAny(strings.ToLower(line), gameDiagPortFallbackWords) {
			continue
		}
		// `<data file>: not found` belongs to the missing-files finding.
		if ms := gameDiagPortCmdRe.FindAllStringSubmatch(line, -1); len(ms) > 0 {
			dataOnly := true
			for _, m := range ms {
				if gameDiagPortProgramName(m[1]) {
					dataOnly = false
					break
				}
			}
			if dataOnly {
				continue
			}
		}
		return line
	}
	return ""
}

// gameDiagPortNestedScript reports whether file — the one a shell error
// names — is a script the port started by its own #!/bin/bash line: not the
// port's script (nor JukaHub's temporary copy of it, jukahub-*.sh) and not a
// PortMaster *.txt the script sourced, which runs in the script's own shell.
func gameDiagPortNestedScript(file, script string) bool {
	base := filepath.Base(file)
	return file != "" && !strings.EqualFold(base, filepath.Base(script)) &&
		!strings.HasPrefix(base, "jukahub-") && !strings.HasSuffix(strings.ToLower(base), ".txt")
}

// gameDiagPortShDetail says what to do about a script that ran under BusyBox.
// file is the one the shell's error names; viaLauncher: the firmware's Ports
// launcher started the port with its own /bin/sh.
func gameDiagPortShDetail(file, script string, viaLauncher bool) string {
	if gameDiagPortBashMissing() {
		return "PortMaster's scripts need a full bash, and this firmware's /bin/bash is BusyBox. JukaHub adds one (Ubuntu's bash on its own C library) the next time a port starts with Wi-Fi on" +
			pmRuntimeErrSuffix() + "."
	}
	if viaLauncher {
		return "This firmware's Ports launcher starts every port with /bin/sh, which is BusyBox here, so the script's bash commands stop it. Choose Try it directly below: JukaHub then starts this port under the bash it supplies, and remembers that for this port only."
	}
	if gameDiagPortNestedScript(file, script) {
		return filepath.Base(file) + " was started by its own #!/bin/bash line, which on this firmware is BusyBox's sh. JukaHub gives each launch a real /bin/bash of its own when it can; this time it could not (the launch log's notes say why: portBinBash off, no mount namespace, or a failed bind). Send the log below with a bug report."
	}
	return "PortMaster's scripts need a full bash, but this one ran under BusyBox's sh (the firmware's /bin/bash). If portLaunchVia is set to \"firmware\", set it back to \"auto\"; otherwise send the log below with a bug report."
}

// gameDiagPortUnsetDetail says what a script that stopped on a variable
// nothing had set needs: variable as the shell named it, line the shell's own
// report. A port's script with `set -u` ends at its first `$1`, which no
// launcher gives it (JH-ZBPUTA), and a variable PortMaster's control.txt fills
// is empty when the script never found that file.
func gameDiagPortUnsetDetail(variable, line string) string {
	name := strings.TrimPrefix(variable, "$")
	file := filepath.Base(gameDiagPortLineFile(line))
	who := "The script"
	if file != "" && !strings.EqualFold(file, "control.txt") {
		who = file
	}
	detail := who + " stopped on " + variable + ": it runs with `set -u` (nounset), which ends the script at the first variable nothing has given it. "
	switch name {
	case "1", "2", "3", "@", "*":
		detail += "A port is started the way the firmware's Ports tab starts it — with no arguments — so a script that reads its game, disc or folder as \"$1\" gets none. "
	default:
		detail += "A variable PortMaster's control.txt sets stays empty when the script never found that file. "
	}
	if name == "1" {
		return detail + "If the port is meant to be started with a game, start it from there; otherwise its script has to fill the gap (\"${1:-}\")."
	}
	return detail + "The port's own script has to fill the gap (\"${" + name + ":-}\") before it runs with `set -u`."
}

// gameDiagPortExcerpt is the card's log lines: the lines behind the findings
// first, then the other lines worth reading, at most gameDiagExcerptMax; with
// neither, the last lines the port printed.
func gameDiagPortExcerpt(evidence, excerpt, output []string) []string {
	out := make([]string, 0, gameDiagExcerptMax)
	seen := map[string]bool{}
	for _, list := range [][]string{evidence, excerpt} {
		for _, line := range list {
			line = strings.TrimSpace(line)
			// gameDiagExcerpt has cut its lines already: compare cut forms.
			if r := []rune(line); len(r) > 220 {
				line = string(r[:220]) + "…"
			}
			if line == "" || seen[line] || len(out) >= gameDiagExcerptMax {
				continue
			}
			seen[line] = true
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		out = portLastLines(output, gameDiagExcerptMax)
	}
	return out
}
