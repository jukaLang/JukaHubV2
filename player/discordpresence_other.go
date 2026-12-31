//go:build !windows

package main

// discordpresence_other.go — Discord's per-user IPC socket on Linux and
// macOS. The runtime directory comes first, then the shared temporary folder;
// a Flatpak Discord uses the per-app runtime mount, which is included too.

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
)

var discordIPCPaths = func() []string {
	roots := []string{}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		roots = append(roots, dir)
	}
	roots = append(roots, os.TempDir(), "/tmp")
	if flatpak := os.Getenv("XDG_RUNTIME_DIR"); flatpak != "" {
		roots = append(roots, filepath.Join(flatpak, "app", "com.discordapp.Discord"))
	}
	seen := make(map[string]bool)
	paths := make([]string, 0, len(roots)*10)
	for _, root := range roots {
		for i := 0; i < 10; i++ {
			path := filepath.Join(root, fmt.Sprintf("discord-ipc-%d", i))
			if !seen[path] {
				seen[path] = true
				paths = append(paths, path)
			}
		}
	}
	return paths
}

var dialDiscordIPC = func(address string) (discordConn, error) {
	conn, err := net.DialTimeout("unix", address, discordTimeout)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	return conn, nil
}
