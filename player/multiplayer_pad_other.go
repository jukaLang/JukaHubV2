//go:build !linux

package main

// multiplayer_pad_other.go — no virtual gamepads outside Linux. A host on
// Windows or macOS still runs Netplay rooms (each person plays on their own
// device), and local-multiplayer rooms say that remote pads need a Linux host.

type multiplayerVirtualPad struct{}

func multiplayerPadsSupported() bool { return false }

func multiplayerPadsStart(client *multiplayerClient, seats []multiplayerSeat) {}

func multiplayerPadsStop() {}
