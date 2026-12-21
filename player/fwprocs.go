package main

// fwprocs.go — firmware processes JukaHub does not use, stopped while JukaHub
// has the handheld and started again when it leaves for the stock menu.
//
// The stock firmware runs background processes JukaHub never talks to: its
// own music service (musicserver on TrimUI), the stock menu's Bluetooth
// settings helper (trimui_btmanager), and the network servers a connection is
// not using (SSH, FTP, Telnet, Samba, SFTPGo, File Browser and a Syncthing
// that is not JukaHub's own — the same list launchroom.go stops for an app or
// game). Idle they only take power and memory; musicserver also showed in the
// battery card's drain list. So JukaHub stops them as soon as it starts (on a
// goroutine, before its first frame) and starts them again when it leaves for
// the stock menu:
//
//   - each process is recorded the way launchroom.go records a server
//     (program, arguments, folder, environment) before it is signalled, so it
//     starts again exactly as it ran;
//   - the record is written to /tmp/jukahub-fwprocs.json: a reboot starts
//     every service anyway, and a crash leaves the record for the next run's
//     exit;
//   - a network server with a connection open is in use and stays; only idle
//     ones stop;
//   - while a game has the handheld with JukaHub closed (hakux_handoff.go,
//     oldbits_handoff.go, psremote.go) what was stopped stays stopped: a game
//     does not need it, and it would only take power and memory beside the
//     game. JukaHub's next exit for the stock menu starts it;
//   - only on TrimUI handhelds; everywhere else the file does nothing.
//
// The stock menu still has its services when JukaHub quits to it. Nothing of
// the firmware's menu, input, audio, Wi-Fi or Bluetooth daemons is touched.
// TrimUI's hardwareservice is kept: it drives the Smart Pro S fan, and the
// lights while JukaHub is not driving them (Stick lights off, screen
// hand-off).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// fwProcsStateVersion is the restart record's layout.
	fwProcsStateVersion = 1
	// fwProcsGrace is what a stopped process gets to quit on SIGTERM before it
	// is killed: the firmware daemons quit at once.
	fwProcsGrace = 400 * time.Millisecond
)

// fwProcExtraRules are the firmware services that are not network servers
// (launchRoomServerRules has those) and that JukaHub never uses. Each is one
// JukaHub replaces itself or does not need: the stock music service and the
// menu's Bluetooth settings helper (JukaHub talks to bluetoothd itself). Never
// the input daemon, keymon, the scene daemon, thermald, the radios or
// hardwareservice: those keep the pad, keys, FN switch, Wi-Fi and Bluetooth
// working, and hardwareservice drives the Smart Pro S fan and the lights
// while JukaHub is not driving them.
var fwProcExtraRules = [...]closeAllRule{
	{"musicserver", '=', "Firmware music"},         // TrimUI's stock music service
	{"trimui_btmanager", '=', "Bluetooth manager"}, // the stock menu's BT settings helper
}

// fwProcSaved is what it takes to start one stopped process again.
type fwProcSaved struct {
	Version int      `json:"version"`
	Label   string   `json:"label,omitempty"`
	Comm    string   `json:"comm"`
	Exe     string   `json:"exe"`
	Args    []string `json:"args"`
	Dir     string   `json:"dir"`
	Env     []string `json:"env"`
}

// fwProcsState is the restart record: every process one pause stopped.
type fwProcsState struct {
	Version int           `json:"version"`
	Procs   []fwProcSaved `json:"procs"`
}

// fwProcsProc is one process the scan found and how it ran.
type fwProcsProc struct {
	pid   int
	start uint64
	info  fwProcSaved
}

// fwProcsStatePath is where the restart record waits in RAM (a variable for
// the tests).
var fwProcsStatePath = func() string { return filepath.Join(os.TempDir(), "jukahub-fwprocs.json") }

func init() {
	// The exit hook is always registered (before the main loop, so Cleanup is
	// never appended to while it runs): on other devices fwProcsResume does
	// nothing.
	Cleanup = append(Cleanup, fwProcsResume)
	// Stop them as soon as JukaHub starts (not after the first frame): the
	// firmware starts them moments before JukaHub and they would only take
	// memory and power while it boots its screen. The scan runs on a
	// goroutine so it never holds the boot.
	if fwProcsSupported() {
		go fwProcsPause()
	}
}

// fwProcLabel names a process JukaHub does not use: one of fwProcExtraRules,
// or a background server of launchRoomServerRules (tcpsvd running one
// included). Pure.
func fwProcLabel(comm string, argv []string, exe string) (string, bool) {
	names := []string{comm}
	if len(argv) > 0 {
		names = append(names, closeAllBase(argv[0]))
	}
	if exe != "" {
		names = append(names, closeAllBase(exe))
	}
	for _, n := range names {
		lower := strings.ToLower(strings.TrimSpace(n))
		if lower == "" {
			continue
		}
		for _, r := range fwProcExtraRules {
			if closeAllRuleMatch(r, lower) {
				return r.label, true
			}
		}
	}
	return launchRoomServerLabel(comm, argv, exe)
}

// fwProcsCommCandidate reports whether a process's name in the kernel (comm,
// 15 characters at most) can be one of the processes above, so the scan reads
// a command line only for these. Pure.
func fwProcsCommCandidate(comm string) bool {
	lower := strings.ToLower(strings.TrimSpace(comm))
	for _, r := range fwProcExtraRules {
		if closeAllRuleMatch(r, lower) {
			return true
		}
	}
	return launchRoomCommCandidate(comm)
}

// fwProcsLoadSaved reads the restart record an earlier pause wrote. Only
// entries that are one of the processes JukaHub stops are kept.
func fwProcsLoadSaved() []fwProcSaved {
	data, err := os.ReadFile(fwProcsStatePath())
	if err != nil || len(data) == 0 {
		return nil
	}
	var st fwProcsState
	if json.Unmarshal(data, &st) != nil || st.Version != fwProcsStateVersion {
		return nil
	}
	var out []fwProcSaved
	for _, s := range st.Procs {
		if s.Exe == "" || len(s.Args) == 0 {
			continue
		}
		label, ok := fwProcLabel(s.Comm, s.Args, s.Exe)
		if !ok {
			continue
		}
		s.Label = label
		s.Version = fwProcsStateVersion
		out = append(out, s)
	}
	return out
}

// fwProcsSave writes the restart record, renamed into place so a crash never
// leaves half a file.
func fwProcsSave(procs []fwProcSaved) error {
	data, err := json.Marshal(fwProcsState{Version: fwProcsStateVersion, Procs: procs})
	if err != nil {
		return err
	}
	p := fwProcsStatePath()
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// fwProcsPause stops the firmware processes JukaHub does not use if they run
// and records how each ran. Any goroutine, at start (before the first frame).
func fwProcsPause() {
	if !fwProcsSupported() {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			logWarn("fwprocs", "stopping unused firmware processes failed: %v", r)
		}
	}()
	procs := fwProcsScan()
	if len(procs) == 0 {
		return // nothing unused is running, or nothing can be started again
	}
	saved := make([]fwProcSaved, 0, len(procs))
	for _, p := range procs {
		saved = append(saved, p.info)
	}
	if err := fwProcsSave(saved); err != nil {
		logWarn("fwprocs", "the unused firmware processes keep running: their restart record could not be written (%v)", err)
		return
	}
	fwProcsEnd(procs)
	var names []string
	for _, p := range procs {
		names = append(names, p.info.Label+" (pid "+strconv.Itoa(p.pid)+")")
	}
	logInfo("fwprocs", "stopped unused firmware processes: %s", strings.Join(names, ", "))
}

// fwProcsResume starts the stopped processes again on JukaHub's exit, unless a
// screen hand-off is under way: then the record waits in /tmp for the next
// run's exit. A Cleanup hook.
func fwProcsResume() {
	if !fwProcsSupported() {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			logWarn("fwprocs", "starting the unused firmware processes again failed: %v", r)
		}
	}()
	saved := fwProcsLoadSaved()
	if len(saved) == 0 {
		return
	}
	if fwProcsHandoffActive() {
		logInfo("fwprocs", "unused firmware processes left stopped: a screen hand-off is under way")
		return
	}
	failed := false
	for i := range saved {
		s := &saved[i]
		if fwProcsRunning(s.Comm, s.Exe) {
			continue
		}
		if err := fwProcsStart(s); err != nil {
			logWarn("fwprocs", "%s did not start again: %v", s.Label, err)
			failed = true
			continue
		}
		logInfo("fwprocs", "started %s again (%s)", s.Label, s.Exe)
	}
	if !failed {
		_ = os.Remove(fwProcsStatePath())
	}
}

// fwProcsHandoffActive reports a screen hand-off in progress: a game takes the
// handheld with JukaHub closed (a hand-off script or its marker is on disk).
func fwProcsHandoffActive() bool {
	var paths []string
	if hakuxHandoffScriptName != "" {
		paths = append(paths, hakuxHandoffPath(hakuxHandoffScriptName))
	}
	paths = append(paths, psHandoffPath())
	if marker := psScreenHandoffMarkerPath(); marker != "" {
		paths = append(paths, marker)
	}
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := os.Lstat(p); err == nil {
			return true
		}
	}
	return false
}
