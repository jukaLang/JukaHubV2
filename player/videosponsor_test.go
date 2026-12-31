package main

// videosponsor_test.go — SponsorBlock's pure parts: the answer's shape, the
// segment a playback time falls in, the jump that joins touching segments,
// the switch's default, the skip ledger and the labels. Nothing here dials
// the network.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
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
			{"category":"recap","actionType":"skip","segment":[150,160]},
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
		"", "not json", "<html></html>", "null", "[]",
		`[{"segments":[{"category":"sponsor","segment":[0,12]}]}]`,
		`[{"videoID":"ZZZZZZZZZZZ","segments":[{"category":"sponsor","segment":[0,12]}]}]`,
	} {
		if got := videoSponsorParse([]byte(body), id); len(got) != 0 {
			t.Errorf("%q gave %+v", body, got)
		}
	}
	// A segment whose time is not a number is dropped on its own; the valid
	// segments in the same answer stay.
	mixed := `[{"videoID":"dQw4w9WgXcQ","segments":[
		{"category":"sponsor","segment":["x",4]},
		{"category":"intro","actionType":"skip","segment":[2,8]}
	]}]`
	if got := videoSponsorParse([]byte(mixed), id); len(got) != 1 || got[0].Category != "intro" || got[0].Start != 2 || got[0].End != 8 {
		t.Errorf("a bad segment dropped the good one: %+v", got)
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
		"preview":        "preview/recap",
		"hook":           "hook/greetings",
		"recap":          "segment",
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
	for _, want := range []string{"sponsor", "selfpromo", "interaction", "intro", "outro", "preview", "hook", "filler"} {
		if !strings.Contains(joined, ","+want+",") {
			t.Errorf("categories %v lack %q", ids, want)
		}
	}
	if strings.Contains(joined, ",music_offtopic,") || strings.Contains(joined, ",poi_highlight,") || strings.Contains(joined, ",recap,") {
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
	oldCache := videoPageIDCache
	const id = "StatusTest1"
	const page = "https://www.youtube.com/watch?v=" + id
	defer func() {
		appConfig = oldConfig
		playbackMu.Lock()
		playbackCurrent = oldSess
		playbackMu.Unlock()
		videoPageIDCache = oldCache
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

// TestVideoSponsorStartViewingResetsOnlyFreshPlays: a different video, the
// same video reopened at its start or a Repeat clears the skipped ledger; a
// quality switch or download fallback away from the start keeps it.
func TestVideoSponsorStartViewingResetsOnlyFreshPlays(t *testing.T) {
	const id = "dQw4w9WgXcQ"
	const other = "ZZZZZZZZZZZ"
	page := "https://www.youtube.com/watch?v=" + id
	otherPage := "https://www.youtube.com/watch?v=" + other
	seg := videoSegment{Start: 10, End: 20, Category: "sponsor"}
	t.Cleanup(func() {
		videoSponsorResetViewing(id)
		videoSponsorResetViewing(other)
	})
	resetAndMark := func() {
		videoSponsorResetViewing(id)
		videoSponsorNoteSkipped(id, seg)
	}
	resetAndMark()
	videoSponsorStartViewing(page, page, 42)
	if !videoSponsorAlreadySkipped(id, seg) {
		t.Fatal("a resume away from the start cleared the viewing's skipped segments")
	}
	videoSponsorStartViewing(page, page, 0)
	if videoSponsorAlreadySkipped(id, seg) {
		t.Fatal("opening the video again from its start kept the old skipped segments")
	}
	resetAndMark()
	videoSponsorStartViewing(otherPage, page, 42)
	if videoSponsorAlreadySkipped(id, seg) {
		t.Fatal("starting a different video kept the previous video's skipped segments")
	}
	videoSponsorNoteSkipped(other, seg)
	videoSponsorStartViewing("", page, 0)
	if !videoSponsorAlreadySkipped(other, seg) {
		t.Fatal("resuming one video cleared another video's skipped ledger")
	}
}

// TestVideoSponsorFetchUsesHashPrefixAndCache: the request carries only the
// hash prefix and filters; the matching video's valid segments come back while
// one bad entry and a retired category are dropped; a second call uses the
// shared cache; a 404 is an empty cached answer; and a non-array 200 fails
// without poisoning the cache.
func TestVideoSponsorFetchUsesHashPrefixAndCache(t *testing.T) {
	const id = "dQw4w9WgXcQ"
	var mode atomic.Value // "ok", "empty" or "html"
	mode.Store("ok")
	var hits int32
	var mu sync.Mutex
	var seenPath, seenCategories, seenActions string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		mu.Lock()
		seenPath = r.URL.Path
		seenCategories = r.URL.Query().Get("categories")
		seenActions = r.URL.Query().Get("actionTypes")
		mu.Unlock()
		switch mode.Load().(string) {
		case "empty":
			w.WriteHeader(http.StatusNotFound)
		case "html":
			fmt.Fprint(w, "<html>maintenance</html>")
		default:
			fmt.Fprintf(w, `[
				{"videoID":"OtherVideo1","segments":[{"category":"sponsor","actionType":"skip","segment":[0,10]}]},
				{"videoID":%q,"segments":[
					{"category":"sponsor","actionType":"skip","segment":[10,20]},
					{"category":"intro","actionType":"skip","segment":["x",1]},
					{"category":"recap","actionType":"skip","segment":[25,30]},
					{"category":"hook","actionType":"skip","segment":[40,50]}
				]}
			]`, id)
		}
	}))
	defer srv.Close()
	oldAPI := videoSponsorAPI
	oldOnline := videoSponsorOnline
	oldRead := videoSponsorCacheRead
	oldWrite := videoSponsorCacheWrite
	t.Cleanup(func() {
		videoSponsorAPI, videoSponsorOnline = oldAPI, oldOnline
		videoSponsorCacheRead, videoSponsorCacheWrite = oldRead, oldWrite
	})
	videoSponsorAPI = srv.URL + "/api/skipSegments"
	videoSponsorOnline = func() bool { return true }
	cache := map[string][]byte{}
	videoSponsorCacheRead = func(key string) []byte { return cache[key] }
	videoSponsorCacheWrite = func(key string, data []byte, ttl time.Duration) {
		cache[key] = append([]byte(nil), data...)
	}
	segs, err := videoSponsorFetch(id)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(segs) != 2 || segs[0] != (videoSegment{Start: 10, End: 20, Category: "sponsor"}) || segs[1] != (videoSegment{Start: 40, End: 50, Category: "hook"}) {
		t.Fatalf("segments = %+v, want sponsor 10-20 and hook 40-50", segs)
	}
	mu.Lock()
	path, categories, actions := seenPath, seenCategories, seenActions
	mu.Unlock()
	sum := sha256.Sum256([]byte(id))
	wantPath := "/api/skipSegments/" + hex.EncodeToString(sum[:])[:videoSponsorHashPrefix]
	if path != wantPath {
		t.Errorf("path = %q, want %q", path, wantPath)
	}
	if strings.Contains(path, id) || strings.Contains(categories, id) || strings.Contains(actions, id) {
		t.Errorf("request leaked the video id: path %q, categories %q, actions %q", path, categories, actions)
	}
	if categories != videoSponsorCategoriesJSON() {
		t.Errorf("categories = %q, want %q", categories, videoSponsorCategoriesJSON())
	}
	if actions != `["skip"]` {
		t.Errorf("actionTypes = %q, want skip only", actions)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("hits = %d after the first fetch, want 1", got)
	}
	// A second call for the same video is answered by the shared cache.
	mode.Store("html")
	if segs, err = videoSponsorFetch(id); err != nil || len(segs) != 2 {
		t.Errorf("cached fetch = %+v, %v; want the stored list", segs, err)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Errorf("cached fetch hit the server (%d hits)", got)
	}
	// A non-array 200 is an error and is not cached as an empty list.
	const badID = "BadAnswer01"
	mode.Store("html")
	if _, err = videoSponsorFetch(badID); err == nil {
		t.Error("a non-array 200 was accepted as an empty list")
	}
	if _, ok := cache[videoSponsorCacheKey+badID]; ok {
		t.Error("a non-array 200 was cached")
	}
	// A 404 is an empty answer and is cached.
	const emptyID = "NoMarksHere"
	mode.Store("empty")
	segs, err = videoSponsorFetch(emptyID)
	if err != nil || len(segs) != 0 {
		t.Errorf("404 fetch = %+v, %v; want an empty list and no error", segs, err)
	}
	if _, ok := cache[videoSponsorCacheKey+emptyID]; !ok {
		t.Error("a 404 answer was not cached as empty")
	}
	before := atomic.LoadInt32(&hits)
	mode.Store("html")
	segs, err = videoSponsorFetch(emptyID)
	if err != nil || len(segs) != 0 || atomic.LoadInt32(&hits) != before {
		t.Errorf("cached empty fetch = %+v, %v, %d hits; want cache hit", segs, err, atomic.LoadInt32(&hits))
	}
}

// TestVideoSponsorAskSkipsDuplicateAndRetries: two ticks while a fetch is in
// flight share one request, a failed fetch waits out the retry window, and
// videoSponsorRetryNow lets the next ask through.
func TestVideoSponsorAskSkipsDuplicateAndRetries(t *testing.T) {
	const id = "AskTest0001"
	oldFetch := videoSponsorFetchFunc
	t.Cleanup(func() {
		videoSponsorFetchFunc = oldFetch
		videoSponsor.mu.Lock()
		delete(videoSponsor.lists, id)
		delete(videoSponsor.asking, id)
		delete(videoSponsor.retry, id)
		delete(videoSponsor.skipped, id)
		videoSponsor.mu.Unlock()
	})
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

	started := make(chan struct{})
	release := make(chan struct{})
	var calls int32
	videoSponsorFetchFunc = func(got string) ([]videoSegment, error) {
		atomic.AddInt32(&calls, 1)
		if got != id {
			t.Errorf("fetch id = %q, want %q", got, id)
		}
		close(started)
		<-release
		return []videoSegment{{Start: 5, End: 15, Category: "sponsor"}}, nil
	}
	videoSponsorAsk(id)
	<-started
	videoSponsorAsk(id)
	extra := atomic.LoadInt32(&calls)
	close(release)
	if extra != 1 {
		t.Fatalf("a duplicate ask started %d fetches, want 1", extra)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if segs, known, asking, _ := videoSponsorStateFor(id); known && !asking && len(segs) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the fetch answer was not stored")
		}
		time.Sleep(2 * time.Millisecond)
	}

	videoSponsor.mu.Lock()
	delete(videoSponsor.lists, id)
	videoSponsor.mu.Unlock()
	atomic.StoreInt32(&calls, 0)
	videoSponsorFetchFunc = func(string) ([]videoSegment, error) {
		atomic.AddInt32(&calls, 1)
		return nil, fmt.Errorf("offline")
	}
	videoSponsorAsk(id)
	deadline = time.Now().Add(2 * time.Second)
	for {
		if _, _, asking, failed := videoSponsorStateFor(id); !asking && failed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a failed fetch did not set the retry wait")
		}
		time.Sleep(2 * time.Millisecond)
	}
	videoSponsorAsk(id)
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("an ask during the retry wait started %d fetches, want 1", got)
	}
	videoSponsorRetryNow(id)
	videoSponsorAsk(id)
	deadline = time.Now().Add(2 * time.Second)
	for {
		if _, _, asking, _ := videoSponsorStateFor(id); !asking && atomic.LoadInt32(&calls) >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("videoSponsorRetryNow did not allow another fetch")
		}
		time.Sleep(2 * time.Millisecond)
	}
}
