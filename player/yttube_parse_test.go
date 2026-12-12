package main

// yttube_parse_test.go — the readers of what the site, its feeds and
// SponsorBlock send (yttube_parse.go, ytjson.go). The samples are hand-made
// in the shapes those services use; none was captured from a live answer.

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestJSONEachKeyFindsValuesAtAnyDepth(t *testing.T) {
	doc := `{"a":{"want":{"n":1,"want":"inner"}},"list":[{"want":"in a list"},{"other":"x"}],` +
		`"text":"a \"want\": {brace} in a string","want":  [1,{"k":"]"},3] ,"num":{"want":-12.5e3},"t":{"want":true}}`
	var got []string
	jsonEachKey([]byte(doc), map[string]bool{"want": true}, func(key string, value []byte) {
		got = append(got, string(value))
	})
	want := []string{`{"n":1,"want":"inner"}`, `"in a list"`, `[1,{"k":"]"},3]`, `-12.5e3`, `true`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("found %q, want %q", got, want)
	}
	if first := string(jsonFirst([]byte(doc), "other")); first != `"x"` {
		t.Fatalf("jsonFirst found %q", first)
	}
	// An answer cut off mid-way keeps what came before the cut and stops.
	for cut := 0; cut < len(doc); cut++ {
		jsonEachKey([]byte(doc[:cut]), map[string]bool{"want": true, "k": true}, func(_ string, _ []byte) {})
	}
}

// ytTestWatchNext is a "next" answer with one card of each kind beside the
// player: a video lockup, a playlist lockup (not a video), an older compact
// renderer and a live lockup.
const ytTestWatchNext = `{"contents":{"twoColumnWatchNextResults":{"results":{"results":{"contents":[
{"videoPrimaryInfoRenderer":{"title":{"runs":[{"text":"Building a "},{"text":"desk"}]},
 "viewCount":{"videoViewCountRenderer":{"viewCount":{"simpleText":"1,234,567 views"}}},
 "videoActions":{"menuRenderer":{"topLevelButtons":[{"segmentedLikeDislikeButtonViewModel":{"likeButtonViewModel":
  {"likeButtonViewModel":{"toggleButtonViewModel":{"toggleButtonViewModel":{"defaultButtonViewModel":
  {"buttonViewModel":{"title":"12K","accessibilityText":"like this video along with 12,345 other people"}}}}}}}}]}},
 "dateText":{"simpleText":"Nov 5, 2026"}}},
{"videoSecondaryInfoRenderer":{"owner":{"videoOwnerRenderer":{"title":{"runs":[{"text":"Wood Shop",
  "navigationEndpoint":{"browseEndpoint":{"browseId":"UCaaaaaaaaaaaaaaaaaaaaaa"}}}]},
  "subscriberCountText":{"simpleText":"250K subscribers"}}},
 "attributedDescription":{"content":"Plans in the link.\n0:00 Intro\n1:30 Cutting\n12:05 Glue-up"}}}]}},
"secondaryResults":{"secondaryResults":{"results":[
{"lockupViewModel":{"contentImage":{"thumbnailViewModel":{"overlays":[{"thumbnailBottomOverlayViewModel":
  {"badges":[{"thumbnailBadgeViewModel":{"text":"12:34","badgeStyle":"THUMBNAIL_OVERLAY_BADGE_STYLE_DEFAULT"}}]}}]}},
 "metadata":{"lockupMetadataViewModel":{"title":{"content":"A second desk"},
  "image":{"decoratedAvatarViewModel":{"rendererContext":{"commandContext":{"onTap":{"innertubeCommand":
   {"browseEndpoint":{"browseId":"UCbbbbbbbbbbbbbbbbbbbbbb"}}}}}}},
  "metadata":{"contentMetadataViewModel":{"metadataRows":[{"metadataParts":[{"text":{"content":"Other Shop"}}]},
   {"metadataParts":[{"text":{"content":"1.2M views"}},{"text":{"content":"3 days ago"}}]}]}}}},
 "contentId":"AAAAAAAAAAA","contentType":"LOCKUP_CONTENT_TYPE_VIDEO"}},
{"lockupViewModel":{"metadata":{"lockupMetadataViewModel":{"title":{"content":"Mix - desks"}}},
 "contentId":"RDAAAAAAAAAAA","contentType":"LOCKUP_CONTENT_TYPE_PLAYLIST"}},
{"compactVideoRenderer":{"videoId":"BBBBBBBBBBB","title":{"simpleText":"Older card"},
 "longBylineText":{"runs":[{"text":"Third Shop","navigationEndpoint":{"browseEndpoint":{"browseId":"UCcccccccccccccccccccccc"}}}]},
 "lengthText":{"simpleText":"1:02:03"},"viewCountText":{"simpleText":"987 views"},
 "publishedTimeText":{"simpleText":"2 years ago"}}},
{"lockupViewModel":{"contentImage":{"thumbnailViewModel":{"overlays":[{"thumbnailOverlayBadgeViewModel":
  {"thumbnailBadges":[{"thumbnailBadgeViewModel":{"text":"LIVE","badgeStyle":"THUMBNAIL_OVERLAY_BADGE_STYLE_LIVE"}}]}}]}},
 "metadata":{"lockupMetadataViewModel":{"title":{"content":"On air"},
  "metadata":{"contentMetadataViewModel":{"metadataRows":[{"metadataParts":[{"text":{"content":"News Desk"}}]},
   {"metadataParts":[{"text":{"content":"2.5K watching"}}]}]}}}},
 "contentId":"CCCCCCCCCCC","contentType":"LOCKUP_CONTENT_TYPE_VIDEO"}}]}}}},
"playerOverlays":{"playerOverlayRenderer":{"decoratedPlayerBarRenderer":{"decoratedPlayerBarRenderer":{"playerBar":
{"multiMarkersPlayerBarRenderer":{"markersMap":[
 {"key":"AUTO_CHAPTERS","value":{"chapters":[{"chapterRenderer":{"title":{"simpleText":"Auto one"},"timeRangeStartMillis":0}},
  {"chapterRenderer":{"title":{"simpleText":"Auto two"},"timeRangeStartMillis":50000}}]}},
 {"key":"DESCRIPTION_CHAPTERS","value":{"chapters":[{"chapterRenderer":{"title":{"simpleText":"Intro"},"timeRangeStartMillis":0}},
  {"chapterRenderer":{"title":{"simpleText":"Cutting"},"timeRangeStartMillis":90000}},
  {"chapterRenderer":{"title":{"simpleText":"Glue-up"},"timeRangeStartMillis":725000}}]}}]}}}}}}}`

func TestYTParseWatchNextReadsCardsChaptersAndChannel(t *testing.T) {
	now := time.Unix(1800000000, 0)
	info := ytParseWatchNext([]byte(ytTestWatchNext), now)
	if info.Title != "Building a desk" || info.Views != "1,234,567 views" || info.Date != "Nov 5, 2026" || info.Likes != "12K" {
		t.Fatalf("the block under the player was misread: %+v", info)
	}
	if info.Channel != "Wood Shop" || info.ChannelID != "UCaaaaaaaaaaaaaaaaaaaaaa" || info.Subscribers != "250K subscribers" {
		t.Fatalf("the channel was misread: %q %q %q", info.Channel, info.ChannelID, info.Subscribers)
	}
	if len(info.Chapters) != 3 || info.Chapters[1].Title != "Cutting" || info.Chapters[1].Start != 90 || info.Chapters[2].Start != 725 {
		t.Fatalf("the uploader's chapters should win over the generated ones: %+v", info.Chapters)
	}
	if len(info.Related) != 3 {
		t.Fatalf("want the three videos and not the playlist, got %d: %+v", len(info.Related), info.Related)
	}
	first := info.Related[0]
	if first.ID != "AAAAAAAAAAA" || first.Title != "A second desk" || first.Uploader != "Other Shop" ||
		first.ChannelID != "UCbbbbbbbbbbbbbbbbbbbbbb" || first.Duration != 754 || first.ViewCount != 1200000 ||
		first.PublishedAt != now.Unix()-3*86400 || first.Live {
		t.Fatalf("the lockup card was misread: %+v", first)
	}
	if first.GetURL() != "https://www.youtube.com/watch?v=AAAAAAAAAAA" {
		t.Fatalf("the card's address is %q", first.GetURL())
	}
	older := info.Related[1]
	if older.ID != "BBBBBBBBBBB" || older.Uploader != "Third Shop" || older.ChannelID != "UCcccccccccccccccccccccc" ||
		older.Duration != 3723 || older.ViewCount != 987 || older.PublishedAt != now.Unix()-2*31557600 {
		t.Fatalf("the compact card was misread: %+v", older)
	}
	live := info.Related[2]
	if live.ID != "CCCCCCCCCCC" || !live.Live || live.Duration != 0 || live.ViewCount != 2500 || live.Uploader != "News Desk" {
		t.Fatalf("the live card was misread: %+v", live)
	}

	// Without the player bar's markers the description's own list is used.
	bare := strings.Replace(ytTestWatchNext, `"markersMap"`, `"markersGone"`, 1)
	if got := ytParseWatchNext([]byte(bare), now).Chapters; len(got) != 3 || got[2].Title != "Glue-up" || got[2].Start != 725 {
		t.Fatalf("chapters from the description: %+v", got)
	}
	// An answer that is not one reads as nothing, not as a failure.
	if got := ytParseWatchNext([]byte(`<html>`), now); got.Title != "" || len(got.Related) != 0 || len(got.Chapters) != 0 {
		t.Fatalf("a page that is not an answer gave %+v", got)
	}
}

func TestYTChaptersFromDescriptionNeedARisingRunFromZero(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"plain list", "0:00 Intro\n2:10 Parts\n10:00 Assembly", []string{"0 Intro", "130 Parts", "600 Assembly"}},
		{"bullets and brackets", "Chapters:\n- [0:00] Start\n- [0:45] – Middle\n• 1:02:03 | The end\nThanks!",
			[]string{"0 Start", "45 Middle", "3723 The end"}},
		{"too few", "0:00 Intro\n2:10 Parts", nil},
		{"not from zero", "1:00 One\n2:00 Two\n3:00 Three", nil},
		{"a stamp in passing, then the list", "See 12:40 for the fix\n0:00 A\n0:30 B\n1:00 C", []string{"0 A", "30 B", "60 C"}},
		{"going backwards ends it", "0:00 A\n5:00 B\n2:00 C", nil},
		{"not a time", "0:00 A\n1:75 B\n2:00 C\n3:00 D", []string{"0 A", "120 C", "180 D"}},
		{"a year is not a stamp", "2024: a look back\n0:00 A\n1:00 B\n2:00 C", []string{"0 A", "60 B", "120 C"}},
	}
	for _, c := range cases {
		var got []string
		for _, ch := range ytChaptersFromDescription(c.text) {
			got = append(got, strconv.Itoa(int(ch.Start))+" "+ch.Title)
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	if at := ytChapterAt([]ytChapter{{Start: 0}, {Start: 90}, {Start: 725}}, 90); at != 1 {
		t.Errorf("the chapter at its own start is %d, want 1", at)
	}
	if at := ytChapterAt([]ytChapter{{Start: 5}, {Start: 90}}, 2); at != -1 {
		t.Errorf("before the first chapter is %d, want -1", at)
	}
}

func TestYTParseFeedReadsUploadsAndSkipsShorts(t *testing.T) {
	feed := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns:yt="http://www.youtube.com/xml/schemas/2015" xmlns:media="http://search.yahoo.com/mrss/" xmlns="http://www.w3.org/2005/Atom">
 <id>yt:channel:aaaaaaaaaaaaaaaaaaaaaa</id>
 <yt:channelId>aaaaaaaaaaaaaaaaaaaaaa</yt:channelId>
 <title>Wood &amp; Shop</title>
 <author><name>Wood &amp; Shop</name><uri>https://www.youtube.com/channel/UCaaaaaaaaaaaaaaaaaaaaaa</uri></author>
 <entry>
  <id>yt:video:AAAAAAAAAAA</id><yt:videoId>AAAAAAAAAAA</yt:videoId><yt:channelId>UCaaaaaaaaaaaaaaaaaaaaaa</yt:channelId>
  <title>Desk &quot;two&quot; &#39;final&#39;</title>
  <link rel="alternate" href="https://www.youtube.com/watch?v=AAAAAAAAAAA"/>
  <author><name>Wood &amp; Shop</name></author>
  <published>2026-11-20T15:00:07+00:00</published><updated>2026-11-21T10:00:00+00:00</updated>
  <media:group><media:title>Desk</media:title><media:thumbnail url="https://i1.ytimg.com/vi/AAAAAAAAAAA/hqdefault.jpg" width="480" height="360"/>
   <media:community><media:starRating count="10" average="5.00" min="1" max="5"/><media:statistics views="4321"/></media:community></media:group>
 </entry>
 <entry>
  <yt:videoId>BBBBBBBBBBB</yt:videoId><title>A short</title>
  <link rel="alternate" href="https://www.youtube.com/shorts/BBBBBBBBBBB"/>
  <published>2026-11-19T15:00:07+00:00</published>
 </entry>
 <entry>
  <yt:videoId>not-an-id</yt:videoId><title>Broken</title>
 </entry>
 <entry>
  <yt:videoId>CCCCCCCCCCC</yt:videoId><title>No extras</title>
  <link rel="alternate" href="https://www.youtube.com/watch?v=CCCCCCCCCCC"/>
 </entry>
</feed>`
	channel, videos := ytParseFeed([]byte(feed), "UCaaaaaaaaaaaaaaaaaaaaaa")
	if channel != "Wood & Shop" {
		t.Fatalf("channel name %q", channel)
	}
	if len(videos) != 2 {
		t.Fatalf("want the two videos (no Short, no broken entry), got %d: %+v", len(videos), videos)
	}
	v := videos[0]
	wantAt := time.Date(2026, 11, 20, 15, 0, 7, 0, time.UTC).Unix()
	if v.ID != "AAAAAAAAAAA" || v.Title != `Desk "two" 'final'` || v.Uploader != "Wood & Shop" ||
		v.ChannelID != "UCaaaaaaaaaaaaaaaaaaaaaa" || v.ViewCount != 4321 || v.PublishedAt != wantAt {
		t.Fatalf("the entry was misread: %+v", v)
	}
	// An entry without its own channel is the channel that was asked for.
	if videos[1].ID != "CCCCCCCCCCC" || videos[1].ChannelID != "UCaaaaaaaaaaaaaaaaaaaaaa" || videos[1].Uploader != "Wood & Shop" {
		t.Fatalf("the bare entry was misread: %+v", videos[1])
	}
	if name, list := ytParseFeed([]byte("<html>Not found</html>"), "UCaaaaaaaaaaaaaaaaaaaaaa"); name != "" || len(list) != 0 {
		t.Fatalf("a page that is not a feed gave %q and %d videos", name, len(list))
	}
}

func TestYTCountsAndAgesRoundTrip(t *testing.T) {
	counts := map[string]int64{
		"1,234,567 views": 1234567, "1.2M views": 1200000, "12K views": 12000, "987 views": 987,
		"No views": 0, "2.5K watching": 2500, "3B views": 3000000000, "": 0,
	}
	for text, want := range counts {
		if got := ytCountOf(text); got != want {
			t.Errorf("ytCountOf(%q) = %d, want %d", text, got, want)
		}
	}
	now := time.Unix(1800000000, 0)
	for _, text := range []string{"45 minutes ago", "1 hour ago", "5 hours ago", "1 day ago", "3 days ago",
		"2 weeks ago", "1 month ago", "11 months ago", "1 year ago", "7 years ago"} {
		at := ytAgoUnix(text, now)
		if at <= 0 || at >= now.Unix() {
			t.Errorf("ytAgoUnix(%q) = %d", text, at)
			continue
		}
		if back := ytAgeText(at, now); back != text {
			t.Errorf("%q came back as %q", text, back)
		}
	}
	if at := ytAgoUnix("Streamed 2 weeks ago", now); at != now.Unix()-14*86400 {
		t.Errorf("a streamed age was read as %d", at)
	}
	for _, text := range []string{"", "Scheduled for tomorrow", "ago", "many days ago"} {
		if at := ytAgoUnix(text, now); at != 0 {
			t.Errorf("ytAgoUnix(%q) = %d, want 0", text, at)
		}
	}
	if got := ytAgeText(now.Unix()+3600, now); got != "" {
		t.Errorf("a time in the future read %q", got)
	}
}

func TestSponsorBlockSegmentsAndSkips(t *testing.T) {
	answer := `[{"videoID":"ZZZZZZZZZZZ","segments":[{"category":"sponsor","actionType":"skip","segment":[1,2],"UUID":"x"}]},
{"videoID":"AAAAAAAAAAA","segments":[
 {"category":"outro","actionType":"skip","segment":[580.5,600],"UUID":"d","videoDuration":600},
 {"category":"sponsor","actionType":"skip","segment":[60,90.25],"UUID":"a","videoDuration":600,"votes":3,"locked":0},
 {"category":"selfpromo","actionType":"skip","segment":[90,100],"UUID":"b"},
 {"category":"sponsor","actionType":"mute","segment":[200,210],"UUID":"c"},
 {"category":"poi_highlight","actionType":"poi","segment":[30,30],"UUID":"e"},
 {"category":"filler","actionType":"skip","segment":[300,320],"UUID":"f"},
 {"category":"sponsor","actionType":"skip","segment":[400,400.4],"UUID":"g"},
 {"category":"intro","actionType":"skip","segment":[0,12],"UUID":"h"}]}]`
	segs := sbParseSegments([]byte(answer), "AAAAAAAAAAA")
	if len(segs) != 4 {
		t.Fatalf("want intro, sponsor, self-promotion and end credits, got %d: %+v", len(segs), segs)
	}
	if segs[0].Category != "intro" || segs[1].Start != 60 || segs[1].End != 90.25 || segs[3].Category != "outro" {
		t.Fatalf("segments are not in order of their start: %+v", segs)
	}
	if got := sbParseSegments([]byte(`Not Found`), "AAAAAAAAAAA"); len(got) != 0 {
		t.Fatalf("a refusal was read as %d segments", len(got))
	}

	done := make([]bool, len(segs))
	// Sponsors only: the intro plays, and the sponsor and the self-promotion
	// that overlaps its end go in one jump.
	if _, _, ok := sbSkipTarget(segs, sbModeSponsors, 3, done); ok {
		t.Fatal("the intro was skipped at the sponsors-only level")
	}
	target, index, ok := sbSkipTarget(segs, sbModeSponsors, 60.2, done)
	if !ok || index != 1 || target != 100 {
		t.Fatalf("at 60.2 s the jump is to %.2f (segment %d, %v), want 100", target, index, ok)
	}
	sbMarkDone(segs, done, segs[index].Start, target)
	if !done[1] || !done[2] || done[0] || done[3] {
		t.Fatalf("the jumped stretches are not the two marked done: %v", done)
	}
	// Going back into a stretch already jumped plays it.
	if _, _, ok := sbSkipTarget(segs, sbModeSponsors, 70, done); ok {
		t.Fatal("a stretch the viewer went back into was skipped again")
	}
	// Everything: the intro goes too, and so do the end credits.
	if target, _, ok := sbSkipTarget(segs, sbModeAll, 0, done); !ok || target != 12 {
		t.Fatalf("the intro's jump is to %.2f (%v), want 12", target, ok)
	}
	if target, _, ok := sbSkipTarget(segs, sbModeAll, 581, done); !ok || target != 600 {
		t.Fatalf("the end credits' jump is to %.2f (%v), want 600", target, ok)
	}
	// The last second of a stretch is not worth a restart of the decoders.
	if _, _, ok := sbSkipTarget(segs, sbModeAll, 11.6, done); ok {
		t.Fatal("a jump was made for the last half second of a stretch")
	}
	if _, _, ok := sbSkipTarget(segs, sbModeOff, 60.2, make([]bool, len(segs))); ok {
		t.Fatal("a stretch was skipped with SponsorBlock off")
	}
}
