package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The libraries PortMaster's LÖVE 11.5 runtime loads from the card
// (liblove-11.5.so's DT_NEEDED), and the ones JukaHub supplies on a firmware
// that has none of them, or only in a build it cannot load.
func TestPMCodecCoversLibs(t *testing.T) {
	cases := []struct {
		names []string
		want  bool
	}{
		{nil, false},
		{[]string{"libmpg123.so.0"}, true},
		{[]string{"libmpg123.so.0", "libvorbis.so.0", "libvorbisfile.so.3"}, true},
		{[]string{"libmpg123.so.0", "libtheoradec.so.1"}, false},
		{[]string{"libSDL2-2.0.so.0"}, false},
		{[]string{"libmodplug.so.1"}, true},
		{[]string{"libjpeg.so.8"}, true},
		{[]string{"libjpeg.so.8", "libc.so.6"}, false},
	}
	for _, c := range cases {
		if got := pmCodecCoversLibs(c.names); got != c.want {
			t.Errorf("pmCodecCoversLibs(%v) = %v, want %v", c.names, got, c.want)
		}
	}
}

func TestPMCodecPackagesPinned(t *testing.T) {
	names := map[string]bool{}
	for _, p := range pmCodecPackages {
		names[p.name] = true
		if len(p.sha) != 64 || strings.Trim(p.sha, "0123456789abcdef") != "" {
			t.Errorf("%s: sha %q is not 64 lower-case hex digits", p.name, p.sha)
		}
		if !strings.HasSuffix(p.archive, "_arm64.deb") || !strings.HasPrefix(p.archive, "pool/") {
			t.Errorf("%s: archive %q is not an Ubuntu arm64 .deb", p.name, p.archive)
		}
		if p.size <= 0 || p.expanded <= p.size {
			t.Errorf("%s: sizes %d/%d do not describe a compressed package", p.name, p.size, p.expanded)
		}
		if stem := strings.SplitN(p.name, ".so", 2)[0]; !strings.HasPrefix(p.member, stem+".so") {
			t.Errorf("%s: member %q is not that library", p.name, p.member)
		}
	}
	for _, want := range []string{"libmpg123.so.0", "libvorbis.so.0", "libvorbisfile.so.3", "libmodplug.so.1", "libjpeg.so.8"} {
		if !names[want] {
			t.Errorf("the bundle does not install %s", want)
		}
	}
}

// A library that is on the card but built for a newer C library than the
// firmware's is no better than a missing one: the loader refuses it, so the
// bundle has to supply its own copy (JH-8XVDH2: CrossMix's libmodplug.so.1
// needs GLIBC_2.38; the Smart Pro's libc defines up to GLIBC_2.33).
func TestPMCodecMissingCountsACopyThatCannotLoad(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "libmodplug.so.1"), []byte("\x7fELF"), 0o644); err != nil {
		t.Fatal(err)
	}
	none := func(pmCodecPackage) bool { return false }
	loads := func(string) string { return "" }
	broken := func(path string) string {
		if filepath.Base(path) == "libmodplug.so.1" {
			return "needs GLIBC_2.38; this firmware's libc.so.6 has up to GLIBC_2.33"
		}
		return ""
	}
	has := func(list []pmCodecPackage, name string) bool {
		for _, p := range list {
			if p.name == name {
				return true
			}
		}
		return false
	}
	if has(pmCodecMissingIn([]string{dir}, none, loads), "libmodplug.so.1") {
		t.Error("a copy that loads here was reported missing")
	}
	if !has(pmCodecMissingIn([]string{dir}, none, broken), "libmodplug.so.1") {
		t.Error("a copy built for a newer C library was not replaced")
	}
	if !has(pmCodecMissingIn([]string{t.TempDir()}, none, loads), "libmodplug.so.1") {
		t.Error("a library no folder has was not reported missing")
	}
}

// When a copy the loader could pick cannot load here, the bundle's compatible
// copy goes first instead of last. A copy that loads keeps its place, and a
// library no folder has is not "replaced" — the bundle is simply its only copy.
func TestPMCodecRepairPutsTheBundleFirst(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "libmodplug.so.1"), []byte("\x7fELF"), 0o644); err != nil {
		t.Fatal(err)
	}
	installed := func(p pmCodecPackage) bool { return p.name == "libmodplug.so.1" }
	loads := func(string) string { return "" }
	broken := func(path string) string {
		if filepath.Base(path) == "libmodplug.so.1" {
			return "needs GLIBC_2.38; this firmware's libc.so.6 has up to GLIBC_2.33"
		}
		return ""
	}
	if got := pmCodecBrokenCopies([]string{dir}, installed, broken); len(got) != 1 || got[0] != "libmodplug.so.1" {
		t.Errorf("broken copies = %q, want libmodplug.so.1", got)
	}
	if got := pmCodecBrokenCopies([]string{dir}, installed, loads); len(got) != 0 {
		t.Errorf("a copy that loads was called broken: %q", got)
	}
	if got := pmCodecBrokenCopies([]string{t.TempDir()}, installed, broken); len(got) != 0 {
		t.Errorf("a library no folder has was called a copy to replace: %q", got)
	}
	if got := pmCodecBrokenCopies([]string{dir}, func(pmCodecPackage) bool { return false }, broken); len(got) != 0 {
		t.Errorf("the bundle has no copy to put anywhere: %q", got)
	}
	bundle := "/data/private-glibc/portmaster-codecs"
	if got := pmCodecPathFirst("/usr/trimui/lib:/mnt/SDCARD/trimui/lib", bundle); got != bundle+":/usr/trimui/lib:/mnt/SDCARD/trimui/lib" {
		t.Errorf("LD_LIBRARY_PATH = %q, want the bundle first", got)
	}
	if got := pmCodecPathFirst("/a:"+bundle+":/b", bundle); got != bundle+":/a:/b" {
		t.Errorf("LD_LIBRARY_PATH = %q, want the bundle once, first", got)
	}
	if got := pmCodecPathFirst("", bundle); got != bundle {
		t.Errorf("LD_LIBRARY_PATH = %q, want only the bundle", got)
	}
}

// The card for a program stopped by a library JukaHub can replace says what
// JukaHub does, instead of sending the player after another port or firmware.
func TestPMCodecFixTextForTheCard(t *testing.T) {
	if !pmCodecReplaces("/mnt/SDCARD/Data/ports/doomengines/libs/libmodplug.so.1") {
		t.Error("libmodplug.so.1 is not one of the bundle's libraries")
	}
	if pmCodecReplaces("libc.so.6") {
		t.Error("the C library itself was reported as one of the bundle's")
	}
	txt := pmCodecFixText("libmodplug.so.1")
	if !strings.Contains(txt, "libmodplug.so.1") || !strings.Contains(txt, "JukaHub") || !strings.Contains(txt, "start the port again") {
		t.Errorf("fix text = %q", txt)
	}
	if text := gameDiagPortGlibcAdvice("libmodplug.so.1", true, true); text != txt {
		t.Errorf("card advice = %q, want the fix text", text)
	}
	// A C++ gap, a device the bundle does not apply to and a library it does
	// not carry stay the plain "this build cannot load here".
	deadEnd := gameDiagPortGlibcAdvice("libmodplug.so.1", false, true)
	if !strings.Contains(deadEnd, "cannot load here") {
		t.Errorf("C++ gap advice = %q", deadEnd)
	}
	if got := gameDiagPortGlibcAdvice("libmodplug.so.1", true, false); !strings.Contains(got, "cannot load here") {
		t.Errorf("advice without JukaHub's bundle = %q", got)
	}
	if got := gameDiagPortGlibcAdvice("libc.so.6", true, true); !strings.Contains(got, "cannot load here") {
		t.Errorf("advice for a library the bundle does not carry = %q", got)
	}
}

// The reported launch at the LD_LIBRARY_PATH level: JukaHub's bundle was last
// on the path and the card's own copy of libmodplug needs a newer C library,
// so the bundle's compatible copy has to come first (JH-8XVDH2). A card where
// every copy loads keeps the bundle last, and a bundle already first stays.
func TestPMCodecRepairPathMovesTheBundleAheadOfABrokenCopy(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "libmodplug.so.1"), []byte("\x7fELF"), 0o644); err != nil {
		t.Fatal(err)
	}
	bundle := "/mnt/SDCARD/Apps/JukaHub/data/private-glibc/portmaster-codecs"
	cur := "/mnt/SDCARD/Data/ports/doomengines/libs:/usr/trimui/lib:/mnt/SDCARD/trimui/lib:/mnt/SDCARD/System/lib:" + bundle
	installed := func(p pmCodecPackage) bool { return p.name == "libmodplug.so.1" }
	loads := func(string) string { return "" }
	broken := func(path string) string {
		if filepath.Base(path) == "libmodplug.so.1" {
			return "needs GLIBC_2.38; this firmware's libc.so.6 has up to GLIBC_2.33"
		}
		return ""
	}
	value, libs := pmCodecRepairPath(cur, bundle, []string{dir}, installed, broken)
	if want := bundle + ":" + strings.TrimSuffix(cur, ":"+bundle); value != want {
		t.Errorf("LD_LIBRARY_PATH = %q, want %q", value, want)
	}
	if len(libs) != 1 || libs[0] != "libmodplug.so.1" {
		t.Errorf("replaced = %q, want libmodplug.so.1", libs)
	}
	if v, libs := pmCodecRepairPath(cur, bundle, []string{dir}, installed, loads); v != cur || len(libs) != 0 {
		t.Errorf("a card whose copies load was changed: %q %q", v, libs)
	}
	first := bundle + ":/usr/lib"
	if v, libs := pmCodecRepairPath(first, bundle, []string{dir}, installed, broken); v != first || len(libs) != 1 {
		t.Errorf("a bundle already first was changed: %q %q", v, libs)
	}
}

// The reported line is the one the log parser sees, and the card it builds
// offers JukaHub's copy (JH-8XVDH2).
func TestPMCodecFixTextForTheReportedLine(t *testing.T) {
	line := "version `GLIBC_2.38' not found (required by /mnt/SDCARD/Data/ports/doomengines/libs/libmodplug.so.1)"
	m := gameDiagPortGlibcRe.FindStringSubmatch(line)
	if m == nil || filepath.Base(strings.TrimSpace(m[2])) != "libmodplug.so.1" {
		t.Fatalf("the reported line does not name the library: %q", m)
	}
	by := filepath.Base(strings.TrimSpace(m[2]))
	if got := gameDiagPortGlibcAdvice(by, true, true); got != pmCodecFixText("libmodplug.so.1") {
		t.Errorf("card advice for the reported line = %q", got)
	}
	issues, _, _ := gameDiagPortLogFindings(nil, []string{line}, "/mnt/SDCARD/Data/ports/Doom Engines.sh")
	found := false
	for _, is := range issues {
		if is.Title == "Built for a newer C library than this firmware's" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the reported line produced no newer-C-library finding: %+v", issues)
	}
}

// The folders the loader can find a codec in include a custom firmware's own
// library folders on the card and PortMaster's LÖVE runtime, not only the
// firmware's /lib: JH-8XVDH2's unusable libmodplug was a copy on the card's
// library path, not necessarily in /lib (a CrossMix Smart Pro carries
// /mnt/SDCARD/trimui/lib and /mnt/SDCARD/System/lib on the launch's path).
func TestPMCodecSearchDirsCoverTheCard(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = "/mnt/SDCARD"
	defer func() { portMasterSDRoot = old }()
	control := t.TempDir()
	love := filepath.Join(control, "runtimes", pmLoveRuntimeFolder)
	if err := os.MkdirAll(love, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(love, pmLoveRuntimeLib), []byte("\x7fELF"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []string{
		love, filepath.Join(love, "libs.aarch64"),
		filepath.Join(control, "libs.aarch64"), filepath.Join(control, "libs.armhf"), filepath.Join(control, "libs"),
		pmTrimuiLibDir, filepath.Join("/mnt/SDCARD", "trimui", "lib"), filepath.Join("/mnt/SDCARD", "System", "lib"),
		"/usr/lib", "/lib",
	}
	if got := pmCodecSearchDirs(control); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("search folders = %q, want %q", got, want)
	}
}

// The bundle goes after whatever the port already had: PortMaster's own place
// for libraries a CFW may lack, so the firmware's copies win.
func TestPMCodecPathEnvLast(t *testing.T) {
	dir := "/data/private-glibc/portmaster-codecs"
	got := pmCodecPathEnv([]string{"HOME=/", "LD_LIBRARY_PATH=/usr/trimui/lib"}, dir)
	libs, _ := childEnvLookup(got, "LD_LIBRARY_PATH")
	if libs != "/usr/trimui/lib:"+dir {
		t.Errorf("LD_LIBRARY_PATH = %q, want the bundle last", libs)
	}
	if again := pmCodecPathEnv(got, dir); len(again) != len(got) {
		t.Errorf("a second call added the folder again: %v", again)
	}
	none := pmCodecPathEnv([]string{"HOME=/"}, dir)
	if libs, _ := childEnvLookup(none, "LD_LIBRARY_PATH"); libs != dir {
		t.Errorf("LD_LIBRARY_PATH = %q, want only the bundle", libs)
	}
	if same := pmCodecPathEnv(got, ""); len(same) != len(got) {
		t.Errorf("an empty folder changed the environment")
	}
}
