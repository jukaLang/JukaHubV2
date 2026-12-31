package main

// gamediag_pocketnative_test.go — JH-HUS4TR: Pocket Native's app segfaulted
// on a Smart Pro. Its run script exits 0 after the crash, and its program's
// output went to its own log (Pocket Native/config/manage/log.txt), not to
// JukaHub's port log. The diagnosis reads that log, shows its lines, and says
// Pocket Native crashed rather than pointing to PortMaster's Discord.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pocketNativeDiagWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// pocketNativeDiagCard builds the card's Ports folder for a Pocket Native
// install: the app script and the Pocket Native folder with its engine.
func pocketNativeDiagCard(t *testing.T) (ports, app, folder string) {
	t.Helper()
	ports = filepath.Join(t.TempDir(), "Ports")
	folder = filepath.Join(ports, pocketNativeAppName)
	app = filepath.Join(ports, pocketNativeAppName+".sh")
	pocketNativeDiagWrite(t, app, "#!/bin/bash\nd=\"$(dirname \"$0\")\"; [ ! -f \"$d/Pocket Native/engine/run\" ] || d=\"$d/Pocket Native\"\nexec bash \"$d/engine/run\" manage\n")
	pocketNativeDiagWrite(t, filepath.Join(folder, pocketNativeEngineFolder, "run"), "#!/bin/bash\n")
	return ports, app, folder
}

func TestPocketNativeDiagReadsOwnLog(t *testing.T) {
	ports, app, folder := pocketNativeDiagCard(t)
	if !pocketNativeDiagScript(app) {
		t.Fatal("the app script is not seen as a Pocket Native launcher")
	}
	// Another port beside the install is not one of its launchers.
	other := filepath.Join(ports, "Other Port.sh")
	pocketNativeDiagWrite(t, other, "#!/bin/bash\nexec ./other\n")
	if pocketNativeDiagScript(other) {
		t.Fatal("an unrelated port script in Ports is seen as Pocket Native")
	}
	if logs := pocketNativeDiagLogs(other, time.Now().Add(-time.Minute)); len(logs) != 0 {
		t.Fatalf("unrelated port logs = %v", logs)
	}

	engineLog := filepath.Join(folder, "config", "manage", "log.txt")
	pocketNativeDiagWrite(t, engineLog, "loading ui\n")
	started := time.Now().Add(-time.Minute)
	if logs := pocketNativeDiagLogs(app, started); len(logs) != 1 || logs[0] != engineLog {
		t.Fatalf("app logs = %v, want [%s]", logs, engineLog)
	}
	// A log from an older run is not this launch's.
	if logs := pocketNativeDiagLogs(app, time.Now().Add(time.Minute)); len(logs) != 0 {
		t.Fatalf("old app log still read: %v", logs)
	}

	// A game launcher inside the folder names its title id; the engine's log
	// for it is in saves/<id>/log.txt.
	const id = "0004000000123400"
	game := filepath.Join(folder, "Dragon Quest VIII.sh")
	pocketNativeDiagWrite(t, game, "#!/bin/bash\nd=\"$(dirname \"$0\")\"\nexec bash \"$d/engine/run\" "+id+"\n")
	gameLog := filepath.Join(folder, "saves", id, "log.txt")
	pocketNativeDiagWrite(t, gameLog, "game output\n")
	if logs := pocketNativeDiagLogs(game, started); len(logs) != 1 || logs[0] != gameLog {
		t.Fatalf("game logs = %v, want [%s]", logs, gameLog)
	}
}

func TestPocketNativeDiagRenamedInstallAndMissingEngine(t *testing.T) {
	ports, app, folder := pocketNativeDiagCard(t)
	// The folder unpacked under another name beside the app script.
	renamed := filepath.Join(ports, "PN Engine")
	if err := os.Rename(folder, renamed); err != nil {
		t.Fatal(err)
	}
	if !pocketNativeDiagScript(app) {
		t.Fatal("the app script beside a renamed engine folder is not Pocket Native")
	}
	engineLog := filepath.Join(renamed, "config", "manage", "log.txt")
	pocketNativeDiagWrite(t, engineLog, "loading ui\n")
	started := time.Now().Add(-time.Minute)
	if logs := pocketNativeDiagLogs(app, started); len(logs) != 1 || logs[0] != engineLog {
		t.Fatalf("renamed folder logs = %v, want [%s]", logs, engineLog)
	}
	// With the engine gone, the card still names Pocket Native and says the
	// engine folder is missing.
	if err := os.RemoveAll(filepath.Join(renamed, pocketNativeEngineFolder)); err != nil {
		t.Fatal(err)
	}
	issues, _, _ := gameDiagPortLogFindings(nil, []string{
		"/mnt/SDCARD/Ports/Pocket Native.sh: line 3: /mnt/SDCARD/Ports/Pocket Native/engine/run: No such file or directory",
		"Segmentation fault",
	}, app)
	missing, crashed := false, false
	for _, is := range issues {
		if is.Title == "Pocket Native's engine folder is missing" && is.Level == int(gameDiagSure) {
			missing = true
		}
		if is.Title == "Pocket Native crashed" {
			crashed = true
		}
	}
	if !missing || !crashed {
		t.Fatalf("issues = %+v, want the missing-engine and Pocket Native crash findings", issues)
	}
}

func TestPocketNativeDiagAppendAndFindings(t *testing.T) {
	_, app, folder := pocketNativeDiagCard(t)
	engineLog := filepath.Join(folder, "config", "manage", "log.txt")
	pocketNativeDiagWrite(t, engineLog, "fatal: segmentation fault\nexit status 139\nengine/pocket-native is damaged, copy the engine folder onto the card again\n")
	started := time.Now().Add(-time.Minute)
	portLog := filepath.Join(t.TempDir(), "Pocket Native.log")
	pocketNativeDiagWrite(t, portLog, "# JukaHub port launch\n# ---- the script's own output follows ----\n/mnt/SDCARD/Ports/Pocket Native/engine/run: line 172:  5844 Segmentation fault      \"$dir/pocket-native\" \"$rom\" >> \"$data/log.txt\" 2>&1\n")
	pocketNativeDiagAppend(portLog, app, started)
	got, err := os.ReadFile(portLog)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	for _, want := range []string{
		"# ---- Pocket Native's own log (Pocket Native/config/manage/log.txt) ----",
		"exit status 139",
		"is damaged, copy the engine folder onto the card again",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("the port log lacks %q:\n%s", want, text)
		}
	}

	lines := strings.Split(text, "\n")
	issues, _, _ := gameDiagPortLogFindings(nil, lines, app)
	var crashed, damaged *launchIssue
	for i := range issues {
		switch issues[i].Title {
		case "Pocket Native crashed":
			crashed = &issues[i]
		case "Pocket Native's engine files are damaged":
			damaged = &issues[i]
		case "The game crashed":
			t.Fatalf("PortMaster's crash finding still given for Pocket Native: %+v", issues[i])
		}
	}
	if crashed == nil {
		t.Fatalf("no Pocket Native crash finding; issues = %+v", issues)
	}
	if !strings.Contains(crashed.Detail, "github.com/whovian64/pocket-native") || strings.Contains(crashed.Detail, "PortMaster's Discord") {
		t.Fatalf("crash detail does not name Pocket Native's project: %q", crashed.Detail)
	}
	if damaged == nil || damaged.Level != int(gameDiagSure) {
		t.Fatalf("no sure damaged-engine finding; issues = %+v", issues)
	}

	// Another port's crash still gets the PortMaster wording.
	other := filepath.Join(t.TempDir(), "Other Port.sh")
	pocketNativeDiagWrite(t, other, "#!/bin/bash\nexec ./other\n")
	otherIssues, _, _ := gameDiagPortLogFindings(nil, []string{"Segmentation fault"}, other)
	found := false
	for _, is := range otherIssues {
		if is.Title == "The game crashed" && strings.Contains(is.Detail, "PortMaster's Discord") {
			found = true
		}
	}
	if !found {
		t.Fatalf("another port's crash lost the PortMaster finding: %+v", otherIssues)
	}
}
