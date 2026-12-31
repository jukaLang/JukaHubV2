package main

// ports_nowrap_test.go — the ports JukaHub must start the firmware's own way
// (ports_nowrap.go): the properties the launch log is checked for after a fix
// like this one — no mount namespace, no private-glibc bash, the firmware's own
// PATH and sh.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePortScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// An OldBits game's launcher starts with the firmware's own sh and PATH, gets
// no mount namespace, and carries nothing of JukaHub's into the launch.
func TestPortOldBitsLaunchIsTheFirmwaresOwn(t *testing.T) {
	dir := t.TempDir()
	script := writePortScript(t, dir, "OldBits - Desa.sh",
		"#!/bin/bash\nLBHUB_ROOT='/mnt/SDCARD/Roms/oldbits' LBHUB_WRAP=1 bash '/mnt/SDCARD/Roms/oldbits/Desa.sh' \"$@\"\n")

	// The inherited PATH is JukaHub's own, with the private bash and the shim
	// folder first: the plan must replace it, not keep it.
	t.Setenv("PATH", "/mnt/SDCARD/Apps/JukaHub-Trimui/data/private-glibc/bin:/tmp/jukahub-port-shims:/usr/bin:/bin")
	plan := portBuildLaunchPlan(nil, script, false)

	if !plan.NoWrap {
		t.Fatal("an OldBits launcher was not put on the firmware's own route")
	}
	if plan.Mode != portLaunchDirect {
		t.Fatalf("mode = %v, want the script run directly", plan.Mode)
	}
	if got := filepath.Base(plan.Name); got != "sh" {
		t.Fatalf("shell = %q, want the firmware's sh", plan.Name)
	}
	if strings.Contains(plan.Name, "private-glibc") {
		t.Fatalf("shell = %q, want no private-glibc bash", plan.Name)
	}
	if len(plan.Args) != 2 || plan.Args[0] != "--" || plan.Args[1] != script {
		t.Fatalf("args = %q, want -- <script>", plan.Args)
	}
	path, _ := childEnvLookup(plan.Env, "PATH")
	if path != portNativePath {
		t.Fatalf("PATH = %q, want the firmware's %q", path, portNativePath)
	}
	for _, kv := range plan.Env {
		if strings.Contains(kv, "private-glibc") || strings.Contains(kv, portShimDirName) {
			t.Fatalf("the launch still carries JukaHub's runtime: %q", kv)
		}
	}
	if ns, _ := portLaunchNamespace(nil, plan); ns != nil {
		t.Fatal("an OldBits launch was put in a mount namespace of its own")
	}
	// The reason is in the launch log, so a report says which route ran.
	found := false
	for _, note := range plan.Notes {
		if strings.Contains(note, "OldBits") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no note says which route ran: %q", plan.Notes)
	}
}

// Every other port keeps the wrapped launch: the same script content without
// an OldBits marker in a folder that is not OldBits'.
func TestPortOtherLaunchKeepsTheWrap(t *testing.T) {
	dir := t.TempDir()
	script := writePortScript(t, dir, "Some Port.sh", "#!/bin/bash\ncd \"$(dirname \"$0\")\"\n./game\n")
	plan := portBuildLaunchPlan(nil, script, false)
	if plan.NoWrap {
		t.Fatalf("a plain port went to the firmware's own route: %q", plan.Notes)
	}
	if ok, _ := portNoWrapLaunch(script); ok {
		t.Fatal("a plain port was detected as one to start the firmware's way")
	}
}

// The player's own escape hatch: the comment asks for it, and the OldBits path
// is recognised even when the script cannot be read.
func TestPortNoWrapAskedFor(t *testing.T) {
	dir := t.TempDir()
	asked := writePortScript(t, dir, "Asked.sh", "#!/bin/bash\n# jukahub: no-wrap\n./game\n")
	if ok, why := portNoWrapLaunch(asked); !ok || !strings.Contains(why, portNoWrapMark) {
		t.Fatalf("the no-wrap comment was not read: %v %q", ok, why)
	}
	if plan := portBuildLaunchPlan(nil, asked, false); !plan.NoWrap {
		t.Fatal("the no-wrap comment did not reach the plan")
	}

	// A path under OldBits is enough on its own: the script need not exist yet
	// (a card just mounted, a launcher written a moment ago).
	if ok, _ := portNoWrapLaunch("/mnt/SDCARD/Ports/OldBits/OldBits - Futurama.sh"); !ok {
		t.Fatal("a script in OldBits' ports folder was not recognised")
	}
	if ok, _ := portNoWrapLaunch("/mnt/SDCARD/Ports/Other/OldBits Hub.sh"); ok {
		t.Fatal("a script outside OldBits' ports folder was recognised as one")
	}
}

// The whole plan for a script JukaHub itself writes for an OldBits game: the
// firmware's sh and PATH, no mount namespace, an environment with nothing of
// JukaHub's left in it — while what the launcher needs survives (LBHUB_ROOT
// and LBHUB_WRAP=1 on its own line, as OldBits Hub's menu runs it, and the
// firmware's SDL/audio/pad variables through the launch).
func TestPortJukaHubOldBitsLauncherPlan(t *testing.T) {
	// A card with the Hub installed, which is what makes the launcher carry
	// the Hub's own variables (LBHUB_ROOT and the rest).
	oldSDRoot := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	t.Cleanup(func() { portMasterSDRoot = oldSDRoot })
	hub := filepath.Join(portMasterSDRoot, "Ports", "oldbits-hub")
	ports := filepath.Join(portMasterSDRoot, "Ports", oldBitsLauncherFolder)
	dir := filepath.Join(portMasterSDRoot, "oldbits", "futurama")
	for _, d := range []string{hub, ports, dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The Hub's own launcher generator, which is the branch a game JukaHub
	// installed takes on a card that has the Hub (the launcher the menu writes
	// is not there yet).
	if err := os.MkdirAll(filepath.Join(hub, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "assets", "r36_launcher.bash"), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(portMasterSDRoot, "Ports", oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The script an earlier version wrote for a game, with what the launch
	// keys on: the folder mark, the no-wrap comment and the Hub's folders.
	// JukaHub writes no such script any more (the Hub starts its own games),
	// but a card that still holds one must start the firmware's way.
	src := "#!/bin/bash\n" +
		oldBitsLauncherDirMark + dir + "\n" +
		"# " + portNoWrapMark + " — start it with the firmware's own sh and PATH, not JukaHub's bash\n" +
		"NICE=\n" +
		"nice -n -19 true 2>/dev/null && NICE=\"nice -n -19\"\n" +
		"export LBHUB_ROOT='" + filepath.Dir(dir) + "'\n" +
		"LB_NO_INTRO=1 LBHUB_WRAP=1 $NICE bash '" + filepath.Join(filepath.Dir(dir), "Futurama.sh") + "'\n"
	// The launcher gets the folders it needs and the Hub's wrapper mark, and
	// the Hub's own generated launcher is the thing that is run.
	for _, want := range []string{
		"LBHUB_ROOT='" + filepath.Dir(dir) + "'",
		"LB_NO_INTRO=1 LBHUB_WRAP=1 $NICE bash '" + filepath.Join(filepath.Dir(dir), "Futurama.sh") + "'",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("the launcher lost %q:\n%s", want, src)
		}
	}
	script := filepath.Join(ports, "OldBits - Futurama.sh")
	if err := os.WriteFile(script, []byte(src), 0o755); err != nil {
		t.Fatal(err)
	}
	// Detection does not hang on one marker: the marker comment and the
	// LBHUB_ROOT= the script carries both do it on their own.
	if ok, why := portNoWrapLaunch(script); !ok || why == "" {
		t.Fatalf("the script JukaHub writes is no longer recognised as no-wrap: %v %q", ok, why)
	}
	if !strings.Contains(src, "LBHUB_ROOT=") || !strings.Contains(src, portNoWrapMark) {
		t.Fatalf("the script lost its own markers, so only the folder would still recognise it:\n%s", src)
	}

	// JukaHub's own environment, as a launch sees it: its PATH and its
	// variables. None of that may reach the game.
	t.Setenv("PATH", "/mnt/SDCARD/Apps/JukaHub-Trimui/data/private-glibc/bin:/tmp/jukahub-port-shims:/usr/bin:/bin")
	t.Setenv("JUKAHUB_SCREENSHOT_REQUEST", "/tmp/jukahub/screenshot.request")
	t.Setenv("SDL_AUDIODRIVER", "alsa")
	t.Setenv("AUDIODEV", "default")
	pad := "0300a3845e0400008e02000014010000,X360 Controller,a:b1,b:b0,platform:Linux,"
	t.Setenv("SDL_GAMECONTROLLERCONFIG", pad)
	plan := portBuildLaunchPlan(nil, script, false)

	if !plan.NoWrap || plan.Mode != portLaunchDirect {
		t.Fatalf("plan = noWrap %v, mode %v; want the script run directly the firmware's way", plan.NoWrap, plan.Mode)
	}
	if got := filepath.Base(plan.Name); got != "sh" || strings.Contains(plan.Name, "private-glibc") {
		t.Fatalf("shell = %q, want the firmware's sh", plan.Name)
	}
	if len(plan.Args) != 2 || plan.Args[0] != "--" || plan.Args[1] != script {
		t.Fatalf("args = %q, want -- <script>", plan.Args)
	}
	if plan.Dir != ports {
		t.Fatalf("folder = %q, want %q", plan.Dir, ports)
	}
	if path, _ := childEnvLookup(plan.Env, "PATH"); path != portNativePath {
		t.Fatalf("PATH = %q, want the firmware's %q", path, portNativePath)
	}
	for key, want := range map[string]string{
		"SDL_AUDIODRIVER":          "alsa",
		"AUDIODEV":                 "default",
		"SDL_GAMECONTROLLERCONFIG": pad,
	} {
		if got, ok := childEnvLookup(plan.Env, key); !ok || got != want {
			t.Fatalf("%s = %q (%v), want %q kept through the launch", key, got, ok, want)
		}
	}
	for _, kv := range plan.Env {
		key, _, _ := strings.Cut(kv, "=")
		switch {
		case strings.HasPrefix(key, "JUKAHUB_"):
			t.Fatalf("the launch carries a JukaHub variable: %q", kv)
		case strings.Contains(kv, "private-glibc") || strings.Contains(kv, portShimDirName):
			t.Fatalf("the launch carries JukaHub's runtime: %q", kv)
		}
	}
	if ns, _ := portLaunchNamespace(nil, plan); ns != nil {
		t.Fatal("the OldBits launch was put in a mount namespace of its own")
	}
}

// A port that is not on the native route keeps the wrapped launch: its
// namespace decision is still the one pmNsPrepare makes.
func TestPortOtherLaunchKeepsTheNamespaceAsk(t *testing.T) {
	want, wantNotes := pmNsPrepare(nil, true)
	got, gotNotes := portLaunchNamespace(nil, portLaunchPlan{})
	if (got == nil) != (want == nil) || len(gotNotes) != len(wantNotes) {
		t.Fatalf("a plain port's namespace decision changed: %v/%q, want %v/%q", got, gotNotes, want, wantNotes)
	}
	if ns, _ := portLaunchNamespace(nil, portLaunchPlan{NoWrap: true}); ns != nil {
		t.Fatal("a no-wrap port was given a mount namespace")
	}
}

// The native PATH is the firmware's list, whatever PATH JukaHub inherited.
func TestPortNativeEnvUsesTheFirmwarePath(t *testing.T) {
	t.Setenv("PATH", "/mnt/SDCARD/Apps/JukaHub-Trimui/data/private-glibc/bin:/usr/bin")
	env := portNativeEnv(nil, "")
	path, ok := childEnvLookup(env, "PATH")
	if !ok || path != portNativePath {
		t.Fatalf("PATH = %q (%v), want %q", path, ok, portNativePath)
	}
	for _, kv := range env {
		if strings.Contains(kv, "private-glibc") {
			t.Fatalf("portNativeEnv kept JukaHub's runtime: %q", kv)
		}
	}
}

// NFSU2 through the wrapper ends after a few seconds on "graphics did not
// start" (JH-E46HXZ): the script is recognised by its own name and by what it
// runs, and the plan it gets is the firmware's own launch — /bin/sh, the
// firmware's PATH, no namespace — with the gl4es and pad variables a wrapped
// launch would have lost still in place.
func TestPortNFSU2StartsTheFirmwaresOwnWay(t *testing.T) {
	dir := t.TempDir()
	script := writePortScript(t, dir, "NFSU2.sh",
		"#!/bin/sh\nGAMEDIR=/mnt/SDCARD/Data/ports/nfsu2\n[ -f \"$GAMEDIR/nfsu2.aarch64\" ] || exit 1\nLD_LIBRARY_PATH=/usr/trimui/lib ./nfsu2.aarch64 \"$GAMEDIR/gamedata\"\n")
	// JukaHub's own environment as the launch sees it: the private bash first
	// on PATH, the shim folder next, and the gl4es and pad variables a 3D port
	// cannot do without.
	t.Setenv("PATH", "/mnt/SDCARD/Apps/JukaHub/data/private-glibc/bin:/tmp/jukahub-port-shims:/usr/trimui/bin:/usr/sbin:/usr/bin:/sbin:/bin:/mnt/SDCARD/System/bin")
	glDriver := "/mnt/SDCARD/Data/ports/nfsu2/gl4es/libGL.so.1"
	eglDriver := "/mnt/SDCARD/Data/ports/nfsu2/gl4es/libEGL.so.1"
	pad := "0300a3845e0400008e02000014010000,X360 Controller,a:b1,b:b0,back:b6,platform:Linux,"
	t.Setenv("SDL_VIDEO_GL_DRIVER", glDriver)
	t.Setenv("SDL_VIDEO_EGL_DRIVER", eglDriver)
	t.Setenv("LIBGL_FB", "gl4es")
	t.Setenv("SDL_GAMECONTROLLERCONFIG", pad)

	plan := portBuildLaunchPlan(nil, script, false)
	if !plan.NoWrap {
		t.Fatalf("NFSU2 was not put on the firmware's own route: %q", plan.Notes)
	}
	if plan.Mode != portLaunchDirect {
		t.Fatalf("mode = %v, want the script run directly", plan.Mode)
	}
	if strings.Contains(plan.Name, "private-glibc") || !strings.HasSuffix(plan.Name, "sh") {
		t.Fatalf("shell = %q, want the firmware's own sh", plan.Name)
	}
	if len(plan.Args) != 2 || plan.Args[0] != "--" || plan.Args[1] != script {
		t.Fatalf("args = %q, want -- <script>", plan.Args)
	}
	path, _ := childEnvLookup(plan.Env, "PATH")
	if path != portNativePath {
		t.Fatalf("PATH = %q, want the firmware's %q", path, portNativePath)
	}
	for _, kv := range plan.Env {
		if strings.Contains(kv, "private-glibc") || strings.Contains(kv, portShimDirName) {
			t.Fatalf("the launch still carries JukaHub's runtime: %q", kv)
		}
	}
	for key, want := range map[string]string{
		"SDL_VIDEO_GL_DRIVER":      glDriver,
		"SDL_VIDEO_EGL_DRIVER":     eglDriver,
		"LIBGL_FB":                 "gl4es",
		"SDL_GAMECONTROLLERCONFIG": pad,
	} {
		if got, _ := childEnvLookup(plan.Env, key); got != want {
			t.Fatalf("%s = %q, want %q — the port cannot start without it", key, got, want)
		}
	}
	if ns, _ := portLaunchNamespace(nil, plan); ns != nil {
		t.Fatal("NFSU2 was given a mount namespace")
	}
}

// The built-in list answers on the script's name or on what it runs, so a copy
// of the port under another name is caught too, and its neighbour is not.
func TestPortNoWrapKnownListMatchesByNameAndMarker(t *testing.T) {
	cases := []struct {
		script, text string
		want         bool
	}{
		{"/mnt/SDCARD/Roms/Ports/NFSU2.sh", "", true},
		{"/mnt/SDCARD/Roms/Ports/need for speed underground 2.sh", "./nfsu2.aarch64 \"$GAMEDIR/gamedata\"", true},
		{"/mnt/SDCARD/Roms/Ports/NFSU1.sh", "exec ./nfsu1.aarch64", false},
	}
	for _, c := range cases {
		_, got := portNoWrapKnownMatch(c.script, c.text)
		if got != c.want {
			t.Fatalf("%s (%q): matched = %v, want %v", filepath.Base(c.script), c.text, got, c.want)
		}
	}
	if why, _ := portNoWrapKnownMatch("NFSU2.sh", ""); !strings.Contains(why, "JH-E46HXZ") {
		t.Fatalf("the route's reason does not name the report: %q", why)
	}
}

// The card's own list: one entry per line, a # comment, a name or any part of
// a path, case not significant.
func TestPortNoWrapCardListFormat(t *testing.T) {
	list := "# ports that must start the firmware's own way\n\nNFSU2.sh\n/mnt/SDCARD/Roms/Ports/Custom Game.sh  # its own note\n"
	cases := []struct {
		script string
		want   bool
	}{
		{"/mnt/SDCARD/Roms/Ports/NFSU2.sh", true},
		{"/mnt/SDCARD/roms/ports/Custom Game.sh", true},
		{"/mnt/SDCARD/Roms/Ports/Other.sh", false},
		{"/mnt/SDCARD/Roms/Ports/NFSU2.sh.bak", false},
	}
	for _, c := range cases {
		if got := portNoWrapListMatches(list, c.script); got != c.want {
			t.Fatalf("%s: listed = %v, want %v", c.script, got, c.want)
		}
	}
	if portNoWrapListMatches("# only a comment\n", "/mnt/SDCARD/Roms/Ports/NFSU2.sh") {
		t.Fatal("a comment-only list matched a port")
	}
}

// The Hub's own menu script mentions the games folder and the Hub's variables
// (LBHUB_ROOT=, LBHUB_WRAP=1), but it is not a game launcher: it stays on the
// firmware's Ports launcher, the route it starts from MainUI with. The game
// markers captured it onto the direct BusyBox sh route when they were added.
func TestPortOldBitsHubMenuStaysOnTheFirmwareLauncher(t *testing.T) {
	oldRoot := portMasterSDRoot
	card := t.TempDir()
	portMasterSDRoot = card
	t.Cleanup(func() { portMasterSDRoot = oldRoot })

	emu := filepath.Join(card, "Emus", "PORTS")
	roms := filepath.Join(card, "Roms", "Ports")
	for _, dir := range []string{emu, roms} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	launcher := filepath.Join(emu, "launch_balanced.sh")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(emu, "config.json"), []byte(`{"launch":"launch_balanced.sh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(roms, oldBitsHubScriptName)
	body := "#!/bin/bash\n" +
		"for d in /mnt/SDCARD/Roms/oldbits; do :; done\n" +
		"export LBHUB_ROOT=\"$ROOT\"\n" +
		"LBHUB_WRAP=1 LB_NO_INTRO=$GAME_NOINTRO nice -n -19 bash \"$GAME_SH\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if ok, why := portNoWrapLaunch(script); ok {
		t.Fatalf("the Hub menu was captured as a no-wrap game launcher: %q", why)
	}
	plan := portBuildLaunchPlan(nil, script, false)
	if plan.NoWrap {
		t.Fatalf("the Hub menu plan is no-wrap: %q", plan.Notes)
	}
	if plan.Mode != portLaunchFirmware {
		t.Fatalf("mode = %v, want the firmware's Ports launcher", plan.Mode)
	}
	if len(plan.Args) < 2 || !strings.HasSuffix(filepath.ToSlash(plan.Args[len(plan.Args)-1]), "Roms/Ports/"+oldBitsHubScriptName) {
		t.Fatalf("args = %q, want the firmware launcher called with the Hub script", plan.Args)
	}
	found := false
	for _, note := range plan.Notes {
		if strings.Contains(note, "OldBits Hub goes through the firmware's Ports launcher") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the plan does not say which route the Hub took: %q", plan.Notes)
	}
}

// "Try it directly" on the Hub menu runs it under JukaHub's bash, as the
// launch card promises; before, the game markers forced the firmware's sh.
func TestPortOldBitsHubDirectChoiceUsesJukaHubsBash(t *testing.T) {
	prev := platform
	dataDir := t.TempDir()
	platform = portTestPlatform{dir: dataDir}
	t.Cleanup(func() { platform = prev })

	oldRoot := portMasterSDRoot
	card := t.TempDir()
	portMasterSDRoot = card
	t.Cleanup(func() { portMasterSDRoot = oldRoot })

	script := filepath.Join(card, "Roms", "Ports", oldBitsHubScriptName)
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "#!/bin/bash\nexport LBHUB_ROOT=\"$ROOT\"\nLBHUB_WRAP=1 bash \"$GAME_SH\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := portDirectRemember(script); err != nil {
		t.Fatalf("remember direct choice: %v", err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "bash"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	plan := portBuildLaunchPlan(nil, script, false)
	if plan.NoWrap {
		t.Fatalf("the Hub menu plan is no-wrap: %q", plan.Notes)
	}
	if plan.Mode != portLaunchDirect {
		t.Fatalf("mode = %v, want a direct launch for \"Try it directly\"", plan.Mode)
	}
	if base := strings.ToLower(filepath.Base(plan.Name)); base != "bash" && base != "bash.exe" {
		t.Fatalf("shell = %q, want JukaHub's bash", plan.Name)
	}
}

// OldBits Hub's script sends its own program's output to
// oldbits-hub/data/hub.log, so a Hub that fails before its menu opens has its
// reason there and not in JukaHub's capture of the script.
func TestOldBitsHubOwnLogsAreRead(t *testing.T) {
	card := t.TempDir()
	ports := filepath.Join(card, "Roms", "Ports")
	data := filepath.Join(ports, "oldbits-hub", "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	hubLog := filepath.Join(data, "hub.log")
	if err := os.WriteFile(hubLog, []byte("lbhub: error while loading shared libraries: libSDL2-2.0.so.0: cannot open shared object file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := gameDiagPortOwnLogs(ports)
	if len(logs) != 1 || logs[0] != hubLog {
		t.Fatalf("port logs = %q, want %q", logs, hubLog)
	}

	// The split CrossMix/TrimUI layout keeps the program under Data/ports.
	splitCard := t.TempDir()
	split := filepath.Join(splitCard, "Roms", "PORTS")
	splitData := filepath.Join(splitCard, "Data", "ports", "oldbits-hub", "data")
	if err := os.MkdirAll(splitData, 0o755); err != nil {
		t.Fatal(err)
	}
	splitLog := filepath.Join(splitData, "hub.log")
	if err := os.WriteFile(splitLog, []byte("hub failed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if logs := gameDiagPortOwnLogs(split); len(logs) != 1 || logs[0] != splitLog {
		t.Fatalf("split-layout port logs = %q, want %q", logs, splitLog)
	}
}
