package main

// gamediag_port_gamedir_test.go — JH-J3UJAB: Morrowind's folder was in
// Roms/Ports/openmw while its script ran from Data/ports/openmw. The card said
// its game program could not be run (missing openmw.aarch64); it must name the
// folder the script looked for and the copy on the card instead.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPortScriptMissingGameDirPointsToCopy(t *testing.T) {
	card := t.TempDir()
	old := portMasterSDRoot
	portMasterSDRoot = card
	t.Cleanup(func() { portMasterSDRoot = old })

	scriptDir := filepath.Join(card, "Roms", "Ports")
	portDir := filepath.Join(scriptDir, "openmw")
	if err := os.MkdirAll(portDir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(scriptDir, "Morrowind.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\nGAMEDIR=/$directory/ports/openmw\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	expected := filepath.Join(card, "Data", "ports", "openmw")
	lines := []string{
		script + ": line 33: can't create " + expected + "/log.txt: nonexistent directory",
		script + ": cd: line 35: can't cd to " + expected + ": No such file or directory",
		script + ": line 351: ./openmw.aarch64: not found",
	}
	issues, _, _ := gameDiagPortLogFindings(nil, lines, script)
	var got *launchIssue
	for i := range issues {
		if issues[i].Title == "The port's folder is not where its script looks" {
			got = &issues[i]
		}
		if issues[i].Title == "Its game program could not be run" {
			t.Errorf("card still blames the game program: %+v", issues[i])
		}
	}
	if got == nil {
		t.Fatalf("no missing-folder finding in %+v", issues)
	}
	if filepath.Clean(got.Where) != filepath.Clean(expected) {
		t.Errorf("Where = %q, want %q", got.Where, expected)
	}
	if len(got.From) == 0 || !strings.EqualFold(filepath.Clean(got.From[0]), filepath.Clean(portDir)) {
		t.Errorf("From = %v, want %q", got.From, portDir)
	}
}

func TestNsSetupTextBindsGameDir(t *testing.T) {
	text := pmNsSetupText("/bin/mount", "/bin/umount", "/bin/readlink", nil,
		pmNsBind{src: "/mnt/SDCARD/Roms/Ports/openmw", dst: "/mnt/SDCARD/Data/ports/openmw", what: "the port's folder openmw"})
	if !strings.Contains(text, "-n -o bind '/mnt/SDCARD/Roms/Ports/openmw' '/mnt/SDCARD/Data/ports/openmw'") {
		t.Errorf("setup script does not bind the port folder:\n%s", text)
	}
}

// JH-J8ZT58: GTA Vice City's guard on $GAMEDIR/data stops the script when its
// folder is in Roms/Ports while the script runs from Data/ports; the card must
// name that mismatch, not "It started, then closed itself".
func TestPortGuardFolderInOtherPlace(t *testing.T) {
	card := t.TempDir()
	old := portMasterSDRoot
	portMasterSDRoot = card
	t.Cleanup(func() { portMasterSDRoot = old })

	scriptDir := filepath.Join(card, "Data", "ports")
	if err := os.MkdirAll(scriptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	found := filepath.Join(card, "Roms", "Ports", "gtavc")
	if err := os.MkdirAll(filepath.Join(found, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(scriptDir, "Grand Theft Auto Vice City.sh")
	body := "#!/bin/bash\n" +
		"GAMEDIR=\"/$directory/ports/gtavc\"\n" +
		"if [[ ! -d \"$GAMEDIR/data\" ]]; then\n" +
		"  echo \"Missing game files. Copy original game files to roms/ports/gtavc.\" > $CUR_TTY\n" +
		"  sleep 5\n" +
		"  exit 1\n" +
		"fi\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	report, _ := gameDiagPortLaunchReport("Grand Theft Auto Vice City", script, time.Time{})
	var got *launchIssue
	for i := range report.Issues {
		if report.Issues[i].Title == gameDiagPortGameDirTitle {
			got = &report.Issues[i]
		}
		if gameDiagIsPortDataTitle(report.Issues[i].Title) {
			t.Errorf("card still says the game files are missing: %+v", report.Issues[i])
		}
	}
	if got == nil {
		t.Fatalf("no folder-mismatch finding in %+v", report.Issues)
	}
	wantWhere := filepath.Join(card, "Data", "ports", "gtavc")
	if filepath.Clean(got.Where) != wantWhere {
		t.Errorf("Where = %q, want %q", got.Where, wantWhere)
	}
	if len(got.From) == 0 || filepath.Clean(got.From[0]) != found {
		t.Errorf("From = %v, want %q", got.From, found)
	}
}

// JH-85TCBS: the same guard on a script kept in Roms/Ports, beside its gtavc
// folder: the script still runs from Data/ports/gtavc, and the card must name
// the mismatch rather than say the game closed itself.
func TestPortGuardFolderMismatchFromRomsScript(t *testing.T) {
	card := t.TempDir()
	old := portMasterSDRoot
	portMasterSDRoot = card
	t.Cleanup(func() { portMasterSDRoot = old })

	scriptDir := filepath.Join(card, "Roms", "Ports")
	found := filepath.Join(scriptDir, "gtavc")
	if err := os.MkdirAll(filepath.Join(found, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(scriptDir, "Grand Theft Auto Vice City.sh")
	body := "#!/bin/bash\n" +
		"GAMEDIR=\"/$directory/ports/gtavc\"\n" +
		"if [[ ! -d \"$GAMEDIR/data\" ]]; then\n" +
		"  echo \"Missing game files. Copy original game files to roms/ports/gtavc.\" > $CUR_TTY\n" +
		"  sleep 5\n" +
		"  exit 1\n" +
		"fi\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	report, _ := gameDiagPortLaunchReport("Grand Theft Auto Vice City", script, time.Time{})
	var got *launchIssue
	for i := range report.Issues {
		if report.Issues[i].Title == gameDiagPortGameDirTitle {
			got = &report.Issues[i]
		}
	}
	if got == nil {
		t.Fatalf("no folder-mismatch finding in %+v", report.Issues)
	}
	wantWhere := filepath.Join(card, "Data", "ports", "gtavc")
	if filepath.Clean(got.Where) != wantWhere {
		t.Errorf("Where = %q, want %q", got.Where, wantWhere)
	}
	if len(got.From) == 0 || filepath.Clean(got.From[0]) != found {
		t.Errorf("From = %v, want %q", got.From, found)
	}
	if is := gameDiagPortSelfEndIssue(2*time.Second, false, false, report.Issues, report.LogLines); is != nil {
		t.Errorf("card still adds the self-end finding: %+v", is)
	}
}

// JH-V7DTW9: Celeste's mono could not open Celeste.exe because the game's
// files were not in its gamedata folder. The card must name gamedata as the
// place for the game's files, not the port's folder, and keep the generic
// finding for a missing library.
func TestPortMissingAssemblyNamesGameDataFolder(t *testing.T) {
	card := t.TempDir()
	old := portMasterSDRoot
	portMasterSDRoot = card
	t.Cleanup(func() { portMasterSDRoot = old })

	scriptDir := filepath.Join(card, "Data", "ports")
	portDir := filepath.Join(scriptDir, "celeste")
	dataDir := filepath.Join(portDir, "gamedata")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// The script copies Celeste.exe.config into gamedata before it fails,
	// so the folder is not empty and only the log names the missing file.
	if err := os.WriteFile(filepath.Join(dataDir, "Celeste.exe.config"), []byte("<config/>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(scriptDir, "Celeste.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\ncd \"$gamedir/gamedata\"\nmono Celeste.exe\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	report := gameDiagReport{}
	lines := []string{"Cannot open assembly 'Celeste.exe': No such file or directory."}
	gameDiagPortAddOutput(&report, nil, lines, script, portDir)
	var got *launchIssue
	for i := range report.Issues {
		if report.Issues[i].Title == "The port is missing files" {
			t.Errorf("card still uses the generic missing-file finding: %+v", report.Issues[i])
		}
		if gameDiagIsPortDataTitle(report.Issues[i].Title) {
			got = &report.Issues[i]
		}
	}
	if got == nil {
		t.Fatalf("no game-data finding in %+v", report.Issues)
	}
	if filepath.Clean(got.Where) != filepath.Clean(dataDir) {
		t.Errorf("Where = %q, want %q", got.Where, dataDir)
	}
	if len(got.Files) != 1 || got.Files[0] != "Celeste.exe" {
		t.Errorf("Files = %v, want [Celeste.exe]", got.Files)
	}
	if !strings.Contains(got.Detail, "Data/ports/celeste/gamedata") || !strings.Contains(got.Detail, "Celeste.exe is there") {
		t.Errorf("detail does not name gamedata and Celeste.exe: %q", got.Detail)
	}

	// A missing library is still a build problem, not missing game data.
	report = gameDiagReport{}
	gameDiagPortAddOutput(&report, nil,
		[]string{"error while loading shared libraries: libfoo.so: cannot open shared object file: No such file or directory"},
		script, portDir)
	if len(report.Issues) != 1 || report.Issues[0].Title != "A library it needs is not on this handheld" {
		t.Fatalf("missing library finding = %+v, want the missing-library finding", report.Issues)
	}
}

// JH-RB3B39: Celeste's first-time repacker printed an OpenGL error and still
// ran on, and mono then failed to open Celeste.exe. The card must name the
// missing game data, not the repacker's graphics error.
func TestPortHelperGraphicsErrorDoesNotHideMissingData(t *testing.T) {
	card := t.TempDir()
	old := portMasterSDRoot
	portMasterSDRoot = card
	t.Cleanup(func() { portMasterSDRoot = old })

	scriptDir := filepath.Join(card, "Data", "ports")
	portDir := filepath.Join(scriptDir, "celeste")
	dataDir := filepath.Join(portDir, "gamedata")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "Celeste.exe.config"), []byte("<config/>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(scriptDir, "Celeste.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\ncd \"$gamedir/gamedata\"\nmono Celeste.exe\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		"MALI_CreateWindow:0x5590db4930 done.",
		"Unable to create window: Could not initialize OpenGL / GLES library. Exiting",
		"Running ../repack.src.",
		"child exited with code 0.",
		"MALI_CreateWindow:0x7fa4ae0310 done.",
		"Cannot open assembly 'Celeste.exe': No such file or directory.",
		`/mnt/SDCARD/Apps/PortMaster/PortMaster/funcs.txt: line 140: 11225 Killed                  $GPTOKEYB "mono"`,
	}
	report := gameDiagReport{}
	gameDiagPortAddOutput(&report, nil, lines, script, portDir)
	var got *launchIssue
	for i := range report.Issues {
		if report.Issues[i].Title == "Its graphics did not start" {
			t.Errorf("repacker's graphics error is still the cause: %+v", report.Issues[i])
		}
		if gameDiagIsPortDataTitle(report.Issues[i].Title) {
			got = &report.Issues[i]
		}
	}
	if got == nil {
		t.Fatalf("no game-data finding in %+v", report.Issues)
	}
	if filepath.Clean(got.Where) != filepath.Clean(dataDir) {
		t.Errorf("Where = %q, want %q", got.Where, dataDir)
	}
}

// JH-M2KVEK: StardewValley's script writes gamedir in lower case. JukaHub's
// folder lookup and launch bridge must read it, so the port folder in
// Roms/Ports is found and bound where the script looks for it.
func TestPortGameDirLowercaseVariable(t *testing.T) {
	card := t.TempDir()
	old := portMasterSDRoot
	portMasterSDRoot = card
	t.Cleanup(func() { portMasterSDRoot = old })

	scriptDir := filepath.Join(card, "Roms", "Ports")
	portDir := filepath.Join(scriptDir, "stardewvalley")
	if err := os.MkdirAll(portDir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(scriptDir, "StardewValley.sh")
	body := "#!/bin/bash\ngamedir=\"/$directory/ports/stardewvalley\"\ncd \"$gamedir/\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	dir, rel := gameDiagPortDir(script)
	if filepath.Clean(dir) != filepath.Clean(portDir) || rel != "stardewvalley" {
		t.Fatalf("port dir = %q rel %q, want %q", dir, rel, portDir)
	}
	wantRuntime := filepath.Join(card, "Data", "ports", "stardewvalley")
	if got := gameDiagPortRuntimeGameDir(script); filepath.Clean(got) != filepath.Clean(wantRuntime) {
		t.Fatalf("runtime gamedir = %q, want %q", got, wantRuntime)
	}
}

// JH-SPXPAP: Celeste's finding names the missing file in its restart step.
// The port's own instructions must come before that step, not after it.
func TestPortMissingAssemblyKeepsRestartLast(t *testing.T) {
	card := t.TempDir()
	old := portMasterSDRoot
	portMasterSDRoot = card
	t.Cleanup(func() { portMasterSDRoot = old })
	portMetaForget()
	t.Cleanup(portMetaForget)

	scriptDir := filepath.Join(card, "Data", "ports")
	portDir := filepath.Join(scriptDir, "celeste")
	dataDir := filepath.Join(portDir, "gamedata")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "Celeste.exe.config"), []byte("<config/>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(scriptDir, "Celeste.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\nexport gamedir=\"/$directory/ports/celeste\"\ncd \"$gamedir/gamedata\"\nmono Celeste.exe\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(portDir, "port.json"), []byte(`{"version":2,"attr":{"inst":"- Install the port.\nCopy the game's data into celeste/gamedata."}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	report := gameDiagReport{}
	gameDiagPortAddOutput(&report, nil, []string{"Cannot open assembly 'Celeste.exe': No such file or directory."}, script, portDir)
	gameDiagPortAddInstructions(&report, script)
	var detail string
	for _, is := range report.Issues {
		if gameDiagIsPortDataTitle(is.Title) {
			detail = is.Detail
		}
	}
	const restart = "Start the port again when Celeste.exe is there."
	if !strings.HasSuffix(detail, restart) {
		t.Fatalf("card does not end with the restart step: %q", detail)
	}
	if strings.Count(detail, restart) != 1 {
		t.Errorf("card repeats the restart step: %q", detail)
	}
	if a, b := strings.Index(detail, "PortMaster's instructions for this port:"), strings.Index(detail, restart); a < 0 || a > b {
		t.Errorf("port instructions are not before the restart step: %q", detail)
	}
}
