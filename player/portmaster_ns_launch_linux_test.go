//go:build linux

package main

// portmaster_ns_launch_linux_test.go — the plan a real launch is handed, and,
// where the sandbox allows it (root, a private mount namespace), the mounts it
// makes.
//
// The planning driven here is the whole of pmNsPrepare, the function
// portLaunchNamespace calls for a port launch (ports.go), with the firmware's
// answers given instead of probed: this host's /bin/bash is a real bash and its
// /usr/bin/retroarch is missing, so the handheld's answers (BusyBox's
// /bin/bash, no /usr/bin/retroarch) are passed in as pmRuntimeCheck. Everything
// else — the constructors, pmNsGroup, pmNsFarm, pmNsMake and pmNsPlan.apply — is
// the code the launcher runs.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nsHandheldFacts are a stock TrimUI Smart Pro's answers: /bin/bash is
// BusyBox's, so a script's own #!/bin/bash line needs the private bash, and
// /usr/bin/retroarch is missing, so a port needs the card's.
func nsHandheldFacts(privateBash string) pmRuntimeCheck {
	return pmRuntimeCheck{
		Done:        true,
		BinBashOK:   false,
		BinBashNote: "/bin/bash is not bash (it is /bin/busybox)",
		BashGood:    privateBash,
	}
}

// nsPrivateBash stands in for JukaHub's private-glibc bash: a copy of this
// host's real bash at a path outside /usr/bin, as the private one is outside
// the firmware. A copy and not a script, because the /bin cover points at it:
// a script whose #!/bin/bash line would be resolved through the cover again
// would start itself.
func nsPrivateBash(t *testing.T) string {
	t.Helper()
	real, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("no bash on this host to stand in for JukaHub's: %v", err)
	}
	data, err := os.ReadFile(real)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "private-glibc-bash")
	if err := os.WriteFile(p, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// nsCard puts the card's RetroArch where a port finds it: the card's own
// /mnt/SDCARD/RetroArch/ra64.trimui when this host lets the test make it (as
// root it does, and the test removes it again), else in a temp card. It returns
// the card root and the binary.
func nsCard(t *testing.T) (card, ra string) {
	t.Helper()
	if os.Geteuid() == 0 {
		if _, err := os.Stat("/mnt/SDCARD"); os.IsNotExist(err) {
			if err := os.MkdirAll("/mnt/SDCARD/RetroArch", 0o755); err == nil {
				card = "/mnt/SDCARD"
				t.Cleanup(func() { _ = os.RemoveAll("/mnt/SDCARD") })
			}
		}
	}
	if card == "" {
		card = t.TempDir()
		if err := os.MkdirAll(filepath.Join(card, "RetroArch"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ra = filepath.Join(card, "RetroArch", "ra64.trimui")
	if err := os.WriteFile(ra, []byte("#!/bin/sh\necho ra64.trimui \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return card, ra
}

// nsWithCard points the real portRetroArchBin at a card that has a RetroArch.
func nsWithCard(t *testing.T) (card, ra string) {
	t.Helper()
	card, ra = nsCard(t)
	old := raGetCardFn
	raGetCardFn = func() string { return card }
	t.Cleanup(func() { raGetCardFn = old })
	return card, ra
}

// nsCoverWith is the cover that puts program in place, with the entry that does
// it.
func nsCoverWith(covers []pmNsCover, program string) (pmNsCover, pmNsEntry, bool) {
	for _, c := range covers {
		for _, a := range c.adds {
			if a.name == program {
				return c, a, true
			}
		}
	}
	return pmNsCover{}, pmNsEntry{}, false
}

// TestPortLaunchPlanCovers2048 is the planning a 2048 launch gets: the plan
// handed to the launcher must carry the /usr/bin/retroarch cover with the
// card's ra64.trimui behind it and the /bin/bash cover with the private bash,
// and a /bin and /usr/bin that are one folder (a merged /usr, as on this host)
// must collapse to one cover carrying both.
func TestPortLaunchPlanCovers2048(t *testing.T) {
	card, ra := nsWithCard(t)
	privBash := nsPrivateBash(t)

	plan, notes := pmNsPrepareFor(nil, true, nsHandheldFacts(privBash))
	if plan == nil {
		t.Fatalf("no plan for a port on this handheld: %v", notes)
	}
	joined := strings.Join(notes, "\n")
	for _, want := range []string{portRetroArchPath, "mount namespace", card} {
		if !strings.Contains(joined, want) {
			t.Errorf("the launch log's notes lack %q: %v", want, notes)
		}
	}

	bashCover, bashAdd, ok := nsCoverWith(plan.covers, "bash")
	if !ok {
		t.Fatalf("the plan has no /bin/bash cover: %+v", plan.covers)
	}
	raCover, raAdd, ok := nsCoverWith(plan.covers, "retroarch")
	if !ok {
		t.Fatalf("the plan has no /usr/bin/retroarch cover: %+v", plan.covers)
	}
	binReal, binOK := pmNsRealDir("/bin")
	usrReal, usrOK := pmNsRealDir("/usr/bin")
	if !binOK || !usrOK {
		t.Fatalf("this host has no /bin and /usr/bin folder")
	}
	if bashCover.dir != binReal || raCover.dir != usrReal {
		t.Errorf("the covers are for %q and %q, want %q and %q", bashCover.dir, raCover.dir, binReal, usrReal)
	}
	if bashAdd.to != privBash {
		t.Errorf("/bin/bash is %q, want the private bash %q", bashAdd.to, privBash)
	}
	// what is the full path a script types — the launcher log's words for the
	// cover. A merged cover carries both, comma-joined.
	if !strings.Contains(bashCover.what, pmBinBashSystem) || !strings.Contains(raCover.what, portRetroArchPath) {
		t.Errorf("the covers say %q and %q, want the full paths a script types", bashCover.what, raCover.what)
	}
	// The wrapper behind /usr/bin/retroarch starts the card's binary through a
	// link named retroarch, so the port's key mapper (which ends the program by
	// that name) finds it.
	link := filepath.Join(filepath.Dir(raAdd.to), portRetroArchName)
	if to, err := os.Readlink(link); err != nil || filepath.Clean(to) != filepath.Clean(ra) {
		t.Fatalf("%s -> %q (%v), want the card's %s", link, to, err, ra)
	}
	if text, err := os.ReadFile(raAdd.to); err != nil || !strings.Contains(string(text), shellQuote(link)) {
		t.Errorf("the wrapper %s does not start %s (%v)", raAdd.to, link, err)
	}
	if binReal == usrReal {
		if len(plan.covers) != 1 || len(plan.covers[0].adds) != 2 {
			t.Fatalf("merged /bin and /usr/bin: %+v, want one cover carrying both", plan.covers)
		}
		if !strings.Contains(plan.covers[0].what, pmBinBashSystem) || !strings.Contains(plan.covers[0].what, portRetroArchPath) {
			t.Errorf("the merged cover's words are %q", plan.covers[0].what)
		}
	} else if len(plan.covers) != 2 {
		t.Fatalf("separate /bin and /usr/bin: %+v, want two covers", plan.covers)
	}

	// The setup script binds each cover's farm over its folder, read-only, and
	// ends in the launch's own command.
	setup, err := os.ReadFile(plan.setup)
	if err != nil {
		t.Fatalf("the plan's setup script: %v", err)
	}
	text := string(setup)
	for _, c := range plan.covers {
		for _, want := range []string{
			"bind " + shellQuote(c.dir) + " " + shellQuote(c.orig),
			"bind " + shellQuote(c.farm) + " " + shellQuote(c.dir),
			"remount,bind,ro",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("the setup script lacks %q:\n%s", want, text)
			}
		}
	}
	if !strings.HasSuffix(text, "exec \"$@\"\n") {
		t.Errorf("the setup script does not end in the launch's command:\n%s", text)
	}

	// apply is what the launcher calls: it puts the setup script in front of the
	// port's own command and hands it JukaHub's mount namespace.
	cmd := exec.Command("/bin/sh", "-c", "true")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	plan.apply(cmd)
	if cmd.Path != plan.sh || len(cmd.Args) < 3 || cmd.Args[1] != plan.setup || cmd.Args[2] != "/bin/sh" {
		t.Errorf("the applied command is %q %q", cmd.Path, cmd.Args)
	}
	if host, _ := childEnvLookup(cmd.Env, pmNsHostEnv); host != plan.host {
		t.Errorf("%s=%q, want %q", pmNsHostEnv, host, plan.host)
	}
}

// nsRootMountPrivate reports whether this process's / is a private mount: a
// bind made in a namespace whose / is shared can reach the host, and this test
// makes one.
func nsRootMountPrivate() bool {
	info, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(info), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 7 || fields[4] != "/" {
			continue
		}
		for _, f := range fields[6:] {
			if strings.HasPrefix(f, "shared:") {
				return false
			}
		}
		return true
	}
	return false
}

// TestPortLaunchPlanRunsTheCovers runs the plan: a real unshare(CLONE_NEWNS),
// the real binds of /bin and /usr/bin, and a command that starts
// /usr/bin/retroarch and /bin/bash from inside the launch. Skipped when this
// host does not allow it (no root, or a / whose mounts are shared).
func TestPortLaunchPlanRunsTheCovers(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("a mount namespace needs root: this host runs the tests unprivileged")
	}
	if !nsRootMountPrivate() {
		t.Skip("this host's / is a shared mount: run the tests under `unshare -m --propagation private` so the binds cannot reach the host")
	}
	card, ra := nsWithCard(t)
	privBash := nsPrivateBash(t)
	plan, notes := pmNsPrepareFor(nil, true, nsHandheldFacts(privBash))
	if plan == nil {
		t.Fatalf("no plan: %v", notes)
	}
	// The host itself has no /usr/bin/retroarch: what the launch finds there is
	// the cover, and only the cover.
	if _, err := os.Stat(portRetroArchPath); err == nil {
		t.Skipf("this host already has %s: the cover would not be what the launch found", portRetroArchPath)
	}
	const script = `set -e
/usr/bin/retroarch --probe
test -x /bin/bash
/bin/bash -c 'a=(1 2 3); echo "bash-array ${#a[@]}"'`
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + card}
	plan.apply(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the launch failed: %v\n%s", err, out)
	}
	got := string(out)
	for _, want := range []string{
		"ra64.trimui --probe",
		"bash-array 3",
		"jukahub: ",
		"the card's RetroArch (" + ra + ")",
		"for this launch (its own mount namespace)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the launch's output lacks %q:\n%s", want, got)
		}
	}
	// The covers end with the launch: this host's /usr/bin is as it was.
	if _, err := os.Stat(portRetroArchPath); err == nil {
		t.Errorf("%s is still on this host's /usr/bin after the launch", portRetroArchPath)
	}
}

// TestWineLaunchPlanCoversBash is the other launch that uses the /bin/bash
// cover: WestonPack's session (westonBashCoverPlan, the rest of
// westonBinBashPlan). The session's plan must carry the /bin cover with the
// bash JukaHub runs it with, and the merged /usr case must make that the one
// folder cover.
func TestWineLaunchPlanCoversBash(t *testing.T) {
	privBash := nsPrivateBash(t)
	plan, note := westonBashCoverPlan(privBash, "/bin/bash is not bash (it is /bin/busybox)", false)
	if plan == nil {
		t.Fatalf("no plan for a WestonPack session: %s", note)
	}
	if !strings.Contains(note, "/bin/bash is "+privBash) {
		t.Errorf("the session's note is %q, want it to name the bash", note)
	}
	cover, add, ok := nsCoverWith(plan.covers, "bash")
	if !ok {
		t.Fatalf("the session's plan has no /bin/bash cover: %+v", plan.covers)
	}
	if real, _ := pmNsRealDir("/bin"); cover.dir != real {
		t.Errorf("the cover is for %q, want %q", cover.dir, real)
	}
	if add.to != privBash {
		t.Errorf("/bin/bash is %q, want %q", add.to, privBash)
	}
	if cover.what != pmBinBashSystem {
		t.Errorf("the cover says %q, want %q", cover.what, pmBinBashSystem)
	}
	for _, a := range plan.covers {
		for _, e := range a.adds {
			if e.name != "bash" {
				t.Errorf("a WestonPack session got an extra cover for %q", e.name)
			}
		}
	}
}

// TestPortLaunchNamespaceCoversAPortStartedInsidePortMaster drives the call the
// launcher makes (portLaunchNamespace, ports.go) for PortMaster's own launch.
// The ports PortMaster's menu starts are its children and inherit its mount
// namespace, so the menu needs the same covers a port launched from the Ports
// tab gets; before this, master launches carried /bin/bash and no
// /usr/bin/retroarch, so a port picked inside PortMaster had none.
func TestPortLaunchNamespaceCoversAPortStartedInsidePortMaster(t *testing.T) {
	card, ra := nsWithCard(t)
	privBash := nsPrivateBash(t)
	oldGate, oldSnapshot := pmRuntimeAppliesFn, pmRuntimeSnapshotFn
	pmRuntimeAppliesFn = func() bool { return true }
	pmRuntimeSnapshotFn = func() pmRuntimeCheck { return nsHandheldFacts(privBash) }
	t.Cleanup(func() { pmRuntimeAppliesFn, pmRuntimeSnapshotFn = oldGate, oldSnapshot })

	plan, notes := portLaunchNamespace(nil, portLaunchPlan{})
	if plan == nil {
		t.Fatalf("PortMaster's own launch got no mount namespace: %v", notes)
	}
	raCover, raAdd, ok := nsCoverWith(plan.covers, "retroarch")
	if !ok {
		t.Fatalf("PortMaster's launch has no /usr/bin/retroarch cover, so the ports its menu starts have none: %+v", plan.covers)
	}
	if raCover.dir != pmNsFolder(portRetroArchPath) {
		t.Errorf("the cover is for %q, want %q", raCover.dir, pmNsFolder(portRetroArchPath))
	}
	link := filepath.Join(filepath.Dir(raAdd.to), portRetroArchName)
	if to, err := os.Readlink(link); err != nil || filepath.Clean(to) != filepath.Clean(ra) {
		t.Fatalf("%s -> %q (%v), want the card's %s", link, to, err, ra)
	}
	if _, _, ok := nsCoverWith(plan.covers, "bash"); !ok {
		t.Errorf("PortMaster's launch lost its /bin/bash cover: %+v", plan.covers)
	}
	if !strings.Contains(strings.Join(notes, "\n"), card) {
		t.Errorf("the launch log's notes do not name the card's RetroArch: %v", notes)
	}
	if ns, _ := portLaunchNamespace(nil, portLaunchPlan{NoWrap: true}); ns != nil {
		t.Fatal("a launch that must stay the firmware's own was given a mount namespace")
	}
}
