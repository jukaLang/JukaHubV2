// Hello World SDK plugin for JukaHub.
//
// It uses the public package jukahub/JukaHub/pkg/sdk only. The manifest asks
// for one permission: network. Run it from this folder with:
//
//	go run .
//
// The demo starts a local HTTP server, loads the plugin with consent, sends
// app.launched, and then proves a load without the network permission fails
// with a clear permission error.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	"jukahub/JukaHub/pkg/sdk"
)

type HelloPlugin struct {
	sdk.BasePlugin
	URL       string
	ctx       *sdk.Context
	greet     bool
	greeting  string
	lastEvent string
}

func (p *HelloPlugin) OnLoad(goCtx context.Context) error {
	ctx := sdk.FromContext(goCtx)
	if ctx == nil {
		return errors.New("SDK context missing")
	}
	p.ctx = ctx
	p.greet = true
	p.greeting = "Hello"
	if err := ctx.Store.Set("loaded", time.Now().Format(time.RFC3339)); err != nil {
		return err
	}
	if err := ctx.Events.Subscribe(sdk.EventAppLaunched); err != nil {
		return err
	}
	if err := ctx.UI.RegisterSettingsPage(sdk.SettingsPage{
		ID:    "hello",
		Title: "Hello SDK",
		Widgets: []sdk.Widget{
			sdk.ToggleWidget("greet", "Greet on launch", p.greet, func(on bool) {
				p.greet = on
				_ = ctx.Store.Set("greet", fmt.Sprintf("%v", on))
			}),
			sdk.ListWidget("greeting", "Greeting", []string{"Hello", "Hi", "Welcome"}, p.greeting, func(value string) {
				p.greeting = value
				_ = ctx.Store.Set("greeting", value)
			}),
			sdk.ButtonWidget("save", "Save now", func() {
				_ = ctx.Store.Set("saved", time.Now().Format(time.RFC3339))
			}),
		},
	}); err != nil {
		return err
	}
	// This GET needs "network". Without it the SDK returns a clear
	// *sdk.PermissionError, and no request leaves the process.
	if err := p.ping(ctx); err != nil {
		return err
	}
	return nil
}

func (p *HelloPlugin) OnUnload(goCtx context.Context) error {
	ctx := sdk.FromContext(goCtx)
	if ctx == nil {
		return errors.New("SDK context missing")
	}
	return ctx.Store.Set("unloaded", time.Now().Format(time.RFC3339))
}

func (p *HelloPlugin) OnEvent(event sdk.Event) {
	p.lastEvent = event.Name
	_ = p.ctx.Store.Set("last_event", event.Name)
	if event.Name == sdk.EventAppLaunched && p.greet {
		_ = p.ping(p.ctx)
	}
}

func (p *HelloPlugin) ping(ctx *sdk.Context) error {
	if p.URL == "" {
		return nil
	}
	resp, err := ctx.HTTPClient().Get(p.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	if err != nil {
		return err
	}
	return ctx.Store.Set("last_ping", string(body))
}

func main() {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		fmt.Fprint(w, "hello from the local server")
	}))
	defer server.Close()

	manifest, err := sdk.LoadManifest("plugin.json")
	if err != nil {
		fail(err)
	}
	dir, err := os.MkdirTemp("", "hello-sdk-plugin-*")
	if err != nil {
		fail(err)
	}
	defer os.RemoveAll(dir)

	denied := 0
	host := sdk.Host{
		LogDenial: func(d sdk.Denial) {
			denied++
			fmt.Printf("diagnostic denial: plugin=%s permission=%s action=%s\n", d.Plugin, d.Permission, d.Action)
		},
	}
	rt := sdk.NewRuntime(".", host)
	plugin := &HelloPlugin{URL: server.URL}
	ctx, err := rt.Load(manifest, plugin, sdk.LoadOptions{
		Dir:     dir,
		Granted: append([]string{}, manifest.Permissions...),
	})
	if err != nil {
		fail(err)
	}
	rt.EmitName(sdk.EventAppLaunched, map[string]string{"source": "demo"})
	pages := rt.SettingsPages("hello-sdk")
	if len(pages) != 1 || len(pages[0].Widgets) != 3 {
		fail(fmt.Errorf("settings page missing: %+v", pages))
	}
	pages[0].Widgets[2].OnPress() // the button widget
	if v, ok := ctx.Store.Get("saved"); !ok || v == "" {
		fail(errors.New("storage button did not save"))
	}
	if v, _ := ctx.Store.Get("last_ping"); v != "hello from the local server" {
		fail(fmt.Errorf("network request stored %q", v))
	}
	if err := rt.Unload("hello-sdk"); err != nil {
		fail(err)
	}
	fmt.Printf("loaded plugin: network request ok, settings page ok, event=%s\n", plugin.lastEvent)

	// Now load the same manifest without the network permission.
	rtDenied := sdk.NewRuntime(".", host)
	beforeDenied := requests
	_, err = rtDenied.Load(manifest, &HelloPlugin{URL: server.URL}, sdk.LoadOptions{
		Dir:     dir,
		Granted: []string{},
	})
	if err == nil || !errors.Is(err, sdk.ErrPermissionDenied) {
		fail(fmt.Errorf("expected permission error, got %v", err))
	}
	fmt.Printf("without network permission: %v (new server requests %d)\n", err, requests-beforeDenied)
	if requests != beforeDenied {
		fail(errors.New("denied plugin made a network request"))
	}
	if denied != 1 {
		fail(fmt.Errorf("want 1 logged denial, got %d", denied))
	}
	fmt.Println("Hello SDK plugin ran successfully")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "hello-sdk-plugin:", err)
	os.Exit(1)
}
