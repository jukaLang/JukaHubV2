package main

// jukalinux_installer.go — an App Installer for the desktop.
//
// It lists common software that can be installed and run on JukaLinux and
// starts the install for the one the user picks. Flatpak apps are installed
// with flatpak when it is available; Windows programs are downloaded and run
// through Wine, which JukaLinux already uses for .exe files.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/veandco/go-sdl2/sdl"
)

type jlxInstallerItem struct {
	name        string
	description string
	// runner is "flatpak" or "wine".
	runner string
	// command is the program and its arguments, without the runner.
	command []string
	// downloadURL is set for software that must be downloaded first.
	downloadURL  string
	downloadName string
	// installArgs builds the install command from the downloaded file path.
	installArgs func(string) []string
	// launchArgs runs the program after a successful install.
	launchArgs []string
	// resolveURL, when set, returns the download URL at install time.
	resolveURL func() string
}

// Test seams for process lookup and process creation.
var (
	jlxLookPath = exec.LookPath
	jlxCommand  = exec.Command
)

var jlxInstallerCatalog = []jlxInstallerItem{
	{name: "LibreOffice", description: "Office suite (documents, sheets, slides)", runner: "flatpak", command: []string{"install", "-y", "flathub", "org.libreoffice.LibreOffice"}, launchArgs: []string{"flatpak", "run", "org.libreoffice.LibreOffice"}},
	{name: "Firefox", description: "Web browser", runner: "flatpak", command: []string{"install", "-y", "flathub", "org.mozilla.firefox"}, launchArgs: []string{"flatpak", "run", "org.mozilla.firefox"}},
	{name: "GIMP", description: "Image editor", runner: "flatpak", command: []string{"install", "-y", "flathub", "org.gimp.GIMP"}, launchArgs: []string{"flatpak", "run", "org.gimp.GIMP"}},
	{name: "VLC", description: "Media player", runner: "flatpak", command: []string{"install", "-y", "flathub", "org.videolan.VLC"}, launchArgs: []string{"flatpak", "run", "org.videolan.VLC"}},
	{
		name:         "Notepad++",
		description:  "Text editor (Windows program run with Wine)",
		runner:       "wine",
		downloadName: "npp-installer.exe",
		resolveURL:   resolveNotepadPlusPlusInstallerURL,
		installArgs:  func(path string) []string { return []string{"wine", path, "/S"} },
		launchArgs:   []string{"wine", `C:\Program Files\Notepad++\notepad++.exe`},
	},
	{
		name:         "OpenOffice",
		description:  "Office suite (Apache OpenOffice, Windows program run with Wine)",
		runner:       "wine",
		downloadURL:  "https://sourceforge.net/projects/openofficeorg.mirror/files/latest/download",
		downloadName: "openoffice-installer.exe",
		installArgs:  func(path string) []string { return []string{"wine", path, "/S"} },
		launchArgs:   []string{"wine", `C:\Program Files (x86)\OpenOffice 4\program\soffice.exe`},
	},
}

var jlxFlatpakAutoAttempted bool

// jlxEnsureFlatpak makes flatpak available when it is missing. It runs once
// per desktop session and tries the device's own package manager first, then
// the host's, so flatpak apps and .flatpak files can be installed and run.
func jlxEnsureFlatpak() {
	if jlxFlatpakAutoAttempted {
		return
	}
	jlxFlatpakAutoAttempted = true
	if _, err := jlxLookPath("flatpak"); err == nil {
		return
	}
	go func() {
		if linuxPkgSupported() && IsOnline() {
			o := &linuxPkgIO{out: func(string) {}}
			if err := linuxPkgEnsure(context.Background(), []string{"flatpak"}, true, o); err == nil {
				tbxPost(func() { jlxNotice("flatpak is installed.", false) })
				return
			}
		}
		// Host package manager, best effort.
		for _, pm := range [][]string{{"apt-get", "install", "-y", "flatpak"}, {"apt", "install", "-y", "flatpak"}} {
			cmd := jlxCommand("sudo", append([]string{"-n"}, pm...)...)
			if cmd == nil {
				continue
			}
			if err := cmd.Run(); err == nil {
				tbxPost(func() { jlxNotice("flatpak is installed.", false) })
				return
			}
		}
		tbxPost(func() { jlxNotice("flatpak could not be installed automatically.", true) })
	}()
}

func jlxOpenInstaller(config *Config) {
	jlxWinOpenSingle(jlxWinInstaller, "installer", "App Installer", "store", 720, 460, 460, 240)
}

func jlxInstallerRunnerAvailable(runner string) bool {
	_, err := jlxLookPath(runner)
	return err == nil
}

// jlxEnsureFlatpakSync tries to make flatpak available right now (not in a
// background goroutine) and reports whether it ended up on PATH. It is used
// by the installer when flatpak is missing, so an install can proceed instead
// of failing with "flatpak is not installed".
func jlxEnsureFlatpakSync() bool {
	if _, err := jlxLookPath("flatpak"); err == nil {
		return true
	}
	if linuxPkgSupported() && IsOnline() {
		o := &linuxPkgIO{out: func(string) {}}
		if err := linuxPkgEnsure(context.Background(), []string{"flatpak"}, true, o); err == nil {
			if _, err := jlxLookPath("flatpak"); err == nil {
				return true
			}
		}
	}
	for _, pm := range [][]string{{"apt-get", "install", "-y", "flatpak"}, {"apt", "install", "-y", "flatpak"}} {
		cmd := jlxCommand("sudo", append([]string{"-n"}, pm...)...)
		if cmd == nil {
			continue
		}
		if err := cmd.Run(); err == nil {
			if _, err := jlxLookPath("flatpak"); err == nil {
				return true
			}
		}
	}
	return false
}

func jlxInstallItem(item jlxInstallerItem) {
	url := item.downloadURL
	if item.resolveURL != nil {
		url = item.resolveURL()
	}
	if item.runner == "flatpak" && !jlxInstallerRunnerAvailable("flatpak") {
		jlxNotice("Installing flatpak…", false)
		if !jlxEnsureFlatpakSync() {
			jlxNotice("flatpak could not be installed on this system.", true)
			return
		}
	}
	if url != "" {
		if !jlxInstallerRunnerAvailable(item.runner) {
			jlxNotice(item.runner+" is not installed on this system.", true)
			return
		}
		item.downloadURL = url
		go jlxDownloadAndInstall(item)
		return
	}
	if !jlxInstallerRunnerAvailable(item.runner) {
		jlxNotice(item.runner+" is not installed on this system.", true)
		return
	}
	args := append([]string{item.runner}, item.command...)
	cmd := jlxCommand(args[0], args[1:]...)
	go func() {
		if err := jlxRunInstallCommand(item.name, cmd); err == nil && len(item.launchArgs) > 0 {
			_ = jlxCommand(item.launchArgs[0], item.launchArgs[1:]...).Start()
			jlxRegisterInstalledApp(item)
			jlxNotice(item.name+" is ready.", false)
		}
	}()
}

func jlxDownloadAndInstall(item jlxInstallerItem) {
	jlxNotice("Downloading "+item.name+"...", false)
	dir := filepath.Join(jlx.paths.Home, "jukalinux-downloads")
	_ = os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, item.downloadName)

	resp, err := http.Get(item.downloadURL)
	if err != nil {
		jlxNotice("Download failed: "+err.Error(), true)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		jlxNotice("Download failed: "+resp.Status, true)
		return
	}
	out, err := os.Create(path)
	if err != nil {
		jlxNotice("Could not save the download: "+err.Error(), true)
		return
	}
	buf := make([]byte, 32*1024)
	var downloaded int64
	lastNotice := time.Now()
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				jlxNotice("Could not save the download: "+werr.Error(), true)
				return
			}
			downloaded += int64(n)
			if time.Since(lastNotice) >= 500*time.Millisecond {
				jlxNotice(fmt.Sprintf("Downloading %s... %s", item.name, formatBytes(uint64(downloaded))), false)
				lastNotice = time.Now()
				frameMarkDirty()
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			out.Close()
			jlxNotice("Download failed: "+err.Error(), true)
			return
		}
	}
	out.Close()

	args := item.installArgs(path)
	cmd := jlxCommand(args[0], args[1:]...)
	if err := jlxRunInstallCommand(item.name, cmd); err != nil {
		return
	}
	if len(item.launchArgs) > 0 {
		_ = jlxCommand(item.launchArgs[0], item.launchArgs[1:]...).Start()
		jlxRegisterInstalledApp(item)
		jlxNotice(item.name+" is ready.", false)
	}
}

func jlxInstallFlatpakFile(path string) {
	if !jlxInstallerRunnerAvailable("flatpak") {
		jlxNotice("Installing flatpak…", false)
		if !jlxEnsureFlatpakSync() {
			jlxNotice("flatpak could not be installed on this system.", true)
			return
		}
	}
	go func() {
		// Remember which flatpak apps were installed before this bundle, so
		// the one the bundle adds can be registered as a desktop app.
		before := jlxFlatpakInstalledAppIDs()
		cmd := jlxCommand("flatpak", "install", "-y", "--user", "--bundle", path)
		if err := jlxRunInstallCommand(filepath.Base(path), cmd); err != nil {
			return
		}
		for id := range jlxFlatpakInstalledAppIDs() {
			if !before[id] {
				jlxRegisterInstalledFlatpakApp(id, jlxFlatpakAppName(id))
			}
		}
		jlxNotice(filepath.Base(path)+" is ready.", false)
	}()
}

// jlxFlatpakInstalledAppIDs asks flatpak which applications are installed. It
// returns an empty set when flatpak cannot answer, so a failed query never
// blocks an otherwise successful install.
func jlxFlatpakInstalledAppIDs() map[string]bool {
	ids := map[string]bool{}
	cmd := jlxCommand("flatpak", "list", "--app", "--columns=application")
	out, err := cmd.Output()
	if err != nil {
		return ids
	}
	for _, line := range strings.Split(string(out), "\n") {
		id := strings.TrimSpace(line)
		if id == "" || strings.EqualFold(id, "application") {
			continue
		}
		ids[id] = true
	}
	return ids
}

// jlxFlatpakAppName asks flatpak for an application's display name. It falls
// back to the last part of the application ID when flatpak does not answer.
func jlxFlatpakAppName(appID string) string {
	cmd := jlxCommand("flatpak", "info", appID)
	out, err := cmd.Output()
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			key, value, ok := strings.Cut(line, ":")
			if ok && strings.EqualFold(strings.TrimSpace(key), "name") {
				if name := strings.TrimSpace(value); name != "" {
					return name
				}
			}
		}
	}
	parts := strings.Split(appID, ".")
	if len(parts) > 0 {
		name := parts[len(parts)-1]
		if name != "" {
			r := []rune(name)
			r[0] = unicode.ToUpper(r[0])
			return string(r)
		}
	}
	return appID
}

// jlxRegisterInstalledFlatpakApp records one application installed from a
// .flatpak file as a .jlx app, so it shows up in All apps and Start.
func jlxRegisterInstalledFlatpakApp(appID, name string) {
	if strings.TrimSpace(appID) == "" {
		return
	}
	if strings.TrimSpace(name) == "" {
		name = appID
	}
	p := jlx.paths
	if p.Apps == "" {
		return
	}
	for _, app := range jlxInstalledApps(p) {
		if app.Exec == "flatpak" && len(app.Args) >= 2 && app.Args[0] == "run" && app.Args[1] == appID {
			jlxRefreshApps(nil)
			return
		}
	}
	item := jlxInstallerItem{
		name:        name,
		description: "Installed from a flatpak file",
		runner:      "flatpak",
		launchArgs:  []string{"flatpak", "run", appID},
	}
	jlxRegisterInstalledApp(item)
}

func jlxRunWine(path string) {
	if !jlxInstallerRunnerAvailable("wine") {
		jlxNotice("Wine is not installed on this system.", true)
		return
	}
	cmd := jlxCommand("wine", path)
	if err := cmd.Start(); err != nil {
		jlxNotice("Could not start with Wine: "+err.Error(), true)
		return
	}
	jlxNotice("Running "+filepath.Base(path)+" with Wine.", false)
}

func jlxRunWineMSI(path string) {
	if !jlxInstallerRunnerAvailable("wine") {
		jlxNotice("Wine is not installed on this system.", true)
		return
	}
	cmd := jlxCommand("wine", "msiexec", "/i", path)
	if err := cmd.Start(); err != nil {
		jlxNotice("Could not start the installer: "+err.Error(), true)
		return
	}
	jlxNotice("Installing "+filepath.Base(path)+" with Wine.", false)
}

// jlxRegisterInstalledApp records a just-installed common program as a .jlx
// app, so it shows up in the desktop's app list and Start menu and can be
// launched like any other installed program.
func jlxRegisterInstalledApp(item jlxInstallerItem) {
	if len(item.launchArgs) == 0 {
		return
	}
	p := jlx.paths
	if p.Apps == "" {
		return
	}
	if err := p.ensure(); err != nil {
		jlxNotice("Could not add the app to the desktop: "+err.Error(), true)
		return
	}
	// Do not register the same program twice.
	for _, app := range jlxInstalledApps(p) {
		if strings.EqualFold(app.Name, item.name) {
			jlxRefreshApps(nil)
			return
		}
	}
	base := jlxSafeFileStem(item.name)
	if base == "" {
		base = "app"
	}
	dest := filepath.Join(p.Apps, base+jlxAppExt)
	for n := 2; ; n++ {
		_, err := os.Stat(dest)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			jlxNotice("Could not add the app to the desktop: "+err.Error(), true)
			return
		}
		dest = filepath.Join(p.Apps, fmt.Sprintf("%s-%d%s", base, n, jlxAppExt))
	}
	app := jlxApp{
		Name:        item.name,
		Description: item.description,
		Icon:        "apps",
		Exec:        item.launchArgs[0],
		Args:        append([]string{}, item.launchArgs[1:]...),
	}
	data, err := json.MarshalIndent(app, "", "  ")
	if err != nil {
		jlxNotice("Could not add the app to the desktop: "+err.Error(), true)
		return
	}
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		jlxNotice("Could not add the app to the desktop: "+err.Error(), true)
		return
	}
	paths := jlxReadInstalledPaths(p)
	paths = append(paths, dest)
	if err := jlxWriteInstalledPaths(p, paths); err != nil {
		_ = os.Remove(dest)
		jlxNotice("Could not add the app to the desktop: "+err.Error(), true)
		return
	}
	jlxRefreshApps(nil)
}

func jlxDrawInstaller(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	header := "Install common software. Flatpak apps need flatpak; Windows programs need Wine."
	jlxText(r, config, "caption", jlxTruncate(config, "caption", header, body.W-2*m.pad), L.muted, body.X+m.pad, body.Y+m.pad)

	top := body.Y + 2*m.pad + m.lineH[jlxRoleCaption]
	list := sdl.Rect{X: body.X + m.pad, Y: top, W: body.W - 2*m.pad, H: body.Y + body.H - m.pad - top}
	rowH := m.row2H + m.gap
	first, last := jlxListWindow(w, len(jlxInstallerCatalog), int(list.H/rowH))

	for i := first; i < last; i++ {
		item := jlxInstallerCatalog[i]
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - m.pad, H: m.row2H}
		jlxPanel(r, rect, m.radius, L.raised, L.border)

		tx := rect.X + 2*m.pad
		btnW := jlxWinButtonW(config, "Install")
		room := rect.X + rect.W - 2*m.pad - btnW - tx
		ty := rect.Y + (rect.H-m.lineH[jlxRoleBody]-m.lineH[jlxRoleCaption])/2
		jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", item.name, room), L.ink, tx, ty)
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", item.description+"  ("+item.runner+")", room), L.muted, tx, ty+m.lineH[jlxRoleBody])

		btn := sdl.Rect{X: rect.X + rect.W - m.pad - btnW, Y: rect.Y + (rect.H-m.btnH)/2, W: btnW, H: m.btnH}
		jlxWinButton(r, config, L, jlxWinID(w, "row:"+strconv.Itoa(i)), btn, "Install", true, func(*Config) {
			jlxInstallItem(item)
		})
	}
	jlxScrollMark(r, L, list, first, last-first, len(jlxInstallerCatalog))

	noteY := body.Y + body.H - m.pad - m.lineH[jlxRoleCaption]
	jlxText(r, config, "caption", jlxTruncate(config, "caption", "Wine runs Windows programs (.exe) that are already on this device.", list.W), L.muted, body.X+m.pad, noteY)
}
