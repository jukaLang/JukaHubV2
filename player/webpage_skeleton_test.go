package main

// webpage_skeleton_test.go covers the loading placeholders a page ships for the
// cards its scripts would fill. Yahoo's front page parks a row of shimmer boxes
// above its hero; with scripts on they are replaced, with the server's page
// they stayed as a grey strip and the hole where the stories would be.

import (
	"strings"
	"testing"
)

func TestWebRemoveAdsCutsLoadingSkeletons(t *testing.T) {
	page := `<html><body>` +
		`<div class="results">` +
		`<div class="aspect-[3/2] bg-tertiary shimmer_shimmer__GgM0s" style="height:180px"></div>` +
		`<div class="h-[9.25rem] shimmer_shimmer__GgM0s"></div>` +
		`</div>` +
		`<p class="skeleton-note">Skeleton is a real word here.</p>` +
		`<div class="shimmer_shimmer__x">Real text lives here.</div>` +
		`</body></html>`
	cleaned, ads := webRemoveAds(page, "https://example.com/")
	if ads != 0 {
		t.Errorf("a loading skeleton was counted as an ad: %d", ads)
	}
	if strings.Contains(cleaned, "shimmer_shimmer__GgM0s") {
		t.Errorf("the shimmer skeletons survived:\n%s", cleaned)
	}
	if strings.Contains(cleaned, `class="results"`) {
		t.Errorf("the box that held only skeletons survived:\n%s", cleaned)
	}
	if !strings.Contains(cleaned, "Skeleton is a real word here.") {
		t.Errorf("a paragraph that only mentions a skeleton was cut:\n%s", cleaned)
	}
	if !strings.Contains(cleaned, "Real text lives here.") {
		t.Errorf("a shimmer-named box with real text was cut:\n%s", cleaned)
	}
}
