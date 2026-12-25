package main

// gamediag_pocketnative.go — reading Pocket Native's own log when its launch
// stops at once.
//
// Pocket Native's engine writes its program's output to its own log —
// Pocket Native/config/manage/log.txt for the app, Pocket Native/saves/<title
// id>/log.txt for a built game — and its run script ends with status 0 after
// the program crashes. So JukaHub's port log holds only the shell's
// "Segmentation fault" line, and the launch card named only "The game crashed"
// with PortMaster's Discord as the place to take the log. Pocket Native is not
// a PortMaster port: its own log holds the reason (an engine file its own check
// found damaged, a graphics error, the kernel's lines about the fault), and
// Pocket Native's project is the place that can read it (JH-HUS4TR: its app
// segfaulted on a Smart Pro).
//
// The engine log for the launch is added to JukaHub's port log when the launch
// ends (pocketNativeDiagAppend), so the launch report carries it, and
// diagnosePort reads it too for a check made later (Why didn't it start?).

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	// pocketNativeDiagLogMaxLines bounds the engine log lines added to
	// JukaHub's port log.
	pocketNativeDiagLogMaxLines = 40
	// pocketNativeDiagLogHeadLines is how many lines from the start of a long
	// engine log are kept beside its last lines.
	pocketNativeDiagLogHeadLines = 12
	// pocketNativeDiagLineMaxRunes cuts one very long line, so it cannot push
	// the rest out of a launch report.
	pocketNativeDiagLineMaxRunes = 200
)

var (
	// pocketNativeDiagTitleRe finds the title id a game launcher passes to
	// engine/run: exec bash "$d/engine/run" 000400000011E000 (older builds:
	// pocket-native/run.sh <id>).
	pocketNativeDiagTitleRe = regexp.MustCompile(`(?:engine/run|pocket-native/run(?:\.sh)?)["']?\s+([0-9A-Fa-f]{16})\b`)
	// pocketNativeDiagEngineExitRe is the engine's record of its program
	// ending on a signal that is a crash: 128 + SIGSEGV (11), SIGILL (4),
	// SIGBUS (7) or SIGABRT (6). SIGKILL (137) is left out: that is the
	// system stopping it.
	pocketNativeDiagEngineExitRe = regexp.MustCompile(`(?i)^exit status (?:139|132|135|134)$`)
)

// pocketNativeDiagScript reports whether script is a Pocket Native launcher:
// one of its scripts, or the app's own name. Any goroutine: it reads the script.
func pocketNativeDiagScript(script string) bool {
	if strings.TrimSpace(script) == "" {
		return false
	}
	if pocketNativeLauncher(script) {
		return true
	}
	base := strings.TrimSuffix(filepath.Base(script), filepath.Ext(script))
	return strings.EqualFold(base, pocketNativeAppName)
}

// pocketNativeDiagRoot is the Pocket Native folder that holds the engine a
// launcher script starts, or "". A game's launcher sits in that folder; the
// app's "Pocket Native.sh" sits beside it. Any goroutine: it reads the card.
func pocketNativeDiagRoot(script string) string {
	if !pocketNativeDiagScript(script) {
		return ""
	}
	dir := filepath.Dir(script)
	if root := pocketNativeEngineRootIn([]string{dir}); root != "" {
		return root
	}
	// The engine folder is there but its run script is missing (a copy cut
	// short): still its folder, so its log and the engine's own damage line
	// are read.
	if pocketNativeProgramIn(dir) {
		return dir
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() && pocketNativeProgramIn(filepath.Join(dir, e.Name())) {
				return filepath.Join(dir, e.Name())
			}
		}
	}
	return ""
}

// pocketNativeDiagLogFresh reports whether path is an engine log written by
// the run that started at started (any time when started is zero). Any
// goroutine: it stats the card.
func pocketNativeDiagLogFresh(path string, started time.Time) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	if !started.IsZero() && info.ModTime().Before(started.Add(-2*time.Second)) {
		return false
	}
	return true
}

// pocketNativeDiagLogs lists the engine's logs for script's last launch: the
// app's config/manage/log.txt, or a built game's saves/<title id>/log.txt
// (and the older pocket-native/games/<title id>/data/log.txt). Logs older
// than started are from another run and are left out. Any goroutine: it reads
// the card.
func pocketNativeDiagLogs(script string, started time.Time) []string {
	root := pocketNativeDiagRoot(script)
	if root == "" {
		return nil
	}
	body, _ := gameDiagReadHead(script)
	base := strings.TrimSuffix(filepath.Base(script), filepath.Ext(script))
	var cands []string
	if strings.EqualFold(base, pocketNativeAppName) {
		cands = append(cands, filepath.Join(root, "config", "manage", "log.txt"))
		// The app starts games itself, and each writes its own log. Only a
		// launch with a known start can tell them from earlier runs. Oldest
		// first: the port log's end is what a report keeps.
		if !started.IsZero() {
			games := pocketNativeDiagLogsSince(root, started)
			for i := len(games) - 1; i >= 0; i-- {
				cands = append(cands, games[i])
			}
		}
	} else if m := pocketNativeDiagTitleRe.FindStringSubmatch(string(body)); m != nil {
		id := strings.ToUpper(m[1])
		cands = append(cands,
			filepath.Join(root, "saves", id, "log.txt"),
			filepath.Join(root, pocketNativeProgramFolder, "games", id, "data", "log.txt"))
	}
	// No log at the launcher's own path: any engine log written since the
	// launch (a game launcher named by the title ID alone, or an older one).
	if len(cands) == 0 {
		cands = pocketNativeDiagLogsSince(root, started)
	}
	var out []string
	for _, p := range cands {
		if pocketNativeDiagLogFresh(p, started) {
			out = append(out, p)
		}
	}
	return out
}

// pocketNativeDiagLogsSince finds the engine logs under root written since
// started, the newest first and at most two. Any goroutine: it reads the card.
func pocketNativeDiagLogsSince(root string, started time.Time) []string {
	type found struct {
		path string
		mod  time.Time
	}
	var logs []found
	for _, base := range []string{
		filepath.Join(root, "saves"),
		filepath.Join(root, pocketNativeProgramFolder, "games"),
	} {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			for _, rel := range []string{"log.txt", filepath.Join("data", "log.txt")} {
				p := filepath.Join(base, e.Name(), rel)
				if info, err := os.Stat(p); err == nil && pocketNativeDiagLogFresh(p, started) {
					logs = append(logs, found{p, info.ModTime()})
				}
			}
		}
	}
	sort.Slice(logs, func(i, j int) bool { return logs[i].mod.After(logs[j].mod) })
	if len(logs) > 2 {
		logs = logs[:2]
	}
	out := make([]string, 0, len(logs))
	for _, l := range logs {
		out = append(out, l.path)
	}
	return out
}

// pocketNativeDiagLabel is how the card and the port log name an engine log:
// relative to the Pocket Native folder's parent (Pocket Native/config/manage/
// log.txt on the card), falling back to the file's name.
func pocketNativeDiagLabel(script, logPath string) string {
	if root := pocketNativeDiagRoot(script); root != "" {
		if rel, err := filepath.Rel(filepath.Dir(root), logPath); err == nil &&
			rel != "." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(filepath.Base(logPath))
}

// pocketNativeDiagLines keeps the engine log's non-empty lines, at most
// limit: the head and the last lines of a longer log,
// since a crash puts the program's own words first and the kernel's lines
// last.
func pocketNativeDiagLines(all []string, limit int) []string {
	lines := make([]string, 0, len(all))
	for _, line := range all {
		line = strings.TrimRight(line, " \t\r")
		if runes := []rune(line); len(runes) > pocketNativeDiagLineMaxRunes {
			line = string(runes[:pocketNativeDiagLineMaxRunes]) + "…"
		}
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) <= limit {
		return lines
	}
	head := min(pocketNativeDiagLogHeadLines, limit/3)
	out := make([]string, 0, limit)
	out = append(out, lines[:head]...)
	out = append(out, "…")
	out = append(out, lines[len(lines)-(limit-head-1):]...)
	return out
}

// pocketNativeDiagAppend adds the end of the engine's own log for this launch
// to JukaHub's port log, under its own heading, so the launch report carries
// what Pocket Native printed beside the shell's line. It writes nothing for
// another port, or when the engine left no log. Any goroutine: it reads the
// card and appends to the port log.
func pocketNativeDiagAppend(portLog, script string, started time.Time) {
	if strings.TrimSpace(portLog) == "" || !pocketNativeDiagScript(script) {
		return
	}
	logs := pocketNativeDiagLogs(script, started)
	if len(logs) == 0 {
		return
	}
	f, err := os.OpenFile(portLog, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	// The logs share one budget, so more of them cannot crowd the report.
	limit := pocketNativeDiagLogMaxLines / len(logs)
	for _, logPath := range logs {
		lines := pocketNativeDiagLines(gameDiagReadTail(logPath, started), limit)
		if len(lines) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(f, "\n# ---- Pocket Native's own log (%s) ----\n", pocketNativeDiagLabel(script, logPath))
		for _, line := range lines {
			_, _ = fmt.Fprintln(f, line)
		}
	}
}

// pocketNativeDiagMissingEngineLine reports whether a shell line says the
// engine's run script is not beside the launcher.
func pocketNativeDiagMissingEngineLine(lower string) bool {
	if !strings.Contains(lower, "no such file") && !strings.Contains(lower, "not found") {
		return false
	}
	return strings.Contains(lower, pocketNativeEngineFolder+"/run") ||
		strings.Contains(lower, pocketNativeProgramFolder+"/run")
}

// pocketNativeDiagDamagedLine reports whether Pocket Native's own check said
// one of its engine files is damaged.
func pocketNativeDiagDamagedLine(lower string) bool {
	return strings.Contains(lower, "is damaged, copy the engine folder")
}

// gameDiagPocketNativeCrashDetail is what the card says about a Pocket Native
// program that stopped with a crash. Pocket Native is not a PortMaster port,
// so PortMaster's Discord cannot read its log: its own log and its project are
// named instead.
func gameDiagPocketNativeCrashDetail(script string) string {
	logName := "config/manage/log.txt (the app) or saves/<title id>/log.txt (a game)"
	if root := pocketNativeDiagRoot(script); root != "" {
		if base := filepath.Base(root); base != "" && base != "." {
			logName = base + "/config/manage/log.txt (the app) or " + base + "/saves/<title id>/log.txt (a game)"
		}
	}
	return "Pocket Native's program stopped with an error of its own. Its own log says how far it got and what the system reported: " +
		logName + ". Update Pocket Native to its latest build and try again; if it still stops, send that log to Pocket Native's project (github.com/whovian64/pocket-native)."
}
