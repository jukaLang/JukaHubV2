package main

// gamediag_script_test.go — the launch-script check for exit code 127
// (gamediag_script.go, JH-3H2QK9, JH-CDTFPF).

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
		!strings.Contains(is.Detail, "code 127") {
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

func TestGameDiagScriptPpssppCrashAndBrokenFallback(t *testing.T) {
	root := t.TempDir()
	ppssppDir := filepath.Join(root, "ppsspp")
	fallbackDir := filepath.Join(root, "Emus", "PPSSPP")
	if err := os.MkdirAll(ppssppDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fallbackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.ToSlash(filepath.Join(root, "no-such-python3"))
	fallbackPath := filepath.Join(fallbackDir, "launch_performance.sh")
	fallbackBody := "#!/bin/sh\n" +
		"exec > /dev/null 2>&1\n" +
		"EMU_DIR=" + filepath.ToSlash(fallbackDir) + "\n" +
		"if [ -x /missing/guarded/tool ]; then\n" +
		"  exec /missing/guarded/tool\n" +
		"fi\n" +
		"helper() {\n" +
		"  exec /missing/in-function/tool\n" +
		"}\n" +
		"sh -c \"true /missing/in-a-shell-string\"\n" +
		"exec > /dev/null 2>&1\n" +
		"exec " + missing + " \"$EMU_DIR/ppsspp_runner.py\" performance \"$@\" > /dev/null 2>&1\n"
	if err := os.WriteFile(fallbackPath, []byte(fallbackBody), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"launch.sh", "launch_20.sh"} {
		if err := os.WriteFile(filepath.Join(fallbackDir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wrapperPath := filepath.Join(ppssppDir, "jukahub-ppsspp.sh")
	wrapper := "#!/bin/sh\n" +
		"# jukahub-ppsspp.sh: written by JukaHub for PPSSPP 1.20.3 (minui-psp jukahub-1.20.3-57750f39).\n" +
		"BUILD='" + filepath.ToSlash(ppssppDir) + "'\n" +
		"FALLBACK='" + filepath.ToSlash(fallbackPath) + "'\n" +
		"FALLBACK_SH=1\n" +
		"STATUS=\"$BUILD/jukahub-ppsspp.status\"\n" +
		"note() {\n" +
		"\tprintf '%s\\n' \"$*\" >&2\n" +
		"}\n" +
		"firmware() {\n" +
		"\tnote \"firmware PPSSPP: $1\"\n" +
		"\tunbind\n" +
		"\texec 4>&-\n" +
		"\tif [ -n \"$FALLBACK\" ] && [ -f \"$FALLBACK\" ]; then\n" +
		"\t\tif [ \"$FALLBACK_SH\" = 1 ]; then\n" +
		"\t\t\texec /bin/sh \"$FALLBACK\" \"$@\"\n" +
		"\t\tfi\n" +
		"\t\texec \"$FALLBACK\" \"$@\"\n" +
		"\tfi\n" +
		"\texit 1\n" +
		"}\n" +
		"sh -c \"true /missing/in-a-shell-string\"\n" +
		"exit 0\n"
	if err := os.WriteFile(wrapperPath, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	d := &gameDiagLaunch{launcher: wrapperPath}
	report := gameDiagReport{LogLines: []string{
		"jukahub-ppsspp: start PPSSPP 1.20.3: ",
		"jukahub-ppsspp: PPSSPP exited with status 139 after 1s",
		"02:29:367 VFS/VFS.cpp:14 D[IO]: Registered VFS for prefix : " + filepath.ToSlash(ppssppDir),
		"Segmentation fault",
		"jukahub-ppsspp: firmware PPSSPP: PPSSPP 1.20.3 exited with status 139 after 1s: 02:29:367 VFS/VFS.cpp:14 D[IO]: Registered VFS for prefix : " + filepath.ToSlash(ppssppDir) + "/home",
	}}
	d.addLauncherScriptIssue(&report, 127)
	if len(report.Issues) != 2 {
		t.Fatalf("issues = %+v, want 2", report.Issues)
	}
	crash := report.Issues[0]
	if crash.Level != int(gameDiagSure) || !strings.Contains(crash.Title, "JukaHub's PPSSPP 1.20.3 crashed (signal 11, SIGSEGV)") {
		t.Fatalf("crash issue = %+v", crash)
	}
	for _, want := range []string{"status 139", "after 1 second", "handed the start to the firmware's PPSSPP launcher", "cannot run on this device"} {
		if !strings.Contains(crash.Detail, want) {
			t.Fatalf("crash detail lacks %q: %q", want, crash.Detail)
		}
	}
	fb := report.Issues[1]
	if fb.Level != int(gameDiagSure) || !strings.Contains(fb.Title, "fallback launch script") || len(fb.Files) != 1 || fb.Files[0] != missing {
		t.Fatalf("fallback issue = %+v", fb)
	}
	for _, want := range []string{
		"jukahub-ppsspp.sh hands the start over to launch_performance.sh",
		"line 12 runs " + missing, "not on this card", "code 127", "line 2 sends its output to /dev/null",
		"launch.sh",
	} {
		if !strings.Contains(fb.Detail, want) {
			t.Fatalf("fallback detail lacks %q: %q", want, fb.Detail)
		}
	}
	for _, guard := range []string{"guarded", "optional", "in-function", "shell-string"} {
		if strings.Contains(fb.Detail, guard) {
			t.Fatalf("a guarded or quoted command was read as the cause (%s): %q", guard, fb.Detail)
		}
	}

	// The launcher's early-exit note without a version (no hand-over) gives
	// the status; the start note gives the version.
	if got := launcherPpssppNotes([]string{
		"jukahub-ppsspp: start PPSSPP 1.20.3: ",
		"jukahub-ppsspp: PPSSPP exited with status 139 after 1s",
	}); got.Version != "1.20.3" || got.Code != 139 || got.Seconds != 1 || got.HandOver != "" {
		t.Fatalf("unversioned exit note = %+v", got)
	}

	// Before a launch (-1) only the fallback's missing program is likely.
	var pre gameDiagReport
	d.addLauncherScriptIssue(&pre, -1)
	if len(pre.Issues) != 1 || pre.Issues[0].Level != int(gameDiagLikely) || !strings.Contains(pre.Issues[0].Title, "fallback") {
		t.Fatalf("pre-launch issues = %+v", pre.Issues)
	}

	// A quick error exit that is not a crash says what the launcher does
	// with it, not that the build cannot run here.
	nonfatal := gameDiagReport{LogLines: []string{
		"jukahub-ppsspp: PPSSPP exited with status 1 after 1s",
		"jukahub-ppsspp: firmware PPSSPP: PPSSPP 1.20.3 exited with status 1 after 1s: File not found: ",
	}}
	d.addLauncherScriptIssue(&nonfatal, 127)
	if len(nonfatal.Issues) != 2 {
		t.Fatalf("non-fatal issues = %+v, want 2", nonfatal.Issues)
	}
	if got := nonfatal.Issues[0]; got.Level != int(gameDiagSure) || got.Title != "JukaHub's PPSSPP 1.20.3 exited with status 1" ||
		strings.Contains(got.Detail, "cannot run on this device") || !strings.Contains(got.Detail, "marks a build that exits with an error this early as not starting") {
		t.Fatalf("non-fatal crash issue = %+v", got)
	}

	// A hand-over with no PPSSPP exit status (a bad mark from an earlier run)
	// is a finding of its own; with no missing program in the hand-over script,
	// the exit 127 finding names that script, not the wrapper.
	runnerPath := filepath.Join(fallbackDir, "runner")
	if err := os.WriteFile(runnerPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	okPath := filepath.Join(fallbackDir, "launch_ok.sh")
	okBody := "#!/bin/sh\nexec " + filepath.ToSlash(runnerPath) + " \"$@\"\n"
	if err := os.WriteFile(okPath, []byte(okBody), 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper2Path := filepath.Join(ppssppDir, "jukahub-ppsspp-ok.sh")
	wrapper2 := strings.Replace(wrapper, filepath.ToSlash(fallbackPath), filepath.ToSlash(okPath), 1)
	if err := os.WriteFile(wrapper2Path, []byte(wrapper2), 0o755); err != nil {
		t.Fatal(err)
	}
	d2 := &gameDiagLaunch{launcher: wrapper2Path}
	handOver := gameDiagReport{LogLines: []string{"jukahub-ppsspp: firmware PPSSPP: this build did not start last time"}}
	d2.addLauncherScriptIssue(&handOver, 127)
	if len(handOver.Issues) != 2 {
		t.Fatalf("hand-over issues = %+v, want 2", handOver.Issues)
	}
	if got := handOver.Issues[0]; got.Level != int(gameDiagSure) || got.Title != "JukaHub's PPSSPP is marked as not starting here" {
		t.Fatalf("hand-over issue = %+v", got)
	}
	if got := handOver.Issues[1]; got.Level != int(gameDiagLikely) || len(got.Files) != 1 || got.Files[0] != "launch_ok.sh" ||
		!strings.Contains(got.Detail, "jukahub-ppsspp-ok.sh hands the start over to launch_ok.sh") || !strings.Contains(got.Detail, "launch_ok.sh printed nothing") {
		t.Fatalf("exit 127 issue = %+v", got)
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
