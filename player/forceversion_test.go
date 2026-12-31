package main

// forceversion_test.go — the release list behind "Install a specific version…"
// (forceversion.go), and the rule that keeps a forced step back from being
// undone by the next update check (uhist.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// listedRelease is one entry of GitHub's release list: an app build when tag is
// one, with the asset names it publishes.
func listedRelease(tag, published string, prerelease, draft bool, assets ...string) githubReleaseListed {
	rel := githubRelease{TagName: tag, PublishedAt: published, Prerelease: prerelease}
	for _, a := range assets {
		rel.Assets = append(rel.Assets, githubAsset{Name: a, Size: 1024})
	}
	return githubReleaseListed{githubRelease: rel, Draft: draft}
}

func forceInstallTags(rels []githubRelease) []string {
	out := make([]string, 0, len(rels))
	for _, r := range rels {
		out = append(out, r.TagName)
	}
	return out
}

func assertForceInstallTags(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("releases = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("releases = %v, want %v", got, want)
		}
	}
}

func TestPickForceInstallReleasesNewestFirst(t *testing.T) {
	list := []githubReleaseListed{
		listedRelease("JukaHub-20261101000000", "2026-11-01T00:00:00Z", false, false, "JukaHub-Windows.zip"),
		// A rolling emulator release: no JukaHub in it at all.
		listedRelease("cores-aarch64", "2026-11-25T00:00:00Z", false, false, "cores.zip"),
		listedRelease("JukaHub-20261120000000", "2026-11-20T00:00:00Z", false, false, "JukaHub-Windows.zip"),
		// A draft is not published, so it cannot be installed.
		listedRelease("JukaHub-20261110000000", "2026-11-10T00:00:00Z", false, true, "JukaHub-Windows.zip"),
		// A prerelease is installable on purpose: that is what a forced
		// install is for.
		listedRelease("JukaHub-20261115000000", "2026-11-15T00:00:00Z", true, false, "JukaHub-Windows.zip"),
		// An app release for another platform.
		listedRelease("JukaHub-20261105000000", "2026-11-05T00:00:00Z", false, false, "JukaHub-Trimui.zip"),
	}
	got := forceInstallTags(pickForceInstallReleases(list, "JukaHub-Windows.zip", 10))
	assertForceInstallTags(t, got,
		"JukaHub-20261120000000", "JukaHub-20261115000000", "JukaHub-20261101000000")
}

func TestPickForceInstallReleasesKeepsAReleaseWithoutAnAssetList(t *testing.T) {
	// The latest-release page and an old API entry carry no asset list; the
	// install says plainly whether the archive is there, so the picker keeps
	// them rather than hiding a release that probably installs fine.
	list := []githubReleaseListed{
		listedRelease("JukaHub-20261017000000", "2026-10-17T00:00:00Z", false, false),
	}
	got := pickForceInstallReleases(list, "JukaHub-Windows.zip", 10)
	if len(got) != 1 || got[0].TagName != "JukaHub-20261017000000" {
		t.Fatalf("releases = %v, want the listless release kept", forceInstallTags(got))
	}
}

func TestPickForceInstallReleasesHonoursTheLimit(t *testing.T) {
	list := []githubReleaseListed{
		listedRelease("JukaHub-20261017000000", "2026-10-17T00:00:00Z", false, false, "JukaHub-Windows.zip"),
		listedRelease("JukaHub-20261120000000", "2026-11-20T00:00:00Z", false, false, "JukaHub-Windows.zip"),
		listedRelease("JukaHub-20261101000000", "2026-11-01T00:00:00Z", false, false, "JukaHub-Windows.zip"),
	}
	got := forceInstallTags(pickForceInstallReleases(list, "JukaHub-Windows.zip", 2))
	assertForceInstallTags(t, got, "JukaHub-20261120000000", "JukaHub-20261101000000")
}

// withForceInstallFetch answers GitHub with canned bytes (or a refusal) and
// records every address asked for.
func withForceInstallFetch(t *testing.T, reply func(url string) ([]byte, error)) *[]string {
	t.Helper()
	var asked []string
	prev := forceInstallFetch
	forceInstallFetch = func(ctx context.Context, url string) ([]byte, error) {
		asked = append(asked, url)
		return reply(url)
	}
	t.Cleanup(func() { forceInstallFetch = prev })
	return &asked
}

func forceInstallTestTarget(t *testing.T) jukaHubUpdateTarget {
	t.Helper()
	target, err := jukaHubUpdateTargetFor(DetectDevice(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatalf("update target: %v", err)
	}
	return target
}

func TestForceInstallReleasesReadsGitHubsListAndKeepsOnlyAppBuilds(t *testing.T) {
	target := forceInstallTestTarget(t)
	list := []githubReleaseListed{
		listedRelease("JukaHub-20261120000000", "2026-11-20T00:00:00Z", false, false, target.Asset),
		listedRelease("JukaHub-20261110000000", "2026-11-10T00:00:00Z", false, true, target.Asset),
		listedRelease("cores-aarch64", "2026-11-25T00:00:00Z", false, false, target.Asset),
		listedRelease("ppsspp-tg5040", "2026-11-24T00:00:00Z", false, false, target.Asset),
		listedRelease("JukaHub-20261115000000", "2026-11-15T00:00:00Z", false, false, "JukaHub-Another-Platform.zip"),
	}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	withForceInstallFetch(t, func(string) ([]byte, error) { return data, nil })
	rels, err := forceInstallReleases(context.Background())
	if err != nil {
		t.Fatalf("forceInstallReleases: %v", err)
	}
	assertForceInstallTags(t, forceInstallTags(rels), "JukaHub-20261120000000")
}

func TestForceInstallReleasesEmptyListIsNotAnError(t *testing.T) {
	withForceInstallFetch(t, func(string) ([]byte, error) { return []byte("[]"), nil })
	rels, err := forceInstallReleases(context.Background())
	if err != nil {
		t.Fatalf("an empty release list is not a failure: %v", err)
	}
	if len(rels) != 0 {
		t.Fatalf("releases = %v, want none", forceInstallTags(rels))
	}
}

// The picker must say why it has nothing: a rate-limited or offline lookup is
// not "no releases exist", and an empty list with no reason looks exactly like
// that.
func TestForceInstallReleasesRateLimitAndOfflineAreReported(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"rate limit", fmt.Errorf("HTTP 403 from %s (GitHub's limit of lookups an hour from this network is used up)", jukaHubReleasesListAPI), "403"},
		{"offline", errors.New("dial tcp: no route to host"), "no route to host"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withForceInstallFetch(t, func(string) ([]byte, error) { return nil, tc.err })
			prev := upchUI
			t.Cleanup(func() {
				upchUI = prev
			})
			rels, err := forceInstallReleases(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.want)
			}
			upchApplyReleaseList(rels, err)
			if upchUI.releasesNote == "" {
				t.Fatal("the picker shows an empty list without saying why")
			}
			if !strings.Contains(upchUI.releasesNote, tc.want) {
				t.Fatalf("picker note = %q, want it to mention %q", upchUI.releasesNote, tc.want)
			}
			if n := len(upchUI.releases); n != 0 {
				t.Fatalf("picker rows = %d, want none", n)
			}
		})
	}
	// An empty answer is the one case that is not an error, and it reads as
	// an empty picker rather than a failure.
	withForceInstallFetch(t, func(string) ([]byte, error) { return []byte("[]"), nil })
	prev := upchUI
	t.Cleanup(func() { upchUI = prev })
	rels, err := forceInstallReleases(context.Background())
	upchApplyReleaseList(rels, err)
	if err != nil || upchUI.releasesNote != "" || len(upchUI.releases) != 0 {
		t.Fatalf("empty list: err=%v note=%q rows=%d", err, upchUI.releasesNote, len(upchUI.releases))
	}
}

func TestForceInstallReleaseByTagReadsTheRelease(t *testing.T) {
	target := forceInstallTestTarget(t)
	rel := githubRelease{TagName: "JukaHub-20261017211513", PublishedAt: "2026-10-17T21:15:14Z"}
	rel.Assets = []githubAsset{{Name: target.Asset, Size: 4096}}
	data, err := json.Marshal(rel)
	if err != nil {
		t.Fatal(err)
	}
	asked := withForceInstallFetch(t, func(url string) ([]byte, error) {
		if strings.HasPrefix(url, forceInstallTagsAPI) {
			return data, nil
		}
		return nil, fmt.Errorf("unexpected %s", url)
	})
	got, err := forceInstallReleaseByTag(context.Background(), rel.TagName)
	if err != nil {
		t.Fatalf("forceInstallReleaseByTag: %v", err)
	}
	if got.TagName != rel.TagName || len(got.Assets) != 1 {
		t.Fatalf("release = %+v, want the tagged one with its assets", got)
	}
	if len(*asked) != 1 || !strings.HasPrefix((*asked)[0], forceInstallTagsAPI) {
		t.Fatalf("asked for %v, want one tags lookup", *asked)
	}
}

func TestForceInstallReleaseByTagFallsBackToTheList(t *testing.T) {
	target := forceInstallTestTarget(t)
	list := []githubReleaseListed{
		listedRelease("JukaHub-20261017211513", "2026-10-17T21:15:14Z", false, false, target.Asset),
	}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	// The single-release lookup is refused (the hourly limit); the list still
	// answers, and the chosen version installs from its entry.
	withForceInstallFetch(t, func(url string) ([]byte, error) {
		if strings.HasPrefix(url, forceInstallTagsAPI) {
			return nil, errors.New("HTTP 403 from api.github.com")
		}
		return data, nil
	})
	rel, err := forceInstallReleaseByTag(context.Background(), "JukaHub-20261017211513")
	if err != nil {
		t.Fatalf("forceInstallReleaseByTag: %v", err)
	}
	if rel.TagName != "JukaHub-20261017211513" {
		t.Fatalf("release = %q, want the listed one", rel.TagName)
	}
}

func TestForceInstallReleaseByTagRefusesWhatItCannotInstall(t *testing.T) {
	target := forceInstallTestTarget(t)
	// Rolling emulator and core releases are not JukaHub builds, and a tag the
	// list does not hold cannot be installed by a stale picker.
	empty := withForceInstallFetch(t, func(string) ([]byte, error) { return []byte("[]"), nil })
	for _, tag := range []string{"cores-aarch64", "ppsspp-tg5040", "", "JukaHub-20261017211513/../x"} {
		if _, err := forceInstallReleaseByTag(context.Background(), tag); err == nil {
			t.Fatalf("%q was accepted as a JukaHub release", tag)
		}
	}
	if len(*empty) != 0 {
		t.Fatalf("an unusable tag reached the network: %v", *empty)
	}
	list := []githubReleaseListed{listedRelease("JukaHub-20261120000000", "2026-11-20T00:00:00Z", false, false, target.Asset)}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	withForceInstallFetch(t, func(url string) ([]byte, error) {
		if strings.HasPrefix(url, forceInstallTagsAPI) {
			return nil, errors.New("HTTP 404")
		}
		return data, nil
	})
	if _, err := forceInstallReleaseByTag(context.Background(), "JukaHub-20261017211513"); err == nil ||
		!strings.Contains(err.Error(), "no longer in the release list") {
		t.Fatalf("err = %v, want a release-list refusal", err)
	}
}

func TestUhistForceSkipTagOnlyWhenGoingBack(t *testing.T) {
	newer := uhistPending{
		FromTag: "JukaHub-20261130000000", FromDate: "2026-11-30T00:00:00Z",
		ToTag: "JukaHub-20261017000000", ToDate: "2026-10-17T00:00:00Z",
	}
	if got := uhistForceSkipTag(newer); got != newer.FromTag {
		t.Fatalf("skip = %q, want the build the step back left behind (%q)", got, newer.FromTag)
	}
	forward := uhistPending{
		FromTag: newer.ToTag, FromDate: newer.ToDate,
		ToTag: newer.FromTag, ToDate: newer.FromDate,
	}
	if got := uhistForceSkipTag(forward); got != "" {
		t.Fatalf("a forced install that went forward suppressed %q", got)
	}
	if got := uhistForceSkipTag(uhistPending{FromTag: newer.FromTag}); got != "" {
		t.Fatalf("without dates the direction is unknown, yet %q was suppressed", got)
	}
}

func TestUhistSwapCommittedForcedInstallKeepsTheLeftBuildOff(t *testing.T) {
	withTempPatchState(t)
	dir := t.TempDir()
	p := uhistPending{
		Reason:  uhistReasonForce,
		FromTag: "JukaHub-20261130000000", FromDate: "2026-11-30T00:00:00Z",
		ToTag: "JukaHub-20261017000000", ToDate: "2026-10-17T00:00:00Z",
	}
	uhistSwapCommitted(dir, p)
	if got := uhistReadState(dir).SkipTag; got != p.FromTag {
		t.Fatalf("skip = %q, want %q: the updater may not re-offer the build the user left", got, p.FromTag)
	}
}

func TestUhistSwapCommittedForcedForwardInstallClearsTheSkip(t *testing.T) {
	withTempPatchState(t)
	dir := t.TempDir()
	uhistWriteState(dir, uhistStateFile{SkipTag: "JukaHub-20261201000000"})
	p := uhistPending{
		Reason:  uhistReasonForce,
		FromTag: "JukaHub-20261017000000", FromDate: "2026-10-17T00:00:00Z",
		ToTag: "JukaHub-20261201000000", ToDate: "2026-12-01T00:00:00Z",
	}
	uhistSwapCommitted(dir, p)
	if got := uhistReadState(dir).SkipTag; got != "" {
		t.Fatalf("skip = %q after a forward forced install, want it cleared", got)
	}
}
