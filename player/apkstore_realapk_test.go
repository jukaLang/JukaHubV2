package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestApkStoreRealEngineAPK checks the store path against a real Godot APK.
// It is opt-in because the fixture is large and not part of the repository:
// set JUKAHUB_REAL_ENGINE_APK to the APK's path (for example Astro Strike).
func TestApkStoreRealEngineAPK(t *testing.T) {
	apk := os.Getenv("JUKAHUB_REAL_ENGINE_APK")
	if apk == "" {
		t.Skip("set JUKAHUB_REAL_ENGINE_APK to a Godot APK to run the real-APK engine store check")
	}
	apk, err := filepath.Abs(apk)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(apk); err != nil {
		t.Fatalf("real engine APK: %v", err)
	}

	info := apkStoreAnalyze(apk, false)
	if info.Engine != apkEngineGodot || info.Tier != apkTierNative || !info.Tier.canAdd() {
		t.Fatalf("real Godot APK: engine=%q tier=%v addable=%v verdict=%q why=%q", info.Engine, info.Tier,
			info.Tier.canAdd(), info.Verdict, info.Why)
	}
	if info.MainLib != "libgodot_android.so" || info.EntryLib != "lib/arm64-v8a/libgodot_android.so" {
		t.Fatalf("real Godot APK library selection: main=%q entry=%q", info.MainLib, info.EntryLib)
	}
	if info.Screenless {
		t.Fatalf("real Godot APK was marked screenless: %q", info.Why)
	}
	if title, _, gated := apkStoreLaunchNotice(info); gated {
		t.Fatalf("real Godot APK asks before starting (sheet title %q)", title)
	}
	if !apkStoreCanAddDownloaded(info) {
		t.Fatal("real Godot APK is not offered the Store install path")
	}
	profile, err := apkStoreBuildProfile(info, []string{filepath.Dir(apk)})
	if err != nil {
		t.Fatalf("real Godot profile: %v", err)
	}
	if profile.Runtime != gameRuntimeAndroidPak || profile.MainLib != "libgodot_android.so" || profile.JavaOnly {
		t.Fatalf("real Godot profile: runtime=%q main=%q javaOnly=%v", profile.Runtime, profile.MainLib, profile.JavaOnly)
	}
	// The Store's install gate accepts the real APK against its catalogue
	// entry, when the built-in catalogue carries the package.
	catalog, err := parseApkStoreCatalog(apkStoreCatalogJSON)
	if err != nil {
		t.Fatal(err)
	}
	var entry apkStoreCatalogEntry
	for _, e := range catalog.Entries {
		if e.Package == info.Manifest.Package {
			entry = e
			break
		}
	}
	if entry.ID == "" {
		t.Skipf("no built-in catalogue entry for %s", info.Manifest.Package)
	}
	if err := apkStoreCheckInstall(entry, info); err != nil {
		t.Fatalf("real Godot APK rejected by the install gate: %v", err)
	}
}

// TestApkStoreRealJavaAPK checks the store path against a real, downloaded
// Java-only APK. It is opt-in because the fixture is large and not part of the
// repository: set JUKAHUB_REAL_APK to the APK's path to run it.
func TestApkStoreRealJavaAPK(t *testing.T) {
	apk := os.Getenv("JUKAHUB_REAL_APK")
	if apk == "" {
		t.Skip("set JUKAHUB_REAL_APK to a Java-only APK to run the real-APK store check")
	}
	apk, err := filepath.Abs(apk)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(apk); err != nil {
		t.Fatalf("real APK: %v", err)
	}

	info := apkStoreAnalyze(apk, false)
	if info.Tier != apkTierJava || !info.Tier.canAdd() {
		t.Fatalf("real Java-only APK: tier=%v addable=%v verdict=%q why=%q", info.Tier, info.Tier.canAdd(),
			info.Verdict, info.Why)
	}
	if info.Verdict != apkJavaVerdict {
		t.Fatalf("real Java-only verdict is %q, want %q", info.Verdict, apkJavaVerdict)
	}
	if !strings.Contains(info.Why, "drawn at 60 fps") {
		t.Fatalf("real Java-only explanation does not say the views are drawn: %q", info.Why)
	}
	if info.Manifest.Package == "" || info.Manifest.Launcher == "" {
		t.Fatalf("real APK manifest was not read: package=%q launcher=%q err=%q", info.Manifest.Package,
			info.Manifest.Launcher, info.ManifestErr)
	}
	if info.MainLib != "" {
		t.Fatalf("real Java-only APK got a native main library: %q", info.MainLib)
	}

	libs, err := inspectAndroidPak(apk, "")
	if err != nil {
		t.Fatalf("real Java-only APK is not launchable: %v", err)
	}
	// This APK ships a Java entry plus native helper libraries (libgdx). The
	// store's Java tier starts the Java activity; MainLib stays empty so the
	// runner takes that path and never treats a helper .so as the entry.
	if libs.MainLib == "" && !libs.Java {
		t.Fatalf("real Java-only triage found neither a main library nor the Java path: %+v", libs)
	}

	profile, err := apkStoreBuildProfile(info, []string{filepath.Dir(apk)})
	if err != nil {
		t.Fatalf("real Java-only profile: %v", err)
	}
	if profile.Runtime != gameRuntimeAndroidPak || profile.MainLib != "" || !profile.JavaOnly {
		t.Fatalf("real Java-only profile: runtime=%q main=%q javaOnly=%v", profile.Runtime, profile.MainLib, profile.JavaOnly)
	}
	// The normal launch path re-triages and finds libgdx helpers; the profile's
	// Java marker must still pass an empty ANDROIDPAK_MAINLIB.
	if got := androidPakMainLib(profile, libs); got != "" {
		t.Fatalf("normal launch would pass main library %q for a Java profile", got)
	}
	if !strings.Contains(profile.Notes, "draws the views it builds") ||
		!strings.Contains(profile.Notes, "log names the first exception") {
		t.Fatalf("real Java-only profile notes are not honest about the screen and stop point: %q", profile.Notes)
	}

	// Exercise the real add path, not only the profile builder: the profile
	// must reach the Games catalog with its Java marker intact.
	prevDir, prevRoots := gameProfilesDirOverride, gameProfileRootsOverride
	gameProfilesDirOverride = t.TempDir()
	gameProfileRootsOverride = []string{filepath.Dir(apk)}
	invalidateGameProfileCache()
	t.Cleanup(func() {
		gameProfilesDirOverride, gameProfileRootsOverride = prevDir, prevRoots
		invalidateGameProfileCache()
	})
	added, err := apkStoreAddProfile(info)
	if err != nil {
		t.Fatalf("real Java-only add: %v", err)
	}
	if !added.JavaOnly || added.MainLib != "" {
		t.Fatalf("added Java-only profile: javaOnly=%v main=%q", added.JavaOnly, added.MainLib)
	}
	if _, err := os.Stat(apkStoreProfilePath(added.ID)); err != nil {
		t.Fatalf("added Java-only profile was not written: %v", err)
	}

	stage := t.TempDir()
	if _, err := stageAndroidPakInto(stage, apk, libs); err != nil {
		t.Fatalf("staging the real Java-only APK: %v", err)
	}
	if _, err := os.Stat(filepath.Join(stage, "AndroidManifest.xml")); err != nil {
		t.Fatalf("staged real Java-only tree has no manifest: %v", err)
	}
	// DEX stays in the APK on the card and the runner reads it there; only
	// the manifest (and any chosen libraries) are staged.
}
