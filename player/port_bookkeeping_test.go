package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestPortBookkeepingWaitsForDurableRecents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game-recents.json")
	started := make(chan struct{})
	release := make(chan struct{})
	writeErr := make(chan error, 1)
	done := portBookkeepingAsync(func() {
		close(started)
		<-release
		writeErr <- saveGameRecentsFile(path, []recentGame{{Path: "/roms/port.sh", Title: "Port"}})
	})
	<-started
	waitStarted := make(chan struct{})
	waitDone := make(chan struct{})
	go func() {
		close(waitStarted)
		portBookkeepingWait()
		close(waitDone)
	}()
	<-waitStarted
	select {
	case <-done:
		t.Fatal("the port could hand the screen back before recents were saved")
	case <-waitDone:
		t.Fatal("clean exit could finish before recents were saved")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("port bookkeeping did not finish")
	}
	if err := <-writeErr; err != nil {
		t.Fatalf("save recents: %v", err)
	}
	select {
	case <-waitDone:
	case <-time.After(5 * time.Second):
		t.Fatal("clean exit did not finish after the durable write")
	}
	if got := loadGameRecentsFile(path); len(got) != 1 || got[0].Path != "/roms/port.sh" {
		t.Fatalf("durable recents = %+v, want the launched port", got)
	}
}
