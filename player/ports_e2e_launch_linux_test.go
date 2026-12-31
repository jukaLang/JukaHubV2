//go:build linux

package main

// ports_e2e_launch_linux_test.go — ports started the way JukaHub starts them,
// with the process really running.
//
// Every other ports test checks a decision (the plan, the environment, the log
// text). This file checks the launch itself: a PortMaster-shaped port folder is
// put on a card under a temporary root, and startPortScript — the function
// launchPortScript, the Ports panel and the port manager all end in — is called
// for it. The child is a real /bin/bash running the port's own script
// (screenChildStart → cmd.Start), writes down what it saw (its working
// directory, PATH, LD_LIBRARY_PATH, the PortMaster folder its own search finds,
// its game data and a shared object it loads from its libs folder), and the
// test reads that file plus JukaHub's own port log and log ring.
//
// The host is reported as a Linux desktop (portE2EPlatform), so the steps a
// handheld alone runs — the launch room, the memory reclaim, the small Go heap
// limit, the mount namespace — stay off, exactly as they do when this code runs
// on a PC; everything that starts the port is the handheld's own path.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// portE2EPlatform is the host these tests report: a Linux desktop whose data
// folder is the test's own. IsHandheld false keeps the device-only launch steps
// (prelaunch.go, portreclaim.go) out of a test machine.
type portE2EPlatform struct {
	trimuiLinuxPlatform
	dir string
}

func (p portE2EPlatform) DataDir() (string, error) { return p.dir, nil }
func (p portE2EPlatform) IsHandheld() bool         { return false }

// portE2ECard is a temporary card: the ports roots, a PortMaster folder with
// control.txt, PortMaster's Data/ports, and the data folder JukaHub writes to.
type portE2ECard struct {
	root string
	data string // P().DataDir()
	xdg  string // XDG_DATA_HOME, where portEnsureControl links PortMaster
	pm   string // the PortMaster folder holding control.txt
	// firmwareLibs stands in for the firmware's own library folder: a port's
	// folders must come before it on LD_LIBRARY_PATH.
	firmwareLibs string
}

// portE2ELibDir is the folder a port's own libraries are loaded from on this
// host: the same name the launch plan puts first (portLibDirs).
func portE2ELibDir(dir string) string {
	return filepath.Join(dir, portArchLibDirName(runtime.GOARCH))
}

func newPortE2ECard(t *testing.T) *portE2ECard {
	t.Helper()
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc builds the port's own shared object: " + err.Error())
	}
	if portArchLibDirName(runtime.GOARCH) == "" {
		t.Skip("no PortMaster library folder name for " + runtime.GOARCH)
	}
	root := t.TempDir()
	data := t.TempDir()
	xdg := t.TempDir()
	home := t.TempDir()

	prevPlatform, prevRoot := platform, portMasterSDRoot
	platform = portE2EPlatform{dir: data}
	portMasterSDRoot = root
	portMetaForget()
	t.Cleanup(func() {
		platform, portMasterSDRoot = prevPlatform, prevRoot
		portMetaForget()
	})
	// A port's control.txt is found through the script's own search; with no
	// /opt/system/Tools/PortMaster on the host, JukaHub links the card's
	// PortMaster into ${XDG_DATA_HOME:-$HOME/.local/share}. Both are the
	// test's own, never the developer's home.
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", xdg)
	firmwareLibs := filepath.Join(t.TempDir(), "firmware-libs")
	if err := os.MkdirAll(firmwareLibs, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LD_LIBRARY_PATH", firmwareLibs)

	c := &portE2ECard{
		root:         root,
		data:         data,
		xdg:          xdg,
		pm:           filepath.Join(root, "Apps", "PortMaster", "PortMaster"),
		firmwareLibs: firmwareLibs,
	}
	for _, d := range []string{
		filepath.Join(root, "Ports"),
		filepath.Join(root, "Data", "ports"),
		c.pm,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	control := "ESUDO=\"\"\nCFW_NAME=TrimUI\n"
	if err := os.WriteFile(filepath.Join(c.pm, "control.txt"), []byte(control), 0o644); err != nil {
		t.Fatal(err)
	}
	return c
}

// addPort writes a PortMaster port the way PortMaster installs one: the
// launcher in the ports root and its folder beside it, holding the manifest,
// gameinfo.xml, the game's data and the port's own libraries. tail ends the
// script (a clean exit, an error, a signal).
func (c *portE2ECard) addPort(t *testing.T, stem, tail string) (script, dir, obs string) {
	t.Helper()
	script = filepath.Join(c.root, "Ports", stem+".sh")
	dir = filepath.Join(c.root, "Ports", stem)
	obs = filepath.Join(dir, "observed.env")
	// The bundle's folder for the handheld is libs.aarch64; a test host loads
	// the folder named for its own architecture (libs.x86_64 on a PC), exactly
	// as the plan does. Both are made, so the port is the shape PortMaster
	// installs for the Smart Pro and the test host can load its object.
	libDirs := []string{filepath.Join(dir, "libs.aarch64"), portE2ELibDir(dir)}
	for _, d := range append(libDirs, filepath.Join(dir, "gamedata")) {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "port.json"), `{"name": "`+stem+`", "desc": "JukaHub launch test"}`)
	write(filepath.Join(dir, "gameinfo.xml"), "<gameList><game><path>./"+stem+".sh</path><name>"+stem+"</name></game></gameList>\n")
	write(filepath.Join(dir, "gamedata", "hello.txt"), "e2e-game-data\n")
	c.buildProbe(t, dir)
	if err := os.WriteFile(script, []byte(portE2EScript(stem, dir, obs, tail)), 0o755); err != nil {
		t.Fatal(err)
	}
	portMetaForget()
	return script, dir, obs
}

// buildProbe makes the port's own shared object and the program that loads it
// by name, so the loader has to use the port's libs folder on LD_LIBRARY_PATH.
func (c *portE2ECard) buildProbe(t *testing.T, dir string) {
	t.Helper()
	libSrc := filepath.Join(dir, "e2e_lib.c")
	checkSrc := filepath.Join(dir, "e2e_check.c")
	if err := os.WriteFile(libSrc, []byte("int jukahub_e2e_value(void) { return 4242; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(checkSrc, []byte(portE2EProbeSource), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		out, err := exec.Command("gcc", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("gcc %v: %v\n%s", args, err, out)
		}
	}
	src, err := os.ReadFile(libSrc)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"libs.aarch64"}
	if arch := portArchLibDirName(runtime.GOARCH); arch != "" && arch != "libs.aarch64" {
		names = append(names, arch)
	}
	for _, name := range names {
		libDir := filepath.Join(dir, name)
		if err := os.MkdirAll(libDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(libDir, "e2e_lib.c"), src, 0o644); err != nil {
			t.Fatal(err)
		}
		run("-shared", "-fPIC", "-O0", "-o", filepath.Join(libDir, "libe2e.so"), filepath.Join(libDir, "e2e_lib.c"))
	}
	run("-O0", "-o", filepath.Join(dir, "e2e_check"), checkSrc, "-ldl")
}

// portE2EProbeSource loads the port's library by soname and names the file the
// loader actually mapped, so a copy elsewhere could not be mistaken for it.
const portE2EProbeSource = `#include <dlfcn.h>
#include <stdio.h>
#include <string.h>

int main(int argc, char **argv) {
	const char *name = argc > 1 ? argv[1] : "libe2e.so";
	void *h = dlopen(name, RTLD_NOW);
	if (!h) { printf("load-failed:%s\n", dlerror()); return 1; }
	int (*fn)(void) = (int (*)(void))dlsym(h, "jukahub_e2e_value");
	if (!fn) { printf("no-symbol\n"); return 2; }
	char path[512] = "";
	FILE *maps = fopen("/proc/self/maps", "r");
	if (maps) {
		char line[1024];
		while (fgets(line, sizeof line, maps)) {
			char *p = strchr(line, '/');
			if (p && strstr(p, "libe2e.so")) {
				char *nl = strchr(p, '\n');
				if (nl) *nl = 0;
				snprintf(path, sizeof path, "%s", p);
				break;
			}
		}
		fclose(maps);
	}
	printf("loaded:%d %s\n", fn(), path);
	return 0;
}
`

// portE2EScript is a port script in PortMaster's shape: it finds PortMaster the
// way a port does, exports controlfolder, reads its game data, loads its own
// library, writes down what it saw, and then ends the way the test asks.
func portE2EScript(stem, dir, obs, tail string) string {
	q := shellQuote
	return "#!/bin/bash\n" +
		"# PORTMASTER: e2e-test.zip, " + stem + ".sh\n" +
		"GAMEDIR=" + q(dir) + "\n" +
		"CF=\"\"\n" +
		"for d in /opt/system/Tools/PortMaster /opt/tools/PortMaster \"${XDG_DATA_HOME:-$HOME/.local/share}/PortMaster\" /roms/ports/PortMaster; do\n" +
		"  if [ -f \"$d/control.txt\" ]; then CF=\"$d\"; break; fi\n" +
		"done\n" +
		"export controlfolder=\"$CF\"\n" +
		"LIB=\"$(\"$GAMEDIR/e2e_check\" libe2e.so 2>&1)\"\n" +
		"DATA=\"$(cat \"$GAMEDIR/gamedata/hello.txt\" 2>/dev/null)\"\n" +
		"{\n" +
		"  echo \"pwd=$PWD\"\n" +
		"  echo \"shell=$0\"\n" +
		"  echo \"shell_exe=$(readlink /proc/$$/exe 2>/dev/null)\"\n" +
		"  echo \"path=$PATH\"\n" +
		"  echo \"ld_library_path=${LD_LIBRARY_PATH:-}\"\n" +
		"  echo \"controlfolder=$controlfolder\"\n" +
		"  echo \"control_real=$(readlink -f \"$controlfolder\" 2>/dev/null)\"\n" +
		"  echo \"control_readable=$([ -r \"$controlfolder/control.txt\" ] && echo yes || echo no)\"\n" +
		"  echo \"gamedir=$GAMEDIR\"\n" +
		"  echo \"gamedata=$DATA\"\n" +
		"  echo \"lib=$LIB\"\n" +
		"  echo \"jukahub_env=$(env | grep '^JUKAHUB_' | tr '\\n' ' ' || true)\"\n" +
		"} > " + q(obs) + "\n" +
		"echo \"e2e port: cwd=$PWD lib=$LIB\"\n" +
		tail
}

func portE2ERead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// portE2EEnv reads the key=value lines the port wrote.
func portE2EEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(portE2ERead(t, path), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			out[k] = v
		}
	}
	return out
}

// portE2ELine is the value after prefix on the first log line that has it.
func portE2ELine(text, prefix string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	return ""
}

// portE2EWaitFinished waits until the port's own log says the launch ended and
// JukaHub's end line is in the log ring (a port's launch; PortMaster itself
// logs no library end line), then returns the ring's new lines and the log.
func portE2EWaitFinished(t *testing.T, logPath string, mark uint64, master bool, within time.Duration) ([]string, string) {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		logText, _ := os.ReadFile(logPath)
		if strings.Contains(string(logText), portLogEndPrefix) {
			if master {
				return appLog.LinesSince(mark, 0), string(logText)
			}
			if strings.Contains(strings.Join(appLog.LinesSince(mark, 0), "\n"), " ended after ") {
				return appLog.LinesSince(mark, 0), string(logText)
			}
		}
		if time.Now().After(deadline) {
			report := "none"
			gameDiagState.mu.Lock()
			if gameDiagState.pending != nil {
				report = gameDiagState.pending.Title + ": " + gameDiagState.pending.Summary
			}
			gameDiagState.mu.Unlock()
			t.Fatalf("the launch did not finish within %s\nport log (%s):\n%s\ndiagnosis: %s\nlog ring:\n%s",
				within, logPath, logText, report, strings.Join(appLog.LinesSince(mark, 0), "\n"))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// portE2EWaitPending waits for the diagnosis JukaHub posts when a port quits at
// once, and returns it.
func portE2EWaitPending(t *testing.T, name string, within time.Duration) *gameDiagReport {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		gameDiagState.mu.Lock()
		rep := gameDiagState.pending
		gameDiagState.mu.Unlock()
		if rep != nil && strings.Contains(rep.Title, name) {
			return rep
		}
		if time.Now().After(deadline) {
			if rep != nil {
				t.Fatalf("the diagnosis names %q, want %q", rep.Title, name)
			}
			t.Fatalf("no diagnosis was posted for %q", name)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func portE2EResetDiagnosis() {
	gameDiagState.mu.Lock()
	gameDiagState.pending = nil
	gameDiagState.mu.Unlock()
}

// portE2EPrivateEnv is the JukaHub variables a port must not see — its
// launcher markers and every JUKAHUB_ORIG_ record — from the space-separated
// names the port's script listed. The screenshot request files and the
// screenshot flash announce are the one handshake every screen child is given
// on purpose (screengroup_unix.go), so a running port can answer a screenshot
// request and flash the picture it saved.
func portE2EPrivateEnv(names string) []string {
	allowed := map[string]bool{
		"JUKAHUB_SCREENSHOT_REQUEST": true,
		"JUKAHUB_SCREENSHOT_LAST":    true,
		"JUKAHUB_SCREENSHOT_FLASH":   true,
	}
	var bad []string
	for _, kv := range strings.Fields(names) {
		if name, _, _ := strings.Cut(kv, "="); allowed[name] {
			continue
		}
		bad = append(bad, kv)
	}
	return bad
}

// portE2ERingLine is the ring line containing want.
func portE2ERingLine(lines []string, want string) string {
	for _, line := range lines {
		if strings.Contains(line, want) {
			return line
		}
	}
	return ""
}

func portE2ERealPath(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve %s: %v", path, err)
	}
	return real
}

// A PortMaster port really starts: its script runs under the bash JukaHub
// chose, in the port's own folder, with the port's libraries ahead on
// LD_LIBRARY_PATH, its library actually loaded from that folder, PortMaster's
// control.txt found, and its game data readable. JukaHub's port log and log
// ring agree the launch started and ended, and the quick exit is diagnosed.
func TestPortE2ELaunchRunsThePortScript(t *testing.T) {
	card := newPortE2ECard(t)
	const stem = "E2E Test Port"
	script, dir, obs := card.addPort(t, stem, "exit 0\n")
	name := portLibraryTitle(script)
	if name != stem {
		t.Fatalf("port title = %q, want the manifest's %q", name, stem)
	}
	logPath := portLogPath(name, script)
	if logPath == "" {
		t.Fatal("no port log path")
	}
	portE2EResetDiagnosis()
	mark := appLog.Mark()

	if err := startPortScript(name, script); err != nil {
		t.Fatalf("startPortScript(%q): %v", name, err)
	}
	ring, logText := portE2EWaitFinished(t, logPath, mark, false, 20*time.Second)

	// What the port's own script saw.
	seen := portE2EEnv(t, obs)
	if got, want := seen["pwd"], filepath.Dir(script); got != want {
		t.Errorf("the port's working directory = %q, want the ports folder %q", got, want)
	}
	if got, want := seen["gamedir"], dir; got != want {
		t.Errorf("GAMEDIR = %q, want %q", got, want)
	}
	if got := seen["path"]; got == "" || !strings.Contains(got, "/bin") {
		t.Errorf("PATH the port got = %q, want a usable PATH", got)
	}
	if bad := portE2EPrivateEnv(seen["jukahub_env"]); len(bad) > 0 {
		t.Errorf("JukaHub's own variables reached the port: %q", bad)
	}
	libDir := portE2ELibDir(dir)
	ld := strings.Split(seen["ld_library_path"], ":")
	if len(ld) < 2 || ld[0] != libDir || ld[1] != card.firmwareLibs {
		t.Fatalf("LD_LIBRARY_PATH = %q, want the port's own %s before the firmware's %s",
			seen["ld_library_path"], libDir, card.firmwareLibs)
	}
	for _, entry := range ld[2:] {
		if entry == libDir {
			t.Errorf("the port's libs folder appears twice on LD_LIBRARY_PATH: %q", seen["ld_library_path"])
		}
	}
	if got, want := seen["lib"], "loaded:4242 "+filepath.Join(libDir, "libe2e.so"); got != want {
		t.Errorf("the port loaded %q, want its own shared object %q", got, want)
	}
	if got := seen["control_readable"]; got != "yes" {
		t.Errorf("PortMaster's control.txt was not readable through %q (readable=%q)", seen["controlfolder"], got)
	}
	if got, want := portE2ERealPath(t, seen["control_real"]), portE2ERealPath(t, card.pm); got != want {
		t.Errorf("the PortMaster folder the script found resolves to %q, want %q", got, want)
	}
	if got := seen["gamedata"]; got != "e2e-game-data" {
		t.Errorf("the port read its game data as %q, want e2e-game-data", got)
	}

	// JukaHub's own record of the launch.
	for _, want := range []string{
		"# script: " + script,
		"(in " + filepath.Dir(script) + ")",
		"# note: the port's own libraries first on LD_LIBRARY_PATH: " + libDir,
		"e2e port: cwd=",
		portLogEndPrefix,
		"exit status 0",
	} {
		if !strings.Contains(logText, want) {
			t.Errorf("the port log does not say %q:\n%s", want, logText)
		}
	}
	if got, want := portE2ELine(logText, "# LD_LIBRARY_PATH="), libDir+":"+card.firmwareLibs; got != want {
		t.Errorf("the port log's LD_LIBRARY_PATH = %q, want %q", got, want)
	}
	control := portE2ELine(logText, "# PortMaster folder the script finds: ")
	if control == "" || portE2ERealPath(t, control) != portE2ERealPath(t, card.pm) {
		t.Errorf("the port log names the PortMaster folder %q, want %q", control, card.pm)
	}

	system := portLibraryGame(script).System
	start := portE2ERingLine(ring, "starting "+strconv.Quote(name)+" ("+system+"):")
	if start == "" {
		t.Fatalf("JukaHub's log has no start line for %q:\n%s", name, strings.Join(ring, "\n"))
	}
	pidPart := start[strings.Index(start, ", pid ")+len(", pid "):]
	digits := pidPart
	for i, r := range pidPart {
		if r < '0' || r > '9' {
			digits = pidPart[:i]
			break
		}
	}
	pid, err := strconv.Atoi(digits)
	if err != nil || pid <= 0 {
		t.Errorf("the start line names no real process: %q", start)
	}
	if portE2ERingLine(ring, "launching "+name+":") == "" {
		t.Errorf("JukaHub's log does not say it launched %q", name)
	}
	if end := portE2ERingLine(ring, strconv.Quote(name)+" ended after "); !strings.Contains(end, "exit status 0") {
		t.Errorf("the end line does not report the clean exit: %q", end)
	}

	// The quick exit is diagnosed rather than left as a launch that vanished.
	if rep := portE2EWaitPending(t, name, 5*time.Second); rep.Title == "" {
		t.Errorf("the diagnosis has no title: %+v", rep)
	}
}

// A port that ends with a deliberate error is reported as failed with that exit
// status, in the app's own log and in the port's launch log, and the diagnosis
// is still posted.
func TestPortE2ELaunchFailureIsReported(t *testing.T) {
	card := newPortE2ECard(t)
	const stem = "E2E Failing Port"
	script, _, obs := card.addPort(t, stem, "echo \"e2e port: deliberate failure\" >&2\nexit 3\n")
	name := portLibraryTitle(script)
	logPath := portLogPath(name, script)
	portE2EResetDiagnosis()
	mark := appLog.Mark()

	if err := startPortScript(name, script); err != nil {
		t.Fatalf("startPortScript(%q): %v", name, err)
	}
	ring, logText := portE2EWaitFinished(t, logPath, mark, false, 20*time.Second)

	// The script ran (it wrote its observations) and then failed.
	seen := portE2EEnv(t, obs)
	if got := seen["gamedata"]; got != "e2e-game-data" {
		t.Fatalf("the failing port did not run: game data %q", got)
	}
	if !strings.Contains(logText, portLogEndPrefix) || !strings.Contains(logText, "exit status 3") {
		t.Errorf("the port log does not report the failure with its exit status:\n%s", logText)
	}
	if !strings.Contains(logText, "e2e port: deliberate failure") {
		t.Errorf("the port's error is not in its launch log:\n%s", logText)
	}
	end := portE2ERingLine(ring, strconv.Quote(name)+" ended after ")
	if !strings.Contains(end, "exit status 3") {
		t.Errorf("JukaHub's end line does not report exit status 3: %q", end)
	}
	if portE2ERingLine(ring, "launch failed for ") != "" {
		t.Errorf("the launch is reported as a failed spawn although the process ran: %s", strings.Join(ring, "\n"))
	}
	portE2EWaitPending(t, name, 5*time.Second)
}

// A port that ends itself with a signal is reported as ended, by that signal,
// not left as a launch that is still running.
func TestPortE2ELaunchSelfEndedIsReported(t *testing.T) {
	card := newPortE2ECard(t)
	const stem = "E2E Signalled Port"
	script, _, obs := card.addPort(t, stem, "kill -TERM $$\nexit 0\n")
	name := portLibraryTitle(script)
	logPath := portLogPath(name, script)
	portE2EResetDiagnosis()
	mark := appLog.Mark()

	if err := startPortScript(name, script); err != nil {
		t.Fatalf("startPortScript(%q): %v", name, err)
	}
	ring, logText := portE2EWaitFinished(t, logPath, mark, false, 20*time.Second)

	if got := portE2EEnv(t, obs)["gamedata"]; got != "e2e-game-data" {
		t.Fatalf("the signalled port did not run: game data %q", got)
	}
	if !strings.Contains(logText, portLogEndPrefix) || !strings.Contains(logText, "signal: terminated") {
		t.Errorf("the port log does not report the signal that ended it:\n%s", logText)
	}
	end := portE2ERingLine(ring, strconv.Quote(name)+" ended after ")
	if !strings.Contains(end, "ended by signal 15") {
		t.Errorf("JukaHub's end line does not report signal 15: %q", end)
	}
	portE2EWaitPending(t, name, 5*time.Second)
}

// A port the card lists in ports-nowrap.txt (or one that carries the
// `jukahub: no-wrap` mark) starts the firmware's own way: /bin/sh, the
// firmware's PATH, and nothing of JukaHub's environment or libraries.
func TestPortE2ENoWrapUsesFirmwareShellAndPath(t *testing.T) {
	card := newPortE2ECard(t)
	const stem = "E2E NoWrap Port"
	script, _, obs := card.addPort(t, stem, "exit 0\n")
	if err := os.WriteFile(filepath.Join(card.data, portNoWrapListName), []byte(stem+".sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	portMetaForget()
	name := portLibraryTitle(script)
	logPath := portLogPath(name, script)
	portE2EResetDiagnosis()
	mark := appLog.Mark()

	if err := startPortScript(name, script); err != nil {
		t.Fatalf("startPortScript(%q): %v", name, err)
	}
	ring, logText := portE2EWaitFinished(t, logPath, mark, false, 20*time.Second)

	seen := portE2EEnv(t, obs)
	if got, want := seen["path"], portNativePath; got != want {
		t.Errorf("the no-wrap port's PATH = %q, want the firmware's %q", got, want)
	}
	if got := seen["shell_exe"]; got == "" || strings.Contains(strings.ToLower(got), "bash") {
		t.Errorf("the no-wrap port ran under %q, want the firmware's own sh", got)
	}
	if bad := portE2EPrivateEnv(seen["jukahub_env"]); len(bad) > 0 {
		t.Errorf("JukaHub's own variables reached the no-wrap port: %q", bad)
	}
	if ld := seen["ld_library_path"]; ld != card.firmwareLibs {
		t.Errorf("the no-wrap port's LD_LIBRARY_PATH = %q, want the firmware's own %q (nothing of JukaHub's added)", ld, card.firmwareLibs)
	}
	if got := seen["control_readable"]; got != "yes" {
		t.Errorf("the no-wrap port could not read PortMaster's control.txt through %q", seen["controlfolder"])
	}
	for _, want := range []string{
		"# command: /bin/sh -- " + script,
		"# PATH=" + portNativePath,
		portLogEndPrefix,
		"exit status 0",
	} {
		if !strings.Contains(logText, want) {
			t.Errorf("the no-wrap port log does not say %q:\n%s", want, logText)
		}
	}
	if portE2ERingLine(ring, "starting "+strconv.Quote(name)+" ("+portLibraryGame(script).System+"): /bin/sh -- ") == "" {
		t.Errorf("JukaHub did not start the no-wrap port with the firmware's sh:\n%s", strings.Join(ring, "\n"))
	}
}

// A PortMaster launch that starts a port hands it the environment it runs in:
// the same PATH, LD_LIBRARY_PATH and controlfolder reach the port.
func TestPortE2EPortMasterChildInheritsEnvironment(t *testing.T) {
	card := newPortE2ECard(t)
	sentinel := t.TempDir()
	t.Setenv("LD_LIBRARY_PATH", sentinel)

	child := filepath.Join(card.root, "Ports", "Inherited Port.sh")
	childObs := filepath.Join(card.root, "Ports", "inherited.env")
	if err := os.WriteFile(child, []byte("#!/bin/bash\n"+
		"{\n"+
		"  echo \"path=$PATH\"\n"+
		"  echo \"ld_library_path=${LD_LIBRARY_PATH:-}\"\n"+
		"  echo \"controlfolder=${controlfolder:-}\"\n"+
		"} > \"$E2E_OBS\"\n"+
		"exit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// PortMaster's launcher lives in its own folder and takes controlfolder
	// from there, as the real launch.sh does.
	pmScript := filepath.Join(card.pm, portMasterAppName+".sh")
	parentObs := filepath.Join(card.root, "Ports", "portmaster.env")
	body := "#!/bin/bash\n" +
		"export controlfolder=\"$(cd \"$(dirname \"$0\")\" && pwd)\"\n" +
		"{\n" +
		"  echo \"path=$PATH\"\n" +
		"  echo \"ld_library_path=${LD_LIBRARY_PATH:-}\"\n" +
		"  echo \"controlfolder=$controlfolder\"\n" +
		"} > " + shellQuote(parentObs) + "\n" +
		"export E2E_OBS=" + shellQuote(childObs) + "\n" +
		"/bin/bash " + shellQuote(child) + "\n"
	if err := os.WriteFile(pmScript, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := portLogPath(portMasterAppName, pmScript)
	if logPath == "" {
		t.Fatal("no port log path")
	}
	mark := appLog.Mark()

	if err := startPortScript(portMasterAppName, pmScript); err != nil {
		t.Fatalf("startPortScript(%q): %v", portMasterAppName, err)
	}
	_, logText := portE2EWaitFinished(t, logPath, mark, true, 20*time.Second)

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(childObs); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("PortMaster's port did not run; its log:\n%s", logText)
		}
		time.Sleep(20 * time.Millisecond)
	}
	parent := portE2EEnv(t, parentObs)
	inherited := portE2EEnv(t, childObs)
	if inherited["path"] != parent["path"] {
		t.Errorf("the port's PATH = %q, PortMaster's = %q", inherited["path"], parent["path"])
	}
	if got, want := parent["path"], os.Getenv("PATH"); got != want {
		t.Errorf("PortMaster's PATH = %q, want the firmware environment's %q", got, want)
	}
	if inherited["ld_library_path"] != parent["ld_library_path"] {
		t.Errorf("the port's LD_LIBRARY_PATH = %q, PortMaster's = %q", inherited["ld_library_path"], parent["ld_library_path"])
	}
	if got, want := parent["ld_library_path"], sentinel; got != want {
		t.Errorf("PortMaster's LD_LIBRARY_PATH = %q, want the inherited %q", got, want)
	}
	if inherited["controlfolder"] != parent["controlfolder"] || inherited["controlfolder"] == "" {
		t.Errorf("the port's controlfolder = %q, PortMaster's = %q", inherited["controlfolder"], parent["controlfolder"])
	}
	if got, want := portE2ERealPath(t, inherited["controlfolder"]), portE2ERealPath(t, card.pm); got != want {
		t.Errorf("the port's controlfolder resolves to %q, want %q", got, want)
	}
	if !strings.Contains(logText, portLogEndPrefix) {
		t.Errorf("PortMaster's launch log has no end line:\n%s", logText)
	}
}

// The port the test builds is the shape PortMaster installs, and its script is
// what the app's plan reads: this guards the fixture itself, so a broken
// fixture fails here instead of looking like a launch defect.
func TestPortE2EFixtureIsAPortMasterPort(t *testing.T) {
	card := newPortE2ECard(t)
	const stem = "E2E Fixture Port"
	script, dir, _ := card.addPort(t, stem, "exit 0\n")
	if got, want := portMetaFor(script).Dir, dir; got != want {
		t.Errorf("the port's data folder = %q, want %q", got, want)
	}
	plan := portBuildLaunchPlan(nil, script, false)
	if plan.Mode != portLaunchDirect {
		t.Fatalf("the plan's mode = %v, want a direct script launch", plan.Mode)
	}
	if got, want := plan.Dir, filepath.Dir(script); got != want {
		t.Errorf("the plan's working directory = %q, want %q", got, want)
	}
	if got := plan.Args; len(got) != 2 || got[0] != "--" || got[1] != script {
		t.Errorf("the plan's arguments = %q, want -- %q", got, script)
	}
	if got, want := plan.Control, card.pm; portE2ERealPath(t, got) != portE2ERealPath(t, want) {
		t.Errorf("the plan's PortMaster folder = %q, want %q", got, want)
	}
	ld, _ := childEnvLookup(plan.Env, "LD_LIBRARY_PATH")
	if got, want := strings.Split(ld, ":")[0], portE2ELibDir(dir); got != want {
		t.Errorf("the plan's first library folder = %q, want %q", got, want)
	}
	if noWrap, why := portNoWrapLaunch(script); noWrap || why != "" {
		t.Errorf("a plain port was read as no-wrap: %v %q", noWrap, why)
	}
}
