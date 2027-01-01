package main

// jukalinux_pkg.go — the JukaLinux Package Manager.
//
// It is one place to find, install, update, remove and launch desktop software
// on Linux: Flatpak from Flathub where available, the system's apt for native
// packages, Wine for Windows-only editors such as Notepad++, and the handheld's
// own SD-card apt (linuxpkg_*.go) for command-line tools. Every entry is
// checked against the backend that actually installed it before it is offered
// for launch or removal, and every operation runs in one background job at a
// time with a live log in the Package Manager window.
//
// GUI programs installed here are opened with jlxOpenForeign, so LibreOffice
// and Notepad++ appear in centered, movable JukaLinux windows on an X11
// display instead of covering the shelf and the rest of the desktop.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxPkgCategory is one filter tab of the Package Manager window.
const (
	jlxPkgCatAll       = "All"
	jlxPkgCatOffice    = "Office"
	jlxPkgCatEditors   = "Editors"
	jlxPkgCatGraphics  = "Graphics"
	jlxPkgCatMedia     = "Media"
	jlxPkgCatInternet  = "Internet"
	jlxPkgCatTools     = "Tools"
	jlxPkgCatInstalled = "Installed"
	jlxPkgCatUpdates   = "Updates"
)

var jlxPkgCategories = []string{
	jlxPkgCatAll, jlxPkgCatOffice, jlxPkgCatEditors, jlxPkgCatGraphics,
	jlxPkgCatMedia, jlxPkgCatInternet, jlxPkgCatTools, jlxPkgCatInstalled, jlxPkgCatUpdates,
}

// jlxPkgWineSpec describes a Windows program installed through Wine.
type jlxPkgWineSpec struct {
	// ResolveURL returns the current installer URL; DownloadURL is a fixed one.
	ResolveURL   func() string
	DownloadURL  string
	DownloadName string
	SilentArgs   []string
	// ExePaths are Windows-style paths inside the Wine prefix, tried in order.
	ExePaths []string
	// Deps are system packages that provide wine when it is missing.
	Deps []string
}

// jlxPkgItem is one installable program in the catalog.
type jlxPkgItem struct {
	ID          string
	Name        string
	Description string
	Category    string
	Icon        string
	Size        string
	FlatpakID   string
	AptPkgs     []string
	LinuxPkgs   []string
	Wine        *jlxPkgWineSpec
	// Launch overrides the command used to start the installed program.
	Launch  []string
	Console bool
}

// jlxPkgCatalog is the curated Linux catalog. LibreOffice and Notepad++ are
// first so the two desktop staples are one press away.
var jlxPkgCatalog = []jlxPkgItem{
	{
		ID: "libreoffice", Name: "LibreOffice", Category: jlxPkgCatOffice, Icon: "edit",
		Description: "Office suite: Writer documents, Calc sheets, Impress slides",
		Size:        "~350 MB", FlatpakID: "org.libreoffice.LibreOffice",
		AptPkgs: []string{"libreoffice-writer", "libreoffice-calc", "libreoffice-impress", "libreoffice-common", "libreoffice-core", "fonts-liberation"},
		Launch:  []string{"libreoffice", "--norestore"},
	},
	{
		ID: "notepadpp", Name: "Notepad++", Category: jlxPkgCatEditors, Icon: "edit",
		Description: "Fast code and text editor (official Windows build in Wine)",
		Size:        "~80 MB",
		Wine: &jlxPkgWineSpec{
			ResolveURL:   resolveNotepadPlusPlusInstallerURL,
			DownloadName: "npp-installer.exe",
			SilentArgs:   []string{"/S"},
			ExePaths: []string{
				`C:\Program Files\Notepad++\notepad++.exe`,
				`C:\Program Files (x86)\Notepad++\notepad++.exe`,
			},
			Deps: []string{"wine64", "wine"},
		},
	},
	{ID: "firefox", Name: "Firefox", Category: jlxPkgCatInternet, Icon: "browser",
		Description: "Web browser", Size: "~90 MB", FlatpakID: "org.mozilla.firefox",
		AptPkgs: []string{"firefox-esr"}, Launch: []string{"firefox-esr"}},
	{ID: "thunderbird", Name: "Thunderbird", Category: jlxPkgCatInternet, Icon: "mail",
		Description: "Mail and calendar client", Size: "~120 MB", FlatpakID: "org.mozilla.Thunderbird",
		AptPkgs: []string{"thunderbird"}, Launch: []string{"thunderbird"}},
	{ID: "chromium", Name: "Chromium", Category: jlxPkgCatInternet, Icon: "browser",
		Description: "Open-source browser", Size: "~150 MB", FlatpakID: "org.chromium.Chromium",
		AptPkgs: []string{"chromium"}, Launch: []string{"chromium"}},
	{ID: "filezilla", Name: "FileZilla", Category: jlxPkgCatInternet, Icon: "files",
		Description: "FTP, SFTP and FTPS client", Size: "~30 MB", FlatpakID: "org.filezillaproject.Filezilla",
		AptPkgs: []string{"filezilla"}, Launch: []string{"filezilla"}},
	{ID: "qbittorrent", Name: "qBittorrent", Category: jlxPkgCatInternet, Icon: "download",
		Description: "Torrent client", Size: "~35 MB", FlatpakID: "org.qbittorrent.qBittorrent",
		AptPkgs: []string{"qbittorrent"}, Launch: []string{"qbittorrent"}},
	{ID: "gimp", Name: "GIMP", Category: jlxPkgCatGraphics, Icon: "photo",
		Description: "Image editor and photo retouching", Size: "~160 MB", FlatpakID: "org.gimp.GIMP",
		AptPkgs: []string{"gimp"}, Launch: []string{"gimp"}},
	{ID: "krita", Name: "Krita", Category: jlxPkgCatGraphics, Icon: "photo",
		Description: "Digital painting and illustration", Size: "~180 MB", FlatpakID: "org.kde.krita",
		AptPkgs: []string{"krita"}, Launch: []string{"krita"}},
	{ID: "inkscape", Name: "Inkscape", Category: jlxPkgCatGraphics, Icon: "photo",
		Description: "Vector graphics editor", Size: "~110 MB", FlatpakID: "org.inkscape.Inkscape",
		AptPkgs: []string{"inkscape"}, Launch: []string{"inkscape"}},
	{ID: "vlc", Name: "VLC", Category: jlxPkgCatMedia, Icon: "video",
		Description: "Media player for almost every format", Size: "~80 MB", FlatpakID: "org.videolan.VLC",
		AptPkgs: []string{"vlc"}, Launch: []string{"vlc"}},
	{ID: "audacity", Name: "Audacity", Category: jlxPkgCatMedia, Icon: "music",
		Description: "Audio recorder and editor", Size: "~70 MB", FlatpakID: "org.audacityteam.Audacity",
		AptPkgs: []string{"audacity"}, Launch: []string{"audacity"}},
	{ID: "blender", Name: "Blender", Category: jlxPkgCatGraphics, Icon: "photo",
		Description: "3D modelling, animation and rendering", Size: "~300 MB", FlatpakID: "org.blender.Blender",
		AptPkgs: []string{"blender"}, Launch: []string{"blender"}},
	{ID: "code", Name: "VS Code (Codium)", Category: jlxPkgCatEditors, Icon: "edit",
		Description: "Code editor with extensions", Size: "~120 MB", FlatpakID: "com.vscodium.codium",
		AptPkgs: []string{"codium"}, Launch: []string{"codium"}},
	{ID: "python3", Name: "Python 3", Category: jlxPkgCatTools, Icon: "terminal",
		Description: "Python interpreter and standard library", Size: "~30 MB",
		AptPkgs: []string{"python3", "python3-pip"}, LinuxPkgs: []string{"python3"}, Console: true,
		Launch: []string{"python3"}},
	{ID: "git", Name: "git", Category: jlxPkgCatTools, Icon: "terminal",
		Description: "Version control", Size: "~15 MB",
		AptPkgs: []string{"git"}, LinuxPkgs: []string{"git"}, Console: true, Launch: []string{"git"}},
	{ID: "curl", Name: "curl", Category: jlxPkgCatTools, Icon: "terminal",
		Description: "Fetch and test web addresses", Size: "~2 MB",
		AptPkgs: []string{"curl"}, LinuxPkgs: []string{"curl"}, Console: true, Launch: []string{"curl"}},
	{ID: "htop", Name: "htop", Category: jlxPkgCatTools, Icon: "cpu",
		Description: "Live processes, CPU and memory", Size: "~1 MB",
		AptPkgs: []string{"htop"}, LinuxPkgs: []string{"htop"}, Console: true, Launch: []string{"htop"}},
	{ID: "nano", Name: "nano", Category: jlxPkgCatEditors, Icon: "edit",
		Description: "Small terminal text editor", Size: "~1 MB",
		AptPkgs: []string{"nano"}, LinuxPkgs: []string{"nano"}, Console: true, Launch: []string{"nano"}},
}

func jlxPkgByID(id string) *jlxPkgItem {
	for i := range jlxPkgCatalog {
		if jlxPkgCatalog[i].ID == id {
			return &jlxPkgCatalog[i]
		}
	}
	return nil
}

// ── Backends ──────────────────────────────────────────────────────────────

// jlxPkgHandheldOK is the handheld apt seam, defaulting to linuxPkgSupported.
var jlxPkgHandheldOK = linuxPkgSupported

var (
	jlxPkgFlatpakOK = func() bool { _, err := jlxLookPath("flatpak"); return err == nil }
	jlxPkgAptOK     = func() bool {
		if _, err := jlxLookPath("apt-get"); err != nil {
			return false
		}
		if os.Geteuid() == 0 {
			return true
		}
		_, err := jlxLookPath("sudo")
		return err == nil
	}
	// Wine programs run through JukaHub's own Windows runtime first (Box64 +
	// Wine on ARM64 handhelds), then a system Wine.
	jlxPkgWineOK = jlxPkgHasWineRuntime
)

// jlxPkgAptPrefix is the sudo prefix apt commands need when not root.
func jlxPkgAptPrefix() []string {
	if os.Geteuid() == 0 {
		return nil
	}
	if _, err := jlxLookPath("sudo"); err == nil {
		return []string{"sudo", "-n"}
	}
	return nil
}

// jlxPkgAptCommand builds an apt-get command with a non-interactive frontend.
func jlxPkgAptCommand(args ...string) *exec.Cmd {
	all := append([]string{}, jlxPkgAptPrefix()...)
	all = append(all, "apt-get")
	all = append(all, args...)
	cmd := jlxCommand(all[0], all[1:]...)
	if cmd != nil {
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	}
	return cmd
}

// jlxPkgBackend picks the backend that should install item on this device.
func jlxPkgBackend(item jlxPkgItem) string {
	if item.Wine != nil && (jlxPkgWineOK() || jlxPkgAptOK() || jlxPkgHandheldOK()) {
		return "wine"
	}
	if item.FlatpakID != "" && jlxPkgFlatpakOK() {
		return "flatpak"
	}
	if len(item.AptPkgs) > 0 && jlxPkgAptOK() {
		return "apt"
	}
	if len(item.LinuxPkgs) > 0 && jlxPkgHandheldOK() {
		return "linuxpkg"
	}
	return ""
}

// jlxPkgSources summarizes which package backends this device has.
func jlxPkgSources() []string {
	var out []string
	if jlxPkgFlatpakOK() {
		out = append(out, "Flatpak")
	}
	if jlxPkgAptOK() {
		out = append(out, "apt")
	}
	if jlxPkgWineOK() {
		out = append(out, "Wine")
	}
	if jlxPkgHandheldOK() {
		out = append(out, "Handheld apt")
	}
	if len(out) == 0 {
		return []string{"No package backend found"}
	}
	return out
}

// ── Status detection ──────────────────────────────────────────────────────

const (
	jlxPkgMissing = iota
	jlxPkgPresent
	jlxPkgOutdated
)

type jlxPkgStatus struct {
	state   int
	backend string
	version string
}

var jlxPkgStatusCache struct {
	mu      sync.Mutex
	status  map[string]jlxPkgStatus
	flatpak map[string]string // app id -> version
	at      time.Time
	loading bool
}

// jlxPkgRefreshStatuses queries the available package backends off the UI
// thread. It does not run while an install is underway.
func jlxPkgRefreshStatuses() { jlxPkgRefresh(false) }

// jlxPkgRefreshStatusesForce checks every backend now, ignoring the short cache.
func jlxPkgRefreshStatusesForce() { jlxPkgRefresh(true) }

func jlxPkgRefresh(force bool) {
	c := &jlxPkgStatusCache
	c.mu.Lock()
	if c.loading || (!force && time.Since(c.at) < 15*time.Second) {
		c.mu.Unlock()
		return
	}
	c.loading = true
	c.mu.Unlock()
	go func() {
		status := map[string]jlxPkgStatus{}
		flatpakVersions := map[string]string{}
		if jlxPkgFlatpakOK() {
			if cmd := jlxCommand("flatpak", "list", "--app", "--columns=application,version"); cmd != nil {
				if out, err := cmd.Output(); err == nil {
					for _, line := range strings.Split(string(out), "\n") {
						fields := strings.Fields(line)
						if len(fields) >= 1 {
							flatpakVersions[fields[0]] = ""
							if len(fields) > 1 {
								flatpakVersions[fields[0]] = fields[1]
							}
						}
					}
				}
			}
		}
		for _, item := range jlxPkgCatalog {
			st := jlxPkgStatus{}
			if item.Wine != nil {
				if _, _, ok := jlxPkgWineExe(item); ok {
					st.state, st.backend, st.version = jlxPkgPresent, "wine", "Installed"
				}
			}
			if st.state == jlxPkgMissing && item.FlatpakID != "" {
				if v, ok := flatpakVersions[item.FlatpakID]; ok {
					st.state, st.backend, st.version = jlxPkgPresent, "flatpak", v
				}
			}
			if st.state == jlxPkgMissing && len(item.AptPkgs) > 0 {
				if v, ok := jlxPkgAptInstalled(item.AptPkgs); ok {
					st.state, st.backend, st.version = jlxPkgPresent, "apt", linuxPkgShortVersion(v)
				}
			}
			if st.state == jlxPkgMissing && len(item.LinuxPkgs) > 0 && jlxPkgHandheldOK() {
				for _, p := range item.LinuxPkgs {
					if v := linuxPkgInstalledVersion(p); v != "" {
						st.state, st.backend, st.version = jlxPkgPresent, "linuxpkg", linuxPkgShortVersion(v)
						break
					}
				}
			}
			status[item.ID] = st
		}
		// Flatpak, apt and Notepad++ update checks. Runs off the UI thread.
		jlxPkgDetectUpdates(status)
		c.mu.Lock()
		c.status, c.flatpak, c.at, c.loading = status, flatpakVersions, time.Now(), false
		c.mu.Unlock()
		if force {
			updates := 0
			for _, st := range status {
				if st.state == jlxPkgOutdated {
					updates++
				}
			}
			if updates > 0 {
				jlxNotify(jlxName(), "Package Manager", pluralizeCount(updates, "update", "updates")+" available", "store", jlxUrgencyWarning)
			} else {
				jlxNotice("Every managed program is up to date.", false)
			}
		}
		frameMarkDirty()
	}()
}

func jlxPkgStatusOf(id string) jlxPkgStatus {
	c := &jlxPkgStatusCache
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status[id]
}

func jlxPkgStatusForget() {
	c := &jlxPkgStatusCache
	c.mu.Lock()
	c.at = time.Time{}
	c.status = nil
	c.mu.Unlock()
}

// jlxPkgAptInstalled checks whether every named apt package is installed and
// returns its version when so.
func jlxPkgAptInstalled(pkgs []string) (string, bool) {
	if len(pkgs) == 0 {
		return "", false
	}
	if _, err := jlxLookPath("dpkg-query"); err != nil {
		return "", false
	}
	version := ""
	for _, p := range pkgs {
		cmd := jlxCommand("dpkg-query", "-W", "-f=${db:Status-Status}\t${Version}", p)
		if cmd == nil {
			return "", false
		}
		out, err := cmd.Output()
		if err != nil || !strings.HasPrefix(string(out), "installed\t") {
			return "", false
		}
		version = strings.TrimSpace(strings.TrimPrefix(string(out), "installed\t"))
	}
	return version, version != ""
}

// jlxPkgSharedPrefix is JukaHub's shared Windows folder, which works on an
// exFAT/FAT card where a custom WINEPREFIX cannot hold Wine's symlinks.
func jlxPkgSharedPrefix() string {
	return chooseWinePrefix(map[string]string{}, false).Dir
}

// jlxPkgWineScriptPath is the launcher carrying the Wine runtime's environment
// for a registered Wine app (a .jlx file cannot carry environment variables).
func jlxPkgWineScriptPath(id string) string {
	return filepath.Join(jlxPkgDataDir().Dir, "jukalinux-bin", "wine-"+id+".sh")
}

// jlxPkgWineExe resolves an installed Windows program inside the shared prefix.
func jlxPkgWineExe(item jlxPkgItem) (string, string, bool) {
	return jlxPkgWineExeIn(jlxPkgSharedPrefix(), item)
}

// ── The single background job ─────────────────────────────────────────────

type jlxPkgJob struct {
	mu      sync.Mutex
	busy    atomic.Bool
	cancel  context.CancelFunc
	cmd     *exec.Cmd
	itemID  string
	action  string
	lines   []string
	err     string
	started time.Time
}

var jlxPkgJobState jlxPkgJob

func (j *jlxPkgJob) begin(itemID, action string, cancel context.CancelFunc) bool {
	if !j.busy.CompareAndSwap(false, true) {
		jlxNotice("Another package operation is already running.", true)
		return false
	}
	j.mu.Lock()
	j.itemID, j.action, j.cancel, j.cmd = itemID, action, cancel, nil
	j.lines = []string{action + " " + itemID + "…"}
	j.err, j.started = "", time.Now()
	j.mu.Unlock()
	jlxPkgAppendLog(action + " " + itemID + ": started")
	frameMarkDirty()
	return true
}

func (j *jlxPkgJob) end(err error) {
	j.mu.Lock()
	j.cmd, j.cancel = nil, nil
	if err != nil {
		j.err = err.Error()
		j.lines = append(j.lines, "Error: "+err.Error())
		jlxPkgAppendLog(j.action + " " + j.itemID + ": " + err.Error())
	} else {
		j.lines = append(j.lines, "Done.")
		jlxPkgAppendLog(j.action + " " + j.itemID + ": done")
	}
	j.mu.Unlock()
	j.busy.Store(false)
	jlxPkgStatusForget()
	jlxPkgRefreshStatuses()
	frameMarkDirty()
}

func (j *jlxPkgJob) say(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	j.mu.Lock()
	j.lines = append(j.lines, line)
	if len(j.lines) > 40 {
		j.lines = j.lines[len(j.lines)-40:]
	}
	j.mu.Unlock()
	jlxPkgAppendLog(line)
	frameMarkDirty()
}

func (j *jlxPkgJob) snapshot() (busy bool, itemID, action, errText string, lines []string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.busy.Load(), j.itemID, j.action, j.err, append([]string{}, j.lines...)
}

// jlxPkgCancel stops the active install or update.
func jlxPkgCancel() {
	j := &jlxPkgJobState
	if !j.busy.Load() {
		return
	}
	j.mu.Lock()
	cancel, cmd := j.cancel, j.cmd
	j.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if cmd != nil {
		_ = termKillTree(cmd)
	}
	j.say("Cancelled.")
}

// jlxPkgRunCommand runs cmd, streaming its output into the job log.
func (j *jlxPkgJob) runCommand(ctx context.Context, name string, cmd *exec.Cmd) error {
	if cmd == nil {
		return errors.New("could not prepare the command")
	}
	j.mu.Lock()
	j.cmd = cmd
	j.mu.Unlock()
	defer func() {
		j.mu.Lock()
		j.cmd = nil
		j.mu.Unlock()
	}()
	out, _ := cmd.StdoutPipe()
	errOut, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	read := func(r io.Reader) {
		defer wg.Done()
		if r == nil {
			return
		}
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 32*1024), 512*1024)
		for sc.Scan() {
			j.say(sc.Text())
		}
	}
	wg.Add(2)
	go read(out)
	go read(errOut)
	done := make(chan error, 1)
	go func() {
		wg.Wait()
		done <- cmd.Wait()
	}()
	select {
	case <-ctx.Done():
		_ = termKillTree(cmd)
		<-done
		return ctx.Err()
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s failed: %w", name, err)
		}
		return nil
	}
}

// ── Install / remove / update ─────────────────────────────────────────────

// jlxPkgStart launches one package operation on a background goroutine.
func jlxPkgStart(item *jlxPkgItem, action string) {
	if item == nil || !jlxPkgJobState.busy.CompareAndSwap(false, true) {
		if item != nil {
			jlxNotice("Another package operation is already running.", true)
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	jlxPkgJobState.begin(item.ID, action, cancel)
	go func() {
		defer cancel()
		var err error
		switch action {
		case "Install":
			err = jlxPkgInstall(ctx, item)
		case "Remove":
			err = jlxPkgRemove(ctx, item)
		case "Update":
			err = jlxPkgUpdate(ctx, item)
		}
		jlxPkgJobState.end(err)
		if err == nil {
			label := item.Name + " is " + strings.ToLower(action) + "ed."
			if action == "Update" {
				label = item.Name + " is up to date."
			}
			jlxNotify(jlxName(), "Package Manager", label, "store", jlxUrgencySuccess)
		} else {
			jlxNotice(item.Name+": "+err.Error(), true)
		}
	}()
}

// jlxPkgStartUpdateAll updates every installed Flatpak and apt package known here.
func jlxPkgStartUpdateAll() {
	if !jlxPkgJobState.busy.CompareAndSwap(false, true) {
		jlxNotice("Another package operation is already running.", true)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	jlxPkgJobState.begin("", "Update all", cancel)
	go func() {
		defer cancel()
		var err error
		if jlxPkgFlatpakOK() {
			if cmd := jlxCommand("flatpak", "update", "-y"); cmd != nil {
				jlxPkgJobState.say("Updating Flatpak apps…")
				if e := jlxPkgJobState.runCommand(ctx, "flatpak update", cmd); e != nil {
					err = e
				}
			}
		}
		if err == nil && jlxPkgAptOK() {
			jlxPkgJobState.say("Updating apt packages…")
			if cmd := jlxPkgAptCommand("update"); cmd != nil {
				err = jlxPkgJobState.runCommand(ctx, "apt update", cmd)
			}
			if err == nil {
				if cmd := jlxPkgAptCommand("upgrade", "-y"); cmd != nil {
					err = jlxPkgJobState.runCommand(ctx, "apt upgrade", cmd)
				}
			}
		}
		if err == nil && jlxPkgHandheldOK() {
			jlxPkgJobState.say("Updating handheld packages…")
			o := &linuxPkgIO{out: jlxPkgJobState.say}
			if e := linuxPkgRun(ctx, []string{"-y", "upgrade"}, o); e != nil {
				err = e
			}
		}
		jlxPkgJobState.end(err)
		if err != nil {
			jlxNotice("Update all failed: "+err.Error(), true)
		} else {
			jlxNotify(jlxName(), "Package Manager", "All packages are up to date.", "store", jlxUrgencySuccess)
		}
	}()
}

// jlxPkgStartRefresh updates the Flatpak and apt indexes without installing.
func jlxPkgStartRefresh() {
	if !jlxPkgJobState.busy.CompareAndSwap(false, true) {
		jlxNotice("Another package operation is already running.", true)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	jlxPkgJobState.begin("", "Refresh", cancel)
	go func() {
		defer cancel()
		var err error
		if jlxPkgFlatpakOK() {
			if cmd := jlxCommand("flatpak", "remote-update", "flathub"); cmd != nil {
				err = jlxPkgJobState.runCommand(ctx, "flatpak remote-update", cmd)
			}
		}
		if err == nil && jlxPkgAptOK() {
			if cmd := jlxPkgAptCommand("update"); cmd != nil {
				err = jlxPkgJobState.runCommand(ctx, "apt update", cmd)
			}
		}
		if err == nil && jlxPkgHandheldOK() {
			o := &linuxPkgIO{out: jlxPkgJobState.say}
			if e := linuxPkgRun(ctx, []string{"update"}, o); e != nil {
				err = e
			}
		}
		jlxPkgJobState.end(err)
		if err != nil {
			jlxNotice("Refresh failed: "+err.Error(), true)
		} else {
			jlxNotice("Package lists are up to date.", false)
		}
	}()
}

func jlxPkgInstall(ctx context.Context, item *jlxPkgItem) error {
	if err := jlxPkgCheckFree(*item); err != nil {
		return err
	}
	backend := jlxPkgBackend(*item)
	if backend == "" {
		return errors.New("no package manager is available for " + item.Name)
	}
	switch backend {
	case "flatpak":
		if !jlxPkgFlatpakOK() {
			jlxPkgJobState.say("Installing flatpak…")
			if !jlxEnsureFlatpakSync() {
				return errors.New("flatpak could not be installed")
			}
		}
		cmd := jlxCommand("flatpak", "install", "-y", "flathub", item.FlatpakID)
		if err := jlxPkgJobState.runCommand(ctx, item.Name, cmd); err != nil {
			return err
		}
	case "apt":
		args := append([]string{"install", "-y"}, item.AptPkgs...)
		if err := jlxPkgJobState.runCommand(ctx, item.Name, jlxPkgAptCommand(args...)); err != nil {
			return err
		}
	case "linuxpkg":
		o := &linuxPkgIO{out: jlxPkgJobState.say}
		if err := linuxPkgEnsure(ctx, item.LinuxPkgs, true, o); err != nil {
			return err
		}
	case "wine":
		if err := jlxPkgInstallWine(ctx, item); err != nil {
			return err
		}
	}
	jlxRegisterPkgApp(*item, backend)
	return nil
}

func jlxPkgInstallWine(ctx context.Context, item *jlxPkgItem) error {
	spec := item.Wine
	if spec == nil {
		return errors.New("no Wine installation details")
	}
	// Prepare JukaHub's Windows runtime first: on an ARM64 handheld that is
	// Box64 + Wine 10.0 and the shared prefix; on x86-64 Linux it is the same
	// runtime without Box64. Only a PC with neither falls back to apt wine.
	if !jlxPkgWineOK() && jlxPkgAptOK() && !jlxPkgHandheldOK() {
		jlxPkgJobState.say("Installing Wine…")
		deps := spec.Deps
		if len(deps) == 0 {
			deps = []string{"wine"}
		}
		if err := jlxPkgJobState.runCommand(ctx, "Wine", jlxPkgAptCommand(append([]string{"install", "-y"}, deps...)...)); err != nil {
			return err
		}
	}
	version, url := "", spec.DownloadURL
	if spec.ResolveURL != nil {
		version, url = jlxNotepadRelease()
	}
	if url == "" {
		return errors.New("could not resolve the installer address")
	}
	dir := filepath.Join(jlxDefaultPaths().Dir, "jukalinux-downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	installer := filepath.Join(dir, spec.DownloadName)
	if err := jlxPkgDownload(ctx, url, installer, item.Name); err != nil {
		return err
	}
	rt, env, closeSession, err := jlxPkgWineSession(ctx, jlxPkgJobState.say)
	if err != nil {
		return err
	}
	defer closeSession()

	args := append(rt.args(installer), spec.SilentArgs...)
	cmd := exec.Command(rt.Command, args...)
	cmd.Env = wineCmdEnv(env, false)
	if err := jlxPkgJobState.runCommand(ctx, item.Name, cmd); err != nil {
		return err
	}
	_, winPath, ok := jlxPkgWineExeIn(env["WINEPREFIX"], *item)
	if !ok {
		return errors.New(item.Name + " did not appear in the Windows folder after the install")
	}
	if err := jlxPkgWineLaunchScript(*item, rt, env, winPath); err != nil {
		return err
	}
	if version != "" {
		jlxPkgRecordVersion(item.ID, version)
	}
	return nil
}

// jlxPkgDownload fetches an installer with progress lines and context cancel.
func jlxPkgDownload(ctx context.Context, url, dest, name string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 15 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download failed: %s", resp.Status)
	}
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	buf := make([]byte, 32*1024)
	var done int64
	last := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				return werr
			}
			done += int64(n)
			if time.Since(last) >= time.Second {
				jlxPkgJobState.say(fmt.Sprintf("Downloading %s: %s", name, formatBytes(uint64(done))))
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return rerr
		}
		if err := ctx.Err(); err != nil {
			out.Close()
			return err
		}
	}
	return out.Close()
}

func jlxPkgRemove(ctx context.Context, item *jlxPkgItem) error {
	st := jlxPkgStatusOf(item.ID)
	var err error
	switch st.backend {
	case "flatpak":
		err = jlxPkgJobState.runCommand(ctx, item.Name, jlxCommand("flatpak", "uninstall", "-y", item.FlatpakID))
	case "apt":
		err = jlxPkgJobState.runCommand(ctx, item.Name, jlxPkgAptCommand(append([]string{"remove", "-y"}, item.AptPkgs...)...))
	case "wine":
		if e := os.Remove(jlxPkgWineScriptPath(item.ID)); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = e
		}
		// Remove the installer but keep the shared Windows prefix: other
		// Windows programs use it, and creating it takes minutes on a card.
		if item.Wine != nil {
			_ = os.Remove(filepath.Join(jlxDefaultPaths().Dir, "jukalinux-downloads", item.Wine.DownloadName))
		}
	case "linuxpkg":
		o := &linuxPkgIO{out: jlxPkgJobState.say}
		err = linuxPkgRemoveNames(item.LinuxPkgs, o)
	default:
		return errors.New(item.Name + " is not installed")
	}
	if err == nil {
		jlxPkgUnregisterPkgApp(item.ID)
		jlxPkgForgetVersion(item.ID)
	}
	return err
}

func jlxPkgUpdate(ctx context.Context, item *jlxPkgItem) error {
	st := jlxPkgStatusOf(item.ID)
	switch st.backend {
	case "flatpak":
		return jlxPkgJobState.runCommand(ctx, item.Name, jlxCommand("flatpak", "update", "-y", item.FlatpakID))
	case "apt", "wine", "linuxpkg":
		return jlxPkgInstall(ctx, item)
	}
	return jlxPkgInstall(ctx, item)
}

// ── Launching in a JukaLinux window ───────────────────────────────────────

// jlxPkgLaunchCommand builds the command that starts item from its installed
// backend, or returns nil when it is not installed.
func jlxPkgLaunchCommand(item jlxPkgItem) (*exec.Cmd, bool) {
	st := jlxPkgStatusOf(item.ID)
	if st.state != jlxPkgPresent && st.state != jlxPkgOutdated {
		return nil, false
	}
	switch st.backend {
	case "flatpak":
		args := append([]string{"run", item.FlatpakID}, item.Launch...)
		return jlxCommand("flatpak", args...), true
	case "apt", "linuxpkg":
		if len(item.Launch) == 0 {
			return nil, false
		}
		if wrapper := jlxPkgLaunchWrapper(item); wrapper != "" {
			return jlxExecCommand(wrapper), true
		}
		return jlxExecCommand(item.Launch[0], item.Launch[1:]...), true
	case "wine":
		script := jlxPkgWineScriptPath(item.ID)
		// The launcher is rewritten at every start so the environment it
		// carries is the one this launch needs: Box64, WINEPREFIX and DXVK
		// when it is installed and this device can run it, so a DXVK
		// installed or removed after the program still applies. An older
		// install may have the .exe but no launcher script yet.
		if _, winPath, ok := jlxPkgWineExe(item); ok {
			if rt, err := resolveWineRT(exec.LookPath); err == nil {
				prefix := jlxPkgSharedPrefix()
				env := map[string]string{"WINEPREFIX": prefix}
				wineApplyDefaultEnv(env, prefix)
				applyWineCompatibilityEnv(env)
				if err := jlxPkgWineLaunchScript(item, rt, env, winPath); err != nil {
					return nil, false
				}
			}
		}
		if _, err := os.Stat(script); err != nil {
			return nil, false
		}
		return jlxExecCommand(script), true
	}
	return nil, false
}

// jlxPkgRunInWindow starts an installed program in a JukaLinux window.
// Console tools go to a Terminal window instead.
func jlxPkgRunInWindow(config *Config, id string) {
	item := jlxPkgByID(id)
	if item == nil {
		return
	}
	cmd, ok := jlxPkgLaunchCommand(*item)
	if !ok || cmd == nil {
		jlxNotice("Install "+item.Name+" first.", true)
		return
	}
	app := jlxApp{Name: item.Name, Description: item.Description, Icon: item.Icon, Package: item.ID}
	if item.Console {
		jlxOpenTerminalFor(config, app)
		return
	}
	// On a handheld without X11 a Windows program needs the display to itself
	// (WestonPack / the system compositor). Park the desktop first, the way
	// the JukaHub window gives the panel back, and leave a way to return.
	if item.Wine != nil && runtime.GOOS == "linux" && !jlxEmbed.supported() {
		jlxClose(config)
		showToast(jlxName()+" is still in Start → Tools → "+jlxName(), sdl.Color{R: 85, G: 214, B: 255, A: 255})
	}
	jlxOpenForeign(config, app, cmd)
}

// jlxRegisterPkgApp records an installed program as a .jlx app so Start and
// All apps can launch it in a JukaLinux window later.
func jlxRegisterPkgApp(item jlxPkgItem, backend string) {
	dir := jlxDefaultPaths().Apps
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	for _, app := range jlxInstalledApps(jlxDefaultPaths()) {
		if app.Package == item.ID || strings.EqualFold(app.Name, item.Name) {
			jlxRefreshApps(nil)
			return
		}
	}
	var execPath string
	var args []string
	switch backend {
	case "flatpak":
		execPath, args = "flatpak", append([]string{"run", item.FlatpakID}, item.Launch...)
	case "wine":
		execPath, args = jlxPkgWineScriptPath(item.ID), nil
	default:
		if len(item.Launch) == 0 {
			return
		}
		execPath, args = item.Launch[0], item.Launch[1:]
	}
	app := jlxApp{
		Name:        item.Name,
		Description: item.Description,
		Icon:        item.Icon,
		Exec:        execPath,
		Args:        args,
		Console:     item.Console,
		Package:     item.ID,
	}
	data, err := marshalStoreJSON(app)
	if err != nil {
		return
	}
	dest := filepath.Join(dir, jlxSafeFileStem(item.ID)+jlxAppExt)
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		return
	}
	paths := jlxReadInstalledPaths(jlxDefaultPaths())
	paths = append(paths, dest)
	if err := jlxWriteInstalledPaths(jlxDefaultPaths(), paths); err != nil {
		_ = os.Remove(dest)
		return
	}
	jlxRefreshApps(nil)
}

// ── Filtering ─────────────────────────────────────────────────────────────

// jlxPkgRows returns the catalog rows for the active category and search text.
func jlxPkgRows(category, query string) []jlxPkgItem {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]jlxPkgItem, 0, len(jlxPkgCatalog))
	for _, item := range jlxPkgCatalog {
		st := jlxPkgStatusOf(item.ID)
		switch category {
		case jlxPkgCatInstalled:
			if st.state == jlxPkgMissing {
				continue
			}
		case jlxPkgCatUpdates:
			if st.state != jlxPkgOutdated {
				continue
			}
		case jlxPkgCatAll, "":
		default:
			if !strings.EqualFold(item.Category, category) {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(item.Name+" "+item.Description+" "+item.Category+" "+item.ID), q) {
			continue
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		// Installed and updatable entries float to the top in All.
		if category == jlxPkgCatAll || category == "" {
			a, b := jlxPkgStatusOf(out[i].ID).state, jlxPkgStatusOf(out[j].ID).state
			if a != b {
				return a > b
			}
		}
		return out[i].Name < out[j].Name
	})
	return out
}
