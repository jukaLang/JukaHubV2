package main

// oldbits_install_test.go — the OldBits entry installs and starts as a port:
// its archive formats, the address in its URL, and the launcher its console
// resolves to (it used to fall through to "no emulator found").

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeOldBitsTar(t *testing.T, path, script string, gzipped bool) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var w *tar.Writer
	if gzipped {
		gz := gzip.NewWriter(f)
		defer gz.Close()
		w = tar.NewWriter(gz)
	} else {
		w = tar.NewWriter(f)
	}
	defer w.Close()
	files := map[string]string{
		"OldBits Hub.sh":                   script,
		"oldbits-hub/lbhub":                "program",
		"oldbits-hub/lib/x":                "lib",
		"oldbits-hub/lib/libSDL2-2.0.so.0": "sdl",
	}
	for name, body := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
}

func writeOldBitsZip(t *testing.T, path, script string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	defer w.Close()
	files := map[string]string{
		"OldBits Hub.sh":    script,
		"oldbits-hub/lbhub": "program",
	}
	for name, body := range files {
		e, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOldBitsUnpackReadsItsFormats(t *testing.T) {
	const script = "#!/bin/bash\nHUB=\"$HERE/oldbits-hub\"\n"
	for _, tc := range []struct {
		name string
		file string
		make func(t *testing.T, path, script string)
	}{
		{"tar.gz", "hub-archive.tar.gz", func(t *testing.T, path, script string) { writeOldBitsTar(t, path, script, true) }},
		{"plain tar with a .zip name", "hub-archive.zip", func(t *testing.T, path, script string) { writeOldBitsTar(t, path, script, false) }},
		{"zip", "hub-archive.zip", writeOldBitsZip},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			archive := filepath.Join(dir, tc.file)
			tc.make(t, archive, script)
			if err := oldBitsUnpack(archive, dir); err != nil {
				t.Fatalf("unpack: %v", err)
			}
			out := filepath.Join(dir, "unpacked")
			if raw, err := os.ReadFile(filepath.Join(out, "OldBits Hub.sh")); err != nil || string(raw) != script {
				t.Fatalf("launcher = %q, %v", raw, err)
			}
			if !regularFile(filepath.Join(out, "oldbits-hub", "lbhub")) {
				t.Fatal("the program folder was not unpacked")
			}
		})
	}
}

func TestOldBitsArchiveName(t *testing.T) {
	for url, want := range map[string]string{
		"https://oldbits.net/dl/_hub/OldBitsHub-2026.11.30-1807.tar.gz?m=1&w=1": "hub-archive.tar.gz",
		"https://example.com/hub.tgz":                                           "hub-archive.tar.gz",
		"https://example.com/hub.tar":                                           "hub-archive.tar",
		"https://example.com/hub.zip":                                           "hub-archive.zip",
	} {
		if got := oldBitsArchiveName(url); got != want {
			t.Errorf("oldBitsArchiveName(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestOldBitsHubProgramDir(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "OldBits Hub.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsHubProgramDir(script); got != "" {
		t.Fatalf("no program folder should be found yet, got %q", got)
	}
	hub := filepath.Join(dir, "oldbits-hub")
	if err := os.MkdirAll(filepath.Join(hub, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsHubProgramDir(script); got != hub {
		t.Fatalf("oldBitsHubProgramDir = %q, want %q", got, hub)
	}
	// The archive's own program and SDL library make the launch ready.
	if err := os.WriteFile(filepath.Join(hub, "lib", "libSDL2-2.0.so.0"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := oldBitsPreflight(script); err != nil {
		t.Fatalf("preflight: %v", err)
	}
}

func writeOldBitsInstallFile(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

// sameOldBitsPath reports whether two paths name the same file or folder. On a
// case-insensitive host (Windows) Roms/Ports and Roms/PORTS are one folder, so
// comparing the spelled path would fail although the device's choice is right.
func sameOldBitsPath(got, want string) bool {
	g, err := os.Stat(got)
	if err != nil {
		return false
	}
	w, err := os.Stat(want)
	if err != nil {
		return false
	}
	return os.SameFile(g, w)
}

// A CrossMix/TrimUI card keeps the menu script in Roms/PORTS and the program
// folder in Data/ports. The launcher itself looks there, so JukaHub must too:
// it used to find no program and refuse a working Hub as "incomplete".
func TestOldBitsHubSplitLayoutFindsTheProgram(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	card := portMasterSDRoot

	script := filepath.Join(card, "Roms", "PORTS", oldBitsHubScriptName)
	program := filepath.Join(card, "Data", "ports", "oldbits-hub")
	writeOldBitsInstallFile(t, script, "#!/bin/bash\n", 0o755)
	writeOldBitsInstallFile(t, filepath.Join(program, "lbhub"), "\x7fELF", 0o755)
	writeOldBitsInstallFile(t, filepath.Join(program, "lib", "libSDL2-2.0.so.0"), "x", 0o644)

	if got := oldBitsHubProgramDir(script); got != program {
		t.Fatalf("oldBitsHubProgramDir = %q, want %q", got, program)
	}
	if err := oldBitsPreflight(script); err != nil {
		t.Fatalf("preflight: %v", err)
	}
	if got := oldBitsPortScript(); !sameOldBitsPath(got, script) {
		t.Fatalf("oldBitsPortScript = %q, want the menu script %q", got, script)
	}
}

// The first press on a split-layout Hub must be accepted as installed: no
// catalogue read, no download, just the launcher's path.
func TestOldBitsEnsureInstalledAcceptsASplitLayout(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	card := portMasterSDRoot

	script := filepath.Join(card, "Roms", "PORTS", oldBitsHubScriptName)
	program := filepath.Join(card, "Data", "ports", "oldbits-hub")
	writeOldBitsInstallFile(t, script, "#!/bin/bash\n", 0o755)
	writeOldBitsInstallFile(t, filepath.Join(program, "lbhub"), "\x7fELF", 0o755)
	writeOldBitsInstallFile(t, filepath.Join(program, "lib", "libSDL2-2.0.so.0"), "x", 0o644)

	got, err := oldBitsEnsureInstalled(nil)
	if err != nil {
		t.Fatalf("oldBitsEnsureInstalled: %v", err)
	}
	if !sameOldBitsPath(got, script) {
		t.Fatalf("oldBitsEnsureInstalled = %q, want %q", got, script)
	}
}

// A bare launcher left in an earlier ports folder must not shadow a complete
// one: the complete Hub is the row that starts.
func TestOldBitsPortScriptSkipsABareLeftover(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	card := portMasterSDRoot

	writeOldBitsInstallFile(t, filepath.Join(card, "Ports", oldBitsHubScriptName), "#!/bin/bash\n", 0o755)
	script := filepath.Join(card, "Roms", "PORTS", oldBitsHubScriptName)
	writeOldBitsInstallFile(t, script, "#!/bin/bash\n", 0o755)
	writeOldBitsInstallFile(t, filepath.Join(card, "Roms", "PORTS", "oldbits-hub", "lbhub"), "\x7fELF", 0o755)

	if got := oldBitsPortScript(); !sameOldBitsPath(got, script) {
		t.Fatalf("oldBitsPortScript = %q, want the complete launcher %q", got, script)
	}
}

// Two complete copies are distinguished by where the Hub's games folder is:
// the Hub keeps games beside the menu folder that started it, so that copy is
// the one the player's installed games belong to.
func TestOldBitsPortScriptFollowsTheGamesFolder(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	card := portMasterSDRoot

	roms := filepath.Join(card, "Roms", "PORTS")
	for _, dir := range []string{filepath.Join(card, "Ports"), roms} {
		writeOldBitsInstallFile(t, filepath.Join(dir, oldBitsHubScriptName), "#!/bin/bash\n", 0o755)
		writeOldBitsInstallFile(t, filepath.Join(dir, "oldbits-hub", "lbhub"), "\x7fELF", 0o755)
	}
	if err := os.MkdirAll(filepath.Join(card, "Roms", "oldbits", "gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsPortScript(); !sameOldBitsPath(got, filepath.Join(roms, oldBitsHubScriptName)) {
		t.Fatalf("oldBitsPortScript = %q, want the launcher whose games folder exists", got)
	}
}

// A card whose games live at its root (<card>/oldbits) and whose Hub records
// that folder: the copy that records it wins over a stale copy whose sibling
// card-root folder happens to exist.
func TestOldBitsPortScriptFollowsARecordedGamesFolder(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	card := portMasterSDRoot

	stale := filepath.Join(card, "Ports")
	active := filepath.Join(card, "Roms", "Ports")
	for _, dir := range []string{stale, active} {
		writeOldBitsInstallFile(t, filepath.Join(dir, oldBitsHubScriptName), "#!/bin/bash\n", 0o755)
		writeOldBitsInstallFile(t, filepath.Join(dir, "oldbits-hub", "lbhub"), "\x7fELF", 0o755)
	}
	games := filepath.Join(card, "oldbits")
	if err := os.MkdirAll(filepath.Join(games, "gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeOldBitsInstallFile(t, filepath.Join(active, "oldbits-hub", "data", "games_root.txt"), games+"\n", 0o644)
	if got := oldBitsPortScript(); !sameOldBitsPath(got, filepath.Join(active, oldBitsHubScriptName)) {
		t.Fatalf("oldBitsPortScript = %q, want the Hub that records %q", got, games)
	}
}

// A Hub whose program folder is there but whose bundled SDL library is
// missing fails preflight; opening it again must reinstall it, not return the
// broken copy with the same "reinstall it" message.
func TestOldBitsEnsureInstalledRepairsAMissingSDL(t *testing.T) {
	oldRoot := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = oldRoot }()
	card := portMasterSDRoot

	ports := filepath.Join(card, "Roms", "Ports")
	script := filepath.Join(ports, oldBitsHubScriptName)
	writeOldBitsInstallFile(t, script, "#!/bin/bash\n", 0o755)
	writeOldBitsInstallFile(t, filepath.Join(ports, "oldbits-hub", "lbhub"), "\x7fELF", 0o755)
	if oldBitsPreflight(script) == nil {
		t.Skip("system SDL2 makes the broken Hub pass preflight on this host")
	}

	archive := filepath.Join(t.TempDir(), "hub.tar.gz")
	writeOldBitsTar(t, archive, "#!/bin/bash\n", true)
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(raw)
	}))
	defer srv.Close()
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{oldBitsCustomKey: srv.URL + "/hub.tar.gz"}

	got, err := oldBitsEnsureInstalled(cfg)
	if err != nil {
		t.Fatalf("oldBitsEnsureInstalled: %v", err)
	}
	if !sameOldBitsPath(got, script) {
		t.Fatalf("oldBitsEnsureInstalled = %q, want the repaired launcher %q", got, script)
	}
	if err := oldBitsPreflight(got); err != nil {
		t.Fatalf("repaired Hub still fails preflight: %v", err)
	}
}

// On a TrimUI a fresh install goes under Roms, where the firmware's Ports menu
// reads launchers (the route the Hub is known to start on), even when a
// top-level Ports exists.
func TestOldBitsInstallRootOnTrimUI(t *testing.T) {
	card := t.TempDir()
	for _, dir := range []string{"Ports", filepath.Join("Roms", "PORTS")} {
		if err := os.MkdirAll(filepath.Join(card, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := oldBitsInstallRootIn(card, true); !sameOldBitsPath(got, filepath.Join(card, "Roms", "PORTS")) {
		t.Fatalf("TrimUI install root = %q, want Roms/PORTS", got)
	}

	older := t.TempDir()
	if err := os.MkdirAll(filepath.Join(older, "Roms", "Ports"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsInstallRootIn(older, true); !sameOldBitsPath(got, filepath.Join(older, "Roms", "Ports")) {
		t.Fatalf("TrimUI install root = %q, want Roms/Ports", got)
	}

	empty := t.TempDir()
	if got := oldBitsInstallRootIn(empty, true); got != filepath.Join(empty, "Roms", "PORTS") {
		t.Fatalf("TrimUI install root = %q, want a new Roms/PORTS", got)
	}
}

// Elsewhere the first ports folder that exists is kept, as before.
func TestOldBitsInstallRootKeepsTheFirstExistingFolderElsewhere(t *testing.T) {
	card := t.TempDir()
	ports := filepath.Join(card, "Ports")
	for _, dir := range []string{"Ports", filepath.Join("Roms", "PORTS")} {
		if err := os.MkdirAll(filepath.Join(card, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := oldBitsInstallRootIn(card, false); got != ports {
		t.Fatalf("install root = %q, want %q", got, ports)
	}
}

func TestOldBitsConsoleStartsAsAPort(t *testing.T) {
	if got := resolveGameLauncher(oldBitsLibrarySystem); got != portsLibraryLauncher {
		t.Fatalf("resolveGameLauncher(%q) = %q, want the port launcher %q", oldBitsLibrarySystem, got, portsLibraryLauncher)
	}
}

// data/ports.env wins over the Custom setting, as it does over the other
// launch variables, so a device test can point at another mirror.
func TestOldBitsConfiguredURLEnvWins(t *testing.T) {
	prev := platform
	dir := t.TempDir()
	platform = portTestPlatform{dir: dir}
	t.Cleanup(func() { platform = prev })
	if err := os.WriteFile(filepath.Join(dir, portEnvFileName), []byte(oldBitsEnvKey+"=https://env.example/hub.tar.gz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{oldBitsCustomKey: "https://custom.example/hub.tar.gz"}
	if got := oldBitsConfiguredURL(cfg); got != "https://env.example/hub.tar.gz" {
		t.Fatalf("oldBitsConfiguredURL = %q, want the ports.env mirror", got)
	}
}

// OldBits Hub carries its own program and SDL library and never sources
// PortMaster's control.txt, so it must not require PortMaster's files before
// it starts (a card without PortMaster could not open it offline).
func TestOldBitsHubNeedsNoPortMasterFiles(t *testing.T) {
	for _, p := range []string{"/mnt/SDCARD/Roms/Ports/OldBits Hub.sh", "/mnt/SDCARD/Ports/OldBits Hub.SH"} {
		if portLaunchNeedsPortMaster("OldBits Hub", p) {
			t.Fatalf("%s was made to need PortMaster's files", p)
		}
	}
	if !portLaunchNeedsPortMaster("Sonic Robo Blast 2", "/mnt/SDCARD/Ports/Sonic.sh") {
		t.Fatal("an ordinary port no longer needs PortMaster's files")
	}
}

// Offline, the install row's failure names the Wi-Fi switch, and the failure
// card and its report carry that cause (JH-2RTNEY: the firmware's Wi-Fi was
// off; the card offered the generic emulator fix, the report said nothing was
// wrong and called oldbits:install a missing file). Every other install
// failure gets OldBits install advice too.
func TestOldBitsOfflineInstallNamesWifiAndReportsIt(t *testing.T) {
	oldRoot := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = oldRoot }()

	netMon.mu.Lock()
	wasChecked, wasOnline, wasStale, wasWake := netMon.checked, netMon.online, netMon.stale, netMon.wake
	netMon.checked, netMon.online, netMon.stale, netMon.wake = true, false, false, netWakeWindow{}
	netMon.mu.Unlock()
	defer func() {
		netMon.mu.Lock()
		netMon.checked, netMon.online, netMon.stale, netMon.wake = wasChecked, wasOnline, wasStale, wasWake
		netMon.mu.Unlock()
	}()
	oldRadio := wifiRadioState
	defer func() { wifiRadioState = oldRadio }()
	oldSys := trimuiSystemJSONPath
	defer func() { trimuiSystemJSONPath = oldSys }()
	oldOnByUser := wifiKeeperRadioOnByUser.Load()
	defer wifiKeeperRadioOnByUser.Store(oldOnByUser)

	// The JH-2RTNEY state: the firmware's own Wi-Fi switch is off
	// (system.json "wifi": 0) and the radio itself is on.
	sysPath := filepath.Join(t.TempDir(), "system.json")
	if err := os.WriteFile(sysPath, []byte(`{"wifi":0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	trimuiSystemJSONPath = sysPath
	wifiKeeperRadioOnByUser.Store(false)
	wifiRadioState = func() (bool, bool) { return true, true }

	_, err := oldBitsEnsureInstalled(nil)
	if err == nil {
		t.Fatal("offline install returned no error")
	}
	var offline *oldBitsOfflineError
	if !errors.As(err, &offline) || !offline.wifiOff {
		t.Fatalf("error = %v, want the offline error with Wi-Fi off", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "OldBits Hub is not installed") || !strings.Contains(msg, "Wi-Fi is off") {
		t.Fatalf("error text = %q", msg)
	}
	issues := launchFailureIssues(err)
	if len(issues) != 1 || issues[0].Level != int(gameDiagSure) || !strings.Contains(issues[0].Title, "Wi-Fi is off") ||
		!strings.Contains(issues[0].Detail, "Wi-Fi page") || len(issues[0].Files) != 0 {
		t.Fatalf("report issues = %+v", issues)
	}
	if fix := launchFailureSuggestion(err); !strings.Contains(fix, "Turn Wi-Fi on in JukaHub") || !strings.Contains(fix, "open OldBits Hub again") {
		t.Fatalf("suggested fix = %q", fix)
	}
	// The whole report carries the finding and does not call the install row
	// a missing file or answer "nothing was wrong".
	rec := &launchRecord{Kind: "Library game", Title: "OldBits Hub (install)", System: "OldBits", ROM: oldBitsInstallEntryPath, Reason: err.Error()}
	report := launchReportCompose(rec, "", issues, true)
	if strings.Contains(report, "Nothing JukaHub can check") || strings.Contains(report, "MISSING") ||
		!strings.Contains(report, "OldBits Hub is not installed and Wi-Fi is off") {
		t.Fatalf("composed report lacks the finding or calls oldbits:install missing:\n%s", report)
	}

	// The radio itself off is also Wi-Fi off.
	wifiRadioState = func() (bool, bool) { return false, true }
	_, err = oldBitsEnsureInstalled(nil)
	offline = nil
	if err == nil || !errors.As(err, &offline) || !offline.wifiOff {
		t.Fatalf("radio-off error = %v, want the offline error with Wi-Fi off", err)
	}

	// Wi-Fi on in the firmware and the radio on, but still offline: the advice
	// asks for a connection instead of naming the Wi-Fi switch.
	if err := os.WriteFile(sysPath, []byte(`{"wifi":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	wifiRadioState = func() (bool, bool) { return true, true }
	_, err = oldBitsEnsureInstalled(nil)
	offline = nil
	if err == nil || !errors.As(err, &offline) || offline.wifiOff {
		t.Fatalf("online-radio offline error = %v, want the offline error with Wi-Fi on", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "connect to Wi-Fi") || strings.Contains(msg, "Wi-Fi is off") {
		t.Fatalf("online-radio offline message = %q", msg)
	}
	if fix := launchFailureSuggestion(err); !strings.HasPrefix(fix, "Connect to Wi-Fi in JukaHub") {
		t.Fatalf("online-radio suggested fix = %q", fix)
	}
	if got := launchFailureIssues(err); len(got) != 1 || !strings.Contains(got[0].Title, "device is offline") {
		t.Fatalf("online-radio report issues = %+v", got)
	}

	// Any other install failure gets OldBits advice and a finding too, not the
	// generic emulator fix.
	instErr := &oldBitsInstallError{err: errors.New("could not unpack OldBits Hub: bad archive")}
	if got := launchFailureIssues(instErr); len(got) != 1 || !strings.Contains(got[0].Title, "could not be installed") ||
		!strings.Contains(got[0].Detail, "bad archive") {
		t.Fatalf("install failure issues = %+v", got)
	}
	if fix := launchFailureSuggestion(instErr); !strings.Contains(fix, "online in JukaHub") {
		t.Fatalf("install failure suggested fix = %q", fix)
	}

	// The report names oldbits:install as the install row, not a missing file.
	var b strings.Builder
	line := func(key, value string) { b.WriteString(key + ": " + value + "\n") }
	section := func(title string) { b.WriteString("== " + title + " ==\n") }
	launchReportFiles(&b, &launchRecord{ROM: oldBitsInstallEntryPath}, line, section)
	out := b.String()
	if strings.Contains(out, "MISSING") || !strings.Contains(out, "not a file on the card") {
		t.Fatalf("OldBits install row reported as a missing file:\n%s", out)
	}
}
