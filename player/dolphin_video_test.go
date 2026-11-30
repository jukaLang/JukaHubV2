package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fixture is the graphics sequence in the Smart Pro's 2026-11-26
// RetroArch log for the legal GameCube Hardware Test homebrew DOL.
func TestDolphinGraphicsDiagnosisUsesAcceptedContext(t *testing.T) {
	path := filepath.Join("testdata", "dolphin-gles-probe.log")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if issue, ok := gameDiagGPULogIssue(lines); ok {
		t.Fatalf("accepted ES 3.0 misdiagnosed as desktop OpenGL: %+v", issue)
	}
	const realFailure = "[libretro WARN] 10:08:566 DolphinLibretro/Boot.cpp:340 W[COMMON]: Suppressed popup: Warning - GPU: OGL ERROR: Does your video card support OpenGL 2.0?"
	if got := dolphinVideoFailureIn(path); got != realFailure {
		t.Fatalf("Dolphin failure = %q, want the error after ES 3.0 was chosen", got)
	}
	selected := -1
	for i, line := range lines {
		if dolphinVideoSelectedContextLine(line) {
			selected = i
			break
		}
	}
	if selected < 0 {
		t.Fatal("fixture has no accepted context")
	}
	if got := dolphinVideoFailureLines(lines[:selected+1]); got != "" {
		t.Fatalf("rejected candidates before ES 3.0 counted as a failure: %q", got)
	}
	if issue, ok := gameDiagGPULogIssue(lines[:selected+1]); ok {
		t.Fatalf("rejected candidates before ES 3.0 were diagnosed after acceptance: %+v", issue)
	}
	if got := dolphinVideoFailureLines(lines[:selected]); got == "" {
		t.Fatal("a start without any accepted context lost its failure")
	}
	if _, ok := gameDiagGPULogIssue(lines[:selected]); !ok {
		t.Fatal("a start without any accepted context lost its GPU diagnosis")
	}
}

// JH-KAZ2G3: RetroArch refused ARMSX2's Vulkan context in the same words it
// refuses a desktop-OpenGL core, and the card told the player a Vulkan core
// needed desktop OpenGL and should be rolled back.
func TestGameDiagGPUIssueReadsTheContextAskedFor(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		desk  bool
	}{
		{"vulkan refused on one line", []string{
			`[ERROR] Requesting Vulkan context, but RetroArch has no Vulkan context driver. Cannot use HW context.`,
		}, false},
		{"vulkan refused on the next line", []string{
			`[ERROR] Requesting Vulkan context.`,
			`[ERROR] Cannot use HW context.`,
		}, false},
		{"a newer OpenGL ES version refused", []string{
			`[ERROR] Requesting OpenGLES3.2 context, but RetroArch is compiled against a lesser version. Cannot use HW context.`,
		}, false},
		{"a Vulkan context it could not verify", []string{
			`[libretro ERROR] Requesting Vulkan context.`,
			`[libretro ERROR] Verification of HW context failed.`,
		}, false},
		{"desktop OpenGL refused on one line", []string{
			`[ERROR] Requesting OpenGL context, but RetroArch is compiled against OpenGLES. Cannot use HW context.`,
		}, true},
		{"desktop OpenGL refused on the next line", []string{
			`[ERROR] Requesting OpenGL context.`,
			`[ERROR] Cannot use HW context.`,
		}, true},
		{"desktop OpenGL refused after other attempts", []string{
			`[ERROR] Requesting OpenGLES3 context.`,
			`[INFO] Requesting OpenGLES3 context.`,
			`[ERROR] Requesting OpenGL context, but RetroArch is compiled against OpenGLES. Cannot use HW context.`,
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			issue, ok := gameDiagGPULogIssue(c.lines)
			if ok != c.desk {
				t.Fatalf("issue = %v (%+v), want a desktop OpenGL finding: %v", ok, issue, c.desk)
			}
			if ok && !strings.Contains(strings.ToLower(issue.Title), "desktop opengl") {
				t.Fatalf("title = %q, want the desktop OpenGL finding", issue.Title)
			}
		})
	}
}
