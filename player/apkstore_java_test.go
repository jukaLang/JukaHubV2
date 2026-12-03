package main

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSmartTubeVerdictNamesTheAppAndTheYouTubeRoute pins the answer an Android
// TV app people ask for by name gets: the Java tier it really has, the reason
// (no View layer, no hardware decoder) and the route that plays YouTube here —
// and that no other package is given SmartTube's words.
func TestSmartTubeVerdictNamesTheAppAndTheYouTubeRoute(t *testing.T) {
	for _, pkg := range []string{"app.smarttube.fdroid", "org.smarttube.beta", "com.teamsmart.videomanager.tv"} {
		tier, verdict, why := apkStoreVerdict(apkStoreVerdictInput{JavaOnly: true, Package: pkg})
		if tier != apkTierJava || !tier.canAdd() {
			t.Fatalf("%s: tier=%v addable=%v, want the Java startup tier", pkg, tier, tier.canAdd())
		}
		if verdict != apkJavaVerdict {
			t.Fatalf("%s: verdict %q, want %q", pkg, verdict, apkJavaVerdict)
		}
		for _, want := range []string{"SmartTube", "no View layer", "YouTube screen (Start → Media)"} {
			if !strings.Contains(why, want) {
				t.Fatalf("%s: explanation does not mention %q: %q", pkg, want, why)
			}
		}
	}
	if _, _, why := apkStoreVerdict(apkStoreVerdictInput{JavaOnly: true, Package: "com.example.video"}); strings.Contains(why, "SmartTube") {
		t.Fatalf("an unrelated Java app is given SmartTube's answer: %q", why)
	}
}

// TestJavaProfileLaunchCommandKeepsMainLibEmpty builds the real launch command:
// a Java profile must export an empty ANDROIDPAK_MAINLIB even when triage found
// helper libraries, while a native profile still exports its entry.
func TestJavaProfileLaunchCommandKeepsMainLibEmpty(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh for the launch.sh runtime form")
	}
	rt := t.TempDir()
	if err := os.WriteFile(filepath.Join(rt, "launch.sh"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JUKAHUB_ANDROIDRT", rt)

	env := map[string]string{}
	java := GameProfile{ID: "java", Runtime: gameRuntimeAndroidPak, JavaOnly: true}
	if _, _, err := buildAndroidPakCommand(java, "game.apk", t.TempDir(),
		androidPakLibs{MainLib: "lib/arm64-v8a/libgdx.so", Abis: []string{"arm64-v8a"}, Chosen: "arm64-v8a"}, env); err != nil {
		t.Fatalf("Java launch command: %v", err)
	}
	if got := env["ANDROIDPAK_MAINLIB"]; got != "" {
		t.Fatalf("Java launch command exported main library %q", got)
	}
	if got := env["ANDROIDPAK_JAVA_HELPER"]; got != "lib/arm64-v8a/libgdx.so" {
		t.Fatalf("Java launch command helper = %q, want lib/arm64-v8a/libgdx.so", got)
	}

	env = map[string]string{}
	native := GameProfile{ID: "native", Runtime: gameRuntimeAndroidPak, MainLib: "libgame.so"}
	if _, _, err := buildAndroidPakCommand(native, "game.apk", t.TempDir(),
		androidPakLibs{MainLib: "lib/arm64-v8a/libgame.so", Abis: []string{"arm64-v8a"}, Chosen: "arm64-v8a"}, env); err != nil {
		t.Fatalf("native launch command: %v", err)
	}
	if got := env["ANDROIDPAK_MAINLIB"]; got != "lib/arm64-v8a/libgame.so" {
		t.Fatalf("native launch command exported main library %q, want lib/arm64-v8a/libgame.so", got)
	}
	if got := env["ANDROIDPAK_JAVA_HELPER"]; got != "" {
		t.Fatalf("native launch command exported Java helper %q", got)
	}
}

// A Java-only APK has classes.dex and no lib/ directory. It must be offered by
// the store as a startup-only app, and its Games profile must be launchable
// with no native main library.
func TestApkStoreJavaOnlyAPKIsAddableWithoutMainLib(t *testing.T) {
	root := axEl("manifest", []axAttr{{name: "package", typ: apkxTypeString, str: "org.example.javaonly"}},
		axEl("application", []axAttr{axBool("hasCode", axIDHasCode, true)},
			axEl("activity", []axAttr{axString("name", axIDName, "org.example.javaonly.MainActivity")},
				axEl("intent-filter", nil,
					axEl("action", []axAttr{axString("name", axIDName, "android.intent.action.MAIN")}),
					axEl("category", []axAttr{axString("name", axIDName, "android.intent.category.LAUNCHER")}),
				),
			),
		),
	)
	dir := t.TempDir()
	apk := filepath.Join(dir, "java-only.apk")
	out, err := os.Create(apk)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	add := func(name string, content []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	add("AndroidManifest.xml", buildAXML(root, true, false))
	add("classes.dex", []byte("dex\n035\x00"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}

	info := apkStoreAnalyze(apk, false)
	if info.Tier != apkTierJava || !info.Tier.canAdd() || info.Verdict != apkJavaVerdict {
		t.Fatalf("Java-only verdict: tier=%v addable=%v verdict=%q", info.Tier, info.Tier.canAdd(), info.Verdict)
	}
	if !strings.Contains(info.Why, "no View/Canvas layer") {
		t.Fatalf("Java-only explanation does not say there is no screen layer: %q", info.Why)
	}
	if info.EntryLib != "" || info.MainLib != "" {
		t.Fatalf("Java-only APK got a native entry: main=%q entry=%q", info.MainLib, info.EntryLib)
	}
	if apkStoreCanAddDownloaded(info) {
		t.Fatal("a Java-only download is offered the native install path")
	}
	if !apkStoreCanAddDownloaded(apkStoreInfo{Tier: apkTierNative}) {
		t.Fatal("a native download is not offered the install path")
	}
	if tier, _, _ := apkStoreVerdict(apkStoreVerdictInput{JavaOnly: true, ManifestErr: "bad xml"}); tier != apkTierBroken {
		t.Fatalf("a Java-only APK with an unreadable manifest got tier %v, want broken", tier)
	}
	if tier, _, _ := apkStoreVerdict(apkStoreVerdictInput{
		TriageErr: "no native libraries and no classes.dex — not an Android app",
	}); tier != apkTierBroken {
		t.Fatalf("an APK with no native code and no DEX got tier %v, want broken", tier)
	}

	libs, err := inspectAndroidPak(apk, "")
	if err != nil {
		t.Fatalf("Java-only APK is not launchable: %v", err)
	}
	if !libs.Java || libs.Chosen != "" || libs.MainLib != "" {
		t.Fatalf("triage: Java=%v chosen=%q main=%q", libs.Java, libs.Chosen, libs.MainLib)
	}

	profile, err := apkStoreBuildProfile(info, []string{dir})
	if err != nil {
		t.Fatalf("building the Java-only profile: %v", err)
	}
	if profile.MainLib != "" || !profile.JavaOnly || profile.Runtime != gameRuntimeAndroidPak {
		t.Fatalf("Java-only profile: main=%q javaOnly=%v runtime=%q", profile.MainLib, profile.JavaOnly, profile.Runtime)
	}
	// Triage may see helper libraries; the profile's Java marker must still
	// make the normal launch command pass an empty main library.
	if got := androidPakMainLib(profile, androidPakLibs{MainLib: "libhelper.so"}); got != "" {
		t.Fatalf("Java profile launched with helper main library %q", got)
	}
	native := profile
	native.JavaOnly = false
	native.MainLib = "libgame.so"
	if got := androidPakMainLib(native, androidPakLibs{MainLib: "lib/arm64-v8a/libgame.so"}); got != "lib/arm64-v8a/libgame.so" {
		t.Fatalf("native profile main library = %q, want the staged-relative lib/arm64-v8a/libgame.so", got)
	}
	if !strings.Contains(profile.Notes, "no screen") {
		t.Fatalf("Java-only profile notes do not say there is no screen: %q", profile.Notes)
	}

	stage := t.TempDir()
	if _, err := stageAndroidPakInto(stage, apk, libs); err != nil {
		t.Fatalf("staging a Java-only APK: %v", err)
	}
	if _, err := os.Stat(filepath.Join(stage, "AndroidManifest.xml")); err != nil {
		t.Fatalf("staged Java-only tree has no manifest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(stage, "lib")); err == nil {
		t.Fatal("staged Java-only tree has a lib/ directory with no libraries")
	}
}
