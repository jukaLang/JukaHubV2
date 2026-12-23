package main

// gamediag_port_gamedir.go — a port whose folder is in one place while its
// script looks in another (Roms/Ports/<port> beside a script that runs from
// $directory/ports/<port>, which is Data/ports/<port> on a TrimUI).
//
// pnEnsureGameDataDir links the two, but a FAT or exFAT card takes no links.
// Such a port's launch binds the folder into its own mount namespace instead
// (portmaster_binbash.go), and when neither worked the card names the two
// folders rather than blaming the game program or the game's files
// (JH-J3UJAB, JH-J8ZT58, JH-85TCBS).

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	gameDiagPortGameDirTitle = "The port's folder is not where its script looks"
	// gameDiagPortBoundMark is in the line the launch prints once the folder
	// is bound.
	gameDiagPortBoundMark = " is bound where its script looks"
)

// gameDiagPortRuntimeGameDir is the folder a port's script will use when it
// runs: $directory is the card's Data folder on a TrimUI. "" when the script
// does not say in a form that can be read.
func gameDiagPortRuntimeGameDir(script string) string {
	head, err := gameDiagReadHead(script)
	if err != nil {
		return ""
	}
	m := gameDiagGameDirRe.FindSubmatch(head)
	if m == nil {
		return ""
	}
	value := filepath.ToSlash(string(m[1]))
	vars := gameDiagPortVars(head)
	delete(vars, "directory") // PortMaster's control.txt sets it
	if strings.Contains(value, "$") {
		value = gameDiagPortExpand(value, vars)
	}
	i := strings.LastIndex(strings.ToLower(value), "/ports/")
	if i >= 0 {
		before, rel := value[:i], strings.Trim(value[i+len("/ports/"):], "/")
		if strings.Trim(before, "/") == "$directory" || strings.Trim(before, "/") == "${directory}" {
			if rel == "" || strings.Contains(rel, "$") || strings.Contains(rel, "..") ||
				strings.TrimSpace(portMasterSDRoot) == "" {
				return ""
			}
			return filepath.Join(portMasterSDRoot, "Data", "ports", filepath.FromSlash(rel))
		}
	}
	if strings.Contains(value, "$") || !filepath.IsAbs(value) {
		return ""
	}
	return filepath.Clean(value)
}

// gameDiagPortHasContent reports whether dir holds anything but logs, which a
// failed launch leaves in a folder it made.
func gameDiagPortHasContent(dir string) bool {
	items, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, it := range items {
		name := strings.ToLower(it.Name())
		if it.IsDir() || !(strings.HasSuffix(name, ".log") || name == "log.txt") {
			return true
		}
	}
	return false
}

// gameDiagPortFolderElsewhere reports a port whose script runs from a folder
// that is missing or empty while another ports folder on the card holds it:
// wanted is where the script looks, found where the folder is.
func gameDiagPortFolderElsewhere(script string) (wanted, found string, ok bool) {
	wanted = gameDiagPortRuntimeGameDir(script)
	if wanted == "" || gameDiagPortHasContent(wanted) {
		return "", "", false
	}
	name := filepath.Base(wanted)
	// An empty folder elsewhere counts only while there is none at all where
	// the script looks, and after every folder that holds something.
	empty := ""
	for _, root := range append([]string{filepath.Dir(script)}, portRoots(portMasterSDRoot)...) {
		dir, there := gameDiagFileIn(root, name)
		if !there || !dirExists(dir) || strings.EqualFold(filepath.Clean(dir), filepath.Clean(wanted)) {
			continue
		}
		if gameDiagPortHasContent(dir) {
			return wanted, dir, true
		}
		if empty == "" {
			empty = dir
		}
	}
	if empty != "" && !dirExists(wanted) {
		return wanted, empty, true
	}
	return "", "", false
}

// gameDiagPortBound reports whether the launch's output says the folder was
// bound where the script looks.
func gameDiagPortBound(lines []string) bool {
	for _, line := range lines {
		if strings.Contains(line, gameDiagPortBoundMark) {
			return true
		}
	}
	return false
}

// gameDiagPortFolderIssue is the card's finding for the two folders.
func gameDiagPortFolderIssue(wanted, found string) launchIssue {
	return launchIssue{
		Level: int(gameDiagSure),
		Title: gameDiagPortGameDirTitle,
		Where: wanted,
		From:  []string{found},
		Detail: "The port's script looks for " + gameDiagPortCardPath(wanted) + ", but its folder is " +
			gameDiagPortCardPath(found) + ". Move that folder to " + gameDiagPortCardPath(wanted) +
			" (or reinstall the port from PortMaster), then start it again.",
	}
}

// gameDiagPortAssemblyRe is mono's line for a game program it cannot open.
var gameDiagPortAssemblyRe = regexp.MustCompile(`Cannot open assembly '([^']+)': No such file or directory`)

// gameDiagPortAssemblyFinding names where the game's own files go when mono
// could not open its program: the port's gamedata folder when it has one.
// An earlier helper's graphics error did not stop the port, so it is dropped
// (JH-V7DTW9, JH-RB3B39).
func gameDiagPortAssemblyFinding(report *gameDiagReport, output []string, script, dir string) (string, bool) {
	if dir == "" {
		return "", false
	}
	file, line := "", ""
	for _, l := range output {
		if m := gameDiagPortAssemblyRe.FindStringSubmatch(l); m != nil {
			file, line = filepath.Base(strings.ReplaceAll(m[1], `\`, "/")), strings.TrimSpace(l)
		}
	}
	if file == "" || file == "." {
		return "", false
	}
	where := dir
	if data, ok := gameDiagFileIn(dir, "gamedata"); ok && dirExists(data) {
		where = data
	}
	if _, ok := gameDiagFileIn(where, file); ok {
		return "", false // it is there: the failure is something else
	}
	name := strings.TrimSuffix(filepath.Base(script), filepath.Ext(script))
	title := gameDiagPortDataTitle(name)
	issue := launchIssue{
		Level: int(gameDiagSure),
		Title: title,
		Files: []string{file},
		Where: where,
		Detail: "The port's log says it could not open " + file + ", a file from the game itself. " +
			"Copy the game's files from a copy of the game you own into " + gameDiagPortCardPath(where) +
			", keeping the folders as they are in that copy. Start the port again when " + file + " is there.",
	}
	kept := []launchIssue{issue}
	for _, is := range report.Issues {
		if gameDiagIsPortDataTitle(is.Title) || is.Title == "Its graphics did not start" {
			continue
		}
		kept = append(kept, is)
	}
	report.Issues = kept
	return line, true
}
