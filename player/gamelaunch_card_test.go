package main

// gamelaunch_card_test.go — a launch script's findings are not only parsed:
// they reach the launch card the player reads. Both a game started from the
// library and a start from the Emulators page post that card, and each has its
// own path into it (gamediag.go's exited, launchreport.go's emuTileWatch), so
// both are exercised here with the lines a shell really prints.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hasLaunchIssue(issues []launchIssue, title string) bool {
	for _, is := range issues {
		if is.Title == title {
			return true
		}
	}
	return false
}

// launchCardText opens the card for a report the way the main loop does
// (gameDiagShowPending -> showLaunchDiagnosisReport) and returns the body it
// draws, so a test can read what the player would.
func launchCardText(t *testing.T, report gameDiagReport) string {
	t.Helper()
	launchFailure = launchFailureState{}
	showLaunchDiagnosisReport(report)
	st := launchFailure
	launchFailure = launchFailureState{}
	gameDiagState.mu.Lock()
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	var b strings.Builder
	for _, line := range launchFailureParagraphs(&st) {
		b.WriteString(line.text)
		b.WriteString("\n")
	}
	return b.String()
}

func TestRefusedProgramFindingsReachTheLaunchCard(t *testing.T) {
	base := t.TempDir()
	launcher := filepath.Join(base, "launch.sh")
	// The emulator's own program, copied through a PC: no executable mark.
	program := filepath.Join(base, "mgba")
	// A program of its own outside the system's folder: a RetroArch beside the
	// card's RetroArch folder, or a desktop build. Only an exec refusal can be
	// about it, and it must not be dropped for living outside the folder.
	outside := filepath.Join(t.TempDir(), "ra64.trimui")
	for _, p := range []string{program, outside} {
		if err := os.WriteFile(p, []byte("\x7fELF"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	logPath := filepath.Join(t.TempDir(), "launcher.log")
	lines := []string{
		filepath.ToSlash(launcher) + ": line 9: ./mgba: Permission denied",
		filepath.ToSlash(outside) + ": cannot execute binary file: Exec format error",
	}
	if err := os.WriteFile(logPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"A program the emulator starts cannot be run",
		"The emulator's program cannot run on this device",
	}

	// 1. A game started from the library: the checks for the game, then the
	// launcher's own output, exactly the two calls exited makes (gamediag.go).
	rom := filepath.Join(base, "game.gba")
	if err := os.WriteFile(rom, []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	game := libraryGame{Path: rom, System: "GBA", Title: "Test Game"}
	report, _ := diagnoseLibraryGame(game, launcher, "")
	(&gameDiagLaunch{launcher: launcher, outPath: logPath}).addLauncherOutput(&report)
	for _, title := range want {
		if !hasLaunchIssue(report.Issues, title) {
			t.Fatalf("the library launch's report lacks %q: %+v", title, report.Issues)
		}
	}
	body := launchCardText(t, report)
	for _, title := range want {
		if !strings.Contains(body, title) {
			t.Fatalf("the library launch's card lacks %q:\n%s", title, body)
		}
	}
	if !strings.Contains(body, "mgba") || !strings.Contains(body, "ra64.trimui") {
		t.Errorf("the card does not name the programs that failed:\n%s", body)
	}

	// 2. A start from the Emulators page: emuTileWatch.ended runs on the
	// reaper goroutine and posts the card the main loop shows (launchreport.go).
	gameDiagState.mu.Lock()
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	w := &emuTileWatch{
		rec:  launchRecordNew(emuTileLaunchKind, "mgba", launcher),
		diag: &gameDiagLaunch{launcher: launcher, outPath: logPath},
	}
	w.ended(errors.New("exit status 1"))
	gameDiagState.mu.Lock()
	pending := gameDiagState.pending
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
	if pending == nil {
		t.Fatal("the Emulators-page start posted no card")
	}
	for _, title := range want {
		if !hasLaunchIssue(pending.Issues, title) {
			t.Fatalf("the Emulators-page report lacks %q: %+v", title, pending.Issues)
		}
	}
	pageBody := launchCardText(t, *pending)
	for _, title := range want {
		if !strings.Contains(pageBody, title) {
			t.Fatalf("the Emulators-page card lacks %q:\n%s", title, pageBody)
		}
	}
}
