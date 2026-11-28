//go:build windows

package main

// discordpresence_windows.go — Discord's per-user IPC pipe on Windows.
// Named pipes are opened like files (\\.\pipe\name), so os.OpenFile is enough;
// only the deadline methods need adapting. The first live pipe wins, which
// matches how Discord picks the slot it runs in.

import (
	"fmt"
	"os"
	"time"
)

var discordIPCPaths = func() []string {
	paths := make([]string, 0, 10)
	for i := 0; i < 10; i++ {
		paths = append(paths, fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, i))
	}
	return paths
}

type discordPipe struct{ *os.File }

func (p discordPipe) SetDeadline(time.Time) error { return nil }

var dialDiscordIPC = func(address string) (discordConn, error) {
	f, err := os.OpenFile(address, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	return discordPipe{f}, nil
}
