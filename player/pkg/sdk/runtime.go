package sdk

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Plugin is the lifecycle a Go plugin implements. Embed BasePlugin to get
// no-op defaults for the hooks a plugin does not use.
type Plugin interface {
	OnLoad(ctx context.Context) error
	OnUnload(ctx context.Context) error
	OnEvent(event Event)
}

// BasePlugin provides no-op lifecycle methods.
type BasePlugin struct{}

func (BasePlugin) OnLoad(context.Context) error   { return nil }
func (BasePlugin) OnUnload(context.Context) error { return nil }
func (BasePlugin) OnEvent(Event)                  {}

// Context is what a loaded plugin receives through FromContext. All capability
// access goes through the guarded methods; internal player packages are never
// exposed.
type Context struct {
	Manifest Manifest
	Dir      string
	Guard    *Guard
	UI       *UI
	Store    *Store
	Events   *Events
}

type contextKey struct{}

// FromContext returns the SDK context attached to the lifecycle context that
// OnLoad and OnUnload receive. It returns nil outside a plugin load.
func FromContext(ctx context.Context) *Context {
	if ctx == nil {
		return nil
	}
	c, _ := ctx.Value(contextKey{}).(*Context)
	return c
}

func withContext(parent context.Context, c *Context) context.Context {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithValue(parent, contextKey{}, c)
}

// HTTPClient returns the permission-checked HTTP client.
func (c *Context) HTTPClient() *http.Client { return c.Guard.HTTPClient() }

// ReadFile reads a file under the plugin's allowed paths.
func (c *Context) ReadFile(path string) ([]byte, error) { return c.Guard.ReadFile(path) }

// WriteFile writes a file under the plugin's allowed paths.
func (c *Context) WriteFile(path string, data []byte, perm os.FileMode) error {
	return c.Guard.WriteFile(path, data, perm)
}

// ReadDir lists a directory under the plugin's allowed paths.
func (c *Context) ReadDir(path string) ([]os.DirEntry, error) { return c.Guard.ReadDir(path) }

// Remove removes a file under the plugin's allowed paths.
func (c *Context) Remove(path string) error { return c.Guard.Remove(path) }

// Controller returns the guarded controller.
func (c *Context) Controller() (Controller, error) { return c.Guard.Controller() }

// Microphone returns the guarded microphone.
func (c *Context) Microphone() (Microphone, error) { return c.Guard.Microphone() }

// Notify shows a notification.
func (c *Context) Notify(title, body string) error { return c.Guard.Notify(title, body) }

// RunBackground starts a background task.
func (c *Context) RunBackground(ctx context.Context, name string, fn func(context.Context)) error {
	return c.Guard.RunBackground(ctx, name, fn)
}

// LoadOptions configures one plugin load.
type LoadOptions struct {
	// Dir is the plugin's own folder. Empty means <runtime root>/<plugin name>.
	Dir string
	// Granted is the set the owner consented to. A nil slice uses the
	// manifest's requested set (standalone harness convenience); pass an
	// explicit empty slice to deny everything.
	Granted []string
}

type loadedPlugin struct {
	manifest Manifest
	plugin   Plugin
	ctx      *Context
}

// Runtime loads plugins, owns their contexts, and delivers subscribed events.
type Runtime struct {
	mu     sync.Mutex
	root   string
	host   Host
	loaded map[string]*loadedPlugin
}

// NewRuntime creates a plugin runtime. pluginsRoot is the folder that holds
// plugin folders (used when LoadOptions.Dir is empty).
func NewRuntime(pluginsRoot string, host Host) *Runtime {
	return &Runtime{root: pluginsRoot, host: host, loaded: map[string]*loadedPlugin{}}
}

// Load loads one plugin: checks the manifest, builds the permission guard,
// store, UI and event subscriptions, then calls OnLoad. A failed OnLoad
// unloads the partial plugin and returns the error.
func (r *Runtime) Load(manifest Manifest, p Plugin, opts LoadOptions) (*Context, error) {
	if p == nil {
		return nil, errors.New("sdk: nil plugin")
	}
	name := strings.TrimSpace(manifest.Name)
	if name == "" {
		return nil, errors.New("sdk: manifest has no name")
	}
	if manifest.SDKVersion > CurrentSDKVersion {
		return nil, fmt.Errorf("sdk: plugin %s needs sdk_version %d, this host has %d", name, manifest.SDKVersion, CurrentSDKVersion)
	}
	if manifest.SDKVersion < 0 {
		return nil, fmt.Errorf("sdk: plugin %s has invalid sdk_version %d", name, manifest.SDKVersion)
	}
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		if strings.TrimSpace(r.root) == "" {
			return nil, fmt.Errorf("sdk: plugin %s has no folder", name)
		}
		dir = filepath.Join(r.root, name)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if manifest.SDKVersion == 0 {
		manifest.SDKVersion = CurrentSDKVersion
	}
	granted := opts.Granted
	if granted == nil {
		granted = manifest.Permissions
	}
	guard, err := NewGuard(name, absDir, granted, r.host)
	if err != nil {
		return nil, err
	}
	store, err := NewStore(name, absDir)
	if err != nil {
		return nil, err
	}
	ctx := &Context{
		Manifest: manifest,
		Dir:      absDir,
		Guard:    guard,
		UI:       &UI{},
		Store:    store,
		Events:   &Events{},
	}
	loadCtx := withContext(context.Background(), ctx)
	if err := p.OnLoad(loadCtx); err != nil {
		_ = p.OnUnload(loadCtx)
		return nil, fmt.Errorf("sdk: plugin %s OnLoad: %w", name, err)
	}
	r.mu.Lock()
	old := r.loaded[name]
	r.loaded[name] = &loadedPlugin{manifest: manifest, plugin: p, ctx: ctx}
	r.mu.Unlock()
	if old != nil && old.ctx != ctx {
		_ = old.plugin.OnUnload(withContext(context.Background(), old.ctx))
	}
	return ctx, nil
}

// Unload calls OnUnload for one plugin and forgets it.
func (r *Runtime) Unload(name string) error {
	r.mu.Lock()
	lp := r.loaded[name]
	delete(r.loaded, name)
	r.mu.Unlock()
	if lp == nil {
		return nil
	}
	return lp.plugin.OnUnload(withContext(context.Background(), lp.ctx))
}

// UnloadAll unloads every plugin.
func (r *Runtime) UnloadAll() {
	r.mu.Lock()
	names := make([]string, 0, len(r.loaded))
	for name := range r.loaded {
		names = append(names, name)
	}
	r.mu.Unlock()
	for _, name := range names {
		_ = r.Unload(name)
	}
}

// Loaded reports whether a plugin is loaded.
func (r *Runtime) Loaded(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loaded[name] != nil
}

// Context returns a loaded plugin's context.
func (r *Runtime) Context(name string) *Context {
	r.mu.Lock()
	defer r.mu.Unlock()
	if lp := r.loaded[name]; lp != nil {
		return lp.ctx
	}
	return nil
}

// SettingsPages returns copies of one plugin's registered pages.
func (r *Runtime) SettingsPages(name string) []SettingsPage {
	ctx := r.Context(name)
	if ctx == nil {
		return nil
	}
	return ctx.UI.SettingsPages()
}

// UpdateSettingsPage replaces a page a loaded plugin registered, so a host can
// reflect a toggle or list change back into the plugin's page.
func (r *Runtime) UpdateSettingsPage(name string, page SettingsPage) error {
	ctx := r.Context(name)
	if ctx == nil {
		return fmt.Errorf("sdk: plugin %s is not loaded", name)
	}
	return ctx.UI.RegisterSettingsPage(page)
}

// Emit delivers an event to every loaded plugin subscribed to it.
func (r *Runtime) Emit(event Event) {
	if event.Time.IsZero() {
		event.Time = time.Now()
	}
	if event.Data != nil {
		copied := make(map[string]string, len(event.Data))
		for k, v := range event.Data {
			copied[k] = v
		}
		event.Data = copied
	}
	r.mu.Lock()
	items := make([]*loadedPlugin, 0, len(r.loaded))
	for _, lp := range r.loaded {
		items = append(items, lp)
	}
	r.mu.Unlock()
	for _, lp := range items {
		if !lp.ctx.Events.IsSubscribed(event.Name) {
			continue
		}
		lp.plugin.OnEvent(event)
	}
}

// EmitName is a convenience wrapper around Emit.
func (r *Runtime) EmitName(name string, data map[string]string) {
	r.Emit(Event{Name: name, Time: time.Now(), Data: data})
}
