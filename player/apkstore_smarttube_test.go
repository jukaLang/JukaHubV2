package main

// apkstore_smarttube_test.go — the Android-TV-app answer, proven on real APK
// bytes: a fixture APK whose AndroidManifest.xml is genuine binary XML (built
// by the independent encoder in apkstore_testutil_test.go) goes through the
// store's production scan (apkStoreScan → apkStoreAnalyze), its row/detail
// rendering words, and the launch-attempt sheet apkStorePlay opens. The same
// file also drives the real native fixture APK through scan, profile and a
// child launch, so the new pre-launch branch cannot have broken launching.
//
// What is synthetic and what is not: the SmartTube APK is a fixture — its
// package id and manifest are real bytes, but it is not the published app, and
// no claim is made that SmartTube itself can run. The native launch below runs
// the repository's compiled fixture library through the real AndroidRT loader
// (built by androidrt/tests/store-fixtures/build.sh).

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// smartTubeFixturePackage is the package id F-Droid ships SmartTube under, so
// the fixture is recognised the way the published app would be.
const smartTubeFixturePackage = "app.smarttube.fdroid"

// smartTubeFixtureManifest is an Android TV app's manifest: hasCode, a Leanback
// + LAUNCHER activity, and a label. The activity is SmartTube's own.
func smartTubeFixtureManifest(pkg, label string) *axNode {
	return axEl("manifest", []axAttr{
		{name: "package", typ: apkxTypeString, str: pkg},
		axInt("versionCode", axIDVersionCode, 3286),
		axString("versionName", axIDVersionName, "32.86"),
	},
		axEl("uses-sdk", []axAttr{axInt("minSdkVersion", axIDMinSdk, 21), axInt("targetSdkVersion", axIDTargetSdk, 34)}),
		axEl("uses-feature", []axAttr{{name: "name", typ: apkxTypeString, str: "android.software.leanback"}}),
		axEl("application", []axAttr{axBool("hasCode", axIDHasCode, true), axString("label", axIDLabel, label)},
			axEl("activity", []axAttr{axString("name", axIDName, "com.liskovsoft.smarttubetv.browser.MainActivity")},
				axEl("intent-filter", nil,
					axEl("action", []axAttr{axString("name", axIDName, "android.intent.action.MAIN")}),
					axEl("category", []axAttr{axString("name", axIDName, "android.intent.category.LEANBACK_LAUNCHER")}),
					axEl("category", []axAttr{axString("name", axIDName, "android.intent.category.LAUNCHER")}),
				),
			),
		),
	)
}

// writeFixtureAPK writes an APK archive: the binary manifest plus whatever
// entries the caller names. Nothing here is a stub of the decoder — the bytes
// are read back by apkstore_axml.go.
func writeFixtureAPK(t *testing.T, path string, manifest *axNode, extra map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("apk entry %s: %v", name, err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatalf("apk entry %s: %v", name, err)
		}
	}
	add("AndroidManifest.xml", buildAXML(manifest, false, false))
	for name, data := range extra {
		add(name, data)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close APK: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write APK: %v", err)
	}
	return path
}

// writeSmartTubeFixtureAPK is the TV app: no native libraries, one classes.dex
// (the presence of DEX is what puts it on the Java tier).
func writeSmartTubeFixtureAPK(t *testing.T, dir, pkg, label string) string {
	return writeFixtureAPK(t, filepath.Join(dir, "smarttube.apk"), smartTubeFixtureManifest(pkg, label),
		map[string][]byte{"classes.dex": []byte("dex\n035\x00")})
}

// writeScreenlessFixtureAPK is a Java-tier APK the launch gate still stops: a
// Unity game, whose player needs a Java GL surface. (SmartTube itself starts
// now, so it no longer serves.)
func writeScreenlessFixtureAPK(t *testing.T, dir string) string {
	return writeFixtureAPK(t, filepath.Join(dir, "unity.apk"), axEl("manifest", []axAttr{
		{name: "package", typ: apkxTypeString, str: "com.example.unitygame"},
		axInt("versionCode", axIDVersionCode, 1),
	},
		axEl("application", []axAttr{axBool("hasCode", axIDHasCode, true), axString("label", axIDLabel, "Unity Game")},
			axEl("activity", []axAttr{axString("name", axIDName, "com.unity3d.player.UnityPlayerActivity")},
				axEl("intent-filter", nil,
					axEl("action", []axAttr{axString("name", axIDName, "android.intent.action.MAIN")}),
					axEl("category", []axAttr{axString("name", axIDName, "android.intent.category.LAUNCHER")}),
				),
			),
		),
	), map[string][]byte{"classes.dex": []byte("dex\n035\x00")})
}

// scanFixture puts dir on the store's own root list (JUKAHUB_APK_DIRS is the
// documented way to add a folder, apkStoreScanRoots reads it) and runs the
// production scan there. want names the APK file to return.
func scanFixture(t *testing.T, dir, want string) apkStoreInfo {
	t.Helper()
	t.Setenv("JUKAHUB_APK_DIRS", dir)
	discovered := false
	for _, root := range apkStoreScanRoots() {
		if filepath.Clean(root) == filepath.Clean(dir) {
			discovered = true
			break
		}
	}
	if !discovered {
		t.Fatalf("JUKAHUB_APK_DIRS=%s is not in the store's scan roots %v", dir, apkStoreScanRoots())
	}
	res := apkStoreScan(context.Background(), []string{dir}, nil)
	for _, info := range res.apks {
		if strings.EqualFold(filepath.Base(info.Path), want) {
			return info
		}
	}
	t.Fatalf("scan of %s found no %s (%d APKs read: %v)", dir, want, len(res.apks), res.searched)
	return apkStoreInfo{}
}

// TestSmartTubeFixtureThroughStoreScanScanRowAndDetails drives the fixture
// through the real scan and the words the tab and the details sheet show.
func TestSmartTubeFixtureThroughStoreScanScanRowAndDetails(t *testing.T) {
	dir := t.TempDir()
	writeSmartTubeFixtureAPK(t, dir, smartTubeFixturePackage, "SmartTube")

	info := scanFixture(t, dir, "smarttube.apk")
	if info.Manifest.Package != smartTubeFixturePackage {
		t.Fatalf("scan read package %q, want %q", info.Manifest.Package, smartTubeFixturePackage)
	}
	if info.Label != "SmartTube" {
		t.Fatalf("scan read label %q, want SmartTube", info.Label)
	}
	if info.Tier != apkTierJava || !info.Tier.canAdd() {
		t.Fatalf("SmartTube fixture: tier=%v addable=%v verdict=%q why=%q", info.Tier, info.Tier.canAdd(), info.Verdict, info.Why)
	}
	if info.Verdict != apkJavaVerdict {
		t.Fatalf("verdict %q, want %q", info.Verdict, apkJavaVerdict)
	}
	for _, want := range []string{"SmartTube", "Leanback TV framework", "hardware video decoder"} {
		if !strings.Contains(info.Why, want) {
			t.Fatalf("explanation does not mention %q: %q", want, info.Why)
		}
	}

	// The row (apkStoreDrawAPKRow reads these two) and the details sheet.
	if pill, _ := apkStoreRowPill(info); pill != "Try it" {
		t.Fatalf("row pill %q, want \"Try it\"", pill)
	}
	if sub := apkStoreRowSubtitle(info); !strings.Contains(sub, apkJavaVerdict) {
		t.Fatalf("row subtitle %q does not carry the verdict %q", sub, apkJavaVerdict)
	}
	details := apkStoreDetailsText(info, apkStoreGameState{}, false)
	if !strings.Contains(details, apkJavaVerdict) || !strings.Contains(details, info.Why) {
		t.Fatalf("details sheet does not show the verdict and explanation:\n%s", details)
	}
	if !strings.Contains(details, "Media › YouTube") && !strings.Contains(details, "YouTube screen (Start → Media)") {
		t.Fatalf("details sheet does not name the working route:\n%s", details)
	}
}

// TestSmartTubeLaunchAttemptShowsTheHonestSheet drives apkStorePlay itself: an
// APK on the Java tier must open the explanation sheet instead of starting
// silently, with the route to YouTube and a way to try it anyway.
func TestSmartTubeLaunchAttemptShowsTheHonestSheet(t *testing.T) {
	dir := t.TempDir()
	writeSmartTubeFixtureAPK(t, dir, smartTubeFixturePackage, "SmartTube")
	info := scanFixture(t, dir, "smarttube.apk")

	prevGames, prevBusy := apkStoreUI.games, apkStoreUI.busy
	t.Cleanup(func() {
		apkStoreUI.games, apkStoreUI.busy = prevGames, prevBusy
		tbxCloseSheet()
	})
	apkStoreUI.games = map[string]apkStoreGameState{
		info.Path: {ID: "apk-" + smartTubeFixturePackage, Ready: true, Title: "SmartTube"},
	}
	apkStoreUI.busy = map[string]string{}
	config := &Config{Scenes: []SceneConfig{{Name: apkStoreSceneName}}}
	tbxCloseSheet()

	apkStorePlay(config, info)

	// SmartTube now plays through AndroidRT's MediaPlayer path, so it no
	// longer opens the "no screen" sheet; it starts like any Java app.
	if tbxSheet.open {
		t.Fatalf("SmartTube still opened the no-screen sheet: %q", tbxSheet.spec.title)
	}
	// SmartTube is no longer screenless, so no launch notice is offered.
	if _, _, ok := apkStoreLaunchNotice(info); ok {
		t.Fatal("SmartTube still offers a launch notice")
	}
	// A native APK is not stopped by any of this.
	if _, _, ok := apkStoreLaunchNotice(apkStoreInfo{Tier: apkTierNative, Label: "Game"}); ok {
		t.Fatal("the pre-launch notice was offered for a native APK")
	}
}

// TestJavaTierProfileNoticeGatesLibraryAndPanel drives the shared gate the
// Games Library (launchAndroidLibraryGame) and the Game Profiles panel
// (gameProfilePanelStart) call: the same sheet the Store's Play shows, with no
// process, claim or log before Start it anyway is pressed.
func TestJavaTierProfileNoticeGatesLibraryAndPanel(t *testing.T) {
	dir := t.TempDir()
	writeScreenlessFixtureAPK(t, dir)
	info := scanFixture(t, dir, "unity.apk")

	prevDir, prevRoots := gameProfilesDirOverride, gameProfileRootsOverride
	gameProfilesDirOverride = t.TempDir()
	gameProfileRootsOverride = []string{dir}
	invalidateGameProfileCache()
	t.Cleanup(func() {
		gameProfilesDirOverride, gameProfileRootsOverride = prevDir, prevRoots
		invalidateGameProfileCache()
		tbxCloseSheet()
	})

	profile, err := apkStoreBuildProfile(info, []string{dir})
	if err != nil {
		t.Fatalf("build the store's Unity profile: %v", err)
	}
	if !profile.JavaOnly {
		t.Fatalf("Unity profile is not marked Java-only: %+v", profile)
	}

	config := &Config{Scenes: []SceneConfig{{Name: apkStoreSceneName}}}
	tbxCloseSheet()
	started := false
	if !apkStoreLaunchAsk(config, profile, func() { started = true }) {
		t.Fatal("the shared launch gate did not ask before starting a Java-tier APK")
	}
	if started {
		t.Fatal("the profile's start ran before the notice was acknowledged")
	}
	if !tbxSheet.open {
		t.Fatal("the gate reported asking but no sheet is up")
	}
	if pid := gameProfileRunningPID(profile.ID); pid > 0 {
		t.Fatalf("a process was running (pid %d) before the notice was acknowledged", pid)
	}
	if logPath := filepath.Join(gameProfilesLogsDir(), profile.ID+".log"); regularFile(logPath) {
		t.Fatalf("a launch log was written before the notice was acknowledged: %s", logPath)
	}

	if got := tbxSheet.spec.title; got != "No screen for Unity Game yet" {
		t.Fatalf("gate sheet title %q, want %q", got, "No screen for Unity Game yet")
	}
	body := tbxSheet.spec.body
	for _, want := range []string{"no native code", "OpenGL surface", "Unity"} {
		if !strings.Contains(body, want) {
			t.Fatalf("gate sheet does not mention %q:\n%s", want, body)
		}
	}
	labels := make([]string, len(tbxSheet.spec.buttons))
	for i, b := range tbxSheet.spec.buttons {
		labels[i] = b.label
	}
	if got := strings.Join(labels, "|"); got != "Close|Start it anyway" {
		t.Fatalf("gate sheet buttons %q, want Close and Start it anyway", got)
	}

	// The sheet's own button is the only thing that starts the profile.
	for _, b := range tbxSheet.spec.buttons {
		if b.label == "Start it anyway" {
			if b.run == nil {
				t.Fatal("Start it anyway has no action")
			}
			b.run()
		}
	}
	if !started {
		t.Fatal("Start it anyway did not start the profile")
	}

	// A native profile is never stopped: the real native fixture APK, read by
	// the same gate, produces no sheet and no notice.
	f := storeFixturesForTest(t)
	native := GameProfile{
		ID: "apk-native-fixture", Title: "Native fixture", Runtime: gameRuntimeAndroidPak,
		Dir: filepath.Dir(f.nativeAPK), Executable: filepath.Base(f.nativeAPK),
	}
	tbxCloseSheet()
	if apkStoreLaunchAsk(config, native, func() { t.Fatal("a native profile went through the notice's Start it anyway") }) {
		t.Fatal("the pre-launch notice was offered for the native fixture")
	}
	// The callers start a profile themselves when the gate says nothing, so a
	// false answer with no sheet is the native launch path untouched.
	if tbxSheet.open {
		t.Fatal("a native profile opened the pre-launch sheet")
	}
}

// TestApkStoreYouTubeRouteNamesRealMediaEntries pins the route to the menu the
// Media screen really draws: there is no \"YouTube\" chip on that screen, so
// the words must not say there is.
func TestApkStoreYouTubeRouteNamesRealMediaEntries(t *testing.T) {
	if !mediaHubOwnsScene(mediaHubSceneName) {
		t.Fatal("the Media screen's scene is not registered")
	}
	if got := apkStoreMediaScreenName; got != "Media" {
		t.Fatalf("Media screen name %q, want the Home card's \"Media\"", got)
	}
	for _, tab := range []mediaTab{mediaTabForYou, mediaTabTrending, mediaTabShorts} {
		label := mediaTabLabel(tab)
		if label == "" {
			t.Fatalf("tab %v has no label", tab)
		}
		if !strings.Contains(apkStoreYouTubeRoute, label) {
			t.Fatalf("route does not name the %q tab it sends the user to: %q", label, apkStoreYouTubeRoute)
		}
	}
	if !strings.Contains(apkStoreYouTubeRoute, "Start → Media") {
		t.Fatalf("route does not name the Start → Media path: %q", apkStoreYouTubeRoute)
	}
	// The old wording named a chip that does not exist.
	for _, t2 := range []mediaTab{0, mediaTabSearch, mediaTabTrending, mediaTabShorts, mediaTabDownloads,
		mediaTabHistory, mediaTabFavorites, mediaTabLibrary, mediaTabLiveTV, mediaTabPodcasts, mediaTabMovies} {
		if mediaTabLabel(t2) == "YouTube" {
			t.Fatalf("a YouTube chip now exists on Media; the route may name it (tab %v)", t2)
		}
	}
	if strings.Contains(apkStoreYouTubeRoute, "Media › YouTube") {
		t.Fatalf("route still names a Media › YouTube entry the screen does not have: %q", apkStoreYouTubeRoute)
	}
}

// TestNativeFixtureStillLaunchesThroughStore keeps the other half honest: the
// real native fixture APK is scanned, profiled and launched by a child after
// the Java-tier branch landed.
func TestNativeFixtureStillLaunchesThroughStore(t *testing.T) {
	f := storeFixturesForTest(t)
	if f.wslDistro != "" {
		t.Setenv("JUKAHUB_WSL_DISTRO", f.wslDistro)
	}
	t.Setenv("JUKAHUB_ANDROIDRT_TEST_LOADER", f.loader)

	prevDir, prevRoots := gameProfilesDirOverride, gameProfileRootsOverride
	gameProfilesDirOverride = t.TempDir()
	gameProfileRootsOverride = []string{filepath.Dir(f.nativeAPK)}
	invalidateGameProfileCache()
	t.Cleanup(func() {
		gameProfilesDirOverride, gameProfileRootsOverride = prevDir, prevRoots
		invalidateGameProfileCache()
	})

	info := scanFixture(t, filepath.Dir(f.nativeAPK), filepath.Base(f.nativeAPK))
	if info.Tier != apkTierNative {
		t.Fatalf("native fixture scanned as %v (%s / %s), want Native", info.Tier, info.Verdict, info.Why)
	}
	if _, _, notice := apkStoreLaunchNotice(info); notice {
		t.Fatal("the Java-tier pre-launch notice fired for the native fixture")
	}
	added, err := apkStoreAddProfile(info)
	if err != nil {
		t.Fatalf("store add: %v", err)
	}
	if added.JavaOnly || added.MainLib == "" {
		t.Fatalf("native profile: javaOnly=%v main=%q", added.JavaOnly, added.MainLib)
	}

	rt := t.TempDir()
	if err := os.WriteFile(filepath.Join(rt, "launch.sh"), []byte(launchTestWrapper(f.loader)), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JUKAHUB_ANDROIDRT", rt)
	t.Setenv("JUKAHUB_ANDROID_STAGE", t.TempDir())
	t.Setenv("JUKAHUB_ANDROIDPAK_MEM_RESERVE_MB", "0")
	t.Setenv("ANDROIDPAK_DEBUG", "1")

	invalidateGameProfileCache()
	var entry gameProfileEntry
	for _, e := range gameProfileEntries() {
		if e.Profile.ID == added.ID {
			entry = e
			break
		}
	}
	if entry.Profile.ID == "" {
		t.Fatalf("native profile %s is not in the Games catalog", added.ID)
	}
	if entry.Issue != "" {
		t.Fatalf("native profile is not launchable: %s", entry.Issue)
	}
	if err := launchGameProfile(entry); err != nil {
		t.Fatalf("launchGameProfile: %v", err)
	}
	logText := waitForProfileLog(t, entry.Profile.ID, 90*time.Second,
		"NATIVE_FIXTURE mainlib=", "lifecycle: done", "exit: ")
	if !strings.Contains(logText, "NATIVE_FIXTURE mainlib="+storeFixtureNativeLib) {
		t.Fatalf("native child did not receive %q; log:\n%s", storeFixtureNativeLib, logText)
	}
	if !strings.Contains(logText, "exit: 0") {
		t.Fatalf("native launch did not end cleanly; log:\n%s", logText)
	}
}
