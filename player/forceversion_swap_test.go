package main

// forceversion_swap_test.go — a forced install driven through the real
// machinery, not a unit of it: the release archive is unpacked into the real
// staging area by stageJukaHubArchive, planned by stagedInstallFiles, applied
// by swapInstallFiles (journal, version-history record, swap script), and the
// script itself runs — with only its relaunch lines removed, exactly as
// update_resume_test.go does — so the copy and the journal commit are real.
//
// The next start is then settled the way a restart settles it: the committed
// swap is adopted into the version history and the installation's new release
// stamp becomes the installed one. On that state the update check is asked
// what it would offer, which is the behaviour the feature exists for: the build
// a forced step back replaced is not offered again, and a release published
// after it still is.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// forceSwapInstall is one installation a forced swap writes into, with the
// release it is running recorded both beside the program and in patch state.
type forceSwapInstall struct {
	dir    string // patch state folder
	exeDir string
	exe    string
}

func newForceSwapInstall(t *testing.T, currentTag, currentDate string) forceSwapInstall {
	t.Helper()
	f := forceSwapInstall{dir: upchTestPatchDir(t), exeDir: t.TempDir(), exe: releaseExecutableName()}
	upchWriteTestFile(t, filepath.Join(f.exeDir, f.exe), upchTestExecutable(runtime.GOARCH))
	upchWriteTestFile(t, filepath.Join(f.exeDir, "release-marker.txt"), []byte("running build"))
	if err := writeReleaseInfo(f.exeDir, releaseInfo{Tag: currentTag, Date: currentDate}); err != nil {
		t.Fatalf("write release stamp: %v", err)
	}
	// confirmAppliedUpdate reads the running program's stamp; the test binary
	// lives elsewhere, so the patch state carries the same release, which is
	// also what uhistNoteSwap falls back to when a stamp is missing.
	patchStateMu.Lock()
	patchState.LastUpdateVer, patchState.LastUpdatePublishedAt, patchState.LastUpdateAsset = "", "", ""
	patchState.AvailableUpdateTag, patchState.AvailableUpdateAt = "", ""
	patchState.InstalledReleaseTag, patchState.InstalledReleaseAt = currentTag, currentDate
	patchStateMu.Unlock()
	upchTestResetState(t)
	uhistKeep.Store(2)
	return f
}

// runSwapScriptNow runs the written helper in this process. The relaunch lines
// are removed (the script would start a second JukaHub) and the copies, the
// journal commit and the failure markers stay exactly as the helper writes
// them.
func runSwapScriptNow(t *testing.T, script string) error {
	t.Helper()
	data, err := os.ReadFile(script)
	if err != nil {
		return err
	}
	sep := "\n"
	if runtime.GOOS == "windows" {
		sep = "\r\n"
	}
	var kept []string
	for _, line := range strings.Split(string(data), sep) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "start ") || trimmed == "sleep 2" || strings.HasPrefix(trimmed, "ping -n 3 ") {
			continue
		}
		kept = append(kept, strings.ReplaceAll(line, "nohup ", "true "))
	}
	if err := os.WriteFile(script, []byte(strings.Join(kept, sep)), 0o700); err != nil {
		return err
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = hiddenCommand("cmd", "/c", script)
	} else if sh, lookErr := exec.LookPath("sh"); lookErr == nil {
		cmd = hiddenCommand(sh, script)
	} else {
		cmd = hiddenCommand(script)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Logf("swap script said: %s", out)
	}
	return err
}

// forceSwapRelease stages tag from a release-shaped zip and applies it by
// force, through the same staging, journal, history and script path an update
// takes.
func forceSwapRelease(t *testing.T, f forceSwapInstall, tag, date string, files map[string]string) {
	t.Helper()
	target, err := jukaHubUpdateTargetFor(DetectDevice(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatalf("update target: %v", err)
	}
	payload := map[string]string{releaseInfoFileName: `{"tag":"` + tag + `","date":"` + date + `"}`}
	for name, body := range files {
		payload[name] = body
	}
	archive := filepath.Join(t.TempDir(), "release.zip")
	writeReleaseZip(t, archive, payload)
	rel := &githubRelease{
		TagName:     tag,
		PublishedAt: date,
		Assets:      []githubAsset{{Name: target.Asset, Size: 4096}},
	}
	if err := stageJukaHubArchive(context.Background(), rel, archive, target.Asset); err != nil {
		t.Fatalf("stageJukaHubArchive(%s): %v", tag, err)
	}
	staging, err := stagingDirFor(tag)
	if err != nil {
		t.Fatalf("staging dir: %v", err)
	}
	bin := findStagedBinary(staging)
	if bin == "" {
		t.Fatalf("staging tree for %s holds no JukaHub", tag)
	}
	staged, err := stagedInstallFiles(filepath.Dir(bin), f.exeDir)
	if err != nil {
		t.Fatalf("stagedInstallFiles: %v", err)
	}
	if got := stagedTag(t); got != tag {
		t.Fatalf("staged tag = %q, want %q", got, tag)
	}

	prevLaunch := swapHelperLaunch
	swapHelperLaunch = func(script string) error { return runSwapScriptNow(t, script) }
	t.Cleanup(func() {
		swapHelperLaunch = prevLaunch
		appRestartRequested.Store(false)
	})
	if err := swapInstallFiles(tag, staged, staging, filepath.Join(f.exeDir, f.exe), uhistReasonForce); err != nil {
		t.Fatalf("swapInstallFiles(%s): %v", tag, err)
	}
}

// forceSwapNextStart settles what a restart settles: the committed swap becomes
// a saved version, and the release the installation now carries is the
// installed one (confirmAppliedUpdate, whose stamp read the test points at the
// fake installation instead of the test binary).
func forceSwapNextStart(t *testing.T, f forceSwapInstall) {
	t.Helper()
	uhistAdoptCommittedSwaps()
	stamp := readReleaseInfoFromDir(f.exeDir)
	if stamp.Tag == "" {
		t.Fatal("the installation carries no release stamp after the swap")
	}
	patchStateMu.Lock()
	patchState.InstalledReleaseTag, patchState.InstalledReleaseAt = stamp.Tag, stamp.Date
	patchStateMu.Unlock()
}

// uhistTestEntry finds a saved version by tag.
func uhistTestEntry(t *testing.T, tag string) (uhistEntry, bool) {
	t.Helper()
	entries, _ := uhistEntriesSnapshot()
	for _, e := range entries {
		if strings.EqualFold(e.Tag, tag) {
			return e, true
		}
	}
	return uhistEntry{}, false
}

func TestForcedDowngradeThroughStageSwapAndNextStart(t *testing.T) {
	const (
		oldTag, oldDate           = "JukaHub-20261017211513", "2026-10-17T21:15:14Z"
		newerTag, newerDate       = "JukaHub-20261130000000", "2026-11-30T00:00:00Z"
		flagshipTag, flagshipDate = "JukaHub-20261201020112", "2026-12-01T02:01:12Z"
	)
	f := newForceSwapInstall(t, newerTag, newerDate)
	forceSwapRelease(t, f, oldTag, oldDate, map[string]string{
		releaseExecutableName(): string(upchTestExecutable(runtime.GOARCH)),
		"release-marker.txt":    "downgraded build",
	})

	// The real script replaced the installation's files and committed its
	// journal: the program now carries the older release's stamp.
	if got := readReleaseInfoFromDir(f.exeDir).Tag; got != oldTag {
		t.Fatalf("installed stamp = %q after the forced downgrade, want %q", got, oldTag)
	}
	if got := readFile(t, filepath.Join(f.exeDir, "release-marker.txt")); got != "downgraded build" {
		t.Fatalf("installed file = %q, want the older release's copy", got)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "journals")); err != nil {
		t.Fatalf("the swap left no journal folder: %v", err)
	}

	forceSwapNextStart(t, f)

	// The build the step back replaced is on the not-again list, which is how
	// the update check, the day-out install and the cache all read it.
	if got := uhistReadState(filepath.Join(f.dir, "versions")).SkipTag; got != newerTag {
		t.Fatalf("skip = %q after a forced downgrade, want the replaced build %q", got, newerTag)
	}
	if !uhistSkipped(newerTag) {
		t.Fatalf("%s is still offered after being replaced by a forced downgrade", newerTag)
	}
	e, ok := uhistTestEntry(t, newerTag)
	if !ok {
		t.Fatalf("the replaced build was not kept in Version history: %+v", uhistCache.entries)
	}
	if e.Reason != uhistReasonForce || e.ReplacedBy != oldTag {
		t.Fatalf("history entry = %+v, want reason %q replaced by %q", e, uhistReasonForce, oldTag)
	}

	// What the update check would do on the next start.
	replaced := &githubRelease{TagName: newerTag, PublishedAt: newerDate}
	if releaseIsNewerThanInstalled(replaced) {
		t.Fatal("the update check offers the build the user just left")
	}
	flagship := &githubRelease{TagName: flagshipTag, PublishedAt: flagshipDate}
	if !releaseIsNewerThanInstalled(flagship) {
		t.Fatal("a release published after the one left behind is no longer offered")
	}
	// A cached copy of the replaced build must not install by itself either
	// (the day-out rule installs a ready cache entry while charging).
	upchState.mu.Lock()
	upchState.entries = []upchEntry{{Tag: newerTag, PublishedAt: newerDate, Size: 4096}}
	upchState.mu.Unlock()
	if e, ok := upchBestReady(); ok {
		t.Fatalf("the update cache offers %s after the forced downgrade", e.Tag)
	}
}

func TestForcedReinstallOfTheSameRelease(t *testing.T) {
	const (
		tag, date                 = "JukaHub-20261120000000", "2026-11-20T00:00:00Z"
		flagshipTag, flagshipDate = "JukaHub-20261201020112", "2026-12-01T02:01:12Z"
	)
	f := newForceSwapInstall(t, tag, date)
	forceSwapRelease(t, f, tag, date, map[string]string{
		releaseExecutableName(): string(upchTestExecutable(runtime.GOARCH)),
		"release-marker.txt":    "reinstalled build",
	})
	if got := readFile(t, filepath.Join(f.exeDir, "release-marker.txt")); got != "reinstalled build" {
		t.Fatalf("installed file = %q, want the release's copy", got)
	}

	forceSwapNextStart(t, f)

	// Nothing is suppressed: the release installed by force is the installed
	// one, and the update check still offers what is newer.
	if got := uhistReadState(filepath.Join(f.dir, "versions")).SkipTag; got != "" {
		t.Fatalf("a same-version forced install suppressed %q", got)
	}
	if releaseIsNewerThanInstalled(&githubRelease{TagName: tag, PublishedAt: date}) {
		t.Fatal("the installed release reads as an update")
	}
	if !releaseIsNewerThanInstalled(&githubRelease{TagName: flagshipTag, PublishedAt: flagshipDate}) {
		t.Fatal("a newer release stopped being offered after a reinstall")
	}
}

func TestForcedInstallOfANewerReleaseWhileAnOlderIsLoaded(t *testing.T) {
	const (
		oldTag, oldDate           = "JukaHub-20261017000000", "2026-10-17T00:00:00Z"
		newTag, newDate           = "JukaHub-20261120000000", "2026-11-20T00:00:00Z"
		flagshipTag, flagshipDate = "JukaHub-20261201020112", "2026-12-01T02:01:12Z"
	)
	f := newForceSwapInstall(t, oldTag, oldDate)
	// A skip left behind by an earlier rollback must not survive a release
	// that was installed on purpose going forward.
	vdir, err := uhistDir()
	if err != nil {
		t.Fatalf("version history dir: %v", err)
	}
	uhistWriteState(vdir, uhistStateFile{SkipTag: "JukaHub-20261125000000"})

	forceSwapRelease(t, f, newTag, newDate, map[string]string{
		releaseExecutableName(): string(upchTestExecutable(runtime.GOARCH)),
		"release-marker.txt":    "newer build",
	})
	if got := readReleaseInfoFromDir(f.exeDir).Tag; got != newTag {
		t.Fatalf("installed stamp = %q, want %q", got, newTag)
	}

	forceSwapNextStart(t, f)

	if got := uhistReadState(vdir).SkipTag; got != "" {
		t.Fatalf("skip = %q after a forward forced install, want it cleared", got)
	}
	if releaseIsNewerThanInstalled(&githubRelease{TagName: oldTag, PublishedAt: oldDate}) {
		t.Fatal("the older build the install replaced is offered back")
	}
	if !releaseIsNewerThanInstalled(&githubRelease{TagName: flagshipTag, PublishedAt: flagshipDate}) {
		t.Fatal("a release newer than the installed one is not offered")
	}
	if e, ok := uhistTestEntry(t, oldTag); !ok || e.ReplacedBy != newTag {
		t.Fatalf("history entry for the replaced build = %+v, %v", e, ok)
	}
}
