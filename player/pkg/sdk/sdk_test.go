package sdk

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPermissionDefaultsAndNormalize(t *testing.T) {
	dir := t.TempDir()
	set, err := NewPermissionSet("plain", dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if set.Allows(PermNetwork) || set.Allows(PermController) || set.Allows(PermMicrophone) ||
		set.Allows(PermNotifications) || set.Allows(PermBackground) {
		t.Fatal("a manifest without permissions must get none")
	}
	if !set.Allows("fs.read:" + filepath.Join(dir, "inside.txt")) {
		t.Fatal("plugin folder should be readable")
	}
	if set.Allows("fs.read:" + filepath.Join(filepath.Dir(dir), "outside.txt")) {
		t.Fatal("outside the plugin folder must be denied")
	}
	if _, ok := NormalizePermission("fs.read:../secret"); ok {
		t.Fatal("parent traversal was accepted")
	}
	if p, ok := NormalizePermission("fs.write:data/saves"); !ok || p != "fs.write:data/saves" {
		t.Fatalf("normalize = %q, %v", p, ok)
	}
}

func TestGuardHTTPNetworkAllowAndDeny(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	var mu sync.Mutex
	var denials []Denial
	host := Host{LogDenial: func(d Denial) {
		mu.Lock()
		denials = append(denials, d)
		mu.Unlock()
	}}

	allowed, err := NewGuard("net", t.TempDir(), []string{PermNetwork}, host)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := allowed.HTTPClient().Get(srv.URL)
	if err != nil {
		t.Fatalf("allowed request failed: %v", err)
	}
	resp.Body.Close()

	denied, err := NewGuard("plain", t.TempDir(), nil, host)
	if err != nil {
		t.Fatal(err)
	}
	_, err = denied.HTTPClient().Get(srv.URL)
	if err == nil {
		t.Fatal("request without network permission succeeded")
	}
	if !errors.Is(err, ErrPermissionDenied) || !strings.Contains(err.Error(), "network") {
		t.Fatalf("want clear permission error, got %v", err)
	}
	if len(denied.Denials()) != 1 {
		t.Fatalf("denials = %+v", denied.Denials())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(denials) != 1 || denials[0].Permission != PermNetwork {
		t.Fatalf("logged denials = %+v", denials)
	}
}

func TestGuardFSAndCapabilitiesDenyByDefault(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "plugin")
	outside := filepath.Join(root, "outside.txt")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	g, err := NewGuard("plain", dir, nil, Host{})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.WriteFile("inside.txt", []byte("ok"), 0o644); err != nil {
		t.Fatalf("write inside plugin dir failed: %v", err)
	}
	if _, err := g.ReadFile(outside); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("outside read = %v, want permission error", err)
	}
	if _, err := g.Controller(); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("controller = %v, want permission error", err)
	}
	if _, err := g.Microphone(); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("microphone = %v, want permission error", err)
	}
	if err := g.Notify("t", "b"); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("notify = %v, want permission error", err)
	}
	started := false
	if err := g.RunBackground(context.Background(), "x", func(context.Context) { started = true }); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("background = %v, want permission error", err)
	}
	if started {
		t.Fatal("background function ran without permission")
	}

	allowed, err := NewGuard("fs", dir, []string{"fs.read:" + outside}, Host{})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := allowed.ReadFile(outside); err != nil || string(data) != "secret" {
		t.Fatalf("granted read = %q, %v", data, err)
	}
	if err := allowed.WriteFile(outside, []byte("x"), 0o644); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("write outside write grant = %v", err)
	}
}

func TestGuardProvidersWhenGranted(t *testing.T) {
	var notified string
	var bg sync.WaitGroup
	bg.Add(1)
	g, err := NewGuard("cap", t.TempDir(), []string{
		PermController, PermMicrophone, PermNotifications, PermBackground,
	}, Host{
		Notify: func(plugin, title, body string) error { notified = title + ":" + body; return nil },
		ControllerState: func(plugin string) (ControllerState, error) {
			return ControllerState{Connected: true, A: true}, nil
		},
		OpenMicrophone: func(ctx context.Context, plugin string) (MicrophoneStream, error) {
			return nil, errors.New("no device")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := g.Controller()
	if err != nil {
		t.Fatal(err)
	}
	if st, err := c.State(); err != nil || !st.A {
		t.Fatalf("state = %+v, %v", st, err)
	}
	if _, err := g.Microphone(); err != nil {
		t.Fatalf("microphone shim: %v", err)
	}
	if err := g.Notify("Title", "Body"); err != nil || notified != "Title:Body" {
		t.Fatalf("notify = %v, %q", err, notified)
	}
	if err := g.RunBackground(context.Background(), "job", func(context.Context) { bg.Done() }); err != nil {
		t.Fatal(err)
	}
	bg.Wait()
}

func TestStoreNamespacedAndPersistent(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore("one", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("name", "hello"); err != nil {
		t.Fatal(err)
	}
	again, err := NewStore("one", dir)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := again.Get("name"); !ok || v != "hello" {
		t.Fatalf("get = %q, %v", v, ok)
	}
	other, err := NewStore("two", filepath.Join(dir, "two"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := other.Get("name"); ok {
		t.Fatal("store leaked across plugin folders")
	}
	if keys := again.Keys(); len(keys) != 1 || keys[0] != "name" {
		t.Fatalf("keys = %v", keys)
	}
}

func TestRuntimeLifecycleUIAndEvents(t *testing.T) {
	var got []string
	p := &testPlugin{onEvent: func(e Event) { got = append(got, e.Name+":"+e.Value("x")) }}
	rt := NewRuntime(t.TempDir(), Host{})
	ctx, err := rt.Load(Manifest{Name: "demo", Permissions: []string{}}, p, LoadOptions{Dir: t.TempDir(), Granted: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if !p.loaded || ctx.Store == nil || ctx.Guard == nil {
		t.Fatal("lifecycle or context not built")
	}
	if err := ctx.Events.Subscribe(EventAppLaunched); err != nil {
		t.Fatal(err)
	}
	if err := ctx.Events.Subscribe("unknown.event"); err == nil {
		t.Fatal("unknown event accepted")
	}
	if err := ctx.UI.RegisterSettingsPage(SettingsPage{
		ID: "page", Title: "Demo",
		Widgets: []Widget{
			ToggleWidget("t", "Toggle", true, nil),
			ListWidget("l", "List", []string{"a", "b"}, "a", nil),
			ButtonWidget("b", "Button", nil),
		},
	}); err != nil {
		t.Fatal(err)
	}
	rt.EmitName(EventAppLaunched, map[string]string{"x": "1"})
	rt.EmitName(EventGameExited, map[string]string{"x": "2"})
	if len(got) != 1 || got[0] != EventAppLaunched+":1" {
		t.Fatalf("events = %v", got)
	}
	pages := rt.SettingsPages("demo")
	if len(pages) != 1 || len(pages[0].Widgets) != 3 {
		t.Fatalf("pages = %+v", pages)
	}
	// Update a widget back through the runtime.
	page := pages[0]
	page.Widgets[0].Value = false
	if err := rt.UpdateSettingsPage("demo", page); err != nil {
		t.Fatal(err)
	}
	if rt.SettingsPages("demo")[0].Widgets[0].Value {
		t.Fatal("page update did not stick")
	}
	if err := rt.Unload("demo"); err != nil || !p.unloaded {
		t.Fatalf("unload = %v, unloaded=%v", err, p.unloaded)
	}
	if rt.Loaded("demo") {
		t.Fatal("plugin still loaded")
	}
}

func TestRuntimeRejectsNewerSDKAndFailedLoad(t *testing.T) {
	rt := NewRuntime(t.TempDir(), Host{})
	_, err := rt.Load(Manifest{Name: "future", SDKVersion: CurrentSDKVersion + 1}, &testPlugin{}, LoadOptions{Dir: t.TempDir()})
	if err == nil {
		t.Fatal("newer sdk_version accepted")
	}
	bad := &testPlugin{loadErr: errors.New("boom")}
	_, err = rt.Load(Manifest{Name: "bad"}, bad, LoadOptions{Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("failed load = %v", err)
	}
	if rt.Loaded("bad") {
		t.Fatal("failed plugin is still loaded")
	}
}

type testPlugin struct {
	BasePlugin
	loaded   bool
	unloaded bool
	loadErr  error
	onEvent  func(Event)
}

func (p *testPlugin) OnLoad(context.Context) error {
	p.loaded = true
	return p.loadErr
}
func (p *testPlugin) OnUnload(context.Context) error {
	p.unloaded = true
	return nil
}
func (p *testPlugin) OnEvent(e Event) {
	if p.onEvent != nil {
		p.onEvent(e)
	}
}

func TestEventTimeFilled(t *testing.T) {
	rt := NewRuntime(t.TempDir(), Host{})
	var at time.Time
	p := &testPlugin{onEvent: func(e Event) { at = e.Time }}
	if _, err := rt.Load(Manifest{Name: "clock"}, p, LoadOptions{Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := rt.Context("clock").Events.Subscribe(EventSessionProfileChanged); err != nil {
		t.Fatal(err)
	}
	rt.EmitName(EventSessionProfileChanged, nil)
	if at.IsZero() {
		t.Fatal("event time was not filled")
	}
}
