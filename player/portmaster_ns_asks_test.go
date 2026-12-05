package main

// portmaster_ns_asks_test.go — every ask for a launch's mount namespace names
// the folder a bind covers, and the tree's constructors are the only asks there
// are.
//
// The covers looked tested while no launch ever got one (JH-46YAZX): the tests
// built their asks by hand with the right folder, and the two constructors the
// launch calls passed the file a script types. The sweep below reads every .go
// file in the tree, not only player/, so a constructor added anywhere that
// names a file fails here instead of passing on a device-less test run.

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pmNsAskConstructorFiles are the files that may build a pmNsAsk literal. A new
// one is not wrong by itself, but it has to be looked at: this map is the list
// a reader checks when the sweep names a file.
var pmNsAskConstructorFiles = map[string]bool{
	"player/portmaster_binbash.go":   true,
	"player/portmaster_retroarch.go": true,
	"player/wine_display.go":         true,
}

// pmNsAskLiteral is text[start:] up to the brace that closes the pmNsAsk
// literal opening at start, so a nested pmNsEntry literal cannot cut it short.
func pmNsAskLiteral(text string, start int) string {
	depth := 0
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return text[start : i+1]
			}
		}
	}
	return text[start:]
}

// TestNsAskLiteralsAreBuiltFromFolders sweeps the tree for pmNsAsk literals:
// each must come from a known constructor and set path: with pmNsFolder, so no
// ask can name a file again.
func TestNsAskLiteralsAreBuiltFromFolders(t *testing.T) {
	root := ".."
	var literals int
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // an unreadable corner of the tree is not this test's subject
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "vendor", "node_modules", "data", "dist", "build", "required", "libs":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		text := string(src)
		for at := 0; ; {
			i := strings.Index(text[at:], "pmNsAsk{")
			if i < 0 {
				break
			}
			start := at + i
			at = start + len("pmNsAsk{")
			lit := pmNsAskLiteral(text, start)
			literals++
			seen[rel] = true
			if !pmNsAskConstructorFiles[rel] {
				t.Errorf("%s builds a pmNsAsk: check that it covers a folder (pmNsFolder), not the file a script types", rel)
			}
			if strings.Contains(lit, "path:") && !strings.Contains(lit, "pmNsFolder(") {
				t.Errorf("%s: a pmNsAsk sets path without pmNsFolder: %s", rel, strings.Join(strings.Fields(lit), " "))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if literals == 0 {
		t.Fatal("no pmNsAsk literal in the tree: the sweep is looking at the wrong folder")
	}
	for _, want := range []string{"player/portmaster_binbash.go", "player/portmaster_retroarch.go"} {
		if !seen[want] {
			t.Errorf("%s builds no pmNsAsk: the sweep is looking at the wrong tree", want)
		}
	}
}

// TestNsAskPathIsTheFolderOfWhat pins the invariant the constructors keep: path
// is the folder a bind covers, what is the full path a script types, and the
// two are never the same.
func TestNsAskPathIsTheFolderOfWhat(t *testing.T) {
	bash := pmBinBashCoverAsk("/opt/jukahub/bin/bash")
	if bash.path != pmNsFolder(pmBinBashSystem) {
		t.Errorf("the /bin/bash cover covers %q, want %q", bash.path, pmNsFolder(pmBinBashSystem))
	}
	if bash.what != pmBinBashSystem {
		t.Errorf("the /bin/bash cover says %q, want %q", bash.what, pmBinBashSystem)
	}
	if bash.path == bash.what {
		t.Errorf("the /bin/bash cover covers the file itself (%q), so pmNsGroup would drop it", bash.path)
	}
	if got, want := pmNsFolder("/usr/bin/retroarch"), "/usr/bin"; got != want {
		t.Errorf("pmNsFolder(%q) = %q, want %q on every host", "/usr/bin/retroarch", got, want)
	}
}
