package main

// forceversion_test.go — the release list behind "Install a specific version…"
// (forceversion.go), and the rule that keeps a forced step back from being
// undone by the next update check (uhist.go).

import "testing"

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
