package main

// gamediag_script_test.go — the launch-script check for exit code 127
// (gamediag_script.go, JH-3H2QK9).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGameDiagScriptFindsMissingProgramBehindDevNull(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "launch_performance.sh")
	missing := filepath.ToSlash(filepath.Join(dir, "no-such-python3"))
	body := "#!/bin/sh\n" +
		"[ -x /missing/optional/tool ] && /missing/optional/tool >/dev/null 2>&1\n" +
		"exec > /dev/null 2>&1\n" +
		"EMU_DIR=" + filepath.ToSlash(dir) + "\n" +
		"if [ -x /missing/guarded/tool ]; then\n" +
		"  exec /missing/guarded/tool\n" +
		"fi\n" +
		"helper() {\n" +
		"  exec /missing/in-function/tool\n" +
		"}\n" +
		"sh -c \"true /missing/in-a-shell-string\"\n" +
		"exec " + missing + " \"$EMU_DIR/ppsspp_runner.py\" performance \"$@\" > /dev/null 2>&1\n"
	if err := os.WriteFile(scriptPath, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	d := &gameDiagLaunch{launcher: scriptPath, game: libraryGame{Path: filepath.Join(dir, "game.iso"), System: "PlayStation Portable"}}
	var report gameDiagReport
	d.addLauncherScriptIssue(&report, 127)
	if len(report.Issues) != 1 {
		t.Fatalf("issues = %+v, want 1", report.Issues)
	}
	is := report.Issues[0]
	if is.Level != int(gameDiagSure) || len(is.Files) != 1 || is.Files[0] != missing {
		t.Fatalf("issue = %+v, want the missing program at sure level", is)
	}
	if !strings.Contains(is.Detail, "line 12") || !strings.Contains(is.Detail, "/dev/null") ||
		!strings.Contains(is.Detail, "exit code 127") {
		t.Fatalf("detail = %q", is.Detail)
	}
	for _, guard := range []string{"guarded", "optional", "function", "shell-string"} {
		if strings.Contains(is.Detail, guard) {
			t.Fatalf("a guarded or quoted command was read as the cause (%s): %q", guard, is.Detail)
		}
	}

	// Before a launch (-1) the same missing program is likely, not sure.
	var pre gameDiagReport
	d.addLauncherScriptIssue(&pre, -1)
	if len(pre.Issues) != 1 || pre.Issues[0].Level != int(gameDiagLikely) {
		t.Fatalf("pre-launch issues = %+v", pre.Issues)
	}
}

func TestGameDiagScriptExit127WithProgramsInPlace(t *testing.T) {
	dir := t.TempDir()
	runner := filepath.Join(dir, "runner")
	if err := os.WriteFile(runner, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(dir, "launch.sh")
	body := "#!/bin/sh\nexec > /dev/null 2>&1\nexec " + filepath.ToSlash(runner) + " \"$1\"\n"
	if err := os.WriteFile(scriptPath, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	d := &gameDiagLaunch{launcher: scriptPath, game: libraryGame{Path: filepath.Join(dir, "game.iso")}}
	var report gameDiagReport
	d.addLauncherScriptIssue(&report, 127)
	if len(report.Issues) != 1 {
		t.Fatalf("issues = %+v, want 1", report.Issues)
	}
	is := report.Issues[0]
	if is.Level != int(gameDiagLikely) || !strings.Contains(is.Title, "exit code 127") ||
		!strings.Contains(is.Detail, "/dev/null") {
		t.Fatalf("issue = %+v", is)
	}

	// A certain finding from the emulator's own output is not doubled.
	withSure := gameDiagReport{Issues: []launchIssue{{Level: int(gameDiagSure), Title: "A library the game needs is missing: libEGL.so"}}}
	d.addLauncherScriptIssue(&withSure, 127)
	if len(withSure.Issues) != 1 {
		t.Fatalf("a second issue stood beside a certain one: %+v", withSure.Issues)
	}

	// A clean exit and a stopped launch add nothing.
	var clean gameDiagReport
	d.addLauncherScriptIssue(&clean, 0)
	if len(clean.Issues) != 0 {
		t.Fatalf("clean exit got issues: %+v", clean.Issues)
	}
	stopped := &gameDiagLaunch{launcher: scriptPath, stopped: true}
	var none gameDiagReport
	stopped.addLauncherScriptIssue(&none, 127)
	if len(none.Issues) != 0 {
		t.Fatalf("stopped launch got issues: %+v", none.Issues)
	}
}

func TestGameDiagScriptNullOutLine(t *testing.T) {
	text := "#!/bin/sh\n[ -x /a ] && /a\ncd /x || exit 1\nexec > /dev/null 2>&1\nfoo 2>/dev/null\n"
	if got := launcherScriptNullOutLine(text); got != 4 {
		t.Fatalf("null-out line = %d, want 4", got)
	}
	if got := launcherScriptNullOutLine("#!/bin/sh\necho hi\n"); got != 0 {
		t.Fatalf("null-out line without redirect = %d, want 0", got)
	}
}
