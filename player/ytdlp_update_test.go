package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseYtDlpVersion(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"2026.10.26", "2026.10.26", true},
		{"2026.10.26\n", "2026.10.26", true},
		{"2026.11.04.232659", "2026.11.04", true},
		{"stable@2026.08.19", "2026.08.19", true},
		{"nightly@2026.11.04.232659 from yt-dlp/yt-dlp-nightly-builds", "2026.11.04", true},
		{"v2026.07.04", "2026.07.04", true},
		{"", "", false},
		{"Unknown", "", false},
		{"2026.13.01", "", false},
		{"1.65.4", "", false},
	}
	for _, c := range cases {
		v, ok := parseYtDlpVersion(c.in)
		if ok != c.ok {
			t.Errorf("parseYtDlpVersion(%q) ok = %v, want %v", c.in, ok, c.ok)
			continue
		}
		if ok && v.String() != c.want {
			t.Errorf("parseYtDlpVersion(%q) = %s, want %s", c.in, v, c.want)
		}
	}
}

func TestYtDlpVersionNewer(t *testing.T) {
	a, _ := parseYtDlpVersion("2026.08.19")
	b, _ := parseYtDlpVersion("2026.10.26")
	if !b.newerThan(a) || a.newerThan(b) || a.newerThan(a) {
		t.Fatal("release dates compare wrongly")
	}
}

func TestYtDlpAgeDue(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	if !ytdlpAgeDue("2026.07.04", time.Time{}, now) {
		t.Error("a July release is due in November")
	}
	if ytdlpAgeDue("2026.11.04", time.Time{}, now) {
		t.Error("a five-day-old release is not due")
	}
	// Unknown version: the binary's install time stands in.
	if !ytdlpAgeDue("", now.Add(-30*24*time.Hour), now) {
		t.Error("a binary written a month ago is due")
	}
	if ytdlpAgeDue("", now.Add(-time.Hour), now) {
		t.Error("a binary written an hour ago is not due")
	}
	if ytdlpAgeDue("", time.Time{}, now) {
		t.Error("nothing known must not count as due")
	}
}

func TestYtDlpUpdateNeeded(t *testing.T) {
	published := time.Date(2026, 10, 26, 22, 25, 0, 0, time.UTC)
	if !ytdlpUpdateNeeded("2026.10.26", published, "2026.07.04", time.Time{}) {
		t.Error("an older install needs the update")
	}
	if ytdlpUpdateNeeded("2026.10.26", published, "2026.10.26", time.Time{}) {
		t.Error("the same release needs no update")
	}
	if ytdlpUpdateNeeded("2026.10.26", published, "2026.11.04.232659", time.Time{}) {
		t.Error("a newer nightly needs no update")
	}
	// Unknown installed version: compare the install time with the release.
	if !ytdlpUpdateNeeded("2026.10.26", published, "", published.Add(-48*time.Hour)) {
		t.Error("a binary written before the release needs it")
	}
	if ytdlpUpdateNeeded("2026.10.26", published, "", published.Add(48*time.Hour)) {
		t.Error("a binary written after the release is that release or newer")
	}
	if ytdlpUpdateNeeded("2026.10.26", published, "", time.Time{}) {
		t.Error("nothing to compare must never mean download")
	}
}

// The release's checksum list is read the way the toolbox reads it.
func TestYtDlpFirstInstallNeedsPublishedChecksum(t *testing.T) {
	_, err := ytdlpVerifyReleaseChecksum(context.Background(), ytdlpRelease{tag: "2026.11.01"}, "yt-dlp.exe", "not-read-without-a-checksum")
	if err == nil || !strings.Contains(err.Error(), "publishes no") {
		t.Fatalf("a release without SHA2-256SUMS must be refused, got %v", err)
	}
}

func TestYtDlpChecksumListMatches(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	list := sum + "  yt-dlp_linux_aarch64\n" + strings.Repeat("cd", 32) + "  yt-dlp.exe\n"
	ok, err := toolboxMatchChecksum(sum, list, "yt-dlp_linux_aarch64", false)
	if err != nil || !ok {
		t.Fatalf("matching hash: ok=%v err=%v", ok, err)
	}
	if _, err := toolboxMatchChecksum(sum, list, "yt-dlp.exe", false); err == nil {
		t.Fatal("a different hash must fail")
	}
}

func TestYtDlpReplaceBinary(t *testing.T) {
	dir := t.TempDir()
	target := dir + string(os.PathSeparator) + "yt-dlp"
	staged := dir + string(os.PathSeparator) + ".yt-dlp-1.part"
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	backup, err := ytdlpReplaceBinary(staged, target)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "new" {
		t.Fatalf("target holds %q (%v), want the new binary", data, err)
	}
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Error("the staged file is still there")
	}
	// The replaced copy is kept, one generation, and a rollback puts it back.
	if backup != target+ytdlpBackupSuffix {
		t.Fatalf("backup = %q, want %q", backup, target+ytdlpBackupSuffix)
	}
	if old, err := os.ReadFile(backup); err != nil || string(old) != "old" {
		t.Fatalf("backup holds %q (%v), want the old binary", old, err)
	}
	if err := ytdlpRollback(backup, target); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "old" {
		t.Fatalf("after rollback target holds %q (%v), want the old binary", data, err)
	}
	if err := ytdlpRollback("", target); err == nil {
		t.Error("a rollback with no copy kept must fail")
	}
}

// With nothing installed there is nothing to keep: the new copy just lands.
func TestYtDlpReplaceBinaryFirstInstall(t *testing.T) {
	dir := t.TempDir()
	target := dir + string(os.PathSeparator) + "yt-dlp"
	staged := dir + string(os.PathSeparator) + ".yt-dlp-2.part"
	if err := os.WriteFile(staged, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	backup, err := ytdlpReplaceBinary(staged, target)
	if err != nil || backup != "" {
		t.Fatalf("replace = %q, %v; want no backup and no error", backup, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "new" {
		t.Fatalf("target holds %q (%v)", data, err)
	}
}

// Only a clear failure condemns a release.
func TestClassifyYtDlpProbe(t *testing.T) {
	exitErr := errors.New("exit status 1")
	cases := []struct {
		name     string
		stderr   string
		err      error
		timedOut bool
		want     ytdlpProbeResult
	}{
		{"ran", "", nil, false, ytdlpProbeOK},
		{"timed out on a slow card", "", errors.New("signal: killed"), true, ytdlpProbeInconclusive},
		{"unpack failed", "[PYI-77:ERROR] Failed to extract libpython3.12.so: decompression resulted in return code -1", exitErr, false, ytdlpProbeInconclusive},
		{"c library too old", "./yt-dlp: /lib/libc.so.6: version `GLIBC_2.39' not found (required by ./yt-dlp)", exitErr, false, ytdlpProbeBroken},
		// The bootloader's flavour of the same failure carries the unpack
		// prefix; it must still condemn the release.
		{"python library needs a newer c library", "[PYI-77:ERROR] Failed to load Python shared library '/tmp/_MEI1/libpython3.13.so.1.0': /lib/libc.so.6: version `GLIBC_2.38' not found", exitErr, false, ytdlpProbeBroken},
		{"wrong architecture", "", errors.New("fork/exec ./yt-dlp: exec format error"), false, ytdlpProbeBroken},
		{"not executable", "", errors.New("fork/exec ./yt-dlp: permission denied"), false, ytdlpProbeBroken},
	}
	for _, c := range cases {
		if got := classifyYtDlpProbe(c.stderr, c.err, c.timedOut); got != c.want {
			t.Errorf("%s: classify = %v, want %v", c.name, got, c.want)
		}
	}
}

// Leftover downloads and Windows ".old" copies go; the backup, the binary and a
// download still in flight stay.
func TestYtDlpSweepStale(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	write := func(name string, age time.Duration) string {
		path := dir + string(os.PathSeparator) + name
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		return path
	}
	oldPart := write(".yt-dlp-111.part", 3*time.Hour)
	freshPart := write(".yt-dlp-222.part", time.Minute)
	oldCopy := write("yt-dlp.exe.old-123", time.Minute)
	legacyOld := write("yt-dlp.exe.old", time.Minute)
	keepBackup := write("yt-dlp.exe.bak", 3*time.Hour)
	keepBinary := write("yt-dlp.exe", 3*time.Hour)
	ytdlpSweepStale(dir, "yt-dlp.exe", now)
	for _, gone := range []string{oldPart, oldCopy, legacyOld} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s should have been removed", gone)
		}
	}
	for _, kept := range []string{freshPart, keepBackup, keepBinary} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s should have been kept: %v", kept, err)
		}
	}
}

// The install card's "press A" does not belong in an updater toast.
func TestYtDlpToastReason(t *testing.T) {
	if got := ytdlpToastReason(errors.New("SD card is full")); strings.Contains(got, "press A") {
		t.Errorf("toast reason %q still says press A", got)
	}
}

func TestPrependPathEnv(t *testing.T) {
	sep := string(os.PathListSeparator)
	got := prependPathEnv([]string{"HOME=/root", "PATH=/usr/bin" + sep + "/bin"}, "/mnt/SDCARD/tools")
	if got[1] != "PATH=/mnt/SDCARD/tools"+sep+"/usr/bin"+sep+"/bin" || got[0] != "HOME=/root" {
		t.Errorf("prepend: %q", got)
	}
	// Windows spells it Path; the case is kept.
	got = prependPathEnv([]string{"Path=C:\\Windows"}, "D:\\tools")
	if got[0] != "Path=D:\\tools"+sep+"C:\\Windows" {
		t.Errorf("case-insensitive: %q", got)
	}
	// Already first: unchanged, never doubled.
	got = prependPathEnv([]string{"PATH=/tools" + sep + "/bin"}, "/tools")
	if got[0] != "PATH=/tools"+sep+"/bin" {
		t.Errorf("already first: %q", got)
	}
	got = prependPathEnv([]string{"HOME=/root"}, "/tools")
	if len(got) != 2 || got[1] != "PATH=/tools" {
		t.Errorf("no PATH: %q", got)
	}
	if got := prependPathEnv([]string{"PATH=/bin"}, ""); got[0] != "PATH=/bin" {
		t.Errorf("empty dir: %q", got)
	}
}

// A stream resolution that fails the way a retired client or an old extractor
// fails asks for a newer yt-dlp; a private video or another site's 403 does not.
func TestYtDlpStreamFailureWantsUpdate(t *testing.T) {
	const video = "https://www.youtube.com/watch?v=abcdefghijk"
	cases := []struct {
		name   string
		source string
		detail string
		want   bool
	}{
		{"no muxed format", video, "android client: exit status 1 (ERROR: [youtube] abcdefghijk: Requested format is not available)", true},
		{"old build's option", video, "default clients: exit status 2 (yt-dlp: error: no such option: --js-runtimes)", true},
		{"bot check", video, "ERROR: [youtube] abcdefghijk: Sign in to confirm you're not a bot", true},
		{"private video", video, "ERROR: [youtube] abcdefghijk: Private video", false},
		{"another site", "https://vimeo.com/123", "ERROR: HTTP Error 403: Forbidden", false},
		{"empty", video, "", false},
	}
	for _, c := range cases {
		if got := ytdlpStreamFailureWantsUpdate(c.source, c.detail); got != c.want {
			t.Errorf("%s: wants update = %v, want %v", c.name, got, c.want)
		}
	}
}

// A reconnect clears the pause an attempt made while the radio was still
// coming up left behind, so the boot pass runs now, not ten minutes later.
func TestYtDlpNetworkBackClearsRetryPause(t *testing.T) {
	ytdlpUpdater.mu.Lock()
	prevRetry, prevRoutine := ytdlpUpdater.retryAt, ytdlpUpdater.routineNext
	ytdlpUpdater.retryAt = time.Now().Add(time.Hour)
	ytdlpUpdater.routineNext = time.Now().Add(time.Hour)
	ytdlpUpdater.mu.Unlock()
	t.Cleanup(func() {
		ytdlpUpdater.mu.Lock()
		ytdlpUpdater.retryAt, ytdlpUpdater.routineNext = prevRetry, prevRoutine
		ytdlpUpdater.mu.Unlock()
	})

	ytdlpNetworkBack()

	ytdlpUpdater.mu.Lock()
	defer ytdlpUpdater.mu.Unlock()
	if !ytdlpUpdater.retryAt.IsZero() || !ytdlpUpdater.routineNext.IsZero() {
		t.Fatalf("reconnect still waits: retryAt=%v routineNext=%v",
			ytdlpUpdater.retryAt, ytdlpUpdater.routineNext)
	}
}

// TestStreamPairRunsWithoutTheJSRuntimeFirst is JH-BVK7BP: on a handheld the
// QuickJS runtime made one pair extraction take over the 20 s attempt bound
// (15 s against 3.5 s here), so the first attempt must run without it; the
// user's own arguments still go on every attempt, and the attempt behind it
// uses the runtime for a video that really needs it.
func TestStreamPairRunsWithoutTheJSRuntimeFirst(t *testing.T) {
	page := "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	runtime := []string{"--js-runtimes", "quickjs:/tools/qjs"}
	var calls [][]string
	_, _ = resolveWithRunner(context.Background(), page, 720,
		[]string{"--cookies", "/card/cookies.txt"}, runtime,
		func(_ context.Context, args []string) (string, error) {
			calls = append(calls, append([]string(nil), args...))
			return "", errors.New("stop after this attempt")
		})
	if len(calls) < 2 {
		t.Fatalf("%d attempts, want the pair and the runtime one", len(calls))
	}
	first := strings.Join(calls[0], " ")
	if strings.Contains(first, "--js-runtimes") {
		t.Fatalf("the first attempt carries the slow runtime: %q", first)
	}
	if !strings.Contains(first, "vcodec^=avc1") || !strings.Contains(first, "+ba") {
		t.Fatalf("the first attempt is not the H.264 pair: %q", first)
	}
	if !strings.Contains(first, "--cookies /card/cookies.txt") {
		t.Fatalf("the user's arguments were dropped: %q", first)
	}
	second := strings.Join(calls[1], " ")
	if !strings.Contains(second, "--js-runtimes quickjs:/tools/qjs") {
		t.Fatalf("the attempt behind it lost the runtime: %q", second)
	}
	if !strings.Contains(second, "player_client=default") {
		t.Fatalf("the runtime attempt is not the default clients: %q", second)
	}
	for i, args := range calls {
		if !optionsEndBefore(args, page) {
			t.Fatalf("attempt %d no longer ends with the page after \"--\": %v", i+1, args)
		}
	}
}

// TestStreamAttemptsOrder checks the attempt list itself: the pair leads, the
// muxed clients stay behind it, and only the runtime attempt asks for the
// runtime.
func TestStreamAttemptsOrder(t *testing.T) {
	attempts := streamAttempts(720, false)
	if len(attempts) < 3 {
		t.Fatalf("%d attempts, want the pair and the muxed ones", len(attempts))
	}
	first := strings.Join(attempts[0].args, " ")
	if !strings.Contains(first, "vcodec^=avc1") {
		t.Errorf("first attempt %q, want separate picture and sound with H.264 first", first)
	}
	// The shared progressive selector leads: an HLS-first list made YouTube
	// plays resolve to HLS manifests that the handheld probe fallback rejected,
	// so every play fell through to the whole-file download.
	if selector := attempts[0].args[1]; selector != ytdlJoinedFormat(720, "") {
		t.Errorf("first attempt selector %q, want the shared progressive selector %q", selector, ytdlJoinedFormat(720, ""))
	}
	if strings.Contains(first, "protocol^=m3u8") {
		t.Errorf("first attempt %q still asks for HLS first", first)
	}
	if !attempts[0].bare {
		t.Errorf("the pair attempt does not run bare: %+v", attempts[0])
	}
	// The runtime fallback asks for the same pair before it falls back to the
	// muxed clients.
	withRuntime := streamAttempts(720, true)
	if len(withRuntime) < 2 {
		t.Fatalf("%d attempts with a runtime, want the pair and defaults", len(withRuntime))
	}
	if defaults := strings.Join(withRuntime[1].args, " "); !strings.Contains(defaults, "vcodec^=avc1") || strings.Contains(defaults, "protocol^=m3u8") {
		t.Errorf("runtime defaults attempt %q lost the shared pair", defaults)
	}
	// The muxed attempts stay behind it, android first without a runtime.
	if second := strings.Join(attempts[1].args, " "); !strings.Contains(second, "player_client=android") {
		t.Errorf("second attempt %q, want the android client", second)
	}
	// No attempt may ask for android_vr: yt-dlp would print its format 18
	// without fetching it, and the refused URL then failed the probe.
	for _, a := range attempts {
		if args := strings.Join(a.args, " "); strings.Contains(args, "android_vr") {
			t.Errorf("attempt %q still asks for android_vr: %q", a.name, args)
		}
	}
	if strings.Contains(ytDlpDownloadClients, "android_vr") || strings.Contains(ytDlpDownloadClients, ";youtube:") {
		t.Errorf("download clients %q", ytDlpDownloadClients)
	}
}

// The download's card and watchdog read yt-dlp's progress lines (an HLS
// download's total is an estimate, "of ~"), and the native download reads
// the CDN's Content-Range; a misread one is a bar that never moves, or a
// transfer the watchdog takes for dead.
func TestYtdlParseProgressAndRange(t *testing.T) {
	size, _ := parseDownloadSize("35.21MiB")
	speed, _ := parseDownloadSize("1.20MiB/s")
	p, ok := ytdlParseProgress("[download]  12.3% of   35.21MiB at    1.20MiB/s ETA 00:25")
	if !ok || p.percent != 12.3 || p.total != size || p.speed != float64(speed) || p.eta != 25*time.Second || p.estimate {
		t.Errorf("plain line = %+v, %v", p, ok)
	}
	p, ok = ytdlParseProgress("[download]   3.3% of ~  35.21MiB at  1.20MiB/s ETA 01:02:03 (frag 4/120)")
	if !ok || !p.estimate || p.total != size || p.eta != time.Hour+2*time.Minute+3*time.Second {
		t.Errorf("estimate line = %+v, %v", p, ok)
	}
	done, _ := parseDownloadSize("12.10MiB")
	if p, ok = ytdlParseProgress("[download]  12.10MiB at    1.20MiB/s (00:00:10)"); !ok || p.done != done || p.percent >= 0 {
		t.Errorf("no-total line = %+v, %v", p, ok)
	}
	if _, ok = ytdlParseProgress("[download] Destination: /x/jukahub-video-1.f136.mp4"); ok {
		t.Error("a Destination line is no progress")
	}
	if first, total, ok := ytdlContentRange("bytes 10485760-20971519/35210000"); !ok || first != 10485760 || total != 35210000 {
		t.Errorf("content range = %d, %d, %v", first, total, ok)
	}
	if _, total, ok := ytdlContentRange("bytes 0-1023/*"); !ok || total != 0 {
		t.Errorf("unknown size = %d, %v", total, ok)
	}
	// The runtime warning comes with every run on the handheld; it must not
	// be read as the cause of the 403 below it.
	text := ytdlErrorText("WARNING: [youtube] No supported JavaScript runtime could be found.\n" +
		"[download]   2.9% of   35.21MiB at 1.20MiB/s ETA 00:25\nERROR: unable to download video data: HTTP Error 403: Forbidden")
	if strings.Contains(text, "JavaScript") || classifyYouTubeFailureAt(text, false) != ytFailForbidden {
		t.Errorf("error text = %q", text)
	}
}

func TestParseYtOEmbed(t *testing.T) {
	title, channel, ok := parseYtOEmbed([]byte(`{"title":"  Never  Gonna Give You Up ","author_name":"Rick Astley","type":"video"}`))
	if !ok || title != "Never Gonna Give You Up" || channel != "Rick Astley" {
		t.Errorf("parse = %q, %q, %v", title, channel, ok)
	}
	if _, _, ok := parseYtOEmbed([]byte(`{"title":""}`)); ok {
		t.Error("an empty title is no title")
	}
	if _, _, ok := parseYtOEmbed([]byte(`Not Found`)); ok {
		t.Error("a non-JSON answer is no title")
	}
}

// A recent entry with no title is named; one that has a title keeps it.
func TestUpdateRecentTitle(t *testing.T) {
	favoritesMutex.Lock()
	saved := favoritesStore.Recent
	favoritesStore.Recent = []FavoriteItem{
		{Type: "video", Data: VideoInfo{URL: "https://www.youtube.com/watch?v=abcdefghijk"}},
		{Type: "video", Data: VideoInfo{URL: "https://www.youtube.com/watch?v=bbbbbbbbbbb", Title: "Kept"}},
	}
	favoritesMutex.Unlock()
	defer func() {
		favoritesMutex.Lock()
		favoritesStore.Recent = saved
		favoritesMutex.Unlock()
	}()
	if !updateRecentTitle("https://www.youtube.com/watch?v=abcdefghijk", "Found", "Channel") {
		t.Fatal("the untitled entry was not named")
	}
	if updateRecentTitle("https://www.youtube.com/watch?v=bbbbbbbbbbb", "Other", "") {
		t.Error("a title was overwritten")
	}
	favoritesMutex.Lock()
	v, _ := favoritesStore.Recent[0].Data.(VideoInfo)
	favoritesMutex.Unlock()
	if v.Title != "Found" || v.Channel != "Channel" {
		t.Errorf("entry = %+v", v)
	}
}
