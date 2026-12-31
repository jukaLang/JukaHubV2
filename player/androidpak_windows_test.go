package main

// androidpak_windows_test.go — what counts as an installed AndroidRT on Windows.
//
// The runtime's launch.sh form is a POSIX script, so Windows cannot run it.
// The development source folder is exactly that shape (launch.sh, no loader)
// and sits beside JukaHub.exe, so it used to be taken for an installed runtime:
// a launch planned `sh launch.sh` on a machine with no sh and failed with a
// shell error instead of saying that Android apps do not run here.

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAndroidRuntimeFolderOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the launch.sh form is refused on Windows only")
	}
	scriptDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(scriptDir, "launch.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if problem := androidRuntimeProblem(scriptDir); problem == "" {
		t.Fatal("a launch.sh without a loader counted as a runtime Windows can start")
	}

	// A folder with a loader is the form the launcher runs, and it stays
	// usable: the store's own launches use a host loader.
	loaderDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(loaderDir, "loader"), []byte("loader"), 0o755); err != nil {
		t.Fatal(err)
	}
	if problem := androidRuntimeProblem(loaderDir); problem != "" {
		t.Fatalf("a folder with a loader was refused: %s", problem)
	}

	// An empty folder is still named as such.
	if problem := androidRuntimeProblem(t.TempDir()); problem == "" {
		t.Fatal("an empty folder counted as a runtime")
	}
}
