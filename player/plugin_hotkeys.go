package main

// plugin_hotkeys.go — Plugin hotkey manager (ROADMAP_LOG.md).
//
// Let plugins register custom hotkeys.

import (
	"fmt"
	"strings"
)

// pluginHotkey is one registered hotkey.
type pluginHotkey struct {
	Plugin string
	Key    string
	Action string
}

// pluginHotkeyRegistry holds registered hotkeys.
type pluginHotkeyRegistry struct {
	entries []pluginHotkey
}

// pluginHotkeyRegister adds a hotkey.
func (r *pluginHotkeyRegistry) register(h pluginHotkey) {
	if r == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(h.Key))
	if key == "" {
		return
	}
	r.entries = append(r.entries, pluginHotkey{Plugin: h.Plugin, Key: key, Action: h.Action})
}

// pluginHotkeyFind returns the action for a key.
func (r *pluginHotkeyRegistry) find(key string) (pluginHotkey, bool) {
	if r == nil {
		return pluginHotkey{}, false
	}
	key = strings.ToLower(strings.TrimSpace(key))
	for _, e := range r.entries {
		if e.Key == key {
			return e, true
		}
	}
	return pluginHotkey{}, false
}

// pluginHotkeyList returns all entries.
func (r *pluginHotkeyRegistry) list() []pluginHotkey {
	if r == nil {
		return nil
	}
	out := make([]pluginHotkey, len(r.entries))
	copy(out, r.entries)
	return out
}

// pluginHotkeyLabel formats a line.
func pluginHotkeyLabel(h pluginHotkey) string {
	return fmt.Sprintf("%s: %s -> %s", h.Plugin, h.Key, h.Action)
}