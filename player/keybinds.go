package main

// keybinds.go — named keyboard profiles: short lists of key → action bindings
// a user can keep in jukauser.json. This is the data layer only; the runtime
// binding to SDL events is a later step. Parsing and validation are pure, so a
// hand-edited profile cannot silently offer a key to an unknown action.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

const keyProfilesConfigKey = "keyProfiles"

var keyModifierNames = map[string]bool{"ctrl": true, "alt": true, "shift": true, "meta": true}

// kbActionAllowlist is deliberately small: a profile may only name actions
// the input layer already knows, never a file path or a shell command.
var kbActionAllowlist = map[string]bool{
	"confirm": true, "back": true, "search": true, "screenshot": true,
	"fullscreen": true, "volume_up": true, "volume_down": true,
	"mute": true, "sleep": true, "quick_settings": true, "recent_screens": true,
}

type kbCombo struct {
	Modifiers []string
	Key       string
}

type kbBinding struct {
	Combo  string `json:"combo"`
	Action string `json:"action"`
	Scene  string `json:"scene,omitempty"`
}

type kbProfile struct {
	Name     string      `json:"name"`
	Bindings []kbBinding `json:"bindings"`
}

var builtinKeyProfiles = map[string]kbProfile{
	"desktop": {
		Name: "Desktop",
		Bindings: []kbBinding{
			{Combo: "F11", Action: "fullscreen"},
			{Combo: "Ctrl+F", Action: "search"},
			{Combo: "Ctrl+P", Action: "screenshot"},
			{Combo: "Ctrl+Shift+S", Action: "quick_settings"},
		},
	},
	"laptop": {
		Name: "Laptop",
		Bindings: []kbBinding{
			{Combo: "Ctrl+Up", Action: "volume_up"},
			{Combo: "Ctrl+Down", Action: "volume_down"},
			{Combo: "Ctrl+M", Action: "mute"},
		},
	},
}

// kbParseCombo normalises " Ctrl + Shift + S " into "Ctrl+Shift+S" and
// refuses a combo with no key, a modifier repeated, or an unknown modifier.
func kbParseCombo(value string) (string, error) {
	parts := strings.Split(strings.TrimSpace(value), "+")
	var mods []string
	seen := map[string]bool{}
	var key string
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return "", errors.New("a key combo has an empty part")
		}
		lower := strings.ToLower(part)
		if keyModifierNames[lower] {
			if seen[lower] {
				return "", fmt.Errorf("modifier %q is repeated", part)
			}
			seen[lower] = true
			mods = append(mods, lower)
			continue
		}
		if key != "" {
			return "", errors.New("a key combo has more than one key")
		}
		key = part
	}
	if key == "" {
		return "", errors.New("a key combo needs a key")
	}
	sort.SliceStable(mods, func(i, j int) bool {
		order := map[string]int{"ctrl": 0, "alt": 1, "shift": 2, "meta": 3}
		return order[mods[i]] < order[mods[j]]
	})
	var out strings.Builder
	for _, mod := range mods {
		switch mod {
		case "ctrl":
			out.WriteString("Ctrl+")
		case "alt":
			out.WriteString("Alt+")
		case "shift":
			out.WriteString("Shift+")
		case "meta":
			out.WriteString("Meta+")
		}
	}
	out.WriteString(key)
	return out.String(), nil
}

// kbParseComboValue keeps the structured form for callers that need the
// modifiers separately from the key name.
func kbParseComboValue(value string) (kbCombo, error) {
	normalised, err := kbParseCombo(value)
	if err != nil {
		return kbCombo{}, err
	}
	parts := strings.Split(normalised, "+")
	return kbCombo{Modifiers: parts[:len(parts)-1], Key: parts[len(parts)-1]}, nil
}

// kbValidateProfile checks a profile before it is stored or offered. An
// unknown action or a duplicate combo is refused so two bindings cannot
// race for the same key.
func kbValidateProfile(profile kbProfile) error {
	if strings.TrimSpace(profile.Name) == "" {
		return errors.New("a profile needs a name")
	}
	if len(profile.Bindings) == 0 {
		return errors.New("a profile needs at least one binding")
	}
	seen := map[string]bool{}
	for _, binding := range profile.Bindings {
		combo, err := kbParseCombo(binding.Combo)
		if err != nil {
			return fmt.Errorf("%q: %w", binding.Combo, err)
		}
		if !kbActionAllowlist[strings.ToLower(strings.TrimSpace(binding.Action))] {
			return fmt.Errorf("unknown action %q", binding.Action)
		}
		key := strings.ToLower(strings.TrimSpace(binding.Scene)) + "|" + strings.ToLower(combo)
		if seen[key] {
			return fmt.Errorf("combo %q is bound twice in one scene", combo)
		}
		seen[key] = true
	}
	return nil
}

// kbActionFor finds the action a key should run on a scene. An empty scene on
// a binding means every scene; a named one wins over it.
func kbActionFor(profile kbProfile, scene, combo string) string {
	action := ""
	for _, binding := range profile.Bindings {
		normalised, err := kbParseCombo(binding.Combo)
		if err != nil || !strings.EqualFold(normalised, combo) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(binding.Scene), scene) {
			return binding.Action
		}
		if strings.TrimSpace(binding.Scene) == "" {
			action = binding.Action
		}
	}
	return action
}

func kbProfileNames() []string {
	names := make([]string, 0, len(builtinKeyProfiles))
	for name := range builtinKeyProfiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// kbStoredProfiles reads hand-edited profiles back from config, tolerating
// the map[string]interface{} shape a JSON round trip produces.
func kbStoredProfiles(config *Config) map[string]kbProfile {
	out := map[string]kbProfile{}
	if config == nil {
		return out
	}
	raw, ok := config.Variables.Custom[keyProfilesConfigKey]
	if !ok {
		return out
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(data, &out)
	return out
}

// kbSaveProfile stores one profile after validating it.
func kbSaveProfile(config *Config, name string, profile kbProfile) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return errors.New("a profile needs a name")
	}
	if err := kbValidateProfile(profile); err != nil {
		return err
	}
	if _, builtin := builtinKeyProfiles[name]; builtin {
		return fmt.Errorf("%q is a built-in profile", name)
	}
	if config == nil {
		return errors.New("no configuration is loaded")
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	profiles := kbStoredProfiles(config)
	profiles[name] = profile
	config.Variables.Custom[keyProfilesConfigKey] = profiles
	return nil
}

// handleKeyProfileCommand handles `JukaHub --key-profile <name|file>`:
// print a built-in, validate a JSON file, or list the built-ins.
func handleKeyProfileCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--key-profile" {
		return false, 0
	}
	if len(args) < 2 || len(args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --key-profile <list|save|name|profile.json> [name] [file]")
		return true, 2
	}
	if args[1] == "save" {
		if len(args) != 4 {
			fmt.Fprintln(os.Stderr, "usage: JukaHub --key-profile save <name> <profile.json>")
			return true, 2
		}
		data, err := os.ReadFile(args[3])
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: key profile:", err)
			return true, 1
		}
		var profile kbProfile
		if err := json.Unmarshal(data, &profile); err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: key profile:", err)
			return true, 1
		}
		user, err := readUserConfigFile("jukauser.json")
		if err != nil && !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, "JukaHub: key profile:", err)
			return true, 1
		}
		if user == nil {
			user = &UserConfig{}
		}
		if user.Variables.Custom == nil {
			user.Variables.Custom = map[string]interface{}{}
		}
		config := &Config{Variables: Variables{Custom: user.Variables.Custom}}
		if err := kbSaveProfile(config, args[2], profile); err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: key profile:", err)
			return true, 1
		}
		user.Variables.Custom = config.Variables.Custom
		saveUserConfigToDir("", user)
		return true, 0
	}
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --key-profile <list|name|profile.json>")
		return true, 2
	}
	if args[1] == "list" {
		for _, name := range kbProfileNames() {
			fmt.Println(name)
		}
		return true, 0
	}
	profile, ok := builtinKeyProfiles[strings.ToLower(args[1])]
	if !ok {
		data, err := os.ReadFile(args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: key profile:", err)
			return true, 1
		}
		if err := json.Unmarshal(data, &profile); err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: key profile:", err)
			return true, 1
		}
	}
	if err := kbValidateProfile(profile); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: key profile:", err)
		return true, 1
	}
	for _, binding := range profile.Bindings {
		combo, err := kbParseComboValue(binding.Combo)
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: key profile:", err)
			return true, 1
		}
		resolved := kbActionFor(profile, binding.Scene, binding.Combo)
		fmt.Printf("%s\t%s\t%s\t%s\n", combo.Key, binding.Action, binding.Scene, resolved)
	}
	return true, 0
}
