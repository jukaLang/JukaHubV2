package main

// forceversion.go — "Install a specific version…" in the Patch scene.
//
// An update only ever goes forward: releaseIsNewerThanInstalled refuses a
// release that is not newer than the running build, and Version history can
// only bring back a build this device kept. Neither reaches an older release
// the card no longer holds, nor puts a version back while a different one is
// loaded — what a device stranded by a wrong or a bad build needs. The picker
// lists the published app releases that carry this device's archive and
// installs the chosen one through the same verified download, staging,
// journal and swap path every update takes: the battery gate, the free-space
// check, the signed manifest, the checksum and the rollback journal all stay.
// A forced install is a normal install that skips one comparison.
//
// A step back has to stick. The swap is recorded with its own reason
// (uhistReasonForce), and at the next start uhistSwapCommitted keeps the build
// it replaced off the offer list — the rule a rollback already follows
// (uhistSkipped) — so the update check, the day-out install and the update
// cache cannot quietly put the newer build back. A release published after the
// one left behind is still offered, so the device is never stuck on the old
// build either.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	// forceInstallListMax bounds the picker. Thirty published app builds are
	// about the last six months, and a release older than the asset names this
	// device installs cannot be offered anyway.
	forceInstallListMax = 30
	// forceInstallTagsAPI is one release by tag: the full asset list with the
	// digests a download is verified against, without walking the list.
	forceInstallTagsAPI = "https://api.github.com/repos/jukaLang/JukaHubV2/releases/tags/"
)

// forceInstallFetch reads one GitHub API address. A variable so a test can
// serve a refusal or a canned list without the network (and without spending
// the hourly lookups a handheld shares with everything else on its network).
var forceInstallFetch = func(ctx context.Context, url string) ([]byte, error) {
	return fetchBounded(ctx, newPatchClient(), url, patchMaxMetadata)
}

// errForceInstallOffline is what a forced install without a connection says.
// The release may already be on the card; "Install from file…" is the offline
// route for that.
var errForceInstallOffline = errors.New("connect to Wi-Fi to download another version — Install from file… works offline")

// forceInstallReleases lists the published JukaHub app releases this device can
// install, newest first.
func forceInstallReleases(ctx context.Context) ([]githubRelease, error) {
	data, err := forceInstallFetch(ctx, jukaHubReleasesListAPI)
	if err != nil {
		return nil, err
	}
	var list []githubReleaseListed
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("reading the release list: %w", err)
	}
	target, err := jukaHubUpdateTargetFor(DetectDevice(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	return pickForceInstallReleases(list, target.Asset, forceInstallListMax), nil
}

// pickForceInstallReleases keeps what the picker may offer: published JukaHub
// builds whose asset list carries this device's archive, newest first by
// publication time. A release whose API entry has no asset list at all is kept
// — the install says so plainly if the archive is not there — and one whose
// list holds only other platforms' builds is dropped, so the picker never
// offers an archive this device cannot use.
func pickForceInstallReleases(list []githubReleaseListed, asset string, limit int) []githubRelease {
	type ranked struct {
		rel githubRelease
		at  time.Time
	}
	out := make([]ranked, 0, len(list))
	for i := range list {
		r := &list[i]
		if r.Draft || !jukaHubReleaseTag(r.TagName) {
			continue
		}
		if len(r.Assets) > 0 && !releaseHasAsset(&r.githubRelease, asset) {
			continue
		}
		at, ok := releasePublishedTime(&r.githubRelease)
		if !ok {
			continue
		}
		out = append(out, ranked{rel: r.githubRelease, at: at})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at.After(out[j].at) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	rels := make([]githubRelease, 0, len(out))
	for _, r := range out {
		rels = append(rels, r.rel)
	}
	return rels
}

// releaseHasAsset reports whether the release ships an asset called name.
func releaseHasAsset(rel *githubRelease, name string) bool {
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, name) {
			return true
		}
	}
	return false
}

// forceInstallAssetSize is the size of this device's archive in rel, or 0 when
// the release does not say (the picker then leaves the size out).
func forceInstallAssetSize(rel *githubRelease) int64 {
	target, err := jukaHubUpdateTargetFor(DetectDevice(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return 0
	}
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, target.Asset) {
			return a.Size
		}
	}
	return 0
}

// forceInstallOlderThanInstalled reports whether rel was published before the
// running build. It compares times alone: a release the updater was told not to
// offer again still reads as newer here, which is what the picker's badge and
// the confirmation's warning have to say.
func forceInstallOlderThanInstalled(rel *githubRelease) bool {
	at, ok := releasePublishedTime(rel)
	if !ok {
		return false
	}
	installed, known := installedReleaseTime()
	return known && at.Before(installed)
}

// forceInstallReleaseByTag asks GitHub for one release by tag. The list the
// picker drew from answers when the single-release lookup does not (its entry
// carries the asset list and digests too), so a rate-limited API still installs
// the version the user chose.
func forceInstallReleaseByTag(ctx context.Context, tag string) (*githubRelease, error) {
	tag = strings.TrimSpace(tag)
	if !validReleaseNotesTag(tag) || !jukaHubReleaseTag(tag) {
		return nil, fmt.Errorf("%q is not a JukaHub release", tag)
	}
	data, err := forceInstallFetch(ctx, forceInstallTagsAPI+url.PathEscape(tag))
	if err == nil {
		var rel githubRelease
		jerr := json.Unmarshal(data, &rel)
		switch {
		case jerr != nil:
			err = jerr
		case !strings.EqualFold(rel.TagName, tag):
			err = fmt.Errorf("GitHub answered with %q for %s", rel.TagName, tag)
		default:
			return &rel, nil
		}
	}
	rels, lerr := forceInstallReleases(ctx)
	if lerr != nil {
		return nil, fmt.Errorf("looking up %s: %w", tag, err)
	}
	for i := range rels {
		if strings.EqualFold(rels[i].TagName, tag) {
			return &rels[i], nil
		}
	}
	return nil, fmt.Errorf("%s is no longer in the release list", tag)
}

// forceInstallJukaHubTag installs the release named by tag. rel is the entry
// the picker showed; it is used when the lookup fails (an API that ran out of
// lookups), and a fresh copy is preferred because it carries current digests.
func forceInstallJukaHubTag(ctx context.Context, config *Config, tag string, rel *githubRelease) error {
	fresh, err := forceInstallReleaseByTag(ctx, tag)
	if err != nil {
		if rel == nil || !strings.EqualFold(rel.TagName, tag) {
			return err
		}
		logPatch("update: could not look %s up again (%v); installing the entry the list showed", tag, err)
		fresh = rel
	}
	return forceInstallJukaHubRelease(ctx, config, fresh)
}

// forceInstallJukaHubRelease installs rel even when it is not newer than the
// running build — or is the very version already installed. Everything after
// the version check is the ordinary update path.
func forceInstallJukaHubRelease(ctx context.Context, config *Config, rel *githubRelease) error {
	// The swap below replaces the running executable, so the charger rule
	// applies before a download starts (autoupdate.go).
	if err := updateBatteryGate(); err != nil {
		return err
	}
	if rel == nil {
		return errors.New("missing release metadata")
	}
	if !jukaHubReleaseTag(rel.TagName) {
		return fmt.Errorf("%s is not a JukaHub app release", rel.TagName)
	}
	if !IsOnline() {
		return errForceInstallOffline
	}
	// The download wants the connection, and the staging area: a background
	// prefetch of another release could record its own tag as the staged one
	// after this install has staged its own.
	upchCancelBackground()
	logPatch("update: forced install of %s requested; the installed build is %s", rel.TagName, versionString(config))
	if err := StageJukaHubUpdate(ctx, config, rel); err != nil {
		return updateExplainDiskFull(err)
	}
	return updateExplainDiskFull(opApplyStagedSwap(ctx, config, uhistReasonForce))
}
