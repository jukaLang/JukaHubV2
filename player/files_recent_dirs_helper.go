package main

import (
	"os"
	"path/filepath"
	"strings"
)

// filesRecentDirs returns the folders recently opened in Files, newest first,
// limited to five existing folders.
func filesRecentDirs(config *Config) []string {
	if config == nil || config.Variables.Custom == nil {
		return nil
	}
	var raw []interface{}
	switch v := config.Variables.Custom["files_recent_dirs"].(type) {
	case []string:
		for _, s := range v {
			raw = append(raw, s)
		}
	case []interface{}:
		raw = v
	}
	seen := map[string]bool{}
	var out []string
	for _, item := range raw {
		s, ok := item.(string)
		if !ok || strings.TrimSpace(s) == "" {
			continue
		}
		abs, err := filepath.Abs(s)
		if err != nil {
			continue
		}
		abs = filepath.Clean(abs)
		if seen[abs] {
			continue
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			continue
		}
		seen[abs] = true
		out = append(out, abs)
		if len(out) >= 5 {
			break
		}
	}
	return out
}