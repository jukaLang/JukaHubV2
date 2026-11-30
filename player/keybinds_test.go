package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestKbParseCombo(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{" Ctrl + Shift + S ", "Ctrl+Shift+S"},
		{"shift+ctrl+s", "Ctrl+Shift+s"},
		{"F11", "F11"},
		{"Meta+K", "Meta+K"},
	} {
		got, err := kbParseCombo(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("parse(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "Ctrl", "Ctrl+", "Ctrl+Ctrl+R", "Ctrl+R+T", "Nope+R"} {
		if _, err := kbParseCombo(bad); err == nil {
			t.Errorf("bad combo %q was accepted", bad)
		}
	}
	combo, err := kbParseComboValue("Alt+Shift+X")
	if err != nil || !reflect.DeepEqual(combo.Modifiers, []string{"Alt", "Shift"}) || combo.Key != "X" {
		t.Fatalf("structured combo = %+v, %v", combo, err)
	}
}

func TestKbValidateProfile(t *testing.T) {
	profile := kbProfile{Name: "Test", Bindings: []kbBinding{
		{Combo: "Ctrl+K", Action: "search"},
		{Combo: "F5", Action: "screenshot", Scene: "Games"},
	}}
	if err := kbValidateProfile(profile); err != nil {
		t.Fatal(err)
	}
	if got := kbActionFor(profile, "Games", "F5"); got != "screenshot" {
		t.Fatalf("scene action = %q", got)
	}
	if got := kbActionFor(profile, "Main", "ctrl+k"); got != "search" {
		t.Fatalf("global action = %q", got)
	}
	if got := kbActionFor(profile, "Main", "F5"); got != "" {
		t.Fatalf("scene binding leaked into another scene: %q", got)
	}
	bad := kbProfile{Name: "Bad", Bindings: []kbBinding{{Combo: "Ctrl+K", Action: "delete_everything"}}}
	if err := kbValidateProfile(bad); err == nil {
		t.Fatal("an unknown action was accepted")
	}
	bad = kbProfile{Name: "Bad", Bindings: []kbBinding{
		{Combo: "Ctrl+K", Action: "search"}, {Combo: "ctrl + k", Action: "back"},
	}}
	if err := kbValidateProfile(bad); err == nil {
		t.Fatal("a duplicate combo was accepted")
	}
	if err := kbValidateProfile(kbProfile{Name: "Bad"}); err == nil {
		t.Fatal("an unnamed profile with no bindings was accepted")
	}
}

func TestKbStoredProfiles(t *testing.T) {
	config := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	profile := kbProfile{Name: "Mine", Bindings: []kbBinding{{Combo: "F9", Action: "recent_screens"}}}
	if err := kbSaveProfile(config, "mine", profile); err != nil {
		t.Fatal(err)
	}
	stored := kbStoredProfiles(config)
	if len(stored) != 1 || stored["mine"].Bindings[0].Action != "recent_screens" {
		t.Fatalf("stored = %+v", stored)
	}
	if err := kbSaveProfile(config, "desktop", profile); err == nil {
		t.Fatal("a built-in profile was overwritten")
	}
	if err := kbSaveProfile(config, "bad", kbProfile{Name: "Bad", Bindings: []kbBinding{{Combo: "x", Action: "nope"}}}); err == nil {
		t.Fatal("an invalid profile was stored")
	}
	names := kbProfileNames()
	if !reflect.DeepEqual(names, []string{"desktop", "laptop"}) {
		t.Fatalf("built-ins = %v", names)
	}
}

func TestKeyProfileCommand(t *testing.T) {
	if handled, code := handleKeyProfileCommand([]string{"--key-profile", "list"}); !handled || code != 0 {
		t.Fatalf("list = %v, %d", handled, code)
	}
	if handled, code := handleKeyProfileCommand([]string{"--key-profile", "desktop"}); !handled || code != 0 {
		t.Fatalf("built-in = %v, %d", handled, code)
	}
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()

	file := filepath.Join(dir, "mine.json")
	data := []byte(`{"name":"Mine","bindings":[{"combo":"F9","action":"recent_screens"}]}`)
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if handled, code := handleKeyProfileCommand([]string{"--key-profile", "save", "mine", file}); !handled || code != 0 {
		t.Fatalf("save = %v, %d", handled, code)
	}
	if handled, code := handleKeyProfileCommand([]string{"--key-profile", file}); !handled || code != 0 {
		t.Fatalf("file = %v, %d", handled, code)
	}
}
