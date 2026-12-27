package main

// homesearch_qs_test.go — Quick Settings rows as Home search hits, each
// opening the panel on that row.

import (
	"strings"
	"testing"
)

func TestHomeSearchQSScreens(t *testing.T) {
	prev := qs
	prevLay := qsLay
	t.Cleanup(func() {
		qs = prev
		qsLay = prevLay
	})
	qs = qsState{
		toggles: []qsToggle{{Label: "Quiet Mode", Action: qsActionQuiet, Available: true}},
		sliders: []qsSlider{{Label: "Volume", Action: "volume", Available: true}},
		cycles:  make([]qsCycle, qsCycleRowAutoOff+1),
	}
	qs.cycles[qsCycleRowSleepTimer].Label = "Sleep timer"

	screens := homeSearchQSScreens()
	find := func(title string) (homeSearchScreen, bool) {
		for _, s := range screens {
			if s.title == title {
				return s, true
			}
		}
		return homeSearchScreen{}, false
	}

	vol, ok := find("Volume")
	if !ok || vol.where != "Quick Settings" || vol.action == nil {
		t.Fatalf("volume hit = %+v, ok=%v", vol, ok)
	}
	if !strings.Contains(vol.keys, "sound") {
		t.Fatalf("volume keys = %q, want its search words", vol.keys)
	}
	quiet, ok := find("Quiet Mode")
	if !ok {
		t.Fatal("Quiet Mode hit missing")
	}
	if !strings.Contains(quiet.keys, "night") {
		t.Fatalf("Quiet Mode keys = %q, want night", quiet.keys)
	}
	sleep, ok := find("Sleep timer")
	if !ok || !strings.Contains(sleep.keys, "bedtime") {
		t.Fatalf("Sleep timer hit = %+v, ok=%v", sleep, ok)
	}

	// With the panel open, focusing a search hit moves the cursor to that row.
	qs.open = true
	qsLay.slots = []qsSlot{{ID: "wifi"}, {ID: "volume"}, {ID: "brightness"}}
	qs.cursor = 0
	qsOpenRowFocus("volume")
	if qs.cursor != 1 {
		t.Fatalf("focused cursor = %d, want 1", qs.cursor)
	}
	// A row the layout does not show leaves the focus where it was.
	qsOpenRowFocus("missing")
	if qs.cursor != 1 {
		t.Fatalf("missing row moved cursor to %d, want 1", qs.cursor)
	}
}
