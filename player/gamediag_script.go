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
	// "exec > /dev/null 2>&1" or "cmd > /dev/null 2>&1".
	launcherNullOutRe = regexp.MustCompile(`(?:^|\s)(?:exec\s+)?[0-9&]*>>?\s*/dev/null\b`)
	// launcherFuncDefRe finds a shell function definition ("name() {").
	launcherFuncDefRe = regexp.MustCompile(`^\s*(?:function\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*\(\s*\)`)
	// launcherAssignRe finds a VAR=value word in front of a command.
	launcherAssignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
)

// launcherScriptNullOutLine is the first script line that sends output to
// /dev/null (0 when no line does). Pure.
func launcherScriptNullOutLine(text string) int {
	for i, line := range strings.Split(text, "\n") {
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

// addLauncherScriptIssue reads the shell launcher behind a quick exit and
// adds what the script itself says: a program it runs by path that is not on
// the card (Sure when the exit status was 127), or, with no such program and
// status 127, the likely explanation of what 127 means and why the log was
// empty. code is the exit status (127 for "command not found"); -1 is a check
// before any launch (the "Check why it won't start" options row).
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
	if code == 127 {
		report.Issues = append(report.Issues, launcherScriptExit127Issue(script, outLine))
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
	scriptName := filepath.Base(script)
	detail := scriptName + " line " + strconv.Itoa(p.Line) + " runs " + p.Word + ", which " + problem + "."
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
		detail += " The launcher printed nothing before it stopped."
	}
	if strings.Contains(problem, "executable mark") {
		detail += " Make the file executable again (chmod +x) or reinstall the emulator that supplies it."
	} else {
		if sib := launcherScriptSiblings(script); len(sib) > 0 {
			detail += " Other launchers in this folder (" + strings.Join(sib, ", ") + ") can be chosen in Game options → Emulator."
		} else {
			detail += " Choose another emulator for this console (Game options → Emulator)."
		}
		detail += " Or reinstall the emulator or the program the script needs."
	}
	title := "The launch script needs a program that is not on the card"
	if !strings.Contains(problem, "not on this card") {
		title = "A program the launch script runs cannot be run"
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
	scriptName := filepath.Base(script)
	detail := "A shell exits with code 127 when it cannot find a program a script runs: a path that is not there, or a name that is not on PATH. " +
		"JukaHub checked the programs " + scriptName + " runs by path, and they are on the card, so the missing command is looked up by name or built from a variable of the script's."
	if outLine > 0 {
		detail += " " + scriptName + " line " + strconv.Itoa(outLine) + " sends its output to /dev/null, so the shell's message naming the missing command was not kept and the launcher log stayed empty."
	} else {
		detail += " The launcher printed nothing before it stopped."
	}
	detail += " Open the script on a computer to see which command its last line runs, or start the game with another emulator (Game options → Emulator)."
	return launchIssue{
		Level:  int(gameDiagLikely),
		Title:  "The launch script stopped with exit code 127",
		Files:  []string{scriptName},
		Where:  filepath.Dir(script),
		Detail: detail,
	}
}
