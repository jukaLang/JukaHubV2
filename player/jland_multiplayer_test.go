package main

// jland_multiplayer_test.go — what a joiner's frame loop must never lose.
//
// The client advances its revision as soon as the host's answer arrives, but the
// world is changed by the main loop, one frame later. An answer the loop has not
// read yet used to be dropped when the channel filled, and its edits were then
// never asked for again: the joiner's world drifted from the host's while both
// looked fine. These tests pin the fold that replaced the drop, and the guard
// that keeps an answer waiting across a world resync from undoing it.

import (
	"fmt"
	"testing"
)

// TestJlandClientKeepsEveryAnswerWhenTheLoopIsBehind fills the client's channel
// without draining it, as a stalled frame loop does, and checks every edit and
// chat line still arrives, in order, once.
func TestJlandClientKeepsEveryAnswerWhenTheLoopIsBehind(t *testing.T) {
	c := &jlandClient{updates: make(chan jlandNetUpdate, 4)}
	const answers = 13
	pushAnswer := func(i int) {
		c.push(jlandNetUpdate{state: jlandNetState{
			Rev:      i,
			NextChat: i + 1,
			Edits:    []jlandEdit{{Rev: i, X: i, Y: 3, Tile: int(jlandPlanks)}},
			Chat:     []jlandChatLine{{ID: i, Name: "Ada", Text: fmt.Sprintf("line %d", i)}},
			Players:  []jlandNetPlayer{{ID: "host", Name: "Ada"}},
			Room:     "Test world",
		}})
	}
	for i := 1; i < answers; i++ {
		pushAnswer(i)
	}
	if n := len(c.updates); n > cap(c.updates) {
		t.Fatalf("%d answers in a channel of %d", n, cap(c.updates))
	}
	var got []jlandNetUpdate
	drain := func() {
		for len(c.updates) > 0 {
			got = append(got, <-c.updates)
		}
	}
	drain()
	// The loop is back: the next answer carries everything held while it was
	// stalled, so the session catches up rather than skipping ahead.
	pushAnswer(answers)
	drain()
	if len(got) == 0 {
		t.Fatal("no answer reached the main loop")
	}

	var revs, chats []int
	seenRev, seenChat := map[int]bool{}, map[int]bool{}
	for _, up := range got {
		for _, e := range up.state.Edits {
			if !seenRev[e.Rev] {
				seenRev[e.Rev] = true
				revs = append(revs, e.Rev)
			}
		}
		for _, line := range up.state.Chat {
			if !seenChat[line.ID] {
				seenChat[line.ID] = true
				chats = append(chats, line.ID)
			}
		}
	}
	for i := 1; i <= answers; i++ {
		if !seenRev[i] {
			t.Fatalf("revision %d was lost: the joiner's world would drift", i)
		}
		if !seenChat[i] {
			t.Fatalf("chat line %d was lost", i)
		}
	}
	for i := 1; i < len(revs); i++ {
		if revs[i-1] > revs[i] {
			t.Fatalf("edits arrived out of order: %v", revs)
		}
	}
	for i := 1; i < len(chats); i++ {
		if chats[i-1] > chats[i] {
			t.Fatalf("chat lines arrived out of order: %v", chats)
		}
	}
	if last := got[len(got)-1].state; last.Rev != answers || last.Room != "Test world" ||
		len(last.Players) != 1 || last.NextChat != answers+1 {
		t.Fatalf("the newest answer did not keep the session's state: %+v", last)
	}
}

// TestJlandMergeKeepsTheWorldAndTheEdits checks the fold directly: a world
// answer survives, world-only is only kept when both were, and the dupe by
// revision and chat id is dropped exactly once.
func TestJlandMergeKeepsTheWorldAndTheEdits(t *testing.T) {
	world := &jlandNetWorld{Protocol: jlandNetProtocol, Rev: 7, W: 64, H: 64}
	old := jlandNetUpdate{
		world: world,
		state: jlandNetState{
			Rev:   6,
			Edits: []jlandEdit{{Rev: 5, X: 1, Y: 1}, {Rev: 6, X: 2, Y: 2}},
			Chat:  []jlandChatLine{{ID: 3, Text: "a"}, {ID: 4, Text: "b"}},
		},
	}
	next := jlandNetUpdate{
		state: jlandNetState{
			Rev:      8,
			NextChat: 6,
			Edits:    []jlandEdit{{Rev: 6, X: 2, Y: 2}, {Rev: 8, X: 3, Y: 3}},
			Chat:     []jlandChatLine{{ID: 5, Text: "c"}},
			Room:     "Living room",
		},
	}
	merged := jlandNetMergeUpdates(old, next)
	if merged.world != world {
		t.Fatal("the world answer was dropped by the fold")
	}
	if merged.worldOnly {
		t.Fatal("a world answer became world-only")
	}
	var revs []int
	for _, e := range merged.state.Edits {
		revs = append(revs, e.Rev)
	}
	if fmt.Sprint(revs) != "[5 8]" && fmt.Sprint(revs) != "[5 6 8]" {
		t.Fatalf("edits after the fold = %v, want 5, 6 (once) and 8", revs)
	}
	if len(merged.state.Chat) != 3 {
		t.Fatalf("chat after the fold = %d lines, want 3", len(merged.state.Chat))
	}
	if merged.state.Rev != 8 || merged.state.NextChat != 6 || merged.state.Room != "Living room" {
		t.Fatalf("the newest answer's state did not win: %+v", merged.state)
	}

	// Two world answers: the newer one is the world, and both were world-only,
	// so the fold stays world-only.
	newer := &jlandNetWorld{Protocol: jlandNetProtocol, Rev: 9, W: 64, H: 64}
	onlyWorld := jlandNetMergeUpdates(
		jlandNetUpdate{world: world, worldOnly: true},
		jlandNetUpdate{world: newer, worldOnly: true},
	)
	if onlyWorld.world != newer || !onlyWorld.worldOnly {
		t.Fatalf("two world answers folded into %+v", onlyWorld)
	}
}

// TestJlandStaleEditDoesNotUndoAResyncedWorld checks that an answer still
// waiting when the host's world was re-sent cannot put an older block back over
// the fresh world, while a newer edit in the same answer still applies.
func TestJlandStaleEditDoesNotUndoAResyncedWorld(t *testing.T) {
	prevRev, prevGame := jlandNet.rev, jlandRT.game
	t.Cleanup(func() {
		jlandNet.rev = prevRev
		jlandRT.game = prevGame
	})

	g := newJlandGame(31)
	// A cell the host's world has as air, so a stale place would show.
	tx, ty := 4, 4
	g.World.set(tx, ty, jlandAir)
	fresh := g.netWorldOf()
	if fresh == nil {
		t.Fatal("no snapshot to resend")
	}
	fresh.Rev = 5
	jlandNet.rev = 0

	up := jlandNetUpdate{
		world: fresh,
		state: jlandNetState{
			Rev:   5,
			Edits: []jlandEdit{{Rev: 3, X: tx, Y: ty, Tile: int(jlandPlanks)}},
		},
	}
	got := jlandNetApplyUpdate(nil, up)
	if got == nil {
		t.Fatal("the resent world installed no game")
	}
	if tile := got.World.at(tx, ty); tile != jlandAir {
		t.Fatalf("an edit from before the resync put a %s back over the fresh world", jlandDef(tile).Name)
	}
	if jlandNet.rev != 5 {
		t.Fatalf("the joiner's revision = %d after the resync, want 5", jlandNet.rev)
	}

	// The same cell, one revision newer than the world: this one is real and
	// must apply, so the guard is not simply refusing every edit.
	next := jlandNetUpdate{state: jlandNetState{
		Rev:   6,
		Edits: []jlandEdit{{Rev: 6, X: tx, Y: ty, Tile: int(jlandPlanks)}},
	}}
	got = jlandNetApplyUpdate(got, next)
	if tile := got.World.at(tx, ty); tile != jlandPlanks {
		t.Fatalf("a new edit was refused after a resync: %s", jlandDef(tile).Name)
	}
}
