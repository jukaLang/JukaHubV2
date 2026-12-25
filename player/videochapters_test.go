package main

// videochapters_test.go — the pure parts of the chapter feature: which chapter
// is playing, which one is next, what the sheet row says, and where the notches
// go on the track. The drawing and the presses read these, so a case here is
// one the player really sees.

import (
	"strings"
	"testing"
)

func testChapters() []ytChapter {
	return []ytChapter{{Start: 0, Title: "Intro"}, {Start: 60, Title: "Build"}, {Start: 300, Title: "Test"}}
}

// TestVideoChapterAt: the chapter playing follows the clock, its edges belong
// to the newer chapter, and the ends never leave the list. A list that starts
// after the video's start names no chapter before it.
func TestVideoChapterAt(t *testing.T) {
	late := []ytChapter{{Start: 120, Title: "Late start"}}
	cases := []struct {
		name string
		ch   []ytChapter
		sec  float64
		want string
		idx  int
	}{
		{"start", testChapters(), 0, "Intro", 0},
		{"before the next", testChapters(), 59.5, "Intro", 0},
		{"at the next", testChapters(), 60, "Build", 1},
		{"inside", testChapters(), 120, "Build", 1},
		{"at the last", testChapters(), 300, "Test", 2},
		{"past the end", testChapters(), 9000, "Test", 2},
		{"negative", testChapters(), -10, "Intro", 0},
		{"before a late first", late, 30, "", -1},
		{"at a late first", late, 120, "Late start", 0},
		{"none", nil, 10, "", -1},
	}
	for _, tc := range cases {
		ch, idx := videoChapterAt(tc.ch, tc.sec)
		if ch.Title != tc.want || idx != tc.idx {
			t.Errorf("%s: at %.1f = %q (idx %d), want %q (idx %d)", tc.name, tc.sec, ch.Title, idx, tc.want, tc.idx)
		}
	}
}

// TestVideoChapterNextStart: A goes to the next boundary, not past it, and a
// start at the video's end is not a target.
func TestVideoChapterNextStart(t *testing.T) {
	ch := testChapters()
	cases := []struct {
		sec      float64
		duration float64
		want     int
		ok       bool
	}{
		{0, 600, 1, true},
		{30, 600, 1, true},
		{59, 600, 1, true},
		{60.5, 600, 2, true},
		{299, 600, 2, true},
		{300, 600, 0, false},
		{3600, 600, 0, false},
		// The last chapter starts at the video's end: playing it is over.
		{0, 300, 1, true},
		{70, 300, 0, false},
	}
	for _, tc := range cases {
		idx, ok := videoChapterNextStart(ch, tc.sec, tc.duration)
		if ok != tc.ok || (ok && idx != tc.want) {
			t.Errorf("next after %.1f of %.0f = %d, %v; want %d, %v", tc.sec, tc.duration, idx, ok, tc.want, tc.ok)
		}
	}
	if _, ok := videoChapterNextStart(nil, 0, 600); ok {
		t.Error("an empty list has a next chapter")
	}
}

// TestVideoChapterLabel: the row names the chapter playing, says the count
// before a late first chapter or for a live stream, and says why there is no
// list.
func TestVideoChapterLabel(t *testing.T) {
	if got := videoChapterLabel(nil, ytLoading, 0, 600); !strings.Contains(got, "Loading") {
		t.Errorf("loading label = %q", got)
	}
	if got := videoChapterLabel(nil, ytFailed, 0, 600); !strings.Contains(got, "Unavailable") {
		t.Errorf("failed label = %q", got)
	}
	if got := videoChapterLabel(nil, ytLoaded, 0, 600); got != "Chapters: None" {
		t.Errorf("empty label = %q", got)
	}
	if got := videoChapterLabel(nil, ytNotAsked, 0, 600); !strings.Contains(got, "Not a YouTube video") {
		t.Errorf("non-YouTube label = %q", got)
	}
	if got := videoChapterLabel(testChapters(), ytLoaded, 70, 600); got != "Chapter: Build" {
		t.Errorf("chapter label = %q", got)
	}
	if got := videoChapterLabel(testChapters(), ytLoaded, 0, 0); got != "Chapters: Live" {
		t.Errorf("live label = %q", got)
	}
	late := []ytChapter{{Start: 120, Title: "Late start"}, {Start: 300, Title: "Next"}}
	if got := videoChapterLabel(late, ytLoaded, 10, 600); got != "Chapters: 2" {
		t.Errorf("before a late first label = %q", got)
	}
	unnamed := []ytChapter{{Start: 0, Title: ""}, {Start: 30, Title: ""}}
	if got := videoChapterLabel(unnamed, ytLoaded, 40, 90); got != "Chapters: 2 of 2" {
		t.Errorf("unnamed label = %q", got)
	}
}

// TestVideoChapterNote: the note says the position in the list and what the
// keys do, or why they cannot.
func TestVideoChapterNote(t *testing.T) {
	if got := videoChapterNote(testChapters(), ytLoaded, 70, 600); !strings.Contains(got, "Chapter 2 of 3") || !strings.Contains(got, "next") {
		t.Errorf("note = %q", got)
	}
	late := []ytChapter{{Start: 120, Title: "Late start"}, {Start: 300, Title: "Next"}}
	if got := videoChapterNote(late, ytLoaded, 10, 600); !strings.Contains(got, "first chapter starts") {
		t.Errorf("late-first note = %q", got)
	}
	if got := videoChapterNote(nil, ytLoaded, 0, 600); !strings.Contains(got, "no chapters") {
		t.Errorf("empty note = %q", got)
	}
	if got := videoChapterNote(testChapters(), ytLoaded, 0, 0); !strings.Contains(got, "Live") {
		t.Errorf("live note = %q", got)
	}
	if got := videoChapterNote(nil, ytLoading, 0, 600); !strings.Contains(got, "Reading") {
		t.Errorf("loading note = %q", got)
	}
}

// TestVideoChapterMarks: a notch skips the video's start, anything already
// played, the very end, and a start at the end.
func TestVideoChapterMarks(t *testing.T) {
	near := func(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }
	visible := func(chs []ytChapter, duration, played float64) []float64 {
		var out []float64
		for _, ch := range chs {
			if f, ok := videoChapterMarkVisible(ch, duration, played); ok {
				out = append(out, f)
			}
		}
		return out
	}
	ch := []ytChapter{{Start: 0}, {Start: 60}, {Start: 300}, {Start: 600}}
	got := visible(ch, 600, 0)
	if len(got) != 2 || !near(got[0], 0.1) || !near(got[1], 0.5) {
		t.Errorf("marks = %v, want [0.1 0.5]", got)
	}
	if got := visible(ch, 600, 0.2); len(got) != 1 || !near(got[0], 0.5) {
		t.Errorf("marks after 20%% = %v, want [0.5]", got)
	}
	if got := visible(ch, 600, 0.9); len(got) != 0 {
		t.Errorf("marks near the end = %v, want none", got)
	}
	if got := visible(ch, 0, 0); got != nil {
		t.Errorf("marks without a length = %v", got)
	}
	// A chapter that begins at the video's end gets no notch.
	if _, ok := videoChapterMarkVisible(ytChapter{Start: 600}, 600, 0); ok {
		t.Error("a chapter at the video's end drew a notch")
	}
}

// TestVideoChapterOverlayText: the line above the seek bar numbers the
// chapter and names it, and an unnamed marker still says where it is.
func TestVideoChapterOverlayText(t *testing.T) {
	if got := videoChapterOverlayText(1, " Build "); got != "Chapter 2 · Build" {
		t.Errorf("overlay text = %q", got)
	}
	if got := videoChapterOverlayText(0, ""); got != "Chapter 1" {
		t.Errorf("unnamed overlay text = %q", got)
	}
}

// TestVideoChapterToast: a press names the chapter it moved to.
func TestVideoChapterToast(t *testing.T) {
	if got := videoChapterToast(testChapters(), 1); got != "Chapter 2: Build" {
		t.Errorf("toast = %q", got)
	}
	unnamed := []ytChapter{{Start: 0}, {Start: 30}}
	if got := videoChapterToast(unnamed, 1); got != "Chapter 2" {
		t.Errorf("unnamed toast = %q", got)
	}
	if got := videoChapterToast(nil, 5); got != "Chapter" {
		t.Errorf("out-of-range toast = %q", got)
	}
}

// TestVideoChapterRowInTheSheet: the row sits after Repeat for a YouTube video,
// never on a file that is not one, and never on the Save offline page.
func TestVideoChapterRowInTheSheet(t *testing.T) {
	ids := videoSheetRowIDsFor(videoSheetMain, videoSheetContext{youtube: true})
	chapterAt, repeatAt, sponsorAt := -1, -1, -1
	for i, id := range ids {
		switch id {
		case vsRowChapter:
			chapterAt = i
		case vsRowRepeat:
			repeatAt = i
		case vsRowSponsor:
			sponsorAt = i
		}
	}
	if chapterAt < 0 {
		t.Fatalf("a YouTube video has no Chapters row: %v", ids)
	}
	if repeatAt < 0 || chapterAt != repeatAt+1 || sponsorAt != chapterAt+1 {
		t.Errorf("Chapters is at %d, not between Repeat at %d and Skip sponsors at %d", chapterAt, repeatAt, sponsorAt)
	}
	for _, id := range videoSheetRowIDsFor(videoSheetMain, videoSheetContext{local: true}) {
		if id == vsRowChapter {
			t.Fatal("a file that is not a YouTube video offers Chapters")
		}
	}
	for _, id := range videoSheetRowIDsFor(videoSheetSave, videoSheetContext{youtube: true}) {
		if id == vsRowChapter {
			t.Fatal("Chapters leaked onto the Save offline page")
		}
	}
	if _, ok := videoSheetRowDefaultValue(vsRowChapter); ok {
		t.Error("the Chapters row reports a default value")
	}
}

// TestVideoChapterRowSelected: Left/Right change chapters only while the
// Chapters row holds the ring on the settings page.
func TestVideoChapterRowSelected(t *testing.T) {
	rows := videoSheetRowIDsFor(videoSheetMain, videoSheetContext{youtube: true})
	for i, id := range rows {
		if got := videoChapterRowSelected(videoSheetMain, i, rows); got != (id == vsRowChapter) {
			t.Errorf("row %v selected: chapter-selected = %v", id, got)
		}
	}
	if videoChapterRowSelected(videoSheetSave, 0, rows) {
		t.Error("the Save offline page claims a chapter row")
	}
	if videoChapterRowSelected(videoSheetMain, -1, rows) || videoChapterRowSelected(videoSheetMain, len(rows), rows) {
		t.Error("a selection outside the list claims a chapter row")
	}
}
