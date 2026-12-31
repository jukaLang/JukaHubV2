package main

// linuxpkg_popular_test.go holds the invariants of the Linux packages page's
// short list, and the one alias that makes install instructions work: `apt-get`
// is the same package manager as `apt`, handled by JukaHub rather than handed
// to a shell.

import (
	"regexp"
	"strings"
	"testing"
)

// A Debian package name: lower-case, and only the characters dpkg allows.
var linuxPkgTestName = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]+$`)

func TestLinuxPkgPopularListsInstallablePackages(t *testing.T) {
	if len(linuxPkgPopular) == 0 {
		t.Fatal("the page's short list is empty")
	}
	seenPkg := map[string]bool{}
	seenTitle := map[string]bool{}
	for _, p := range linuxPkgPopular {
		if !linuxPkgTestName.MatchString(p.pkg) {
			t.Errorf("%q is not a Debian package name", p.pkg)
		}
		if p.pkg != strings.TrimSpace(p.pkg) || strings.ContainsAny(p.pkg, " \t") {
			t.Errorf("%q has spaces around it", p.pkg)
		}
		if seenPkg[p.pkg] {
			t.Errorf("%q is on the list twice", p.pkg)
		}
		seenPkg[p.pkg] = true
		if linuxPkgReserved[p.pkg] {
			t.Errorf("%q is a name JukaHub's own wrappers keep", p.pkg)
		}
		if linuxPkgSystem[p.pkg] {
			t.Errorf("%q belongs to a full Ubuntu system and cannot be installed here", p.pkg)
		}
		title := strings.TrimSpace(p.title)
		if title == "" {
			t.Errorf("%q has no title for its row", p.pkg)
		}
		if seenTitle[title] {
			t.Errorf("two rows are both called %q", title)
		}
		seenTitle[title] = true
		about := strings.TrimSpace(p.about)
		if about == "" {
			t.Errorf("%q has nothing to say about itself", p.pkg)
		}
		// The subtitle is one line in the row; a longer sentence is cut off
		// there, which is worse than a shorter one.
		if len(about) > 72 {
			t.Errorf("%q's description is %d characters; the row's line holds 72", p.pkg, len(about))
		}
		if strings.HasSuffix(about, ".") {
			t.Errorf("%q's description ends in a full stop; the other rows do not", p.pkg)
		}
	}
}

// The command each of these packages installs is not the package's name, and
// the page's row has to name the command. These were measured by installing
// every row in an Ubuntu 24.04 arm64 chroot through this package manager's own
// `apt-get install` and running the program it produced (CHANGELOG, 2026-12-05).
func TestLinuxPkgPopularRowsNameTheInstalledProgram(t *testing.T) {
	binaries := map[string]string{
		"ripgrep":          "rg",
		"fd-find":          "fdfind",
		"bat":              "batcat",
		"aria2":            "aria2c",
		"libarchive-tools": "bsdtar",
		"netcat-openbsd":   "nc.openbsd",
	}
	for _, p := range linuxPkgPopular {
		want, ok := binaries[p.pkg]
		if !ok {
			continue
		}
		if !strings.Contains(p.title, want) {
			t.Errorf("%s installs %q, but the row is called %q", p.pkg, want, p.title)
		}
	}
}

// 7zip must not come back without a fix: every launcher Ubuntu's package ships
// is a shell script that execs /usr/lib/7zip/... by absolute path, which is the
// build server's path, not the card's, so none of them starts from the card
// root. That was seen by installing the package and running each launcher.
func TestLinuxPkgPopularLeavesOut7zip(t *testing.T) {
	for _, p := range linuxPkgPopular {
		if p.pkg == "7zip" {
			t.Fatalf("7zip is on the list, but 7z, 7za, 7zr and p7zip cannot start from the card: " +
				"their launchers exec /usr/lib/7zip/... by absolute path; use libarchive-tools (bsdtar)")
		}
	}
}

// Install instructions on the web say apt, apt-get or both. They are one
// package manager here: the command is handled (never passed to a shell that
// has no apt), and off the handheld it says so in the browser's own words.
func TestLinuxPkgAptGetIsTheSameManager(t *testing.T) {
	if linuxPkgSupported() {
		t.Skip("this runs on the handheld, where the command would really install")
	}
	for _, name := range []string{"apt", "apt-get"} {
		handled, code := handleLinuxPkgCommand([]string{name, "install", "unzip"})
		if !handled {
			t.Fatalf("%s install was not handled: it would have gone to a shell", name)
		}
		if code != 1 {
			t.Fatalf("%s install off the handheld exited %d, want 1", name, code)
		}
	}
}
