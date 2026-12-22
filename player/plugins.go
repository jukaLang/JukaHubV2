package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// PluginInfo describes a loaded plugin module.
type PluginInfo struct {
	Name string `json:"name"`
	// SchemaVersion is the manifest schema the plugin was written for. A
	// manifest without it is schema 1; a newer schema is listed as a problem
	// instead of being half-read by an older JukaHub.
	SchemaVersion int    `json:"schemaVersion,omitempty"`
	Version       string `json:"version"`
	Description   string `json:"description"`
	Author        string `json:"author"`
	Entry         string `json:"entry"`
	// Entrypoint is the additive SDK manifest field; older scripts use Entry.
	Entrypoint   string                 `json:"entrypoint,omitempty"`
	SDKVersion   int                    `json:"sdk_version,omitempty"`
	Capabilities []string               `json:"capabilities,omitempty"`
	Enabled      bool                   `json:"enabled"`
	Config       map[string]interface{} `json:"config"`
	// Title is the name the Plugins page shows; the folder name stays the id.
	Title string `json:"title,omitempty"`
	// Icon names a shared glyph (DrawHomeIcon) for the plugin's row.
	Icon string `json:"icon,omitempty"`
	// Actions are the buttons the Plugins page offers. A manifest without any
	// still loads; its actions can be run from a config button as before.
	Actions []plugAction `json:"actions,omitempty"`
	// What switching the plugin on changes (plughooks.go). OnEnable is the
	// action run, and shown, the moment it is switched on; OnStartup runs
	// when JukaHub starts (once a day with StartupDaily); Quick are the action
	// ids the Start menu lists under Plugins (the first action when empty).
	// StartupQuiet keeps the startup run's result off the toasts unless it is
	// an error.
	OnEnable     string   `json:"onEnable,omitempty"`
	OnStartup    string   `json:"onStartup,omitempty"`
	StartupDaily bool     `json:"startupDaily,omitempty"`
	StartupQuiet bool     `json:"startupQuiet,omitempty"`
	Quick        []string `json:"quick,omitempty"`
	// Permissions are what the script asks for beyond its own folder
	// (plugperms.go); Granted is what the owner allowed, filled by the scan.
	Permissions []string `json:"permissions,omitempty"`
	Granted     []string `json:"-"`
}

var (
	pluginDir = "plugins"
	plugins   = make(map[string]*PluginInfo)
)

// plugActionTimeout bounds one action. The runner used to wait forever, and a
// script that hung froze the whole interface with it.
const plugActionTimeout = 15 * time.Second

// LoadPlugins scans the plugins directory: every folder with a readable
// manifest is listed on the Plugins page (plugCatalog), and the ones that are
// switched on are loaded for plugin_action buttons. The map is rebuilt on every
// scan, so a plugin that was switched off, deleted or broken leaves the list
// straight away instead of after a restart. Safe mode skips the scan entirely
// so a broken plugin cannot block startup.
func LoadPlugins(config *Config) {
	if !safeModeAllows(SafeFeaturePlugins) {
		plugins = make(map[string]*PluginInfo)
		plugSetCatalog(nil)
		plugSDKUnloadAll()
		plugxInstall(config, nil, nil)
		return
	}
	if _, err := os.Stat(pluginDir); os.IsNotExist(err) {
		if err := os.MkdirAll(pluginDir, 0755); err != nil {
			plugins = make(map[string]*PluginInfo)
			plugSetCatalog(nil)
			plugSDKUnloadAll()
			plugxInstall(config, nil, nil)
			return
		}
	}
	entries, err := os.ReadDir(pluginDir)
	if err != nil {
		return
	}
	loaded := make(map[string]*PluginInfo)
	catalog := make([]plugEntry, 0, len(entries))
	// The typed extensions (themes, ROM formats, input profiles, packs) of the
	// plugins that are switched on, made live after the scan (plugx.go).
	var extensions []plugxExtensions
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		manifestPath := filepath.Join(pluginDir, entry.Name(), "plugin.json")
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			continue
		}
		var info PluginInfo
		if err := json.Unmarshal(data, &info); err != nil {
			catalog = append(catalog, plugEntry{
				Name:    entry.Name(),
				Title:   plugTitle(entry.Name(), ""),
				Problem: "plugin.json is not valid JSON",
			})
			continue
		}
		if problem := plugSchemaProblem(info.SchemaVersion); problem != "" {
			catalog = append(catalog, plugEntry{
				Name:    entry.Name(),
				Title:   plugTitle(entry.Name(), info.Title),
				Version: info.Version,
				Problem: problem,
			})
			continue
		}
		info.Name = entry.Name()
		ext := plugxParse(entry.Name(), filepath.Join(pluginDir, entry.Name()), data)
		row := plugEntryFor(config, info)
		plugxDecorate(&row, info, ext)
		// What it asks for, what was allowed, and off until it is (plugperms.go).
		plugPermsApply(config, &info, &row)
		catalog = append(catalog, row)
		if !row.Enabled {
			continue
		}
		extensions = append(extensions, ext)
		info.Enabled = true
		copied := info
		loaded[entry.Name()] = &copied
	}
	// Load or unload Go SDK plugins after the permission pass: a revoked or
	// missing permission unloads the old plugin and loads a restricted one.
	plugSDKApplyCatalog(config, catalog, loaded)
	sort.SliceStable(catalog, func(i, j int) bool {
		return strings.ToLower(catalog[i].Title) < strings.ToLower(catalog[j].Title)
	})
	for i := range catalog {
		catalog[i].RunNote = plugRunNote(catalog[i])
	}
	plugxInstall(config, extensions, catalog)
	plugins = loaded
	plugSetCatalog(catalog)
	// The catalog exists now: an unlock that came before this scan (JukaHub OS
	// holds the startup queue a few seconds) may run the startup actions
	// (plughooks.go).
	plugScanned.Store(true)
	// The first scan of a launch runs the startup actions of the plugins that
	// are on (Save guard's backup).
	plugRunStartupHooks(config)
}

// GetPlugins returns all loaded plugins.
func GetPlugins() map[string]*PluginInfo {
	return plugins
}

// plugExecute runs one action of a plugin already looked up. The Plugins page
// calls it from a goroutine with a copy of the manifest, so the run never reads
// the plugin map a rescan may be replacing.
func plugExecute(plugin PluginInfo, action string, vars map[string]interface{}) string {
	pluginName := plugin.Name
	pluginRoot := filepath.Join(pluginDir, pluginName)
	// A stock JukaHub plugin runs its Go version (plugnative.go) where its
	// script cannot run, or when the script is still the shipped one.
	if plugPreferNative(plugin, pluginRoot) {
		return plugRunNative(plugNativeFor(plugin), action, vars, pluginRoot)
	}
	entry := plugManifestEntry(plugin)
	entryPath, err := resolveWithinRoot(pluginRoot, entry)
	if err != nil {
		return fmt.Sprintf("Plugin %q has an unsafe entry path", pluginName)
	}
	info, statErr := os.Stat(entryPath)
	if statErr != nil || !info.Mode().IsRegular() {
		return fmt.Sprintf("Plugin entry %q not found", entry)
	}
	if strings.HasSuffix(entryPath, ".py") || strings.HasSuffix(entryPath, ".sh") {
		// The child runs from the entry's directory, so a relative path from
		// the app directory would otherwise be resolved a second time there.
		entryPath, err = filepath.Abs(entryPath)
		if err != nil {
			return fmt.Sprintf("Plugin %q has an invalid entry path: %v", pluginName, err)
		}
		return runPluginScript(plugin, pluginRoot, entryPath, action, vars)
	}
	return fmt.Sprintf("Plugin %q action %q executed (entry=%s)", pluginName, action, entryPath)
}

// runPluginScript runs one action of a script: in its folder, with a small
// environment, and without the network unless the owner allowed it
// (plugperms.go).
func runPluginScript(plugin PluginInfo, pluginRoot, path, action string, vars map[string]interface{}) string {
	args := []string{path, action}
	for k, v := range vars {
		args = append(args, fmt.Sprintf("--%s=%v", k, v))
	}
	interpreter := plugInterpreter(path)
	ctx, cancel := context.WithTimeout(context.Background(), plugActionTimeout)
	defer cancel()
	newCmd := func(wall bool) (*exec.Cmd, bool) {
		cmd := hiddenCommandContext(ctx, interpreter, args...)
		cmd.Dir = filepath.Dir(path)
		cmd.Env = plugScriptEnv(plugin, pluginRoot)
		// A script that leaves a child holding the output pipe must not keep
		// the action open after its own exit or the timeout.
		cmd.WaitDelay = 2 * time.Second
		walled := false
		if wall {
			walled = plugSandbox(cmd, plugin.Granted)
		}
		return cmd, walled
	}
	cmd, walled := newCmd(true)
	out, err := cmd.CombinedOutput()
	if walled && err != nil && plugSandboxRefused(err) {
		// The kernel has no network namespaces for it: run as before, and
		// the Plugins page says the network is not blocked here.
		plugNetBlockFailed.Store(true)
		logWarn("plugins", "%s: the network could not be blocked here (%v); its script runs with it", plugin.Name, err)
		cmd, _ = newCmd(false)
		out, err = cmd.CombinedOutput()
	}
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Sprintf("Plugin error: the action took longer than %d seconds and was stopped\n%s",
			int(plugActionTimeout/time.Second), string(out))
	}
	if err != nil {
		return fmt.Sprintf("Plugin error: %v\n%s", err, string(out))
	}
	return string(out)
}

// plugInterpreter is the program a plugin entry runs with: sh for .sh, python3
// for .py.
func plugInterpreter(entry string) string {
	if strings.HasSuffix(entry, ".py") {
		return "python3"
	}
	return "sh"
}
