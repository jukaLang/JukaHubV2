package preflight

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fx = "../../testdata/preflight"

func abs(t *testing.T, rel string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join(fx, rel))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fakeProbe answers from fields; BIOS presence is read from the fixture folder
// the way the app's table reads the card.
type fakeProbe struct {
	biosDir     string
	biosNeeds   string // file wanted under biosDir
	loadProblem string
	missingLibs []string
	replacement string
	packs       map[string]string
	elsewhere   map[string]string
	free        uint64
	freeErr     error
	writeErr    error
	calls       int
}

func (f *fakeProbe) BIOSGaps(req Request) []BIOSGap {
	f.calls++
	if f.biosNeeds == "" {
		return nil
	}
	if _, err := os.Stat(filepath.Join(f.biosDir, f.biosNeeds)); err == nil {
		return nil
	}
	return []BIOSGap{{System: req.System, Files: []string{f.biosNeeds}, Where: f.biosDir, Required: true}}
}
func (f *fakeProbe) CoreLoadProblem(Request) string { f.calls++; return f.loadProblem }
func (f *fakeProbe) MissingLibs(Request) []string   { f.calls++; return f.missingLibs }
func (f *fakeProbe) ReplacementCore(string) (string, bool) {
	return f.replacement, f.replacement != ""
}
func (f *fakeProbe) RuntimePackFor(lib string) (string, bool) { p, ok := f.packs[lib]; return p, ok }
func (f *fakeProbe) FindElsewhere(p string) (string, bool) {
	v, ok := f.elsewhere[filepath.Base(p)]
	return v, ok
}
func (f *fakeProbe) FreeBytes(string) (uint64, error) { return f.free, f.freeErr }
func (f *fakeProbe) Writable(string) error            { return f.writeErr }
func (f *fakeProbe) FS() FS                           { return OSFS{} }

func newProbe() *fakeProbe { return &fakeProbe{free: 1 << 30} }

func run(p Probe, req Request) Verdict {
	return (&Doctor{Probe: p}).Run(context.Background(), req)
}

func find(t *testing.T, v Verdict, prefix string) Check {
	t.Helper()
	for _, c := range v.Checks {
		if strings.HasPrefix(c.ID, prefix) && !c.OK {
			return c
		}
	}
	t.Fatalf("no failed check %q in %+v", prefix, v.Checks)
	return Check{}
}

// Check 1 --------------------------------------------------------------

func TestBIOSMissingIsFixableWithGuide(t *testing.T) { // PS2 BIOS issue
	p := newProbe()
	p.biosDir, p.biosNeeds = abs(t, "bios_missing"), "pcsx2/bios/SCPH-70012.bin"
	v := run(p, Request{System: "PlayStation 2", Core: "armsx2"})
	c := find(t, v, "bios.")
	if v.Status != StatusFixable || c.Fix == nil || c.Fix.Kind != FixOpenBIOSGuide || c.Fix.System != "PlayStation 2" {
		t.Fatalf("got %s %+v", v.Status, c)
	}
	if c.Where != p.biosDir || c.Missing == "" {
		t.Fatalf("must name file and folder: %+v", c)
	}
}

func TestBIOSPresentIsReady(t *testing.T) {
	p := newProbe()
	p.biosDir, p.biosNeeds = abs(t, "bios_ok"), "pcsx2/bios/SCPH-70012.bin"
	if v := run(p, Request{System: "PlayStation 2"}); v.Status != StatusReady {
		t.Fatalf("%s %+v", v.Status, v.Checks)
	}
}

type optionalBIOS struct{ *fakeProbe }

func (optionalBIOS) BIOSGaps(Request) []BIOSGap {
	return []BIOSGap{{System: "Dreamcast", Files: []string{"dc_boot.bin"}, Where: "/b"}}
}

func TestOptionalBIOSOnlyWarns(t *testing.T) {
	v := run(optionalBIOS{newProbe()}, Request{System: "Dreamcast"})
	if v.Status != StatusReady || find(t, v, "bios.").Severity != SevWarn {
		t.Fatalf("%s", v.Status)
	}
}

// Check 2 --------------------------------------------------------------

func TestCoreABIMismatch(t *testing.T) { // GLIBC mismatch issue
	p := newProbe()
	p.loadProblem = "needs GLIBC_2.38; this firmware's libc.so.6 has up to GLIBC_2.33"
	req := Request{Core: "swanstation", CorePath: "/cores/swanstation_libretro.so"}

	if v := run(p, req); v.Status != StatusUnsupported || find(t, v, "core-abi").Fix != nil {
		t.Fatalf("no replacement build: want unsupported, got %s", v.Status)
	}
	p.replacement = "swanstation-glibc233"
	v := run(p, req)
	f := find(t, v, "core-abi").Fix
	if v.Status != StatusFixable || f.Kind != FixDownloadCore || f.CoreID != "swanstation-glibc233" || !f.Confirm {
		t.Fatalf("%s %+v", v.Status, f)
	}
}

func TestArchMismatchIsABIClassOfError(t *testing.T) {
	p := newProbe()
	p.loadProblem = "it is a 32-bit ARM build, and this device needs 64-bit ARM (aarch64)"
	if v := run(p, Request{Core: "x", CorePath: "/c.so"}); v.Status != StatusUnsupported {
		t.Fatalf("%s", v.Status)
	}
}

func TestClassifyPinsDiagnosticsWording(t *testing.T) {
	cases := map[string]LoadKind{
		"": LoadOK,
		"needs GLIBC_2.38; this firmware's libc.so.6 has up to GLIBC_2.33":              LoadABI,
		"needs GLIBCXX_3.4.30; this firmware's libstdc++.so.6 has up to GLIBCXX_3.4.28": LoadABI,
		"needs GLIBC_PRIVATE, which this firmware's libc.so.6 does not provide":         LoadABI,
		"needs libm.so.6, which this firmware does not have":                            LoadMissingLib,
		"it is an x86-64 build, and this device needs 64-bit ARM (aarch64)":             LoadArch,
		"a damaged program": LoadOther,
	}
	for in, want := range cases {
		if got := ClassifyLoadProblem(in); got != want {
			t.Errorf("%q: got %v want %v", in, got, want)
		}
	}
}

// Check 3 --------------------------------------------------------------

func TestMissingLibsMinetest(t *testing.T) {
	p := newProbe()
	p.missingLibs = []string{"libluajit-5.1.so.2", "libodd.so"}
	p.packs = map[string]string{"libluajit-5.1.so.2": "luanti-libs"}
	req := Request{PortID: "Luanti", CorePath: "/ports/luanti/bin/luanti"}
	v := run(p, req)
	if v.Status != StatusUnsupported { // libodd has no pack
		t.Fatalf("%s", v.Status)
	}
	p.missingLibs = p.missingLibs[:1]
	v = run(p, req)
	c := find(t, v, "libs.")
	if v.Status != StatusFixable || c.Fix.Kind != FixInstallRuntimePack || c.Fix.PackID != "luanti-libs" || !c.Fix.Confirm || c.Missing != "libluajit-5.1.so.2" {
		t.Fatalf("%s %+v", v.Status, c)
	}
}

// Check 4 --------------------------------------------------------------

func gtaFiles(t *testing.T, dir string) []FileSpec {
	f, err := os.Open(abs(t, "catalog_entry_gtavc.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, err := LoadManifest(f)
	if err != nil {
		t.Fatal(err)
	}
	return m.Resolve(abs(t, dir))
}

func TestManifestDropsPathsThatEscape(t *testing.T) {
	for _, s := range gtaFiles(t, "port_gtavc_ok/gamedir") {
		if strings.Contains(s.Label, "..") {
			t.Fatalf("escaping path kept: %+v", s)
		}
	}
	if n := len(gtaFiles(t, "port_gtavc_ok/gamedir")); n != 2 {
		t.Fatalf("want 2 resolved files, got %d", n)
	}
}

func TestGameDataMissing(t *testing.T) { // GTA Vice City data issue
	files := gtaFiles(t, "port_gtavc_missing/gamedir")
	v := run(newProbe(), Request{PortID: "reVC", Files: files})
	c := find(t, v, "files.data/gta3.img")
	if v.Status != StatusUnsupported || c.Missing != "data/gta3.img" || !strings.HasSuffix(c.Where, filepath.Join("gamedir", "data")) {
		t.Fatalf("%s %+v", v.Status, c)
	}
}

func TestGameDataPresentButMisplacedOffersRescan(t *testing.T) {
	p := newProbe()
	p.elsewhere = map[string]string{"gta3.img": "/roms/misc/gta3.img"}
	v := run(p, Request{Files: gtaFiles(t, "port_gtavc_missing/gamedir")[:1]})
	c := find(t, v, "files.")
	if v.Status != StatusFixable || c.Fix.Kind != FixRescanROM || c.Fix.Path != "/roms/misc/gta3.img" {
		t.Fatalf("%s %+v", v.Status, c)
	}
}

func TestGameDataTruncated(t *testing.T) {
	files := gtaFiles(t, "port_gtavc_ok/gamedir")[:1]
	files[0].MinSize = 1 << 20
	v := run(newProbe(), Request{Files: files})
	if v.Status != StatusUnsupported || !strings.Contains(find(t, v, "files.").Message, "incomplete") {
		t.Fatalf("%s", v.Status)
	}
}

func TestGameDataOK(t *testing.T) {
	files := gtaFiles(t, "port_gtavc_ok/gamedir")
	os.MkdirAll(filepath.Join(abs(t, "port_gtavc_ok/gamedir"), "audio"), 0o755) // empty dirs are not tracked by git
	defer os.Remove(filepath.Join(abs(t, "port_gtavc_ok/gamedir"), "audio"))
	if v := run(newProbe(), Request{Files: files}); v.Status != StatusReady {
		t.Fatalf("%s %+v", v.Status, v.Failed())
	}
}

// Check 5 --------------------------------------------------------------

func TestSpaceAndSaves(t *testing.T) {
	p := newProbe()
	p.free = 10 << 20
	v := run(p, Request{FreeSpacePath: "/mnt/SDCARD", SaveDir: "/mnt/SDCARD/Saves"})
	if v.Status != StatusUnsupported || !strings.Contains(find(t, v, "space").Message, "10 MB free") {
		t.Fatalf("%s", v.Status)
	}
	p.free, p.writeErr = 1<<30, errors.New("read-only file system")
	v = run(p, Request{FreeSpacePath: "/mnt/SDCARD", SaveDir: "/mnt/SDCARD/Saves"})
	if c := find(t, v, "saves"); c.Where != "/mnt/SDCARD/Saves" || !strings.Contains(c.Message, "read-only") {
		t.Fatalf("%+v", c)
	}
	p.freeErr, p.writeErr = errors.New("statfs"), nil
	if v = run(p, Request{FreeSpacePath: "/x"}); v.Status != StatusReady {
		t.Fatalf("an unreadable free-space figure must only warn, got %s", v.Status)
	}
}

// Check 6 --------------------------------------------------------------

func TestDumpHeuristics(t *testing.T) {
	bad := []BadDump{{Size: 16, SHA1: "6410c844edf25a22ac39ef76b4ec5d2afb66c50a", Reason: "truncated rip"}}
	if v := run(newProbe(), Request{RomPath: abs(t, "roms/zero.bin")}); v.Status != StatusFixable {
		t.Fatalf("empty file: %s", v.Status)
	}
	if v := run(newProbe(), Request{RomPath: abs(t, "roms/good.bin"), BadDumps: bad}); v.Status != StatusReady {
		t.Fatalf("good dump: %s %+v", v.Status, v.Failed())
	}
	v := run(newProbe(), Request{RomPath: abs(t, "roms/bad.bin"), BadDumps: bad})
	if c := find(t, v, "dump"); v.Status != StatusFixable || !strings.Contains(c.Message, "truncated rip") || c.Fix.Kind != FixRescanROM {
		t.Fatalf("bad dump: %s %+v", v.Status, c)
	}
	if v := run(newProbe(), Request{RomPath: abs(t, "roms/gone.bin")}); v.Status != StatusFixable {
		t.Fatalf("missing rom: %s", v.Status)
	}
}

// Cache, budget, screen ---------------------------------------------------

func TestCacheSkipsRepeatWork(t *testing.T) {
	p := newProbe()
	p.biosDir, p.biosNeeds = abs(t, "bios_ok"), "pcsx2/bios/SCPH-70012.bin"
	d := &Doctor{Probe: p, Cache: NewCache()}
	req := Request{System: "PS2", Core: "c", CorePath: "/c.so", FirmwareHash: "fw1", BIOSStamp: "s1"}
	d.Run(context.Background(), req)
	first := p.calls
	d.Run(context.Background(), req)
	if p.calls != first {
		t.Fatalf("second run reached the probe %d more times", p.calls-first)
	}
	req.BIOSStamp = "s2" // the user copied a BIOS in
	d.Run(context.Background(), req)
	if p.calls == first {
		t.Fatal("a changed BIOS stamp must miss the cache")
	}
	req.FirmwareHash = "fw2"
	n := p.calls
	d.Run(context.Background(), req)
	if p.calls == n {
		t.Fatal("a changed firmware hash must miss the cache")
	}
}

func TestBudgetSkipsRemainingChecks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	v := (&Doctor{Probe: newProbe()}).Run(ctx, Request{System: "x"})
	if len(v.Skipped) == 0 || v.Status != StatusReady {
		t.Fatalf("%+v", v)
	}
}

func TestTypicalRunIsFast(t *testing.T) {
	p := newProbe()
	p.biosDir, p.biosNeeds = abs(t, "bios_ok"), "pcsx2/bios/SCPH-70012.bin"
	v := (&Doctor{Probe: p}).Run(context.Background(), Request{System: "PS2", Core: "c", CorePath: "/c.so",
		RomPath: abs(t, "roms/good.bin"), FreeSpacePath: "/", Files: gtaFiles(t, "port_gtavc_ok/gamedir")[:1]})
	if v.Elapsed > DefaultBudget {
		t.Fatalf("took %v", v.Elapsed)
	}
}

// Integration: a ROM with a missing BIOS, through the doctor to the screen.
func TestMissingBIOSScreen(t *testing.T) {
	p := newProbe()
	p.biosDir, p.biosNeeds = abs(t, "bios_missing"), "pcsx2/bios/SCPH-70012.bin"
	v := run(p, Request{System: "PlayStation 2", Core: "armsx2", RomPath: abs(t, "roms/good.bin")})
	s := v.Screen()
	if v.Status != StatusFixable || s.Launch || s.Title != "Needs one fix" || s.Primary == nil ||
		s.Primary.Fix.Kind != FixOpenBIOSGuide || !strings.Contains(s.Primary.Label, "PlayStation 2") {
		t.Fatalf("%+v", s)
	}
	if !strings.Contains(strings.Join(s.Lines, "\n"), "File: pcsx2/bios/SCPH-70012.bin") {
		t.Fatalf("screen must name the file and folder: %v", s.Lines)
	}
}

func TestScreenStates(t *testing.T) {
	if s := run(newProbe(), Request{}).Screen(); !s.Launch || s.Title != "Ready" {
		t.Fatalf("%+v", s)
	}
	p := newProbe()
	p.missingLibs = []string{"libx.so"}
	if s := run(p, Request{CorePath: "/c"}).Screen(); s.Launch || s.Primary != nil || s.Title != "Cannot run here" {
		t.Fatalf("%+v", s)
	}
}

// A well-known library the loader reports missing must not vanish: the
// adapter's own library pass skips those names.
func TestWellKnownMissingLibIsReportedOnceWithPack(t *testing.T) {
	p := newProbe()
	p.loadProblem = "needs libm.so.6, which this firmware does not have"
	p.missingLibs = []string{"libm.so.6"} // both passes see it: one finding
	p.packs = map[string]string{"libm.so.6": "glibc-pack"}
	v := run(p, Request{Core: "x", CorePath: "/c.so"})
	n := 0
	for _, c := range v.Checks {
		if c.ID == "libs.libm.so.6" {
			n++
		}
	}
	f := find(t, v, "libs.").Fix
	if n != 1 || v.Status != StatusFixable || f.PackID != "glibc-pack" {
		t.Fatalf("n=%d %s %+v", n, v.Status, f)
	}
}
