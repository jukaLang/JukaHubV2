package main

// communitywidgets.go — the data side of Home's Widgets layout: a small
// catalogue of widgets a user can turn on, and a row-major grid packer. A
// widget here is a named card with a refresh budget; drawing it is the Home
// layout's job. Keeping the catalogue and enabling rules pure makes a
// hand-edited collection safe to load.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

const communityWidgetsKey = "communityWidgets"

type communityWidget struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Detail    string `json:"detail"`
	Icon      string `json:"icon"`
	RefreshMS int    `json:"refreshMs"`
}

var communityWidgetCatalogue = []communityWidget{
	{ID: "clock", Name: "Clock", Detail: "The time, date and a calendar tap", Icon: "clock", RefreshMS: 30000},
	{ID: "battery", Name: "Battery", Detail: "Charge and a short drain estimate", Icon: "battery", RefreshMS: 60000},
	{ID: "weather", Name: "Weather", Detail: "Local forecast and conditions", Icon: "weather", RefreshMS: 900000},
	{ID: "now_playing", Name: "Now playing", Detail: "Music or video currently on", Icon: "media", RefreshMS: 1000},
	{ID: "recent", Name: "Recently played", Detail: "Three games from the session log", Icon: "gamepad", RefreshMS: 0},
	{ID: "notes", Name: "Notes", Detail: "Pinned notes and time capsules", Icon: "notes", RefreshMS: 0},
}

// widgetFind resolves an id or a case-insensitive name to a catalogue entry.
func widgetFind(name string) (communityWidget, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, widget := range communityWidgetCatalogue {
		if name == widget.ID || name == strings.ToLower(widget.Name) {
			return widget, true
		}
	}
	return communityWidget{}, false
}

// widgetGrid packs enabled ids into rows. Unknown ids are dropped rather than
// reserving an empty card; columns is clamped to 1..4 so a hand-edited value
// cannot create a hundred-column sheet.
func widgetGrid(ids []string, columns int) [][]string {
	if columns < 1 {
		columns = 1
	}
	if columns > 4 {
		columns = 4
	}
	var out [][]string
	var row []string
	for _, id := range ids {
		if _, ok := widgetFind(id); !ok {
			continue
		}
		row = append(row, id)
		if len(row) == columns {
			out = append(out, row)
			row = nil
		}
	}
	if len(row) > 0 {
		out = append(out, row)
	}
	return out
}

func widgetRaw(config *Config) map[string]bool {
	out := map[string]bool{}
	if config == nil || config.Variables.Custom == nil {
		return out
	}
	raw, ok := config.Variables.Custom[communityWidgetsKey]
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

func widgetEnabled(config *Config, id string) bool {
	if _, ok := widgetFind(id); !ok {
		return false
	}
	return widgetRaw(config)[id]
}

// widgetSet turns one widget on or off. An unknown id is refused, and an
// empty selection drops the stored key entirely so the default stays simple.
func widgetSet(config *Config, id string, on bool) error {
	if _, ok := widgetFind(id); !ok {
		return fmt.Errorf("unknown widget %q", id)
	}
	if config == nil {
		return errors.New("no configuration is loaded")
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	enabled := widgetRaw(config)
	if on {
		enabled[id] = true
	} else {
		delete(enabled, id)
	}
	if len(enabled) == 0 {
		delete(config.Variables.Custom, communityWidgetsKey)
		return nil
	}
	config.Variables.Custom[communityWidgetsKey] = enabled
	return nil
}

// widgetEnabledIDs returns the enabled ids in catalogue order, which keeps a
// row stable when the user adds another widget.
func widgetEnabledIDs(config *Config) []string {
	enabled := widgetRaw(config)
	var ids []string
	for _, widget := range communityWidgetCatalogue {
		if enabled[widget.ID] {
			ids = append(ids, widget.ID)
		}
	}
	return ids
}

func widgetCatalogueNames() []string {
	names := make([]string, 0, len(communityWidgetCatalogue))
	for _, widget := range communityWidgetCatalogue {
		names = append(names, widget.ID)
	}
	sort.Strings(names)
	return names
}

// handleWidgetCommand handles
// `JukaHub --widget <list|status|add|remove|grid> [id] [columns]`.
func handleWidgetCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--widget" {
		return false, 0
	}
	if len(args) < 2 || len(args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --widget <list|status|add|remove|grid> [id] [columns]")
		return true, 2
	}
	config := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	if user, err := readUserConfigFile("jukauser.json"); err == nil && user.Variables.Custom != nil {
		config.Variables.Custom = user.Variables.Custom
	}
	switch args[1] {
	case "list":
		for _, name := range widgetCatalogueNames() {
			widget, _ := widgetFind(name)
			fmt.Printf("%s\t%s\t%d ms\n", widget.ID, widget.Name, widget.RefreshMS)
		}
	case "status":
		for _, id := range widgetCatalogueNames() {
			fmt.Printf("%s\t%v\n", id, widgetEnabled(config, id))
		}
	case "add", "remove":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "JukaHub: widget:", args[1], "needs an id")
			return true, 2
		}
		if err := widgetSet(config, args[2], args[1] == "add"); err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: widget:", err)
			return true, 1
		}
		user, err := readUserConfigFile("jukauser.json")
		if err != nil && !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, "JukaHub: widget:", err)
			return true, 1
		}
		if user == nil {
			user = &UserConfig{}
		}
		user.Variables.Custom = config.Variables.Custom
		saveUserConfigToDir("", user)
	case "grid":
		columns := 2
		if len(args) > 2 {
			if _, err := fmt.Sscanf(args[2], "%d", &columns); err != nil {
				fmt.Fprintln(os.Stderr, "JukaHub: widget:", err)
				return true, 1
			}
		}
		for _, row := range widgetGrid(widgetEnabledIDs(config), columns) {
			fmt.Println(strings.Join(row, ","))
		}
	default:
		fmt.Fprintln(os.Stderr, "JukaHub: widget: unknown command", args[1])
		return true, 2
	}
	return true, 0
}
