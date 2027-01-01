package main

// autoupdate.go implements the automatic JukaHub updater and the release build
// stamp shown in the UI.
//
// On startup (and from MISC -> Patch) the app asks GitHub for the latest
// JukaHub release and compares its publication time with the compile stamp of
// the running installation. A newer release is only advertised: nothing is
// downloaded, staged or installed until the user confirms the install in the
// Patch scene. After that confirmation the platform archive
//
//	JukaHub-Windows.zip   (Windows x64)
//	JukaHub-Trimui.zip    (TrimUI Linux arm64)
//
// is extracted into the Patch staging area, and the replacement of the files
// (binary, SDL DLLs, config, fonts, backgrounds) is handed to a detached
// helper script that restarts JukaHub. A journal is written before any
// destructive step, so an interrupted update is rolled back at next startup.
//
// GitHub release tags in this repository are timestamps (JukaHub-20261017…),
// not semantic versions, so update decisions compare release times, not
// semver. release-info.json (written by the release build and by every
// successful update) carries the applied release stamp.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// buildDate and buildTime are stamped by the release build and by build.bat:
//
//	go build -ldflags "-X main.buildDate=2026-10-17 -X main.buildTime=2026-10-17T18:30:00Z"
//
// buildTime is the precise UTC compile time, so update decisions can compare
// against a same-day release instead of assuming the build happened at the end
// of the day. buildDate is kept for builds that only carry a date.
// release-info.json (bundled in the archive and written on every update) is
// still the primary source when it exists.
var (
	buildDate string
	buildTime string
)

const (
	jukaHubReleaseDownloadBase = "https://github.com/jukaLang/JukaHubV2/releases/latest/download/"
	releaseInfoFileName        = "release-info.json"
	// autoUpdateCheckInterval is how long the background checker waits after a
	// check that answered, so a release published while the app stays open is
	// still offered in that session without spending GitHub's hourly lookup
	// budget.
	autoUpdateCheckInterval = 30 * time.Minute
	// autoUpdateLaunchGrace is the crash-loop guard for the check a launch
	// runs. Only a stamp this recent stands in for it: a check from an earlier
	// launch may predate a release, and the offer then waited until the user
	// opened Patch.
	autoUpdateLaunchGrace = 5 * time.Minute
	// autoUpdateBusyRetry is how soon the launch tries again when another
	// Patch operation owned the device at the moment its check ran (the boot's
	// core pass, a tool install, the update cache). Nothing was asked of the
	// network, so a short retry costs nothing.
	autoUpdateBusyRetry = 90 * time.Second
	// autoUpdateRetryStep spaces the retries after a check that could not reach
	// GitHub: 5 minutes, then 10, up to autoUpdateCheckInterval. A handheld can
	// spend its first minutes after power-on associating, and one failure used
	// to leave the whole session with no offer at all.
	autoUpdateRetryStep = 5 * time.Minute
	// autoUpdateMaxFiles bounds a staged release. The TrimUI archive holds
	// about 40 files now (androidrt/, bin/, lib/, stock_fastboot/ beside the
	// program); 128 was close enough that one more bundled folder would have
	// stopped every update at "staged release has N files", in builds that can
	// only be fixed by an update.
	autoUpdateMaxFiles     = 1024
	autoUpdateStartupDelay = 4 * time.Second
	// autoUpdateCheckAttempts includes the first try. A handheld can reach the
	// UI before Wi-Fi has finished associating, and one failed lookup used to
	// leave the whole session with no update offer.
	autoUpdateCheckAttempts = 2
	autoUpdateRetryDelay    = 60 * time.Second
)

// errAutoUpdateInProgress means another Patch operation owns the device. It is
// not a network blip: retrying would just bounce off the same lock.
var errAutoUpdateInProgress = errors.New("another patch operation is running")

// releaseInfo records the release an installation was built from or updated to.
type releaseInfo struct {
	Tag     string `json:"tag,omitempty"`
	Date    string `json:"date,omitempty"` // RFC3339 publication time
	Version string `json:"version,omitempty"`
}

// releaseInfoPath returns the stamp file for the running installation.
func releaseInfoPath(dir string) string {
	return filepath.Join(dir, releaseInfoFileName)
}

// releaseInfoCache holds the installation stamp: the UI reads it every frame,
// so the file is read once. Only a startup that finishes an interrupted update
// (update_resume.go) rewrites the stamp while the process runs; it calls
// invalidateInstalledReleaseInfo so the next read sees the new file.
var (
	releaseInfoMu     sync.Mutex
	releaseInfoLoaded bool
	releaseInfoCache  releaseInfo
)

// readInstalledReleaseInfo reads the stamp file next to the executable.
// A missing or malformed file is simply an unknown stamp.
func readInstalledReleaseInfo() releaseInfo {
	releaseInfoMu.Lock()
	defer releaseInfoMu.Unlock()
	if !releaseInfoLoaded {
		releaseInfoLoaded = true
		releaseInfoCache = releaseInfo{}
		if dir, err := P().ExecutableDir(); err == nil && dir != "" {
			releaseInfoCache = readReleaseInfoFromDir(dir)
		}
	}
	return releaseInfoCache
}

// invalidateInstalledReleaseInfo drops the cached stamp, so the next read
// takes release-info.json from disk again.
func invalidateInstalledReleaseInfo() {
	releaseInfoMu.Lock()
	releaseInfoLoaded = false
	releaseInfoMu.Unlock()
}

// readReleaseInfoFromDir reads a release stamp from any directory. The staged
// tree carries the same file as an installation, so the ready marker and the
// installed stamp are the same format.
func readReleaseInfoFromDir(dir string) releaseInfo {
	var info releaseInfo
	data, err := os.ReadFile(releaseInfoPath(dir))
	if err != nil {
		return releaseInfo{}
	}
	if json.Unmarshal(data, &info) != nil {
		return releaseInfo{}
	}
	return info
}

// writeReleaseInfo writes the stamp file into dir atomically.
func writeReleaseInfo(dir string, info releaseInfo) error {
	data, err := marshalStoreJSON(info)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return AtomicWrite(releaseInfoPath(dir), data, 0o644)
}

// allDigits reports whether s is non-empty and entirely ASCII digits.
func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// releaseTimeFromTag extracts the UTC timestamp embedded in a release tag of
// the form "JukaHub-20261017120000" (the format the release workflow creates).
func releaseTimeFromTag(tag string) (time.Time, bool) {
	s := strings.TrimSpace(tag)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "JukaHub-")
	if len(s) < 14 || !allDigits(s[:14]) {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("20060102150405", s[:14], time.UTC)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// parseReleaseTimestamp parses an RFC3339 release timestamp.
func parseReleaseTimestamp(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// releasePublishedTime returns the best-known publication time of a release.
func releasePublishedTime(rel *githubRelease) (time.Time, bool) {
	if rel == nil {
		return time.Time{}, false
	}
	if t, ok := parseReleaseTimestamp(rel.PublishedAt); ok {
		return t, true
	}
	return releaseTimeFromTag(rel.TagName)
}

// releaseDateLabel returns the YYYY-MM-DD stamp shown in the UI.
func releaseDateLabel(rel *githubRelease) string {
	if t, ok := releasePublishedTime(rel); ok {
		return t.Format("2006-01-02")
	}
	return ""
}

// releaseStampISO returns the RFC3339 stamp stored in release-info.json.
func releaseStampISO(rel *githubRelease) string {
	if t, ok := releasePublishedTime(rel); ok {
		return t.Format(time.RFC3339)
	}
	return ""
}

// minSaneClock is the oldest timestamp believed to come from a correct clock.
// The handheld has no RTC battery: after a power cycle its clock can sit at a
// factory epoch until NTP catches up, and a stamp taken from such a clock must
// never suppress a check.
var minSaneClock = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// autoUpdateCheckDue reports whether a check that is not a launch's own (the
// phone page's, companion_update.go) may run, given the stamp of the last
// successful check. Only a recent, sane, past stamp suppresses a check: a
// missing, garbled, future (a clock that rolled backwards after a power cycle)
// or implausibly old stamp all allow it.
func autoUpdateCheckDue(last string, now time.Time) bool {
	t, ok := parseReleaseTimestamp(last)
	if !ok {
		return true
	}
	if now.Before(t) || t.Before(minSaneClock) || now.Before(minSaneClock) {
		return true
	}
	return now.Sub(t) >= autoUpdateCheckInterval
}

// autoUpdateLaunchDue reports whether the check a launch runs should go out
// now. The stamp of the last check is not a reason to stay quiet for the whole
// launch: a release published since that check is new to this launch, and
// waiting for Patch → Check for updates is exactly what the startup check
// exists to spare. Only a check from the last few minutes is trusted to stand
// in for it, which keeps a crash-restart loop from spending GitHub's hourly
// lookup budget.
func autoUpdateLaunchDue(last string, now time.Time) bool {
	t, ok := parseReleaseTimestamp(last)
	if !ok || now.Before(t) || t.Before(minSaneClock) || now.Before(minSaneClock) {
		return true
	}
	return now.Sub(t) >= autoUpdateLaunchGrace
}

// autoUpdateNextWait is how long the background checker waits after a check:
// the normal interval after one that answered, a short retry while another
// Patch operation owns the device, and a back-off (failures past 0) after one
// that could not reach GitHub, capped at autoUpdateCheckInterval.
func autoUpdateNextWait(err error, failures int) time.Duration {
	switch {
	case err == nil:
		return autoUpdateCheckInterval
	case errors.Is(err, errAutoUpdateInProgress):
		return autoUpdateBusyRetry
	}
	if failures < 1 {
		failures = 1
	}
	if max := int(autoUpdateCheckInterval / autoUpdateRetryStep); failures > max {
		failures = max
	}
	return time.Duration(failures) * autoUpdateRetryStep
}

// installedReleaseTime returns the stamped release of the running install.
// The second result is false when no stamp is known (a fresh source build or a
// pre-stamp installation).
func installedReleaseTime() (time.Time, bool) {
	if info := readInstalledReleaseInfo(); info.Date != "" || info.Tag != "" {
		if t, ok := parseReleaseTimestamp(info.Date); ok {
			return t, true
		}
		if t, ok := releaseTimeFromTag(info.Tag); ok {
			return t, true
		}
	}
	patchStateMu.Lock()
	stamp := patchState.InstalledReleaseAt
	patchStateMu.Unlock()
	if t, ok := parseReleaseTimestamp(stamp); ok {
		return t, true
	}
	// The compile stamp is last: it describes a source build, not a release.
	if t, ok := parseReleaseTimestamp(buildTime); ok {
		return t, true
	}
	if t, ok := parseReleaseTimestamp(buildDate); ok {
		// A build stamp is date-only: treat it as the end of that day so a
		// release published earlier the same day is not "newer".
		if len(strings.TrimSpace(buildDate)) == len("2006-01-02") {
			t = t.Add(24*time.Hour - time.Nanosecond)
		}
		return t, true
	}
	return time.Time{}, false
}

// installedBuildDate returns the YYYY-MM-DD build/release date of the running
// installation, or "" when unknown.
func installedBuildDate() string {
	if t, ok := installedReleaseTime(); ok {
		return t.Format("2006-01-02")
	}
	return ""
}

// releaseIsNewerThanInstalled reports whether the release should be installed.
// An unknown installed stamp means an old build worth updating.
func releaseIsNewerThanInstalled(rel *githubRelease) bool {
	if rel == nil || !jukaHubReleaseTag(rel.TagName) {
		return false
	}
	relTime, ok := releasePublishedTime(rel)
	if !ok {
		return false
	}
	// A release is never newer than itself. The archive's stamp records when
	// it was packaged and GitHub publishes the release after that, so by the
	// clock alone a fresh install was offered its own build as an update.
	if installedReleaseTagIs(rel.TagName) {
		return false
	}
	// The release this device was rolled back from is not offered again; the
	// next release after it is (uhist.go).
	if uhistSkipped(rel.TagName) {
		return false
	}
	installed, known := installedReleaseTime()
	if !known {
		return true
	}
	return relTime.After(installed)
}

// installedReleaseTagIs reports whether tag names the release this build was
// installed from: the stamp next to the executable, or the tag a completed
// self-update recorded.
func installedReleaseTagIs(tag string) bool {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(readInstalledReleaseInfo().Tag), tag) {
		return true
	}
	patchStateMu.Lock()
	installed := patchState.InstalledReleaseTag
	patchStateMu.Unlock()
	return strings.EqualFold(strings.TrimSpace(installed), tag)
}

// markUpdateAvailable records that a newer release exists. It deliberately does
// not download or stage anything: the Patch scene turns this into an "Install
// update" action that only runs after the user confirms.
// storeReleaseNotes caches the release markdown for the in-app changelog. It
// never blocks the caller on disk: state is written only when the notes for
// this tag actually changed, so routine update checks do not rewrite state.json
// every launch.
func storeReleaseNotes(rel *githubRelease) {
	if rel == nil || strings.TrimSpace(rel.TagName) == "" {
		return
	}
	body := strings.TrimSpace(rel.Body)
	if body == "" {
		return
	}
	if len(body) > 200_000 {
		body = body[:200_000]
	}
	patchStateMu.Lock()
	if patchState.ReleaseNotesTag == rel.TagName && patchState.ReleaseNotesText == body {
		patchStateMu.Unlock()
		return
	}
	patchState.ReleaseNotesTag = rel.TagName
	patchState.ReleaseNotesText = body
	patchStateMu.Unlock()
	_ = savePatchState()
}

func markUpdateAvailable(rel *githubRelease) {
	if rel == nil || !jukaHubReleaseTag(rel.TagName) {
		return
	}
	asset, digest, size := "", "", int64(0)
	if target, err := jukaHubUpdateTargetFor(DetectDevice(), runtime.GOOS, runtime.GOARCH); err == nil {
		asset = target.Asset
		for _, a := range rel.Assets {
			if strings.EqualFold(a.Name, asset) {
				digest, size = strings.TrimSpace(a.Digest), a.Size
				break
			}
		}
	}
	patchStateMu.Lock()
	// A release the latest-release page named (the API was out of lookups)
	// carries no digest of its own: the one the API gave for the same release
	// earlier stays.
	if digest == "" && strings.EqualFold(patchState.AvailableUpdateTag, rel.TagName) &&
		strings.EqualFold(patchState.AvailableUpdateAsset, asset) {
		digest, size = patchState.AvailableUpdateDigest, patchState.AvailableUpdateSize
	}
	// When this offer was first made on this device: the day-out rule
	// (upch.go) counts from it, so a check that finds the same release again
	// keeps the first stamp instead of restarting the clock.
	seenAt := patchState.AvailableUpdateSeenAt
	if !strings.EqualFold(patchState.AvailableUpdateTag, rel.TagName) || seenAt == "" {
		seenAt = time.Now().UTC().Format(time.RFC3339)
	}
	patchState.AvailableUpdateTag = rel.TagName
	patchState.AvailableUpdateSeenAt = seenAt
	patchState.AvailableUpdateAt = releaseStampISO(rel)
	patchState.AvailableUpdateAsset = asset
	patchState.AvailableUpdateDigest = digest
	patchState.AvailableUpdateSize = size
	patchStateMu.Unlock()
	_ = savePatchState()
}

// clearAvailableUpdate forgets an advertised release (already current, or the
// install has been applied).
func clearAvailableUpdate() {
	patchStateMu.Lock()
	had := patchState.AvailableUpdateTag != ""
	patchState.AvailableUpdateTag = ""
	patchState.AvailableUpdateAt = ""
	patchState.AvailableUpdateSeenAt = ""
	patchState.AvailableUpdateAsset = ""
	patchState.AvailableUpdateDigest = ""
	patchState.AvailableUpdateSize = 0
	patchStateMu.Unlock()
	if had {
		_ = savePatchState()
	}
}

// availableUpdateTag returns the advertised release tag, if any.
func availableUpdateTag() string {
	patchStateMu.RLock()
	defer patchStateMu.RUnlock()
	return patchState.AvailableUpdateTag
}

// availableUpdateLabel is the short human label for an advertised release
// ("2026-10-18", falling back to the tag).
func availableUpdateLabel() string {
	patchStateMu.RLock()
	tag, at := patchState.AvailableUpdateTag, patchState.AvailableUpdateAt
	patchStateMu.RUnlock()
	if t, ok := parseReleaseTimestamp(at); ok {
		return t.Format("2006-01-02")
	}
	if t, ok := releaseTimeFromTag(tag); ok {
		return t.Format("2006-01-02")
	}
	if tag != "" {
		return tag
	}
	return "new release"
}

// advertisedReleaseTime returns the publication time recorded with the
// advertised release. It is stored in patch state, so it survives restarts and
// also outlives the release when the user installs by copying a card image
// over the old one.
func advertisedReleaseTime() (time.Time, bool) {
	patchStateMu.Lock()
	at, tag := patchState.AvailableUpdateAt, patchState.AvailableUpdateTag
	patchStateMu.Unlock()
	if t, ok := parseReleaseTimestamp(at); ok {
		return t, true
	}
	return releaseTimeFromTag(tag)
}

// availableUpdateSeen is when the offered release was first advertised on this
// device. The day-out rule (upch.go) counts from it: an offer that has waited a
// day without an answer is installed while charging and idle. An offer that
// predates the stamp — an upgrade from a build that did not keep one — counts
// from the first check that saw it, which is the honest reading of "offered".
func availableUpdateSeen() (time.Time, bool) {
	patchStateMu.Lock()
	at := patchState.AvailableUpdateSeenAt
	patchStateMu.Unlock()
	if t, ok := parseReleaseTimestamp(at); ok {
		return t, true
	}
	return time.Time{}, false
}

// advertisedUpdateIsStale reports that the advertised release is not newer than
// the running build. The advertisement is persisted state: a successful check
// clears it, but a device without Wi-Fi never reaches the check, so a chip could
// outlive the update it was offering (or be carried over by an install that
// replaced the files without going through the swap helper). Comparing the two
// stamps locally answers "is this still an update?" without the network.
func advertisedUpdateIsStale() bool {
	if installedReleaseTagIs(availableUpdateTag()) {
		return true
	}
	if uhistSkipped(availableUpdateTag()) {
		return true
	}
	advertised, ok := advertisedReleaseTime()
	if !ok {
		return false // cannot prove it stale: keep advertising
	}
	installed, known := installedReleaseTime()
	if !known {
		return false
	}
	return !advertised.After(installed)
}

// pruneStaleUpdateAdvertisement forgets an advertisement the running build has
// already caught up with, and reports whether it did. It runs at startup and
// before a boot announcement so the header chip and the toast never offer a
// release the device already has.
func pruneStaleUpdateAdvertisement() bool {
	tag := availableUpdateTag()
	if tag == "" || (jukaHubReleaseTag(tag) && !advertisedUpdateIsStale()) {
		return false
	}
	clearAvailableUpdate()
	logPatch("auto-update: dropped stale or unrelated advertisement for %s; the installed build is %s", tag, versionString(nil))
	return true
}

// errAlreadyUpToDate reports that the advertised release is not newer than the
// running build (a stale advertisement, or a build that already applied it).
var errAlreadyUpToDate = errors.New("already up to date")

// updateMinBatteryPercent is the charge below which an update installs only
// on the charger: the swap rewrites the app's files and a handheld that dies
// halfway relies on the journal's rollback at the next boot — better not to
// need it. Ten percent keeps a charge level that is still safe to update
// from stopping an update the user asked for.
const updateMinBatteryPercent = 10

// errUpdateLowBattery is what a refused install reports, word for word in the
// Updates row and the update prompt's error line.
var errUpdateLowBattery = errors.New("Battery below 10% — connect the charger to update")

// updateBatteryPercent and updateBatteryCharging are the readings the gate
// uses; variables so a test can pin them instead of the host's battery.
var (
	updateBatteryPercent  = getBatteryPercent
	updateBatteryCharging = getBatteryCharging
)

// updateBatteryGate refuses an install on a known battery below
// updateMinBatteryPercent that is not charging. An unknown level (-1: a
// desktop, or a fuel gauge that did not answer) never blocks.
func updateBatteryGate() error {
	pct := updateBatteryPercent()
	if pct < 0 || pct >= updateMinBatteryPercent || updateBatteryCharging() {
		return nil
	}
	return errUpdateLowBattery
}

// InstallAvailableJukaHubUpdate downloads, stages and applies the newest release.
// It runs only after the user confirms in the Patch scene; nothing in the
// background path calls it.
func InstallAvailableJukaHubUpdate(ctx context.Context, config *Config) error {
	// Refuse before any download: the swap at the end would refuse anyway
	// (OpApplyStagedSwap), and a long download that ends in "connect the
	// charger" is worse than hearing it first.
	if err := updateBatteryGate(); err != nil {
		return err
	}
	// A verified copy already in the update cache installs with no network at
	// all (upch.go): always when the device is offline, and online when it is
	// the release on offer. A release newer than the cached one is downloaded.
	if entry, ok := upchBestReady(); ok {
		if adv := availableUpdateTag(); adv == "" || strings.EqualFold(adv, entry.Tag) || !IsOnline() {
			return updateExplainDiskFull(upchInstallEntry(ctx, config, entry))
		}
	}
	// The download below wants the connection to itself.
	upchCancelBackground()
	rel, err := FetchLatestJukaHubRelease(ctx)
	if err != nil {
		return fmt.Errorf("checking JukaHub releases: %w", err)
	}
	if !releaseIsNewerThanInstalled(rel) {
		clearAvailableUpdate()
		installed := installedBuildDate()
		if installed == "" {
			installed = versionString(config)
		}
		return fmt.Errorf("%w (%s)", errAlreadyUpToDate, installed)
	}
	if err := StageJukaHubUpdate(ctx, config, rel); err != nil {
		return updateExplainDiskFull(err)
	}
	return updateExplainDiskFull(OpApplyStagedSwap(ctx, config))
}

// updateExplainDiskFull turns a card that filled up while an update unpacked
// or backed up its files into the sentence the toast shows; the raw error goes
// to the log. Nothing was installed by then: an unpack that fails removes its
// tree, and a journal that fails is rolled back. Other errors pass unchanged.
func updateExplainDiskFull(err error) error {
	if !updateDiskFull(err) {
		return err
	}
	logPatch("update: the card is full: %v", err)
	free := int64(-1)
	if dir, derr := PatchStateDir(); derr == nil {
		if n, ferr := freeBytes(dir); ferr == nil {
			free = n
		}
	}
	if free < 0 {
		return fmt.Errorf("the %s is full, so the update stopped before it changed anything. Delete some files and try again", updateDiskName())
	}
	return fmt.Errorf("the %s is full (%d MB free), so the update stopped before it changed anything. Delete some files and try again",
		updateDiskName(), free>>20)
}

// releaseAssetDigest turns a release asset's API digest ("sha256:<hex>") into
// the bare hash downloadToFile verifies. Any other algorithm, an empty value or
// a malformed hash yields "", so the caller falls back to no check rather than
// rejecting a release it cannot verify.
func releaseAssetDigest(digest string) string {
	const prefix = "sha256:"
	d := strings.TrimSpace(digest)
	if len(d) != len(prefix)+64 || !strings.EqualFold(d[:len(prefix)], prefix) {
		return ""
	}
	h := d[len(prefix):]
	for _, c := range []byte(h) {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return ""
		}
	}
	return strings.ToLower(h)
}

// announceAvailableUpdate surfaces a pending update: an immediate toast plus a
// notification that stays in the bell until read, so a missed toast still
// leaves a visible sign that an update is waiting. notifPush draws the toast.
func announceAvailableUpdate() {
	label := availableUpdateLabel()
	logPatch("auto-update: offering %s", label)
	// One offer in the bell (its key replaces the last start's), and A on it
	// opens the install choices (notifications_actions.go).
	notifPost(notifSpec{Message: "JukaHub " + label + " is available — press the download icon in the header",
		Priority: notifInfo, Source: notifSrcUpdates, Key: "update-offer", Toast: true,
		Action: notifAction{Label: "Install update", Kind: notifActUpdate}})
}

// startAutoUpdateCheck runs the launch's update check in the background, and
// keeps it going while the app stays open. It is best-effort and never
// installs: a newer release is only advertised, and the Patch scene asks the
// user before anything is downloaded. Offline launches and API failures are
// logged, never surfaced as startup errors.
func startAutoUpdateCheck(config *Config) {
	// The deferred startup queue runs on the main thread, the only place the
	// settings may be read; the goroutines below read the mirrors.
	upchLoadPrefs(config)
	go func() {
		time.Sleep(autoUpdateStartupDelay)
		if strings.TrimSpace(os.Getenv("JUKAHUB_NO_AUTOUPDATE")) != "" {
			logPatch("auto-update: disabled by JUKAHUB_NO_AUTOUPDATE")
			return
		}
		// The offline update channel's background download (upch.go).
		upchStartScheduler()
		logPatch("auto-update: startup check")
		// A pending offer the running build already satisfies is dropped before
		// it can be announced: the check below needs the network, and a handheld
		// that never reaches it used to keep the chip and the boot toast forever.
		pruneStaleUpdateAdvertisement()
		patchStateMu.Lock()
		pending := patchState.AvailableUpdateTag != ""
		patchStateMu.Unlock()

		// Offer a known update on every boot. The toast used to fire only at
		// discovery time, so one missed toast left nothing visible and the
		// device looked like it never offered the release at all.
		if pending {
			announceAvailableUpdate()
		}
		// An offer nobody has answered for a day installs while charging and
		// idle (upch.go): a device whose owner never opens Patch must not keep
		// an old build forever. This runs before the network check, so an
		// offer already in the cache is scheduled even offline.
		upchDayOut()

		// The launch's own check, then one every autoUpdateCheckInterval for as
		// long as the app stays open. A single check at start was not enough: a
		// handheld spends its first seconds after power-on associating, and a
		// release published while the app was left running waited for the user
		// to open Patch. A check that found another Patch operation or no
		// network is tried again sooner, so the offer still appears in this
		// session.
		wait := time.Duration(0)
		failures := 0
		for {
			if wait > 0 {
				time.Sleep(wait)
			}
			patchStateMu.Lock()
			last := patchState.AutoUpdateCheckedAt
			patchStateMu.Unlock()
			if wait == 0 && !autoUpdateLaunchDue(last, time.Now()) {
				// A check minutes ago (a crash-restart loop, or the phone's page)
				// is recent enough: wait for the normal interval instead of asking
				// GitHub twice.
				wait = autoUpdateCheckInterval
				continue
			}
			_, err := runAutoUpdateAttempts(func() error { return checkForUpdateOnce(config) }, autoUpdateCheckAttempts, time.Sleep, func(attempt int, err error) {
				logPatch("auto-update check failed (%d/%d): %v", attempt, autoUpdateCheckAttempts, err)
			})
			if errors.Is(err, errAutoUpdateInProgress) {
				// Worth a log line: a skipped check means this boot never reaches
				// the release feed, which otherwise looks like a silent updater.
				logPatch("auto-update: check skipped, another Patch operation is running")
			}
			if err != nil {
				failures++
			} else {
				failures = 0
			}
			// The check may just have started the offer's day; the day-out rule
			// looks again after every check while the app stays open.
			upchDayOut()
			wait = autoUpdateNextWait(err, failures)
		}
	}()
}

// checkForUpdateOnce performs one release lookup and records its result. It
// returns errAutoUpdateInProgress when another Patch operation owns the device
// (which no retry can fix) and a plain error for anything the retry may survive.
func checkForUpdateOnce(config *Config) error {
	if !tryBeginPatchOp() {
		return errAutoUpdateInProgress
	}
	defer endPatchOp()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	rel, err := FetchLatestJukaHubRelease(ctx)
	if err != nil {
		return err
	}
	if err := fillMissingReleaseNotes(ctx, rel); err != nil {
		logPatch("auto-update: release notes unavailable for %s: %v", rel.TagName, err)
	}
	// Keep the release notes even when the user does not install this
	// build: the update prompt can show what is waiting.
	storeReleaseNotes(rel)
	patchStateMu.Lock()
	patchState.AutoUpdateCheckedAt = time.Now().UTC().Format(time.RFC3339)
	patchStateMu.Unlock()

	if !releaseIsNewerThanInstalled(rel) {
		clearAvailableUpdate()
		_ = savePatchState()
		logPatch("auto-update: %s is current", versionString(nil))
		return nil
	}
	patchStateMu.Lock()
	alreadyOffered := patchState.AvailableUpdateTag != ""
	patchStateMu.Unlock()
	markUpdateAvailable(rel)
	logPatch("auto-update: %s is available; waiting for the user to confirm", rel.TagName)
	if !alreadyOffered {
		announceAvailableUpdate()
	}
	// The offline channel may fetch it now, so the install needs no network
	// later (upch.go decides whether this is a good moment).
	upchNudge()
	patchEventSafe(PatchEvent{Kind: PatchEventSnap, Snap: BuildPatchSnapshot(config)})
	return nil
}

// runAutoUpdateAttempts retries a failed check so a device that launches before
// its Wi-Fi has associated still learns about an update in the same session,
// instead of waiting for the next boot to try again. sleep is a parameter so a
// test can run the loop without waiting a minute.
func runAutoUpdateAttempts(check func() error, attempts int, sleep func(time.Duration), onFail func(attempt int, err error)) (int, error) {
	var err error
	for attempt := 1; attempt <= attempts; attempt++ {
		if attempt > 1 && sleep != nil {
			sleep(autoUpdateRetryDelay)
		}
		err = check()
		if err == nil {
			return attempt, nil
		}
		if errors.Is(err, errAutoUpdateInProgress) {
			return attempt, err
		}
		if onFail != nil {
			onFail(attempt, err)
		}
	}
	return attempts, err
}

// StageJukaHubUpdate downloads and extracts a release for this device into the
// Patch staging area. It records the staged release in patch state so the
// Patch scene can offer "Apply staged update". It does not replace anything.
func StageJukaHubUpdate(ctx context.Context, config *Config, rel *githubRelease) error {
	if rel == nil {
		return errors.New("missing release metadata")
	}
	if !jukaHubReleaseTag(rel.TagName) {
		return fmt.Errorf("%s is not a JukaHub app release", rel.TagName)
	}
	// Persist the notes before the swap: after the restart they are the only
	// copy on the device, and they power the "What's new" screen.
	storeReleaseNotes(rel)
	target, err := jukaHubUpdateTargetFor(DetectDevice(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	dir, err := PatchStateDir()
	if err != nil {
		return err
	}
	client := newPatchClient()

	assetURL := ""
	var assetSize int64
	expectSHA := ""
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, target.Asset) {
			assetURL = a.BrowserDownloadURL
			assetSize = a.Size
			expectSHA = releaseAssetDigest(a.Digest)
			break
		}
	}
	if assetURL == "" {
		// An asset list without this platform's app archive is not an app update.
		// Only fall back to the release's URL when the API omitted the list.
		if len(rel.Assets) > 0 {
			return fmt.Errorf("release %s has no %s archive", rel.TagName, target.Asset)
		}
		assetURL = jukaHubReleaseAssetURL(rel, target.Asset)
	}
	if expectSHA == "" {
		// Older releases and the URL fallback carry no digest. Say so in the log
		// instead of pretending the archive was verified.
		logPatch("update: no sha256 digest published for %s; archive is not checksum-verified", target.Asset)
	}
	// The API digest proves the download was not corrupted; the signature proves
	// who published it. Both are checked when the release carries a signed
	// manifest, and a manifest that does not verify stops the install instead of
	// quietly falling back to the digest.
	signedSHA, signedSize, signErr := signedReleaseTarget(ctx, client, rel, target.Asset)
	switch {
	case signErr == nil:
		if expectSHA != "" && !strings.EqualFold(expectSHA, signedSHA) {
			return fmt.Errorf("release digest for %s disagrees with its signed manifest", target.Asset)
		}
		expectSHA = signedSHA
		if signedSize > 0 {
			assetSize = signedSize
		}
		logPatch("update: %s matches the signed release manifest", target.Asset)
	case errors.Is(signErr, errNoReleaseManifest):
		logPatch("update: release has no signed manifest; relying on the GitHub digest for %s", target.Asset)
	default:
		patchRowStatus(ComponentApp, StatusFailed)
		return fmt.Errorf("release verification failed: %w", signErr)
	}
	if assetSize > 0 && assetSize > patchMaxDownload {
		return fmt.Errorf("release asset %s is larger than the %d byte limit", target.Asset, patchMaxDownload)
	}
	// The archive is named by its release. Under the one shared name, the part
	// of a download a dropped connection left for one release was resumed into
	// the next release's archive: the old release's bytes, then the new one's
	// from the same offset, which failed its digest (or, with none, unpacked as
	// a broken zip) and cost the user an "Update failed" first. What earlier
	// updates left in downloads/ goes before the room is measured.
	downloads := filepath.Join(dir, "downloads")
	archivePath := filepath.Join(downloads, sanitizeFileName(rel.TagName)+"-"+sanitizeFileName(target.Asset))
	updateDropStaleArchives(downloads, target.Asset, filepath.Base(archivePath))
	if err := updateMakeRoom(dir, rel.TagName, assetSize); err != nil {
		patchRowStatus(ComponentApp, StatusFailed)
		return err
	}

	patchRowStatus(ComponentApp, StatusDownloading)
	// The install bar is only shown when a caller opened it (the header chip
	// and the prompt do); these calls are no-ops elsewhere.
	installBarPhase(installPhaseDownload)
	// A truncated or swapped archive is caught here, before it is unpacked: the
	// handheld's Wi-Fi drops mid-download often enough that a corrupt file used
	// to surface as "archive contains no JukaHub executable".
	// The install bar is up when the caller opened it (the header chip and the
	// prompt do); reporting the bytes is what turns its indeterminate shimmer
	// into a real percentage, with the transferred size and the time left under
	// it. Without this the card read "Received 0 B" for the whole download.
	if err := downloadToFileProgress(ctx, client, assetURL, archivePath, expectSHA, patchMaxDownload, installBarProgress); err != nil {
		patchRowStatus(ComponentApp, StatusFailed)
		return fmt.Errorf("download failed: %w", err)
	}
	patchRowStatus(ComponentApp, StatusVerified)
	// The download kept the screen usable behind the install bar; from the
	// unpack on, the update install card takes the screen so the steps and the
	// restart are visible (updinstall.go).
	updInstallBegin("Installing", upchTagLabel(rel.TagName, rel.PublishedAt),
		updStepUnpack, updStepBackup, updStepInstall, updStepRestart)
	updInstallPhase(updStepUnpack)
	err = stageJukaHubArchive(ctx, rel, archivePath, target.Asset)
	// Unpacked and checked, or not unpackable here: either way the archive
	// only takes room now (it stayed on the card until the next update
	// before). A retry downloads again — downloadToFile resumes only a partial
	// file — and the offline update cache keeps a copy of its own.
	if rerr := os.Remove(archivePath); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		logPatch("update: could not remove the downloaded %s: %v", target.Asset, rerr)
	}
	return err
}

// updateDropStaleArchives removes the app archives, whole or partial, that
// earlier updates left in downloads/ (the old unversioned name, other
// releases', a whole archive of this one that a retry would download again
// anyway), keeping only the partial download of keep, which resumes. Package
// archives there ("<id>.archive", patch_repo.go) are not app archives and stay.
func updateDropStaleArchives(downloads, asset, keep string) {
	entries, err := os.ReadDir(downloads)
	if err != nil {
		return
	}
	asset = sanitizeFileName(asset)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == keep+".part" || !strings.HasSuffix(strings.TrimSuffix(name, ".part"), asset) {
			continue
		}
		if err := os.Remove(filepath.Join(downloads, name)); err != nil {
			logPatch("update: could not remove the old download %s: %v", name, err)
		}
	}
}

// updateSpaceMargin is what an update leaves free on the card at its fullest.
const updateSpaceMargin = int64(32 << 20)

// updateSpaceFloor is the least an update asks for when the archive's size is
// unknown: what the only check before 2026-11-20 asked, whatever the release
// weighed.
const updateSpaceFloor = int64(96 << 20)

// updateSpaceNeed is roughly the most room an update takes at once, from the
// size its release has unpacked. The archive goes once unpacked
// (StageJukaHubUpdate); then the staged tree and the swap journal's copy of
// every file the update replaces (about as much again) are on the card
// together, and the helper writes the new program beside the old one, which
// the quitting JukaHub may still hold for a moment. The program alone is about
// 70 MB now, and the old flat 96 MiB let a card start an update it could not
// finish: it stopped at "no space left on device" while unpacking, backing up
// or swapping. staged: the unpacked tree is on the card already (a retry
// reuses it), so only the backups and the helper's copy are still to come.
func updateSpaceNeed(unpacked int64, staged bool) int64 {
	need := updateSpaceFloor
	if unpacked > 0 {
		// The backups, the program's copy (at most about half the release),
		// and the tree unless it is there already.
		n := unpacked + unpacked/2 + updateSpaceMargin
		if !staged {
			n += unpacked
		}
		if n > need {
			need = n
		}
	}
	return need
}

// updateUnpackedEstimate is how big an archive of archiveBytes unpacks:
// deflate takes the program, which is most of the release, to a little under
// half, so two and a quarter times (0: unknown).
func updateUnpackedEstimate(archiveBytes int64) int64 {
	if archiveBytes <= 0 {
		return 0
	}
	return archiveBytes * 9 / 4
}

// updateMakeRoom checks the card has room for an update of an archive of
// archiveBytes before anything is downloaded or unpacked.
func updateMakeRoom(dir, tag string, archiveBytes int64) error {
	return updateMakeRoomFor(dir, tag, updateUnpackedEstimate(archiveBytes))
}

// updateMakeRoomFor checks the card has room for an update whose release
// unpacks to unpacked bytes (0: unknown, the floor applies). Short of room, it
// first removes what earlier updates that never finished left in the staging
// area (every release tree but tag's, which a retry reuses), then measures
// again. A card that is still short gets a sentence a person can act on, not
// the "no space left on device" an update used to stop at halfway. Where free
// space cannot be measured the update goes ahead.
func updateMakeRoomFor(dir, tag string, unpacked int64) error {
	keep := "app-" + sanitizeFileName(tag)
	staged := false
	if info, err := os.Stat(filepath.Join(dir, "staging", keep+".ready")); err == nil && info.Mode().IsRegular() {
		staged = true
	}
	need := updateSpaceNeed(unpacked, staged)
	free, err := freeBytes(dir)
	if err != nil || free >= need {
		return nil
	}
	if entries, rerr := os.ReadDir(filepath.Join(dir, "staging")); rerr == nil {
		for _, e := range entries {
			name := e.Name()
			if !strings.HasPrefix(name, "app-") || name == keep || name == keep+".ready" {
				continue
			}
			if err := os.RemoveAll(filepath.Join(dir, "staging", name)); err != nil {
				logPatch("update: could not remove the stale staging %s: %v", name, err)
			}
		}
	}
	if free, err = freeBytes(dir); err != nil || free >= need {
		return nil
	}
	return errUpdateNoRoom(need, free)
}

// errUpdateNoRoom is the refusal: how much the update needs and how much is
// free, in megabytes.
func errUpdateNoRoom(need, free int64) error {
	return fmt.Errorf("not enough free space on the %s for this update: it needs about %d MB, %d MB are free. "+
		"Delete some files (or older saved versions under Version history) and try again",
		updateDiskName(), (need+(1<<20)-1)>>20, free>>20)
}

// updateDiskName is what the space messages call the place JukaHub lives on.
func updateDiskName() string {
	if runtime.GOOS == "windows" {
		return "disk"
	}
	return "SD card"
}

// updateDiskFull reports an error that is the card running out of room
// (Linux's ENOSPC, Windows' "not enough space on the disk"), by its text: the
// errors arrive wrapped by the archive, copy and journal code.
func updateDiskFull(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no space left on device") || strings.Contains(msg, "not enough space on the disk")
}

// stageJukaHubArchive unpacks a verified release archive that is already on
// this device into the staging area and records it as the staged update. The
// download above, the update cache and Install from file (upch*.go) all stage
// through it, so an offline install is the same install.
func stageJukaHubArchive(ctx context.Context, rel *githubRelease, archivePath, asset string) error {
	if rel == nil {
		return errors.New("missing release metadata")
	}
	staging, err := stagingDirFor(rel.TagName)
	if err != nil {
		return err
	}
	if err := stageDownloadedRelease(ctx, rel, archivePath, staging); err != nil {
		patchRowStatus(ComponentApp, StatusFailed)
		return err
	}
	recordStagedRelease(rel, asset)
	return nil
}

// stagingDirFor is where a release's staged tree lives.
func stagingDirFor(tag string) (string, error) {
	dir, err := PatchStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "staging", "app-"+sanitizeFileName(tag)), nil
}

// recordStagedRelease marks rel as the staged update OpApplyStagedSwap
// applies.
func recordStagedRelease(rel *githubRelease, asset string) {
	stamp := releaseInfo{Tag: rel.TagName, Date: releaseStampISO(rel), Version: versionString(nil)}

	patchStateMu.Lock()
	patchState.LastUpdateVer = rel.TagName
	patchState.LastUpdateAt = time.Now().UTC().Format(time.RFC3339)
	patchState.LastUpdatePublishedAt = stamp.Date
	patchState.LastUpdateAsset = asset
	patchStateMu.Unlock()
	_ = savePatchState()

	// Refresh the staged marker on disk so a cancelled staging is not mistaken
	// for a complete one: release-info.json is the "ready" marker.
	patchRowStatus(ComponentApp, StatusStaged)
}

// stageDownloadedRelease unpacks a downloaded release archive into the staging
// folder and marks it ready. It is separate from the download so the
// unzip-verify-stamp half can be tested against a local archive, exactly as
// StageJukaHubUpdate uses it.
func stageDownloadedRelease(ctx context.Context, rel *githubRelease, archivePath, staging string) error {
	if rel == nil {
		return errors.New("missing release metadata")
	}
	// Reuse a complete staging tree: startup checks must not redownload the
	// same release after a failed or postponed apply. "Complete" is the ready
	// marker written below, not release-info.json: the archive ships its own
	// stamp, so a tree cut short after the binary and the stamp were unpacked
	// passed for complete and a truncated build could be installed.
	reused := false
	if bin := findStagedBinary(staging); bin != "" {
		if info, err := os.Stat(stagedReadyMarker(staging)); err == nil && info.Mode().IsRegular() {
			reused = true
		}
	}
	if !reused {
		_ = os.Remove(stagedReadyMarker(staging))
		_ = os.RemoveAll(staging)
		if err := os.MkdirAll(staging, 0o700); err != nil {
			return err
		}
		installBarResetProgress()
		installBarPhase(installPhaseExtract)
		updInstallPhase(updStepUnpack)
		// Keep the notification centre's live row in step with the install bar,
		// so the install phase shows there too instead of the stale download.
		notifUpdateDownloadKey(installRunNotifKey(installBar.gen), "JukaHub update — Installing", 0, 0, 0)
		if err := extractSafeProgress(ctx, archivePath, staging, patchMaxEntries, patchMaxExpandBytes, updInstallExtractProgress); err != nil {
			// A half-unpacked tree is never left behind to be picked up later.
			_ = os.RemoveAll(staging)
			return fmt.Errorf("extracting update: %w", err)
		}
	} else {
		logPatch("reusing staged release %s", rel.TagName)
	}
	return finishStagedRelease(rel, staging)
}

// finishStagedRelease checks an unpacked staging tree, stamps it with rel and
// writes the ready marker. A tree rebuilt from a delta or unpacked from a file
// the user picked (upch*.go) is finished exactly like a downloaded one.
func finishStagedRelease(rel *githubRelease, staging string) error {
	if rel == nil {
		return errors.New("missing release metadata")
	}
	newBin := findStagedBinary(staging)
	if newBin == "" {
		return errors.New("archive contains no JukaHub executable")
	}
	info, err := os.Stat(newBin)
	if err != nil || info.IsDir() {
		return errors.New("staged executable is not a regular file")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		if err := os.Chmod(newBin, 0o755); err != nil {
			return fmt.Errorf("staged executable is not executable: %w", err)
		}
	}

	// Stamp the staged tree so the applied installation can report its release
	// date without another network call.
	stamp := releaseInfo{Tag: rel.TagName, Date: releaseStampISO(rel), Version: versionString(nil)}
	if err := writeReleaseInfo(filepath.Dir(newBin), stamp); err != nil {
		logPatch("staged release stamp: %v", err)
	}
	// AtomicWrite keeps a .bak of the previous stamp; never ship that copy.
	_ = os.Remove(releaseInfoPath(filepath.Dir(newBin)) + ".bak")
	// Only now is the tree whole, so only now may a later run reuse it.
	if err := os.WriteFile(stagedReadyMarker(staging), []byte(rel.TagName+"\n"), 0o600); err != nil {
		logPatch("staged release marker: %v", err)
	}
	return nil
}

// stagedReadyMarker is the file written next to a staging tree once it has been
// extracted and stamped in full. It sits beside the tree, not in it, so the
// swap helper never copies it into the installation.
func stagedReadyMarker(staging string) string {
	return staging + ".ready"
}

// stagedInstallFile is one file copied by the swap helper.
type stagedInstallFile struct {
	Src  string // absolute path inside the staging tree
	Name string // destination path relative to the executable directory
	Dest string // absolute destination path
}

// preservedInstallDir is the helper-tool folder next to the executable. A
// release archive may ship a placeholder (or no tools at all), but the tools on
// the device were either downloaded by the user or installed with the package
// and are expensive to re-fetch on handheld Wi-Fi. An app update must leave
// them exactly as they are.
const preservedInstallDir = "required"

// isPreservedInstallPath reports whether a staged relative path belongs to a
// folder the updater keeps untouched.
func isPreservedInstallPath(rel string) bool {
	clean := filepath.ToSlash(filepath.Clean(rel))
	if clean == "." || clean == "" {
		return false
	}
	first, _, _ := strings.Cut(clean, "/")
	return strings.EqualFold(first, preservedInstallDir)
}

// stagedInstallFiles lists the regular files of a staged release, in copy
// order (release-info.json last, so it only marks a completed replacement).
// Files under required/ are skipped: installed helper tools survive an update.
func stagedInstallFiles(installRoot, exeDir string) ([]stagedInstallFile, error) {
	var files []stagedInstallFile
	keptTools := 0
	err := filepath.WalkDir(installRoot, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasPrefix(d.Name(), "apply-update") {
			// Generated swap helper, never part of the installation.
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(installRoot, p)
		if err != nil {
			return err
		}
		if rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return fmt.Errorf("unexpected staged path %q", p)
		}
		if isPreservedInstallPath(rel) {
			keptTools++
			return nil
		}
		files = append(files, stagedInstallFile{
			Src:  p,
			Name: rel,
			Dest: filepath.Join(exeDir, rel),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if keptTools > 0 {
		logPatch("update: preserving %s in %s/", pluralizeCount(keptTools, "installed tool file", "installed tool files"), preservedInstallDir)
	}
	if len(files) == 0 {
		return nil, errors.New("staged release is empty")
	}
	if len(files) > autoUpdateMaxFiles {
		return nil, fmt.Errorf("staged release has %d files (limit %d)", len(files), autoUpdateMaxFiles)
	}
	sort.SliceStable(files, func(i, j int) bool {
		return files[i].Name != releaseInfoFileName && files[j].Name == releaseInfoFileName
	})
	return files, nil
}

// quoteWindowsArg quotes a path for use inside a generated .bat file.
func quoteWindowsArg(p string) string {
	return `"` + strings.ReplaceAll(p, `"`, ``) + `"`
}

// quotePOSIXArg single-quotes a path for use inside a generated shell script.
func quotePOSIXArg(p string) string {
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

// writeSwapScript writes the platform-specific detached helper that replaces
// the staged files, commits (deletes) the journal, and relaunches JukaHub.
// The helper waits for this process to exit and retries while the old
// executable is still locked.
//
// launcherPID is the launcher that started this build (0 when unknown). On
// POSIX the helper uses it two ways: it asks a protocol-aware launcher to
// restart the app in place, and with an older launcher it waits for that
// launcher to finish restoring the stock UI before starting a new one — starting
// two UIs on one framebuffer is the post-update blinking.
func writeSwapScript(scriptPath, exePath string, files []stagedInstallFile, journalPath string, launcherPID int) error {
	return writeSwapScriptFor(runtime.GOOS, scriptPath, exePath, files, journalPath, launcherPID)
}

// writeSwapScriptFor is the testable form: the handshake tests generate the
// POSIX helper on any host, so the device script is covered by CI runs on
// Windows too.
func writeSwapScriptFor(goos, scriptPath, exePath string, files []stagedInstallFile, journalPath string, launcherPID int) error {
	var b strings.Builder
	if goos == "windows" {
		b.WriteString("@echo off\r\n")
		b.WriteString("rem JukaHub apply-update helper (generated by Patch; do not edit)\r\n")
		b.WriteString("setlocal\r\n")
		b.WriteString("set \"EXE=" + strings.ReplaceAll(exePath, `"`, ``) + "\"\r\n")
		b.WriteString("set \"JOURNAL=" + strings.ReplaceAll(journalPath, `"`, ``) + "\"\r\n")
		// The waits use ping, not timeout: timeout exits at once ("Input
		// redirection is not supported") when stdin is not a console, and the
		// helper's stdin is NUL, so the old script never waited for JukaHub to
		// exit and burned its 30 copy retries in a blink.
		b.WriteString("ping -n 3 127.0.0.1 >nul\r\n")
		exeDir := swapParentDir(exePath)
		made := map[string]bool{}
		for _, f := range files {
			// copy /y cannot create a folder; a release file in one this
			// installation lacks would fail every retry (ensureInstallDirs).
			if dir := swapParentDir(f.Dest); dir != "" && !strings.EqualFold(dir, exeDir) && !made[strings.ToLower(dir)] {
				made[strings.ToLower(dir)] = true
				b.WriteString("if not exist " + quoteWindowsArg(dir+`\`) + " mkdir " + quoteWindowsArg(dir) + " >nul 2>nul\r\n")
			}
			b.WriteString("call :copyloop " + quoteWindowsArg(f.Src) + " " + quoteWindowsArg(f.Dest) + " || goto fail\r\n")
		}
		b.WriteString("del /f /q \"%JOURNAL%\" >nul 2>nul\r\n")
		b.WriteString("start \"\" \"%EXE%\"\r\n")
		b.WriteString("exit /b 0\r\n")
		b.WriteString(":copyloop\r\n")
		b.WriteString("set /a tries=0\r\n")
		b.WriteString(":retry\r\n")
		// %~1 strips the quotes the call passed, so they are put back: unquoted,
		// a path with a space (C:\Users\John Smith\...) split into several
		// arguments and every copy failed.
		b.WriteString("copy /y \"%~1\" \"%~2\" >nul 2>nul && exit /b 0\r\n")
		b.WriteString("set /a tries+=1\r\n")
		b.WriteString("if %tries% geq 30 exit /b 9\r\n")
		b.WriteString("ping -n 2 127.0.0.1 >nul\r\n")
		b.WriteString("goto retry\r\n")
		b.WriteString(":fail\r\n")
		// Put JukaHub back. The copies that failed are the new build's, so the
		// running one is still in place, and a desktop install has no launcher
		// to start it: the update used to end with the app closed and nothing
		// on screen, its journal waiting for a next start the user had to find
		// by hand.
		b.WriteString("if exist \"%EXE%\" start \"\" \"%EXE%\"\r\n")
		b.WriteString("exit /b 9\r\n")
	} else {
		b.WriteString("#!/bin/sh\n")
		b.WriteString("# JukaHub apply-update helper (generated by Patch; do not edit)\n")
		// The script runs on the device, so its paths are POSIX: build them with
		// `path` rather than the host's filepath (a release cross-built on a
		// Windows host would otherwise write backslashes /mnt can not open).
		posixDir := path.Dir(filepath.ToSlash(exePath))
		posixExe := filepath.ToSlash(exePath)
		launcher := path.Join(posixDir, "launch.sh")
		b.WriteString("EXE=" + quotePOSIXArg(posixExe) + "\n")
		b.WriteString("LAUNCHER=" + quotePOSIXArg(launcher) + "\n")
		b.WriteString("JOURNAL=" + quotePOSIXArg(filepath.ToSlash(journalPath)) + "\n")
		b.WriteString("DIR=" + quotePOSIXArg(posixDir) + "\n")
		b.WriteString("PENDING=\"$DIR/" + restartPendingName + "\"\n")
		b.WriteString("SWAPPED=\"$DIR/" + restartSwappedName + "\"\n")
		b.WriteString("FAILED=\"$DIR/" + restartFailedName + "\"\n")
		b.WriteString("LAUNCHER_PID=" + strconv.Itoa(launcherPID) + "\n")
		// The helper runs detached with nowhere to print. Its errors (cp's
		// "cannot create ...") go to a log beside it, which the next start
		// quotes in its own log when it has to finish or undo this swap
		// (update_resume.go). touch first: exec is a special built-in, and a
		// redirection it cannot open would end the script before any copy.
		b.WriteString("LOG=" + quotePOSIXArg(path.Join(path.Dir(filepath.ToSlash(scriptPath)), swapHelperLogName)) + "\n")
		b.WriteString("if touch \"$LOG\" 2>/dev/null; then exec 2>\"$LOG\"; fi\n")
		b.WriteString("sleep 2\n")
		made := map[string]bool{}
		for _, f := range files {
			// Write next to the target and rename: works even if the old binary
			// is still mapped by the exiting process.
			src, dest := filepath.ToSlash(f.Src), filepath.ToSlash(f.Dest)
			// cp cannot create the folder of a file a release adds in a new
			// one (bin/, lib/); see ensureInstallDirs.
			if dir := path.Dir(dest); dir != posixDir && !made[dir] {
				made[dir] = true
				b.WriteString("mkdir -p " + quotePOSIXArg(dir) + " 2>/dev/null\n")
			}
			b.WriteString("cp -f " + quotePOSIXArg(src) + " " + quotePOSIXArg(dest+".new") + " || { : > \"$FAILED\"; exit 5; }\n")
			b.WriteString("mv -f " + quotePOSIXArg(dest+".new") + " " + quotePOSIXArg(dest) + " || { : > \"$FAILED\"; exit 6; }\n")
		}
		// FAT-formatted SD cards may not support chmod; the extracted mode is
		// already executable there, so never fail the swap on it.
		b.WriteString("chmod 755 \"$EXE\" 2>/dev/null || true\n")
		b.WriteString("rm -f \"$JOURNAL\" || true\n")
		// A protocol-aware launcher is waiting for this verdict and restarts the
		// new build itself; spawning a second launcher here is what put two UIs
		// on the screen.
		b.WriteString("if [ -f \"$PENDING\" ] && [ \"$LAUNCHER_PID\" -gt 0 ] 2>/dev/null && kill -0 \"$LAUNCHER_PID\" 2>/dev/null; then\n")
		b.WriteString("    : > \"$SWAPPED\"\n")
		b.WriteString("    exit 0\n")
		b.WriteString("fi\n")
		b.WriteString("rm -f \"$PENDING\" \"$FAILED\"\n")
		// Older launcher: it restores MainUI as this process exits. Give it the
		// time to finish before starting a new launcher, or both UIs run at once.
		b.WriteString("n=0\n")
		b.WriteString("while [ \"$LAUNCHER_PID\" -gt 0 ] 2>/dev/null && kill -0 \"$LAUNCHER_PID\" 2>/dev/null && [ \"$n\" -lt 20 ]; do\n")
		b.WriteString("    n=$((n + 1))\n")
		b.WriteString("    sleep 1\n")
		b.WriteString("done\n")
		// The device launcher exports LD_LIBRARY_PATH before starting JukaHub;
		// restart through it when present.
		b.WriteString("if [ -f \"$LAUNCHER\" ]; then nohup sh \"$LAUNCHER\" >/dev/null 2>&1 &\n")
		b.WriteString("else nohup \"$EXE\" >/dev/null 2>&1 & fi\n")
		b.WriteString("exit 0\n")
	}
	return os.WriteFile(scriptPath, []byte(b.String()), 0o700)
}

// confirmAppliedUpdate clears a staged marker once the running installation is
// the staged release (the swap helper copied release-info.json last). It runs
// at startup, after interrupted journals have been rolled back.
func confirmAppliedUpdate() {
	patchStateMu.Lock()
	tag := patchState.LastUpdateVer
	stagedAt := patchState.LastUpdatePublishedAt
	patchStateMu.Unlock()
	if tag == "" {
		return
	}
	info := readInstalledReleaseInfo()
	if info.Tag != tag {
		return
	}
	// This start is the restart the update makes: a relaunch, not a fresh start.
	updateAppliedThisStart = true
	patchStateMu.Lock()
	patchState.InstalledReleaseTag = tag
	patchState.InstalledReleaseAt = info.Date
	if patchState.InstalledReleaseAt == "" {
		patchState.InstalledReleaseAt = stagedAt
	}
	patchState.LastUpdateVer = ""
	patchState.AvailableUpdateTag = ""
	patchState.AvailableUpdateAt = ""
	patchState.AvailableUpdateSeenAt = ""
	patchState.AvailableUpdateAsset = ""
	patchState.AvailableUpdateDigest = ""
	patchState.AvailableUpdateSize = 0
	patchStateMu.Unlock()
	_ = savePatchState()
	if dir, err := PatchStateDir(); err == nil {
		staging := filepath.Join(dir, "staging", "app-"+sanitizeFileName(tag))
		_ = os.RemoveAll(staging)
		_ = os.Remove(stagedReadyMarker(staging))
		// Releases staged by updates that never finished are dead weight now.
		pruneStaleStagingTrees(dir)
	}
	trophyEvent(tkUpdate)
	logPatch("JukaHub updated to release %s", tag)
}

// installedBuildTimeLabel renders the compile stamp for diagnostics: full UTC
// time when the build carried one, otherwise the release/build date.
func installedBuildTimeLabel() string {
	if t, ok := parseReleaseTimestamp(buildTime); ok {
		return t.Format("2006-01-02 15:04 UTC")
	}
	return installedBuildDate()
}
