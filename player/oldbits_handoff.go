package main

// oldbits_handoff.go — an OldBits game gets the handheld to itself: JukaHub
// closes while it plays and comes back when it ends.
//
// Juka (2026-12-02): "LBHUB_WRAP continue to use but make sure to optimize it
// and try to squeeze out ram as much s possible...we want performance speed".
// OldBits' games are Xbox and PS2 games rebuilt to run natively on the
// handheld's ARM cores (oldbits.net): the heaviest programs a 1 GB TrimUI
// runs. OldBits Hub's own menu starts one with little else alive — OldBits
// Hub.sh:142 runs its launcher as
//
//	LBHUB_WRAP=1 LB_NO_INTRO=$GAME_NOINTRO nice -n -19 bash "$GAME_SH"
//
// (the line JukaHub's launcher scripts run as well, oldbits_games.go) — while
// beside JukaHub the same game shares the RAM with JukaHub's own 110–140 MB
// resident (the memory lines of JH-K7NKHB, JH-AN6U7W and JH-8N9T2E) and its
// parked main loop. So where ports are short of memory
// (xboxBoostPortsNeedMemory: the 1 GB handhelds) and Heavy-game boost is on,
// an OldBits game started from JukaHub takes the screen hand-off hakuX's Xbox
// games take (hakux_handoff.go): JukaHub writes the hand-off script, leaves
// its pid for launch.sh and quits. Before it quits:
//
//   - the servers a start beside JukaHub stops stop now, and come back when
//     the game ends (launchRoomHandoffStop): SSH always — the game's launcher
//     refuses to start while it runs (JH-QH8R5Q) — and with "Free memory for
//     apps & games" on the other idle ones;
//   - Heavy-game boost's hardware half: parked cores online, the GPU's and the
//     memory controller's clocks up, the card's read-ahead raised, which
//     JukaHub's next start puts back (hakuxHandoffBoost, xboxBoostRecover);
//   - the swap goes on if this boot has not switched it on yet (memSwapLaunch).
//
// The script then waits for JukaHub to be gone, drops the page cache JukaHub
// left and compacts memory, keeps the kernel's console log level and RCU pace
// as JukaHub had them, gives the CPU the performance governor and runs the
// game's launcher exactly as a start beside JukaHub would — the firmware's own
// sh, PATH and environment (portBuildLaunchPlan, ports_nowrap.go) — with its
// output in the port's own launch log after JukaHub's notes. When the game
// ends the servers start again, launch.sh starts JukaHub, and its return
// (hakuxHandoffReturn) credits the time played, opens Games → OldBits on the
// game and, for a start that did not get going, shows the port's launch card
// read from that log (gamediag_port.go: the game's own #<code>, the Hub
// launcher's "game ended rc=" line, the last lines of the game's log.txt).
//
// While JukaHub is closed the game has no JukaHub in-game menu or hotkeys:
// OldBits' own launcher watches for its quit, as when the Hub's menu starts it.
// So only a game that runs through a launcher the Hub owns takes the hand-off
// (oldBitsHandoffQuits); the fallback that runs a game's binary itself, with no
// such watcher, stays beside JukaHub, whose in-game menu can end it.
//
// Anywhere it cannot work — Heavy-game boost off, a handheld with room to
// spare, a JukaHub started by hand or under a launch.sh without the screen
// hand-off, a script that cannot be written or started — the game starts
// beside JukaHub as before (startPortScript).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// oldBitsHandoffWanted reports whether the start of script — an OldBits game's
// launcher — takes the hand-off on this handheld (the file comment). Main
// thread (the switch is read from the config).
func oldBitsHandoffWanted(script string) bool {
	if IsWindows() || !IsTrimuiDevice() {
		return false
	}
	if _, ok := oldBitsLauncherGame(script); !ok {
		return false
	}
	return xboxBoostEnabled(appConfig) && xboxBoostKindForPort(script) == xboxBoostGame
}

// oldBitsHandoffQuits reports whether the game script starts runs through a
// launcher OldBits Hub owns — the one beside the games folder, or the one the
// Hub's generator writes (oldBitsLauncherScript) — whose quit watcher ends the
// game with JukaHub closed. Main thread: it reads the games folder's scripts.
func oldBitsHandoffQuits(script string) bool {
	dir := oldBitsLauncherGameDir(script)
	if dir == "" {
		return false
	}
	if oldBitsHubGameLauncher(dir) != "" {
		return true
	}
	return oldBitsHubLauncherGenerator(oldBitsHubProgramDir(oldBitsPortScript())) != ""
}

// oldBitsHandoffTicketSpec is what the hand-off script's launch-ticket step
// needs for the launch: OldBits Hub's launcher, the game's folder name, and the
// Hub's folders as its menu passes them ("", "", nil when there is no Hub).
// The card's launcher may be one an older JukaHub wrote, with no ticket step at
// all — JH-UHTUGD started Disney's Extreme Skate Adventure from a 602-byte
// script, JH-59P4SK and JH-8Q7Y8S started Futurama from a 618-byte one, and
// each game ended at once on its own #5532 — or one whose own hubPrep failed.
// So the hand-off asks for a fresh ticket on every OldBits start, as the Hub's
// own menu does before every launcher; a launcher that asks for its own simply
// asks twice, which the Hub allows. Main thread: it reads the card's script.
func oldBitsHandoffTicketSpec(script string) (ticket, game string, folders []string) {
	dir := oldBitsLauncherGameDir(script)
	if dir == "" {
		return "", "", nil
	}
	hub := oldBitsHubProgramDir(oldBitsPortScript())
	if hub == "" {
		return "", "", nil
	}
	return filepath.Join(hub, "lbhub"), filepath.Base(dir), oldBitsHubFolders(dir)
}

// oldBitsHandoffNote starts the launch note an OldBits start leaves in the
// port's own log: JukaHub closed while the game ran (the hand-off), the one
// thing such a start does that OldBits Hub's own menu does not, so the card
// can name the check that settles it (gameDiagPortLogFindings, JH-R7FADN).
const oldBitsHandoffNote = "the handheld given to the game: "

// oldBitsHubFolders is the Hub's three folders, as its menu passes them to its
// launchers and to the launch-ticket step: LBHUB_ROOT (where the games are),
// LBHUB_MENU (which ports folder the menu is in) and LB_HUBD (the Hub's data
// folder, "" for a card without the Hub). One place, so the launcher script
// (oldBitsLauncherScript) and the hand-off script (hakuxHandoffSpec.Folders)
// give the same three.
func oldBitsHubFolders(gameDir string) []string {
	hubData := ""
	if hub := oldBitsHubProgramDir(oldBitsPortScript()); hub != "" {
		hubData = filepath.Join(hub, "data")
	}
	return []string{
		"LBHUB_ROOT=" + oldBitsShellQuote(filepath.Dir(gameDir)),
		"LBHUB_MENU=" + oldBitsShellQuote(filepath.Dir(oldBitsPortScript())),
		"LB_HUBD=" + oldBitsShellQuote(hubData),
	}
}

// oldBitsHandoffStart hands the screen to an OldBits game and asks JukaHub to
// quit; startPortScript calls it with the plan a start beside JukaHub would
// use, once every check before a start has passed. It reports whether it took
// the start (the caller returns then); false starts the game beside JukaHub as
// before, the reason in the log. Main thread.
func oldBitsHandoffStart(name, script string, plan portLaunchPlan) bool {
	if !oldBitsHandoffWanted(script) {
		return false
	}
	tag := handoffKindTag(handoffKindOldBits)
	game := portLibraryGame(script)
	title := hakuxGameTitle(game)
	if hakuxHandoffBegun {
		// JukaHub is already closing for a game: a second press is spent.
		return true
	}
	if !oldBitsHandoffQuits(script) {
		logInfo(tag, "%s starts beside JukaHub: it runs without OldBits Hub's own launcher, whose quit watcher ends a game while JukaHub is closed", title)
		return false
	}
	if !psLauncherWaitsForHandoff() {
		logInfo(tag, "%s starts beside JukaHub: this launch.sh does not wait for a screen helper", title)
		return false
	}
	marker := psScreenHandoffMarkerPath()
	if marker == "" {
		logInfo(tag, "%s starts beside JukaHub: JukaHub's folder is unknown", title)
		return false
	}
	// The port's own launch log, begun as a start beside JukaHub begins it —
	// the command, its environment, the notes — which the script adds the
	// launcher's output to and the return's card reads (diagnosePort).
	notes := append(append([]string(nil), plan.Notes...),
		oldBitsHandoffNote+"JukaHub closed while it ran and started again after it (oldbits_handoff.go)")
	plan.Notes = notes
	logPath := ""
	if f, p := portLogOpen(name, script, plan); f != nil {
		_ = f.Close()
		logPath = p
	}
	env := childEnvWithPWD(plan.Env, plan.Dir)
	if pcm := audioRouteChildPCM(); pcm != "" {
		if _, set := childEnvLookup(env, "AUDIODEV"); !set {
			// A Bluetooth headset routed: the game's sound goes there too
			// (JukaHub, the PCM's one client, is gone by then).
			env = append(env, "AUDIODEV="+pcm)
		}
	}
	scriptPath := hakuxHandoffPath(hakuxHandoffScriptName)
	statusPath := hakuxHandoffPath(hakuxHandoffStatusName)
	notePath := hakuxHandoffPath(hakuxHandoffNoteName)
	// A launcher an older JukaHub wrote has no launch-ticket step, and a game
	// can refuse on a stale one: the hand-off script asks for it then.
	ticket, ticketGame, ticketFolders := oldBitsHandoffTicketSpec(script)
	spec := hakuxHandoffSpec{
		PID:     os.Getpid(),
		Dir:     plan.Dir,
		Command: append([]string{plan.Name}, plan.Args...),
		Status:  statusPath,
		Log:     logPath,
		Title:   title,
		Boost:   true,
		// The log holds JukaHub's notes; the game gets the memory JukaHub's
		// page cache held and the kernel as it was beside JukaHub, and the
		// servers come back from launchRoomHandoffPath when it ends.
		LogKeep:    logPath != "",
		FreeCaches: true,
		KernelTune: handoffKernelTune(),
		Restore:    launchRoomHandoffPath,
		Ticket:     ticket,
		TicketGame: ticketGame,
		Folders:    ticketFolders,
		// The game's launcher refuses to start while system SSH is on, and a
		// firmware that supervises its servers starts SSH again right after
		// JukaHub stopped it (JH-A2YAWX): the script keeps it off through the
		// launcher's own check. The restore script starts it again with the
		// game's end.
		SSHOff: true,
	}
	// The battery watch stands in for the low-battery guard, which closes with
	// JukaHub (instantresume.go), as for an Xbox game.
	if lowBatteryGuardEnabled(appConfig) {
		if dir := batterySysfsDir(); dir != "" && regularFile(filepath.Join(dir, "capacity")) {
			spec.Battery, spec.Supplies, spec.SavePct = dir, powerSupplyRoot, batteryWarnNow().savePct()
		}
	}
	// An earlier hand-off's files are not this one's.
	_ = os.Remove(statusPath)
	_ = os.Remove(notePath)
	if err := os.WriteFile(scriptPath, []byte(hakuxHandoffScript(spec)), 0o700); err != nil {
		logWarn(tag, "%s starts beside JukaHub: the hand-off script could not be written (%v)", title, err)
		return false
	}
	// The firmware's own sh runs the script, as it runs the game's launcher.
	cmd := hiddenCommand(portNativeShell(), "--", scriptPath)
	cmd.Dir = plan.Dir
	cmd.Env = env
	configureChiakiDetached(cmd)
	if err := cmd.Start(); err != nil {
		_ = os.Remove(scriptPath)
		logWarn(tag, "%s starts beside JukaHub: the hand-off script did not start (%v)", title, err)
		return false
	}
	pid := cmd.Process.Pid
	// Without the marker launch.sh would give the screen to the stock menu as
	// JukaHub quits, and never bring JukaHub back: no marker, no hand-off.
	if err := os.WriteFile(marker, []byte(strconv.Itoa(pid)+"\n"), 0o644); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = os.Remove(scriptPath)
		logWarn(tag, "%s starts beside JukaHub: the screen hand-off could not be recorded (%v)", title, err)
		return false
	}
	go func() { _ = cmd.Wait() }()
	hakuxHandoffBegun = true
	note := hakuxHandoffNote{
		Version:      hakuxHandoffNoteVersion,
		Path:         script,
		System:       oldBitsLibrarySystem,
		Title:        game.Title,
		DisplayTitle: game.DisplayTitle,
		Launcher:     script,
		Command:      append([]string(nil), spec.Command...),
		Log:          logPath,
		Script:       pid,
		Kind:         handoffKindOldBits,
		FromLibrary:  gameLib.open,
	}
	// The start counts now — the recents, the game's launches, the Continue
	// card — as a start beside JukaHub counts it, and the next start credits
	// the time played (hakuxHandoffReturn).
	gmetaNoteLaunch(game)
	if recents := recordGameLaunch(game); len(recents) > 0 && recents[0].Path == game.Path {
		note.PlayedAt = recents[0].PlayedAt
	}
	if data, err := json.Marshal(note); err != nil {
		logWarn(tag, "the note for the return from %s was not written: %v", title, err)
	} else if err := os.WriteFile(notePath, data, 0o600); err != nil {
		logWarn(tag, "the note for the return from %s was not written: %v", title, err)
	}
	what := "nothing else to stop"
	if stopped := launchRoomHandoffStop(launchRoomOn()); len(stopped) > 0 {
		what = "stopped " + strings.Join(stopped, ", ") + " until it ends"
	}
	hakuxHandoffBoost(game)
	// The swap, if this boot has not switched it on yet: beside JukaHub's
	// exit, which takes longer than switching on a swap file already written.
	go memSwapLaunch()
	logInfo(tag, "%s gets the handheld to itself: hand-off script pid %d runs %s once JukaHub has closed (%s), and launch.sh starts JukaHub again when the game ends",
		title, pid, strings.Join(spec.Command, " "), what)
	ShowToast(title+" is starting — JukaHub closes while it plays and comes back after", ToastKindInfo)
	requestAppExit()
	return true
}
