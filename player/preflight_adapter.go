package main

// preflight_adapter.go — connects internal/preflight (the Launch Compatibility
// Doctor) to the app's existing diagnostics. Nothing here re-implements a
// check: the BIOS table is gameDiagBIOSTable, the loader check is
// coreLoadProblemFile (elfcompat.go), the PS2 rules are ps2Inspect, and the
// per-game files and bad dumps are the optional fields of the compatibility
// catalog (compatEntry.RequiredFiles / BadDumps).
//
// The gate is opt-in (JUKAHUB_PREFLIGHT=1) until the one-tap Fix button is
// built into the failure card; it never starts a download itself.

import (
	"context"
	"debug/elf"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"jukahub/JukaHub/internal/preflight"
)

// preflightGlibcPackID names JukaHub's glibc runtime (glibc_runtime.go), the
// pack that provides the libraries in coreSurveyRuntimeSonames.
const preflightGlibcPackID = "jukahub-glibc-runtime"

type preflightProbe struct {
	launcher  string
	coreKnown bool
}

func (p preflightProbe) BIOSGaps(req preflight.Request) []preflight.BIOSGap {
	if ps2IsSystem(req.System) {
		n := ps2Inspect(p.launcher, req.RomPath)
		if n.BIOS != "" || n.BIOSFound != "" { // a found copy is staged by the launch itself
			return nil
		}
		return []preflight.BIOSGap{{
			System:   ps2SystemName,
			Files:    []string{"a 4 MB PS2 BIOS dumped from your own console (such as SCPH-70012.bin)"},
			Where:    ps2BIOSDir(n.SysDir),
			Required: true,
		}}
	}
	var out []preflight.BIOSGap
	for _, is := range gameDiagBIOSIssues(req.System, req.RomPath, p.launcher, req.Core, p.coreKnown) {
		out = append(out, preflight.BIOSGap{
			System:   strings.TrimSuffix(strings.TrimSuffix(is.Title, " BIOS is missing"), " BIOS may be needed"),
			Files:    is.Files,
			Where:    is.Where,
			Required: is.Level != int(gameDiagMaybe),
		})
	}
	return out
}

func (p preflightProbe) CoreLoadProblem(req preflight.Request) string {
	return coreLoadProblemFile(req.CorePath, req.CorePath)
}

// MissingLibs is the ldd-style pass: every DT_NEEDED name, looked up the way
// the loader would (the binary's own run path, then the firmware's folders).
// elfcompat's load check only names well-known system libraries; a port's own
// dependencies (Luanti's libs) need the full list.
func (p preflightProbe) MissingLibs(req preflight.Request) []string {
	f, err := elf.Open(req.CorePath)
	if err != nil {
		return nil // not an ELF: the check does not apply
	}
	defer f.Close()
	needed, _ := f.ImportedLibraries()
	env := elfHostEnv([]string{filepath.Join(filepath.Dir(req.CorePath), "lib"), filepath.Join(filepath.Dir(req.CorePath), "libs")})
	dirs := append(elfRunPaths(f, filepath.Dir(req.CorePath)), env.libDirs...)
	var missing []string
	for _, lib := range needed {
		if _, state := elfFindLibrary(lib, f.Class, f.Machine, dirs); state == elfLibMissing && !elfWellKnownSystemLib(lib) {
			missing = append(missing, lib)
		}
	}
	return missing
}

func (p preflightProbe) ReplacementCore(core string) (string, bool) {
	core = normalizeCoreName(core)
	if core != "" && coreOwnBuildListed(core) {
		return core, true // JukaHub's own TrimUI build of the same core
	}
	return "", false
}

func (p preflightProbe) RuntimePackFor(lib string) (string, bool) {
	if coreSurveyRuntimeSonames[lib] {
		return preflightGlibcPackID, true
	}
	return "", false
}

func (p preflightProbe) FindElsewhere(path string) (string, bool) {
	found := gameDiagFindElsewhere(filepath.Base(path), "", filepath.Dir(path), filepath.Dir(path))
	return found, found != ""
}

func (p preflightProbe) FreeBytes(path string) (uint64, error) {
	n, err := freeBytes(path)
	if n < 0 {
		n = 0
	}
	return uint64(n), err
}

func (p preflightProbe) Writable(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".jukahub-preflight-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

func (p preflightProbe) FS() preflight.FS { return preflight.OSFS{} }

var preflightCache = preflight.NewCache()

// preflightRequestFor builds the request for a library game. The catalog
// entry (if any) supplies the optional file list and bad-dump signatures.
func preflightRequestFor(game libraryGame, launcher string) preflight.Request {
	req := preflight.Request{
		System:        game.System,
		RomPath:       game.Path,
		Runtime:       "retroarch",
		FreeSpacePath: filepath.Dir(game.Path),
		FirmwareHash:  raGlibcStamp(),
		BIOSStamp:     preflightBIOSStamp(),
	}
	if strings.Contains(launcher, "_libretro") {
		req.CorePath = launcher
		req.Core = parseCoreNameOnly(launcher)
	} else {
		req.Core = defaultCoreForSystem(game.System)
	}
	if entry, ok := matchCompatEntry(scannedROM{Path: game.Path, System: game.System}, compatCachedIndex()); ok {
		m := preflight.Manifest{RequiredFiles: entry.RequiredFiles, BadDumps: entry.BadDumps}
		req.Files = m.Resolve(filepath.Dir(game.Path))
		req.BadDumps = entry.BadDumps
	}
	return req
}

func parseCoreNameOnly(path string) string {
	name, _ := parseCoreFile(filepath.Base(path))
	return normalizeCoreName(name)
}

// preflightBIOSStamp changes when a BIOS folder's own time does, so copying a
// firmware in (the fix) misses the cache without a manual reset.
func preflightBIOSStamp() string {
	var b strings.Builder
	for _, root := range biosDoctorRoots() {
		if st, err := os.Stat(root); err == nil {
			fmt.Fprintf(&b, "%s:%d;", root, st.ModTime().UnixNano())
		}
	}
	return b.String()
}

func preflightRun(game libraryGame, launcher string) preflight.Verdict {
	d := &preflight.Doctor{Probe: preflightProbe{launcher: launcher, coreKnown: strings.Contains(launcher, "_libretro")}, Cache: preflightCache}
	return d.Run(context.Background(), preflightRequestFor(game, launcher))
}

// preflightIssues turns failed checks into the launch card's own rows: the
// exact missing file and the folder it belongs in.
func preflightIssues(v preflight.Verdict) []launchIssue {
	var out []launchIssue
	for _, c := range v.Failed() {
		level := int(gameDiagSure)
		if c.Severity != preflight.SevError {
			level = int(gameDiagMaybe)
		}
		is := launchIssue{Level: level, Title: c.Message, Where: c.Where}
		if c.Missing != "" {
			is.Files = []string{c.Missing}
		}
		out = append(out, is)
	}
	return out
}

func init() {
	gameLaunchRegisterGate(preflightLaunchGate)
}

// preflightLaunchGate holds a launch the doctor says cannot work and shows the
// reason on the launch card. Ready launches, and every launch while the gate
// is off, pass straight through.
func preflightLaunchGate(game libraryGame, launcher string) (bool, error) {
	if os.Getenv("JUKAHUB_PREFLIGHT") != "1" {
		return false, nil
	}
	v := preflightRun(game, launcher)
	s := v.Screen()
	if s.Launch {
		return false, nil
	}
	showLaunchDiagnosis(game.Title+": "+s.Title, "Checked before starting; nothing was changed.", preflightIssues(v), nil, "")
	return true, nil
}
