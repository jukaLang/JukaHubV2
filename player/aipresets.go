package main

// aipresets.go — saved instructions for Juka AI (system prompt presets).
//
// Settings → Voice & AI → "Juka instructions" picks the set of instructions
// Juka adds to its usual system prompt: Default (Juka's usual answers),
// Games, Coding and Translation are built in, and more can be added for any
// other job. Each preset's text can be edited and is saved in the user
// config under ai_prompt_presets, so it survives a restart and travels with
// the user's settings.

import (
	"encoding/json"
	"strconv"
	"strings"
)

const (
	// aiPresetsSetting is the config variable holding every saved preset.
	aiPresetsSetting = "ai_prompt_presets"
	// aiPresetDefaultID is the preset that adds nothing to the prompt.
	aiPresetDefaultID = "default"
)

// aiPreset is one saved set of instructions.
type aiPreset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

// aiPresetState is what ai_prompt_presets stores as JSON.
type aiPresetState struct {
	Active string            `json:"active,omitempty"`
	Texts  map[string]string `json:"texts,omitempty"`
	Custom []aiPreset        `json:"custom,omitempty"`
}

// aiBuiltinPresets are always offered, Default first.
var aiBuiltinPresets = []aiPreset{
	{ID: aiPresetDefaultID, Name: "Default", Text: ""},
	{ID: "games", Name: "Games", Text: "Focus on games: ROMs, emulators, cores, controllers, saves and performance. Give short, practical steps using JukaHub's own menu names."},
	{ID: "coding", Name: "Coding", Text: "You are helping with programming. Give concise, correct code with complete snippets, and name files, commands and paths precisely."},
	{ID: "translate", Name: "Translation", Text: "Translate between languages: give the translation first, then a brief note on tone or alternatives. Keep the original formatting."},
}

// aiPresetStateFrom reads the saved presets from a config.
func aiPresetStateFrom(c *Config) aiPresetState {
	var st aiPresetState
	if c == nil || c.Variables.Custom == nil {
		return st
	}
	raw, _ := c.Variables.Custom[aiPresetsSetting].(string)
	if strings.TrimSpace(raw) == "" {
		return st
	}
	if json.Unmarshal([]byte(raw), &st) != nil {
		return aiPresetState{}
	}
	return st
}

// aiPresetStateSave writes the presets back to the config (which schedules
// the debounced save).
func aiPresetStateSave(c *Config, st aiPresetState) {
	if c == nil {
		return
	}
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	setStoreString(c, aiPresetsSetting, string(b))
}

// aiPresetsAll is every preset, built-ins first and custom ones after, with
// each saved text applied.
func aiPresetsAll(c *Config) []aiPreset {
	st := aiPresetStateFrom(c)
	out := make([]aiPreset, 0, len(aiBuiltinPresets)+len(st.Custom))
	for _, p := range aiBuiltinPresets {
		if text, ok := st.Texts[p.ID]; ok {
			p.Text = text
		}
		out = append(out, p)
	}
	for _, p := range st.Custom {
		if text, ok := st.Texts[p.ID]; ok {
			p.Text = text
		}
		out = append(out, p)
	}
	return out
}

// aiPresetByID finds a preset; ok is false when the id is unknown.
func aiPresetByID(c *Config, id string) (aiPreset, bool) {
	for _, p := range aiPresetsAll(c) {
		if p.ID == id {
			return p, true
		}
	}
	return aiPreset{}, false
}

// aiActivePreset is the preset whose instructions Juka uses now.
func aiActivePreset(c *Config) aiPreset {
	st := aiPresetStateFrom(c)
	if p, ok := aiPresetByID(c, st.Active); ok {
		return p
	}
	p, _ := aiPresetByID(c, aiPresetDefaultID)
	return p
}

// aiActivePresetText is the extra instruction text added to Juka's system
// prompt ("" for the Default preset).
func aiActivePresetText(c *Config) string {
	return strings.TrimSpace(aiActivePreset(c).Text)
}

// aiPresetSetActive chooses the preset whose instructions Juka uses.
func aiPresetSetActive(c *Config, id string) {
	if c == nil {
		return
	}
	p, ok := aiPresetByID(c, id)
	if !ok {
		return
	}
	st := aiPresetStateFrom(c)
	st.Active = p.ID
	aiPresetStateSave(c, st)
	setToast("Juka instructions: " + p.Name)
}

// aiPresetSetText saves the instructions for one preset.
func aiPresetSetText(c *Config, id, text string) {
	if c == nil || id == "" {
		return
	}
	st := aiPresetStateFrom(c)
	if st.Texts == nil {
		st.Texts = map[string]string{}
	}
	st.Texts[id] = strings.TrimSpace(text)
	aiPresetStateSave(c, st)
}

// aiPresetAdd saves a new named preset with its instructions and makes it
// active. It returns the new preset's id ("" when the name is empty).
func aiPresetAdd(c *Config, name, text string) string {
	name = strings.TrimSpace(name)
	if c == nil || name == "" {
		return ""
	}
	st := aiPresetStateFrom(c)
	id := ""
	for n := len(st.Custom) + 1; ; n++ {
		cand := "custom-" + strconv.Itoa(n)
		exists := false
		for _, p := range aiBuiltinPresets {
			if p.ID == cand {
				exists = true
			}
		}
		for _, p := range st.Custom {
			if p.ID == cand {
				exists = true
			}
		}
		if !exists {
			id = cand
			break
		}
	}
	st.Custom = append(st.Custom, aiPreset{ID: id, Name: name})
	if st.Texts == nil {
		st.Texts = map[string]string{}
	}
	st.Texts[id] = strings.TrimSpace(text)
	st.Active = id
	aiPresetStateSave(c, st)
	return id
}

// aiPresetDelete removes a custom preset and falls back to Default when it
// was the active one.
func aiPresetDelete(c *Config, id string) bool {
	if c == nil || id == "" {
		return false
	}
	st := aiPresetStateFrom(c)
	kept := st.Custom[:0]
	found := false
	for _, p := range st.Custom {
		if p.ID == id {
			found = true
			continue
		}
		kept = append(kept, p)
	}
	if !found {
		return false
	}
	st.Custom = kept
	delete(st.Texts, id)
	if st.Active == id {
		st.Active = aiPresetDefaultID
	}
	aiPresetStateSave(c, st)
	return true
}

// aiPresetPreview is the one-line summary a row or option note shows.
func aiPresetPreview(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "Juka's usual answers"
	}
	if r := []rune(text); len(r) > 72 {
		return string(r[:72]) + "…"
	}
	return text
}

// ── Settings → Voice & AI ────────────────────────────────────────────────

func aiPromptPresetOptions(c *Config) []setOption {
	presets := aiPresetsAll(c)
	out := make([]setOption, 0, len(presets))
	for _, p := range presets {
		out = append(out, setOption{Value: p.ID, Label: p.Name, Note: aiPresetPreview(p.Text)})
	}
	return out
}

func aiPromptPresetRow() setRow {
	return setRow{
		ID: "aiPromptPreset", Label: "Juka instructions", Kind: setKindChoice,
		Detail: func(c *Config) string {
			p := aiActivePreset(c)
			if p.ID == aiPresetDefaultID && strings.TrimSpace(p.Text) == "" {
				return "Preset: Default · Juka's usual answers · A lists them all"
			}
			return "Preset: " + p.Name + " · " + aiPresetPreview(p.Text)
		},
		Value: func(c *Config) string { return aiActivePreset(c).Name },
		Options: aiPromptPresetOptions,
		Current: func(c *Config) int {
			active := aiActivePreset(c).ID
			for i, p := range aiPresetsAll(c) {
				if p.ID == active {
					return i
				}
			}
			return 0
		},
		Choose:     aiPresetSetActive,
		Sheet:      aiPromptPresetOptions,
		SheetValue: func(c *Config) string { return aiActivePreset(c).ID },
		SheetTitle: "Juka instructions",
	}
}

func aiPromptEditRow() setRow {
	return setRow{
		ID: "aiPromptEdit", Label: "Edit instructions", Kind: setKindAction,
		Detail: func(c *Config) string {
			p := aiActivePreset(c)
			if p.ID == aiPresetDefaultID {
				return "Extra instructions for the Default preset · empty means Juka's usual answers"
			}
			return "What Juka should do while the " + p.Name + " preset is on"
		},
		Value: func(c *Config) string {
			p := aiActivePreset(c)
			if strings.TrimSpace(p.Text) == "" {
				return "Empty"
			}
			return aiPresetPreview(p.Text)
		},
		Open: func(c *Config) {
			p := aiActivePreset(c)
			id, name, seed := p.ID, p.Name, p.Text
			osPromptOpen("Instructions · "+name, "What should Juka do for this job?", "Save", seed, 400, func(text string) {
				aiPresetSetText(appConfig, id, text)
				setToast("Instructions saved for " + name)
			})
		},
	}
}

func aiPromptAddRow() setRow {
	return setRow{
		ID: "aiPromptAdd", Label: "Add instructions preset", Kind: setKindAction,
		Detail: setStatic("Save another set of instructions for a different job"),
		Open: func(*Config) {
			osPromptOpen("New preset", "Name, e.g. Homework", "Next", "", 24, func(name string) {
				name = strings.TrimSpace(name)
				if name == "" {
					setToast("A preset needs a name")
					return
				}
				osPromptOpen("Instructions · "+name, "What should Juka do for this job?", "Save", "", 400, func(text string) {
					if aiPresetAdd(appConfig, name, text) != "" {
						setToast("Preset saved: " + name)
					}
				})
			})
		},
	}
}

func aiPromptDeleteRow() setRow {
	return setRow{
		ID: "aiPromptDelete", Label: "Delete preset", Kind: setKindAction,
		Visible: func(c *Config) bool { return aiActivePreset(c).ID != aiPresetDefaultID && !aiPresetIsBuiltin(aiActivePreset(c).ID) },
		Detail:  func(c *Config) string { return "Remove the " + aiActivePreset(c).Name + " preset and its instructions" },
		Open: func(c *Config) {
			p := aiActivePreset(c)
			setSheetOpen(&setHub.sheet, "Delete the "+p.Name+" preset?", "Its instructions are removed; Default becomes active",
				[]setOption{{Value: "keep", Label: "Keep it"}, {Value: "delete", Label: "Delete"}}, "keep",
				func(choice string) {
					if choice == "delete" && aiPresetDelete(appConfig, p.ID) {
						setToast("Preset deleted: " + p.Name)
					}
				})
		},
	}
}

// aiPresetIsBuiltin reports whether a preset id belongs to the built-ins.
func aiPresetIsBuiltin(id string) bool {
	for _, p := range aiBuiltinPresets {
		if p.ID == id {
			return true
		}
	}
	return false
}

// aiPresetSettingsRows are the Voice & AI rows for saved instructions.
func aiPresetSettingsRows() []setRow {
	return []setRow{
		aiPromptPresetRow(),
		aiPromptEditRow(),
		aiPromptAddRow(),
		aiPromptDeleteRow(),
	}
}
