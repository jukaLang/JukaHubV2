package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// JH-FKVQKW: Wine Test's log said it could not load kernel32.dll. The card
// must name the DLL and suggest reinstalling the runtime.
func TestWineLoaderFailureNamesDLL(t *testing.T) {
	line := "wine: could not load kernel32.dll, status c0000135"
	e := wineLoaderFailureLine(line)
	if e == nil {
		t.Fatal("loader failure line was not recognized")
	}
	if e.dll != "kernel32.dll" || e.status != "c0000135" {
		t.Fatalf("loader failure = %+v, want kernel32.dll c0000135", e)
	}
	if !strings.Contains(e.Error(), "kernel32.dll") || !strings.Contains(e.Error(), "c0000135") {
		t.Errorf("error does not name the DLL and status: %q", e.Error())
	}
	issues := launchFailureIssues(e)
	if len(issues) != 1 || !strings.Contains(issues[0].Title, "kernel32.dll") {
		t.Fatalf("issues = %+v, want the kernel32.dll finding", issues)
	}
	if !strings.Contains(issues[0].Detail, "Reinstall the Windows runtime") {
		t.Errorf("detail does not tell how to repair it: %q", issues[0].Detail)
	}
	if !strings.Contains(launchFailureSuggestion(e), "Reinstall the Windows runtime") {
		t.Errorf("suggestion does not tell how to repair it: %q", launchFailureSuggestion(e))
	}
	if errors.Unwrap(&wineLoaderError{dll: "x"}) != nil {
		t.Errorf("a loader error must not unwrap to another error")
	}
}

// A Wine tree without kernel32.dll is not a complete install: JukaHub must
// repair it rather than try to start it.
func TestWineTreeMissingKernel32IsIncomplete(t *testing.T) {
	tree := t.TempDir()
	for _, rel := range []string{"bin/wine", "bin/wineserver", "lib/wine/x86_64-unix/ntdll.so", "lib/wine/x86_64-windows/ntdll.dll"} {
		p := filepath.Join(tree, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if problem := wineTreeCoreProblem(tree); !strings.Contains(problem, "kernel32.dll") {
		t.Fatalf("problem = %q, want the missing kernel32.dll", problem)
	}
}
