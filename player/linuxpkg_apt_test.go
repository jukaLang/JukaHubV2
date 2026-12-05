package main

// linuxpkg_apt_test.go — the apt path without the network: the resolver that
// `apt-get install` and the Linux packages page run, over a small index built
// here, so the new catalogue's names and the failure a bad name gets are tested
// on every host.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// linuxPkgTestEntry is one index stanza as Ubuntu's arm64 index carries it.
func linuxPkgTestEntry(name, version, section, depends string, sizeKB int64, essential bool) linuxPkgEntry {
	return linuxPkgEntry{
		Name:        name,
		Version:     version,
		Arch:        linuxPkgArch,
		Section:     section,
		Size:        sizeKB * 1024,
		InstalledKB: sizeKB * 3,
		SHA256:      strings.Repeat("a", 64),
		Filename:    "pool/main/" + name[:1] + "/" + name + "/" + name + "_" + version + "_" + linuxPkgArch + ".deb",
		Essential:   essential,
		Depends:     depends,
		Desc:        name + " test stanza",
	}
}

// linuxPkgTestIndex writes those stanzas as the compact index the manager
// reads and opens it.
func linuxPkgTestIndex(t *testing.T, entries []linuxPkgEntry) *linuxPkgIndex {
	t.Helper()
	dir := t.TempDir()
	var b strings.Builder
	for _, e := range entries {
		line := e.tsv()
		if line == "" {
			t.Fatalf("test stanza %s produced no index line", e.Name)
		}
		b.WriteString(line + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "packages.tsv"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	x, err := linuxPkgOpenIndex(linuxPkgLayout{index: dir})
	if err != nil {
		t.Fatalf("open index: %v", err)
	}
	t.Cleanup(x.Close)
	return x
}

func linuxPkgTestEmptyStatus() linuxPkgStatus {
	return linuxPkgStatus{Packages: map[string]linuxPkgInstalled{}}
}

// TestAptInstallPlansTheNewPackages is `apt-get install fzf netcat-openbsd`
// against an index shaped like Ubuntu's: both are planned, the dependency
// netcat-openbsd needs comes with it, and the essential C library does not.
func TestAptInstallPlansTheNewPackages(t *testing.T) {
	idx := linuxPkgTestIndex(t, []linuxPkgEntry{
		linuxPkgTestEntry("libc6", "2.39-0ubuntu8.12", "libs", "", 3000, true),
		linuxPkgTestEntry("fzf", "0.44.1-1ubuntu0.3", "universe/utils", "", 1000, false),
		linuxPkgTestEntry("libbsd0", "0.12.1-1build1", "libs", "libc6 (>= 2.25)", 120, false),
		linuxPkgTestEntry("netcat-openbsd", "1.226-1ubuntu2", "net", "libbsd0 (>= 0.12), libc6 (>= 2.34)", 40, false),
	})
	plan, _, err := linuxPkgPlanInstall(idx, linuxPkgTestEmptyStatus(), []string{"fzf", "netcat-openbsd"})
	if err != nil {
		t.Fatalf("planning fzf and netcat-openbsd: %v", err)
	}
	var names []string
	have := map[string]bool{}
	for _, e := range plan.install {
		names = append(names, e.Name)
		have[e.Name] = true
	}
	for _, want := range []string{"fzf", "netcat-openbsd", "libbsd0"} {
		if !have[want] {
			t.Errorf("the plan does not install %s: %v", want, names)
		}
	}
	if have["libc6"] {
		t.Errorf("the plan installs libc6, which the firmware provides: %v", names)
	}
	if !plan.manual["fzf"] || !plan.manual["netcat-openbsd"] {
		t.Errorf("the two packages asked for by name are not marked manual: %v", plan.manual)
	}
	if plan.download <= 0 {
		t.Errorf("the plan downloads nothing, so an install would do nothing: %+v", plan)
	}
	// A dependency is installed before the package that needs it.
	dep, pkg := -1, -1
	for i, e := range plan.install {
		switch e.Name {
		case "libbsd0":
			dep = i
		case "netcat-openbsd":
			pkg = i
		}
	}
	if dep < 0 || pkg < 0 || dep > pkg {
		t.Errorf("netcat-openbsd comes before its dependency libbsd0: %v", names)
	}
}

// TestAptInstallNamesWhatItCannotFind: an unknown name is a clear failure that
// names the package, never a plan that quietly installs the rest.
func TestAptInstallNamesWhatItCannotFind(t *testing.T) {
	idx := linuxPkgTestIndex(t, []linuxPkgEntry{
		linuxPkgTestEntry("fzf", "0.44.1-1ubuntu0.3", "universe/utils", "", 1000, false),
	})
	plan, _, err := linuxPkgPlanInstall(idx, linuxPkgTestEmptyStatus(), []string{"fzf", "definitely-not-a-package"})
	if err == nil {
		t.Fatalf("an unknown package planned as %+v, want a failure", plan)
	}
	if !strings.Contains(err.Error(), "unable to locate package definitely-not-a-package") {
		t.Errorf("the failure does not name the package: %v", err)
	}
	if plan != nil {
		t.Errorf("a failed plan was returned with the error: %+v", plan)
	}
}

// TestAptInstallRefusesWhatWouldChangeTheFirmware: a package from the block
// list is refused by name, with the reason, whatever the index says.
func TestAptInstallRefusesWhatWouldChangeTheFirmware(t *testing.T) {
	idx := linuxPkgTestIndex(t, []linuxPkgEntry{
		linuxPkgTestEntry("systemd", "255.4-1ubuntu8.12", "admin", "", 5000, false),
	})
	_, _, err := linuxPkgPlanInstall(idx, linuxPkgTestEmptyStatus(), []string{"systemd"})
	if err == nil {
		t.Fatal("systemd was planned for install")
	}
	if !strings.Contains(err.Error(), "systemd belongs to a full Ubuntu system") {
		t.Errorf("the refusal does not say why: %v", err)
	}
}

// TestNewCatalogueNamesAreAptInstallable pins the names added for this: each is
// on the page's list, so `apt-get install <name>` and the one-press install
// both reach it.
func TestNewCatalogueNamesAreAptInstallable(t *testing.T) {
	added := []string{"fzf", "strace", "lsof", "netcat-openbsd", "tcpdump", "pv"}
	have := map[string]bool{}
	for _, p := range linuxPkgPopular {
		have[p.pkg] = true
	}
	for _, name := range added {
		if !have[name] {
			t.Errorf("%s is not on the Linux packages list, so apt-get install %s still works but the page cannot offer it", name, name)
		}
	}
}
