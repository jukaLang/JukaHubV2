package main

import (
	"math/rand"
	"strings"
	"time"
)

// imgvSlideshowState is the picture viewer's slideshow state.
type imgvSlideshowState struct {
	on      bool
	next    time.Time
	shuffle bool
}

var imgvSlideshow imgvSlideshowState

// imgvSlideshowAdvanceFn is called when the slideshow moves to the next picture.
var imgvSlideshowAdvanceFn func()

// imgvSlideshowPaths returns a (possibly shuffled) copy of paths. The input
// is never modified.
func imgvSlideshowPaths(paths []string, shuffle bool, seed int) []string {
	out := append([]string(nil), paths...)
	if !shuffle || len(out) < 2 {
		return out
	}
	r := rand.New(rand.NewSource(int64(seed)))
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	// Keep a shuffled result distinct from the input when possible.
	if len(out) > 1 && equalStringSlices(out, paths) {
		out[0], out[1] = out[1], out[0]
	}
	return out
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// imageViewerNextIndex wraps an index within n pictures.
func imageViewerNextIndex(index, delta, n int) int {
	if n <= 0 {
		return -1
	}
	if index < 0 {
		index = 0
	}
	next := (index + delta) % n
	if next < 0 {
		next += n
	}
	return next
}

// imgvSlideshowDue reports whether the slideshow should advance at now.
func imgvSlideshowDue(next, now time.Time) bool {
	if next.IsZero() {
		return false
	}
	return !now.Before(next)
}

// imgvSlideshowTick advances the slideshow when it is due. It reports whether
// an advance happened.
func imgvSlideshowTick(now time.Time) bool {
	if !imgvSlideshow.on {
		return false
	}
	if len(imageViewerFiles) <= 1 {
		if imgvSlideshowDue(imgvSlideshow.next, now) {
			imgvSlideshow.next = now.Add(4 * time.Second)
		}
		return false
	}
	if imgvSlideshowDue(imgvSlideshow.next, now) {
		if imgvSlideshowAdvanceFn != nil {
			imgvSlideshowAdvanceFn()
		}
		imgvSlideshow.next = now.Add(4 * time.Second)
		return true
	}
	return false
}

// imgvSlideshowStart starts a slideshow over paths. It reports false when
// there are no usable pictures.
func imgvSlideshowStart(paths []string, shuffle bool) bool {
	filtered := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p != "" {
			filtered = append(filtered, p)
		}
	}
	if len(filtered) == 0 {
		return false
	}
	if shuffle {
		filtered = imgvSlideshowPaths(filtered, true, 1)
	}
	imageViewerFiles = filtered
	imgvSlideshow = imgvSlideshowState{on: true, shuffle: shuffle, next: time.Now().Add(4 * time.Second)}
	return true
}

// captureOrganizerSlideshowPaths collects the capture organizer's pictures.
func captureOrganizerSlideshowPaths() []string {
	out := make([]string, 0, len(captureOrganizer.data.pictures))
	for _, p := range captureOrganizer.data.pictures {
		out = append(out, p.path)
	}
	return out
}
