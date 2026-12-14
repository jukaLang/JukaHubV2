package main

// cardspace.go — the guard for a card that is nearly full while JukaHub runs.
//
// bootchecks.go warns once at boot, and each install and download checks its
// own space before it starts. Nothing watched the card afterwards: a queue
// that keeps downloading, a recording, or a save could take the last free
// space while the user is on another screen, and a card with no room left is
// where writes turn slow and the device seems to freeze.
//
// cardSpaceTick runs once a second from widgetsTick (the same place as the SD
// health guardrail). A reading is taken at most every 30 seconds, off the main
// thread, because a stalled card must not stall a frame. Below the floor the
// download queue is paused and the background writers JukaHub owns are stopped
// too — automatic box art, the thumbnail caches and the update prefetch, each
// of which checks cardWritersStopped — and a warning names the free space,
// what stopped and what to do. It warns once per crossing, and arms again only
// after the card has real room back; the writers then resume by themselves.
//
// A stalled main loop is stallwatch.go's job, not this file's: it stamps every
// pass through the loop, the parked game loop included.

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// cardSpaceFloorBytes is the free space under which JukaHub stops what it
	// can stop writing: a queue entry has its own 64 MB floor, so pausing here
	// leaves room for a save or a report to land.
	cardSpaceFloorBytes = 96 << 20
	// cardSpaceClearBytes is the free space at which the guard arms again.
	// The gap stops a card hovering at the floor from warning every minute.
	cardSpaceClearBytes = 192 << 20
	// cardSpaceSampleEvery spaces the readings: statfs is cheap, but on a
	// nearly full card it can wait, so it never runs per frame.
	cardSpaceSampleEvery = 30 * time.Second
)

var cardSpace struct {
	mu       sync.Mutex
	free     int64
	known    bool
	at       time.Time
	sampling bool
}

// cardSpaceWarned is true while the card is under the floor and the user has
// been told about this crossing.
var cardSpaceWarned atomic.Bool

// cardSpaceWritersStopped is true while the card is under the floor: every
// background writer asks cardWritersStopped before it writes. It is cleared
// when the card has room again, and the writers resume on their own.
var cardSpaceWritersStopped atomic.Bool

// cardWritersStopped reports whether a background writer must not write now.
// Cheap and safe from any goroutine.
func cardWritersStopped() bool { return cardSpaceWritersStopped.Load() }

// cardSpaceWritersSwitch applies the guard's decision to those writers and
// says in the log that they stopped or started again. Returns the new state.
func cardSpaceWritersSwitch(warn, clear bool) bool {
	if warn && !cardSpaceWritersStopped.Swap(true) {
		logInfo("card", "card space low: box art, thumbnails and update prefetch stopped")
	}
	if clear && cardSpaceWritersStopped.Swap(false) {
		logInfo("card", "card space is back: box art, thumbnails and update prefetch resume")
	}
	return cardSpaceWritersStopped.Load()
}

// cardSpaceHomeWasLow is the last Home tile state, so a change can rebuild the
// Tabs Home's page.
var cardSpaceHomeWasLow atomic.Bool

// cardSpaceWritersShown is the writers' state the Tabs Home was last built
// with: the pause it shows must follow the guard, not only the free space.
var cardSpaceWritersShown atomic.Bool

// cardSpaceAction is the rule cardSpaceTick applies, kept pure for the test:
// warn once on a crossing, and arm again only once the card has room back.
func cardSpaceAction(free int64, known, warned bool) (warn, clear bool) {
	if !known || free <= 0 {
		return false, false
	}
	if free < cardSpaceFloorBytes {
		return !warned, false
	}
	if warned && free >= cardSpaceClearBytes {
		return false, true
	}
	return false, false
}

// cardSpaceNotice is the warning: the free space, what was stopped, and what
// the user can do about it.
func cardSpaceNotice(free int64) string {
	return "The card has only " + formatBytes(uint64(free)) +
		" free — downloads paused, box art, thumbnails and update prefetch stopped. " +
		"Free space in Files, then start the downloads again."
}

// cardSpaceSample asks for a fresh reading when the last one is old. The read
// runs on its own goroutine; cardSpaceReading stays cheap for the frame.
func cardSpaceSample() {
	cardSpace.mu.Lock()
	if cardSpace.sampling || time.Since(cardSpace.at) < cardSpaceSampleEvery {
		cardSpace.mu.Unlock()
		return
	}
	cardSpace.sampling = true
	cardSpace.mu.Unlock()
	go func() {
		free, err := freeBytes(".")
		cardSpace.mu.Lock()
		if err == nil && free > 0 {
			cardSpace.free, cardSpace.known = free, true
		}
		cardSpace.at = time.Now()
		cardSpace.sampling = false
		cardSpace.mu.Unlock()
	}()
}

// cardSpaceReading is the last reading, if there is one.
func cardSpaceReading() (int64, bool) {
	cardSpace.mu.Lock()
	defer cardSpace.mu.Unlock()
	return cardSpace.free, cardSpace.known
}

// cardSpaceTick is the once-a-second guard: it pauses the queue and warns
// when the card has no room left for what comes next.
func cardSpaceTick() {
	cardSpaceSample()
	free, known := cardSpaceReading()
	// The Tabs Home only rebuilds when its content generation moves: a card
	// that crossed the line must not wait for another change to show it.
	if cardSpaceHomeWasLow.Swap(cardSpaceHomeLow(free, known)) != cardSpaceHomeLow(free, known) {
		homeTabsTouch()
	}
	warn, clear := cardSpaceAction(free, known, cardSpaceWarned.Load())
	cardSpaceWritersSwitch(warn, clear)
	// The pause is shown on Home (the card space row and tile) and in Problems:
	// a crossing rebuilds the page, so it does not wait for another change.
	if stopped := cardWritersStopped(); cardSpaceWritersShown.Swap(stopped) != stopped {
		homeTabsTouch()
	}
	if clear {
		cardSpaceWarned.Store(false)
	}
	if !warn {
		return
	}
	// Let onboarding and a running game have the screen first; the next
	// second tries again and the reading is already there.
	if onboarding.active || gameScreenSuspended() {
		return
	}
	cardSpaceWarned.Store(true)
	if !downloadsPaused() {
		downloadSetPaused(true)
	}
	logInfo("card", "card space: %s free; the download queue is paused and the background writers are stopped", formatBytes(uint64(free)))
	showToast(cardSpaceNotice(free), ToastWarn())
}

// cardSpaceResample forgets the last reading so the next tick measures again.
// Emptying the trash calls it, so the Home tile can go as soon as it can.
func cardSpaceResample() {
	cardSpace.mu.Lock()
	cardSpace.at = time.Time{}
	cardSpace.mu.Unlock()
	cardSpaceSample()
}

// ── The Home tile ────────────────────────────────────────────────────────

// cardSpaceWidget is the widget name of Home's card space tile. It is not in
// the add sheet: Home adds it by itself only while the card is low.
const cardSpaceWidget = "cardspace"

// cardSpaceHomeTile is the tile the dynamic Home puts at the front while the
// card is low, and the test's way to check the rule. It is never stored, so
// it leaves Home on the rebuild after the card has room again.
func cardSpaceHomeTile(free int64, known, editing bool) (homeDynTile, bool) {
	if editing || !known || free <= 0 || free >= bootLowSpaceBytes {
		return homeDynTile{}, false
	}
	ref := homeTileWidgetPrefix + cardSpaceWidget
	return homeDynTile{
		ID: HomeFocusID(ref), Ref: ref, Kind: homeTileWidget,
		Size: homeTileSize{W: 2, H: 1},
	}, true
}

// cardSpaceHomeLow is the rule for Home's card space line and tile: a known
// reading below the level the boot warning already names.
func cardSpaceHomeLow(free int64, known bool) bool {
	return known && free > 0 && free < bootLowSpaceBytes
}

// cardSpaceLowNow reports whether the last reading is low enough for Home to
// show the tile. It asks for a reading when there is none yet and never waits.
func cardSpaceLowNow() bool {
	free, known := cardSpaceReading()
	if !known {
		cardSpaceSample()
		return false
	}
	return cardSpaceHomeLow(free, known)
}

// homeTabsCardSpaceRow is the Tabs Home's Main row while the card is low. The
// row is built only then, so the tab has no dead row when the card is fine.
func homeTabsCardSpaceRow() (homeTabItem, bool) {
	free, known := cardSpaceReading()
	if !known {
		cardSpaceSample()
		return homeTabItem{}, false
	}
	if !cardSpaceHomeLow(free, known) {
		return homeTabItem{}, false
	}
	return homeTabItem{
		Key: "x:cardspace", Title: "Card space",
		Sub:      cardSpaceRowSub(free, cardWritersStopped()),
		Glyph:    "disk",
		Activate: func(c *Config) { cardSpaceAskEmptyTrash(c) },
	}, true
}

// cardSpaceRowSub is the row's subtitle: the free space, and — while the guard
// has stopped them — that the background writers are paused, so the pause stays
// visible after the one-time warning.
func cardSpaceRowSub(free int64, writersStopped bool) string {
	sub := formatBytes(uint64(free)) + " free"
	if writersStopped {
		sub += " · background work paused"
	}
	return sub + " · empty the trash"
}

// cardSpaceTrashUse counts the trash's items and the bytes inside them. The
// items are the top level entries the user would see; the bytes include what
// is inside a folder, which is what emptying frees.
func cardSpaceTrashUse(dir string) (items int, bytes int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	for _, e := range entries {
		items++
		_ = filepath.Walk(filepath.Join(dir, e.Name()), func(_ string, info os.FileInfo, err error) error {
			if err == nil && info != nil && !info.IsDir() {
				bytes += info.Size()
			}
			return nil
		})
	}
	return items, bytes
}

// cardSpaceAskEmptyTrash is A on the Home tile. It names what is in the trash
// and what emptying frees, and only then deletes: this is the one Home tile
// whose action removes files for good.
func cardSpaceAskEmptyTrash(config *Config) {
	dir := feTrashDir(config)
	items, bytes := cardSpaceTrashUse(dir)
	if items == 0 {
		ShowToast("The trash is empty — there is nothing to free", ToastKindInfo)
		return
	}
	sub := pluralizeCount(items, "item", "items")
	if bytes > 0 {
		sub += " · " + formatBytes(uint64(bytes)) + " to free"
	}
	body := "The items in the trash are deleted for good. Games, saves and every other file on the card stay as they are."
	if bytes > 0 {
		body += "\n\nThis frees about " + formatBytes(uint64(bytes)) + "."
	}
	tbxOpenSheet(config, tbxSheetSpec{
		title: "Empty the trash?", subtitle: sub, icon: "trash", body: body,
		buttons: []tbxSheetButton{
			{label: "Cancel"},
			{label: "Empty trash", primary: true, run: func() {
				n, err := feEmptyTrash(config)
				if err != nil {
					ShowToast("Could not empty the trash: "+firstLine(err.Error()), ToastKindError)
					return
				}
				msg := "Trash emptied: " + pluralizeCount(n, "item", "items") + " removed"
				if bytes > 0 {
					msg += " · " + formatBytes(uint64(bytes)) + " freed"
				}
				ShowToast(msg, ToastKindSuccess)
				cardSpaceResample()
			}},
		},
	})
}
