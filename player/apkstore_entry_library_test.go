package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

// A Godot APK launches through GodotApp's Java shell, but AndroidRT drives
// libgodot_android.so directly. The store must select that library as the
// profile's main library and offer the APK as an addable engine game.
func TestApkStoreSelectsRunnableEngineLibrary(t *testing.T) {
	root := axEl("manifest", []axAttr{{name: "package", typ: apkxTypeString, str: "com.example.godot"}},
		axEl("application", []axAttr{axBool("hasCode", axIDHasCode, true)},
			axEl("activity", []axAttr{axString("name", axIDName, "com.godot.game.GodotApp")},
				axEl("intent-filter", nil,
					axEl("action", []axAttr{axString("name", axIDName, "android.intent.action.MAIN")}),
					axEl("category", []axAttr{axString("name", axIDName, "android.intent.category.LAUNCHER")}),
				),
			),
		),
	)
	dir := t.TempDir()
	apk := filepath.Join(dir, "godot.apk")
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
	add("lib/arm64-v8a/libc++_shared.so", make([]byte, 512))
	add("lib/arm64-v8a/libgodot_android.so", append([]byte("dynstr\x00"),
		[]byte("Java_org_godotengine_godot_GodotLib_initialize\x00Java_org_godotengine_godot_GodotLib_setup\x00"+
			"Java_org_godotengine_godot_GodotLib_step\x00")...))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	info := apkStoreAnalyze(apk, false)
	if info.Engine != apkEngineGodot || info.Tier != apkTierNative || !info.Tier.canAdd() ||
		info.MainLib != "libgodot_android.so" || info.EntryLib != "lib/arm64-v8a/libgodot_android.so" {
		t.Fatalf("Godot selection: engine=%q tier=%v main=%q entry=%q verdict=%q",
			info.Engine, info.Tier, info.MainLib, info.EntryLib, info.Verdict)
	}
	if info.Screenless {
		t.Fatalf("a runnable Godot APK was marked screenless: %q", info.Why)
	}
	if !apkStoreCanAddDownloaded(info) {
		t.Fatal("a runnable Godot download is not offered the install path")
	}
	profile, err := apkStoreBuildProfile(info, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if profile.MainLib != "libgodot_android.so" || profile.JavaOnly {
		t.Fatalf("Godot profile: main=%q javaOnly=%v", profile.MainLib, profile.JavaOnly)
	}
}

// Minecraft's launcher is a Java class over GameActivity, and its main library
// is libminecraftpe.so. The store must name that library in the profile rather
// than leaving the launch to guess the largest .so.
func TestApkStoreSelectsMinecraftMainLibrary(t *testing.T) {
	root := axEl("manifest", []axAttr{{name: "package", typ: apkxTypeString, str: "com.mojang.minecraftpe"}},
		axEl("application", []axAttr{axBool("hasCode", axIDHasCode, true)},
			axEl("activity", []axAttr{axString("name", axIDName, "com.mojang.minecraftpe.MainActivity")},
				axEl("intent-filter", nil,
					axEl("action", []axAttr{axString("name", axIDName, "android.intent.action.MAIN")}),
					axEl("category", []axAttr{axString("name", axIDName, "android.intent.category.LAUNCHER")}),
				),
			),
		),
	)
	dir := t.TempDir()
	apk := filepath.Join(dir, "minecraft.apk")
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
	add("lib/arm64-v8a/libfmod.so", make([]byte, 512))
	add("lib/arm64-v8a/libminecraftpe.so", append([]byte("dynstr\x00"),
		[]byte("Java_com_google_androidgamesdk_GameActivity_initializeNativeCode\x00")...))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	info := apkStoreAnalyze(apk, false)
	if info.Tier != apkTierMinecraft || !info.Tier.canAdd() || info.Engine != apkEngineMinecraft ||
		info.MainLib != "libminecraftpe.so" || info.EntryLib != "lib/arm64-v8a/libminecraftpe.so" {
		t.Fatalf("Minecraft selection: engine=%q tier=%v main=%q entry=%q verdict=%q",
			info.Engine, info.Tier, info.MainLib, info.EntryLib, info.Verdict)
	}
	profile, err := apkStoreBuildProfile(info, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if profile.MainLib != "libminecraftpe.so" || profile.JavaOnly {
		t.Fatalf("Minecraft profile: main=%q javaOnly=%v", profile.MainLib, profile.JavaOnly)
	}
}

// A NativeActivity or GameActivity APK may bundle a large helper library.
// The Games profile must start the library with the activity's entry point.
func TestApkStoreSelectsNativeEntryLibrary(t *testing.T) {
	for _, tc := range []struct {
		name     string
		launcher string
		entry    string
	}{
		{"native activity", "android.app.NativeActivity", "ANativeActivity_onCreate"},
		{"game activity", "com.google.androidgamesdk.GameActivity", "Java_com_google_androidgamesdk_GameActivity_initializeNativeCode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := axEl("manifest", []axAttr{{name: "package", typ: apkxTypeString, str: "org.example.multilib"}},
				axEl("application", []axAttr{axBool("hasCode", axIDHasCode, true)},
					axEl("activity", []axAttr{axString("name", axIDName, tc.launcher)},
						axEl("intent-filter", nil,
							axEl("action", []axAttr{axString("name", axIDName, "android.intent.action.MAIN")}),
							axEl("category", []axAttr{axString("name", axIDName, "android.intent.category.LAUNCHER")}),
						),
					),
				),
			)
			dir := t.TempDir()
			apk := filepath.Join(dir, "multi.apk")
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
			add("lib/arm64-v8a/libhelper.so", make([]byte, 1024))
			add("lib/arm64-v8a/libentry.so", append([]byte("dynstr\x00"), []byte(tc.entry+"\x00")...))
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			if err := out.Close(); err != nil {
				t.Fatal(err)
			}
			info := apkStoreAnalyze(apk, false)
			if info.Tier != apkTierNative || info.MainLib != "libentry.so" ||
				info.EntryLib != "lib/arm64-v8a/libentry.so" {
				t.Fatalf("selection: tier=%v main=%q entry=%q verdict=%q", info.Tier, info.MainLib, info.EntryLib, info.Verdict)
			}
			profile, err := apkStoreBuildProfile(info, []string{dir})
			if err != nil {
				t.Fatal(err)
			}
			if profile.MainLib != "libentry.so" {
				t.Fatalf("Games profile loads %q, want libentry.so", profile.MainLib)
			}
		})
	}
}
