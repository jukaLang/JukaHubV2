package main

// ps2_video_test.go — the ARMSX2 log reading the launch card trusts
// (ps2_video.go), against the log of a quit that was not a failed start.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file the core looks for and goes on without is not why a start failed.
// JH-N9PNBM's log had ARMSX2 probe its resources folder before booting
// Bust-A-Bloc, and the probe was read as "the core never drew": a quit after
// 2m55s opened a "didn't start" card.
func TestPs2LogProbeBeforeTheGameDoesNotCount(t *testing.T) {
	probe := "[libretro INFO] Failed to open ./.retroarch/system/pcsx2/resources/patches.zip: No such file"
	write := func(lines ...string) string {
		path := filepath.Join(t.TempDir(), "retroarch.log")
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if got := ps2LogLastLineUnplayed(write(probe, "[libretro INFO] Game changed: Bust-A-Bloc (serial SLES-51713, CRC 00000000)"), ps2ResourcesFailureLine); got != "" {
		t.Errorf("a probe the game booted after counted: %q", got)
	}
	if got := ps2LogLastLineUnplayed(write(probe, "PerfLog: 28.9 fps | EE 62% GS 75% VU 26% GPU 93% | frame 3496"), ps2ResourcesFailureLine); got != "" {
		t.Errorf("a probe the core played after counted: %q", got)
	}
	if got := ps2LogLastLineUnplayed(write(probe), ps2ResourcesFailureLine); got == "" {
		t.Error("a probe with nothing after it did not count")
	}
	if got := ps2LogLastLineUnplayed(write("[libretro INFO] Game changed: Bust-A-Bloc", probe), ps2ResourcesFailureLine); got == "" {
		t.Error("a probe after the game changed did not count")
	}
	// A core that never drew still counts the way ps2QuietFailure reads it.
	if got := ps2LogLastLine(write(probe, "[libretro INFO] Frontend refused Vulkan HW context; falling back to Null GS."), ps2NullGSLine); got == "" {
		t.Error("the Null GS fall back did not count")
	}
}

// A core that ended on its Null GS had no graphics API at all: the fall-back
// attempt at a context above it in the same log is not "this build needs
// desktop OpenGL", and the renderer — not the resources folder — is what the
// start card has to name. JH-CCTGN6: ARMSX2, a Vulkan core, ran 2m14s on a
// black screen, was called a desktop OpenGL build, was blacklisted for that,
// and the card sent the player to fetch the resources folder.
func TestPs2NullHostDeviceIsNotADesktopGLBuild(t *testing.T) {
	lines := []string{
		"[INFO] [Video]: Requesting OpenGL context, but RetroArch is compiled against OpenGLES.",
		"[libretro INFO] Font resource 'promptfont.otf' is missing, continuing without it.",
		"[libretro INFO] None Graphics Driver Info:",
		"[libretro INFO] Null host device (no graphics API)",
		"[libretro INFO] EE ARM64: Entering recompiled code (pc=0xBFC00000)",
	}
	if !ps2NullGSLine(lines[3]) || !ps2NullGSIn(lines) {
		t.Fatal("the Null GS device line was not read as the core with no graphics API")
	}
	if issue, ok := gameDiagGPULogIssue(lines); ok {
		t.Fatalf("a core on its Null GS was called a desktop OpenGL build: %+v", issue)
	}
	// Without that line the same refusal is still the desktop OpenGL finding.
	if _, ok := gameDiagGPULogIssue(lines[:2]); !ok {
		t.Fatal("a desktop OpenGL refusal with no Null GS was not reported")
	}
	// And the renderer line, not the font probe, is what ps2AfterGame reads.
	if line, resources := ps2AfterGameLine(ps2TestLog(t, lines...)); resources || !strings.Contains(line, "Null host device") {
		t.Fatalf("ps2AfterGameLine = %q, resources %v; want the Null host device line", line, resources)
	}
}

// A core that aborts while RetroArch is unloading the game and the core did
// not stop the game: JH-FEA989's log ran 3m19s, said "Unloading game",
// "Unloading core" and "Unloading core symbols", and then the shell reported
// SIGABRT. The card must not offer another emulator for that teardown signal.
func TestRetroArchCleanShutdownAfterUnload(t *testing.T) {
	tail := []string{
		"[INFO] [Core]: Content ran for a total of: 00 hours, 03 minutes, 19 seconds.",
		`[INFO] [Runtime]: Saving runtime log file: "./.retroarch/playlists/logs/ARMSX2/Auto Modellista.lrtl".`,
		"[INFO] [Core]: Unloading game..",
		"[INFO] [Core]: Unloading core..",
		"[INFO] [Core]: Unloading core symbols..",
	}
	if !retroArchCleanShutdown(ps2TestLog(t, tail...)) {
		t.Fatal("RetroArch's unload sequence was not read as a clean shutdown")
	}
	// A half sequence is not proof: the game line alone can appear in a log
	// that was cut, and must not suppress the crash finding.
	if retroArchCleanShutdown(ps2TestLog(t, tail[0], tail[2])) {
		t.Fatal("an unload without the core unload counted as a clean shutdown")
	}
	// Nor is an old unload above a newer run's content timer.
	if retroArchCleanShutdown(ps2TestLog(t, tail[2], tail[3], tail[0])) {
		t.Fatal("an old unload above the content timer counted as this run's shutdown")
	}
}

// The renderer finding says what RetroArch's own log names: its OpenGL display
// driver, a build without Vulkan, driver switching off, or a Vulkan driver
// that fell back. JH-FEA989's log has `Found display driver: "gl"` and the
// core's Null GS; the card must connect the two.
func TestPs2RAContextNote(t *testing.T) {
	null := `[libretro ERROR] No hardware context this core can use; falling back to Null GS. Nothing will be drawn.`
	if note := ps2RAContextNote(ps2TestLog(t, null, `[INFO] [Display]: Found display driver: "gl".`)); !strings.Contains(note, "OpenGL") {
		t.Errorf("gl display driver note = %q, want OpenGL named", note)
	}
	if note := ps2RAContextNote(ps2TestLog(t, null, `[ERROR] Requesting Vulkan context, but RetroArch is not compiled against Vulkan.`)); !strings.Contains(note, "without Vulkan") {
		t.Errorf("no-Vulkan note = %q, want the build named", note)
	}
	if note := ps2RAContextNote(ps2TestLog(t, null, `[INFO] [Environ]: Driver switching disabled, GET_PREFERRED_HW_RENDER will be ignored.`)); !strings.Contains(note, "switching is off") {
		t.Errorf("driver-switch note = %q, want the setting named", note)
	}
	if note := ps2RAContextNote(ps2TestLog(t, null, `[WARN] [Video] Vulkan driver failed to start, falling back to "gl".`)); !strings.Contains(note, "failed to start") {
		t.Errorf("Vulkan-fallback note = %q, want the fallback named", note)
	}
	if note := ps2RAContextNote(ps2TestLog(t, null, `[INFO] [Vulkan]: Using GPU: PowerVR.`)); note != "" {
		t.Errorf("a Vulkan log got a context note: %q", note)
	}
}

// The Brick's SD assets are still RetroArch 1.19.1; firmware 1.1.0's SD base
// patch carries 1.21.0. The card names that build only for a Brick whose
// firmware is older, and not on another model.
func TestPs2RAVersionAdvice(t *testing.T) {
	if got := ps2RAVersionAdviceFor(DeviceTrimuiBrick, "1.0.6"); !strings.Contains(got, "1.1.0") || !strings.Contains(got, "1.21.0") {
		t.Errorf("Brick 1.0.6 advice = %q, want the firmware and RetroArch version", got)
	}
	if got := ps2RAVersionAdviceFor(DeviceTrimuiBrick, "1.1.0"); got != "" {
		t.Errorf("Brick 1.1.0 got advice: %q", got)
	}
	if got := ps2RAVersionAdviceFor(DeviceTrimuiSmartPro, "1.0.6"); got != "" {
		t.Errorf("Smart Pro got Brick advice: %q", got)
	}
}

// JukaHub's Vulkan loader for ARMSX2 comes out of Ubuntu's libvulkan1 package
// (ps2_vulkan_stage.go): the loader's own file, not the soname link beside it
// or a file of another folder; a file that is no ELF library is refused before
// it is staged; and the manifest written beside it names the firmware's driver
// by its full path, with an API version the loader reads as 1.1 or newer —
// with 1.0 there it hands ARMSX2 a Vulkan 1.0 instance, which is what the
// firmware's own loader already could not get past (JH-MBBAHY, JH-YHRPUJ).
func TestPs2VulkanLoaderFromPackage(t *testing.T) {
	lib := []byte("\x7fELF, but not a library")
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)
	add := func(h *tar.Header, body []byte) {
		t.Helper()
		h.Size = int64(len(body))
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	add(&tar.Header{Name: "./usr/share/doc/libvulkan1/libvulkan.so.1.txt", Typeflag: tar.TypeReg, Mode: 0o644}, []byte("doc"))
	add(&tar.Header{Name: "./usr/lib/aarch64-linux-gnu/libvulkan.so.1", Typeflag: tar.TypeSymlink, Linkname: "libvulkan.so.1.3.275"}, nil)
	add(&tar.Header{Name: "./usr/lib/aarch64-linux-gnu/libvulkan.so.1.3.275", Typeflag: tar.TypeReg, Mode: 0o644}, lib)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	// A .deb is an ar archive: a 60-byte header before each member, and a
	// member of odd size padded to an even one.
	var deb bytes.Buffer
	deb.WriteString("!<arch>\n")
	member := func(name string, body []byte) {
		fmt.Fprintf(&deb, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", name, 0, 0, 0, "100644", len(body))
		deb.Write(body)
		if len(body)%2 == 1 {
			deb.WriteByte('\n')
		}
	}
	member("debian-binary", []byte("2.0\n"))
	member("control.tar.gz", []byte("odd"))
	member("data.tar.gz", data.Bytes())
	path := filepath.Join(t.TempDir(), "libvulkan1.deb")
	if err := os.WriteFile(path, deb.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	got, name, err := ps2VulkanLoaderFromDeb(path)
	if err != nil || name != "libvulkan.so.1.3.275" || !bytes.Equal(got, lib) {
		t.Fatalf("ps2VulkanLoaderFromDeb = %q, %q, %v; want the loader's own file", got, name, err)
	}
	if err := ps2VulkanCheckLoader(got); err == nil {
		t.Fatal("a file that is not an ELF library passed the loader check")
	}
	for name, want := range map[string]bool{
		"./usr/lib/aarch64-linux-gnu/libvulkan.so.1":       true,
		"usr/lib/aarch64-linux-gnu/libvulkan.so.1.3.275":   true,
		"./usr/lib/aarch64-linux-gnu/libvulkan_lvp.so":     false,
		"./usr/lib/aarch64-linux-gnu/sub/libvulkan.so.1":   false,
		"./usr/share/doc/libvulkan1/libvulkan.so.1.3.275":  false,
		"./usr/lib/aarch64-linux-gnu/libvulkan.so.1.3.275": true,
	} {
		if got := ps2VulkanLoaderMember(name, tar.TypeReg); got != want {
			t.Errorf("ps2VulkanLoaderMember(%q) = %v, want %v", name, got, want)
		}
	}
	if ps2VulkanLoaderMember("./usr/lib/aarch64-linux-gnu/libvulkan.so.1", tar.TypeSymlink) {
		t.Error("the soname link was taken for the loader's file")
	}
	var manifest struct {
		Format string `json:"file_format_version"`
		ICD    struct {
			Library string `json:"library_path"`
			API     string `json:"api_version"`
		} `json:"ICD"`
	}
	if err := json.Unmarshal(ps2VulkanManifestText("/usr/lib/libVK_IMG.so", ps2VulkanAPI), &manifest); err != nil {
		t.Fatalf("the driver manifest is not JSON: %v", err)
	}
	if manifest.Format != "1.0.0" || manifest.ICD.Library != "/usr/lib/libVK_IMG.so" || !strings.HasPrefix(manifest.ICD.API, "1.1.") {
		t.Errorf("the driver manifest reads %+v; want format 1.0.0, the driver's full path and API 1.1", manifest)
	}
}

// ARMSX2 probes its own resources folder under RetroArch's system folder
// (pcsx2/resources) for patches.zip and its fonts. The path contains "BIOS"
// when that folder is the BIOS folder, and the firmware scan took patches.zip
// for a BIOS file to copy into BIOS (JH-MGJR8F). A real missing BIOS file is
// still reported.
func TestPs2ResourcesProbeIsNotMissingFirmware(t *testing.T) {
	rom := "/mnt/SDCARD/Roms/PS2/Naruto - Narutimate Hero 3 (Japan).iso"
	sys := "/mnt/SDCARD/BIOS"
	lines := []string{
		"[libretro INFO] Failed to open /mnt/SDCARD/BIOS/pcsx2/resources/patches.zip: No such file",
		"[libretro INFO] Font resource 'promptfont.otf' is missing, continuing without it.",
		"[libretro INFO] Game changed: NARUTO-ナルト- ナルティメットヒーロー3 (serial SLPS-73251, CRC 00000000)",
		"PerfLog: 24.7 fps | EE 100% GS 5% VU 4% GPU 0% | frame 2131",
	}
	issues, _, _ := gameDiagLogFindings(lines, rom, sys)
	for _, is := range issues {
		if is.Title == "The core reports missing firmware" {
			t.Fatalf("an ARMSX2 resources probe was reported as missing BIOS firmware: %+v", is)
		}
	}
	issues, _, _ = gameDiagLogFindings([]string{"[libretro ERROR] BIOS 'scph70012.bin' is missing"}, rom, sys)
	found := false
	for _, is := range issues {
		if is.Title == "The core reports missing firmware" && len(is.Files) == 1 && is.Files[0] == "scph70012.bin" {
			found = true
		}
	}
	if !found {
		t.Fatal("a real missing BIOS file was not reported as missing firmware")
	}
}

// ps2TestLog writes RetroArch log lines to a temporary file and returns it.
func ps2TestLog(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "retroarch.log")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
