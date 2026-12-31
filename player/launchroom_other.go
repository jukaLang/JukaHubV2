//go:build !linux

package main

// launchroom_other.go — no /proc and no servers of the handheld's here: the
// hand-over (launchroom.go) runs on TrimUI handhelds only, so none of this is
// reached.

import "time"

func launchRoomServersScan() ([]launchRoomServer, []string) { return nil, nil }

func launchRoomServersScanFor(force func(label string) bool) ([]launchRoomServer, []string) {
	return nil, nil
}

func launchRoomEndServers(servers []launchRoomServer) []string { return nil }

func launchRoomRunScriptText(text string, wait time.Duration) ([]string, error) { return nil, nil }

func launchRoomScriptSafe(p string) bool { return false }
