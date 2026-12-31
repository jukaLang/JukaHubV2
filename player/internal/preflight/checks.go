package preflight

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

func pass(id, msg string) Check { return Check{ID: id, OK: true, Severity: SevInfo, Message: msg} }

// 1. BIOS ---------------------------------------------------------------

func (d *Doctor) checkBIOS(_ context.Context, req Request) []Check {
	if req.System == "" {
		return nil
	}
	return d.cached("bios", req, func() []Check {
		gaps := d.Probe.BIOSGaps(req)
		if len(gaps) == 0 {
			return []Check{pass("bios", "BIOS files are in place")}
		}
		var out []Check
		for _, g := range gaps {
			files := strings.Join(g.Files, ", ")
			c := Check{
				ID:      "bios." + slug(g.System),
				Missing: files,
				Where:   g.Where,
				Fix:     &Fix{Kind: FixOpenBIOSGuide, System: g.System},
			}
			if g.Required {
				c.Severity = SevError
				c.Message = fmt.Sprintf("%s BIOS is missing: %s. Put it in %s.", g.System, files, g.Where)
			} else {
				c.Severity = SevWarn
				c.Message = fmt.Sprintf("%s BIOS may be needed: %s. Put it in %s.", g.System, files, g.Where)
			}
			for _, e := range g.Elsewhere {
				c.Message += " Found " + e + ", which this RetroArch does not read."
			}
			out = append(out, c)
		}
		return out
	})
}

// 2. Core ABI -----------------------------------------------------------

func (d *Doctor) checkCoreABI(_ context.Context, req Request) []Check {
	if req.CorePath == "" {
		return nil
	}
	return d.cached("core-abi", req, func() []Check {
		problem := d.Probe.CoreLoadProblem(req)
		switch ClassifyLoadProblem(problem) {
		case LoadOK:
			return []Check{pass("core-abi", "The core matches this firmware")}
		case LoadMissingLib:
			// The loader names a well-known library nothing here provides.
			// The adapter's library pass skips those names, so this is the
			// only place they are reported. Same ID as the libs check, so a
			// library both find is listed once (see dedupe).
			lib := missingLibName(problem)
			c := Check{ID: "libs." + lib, Severity: SevError, Missing: lib, Message: "Needs " + lib + ", which this device does not have."}
			if pack, ok := d.Probe.RuntimePackFor(lib); ok {
				c.Fix = &Fix{Kind: FixInstallRuntimePack, PackID: pack, Confirm: true}
			}
			return []Check{c}
		}
		c := Check{ID: "core-abi", Severity: SevError, Message: "The " + coreLabel(req) + " core will not load: " + problem}
		if repl, ok := d.Probe.ReplacementCore(req.Core); ok && req.Core != "" {
			c.Fix = &Fix{Kind: FixDownloadCore, CoreID: repl, Confirm: true}
		}
		return []Check{c}
	})
}

// 3. Shared libraries ---------------------------------------------------

func (d *Doctor) checkLibs(_ context.Context, req Request) []Check {
	if req.CorePath == "" {
		return nil
	}
	return d.cached("libs", req, func() []Check {
		missing := d.Probe.MissingLibs(req)
		if len(missing) == 0 {
			return []Check{pass("libs", "Every shared library resolves")}
		}
		var out []Check
		for _, lib := range missing {
			c := Check{ID: "libs." + lib, Severity: SevError, Missing: lib,
				Message: "Needs " + lib + ", which this device does not have."}
			if pack, ok := d.Probe.RuntimePackFor(lib); ok {
				c.Fix = &Fix{Kind: FixInstallRuntimePack, PackID: pack, Confirm: true}
			}
			out = append(out, c)
		}
		return out
	})
}

// 4. Game / port files --------------------------------------------------

func (d *Doctor) checkFiles(_ context.Context, req Request) []Check {
	if len(req.Files) == 0 {
		return nil
	}
	fsys := d.Probe.FS()
	var out []Check
	for _, f := range req.Files {
		info, err := fsys.Stat(f.Path)
		ok := err == nil && info.IsDir() == f.Dir && (f.Dir || info.Size() >= f.MinSize)
		if ok {
			continue
		}
		c := Check{ID: "files." + filepath.ToSlash(f.Label), Severity: SevError,
			Missing: f.Label, Where: filepath.Dir(f.Path)}
		if err == nil && !f.Dir && info.Size() < f.MinSize {
			c.Message = fmt.Sprintf("%s is only %d bytes (expected at least %d): the copy is incomplete. It belongs in %s.",
				f.Label, info.Size(), f.MinSize, c.Where)
		} else {
			c.Message = fmt.Sprintf("%s is missing. It belongs in %s.", f.Label, c.Where)
		}
		// A copy in the wrong place is the one thing a rescan can fix.
		if found, ok := d.Probe.FindElsewhere(f.Path); ok {
			c.Message += " Found a copy at " + found + "."
			c.Fix = &Fix{Kind: FixRescanROM, Path: found}
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return []Check{pass("files", "Game files are present")}
	}
	return out
}

// 5. Space and saves ----------------------------------------------------

func (d *Doctor) checkSpace(_ context.Context, req Request) []Check {
	var out []Check
	if p := req.FreeSpacePath; p != "" {
		need := req.MinFreeBytes
		if need == 0 {
			need = defaultMinFree
		}
		free, err := d.Probe.FreeBytes(p)
		switch {
		case err != nil:
			out = append(out, Check{ID: "space", Severity: SevWarn, Message: "Could not read free space on " + p + "."})
		case free < need:
			out = append(out, Check{ID: "space", Severity: SevError, Where: p,
				Message: fmt.Sprintf("Only %d MB free on %s; %d MB needed.", free>>20, p, need>>20)})
		default:
			out = append(out, pass("space", fmt.Sprintf("%d MB free", free>>20)))
		}
	}
	if dir := req.SaveDir; dir != "" {
		if err := d.Probe.Writable(dir); err != nil {
			out = append(out, Check{ID: "saves", Severity: SevError, Where: dir,
				Message: "Saves cannot be written to " + dir + ": " + err.Error()})
		} else {
			out = append(out, pass("saves", "Save folder is writable"))
		}
	}
	return out
}

// 6. Known-bad dumps ----------------------------------------------------

// maxHashBytes keeps the dump check inside the time budget: larger files are
// judged by size and the cheap heuristics only.
const maxHashBytes = 32 << 20

func (d *Doctor) checkDump(_ context.Context, req Request) []Check {
	if req.RomPath == "" {
		return nil
	}
	fsys := d.Probe.FS()
	info, err := fsys.Stat(req.RomPath)
	if err != nil {
		return []Check{{ID: "dump", Severity: SevError, Missing: filepath.Base(req.RomPath),
			Where: filepath.Dir(req.RomPath), Message: "The game file is missing.",
			Fix: &Fix{Kind: FixRescanROM, Path: req.RomPath}}}
	}
	if info.Size() == 0 {
		return []Check{{ID: "dump", Severity: SevError, Message: "The game file is empty (0 bytes): the copy failed.",
			Fix: &Fix{Kind: FixRescanROM, Path: req.RomPath}}}
	}
	if len(req.BadDumps) == 0 {
		return []Check{pass("dump", "No known-bad dump matches")}
	}
	var sum string
	if info.Size() <= maxHashBytes {
		if r, err := fsys.Open(req.RomPath); err == nil {
			h := sha1.New()
			_, cerr := io.Copy(h, r)
			r.Close()
			if cerr == nil {
				sum = hex.EncodeToString(h.Sum(nil))
			}
		}
	}
	for _, b := range req.BadDumps {
		if b.Size != 0 && b.Size != info.Size() {
			continue
		}
		if b.SHA1 != "" && !strings.EqualFold(b.SHA1, sum) {
			continue
		}
		if b.Size == 0 && b.SHA1 == "" {
			continue
		}
		return []Check{{ID: "dump", Severity: SevError, Message: "This file is a known bad dump: " + b.Reason,
			Missing: filepath.Base(req.RomPath), Where: filepath.Dir(req.RomPath),
			Fix: &Fix{Kind: FixRescanROM, Path: req.RomPath}}}
	}
	return []Check{pass("dump", "No known-bad dump matches")}
}

func coreLabel(req Request) string {
	if req.Core != "" {
		return req.Core
	}
	return filepath.Base(req.CorePath)
}

func slug(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 32
		}
		return '-'
	}, s)
}

// missingLibName pulls "libm.so.6" out of "needs libm.so.6, which this
// firmware does not have" (the first of several joined by "; ").
func missingLibName(problem string) string {
	p := strings.TrimPrefix(strings.TrimSpace(problem), "needs ")
	if i := strings.IndexAny(p, ",;"); i >= 0 {
		p = p[:i]
	}
	return strings.TrimSpace(p)
}

// dedupe keeps the first check of each ID, preferring a failure over a pass.
func dedupe(in []Check) []Check {
	seen := map[string]int{}
	var out []Check
	for _, c := range in {
		if i, ok := seen[c.ID]; ok {
			if out[i].OK && !c.OK {
				out[i] = c
			}
			continue
		}
		seen[c.ID] = len(out)
		out = append(out, c)
	}
	return out
}
