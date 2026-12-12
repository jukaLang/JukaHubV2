package main

// videosponsor_test.go — SponsorBlock's pure parts: the answer's shape, the
// segment a playback time falls in, the switch's default, and the label a skip
// shows. Nothing here dials the network.

import "testing"

// TestVideoSponsorParseReadsTheCrowdsList: a real-shaped answer comes back in
// playing order with the category folded to lower case, and a segment with no
// length or a negative start is dropped rather than skipped to.
func TestVideoSponsorParseReadsTheCrowdsList(t *testing.T) {
	body := []byte(`[{"videoID":"dQw4w9WgXcQ","segments":[
		{"category":"sponsor","segment":[30.5,75]},
		{"category":"Intro","segment":[0,12]},
		{"category":"outro","segment":[200,215]},
		{"category":"sponsor","segment":[10,10]},
		{"category":"sponsor","segment":[-5,3]},
		{"category":"sponsor","segment":[1]}
	]}]`)
	got := videoSponsorParse(body)
	if len(got) != 3 {
		t.Fatalf("segments = %+v, want 3", got)
	}
	if got[0].Category != "intro" || got[0].Start != 0 || got[0].End != 12 {
		t.Errorf("first segment = %+v, want the intro at 0-12", got[0])
	}
	if got[1].Category != "sponsor" || got[1].Start != 30.5 || got[1].End != 75 {
		t.Errorf("second segment = %+v", got[1])
	}
	if got[2].Category != "outro" || got[2].Start != 200 {
		t.Errorf("third segment = %+v", got[2])
	}
}

// TestVideoSponsorParseRefusesWhatIsNotAList: an error page, an empty body or
// a shape the endpoint does not send is no segments, never a guess.
func TestVideoSponsorParseRefusesWhatIsNotAList(t *testing.T) {
	for _, body := range []string{"", "not json", "<html></html>", "[]", `[{"segments":[]}]`} {
		if got := videoSponsorParse([]byte(body)); len(got) != 0 {
			t.Errorf("%q gave %+v", body, got)
		}
	}
	// A time that is not a number fails the whole answer, and the player
	// then simply does not skip anything on that video.
	if got := videoSponsorParse([]byte(`[{"segments":[{"category":"sponsor","segment":["x",4]}]}]`)); got != nil {
		t.Errorf("a bad time gave %+v", got)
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

// TestVideoSponsorLabel names what a skip says: the three ways a sponsor read
// is marked all read "sponsor", and an unknown category is not invented.
func TestVideoSponsorLabel(t *testing.T) {
	cases := map[string]string{
		"sponsor":        "sponsor",
		"selfpromo":      "sponsor",
		"interaction":    "sponsor",
		"intro":          "intro",
		"outro":          "outro",
		"preview":        "preview",
		"recap":          "preview",
		"filler":         "filler",
		"music_offtopic": "segment",
		"":               "segment",
	}
	for category, want := range cases {
		if got := videoSponsorLabel(category); got != want {
			t.Errorf("%q = %q, want %q", category, got, want)
		}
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
