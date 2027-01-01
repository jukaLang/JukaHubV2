package main

import (
	"strconv"
	"testing"
	"time"
)

// Hosting, joining by the shown invite, sharing a queue and playback, and
// leaving, over a real listener.
func TestWatchPartyGuestFollowsTheHost(t *testing.T) {
	room, hostID := newPartyRoom("Host", "Host")
	srv := newPartyServer(room)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	defer partyLeaveSession()

	invite := "127.0.0.1:" + strconv.Itoa(srv.Port()) + " " + room.Code()
	if err := partyJoin(invite, "Guest"); err != nil {
		t.Fatal(err)
	}
	partySession.mu.Lock()
	guest := partySession.client
	partySession.mu.Unlock()

	if _, err := guest.Queue("https://example.com/a.mp4", "A"); err != nil {
		t.Fatal(err)
	}
	if _, err := guest.Select(0); err != nil {
		t.Fatal(err)
	}
	if err := room.SetPlayback(hostID, "https://example.com/a.mp4", "A", 12, true); err != nil {
		t.Fatal(err)
	}
	if !guest.Poll(1) {
		t.Fatal("poll did not run")
	}
	snap, _, ok := guest.Snapshot()
	if !ok || guest.Err() != "" {
		t.Fatalf("poll: ok=%v err=%q", ok, guest.Err())
	}
	if len(snap.Members) != 2 || len(snap.Queue) != 1 || !snap.Playback.Playing || snap.Playback.Position < 12 {
		t.Fatalf("guest sees %d members, %d queued, playback %+v", len(snap.Members), len(snap.Queue), snap.Playback)
	}

	partyLeaveSession() // the goodbye is sent in the background
	deadline := time.Now().Add(3 * time.Second)
	for len(room.Snapshot().Members) != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("members after the guest left: %d", len(room.Snapshot().Members))
		}
		time.Sleep(20 * time.Millisecond)
	}
}
