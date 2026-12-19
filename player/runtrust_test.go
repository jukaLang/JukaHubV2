package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDownloadedProgramExtensionsNeedConfirm(t *testing.T) {
	for _, name := range []string{
		"setup.exe", "run.bat", "x.cmd", "x.ps1", "x.vbs", "x.lnk", "x.url",
		"x.msi", "x.reg", "launch.sh", "Game.jar", "tool.py", "x.application",
		"x.appref-ms", "x.jnlp", "x.msc",
	} {
		if !downloadedProgramExt(name) {
			t.Errorf("downloadedProgramExt(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"notes.txt", "pic.png", "doc.pdf", "song.mp3", "archive.zip", "noext"} {
		if downloadedProgramExt(name) {
			t.Errorf("downloadedProgramExt(%q) = true, want false", name)
		}
	}
}

func TestDownloadedProgramConfirmOnlyInDownloads(t *testing.T) {
	old := chatSaveDirOverride
	dir := t.TempDir()
	chatSaveDirOverride = dir
	t.Cleanup(func() { chatSaveDirOverride = old })

	inside := filepath.Join(dir, "setup.exe")
	if !pathInDownloads(inside) || !downloadedProgramNeedsConfirm(inside) {
		t.Fatalf("a downloaded .exe in %q did not need confirmation", dir)
	}
	if downloadedProgramNeedsConfirm(filepath.Join(dir, "notes.txt")) {
		t.Fatal("a text file in Downloads must not need a run confirmation")
	}
	outside := filepath.Join(t.TempDir(), "setup.exe")
	if pathInDownloads(outside) || downloadedProgramNeedsConfirm(outside) {
		t.Fatalf("%q was treated as a Downloads file", outside)
	}
}

func TestRunTrustArmNeedsSecondPressWithinWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup.exe")
	other := filepath.Join(t.TempDir(), "other.exe")
	now := time.Unix(1000, 0)

	var a runTrustArm
	start, armed := runTrustStep(&a, path, now)
	if start || !armed {
		t.Fatalf("first press = start %v, armed %v; want false, true", start, armed)
	}
	start, armed = runTrustStep(&a, other, now.Add(time.Second))
	if start || !armed || !runTrustArmReady(&a, other, now.Add(time.Second)) {
		t.Fatal("a different path must start a new warning")
	}
	start, armed = runTrustStep(&a, other, now.Add(time.Second+runTrustArmWindow))
	if !start || armed {
		t.Fatalf("second press within the window = start %v, armed %v; want true, false", start, armed)
	}
	start, armed = runTrustStep(&a, path, now.Add(20*time.Second))
	if start || !armed {
		t.Fatal("a press after the window must arm a new warning")
	}
	start, armed = runTrustStep(&a, path, now.Add(20*time.Second+runTrustArmWindow+time.Millisecond))
	if start || !armed {
		t.Fatal("a late press must not count as the second press")
	}
}

func TestSecuritySurfacesSayProgramsAreNotSandboxed(t *testing.T) {
	found := false
	for _, row := range securityPostureRows(&Config{}) {
		if row.Label != "App permissions" {
			continue
		}
		found = true
		low := strings.ToLower(row.Detail)
		if !strings.Contains(low, "sandbox") {
			t.Errorf("App permissions row does not mention the lack of a sandbox: %q", row.Detail)
		}
		if !strings.Contains(low, "scripts") || !strings.Contains(low, "java") || !strings.Contains(low, "windows") {
			t.Errorf("App permissions row does not name the unsandboxed programs: %q", row.Detail)
		}
	}
	if !found {
		t.Fatal("the posture summary has no App permissions row")
	}
	fallback := strings.ToLower(sectrustDocFallback)
	for _, want := range []string{"not sandbox", "wine", "java", "root", "chat", "windows apps"} {
		if !strings.Contains(fallback, want) {
			t.Errorf("in-app security summary is missing %q", want)
		}
	}
	what, why, section := sectrustExplain("process")
	if section != "Programs, scripts and downloads (no sandbox)" {
		t.Errorf("process sheet section = %q", section)
	}
	low := strings.ToLower(what + " " + why)
	if !strings.Contains(low, "not sandbox") || !strings.Contains(low, "wine") || !strings.Contains(low, "java") {
		t.Errorf("process sheet does not explain the missing sandbox: %q / %q", what, why)
	}
	doc, err := os.ReadFile(filepath.Join("..", "SECURITY.md"))
	if err != nil {
		t.Fatalf("reading SECURITY.md: %v", err)
	}
	text := string(doc)
	for _, want := range []string{
		"## Programs, scripts and downloads (no sandbox)",
		"Windows and Wine programs",
		"full system rights",
		"not isolation",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("SECURITY.md is missing %q", want)
		}
	}
}
