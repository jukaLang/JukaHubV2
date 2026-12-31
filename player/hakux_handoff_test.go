package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A launch the hand-off took writes the game's output into the port's own
// launch log, and startPortScript's watch never runs for it: JH-R7FADN's port
// log ended at the launcher's own "[launcher] game ended rc=1 after 0s" line
// and said nothing about the launch. The return adds JukaHub's end line, as a
// start beside JukaHub gets it (portLogNoteEnd).
func TestHakuxHandoffPortLogEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "OldBits - Futurama.log")
	body := "# JukaHub port launch x\n" + portLogOutputMarker + "\n[launcher] game ended rc=1 after 0s\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	// The hand-off's own status: the game's boot-clock start and end, one
	// second apart, and its exit status.
	run := hakuxHandoffParseStatus([]byte("version=1\nstarted=100\nended=101\nrc=1\n"))
	hakuxHandoffNotePortEnd(path, run)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), body) {
		t.Fatalf("the game's own output was changed:\n%s", data)
	}
	if want := portLogEndPrefix + " after 1s (exit status 1)"; !strings.Contains(string(data), want) {
		t.Fatalf("the port log does not end with %q:\n%s", want, data)
	}
	// A clean end says so, as a start beside JukaHub says it.
	hakuxHandoffNotePortEnd(path, hakuxHandoffParseStatus([]byte("started=100\nended=103\nrc=0\n")))
	data, _ = os.ReadFile(path)
	if want := portLogEndPrefix + " after 3s (exit status 0)"; !strings.Contains(string(data), want) {
		t.Fatalf("a clean end is not recorded as %q:\n%s", want, data)
	}
	// A launch whose end was written but not its status does not say it exited
	// cleanly, and one whose end was not written gets no line at all rather
	// than "after 0s".
	hakuxHandoffNotePortEnd(path, hakuxHandoffParseStatus([]byte("started=100\nended=102\n")))
	data, _ = os.ReadFile(path)
	if want := portLogEndPrefix + " after 2s (status unknown: the hand-off script recorded none)"; !strings.Contains(string(data), want) {
		t.Fatalf("an unrecorded status is not recorded as %q:\n%s", want, data)
	}
	// A status the script's trap writes when the power key stopped it is no
	// exit status: the line says a signal stopped the launch.
	hakuxHandoffNotePortEnd(path, hakuxHandoffParseStatus([]byte("started=100\nended=101\nrc=143\n")))
	data, _ = os.ReadFile(path)
	if want := portLogEndPrefix + " after 1s (stopped by a signal: the power key)"; !strings.Contains(string(data), want) {
		t.Fatalf("a stopped launch is not recorded as %q:\n%s", want, data)
	}
	before := string(data)
	hakuxHandoffNotePortEnd(path, hakuxHandoffParseStatus([]byte("started=100\nrc=1\n")))
	if data, _ = os.ReadFile(path); string(data) != before {
		t.Fatalf("a launch with no recorded end got a line:\n%s", data)
	}
	// A port launch with no log is not a failure for the tag.
	hakuxHandoffNotePortEnd("", run)
}

// The note a hand-off leaves now names the command its script started, in the
// shape every other launch records (noteCommand: the program first), so the
// report from that start says what ran instead of "JukaHub did not get as far
// as a command": JH-59P4SK's report says that twice while its own port log
// holds the command.
func TestHakuxHandoffNoteKeepsTheCommand(t *testing.T) {
	note := hakuxHandoffNote{
		Version:  hakuxHandoffNoteVersion,
		Path:     "/mnt/SDCARD/Roms/oldbits/futurama",
		System:   "OldBits",
		Title:    "Futurama",
		Launcher: "/mnt/SDCARD/Ports/OldBits/OldBits - Futurama.sh",
		Kind:     handoffKindOldBits,
		Command:  []string{"/bin/bash", "/mnt/SDCARD/Ports/OldBits/OldBits - Futurama.sh"},
	}
	data, err := json.Marshal(note)
	if err != nil {
		t.Fatal(err)
	}
	var back hakuxHandoffNote
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Command, note.Command) {
		t.Fatalf("the note lost its command: %q, want %q", back.Command, note.Command)
	}
	// A note from before this change has no command, and still reads.
	var old hakuxHandoffNote
	if err := json.Unmarshal([]byte(`{"version":1,"path":"/games/x","title":"X","launcher":"/l.sh"}`), &old); err != nil {
		t.Fatalf("a note without a command no longer reads: %v", err)
	}
	if len(old.Command) != 0 {
		t.Fatalf("a note without a command got one: %q", old.Command)
	}
}

// The report's Command section names the command the note kept, with the
// program first like every other launch and the folder it ran in, in place of
// "JukaHub did not get as far as a command" (JH-59P4SK).
func TestHakuxHandoffRecordNamesTheCommand(t *testing.T) {
	launcher := "/mnt/SDCARD/Ports/OldBits/OldBits - Futurama.sh"
	note := hakuxHandoffNote{Launcher: launcher, Command: []string{"/bin/bash", launcher}}
	rec := launchRecordNew("OldBits game", "Futurama", launcher)
	hakuxHandoffRecordCommand(note, rec)
	if rec.Program != "/bin/bash" || !reflect.DeepEqual(rec.Args, note.Command) {
		t.Fatalf("the record lost the command: %q %q", rec.Program, rec.Args)
	}
	if rec.Dir != filepath.Dir(launcher) {
		t.Fatalf("the record lost the command's folder: %q, want %q", rec.Dir, filepath.Dir(launcher))
	}
	report := launchReportCompose(rec, "", nil, false)
	if strings.Contains(report, "did not get as far as a command") {
		t.Fatalf("the report says JukaHub did not get as far as a command it has:\n%s", report)
	}
	for _, want := range []string{
		"Program     : /bin/bash",
		"arg[1] = " + `"` + launcher + `"`,
		"Folder      : " + filepath.Dir(launcher),
	} {
		if !strings.Contains(report, want) {
			t.Fatalf("the report does not name %q:\n%s", want, report)
		}
	}
	// A note without a command leaves the record's own alone.
	rec = launchRecordNew("OldBits game", "Futurama", launcher)
	hakuxHandoffRecordCommand(hakuxHandoffNote{}, rec)
	if rec.Program != "" || len(rec.Args) != 0 || rec.Dir != "" {
		t.Fatalf("an empty note wrote a command: %q %q %q", rec.Program, rec.Args, rec.Dir)
	}
}

// The hand-off script asks the Hub for a launch ticket before the game starts
// when the card's launcher has no step for one (JH-UHTUGD), with the folders
// the Hub's menu passes it, and not when the launcher asks itself. A prep that
// failed says so, as the Hub's own launchers do.
func TestHakuxHandoffScriptAsksTheTicket(t *testing.T) {
	spec := hakuxHandoffSpec{
		PID: 1, Dir: "/mnt/SDCARD/Ports/OldBits", Status: "/s",
		Title:  "Disney's Extreme Skate Adventure",
		Ticket: "/mnt/SDCARD/Roms/Ports/oldbits-hub/lbhub", TicketGame: "desa",
		Folders: []string{
			"LBHUB_ROOT='/mnt/SDCARD/Roms/oldbits'",
			"LBHUB_MENU='/mnt/SDCARD/Ports'",
			"LB_HUBD='/mnt/SDCARD/Ports/oldbits-hub/data'",
		},
		Command: []string{"/bin/bash", "/mnt/SDCARD/Ports/OldBits/OldBits - Disney's Extreme Skate Adventure.sh"},
	}
	script := hakuxHandoffScript(spec)
	for _, want := range []string{
		"TICKET='/mnt/SDCARD/Roms/Ports/oldbits-hub/lbhub'\n",
		"TICKET_GAME='desa'\n",
		"TICKET_WAIT=5\n",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("the hand-off script does not hold %q:\n%s", want, script)
		}
	}
	// The Hub's folders go into the script's environment before the game's
	// command line, which the ticket step then runs with.
	folder := strings.Index(script, "export LBHUB_ROOT='/mnt/SDCARD/Roms/oldbits'\n")
	set := strings.Index(script, "set --")
	if folder < 0 || set < 0 || folder > set {
		t.Fatalf("the Hub's folders do not come before the command line:\n%s", script)
	}
	ticket := strings.Index(script, `-sx-run "$TICKET_GAME"`)
	failed := strings.Index(script, `step "launch ticket failed:`)
	start := strings.Index(script, `step "starting $TITLE"`)
	if ticket < 0 || failed < 0 || start < 0 || ticket > start || failed > start {
		t.Fatalf("the ticket is not asked, and its failure not recorded, before the game starts:\n%s", script)
	}
	spec.Ticket, spec.TicketGame, spec.Folders = "", "", nil
	script = hakuxHandoffScript(spec)
	if !strings.Contains(script, "TICKET=''\n") {
		t.Fatalf("a launcher that asks its own ticket got one from the hand-off:\n%s", script)
	}
	if strings.Contains(script, "export LBHUB_ROOT=") {
		t.Fatalf("a launcher without a ticket got the Hub's folders:\n%s", script)
	}
}

// The hand-off script runs the game, so it must parse as the firmware's own sh
// runs it: a quoting mistake here is a game that never starts.
func TestHakuxHandoffScriptIsShellSyntax(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh to check the hand-off script's syntax with")
	}
	spec := hakuxHandoffSpec{
		PID: 1, Dir: "/mnt/SDCARD/Ports/OldBits", Status: "/s",
		Title:  "Futurama's game",
		Ticket: "/mnt/SDCARD/Roms/Ports/oldbits-hub/lbhub", TicketGame: "futurama",
		Folders: []string{"LBHUB_ROOT='/mnt/SDCARD/Roms/oldbits'"},
		Command: []string{"/bin/bash", "/mnt/SDCARD/Ports/OldBits/OldBits - Futurama's game.sh"},
		Log:     "/mnt/SDCARD/Roms/oldbits/futurama/log.txt",
		Battery: "/sys/class/power_supply/battery", Supplies: "/sys/class/power_supply",
		SavePct: 20, SaveTo: "/mnt/SDCARD/Roms/oldbits/futurama/state",
		Boost: true, LogKeep: true, FreeCaches: true, KernelTune: true,
		Restore:     "/mnt/SDCARD/System/start.sh",
		SSHOff:      true,
		ClearScreen: true, ClearAgain: true, DisplayNote: true,
	}
	path := filepath.Join(t.TempDir(), "handoff.sh")
	if err := os.WriteFile(path, []byte(hakuxHandoffScript(spec)), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(shell, "-n", path).CombinedOutput(); err != nil {
		t.Fatalf("the hand-off script does not parse: %v\n%s\n%s", err, out, hakuxHandoffScript(spec))
	}
}

// An OldBits launcher refuses to start while the system's SSH is up, and a
// firmware that supervises its services has one running again a moment after
// JukaHub stopped it (JH-A2YAWX): the hand-off stops it once more right before
// the launcher and keeps it off for the first seconds, only when the restore
// script JukaHub left will start it again with the game's end.
func TestHakuxHandoffScriptKeepsSSHOffForTheLauncher(t *testing.T) {
	spec := hakuxHandoffSpec{
		PID: 1, Dir: "/mnt/SDCARD/Ports/OldBits", Status: "/s", Title: "Futurama",
		Restore: "/tmp/jukahub-handoff-restore.sh", SSHOff: true,
		Command: []string{"/bin/sh", "/mnt/SDCARD/Ports/OldBits/OldBits - Futurama.sh"},
	}
	script := hakuxHandoffScript(spec)
	if !strings.Contains(script, "SSH_OFF=1\n") {
		t.Fatalf("the hand-off script does not hold SSH_OFF=1:\n%s", script)
	}
	if !strings.Contains(script, `grep -q "SSH server" "$RESTORE"`) {
		t.Fatalf("the SSH stop is not limited to a server the restore script starts again:\n%s", script)
	}
	guard := strings.Index(script, "ssh_guard </dev/null")
	start := strings.Index(script, `step "starting $TITLE"`)
	if guard < 0 || start < 0 || guard > start {
		t.Fatalf("SSH is not stopped and watched before the game starts:\n%s", script)
	}
	if !strings.Contains(script, "kill -0 \"$$\"") {
		t.Fatalf("the SSH watch does not end with the hand-off:\n%s", script)
	}
	spec.SSHOff = false
	if !strings.Contains(hakuxHandoffScript(spec), "SSH_OFF=0\n") {
		t.Fatalf("a hand-off without an SSH check got the SSH watch:\n%s", hakuxHandoffScript(spec))
	}
}

// The hand-off's clear of the framebuffer was written once JukaHub had gone and
// once more four seconds in, and nothing after that: a frame something else
// drew into the framebuffer later — hakuX's launcher shows a splash, the
// firmware may start the OSD again — hid the game's Vulkan picture for the rest
// of its run (sound, no picture, again). The clear is now kept true while the
// game starts, and it never wipes a picture that changes under it (such a game
// draws into the framebuffer itself).
func TestHakuxHandoffKeepsTheFramebufferClear(t *testing.T) {
	spec := hakuxHandoffSpec{
		PID: 1, Dir: "/mnt/SDCARD/Emus/XBOX", Status: "/tmp/jukahub-xbox-handoff.status",
		Title: "Halo", Command: []string{"/bin/sh", "/mnt/SDCARD/Emus/XBOX/launch.sh"},
		ClearScreen: true, ClearAgain: true, DisplayNote: true,
	}
	script := hakuxHandoffScript(spec)
	// The look's bounds come from the Go constants, so a change here reaches
	// the script.
	for _, want := range []string{
		"FB_LOOK_KB=8192\n",
		"FB_LOOK_EVERY=5\n",
		"FB_NOW=$STATUS.fb.now\n",
		"CLEAR_FB=1\n",
		"CLEAR_AGAIN=1\n",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("the hand-off script does not hold %q:\n%s", want, script)
		}
	}
	// The watch runs for the game, not for a fixed number of looks: a splash
	// or an OSD can take the panel long after the boot.
	if strings.Contains(script, "FB_LOOKS") {
		t.Fatalf("the framebuffer watch still stops after a fixed number of looks:\n%s", script)
	}
	if !strings.Contains(script, "while kill -0 \"$$\" 2>/dev/null; do\n        if fb_nonzero") {
		t.Fatalf("the framebuffer watch does not run until the game ends:\n%s", script)
	}
	// One rule: a page that is not zero is a picture over the game and is
	// cleared, unless the game itself holds the framebuffer, which is the one
	// picture never wiped.
	seen := strings.Index(script, "if fb_nonzero \"$FB_NOW\"; then")
	holder := strings.Index(script, "if fb_held; then")
	clear := strings.Index(script, "framebuffer cleared again")
	stop := strings.Index(script, "the framebuffer itself is being drawn into")
	if seen < 0 || holder < 0 || clear < 0 || stop < 0 || holder < seen || clear < holder || stop < holder {
		t.Fatalf("the framebuffer watch does not clear a picture and stop only for the game that holds the framebuffer:\n%s", script)
	}
	// The holder test is one line of evidence the kernel keeps: a descendant
	// with no shell's name and /dev/fb0 open. No program names are listed,
	// because a list of names is out of date as soon as a helper changes.
	for _, want := range []string{
		"fb_held() {",
		"is_shell \"$FB_P\" && continue",
		`[ "$(readlink "$FB_F" 2>/dev/null)" = /dev/fb0 ] && return 0`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("the framebuffer watch's holder test does not hold %q:\n%s", want, script)
		}
	}
	for _, unwanted := range []string{"*/dd |", "FB_LOOK_BOOT", "FB_LOOK_LATER", "FB_PREV", "FB_ZERO", "cp \"$FB_NOW\""} {
		if strings.Contains(script, unwanted) {
			t.Fatalf("the framebuffer watch still holds %q:\n%s", unwanted, script)
		}
	}
	// One look is one read of the page and one count of what is not zero.
	for _, want := range []string{
		`dd if=/dev/fb0 of="$1" bs=1024 count="$FB_LOOK_KB"`,
		`FN_N="$(tr -d '\000' < "$1" | wc -c)"`,
		`[ "$FN_N" -gt 0 ]`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("a look does not hold %q:\n%s", want, script)
		}
	}
	// The watch runs beside the launcher and ends with the hand-off.
	start := strings.Index(script, "fb_hold </dev/null")
	launch := strings.Index(script, `step "starting $TITLE"`)
	kill := strings.Index(script, `[ -n "$FB_PID" ] && kill "$FB_PID"`)
	if start < 0 || launch < 0 || start < launch || kill < 0 {
		t.Fatalf("the framebuffer watch does not start after the launcher and end with the hand-off:\n%s", script)
	}
	// The display note no longer clears blind before it looks.
	if strings.Contains(script, "[ \"$CLEAR_AGAIN\" = 1 ] && clear_fb") {
		t.Fatalf("the display note still clears the framebuffer blind:\n%s", script)
	}
	// A hand-off that does not clear the screen gets neither the look's bounds
	// nor the watch's own files, and its watch stays off.
	spec.ClearScreen, spec.ClearAgain = false, false
	script = hakuxHandoffScript(spec)
	for _, unwanted := range []string{"FB_LOOK_KB=", "FB_NOW=", "CLEAR_FB=1\n", "CLEAR_AGAIN=1\n"} {
		if strings.Contains(script, unwanted) {
			t.Fatalf("a hand-off that does not clear the screen holds %q:\n%s", unwanted, script)
		}
	}
	if !strings.Contains(script, "CLEAR_AGAIN=0\n") || !strings.Contains(script, "[ \"$CLEAR_AGAIN\" = 1 ]; then\n    fb_hold") {
		t.Fatalf("the framebuffer watch is not off for a hand-off that does not clear the screen:\n%s", script)
	}
}

// The clear runs where the panel really is the framebuffer, and it used to ask
// the hardware table for the chip instead: a SoC that came back as another one
// (or as none) switched the clear off on a Smart Pro whose panel is /dev/fb0,
// and JukaHub's last opaque frame stayed over hakuX's Vulkan layer for the
// whole game — sound, no picture. The framebuffer is asked now, and only a
// character device counts; a handheld without one (the Smart Pro S's DRM/KMS)
// is left alone.
func TestHandoffClearAsksTheFramebuffer(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "fb0")
	if err := os.WriteFile(file, []byte("not a framebuffer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if handoffFBUsable(file) {
		t.Fatal("a regular file was taken for the panel's framebuffer")
	}
	if handoffFBUsable(filepath.Join(dir, "missing")) {
		t.Fatal("a framebuffer that is not there was taken for one")
	}
	if handoffClearsScreenFor(true, file) {
		t.Fatal("a hand-off would clear a file that is not the panel")
	}
	if handoffClearsScreenFor(false, os.DevNull) {
		t.Fatal("a hand-off on a device that is not a handheld clears the screen")
	}
	// The OS's null device is a character device: the same check the panel
	// passes. A host whose null device is not one says nothing about a panel.
	if info, err := os.Stat(os.DevNull); err == nil && info.Mode()&os.ModeCharDevice != 0 {
		if !handoffFBUsable(os.DevNull) {
			t.Fatalf("%s is a character device but not taken for a framebuffer", os.DevNull)
		}
		if !handoffClearsScreenFor(true, os.DevNull) {
			t.Fatalf("a handheld with a framebuffer character device does not clear the screen")
		}
	}
}

// A player who wants JukaHub's in-game menu and Juka over an Xbox game can
// turn the screen hand-off off: the start then goes beside JukaHub, as a
// launcher that cannot take the hand-off already does. On is the default, so
// nothing changes for a card that never touched the switch.
func TestXboxHandoffSetting(t *testing.T) {
	prev := appConfig
	t.Cleanup(func() { appConfig = prev })
	appConfig = &Config{}
	row := xboxHandoffSettingsRow()
	if !xboxHandoffEnabled(appConfig) || !row.Get(appConfig) {
		t.Fatal("hakuX screen hand-off is not on by default")
	}
	launcher := filepath.Join(t.TempDir(), "XBOX", "launch.sh")
	if err := os.MkdirAll(filepath.Dir(launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	game := libraryGame{System: emuXboxEntryName}
	if !xboxHandoffWantedFor(game, launcher, appConfig, false, true) {
		t.Fatal("an Xbox game did not take the hand-off with the switch on")
	}
	setStoreBool(appConfig, xboxHandoffKey, false)
	if xboxHandoffEnabled(appConfig) || row.Get(appConfig) {
		t.Fatal("the switch did not stay off")
	}
	if xboxHandoffWantedFor(game, launcher, appConfig, false, true) {
		t.Fatal("an Xbox game still takes the hand-off with the switch off")
	}
}
