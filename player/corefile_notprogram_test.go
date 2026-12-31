package main

// corefile_notprogram_test.go — a core file that is not a program at all.
//
// A Smart Pro launched Need for Speed - Underground 2 on a pcsx2_libretro.so
// that was really the Windows build (10.5 MB, starting "MZ"): RetroArch said
// "invalid ELF header" and quit in a second, and the card said "JukaHub found
// no missing BIOS, core or game file", because the load check stood aside for a
// file that was not an ELF at all (JH-H5Q37R). These tests hold the two halves
// of the fix: a file that is not a program for this device is a finding, and
// the card words it as one.

import (
	"bytes"
	"debug/elf"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestElfNotProgramProblem(t *testing.T) {
	core := buildTestELF(t, testELF{machine: elf.EM_AARCH64, soname: "pcsx2_libretro.so"})
	if got := elfNotProgramProblem(bytes.NewReader(core)); got != "" {
		t.Fatalf("an ELF core = %q, want no problem", got)
	}
	// A damaged ELF is elfDamageProblem's finding, not this one's.
	broken := damageTestELF(t, append([]byte(nil), core...))
	if got := elfNotProgramProblem(bytes.NewReader(broken)); got != "" {
		t.Fatalf("a damaged ELF = %q, want it left to elfDamageProblem", got)
	}
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"windows core", []byte("MZ\x90\x00\x03\x00\x00\x00"), "Windows program or library"},
		{"empty", nil, "the file is empty"},
		{"script", []byte("#!/bin/sh\nexit 0\n"), "its first bytes are not those of a program"},
	}
	for _, c := range cases {
		got := elfNotProgramProblem(bytes.NewReader(c.data))
		if !strings.Contains(got, "not a program this device can run") || !strings.Contains(got, c.want) {
			t.Errorf("%s = %q, want a not-a-program problem naming %q", c.name, got, c.want)
		}
	}
}

// The load check, not only the helper: a core file that is the Windows build is
// refused before it is installed or started.
func TestCoreLoadProblemFileNotProgram(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the core load check only runs on the handheld's Linux")
	}
	path := filepath.Join(t.TempDir(), "pcsx2_libretro.so")
	if err := os.WriteFile(path, []byte("MZ\x90\x00\x03\x00\x00\x00"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := coreLoadProblemFile(path, path)
	if !strings.Contains(got, "not a program this device can run") || !strings.Contains(got, "Windows program or library") {
		t.Fatalf("a Windows core = %q, want the not-a-program problem", got)
	}
}

// A core that is the Windows build is a certain finding, not a maybe: nothing
// on this device can open it. The title keeps the wording corefix.go's
// after-game repair looks for, so starting the game again fetches a build for
// this device.
func TestGameDiagCoreLoadIssueNotProgram(t *testing.T) {
	path := "/mnt/SDCARD/RetroArch/.retroarch/cores/pcsx2_libretro.so"
	problem := elfNotProgramProblem(bytes.NewReader([]byte("MZ\x90\x00")))
	issue := gameDiagCoreLoadIssue("pcsx2", path, problem)
	if issue.Level != int(gameDiagSure) {
		t.Errorf("level = %d, want gameDiagSure: %+v", issue.Level, issue)
	}
	if !strings.Contains(issue.Title, "cannot load on this device") {
		t.Errorf("title = %q, want the wording corefix.go looks for", issue.Title)
	}
	if issue.Where != path {
		t.Errorf("where = %q, want the core file", issue.Where)
	}
	for _, want := range []string{"Windows program or library", "every game this core plays", "Emulators page"} {
		if !strings.Contains(issue.Detail, want) {
			t.Errorf("detail lacks %q: %s", want, issue.Detail)
		}
	}
}
