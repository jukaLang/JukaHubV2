package main

// cardspace_test.go — the nearly full card guard: when it warns, when it
// stops warning, and what the warning says. No card is read here.

import (
	"strings"
	"testing"
)

func TestCardSpaceWarnsOnceOnACrossing(t *testing.T) {
	const mb = int64(1 << 20)

	// A full card warns once.
	if warn, clear := cardSpaceAction(20*mb, true, false); !warn || clear {
		t.Fatalf("low card: warn=%v clear=%v, want warn only", warn, clear)
	}
	// Already warned: it does not warn again.
	if warn, clear := cardSpaceAction(20*mb, true, true); warn || clear {
		t.Fatalf("low card already warned: warn=%v clear=%v", warn, clear)
	}
	// Between the floor and the arming point: still quiet.
	if warn, clear := cardSpaceAction(150*mb, true, true); warn || clear {
		t.Fatalf("mid card: warn=%v clear=%v, want neither", warn, clear)
	}
	// Room is back: the guard arms for the next crossing.
	if warn, clear := cardSpaceAction(300*mb, true, true); warn || !clear {
		t.Fatalf("card has room: warn=%v clear=%v, want clear only", warn, clear)
	}
	// An unknown or zero reading never warns: Windows has no statfs.
	if warn, _ := cardSpaceAction(0, false, false); warn {
		t.Fatal("an unknown reading warned")
	}
	if warn, _ := cardSpaceAction(0, true, false); warn {
		t.Fatal("a zero reading warned")
	}
}

func TestCardSpaceNoticeNamesSpaceAndTheWayOut(t *testing.T) {
	got := cardSpaceNotice(96 << 20)
	for _, want := range []string{"96.0 MB", "downloads paused", "box art", "thumbnails", "update prefetch", "Files"} {
		if !strings.Contains(got, want) {
			t.Fatalf("notice %q lacks %q", got, want)
		}
	}
}

// The guard stops the background writers with the download queue, and lets
// them run again only after the card has room (cardspace.go).
func TestCardSpaceStopsAndResumesTheBackgroundWriters(t *testing.T) {
	cardSpaceWritersStopped.Store(false)
	t.Cleanup(func() { cardSpaceWritersStopped.Store(false) })
	if cardSpaceWritersSwitch(true, false) != true || !cardWritersStopped() {
		t.Fatal("a low card did not stop the background writers")
	}
	if cardSpaceWritersSwitch(false, false) != true || !cardWritersStopped() {
		t.Fatal("a repeated warning resumed the writers")
	}
	if cardSpaceWritersSwitch(false, true) != false || cardWritersStopped() {
		t.Fatal("room on the card did not resume the background writers")
	}
}
