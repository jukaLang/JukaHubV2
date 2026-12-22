// Package preflight is the Launch Compatibility Doctor: it answers "will this
// launch work?" before anything is started, and says what to do when it will
// not. It never changes anything and never downloads anything. A Fix is only a
// description of a step the UI may offer; the caller runs it after the player
// confirms.
//
// The package has no dependency on the app. Everything that needs the device
// (the BIOS table, the ELF loader checks, the catalog) comes in through Probe,
// which the app implements by calling its existing diagnostics, so the rules
// live in one place.
package preflight

import (
	"context"
	"sort"
	"time"
)

type Status string

const (
	StatusReady       Status = "ready"
	StatusFixable     Status = "fixable"
	StatusUnsupported Status = "unsupported"
)

type Severity string

const (
	SevInfo  Severity = "info"
	SevWarn  Severity = "warn"
	SevError Severity = "error"
)

// FixKind names a declarative fix. Add kinds here, never execute them here.
type FixKind string

const (
	FixDownloadCore       FixKind = "download-core"
	FixInstallRuntimePack FixKind = "install-runtime-pack"
	FixOpenBIOSGuide      FixKind = "open-bios-guide"
	FixRescanROM          FixKind = "rescan-rom"
)

// Fix is what the UI can offer. Confirm is true for every fix that downloads
// or installs something: the caller must ask first.
type Fix struct {
	Kind    FixKind `json:"kind"`
	CoreID  string  `json:"coreId,omitempty"`
	PackID  string  `json:"packId,omitempty"`
	System  string  `json:"system,omitempty"`
	Path    string  `json:"path,omitempty"`
	Confirm bool    `json:"confirm,omitempty"`
}

// Check is one finding. Missing and Where are filled when a file is absent:
// the exact file, and the folder it belongs in.
type Check struct {
	ID       string   `json:"id"`
	OK       bool     `json:"ok"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Missing  string   `json:"missing,omitempty"`
	Where    string   `json:"where,omitempty"`
	Fix      *Fix     `json:"fix,omitempty"`
}

type Verdict struct {
	Status  Status        `json:"status"`
	Checks  []Check       `json:"checks"`
	Elapsed time.Duration `json:"elapsedNs"`
	// Skipped lists checks not run because the time budget ran out.
	Skipped []string `json:"skipped,omitempty"`
}

// Failed returns the checks that did not pass, errors first.
func (v Verdict) Failed() []Check {
	var out []Check
	for _, c := range v.Checks {
		if !c.OK {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return sevRank(out[i].Severity) > sevRank(out[j].Severity) })
	return out
}

func sevRank(s Severity) int {
	switch s {
	case SevError:
		return 2
	case SevWarn:
		return 1
	}
	return 0
}

// Request is the launch being checked. Fields the launch does not have stay
// empty and the matching check is skipped.
type Request struct {
	System   string // library system, e.g. "PlayStation 2"
	Core     string // core id, e.g. "pcsx2"; "" for a port or app
	CorePath string // the core file on the card, for the ABI and library checks
	RomPath  string
	PortID   string // PortMaster script or port id
	Runtime  string // "retroarch", "port", "wine", "androidpak", ...
	// Files are the game/port files the launch needs, already resolved to
	// absolute paths (see Manifest.Resolve).
	Files []FileSpec
	// BadDumps are the catalog's known-bad dump signatures for this game.
	BadDumps []BadDump
	// SaveDir is where the game writes saves; FreeSpacePath is the volume the
	// launch writes to. MinFreeBytes defaults to 64 MiB.
	SaveDir       string
	FreeSpacePath string
	MinFreeBytes  uint64
	// FirmwareHash identifies the device firmware's libraries. BIOSStamp
	// changes when the BIOS folder does. Both only feed the cache key.
	FirmwareHash string
	BIOSStamp    string
}

// Doctor runs the checks.
type Doctor struct {
	Probe  Probe
	Budget time.Duration // default 300ms
	Cache  *Cache        // optional; nil disables caching
	Now    func() time.Time
}

const DefaultBudget = 300 * time.Millisecond
const defaultMinFree = 64 << 20

// Run executes every check that applies. It always returns a verdict.
func (d *Doctor) Run(ctx context.Context, req Request) Verdict {
	now := d.Now
	if now == nil {
		now = time.Now
	}
	start := now()
	budget := d.Budget
	if budget <= 0 {
		budget = DefaultBudget
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	var v Verdict
	// Cheap file-system checks come first and last the expensive ELF work:
	// when the budget runs out it is the cached, rarely-changing checks that
	// were already answered.
	steps := []struct {
		id  string
		run func(context.Context, Request) []Check
	}{
		{"bios", d.checkBIOS},
		{"core-abi", d.checkCoreABI},
		{"libs", d.checkLibs},
		{"files", d.checkFiles},
		{"space", d.checkSpace},
		{"dump", d.checkDump},
	}
	for _, s := range steps {
		if ctx.Err() != nil {
			v.Skipped = append(v.Skipped, s.id)
			continue
		}
		v.Checks = append(v.Checks, s.run(ctx, req)...)
	}
	v.Checks = dedupe(v.Checks)
	v.Status = aggregate(v.Checks)
	v.Elapsed = now().Sub(start)
	return v
}

// aggregate: any failed error check without a fix is unsupported; failed error
// checks that all have a fix are fixable; warnings never block.
func aggregate(checks []Check) Status {
	status := StatusReady
	for _, c := range checks {
		if c.OK || c.Severity != SevError {
			continue
		}
		if c.Fix == nil {
			return StatusUnsupported
		}
		status = StatusFixable
	}
	return status
}
