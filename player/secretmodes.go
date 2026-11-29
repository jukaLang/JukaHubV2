package main

// secretmodes.go — hidden button sequences, the small toy version of a secret
// mode: enter a gesture on the pad and an id is remembered in jukauser.json.
// Matching is pure and bounded; nothing here changes the UI yet, it just
// records what was discovered so a future mode can read it.

import (
	"fmt"
	"os"
	"strings"
)

const secretModesConfigKey = "secretModesUnlocked"

type secretGesture struct {
	ID    string
	Name  string
	Steps []string
}

var secretGestures = []secretGesture{
	{ID: "konami", Name: "Old cheat code", Steps: []string{
		"up", "up", "down", "down", "left", "right", "left", "right", "b", "a",
	}},
	{ID: "circle", Name: "Around the pad", Steps: []string{"up", "right", "down", "left"}},
	{ID: "night", Name: "Night shift", Steps: []string{"down", "down", "up", "up"}},
}

const secretInputCap = 32

var secretRecentInputs []string

// secretCodeProgress is how many of a gesture's first steps the tail of input
// already matches. A wrong press restarts at zero, and a short input can only
// be a partial prefix.
func secretCodeProgress(input, steps []string) int {
	limit := len(input)
	if len(steps) < limit {
		limit = len(steps)
	}
	for length := limit; length > 0; length-- {
		matched := true
		for i := 0; i < length; i++ {
			if input[len(input)-length+i] != steps[i] {
				matched = false
				break
			}
		}
		if matched {
			return length
		}
	}
	return 0
}

// secretCodeMatch reports whether input ends with the whole gesture.
func secretCodeMatch(input []string, gesture secretGesture) bool {
	return len(gesture.Steps) > 0 && secretCodeProgress(input, gesture.Steps) == len(gesture.Steps)
}

func secretUnlocked(config *Config, id string) bool {
	if config == nil || id == "" {
		return false
	}
	raw, ok := config.Variables.Custom[secretModesConfigKey]
	if !ok {
		return false
	}
	switch unlocked := raw.(type) {
	case map[string]bool:
		return unlocked[id]
	case map[string]interface{}:
		value, _ := unlocked[id].(bool)
		return value
	}
	return false
}

// secretCodeFeed accepts one pad button. It returns a gesture id only the
// first time that gesture is completed, so the toast is not shown again on
// every later press.
func secretCodeFeed(config *Config, button string) string {
	button = strings.ToLower(strings.TrimSpace(button))
	if button == "" {
		return ""
	}
	secretRecentInputs = append(secretRecentInputs, button)
	if len(secretRecentInputs) > secretInputCap {
		secretRecentInputs = secretRecentInputs[len(secretRecentInputs)-secretInputCap:]
	}
	for _, gesture := range secretGestures {
		if !secretCodeMatch(secretRecentInputs, gesture) || secretUnlocked(config, gesture.ID) {
			continue
		}
		if config != nil {
			if config.Variables.Custom == nil {
				config.Variables.Custom = map[string]interface{}{}
			}
			unlocked := map[string]interface{}{}
			if raw, ok := config.Variables.Custom[secretModesConfigKey]; ok {
				if old, ok := raw.(map[string]interface{}); ok {
					for id, value := range old {
						unlocked[id] = value
					}
				} else if old, ok := raw.(map[string]bool); ok {
					for id, value := range old {
						unlocked[id] = value
					}
				}
			}
			unlocked[gesture.ID] = true
			config.Variables.Custom[secretModesConfigKey] = unlocked
		}
		return gesture.ID
	}
	return ""
}

// secretModeNames lists the ids a player can discover, for a CLI hint.
func secretModeNames() []string {
	names := make([]string, 0, len(secretGestures))
	for _, gesture := range secretGestures {
		names = append(names, gesture.ID)
	}
	return names
}

// handleSecretCodeCommand handles `JukaHub --secret-code <button,button,...>`.
func handleSecretCodeCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--secret-code" {
		return false, 0
	}
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --secret-code up,right,down,left")
		return true, 2
	}
	if strings.EqualFold(args[1], "list") {
		for _, name := range secretModeNames() {
			fmt.Println(name)
		}
		return true, 0
	}
	config := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	for _, button := range strings.Split(args[1], ",") {
		if id := secretCodeFeed(config, button); id != "" {
			fmt.Println("Unlocked", id)
		}
	}
	return true, 0
}
