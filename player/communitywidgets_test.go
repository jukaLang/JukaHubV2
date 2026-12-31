package main

import (
	"os"
	"reflect"
	"testing"
)

func TestWidgetFindAndGrid(t *testing.T) {
	widget, ok := widgetFind(" NOW_PLAYING ")
	if !ok || widget.ID != "now_playing" {
		t.Fatalf("find = %+v, %v", widget, ok)
	}
	if _, ok := widgetFind("unknown"); ok {
		t.Fatal("an unknown widget was found")
	}
	ids := []string{"clock", "bogus", "battery", "weather", "notes"}
	grid := widgetGrid(ids, 2)
	want := [][]string{{"clock", "battery"}, {"weather", "notes"}}
	if !reflect.DeepEqual(grid, want) {
		t.Fatalf("grid = %v, want %v", grid, want)
	}
	if single := widgetGrid(ids, 99); len(single) != 1 || len(single[0]) != 4 {
		t.Fatalf("columns were not clamped: %v", single)
	}
	if empty := widgetGrid([]string{"bogus"}, 2); len(empty) != 0 {
		t.Fatalf("unknown ids produced a row: %v", empty)
	}
}

func TestWidgetEnabled(t *testing.T) {
	config := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	if widgetEnabled(config, "clock") || len(widgetEnabledIDs(config)) != 0 {
		t.Fatal("a fresh config enabled a widget")
	}
	if err := widgetSet(config, "clock", true); err != nil {
		t.Fatal(err)
	}
	if err := widgetSet(config, "battery", true); err != nil {
		t.Fatal(err)
	}
	if !widgetEnabled(config, "clock") || len(widgetEnabledIDs(config)) != 2 {
		t.Fatalf("enabled = %v", config.Variables.Custom[communityWidgetsKey])
	}
	if ids := widgetEnabledIDs(config); !reflect.DeepEqual(ids, []string{"clock", "battery"}) {
		t.Fatalf("ids = %v, want catalogue order", ids)
	}
	if err := widgetSet(config, "bogus", true); err == nil {
		t.Fatal("an unknown widget was enabled")
	}
	if err := widgetSet(config, "clock", false); err != nil {
		t.Fatal(err)
	}
	if err := widgetSet(config, "battery", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := config.Variables.Custom[communityWidgetsKey]; ok {
		t.Fatal("an empty selection left a stored key")
	}
}

func TestWidgetCommand(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()

	for _, args := range [][]string{
		{"--widget", "list"},
		{"--widget", "status"},
		{"--widget", "add", "clock"},
		{"--widget", "add", "battery"},
		{"--widget", "grid", "2"},
		{"--widget", "remove", "clock"},
	} {
		if handled, code := handleWidgetCommand(args); !handled || code != 0 {
			t.Fatalf("%v = %v, %d", args, handled, code)
		}
	}
	if handled, code := handleWidgetCommand([]string{"--widget", "add", "bogus"}); !handled || code != 1 {
		t.Fatalf("bad id = %v, %d", handled, code)
	}
	if handled, code := handleWidgetCommand([]string{"--widget", "nonsense"}); !handled || code != 2 {
		t.Fatalf("bad command = %v, %d", handled, code)
	}
}
