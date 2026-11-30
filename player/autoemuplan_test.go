package main

import "testing"

func TestAutoEmuPlanFor(t *testing.T) {
	index := []coreIndexEntry{{Core: "tgbdual", File: "tgbdual_libretro.so.zip", Date: "2026-11-29"}}
	good := autoEmuEnv{Handheld: true, Online: true, CoreInstall: true, UserStart: true}
	gpuOK := func(string) bool { return true }
	if got := autoEmuPlanFor("Game Boy", "tgbdual_libretro.so", good, index, map[string]bool{}, gpuOK); got != "tgbdual" {
		t.Fatalf("plan = %q, want tgbdual", got)
	}

	for _, tc := range []struct {
		name string
		env  autoEmuEnv
		core string
		sys  string
		have map[string]bool
		gpu  func(string) bool
		idx  []coreIndexEntry
	}{
		{"online required", autoEmuEnv{Handheld: true, CoreInstall: true, UserStart: true}, "tgbdual_libretro.so", "Game Boy", nil, gpuOK, index},
		{"handheld required", autoEmuEnv{Online: true, CoreInstall: true, UserStart: true}, "tgbdual_libretro.so", "Game Boy", nil, gpuOK, index},
		{"user start required", autoEmuEnv{Handheld: true, Online: true, CoreInstall: true}, "tgbdual_libretro.so", "Game Boy", nil, gpuOK, index},
		{"windows refused", autoEmuEnv{Handheld: true, Windows: true, Online: true, CoreInstall: true, UserStart: true}, "tgbdual_libretro.so", "Game Boy", nil, gpuOK, index},
		{"wrong system", good, "tgbdual_libretro.so", "Nintendo Entertainment System", nil, gpuOK, index},
		{"already installed", good, "tgbdual_libretro.so", "Game Boy", map[string]bool{"tgbdual": true}, gpuOK, index},
		{"not published", good, "tgbdual_libretro.so", "Game Boy", nil, gpuOK, nil},
		{"gpu build refused", good, "tgbdual_libretro.so", "Game Boy", nil, func(string) bool { return false }, index},
	} {
		if got := autoEmuPlanFor(tc.sys, tc.core, tc.env, tc.idx, tc.have, tc.gpu); got != "" {
			t.Errorf("%s: plan = %q, want none", tc.name, got)
		}
	}
}

func TestAutoEmuSettingAndOnce(t *testing.T) {
	if !autoEmuEnabled(nil) || !autoEmuEnabled(&Config{}) {
		t.Fatal("auto-download should be on by default")
	}
	c := &Config{Variables: Variables{Custom: map[string]interface{}{autoEmuSetting: false}}}
	if autoEmuEnabled(c) {
		t.Fatal("an explicit off did not win")
	}
	if !autoEmuTryOnce("/tmp/a game.gb") || autoEmuTryOnce("/tmp/a game.gb") {
		t.Fatal("the same game must not be attempted twice")
	}
	if !autoEmuTryOnce("/tmp/other.gb") {
		t.Fatal("a different game should get its own attempt")
	}
}
