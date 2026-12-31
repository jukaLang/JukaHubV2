package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPPSSPPForkVersionFromNotes(t *testing.T) {
	name := "PPSSPP 2.0.1 for TrimUI / PowerVR handhelds (v2.0.1-trimui.1)"
	if got := ppssppVersionFromNotes(name); got != "2.0.1" {
		t.Fatalf("got %q, want 2.0.1", got)
	}
}

func TestPPSSPPForkVersionFromTag(t *testing.T) {
	cases := map[string]string{
		"v2.0.1-trimui.1": "2.0.1",
		"v2.0.1":          "2.0.1",
		"2.0.1-trimui.1":  "2.0.1",
		"ppsspp-tg5040":   "",
		"v2.0-trimui.2":   "2.0",
		"":                "",
	}
	for in, want := range cases {
		if got := ppssppForkVersionFromTag(in); got != want {
			t.Errorf("ppssppForkVersionFromTag(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestPPSSPPForkSeedKeepsShippedConfig: a first install of the 2.0 package
// takes its suggested settings for the model (Vulkan, accurate CPU settings)
// and does not repair it to OpenGL / Vulkan off like the 1.20 builds on the
// firmware's SDL2 require.
func TestPPSSPPForkSeedKeepsShippedConfig(t *testing.T) {
	root, _ := ppssppTestEnv(t)
	dir := filepath.Join(root, "builds", "jukahub-2.0.1-test")
	ppssppWriteFiles(t, dir, ppssppFiles(
		"Emu/PSP/PPSSPPSDL_TrimUI", ppssppFakeELF("2.0.1"),
		"Emu/PSP/assets/ppge_atlas.zim", "atlas",
		"Emu/PSP/default_configs/SYSTEM/ppsspp-SmartPro.ini", "[Graphics]\nGraphicsBackend = 3 (VULKAN)\nFullScreen = False\nInternalResolution = 1\n[CPU]\nCPUSpeed = 0\n",
		"Emu/PSP/default_configs/SYSTEM/ppsspp-Brick.ini", "[Graphics]\nGraphicsBackend = 3 (VULKAN)\n",
	))
	b := ppssppBuild{Tag: "jukahub-2.0.1-test", Version: "2.0.1", Platform: "tg5040", Dir: dir,
		Layout: ppssppLayout{Binary: "Emu/PSP/PPSSPPSDL_TrimUI", Work: "Emu/PSP", Home: "Emu/PSP", Assets: "Emu/PSP/assets"}}
	if !ppssppIsForkBuild(b) {
		t.Fatal("the 2.0 package is not recognised as the fork build")
	}
	ppssppSeedHomeFor(b, "", DeviceTrimuiSmartPro)
	data, err := os.ReadFile(filepath.Join(b.memstick(), "SYSTEM", "ppsspp.ini"))
	if err != nil {
		t.Fatal(err)
	}
	ini := string(data)
	for _, want := range []string{"GraphicsBackend = 3 (VULKAN)", "FullScreen = True", "InternalResolution = 1", "CPUSpeed = 0"} {
		if !strings.Contains(ini, want) {
			t.Errorf("first install lost %q:\n%s", want, ini)
		}
	}
	if strings.Contains(ini, "DisabledGraphicsBackends = VULKAN") || strings.Contains(ini, "GraphicsBackend = 0 (OPENGL)") {
		t.Errorf("the 2.0 package was forced to OpenGL:\n%s", ini)
	}
	if !regularFile(filepath.Join(b.memstick(), "SYSTEM", "controls.ini")) {
		t.Error("no TrimUI button mapping was written")
	}
}

// TestPPSSPPPrepareHomeForkKeepsBackend: the every-launch repair leaves a 2.0
// build's chosen back end alone, while the 1.20 builds still get OpenGL.
func TestPPSSPPPrepareHomeForkKeepsBackend(t *testing.T) {
	sys := filepath.Join(t.TempDir(), "SYSTEM")
	ppssppWriteFiles(t, sys, ppssppFiles("ppsspp.ini", "[Graphics]\nGraphicsBackend = 3 (VULKAN)\nFullScreen = True\n"))
	ppssppPrepareHome(sys, "tg5040", true)
	data, _ := os.ReadFile(filepath.Join(sys, "ppsspp.ini"))
	if !strings.Contains(string(data), "GraphicsBackend = 3 (VULKAN)") || strings.Contains(string(data), "DisabledGraphicsBackends") {
		t.Errorf("fork build settings changed:\n%s", data)
	}
	ppssppPrepareHome(sys, "tg5040", false)
	data, _ = os.ReadFile(filepath.Join(sys, "ppsspp.ini"))
	if !strings.Contains(string(data), "GraphicsBackend = 0 (OPENGL)") || !strings.Contains(string(data), "DisabledGraphicsBackends = VULKAN") {
		t.Errorf("non-fork build was not repaired to OpenGL:\n%s", data)
	}
}

// TestPPSSPPResumeBuildKept: a build that saves a game for a power off is not
// replaced by one that cannot (ppsspp_resume.go, ppssppAutoDecide).
func TestPPSSPPResumeBuildKept(t *testing.T) {
	root, _ := ppssppTestEnv(t)
	mk := func(tag string, resume bool) ppssppBuild {
		dir := filepath.Join(root, "builds", tag)
		ppssppWriteFiles(t, dir, ppssppFiles(
			"Emu/PSP/PPSSPPSDL_TrimUI", ppssppFakeELF("1.0"),
			"Emu/PSP/PPSSPPSDL", ppssppFakeELF("1.0"),
		))
		b := ppssppBuild{Tag: tag, Version: "1.20.3", Platform: "tg5040", Dir: dir,
			Layout: ppssppLayout{Binary: "Emu/PSP/PPSSPPSDL", Work: "Emu/PSP", Home: "Emu/PSP"}}
		if resume {
			if err := os.WriteFile(filepath.Join(dir, "Emu", "PSP", ppssppResumeFlagName), []byte(ppssppResumeCapability+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return b
	}
	resumeBuild := mk("jukahub-resume-1.20.3-0badc0de", true)
	forkDir := filepath.Join(root, "builds", "jukahub-2.0.1-cafebabe")
	ppssppWriteFiles(t, forkDir, ppssppFiles("Emu/PSP/PPSSPPSDL_TrimUI", ppssppFakeELF("2.0.1")))
	forkBuild := ppssppBuild{Tag: "jukahub-2.0.1-cafebabe", Version: "2.0.1", Platform: "tg5040", Dir: forkDir,
		Layout: ppssppLayout{Binary: "Emu/PSP/PPSSPPSDL_TrimUI", Work: "Emu/PSP", Home: "Emu/PSP"}}
	st := ppssppState{Builds: []ppssppBuild{resumeBuild}, Active: resumeBuild.Tag, Choice: ppssppChoiceJukaHub}
	if ppssppShouldSwitch(st, forkBuild, "1.20.3", false) {
		t.Error("a switch away from the save-on-request build to one without it was allowed")
	}
	rel := ppssppRelease{Tag: forkBuild.Tag, Version: forkBuild.Version}
	if got := ppssppAutoDecide(coreUpdateInstall, st, rel, "1.20.3", false); got != ppssppAutoNothing {
		t.Errorf("auto-update action for a build without save-on-request over the resume build = %v", got)
	}
	rel.Resume = true
	if got := ppssppAutoDecide(coreUpdateInstall, st, rel, "1.20.3", false); got != ppssppAutoInstall {
		t.Errorf("auto-update action for a newer save-on-request build = %v", got)
	}
	if got := ppssppSourceShort(resumeBuild.Tag); got != "JukaHub build" {
		t.Errorf("resume build source short = %q", got)
	}
	if ppssppSourceName(resumeBuild.Tag) == ppssppSourceName(forkBuild.Tag) {
		t.Error("the resume build and the 2.0 build share a source name")
	}
}

// TestPPSSPPFetchOwnReleaseNewestTagAssetAndForkInstall runs the whole 2.0
// path: the newest release is asked for by /releases/latest, its asset is found
// by the tag (v2.0.1-trimui.2 -> ppsspp-powervr-handhelds-v2.0.1-trimui.2.zip),
// and a fresh install takes the package's Smart Pro settings (Vulkan, 1x
// resolution) without forcing OpenGL or disabling Vulkan.
func TestPPSSPPFetchOwnReleaseNewestTagAssetAndForkInstall(t *testing.T) {
	root, _ := ppssppTestEnv(t)
	tag := "v2.0.1-trimui.2"
	asset := ppssppForkAssetName(tag)
	zipData := ppssppTestZip(t, ppssppFiles(
		"Emu/PSP/PPSSPPSDL_TrimUI", ppssppFakeELF("2.0.1"),
		"Emu/PSP/assets/ppge_atlas.zim", "atlas",
		"Emu/PSP/assets/gamecontrollerdb.txt", "pads",
		"Emu/PSP/default_configs/SYSTEM/ppsspp-SmartPro.ini", "[Graphics]\nGraphicsBackend = 3 (VULKAN)\nFullScreen = True\nInternalResolution = 1\n[CPU]\nCPUSpeed = 0\n",
	))
	digest := ppssppDigestOf(zipData)
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	allowUpdateTestServer(t, server.URL)
	prevAPI := standaloneAPIBase
	standaloneAPIBase = server.URL
	t.Cleanup(func() { standaloneAPIBase = prevAPI })
	prevDevice := ppssppDeviceFn
	ppssppDeviceFn = func() DeviceModel { return DeviceTrimuiSmartPro }
	t.Cleanup(func() { ppssppDeviceFn = prevDevice })
	asked := ""
	mux.HandleFunc("/repos/"+ppssppOwnRepo+"/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path
		fmt.Fprintf(w, `{"tag_name":%q,"name":%q,"body":"SDL3 3.4.22; GPL-2.0","assets":[{"name":%q,"browser_download_url":%q,"size":%d,"digest":%q}]}`,
			tag, "PPSSPP 2.0.1 for TrimUI / PowerVR handhelds ("+tag+")", asset, server.URL+"/dl/"+asset, len(zipData), digest)
	})
	mux.HandleFunc("/dl/"+asset, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(zipData) })
	ctx := context.Background()
	rel, err := ppssppFetchOwnRelease(ctx, server.Client())
	if err != nil {
		t.Fatalf("fetch own release: %v", err)
	}
	if asked != "/repos/"+ppssppOwnRepo+"/releases/latest" {
		t.Errorf("asked %q, not the newest release", asked)
	}
	wantTag := "jukahub-2.0.1-" + strings.TrimPrefix(digest, "sha256:")[:8]
	if rel.Tag != wantTag || rel.Asset != asset || rel.Version != "2.0.1" || rel.Resume {
		t.Fatalf("release = %+v, want tag %s asset %s", rel, wantTag, asset)
	}
	b, err := ppssppInstall(ctx, server.Client(), rel, "tg5040", ppssppFirmwareInfo{}, nil)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if b.Dir != filepath.Join(root, "builds", wantTag) || b.Version != "2.0.1" || b.Layout.Binary != "Emu/PSP/PPSSPPSDL_TrimUI" || !regularFile(b.binary()) {
		t.Fatalf("installed build = %+v", b)
	}
	data, err := os.ReadFile(filepath.Join(b.memstick(), "SYSTEM", "ppsspp.ini"))
	if err != nil {
		t.Fatal(err)
	}
	ini := string(data)
	for _, want := range []string{"GraphicsBackend = 3 (VULKAN)", "FullScreen = True", "InternalResolution = 1", "CPUSpeed = 0"} {
		if !strings.Contains(ini, want) {
			t.Errorf("fresh install lost %q:\n%s", want, ini)
		}
	}
	if strings.Contains(ini, "GraphicsBackend = 0 (OPENGL)") || strings.Contains(ini, "DisabledGraphicsBackends = VULKAN") {
		t.Errorf("fresh 2.0 install was forced to OpenGL:\n%s", ini)
	}
	if ppssppBinaryCanResume(b.binary()) {
		t.Error("the 2.0 build claims save-on-request")
	}
}

// TestPPSSPPResumeInstallSelectsSaveOnRequestSource: with a newest 2.0 release
// that has no save-on-request, the Resume option picks JukaHub's 1.20.3 build
// from ppsspp-tg5040, and installing it gives a build that takes the save
// request. A newest 2.0 release that names save-on-request is taken as it is.
func TestPPSSPPResumeInstallSelectsSaveOnRequestSource(t *testing.T) {
	ppssppTestEnv(t)
	pakFiles := ppssppTestPak("1.20.3")
	pakFiles["PSP.pak/PPSSPP/"+ppssppResumeFlagName] = []byte(ppssppResumeCapability + "\n")
	pakData := ppssppTestZip(t, pakFiles)
	pakDigest := ppssppDigestOf(pakData)
	forkData := ppssppTestZip(t, ppssppFiles("Emu/PSP/PPSSPPSDL_TrimUI", ppssppFakeELF("2.0.1")))
	forkDigest := ppssppDigestOf(forkData)
	forkBody := "SDL3 3.4.22; GPL-2.0"
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	allowUpdateTestServer(t, server.URL)
	prevAPI := standaloneAPIBase
	standaloneAPIBase = server.URL
	t.Cleanup(func() { standaloneAPIBase = prevAPI })
	tag := "v2.0.1-trimui.2"
	asset := ppssppForkAssetName(tag)
	mux.HandleFunc("/repos/"+ppssppOwnRepo+"/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":%q,"name":%q,"body":%q,"assets":[{"name":%q,"browser_download_url":%q,"size":%d,"digest":%q}]}`,
			tag, "PPSSPP 2.0.1 for TrimUI / PowerVR handhelds ("+tag+")", forkBody, asset, server.URL+"/dl/"+asset, len(forkData), forkDigest)
	})
	mux.HandleFunc("/repos/"+ppssppResumeRepo+"/releases/tags/"+ppssppResumeTag, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":%q,"name":"PPSSPP 1.20.3 for TrimUI (tg5040)","body":"Resume:    save-on-request (JukaHub's change: SIGUSR1 writes a state to $JUKAHUB_PPSSPP_SAVE_TO)","assets":[{"name":%q,"browser_download_url":%q,"size":%d,"digest":%q}]}`,
			ppssppResumeTag, ppssppResumeAsset, server.URL+"/dl/"+ppssppResumeAsset, len(pakData), pakDigest)
	})
	mux.HandleFunc("/dl/"+asset, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(forkData) })
	mux.HandleFunc("/dl/"+ppssppResumeAsset, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(pakData) })
	ctx := context.Background()
	rel, err := ppssppFetchResumeInstallRelease(ctx, server.Client())
	if err != nil {
		t.Fatalf("resume install release: %v", err)
	}
	if !rel.Resume || !ppssppIsResumeTag(rel.Tag) || ppssppIsOwnTag(rel.Tag) || rel.Version != "1.20.3" {
		t.Fatalf("resume option picked %+v, not the save-on-request source", rel)
	}
	b, err := ppssppInstall(ctx, server.Client(), rel, "tg5040", ppssppFirmwareInfo{}, nil)
	if err != nil {
		t.Fatalf("install resume build: %v", err)
	}
	if b.Version != "1.20.3" || !ppssppBinaryCanResume(b.binary()) {
		t.Fatalf("installed resume build = %+v (can resume: %v)", b, ppssppBinaryCanResume(b.binary()))
	}
	// Once it plays PSP games, a newer 2.0 release without save-on-request is
	// neither switched to nor chosen by auto-update; one with it is.
	st := ppssppState{Builds: []ppssppBuild{b}, Active: b.Tag, Choice: ppssppChoiceJukaHub}
	fork := ppssppRelease{Tag: "jukahub-2.0.1-11223344", Version: "2.0.1"}
	if ppssppShouldSwitch(st, ppssppBuild{Tag: fork.Tag, Version: fork.Version, Platform: "tg5040", Dir: filepath.Join(rootForTest(t), "builds", fork.Tag), Layout: ppssppLayout{Binary: "Emu/PSP/PPSSPPSDL_TrimUI"}}, "1.20.3", false) {
		t.Error("a switch away from the installed save-on-request build was allowed")
	}
	if got := ppssppAutoDecide(coreUpdateInstall, st, fork, "1.20.3", false); got != ppssppAutoNothing {
		t.Errorf("auto-update action over the resume build = %v, want nothing", got)
	}
	fork.Resume = true
	if got := ppssppAutoDecide(coreUpdateInstall, st, fork, "1.20.3", false); got != ppssppAutoInstall {
		t.Errorf("auto-update action for a save-on-request 2.0 release = %v, want install", got)
	}
	forkBody = "Resume: save-on-request (JukaHub's change)"
	rel, err = ppssppFetchResumeInstallRelease(ctx, server.Client())
	if err != nil || !ppssppIsOwnTag(rel.Tag) || rel.Version != "2.0.1" {
		t.Errorf("a 2.0 release with save-on-request was not taken directly: %+v, %v", rel, err)
	}
}

func rootForTest(t *testing.T) string {
	t.Helper()
	root := ppssppManagedRootFn()
	if root == "" {
		t.Fatal("no managed root")
	}
	return root
}
