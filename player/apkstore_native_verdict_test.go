package main

import (
	"strings"
	"testing"
)

func TestApkStoreNativeLauncherBeatsBundledEngine(t *testing.T) {
	for _, launcher := range []string{"android.app.NativeActivity", "com.google.androidgamesdk.GameActivity"} {
		in := apkStoreVerdictInput{
			ChosenABI: "arm64-v8a", Engine: apkEngineSDL, HasCode: true, Launcher: launcher,
		}
		tier, _, _ := apkStoreVerdict(in)
		if tier != apkTierNative || !tier.canAdd() {
			t.Errorf("%s with SDL library = %v, want an addable native APK", launcher, tier)
		}
		in.ChosenABI = "armeabi-v7a"
		if tier, _, _ := apkStoreVerdict(in); tier != apkTierWrongCPU {
			t.Errorf("%s with 32-bit library = %v, want wrong CPU", launcher, tier)
		}
	}
}

func TestApkStoreJavaEngineIsAddableStartupOnly(t *testing.T) {
	// Engines AndroidRT has no native driver for, and engine labels with no
	// engine library found, stay on the Java startup tier.
	for _, engine := range []string{apkEngineSDL, apkEngineGodot, apkEngineGameMaker, apkEngineUnity, apkEngineLove} {
		in := apkStoreVerdictInput{
			ChosenABI: "arm64-v8a", Engine: engine, HasCode: true, Launcher: "org.libsdl.app.SDLActivity",
		}
		tier, verdict, _ := apkStoreVerdict(in)
		if tier != apkTierJava || !tier.canAdd() || verdict != apkJavaVerdict {
			t.Errorf("Java-started %s without its engine library = %v (%q), want an addable Java APK", engine, tier, verdict)
		}
	}
}

func TestApkStoreRunnableEngineNativeStartIsTryable(t *testing.T) {
	for _, engine := range []string{apkEngineSDL, apkEngineGodot, apkEngineGameMaker} {
		in := apkStoreVerdictInput{
			ChosenABI: "arm64-v8a", Engine: engine, EngineReady: true, HasCode: true,
			Launcher: "org.example.EngineActivity",
		}
		tier, verdict, why := apkStoreVerdict(in)
		if tier != apkTierNative || !tier.canAdd() || !strings.Contains(verdict, "try it") {
			t.Errorf("runnable %s = %v (%q), want an addable native engine game", engine, tier, verdict)
		}
		if !strings.Contains(why, engine) {
			t.Errorf("runnable %s explanation does not name the engine: %q", engine, why)
		}
		if apkStoreVerdictScreenless(in) {
			t.Errorf("runnable %s was marked screenless", engine)
		}
		if title, _, gated := apkStoreLaunchNotice(apkStoreInfo{Tier: tier, Verdict: verdict}); gated {
			t.Errorf("runnable %s asks before starting (sheet title %q)", engine, title)
		}
		in.ChosenABI = "armeabi-v7a"
		if tier, _, _ := apkStoreVerdict(in); tier != apkTierWrongCPU {
			t.Errorf("32-bit runnable %s = %v, want wrong CPU", engine, tier)
		}
	}
}

func TestApkStoreNativeEntryBehindJavaLauncherIsExperimental(t *testing.T) {
	in := apkStoreVerdictInput{
		ChosenABI: "arm64-v8a", Engine: apkEngineNativeActivity,
		HasCode: true, Launcher: "org.example.NativeLauncher", Entry: apkEntryFound,
	}
	if tier, verdict, _ := apkStoreVerdict(in); tier != apkTierNative || !tier.canAdd() {
		t.Errorf("Java subclass with native entry = %v (%q), want addable native (entry found is tryable)", tier, verdict)
	}
	in.Entry = apkEntryNone
	if tier, verdict, _ := apkStoreVerdict(in); tier != apkTierJava || !tier.canAdd() || verdict != apkJavaVerdict {
		t.Errorf("Java subclass without native entry = %v (%q), want addable Java", tier, verdict)
	}
}

// An SDL APK (Java launcher SDLActivity) that exports a NativeActivity entry
// is tryable: AndroidRT skips the Java start and calls the native entry.
// Before the change, apkStoreJavaEngine would have rejected it as "Java-only SDL".
func TestApkStoreSdlWithNativeEntryIsTryable(t *testing.T) {
	in := apkStoreVerdictInput{
		ChosenABI: "arm64-v8a", Engine: apkEngineSDL,
		HasCode: true, Launcher: "org.libsdl.app.SDLActivity", Entry: apkEntryFound,
	}
	tier, verdict, _ := apkStoreVerdict(in)
	if tier != apkTierNative || !tier.canAdd() {
		t.Errorf("SDL APK with a native entry = %v (%q), want addable native", tier, verdict)
	}
}

// An APK whose libraries are too large to read fully (apkEntryUnknown) but that
// is otherwise a clear native game (arm64-v8a, hasCode=false) is offered as try it.
func TestApkStoreEntryUnknownClearNativeGameIsTryable(t *testing.T) {
	in := apkStoreVerdictInput{
		ChosenABI: "arm64-v8a", HasCode: false,
		Launcher: "android.app.NativeActivity", Entry: apkEntryUnknown,
	}
	tier, verdict, _ := apkStoreVerdict(in)
	if tier != apkTierNative || !tier.canAdd() {
		t.Errorf("entry-unknown clear native game = %v (%q), want addable native", tier, verdict)
	}
}

// An APK whose libraries are too large to read fully but that is a Java app
// (hasCode=true, Java launcher, no native entry) stays "may not run".
func TestApkStoreEntryUnknownJavaGameIsMayNotRun(t *testing.T) {
	in := apkStoreVerdictInput{
		ChosenABI: "arm64-v8a", HasCode: true,
		Launcher: "com.example.MainActivity", Entry: apkEntryUnknown,
	}
	tier, verdict, _ := apkStoreVerdict(in)
	// The verdict is "may not run"; an add is still offered as a try, so the
	// tier's canAdd flag is intentionally true here.
	if tier != apkTierMaybe {
		t.Errorf("entry-unknown Java game = %v (%q), want may-not-run", tier, verdict)
	}
}

// A GameActivity APK whose launcher is the real GameActivity class and which has
// a native entry is tryable (entry-found + native-start both hold).
func TestApkStoreGameActivityFoundEntryIsTryable(t *testing.T) {
	in := apkStoreVerdictInput{
		ChosenABI: "arm64-v8a", Engine: apkEngineGameActivity,
		HasCode: true, Launcher: "com.google.androidgamesdk.GameActivity", Entry: apkEntryFound,
	}
	tier, verdict, _ := apkStoreVerdict(in)
	if tier != apkTierNative || !tier.canAdd() {
		t.Errorf("GameActivity APK with a native entry = %v (%q), want addable native", tier, verdict)
	}
}
