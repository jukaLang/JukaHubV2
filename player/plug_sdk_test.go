package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"jukahub/JukaHub/pkg/sdk"
)

func TestPlugPermsNewModelAndRevoke(t *testing.T) {
	info := PluginInfo{Permissions: []string{
		"network", "fs.read:data", "fs.write:/tmp/out", "controller",
		"microphone", "notifications", "background", "not-a-perm",
	}}
	declared, unknown := plugPermsDeclared(info)
	want := []string{"network", "controller", "microphone", "notifications", "background", "fs.read:data", "fs.write:/tmp/out"}
	if strings.Join(declared, "|") != strings.Join(want, "|") {
		t.Fatalf("declared = %v, want %v", declared, want)
	}
	if len(unknown) != 1 || unknown[0] != "not-a-perm" {
		t.Fatalf("unknown = %v", unknown)
	}
	if title, detail := plugPermLabel("fs.read:/games"); !strings.Contains(title, "/games") || detail == "" {
		t.Fatalf("read label = %q, %q", title, detail)
	}
	if title, _ := plugPermLabel("controller"); title != "Controller" {
		t.Fatalf("controller label = %q", title)
	}

	oldDir := pluginDir
	pluginDir = t.TempDir()
	defer func() { pluginDir = oldDir }()

	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{}
	plugPermsGrant(cfg, "demo", declared)
	if got := plugPermsGranted(cfg, "demo"); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("granted = %v", got)
	}
	plugPermsRevoke(cfg, "demo", "network")
	got := plugPermsGranted(cfg, "demo")
	if plugHasPerm(got, "network") || !plugHasPerm(got, "controller") {
		t.Fatalf("after revoke network = %v", got)
	}
	plugPermsRevokeAll(cfg, "demo")
	if got := plugPermsGranted(cfg, "demo"); len(got) != 0 {
		t.Fatalf("after revoke all = %v", got)
	}
}

func TestPlugMarketConsentBeforeInstall(t *testing.T) {
	root := t.TempDir()
	catalog := filepath.Join(root, "catalog")
	plugins := filepath.Join(root, "plugins")
	source := filepath.Join(catalog, "hello")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"hello","title":"Hello","version":"1.0","entry":"run.sh","permissions":["network","fs.read:data"]}`
	if err := os.WriteFile(filepath.Join(source, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "run.sh"), []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldDir, oldPlug := plugMarketDir, pluginDir
	oldCursor := plugMarketUI.cursor
	plugMarketDir = func() string { return catalog }
	pluginDir = plugins
	plugMarketUI.cursor = 0
	defer func() {
		plugMarketDir, pluginDir = oldDir, oldPlug
		plugMarketUI.cursor = oldCursor
		plugMarketConsentClose()
	}()

	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{}
	plugMarketActivate(cfg)
	if !plugMarketConsent.open {
		t.Fatal("install did not open the permission consent card")
	}
	if _, err := os.Stat(filepath.Join(plugins, "hello")); !os.IsNotExist(err) {
		t.Fatal("plugin was installed before consent")
	}
	lines := strings.Join(plugMarketConsentLines(plugMarketConsent.item, plugMarketConsent.focus), "\n")
	for _, want := range []string{"Hello", "internet and your network", "Read files: data", "Cancel"} {
		if !strings.Contains(lines, want) {
			t.Fatalf("consent card missing %q:\n%s", want, lines)
		}
	}
	plugMarketConsentMove(-1) // from safe Cancel to Install and allow
	plugMarketConsentConfirm(cfg)
	if plugMarketConsent.open {
		t.Fatal("consent card stayed open")
	}
	if _, err := os.Stat(filepath.Join(plugins, "hello", "run.sh")); err != nil {
		t.Fatalf("plugin not installed after consent: %v", err)
	}
	granted := plugPermsGranted(cfg, "hello")
	if len(granted) != 2 || granted[0] != "network" || granted[1] != "fs.read:data" {
		t.Fatalf("stored grants = %v", granted)
	}
}

type playerTestSDKPlugin struct {
	sdk.BasePlugin
	url       string
	loaded    bool
	unloaded  bool
	events    int
	loadCalls int
}

func (p *playerTestSDKPlugin) OnLoad(goCtx context.Context) error {
	p.loadCalls++
	ctx := sdk.FromContext(goCtx)
	if ctx == nil {
		return fmt.Errorf("no sdk context")
	}
	if err := ctx.Events.Subscribe(sdk.EventAppLaunched); err != nil {
		return err
	}
	resp, err := ctx.HTTPClient().Get(p.url)
	if err != nil {
		return err
	}
	resp.Body.Close()
	p.loaded = true
	return nil
}

func (p *playerTestSDKPlugin) OnUnload(context.Context) error {
	p.unloaded = true
	return nil
}

func (p *playerTestSDKPlugin) OnEvent(sdk.Event) { p.events++ }

func TestPlugSDKLoadsWithGrantAndUnloadsOnRevoke(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	root := t.TempDir()
	oldDir := pluginDir
	pluginDir = root
	var current *playerTestSDKPlugin
	RegisterSDKPlugin("sdkdemo", func() sdk.Plugin {
		current = &playerTestSDKPlugin{url: srv.URL}
		return current
	})
	defer func() {
		pluginDir = oldDir
		plugSDKUnloadAll()
		plugSDKMgr.mu.Lock()
		plugSDKMgr.rt = nil
		plugSDKMgr.root = ""
		plugSDKMgr.sigs = nil
		plugSDKMgr.mu.Unlock()
		plugSDKReg.mu.Lock()
		delete(plugSDKReg.factories, "sdkdemo")
		plugSDKReg.mu.Unlock()
	}()
	if err := os.MkdirAll(filepath.Join(root, "sdkdemo"), 0o755); err != nil {
		t.Fatal(err)
	}
	info := &PluginInfo{
		Name: "sdkdemo", Title: "SDK Demo", Version: "1", Entrypoint: "main.go",
		SDKVersion: 1, Enabled: true, Permissions: []string{"network"},
	}
	row := plugEntry{
		Name: "sdkdemo", Title: "SDK Demo", Version: "1", Entrypoint: "main.go",
		SDKVersion: 1, Enabled: true, Permissions: []string{"network"}, Granted: []string{"network"},
	}
	loaded := map[string]*PluginInfo{"sdkdemo": info}
	catalog := []plugEntry{row}
	plugSDKApplyCatalog(nil, catalog, loaded)
	if catalog[0].Problem != "" || catalog[0].Enabled == false {
		t.Fatalf("load failed: %+v", catalog[0])
	}
	first := current
	if first == nil || !first.loaded || first.loadCalls != 1 {
		t.Fatalf("first load = %+v", first)
	}
	plugSDKEmit(sdk.EventAppLaunched, nil)
	if first.events != 1 {
		t.Fatalf("event count = %d", first.events)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("server requests = %d, want 1", got)
	}

	// Revoke network and rescan: the old plugin unloads and stays off because
	// its declared network permission is now missing.
	catalog[0].Granted = nil
	catalog[0].Missing = []string{"network"}
	plugSDKApplyCatalog(nil, catalog, loaded)
	if !first.unloaded {
		t.Fatal("old plugin was not unloaded on revoke")
	}
	if _, ok := loaded["sdkdemo"]; ok {
		t.Fatal("revoked plugin stayed loaded")
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("revoked plugin made a request; server requests = %d", got)
	}

	// A plugin that asks for nothing but still calls the network gets a clear
	// permission error at call time and never reaches the server.
	catalog[0].Permissions = nil
	catalog[0].Missing = nil
	catalog[0].Granted = nil
	loaded["sdkdemo"] = info
	plugSDKApplyCatalog(nil, catalog, loaded)
	if catalog[0].Problem == "" || !strings.Contains(strings.ToLower(catalog[0].Problem), "permission") {
		t.Fatalf("ungranted load problem = %q", catalog[0].Problem)
	}
	if _, ok := loaded["sdkdemo"]; ok {
		t.Fatal("failed ungranted plugin stayed loaded")
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("ungranted plugin made a request; server requests = %d", got)
	}
}
