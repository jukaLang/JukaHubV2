package main

// autoupdate_test.go covers the release-stamp parsing and the staged-file
// planning used by the automatic updater. Everything runs on temporary
// directories; no network and no real installation is touched.

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReleaseTimeFromTag(t *testing.T) {
	got, ok := releaseTimeFromTag("JukaHub-20261017120000")
	if !ok {
		t.Fatal("expected the workflow tag to parse")
	}
	want := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("releaseTimeFromTag = %s, want %s", got, want)
	}
	for _, bad := range []string{"", "v1.2.3", "JukaHub-latest", "JukaHub-2026"} {
		if _, ok := releaseTimeFromTag(bad); ok {
			t.Errorf("tag %q must not parse as a release time", bad)
		}
	}
}

func TestInstalledBuildDateAndNewerRelease(t *testing.T) {
	old := buildDate
	buildDate = "2026-10-17"
	defer func() { buildDate = old }()

	if got := installedBuildDate(); got != "2026-10-17" {
		t.Fatalf("installedBuildDate = %q, want the build stamp", got)
	}
	if releaseIsNewerThanInstalled(&githubRelease{TagName: "JukaHub-20261017090000"}) {
		t.Error("a same-day release before the build must not be newer")
	}
	if !releaseIsNewerThanInstalled(&githubRelease{TagName: "JukaHub-20261018120000"}) {
		t.Error("a later release must be newer")
	}
	if releaseIsNewerThanInstalled(&githubRelease{TagName: "not-a-release"}) {
		t.Error("a release without a timestamp must never trigger an update")
	}
}

// A compile stamp with a time is compared at full precision, so a release
// published later on the same day is still offered.
func TestBuildTimeStampedUpdateDecision(t *testing.T) {
	oldTime, oldDate := buildTime, buildDate
	buildTime, buildDate = "2026-10-17T09:00:00Z", "2026-10-17"
	defer func() { buildTime, buildDate = oldTime, oldDate }()

	after := &githubRelease{TagName: "JukaHub-20261017120000", PublishedAt: "2026-10-17T12:00:00Z"}
	if !releaseIsNewerThanInstalled(after) {
		t.Fatal("a release published after the compile time must be newer")
	}
	if got := installedBuildTimeLabel(); got != "2026-10-17 09:00 UTC" {
		t.Fatalf("installedBuildTimeLabel = %q, want the compile time", got)
	}

	buildTime = "2026-10-17T23:00:00Z"
	if releaseIsNewerThanInstalled(after) {
		t.Fatal("a release published before the compile time must not be newer")
	}
}

// The release a build was installed from is never offered as its own update.
// Its stamp is the packaging time, earlier than GitHub's published_at, so the
// clock comparison alone called a fresh install out of date.
func TestOwnReleaseIsNotNewer(t *testing.T) {
	patchStateMu.Lock()
	prevTag, prevAt, prevAvail := patchState.InstalledReleaseTag, patchState.InstalledReleaseAt, patchState.AvailableUpdateTag
	patchState.InstalledReleaseTag = "JukaHub-20261019120000"
	patchState.InstalledReleaseAt = "2026-10-19T11:58:00Z" // packaged
	patchStateMu.Unlock()
	t.Cleanup(func() {
		patchStateMu.Lock()
		patchState.InstalledReleaseTag, patchState.InstalledReleaseAt, patchState.AvailableUpdateTag = prevTag, prevAt, prevAvail
		patchStateMu.Unlock()
	})

	own := &githubRelease{TagName: "JukaHub-20261019120000", PublishedAt: "2026-10-19T12:06:00Z"}
	if releaseIsNewerThanInstalled(own) {
		t.Fatal("the installed release was offered as an update to itself")
	}
	next := &githubRelease{TagName: "JukaHub-20261020120000", PublishedAt: "2026-10-20T12:06:00Z"}
	if !releaseIsNewerThanInstalled(next) {
		t.Fatal("a later release must still be offered")
	}

	patchStateMu.Lock()
	patchState.AvailableUpdateTag = own.TagName
	patchStateMu.Unlock()
	if !advertisedUpdateIsStale() {
		t.Fatal("an advertisement for the installed release must read as stale")
	}
}

// The automatic check only advertises a release: it must not download, stage
// or replace anything before the user confirms in the Patch scene.
func TestAvailableUpdateIsAdvertisedWithoutStaging(t *testing.T) {
	patchStateMu.Lock()
	prev := *patchState
	patchStateMu.Unlock()
	t.Cleanup(func() {
		patchStateMu.Lock()
		*patchState = prev
		patchStateMu.Unlock()
	})

	rel := &githubRelease{TagName: "JukaHub-20261018120000", PublishedAt: "2026-10-18T12:00:00Z"}
	markUpdateAvailable(rel)

	if got := availableUpdateTag(); got != rel.TagName {
		t.Fatalf("availableUpdateTag = %q, want %q", got, rel.TagName)
	}
	if got := availableUpdateLabel(); got != "2026-10-18" {
		t.Fatalf("availableUpdateLabel = %q", got)
	}
	patchStateMu.Lock()
	staged := patchState.LastUpdateVer
	patchStateMu.Unlock()
	if staged != "" {
		t.Fatalf("an available release was staged without confirmation (%q)", staged)
	}

	found := false
	for _, a := range patchActions() {
		if a.ID == "install" {
			found = true
		}
	}
	if !found {
		t.Fatal("Patch does not offer an install action for the advertised release")
	}

	clearAvailableUpdate()
	if availableUpdateTag() != "" {
		t.Fatal("clearAvailableUpdate left the tag behind")
	}
	markUpdateAvailable(&githubRelease{TagName: "cores-aarch64", PublishedAt: "2026-11-20T05:00:00Z"})
	if availableUpdateTag() != "" {
		t.Fatal("a RetroArch core release was advertised as a JukaHub update")
	}
	for _, a := range patchActions() {
		if a.ID == "install" {
			t.Fatal("install action still offered after the release was cleared")
		}
	}
}

func TestStagedInstallFilesOrdersReleaseStampLast(t *testing.T) {
	root := t.TempDir()
	exe := "JukaHub"
	if runtime.GOOS == "windows" {
		exe = "JukaHub.exe"
	}
	for _, name := range []string{exe, "Inter-Regular.ttf", releaseInfoFileName} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dest := t.TempDir()
	files, err := stagedInstallFiles(root, dest)
	if err != nil {
		t.Fatalf("stagedInstallFiles: %v", err)
	}
	if len(files) != 3 {
		t.Fatalf("got %d files, want 3", len(files))
	}
	if files[len(files)-1].Name != releaseInfoFileName {
		t.Fatalf("release stamp must be copied last, got order %v", files)
	}
	for _, f := range files {
		if filepath.Dir(f.Dest) != dest {
			t.Errorf("destination %q is outside the executable directory", f.Dest)
		}
	}
}

func TestStagedInstallFilesRejectsEmptyTree(t *testing.T) {
	if _, err := stagedInstallFiles(t.TempDir(), t.TempDir()); err == nil {
		t.Fatal("an empty staged tree must be rejected")
	}
}

// TestAppUpdateKeepsInstalledTools is the updater contract for required/: an
// app update may ship a placeholder tool folder, but the tools already on the
// device (yt-dlp, ffmpeg, ...) must survive the swap untouched.
func TestAppUpdateKeepsInstalledTools(t *testing.T) {
	exe := "JukaHub"
	if runtime.GOOS == "windows" {
		exe = "JukaHub.exe"
	}
	staged := t.TempDir()
	install := t.TempDir()

	write := func(dir, rel, body string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}

	// The release carries its own copies of the tools (a placeholder set that
	// must not replace what the device already downloaded).
	write(staged, exe, "new-binary", 0o755)
	write(staged, releaseInfoFileName, `{"tag":"JukaHub-20261018120000"}`, 0o644)
	write(staged, "required/yt-dlp", "archive-ytdlp", 0o755)
	write(staged, "required/ffmpeg", "archive-ffmpeg", 0o755)
	write(staged, "androidrt/loader", "android-loader", 0o755)
	write(staged, "androidrt/props.txt.example", "android-props", 0o644)

	write(install, exe, "old-binary", 0o755)
	write(install, "required/yt-dlp", "installed-ytdlp", 0o755)
	write(install, "required/ffmpeg", "installed-ffmpeg", 0o755)
	write(install, "required/local-tool", "installed-local", 0o755)

	files, err := stagedInstallFiles(staged, install)
	if err != nil {
		t.Fatalf("stagedInstallFiles: %v", err)
	}
	if len(files) != 4 {
		t.Fatalf("planned %d files, want the binary, AndroidRT and release stamp: %v", len(files), files)
	}
	for _, f := range files {
		if isPreservedInstallPath(f.Name) {
			t.Fatalf("update plans to overwrite %q inside %s/", f.Name, preservedInstallDir)
		}
	}

	// Run the real swap helper (minus its relaunch) so the test covers the
	// same copy path the device uses.
	journal := filepath.Join(t.TempDir(), "journal.json")
	if err := os.WriteFile(journal, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "apply-update")
	if runtime.GOOS == "windows" {
		script += ".bat"
	}
	if err := writeSwapScript(script, filepath.Join(install, exe), files, journal, 0); err != nil {
		t.Fatalf("writeSwapScript: %v", err)
	}
	data, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	sep := "\n"
	if runtime.GOOS == "windows" {
		sep = "\r\n"
	}
	// Neutralise the relaunch instead of deleting its lines: the POSIX helper
	// wraps it in an if/fi, so dropping lines would leave a broken script.
	// `true` swallows the arguments, and `rem` comments out the .bat command.
	var kept []string
	for _, line := range strings.Split(string(data), sep) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "start ") ||
			trimmed == "sleep 2" || strings.HasPrefix(trimmed, "ping -n 3 ") {
			continue
		}
		line = strings.ReplaceAll(line, "nohup ", "true ")
		kept = append(kept, line)
	}
	if err := os.WriteFile(script, []byte(strings.Join(kept, sep)), 0o700); err != nil {
		t.Fatal(err)
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = hiddenCommand("cmd", "/c", script)
	} else if sh, lookErr := exec.LookPath("sh"); lookErr == nil {
		cmd = hiddenCommand(sh, script)
	} else {
		cmd = hiddenCommand(script)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("swap helper failed: %v\n%s", err, out)
	}

	for rel, want := range map[string]string{
		exe:                           "new-binary",
		"androidrt/loader":            "android-loader",
		"androidrt/props.txt.example": "android-props",
		"required/yt-dlp":             "installed-ytdlp",
		"required/ffmpeg":             "installed-ffmpeg",
		"required/local-tool":         "installed-local",
		releaseInfoFileName:           `{"tag":"JukaHub-20261018120000"}`,
	} {
		got, err := os.ReadFile(filepath.Join(install, filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", rel, got, err, want)
		}
	}
}

// TestSwapScriptReplacesFiles executes the generated Windows helper against a
// throwaway installation. The relaunch line is removed so the test never
// starts a real JukaHub process.
func TestSwapScriptReplacesFiles(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the generated helper is a .bat on Windows")
	}
	dir := t.TempDir()
	staged := filepath.Join(dir, "staged")
	install := filepath.Join(dir, "install")
	for _, d := range []string{staged, install} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(staged, "JukaHub.exe", "new-binary")
	write(staged, "SDL2.dll", "new-dll")
	write(staged, releaseInfoFileName, `{"tag":"JukaHub-20261017120000"}`)
	write(install, "JukaHub.exe", "old-binary")
	write(install, "SDL2.dll", "old-dll")

	journal := filepath.Join(dir, "journal.json")
	write(dir, "journal.json", "{}")

	files, err := stagedInstallFiles(staged, install)
	if err != nil {
		t.Fatalf("stagedInstallFiles: %v", err)
	}
	script := filepath.Join(dir, "apply-update.bat")
	if err := writeSwapScript(script, filepath.Join(install, "JukaHub.exe"), files, journal, 0); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	// Drop the relaunch line and the helper's two-second wait for the old
	// process to exit (there is none here).
	var kept []string
	for _, line := range strings.Split(string(data), "\r\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "start ") || strings.HasPrefix(trimmed, "ping -n 3 ") {
			continue
		}
		kept = append(kept, line)
	}
	if err := os.WriteFile(script, []byte(strings.Join(kept, "\r\n")), 0o700); err != nil {
		t.Fatal(err)
	}

	if out, err := hiddenCommand("cmd", "/c", script).CombinedOutput(); err != nil {
		t.Fatalf("swap helper failed: %v\n%s", err, out)
	}
	for name, want := range map[string]string{
		"JukaHub.exe":       "new-binary",
		"SDL2.dll":          "new-dll",
		releaseInfoFileName: `{"tag":"JukaHub-20261017120000"}`,
	} {
		data, err := os.ReadFile(filepath.Join(install, name))
		if err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", name, data, err, want)
		}
	}
	if _, err := os.Stat(journal); !os.IsNotExist(err) {
		t.Error("journal must be removed after a successful swap")
	}
}

func TestWriteSwapScriptIncludesEveryFile(t *testing.T) {
	dir := t.TempDir()
	files := []stagedInstallFile{
		{Src: filepath.Join(dir, "a.txt"), Name: "a.txt", Dest: filepath.Join(dir, "out", "a.txt")},
		{Src: filepath.Join(dir, "JukaHub"), Name: "JukaHub", Dest: filepath.Join(dir, "out", "JukaHub")},
	}
	script := filepath.Join(dir, "apply-update")
	if err := writeSwapScript(script, filepath.Join(dir, "out", "JukaHub"), files, filepath.Join(dir, "journal.json"), 0); err != nil {
		t.Fatalf("writeSwapScript: %v", err)
	}
	data, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	for _, want := range []string{"a.txt", "JukaHub", "journal.json"} {
		if !strings.Contains(body, want) {
			t.Errorf("swap script does not mention %q", want)
		}
	}
	if runtime.GOOS != "windows" && !strings.HasPrefix(body, "#!/bin/sh") {
		t.Error("POSIX helper must be a shell script")
	}
}

// TestAutoUpdateCheckDue pins the throttle: only a recent, sane, past stamp
// may suppress a check, so a device with a reset clock still checks.
func TestAutoUpdateCheckDue(t *testing.T) {
	now := time.Date(2026, 10, 18, 16, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		last string
		want bool
	}{
		{"missing stamp checks", "", true},
		{"garbled stamp checks", "not-a-time", true},
		{"recent past stamp suppresses", now.Add(-10 * time.Minute).Format(time.RFC3339), false},
		{"stale past stamp checks", now.Add(-2 * time.Hour).Format(time.RFC3339), true},
		{"future stamp (clock rolled back) checks", now.Add(3 * time.Hour).Format(time.RFC3339), true},
		{"pre-sane clock stamp checks", "2001-01-01T00:00:00Z", true},
	}
	for _, tc := range cases {
		if got := autoUpdateCheckDue(tc.last, now); got != tc.want {
			t.Errorf("%s: autoUpdateCheckDue(%q) = %v, want %v", tc.name, tc.last, got, tc.want)
		}
	}
}

// TestAutoUpdateLaunchDue pins the check a launch runs: a stamp from an earlier
// launch no longer hides a release published since, while a check from minutes
// ago still guards a crash-restart loop.
func TestAutoUpdateLaunchDue(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		last string
		want bool
	}{
		{"missing stamp checks", "", true},
		{"garbled stamp checks", "not-a-time", true},
		{"a stamp from an earlier launch checks", now.Add(-3 * time.Hour).Format(time.RFC3339), true},
		{"a check this launch already ran waits", now.Add(-2 * time.Minute).Format(time.RFC3339), false},
		{"future stamp (clock rolled back) checks", now.Add(3 * time.Hour).Format(time.RFC3339), true},
		{"pre-sane clock stamp checks", "2001-01-01T00:00:00Z", true},
	}
	for _, tc := range cases {
		if got := autoUpdateLaunchDue(tc.last, now); got != tc.want {
			t.Errorf("%s: autoUpdateLaunchDue(%q) = %v, want %v", tc.name, tc.last, got, tc.want)
		}
	}
}

// TestAutoUpdateNextWait pins the pace after a check: the interval after one
// that answered, a short retry while another Patch operation owns the device,
// and a back-off that reaches the interval when the network is down.
func TestAutoUpdateNextWait(t *testing.T) {
	if got := autoUpdateNextWait(nil, 0); got != autoUpdateCheckInterval {
		t.Errorf("after a check that answered = %v, want %v", got, autoUpdateCheckInterval)
	}
	if got := autoUpdateNextWait(errAutoUpdateInProgress, 3); got != autoUpdateBusyRetry {
		t.Errorf("busy retry = %v, want %v", got, autoUpdateBusyRetry)
	}
	if got := autoUpdateNextWait(context.DeadlineExceeded, 1); got != autoUpdateRetryStep {
		t.Errorf("first failed check = %v, want %v", got, autoUpdateRetryStep)
	}
	if got := autoUpdateNextWait(context.DeadlineExceeded, 3); got != 3*autoUpdateRetryStep {
		t.Errorf("third failed check = %v, want %v", got, 3*autoUpdateRetryStep)
	}
	if got := autoUpdateNextWait(context.DeadlineExceeded, 99); got != autoUpdateCheckInterval {
		t.Errorf("a long outage = %v, want the interval %v", got, autoUpdateCheckInterval)
	}
}

// TestReleaseAssetDigest pins the release archive checksum: only a well-formed
// sha256 digest is used, and anything else leaves the download unverified
// instead of rejecting a release the API described differently.
func TestReleaseAssetDigest(t *testing.T) {
	sum := "48ed6fb51883a9aa82c3875a0e87744354bdfd4d8cc6de80004d28d3ded0fa24"
	cases := []struct {
		name, digest, want string
	}{
		{"sha256 is used", "sha256:" + sum, sum},
		{"upper-case hex is normalised", "SHA256:" + strings.ToUpper(sum), sum},
		{"surrounding space is ignored", "  sha256:" + sum + "\n", sum},
		{"missing digest", "", ""},
		{"another algorithm", "sha512:" + sum, ""},
		{"truncated hash", "sha256:abc123", ""},
		{"non-hex hash", "sha256:" + sum[:63] + "z", ""},
		{"bare hash without algorithm", sum, ""},
	}
	for _, tc := range cases {
		if got := releaseAssetDigest(tc.digest); got != tc.want {
			t.Errorf("%s: releaseAssetDigest(%q) = %q, want %q", tc.name, tc.digest, got, tc.want)
		}
	}
}

// The Beta channel's pick: the repository's rolling emulator releases
// (cores-aarch64, ppsspp-tg5040) are never a JukaHub update, however new.
func TestPickNewestJukaHubReleaseSkipsEmulatorReleases(t *testing.T) {
	list := []githubReleaseListed{
		{githubRelease: githubRelease{TagName: "cores-aarch64", PublishedAt: "2026-11-20T05:00:00Z"}},
		{githubRelease: githubRelease{TagName: "ppsspp-tg5040", PublishedAt: "2026-11-19T06:00:00Z"}},
		{githubRelease: githubRelease{TagName: "JukaHub-20261118120000", PublishedAt: "2026-11-18T12:00:00Z"}},
		{githubRelease: githubRelease{TagName: "v1.4.0-beta.1", PublishedAt: "2026-11-17T12:00:00Z"}},
	}
	rel, ok := pickJukaHubRelease(list, true)
	if !ok || rel.TagName != "JukaHub-20261118120000" {
		t.Fatalf("picked %+v, %v; want the JukaHub build", rel, ok)
	}
	for tag, want := range map[string]bool{"JukaHub-1": true, "JukaGUI-2": true, "v1.2.3": true, "cores-aarch64": false, "ppsspp-tg5040": false, "": false, "v": false, "vx": false} {
		if got := jukaHubReleaseTag(tag); got != want {
			t.Errorf("jukaHubReleaseTag(%q) = %v, want %v", tag, got, want)
		}
	}
}

func TestStableUpdateSkipsRollingCoresAndPrereleases(t *testing.T) {
	list := []githubReleaseListed{
		{githubRelease: githubRelease{TagName: "cores-aarch64", Name: "RetroArch cores for TrimUI (aarch64, glibc 2.31)", PublishedAt: "2026-11-20T05:00:00Z"}},
		{githubRelease: githubRelease{TagName: "v1.5.0-beta.1", PublishedAt: "2026-11-19T05:00:00Z", Prerelease: true}},
		{githubRelease: githubRelease{TagName: "JukaHub-20261118120000", PublishedAt: "2026-11-18T12:00:00Z"}},
		{githubRelease: githubRelease{TagName: "JukaHub-20261120120000", PublishedAt: "2026-11-20T12:00:00Z"}, Draft: true},
	}
	rel, ok := pickJukaHubRelease(list, false)
	if !ok || rel.TagName != "JukaHub-20261118120000" {
		t.Fatalf("stable picked %+v, %v; want the published app release", rel, ok)
	}
	if releaseIsNewerThanInstalled(&list[0].githubRelease) {
		t.Fatal("a newer RetroArch core release was treated as a JukaHub app update")
	}
}

func TestStageRejectsRetroArchCoreRelease(t *testing.T) {
	err := StageJukaHubUpdate(context.Background(), nil, &githubRelease{TagName: "cores-aarch64"})
	if err == nil || !strings.Contains(err.Error(), "not a JukaHub app release") {
		t.Fatalf("staging a cores release: %v", err)
	}
}

// When GitHub's API is out of lookups the latest-release page's redirect names
// the release: only a JukaHub tag of this repository, on github.com over
// HTTPS, is taken from it. Only an exhausted limit gets the limit's note.
func TestLatestReleasePageAndLimitNote(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"https://github.com/jukaLang/JukaHubV2/releases/tag/JukaHub-20261121021530", "JukaHub-20261121021530"},
		{"https://github.com/jukalang/jukahubv2/releases/tag/v1.2.3", "v1.2.3"},
		{"https://github.com/jukaLang/JukaHubV2/releases/tag/cores-aarch64", ""},
		{"https://github.com/jukaLang/JukaHubV2/releases", ""},
		{"https://github.com/someone/JukaHubV2/releases/tag/JukaHub-20261121021530", ""},
		{"http://github.com/jukaLang/JukaHubV2/releases/tag/JukaHub-20261121021530", ""},
		{"https://example.com/jukaLang/JukaHubV2/releases/tag/JukaHub-1", ""},
		{"https://github.com/jukaLang/JukaHubV2/releases/tag/JukaHub-1%2F..%2Fx", ""},
	} {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := jukaHubTagFromReleasePage(u)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("jukaHubTagFromReleasePage(%s) = %q, %v; want %q", tc.raw, got, ok, tc.want)
		}
	}
	req := &http.Request{URL: &url.URL{Scheme: "https", Host: "api.github.com", Path: "/repos/jukaLang/JukaHubV2/releases"}}
	now := time.Unix(1800000000, 0)
	limited := &http.Response{StatusCode: http.StatusForbidden, Request: req, Header: http.Header{}}
	limited.Header.Set("X-RateLimit-Remaining", "0")
	limited.Header.Set("X-RateLimit-Reset", "1800000600")
	if note := githubLimitNote(limited, now); !strings.Contains(note, "used up") || !strings.Contains(note, "resets at") {
		t.Errorf("an exhausted limit got the note %q", note)
	}
	left := &http.Response{StatusCode: http.StatusForbidden, Request: req, Header: http.Header{}}
	left.Header.Set("X-RateLimit-Remaining", "12")
	if note := githubLimitNote(left, now); note != "" {
		t.Errorf("a 403 with lookups left got the note %q", note)
	}
}

// An update is refused only below 10% battery while not charging. A full
// charge level used to stop the install at 30%, which blocked updates the
// user had asked for.
func TestUpdateBatteryGateStopsBelowTenPercent(t *testing.T) {
	oldPct, oldChg := updateBatteryPercent, updateBatteryCharging
	t.Cleanup(func() { updateBatteryPercent, updateBatteryCharging = oldPct, oldChg })
	pct, charging := 9, false
	updateBatteryPercent = func() int { return pct }
	updateBatteryCharging = func() bool { return charging }
	if err := updateBatteryGate(); err == nil {
		t.Fatal("9% on battery must refuse the update")
	}
	pct = 10
	if err := updateBatteryGate(); err != nil {
		t.Fatalf("10%% on battery must allow the update: %v", err)
	}
	pct = 9
	charging = true
	if err := updateBatteryGate(); err != nil {
		t.Fatalf("9%% while charging must allow the update: %v", err)
	}
	pct, charging = -1, false
	if err := updateBatteryGate(); err != nil {
		t.Fatalf("an unknown battery level must allow the update: %v", err)
	}
}
