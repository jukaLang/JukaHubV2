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
// one the handheld keeps in its own folders, else the one the last search
// found. "" when the card has none. Cheap enough for the main thread (a few
// stats, and the read of a binary's first bytes).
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
	if loc, ok := raLocateCached(); ok && loc.Bin != "" && executableFile(loc.Bin) {
		return loc.Bin
	}
	return ""
}

// portRetroArchWrapperText is the /usr/bin/retroarch a port gets: the card's
// RetroArch, started with HOME in its folder, as the firmware's launch scripts
// start it (the build keeps its retroarch.cfg there). The port's own folder
// stays the working directory, so a core it names relatively still resolves.
func portRetroArchWrapperText(bin string) string {
	// The script runs on the handheld, whatever a test runs on: shell paths.
	dir := filepath.ToSlash(filepath.Dir(bin))
	return "#!/bin/sh\n" +
		"# Written by JukaHub (portmaster_retroarch.go): this firmware has no\n" +
		"# /usr/bin/retroarch, so a port that starts one gets the card's.\n" +
		"ra=" + shellQuote(dir) + "\n" +
		"HOME=$ra\n" +
		"export HOME\n" +
		"exec " + shellQuote(filepath.ToSlash(bin)) + " \"$@\"\n"
}

// portRetroArchWrapper writes the wrapper for bin (named after its content, so
// a running launch never reads a rewritten file) and returns its path.
func portRetroArchWrapper(bin string) (string, error) {
	text := portRetroArchWrapperText(bin)
	sum := sha256.Sum256([]byte(text))
	dir := filepath.Join(os.TempDir(), pmTmpDirName, "retroarch-"+hex.EncodeToString(sum[:])[:12])
	path := filepath.Join(dir, "retroarch")
	if old, err := os.ReadFile(path); err == nil && string(old) == text && executableFile(path) {
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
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
	// The firmware has its own RetroArch only if /usr/bin/retroarch is a real
	// (non-symlink) executable file. A symlink, even to a working binary, is
	// not trusted: stock TrimUI keeps one that points where the launch cannot
	// reach (report JH-SGEFJ2, "/usr/bin/retroarch: No such file or
	// directory"), so the bridge replaces it with the card's RetroArch.
	if info, err := os.Lstat(portRetroArchPath); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
		// The firmware has one: a port starts it as it is.
		return pmNsAsk{}, "", false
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
	wrapper, err := portRetroArchWrapper(bin)
	if err != nil {
		return pmNsAsk{}, portRetroArchPath + ": JukaHub could not write the wrapper for the card's RetroArch: " + err.Error(), false
	}
	return pmNsAsk{
		path: portRetroArchPath,
		adds: []pmNsEntry{{name: "retroarch", to: wrapper}},
		what: portRetroArchPath,
		desc: "the card's RetroArch (" + bin + ")",
	}, portRetroArchPath + " is not on this firmware, so this launch's own mount namespace gives a port that starts it the card's RetroArch " +
		bin + " (the first line of the output below says whether that worked)", true
}
