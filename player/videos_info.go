package main

// videos_info.go defines the video metadata type used by favorites, shorts and
// the embedded player bridge. Shape recovered from git history (c8aa566
// player/main.go) so all existing call sites match.

import (
	"encoding/json"
)

// --- Video info struct ---
type VideoInfo struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Uploader    string   `json:"uploader"`
	Channel     string   `json:"channel"`
	Duration    float64  `json:"duration"`
	Thumbnail   string   `json:"thumbnail"`
	Thumbnails  []string `json:"-"`
	Description string   `json:"description"`
	ViewCount   int64    `json:"view_count"`
	UploadDate  string   `json:"upload_date"`
	WebpageURL  string   `json:"webpage_url"`
	URL         string   `json:"url"`
	// Position is the last watched offset in seconds (0 = not started). It is
	// persisted with favorites so the Continue card can resume playback.
	Position float64 `json:"position,omitempty"`
	// ChannelID is the channel that uploaded the video ("UC…"), when the
	// source said: it is what Open channel and Subscribe work from. yt-dlp's
	// entries name it the same way.
	ChannelID string `json:"channel_id,omitempty"`
	// PublishedAt is when the video was published, in Unix seconds (0 =
	// unknown). A list that only says "3 days ago" is turned into the time it
	// names when it is read, so a saved card's age stays true as it gets older.
	PublishedAt int64 `json:"published_at,omitempty"`
	// Live marks a stream that is on air now: it has no length to show.
	Live bool `json:"is_live,omitempty"`
	// Short marks a Short: the vertical clip the site labels SHORTS, or one
	// whose address is a /shorts/ link. Content blocking hides these.
	Short bool `json:"is_short,omitempty"`
	// IsChannel marks a card that stands for a YouTube channel rather than a
	// single video: tapping it opens the channel's videos instead of playing.
	IsChannel bool `json:"is_channel,omitempty"`
}

func (v *VideoInfo) UnmarshalJSON(data []byte) error {
	type Alias VideoInfo
	aux := &struct {
		Thumbnails []struct {
			URL string `json:"url"`
		} `json:"thumbnails"`
		*Alias
	}{
		Alias: (*Alias)(v),
	}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	if len(aux.Thumbnails) > 0 {
		v.Thumbnail = aux.Thumbnails[0].URL
		for _, t := range aux.Thumbnails {
			if t.URL != "" {
				v.Thumbnails = append(v.Thumbnails, t.URL)
			}
		}
	}
	return nil
}

func (v *VideoInfo) GetURL() string {
	if v.WebpageURL != "" {
		return v.WebpageURL
	}
	if v.URL != "" {
		return v.URL
	}
	if v.ID != "" {
		return "https://www.youtube.com/watch?v=" + v.ID
	}
	return ""
}
