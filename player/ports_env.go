package main

// ports_env.go — how a PortMaster port is started, and with what.
//
// The aim is parity with the firmware's own Ports tab: a port started from
// JukaHub must see what it would have seen started from MainUI, because every
// port script is written for that, and PortMaster's own files decide the rest.
// So JukaHub decides very little itself:
//
//   - The environment is the firmware's (screenChildEnv: HOME, PATH and
//     LD_LIBRARY_PATH as they were before launch.sh changed them, JukaHub's
//     own library folders out of the path), not JukaHub's. JukaHub's private
//     variables (JUKAHUB_*, its .NET OpenSSL pin) are dropped.
//   - CFW_NAME, DEVICE_NAME, DEVICE_ARCH, ESUDO, SDL_GAMECONTROLLERCONFIG and
//     the display size are NOT set. A port script sources control.txt, which
//     assigns them (device_info.txt probes the firmware), so a value JukaHub
//     exported would be overwritten anyway — or, where a script only fills a
//     gap, would make PortMaster apply another firmware's mod_<CFW>.txt.
//     Westonwrap for Wine is different (wine_display.go): there JukaHub is the
//     stand-in for PortMaster and says "JukaHub" on purpose.
//   - A script under the card's Roms folder goes through the firmware's own
//     Ports launcher (the Emus/PORTS/config.json launch entry) when there is one, exactly as
//     MainUI runs it, so whatever that launcher sets up (HOME, the folder
//     PortMaster lives in, the CPU) happens here too. Settings key
//     portLaunchVia: "auto" (that), "firmware" or "direct". On a TrimUI with
//     no full bash anywhere on the firmware, "auto" runs the script directly
//     under JukaHub's bash instead, once it is there (BusyBox would run it).
//   - Run directly, the script must still find PortMaster. Port scripts look
//     in /opt/system/Tools/PortMaster, /opt/tools/PortMaster,
//     ${XDG_DATA_HOME:-$HOME/.local/share}/PortMaster, then
//     /roms/ports/PortMaster (portmaster.games packaging docs). When that
//     search would not land on a folder with control.txt, JukaHub links
//     $XDG_DATA_HOME/PortMaster (or ~/.local/share/PortMaster) to the real one
//     — the only fix that leaves the games' own save folders where the stock
//     firmware has them. Only if the link cannot be made (FAT, read-only) is
//     XDG_DATA_HOME pointed at PortMaster's parent, with the known cost that a
//     port which does not set XDG_DATA_HOME itself saves beside PortMaster
//     (minui-portmaster #172 — logged when it happens).
//   - An empty $XDG_DATA_HOME/PortMaster with no control.txt makes every
//     port die sourcing it; an empty one is removed.
//   - A bare `udevadm trigger` (CrossMix's WestonPack preview) makes TrimUI's
//     mdev unmount the SD card; ports get a udevadm on PATH
//     that skips that one call and runs the real tool for everything else.
//   - SDL's audio driver stays pinned to ALSA (portLaunchEnv, ports.go).
//   - PortMaster's libgl script and the port select the graphics libraries.
//     JukaHub does not infer an SDL EGL path from the game's gl4es folder;
//     Doom II RPG reported such a path alongside an EGL load failure, though
//     the failing file or dependency was not identified (JH-BV5NBV).
//   - A port that checks for a wrapped launch gets the firmware's own route
//     instead: no mount namespace, the firmware's /bin/sh and PATH, nothing of
//     JukaHub's over the shell (ports_nowrap.go, OldBits).
//   - data/ports.env (NAME=VALUE lines, like weston.env) wins over all of
//     this, so a device test can change a variable without a new build.
//   - Every launch writes data/gamediag/ports/<port>.log: what JukaHub chose
//     and why, then everything the script printed before it redirected its
//     own output to the port's log.txt — the part that says why a port died
//     sourcing control.txt.
//
// None of this has run on a handheld yet (notes: PORT-HW-1).

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	// portLaunchViaKey is the Custom setting: "auto", "firmware" or "direct".
	portLaunchViaKey = "portLaunchVia"
	// portDirectFileName is data/ports-direct.txt: the scripts the player
	// chose to run under JukaHub's bash from the launch card ("Try it
	// directly"), one path per line. The choice holds for those ports only.
	portDirectFileName = "ports-direct.txt"
	// portEnvFileName is data/ports.env.
	portEnvFileName = "ports.env"
	// portLogDirName is the folder under gamediag/ for the per-port logs.
	portLogDirName = "ports"
	// portLogMaxBytes caps a per-port log; a port that keeps printing past it
	// starts the file again rather than fill the card.
	portLogMaxBytes = 2 << 20
	// portLogWatchEvery paces the size check while the port runs.
	portLogWatchEvery = 20 * time.Second
	// portShimDirName holds the udevadm stand-in (tmpfs).
	portShimDirName = "jukahub-port-shims"
)

// portScriptControlDirs are the fixed places port scripts try before
// $XDG_DATA_HOME/PortMaster, in their order.
var portScriptControlDirs = []string{"/opt/system/Tools/PortMaster", "/opt/tools/PortMaster"}

// portScriptControlFallback is where a script looks last.
const portScriptControlFallback = "/roms/ports/PortMaster"

// portFirmwareEmuNames are the Emus folder names a firmware's Ports entry uses.
var portFirmwareEmuNames = []string{"PORTS", "Ports", "PORT", "ports"}

// portLaunchMode says how a port is started.
type portLaunchMode int

const (
	portLaunchDirect   portLaunchMode = iota // the script under bash
	portLaunchFirmware                       // through the firmware's Ports launcher
)

// portLaunchPlan is one port start: the command, its folder and environment,
// and the reasons, which go to the port's log.
type portLaunchPlan struct {
	Mode    portLaunchMode
	Name    string
	Args    []string
	Dir     string
	Env     []string
	Control string // the PortMaster folder the script will find ("" unknown)
	Fix     string // "", "link" or "xdg": what JukaHub did so it finds it
	// NoWrap is set for a launch that must be the firmware's own: the
	// firmware's /bin/sh and PATH, no mount namespace, no JukaHub bash over
	// /bin/bash (portNoWrapLaunch).
	NoWrap    bool
	NoWrapWhy string
	Notes     []string
}

// portLaunchVia reads the portLaunchVia setting.
func portLaunchVia(config *Config) string {
	if config != nil {
		if v, ok := customString(config.Variables.Custom, portLaunchViaKey); ok {
			switch v = strings.ToLower(strings.TrimSpace(v)); v {
			case "firmware", "direct":
				return v
			}
		}
	}
	return "auto"
}

// portDirectStorePath is data/ports-direct.txt, "" when there is no data
// folder.
func portDirectStorePath() string {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, portDirectFileName)
}

// portSameScript compares two script paths the way the card's folders do: FAT
// ignores case, and a path can be written with either separator.
func portSameScript(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// portDirectChosen reports whether the player chose this port's "Try it
// directly" on its launch card: it then runs under JukaHub's bash whatever
// portLaunchVia says, and no other port is affected.
func portDirectChosen(script string) bool {
	path := portDirectStorePath()
	if path == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if portSameScript(line, script) {
			return true
		}
	}
	return false
}

// portDirectRemember keeps the player's "Try it directly" for script alone.
func portDirectRemember(script string) error {
	path := portDirectStorePath()
	if path == "" {
		return fmt.Errorf("JukaHub's data folder is not available")
	}
	var lines []string
	if data, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if portSameScript(line, script) {
				return nil
			}
			lines = append(lines, line)
		}
	}
	lines = append(lines, filepath.ToSlash(filepath.Clean(script)))
	return AtomicWrite(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// portFirmwareLauncher is the firmware's Ports launcher for a script under
// card/Roms, or "". A script elsewhere (Ports/, Data/ports) was never run
// through it by MainUI, so it is not given one.
func portFirmwareLauncher(card, script string) string {
	card, script = strings.TrimSpace(card), strings.TrimSpace(script)
	if card == "" || script == "" {
		return ""
	}
	rel, err := filepath.Rel(card, script)
	if err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}
	top, _, ok := strings.Cut(filepath.ToSlash(rel), "/")
	if !ok || !strings.EqualFold(top, "Roms") {
		return ""
	}
	for _, name := range portFirmwareEmuNames {
		if p := portConfiguredFirmwareLauncher(filepath.Join(card, "Emus", name)); p != "" {
			return p
		}
	}
	return ""
}

// MainUI reads the launch name from config.json. Stock 1.1.0 names
// launch_balanced.sh; other cards use launch.sh. Only a simple file name in
// this Emus directory is accepted, so a malformed config cannot run a file
// elsewhere on the card.
func portConfiguredFirmwareLauncher(dir string) string {
	if raw, err := os.ReadFile(filepath.Join(dir, "config.json")); err == nil && len(raw) <= 8<<10 {
		var cfg struct {
			Launch string `json:"launch"`
		}
		if json.Unmarshal(raw, &cfg) == nil {
			name := strings.TrimSpace(cfg.Launch)
			if name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\\`) {
				if p := filepath.Join(dir, name); regularFile(p) {
					return p
				}
			}
		}
	}
	p := filepath.Join(dir, "launch.sh")
	if regularFile(p) {
		return p
	}
	return ""
}

// portScriptControlPick is the PortMaster folder a port script would pick
// with env, by the script's own search (isDir is `[ -d … ]`).
func portScriptControlPick(env []string, isDir func(string) bool) string {
	for _, d := range portScriptControlDirs {
		if isDir(d) {
			return d
		}
	}
	if base := portXDGDataBase(env); base != "" && isDir(filepath.Join(base, "PortMaster")) {
		return filepath.Join(base, "PortMaster")
	}
	return portScriptControlFallback
}

// portXDGDataBase is ${XDG_DATA_HOME:-$HOME/.local/share} in env; "" when
// neither is set.
func portXDGDataBase(env []string) string {
	if v, ok := childEnvLookup(env, "XDG_DATA_HOME"); ok && strings.TrimSpace(v) != "" {
		return v
	}
	if home, ok := childEnvLookup(env, "HOME"); ok && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".local", "share")
	}
	return ""
}

// portRealControlFolder is the installed PortMaster folder holding
// control.txt (Apps/PortMaster/PortMaster on TrimUI), or "".
func portRealControlFolder() string {
	for _, d := range westonPortMasterDirs() {
		if regularFile(filepath.Join(d, "control.txt")) {
			return d
		}
	}
	return ""
}

// portEnsureControl makes the script's own search find PortMaster (see the
// file comment). It returns env (changed only in the last-resort case), the
// folder the script will use and what was done.
func portEnsureControl(env []string) ([]string, string, string, []string) {
	var notes []string
	pick := portScriptControlPick(env, dirExists)
	if regularFile(filepath.Join(pick, "control.txt")) {
		return env, pick, "", nil
	}
	real := portRealControlFolder()
	if real == "" {
		return env, "", "", append(notes, "no PortMaster control.txt found; is PortMaster installed?")
	}
	for _, d := range portScriptControlDirs {
		if pick == d {
			// A folder that wins the search but holds no control.txt: nothing
			// later in the search can be reached by any variable.
			return env, pick, "", append(notes, pick+" exists without control.txt and wins the script's search; remove it")
		}
	}
	if base := portXDGDataBase(env); base != "" {
		link := filepath.Join(base, "PortMaster")
		if info, err := os.Lstat(link); err == nil {
			switch {
			case info.Mode()&os.ModeSymlink != 0:
				// A link that does not reach a control.txt (else the pick
				// above had it): a stale one, made for another card layout.
				_ = os.Remove(link)
			case info.IsDir():
				// Only an empty folder goes (os.Remove refuses anything else).
				if os.Remove(link) == nil {
					notes = append(notes, "removed the empty "+link+" (a port dies sourcing a control.txt that is not there)")
				}
			}
		}
		if _, err := os.Lstat(link); os.IsNotExist(err) {
			if err := os.MkdirAll(base, 0o755); err != nil {
				notes = append(notes, "cannot create "+base+": "+err.Error())
			} else if err := os.Symlink(real, link); err != nil {
				notes = append(notes, "cannot link "+link+": "+err.Error())
			} else if regularFile(filepath.Join(link, "control.txt")) {
				return env, real, "link", append(notes, "linked "+link+" -> "+real)
			} else {
				_ = os.Remove(link)
			}
		} else if err == nil {
			notes = append(notes, link+" is in the way (not empty, no control.txt)")
		}
	}
	// Last resort: games that keep XDG_DATA_HOME save beside PortMaster.
	env = mergeGameProfileEnv(env, map[string]string{"XDG_DATA_HOME": filepath.Dir(real)})
	notes = append(notes, "XDG_DATA_HOME set to "+filepath.Dir(real)+" so the script finds PortMaster; a port that does not set its own may save there")
	return env, real, "xdg", notes
}

// portBaseEnv is a port's environment: the firmware's (portFirmwareEnv) with,
// on a TrimUI, what PortMaster needs and the firmware lacks
// (portmaster_runtime.go). script is the port being started, for the mapping
// it has of its own; "" asks for JukaHub's own switches.
func portBaseEnv(config *Config, script string) []string {
	return pmRuntimeEnv(portFirmwareEnv(config, script))
}

// portFirmwareEnv is the firmware's environment for a port: screenChildEnv
// without JukaHub's own variables, plus the audio pin and the udevadm guard.
func portFirmwareEnv(config *Config, script string) []string {
	env := screenChildEnv(os.Environ())
	out := make([]string, 0, len(env)+4)
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "JUKAHUB_") || key == "CLR_OPENSSL_VERSION_OVERRIDE" {
			continue
		}
		out = append(out, kv)
	}
	// The audio pin replaces an inherited SDL_AUDIODRIVER / AUDIODEV instead
	// of being appended after it: one value per key.
	pin := map[string]string{}
	for _, kv := range portLaunchEnv(config, script) {
		if key, value, ok := strings.Cut(kv, "="); ok {
			pin[key] = value
		}
	}
	return portUdevShimEnv(mergeGameProfileEnv(out, pin))
}

// portArchName is PortMaster's architecture name for a Go architecture: a
// port that ships libraries for its device keeps them in libs.<name>
// (libs.aarch64 on the Smart Pro, libs.armhf on 32-bit ARM), and its script
// adds that folder to LD_LIBRARY_PATH with ${DEVICE_ARCH} in the name.
func portArchName(goarch string) string {
	switch goarch {
	case "arm64":
		return "aarch64"
	case "arm":
		return "armhf"
	case "amd64":
		return "x86_64"
	}
	return ""
}

// portArchLibDirName is portArchName as PortMaster's folder name.
func portArchLibDirName(goarch string) string {
	if name := portArchName(goarch); name != "" {
		return "libs." + name
	}
	return ""
}

// portArchLibDirNames are the architecture names a port's own library folders
// may use, in look-up order: the script's own ARCH and DEVICE_ARCH first (its
// export puts libs.$ARCH first on LD_LIBRARY_PATH, after the path JukaHub gave
// it), then the architecture JukaHub runs as, then the common PortMaster names
// for a script that works ARCH out at run time (ARCH=$(uname -m)). Each name
// is returned once, and only as a plain folder suffix.
func portArchLibDirNames(script string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		for _, r := range name {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
				return
			}
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, name)
	}
	if head, err := gameDiagReadHead(script); err == nil {
		vars := gameDiagPortVars(head)
		add(gameDiagPortExpand(vars["ARCH"], vars))
		add(gameDiagPortExpand(vars["DEVICE_ARCH"], vars))
	}
	add(portArchName(runtime.GOARCH))
	add("aarch64")
	add("armhf")
	add("x86_64")
	return out
}

// portLibDirsIn are the port's own library folders in look-up order for the
// architecture names given: libs.<arch> for each, then libs, then lib. With
// existingOnly, folders that are not there are left out (for LD_LIBRARY_PATH).
func portLibDirsIn(dir string, archs []string, existingOnly bool) []string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil
	}
	names := make([]string, 0, len(archs)+2)
	for _, arch := range archs {
		if arch = strings.TrimSpace(arch); arch != "" {
			names = append(names, "libs."+arch)
		}
	}
	names = append(names, "libs", "lib")
	var out []string
	seen := map[string]bool{}
	for _, name := range names {
		p := filepath.Join(dir, name)
		clean := filepath.Clean(p)
		if seen[clean] {
			continue
		}
		if existingOnly && !dirExists(p) {
			continue
		}
		seen[clean] = true
		out = append(out, p)
	}
	return out
}

// portLibDirs are the folders the port itself ships libraries in, existing
// ones only, in the order PortMaster's scripts put them on LD_LIBRARY_PATH:
// libs.<arch>, then libs, then lib. Only the architecture this JukaHub runs as
// is named: a libs.armhf beside a 64-bit port would put 32-bit copies of the
// same SONAMEs in front of the ones it needs, and the loader then fails with
// "wrong ELF class".
func portLibDirs(script string) []string {
	var archs []string
	if arch := portArchName(runtime.GOARCH); arch != "" {
		archs = []string{arch}
	}
	return portLibDirsIn(portMetaFor(script).Dir, archs, true)
}

// portLibEnv puts the port's own library folders first on env's
// LD_LIBRARY_PATH, where its script puts them before the game starts: a port
// that ships libSDL2, a codec or its engine's library must load its own copy,
// not the firmware's, and a script that never sets the path itself (some do
// not) would otherwise load the firmware's. Folders already on the path keep
// their place — the script's own export runs later and still wins — and only
// missing ones are added, ahead of the firmware's. It returns the environment
// and the folders it added, which the launch log names.
func portLibEnv(env []string, script string) ([]string, []string) {
	dirs := portLibDirs(script)
	if len(dirs) == 0 {
		return env, nil
	}
	current, _ := childEnvLookup(env, "LD_LIBRARY_PATH")
	var parts []string
	have := map[string]bool{}
	for _, part := range strings.Split(current, childEnvListSep) {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
			have[filepath.Clean(part)] = true
		}
	}
	var added []string
	for _, dir := range dirs {
		if have[filepath.Clean(dir)] {
			continue
		}
		have[filepath.Clean(dir)] = true
		added = append(added, dir)
	}
	if len(added) == 0 {
		return env, nil
	}
	value := strings.Join(append(append(make([]string, 0, len(added)+len(parts)), added...), parts...), childEnvListSep)
	return mergeGameProfileEnv(env, map[string]string{"LD_LIBRARY_PATH": value}), added
}

// portEnvDropShellVars is env without the variables that change how a shell
// behaves from outside the script: bash's own option list (SHELLOPTS), which
// every bash started from another bash inherits — a port script without a
// `set -u` of its own then ends at its first `$1` with "unbound variable" —
// its BASHOPTS, and the files BASH_ENV and ENV make it run before the port
// starts. The firmware's Ports tab starts a port from a plain sh, which has
// none of them: a port gets the same from JukaHub (report JH-ZBPUTA, a port
// that quit after 700 ms with "line 5: $1: unbound variable").
func portEnvDropShellVars(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		switch key {
		case "SHELLOPTS", "BASHOPTS", "BASH_ENV", "ENV":
			continue
		}
		out = append(out, kv)
	}
	return out
}

// portEnvOverrides reads data/ports.env; nil when there is none.
func portEnvOverrides() map[string]string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, portEnvFileName))
	if err != nil {
		return nil
	}
	env, _, bad := parseWestonEnv(string(data))
	for _, line := range bad {
		logWarn("portmaster", "%s: ignoring %q", portEnvFileName, line)
	}
	return env
}

// portBuildLaunchPlan decides how script starts. master is PortMaster's own
// app, which MainUI runs directly as an app, so it is always direct.
func portBuildLaunchPlan(config *Config, script string, master bool) portLaunchPlan {
	noWrap, noWrapWhy := portNoWrapLaunch(script)
	plan := portLaunchPlan{Env: portBaseEnv(config, script), NoWrap: noWrap, NoWrapWhy: noWrapWhy}
	if noWrap {
		// Nothing of JukaHub's in the environment: a launch that checks for one
		// (OldBits' lhbub) must see what the firmware's own Ports tab gives it.
		plan.Env = portNativeEnv(config, script)
		plan.Notes = append(plan.Notes, noWrapWhy)
	} else if !master {
		// The port's own library folders first, as its script puts them before
		// the game starts: a port that ships libSDL2 or a codec must load its
		// own copy, not the firmware's — the usual reason a port starts and
		// then cannot find a symbol or a codec (portLibEnv). PortMaster's own
		// app is left to its launch.sh, which sets its path up itself.
		var libs []string
		plan.Env, libs = portLibEnv(plan.Env, script)
		if len(libs) > 0 {
			plan.Notes = append(plan.Notes, "the port's own libraries first on LD_LIBRARY_PATH: "+strings.Join(libs, ", "))
		}
		// A library on the card that the LÖVE runtime or the port loads may
		// be there only in a build this firmware cannot load (CrossMix's
		// libmodplug.so.1 needs GLIBC_2.38, JH-8XVDH2); the bundle's copy
		// then goes ahead of it instead of after the firmware's folders.
		var codecNote string
		plan.Env, codecNote = pmCodecRepairEnv(plan.Env, libs)
		if codecNote != "" {
			plan.Notes = append(plan.Notes, codecNote)
		}
	}
	via := portLaunchVia(config)
	fw := ""
	if !master && !noWrap && via != "direct" {
		if portDirectChosen(script) {
			// The card's "Try it directly" for this port (JH-AN6U7W: OldBits
			// Hub died under the launcher's BusyBox sh). Its own line in
			// data/ports-direct.txt, so no other port changes.
			plan.Notes = append(plan.Notes, "not through the firmware's Ports launcher: \"Try it directly\" was chosen for this port, so JukaHub runs the script with its own bash")
		} else {
			fw = portFirmwareLauncher(portMasterSDRoot, script)
			if fw == "" && via == "firmware" {
				plan.Notes = append(plan.Notes, "portLaunchVia=firmware but no configured Emus/PORTS launcher for this script; running it directly")
			}
			// The launcher runs the port with a shell of its own — stock
			// TrimUI's launch_balanced.sh ends in `/bin/sh "$@"` — so a real
			// /bin/bash in this launch's mount namespace
			// (portmaster_binbash.go) never reaches a bash port script started
			// there (JH-AN6U7W: OldBits Hub's `export -f` at line 75). With no
			// real bash anywhere on the firmware that leaves BusyBox, where
			// PortMaster's scripts die at once: run it directly instead, under
			// the bash JukaHub supplies (portmaster_runtime.go), once it is
			// there.
			// OldBits Hub is the one port kept on that launcher: it starts from
			// MainUI's Ports entry (the same launch.sh) and stopped starting on a
			// Smart Pro when the direct path took it, so its known-good route
			// stays unless the player chose "Try it directly" for it above.
			oldBits := strings.EqualFold(filepath.Base(script), oldBitsHubScriptName)
			if fw != "" && via == "auto" && pmFirmwareHasNoBash() && privateGlibcBashReady() && !oldBits {
				plan.Notes = append(plan.Notes, "not through the firmware's Ports launcher "+fw+": this firmware has no full bash, so JukaHub runs the script with its own")
				fw = ""
			}
			if fw != "" && oldBits {
				plan.Notes = append(plan.Notes, "OldBits Hub goes through the firmware's Ports launcher, as it does from MainUI")
			}
		}
	}
	if fw != "" {
		plan.Mode = portLaunchFirmware
		plan.Name, plan.Args = firmwareScriptCommand(fw, "sh", []string{fw, firmwareROMArg(fw, script)})
		plan.Dir = filepath.Dir(fw)
		plan.Notes = append(plan.Notes, "through the firmware's Ports launcher "+fw)
		plan.Control = portScriptControlPick(plan.Env, dirExists)
	} else {
		plan.Mode = portLaunchDirect
		if master {
			// PortMaster's own launch.sh sets its folder up itself.
			plan.Control = portRealControlFolder()
			plan.Notes = append(plan.Notes, portMasterPreflight(script)...)
		} else {
			var notes []string
			plan.Env, plan.Control, plan.Fix, notes = portEnsureControl(plan.Env)
			plan.Notes = append(plan.Notes, notes...)
		}
		plan.Name = portShell(plan.Env)
		if noWrap {
			// The firmware's own sh, not the bash JukaHub put first on PATH.
			plan.Name = portNativeShell()
		}
		plan.Args = []string{"--", script}
		plan.Dir = filepath.Dir(script)
	}
	// OldBits Hub plays its intro video before its menu unless its own
	// LB_NO_INTRO switch is set: JukaHub opens the Hub to install and remove
	// games, so the menu comes at once. data/ports.env can still set its own
	// value below, and a game started from Games → OldBits takes its own
	// launcher, which sets the switch itself.
	if env := oldBitsHubLaunchEnv(script); len(env) > 0 {
		plan.Env = mergeGameProfileEnv(plan.Env, env)
		plan.Notes = append(plan.Notes, "OldBits Hub's intro video skipped (LB_NO_INTRO=1)")
	}
	if over := portEnvOverrides(); len(over) > 0 {
		plan.Env = mergeGameProfileEnv(plan.Env, over)
		plan.Notes = append(plan.Notes, fmt.Sprintf("%s from %s", pluralizeCount(len(over), "variable", "variables"), portEnvFileName))
	}
	// LBHUB_WRAP is not taken out of an OldBits launch any more: OldBits Hub's
	// own menu sets LBHUB_WRAP=1 on a game's launcher line (OldBits Hub.sh:142),
	// and so do the scripts JukaHub writes for its games (oldbits_games.go).
	// Last, so neither JukaHub's own environment nor data/ports.env can hand a
	// port a shell's option set (portEnvDropShellVars).
	plan.Env = portEnvDropShellVars(plan.Env)
	return plan
}

// portMasterExConfig is TRIMUI_EX's settings file (CrossMix includes
// TRIMUI_EX), which PortMaster's TrimUI launch.sh sources (repohubtool PR #23,
// OS-Trimux PR #14).
const portMasterExConfig = "System/etc/ex_config"

// portMasterPreflight prepares what PortMaster's TrimUI launch.sh is reported
// to stop without — the card's Data/home and Data/ports folders, which
// JukaHub creates (empty folders, harmless) — and names what it cannot fix.
// A launch.sh that sources TRIMUI_EX's ex_config on a card without it runs as
// a patched copy on a TrimUI handheld (pmMasterLauncher).
func portMasterPreflight(launcher string) []string {
	var notes []string
	if !IsTrimuiDevice() {
		return nil
	}
	notes = append(notes, portMasterEnsureDataDirs(portMasterSDRoot)...)
	if problem := portMasterLaunchProblem(launcher); problem != "" {
		notes = append(notes, problem)
		logWarn("portmaster", "%s", problem)
	}
	return notes
}

// portMasterEnsureDataDirs creates the card's Data/home and Data/ports, which
// PortMaster's TrimUI launcher expects; the notes say what was done.
func portMasterEnsureDataDirs(sdRoot string) []string {
	var notes []string
	for _, d := range []string{filepath.Join(sdRoot, "Data", "home"), filepath.Join(sdRoot, "Data", "ports")} {
		if !dirExists(d) {
			if err := os.MkdirAll(d, 0o755); err != nil {
				notes = append(notes, "cannot create "+d+": "+err.Error())
			} else {
				notes = append(notes, "created "+d+" (PortMaster's TrimUI launcher expects it)")
			}
		}
	}
	return notes
}

// portMasterLaunchProblem is a reason launch.sh will stop at once, or "". On
// an ARM64 TrimUI the missing ex_config is handled (pmMasterLauncher).
func portMasterLaunchProblem(launcher string) string {
	if pmRuntimeApplies() || !pmLauncherReadsExConfig(launcher) {
		return ""
	}
	if regularFile(filepath.Join(portMasterSDRoot, filepath.FromSlash(portMasterExConfig))) {
		return ""
	}
	return filepath.Base(launcher) + " reads " + portMasterExConfig + ", which this firmware does not have; PortMaster may close at once"
}

// portShell is bash from the child's PATH (port scripts are bash: they use
// arrays and process substitution), else sh.
func portShell(env []string) string {
	path, _ := childEnvLookup(env, "PATH")
	for _, dir := range strings.Split(path, ":") {
		if dir = strings.TrimSpace(dir); dir == "" {
			continue
		}
		if p := filepath.Join(dir, "bash"); executableFile(p) {
			return p
		}
	}
	if p, err := exec.LookPath("bash"); err == nil && p != "" {
		return p
	}
	return "sh"
}

// portUdevadmPath is the system's udevadm, or "".
func portUdevadmPath() string {
	for _, p := range []string{"/sbin/udevadm", "/bin/udevadm", "/usr/sbin/udevadm", "/usr/bin/udevadm"} {
		if executableFile(p) {
			return p
		}
	}
	return ""
}

// portUdevShimScript is the stand-in udevadm: a bare trigger (only options
// that do not narrow it — action, type, verbose, settle — so every device is
// re-announced) is skipped; a trigger with any filter or device argument,
// and everything else, runs real.
func portUdevShimScript(real string) string {
	return "#!/bin/sh\n" +
		"# Written by JukaHub for PortMaster ports: a bare `udevadm trigger` makes\n" +
		"# TrimUI's mdev unmount the SD card. Everything else runs\n" +
		"# the real udevadm.\n" +
		"if [ \"$1\" = trigger ]; then\n" +
		"  bare=1; value=0\n" +
		"  shift\n" +
		"  for a in \"$@\"; do\n" +
		"    if [ $value = 1 ]; then value=0; continue; fi\n" +
		"    case \"$a\" in\n" +
		"      -c|--action|-t|--type) value=1 ;;\n" +
		"      -c?*|--action=*|-t?*|--type=*|-v|--verbose|-n|--dry-run|-w|--settle|--wait-daemon|--wait-daemon=*|-q|--quiet) ;;\n" +
		"      *) bare=0 ;;\n" +
		"    esac\n" +
		"  done\n" +
		"  if [ $bare = 1 ]; then echo \"jukahub: skipped a bare udevadm trigger\" >&2; exit 0; fi\n" +
		"  exec " + shellQuote(real) + " trigger \"$@\"\n" +
		"fi\n" +
		"exec " + shellQuote(real) + " \"$@\"\n"
}

// portUdevShimEnv puts the udevadm stand-in first on PATH, on a TrimUI
// handheld that has udevadm. Any failure leaves env as it was.
func portUdevShimEnv(env []string) []string {
	if runtime.GOOS != "linux" || !IsTrimuiDevice() {
		return env
	}
	dir := filepath.Join(os.TempDir(), portShimDirName)
	shimmed := false
	if real := portUdevadmPath(); real != "" {
		shimmed = portWriteShim(filepath.Join(dir, "udevadm"), portUdevShimScript(real)) || shimmed
	}
	// PortMaster's control.txt calls sdl2imgshow for its splash and its
	// confirm step. A card without it failed that line as "command not found"
	// and the step was silently skipped; the stand-in keeps the launch going
	// and says in the port's log what is degraded (ports_env.go).
	if portSDLImageShowPath() == "" {
		if portWriteShim(filepath.Join(dir, "sdl2imgshow"), portSDLImageShowShimScript()) {
			shimmed = true
			logInfo("portmaster", "sdl2imgshow is not on this card: PortMaster's splash step is skipped (a note goes to the port log)")
		}
	}
	if !shimmed {
		return env
	}
	cur, _ := childEnvLookup(env, "PATH")
	next := dir
	if cur != "" {
		next += ":" + cur
	}
	return mergeGameProfileEnv(env, map[string]string{"PATH": next})
}

// portWriteShim writes one stand-in into the shim folder (rewriting it when its
// text changed) and makes it executable. false: it could not be written, and
// the folder must not go on PATH for it.
func portWriteShim(path, text string) bool {
	if old, err := os.ReadFile(path); err != nil || string(old) != text {
		if os.MkdirAll(filepath.Dir(path), 0o755) != nil || os.WriteFile(path, []byte(text), 0o755) != nil {
			return false
		}
	}
	if !executableFile(path) && os.Chmod(path, 0o755) != nil {
		return false
	}
	return true
}

// portSDLImageShowPath is the card's own sdl2imgshow, if it has one: a real
// tool is never shadowed by the stand-in.
func portSDLImageShowPath() string {
	for _, p := range []string{
		"/usr/bin/sdl2imgshow", "/usr/local/bin/sdl2imgshow", "/bin/sdl2imgshow",
		"/roms/ports/PortMaster/sdl2imgshow",
	} {
		if executableFile(p) {
			return p
		}
	}
	return ""
}

// portSDLImageShowShimScript is the stand-in sdl2imgshow: PortMaster's splash
// step is skipped, with a line in the port's log saying so, instead of the call
// dying as "command not found". Exit 0, because the step is decoration and the
// launch after it is the thing the user asked for.
func portSDLImageShowShimScript() string {
	return "#!/bin/sh\n" +
		"# Written by JukaHub for PortMaster ports: this card has no sdl2imgshow,\n" +
		"# so PortMaster's splash step is skipped and the port log says so.\n" +
		"echo \"jukahub: sdl2imgshow is not installed — PortMaster's splash/controls overlay is skipped\" >&2\n" +
		"exit 0\n"
}

// ── Per-port log ─────────────────────────────────────────────────────────

// portLogPath is data/gamediag/ports/<script name>.log ("PortMaster.log"
// for PortMaster itself), or "". Keyed by the script, so the Ports panel, the
// library and the diagnosis find the same file whatever title they show.
func portLogPath(name, script string) string {
	dir := gameDiagLogDir()
	if dir == "" {
		return ""
	}
	if name != portMasterAppName {
		if stem := strings.TrimSuffix(filepath.Base(script), filepath.Ext(script)); stem != "" && stem != "." {
			name = stem
		}
	}
	safe := sanitizeFileName(strings.TrimSpace(name))
	if len(safe) > 80 {
		safe = safe[:80]
	}
	return filepath.Join(dir, portLogDirName, safe+".log")
}

// portLogOpen empties the port's log and writes what JukaHub chose. The
// file is the child's stdout and stderr; nil when it cannot be written.
func portLogOpen(name, script string, plan portLaunchPlan) (*os.File, string) {
	path := portLogPath(name, script)
	if path == "" || os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return nil, ""
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# JukaHub port launch %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(&b, "# script: %s\n", script)
	fmt.Fprintf(&b, "# command: %s %s (in %s)\n", plan.Name, strings.Join(plan.Args, " "), plan.Dir)
	fmt.Fprintf(&b, "# PortMaster folder the script finds: %s\n", setOr(plan.Control, "(unknown)"))
	for _, key := range []string{"HOME", "XDG_DATA_HOME", "PATH", "LD_LIBRARY_PATH", "SDL_AUDIODRIVER", "AUDIODEV"} {
		v, ok := childEnvLookup(plan.Env, key)
		if !ok {
			v = "(unset)"
		}
		fmt.Fprintf(&b, "# %s=%s\n", key, v)
	}
	for _, n := range plan.Notes {
		fmt.Fprintf(&b, "# note: %s\n", n)
	}
	b.WriteString(portLogOutputMarker + "\n") // gamediag_port.go reads the output after it
	_, _ = f.WriteString(b.String())
	return f, path
}

// portLogEndPrefix starts the line JukaHub adds to a port's launch log when
// the launch ended (portLogNoteEnd); the diagnosis does not count it as the
// script's output.
const portLogEndPrefix = "# JukaHub: the launch ended"

// portLogNoteEnd adds how long the launch ran and how it ended to its log, so
// a bug report or the diagnosis can tell a launch that died at once from one
// that ran. note, when set, says what JukaHub ended after the launcher
// (portmaster_splash.go). Off the main thread.
func portLogNoteEnd(path string, waitErr error, ran time.Duration, note string) {
	if path == "" {
		return
	}
	how := "exit status 0"
	if waitErr != nil {
		how = waitErr.Error()
	}
	if note != "" {
		how += "); (" + note
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(f, "\n%s after %s (%s)\n", portLogEndPrefix, ran.Round(100*time.Millisecond), how)
	_ = f.Close()
}

// portLogWatch empties path whenever it grows past portLogMaxBytes, until
// done is closed. The child writes with O_APPEND, so it carries on at the
// new end. A nil channel is returned for an empty path (closing it is skipped
// by portLogWatchDone).
func portLogWatch(path string) chan struct{} {
	if path == "" {
		return nil
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(portLogWatchEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if info, err := os.Stat(path); err == nil && info.Size() > portLogMaxBytes {
					_ = os.Truncate(path, 0)
				}
			}
		}
	}()
	return done
}

// portLogWatchDone stops a portLogWatch.
func portLogWatchDone(done chan struct{}) {
	if done != nil {
		close(done)
	}
}
