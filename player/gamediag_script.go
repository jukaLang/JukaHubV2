package main

// gamediag_script.go — the launch script's own programs, checked when its
// output cannot say what exit code 127 was about.
//
// JH-3H2QK9: "Grand Theft Auto - Vice City Stories" on the PSP started through
// Emus/PPSSPP/launch_performance.sh and closed after 700 ms with exit status
// 127. The script throws its output away at once ("exec > /dev/null 2>&1")
// and again on its last line:
//
//	exec /usr/bin/python3 "$EMU_DIR/ppsspp_runner.py" performance "$@" > /dev/null 2>&1
//
// so the shell's own "not found" line never reached JukaHub's launcher log,
// and the card said it found no missing BIOS, core or game file — true, and
// no help to the player. Exit code 127 is a shell's "command not found": the
// program a script starts is not on the card, or one that program starts next
// is not. On this card the script's line names /usr/bin/python3, which the
// firmware may not have; JukaHub does not assume it: it looks.
//
// A shell script that ends in 127 can be read itself, so JukaHub reads it:
// the top-level commands the script runs by path (absolute, ./ or ../), the
// programs after "exec", "env" and the like, and a script handed to sh are
// looked for on the card. A missing one becomes the finding the empty log
// could not give (gameDiagSure when the exit status was 127). The card also
// says when the script sends its output to /dev/null, so "wrote nothing
// useful to its log" no longer stands without an answer. Commands inside
// if/case/for/while blocks or function bodies, after && / ||, and a string
// given to "sh -c" are not read: they run only when something else says so,
// and a program a script keeps as an option is not a broken start. Names
// looked up on PATH and paths built from variables are not guessed at. When
// no named program is missing and the exit status was 127, a likely finding
// explains what 127 means and what JukaHub could not check.
//
// JH-CDTFPF: JukaHub's own PPSSPP launcher (jukahub-ppsspp.sh) exited 127 on a
// Smart Pro after its PPSSPP 1.20.3 build crashed in the first second (status
// 139, SIGSEGV) and the script handed the start to the firmware's PPSSPP
// launcher, Emus/PPSSPP/launch_performance.sh, which again hid its 127 behind
// /dev/null. The card said nothing was wrong. Now the launcher's own notes
// ("jukahub-ppsspp: … exited with status 139 after 1s") become a certain
// finding, and the script the launcher hands over to ("exec /bin/sh
// \"$FALLBACK\"", with FALLBACK set to a literal path) is read and checked the
// same way, so the missing /usr/bin/python3 in launch_performance.sh is named
// too.
//
// Nothing here runs the script or any program in it.

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// launcherProgram is one program a shell launcher runs: Word as the script
// writes it, Path its cleaned file, Line the script line, and Arg whether the
// shell only reads the file (sh script.sh) instead of running it.
type launcherProgram struct {
	Line int
	Word string
	Path string
	Arg  bool
}

// launcherScriptBuiltins are shell words that are not programs: keywords,
// builtins and the light BusyBox applets a launcher runs as a matter of
// course. A word in this set is never taken for a program.
var launcherScriptBuiltins = map[string]bool{
	".": true, ":": true, "[": true, "alias": true, "bg": true, "break": true,
	"cd": true, "command": true, "continue": true, "echo": true, "eval": true,
	"exec": true, "exit": true, "export": true, "false": true, "fc": true,
	"fg": true, "getopts": true, "hash": true, "jobs": true, "kill": true,
	"let": true, "local": true, "printf": true, "pwd": true, "read": true,
	"readonly": true, "return": true, "set": true, "shift": true, "source": true,
	"test": true, "times": true, "trap": true, "true": true, "type": true,
	"ulimit": true, "umask": true, "unalias": true, "unset": true, "wait": true,
}

var (
	// launcherNullOutRe finds a redirect that throws a line's output away:
	// "exec > /dev/null 2>&1" or "cmd > /dev/null 2>&1". A stderr-only
	// redirect ("cmd 2>/dev/null") keeps the program's own output, so it does
	// not count.
	launcherNullOutRe = regexp.MustCompile(`(?:^|\s)(?:exec\s+)?(?:1|&)?>>?\s*/dev/null\b`)
	// launcherNullOutExecRe is the one that throws the whole script's output
	// away ("exec > /dev/null 2>&1"); it says more than a single command's.
	launcherNullOutExecRe = regexp.MustCompile(`^\s*exec\s+[0-9&]*>>?\s*/dev/null\b`)
	// launcherFuncDefRe finds a shell function definition ("name() {").
	launcherFuncDefRe = regexp.MustCompile(`^\s*(?:function\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*\(\s*\)`)
	// launcherAssignRe finds a VAR=value word in front of a command.
	launcherAssignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	// launcherIdentRe is a plain shell variable name.
	launcherIdentRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// launcherPpssppExitRe reads the note JukaHub's own PPSSPP launcher
	// writes when its build exits early: "PPSSPP 1.20.3 exited with status
	// 139 after 1s: …" (after "firmware PPSSPP: ") or "PPSSPP exited with
	// status 139 after 1s".
	launcherPpssppExitRe = regexp.MustCompile(`^(?:PPSSPP(?: ([0-9][0-9A-Za-z._-]*))? )?exited with status ([0-9]+) after ([0-9]+)s`)
)

// launcherScriptNullOutLine is the script line that sends output to
// /dev/null (0 when no line does): a line that discards the whole script's
// output ("exec > /dev/null") first, else the first line that discards one
// command's output. Pure.
func launcherScriptNullOutLine(text string) int {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if launcherNullOutExecRe.MatchString(strings.TrimRight(line, "\r")) {
			return i + 1
		}
	}
	for i, line := range lines {
		if launcherNullOutRe.MatchString(strings.TrimRight(line, "\r")) {
			return i + 1
		}
	}
	return 0
}

// launcherScriptWords splits one command into words, removing single and
// double quotes. It is not a full shell parser: the commands read here are
// the plain one-line kind a launcher runs.
func launcherScriptWords(s string) []string {
	var out []string
	var cur strings.Builder
	quote := rune(0)
	inWord := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			inWord = true
		case r == '\'' || r == '"':
			quote = r
			inWord = true
		case r == ' ' || r == '\t':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out
}

// launcherScriptPath is the file a word with a slash names, relative to dir
// (the script's folder) when it is not absolute.
func launcherScriptPath(word, dir string) string {
	w := filepath.FromSlash(word)
	if filepath.IsAbs(w) {
		return filepath.Clean(w)
	}
	return filepath.Clean(filepath.Join(dir, w))
}

// launcherScriptPrograms lists the programs text runs unconditionally at the
// top level: the first simple command of each line outside if/case/for/while
// blocks and function bodies, after leading VAR=value words and
// exec/env/nohup/setsid wrappers. Commands after && or ||, words that contain
// a variable ($…) or a redirection, and names without a slash (looked up on
// PATH at run time, which JukaHub cannot know) are skipped. dir is the
// script's folder, for relative paths. Pure apart from filepath.
func launcherScriptPrograms(text, dir string) []launcherProgram {
	lines := strings.Split(text, "\n")
	var out []launcherProgram
	depth, brace := 0, 0
	for i := 0; i < len(lines); i++ {
		lineNo := i + 1
		raw := strings.TrimRight(lines[i], "\r")
		for strings.HasSuffix(strings.TrimRight(raw, " \t"), "\\") && i+1 < len(lines) {
			raw = strings.TrimRight(strings.TrimSuffix(strings.TrimRight(raw, " \t"), "\\"), " \t") + " " +
				strings.TrimSpace(strings.TrimRight(lines[i+1], "\r"))
			i++
		}
		trim := strings.TrimSpace(raw)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if brace > 0 {
			// Inside a function body: not run at the top level.
			brace += strings.Count(trim, "{") - strings.Count(trim, "}")
			if brace < 0 {
				brace = 0
			}
			continue
		}
		if launcherFuncDefRe.MatchString(trim) {
			if d := strings.Count(trim, "{") - strings.Count(trim, "}"); d > 0 {
				brace = d
			}
			continue
		}
		open := strings.TrimLeft(trim, "{! \t")
		words := launcherScriptWords(open)
		if len(words) == 0 {
			continue
		}
		switch words[0] {
		case "if", "case", "while", "until", "for", "select":
			closers := 0
			for _, w := range words[1:] {
				if w == "fi" || w == "esac" || w == "done" {
					closers++
				}
			}
			if closers == 0 {
				depth++
			}
			continue
		case "fi", "esac", "done":
			if depth > 0 {
				depth--
			}
			continue
		case "then", "else", "elif", "do", "function":
			continue
		}
		if depth > 0 {
			continue
		}
		// The first simple command of the line only: a command after && or
		// || is guarded by the test before it.
		cmd := open
		if idx := strings.IndexAny(cmd, ";|&"); idx >= 0 {
			cmd = cmd[:idx]
		}
		words = launcherScriptWords(cmd)
		for len(words) > 0 {
			w := words[0]
			if launcherAssignRe.MatchString(w) {
				words = words[1:]
				continue
			}
			switch w {
			case "exec", "nohup", "setsid", "time":
				words = words[1:]
				continue
			case "command":
				if len(words) > 1 && (words[1] == "-v" || words[1] == "-V") {
					words = nil
				} else {
					words = words[1:]
				}
				continue
			case "env":
				words = words[1:]
				for len(words) > 0 && (strings.HasPrefix(words[0], "-") || launcherAssignRe.MatchString(words[0])) {
					words = words[1:]
				}
				continue
			}
			break
		}
		if len(words) == 0 {
			continue
		}
		w := words[0]
		if w == "" || strings.ContainsAny(w, "$`<>") {
			continue
		}
		if launcherScriptBuiltins[w] {
			continue
		}
		base := path.Base(w)
		if base == "sh" || base == "ash" || base == "bash" || base == "dash" || base == "busybox" {
			// "sh /path/script.sh": the shell reads that file. "sh -c …" is
			// a string, not a file, and is left alone.
			for j := 1; j < len(words); j++ {
				arg := words[j]
				if strings.HasPrefix(arg, "-") {
					if strings.Contains(arg[1:], "c") {
						break
					}
					continue
				}
				if strings.Contains(arg, "/") && !strings.ContainsAny(arg, "$`") {
					out = append(out, launcherProgram{Line: lineNo, Word: arg, Arg: true, Path: launcherScriptPath(arg, dir)})
				}
				break
			}
			continue
		}
		if strings.Contains(w, "/") {
			out = append(out, launcherProgram{Line: lineNo, Word: w, Path: launcherScriptPath(w, dir)})
		}
	}
	return out
}

// launcherProgramProblem says what is wrong with p on this card: "" when the
// program is there and runnable, else a phrase the finding uses.
func launcherProgramProblem(p launcherProgram) string {
	info, err := os.Stat(p.Path)
	switch {
	case err != nil:
		return "is not on this card"
	case !info.Mode().IsRegular():
		return "is not a program file"
	case !p.Arg && !IsWindows() && info.Mode().Perm()&0o111 == 0:
		return "is there but has lost its executable mark"
	}
	return ""
}

// launcherScriptLiteral reads a shell assignment's value when it is a plain
// literal (single-quoted, or with no quotes and no expansion). ok is false for
// a value the shell builds at run time. Pure.
func launcherScriptLiteral(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		inner := v[1 : len(v)-1]
		if !strings.ContainsRune(inner, '\'') {
			return inner, true
		}
		return "", false
	}
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		inner := v[1 : len(v)-1]
		if !strings.ContainsAny(inner, "$`\"\\") {
			return inner, true
		}
		return "", false
	}
	if v == "" || strings.ContainsAny(v, " \t$`\"'\\;|&<>()") {
		return "", false
	}
	return v, true
}

// launcherScriptVars maps the variables a script sets once at its top level to
// literal values: FALLBACK='/mnt/SDCARD/Emus/PPSSPP/launch_performance.sh'. A
// value the shell builds at run time is left out. Pure.
func launcherScriptVars(text string) map[string]string {
	vars := map[string]string{}
	lines := strings.Split(text, "\n")
	depth, brace := 0, 0
	for _, raw := range lines {
		trim := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if brace > 0 {
			brace += strings.Count(trim, "{") - strings.Count(trim, "}")
			if brace < 0 {
				brace = 0
			}
			continue
		}
		if launcherFuncDefRe.MatchString(trim) {
			if d := strings.Count(trim, "{") - strings.Count(trim, "}"); d > 0 {
				brace = d
			}
			continue
		}
		open := strings.TrimLeft(trim, "{! \t")
		words := launcherScriptWords(open)
		if len(words) == 0 {
			continue
		}
		switch words[0] {
		case "if", "case", "while", "until", "for", "select":
			closers := 0
			for _, w := range words[1:] {
				if w == "fi" || w == "esac" || w == "done" {
					closers++
				}
			}
			if closers == 0 {
				depth++
			}
			continue
		case "fi", "esac", "done":
			if depth > 0 {
				depth--
			}
			continue
		case "then", "else", "elif", "do", "function":
			continue
		}
		if depth > 0 || !launcherAssignRe.MatchString(open) || strings.ContainsAny(open, ";|&<>") {
			continue
		}
		name, val, ok := strings.Cut(open, "=")
		if !ok || !launcherIdentRe.MatchString(name) {
			continue
		}
		if v, ok := launcherScriptLiteral(val); ok {
			vars[name] = v
		}
	}
	return vars
}

// launcherScriptResolveArg resolves a shell word a command receives to a
// literal path: "$VAR" or "${VAR}" through vars, or the word itself when it
// has no variable or command substitution. "" when it cannot be known. Pure.
func launcherScriptResolveArg(arg string, vars map[string]string) string {
	arg = strings.TrimSpace(arg)
	if strings.HasPrefix(arg, "$") && len(arg) > 1 && !strings.ContainsAny(arg[1:], "$`'\" \t") {
		name := arg[1:]
		if strings.HasPrefix(name, "{") && strings.HasSuffix(name, "}") {
			name = name[1 : len(name)-1]
		}
		if v, ok := vars[name]; ok {
			return v
		}
		return ""
	}
	if strings.ContainsAny(arg, "$`") {
		return ""
	}
	return arg
}

// launcherScriptFallbacks lists the script files a launcher starts with a
// shell ("sh path", "/bin/sh \"$VAR\"" with VAR set to a literal path), on
// any line including function bodies: when the launcher exits 127, the
// missing program is often in that hand-over script (JH-CDTFPF). A string
// given to "sh -c" is not a file. Pure apart from filepath.
func launcherScriptFallbacks(text, dir string) []launcherProgram {
	vars := launcherScriptVars(text)
	seen := map[string]bool{}
	var out []launcherProgram
	for i, raw := range strings.Split(text, "\n") {
		trim := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		words := launcherScriptWords(trim)
		for j := 0; j < len(words); j++ {
			w := words[j]
			if strings.ContainsAny(w, "$`") {
				continue
			}
			// Only where a command can start (not "echo sh /x.sh").
			if j > 0 {
				switch strings.Trim(words[j-1], ";&|()") {
				case "exec", "nohup", "setsid", "time", "env", "command", "then", "do", "else":
				default:
					continue
				}
			}
			switch path.Base(w) {
			case "sh", "ash", "bash", "dash", "busybox":
			default:
				continue
			}
			for k := j + 1; k < len(words); k++ {
				arg := words[k]
				if arg == "" {
					continue
				}
				if strings.HasPrefix(arg, "-") {
					if strings.Contains(arg[1:], "c") {
						break
					}
					continue
				}
				resolved := launcherScriptResolveArg(arg, vars)
				if resolved != "" && strings.Contains(resolved, "/") && !strings.ContainsAny(resolved, "$`") {
					p := launcherScriptPath(resolved, dir)
					if !seen[p] {
						seen[p] = true
						out = append(out, launcherProgram{Line: i + 1, Word: resolved, Arg: true, Path: p})
					}
				}
				break
			}
		}
	}
	return out
}

// launcherPpssppRun is what JukaHub's own PPSSPP launcher notes on stderr say
// about a run: the build's version, the exit status and seconds of a build
// that exited early, and the reason line it wrote when it handed the start to
// the firmware's PPSSPP launcher.
type launcherPpssppRun struct {
	Version  string
	Code     int
	Seconds  int
	HandOver string
}

// launcherPpssppNotes reads JukaHub's PPSSPP launcher notes ("jukahub-ppsspp:
// …") from a launch's output lines. Pure.
func launcherPpssppNotes(lines []string) launcherPpssppRun {
	var run launcherPpssppRun
	const prefix = "jukahub-ppsspp: "
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		note := strings.TrimSpace(strings.TrimPrefix(line, prefix))
		if v, ok := strings.CutPrefix(note, "start PPSSPP "); ok {
			if i := strings.IndexByte(v, ':'); i > 0 {
				run.Version = strings.TrimSpace(v[:i])
			}
			continue
		}
		if reason, ok := strings.CutPrefix(note, "firmware PPSSPP: "); ok {
			run.HandOver = reason
			note = reason
		}
		m := launcherPpssppExitRe.FindStringSubmatch(note)
		if m == nil {
			continue
		}
		if m[1] != "" {
			run.Version = m[1]
		}
		if n, err := strconv.Atoi(m[2]); err == nil {
			run.Code = n
		}
		if n, err := strconv.Atoi(m[3]); err == nil {
			run.Seconds = n
		}
	}
	return run
}

// launcherPpssppCrashIssue is the finding for JukaHub's own PPSSPP build
// exiting early (launcherPpssppNotes): certain, because the launcher noted the
// status itself. It says a build cannot run only for a quick exit on a fatal
// signal (the launcher marks a build bad and falls back then); a quick error
// exit says what the launcher does with it, and a later exit only what
// happened. script and text are the launcher's.
func launcherPpssppCrashIssue(run launcherPpssppRun, script, text string) launchIssue {
	label := "JukaHub's PPSSPP"
	if run.Version != "" {
		label += " " + run.Version
	}
	when := ""
	if run.Seconds > 0 {
		when = " after " + pluralizeCount(run.Seconds, "second", "seconds")
	}
	status := strconv.Itoa(run.Code)
	quick := run.Seconds > 0 && run.Seconds < ppssppQuickExit
	sig := run.Code - 128
	fatal := sig > 0 && gameDiagFatalSignal(sig)
	detail := label + " exited with status " + status + when + "."
	title := label + " exited with status " + status
	if fatal {
		detail = label + " exited with status " + status + when + ": " + gameDiagSignalNote(sig) + "."
		if quick {
			title = label + " crashed (signal " + strconv.Itoa(sig) + ", " + gameDiagCrashSignalName(sig) + ")"
		}
	}
	if run.HandOver != "" {
		detail += " JukaHub's launch script then handed the start to the firmware's PPSSPP launcher."
	}
	own := filepath.Base(script) == "jukahub-ppsspp.sh" || strings.Contains(text, "jukahub-ppsspp.sh")
	if own && quick {
		// The launcher exits on signals 1, 2, 9 and 15 itself and does not
		// mark the build; any other early error exit marks it bad.
		if run.Code == 129 || run.Code == 130 || run.Code == 137 || run.Code == 143 {
			return launchIssue{Level: int(gameDiagSure), Title: title, Where: filepath.Dir(script), Detail: detail}
		}
		if fatal {
			detail += " A build that crashes this early cannot run on this device; JukaHub's launcher marks it as not starting and PSP games use another PPSSPP next time."
		} else {
			detail += " JukaHub's launcher marks a build that exits with an error this early as not starting; PSP games use another PPSSPP next time."
		}
	}
	return launchIssue{
		Level:  int(gameDiagSure),
		Title:  title,
		Where:  filepath.Dir(script),
		Detail: detail,
	}
}

// launcherPpssppHandOverIssue is the finding for a run the launcher skipped or
// handed over without a PPSSPP exit status (a bad mark from an earlier run, a
// missing binary, a bind mount that failed): the launcher's own note says why.
func launcherPpssppHandOverIssue(reason, script string) launchIssue {
	title := "JukaHub's PPSSPP handed the start to the firmware's PPSSPP"
	detail := "JukaHub's PPSSPP launcher handed the start to the firmware's PPSSPP launcher."
	switch {
	case strings.HasPrefix(reason, "this build did not start last time"):
		title = "JukaHub's PPSSPP is marked as not starting here"
		detail = "JukaHub's PPSSPP launcher skipped its own build because its last early start failed, and handed the start to the firmware's PPSSPP launcher."
	case reason == "the PPSSPP binary is missing":
		title = "JukaHub's PPSSPP program is missing"
		detail = "JukaHub's own PPSSPP launcher found no PPSSPP program where it expects it, and handed the start to the firmware's PPSSPP launcher."
	default:
		detail += " It said: " + reason
	}
	return launchIssue{
		Level:  int(gameDiagSure),
		Title:  title,
		Where:  filepath.Dir(script),
		Detail: detail,
	}
}

// addLauncherScriptIssue reads the shell launcher behind a quick exit and
// adds what the script itself says: a program it runs by path that is not on
// the card (Sure when the exit status was 127), the same in a script the
// launcher hands the start over to ("exec /bin/sh \"$FALLBACK\""), or, with no
// such program and status 127, the likely explanation of what 127 means and
// why the log was empty. On JukaHub's own PPSSPP launcher its notes also say
// when the PPSSPP build itself exited early, which is a certain finding even
// when the hand-over launcher's 127 is what JukaHub saw (JH-CDTFPF). code is
// the exit status (127 for "command not found"); -1 is a check before any
// launch (the "Check why it won't start" options row).
func (d *gameDiagLaunch) addLauncherScriptIssue(report *gameDiagReport, code int) {
	if d == nil || report == nil || d.port != "" || d.stopped || code == 0 {
		return
	}
	launcher := strings.TrimSpace(d.launcher)
	if launcher == "" || !launcherShellScript(launcher) {
		return
	}
	script := firmwareLoaderInspect(launcher, d.game.Path)
	if script == "" {
		script = launcher
	}
	for _, is := range report.Issues {
		// A certain finding from the emulator's output (or the files) is
		// already the answer; a script guess must not stand beside it.
		if code == 127 && is.Level == int(gameDiagSure) {
			return
		}
		if strings.Contains(is.Title, "could not find") {
			return
		}
	}
	head, err := gameDiagReadHead(script)
	if err != nil || bytes.HasPrefix(head, []byte("\x7fELF")) || bytes.IndexByte(head, 0) >= 0 {
		// Gone, unreadable or a program, not a shell script JukaHub can read.
		return
	}
	text := string(head)
	outLine := launcherScriptNullOutLine(text)
	dir := filepath.Dir(script)
	for _, p := range launcherScriptPrograms(text, dir) {
		problem := launcherProgramProblem(p)
		if problem == "" {
			continue
		}
		report.Issues = append(report.Issues, launcherScriptMissingIssue(script, p, problem, outLine, code))
		sort.SliceStable(report.Issues, func(i, j int) bool { return report.Issues[i].Level < report.Issues[j].Level })
		return
	}
	added := false
	// JukaHub's own PPSSPP launcher writes on stderr when its build exited
	// early and when it handed the start to the firmware's PPSSPP launcher.
	// The launcher's own log comes first: a library game's report may carry
	// another log's excerpt.
	lines := gameDiagReadTail(d.outPath, time.Time{})
	if len(lines) == 0 {
		lines = report.LogLines
	}
	switch run := launcherPpssppNotes(lines); {
	case run.Code != 0:
		report.Issues = append(report.Issues, launcherPpssppCrashIssue(run, script, text))
		added = true
	case run.HandOver != "":
		report.Issues = append(report.Issues, launcherPpssppHandOverIssue(run.HandOver, script))
		added = true
	}
	// A wrapper hands the start over to another script ("exec /bin/sh
	// \"$FALLBACK\""); a program that script needs is what exit 127 is about.
	fallbackMissing := false
	fbChecked, fbOutLine := "", 0
	for _, fb := range launcherScriptFallbacks(text, dir) {
		if fb.Path == filepath.Clean(script) {
			continue
		}
		info, err := os.Stat(fb.Path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		fbHead, err := gameDiagReadHead(fb.Path)
		if err != nil || bytes.HasPrefix(fbHead, []byte("\x7fELF")) || bytes.IndexByte(fbHead, 0) >= 0 {
			continue
		}
		fbText := string(fbHead)
		fbDir := filepath.Dir(fb.Path)
		fbOut := launcherScriptNullOutLine(fbText)
		via := filepath.Base(script) + " hands the start over to " + filepath.Base(fb.Path) + " when its own emulator stops early. "
		for _, p := range launcherScriptPrograms(fbText, fbDir) {
			problem := launcherProgramProblem(p)
			if problem == "" {
				continue
			}
			report.Issues = append(report.Issues, launcherScriptMissingIssueVia(via, fb.Path, p, problem, fbOut, code))
			fallbackMissing = true
			break
		}
		if fallbackMissing {
			break
		}
		fbChecked, fbOutLine = fb.Path, fbOut
	}
	if fallbackMissing {
		added = true
	}
	if !fallbackMissing && code == 127 {
		if fbChecked != "" {
			via := filepath.Base(script) + " hands the start over to " + filepath.Base(fbChecked) + " when its own emulator stops early. "
			report.Issues = append(report.Issues, launcherScriptExit127IssueVia(via, fbChecked, fbOutLine))
		} else {
			report.Issues = append(report.Issues, launcherScriptExit127Issue(script, outLine))
		}
		added = true
	}
	if added {
		sort.SliceStable(report.Issues, func(i, j int) bool { return report.Issues[i].Level < report.Issues[j].Level })
	}
}

// launcherScriptSiblings names the other shell launchers beside script, at
// most three, for a finding that suggests trying one of them. Pure apart
// from the folder read.
func launcherScriptSiblings(script string) []string {
	entries, err := os.ReadDir(filepath.Dir(script))
	if err != nil {
		return nil
	}
	base := filepath.Base(script)
	var out []string
	for _, entry := range entries {
		name := entry.Name()
		if name == base || strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".sh") {
			continue
		}
		if info, err := entry.Info(); err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// launcherScriptMissingIssue is the finding for a program a launch script
// names by path that is missing or cannot run. Sure when the launch ended
// with 127; Likely in a check before the launch.
func launcherScriptMissingIssue(script string, p launcherProgram, problem string, outLine, code int) launchIssue {
	return launcherScriptMissingIssueVia("", script, p, problem, outLine, code)
}

// launcherScriptMissingIssueVia is launcherScriptMissingIssue with the words
// that say how the launcher reached this script (empty for the launcher
// itself); the title and the suggestion then name the hand-over script.
func launcherScriptMissingIssueVia(via, script string, p launcherProgram, problem string, outLine, code int) launchIssue {
	scriptName := filepath.Base(script)
	detail := via + scriptName + " line " + strconv.Itoa(p.Line) + " runs " + p.Word + ", which " + problem + "."
	if code == 127 {
		detail += " A shell exits with code 127 when it cannot find a program a script runs."
	} else {
		detail += " When the script reaches that line, the shell stops there with exit code 127 (command not found)."
	}
	if outLine > 0 {
		detail += " " + scriptName + " line " + strconv.Itoa(outLine) + " sends its output to /dev/null, so the shell's own message was not kept"
		if code == 127 {
			detail += " and JukaHub's launcher log stayed empty"
		}
		detail += "."
	} else if code == 127 {
		if via != "" {
			detail += " " + scriptName + " printed nothing before it stopped."
		} else {
			detail += " The launcher printed nothing before it stopped."
		}
	}
	if strings.Contains(problem, "executable mark") {
		detail += " Make the file executable again (chmod +x) or reinstall the emulator that supplies it."
	} else {
		folder := "this folder"
		if via != "" {
			folder = "that folder"
		}
		if sib := launcherScriptSiblings(script); len(sib) > 0 {
			detail += " Other launchers in " + folder + " (" + strings.Join(sib, ", ") + ") can be chosen in Game options → Emulator."
		} else {
			detail += " Choose another emulator for this console (Game options → Emulator)."
		}
		detail += " Or reinstall the emulator or the program the script needs."
	}
	title := "The launch script needs a program that is not on the card"
	if via != "" {
		title = "The fallback launch script needs a program that is not on the card"
	}
	if !strings.Contains(problem, "not on this card") {
		title = "A program the launch script runs cannot be run"
		if via != "" {
			title = "A program a fallback launch script runs cannot be run"
		}
	}
	is := launchIssue{
		Level:  int(gameDiagLikely),
		Title:  title,
		Files:  []string{p.Word},
		Where:  filepath.Dir(script),
		Detail: detail,
	}
	if code == 127 {
		is.Level = int(gameDiagSure)
	}
	logWarn("gamediag", "%s: %s", title, detail)
	return is
}

// launcherScriptExit127Issue is the finding when a shell launcher ended with
// 127 and every program it names by path is on the card: the missing command
// is looked up by name or built from a variable, and the empty log may be the
// script's own doing.
func launcherScriptExit127Issue(script string, outLine int) launchIssue {
	return launcherScriptExit127IssueVia("", script, outLine)
}

// launcherScriptExit127IssueVia is launcherScriptExit127Issue for a script the
// launcher handed over to (via says so; empty for the launcher itself).
func launcherScriptExit127IssueVia(via, script string, outLine int) launchIssue {
	scriptName := filepath.Base(script)
	detail := via + "A shell exits with code 127 when it cannot find a program a script runs: a path that is not there, or a name that is not on PATH. " +
		"JukaHub checked the programs " + scriptName + " runs by path, and they are on the card, so the missing command is looked up by name or built from a variable of the script's."
	if outLine > 0 {
		detail += " " + scriptName + " line " + strconv.Itoa(outLine) + " sends its output to /dev/null, so the shell's message naming the missing command was not kept and the launcher log stayed empty."
	} else if via != "" {
		detail += " " + scriptName + " printed nothing before it stopped."
	} else {
		detail += " The launcher printed nothing before it stopped."
	}
	detail += " Open " + scriptName + " on a computer to see which command its last line runs, or start the game with another emulator (Game options → Emulator)."
	return launchIssue{
		Level:  int(gameDiagLikely),
		Title:  "The launch script stopped with exit code 127",
		Files:  []string{scriptName},
		Where:  filepath.Dir(script),
		Detail: detail,
	}
}
