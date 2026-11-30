package main

import (
	"reflect"
	"testing"
)

func TestSecretCodeProgress(t *testing.T) {
	steps := []string{"up", "right", "down", "left"}
	for _, tc := range []struct {
		input []string
		want  int
	}{
		{nil, 0},
		{[]string{"left", "up"}, 1},
		{[]string{"up"}, 1},
		{[]string{"left", "up", "right"}, 2},
		{[]string{"up", "right", "down"}, 3},
		{[]string{"up", "right", "down", "left"}, 4},
		{[]string{"up", "right", "down", "left", "up"}, 1},
	} {
		if got := secretCodeProgress(tc.input, steps); got != tc.want {
			t.Fatalf("progress(%v) = %d, want %d", tc.input, got, tc.want)
		}
	}
	gesture := secretGestures[1]
	if !secretCodeMatch([]string{"x", "up", "right", "down", "left"}, gesture) {
		t.Fatal("a gesture at the end of the input was missed")
	}
	if secretCodeMatch([]string{"up", "right", "down"}, gesture) {
		t.Fatal("a partial gesture matched")
	}
}

func TestSecretCodeFeedUnlocksOnce(t *testing.T) {
	old := secretRecentInputs
	defer func() { secretRecentInputs = old }()
	secretRecentInputs = nil

	config := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	for _, button := range []string{"up", "right", "down"} {
		if id := secretCodeFeed(config, button); id != "" {
			t.Fatalf("unlocked early with %q: %s", button, id)
		}
	}
	if id := secretCodeFeed(config, "left"); id != "circle" {
		t.Fatalf("unlocked %q, want circle", id)
	}
	if !secretUnlocked(config, "circle") || secretUnlocked(config, "konami") {
		t.Fatalf("unlocked = %v", config.Variables.Custom[secretModesConfigKey])
	}
	if id := secretCodeFeed(config, "left"); id != "" {
		t.Fatalf("the same gesture unlocked twice: %s", id)
	}
	// A JSON round trip turns map[string]interface{} into itself; a hand-edit
	// with plain bools still reads.
	config.Variables.Custom[secretModesConfigKey] = map[string]bool{"night": true}
	if !secretUnlocked(config, "night") || secretUnlocked(config, "circle") {
		t.Fatal("a bool-valued unlock map was not read")
	}
}

func TestSecretCodeCommand(t *testing.T) {
	if handled, code := handleSecretCodeCommand([]string{"--secret-code", "list"}); !handled || code != 0 {
		t.Fatalf("list = %v, %d", handled, code)
	}
	names := secretModeNames()
	if !reflect.DeepEqual(names, []string{"konami", "circle", "night"}) {
		t.Fatalf("names = %v", names)
	}
	if handled, code := handleSecretCodeCommand([]string{"--secret-code", "up,right,down,left"}); !handled || code != 0 {
		t.Fatalf("command = %v, %d", handled, code)
	}
}
