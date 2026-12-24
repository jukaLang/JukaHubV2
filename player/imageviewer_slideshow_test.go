package main

// imageviewer_slideshow_test.go — the screenshot gallery's slideshow order,
// timing, wrapping and organizer list.

import (
	"reflect"
	"testing"
	"time"
)

func TestImgvSlideshowPaths(t *testing.T) {
	paths := []string{"a.png", "b.png", "c.png", "d.png", "e.png", "f.png", "g.png", "h.png"}

	same := imgvSlideshowPaths(paths, false, 1)
	if !reflect.DeepEqual(same, paths) {
		t.Fatalf("unshuffled slideshow order = %v, want %v", same, paths)
	}

	shuffled := imgvSlideshowPaths(paths, true, 1)
	if len(shuffled) != len(paths) {
		t.Fatalf("shuffled slideshow has %d paths, want %d", len(shuffled), len(paths))
	}
	if reflect.DeepEqual(shuffled, paths) {
		t.Fatalf("shuffled slideshow kept the original order: %v", shuffled)
	}
	counts := make(map[string]int, len(paths))
	for _, p := range shuffled {
		counts[p]++
	}
	for _, p := range paths {
		if counts[p] != 1 {
			t.Fatalf("shuffled slideshow has %q %d times, want once", p, counts[p])
		}
	}
	if !reflect.DeepEqual(paths, []string{"a.png", "b.png", "c.png", "d.png", "e.png", "f.png", "g.png", "h.png"}) {
		t.Fatalf("shuffling changed the caller's list: %v", paths)
	}

	single := imgvSlideshowPaths([]string{"only.png"}, true, 1)
	if !reflect.DeepEqual(single, []string{"only.png"}) {
		t.Fatalf("one-picture shuffle = %v, want the picture unchanged", single)
	}
}

func TestImageViewerNextIndexWraps(t *testing.T) {
	cases := []struct {
		index, delta, n, want int
	}{
		{0, 1, 3, 1},
		{2, 1, 3, 0},
		{0, -1, 3, 2},
		{1, 5, 3, 0},
		{-1, 1, 3, 1},
		{0, 1, 0, -1},
	}
	for _, tc := range cases {
		if got := imageViewerNextIndex(tc.index, tc.delta, tc.n); got != tc.want {
			t.Errorf("imageViewerNextIndex(%d, %d, %d) = %d, want %d", tc.index, tc.delta, tc.n, got, tc.want)
		}
	}
}

func TestImgvSlideshowDueAndTick(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	if imgvSlideshowDue(time.Time{}, now) {
		t.Fatal("a zero next time read as due")
	}
	if imgvSlideshowDue(now.Add(time.Second), now) {
		t.Fatal("a future next time read as due")
	}
	if !imgvSlideshowDue(now, now) {
		t.Fatal("the due moment did not read as due")
	}

	oldState, oldFiles, oldAdvance := imgvSlideshow, imageViewerFiles, imgvSlideshowAdvanceFn
	defer func() {
		imgvSlideshow, imageViewerFiles, imgvSlideshowAdvanceFn = oldState, oldFiles, oldAdvance
	}()

	advanced := 0
	imgvSlideshowAdvanceFn = func() { advanced++ }

	// One picture: the timer moves on, but no advance happens.
	imageViewerFiles = []string{"only.png"}
	imgvSlideshow = imgvSlideshowState{on: true, next: now}
	if imgvSlideshowTick(now.Add(-time.Second)) {
		t.Fatal("slideshow advanced before its time")
	}
	if imgvSlideshowTick(now) {
		t.Fatal("a one-picture slideshow advanced")
	}
	if advanced != 0 {
		t.Fatalf("one-picture slideshow called advance %d times", advanced)
	}
	if got, want := imgvSlideshow.next, now.Add(4*time.Second); !got.Equal(want) {
		t.Fatalf("next advance = %v, want %v", got, want)
	}
	if imgvSlideshowTick(now.Add(3 * time.Second)) {
		t.Fatal("slideshow advanced again before the new interval")
	}

	// Two pictures: each due tick advances once and resets the interval.
	imageViewerFiles = []string{"a.png", "b.png"}
	imgvSlideshow = imgvSlideshowState{on: true, shuffle: true, next: now}
	if !imgvSlideshowTick(now) {
		t.Fatal("a two-picture slideshow did not advance when due")
	}
	if advanced != 1 {
		t.Fatalf("two-picture slideshow advanced %d times, want 1", advanced)
	}
	if got, want := imgvSlideshow.next, now.Add(4*time.Second); !got.Equal(want) {
		t.Fatalf("next advance after a move = %v, want %v", got, want)
	}
	if imgvSlideshowTick(now.Add(2*time.Second)) || advanced != 1 {
		t.Fatal("a two-picture slideshow advanced before the next interval")
	}
	if !imgvSlideshowTick(now.Add(4*time.Second)) || advanced != 2 {
		t.Fatal("a two-picture slideshow did not advance at the next interval")
	}

	imgvSlideshow = imgvSlideshowState{on: false, next: now}
	if imgvSlideshowTick(now) {
		t.Fatal("a stopped slideshow advanced")
	}
	if imgvSlideshowStart(nil, false) || imgvSlideshowStart([]string{"  ", ""}, true) {
		t.Fatal("an empty slideshow started")
	}
}

func TestCaptureOrganizerSlideshowPaths(t *testing.T) {
	old := captureOrganizer.data.pictures
	defer func() { captureOrganizer.data.pictures = old }()
	captureOrganizer.data.pictures = []capturePicture{
		{path: "/shots/alpha-2.png", group: "Alpha"},
		{path: "/shots/alpha-1.png", group: "Alpha"},
		{path: "/shots/beta-1.png", group: "Beta"},
	}
	got := captureOrganizerSlideshowPaths()
	want := []string{"/shots/alpha-2.png", "/shots/alpha-1.png", "/shots/beta-1.png"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("slideshow paths = %v, want %v", got, want)
	}
}
