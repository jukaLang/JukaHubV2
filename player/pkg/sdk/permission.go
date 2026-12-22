// Package sdk is the public, minimal plugin SDK for JukaHub.
//
// It wraps every capability a plugin can use behind a permission-checking
// guard, owns namespaced key-value storage, settings pages and event
// subscriptions. It imports no internal JukaHub package: plugins build against
// this package only.
package sdk

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// CurrentSDKVersion is the manifest sdk_version this package implements.
const CurrentSDKVersion = 1

// Permission names a plugin can request in plugin.json.
const (
	PermNetwork       = "network"
	PermController    = "controller"
	PermMicrophone    = "microphone"
	PermNotifications = "notifications"
	PermBackground    = "background"
)

// ErrPermissionDenied is wrapped by every PermissionError.
var ErrPermissionDenied = errors.New("permission denied")

// ErrUnavailable is returned when a permission is granted but the host has no
// provider for that capability (for example no microphone on the device).
var ErrUnavailable = errors.New("not available on this host")

// PermissionError is the clear call-time error a plugin sees when it calls a
// capability it was not granted.
type PermissionError struct {
	Plugin     string
	Permission string
	Action     string
}

func (e *PermissionError) Error() string {
	scope := ""
	if e.Permission != "" {
		scope = fmt.Sprintf(" needs permission %q", e.Permission)
	}
	action := ""
	if e.Action != "" {
		action = " to " + e.Action
	}
	if e.Plugin != "" {
		return fmt.Sprintf("plugin %q%s%s", e.Plugin, scope, action)
	}
	return fmt.Sprintf("permission denied%s%s", scope, action)
}

func (e *PermissionError) Unwrap() error { return ErrPermissionDenied }

// Denial is the diagnostic record of one denied call.
type Denial struct {
	Plugin     string `json:"plugin"`
	Permission string `json:"permission"`
	Action     string `json:"action"`
	Detail     string `json:"detail,omitempty"`
}

// NormalizePermission validates and canonicalizes a permission string. It
// returns false for unknown names and malformed path permissions.
func NormalizePermission(p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", false
	}
	lower := strings.ToLower(p)
	switch lower {
	case PermNetwork, PermController, PermMicrophone, PermNotifications, PermBackground:
		return lower, true
	}
	for _, prefix := range []string{"fs.read:", "fs.write:"} {
		if strings.HasPrefix(lower, prefix) {
			raw := strings.TrimSpace(p[len(prefix):])
			if raw == "" || strings.ContainsRune(raw, '\x00') {
				return "", false
			}
			clean := filepath.Clean(raw)
			if clean == "." || clean == "" {
				return "", false
			}
			for _, part := range strings.Split(filepath.ToSlash(clean), "/") {
				if part == ".." {
					return "", false
				}
			}
			return prefix + clean, true
		}
	}
	return "", false
}

// PermissionSet is the immutable, checkable set of permissions for one plugin.
type PermissionSet struct {
	plugin        string
	dir           string
	network       bool
	controller    bool
	microphone    bool
	notifications bool
	background    bool
	allRead       bool
	allWrite      bool
	readRoots     []string
	writeRoots    []string
}

// NewPermissionSet builds the set for a plugin. pluginDir is the plugin's own
// folder. Unknown permission names are ignored (denied by default).
func NewPermissionSet(plugin, pluginDir string, raw []string) (*PermissionSet, error) {
	if strings.TrimSpace(plugin) == "" {
		return nil, errors.New("sdk: empty plugin name")
	}
	absDir, err := filepath.Abs(pluginDir)
	if err != nil {
		return nil, fmt.Errorf("sdk: plugin dir: %w", err)
	}
	s := &PermissionSet{plugin: plugin, dir: cleanPath(absDir)}
	for _, p := range raw {
		if strings.EqualFold(strings.TrimSpace(p), "files") {
			// Legacy script permission: full filesystem access.
			s.allRead, s.allWrite = true, true
			continue
		}
		norm, ok := NormalizePermission(p)
		if !ok {
			continue
		}
		switch {
		case norm == PermNetwork:
			s.network = true
		case norm == PermController:
			s.controller = true
		case norm == PermMicrophone:
			s.microphone = true
		case norm == PermNotifications:
			s.notifications = true
		case norm == PermBackground:
			s.background = true
		case strings.HasPrefix(norm, "fs.read:"):
			root := norm[len("fs.read:"):]
			s.readRoots = append(s.readRoots, s.permissionRoot(root))
		case strings.HasPrefix(norm, "fs.write:"):
			root := norm[len("fs.write:"):]
			s.writeRoots = append(s.writeRoots, s.permissionRoot(root))
		}
	}
	return s, nil
}

// Plugin is the plugin id this set belongs to.
func (s *PermissionSet) Plugin() string { return s.plugin }

// Dir is the plugin's own folder.
func (s *PermissionSet) Dir() string { return s.dir }

// Allows reports whether the set permits p. Path permissions are checked
// against the plugin folder.
func (s *PermissionSet) Allows(p string) bool {
	if s == nil {
		return false
	}
	norm, ok := NormalizePermission(p)
	if !ok {
		return false
	}
	switch {
	case norm == PermNetwork:
		return s.network
	case norm == PermController:
		return s.controller
	case norm == PermMicrophone:
		return s.microphone
	case norm == PermNotifications:
		return s.notifications
	case norm == PermBackground:
		return s.background
	case strings.HasPrefix(norm, "fs.read:"):
		target := s.resolve(norm[len("fs.read:"):])
		return s.allowedRead(target)
	case strings.HasPrefix(norm, "fs.write:"):
		target := s.resolve(norm[len("fs.write:"):])
		return s.allowedWrite(target)
	}
	return false
}

func (s *PermissionSet) permissionRoot(raw string) string {
	if filepath.IsAbs(raw) {
		return cleanPath(raw)
	}
	return cleanPath(filepath.Join(s.dir, raw))
}

func (s *PermissionSet) resolve(path string) string {
	if path == "" {
		path = "."
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.dir, path)
	}
	return cleanPath(path)
}

func (s *PermissionSet) allowedRead(target string) bool {
	if insideDir(target, s.dir) || s.allRead {
		return true
	}
	for _, root := range s.readRoots {
		if insideDir(target, root) {
			return true
		}
	}
	return false
}

func (s *PermissionSet) allowedWrite(target string) bool {
	if insideDir(target, s.dir) || s.allWrite {
		return true
	}
	for _, root := range s.writeRoots {
		if insideDir(target, root) {
			return true
		}
	}
	return false
}

// checkFS resolves a target path and reports the permission it would need.
func (s *PermissionSet) checkFS(path, action string, write bool) (string, *PermissionError) {
	target := s.resolve(path)
	if write {
		if !s.allowedWrite(target) {
			need := "fs.write:" + filepath.ToSlash(s.dir)
			if len(s.writeRoots) > 0 && !s.allWrite {
				need = "fs.write:" + filepath.ToSlash(s.writeRoots[0])
			}
			return "", &PermissionError{Plugin: s.plugin, Permission: need, Action: action + " " + path}
		}
		return target, nil
	}
	if !s.allowedRead(target) {
		need := "fs.read:" + filepath.ToSlash(s.dir)
		if len(s.readRoots) > 0 && !s.allRead {
			need = "fs.read:" + filepath.ToSlash(s.readRoots[0])
		}
		return "", &PermissionError{Plugin: s.plugin, Permission: need, Action: action + " " + path}
	}
	return target, nil
}

// cleanPath returns an absolute, symlink-resolved path where the target or
// its parent exists, so a link cannot step outside a permitted folder.
func cleanPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if eval, err := filepath.EvalSymlinks(abs); err == nil {
		return eval
	}
	if eval, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(eval, filepath.Base(abs))
	}
	return filepath.Clean(abs)
}

func insideDir(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
