package sdk

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// Store is a namespaced key-value store in the plugin's own folder. It needs
// no filesystem permission because it never leaves the plugin-owned directory.
type Store struct {
	plugin string
	dir    string
	path   string

	mu   sync.Mutex
	data map[string]string
}

// NewStore opens (and if needed creates) the store under pluginDir.
func NewStore(plugin, pluginDir string) (*Store, error) {
	dir := filepath.Join(pluginDir, ".sdk-data")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("sdk: storage dir: %w", err)
	}
	s := &Store{plugin: plugin, dir: dir, path: filepath.Join(dir, "store.json"), data: map[string]string{}}
	data, err := os.ReadFile(s.path)
	if err == nil && len(data) > 0 {
		if err := json.Unmarshal(data, &s.data); err != nil {
			return nil, fmt.Errorf("sdk: storage for %s is not valid JSON: %w", plugin, err)
		}
		if s.data == nil {
			s.data = map[string]string{}
		}
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

// Namespace returns the store's namespace (the plugin id).
func (s *Store) Namespace() string { return s.plugin }

// Dir returns the plugin-owned storage directory.
func (s *Store) Dir() string { return s.dir }

// Get returns a stored value. ok is false when the key is absent.
func (s *Store) Get(key string) (value string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok = s.data[key]
	return value, ok
}

// Set stores a value and writes the store atomically.
func (s *Store) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = value
	return s.saveLocked()
}

// Delete removes a key and writes the store atomically.
func (s *Store) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return s.saveLocked()
}

// Keys returns all keys, sorted.
func (s *Store) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.data))
	for k := range s.data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Clear removes all keys.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = map[string]string{}
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
