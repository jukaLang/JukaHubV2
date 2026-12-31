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
// (no Leanback, no hardware decoder) and the route that plays YouTube here —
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
		for _, want := range []string{"SmartTube", "Leanback TV framework", "YouTube screen (Start → Media)"} {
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
// the store as a Java app, and its Games profile must be launchable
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
	if !strings.Contains(info.Why, "drawn at 60 fps") {
		t.Fatalf("Java-only explanation does not say the views are drawn: %q", info.Why)
	}
	if info.Screenless {
		t.Fatalf("a plain Java APK was marked screenless: %q", info.Why)
	}
	if title, _, gated := apkStoreLaunchNotice(info); gated {
		t.Fatalf("a plain Java APK asks before starting (sheet title %q)", title)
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
	if !strings.Contains(profile.Notes, "draws the views it builds") {
		t.Fatalf("Java-only profile notes do not say the views are drawn: %q", profile.Notes)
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

// TestJavaStoreOnlyWarnsWhereItKnowsTheScreenCannotCome pins the line between a
// plain Java/Kotlin app and a Java APK the store knows cannot draw. Both are the
// Java tier and both are addable; only the second is marked screenless, keeps the
// pre-launch sheet and gets the warning pill. Before this change every Java APK
// was treated as screenless, so a working app asked first and looked broken.
func TestJavaStoreOnlyWarnsWhereItKnowsTheScreenCannotCome(t *testing.T) {
	cases := []struct {
		name string
		in   apkStoreVerdictInput
		want bool
	}{
		{"plain Java app", apkStoreVerdictInput{JavaOnly: true, Package: "com.example.notes"}, false},
		{"SmartTube", apkStoreVerdictInput{JavaOnly: true, Package: "org.smarttube.stable"}, false},
		{"video app", apkStoreVerdictInput{JavaOnly: true, Package: "com.example.player", Media: true}, true},
		{"Mono app", apkStoreVerdictInput{JavaOnly: true, Package: "com.example.mono",
			TriageErr: "this is a Xamarin/Mono app"}, true},
		{"Unity game", apkStoreVerdictInput{JavaOnly: true, Package: "com.example.unity", Engine: apkEngineUnity}, true},
		{"native shell", apkStoreVerdictInput{JavaOnly: true, Package: "com.example.native", Engine: apkEngineNativeActivity}, false},
	}
	for _, c := range cases {
		tier, verdict, _ := apkStoreVerdict(c.in)
		if tier != apkTierJava || verdict != apkJavaVerdict {
			t.Errorf("%s: tier=%v verdict=%q, want the Java tier", c.name, tier, verdict)
			continue
		}
		if got := apkStoreVerdictScreenless(c.in); got != c.want {
			t.Errorf("%s: screenless=%v, want %v", c.name, got, c.want)
		}
		info := apkStoreInfo{Tier: tier, Verdict: verdict, Screenless: apkStoreVerdictScreenless(c.in)}
		if _, _, gated := apkStoreLaunchNotice(info); gated != c.want {
			t.Errorf("%s: the launch gate says %v, want %v", c.name, gated, c.want)
		}
		if pill, _ := apkStoreRowPill(info); pill != "Try it" {
			t.Errorf("%s: pill %q, want Try it", c.name, pill)
		}
	}
}
