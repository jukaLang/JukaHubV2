package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJukaLinuxInstallerCatalogHasCommonApps(t *testing.T) {
	names := map[string]bool{}
	for _, item := range jlxInstallerCatalog {
		names[item.name] = true
	}
	if !names["LibreOffice"] {
		t.Fatal("LibreOffice is missing from the installer catalog")
	}
	if !names["Notepad++"] {
		t.Fatal("Notepad++ is missing from the installer catalog")
	}
	found := false
	for _, app := range jlxBuiltinApps(nil) {
		if app.Internal == "installer" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("the App Installer is not a built-in app")
	}
}

func TestJukaLinuxInstallerDownloadAndInstall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("installer-bytes"))
	}))
	defer server.Close()

	tmp := t.TempDir()
	p := jlxPathsFor(tmp)
	jlx = jlxUI{}
	jlx.paths = p
	jlx.paths.Home = p.Home
	jlx.notice = ""

	origLookPath := jlxLookPath
	origCommand := jlxCommand
	origExec := jlxExecCommand
	jlxLookPath = func(string) (string, error) { return "/usr/bin/fake", nil }
	var got []string
	jlxCommand = func(name string, args ...string) *exec.Cmd {
		got = append([]string{name}, args...)
		return exec.Command("cmd", "/c", "exit 0")
	}
	defer func() {
		jlxLookPath = origLookPath
		jlxCommand = origCommand
		jlxExecCommand = origExec
	}()

	item := jlxInstallerItem{
		name:         "TestApp",
		runner:       "wine",
		downloadURL:  server.URL + "/test-installer.exe",
		downloadName: "test-installer.exe",
		installArgs:  func(path string) []string { return []string{"wine", path, "/S"} },
		launchArgs:   []string{"wine", "C:\\Program Files\\TestApp\\test.exe"},
	}
	jlxDownloadAndInstall(item)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(jlx.notice, "TestApp is ready.") {
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(jlx.notice, "TestApp is ready.") {
		t.Fatalf("install did not finish: %q", jlx.notice)
	}
	if len(got) == 0 || got[0] != "wine" {
		t.Fatalf("install command was not run: %v", got)
	}
	app := jlxInstalledByName("TestApp")
	if app.Path == "" {
		t.Fatal("installed app was not added to the desktop")
	}
	if app.Exec != "wine" {
		t.Fatalf("installed app launches with %q, want wine", app.Exec)
	}
	found := false
	for _, a := range jlxDesktopApps(nil) {
		if strings.EqualFold(a.Name, "TestApp") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("installed app is not in the desktop app list")
	}

	jlxLaunchApp(nil, app)
	if jlx.pendingApp == nil || !strings.EqualFold(jlx.pendingApp.Name, "TestApp") {
		t.Fatal("launching the installed app did not prepare it to run")
	}
	var launched []string
	jlxExecCommand = func(path string, args ...string) *exec.Cmd {
		launched = append([]string{path}, args...)
		return exec.Command("cmd", "/c", "exit 0")
	}
	jlxRunPendingApp(nil)
	if len(launched) == 0 || launched[0] != "wine" || launched[1] != "C:\\Program Files\\TestApp\\test.exe" {
		t.Fatalf("installed app launched the wrong target: %v", launched)
	}

	data, err := os.ReadFile(filepath.Join(jlx.paths.Home, "jukalinux-downloads", "test-installer.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "installer-bytes" {
		t.Fatalf("downloaded file has wrong content: %q", string(data))
	}
}

func TestJukaLinuxFlatpakFileInstall(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "example.flatpak")
	if err := os.WriteFile(path, []byte("bundle"), 0o644); err != nil {
		t.Fatal(err)
	}

	jlx.notice = ""
	origLookPath := jlxLookPath
	origCommand := jlxCommand
	jlxLookPath = func(string) (string, error) { return "/usr/bin/flatpak", nil }
	var got []string
	jlxCommand = func(name string, args ...string) *exec.Cmd {
		got = append([]string{name}, args...)
		return exec.Command("cmd", "/c", "exit 0")
	}
	defer func() {
		jlxLookPath = origLookPath
		jlxCommand = origCommand
	}()

	jlxInstallFlatpakFile(path)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(jlx.notice, "example.flatpak is ready.") {
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(jlx.notice, "example.flatpak is ready.") {
		t.Fatalf("flatpak install did not finish: %q", jlx.notice)
	}
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "flatpak") || !strings.Contains(joined, "--bundle") || !strings.Contains(joined, path) {
		t.Fatalf("flatpak command was wrong: %v", got)
	}
}

func TestJukaLinuxFlatpakFileIcon(t *testing.T) {
	if jlxFileIcon(jlxFileEntry{name: "app.flatpak"}) != "packages" {
		t.Fatal("flatpak files do not use the package icon")
	}
}
func TestJukaLinuxInstallerNotepadPlusPlusViaWine(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("npp-installer-bytes"))
	}))
	defer server.Close()

	tmp := t.TempDir()
	p := jlxPathsFor(tmp)
	jlx = jlxUI{}
	jlx.paths = p
	jlx.paths.Home = p.Home
	jlx.notice = ""

	origLookPath := jlxLookPath
	origCommand := jlxCommand
	origExec := jlxExecCommand
	jlxLookPath = func(string) (string, error) { return "/usr/bin/fake", nil }
	var commands [][]string
	jlxCommand = func(name string, args ...string) *exec.Cmd {
		commands = append(commands, append([]string{name}, args...))
		return exec.Command("cmd", "/c", "exit 0")
	}
	defer func() {
		jlxLookPath = origLookPath
		jlxCommand = origCommand
		jlxExecCommand = origExec
	}()

	item := jlxInstallerItem{
		name:         "Notepad++",
		description:  "Text editor (Windows program run with Wine)",
		runner:       "wine",
		downloadName: "npp-installer.exe",
		resolveURL:   func() string { return server.URL + "/npp.8.6.8.Installer.x64.exe" },
		installArgs:  func(path string) []string { return []string{"wine", path, "/S"} },
		launchArgs:   []string{"wine", `C:\Program Files\Notepad++\notepad++.exe`},
	}
	jlxInstallItem(item)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(jlx.notice, "Notepad++ is ready.") {
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(jlx.notice, "Notepad++ is ready.") {
		t.Fatalf("Notepad++ install did not finish: %q", jlx.notice)
	}
	installed := false
	for _, cmd := range commands {
		if len(cmd) >= 3 && cmd[0] == "wine" && strings.Contains(strings.Join(cmd, " "), "/S") {
			installed = true
			break
		}
	}
	if !installed {
		t.Fatalf("Notepad++ was not installed with Wine: %v", commands)
	}

	app := jlxInstalledByName("Notepad++")
	if app.Path == "" || app.Exec != "wine" {
		t.Fatalf("Notepad++ was not added to the desktop: %+v", app)
	}
	found := false
	for _, a := range jlxDesktopApps(nil) {
		if strings.EqualFold(a.Name, "Notepad++") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("Notepad++ is not in the desktop app list")
	}

	jlxLaunchApp(nil, app)
	if jlx.pendingApp == nil || !strings.EqualFold(jlx.pendingApp.Name, "Notepad++") {
		t.Fatal("launching Notepad++ did not prepare it to run")
	}
	var launched []string
	jlxExecCommand = func(path string, args ...string) *exec.Cmd {
		launched = append([]string{path}, args...)
		return exec.Command("cmd", "/c", "exit 0")
	}
	jlxRunPendingApp(nil)
	if len(launched) == 0 || launched[0] != "wine" || launched[1] != `C:\Program Files\Notepad++\notepad++.exe` {
		t.Fatalf("Notepad++ launched the wrong target: %v", launched)
	}
}

func TestJukaLinuxInstallerLibreOfficeMenuAndLaunch(t *testing.T) {
	tmp := t.TempDir()
	p := jlxPathsFor(tmp)
	jlx = jlxUI{}
	jlx.paths = p
	jlx.paths.Home = p.Home
	jlx.notice = ""

	origLookPath := jlxLookPath
	origCommand := jlxCommand
	origExec := jlxExecCommand
	jlxLookPath = func(string) (string, error) { return "/usr/bin/flatpak", nil }
	var commands [][]string
	jlxCommand = func(name string, args ...string) *exec.Cmd {
		commands = append(commands, append([]string{name}, args...))
		return exec.Command("cmd", "/c", "exit 0")
	}
	defer func() {
		jlxLookPath = origLookPath
		jlxCommand = origCommand
		jlxExecCommand = origExec
	}()

	item := jlxInstallerItem{
		name:        "LibreOffice",
		description: "Office suite (documents, sheets, slides)",
		runner:      "flatpak",
		command:     []string{"install", "-y", "flathub", "org.libreoffice.LibreOffice"},
		launchArgs:  []string{"flatpak", "run", "org.libreoffice.LibreOffice"},
	}
	jlxInstallItem(item)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(jlx.notice, "LibreOffice is ready.") {
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(jlx.notice, "LibreOffice is ready.") {
		t.Fatalf("LibreOffice install did not finish: %q", jlx.notice)
	}
	installed := false
	for _, cmd := range commands {
		if len(cmd) >= 4 && cmd[0] == "flatpak" && cmd[1] == "install" {
			installed = true
			break
		}
	}
	if !installed {
		t.Fatalf("LibreOffice was not installed with flatpak: %v", commands)
	}

	app := jlxInstalledByName("LibreOffice")
	if app.Path == "" || app.Exec != "flatpak" {
		t.Fatalf("LibreOffice was not added to the desktop: %+v", app)
	}
	found := false
	for _, a := range jlxDesktopApps(nil) {
		if strings.EqualFold(a.Name, "LibreOffice") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("LibreOffice is not in the desktop app list")
	}

	jlxLaunchApp(nil, app)
	if jlx.pendingApp == nil || !strings.EqualFold(jlx.pendingApp.Name, "LibreOffice") {
		t.Fatal("launching LibreOffice did not prepare it to run")
	}
	var launched []string
	jlxExecCommand = func(path string, args ...string) *exec.Cmd {
		launched = append([]string{path}, args...)
		return exec.Command("cmd", "/c", "exit 0")
	}
	jlxRunPendingApp(nil)
	if len(launched) < 3 || launched[0] != "flatpak" || launched[1] != "run" || launched[2] != "org.libreoffice.LibreOffice" {
		t.Fatalf("LibreOffice launched the wrong target: %v", launched)
	}
}
