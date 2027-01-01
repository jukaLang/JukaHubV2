package main

// jukalinux_pkg_runtime.go — the deeper machinery behind the Package Manager.
//
// Wine programs use JukaHub's own Windows runtime (wine_runtime.go,
// wine_prefix.go): on an ARM64 handheld that is Box64 + Wine 10.0 with a
// shared prefix that survives an exFAT/FAT card, and on an x86-64 Linux PC it
// is the same runtime without Box64. The launcher script records the runtime's
// environment so a program installed here starts the same way from Start, the
// shelf, All apps or the Package Manager.
//
// This file also keeps a bounded install log, checks free space before large
// downloads, detects newer versions of installed programs, removes the .jlx
// registration when a program is uninstalled, and installs local .deb,
// .flatpak, .exe and .msi files.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// jlxPkgDataDir is the data folder seam; tests point it at a temp directory.
var jlxPkgDataDir = jlxDefaultPaths

// ── Persistent log ────────────────────────────────────────────────────────

const jlxPkgLogMax = 64 << 10

func jlxPkgLogPath() string {
	return filepath.Join(jlxPkgDataDir().Dir, "packages.log")
}

// jlxPkgAppendLog adds one timestamped line to the persistent package log.
// A failure that happened minutes ago is still readable in the Text Editor.
func jlxPkgAppendLog(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	path := jlxPkgLogPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	entry := time.Now().Format("2006-01-02 15:04") + "  " + line + "\n"
	data, err := os.ReadFile(path)
	if err == nil && len(data)+len(entry) > jlxPkgLogMax {
		// Keep the tail: the newest lines are the ones worth reading.
		data = data[len(data)+len(entry)-jlxPkgLogMax:]
		if i := strings.IndexByte(string(data), '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(entry)
	_ = f.Close()
}

// ── Free space ────────────────────────────────────────────────────────────

// jlxPkgEstimateBytes parses a catalog size such as "~350 MB" into bytes.
func jlxPkgEstimateBytes(size string) int64 {
	s := strings.ToUpper(strings.TrimSpace(size))
	s = strings.TrimPrefix(s, "~")
	s = strings.TrimPrefix(s, "ABOUT ")
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return 0
	}
	var n float64
	if _, err := fmt.Sscanf(fields[0], "%f", &n); err != nil || n <= 0 {
		return 0
	}
	unit := strings.TrimSuffix(fields[1], "B")
	switch unit {
	case "K", "KB", "KIB":
		return int64(n * 1024)
	case "M", "MB", "MIB":
		return int64(n * 1024 * 1024)
	case "G", "GB", "GIB":
		return int64(n * 1024 * 1024 * 1024)
	}
	return 0
}

// jlxPkgCheckFree refuses a large install when the card cannot hold both the
// download and its unpacked files, with room left for the system to work.
func jlxPkgCheckFree(item jlxPkgItem) error {
	est := jlxPkgEstimateBytes(item.Size)
	if est <= 0 {
		return nil
	}
	free := jlxPkgFreeBytes(jlxPkgDataDir().Dir)
	if free <= 0 {
		return nil // unknown on this platform: let the backend decide
	}
	need := est*2 + 64<<20
	if free < need {
		return fmt.Errorf("not enough free space for %s (needs about %s, has %s)",
			item.Name, formatSize(need), formatSize(free))
	}
	return nil
}

// ── Wine runtime ──────────────────────────────────────────────────────────

// jlxPkgHasWineRuntime reports whether JukaHub's Windows runtime or a system
// Wine can start .exe files here.
func jlxPkgHasWineRuntime() bool {
	_, err := resolveWineRT(exec.LookPath)
	return err == nil
}

// jlxPkgWineSession prepares the shared Windows prefix and returns the
// runtime's command, environment and release function.
func jlxPkgWineSession(ctx context.Context, progress func(string)) (wineRT, map[string]string, func(), error) {
	rt, err := resolveWineRT(exec.LookPath)
	if err != nil {
		return wineRT{}, nil, nil, fmt.Errorf("Windows apps are not ready: %w", err)
	}
	env := map[string]string{}
	session, err := openWineSession(ctx, rt, env, progress)
	if err != nil {
		return wineRT{}, nil, nil, err
	}
	applyWineCompatibilityEnv(env)
	return rt, env, session.close, nil
}

// jlxPkgDXVKLabel names the DXVK the Package Manager's Wine programs run
// with ("DXVK 1.10.3"), or "" when none is installed or this device's Vulkan
// cannot run it. The DXVK Windows Apps installs is shared with JukaLinux.
func jlxPkgDXVKLabel() string {
	dir, err := resolveDXVK()
	if err != nil || dir == "" {
		return ""
	}
	if ok, _ := dxvkUsableHere(dir); !ok {
		return ""
	}
	if version := dxvkVersionAt(dir); version != "" {
		return "DXVK " + version
	}
	return "DXVK"
}

// jlxPkgWineExeIn resolves an installed Windows program inside prefix.
func jlxPkgWineExeIn(prefix string, item jlxPkgItem) (string, string, bool) {
	if item.Wine == nil || prefix == "" {
		return "", "", false
	}
	drive := filepath.Join(prefix, "drive_c")
	for _, winPath := range item.Wine.ExePaths {
		rel := make([]string, 0, 8)
		for _, p := range strings.Split(winPath, `\`) {
			if p == "" || strings.HasSuffix(p, ":") {
				continue
			}
			rel = append(rel, p)
		}
		if len(rel) == 0 {
			continue
		}
		path := filepath.Join(append([]string{drive}, rel...)...)
		if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
			return path, winPath, true
		}
	}
	return "", "", false
}

// jlxPkgWineLaunchScript writes a launcher carrying the runtime's exact
// environment, so a registered .jlx app starts Notepad++ with Box64, the
// right prefix and the right Windows compatibility settings.
func jlxPkgWineLaunchScript(item jlxPkgItem, rt wineRT, env map[string]string, winPath string) error {
	script := jlxPkgWineScriptPath(item.ID)
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !wineEnvKeyOK(k) {
			continue
		}
		b.WriteString("export " + k + "=" + wineShellQuote(env[k]) + "\n")
	}
	words := append([]string{rt.Command}, rt.args(winPath)...)
	b.WriteString("exec")
	for _, w := range words {
		b.WriteString(" " + wineShellQuote(w))
	}
	b.WriteString(" \"$@\"\n")
	return os.WriteFile(script, []byte(b.String()), 0o755)
}

func wineEnvKeyOK(k string) bool {
	if k == "" {
		return false
	}
	for i, r := range k {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '_' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// jlxPkgLaunchWrapper returns a launcher script for desktop programs that need
// a writable HOME or toolkit environment on a handheld (LibreOffice writes its
// profile and locks it when HOME is read-only).
func jlxPkgLaunchWrapper(item jlxPkgItem) string {
	if item.ID != "libreoffice" || len(item.Launch) == 0 {
		return ""
	}
	home := jlxPkgDataDir().Home
	if home == "" {
		return ""
	}
	_ = os.MkdirAll(home, 0o755)
	script := filepath.Join(jlxPkgDataDir().Dir, "jukalinux-bin", "launch-libreoffice.sh")
	words := make([]string, 0, len(item.Launch))
	for _, w := range item.Launch {
		words = append(words, wineShellQuote(w))
	}
	content := "#!/bin/sh\n" +
		"export HOME=" + wineShellQuote(home) + "\n" +
		"export SAL_USE_VCLPLUGIN=gtk3\n" +
		"export LC_ALL=C.UTF-8\n" +
		"exec " + strings.Join(words, " ") + " \"$@\"\n"
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		return ""
	}
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		return ""
	}
	return script
}

// ── Notepad++ release & installed versions ───────────────────────────────

type jlxPkgVersionFile struct {
	Versions map[string]string `json:"versions"`
}

var jlxPkgVersionsMu sync.Mutex

func jlxPkgVersionsPath() string {
	return filepath.Join(jlxPkgDataDir().Dir, "pkg-versions.json")
}

func jlxPkgReadVersions() map[string]string {
	jlxPkgVersionsMu.Lock()
	defer jlxPkgVersionsMu.Unlock()
	out := map[string]string{}
	data, err := os.ReadFile(jlxPkgVersionsPath())
	if err == nil {
		var f jlxPkgVersionFile
		if json.Unmarshal(data, &f) == nil {
			for k, v := range f.Versions {
				out[k] = v
			}
		}
	}
	return out
}

func jlxPkgSaveVersions(f jlxPkgVersionFile) {
	data, err := marshalStoreJSON(f)
	if err != nil {
		return
	}
	path := jlxPkgVersionsPath()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, data, 0o600)
}

func jlxPkgRecordVersion(id, version string) {
	if id == "" || version == "" {
		return
	}
	jlxPkgVersionsMu.Lock()
	defer jlxPkgVersionsMu.Unlock()
	f := jlxPkgVersionFile{Versions: map[string]string{}}
	if data, err := os.ReadFile(jlxPkgVersionsPath()); err == nil {
		_ = json.Unmarshal(data, &f)
	}
	if f.Versions == nil {
		f.Versions = map[string]string{}
	}
	f.Versions[id] = version
	jlxPkgSaveVersions(f)
}

func jlxPkgForgetVersion(id string) {
	jlxPkgVersionsMu.Lock()
	defer jlxPkgVersionsMu.Unlock()
	f := jlxPkgVersionFile{Versions: map[string]string{}}
	if data, err := os.ReadFile(jlxPkgVersionsPath()); err == nil {
		_ = json.Unmarshal(data, &f)
	}
	delete(f.Versions, id)
	jlxPkgSaveVersions(f)
}

var jlxNotepadReleaseCache struct {
	mu      sync.Mutex
	at      time.Time
	version string
	url     string
}

// jlxNotepadRelease asks GitHub for the newest Notepad++ x64 installer, and
// falls back to the tag-based URL resolver when the API is unreachable.
func jlxNotepadRelease() (string, string) {
	c := &jlxNotepadReleaseCache
	c.mu.Lock()
	if c.version != "" && time.Since(c.at) < 6*time.Hour {
		v, u := c.version, c.url
		c.mu.Unlock()
		return v, u
	}
	c.mu.Unlock()

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get("https://api.github.com/repos/notepad-plus-plus/notepad-plus-plus/releases/latest")
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			var rel struct {
				TagName string `json:"tag_name"`
				Assets  []struct {
					Name               string `json:"name"`
					BrowserDownloadURL string `json:"browser_download_url"`
				} `json:"assets"`
			}
			if json.NewDecoder(resp.Body).Decode(&rel) == nil {
				version := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
				url := ""
				for _, a := range rel.Assets {
					if strings.HasSuffix(strings.ToLower(a.Name), "installer.x64.exe") && a.BrowserDownloadURL != "" {
						url = a.BrowserDownloadURL
						break
					}
				}
				if version != "" && url != "" {
					c.mu.Lock()
					c.version, c.url, c.at = version, url, time.Now()
					c.mu.Unlock()
					return version, url
				}
			}
		}
	}
	url := resolveNotepadPlusPlusInstallerURL()
	version := ""
	if i := strings.LastIndex(url, "/v"); i >= 0 {
		version = strings.TrimPrefix(url[i+2:], "")
		if j := strings.IndexByte(version, '/'); j >= 0 {
			version = version[:j]
		}
	}
	c.mu.Lock()
	c.version, c.url, c.at = version, url, time.Now()
	c.mu.Unlock()
	return version, url
}

// ── Update detection ──────────────────────────────────────────────────────

// jlxPkgDetectUpdates refreshes apt and Flatpak update information and marks
// catalog entries that have a newer version available.
func jlxPkgDetectUpdates(status map[string]jlxPkgStatus) {
	// Flatpak's own remote-ls list of updatable apps.
	if jlxPkgFlatpakOK() {
		if cmd := jlxCommand("flatpak", "remote-ls", "--updates", "--columns=application,version"); cmd != nil {
			if out, err := cmd.Output(); err == nil {
				for _, line := range strings.Split(string(out), "\n") {
					fields := strings.Fields(line)
					if len(fields) < 2 {
						continue
					}
					for i := range jlxPkgCatalog {
						it := &jlxPkgCatalog[i]
						if it.FlatpakID == fields[0] && status[it.ID].backend == "flatpak" {
							st := status[it.ID]
							st.state, st.version = jlxPkgOutdated, fields[1]
							status[it.ID] = st
						}
					}
				}
			}
		}
	}
	// apt-get -s upgrade simulates an upgrade without root or changes.
	if jlxPkgAptOK() {
		if cmd := jlxCommand("apt-get", "-s", "upgrade"); cmd != nil {
			cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
			if out, err := cmd.Output(); err == nil {
				latest := map[string]string{}
				for _, line := range strings.Split(string(out), "\n") {
					fields := strings.Fields(line)
					if len(fields) >= 4 && fields[0] == "Inst" {
						v := strings.Trim(fields[3], "[]")
						if i := strings.IndexByte(v, ')'); i >= 0 {
							v = v[:i]
						}
						latest[fields[1]] = v
					}
				}
				for i := range jlxPkgCatalog {
					it := &jlxPkgCatalog[i]
					if status[it.ID].backend != "apt" {
						continue
					}
					for _, pkg := range it.AptPkgs {
						if v, ok := latest[pkg]; ok {
							st := status[it.ID]
							st.state, st.version = jlxPkgOutdated, linuxPkgShortVersion(v)
							status[it.ID] = st
							break
						}
					}
				}
			}
		}
	}
	// Wine Notepad++: compare the version recorded at install with the latest
	// release on GitHub.
	if npp := jlxPkgByID("notepadpp"); npp != nil && status[npp.ID].state == jlxPkgPresent {
		remote, _ := jlxNotepadRelease()
		installed := jlxPkgReadVersions()[npp.ID]
		if remote != "" && installed != "" && linuxPkgVersionCompare(remote, installed) > 0 {
			st := status[npp.ID]
			st.state, st.version = jlxPkgOutdated, remote
			status[npp.ID] = st
		}
	}
}

// ── Uninstall registration ───────────────────────────────────────────────

// jlxPkgUnregisterPkgApp removes the .jlx entry a program got on install, so
// Start and All apps do not keep a shortcut to something that was removed.
func jlxPkgUnregisterPkgApp(id string) {
	p := jlxPkgDataDir()
	if p.Apps == "" {
		return
	}
	removed := false
	for _, app := range jlxInstalledApps(p) {
		if app.Package == id {
			if err := os.Remove(app.Path); err == nil {
				removed = true
			}
		}
	}
	if !removed {
		_ = os.Remove(filepath.Join(p.Apps, jlxSafeFileStem(id)+jlxAppExt))
	}
	paths := jlxReadInstalledPaths(p)
	live := paths[:0]
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			live = append(live, path)
		}
	}
	_ = jlxWriteInstalledPaths(p, live)
	jlxRefreshApps(nil)
}

// ── Local packages ────────────────────────────────────────────────────────

// jlxPkgInstallLocal installs a local .flatpak, .deb, .exe or .msi through
// the Package Manager's single job and log.
func jlxPkgInstallLocal(config *Config, path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".flatpak", ".deb", ".exe", ".msi":
	default:
		jlxNotice("Package Manager installs .flatpak, .deb, .exe and .msi files.", true)
		return
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		jlxNotice("Could not find "+filepath.Base(path)+".", true)
		return
	}
	if !jlxPkgJobState.busy.CompareAndSwap(false, true) {
		jlxNotice("Another package operation is already running.", true)
		return
	}
	name := filepath.Base(path)
	ctx, cancel := context.WithCancel(context.Background())
	jlxPkgJobState.begin(name, "Install", cancel)
	go func() {
		defer cancel()
		var runErr error
		switch ext {
		case ".flatpak":
			if !jlxPkgFlatpakOK() && !jlxEnsureFlatpakSync() {
				runErr = errors.New("flatpak could not be installed")
			} else {
				before := jlxFlatpakInstalledAppIDs()
				runErr = jlxPkgJobState.runCommand(ctx, name, jlxCommand("flatpak", "install", "-y", "--bundle", path))
				if runErr == nil {
					for id := range jlxFlatpakInstalledAppIDs() {
						if !before[id] {
							jlxRegisterInstalledFlatpakApp(id, jlxFlatpakAppName(id))
						}
					}
				}
			}
		case ".deb":
			runErr = jlxPkgJobState.runCommand(ctx, name, jlxPkgAptCommand("install", "-y", path))
		case ".exe", ".msi":
			runErr = jlxPkgInstallLocalExe(ctx, path, ext)
		}
		jlxPkgJobState.end(runErr)
		if runErr != nil {
			jlxNotice("Install failed: "+runErr.Error(), true)
		} else {
			jlxNotify(jlxName(), "Package Manager", name+" is installed.", "store", jlxUrgencySuccess)
		}
	}()
}

func jlxPkgInstallLocalExe(ctx context.Context, path, ext string) error {
	rt, env, closeSession, err := jlxPkgWineSession(ctx, jlxPkgJobState.say)
	if err != nil {
		return err
	}
	defer closeSession()
	args := rt.args(path)
	if ext == ".msi" {
		args = rt.args("msiexec", "/i", path)
	}
	cmd := exec.Command(rt.Command, args...)
	cmd.Env = wineCmdEnv(env, false)
	return jlxPkgJobState.runCommand(ctx, filepath.Base(path), cmd)
}
