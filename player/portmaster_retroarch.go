package main

// portmaster_retroarch.go — /usr/bin/retroarch for a port on a firmware that
// keeps none there.
//
// A PortMaster port script starts the RetroArch its `control.txt` names, and
// for a firmware it does not know by name that is /usr/bin/retroarch: 2048.sh
// line 55 stopped with "/usr/bin/retroarch: No such file or directory" on a
// stock Smart Pro 1.1.0 (report JH-SGEFJ2), and the launch card had no cause
// it knew to name. The stock firmware and JukaHub OS have no RetroArch there:
// the card's is RetroArch/ra64.trimui, the one JukaHub installs and the
// firmware's own launch scripts call.
//
// JukaHub does not write into the firmware. The launch's own mount namespace
// (portmaster_binbash.go) gets a /usr/bin that holds the firmware's own
// entries plus `retroarch`, a link to a wrapper that starts the card's
// RetroArch with HOME in its folder, the way the firmware's launch scripts run
// it (this build keeps its configs there). The firmware's /usr/bin is not
// changed, and the cover ends with the launch. A firmware whose /usr/bin
// already has a working retroarch, or that has no /usr/bin at all, is left as
// it is, and the launch log says which. The Custom setting portRetroArch:
// "off" turns it off.
//
// The program is started as `retroarch`, not as the card's file name: a port
// hands that name to its key mapper ($GPTOKEYB "retroarch", which control.txt
// turns into `gptokeyb -sudokill retroarch`), and the mapper's exit hotkey
// ends the port's program by it (`pidof`/`pgrep`/`killall retroarch`), as does
// the port script's own cleanup. A process named ra64.trimui would run but
// never be found, so the wrapper starts a link named retroarch to the card's
// binary: the kernel names the process after the file it execs.
//
// What it cannot do is make up a RetroArch: a card without one gets a line in
// the launch log and a cause on the launch card (gamediag_port.go) saying
// RetroArch is not installed, instead of "No cause JukaHub knows matched".

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

const (
	// portRetroArchKey is the Custom setting: "auto" (default) or "off".
	portRetroArchKey = "portRetroArch"
	// portRetroArchPath is where a port script looks for RetroArch on a
	// firmware control.txt does not name (the `else` branch of its CFW test).
	portRetroArchPath = "/usr/bin/retroarch"
	// portRetroArchName is the name a port expects its RetroArch to run as.
	portRetroArchName = "retroarch"
)

// portRetroArchOff reads the portRetroArch setting.
func portRetroArchOff(config *Config) bool {
	if config == nil {
		return false
	}
	v, ok := customString(config.Variables.Custom, portRetroArchKey)
	return ok && strings.EqualFold(strings.TrimSpace(v), "off")
}

// portRetroArchBin is the RetroArch a port can be given: the card's, where
// JukaHub installs one and where the firmware's launch scripts find it, else
// one in the firmware's own RetroArch folders. "" when there is none. Cheap
// enough for the main thread (a few stats, and the read of a binary's first
// bytes).
func portRetroArchBin() string {
	if dir := raGetTargetDir(); dir != "" {
		if p := raBinaryIn(dir, false); p != "" {
			return p
		}
	}
	for _, dir := range raSystemDirs {
		if p := raBinaryIn(dir, true); p != "" {
			return p
		}
	}
	return ""
}

// portRetroArchWrapperText is the /usr/bin/retroarch a port gets: the card's
// RetroArch, started with HOME in its folder, as the firmware's launch scripts
// start it (the build keeps its retroarch.cfg there), and through the link
// named retroarch, so the process carries the name the port's key mapper ends
// it by. The port's own folder stays the working directory, so a core it names
// relatively still resolves.
func portRetroArchWrapperText(bin, link string) string {
	// The script runs on the handheld, whatever a test runs on: shell paths.
	dir := filepath.ToSlash(filepath.Dir(bin))
	return "#!/bin/sh\n" +
		"# Written by JukaHub (portmaster_retroarch.go): this firmware has no\n" +
		"# /usr/bin/retroarch, so a port that starts one gets the card's, started\n" +
		"# as retroarch: the name the port gives its key mapper, which ends the\n" +
		"# program by it, as the port script's own cleanup does.\n" +
		"ra=" + shellQuote(dir) + "\n" +
		"HOME=$ra\n" +
		"export HOME\n" +
		"exec " + shellQuote(filepath.ToSlash(link)) + " \"$@\"\n"
}

// portRetroArchWrapper puts the card's RetroArch in a folder of its own with a
// link named retroarch to it, and returns the wrapper script the port's
// /usr/bin/retroarch is. Folder, link and script are named after the binary,
// so a launch that is already running never reads a rewritten file.
func portRetroArchWrapper(bin string) (string, error) {
	sum := sha256.Sum256([]byte(bin))
	dir := filepath.Join(os.TempDir(), pmTmpDirName, "retroarch-"+hex.EncodeToString(sum[:])[:12])
	link := filepath.Join(dir, portRetroArchName)
	text := portRetroArchWrapperText(bin, link)
	path := filepath.Join(dir, "run")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if to, err := os.Readlink(link); err != nil || to != bin {
		_ = os.Remove(link)
		if err := os.Symlink(bin, link); err != nil {
			return "", err
		}
	}
	if old, err := os.ReadFile(path); err == nil && string(old) == text && executableFile(path) {
		return path, nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o755); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return path, nil
}

// portRetroArchAsk is the /usr/bin/retroarch cover for a port's launch, or why
// it gets none. The note (the launch log's line) is "" when the firmware has
// its own and nothing is said about it.
func portRetroArchAsk(config *Config) (pmNsAsk, string, bool) {
	// The firmware has its own when /usr/bin/retroarch leads to a program. A
	// link that leads nowhere is not one a launch can start — stock TrimUI
	// keeps such a one, and a port died on it (report JH-SGEFJ2) — so that, and
	// no file at all, gets the card's RetroArch.
	if p, err := filepath.EvalSymlinks(portRetroArchPath); err == nil {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return pmNsAsk{}, "", false
		}
	}
	if portRetroArchOff(config) {
		return pmNsAsk{}, portRetroArchPath + " is not on this firmware and portRetroArch is off, so a port script that starts it stops", false
	}
	if !dirExists(filepath.Dir(portRetroArchPath)) {
		return pmNsAsk{}, portRetroArchPath + " is not on this firmware (there is no " + filepath.Dir(portRetroArchPath) +
			"), so a port script that starts it stops", false
	}
	bin := portRetroArchBin()
	if bin == "" {
		return pmNsAsk{}, portRetroArchPath + " is not on this firmware and the card has no RetroArch to put there: " +
			"a port script that starts it stops (install RetroArch in Emulators)", false
	}
	ask, err := portRetroArchCover(bin)
	if err != nil {
		return pmNsAsk{}, portRetroArchPath + ": JukaHub could not write the wrapper for the card's RetroArch: " + err.Error(), false
	}
	return ask, portRetroArchPath + " is not on this firmware, so this launch's own mount namespace gives a port that starts it the card's RetroArch " +
		bin + ", started as retroarch as the port's key mapper expects (the first line of the output below says whether that worked)", true
}

// portRetroArchCover is the cover that puts the card's RetroArch at
// /usr/bin/retroarch: the folder /usr/bin is the one bound, and retroarch goes
// into it. The ask must name the folder, not the file a script types —
// pmNsGroup asks pmNsRealDir whether ask.path is a folder, and with the file
// path there it said "there was nothing to cover there" and dropped the cover,
// so the launch got no mount namespace and 2048 still stopped at line 55
// (report JH-46YAZX).
func portRetroArchCover(bin string) (pmNsAsk, error) {
	wrapper, err := portRetroArchWrapper(bin)
	if err != nil {
		return pmNsAsk{}, err
	}
	return pmNsAsk{
		path: pmNsFolder(portRetroArchPath),
		adds: []pmNsEntry{{name: portRetroArchName, to: wrapper}},
		what: portRetroArchPath,
		desc: "the card's RetroArch (" + bin + ")",
	}, nil
}
