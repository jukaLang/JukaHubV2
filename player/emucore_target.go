package main

// emucore_target.go — the core file a launch really loads, and whether it is
// there to load.
//
// A CrossMix console folder hands a game to a stub, and the stub's loader picks
// a script (gamediag_loader.go). That script is what names the core RetroArch
// opens: `... -L /mnt/SDCARD/RetroArch/.retroarch/cores/pcsx_rearmed_libretro.so`.
// The pre-flight check used to look only for *a* build of that core somewhere in
// RetroArch's cores folders (coreActiveBinary), so a card whose script pointed
// at a path that is not there passed every check — and the launch ended in
// RetroArch's own menu drawing itself and shutting down with no core, which is
// the JH-TR9NMQ report (MTV Music Generator, exit status 1 after 1.5 s, the
// launcher's log ending at "g_defaults.path_config: ./retroarch.cfg").
//
// The functions here read the path the script itself names, say what stops that
// file being opened (there is no such file, it is empty, it is not an aarch64
// ELF shared object), and find another emulator the same config.json lists
// whose core file is present, so the launch can use that one instead of dying.

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// launchScriptCorePath is the libretro core file a launch script hands
// RetroArch: the word after -L or --libretro (or --libretro=), resolved against
// the script's own folder. "" when the script names none — a launcher that
// builds the path from a variable, or one that is not a RetroArch script, is
// left to the other checks.
func launchScriptCorePath(script string) string {
	if strings.TrimSpace(script) == "" || !regularFile(script) {
		return ""
	}
	head, err := gameDiagReadHead(script)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(head), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := shellWordFields(line)
		for i, f := range fields {
			var arg string
			switch {
			case f == "-L" || f == "--libretro":
				if i+1 < len(fields) {
					arg = fields[i+1]
				}
			case strings.HasPrefix(f, "--libretro="):
				arg = strings.TrimPrefix(f, "--libretro=")
			}
			if arg == "" {
				continue
			}
			if strings.ContainsAny(arg, "$`") {
				// Built at run time ("$CORES/$CORE.so"): this cannot know it,
				// and must not guess at it.
				return ""
			}
			switch {
			case filepath.IsAbs(arg):
				return filepath.Clean(arg)
			case strings.HasPrefix(arg, "/"):
				// The card's own POSIX path, kept as written: a check must name
				// the file the way the device has it, not this host's separators.
				return path.Clean(arg)
			default:
				return filepath.Clean(filepath.Join(filepath.Dir(script), arg))
			}
		}
	}
	return ""
}

// shellWordFields splits one line of a shell script into words the way a shell
// would for the quoting a firmware script uses: single and double quotes join
// their text into one word, and nothing else is expanded.
func shellWordFields(line string) []string {
	var out []string
	var cur strings.Builder
	inWord := false
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote, inWord = c, true
		case c == ' ' || c == '\t':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		case c == '#':
			if !inWord {
				return out
			}
			cur.WriteByte(c)
		default:
			inWord = true
			cur.WriteByte(c)
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out
}

// ELF constants for the check below: a libretro core on this device is a
// 64-bit little-endian shared object built for AArch64.
const (
	elfClass64      = 2
	elfTypeDyn      = 3
	elfMachineARM64 = 183
)

// coreFileProblem says what stops the core file at path being opened by this
// device's RetroArch, and "" when nothing readable says it cannot. It is
// positive evidence only: a path built at run time is not reported on at all.
func coreFileProblem(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return "is not on the card"
	}
	if !info.Mode().IsRegular() {
		return "is not a file"
	}
	if info.Size() == 0 {
		return "is empty (0 bytes)"
	}
	f, err := os.Open(path)
	if err != nil {
		return "cannot be read"
	}
	defer f.Close()
	var head [20]byte
	n, _ := io.ReadFull(f, head[:])
	if n < len(head) || !bytes.Equal(head[0:4], []byte("\x7fELF")) {
		if why := elfNotProgramProblem(f); why != "" {
			return why
		}
		return "is not a program this device can run"
	}
	if head[4] != elfClass64 {
		return "is a 32-bit program, and this device's RetroArch loads 64-bit cores"
	}
	if machine := binary.LittleEndian.Uint16(head[18:20]); machine != elfMachineARM64 {
		return "is built for another CPU, not this device's aarch64"
	}
	if kind := binary.LittleEndian.Uint16(head[16:18]); kind != elfTypeDyn {
		return "is not a shared library, which is what a libretro core is"
	}
	return ""
}

// launchCoreTarget is the script a launch will really run — the loader's answer
// for a stub, the launcher itself otherwise — and the core file that script
// names.
func launchCoreTarget(launcher, romPath string) (script, corePath string) {
	script = firmwareLoaderInspect(launcher, romPath)
	return script, launchScriptCorePath(script)
}

// firmwareLoaderAlternative is another emulator the same folder's config.json
// lists whose launch script names a core file that is there and loadable. It is
// what a launch uses when the emulator the loader picks cannot open its core,
// and what the card names when the launch still fails.
func firmwareLoaderAlternative(launcher, romPath string) string {
	folder := filepath.Dir(launcher)
	list, _ := firmwareLoaderEntries(emuFolderConfig(folder))
	if len(list) == 0 {
		return ""
	}
	selected := firmwareLoaderInspect(launcher, romPath)
	for _, alt := range list {
		launch := strings.TrimSpace(alt.Launch)
		if launch == "" {
			continue
		}
		path, err := resolveWithinRoot(folder, launch)
		if err != nil || !regularFile(path) {
			continue
		}
		if strings.EqualFold(filepath.Clean(path), filepath.Clean(selected)) {
			continue
		}
		corePath := launchScriptCorePath(path)
		if corePath == "" || coreFileProblem(corePath) != "" {
			continue
		}
		return path
	}
	return ""
}

// gameDiagCoreTargetIssue is the certain finding for a launch whose emulator
// names a core file that is not there (or cannot be opened): it names the full
// path, so the card says exactly what stops the start instead of "nothing
// JukaHub can check was missing".
func gameDiagCoreTargetIssue(script, corePath, problem, alternative string) launchIssue {
	title := "The core file this emulator loads cannot be opened"
	if problem == "is not on the card" {
		title = "The core file this emulator loads is not on the card"
	}
	detail := filepath.Base(script) + " starts RetroArch with this core file, and it " + problem + ": " + corePath +
		". Copy the core file there, or install it with RetroArch's core downloader."
	if alternative != "" {
		detail += " " + filepath.Base(alternative) + ", which this folder also lists, has a core file that is there, so that emulator is used for this game."
	}
	return launchIssue{
		Level:  int(gameDiagSure),
		Title:  title,
		Files:  []string{corePath},
		Where:  filepath.Dir(corePath),
		Detail: detail,
	}
}

// launchCoreFallback is the launcher a start really uses: launcher itself when
// the core file its script names is there and loadable, and another configured
// emulator's script when it is not and that one's core file is. The record
// names the swap, so the report and the card say why the game did not run the
// emulator the loader picked.
func launchCoreFallback(game libraryGame, launcher string) string {
	script, corePath := launchCoreTarget(launcher, game.Path)
	if script == "" || corePath == "" {
		return launcher
	}
	problem := coreFileProblem(corePath)
	if problem == "" {
		return launcher
	}
	alt := firmwareLoaderAlternative(launcher, game.Path)
	if alt == "" {
		return launcher
	}
	logWarn("library", "%s loads the core %s, which %s; starting %s instead",
		filepath.Base(script), corePath, problem, filepath.Base(alt))
	if rec := launchAttempt; rec != nil {
		rec.Notes = append(rec.Notes, "Started "+filepath.Base(alt)+" instead of "+filepath.Base(script)+
			": the core file "+script+" loads, "+corePath+", "+problem)
	}
	return alt
}
