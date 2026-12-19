package main

// videosponsor_test.go — SponsorBlock's pure parts: the answer's shape, the
// segment a playback time falls in, the jump that joins touching segments,
// the switch's default, the skip ledger and the labels. Nothing here dials
// the network.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// TestVideoSponsorParseReadsTheCrowdsList: a hash-prefix answer comes back in
// playing order with the category folded to lower case; other videos in the
// same bucket, short stretches, non-skip actions and unknown categories are
// dropped rather than skipped to.
func TestVideoSponsorParseReadsTheCrowdsList(t *testing.T) {
	const id = "dQw4w9WgXcQ"
	body := []byte(`[
		{"videoID":"ZZZZZZZZZZZ","segments":[
			{"category":"sponsor","actionType":"skip","segment":[5,50]}
		]},
		{"videoID":"dQw4w9WgXcQ","segments":[
			{"category":"sponsor","actionType":"skip","segment":[30.5,75]},
			{"category":"Intro","actionType":"skip","segment":[0,12]},
			{"category":"outro","segment":[200,215]},
			{"category":"filler","actionType":"skip","segment":[120,125.5]},
			{"category":"sponsor","actionType":"mute","segment":[80,90]},
			{"category":"music_offtopic","actionType":"skip","segment":[100,110]},
			{"category":"filler","actionType":"skip","segment":[130,130.4]},
			{"category":"sponsor","actionType":"skip","segment":[10,10]},
			{"category":"sponsor","actionType":"skip","segment":[-5,3]},
			{"category":"sponsor","actionType":"skip","segment":[1]}
		]}
	]`)
	got := videoSponsorParse(body, id)
	if len(got) != 4 {
		t.Fatalf("segments = %+v, want 4", got)
	}
	if got[0].Category != "intro" || got[0].Start != 0 || got[0].End != 12 {
		t.Errorf("first segment = %+v, want the intro at 0-12", got[0])
	}
	if got[1].Category != "sponsor" || got[1].Start != 30.5 || got[1].End != 75 {
		t.Errorf("second segment = %+v", got[1])
	}
	if got[2].Category != "filler" || got[2].Start != 120 || got[2].End != 125.5 {
		t.Errorf("third segment = %+v", got[2])
	}
	if got[3].Category != "outro" || got[3].Start != 200 || got[3].End != 215 {
		t.Errorf("fourth segment = %+v", got[3])
	}
}

// TestVideoSponsorParseRefusesWhatIsNotAList: an error page, an empty body, a
// shape the endpoint does not send, another video's answer or a bad time is no
// segments, never a guess.
func TestVideoSponsorParseRefusesWhatIsNotAList(t *testing.T) {
	const id = "dQw4w9WgXcQ"
	for _, body := range []string{
		"", "not json", "<html></html>", "[]",
		`[{"segments":[{"category":"sponsor","segment":[0,12]}]}]`,
		`[{"videoID":"ZZZZZZZZZZZ","segments":[{"category":"sponsor","segment":[0,12]}]}]`,
	} {
		if got := videoSponsorParse([]byte(body), id); len(got) != 0 {
			t.Errorf("%q gave %+v", body, got)
		}
	}
	// A time that is not a number fails the whole answer, and the player
	// then simply does not skip anything on that video.
	bad := `[{"videoID":"dQw4w9WgXcQ","segments":[{"category":"sponsor","segment":["x",4]}]}]`
	if got := videoSponsorParse([]byte(bad), id); got != nil {
		t.Errorf("a bad time gave %+v", got)
	}
}

// TestVideoSponsorParseCapsTheList: a hand-edited or hostile answer cannot
// grow the list past videoSponsorMaxSegments.
func TestVideoSponsorParseCapsTheList(t *testing.T) {
	const id = "dQw4w9WgXcQ"
	var body strings.Builder
	body.WriteString(`[{"videoID":"` + id + `","segments":[`)
	for i := 0; i < videoSponsorMaxSegments+5; i++ {
		if i > 0 {
			body.WriteString(",")
		}
		fmt.Fprintf(&body, `{"category":"sponsor","actionType":"skip","segment":[%d,%d]}`, i*10, i*10+5)
	}
	body.WriteString(`]}]`)
	got := videoSponsorParse([]byte(body.String()), id)
	if len(got) != videoSponsorMaxSegments {
		t.Fatalf("segments = %d, want the cap %d", len(got), videoSponsorMaxSegments)
	}
}

// TestVideoSponsorAt: a time lands in the segment whose span holds it, the lead
// starts a skip a moment early, and a segment's end is past it (the skip lands
// after the segment, so the end must not skip again).
func TestVideoSponsorAt(t *testing.T) {
	segments := []videoSegment{
		{Start: 10, End: 20, Category: "sponsor"},
		{Start: 30, End: 40, Category: "intro"},
	}
	cases := []struct {
		at   float64
		want string
	}{
		{0, ""},
		{9.7, ""},
		{9.8, "sponsor"},
		{10, "sponsor"},
		{19.9, "sponsor"},
		{20, ""},
		{25, ""},
		{30, "intro"},
		{40, ""},
		{math.NaN(), ""},
	}
	for _, c := range cases {
		seg, ok := videoSponsorAt(segments, c.at)
		if c.want == "" {
			if ok {
				t.Errorf("%.1f s landed in %+v", c.at, seg)
			}
			continue
		}
		if !ok || seg.Category != c.want {
			t.Errorf("%.1f s = %+v, %v; want %s", c.at, seg, ok, c.want)
		}
	}
}

// TestVideoSponsorTargetJoinsTouchingSegments: a sponsor read that runs into
// the self-promotion and the subscribe reminder after it goes in one jump, an
// overlapping pair goes in one jump, and a segment more than videoSponsorJoinGap
// away starts its own.
func TestVideoSponsorTargetJoinsTouchingSegments(t *testing.T) {
	segments := []videoSegment{
		{Start: 0, End: 5, Category: "intro"},
		{Start: 10, End: 20, Category: "sponsor"},
		{Start: 20, End: 25, Category: "selfpromo"},
		{Start: 25.3, End: 30, Category: "interaction"},
		{Start: 30.6, End: 35, Category: "outro"},
		{Start: 40, End: 45, Category: "filler"},
		{Start: 44, End: 50, Category: "sponsor"},
	}
	cases := []struct {
		at         float64
		want       float64
		categories string
	}{
		{9.8, 30, "sponsor,selfpromo,interaction"},
		{14, 30, "sponsor,selfpromo,interaction"},
		{28, 30, "interaction"},
		{30.4, 35, "outro"},
		{41, 50, "filler,sponsor"},
	}
	for _, c := range cases {
		target, covered, ok := videoSponsorTarget(segments, c.at)
		if !ok {
			t.Errorf("%.1f s: no jump, want %.1f", c.at, c.want)
			continue
		}
		if target != c.want {
			t.Errorf("%.1f s: target = %.1f, want %.1f", c.at, target, c.want)
		}
		names := make([]string, len(covered))
		for i, seg := range covered {
			names[i] = seg.Category
		}
		if got := strings.Join(names, ","); got != c.categories {
			t.Errorf("%.1f s: covered = %s, want %s", c.at, got, c.categories)
		}
	}
	if _, covered, ok := videoSponsorTarget(segments, 6); ok || len(covered) != 0 {
		t.Errorf("the intro's end gave %+v, %v; want no jump", covered, ok)
	}
	if _, covered, ok := videoSponsorTarget(segments, 51); ok || len(covered) != 0 {
		t.Errorf("after the last segment gave %+v, %v; want no jump", covered, ok)
	}
}

// TestVideoSponsorTargetLeavesSmallLeftovers: jumping for the last half second
// of a stretch restarts the decoders for less than it saves, so it is left
// alone; a full second still jumps, and entering with the lead still jumps.
func TestVideoSponsorTargetLeavesSmallLeftovers(t *testing.T) {
	segments := []videoSegment{{Start: 10, End: 20, Category: "sponsor"}}
	for _, at := range []float64{19.01, 19.5, 19.99, 20, math.NaN()} {
		if target, covered, ok := videoSponsorTarget(segments, at); ok || target != 0 || len(covered) != 0 {
			t.Errorf("%.2f s: got target %.1f, %+v, %v; want no jump", at, target, covered, ok)
		}
	}
	if target, _, ok := videoSponsorTarget(segments, 19.0); !ok || target != 20 {
		t.Errorf("19.0 s: got target %.1f, %v; want 20, true", target, ok)
	}
	if target, covered, ok := videoSponsorTarget(segments, 9.8); !ok || target != 20 || len(covered) != 1 {
		t.Errorf("9.8 s: got target %.1f, %d covered, %v; want 20, 1, true", target, len(covered), ok)
	}
}

// TestVideoSponsorLabelNamesEachCategory: every category the player applies
// has its own words, and an unknown category is not invented.
func TestVideoSponsorLabelNamesEachCategory(t *testing.T) {
	want := map[string]string{
		"sponsor":        "sponsor",
		"selfpromo":      "self-promotion",
		"interaction":    "subscribe reminder",
		"intro":          "intro",
		"outro":          "outro",
		"preview":        "preview",
		"recap":          "recap",
		"filler":         "filler",
		"music_offtopic": "segment",
		"":               "segment",
	}
	for category, label := range want {
		if got := videoSponsorLabel(category); got != label {
			t.Errorf("%q = %q, want %q", category, got, label)
		}
	}
	for _, kind := range videoSponsorKinds {
		if !videoSponsorKnown(kind.id) {
			t.Errorf("%q is not reported as known", kind.id)
		}
		color := videoSponsorColor(kind.id)
		if color.R != kind.r || color.G != kind.g || color.B != kind.b || color.A != 255 {
			t.Errorf("%q colour = %+v, want %d,%d,%d,255", kind.id, color, kind.r, kind.g, kind.b)
		}
	}
	if color := videoSponsorColor("unknown"); color.R != 0 || color.G != 212 || color.B != 0 || color.A != 255 {
		t.Errorf("unknown category colour = %+v, want the sponsor green", color)
	}
}

// TestVideoSponsorCategoriesJSON: the request asks for every category the
// player applies, filler included and music_offtopic excluded.
func TestVideoSponsorCategoriesJSON(t *testing.T) {
	var ids []string
	if err := json.Unmarshal([]byte(videoSponsorCategoriesJSON()), &ids); err != nil {
		t.Fatalf("categories are not a JSON array: %v", err)
	}
	if len(ids) != len(videoSponsorKinds) {
		t.Fatalf("categories = %v, want %d entries", ids, len(videoSponsorKinds))
	}
	joined := "," + strings.Join(ids, ",") + ","
	for _, want := range []string{"sponsor", "selfpromo", "interaction", "intro", "outro", "preview", "recap", "filler"} {
		if !strings.Contains(joined, ","+want+",") {
			t.Errorf("categories %v lack %q", ids, want)
		}
	}
	if strings.Contains(joined, ",music_offtopic,") || strings.Contains(joined, ",poi_highlight,") {
		t.Errorf("categories %v include one the player must not cut", ids)
	}
}

// TestVideoSponsorEnabledIn: the switch is on until it is set off, and a value
// it cannot read keeps it on rather than silently cutting the feature.
func TestVideoSponsorEnabledIn(t *testing.T) {
	if !videoSponsorEnabledIn(nil) {
		t.Error("an unset switch should be on")
	}
	if !videoSponsorEnabledIn(map[string]interface{}{}) {
		t.Error("an empty config should be on")
	}
	if videoSponsorEnabledIn(map[string]interface{}{videoSponsorKey: "false"}) {
		t.Error("false should be off")
	}
	if !videoSponsorEnabledIn(map[string]interface{}{videoSponsorKey: "true"}) {
		t.Error("true should be on")
	}
	if !videoSponsorEnabledIn(map[string]interface{}{videoSponsorKey: "maybe"}) {
		t.Error("an unreadable value should be on")
	}
}

// TestVideoSponsorSkipsOncePerViewingAndResets: a segment is skipped once,
// seeking back leaves it skipped, and a fresh viewing (a new play, a repeat or
// a page reset) forgets the ledger so a rewatch skips it again. Another
// video's ledger is not touched.
func TestVideoSponsorSkipsOncePerViewingAndResets(t *testing.T) {
	const id = "dQw4w9WgXcQ"
	const other = "ZZZZZZZZZZZ"
	t.Cleanup(func() {
		videoSponsorResetViewing(id)
		videoSponsorResetViewing(other)
	})
	videoSponsorResetViewing(id)
	videoSponsorResetViewing(other)
	seg := videoSegment{Start: 10, End: 20, Category: "sponsor"}
	if videoSponsorAlreadySkipped(id, seg) {
		t.Fatal("a fresh viewing reported a segment as skipped")
	}
	videoSponsorNoteSkipped(id, seg)
	videoSponsorNoteSkipped(other, seg)
	if !videoSponsorAlreadySkipped(id, seg) {
		t.Fatal("the skipped segment was not remembered")
	}
	videoSponsorResetPage("https://www.youtube.com/watch?v=" + id)
	if videoSponsorAlreadySkipped(id, seg) {
		t.Fatal("a reset viewing still reported the segment as skipped")
	}
	if !videoSponsorAlreadySkipped(other, seg) {
		t.Fatal("resetting one video cleared another video's ledger")
	}
}

// TestVideoSponsorStatusLineNamesTheState: the note under the sheet's Skip
// sponsors row says whether the switch is off, the list is being checked, an
// answer is here (and how many segments), none are marked, or the service
// could not be reached.
func TestVideoSponsorStatusLineNamesTheState(t *testing.T) {
	oldConfig := appConfig
	oldSess := playbackCurrentSession()
	oldCache := videoSponsorPageIDCache
	const id = "StatusTest1"
	const page = "https://www.youtube.com/watch?v=" + id
	defer func() {
		appConfig = oldConfig
		playbackMu.Lock()
		playbackCurrent = oldSess
		playbackMu.Unlock()
		videoSponsorPageIDCache = oldCache
		videoSponsor.mu.Lock()
		delete(videoSponsor.lists, id)
		delete(videoSponsor.asking, id)
		delete(videoSponsor.retry, id)
		videoSponsor.mu.Unlock()
	}()
	appConfig = &Config{}
	playbackMu.Lock()
	playbackCurrent = &playbackSession{id: 1, pageURL: page}
	playbackMu.Unlock()
	videoSponsor.mu.Lock()
	if videoSponsor.lists == nil {
		videoSponsor.lists = map[string]videoSponsorEntry{}
	}
	if videoSponsor.asking == nil {
		videoSponsor.asking = map[string]bool{}
	}
	if videoSponsor.retry == nil {
		videoSponsor.retry = map[string]time.Time{}
	}
	delete(videoSponsor.lists, id)
	delete(videoSponsor.asking, id)
	delete(videoSponsor.retry, id)
	videoSponsor.mu.Unlock()

	if got := videoSponsorStatusLine(); !strings.Contains(got, "SponsorBlock skips") {
		t.Errorf("unasked status = %q, want the explanation", got)
	}
	videoSponsor.mu.Lock()
	videoSponsor.asking[id] = true
	videoSponsor.mu.Unlock()
	if got := videoSponsorStatusLine(); !strings.Contains(got, "Checking SponsorBlock") {
		t.Errorf("asking status = %q, want Checking SponsorBlock", got)
	}
	videoSponsor.mu.Lock()
	delete(videoSponsor.asking, id)
	videoSponsor.retry[id] = time.Now().Add(time.Minute)
	videoSponsor.mu.Unlock()
	if got := videoSponsorStatusLine(); !strings.Contains(got, "could not be reached") {
		t.Errorf("failed status = %q, want the unreachable note", got)
	}
	videoSponsor.mu.Lock()
	delete(videoSponsor.retry, id)
	videoSponsor.lists[id] = videoSponsorEntry{segments: []videoSegment{}}
	videoSponsor.mu.Unlock()
	if got := videoSponsorStatusLine(); !strings.Contains(got, "no segments marked") {
		t.Errorf("empty status = %q, want the none-marked note", got)
	}
	videoSponsor.mu.Lock()
	videoSponsor.lists[id] = videoSponsorEntry{segments: []videoSegment{
		{Start: 10, End: 20, Category: "sponsor"},
		{Start: 30, End: 40, Category: "intro"},
	}}
	videoSponsor.mu.Unlock()
	if got := videoSponsorStatusLine(); !strings.Contains(got, "2 segments") {
		t.Errorf("marked status = %q, want 2 segments", got)
	}
	appConfig.Variables.Custom = map[string]interface{}{videoSponsorKey: "false"}
	if got := videoSponsorStatusLine(); !strings.HasPrefix(got, "Off") || !strings.Contains(got, "SponsorBlock") {
		t.Errorf("off status = %q, want Off and SponsorBlock", got)
	}
}

// TestVideoSponsorPageIDReadsTheWatchForms: the cached page helper accepts the
// YouTube watch, short and Shorts links and refuses anything else.
func TestVideoSponsorPageIDReadsTheWatchForms(t *testing.T) {
	const id = "dQw4w9WgXcQ"
	for _, page := range []string{
		"https://www.youtube.com/watch?v=" + id,
		"https://youtu.be/" + id,
		"https://www.youtube.com/shorts/" + id,
	} {
		if got := videoSponsorPageID(page); got != id {
			t.Errorf("page %q gave %q, want %q", page, got, id)
		}
	}
	for _, page := range []string{"", "/tmp/video.mp4", "https://example.com/watch?v=" + id} {
		if got := videoSponsorPageID(page); got != "" {
			t.Errorf("page %q gave %q, want no video id", page, got)
		}
	}
}
