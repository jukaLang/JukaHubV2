package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const storeFixtureNativeLib = "lib/arm64-v8a/libfixture.so"

// storeLaunchFixtures is built once per test process. The Java APK is the
// repository fixture; the native APK is that archive plus the fixture library
// compiled by build.sh. No JUKAHUB_* environment is needed to use it.
type storeLaunchFixtures struct {
	javaAPK   string
	nativeAPK string
	loader    string
	wslDistro string
	dir       string
}

var (
	storeLaunchOnce sync.Once
	storeLaunchSet  storeLaunchFixtures
	storeLaunchErr  error
)

func storeFixturesForTest(t *testing.T) storeLaunchFixtures {
	t.Helper()
	storeLaunchOnce.Do(func() {
		storeLaunchSet, storeLaunchErr = buildStoreLaunchFixtures()
	})
	if storeLaunchErr != nil {
		t.Fatalf("store launch fixture could not be built on this host: %v", storeLaunchErr)
	}
	return storeLaunchSet
}

// buildStoreLaunchFixtures builds the runner from its real sources and the
// tiny native fixture library, then adds that library to a copy of the Java
// APK. On Windows the compiler is the WSL compiler, found by the same distro
// variable the existing WSL launch wrapper uses.
func buildStoreLaunchFixtures() (storeLaunchFixtures, error) {
	root, err := os.Getwd()
	if err != nil {
		return storeLaunchFixtures{}, err
	}
	rt := filepath.Join(root, "androidrt")
	script := filepath.Join(rt, "tests", "store-fixtures", "build.sh")
	javaAPK := filepath.Join(rt, "tests", "store-fixtures", "java-fixture.apk")
	nativeBaseAPK := filepath.Join(rt, "tests", "store-fixtures", "native-base.apk")
	if _, err := os.Stat(script); err != nil {
		return storeLaunchFixtures{}, fmt.Errorf("fixture build script: %w", err)
	}
	if _, err := os.Stat(javaAPK); err != nil {
		return storeLaunchFixtures{}, fmt.Errorf("Java fixture APK (regenerate with python3 androidrt/tests/smoke/mkdex.py androidrt/tests/store-fixtures/java-fixture.apk): %w", err)
	}
	if _, err := os.Stat(nativeBaseAPK); err != nil {
		return storeLaunchFixtures{}, fmt.Errorf("native fixture base APK (regenerate with python3 androidrt/tests/smoke/mkdex.py androidrt/tests/store-fixtures/native-base.apk android.app.NativeActivity): %w", err)
	}
	dir, err := os.MkdirTemp("", "jukahub-store-launch-")
	if err != nil {
		return storeLaunchFixtures{}, err
	}
	out := filepath.Join(dir, "build")
	f := storeLaunchFixtures{
		javaAPK:   filepath.Join(dir, "java-fixture.apk"),
		nativeAPK: filepath.Join(dir, "native-fixture.apk"),
		loader:    filepath.Join(out, "loader"),
		dir:       dir,
	}
	lib := filepath.Join(out, "libfixture.so")
	if runtime.GOOS == "windows" {
		distro := testWSLDistro()
		if distro == "" {
			return storeLaunchFixtures{}, errors.New("no WSL distribution found (set JUKAHUB_WSL_DISTRO or install Ubuntu-24.04)")
		}
		if err := buildStoreFixturesWSL(distro, script, rt, out); err != nil {
			return storeLaunchFixtures{}, err
		}
		f.wslDistro = distro
	} else {
		cmd := exec.Command("sh", script, rt, out)
		if data, err := cmd.CombinedOutput(); err != nil {
			return storeLaunchFixtures{}, fmt.Errorf("build.sh: %v\n%s", err, data)
		}
	}
	if _, err := os.Stat(f.loader); err != nil {
		return storeLaunchFixtures{}, fmt.Errorf("fixture loader was not built: %w", err)
	}
	if _, err := os.Stat(lib); err != nil {
		return storeLaunchFixtures{}, fmt.Errorf("fixture native library was not built: %w", err)
	}
	helper := filepath.Join(out, "libhelper.so")
	if _, err := os.Stat(helper); err != nil {
		return storeLaunchFixtures{}, fmt.Errorf("fixture helper library was not built: %w", err)
	}
	if err := addStoreLibrary(javaAPK, f.javaAPK, helper, "lib/arm64-v8a/libhelper.so"); err != nil {
		return storeLaunchFixtures{}, err
	}
	if err := addStoreLibrary(nativeBaseAPK, f.nativeAPK, lib, storeFixtureNativeLib); err != nil {
		return storeLaunchFixtures{}, err
	}
	return f, nil
}

func buildStoreFixturesWSL(distro, script, rt, out string) error {
	wsl := func(args ...string) (string, error) {
		full := append([]string{"-d", distro}, args...)
		data, err := exec.Command("wsl.exe", full...).CombinedOutput()
		return strings.TrimSpace(string(data)), err
	}
	toWSL := func(path string) (string, error) {
		return wsl("-e", "wslpath", "-u", path)
	}
	scriptW, err := toWSL(script)
	if err != nil {
		return fmt.Errorf("wslpath script: %w", err)
	}
	rtW, err := toWSL(rt)
	if err != nil {
		return fmt.Errorf("wslpath androidrt: %w", err)
	}
	outW, err := toWSL(out)
	if err != nil {
		return fmt.Errorf("wslpath output: %w", err)
	}
	if output, err := wsl("-e", "sh", scriptW, rtW, outW); err != nil {
		return fmt.Errorf("WSL build in %s: %w\n%s", distro, err, output)
	}
	return nil
}

// testWSLDistro names the distribution the runner is built and executed in.
// JUKAHUB_WSL_DISTRO wins, then ANDROIDRT_SMOKE_WSL (the smoke suite's name),
// then the suite's default.
func testWSLDistro() string {
	if d := strings.TrimSpace(os.Getenv("JUKAHUB_WSL_DISTRO")); d != "" {
		return d
	}
	if d := strings.TrimSpace(os.Getenv("ANDROIDRT_SMOKE_WSL")); d != "" && d != "auto" && d != "no" {
		return d
	}
	if runtime.GOOS == "windows" {
		return "Ubuntu-24.04"
	}
	return ""
}

// addStoreLibrary copies a Java APK and adds one compiled library at the ABI
// directory the AndroidPak loader reads. The manifest stays the Java fixture's
// manifest; an entry library makes the store triage the copy as native, while
// the helper has no entry point and keeps the Java tier.
func addStoreLibrary(src, dst, lib, entryName string) (err error) {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return fmt.Errorf("open Java fixture APK: %w", err)
	}
	defer zr.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(dst)
		}
	}()
	zw := zip.NewWriter(out)
	for _, entry := range zr.File {
		w, err := zw.Create(entry.Name)
		if err != nil {
			return err
		}
		r, err := entry.Open()
		if err != nil {
			return err
		}
		if _, err := io.Copy(w, r); err != nil {
			r.Close()
			return err
		}
		if err := r.Close(); err != nil {
			return err
		}
	}
	w, err := zw.Create(entryName)
	if err != nil {
		return err
	}
	data, err := os.Open(lib)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, data); err != nil {
		data.Close()
		return err
	}
	if err := data.Close(); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return nil
}

// TestApkStoreJavaProfileLaunchesRealChild is the default store path: a
// Java-only APK fixture is analyzed, written as a profile by the store, read
// back from the Games catalog, and launched by launchGameProfile — the same
// function the Play button uses. The child is built from source by this test;
// no external APK or loader is needed.
func TestApkStoreJavaProfileLaunchesRealChild(t *testing.T) {
	f := storeFixturesForTest(t)
	if f.wslDistro != "" {
		t.Setenv("JUKAHUB_WSL_DISTRO", f.wslDistro)
	}
	t.Setenv("JUKAHUB_ANDROIDRT_TEST_LOADER", f.loader)
	apk := f.javaAPK

	prevDir, prevRoots := gameProfilesDirOverride, gameProfileRootsOverride
	gameProfilesDirOverride = t.TempDir()
	gameProfileRootsOverride = []string{filepath.Dir(apk)}
	invalidateGameProfileCache()
	t.Cleanup(func() {
		gameProfilesDirOverride, gameProfileRootsOverride = prevDir, prevRoots
		invalidateGameProfileCache()
	})

	info := apkStoreAnalyze(apk, false)
	if info.Tier != apkTierJava {
		t.Fatalf("Java fixture is tier %v, want Java (%s)", info.Tier, info.Verdict)
	}
	added, err := apkStoreAddProfile(info)
	if err != nil {
		t.Fatalf("store add: %v", err)
	}
	if !added.JavaOnly || added.MainLib != "" {
		t.Fatalf("store profile: javaOnly=%v main=%q", added.JavaOnly, added.MainLib)
	}

	rt := t.TempDir()
	script := filepath.Join(rt, "launch.sh")
	if err := os.WriteFile(script, []byte(launchTestWrapper(f.loader)), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JUKAHUB_ANDROIDRT", rt)
	t.Setenv("JUKAHUB_ANDROID_STAGE", t.TempDir())
	// The Games launch runs the same pre-flight as the Play button; this is a
	// host test, not a low-memory handheld.
	t.Setenv("JUKAHUB_ANDROIDPAK_MEM_RESERVE_MB", "0")
	t.Setenv("ANDROIDPAK_DEBUG", "1")
	t.Setenv("ANDROIDPAK_JAVA_SECONDS", "5")

	// Read the profile back through the Games catalog, not just the builder's
	// return value: this is what the Play button launches.
	invalidateGameProfileCache()
	var entry gameProfileEntry
	for _, e := range gameProfileEntries() {
		if e.Profile.ID == added.ID {
			entry = e
			break
		}
	}
	if entry.Profile.ID == "" {
		t.Fatalf("store profile %s is not in the Games catalog", added.ID)
	}
	if entry.Issue != "" {
		t.Fatalf("store profile is not launchable: %s", entry.Issue)
	}

	// Keep the focused native environment assertion: a profile base name must
	// never be exported instead of the staged lib/<abi>/... unit.
	nativeLibs := androidPakLibs{MainLib: storeFixtureNativeLib, Abis: []string{"arm64-v8a"}, Chosen: "arm64-v8a"}
	native := entry.Profile
	native.JavaOnly = false
	native.MainLib = "libfixture.so"
	if got := androidPakMainLib(native, nativeLibs); got != nativeLibs.MainLib {
		t.Fatalf("native main library = %q, want %q", got, nativeLibs.MainLib)
	}
	nativeEnv := map[string]string{}
	stageDir := androidPakStageDir(entry.Profile.ID)
	if _, _, err := buildAndroidPakCommand(native, apk, stageDir, nativeLibs, nativeEnv); err != nil {
		t.Fatalf("build native launch command: %v", err)
	}
	if got := nativeEnv["ANDROIDPAK_MAINLIB"]; got != nativeLibs.MainLib {
		t.Fatalf("native launch exported ANDROIDPAK_MAINLIB=%q, want %q", got, nativeLibs.MainLib)
	}

	if err := launchGameProfile(entry); err != nil {
		t.Fatalf("launchGameProfile: %v", err)
	}
	logText := waitForProfileLog(t, entry.Profile.ID, 60*time.Second,
		"lifecycle: done", "exit: ")
	t.Logf("Java fixture runner output:\n%s", logText)

	if !strings.Contains(logText, "lifecycle: Java activity") {
		t.Fatalf("real runner did not start the Java activity; output:\n%s", logText)
	}
	if !strings.Contains(logText, "mainlib=\n") {
		t.Fatalf("Java launch exported a main library; output:\n%s", logText)
	}
	if !strings.Contains(logText, "java helper=lib/arm64-v8a/libhelper.so") {
		t.Fatalf("Java launch did not carry its helper separately; output:\n%s", logText)
	}
	wantLibdir := "libdir=" + wslPathForTest(t, stageDir) + "/lib/arm64-v8a"
	if !strings.Contains(logText, wantLibdir) {
		t.Fatalf("real runner did not resolve the Java library directory %q; output:\n%s", wantLibdir, logText)
	}
	// The counts are the generated fixture's own: mkdex.py writes 19 classes,
	// 29 of whose methods carry bytecode. A stale APK (an older generator's
	// output) is regenerated with the command the fixture loader names.
	if !strings.Contains(logText, "bound 19 classes (29 with bytecode)") {
		t.Fatalf("real runner did not bind the Java fixture's classes; output:\n%s", logText)
	}
	if !strings.Contains(logText, "lifecycle: done, exit status 0") {
		t.Fatalf("Java fixture did not finish cleanly; output:\n%s", logText)
	}
	if !strings.Contains(logText, "exit: 0") {
		t.Fatalf("profile log did not record exit status 0; output:\n%s", logText)
	}
}

// TestApkStoreNativeProfileLaunchesRealChild is the native counterpart: the
// same APK plus libfixture.so becomes a native store profile, is launched by
// launchGameProfile, and the child itself prints the main library and staged
// root it received. That observation is the assertion; the synthetic
// env-builder check remains in the Java test above.
func TestApkStoreNativeProfileLaunchesRealChild(t *testing.T) {
	f := storeFixturesForTest(t)
	if f.wslDistro != "" {
		t.Setenv("JUKAHUB_WSL_DISTRO", f.wslDistro)
	}
	t.Setenv("JUKAHUB_ANDROIDRT_TEST_LOADER", f.loader)
	apk := f.nativeAPK

	prevDir, prevRoots := gameProfilesDirOverride, gameProfileRootsOverride
	gameProfilesDirOverride = t.TempDir()
	gameProfileRootsOverride = []string{filepath.Dir(apk)}
	invalidateGameProfileCache()
	t.Cleanup(func() {
		gameProfilesDirOverride, gameProfileRootsOverride = prevDir, prevRoots
		invalidateGameProfileCache()
	})

	info := apkStoreAnalyze(apk, false)
	if info.Tier != apkTierNative {
		t.Fatalf("native fixture is tier %v, want Native (%s / %s)", info.Tier, info.Verdict, info.Why)
	}
	if info.MainLib == "" {
		t.Fatalf("native fixture has no main-library request; verdict %q / %q", info.Verdict, info.Why)
	}
	added, err := apkStoreAddProfile(info)
	if err != nil {
		t.Fatalf("store add: %v", err)
	}
	if added.JavaOnly || added.MainLib == "" {
		t.Fatalf("native store profile: javaOnly=%v main=%q, want false with a main-library request", added.JavaOnly, added.MainLib)
	}

	rt := t.TempDir()
	script := filepath.Join(rt, "launch.sh")
	if err := os.WriteFile(script, []byte(launchTestWrapper(f.loader)), 0o755); err != nil {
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
		t.Fatalf("native store profile %s is not in the Games catalog", added.ID)
	}
	if entry.Issue != "" {
		t.Fatalf("native store profile is not launchable: %s", entry.Issue)
	}

	libs, err := inspectAndroidPak(apk, "")
	if err != nil {
		t.Fatalf("inspect native fixture: %v", err)
	}
	if libs.MainLib != storeFixtureNativeLib {
		t.Fatalf("triage main library = %q, want %q", libs.MainLib, storeFixtureNativeLib)
	}
	if got := androidPakMainLib(entry.Profile, libs); got != storeFixtureNativeLib {
		t.Fatalf("native profile exports %q, want %q", got, storeFixtureNativeLib)
	}
	stageDir := androidPakStageDir(entry.Profile.ID)
	env := map[string]string{}
	if _, _, err := buildAndroidPakCommand(entry.Profile, apk, stageDir, libs, env); err != nil {
		t.Fatalf("build native launch command: %v", err)
	}
	if got := env["ANDROIDPAK_MAINLIB"]; got != storeFixtureNativeLib {
		t.Fatalf("native launch exported ANDROIDPAK_MAINLIB=%q, want %q", got, storeFixtureNativeLib)
	}

	if err := launchGameProfile(entry); err != nil {
		t.Fatalf("launchGameProfile: %v", err)
	}
	logText := waitForProfileLog(t, entry.Profile.ID, 60*time.Second,
		"NATIVE_FIXTURE mainlib=", "NATIVE_FIXTURE staged=", "lifecycle: done", "exit: ")
	t.Logf("native fixture runner output:\n%s", logText)

	wantMain := "NATIVE_FIXTURE mainlib=" + storeFixtureNativeLib
	if !strings.Contains(logText, wantMain) {
		t.Fatalf("child did not observe %q; output:\n%s", wantMain, logText)
	}
	wantStaged := "NATIVE_FIXTURE staged=" + wslPathForTest(t, stageDir)
	if !strings.Contains(logText, wantStaged) {
		t.Fatalf("child did not observe %q; output:\n%s", wantStaged, logText)
	}
	if !strings.Contains(logText, "lifecycle: done, exit status 0") {
		t.Fatalf("native fixture did not finish cleanly; output:\n%s", logText)
	}
	if !strings.Contains(logText, "exit: 0") {
		t.Fatalf("profile log did not record exit status 0; output:\n%s", logText)
	}
}

// TestApkStoreRealShatteredPixelDungeonLaunch keeps the measured real-APK run
// opt-in and unchanged: it needs the downloaded APK and the external Linux
// loader. It is not part of a clean checkout's default proof.
func TestApkStoreRealShatteredPixelDungeonLaunch(t *testing.T) {
	apk := strings.TrimSpace(os.Getenv("JUKAHUB_REAL_APK"))
	loader := strings.TrimSpace(os.Getenv("JUKAHUB_ANDROIDRT_TEST_LOADER"))
	if apk == "" || loader == "" {
		t.Skip("set JUKAHUB_REAL_APK and JUKAHUB_ANDROIDRT_TEST_LOADER to run the opt-in Shattered Pixel Dungeon launch")
	}
	apk, err := filepath.Abs(apk)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(apk); err != nil {
		t.Fatalf("real APK: %v", err)
	}

	prevDir, prevRoots := gameProfilesDirOverride, gameProfileRootsOverride
	gameProfilesDirOverride = t.TempDir()
	gameProfileRootsOverride = []string{filepath.Dir(apk)}
	invalidateGameProfileCache()
	t.Cleanup(func() {
		gameProfilesDirOverride, gameProfileRootsOverride = prevDir, prevRoots
		invalidateGameProfileCache()
	})

	info := apkStoreAnalyze(apk, false)
	if info.Tier != apkTierJava {
		t.Fatalf("real APK is tier %v, want Java (%s)", info.Tier, info.Verdict)
	}
	added, err := apkStoreAddProfile(info)
	if err != nil {
		t.Fatalf("store add: %v", err)
	}
	if !added.JavaOnly || added.MainLib != "" {
		t.Fatalf("store profile: javaOnly=%v main=%q", added.JavaOnly, added.MainLib)
	}

	rt := t.TempDir()
	script := filepath.Join(rt, "launch.sh")
	if err := os.WriteFile(script, []byte(launchTestWrapper(loader)), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JUKAHUB_ANDROIDRT", rt)
	t.Setenv("JUKAHUB_ANDROIDPAK_MEM_RESERVE_MB", "0")
	t.Setenv("ANDROIDPAK_DEBUG", "1")
	t.Setenv("ANDROIDPAK_JAVA_SECONDS", "5")

	invalidateGameProfileCache()
	var entry gameProfileEntry
	for _, e := range gameProfileEntries() {
		if e.Profile.ID == added.ID {
			entry = e
			break
		}
	}
	if entry.Profile.ID == "" {
		t.Fatalf("store profile %s is not in the Games catalog", added.ID)
	}
	if entry.Issue != "" {
		t.Fatalf("store profile is not launchable: %s", entry.Issue)
	}

	native := entry.Profile
	native.JavaOnly = false
	native.MainLib = "libdemo.so"
	nativeLibs := androidPakLibs{MainLib: "lib/arm64-v8a/libdemo.so", Abis: []string{"arm64-v8a"}, Chosen: "arm64-v8a"}
	if got := androidPakMainLib(native, nativeLibs); got != nativeLibs.MainLib {
		t.Fatalf("native main library = %q, want %q", got, nativeLibs.MainLib)
	}
	nativeEnv := map[string]string{}
	stageDir := androidPakStageDir(entry.Profile.ID)
	if _, _, err := buildAndroidPakCommand(native, apk, stageDir, nativeLibs, nativeEnv); err != nil {
		t.Fatalf("build native launch command: %v", err)
	}
	if got := nativeEnv["ANDROIDPAK_MAINLIB"]; got != nativeLibs.MainLib {
		t.Fatalf("native launch exported ANDROIDPAK_MAINLIB=%q, want %q", got, nativeLibs.MainLib)
	}

	if err := launchGameProfile(entry); err != nil {
		t.Fatalf("launchGameProfile: %v", err)
	}
	logText := waitForProfileLog(t, entry.Profile.ID, 60*time.Second,
		"lifecycle: done", "exit: ")
	t.Logf("Shattered Pixel Dungeon runner output:\n%s", logText)

	if !strings.Contains(logText, "lifecycle: Java activity") {
		t.Fatalf("real runner did not start the Java activity; output:\n%s", logText)
	}
	if !strings.Contains(logText, "mainlib=\n") {
		t.Fatalf("Java launch exported a main library; output:\n%s", logText)
	}
	if !strings.Contains(logText, "java helper=lib/arm64-v8a/libgdx-freetype.so") {
		t.Fatalf("Java launch did not carry its helper separately; output:\n%s", logText)
	}
	wantLibdir := "libdir=" + wslPathForTest(t, stageDir) + "/lib/arm64-v8a"
	if !strings.Contains(logText, wantLibdir) {
		t.Fatalf("real runner did not resolve the Java library directory %q; output:\n%s", wantLibdir, logText)
	}
	if !strings.Contains(logText, "no method java/util/regex/Pattern.compile(Ljava/lang/String;I)Ljava/util/regex/Pattern;") {
		t.Fatalf("real runner did not reach the measured Pattern stop; output:\n%s", logText)
	}
	if !strings.Contains(logText, "ran 24 interpreted calls, 236 bytecode ops") {
		t.Fatalf("real runner counts changed; output:\n%s", logText)
	}
	if !strings.Contains(logText, "lifecycle: done, exit status 1") {
		t.Fatalf("real runner did not exit 1 at the measured stop; output:\n%s", logText)
	}
	if !strings.Contains(logText, "exit: exit status 1") {
		t.Fatalf("profile log did not record exit status 1; output:\n%s", logText)
	}
}

// TestApkStoreRealEditorLaunchPastStartupBound stores a real third-party Java
// APK through the same add path a user's "add an APK" takes, launches it through
// the normal AndroidPak launcher, and requires it to draw its own window and
// still be running far past the ten-second startup bound that used to stop every
// Java app. It is opt-in: it needs the downloaded APK and a Linux runtime build.
//
//	JUKAHUB_REAL_APK=org.billthefarmer.editor_198.apk
//	JUKAHUB_ANDROIDRT_TEST_LOADER=/path/to/loader
//
// ANDROIDPAK_JAVA_SECONDS is the launch's own limit, not the runtime's startup
// bound: at 35 s the run has drawn for half a minute when the runner stops it.
func TestApkStoreRealEditorLaunchPastStartupBound(t *testing.T) {
	apk := strings.TrimSpace(os.Getenv("JUKAHUB_REAL_APK"))
	loader := strings.TrimSpace(os.Getenv("JUKAHUB_ANDROIDRT_TEST_LOADER"))
	if apk == "" || loader == "" {
		t.Skip("set JUKAHUB_REAL_APK and JUKAHUB_ANDROIDRT_TEST_LOADER to run the real store launch")
	}
	apk, err := filepath.Abs(apk)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(apk); err != nil {
		t.Fatalf("real APK: %v", err)
	}

	prevDir, prevRoots := gameProfilesDirOverride, gameProfileRootsOverride
	gameProfilesDirOverride = t.TempDir()
	gameProfileRootsOverride = []string{filepath.Dir(apk)}
	invalidateGameProfileCache()
	t.Cleanup(func() {
		gameProfilesDirOverride, gameProfileRootsOverride = prevDir, prevRoots
		invalidateGameProfileCache()
	})

	// The store's own add path: analyze the APK, then add it to the Games
	// catalog as a Java profile with no native main library.
	info := apkStoreAnalyze(apk, false)
	if info.Tier != apkTierJava || !info.Tier.canAdd() {
		t.Fatalf("real APK is tier %v (addable %v): %q", info.Tier, info.Tier.canAdd(), info.Why)
	}
	added, err := apkStoreAddProfile(info)
	if err != nil {
		t.Fatalf("store add: %v", err)
	}
	if !added.JavaOnly || added.MainLib != "" {
		t.Fatalf("store profile: javaOnly=%v main=%q", added.JavaOnly, added.MainLib)
	}

	rt := t.TempDir()
	script := filepath.Join(rt, "launch.sh")
	if err := os.WriteFile(script, []byte(launchTestWrapper(loader)), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JUKAHUB_ANDROIDRT", rt)
	t.Setenv("JUKAHUB_ANDROIDPAK_MEM_RESERVE_MB", "0")
	t.Setenv("ANDROIDPAK_DEBUG", "1")
	t.Setenv("ANDROIDPAK_INPUT", "off")
	t.Setenv("ANDROIDPAK_JAVA_SECONDS", "35")

	invalidateGameProfileCache()
	var entry gameProfileEntry
	for _, e := range gameProfileEntries() {
		if e.Profile.ID == added.ID {
			entry = e
			break
		}
	}
	if entry.Profile.ID == "" {
		t.Fatalf("store profile %s is not in the Games catalog", added.ID)
	}
	if entry.Issue != "" {
		t.Fatalf("store profile is not launchable: %s", entry.Issue)
	}

	if err := launchGameProfile(entry); err != nil {
		t.Fatalf("launchGameProfile: %v", err)
	}
	logText := waitForProfileLog(t, entry.Profile.ID, 150*time.Second, "lifecycle: done", "exit: ")
	t.Logf("real APK runner output:\n%s", logText)

	if !strings.Contains(logText, "lifecycle: Java activity") {
		t.Fatalf("the real APK did not start its Java activity; output:\n%s", logText)
	}
	if strings.Contains(logText, "threw during onCreate") {
		t.Fatalf("the real APK threw during onCreate; output:\n%s", logText)
	}
	if !strings.Contains(logText, "the app's View tree is drawing at") {
		t.Fatalf("the real APK never drew its own window; output:\n%s", logText)
	}
	// With a limit set the runner does not print the bound-lifted line; it
	// stops at the limit instead, so the proof is a window that outlived the
	// old ten-second startup bound. The smoke suite covers the no-limit case.
	if strings.Contains(logText, "never called setContentView") {
		t.Fatalf("the real APK was treated as a startup, not a drawn app; output:\n%s", logText)
	}
	if !strings.Contains(logText, "mainlib=\n") {
		t.Fatalf("the Java launch exported a main library; output:\n%s", logText)
	}
	if !strings.Contains(logText, "the Java activity's window was up; the launch ended before it called finish()") {
		t.Fatalf("the launch did not record a running, drawn window; output:\n%s", logText)
	}
	if !strings.Contains(logText, "lifecycle: done, exit status 0") {
		t.Fatalf("the drawn launch did not end cleanly; output:\n%s", logText)
	}
}

// waitForProfileLog waits for the launch's own log to hold every want string.
// The log file is closed a moment after the child exits, so the caller reads
// the whole file once both the child's last lifecycle line and the profile's
// exit line are there.
func waitForProfileLog(t *testing.T, id string, timeout time.Duration, wants ...string) string {
	t.Helper()
	path := filepath.Join(gameProfilesLogsDir(), id+".log")
	deadline := time.Now().Add(timeout)
	for {
		data, err := os.ReadFile(path)
		text := string(data)
		found := err == nil
		for _, want := range wants {
			if !strings.Contains(text, want) {
				found = false
				break
			}
		}
		if found {
			return text
		}
		if time.Now().After(deadline) {
			t.Fatalf("profile log %s did not contain %q within %s; log:\n%s", path, wants, timeout, text)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func wslPathForTest(t *testing.T, path string) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		return filepath.ToSlash(path)
	}
	args := []string{}
	if distro := testWSLDistro(); distro != "" {
		args = append(args, "-d", distro)
	}
	args = append(args, "-e", "wslpath", "-u", path)
	out, err := exec.Command("wsl.exe", args...).Output()
	if err != nil {
		t.Fatalf("wslpath %s: %v", path, err)
	}
	return strings.TrimSpace(string(out))
}

func launchTestWrapper(loader string) string {
	if runtime.GOOS == "windows" {
		// Forward the Windows staged paths into WSL. The loader path is already
		// a Windows path here; JUKAHUB_ANDROIDRT_TEST_LOADER is converted with
		// the rest of the launch's paths.
		return `#!/bin/sh
set -eu
export MSYS2_ARG_CONV_EXCL='*'
if [ -n "${JUKAHUB_WSL_DISTRO:-}" ]; then
  WSL="wsl.exe -d $JUKAHUB_WSL_DISTRO"
else
  WSL="wsl.exe"
fi
conv() { $WSL -e wslpath -u "$1"; }
LOADER="$(conv "$JUKAHUB_ANDROIDRT_TEST_LOADER")"
exec $WSL -e env \
  ANDROIDPAK_APK="$(conv "$ANDROIDPAK_APK")" \
  ANDROIDPAK_STAGED="$(conv "$ANDROIDPAK_STAGED")" \
  ANDROIDPAK_DATA="$(conv "$ANDROIDPAK_DATA")" \
  ANDROIDPAK_MAINLIB="${ANDROIDPAK_MAINLIB:-}" \
  ANDROIDPAK_JAVA_HELPER="${ANDROIDPAK_JAVA_HELPER:-}" \
  ANDROIDPAK_ABIS="${ANDROIDPAK_ABIS:-}" \
  ANDROIDPAK_JAVA_SECONDS="${ANDROIDPAK_JAVA_SECONDS:-5}" \
  ANDROIDPAK_INPUT="${ANDROIDPAK_INPUT:-}" \
  ANDROIDPAK_DEBUG="${ANDROIDPAK_DEBUG:-0}" \
  "$LOADER"
`
	}
	return fmt.Sprintf("#!/bin/sh\nexec %q\n", loader)
}
