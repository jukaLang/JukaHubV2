package main

// oldbits_games_test.go — the games OldBits Hub installs are found in its own
// folder and listed (and started) with their own names.

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeOldBitsELF writes a file that starts with the ELF magic, so it counts
// as the game's program.
func writeOldBitsELF(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("\x7fELF\x02\x01\x01"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestOldBitsGameTitleReadsTheFolderName(t *testing.T) {
	cases := map[string]string{
		"ninja_gaiden_black": "Ninja Gaiden Black",
		"Guitar-Hero":        "Guitar Hero",
		"silenthill2":        "Silenthill2",
		"GTA3":               "GTA3",
		"NinjaGaidenBlack":   "Ninja Gaiden Black",
		"HTTPRequest":        "HTTP Request",
	}
	for in, want := range cases {
		if got := oldBitsGameTitle(in); got != want {
			t.Fatalf("oldBitsGameTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOldBitsGameExeFindsTheProgram(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "black")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(dir, "black"))
	for _, junk := range []string{"readme.txt", "settings.json", "libSDL2-2.0.so.0"} {
		if err := os.WriteFile(filepath.Join(dir, junk), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "black") {
		t.Fatalf("oldBitsGameExe = %q, want the game's own binary", got)
	}
}

func TestOldBitsGameExePrefersTheFolderNamedProgram(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gh")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(dir, "helper"))
	writeOldBitsELF(t, filepath.Join(dir, "gh"))
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "gh") {
		t.Fatalf("oldBitsGameExe = %q, want the folder's own binary", got)
	}
}

// The Hub's manifest names the program, and it is not always the folder's
// name: the dubbed RE4 folder runs the shared re4 binary.
func TestOldBitsGameExeUsesTheManifestBinary(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "re4ptbr")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(`{"binary":"re4","id":"re4ptbr"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(dir, "helper"))
	writeOldBitsELF(t, filepath.Join(dir, "re4"))
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "re4") {
		t.Fatalf("oldBitsGameExe = %q, want the manifest's binary", got)
	}
}

func TestOldBitsGameExeFallsBackToAStartScript(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "celdamage")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "start.sh"), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "start.sh") {
		t.Fatalf("oldBitsGameExe = %q, want start.sh", got)
	}
}

func TestOldBitsSyncLaunchersWritesAndRemoves(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()

	ports := filepath.Join(portMasterSDRoot, "Ports")
	if err := os.MkdirAll(ports, 0o755); err != nil {
		t.Fatal(err)
	}
	games := filepath.Join(portMasterSDRoot, "oldbits")
	writeOldBitsELF(t, filepath.Join(games, "black", "black"))
	writeOldBitsELF(t, filepath.Join(games, "ty", "ty"))

	paths := oldBitsSyncLaunchers()
	if len(paths) != 2 {
		t.Fatalf("oldBitsSyncLaunchers = %v, want two launchers", paths)
	}
	for _, p := range paths {
		if filepath.Dir(p) != filepath.Join(ports, oldBitsLauncherFolder) {
			t.Fatalf("launcher %q is not in the OldBits subfolder", p)
		}
		if title, ok := oldBitsLauncherGame(p); !ok || title == "" {
			t.Fatalf("%q is not recognised as an OldBits game launcher", p)
		}
	}
	raw, err := os.ReadFile(filepath.Join(ports, oldBitsLauncherFolder, "OldBits - Black.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	if !strings.Contains(script, "cd '"+filepath.Join(games, "black")+"'") ||
		!strings.Contains(script, "export LB_GPU=gles") ||
		!strings.Contains(script, "export LB_RENDER_THREAD=1") ||
		!strings.Contains(script, "'"+filepath.Join(games, "black", "black")+"' ./disc \"$@\"") {
		t.Fatalf("launcher does not cd into the game and run its binary:\n%s", script)
	}

	// The game is uninstalled: its launcher goes with it.
	if err := os.RemoveAll(filepath.Join(games, "black")); err != nil {
		t.Fatal(err)
	}
	paths = oldBitsSyncLaunchers()
	if len(paths) != 1 || !strings.Contains(paths[0], "Ty") {
		t.Fatalf("after removing a game, launchers = %v", paths)
	}
	if _, err := os.Stat(filepath.Join(ports, oldBitsLauncherFolder, "OldBits - Black.sh")); !os.IsNotExist(err) {
		t.Fatalf("the removed game's launcher is still there: %v", err)
	}
}

// A library scan rewrites the older generated wrapper on the card. This is
// how a device with the reported two-request Futurama wrapper picks up the
// one-request behavior after a JukaHub update.
func TestOldBitsSyncLaunchersRefreshesDuplicateTicketWrapper(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	if err := os.MkdirAll(hub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(portMasterSDRoot, "oldbits", "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	vendor := filepath.Join(filepath.Dir(dir), "Futurama.sh")
	if err := os.WriteFile(vendor, []byte("#!/bin/bash\ncd \""+dir+"\" || exit 1\n"+
		"LB_RENDER_THREAD=1\ntimeout 5 \"$LBHUB\" --sx-run \"futurama\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(ports, oldBitsLauncherFolder, "OldBits - Futurama.sh")
	if err := os.MkdirAll(filepath.Dir(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := "#!/bin/bash\n" + oldBitsLauncherDirMark + dir + "\n" +
		"timeout 5 '" + filepath.Join(hub, "lbhub") + "' --sx-run 'futurama'\n"
	if err := os.WriteFile(wrapper, []byte(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	paths := oldBitsSyncLaunchers()
	if len(paths) != 1 || paths[0] != wrapper {
		t.Fatalf("sync returned %q, want refreshed Futurama wrapper", paths)
	}
	raw, err := os.ReadFile(wrapper)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) == legacy || strings.Contains(string(raw), " --sx-run ") {
		t.Fatalf("sync left the duplicate ticket request in the wrapper:\n%s", raw)
	}
}

// When the Hub wrote its own launcher, JukaHub runs that one: it is what sets
// the game's options, ticket and intro up.
func TestOldBitsLauncherUsesTheHubsOwnScript(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "black")
	writeOldBitsELF(t, filepath.Join(dir, "black"))
	hub := filepath.Join(root, "Black.sh")
	if err := os.WriteFile(hub, []byte("#!/bin/bash\ncd \""+dir+"\" || exit 1\nLB_RENDER_THREAD=1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := oldBitsLauncherScript(oldBitsInstalledGame{Title: "Black", Dir: dir, Exe: filepath.Join(dir, "black")})
	// The line OldBits Hub's own menu runs a launcher with (OldBits Hub.sh:142):
	// LB_NO_INTRO=1, the Hub's switch that skips the intro video; LBHUB_WRAP=1,
	// its wrapper's mark; and the game's priority, nice -n -19 where the shell
	// may raise it.
	if !strings.Contains(script, "LB_NO_INTRO=1 LBHUB_WRAP=1 $NICE bash '"+hub+"' \"$@\"") ||
		!strings.Contains(script, "nice -n -19 true 2>/dev/null && NICE=\"nice -n -19\"") ||
		!strings.Contains(script, "tail -n 40 '"+filepath.Join(dir, "log.txt")+"'") {
		t.Fatalf("launcher does not hand off to the Hub's launcher the way the Hub's menu does:\n%s", script)
	}
	// The script ends no server and starts none: JukaHub does both around the
	// launch, and the old exit trap started SSH by bare name after every game.
	if strings.Contains(script, "pkill") || strings.Contains(script, "trap ") || strings.Contains(script, "dropbear") {
		t.Fatalf("the launcher still stops or starts SSH itself:\n%s", script)
	}
	// It is recognised as one to start the firmware's own way by the file's
	// own markers, which is what keeps JukaHub's bash out of the launch, in a
	// folder that is not OldBits' ports folder.
	written := filepath.Join(t.TempDir(), "OldBits - Black.sh")
	if err := os.WriteFile(written, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if ok, why := portNoWrapLaunch(written); !ok || why == "" {
		t.Fatalf("the launcher JukaHub writes is no longer started the firmware's own way: %v %q", ok, why)
	}
}

// An older Hub launcher that does not prepare its own ticket still needs
// JukaHub to ask for one, with the Hub's three folders.
func TestOldBitsLauncherAsksTheHubForATicket(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	if err := os.MkdirAll(hub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(portMasterSDRoot, "oldbits")
	dir := filepath.Join(root, "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	// The Hub's own launcher: it cds into the game's folder, and
	// LB_RENDER_THREAD=1 is what the Hub writes in one too.
	launcher := filepath.Join(root, "Futurama.sh")
	if err := os.WriteFile(launcher,
		[]byte("#!/bin/bash\ncd \""+dir+"\" || exit 1\nLB_RENDER_THREAD=1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := oldBitsLauncherScript(oldBitsInstalledGame{Title: "Futurama", Dir: dir, Exe: filepath.Join(dir, "futurama")})
	// The whole step, exactly: the Hub's folders, the ticket, a failure
	// said so and the launch going on, and what appeared in its data
	// folder either way.
	prep := "export LBHUB_ROOT='" + root + "'\n" +
		"export LBHUB_MENU='" + ports + "'\n" +
		"export LB_HUBD='" + filepath.Join(hub, "data") + "'\n" +
		"if ! timeout 5 '" + filepath.Join(hub, "lbhub") + "' --sx-run 'futurama'; then\n" +
		"  echo \"JukaHub: OldBits launch prep failed; open OldBits Hub once and try again\" >&2\n" +
		"else\n" +
		"  echo \"JukaHub: OldBits launch prep done: $(ls -t '" + filepath.Join(hub, "data") +
		"' 2>/dev/null | head -n 3 | tr '\\n' ' ')\" >&2\n" +
		"fi"
	before := strings.Index(script, prep)
	launch := strings.Index(script, "LBHUB_WRAP=1 $NICE bash '"+launcher+"'")
	if before < 0 || launch < 0 || before > launch {
		t.Fatalf("the Hub's own launcher is not preceded by the Hub's launch ticket with its folders:\n%s", script)
	}
	// The script names, on stderr, the shell it ran under, its wrapper mark
	// and the folders it hands the Hub's launcher: the port log keeps that
	// line as the script's own output, which is what JH-59P4SK's #5532 leaves
	// open. Run it the way the launch does.
	path, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh to run the generated launcher with")
	}
	file := filepath.Join(t.TempDir(), "OldBits - Futurama.sh")
	if err := os.WriteFile(file, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command(path, file).CombinedOutput()
	for _, want := range []string{
		"JukaHub: OldBits launcher under ",
		"LBHUB_WRAP=1, folders " + root + " ",
		"launcher '" + filepath.Join(root, "Futurama.sh") + "'",
	} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("the launch did not name %q:\n%s", want, out)
		}
	}
}

// Current Hub launchers, including the Futurama.sh installed on the reported
// device, call --sx-run themselves. JukaHub must not ask again before them.
// Count actual calls as well as checking the generated script: a duplicate
// ticket request can make the game refuse the launch.
func TestOldBitsLauncherTicketRequestedOnce(t *testing.T) {
	shell, shErr := exec.LookPath("sh")
	_, bashErr := exec.LookPath("bash")
	_, timeoutErr := exec.LookPath("timeout")
	if shErr != nil || bashErr != nil || timeoutErr != nil {
		t.Skip("sh, bash and timeout are needed to run the generated launcher")
	}
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	root := filepath.Join(portMasterSDRoot, "oldbits")
	dir := filepath.Join(root, "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	if err := os.MkdirAll(hub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	count := filepath.Join(portMasterSDRoot, "ticket-count.txt")
	hubProgram := filepath.Join(hub, "lbhub")
	if err := os.WriteFile(hubProgram, []byte("#!/bin/sh\nprintf 'ticket\\n' >> "+oldBitsShellQuote(count)+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(root, "Futurama.sh")
	for _, tc := range []struct {
		name       string
		vendorPrep bool
	}{
		{"current vendor launcher", true},
		{"legacy vendor launcher", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(count)
			body := "#!/bin/bash\ncd \"" + dir + "\" || exit 1\nLB_RENDER_THREAD=1\n"
			if tc.vendorPrep {
				body += "timeout 5 " + oldBitsShellQuote(hubProgram) + " --sx-run 'futurama'\n"
			} else {
				body += "# --sx-run was not available in this launcher\n" +
					"echo 'old lbhub --sx-run was not used' >/dev/null\n"
			}
			if err := os.WriteFile(launcher, []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
			script := oldBitsLauncherScript(oldBitsInstalledGame{Title: "Futurama", Dir: dir, Exe: filepath.Join(dir, "futurama")})
			wantWrapperCalls := 1
			if tc.vendorPrep {
				wantWrapperCalls = 0
			}
			if got := strings.Count(script, " --sx-run 'futurama'"); got != wantWrapperCalls {
				t.Fatalf("JukaHub wrapper has %d ticket requests, want %d:\n%s", got, wantWrapperCalls, script)
			}
			path := filepath.Join(portMasterSDRoot, "OldBits - Futurama.sh")
			if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(shell, path).CombinedOutput(); err != nil {
				t.Fatalf("launch script failed: %v\n%s", err, out)
			}
			raw, err := os.ReadFile(count)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(raw), "ticket\n"); got != 1 {
				t.Fatalf("launch requested %d tickets, want one:\n%s", got, raw)
			}
		})
	}
}

// A first launch may ask the Hub's generator to write the per-game launcher.
// Ticket ownership is decided after that file exists, including when the
// generator writes an older launcher without --sx-run.
func TestOldBitsGeneratedLauncherTicketRequestedOnce(t *testing.T) {
	shell, shErr := exec.LookPath("sh")
	_, bashErr := exec.LookPath("bash")
	_, timeoutErr := exec.LookPath("timeout")
	if shErr != nil || bashErr != nil || timeoutErr != nil {
		t.Skip("sh, bash and timeout are needed to run the generated launcher")
	}
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	root := filepath.Join(portMasterSDRoot, "oldbits")
	dir := filepath.Join(root, "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	if err := os.MkdirAll(filepath.Join(hub, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	count := filepath.Join(portMasterSDRoot, "ticket-count.txt")
	hubProgram := filepath.Join(hub, "lbhub")
	if err := os.WriteFile(hubProgram, []byte("#!/bin/sh\nprintf 'ticket\\n' >> "+oldBitsShellQuote(count)+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(root, "Futurama.sh")
	generator := filepath.Join(hub, "assets", "r36_launcher.bash")
	for _, tc := range []struct {
		name       string
		vendorPrep bool
	}{
		{"current generated launcher", true},
		{"legacy generated launcher", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(launcher)
			_ = os.Remove(count)
			vendorBody := "#!/bin/bash\ncd \"" + dir + "\" || exit 1\nLB_RENDER_THREAD=1\n"
			if tc.vendorPrep {
				vendorBody += "timeout 5 " + oldBitsShellQuote(hubProgram) + " --sx-run 'futurama'\n"
			} else {
				vendorBody += "# A comment about lbhub --sx-run is not a request\n" +
					"echo 'old lbhub --sx-run was not used' >/dev/null\n"
			}
			genBody := "#!/bin/bash\ncat > " + oldBitsShellQuote(launcher) + " <<'OLD_BITS_TEST_LAUNCHER'\n" +
				vendorBody + "OLD_BITS_TEST_LAUNCHER\n"
			if err := os.WriteFile(generator, []byte(genBody), 0o755); err != nil {
				t.Fatal(err)
			}
			script := oldBitsLauncherScript(oldBitsInstalledGame{Title: "Futurama", Dir: dir, Exe: filepath.Join(dir, "futurama")})
			path := filepath.Join(portMasterSDRoot, "OldBits - Futurama.sh")
			if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(shell, path).CombinedOutput(); err != nil {
				t.Fatalf("launch script failed: %v\n%s", err, out)
			}
			raw, err := os.ReadFile(count)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(raw), "ticket\n"); got != 1 {
				t.Fatalf("generated launch requested %d tickets, want one:\n%s", got, raw)
			}
		})
	}
}

// A card without OldBits Hub has no launch ticket to ask for: none of the
// Hub's folders are exported, and the fallback runs the game's binary as
// before.
func TestOldBitsLauncherWithoutTheHubSkipsThePrep(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	root := filepath.Join(portMasterSDRoot, "oldbits")
	dir := filepath.Join(root, "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	script := oldBitsLauncherScript(oldBitsInstalledGame{Title: "Futurama", Dir: dir, Exe: filepath.Join(dir, "futurama")})
	for _, unwanted := range []string{"LBHUB_ROOT", "--sx-run"} {
		if strings.Contains(script, unwanted) {
			t.Fatalf("a card without the Hub still asks it for a launch ticket (%q):\n%s", unwanted, script)
		}
	}
	if !strings.Contains(script, "'"+filepath.Join(dir, "futurama")+"' ./disc") {
		t.Fatalf("the game's own binary is not run beside JukaHub:\n%s", script)
	}
}

// Every script JukaHub writes is run by the firmware's own sh, so it must
// parse as one: a quoting mistake here is a game that never starts.
func TestOldBitsLauncherScriptIsShellSyntax(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh to check the launcher's syntax with")
	}
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	root := filepath.Join(portMasterSDRoot, "oldbits")
	dir := filepath.Join(root, "futurama")
	for _, d := range []string{hub, filepath.Join(hub, "assets"), dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	game := oldBitsInstalledGame{Title: "Futurama", Dir: dir, Exe: filepath.Join(dir, "futurama")}
	launcher := filepath.Join(root, "Futurama.sh")
	gen := filepath.Join(hub, "assets", "r36_launcher.bash")
	cases := []struct {
		name    string
		file    string
		content string
		want    string // the line that proves this branch was the one written
	}{
		{"the fallback", "", "", "'" + game.Exe + "' ./disc"},
		// The Hub's launcher is only the one it owns with a cd into the
		// game's folder and LB_RENDER_THREAD=1 (oldBitsHubGameLauncher).
		{"the Hub's launcher", launcher,
			"#!/bin/bash\ncd \"" + dir + "\" || exit 1\nLB_RENDER_THREAD=1\n",
			"LBHUB_WRAP=1 $NICE bash '" + launcher + "'"},
		{"the Hub's generator", gen, "#!/bin/bash\n", "LB_NO_INTRO=1 bash '" + gen + "'"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_ = os.Remove(launcher)
			_ = os.Remove(gen)
			if c.file != "" {
				if err := os.WriteFile(c.file, []byte(c.content), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			script := oldBitsLauncherScript(game)
			if !strings.Contains(script, c.want) {
				t.Fatalf("the %s branch is not the one written (%q):\n%s", c.name, c.want, script)
			}
			cmd := exec.Command(shell, "-n")
			cmd.Stdin = strings.NewReader(script)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("the %s launcher does not parse in sh (%v):\n%s\n%s", c.name, err, out, script)
			}
		})
	}
}

// The Hub copies its intro videos and the lbintro player into "<games>/intro"
// beside the games. The player has a game program's ELF shape, so the scan
// listed it as a game called "Intro", and starting it only played a video.
func TestOldBitsIntroHelperIsNotAGame(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	if err := os.MkdirAll(ports, 0o755); err != nil {
		t.Fatal(err)
	}
	games := filepath.Join(portMasterSDRoot, "oldbits")
	writeOldBitsELF(t, filepath.Join(games, "intro", "lbintro"))
	if err := os.WriteFile(filepath.Join(games, "intro", "xbox_intro.mpg"), []byte("mpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(games, "futurama", "futurama"))
	found := oldBitsScanInstalled()
	if len(found) != 1 || found[0].Title != "Futurama" {
		t.Fatalf("scanned games = %+v, want only Futurama", found)
	}
	for _, p := range oldBitsSyncLaunchers() {
		if strings.EqualFold(filepath.Base(p), oldBitsLauncherPrefix+"Intro.sh") {
			t.Fatalf("the intro player got a launcher: %q", p)
		}
	}
}

// A game's folder is the catalogue's short id ("gh"), so Games names it
// from the installed Hub's catalogue ("Guitar Hero"), not from the folder or
// one of the launcher's .sh files.
func TestOldBitsCatalogNamesGames(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	defer func() {
		oldBitsCatalogCache.mu.Lock()
		oldBitsCatalogCache.path, oldBitsCatalogCache.names = "", nil
		oldBitsCatalogCache.mu.Unlock()
	}()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	if err := os.MkdirAll(filepath.Join(hub, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	catalog := `{"games":[{"id":"gh1","title":"Guitar Hero","install":{"dir":"gh","binary":"gh","launcher_name":"Guitar Hero"}},` +
		`{"id":"futurama","title":"Futurama","install":{"dir":"futurama","binary":"futurama","launcher_name":"Futurama"}}]}`
	if err := os.WriteFile(filepath.Join(hub, "assets", "catalog_snapshot.json"), []byte(catalog), 0o644); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(portMasterSDRoot, "oldbits", "gh", "gh"))
	found := oldBitsScanInstalled()
	if len(found) != 1 || found[0].Title != "Guitar Hero" {
		t.Fatalf("scanned games = %+v, want Guitar Hero from the catalogue", found)
	}
}

// A game without the Hub's per-game launcher still needs the Hub's launch
// prep: the fallback asks the installed lbhub to prepare it before starting
// the binary with ./disc.
func TestOldBitsFallbackPreparesTheLaunch(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	if err := os.MkdirAll(hub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(portMasterSDRoot, "oldbits", "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	script := oldBitsLauncherScript(oldBitsInstalledGame{Title: "Futurama", Dir: dir, Exe: filepath.Join(dir, "futurama")})
	log := filepath.Join(dir, "log.txt")
	for _, want := range []string{
		"export LBHUB_ROOT='" + filepath.Dir(dir) + "'",
		"export LBHUB_MENU='" + ports + "'",
		"export LB_HUBD='" + filepath.Join(hub, "data") + "'",
		"if ! timeout 5 '" + filepath.Join(hub, "lbhub") + "' --sx-run 'futurama'; then",
		"OldBits launch prep failed",
		"exit 1",
		"export LB_STALL_DUMP=1",
		"export LB_NO_INTRO=1",
		"'" + filepath.Join(dir, "futurama") + "' ./disc \"$@\" >> '" + log + "' 2>&1",
		"tail -n 40 '" + log + "'",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("fallback launcher is missing %q:\n%s", want, script)
		}
	}
	// The prep comes before the game's own file, so a player's line there
	// still wins over what JukaHub exports.
	if strings.Index(script, "export LBHUB_ROOT=") > strings.Index(script, "if [ -f oldbits.env ]") {
		t.Fatalf("the launch prep is asked for after the game's own env file:\n%s", script)
	}
}

// The Hub ships the generator for the per-game launcher its menu writes, and a
// game JukaHub installed never went through that menu. JukaHub asks the Hub's
// generator for the same file instead of keeping its own copy of the long
// launcher, so the ticket, intro, governors and log.txt are the Hub's.
func TestOldBitsFallbackAsksTheHubForItsLauncher(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	gen := filepath.Join(hub, "assets", "r36_launcher.bash")
	if err := os.MkdirAll(filepath.Dir(gen), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gen, []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(portMasterSDRoot, "oldbits")
	dir := filepath.Join(root, "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	script := oldBitsLauncherScript(oldBitsInstalledGame{Title: "Futurama", Dir: dir, Exe: filepath.Join(dir, "futurama")})
	generated := filepath.Join(root, "Futurama.sh")
	for _, want := range []string{
		// The generator is the Hub's own script: it gets the intro switch too,
		// and runs only while its launcher is not there yet.
		"if [ ! -f '" + generated + "' ]; then\n  LB_ROOT='" + root + "' LB_NO_INTRO=1 bash '" + gen + "' 'futurama' 'Futurama'",
		"if [ -f '" + generated + "' ]; then",
		// The generated launcher's own ticket call wins; an older generated
		// launcher gets JukaHub's one fallback request instead.
		"export LBHUB_ROOT='" + root + "'\nexport LBHUB_MENU='" + ports + "'\nexport LB_HUBD='" +
			filepath.Join(hub, "data") + "'",
		"END { exit !found }' '" + generated + "'; then\n" +
			"    if ! timeout 5 '" + filepath.Join(hub, "lbhub") + "' --sx-run 'futurama'; then",
		// The Hub's own launcher is run the way the Hub's menu runs it: the
		// three folders it exports, LB_NO_INTRO so it skips the intro video,
		// LBHUB_WRAP=1 and the game's priority (OldBits Hub.sh:142).
		"LBHUB_ROOT='" + root + "' LBHUB_MENU='" + ports + "' LB_HUBD='" + filepath.Join(hub, "data") +
			"' LB_NO_INTRO=1 LBHUB_WRAP=1 $NICE bash '" + generated + "' \"$@\"",
		// A generator that wrote nothing falls through to the plain launch.
		"'" + filepath.Join(dir, "futurama") + "' ./disc \"$@\"",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("launcher does not use the Hub's generator (%q):\n%s", want, script)
		}
	}
	if strings.Index(script, "r36_launcher.bash") > strings.Index(script, "'"+filepath.Join(dir, "futurama")+"' ./disc") {
		t.Fatalf("the generator is not tried before the plain launch:\n%s", script)
	}
	// The generator must run first so the wrapper can see whether the
	// launcher it wrote prepares its own ticket.
	if strings.Index(script, "--sx-run '"+filepath.Base(dir)+"'") < strings.Index(script, "r36_launcher.bash") {
		t.Fatalf("the ticket was requested before the generated launcher could be checked:\n%s", script)
	}
}

func TestOldBitsGameMissingDataNamesAnUnfinishedDownload(t *testing.T) {
	write := func(t *testing.T, manifest string) string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), "futurama")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	withDisc := `{"id":"futurama","with_disc":true,"disc_file":"disc.obd","disc_size":20}`
	dir := write(t, withDisc)
	if got := oldBitsGameMissingData(dir); !strings.Contains(got, "disc.obd is missing") {
		t.Fatalf("missing disc = %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "disc.obd"), []byte("short"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsGameMissingData(dir); !strings.Contains(got, "disc.obd is incomplete") {
		t.Fatalf("partial disc = %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "disc.obd"), []byte("01234567890123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsGameMissingData(dir); got != "" {
		t.Fatalf("complete disc = %q", got)
	}
	if got := oldBitsGameMissingData(write(t, `{"id":"black"}`)); got != "" {
		t.Fatalf("a game without a disc = %q", got)
	}
}

func TestOldBitsGameLaunchProblemNamesTheMissingDisc(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "oldbits", "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(`{"id":"futurama","with_disc":true,"disc_file":"disc.obd","disc_size":20}`), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "Ports", "OldBits", "OldBits - Futurama.sh")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"+oldBitsLauncherDirMark+dir+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	problem := oldBitsGameLaunchProblem(script)
	if !strings.Contains(problem, "Futurama cannot start") || !strings.Contains(problem, "disc.obd is missing") {
		t.Fatalf("launch problem = %q", problem)
	}
	if err := os.WriteFile(filepath.Join(dir, "disc.obd"), []byte("01234567890123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsGameLaunchProblem(script); got != "" {
		t.Fatalf("complete game still refused: %q", got)
	}
}

// The game packs carry no picture; the installed Hub has the cover under the
// game's catalogue id.
func TestOldBitsCoverComesFromTheInstalledHub(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	if err := os.MkdirAll(filepath.Join(hub, "assets", "covers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cover := filepath.Join(hub, "assets", "covers", "futurama.png")
	if err := os.WriteFile(cover, []byte("\x89PNG\r\n\x1a\n0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(portMasterSDRoot, "oldbits", "futurama")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(`{"id":"futurama"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsCoverInDir(dir); got != cover {
		t.Fatalf("oldBitsCoverInDir = %q, want %q", got, cover)
	}
}

func TestOldBitsCoverURLUsesTheCatalogID(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ngb")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "oldbits.json"), []byte(`{"id":"ninjagaidenblack"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "https://oldbits.net/media/covers/ninjagaidenblack_lb.jpg"
	if got := oldBitsCoverURL(dir); got != want {
		t.Fatalf("oldBitsCoverURL = %q, want %q", got, want)
	}
}

func TestOldBitsFetchCoverWritesTheLibraryPicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 12, 16))
	img.Set(1, 1, color.RGBA{R: 200, G: 40, B: 10, A: 255})
	var poster bytes.Buffer
	if err := jpeg.Encode(&poster, img, nil); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/futurama_lb.jpg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(poster.Bytes())
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "art", "OldBits", "futurama.png")
	if err := oldBitsFetchCover(context.Background(), srv.URL+"/futurama_lb.jpg", dst); err != nil {
		t.Fatalf("oldBitsFetchCover: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil || !bytes.HasPrefix(raw, []byte("\x89PNG")) {
		t.Fatalf("cover was not saved as a PNG: %v", err)
	}
	if err := oldBitsFetchCover(context.Background(), srv.URL+"/missing_lb.jpg", dst); err == nil {
		t.Fatal("a 404 poster was accepted")
	}
}

// The Hub installs and removes games while it runs; its exit names what it
// changed, with one or two games by name.
func TestOldBitsGameDiffNote(t *testing.T) {
	cases := []struct {
		before, after []string
		want          string
	}{
		{nil, []string{"Black"}, "Black added to Games → OldBits"},
		{[]string{"Black"}, []string{"Black", "Ty"}, "Ty added to Games → OldBits"},
		{[]string{"Black", "Ty"}, []string{"Black"}, "Ty removed from Games → OldBits"},
		{nil, []string{"Black", "Ty"}, "Black and Ty added to Games → OldBits"},
		{nil, []string{"Black", "Ty", "Gh"}, "Black and 2 more added to Games → OldBits"},
		{[]string{"Black"}, []string{"Ty"}, "1 game added and 1 game removed in Games → OldBits"},
		{[]string{"Black"}, []string{"Black"}, ""},
		{nil, nil, ""},
	}
	for _, c := range cases {
		if got := oldBitsGameDiffNote(c.before, c.after); got != c.want {
			t.Errorf("oldBitsGameDiffNote(%v, %v) = %q, want %q", c.before, c.after, got, c.want)
		}
	}
}

// A launch of the Hub ends with the games it installed already listed: the
// launchers are written again and the new game is named.
func TestOldBitsHubExitListsTheGamesJustInstalled(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	defer func() {
		oldBitsHubSession.mu.Lock()
		oldBitsHubSession.titles, oldBitsHubSession.at = nil, time.Time{}
		oldBitsHubSession.mu.Unlock()
	}()

	ports := filepath.Join(portMasterSDRoot, "Ports")
	if err := os.MkdirAll(ports, 0o755); err != nil {
		t.Fatal(err)
	}
	games := filepath.Join(portMasterSDRoot, "oldbits")
	writeOldBitsELF(t, filepath.Join(games, "black", "black"))
	hub := filepath.Join(ports, oldBitsHubScriptName)

	oldBitsNoteHubLaunch(hub)
	writeOldBitsELF(t, filepath.Join(games, "ty", "ty"))
	if got := oldBitsHubExit(hub); got != "Ty added to Games → OldBits" {
		t.Fatalf("hub exit note = %q", got)
	}
	if _, err := os.Stat(filepath.Join(ports, oldBitsLauncherFolder, "OldBits - Ty.sh")); err != nil {
		t.Fatalf("the new game got no launcher: %v", err)
	}
	if got := oldBitsHubExit(hub); got != "" {
		t.Fatalf("a second exit still reported %q", got)
	}
	if got := oldBitsHubExit(filepath.Join(ports, "Some Port.sh")); got != "" {
		t.Fatalf("a port's exit was read as the Hub's: %q", got)
	}
}

// AtomicWrite used to leave a .bak of every launcher it rewrote in the Ports
// folder, and a game that was removed took only its .sh with it, so the
// folder listed backups of games that no longer exist (JH-W242BR). The
// launchers are generated text, so no backup belongs beside them.
func TestOldBitsSyncLaunchersKeepsNoBackups(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()

	ports := filepath.Join(portMasterSDRoot, "Ports")
	dir := filepath.Join(ports, oldBitsLauncherFolder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	games := filepath.Join(portMasterSDRoot, "oldbits")
	writeOldBitsELF(t, filepath.Join(games, "futurama", "futurama"))

	// A backup an earlier build left for a game that is gone, and a .bak that
	// is not JukaHub's launcher.
	stale := filepath.Join(dir, "OldBits - Desa.sh.bak")
	if err := os.WriteFile(stale, []byte("#!/bin/bash\n"+oldBitsLauncherDirMark+filepath.Join(games, "desa")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "notes.sh.bak")
	if err := os.WriteFile(other, []byte("a user file"), 0o644); err != nil {
		t.Fatal(err)
	}

	oldBitsSyncLaunchers()
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("the stale launcher backup is still there: %v", err)
	}
	if baks, _ := filepath.Glob(filepath.Join(dir, oldBitsLauncherPrefix+"*.bak")); len(baks) != 0 {
		t.Fatalf("launcher backups were left behind: %v", baks)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("a file JukaHub did not write was removed: %v", err)
	}
}

// The Hub's own intro video is not wanted on a launch JukaHub made: a game
// takes its launcher, which sets LB_NO_INTRO=1, and the Hub itself (opened to
// install or remove games) gets it in the launch environment (JH-W242BR).
func TestOldBitsHubLaunchSkipsTheIntro(t *testing.T) {
	env := oldBitsHubLaunchEnv("/mnt/SDCARD/Ports/OldBits Hub.sh")
	if env["LB_NO_INTRO"] != "1" {
		t.Fatalf("hub launch env = %v, want LB_NO_INTRO=1", env)
	}
	if env := oldBitsHubLaunchEnv("/mnt/SDCARD/Ports/OldBits/OldBits - Futurama.sh"); env != nil {
		t.Fatalf("a game launcher got the Hub's launch env: %v", env)
	}
	// mergeGameProfileEnv is how the plan carries it, and it must replace an
	// inherited value rather than add a second one.
	merged := mergeGameProfileEnv([]string{"HOME=/", "LB_NO_INTRO=0"}, env)
	found := 0
	for _, kv := range merged {
		if kv == "LB_NO_INTRO=1" {
			found++
		}
		if kv == "LB_NO_INTRO=0" {
			t.Fatalf("the inherited value survived: %v", merged)
		}
	}
	if found != 1 {
		t.Fatalf("merged env = %v, want one LB_NO_INTRO=1", merged)
	}
}

// For now every OldBits press opens OldBits Hub, the app: a game's launcher is
// swapped for the Hub's own script at launch, while the launcher JukaHub writes
// on the card still starts the game (the files are left as they are).
func TestOldBitsGamesLaunchTheHubForNow(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	if err := os.MkdirAll(ports, 0o755); err != nil {
		t.Fatal(err)
	}
	hubScript := filepath.Join(ports, oldBitsHubScriptName)
	if err := os.WriteFile(hubScript, []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(portMasterSDRoot, "oldbits", "futurama")
	writeOldBitsELF(t, filepath.Join(dir, "futurama"))
	paths := oldBitsSyncLaunchers()
	if len(paths) != 1 {
		t.Fatalf("oldBitsSyncLaunchers = %v, want one launcher", paths)
	}
	game := paths[0]
	if got, ok := oldBitsRedirectToHub(game); !ok || got != hubScript {
		t.Fatalf("oldBitsRedirectToHub(%q) = %q, %v; want the Hub's script", game, got, ok)
	}
	if got := oldBitsHubOrInstallPath(); got != hubScript {
		t.Fatalf("oldBitsHubOrInstallPath = %q, want the Hub's script", got)
	}
	// The Hub itself and an ordinary port start as they are.
	for _, other := range []string{hubScript, filepath.Join(ports, "Some Port.sh")} {
		if got, ok := oldBitsRedirectToHub(other); ok || got != other {
			t.Fatalf("oldBitsRedirectToHub(%q) redirected to %q", other, got)
		}
	}
	// The launcher on the card still starts the game; only the launch is
	// redirected.
	raw, err := os.ReadFile(game)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "'"+filepath.Join(dir, "futurama")+"' ./disc") {
		t.Fatalf("the game's own launcher was changed:\n%s", raw)
	}
	// A card without the Hub has no app to open: the library press goes to the
	// Hub's install row, which downloads it.
	if err := os.Remove(hubScript); err != nil {
		t.Fatal(err)
	}
	if got, ok := oldBitsRedirectToHub(game); ok || got != game {
		t.Fatalf("a card without the Hub redirected %q to %q", game, got)
	}
	if got := oldBitsHubOrInstallPath(); got != oldBitsInstallEntryPath {
		t.Fatalf("a card without the Hub opens %q, want the install row", got)
	}
}

func TestOldBitsLauncherGameReadsTheTitle(t *testing.T) {
	if title, ok := oldBitsLauncherGame("/x/Ports/OldBits/OldBits - Ninja Gaiden Black.sh"); !ok || title != "Ninja Gaiden Black" {
		t.Fatalf("oldBitsLauncherGame = %q, %v", title, ok)
	}
	if _, ok := oldBitsLauncherGame("/x/Ports/OldBits Hub.sh"); ok {
		t.Fatal("the hub launcher must not be read as a game")
	}
}
