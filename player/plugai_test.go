package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPlugAILocalMakeAndWrite covers the offline template maker: common
// requests build a normal plugin folder, a second plugin with the same name is
// refused, and a plain greeting is not treated as a plugin request.
func TestPlugAILocalMakeAndWrite(t *testing.T) {
	oldDir, oldCfg := pluginDir, appConfig
	pluginDir = t.TempDir()
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	defer func() {
		pluginDir, appConfig = oldDir, oldCfg
	}()

	cases := []struct{ req, wantID string }{
		{"a plugin that shows battery level", "battery-check"},
		{"a clock plugin", "clock-plugin"},
		{"call it Card Watch, a plugin that shows free card space", "card-watch"},
	}
	for _, c := range cases {
		spec, ok := plugAIParseLocal(c.req)
		if !ok {
			t.Fatalf("%q did not parse", c.req)
		}
		if _, err := plugAIApplySpec(appConfig, spec); err != nil {
			t.Fatalf("%q apply: %v", c.req, err)
		}
		dir := filepath.Join(pluginDir, c.wantID)
		for _, name := range []string{"plugin.json", "main.sh", "README.md"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				t.Fatalf("%s %s missing: %v", c.wantID, name, err)
			}
		}
	}
	spec, _ := plugAIParseLocal("a clock plugin")
	if _, err := plugAIApplySpec(appConfig, spec); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second clock apply = %v, want already exists", err)
	}
	if _, ok := plugAIParseLocal("hello there"); ok {
		t.Fatal("a greeting was treated as a plugin request")
	}
	if spec, ok := plugAIParseJSON(`{"reply":"Done","plugin":{"name":"x","title":"X","entry":"main.sh","files":{"main.sh":"#!/bin/sh\necho hi\n"}}}`); !ok || spec.Name != "x" {
		t.Fatalf("JSON answer parse = %+v ok=%v", spec, ok)
	}
}

// TestPlugAILocalCombinedAndNewTemplates covers joining several templates and
// the new uptime, temperature, network, brightness, device, dice and coin
// makers.
func TestPlugAILocalCombinedAndNewTemplates(t *testing.T) {
	cases := []struct {
		req    string
		ids    []string
		branch []string
	}{
		{"a plugin with buttons for battery and memory", []string{"status", "ram"}, []string{"status)", "ram)"}},
		{"a plugin that shows uptime and temperature", []string{"uptime", "temp"}, []string{"uptime)", "temp)"}},
		{"a system monitor plugin", []string{"status", "free", "ram", "uptime", "temp"}, []string{"status)", "free)", "ram)", "uptime)", "temp)"}},
		{"a network and brightness plugin", []string{"net", "bright"}, []string{"net)", "bright)"}},
		{"a plugin that rolls dice and flips a coin", []string{"roll", "flip"}, []string{"roll)", "flip)"}},
	}
	for _, c := range cases {
		spec, ok := plugAIParseLocal(c.req)
		if !ok {
			t.Fatalf("%q did not parse", c.req)
		}
		if len(spec.Actions) != len(c.ids) {
			t.Fatalf("%q actions = %+v, want ids %v", c.req, spec.Actions, c.ids)
		}
		for i, id := range c.ids {
			if spec.Actions[i].ID != id {
				t.Fatalf("%q action %d = %q, want %q", c.req, i, spec.Actions[i].ID, id)
			}
		}
		script := spec.Files["main.sh"]
		for _, branch := range c.branch {
			if !strings.Contains(script, branch) {
				t.Fatalf("%q script missing branch %q:\n%s", c.req, branch, script)
			}
		}
		if !strings.HasPrefix(script, "#!/bin/sh\n") || !strings.Contains(script, "esac") {
			t.Fatalf("%q script is not a sh case script:\n%s", c.req, script)
		}
	}
	if spec, ok := plugAIParseLocal("a network plugin"); !ok || len(spec.Permissions) != 1 || spec.Permissions[0] != "network" {
		t.Fatalf("network plugin permissions = %+v ok=%v", spec.Permissions, ok)
	}
	if _, ok := plugAIParseLocal("a plugin that shows my favorite color"); ok {
		t.Fatal("an unknown request should stay open for the offline model or help text")
	}
	if spec, ok := plugAIParseLocal("make a plugin"); !ok || spec.Name != "hello-plugin" {
		t.Fatalf("generic request = %+v ok=%v, want hello-plugin", spec, ok)
	}
}

// TestPlugAIApplyFixesModelOutput covers the forgiving path for model answers:
// bad names become slugs, a bundled plugin.json is ignored, a missing entry
// picks the script file, and a single script field becomes main.sh.
func TestPlugAIApplyFixesModelOutput(t *testing.T) {
	oldDir, oldCfg := pluginDir, appConfig
	pluginDir = t.TempDir()
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	defer func() {
		pluginDir, appConfig = oldDir, oldCfg
	}()

	spec := plugAISpec{
		Name: "My Tool", Title: "My Tool", Entry: "main.sh",
		Files: map[string]string{
			"plugin.json": `{"wrong":true}`,
			"plugin.sh":   "#!/bin/sh\ncase \"$1\" in run) echo hi ;; esac\n",
		},
	}
	if _, err := plugAIApplySpec(appConfig, spec); err != nil {
		t.Fatalf("apply untidy spec: %v", err)
	}
	dir := filepath.Join(pluginDir, "my-tool")
	manifest, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		t.Fatalf("manifest missing: %v", err)
	}
	if strings.Contains(string(manifest), "wrong") || !strings.Contains(string(manifest), `"entry": "plugin.sh"`) {
		t.Fatalf("manifest was not written cleanly:\n%s", manifest)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugin.sh")); err != nil {
		t.Fatalf("plugin.sh missing: %v", err)
	}

	js := `{"name":"tiny","title":"Tiny","script":"#!/bin/sh\necho hi\n"}`
	parsed, ok := plugAIParseJSON(js)
	if !ok {
		t.Fatalf("script-only JSON did not parse")
	}
	if _, err := plugAIApplySpec(appConfig, parsed); err != nil {
		t.Fatalf("apply script-only spec: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "tiny", "main.sh")); err != nil {
		t.Fatalf("script-only main.sh missing: %v", err)
	}
}

// TestPlugAISpecFromScript covers the fallback when a model writes a plain
// shell script instead of the JSON shape.
func TestPlugAISpecFromScript(t *testing.T) {
	raw := "Here is your plugin:\n```sh\r\n#!/bin/bash\r\ncase \"$1\" in\r\n    start) echo \"Starting\" ;;\r\n    stop|halt) echo \"Stopped\" ;;\r\n    *) echo no >&2; exit 1 ;;\r\nesac\r\n```\n"
	spec, ok := plugAISpecFromScript("make a plugin that tells a joke", raw)
	if !ok {
		t.Fatal("fenced script was not turned into a plugin")
	}
	if spec.Title != "Joke" || spec.Name != "joke" {
		t.Fatalf("title/name = %q/%q, want Joke/joke", spec.Title, spec.Name)
	}
	if len(spec.Actions) != 2 || spec.Actions[0].ID != "start" || spec.Actions[1].ID != "stop" {
		t.Fatalf("actions = %+v, want start and stop", spec.Actions)
	}
	if spec.Actions[0].Label != "Start" || spec.Actions[1].Label != "Stop" {
		t.Fatalf("labels = %+v", spec.Actions)
	}
	if !strings.Contains(spec.Files["main.sh"], "case \"$1\" in") {
		t.Fatalf("script missing case block:\n%s", spec.Files["main.sh"])
	}
	if _, ok := plugAISpecFromScript("make a joke plugin", "Sorry, I cannot do that."); ok {
		t.Fatal("plain prose was taken for a script")
	}
	jsonFence := "```json\n{\"plugin\":{\"files\":{\"main.sh\":\"#!/bin/sh\\ncase \\\"$1\\\" in run) echo hi ;; esac\\n\"}}}\n```"
	if _, ok := plugAISpecFromScript("make a joke plugin", jsonFence); ok {
		t.Fatal("a JSON string shebang was taken for a plain script")
	}
}

// TestPlugAISanitizeScript covers fixing scripts a model wraps in fences, uses
// CRLF with, or gives a bash shebang.
func TestPlugAISanitizeScript(t *testing.T) {
	got := plugAISanitizeScript("main.sh", "\ufeff```sh\r\n#!/bin/bash\r\necho hi\r\n```")
	if got != "#!/bin/sh\necho hi\n" {
		t.Fatalf("sanitized script = %q", got)
	}
	if got := plugAISanitizeScript("helper.sh", "echo helper"); got != "#!/bin/sh\necho helper\n" {
		t.Fatalf("script without shebang = %q", got)
	}
	if got := plugAISanitizeScript("README.md", "a\r\nb"); got != "a\nb" {
		t.Fatalf("README newlines = %q", got)
	}
	if_script := "#!/bin/sh\nif [ \"$1\" = \"status\" ]; then\n    echo ok\nfi\n"
	actions := plugAIScriptActions(if_script)
	if len(actions) != 1 || actions[0].ID != "status" {
		t.Fatalf("if-based actions = %+v", actions)
	}
}

// TestPlugAIApplyDerivesActionsAndCleansScript applies a model-like spec with
// no action list and a messy script; the manifest gets buttons from the script
// and the written file is clean POSIX sh.
func TestPlugAIApplyDerivesActionsAndCleansScript(t *testing.T) {
	oldDir, oldCfg := pluginDir, appConfig
	pluginDir = t.TempDir()
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	defer func() {
		pluginDir, appConfig = oldDir, oldCfg
	}()

	spec := plugAISpec{
		Name: "case-tool", Title: "Case Tool",
		Files: map[string]string{"main.sh": "```sh\r\n#!/bin/bash\r\ncase \"$1\" in\r\n    start) echo \"Starting\" ;;\r\n    stop) echo \"Stopped\" ;;\r\n    *) echo no >&2; exit 1 ;;\r\nesac\r\n```"},
	}
	if _, err := plugAIApplySpec(appConfig, spec); err != nil {
		t.Fatalf("apply: %v", err)
	}
	dir := filepath.Join(pluginDir, "case-tool")
	script, err := os.ReadFile(filepath.Join(dir, "main.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if string(script) != "#!/bin/sh\ncase \"$1\" in\n    start) echo \"Starting\" ;;\n    stop) echo \"Stopped\" ;;\n    *) echo no >&2; exit 1 ;;\nesac\n" {
		t.Fatalf("written script = %q", script)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := string(manifest)
	for _, want := range []string{`"id": "start"`, `"label": "Start"`, `"id": "stop"`, `"onEnable": "start"`} {
		if !strings.Contains(m, want) {
			t.Fatalf("manifest missing %s:\n%s", want, m)
		}
	}
}

// TestPlugSharePackInspectInstall covers packing an installed plugin, the
// install guard against overwriting, and the path/size checks.
func TestPlugSharePackInspectInstall(t *testing.T) {
	oldDir := pluginDir
	defer func() { pluginDir = oldDir }()

	source := t.TempDir()
	pluginDir = source
	dir := filepath.Join(source, "shared-demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schemaVersion":1,"name":"shared-demo","title":"Shared Demo","version":"1.2.0","entry":"main.sh","enabled":true,"permissions":[]}`
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.sh"), []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec, err := plugSharePack("shared-demo")
	if err != nil {
		t.Fatalf("pack: %v", err)
	}
	if rec.Title != "Shared Demo" || rec.Files["main.sh"] == "" {
		t.Fatalf("packed = %+v", rec)
	}

	dest := t.TempDir()
	pluginDir = dest
	if _, err := plugShareInstall(rec); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "shared-demo", "main.sh")); err != nil {
		t.Fatalf("installed script missing: %v", err)
	}
	if _, err := plugShareInstall(rec); err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Fatalf("second install = %v, want already installed", err)
	}

	bad := rec
	bad.ID = "bad-one"
	bad.Files = map[string]string{"../evil.sh": "#!/bin/sh\n"}
	bad.Manifest = []byte(`{"schemaVersion":1,"name":"bad-one","entry":"../evil.sh","enabled":true}`)
	if _, err := plugShareInspect(bad); err == nil {
		t.Fatal("path traversal was accepted")
	}
	big := rec
	big.ID = "too-big"
	big.Files = map[string]string{"main.sh": strings.Repeat("a", plugAIFileMax+1)}
	big.Manifest = []byte(`{"schemaVersion":1,"name":"too-big","entry":"main.sh","enabled":true}`)
	if _, err := plugShareInspect(big); err == nil {
		t.Fatal("oversized file was accepted")
	}
}
