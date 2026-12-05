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
