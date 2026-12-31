package main

// plugsdk.go — the player side of the Go plugin SDK: build-time plugin
// factories, guarded host adapters, settings page rendering with the shared
// sheet primitives, and event delivery for app.launched, game.exited and
// session.profile_changed.

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"jukahub/JukaHub/pkg/sdk"

	"github.com/veandco/go-sdl2/sdl"
)

var plugSDKReg struct {
	mu        sync.RWMutex
	factories map[string]func() sdk.Plugin
}

// RegisterSDKPlugin registers a Go SDK plugin implementation for a plugin
// folder name. Call it from an init in the build that includes the plugin.
func RegisterSDKPlugin(name string, factory func() sdk.Plugin) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || factory == nil {
		return
	}
	plugSDKReg.mu.Lock()
	if plugSDKReg.factories == nil {
		plugSDKReg.factories = map[string]func() sdk.Plugin{}
	}
	plugSDKReg.factories[name] = factory
	plugSDKReg.mu.Unlock()
}

func plugSDKFactory(name string) func() sdk.Plugin {
	plugSDKReg.mu.RLock()
	defer plugSDKReg.mu.RUnlock()
	if plugSDKReg.factories == nil {
		return nil
	}
	return plugSDKReg.factories[strings.ToLower(strings.TrimSpace(name))]
}

var plugSDKMgr struct {
	mu   sync.Mutex
	rt   *sdk.Runtime
	root string
	sigs map[string]string
}

func plugSDKEnsureRuntimeLocked() *sdk.Runtime {
	if plugSDKMgr.rt == nil || plugSDKMgr.root != pluginDir {
		if plugSDKMgr.rt != nil {
			plugSDKMgr.rt.UnloadAll()
		}
		plugSDKMgr.rt = sdk.NewRuntime(pluginDir, plugSDKHost())
		plugSDKMgr.root = pluginDir
		plugSDKMgr.sigs = map[string]string{}
	}
	if plugSDKMgr.sigs == nil {
		plugSDKMgr.sigs = map[string]string{}
	}
	return plugSDKMgr.rt
}

// plugSDKUnloadAll unloads every SDK plugin (safe mode, shutdown, tests).
func plugSDKUnloadAll() {
	plugSDKMgr.mu.Lock()
	defer plugSDKMgr.mu.Unlock()
	if plugSDKMgr.rt != nil {
		plugSDKMgr.rt.UnloadAll()
	}
	plugSDKMgr.sigs = map[string]string{}
}

func plugSDKLoadSignature(row plugEntry) string {
	return strings.Join([]string{
		strings.Join(row.Granted, "\x00"),
		strings.Join(row.Permissions, "\x00"),
		row.Version,
		row.Entrypoint,
		fmt.Sprintf("%d", row.SDKVersion),
	}, "|")
}

// plugSDKApplyCatalog reconciles loaded SDK plugins with the scan. A plugin
// whose permissions were revoked, or that was switched off/removed, is
// unloaded; an enabled one is (re)loaded with exactly its granted set.
func plugSDKApplyCatalog(config *Config, catalog []plugEntry, loaded map[string]*PluginInfo) {
	plugSDKMgr.mu.Lock()
	defer plugSDKMgr.mu.Unlock()
	rt := plugSDKEnsureRuntimeLocked()

	desired := map[string]bool{}
	for i := range catalog {
		row := &catalog[i]
		if row.SDKVersion <= 0 {
			continue
		}
		if len(row.Missing) > 0 {
			delete(loaded, row.Name) // a permission it needs is not granted
		}
		if !row.Enabled || row.Problem != "" || len(row.Missing) > 0 {
			continue
		}
		factory := plugSDKFactory(row.Name)
		if factory == nil {
			continue
		}
		info := loaded[row.Name]
		if info == nil {
			continue
		}
		sig := plugSDKLoadSignature(*row)
		desired[row.Name] = true
		if old, ok := plugSDKMgr.sigs[row.Name]; ok && old == sig && rt.Loaded(row.Name) {
			continue
		}
		if rt.Loaded(row.Name) {
			if err := rt.Unload(row.Name); err != nil {
				logWarn("plugins", "SDK plugin %s unload: %v", row.Name, err)
			}
			delete(plugSDKMgr.sigs, row.Name)
		}
		manifest := sdk.Manifest{
			Name:         info.Name,
			Title:        info.Title,
			Version:      info.Version,
			Author:       info.Author,
			Description:  info.Description,
			Entrypoint:   plugManifestEntry(*info),
			SDKVersion:   info.SDKVersion,
			Capabilities: append([]string(nil), info.Capabilities...),
			Permissions:  append([]string(nil), row.Permissions...),
			Config:       info.Config,
		}
		opts := sdk.LoadOptions{
			Dir:     filepath.Join(pluginDir, row.Name),
			Granted: append([]string{}, row.Granted...), // never nil: revoked means none
		}
		if _, err := rt.Load(manifest, factory(), opts); err != nil {
			msg := firstLine(err.Error())
			logWarn("plugins", "SDK plugin %s failed to load: %v", row.Name, err)
			row.Problem = "SDK plugin failed to load: " + msg
			row.Enabled = false
			delete(loaded, row.Name)
			delete(plugSDKMgr.sigs, row.Name)
			continue
		}
		plugSDKMgr.sigs[row.Name] = sig
	}
	for name := range plugSDKMgr.sigs {
		if desired[name] {
			continue
		}
		if rt.Loaded(name) {
			if err := rt.Unload(name); err != nil {
				logWarn("plugins", "SDK plugin %s unload: %v", name, err)
			}
		}
		delete(plugSDKMgr.sigs, name)
	}
}

func init() {
	gameLaunchRegisterExited(func(g libraryGame, launcher string, ran time.Duration, waitErr error) {
		data := map[string]string{"title": g.Label(), "system": g.System, "launcher": launcher}
		if waitErr != nil {
			data["error"] = waitErr.Error()
		}
		plugSDKEmit(sdk.EventGameExited, data)
	})
}

// plugSDKEmitAppLaunched sends app.launched after the first plugin scan.
func plugSDKEmitAppLaunched() {
	plugSDKEmit(sdk.EventAppLaunched, map[string]string{})
}

// plugSDKEmitSessionProfile sends session.profile_changed when the active
// profile changes.
func plugSDKEmitSessionProfile(from, to string) {
	plugSDKEmit(sdk.EventSessionProfileChanged, map[string]string{"from": from, "to": to})
}

// plugSDKEmit delivers one of the small SDK events to subscribed plugins.
func plugSDKEmit(name string, data map[string]string) {
	plugSDKMgr.mu.Lock()
	rt := plugSDKMgr.rt
	plugSDKMgr.mu.Unlock()
	if rt == nil {
		return
	}
	rt.EmitName(name, data)
}

// plugSDKPageRef is one registered settings page with its plugin id.
type plugSDKPageRef struct {
	Plugin string
	Page   sdk.SettingsPage
}

// plugSDKPages returns every loaded plugin's registered settings pages.
func plugSDKPages() []plugSDKPageRef {
	plugSDKMgr.mu.Lock()
	defer plugSDKMgr.mu.Unlock()
	if plugSDKMgr.rt == nil {
		return nil
	}
	names := make([]string, 0, len(plugSDKMgr.sigs))
	for name := range plugSDKMgr.sigs {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []plugSDKPageRef
	for _, name := range names {
		for _, p := range plugSDKMgr.rt.SettingsPages(name) {
			out = append(out, plugSDKPageRef{Plugin: name, Page: p})
		}
	}
	return out
}

func plugSDKPageCopy(p sdk.SettingsPage) sdk.SettingsPage {
	out := p
	out.Widgets = make([]sdk.Widget, len(p.Widgets))
	for i, w := range p.Widgets {
		w.Options = append([]string(nil), w.Options...)
		out.Widgets[i] = w
	}
	return out
}

func plugSDKPageFromRuntime(plugin, pageID string) (sdk.SettingsPage, bool) {
	plugSDKMgr.mu.Lock()
	defer plugSDKMgr.mu.Unlock()
	if plugSDKMgr.rt == nil {
		return sdk.SettingsPage{}, false
	}
	for _, p := range plugSDKMgr.rt.SettingsPages(plugin) {
		if p.ID == pageID {
			return p, true
		}
	}
	return sdk.SettingsPage{}, false
}

func plugSDKUpdatePage(plugin string, page sdk.SettingsPage) {
	plugSDKMgr.mu.Lock()
	defer plugSDKMgr.mu.Unlock()
	if plugSDKMgr.rt != nil {
		_ = plugSDKMgr.rt.UpdateSettingsPage(plugin, page)
	}
}

// plugSDKOpenPage draws one SDK settings page with the shared tbx sheet and
// buttons. Toggle and list widgets cycle in place; button widgets call their
// callback. The runtime keeps the new widget state for the next open.
func plugSDKOpenPage(c *Config, plugin, pageID string) {
	if c == nil {
		return
	}
	page, ok := plugSDKPageFromRuntime(plugin, pageID)
	if !ok {
		return
	}
	var body strings.Builder
	body.WriteString("## " + page.Title + "\n")
	switch {
	case len(page.Widgets) == 0:
	default:
		for _, w := range page.Widgets {
			switch w.Kind {
			case sdk.WidgetToggle:
				state := "Off"
				if w.Value {
					state = "On"
				}
				body.WriteString("• " + w.Label + ": " + state + "\n")
			case sdk.WidgetList:
				body.WriteString("• " + w.Label + ": " + w.Selected + "\n")
			case sdk.WidgetButton:
				body.WriteString("• " + w.Label + "\n")
			}
		}
	}
	buttons := make([]tbxSheetButton, 0, len(page.Widgets)+1)
	for i := range page.Widgets {
		w := page.Widgets[i]
		idx := i
		switch w.Kind {
		case sdk.WidgetToggle:
			label := w.Label + ": Off"
			if w.Value {
				label = w.Label + ": On"
			}
			buttons = append(buttons, tbxSheetButton{label: label, run: func() {
				next := plugSDKPageCopy(page)
				nw := &next.Widgets[idx]
				nw.Value = !nw.Value
				plugSDKUpdatePage(plugin, next)
				if nw.OnToggle != nil {
					nw.OnToggle(nw.Value)
				}
				plugSDKOpenPage(c, plugin, pageID)
			}})
		case sdk.WidgetList:
			buttons = append(buttons, tbxSheetButton{label: w.Label + ": " + w.Selected, run: func() {
				next := plugSDKPageCopy(page)
				nw := &next.Widgets[idx]
				nextIdx := 0
				for j, opt := range nw.Options {
					if opt == nw.Selected {
						nextIdx = (j + 1) % len(nw.Options)
						break
					}
				}
				if len(nw.Options) > 0 {
					nw.Selected = nw.Options[nextIdx]
				}
				plugSDKUpdatePage(plugin, next)
				if nw.OnSelect != nil {
					nw.OnSelect(nw.Selected)
				}
				plugSDKOpenPage(c, plugin, pageID)
			}})
		case sdk.WidgetButton:
			buttons = append(buttons, tbxSheetButton{label: w.Label, run: func() {
				if w.OnPress != nil {
					w.OnPress()
				}
				plugSDKOpenPage(c, plugin, pageID)
			}})
		}
	}
	buttons = append(buttons, tbxSheetButton{label: "Close", primary: true})
	tbxOpenSheet(c, tbxSheetSpec{
		title: page.Title, subtitle: plugin, icon: "plugin",
		body: strings.TrimSpace(body.String()), buttons: buttons,
	})
}

// ── Host adapters ────────────────────────────────────────────────────────

func plugSDKHost() sdk.Host {
	return sdk.Host{
		LogDenial: func(d sdk.Denial) {
			logWarn("plugins", "permission denied: plugin %q %s: %s", d.Plugin, d.Permission, d.Action)
		},
		Notify: func(plugin, title, body string) error {
			msg := strings.TrimSpace(title)
			if b := strings.TrimSpace(body); b != "" {
				if msg != "" {
					msg += ": "
				}
				msg += b
			}
			if msg == "" {
				msg = "Notification from " + plugin
			}
			tbxPost(func() { ShowToast(msg, ToastKindInfo) })
			return nil
		},
		ControllerState: plugSDKControllerState,
		OpenMicrophone:  plugSDKOpenMicrophone,
	}
}

func plugSDKControllerState(plugin string) (sdk.ControllerState, error) {
	if gameController == nil {
		return sdk.ControllerState{}, sdk.ErrUnavailable
	}
	ax := func(a int32) float64 {
		return float64(gameController.Axis(sdl.GameControllerAxis(a))) / 32767.0
	}
	return sdk.ControllerState{
		Connected: true,
		A:         gameController.Button(sdl.CONTROLLER_BUTTON_A) != 0,
		B:         gameController.Button(sdl.CONTROLLER_BUTTON_B) != 0,
		X:         gameController.Button(sdl.CONTROLLER_BUTTON_X) != 0,
		Y:         gameController.Button(sdl.CONTROLLER_BUTTON_Y) != 0,
		Start:     gameController.Button(sdl.CONTROLLER_BUTTON_START) != 0,
		Select:    gameController.Button(sdl.CONTROLLER_BUTTON_BACK) != 0,
		LeftX:     ax(sdl.CONTROLLER_AXIS_LEFTX),
		LeftY:     ax(sdl.CONTROLLER_AXIS_LEFTY),
		RightX:    ax(sdl.CONTROLLER_AXIS_RIGHTX),
		RightY:    ax(sdl.CONTROLLER_AXIS_RIGHTY),
	}, nil
}

type plugSDKMicrophoneStream struct{ m *micStream }

func (s *plugSDKMicrophoneStream) Read(dst []byte) (int, error) {
	if s == nil || s.m == nil {
		return 0, io.EOF
	}
	n := s.m.Read(dst)
	if n == 0 && !s.m.Open() {
		return 0, io.EOF
	}
	return n, nil
}

func (s *plugSDKMicrophoneStream) Close() error {
	if s != nil && s.m != nil {
		s.m.Close()
	}
	return nil
}

func (s *plugSDKMicrophoneStream) Rate() int {
	if s == nil || s.m == nil {
		return micRate
	}
	return s.m.rateOrMicRate()
}

func plugSDKOpenMicrophone(_ context.Context, plugin string) (sdk.MicrophoneStream, error) {
	m, err := micOpen()
	if err != nil {
		return nil, err
	}
	return &plugSDKMicrophoneStream{m: m}, nil
}
