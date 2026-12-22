package sdk

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"
)

// ControllerState is a snapshot of the controller a plugin may read.
type ControllerState struct {
	Connected bool
	A         bool
	B         bool
	X         bool
	Y         bool
	Start     bool
	Select    bool
	LeftX     float64
	LeftY     float64
	RightX    float64
	RightY    float64
}

// Controller is the guarded controller capability.
type Controller interface {
	State() (ControllerState, error)
}

// MicrophoneStream is one open microphone capture.
type MicrophoneStream interface {
	Read(dst []byte) (int, error)
	Close() error
	Rate() int
}

// Microphone is the guarded microphone capability.
type Microphone interface {
	Open(ctx context.Context) (MicrophoneStream, error)
}

// Host hooks connect the SDK to the application. Zero fields are safe: a
// missing provider returns ErrUnavailable on a granted call, and denials are
// still recorded inside the guard.
type Host struct {
	LogDenial       func(Denial)
	Notify          func(plugin, title, body string) error
	ControllerState func(plugin string) (ControllerState, error)
	OpenMicrophone  func(ctx context.Context, plugin string) (MicrophoneStream, error)
	HTTPClient      *http.Client
}

// Guard checks permissions before every capability call. A denied call returns
// a clear *PermissionError and is recorded for diagnostics.
type Guard struct {
	plugin string
	perms  *PermissionSet
	host   Host

	mu      sync.Mutex
	denials []Denial

	client *http.Client
}

// NewGuard builds a guard for one plugin. permissions is the granted set, not
// necessarily everything the manifest requested.
func NewGuard(plugin, pluginDir string, permissions []string, host Host) (*Guard, error) {
	perms, err := NewPermissionSet(plugin, pluginDir, permissions)
	if err != nil {
		return nil, err
	}
	g := &Guard{plugin: plugin, perms: perms, host: host}
	base := host.HTTPClient
	var transport http.RoundTripper = http.DefaultTransport
	timeout := 30 * time.Second
	if base != nil {
		if base.Transport != nil {
			transport = base.Transport
		}
		if base.Timeout > 0 {
			timeout = base.Timeout
		}
	}
	g.client = &http.Client{Transport: &guardTransport{guard: g, base: transport}, Timeout: timeout}
	return g, nil
}

// Plugin returns the plugin id.
func (g *Guard) Plugin() string { return g.plugin }

// Permissions returns the permission set.
func (g *Guard) Permissions() *PermissionSet { return g.perms }

// Denials returns a copy of the denials recorded by this guard.
func (g *Guard) Denials() []Denial {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]Denial, len(g.denials))
	copy(out, g.denials)
	return out
}

func (g *Guard) deny(permission, action, detail string) *PermissionError {
	e := &PermissionError{Plugin: g.plugin, Permission: permission, Action: action}
	d := Denial{Plugin: g.plugin, Permission: permission, Action: action, Detail: detail}
	if d.Detail == "" {
		d.Detail = e.Error()
	}
	g.mu.Lock()
	if len(g.denials) < 128 {
		g.denials = append(g.denials, d)
	}
	g.mu.Unlock()
	if g.host.LogDenial != nil {
		g.host.LogDenial(d)
	}
	return e
}

// HTTPClient returns a client that checks the network permission on every
// request. Without the permission, no connection is made and the request
// returns a *PermissionError.
func (g *Guard) HTTPClient() *http.Client { return g.client }

type guardTransport struct {
	guard *Guard
	base  http.RoundTripper
}

func (t *guardTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !t.guard.perms.network {
		action := "make an HTTP request"
		if req != nil && req.Method != "" {
			action = "make an HTTP " + req.Method + " request"
			if req.URL != nil {
				action += " to " + req.URL.String()
			}
		}
		return nil, t.guard.deny(PermNetwork, action, "")
	}
	if req == nil {
		return nil, errors.New("sdk: nil request")
	}
	return t.base.RoundTrip(req)
}

// ReadFile reads a file inside the plugin folder or a granted fs.read path.
func (g *Guard) ReadFile(path string) ([]byte, error) {
	target, perr := g.perms.checkFS(path, "read file", false)
	if perr != nil {
		return nil, g.deny(perr.Permission, perr.Action, "")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// WriteFile writes a file inside the plugin folder or a granted fs.write path.
func (g *Guard) WriteFile(path string, data []byte, perm os.FileMode) error {
	target, perr := g.perms.checkFS(path, "write file", true)
	if perr != nil {
		return g.deny(perr.Permission, perr.Action, "")
	}
	if perm == 0 {
		perm = 0o644
	}
	return os.WriteFile(target, data, perm)
}

// ReadDir lists a directory inside allowed paths.
func (g *Guard) ReadDir(path string) ([]os.DirEntry, error) {
	target, perr := g.perms.checkFS(path, "list directory", false)
	if perr != nil {
		return nil, g.deny(perr.Permission, perr.Action, "")
	}
	return os.ReadDir(target)
}

// Stat reports on a file inside allowed paths.
func (g *Guard) Stat(path string) (os.FileInfo, error) {
	target, perr := g.perms.checkFS(path, "stat file", false)
	if perr != nil {
		return nil, g.deny(perr.Permission, perr.Action, "")
	}
	return os.Stat(target)
}

// Remove deletes a file inside allowed write paths.
func (g *Guard) Remove(path string) error {
	target, perr := g.perms.checkFS(path, "remove file", true)
	if perr != nil {
		return g.deny(perr.Permission, perr.Action, "")
	}
	return os.Remove(target)
}

// Controller returns the guarded controller capability.
func (g *Guard) Controller() (Controller, error) {
	if !g.perms.controller {
		return nil, g.deny(PermController, "use the controller", "")
	}
	return &controllerShim{guard: g}, nil
}

type controllerShim struct{ guard *Guard }

func (c *controllerShim) State() (ControllerState, error) {
	if !c.guard.perms.controller {
		return ControllerState{}, c.guard.deny(PermController, "read controller state", "")
	}
	if c.guard.host.ControllerState == nil {
		return ControllerState{}, fmt.Errorf("controller: %w", ErrUnavailable)
	}
	return c.guard.host.ControllerState(c.guard.plugin)
}

// Microphone returns the guarded microphone capability.
func (g *Guard) Microphone() (Microphone, error) {
	if !g.perms.microphone {
		return nil, g.deny(PermMicrophone, "use the microphone", "")
	}
	return &microphoneShim{guard: g}, nil
}

type microphoneShim struct{ guard *Guard }

func (m *microphoneShim) Open(ctx context.Context) (MicrophoneStream, error) {
	if !m.guard.perms.microphone {
		return nil, m.guard.deny(PermMicrophone, "open the microphone", "")
	}
	if m.guard.host.OpenMicrophone == nil {
		return nil, fmt.Errorf("microphone: %w", ErrUnavailable)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return m.guard.host.OpenMicrophone(ctx, m.guard.plugin)
}

// Notify shows a notification through the host.
func (g *Guard) Notify(title, body string) error {
	if !g.perms.notifications {
		return g.deny(PermNotifications, "show a notification", "")
	}
	if g.host.Notify == nil {
		return fmt.Errorf("notifications: %w", ErrUnavailable)
	}
	return g.host.Notify(g.plugin, title, body)
}

// RunBackground starts work after the call returns. Without background
// permission the work never starts and the call returns a *PermissionError.
func (g *Guard) RunBackground(ctx context.Context, name string, fn func(context.Context)) error {
	if !g.perms.background {
		return g.deny(PermBackground, "run background task "+name, "")
	}
	if fn == nil {
		return errors.New("sdk: nil background function")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		defer func() { _ = recover() }()
		fn(ctx)
	}()
	return nil
}
