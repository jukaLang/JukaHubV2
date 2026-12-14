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
	if !names["OpenOffice"] {
		t.Fatal("OpenOffice is missing from the installer catalog")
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

func TestJukaLinuxInstallerNotepadPlusPlusMissingWine(t *testing.T) {
	tmp := t.TempDir()
	p := jlxPathsFor(tmp)
	jlx = jlxUI{}
	jlx.paths = p
	jlx.paths.Home = p.Home
	jlx.notice = ""

	origLookPath := jlxLookPath
	origResolve := resolveNotepadPlusPlusInstallerURL
	jlxLookPath = func(string) (string, error) { return "", os.ErrNotExist }
	resolveNotepadPlusPlusInstallerURL = func() string { return "http://example.invalid/npp.exe" }
	defer func() {
		jlxLookPath = origLookPath
		resolveNotepadPlusPlusInstallerURL = origResolve
	}()

	item := jlxInstallerItem{
		name:         "Notepad++",
		description:  "Text editor (Windows program run with Wine)",
		runner:       "wine",
		downloadName: "npp-installer.exe",
		resolveURL:   resolveNotepadPlusPlusInstallerURL,
		installArgs:  func(path string) []string { return []string{"wine", path, "/S"} },
		launchArgs:   []string{"wine", `C:\Program Files\Notepad++\notepad++.exe`},
	}
	jlxInstallItem(item)
	if jlx.notice != "wine is not installed on this system." {
		t.Fatalf("missing Wine was not reported: %q", jlx.notice)
	}
}

// jlxTestFakeFlatpak puts a fake "flatpak" executable on PATH. The fake prints
// progress to stdout and stderr and succeeds or fails according to mode.
func jlxTestFakeFlatpak(t *testing.T, mode string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "flatpak"), []byte(`#!/bin/sh
echo "flatpak stdout progress"
echo "flatpak stderr progress" >&2
if [ "$FAKE_FLATPAK_MODE" = "fail" ]; then
	echo "flatpak error: bundle rejected" >&2
	exit 1
fi
exit 0
`), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "flatpak.cmd"), []byte(`@echo off
echo flatpak stdout progress
echo flatpak stderr progress 1>&2
if "%FAKE_FLATPAK_MODE%"=="fail" (
	echo flatpak error: bundle rejected 1>&2
	exit /b 1
)
exit /b 0
`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_FLATPAK_MODE", mode)
}

func TestJukaLinuxFlatpakFileInstallWithFakeExecutable(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "example.flatpak")
	if err := os.WriteFile(path, []byte("bundle"), 0o644); err != nil {
		t.Fatal(err)
	}

	jlxTestFakeFlatpak(t, "success")
	origLookPath := jlxLookPath
	origCommand := jlxCommand
	jlxLookPath = exec.LookPath
	var got []string
	jlxCommand = func(name string, args ...string) *exec.Cmd {
		got = append([]string{name}, args...)
		return exec.Command(name, args...)
	}
	defer func() {
		jlxLookPath = origLookPath
		jlxCommand = origCommand
	}()

	jlx.notice = ""
	var notices []string
	origHook := jlxNoticeHook
	jlxNoticeHook = func(text string, bad bool) { notices = append(notices, text) }
	defer func() { jlxNoticeHook = origHook }()

	jlxInstallFlatpakFile(path)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(jlx.notice, "example.flatpak is ready.") {
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(jlx.notice, "example.flatpak is ready.") {
		t.Fatalf("flatpak install did not finish: %q", jlx.notice)
	}
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "flatpak") || !strings.Contains(joined, "install") || !strings.Contains(joined, "--user") || !strings.Contains(joined, "--bundle") || !strings.Contains(joined, path) {
		t.Fatalf("flatpak command was wrong: %v", got)
	}
	foundStdout := false
	foundStderr := false
	for _, notice := range notices {
		if strings.Contains(notice, "flatpak stdout progress") {
			foundStdout = true
		}
		if strings.Contains(notice, "flatpak stderr progress") {
			foundStderr = true
		}
	}
	if !foundStdout || !foundStderr {
		t.Fatalf("streamed flatpak progress was missing: stdout=%v stderr=%v notices=%v", foundStdout, foundStderr, notices)
	}
}

func TestJukaLinuxFlatpakFileInstallFailureWithFakeExecutable(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "broken.flatpak")
	if err := os.WriteFile(path, []byte("bundle"), 0o644); err != nil {
		t.Fatal(err)
	}

	jlxTestFakeFlatpak(t, "fail")
	origLookPath := jlxLookPath
	origCommand := jlxCommand
	jlxLookPath = exec.LookPath
	jlxCommand = func(name string, args ...string) *exec.Cmd {
		return exec.Command(name, args...)
	}
	defer func() {
		jlxLookPath = origLookPath
		jlxCommand = origCommand
	}()

	jlx.notice = ""
	var notices []string
	origHook := jlxNoticeHook
	jlxNoticeHook = func(text string, bad bool) { notices = append(notices, text) }
	defer func() { jlxNoticeHook = origHook }()

	jlxInstallFlatpakFile(path)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(jlx.notice, "Install failed") {
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(jlx.notice, "Install failed") {
		t.Fatalf("flatpak failure was not reported: %q", jlx.notice)
	}
	if !strings.Contains(jlx.notice, "flatpak error: bundle rejected") {
		t.Fatalf("flatpak error output was swallowed: %q notices=%v", jlx.notice, notices)
	}
	if strings.Contains(jlx.notice, "broken.flatpak is ready.") {
		t.Fatalf("failed flatpak install was reported as ready: %q", jlx.notice)
	}
}

// jlxTestFakeFlatpakWithApp is like jlxTestFakeFlatpak, but the fake also
// reports one newly installed application after a successful bundle install.
func jlxTestFakeFlatpakWithApp(t *testing.T, mode, appID, appName string) {
	t.Helper()
	bin := t.TempDir()
	state := filepath.Join(t.TempDir(), "flatpak-state")
	shell := `#!/bin/sh
case "$*" in
  *list*)
    if [ -f "` + state + `" ]; then
      printf '%s\n' "` + appID + `"
    fi
    exit 0
    ;;
  *info*)
    printf 'Name: %s\n' "` + appName + `"
    exit 0
    ;;
esac
echo "flatpak stdout progress"
echo "flatpak stderr progress" >&2
if [ "$FAKE_FLATPAK_MODE" = "fail" ]; then
  echo "flatpak error: bundle rejected" >&2
  exit 1
fi
: > "` + state + `"
exit 0
`
	batch := `@echo off
echo %* | findstr /I /C:"list" >/dev/null
if not errorlevel 1 (
  if exist "` + state + `" echo ` + appID + `
  exit /b 0
)
echo %* | findstr /I /C:"info" >/dev/null
if not errorlevel 1 (
  echo Name: ` + appName + `
  exit /b 0
)
echo flatpak stdout progress
echo flatpak stderr progress 1>&2
if "%FAKE_FLATPAK_MODE%"=="fail" (
  echo flatpak error: bundle rejected 1>&2
  exit /b 1
)
type nul > "` + state + `"
exit /b 0
`
	if err := os.WriteFile(filepath.Join(bin, "flatpak"), []byte(shell), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "flatpak.cmd"), []byte(batch), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_FLATPAK_MODE", mode)
	t.Setenv("FAKE_FLATPAK_STATE", state)
	t.Setenv("FAKE_FLATPAK_APP", appID)
	t.Setenv("FAKE_FLATPAK_NAME", appName)
}

func TestJukaLinuxFlatpakFileRegistersInstalledApp(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "demo.flatpak")
	if err := os.WriteFile(path, []byte("bundle"), 0o644); err != nil {
		t.Fatal(err)
	}

	p := jlxPathsFor(tmp)
	jlx = jlxUI{}
	jlx.paths = p
	jlx.paths.Home = p.Home
	jlx.notice = ""

	jlxTestFakeFlatpakWithApp(t, "success", "org.example.Demo", "Demo App")
	origLookPath := jlxLookPath
	origCommand := jlxCommand
	origExec := jlxExecCommand
	jlxLookPath = exec.LookPath
	defer func() {
		jlxLookPath = origLookPath
		jlxCommand = origCommand
		jlxExecCommand = origExec
	}()

	jlx.notice = ""
	var notices []string
	origHook := jlxNoticeHook
	jlxNoticeHook = func(text string, bad bool) { notices = append(notices, text) }
	defer func() { jlxNoticeHook = origHook }()

	jlxInstallFlatpakFile(path)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(jlx.notice, "demo.flatpak is ready.") {
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(jlx.notice, "demo.flatpak is ready.") {
		t.Fatalf("flatpak install did not finish: %q notices=%v", jlx.notice, notices)
	}

	app := jlxInstalledByName("Demo App")
	if app.Path == "" || app.Exec != "flatpak" || len(app.Args) < 2 || app.Args[1] != "org.example.Demo" {
		t.Fatalf("installed flatpak app was not registered: %+v", app)
	}
	found := false
	for _, a := range jlxDesktopApps(nil) {
		if strings.EqualFold(a.Name, "Demo App") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("registered flatpak app is not in the desktop app list")
	}

	jlxLaunchApp(nil, app)
	if jlx.pendingApp == nil || !strings.EqualFold(jlx.pendingApp.Name, "Demo App") {
		t.Fatal("launching the flatpak app did not prepare it to run")
	}
	var launched []string
	jlxExecCommand = func(path string, args ...string) *exec.Cmd {
		launched = append([]string{path}, args...)
		return exec.Command("cmd", "/c", "exit 0")
	}
	jlxRunPendingApp(nil)
	if len(launched) < 3 || launched[0] != "flatpak" || launched[1] != "run" || launched[2] != "org.example.Demo" {
		t.Fatalf("flatpak app launched the wrong target: %v", launched)
	}
}
