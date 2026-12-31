package main

// videodislikes_test.go — the Return YouTube Dislike answer and the line the
// player draws from it. The request itself needs the service, so only the
// reading and the wording are tested here.

import (
	"strings"
	"testing"
)

// TestVideoVotesParse: the service's numbers are read as counts, fractions are
// rounded, and an answer with nothing to show is refused.
func TestVideoVotesParse(t *testing.T) {
	v, err := videoVotesParse([]byte(`{"id":"dQw4w9WgXcQ","viewCount":1000,"likes":1234,"dislikes":56,"rating":4.1}`))
	if err != nil || v.Likes != 1234 || v.Dislikes != 56 {
		t.Fatalf("parsed %+v, %v", v, err)
	}
	v, err = videoVotesParse([]byte(`{"likes":12.6,"dislikes":3.4}`))
	if err != nil || v.Likes != 13 || v.Dislikes != 3 {
		t.Errorf("rounded to %+v, %v", v, err)
	}
	// A missing dislikes field is a video with none, not a broken answer.
	v, err = videoVotesParse([]byte(`{"likes":100}`))
	if err != nil || v.Likes != 100 || v.Dislikes != 0 {
		t.Errorf("missing dislikes read as %+v, %v", v, err)
	}
	for _, body := range []string{
		`{"likes":0,"dislikes":0}`,
		`{"likes":-2,"dislikes":5}`,
		`{"likes":5,"dislikes":-1}`,
		`{"error":"Video not found"}`,
		`{`,
		``,
	} {
		if v, err := videoVotesParse([]byte(body)); err == nil {
			t.Errorf("%q parsed as %+v, want an error", body, v)
		}
	}
}

// TestVideoVotesCount: exact under a thousand, then K/M/B with at most one
// decimal and never a "1000K".
func TestVideoVotesCount(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0"},
		{1, "1"},
		{999, "999"},
		{1000, "1K"},
		{1200, "1.2K"},
		{12345, "12.3K"},
		{999499, "999.5K"},
		{999500, "1M"},
		{1_000_000, "1M"},
		{1_500_000, "1.5M"},
		{999_500_000, "1B"},
		{2_000_000_000, "2B"},
		{-3, "0"},
	}
	for _, tc := range cases {
		if got := videoVotesCount(tc.n); got != tc.want {
			t.Errorf("count(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

// TestVideoDislikesEnabledIn: the count is on until the switch is set off, and
// a value it cannot read keeps it on rather than hiding the feature.
func TestVideoDislikesEnabledIn(t *testing.T) {
	if !videoDislikesEnabledIn(nil) || !videoDislikesEnabledIn(map[string]interface{}{}) {
		t.Error("an unset switch should be on")
	}
	if videoDislikesEnabledIn(map[string]interface{}{videoDislikesKey: "false"}) {
		t.Error("false should be off")
	}
	if !videoDislikesEnabledIn(map[string]interface{}{videoDislikesKey: "maybe"}) {
		t.Error("an unreadable value should be on")
	}
}

// TestVideoVotesText: the line names both counts, in the singular at one, and
// is empty when there is nothing to say.
func TestVideoVotesText(t *testing.T) {
	cases := []struct {
		likes, dislikes int64
		want            string
	}{
		{1234, 56, "1.2K likes · 56 dislikes"},
		{1, 1, "1 like · 1 dislike"},
		{1, 2, "1 like · 2 dislikes"},
		{0, 0, ""},
	}
	for _, tc := range cases {
		if got := videoVotesText(tc.likes, tc.dislikes); got != tc.want {
			t.Errorf("text(%d, %d) = %q, want %q", tc.likes, tc.dislikes, got, tc.want)
		}
	}
	if got := videoVotesText(0, 7); !strings.Contains(got, "0 likes") || !strings.Contains(got, "dislikes") {
		t.Errorf("a disliked video with no likes reads %q", got)
	}
}
