package main

// ports_nowrap.go — the ports that must start the firmware's own way.
//
// JukaHub starts a PortMaster port the way the firmware's Ports tab does,
// except for the one thing this firmware cannot do: /bin/bash here is
// BusyBox's sh, so a port script's own `#!/bin/bash` line would run under sh.
// JukaHub covers that with a mount namespace that puts its private bash over
// /bin/bash and puts that bash and its python first on PATH
// (portmaster_binbash.go, portmaster_runtime.go).
//
// A port that *checks* for that cover refuses to start in it. OldBits' games
// are the case that made this file: every OldBits launch runs lhbub (OldBits
// Hub's launcher, the same one the Hub's own menu starts), and lhbub ends at
// once with the game's own failed-start code when it finds JukaHub's
// substituted /bin/bash and private-glibc PATH instead of the firmware's
// (JH-BVDGYW: `#5532` right after `env: options=`). OldBits Hub's own menu
// gives the same script the firmware's PATH and sh, so that is the route that
// is known to work — and the one JukaHub must take for these ports. A launcher
// run that way can still refuse on a stale launch ticket (JH-YYCBS7): the
// Hub's menu asks the Hub for a fresh one before every launcher it starts,
// which JukaHub does too (hubPrep in oldbits_games.go):
//
//   - no mount namespace,
//   - the firmware's own shell (/bin/sh), not data/private-glibc/bin/bash,
//   - the firmware's own PATH, without data/private-glibc/bin and without
//     JukaHub's udevadm stand-in folder,
//   - everything else (SDL, the audio pin, the pad mapping, the card's own
//     variables) exactly as any other port gets it.
//
// Which ports: OldBits' own folder, a script that carries an OldBits marker,
// or a script that asks for it with `# jukahub: no-wrap` — the last one is the
// player's escape hatch for a port that turns out to check for a wrapped
// launch, and needs no JukaHub update.

import (
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	// oldBitsPortsDirPrefix is where OldBits' game launchers live on the card
	// (oldbits_games.go writes them there).
	oldBitsPortsDirPrefix = "/mnt/SDCARD/Ports/OldBits/"
	// oldBitsRomsDir is the folder OldBits Hub installs its games into by
	// default (next to Roms/Ports).
	oldBitsRomsDir = "/mnt/SDCARD/Roms/oldbits"
	// oldBitsCardRootGamesDir is the other folder OldBits Hub keeps its games
	// in on a card: the card's root (the Hub records it in data/games_root.txt).
	oldBitsCardRootGamesDir = "/mnt/SDCARD/oldbits"
	// portNoWrapMark is the comment a port script can carry to ask for the
	// firmware's own launch. Nothing writes it into a script: the player adds
	// it to the port's own file, and it survives a JukaHub update.
	portNoWrapMark = "jukahub: no-wrap"
	// portNativePath is the PATH the firmware's own Ports tab exports to a
	// port — launch_balanced.sh's list, which is what a port started from
	// MainUI sees and what lhbub expects.
	portNativePath = "/usr/trimui/bin:/usr/sbin:/usr/bin:/sbin:/bin:/mnt/SDCARD/System/bin"
	// portNoWrapListName is the card's own list of ports that must start the
	// firmware's own way: data/ports-nowrap.txt, one script name or path per
	// line, `#` for a comment. The player adds a port there without a JukaHub
	// update, the same escape hatch the magic comment gives from inside a
	// script (and the same shape as data/ports-direct.txt).
	portNoWrapListName = "ports-nowrap.txt"
)

// portNoWrapKnown are the ports already known to refuse JukaHub's wrapped
// launch. Each matches on the script's own name or on something the script
// runs, so a copy of the port under another folder is caught too. The evidence
// is the report that failed, and the reason goes into the port's launch log.
type portNoWrapKnown struct {
	Scripts []string // script base names, lower case
	Markers []string // text the script runs, lower case
	Why     string
}

var portNoWrapKnownList = []portNoWrapKnown{
	{
		Scripts: []string{"nfsu2.sh"},
		Markers: []string{"nfsu2.aarch64"},
		// JH-E46HXZ: through the wrapper the game ends after 4.8 s with
		// "graphics did not start" (exit 1); the same script starts the
		// firmware's own way, which is what the port's own header describes
		// ("El stock usa glibc propia desde libs/ y SDL2/Mali de
		// /usr/trimui/lib").
		Why: "NFSU2 (gl4es port): the wrapped launch's private glibc and PATH keep the game from loading its own gl4es libEGL/libGL, so it ended on \"graphics did not start\" (JH-E46HXZ) — started with the firmware's own sh and PATH, as the port runs outside JukaHub",
	},
}

// portNoWrapKnownMatch is the built-in list's answer for one script: its base
// name, or a marker in its text. Pure, so the table test is the table.
func portNoWrapKnownMatch(script, text string) (string, bool) {
	base := strings.ToLower(path.Base(filepath.ToSlash(script)))
	lower := strings.ToLower(text)
	for _, known := range portNoWrapKnownList {
		for _, name := range known.Scripts {
			if base == name {
				return known.Why, true
			}
		}
		for _, marker := range known.Markers {
			if marker != "" && strings.Contains(lower, marker) {
				return known.Why, true
			}
		}
	}
	return "", false
}

// portNoWrapListPath is data/ports-nowrap.txt on the card, or "".
func portNoWrapListPath() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, portNoWrapListName)
}

// portNoWrapListed reports whether the card's list names this script. Read once
// per launch, like the script itself.
func portNoWrapListed(script string) bool {
	path := portNoWrapListPath()
	if path == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return portNoWrapListMatches(string(data), script)
}

// portNoWrapListMatches is the list's format, pure: one entry per line, a `#`
// starts a comment, an entry matches the script's base name or any part of its
// path (so a folder entry takes a whole collection). Case is not significant,
// because the card's folders are not spelled consistently.
func portNoWrapListMatches(list, script string) bool {
	slash := strings.ToLower(filepath.ToSlash(strings.TrimSpace(script)))
	base := path.Base(slash)
	for _, line := range strings.Split(list, "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		entry := strings.ToLower(strings.TrimSpace(line))
		if entry == "" {
			continue
		}
		if entry == base {
			return true
		}
		// A folder (or a full path) entry takes everything under it; a bare
		// name matches the script's own name only, so "NFSU2.sh" does not
		// claim "NFSU2.sh.bak" or "NFSU2.sh2".
		if strings.Contains(entry, "/") && strings.Contains(slash, entry) {
			return true
		}
	}
	return false
}

// portNoWrapLaunch reports whether script must start exactly as the firmware
// starts it (see the file comment), and why — the reason goes to the port's
// launch log. Main thread.
func portNoWrapLaunch(script string) (bool, string) {
	slash := filepath.ToSlash(strings.TrimSpace(script))
	if slash == "" {
		return false, ""
	}
	if strings.HasPrefix(strings.ToLower(slash), strings.ToLower(oldBitsPortsDirPrefix)) {
		return true, "OldBits port: started with the firmware's own sh and PATH, as OldBits Hub's menu starts it (no JukaHub bash, no mount namespace)"
	}
	src, err := os.ReadFile(script)
	if err != nil {
		return false, ""
	}
	text := string(src)
	if strings.Contains(text, portNoWrapMark) {
		return true, "the script asks for it (" + portNoWrapMark + "): started with the firmware's own sh and PATH, with nothing of JukaHub's over the launch"
	}
	// The ports already known to check for a wrapped launch, then the card's
	// own list: between them, a port that breaks under the wrapper is fixed by
	// editing a text file on the card, not by waiting for a JukaHub update.
	if why, ok := portNoWrapKnownMatch(slash, text); ok {
		return true, why
	}
	if portNoWrapListed(script) {
		return true, "the card lists it in " + portNoWrapListName + ": started with the firmware's own sh and PATH, with nothing of JukaHub's over the launch"
	}
	// The Hub's own menu script mentions the games folder and the Hub's
	// variables, so the game-launcher markers below must not claim it: the
	// menu is the one port kept on the firmware's Ports launcher (ports_env.go),
	// and "Try it directly" runs it under JukaHub's bash, not BusyBox's sh.
	if oldBitsIsHubScript(script) {
		return false, ""
	}
	// A script that sets the Hub's wrapper mark is one of the Hub's own
	// launchers too: OldBits Hub's menu runs a game's launcher with
	// LBHUB_WRAP=1, and so do the scripts JukaHub writes (oldbits_games.go),
	// which the marker comment above and the ports folder catch on their own.
	for _, marker := range []string{"LBHUB_ROOT=", "LBHUB_WRAP=1"} {
		if strings.Contains(text, marker) {
			return true, "OldBits launch script (" + marker + "): started with the firmware's own sh and PATH, as OldBits Hub's menu starts it (no JukaHub bash, no mount namespace)"
		}
	}
	for _, dir := range []string{oldBitsRomsDir, oldBitsCardRootGamesDir} {
		if dirExists(dir) && strings.Contains(text, dir) {
			return true, "OldBits game (" + dir + "): started with the firmware's own sh and PATH, as OldBits Hub's menu starts it (no JukaHub bash, no mount namespace)"
		}
	}
	return false, ""
}

// portNativeEnv is a port's environment with nothing of JukaHub's added: the
// firmware's own PATH (a port started from MainUI sees exactly this), no bash
// shim, no private python and no udevadm stand-in. The audio pin and the pad
// mapping are still applied, because every port gets those (portLaunchEnv).
//
// The udevadm stand-in is the one guard this route gives up: it exists to stop
// CrossMix's WestonPack preview unmounting the card with a bare `udevadm
// trigger`, and OldBits' launcher has no such call. A port that does need it
// should not be put on this route, or should be given one that also keeps the
// firmware's PATH.
func portNativeEnv(config *Config, script string) []string {
	env := screenChildEnv(os.Environ())
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "JUKAHUB_") || key == "CLR_OPENSSL_VERSION_OVERRIDE" || key == "PATH" {
			continue
		}
		out = append(out, kv)
	}
	pin := map[string]string{"PATH": portNativePath}
	// The audio pin replaces an inherited driver instead of being appended
	// after it: one value per key (portFirmwareEnv does the same).
	for _, kv := range portLaunchEnv(config, script) {
		if key, value, ok := strings.Cut(kv, "="); ok {
			pin[key] = value
		}
	}
	return mergeGameProfileEnv(out, pin)
}

// portNativeShell is the shell the firmware's Ports tab would run a script
// with: the firmware's own /bin/sh. Only a host without /bin/sh (a test build)
// gets plain "sh".
func portNativeShell() string {
	if executableFile("/bin/sh") {
		return "/bin/sh"
	}
	return "sh"
}

// portLaunchNamespace is the mount namespace this launch gets, or nil when the
// launch must stay the firmware's own. A wrapped launch is what an OldBits game
// refuses to start in, so the two decisions are made in one place.
//
// Every PortMaster launch gets the covers, PortMaster's own menu included: the
// ports that menu starts are its children, a child inherits its mount
// namespace, and a port picked inside PortMaster started /usr/bin/retroarch on
// a firmware that keeps none and died exactly as 2048 did from the Ports tab
// (JH-46YAZX). The menu itself starts no RetroArch, so the cover costs it
// nothing; before this, master launches got the /bin/bash cover and no
// /usr/bin/retroarch, so every port started from inside PortMaster was left
// without one.
func portLaunchNamespace(config *Config, plan portLaunchPlan, binds ...pmNsBind) (*pmNsPlan, []string) {
	if plan.NoWrap {
		return nil, nil
	}
	return pmNsPrepare(config, true, binds...)
}
