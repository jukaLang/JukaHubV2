package main

// sponsorblock.go — skipping the parts of a video its viewers marked.
//
// SponsorBlock (sponsor.ajay.app) is a public list, kept by viewers, of where
// the paid reads, self-promotion, subscribe reminders, intros and end credits
// of a video start and end. With it the player jumps over a sponsor read by
// itself, the way SmartTube does. This file is the rule — which stretches a
// setting skips, when a jump is made and where it lands; the request is in
// yttube.go, the reader in yttube_parse.go, and the player's side (the tick,
// the marks on the seek bar, the note on the picture) in videotube.go.
//
// The question the app asks is private by construction: it sends the first
// four characters of the SHA-256 of the video's id, gets back every video
// whose hash starts that way, and picks its own out here. The service never
// learns which video is playing.
//
// A jump is made once per stretch and viewing. Going back into a stretch
// after its jump plays it — that is the way to hear a sponsor read after all —
// and a seek that lands inside one is left alone for the same reason.

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// sbSegment is one stretch of a video that viewers marked: where it starts
// and ends (seconds) and what kind of stretch it is.
type sbSegment struct {
	Start    float64 `json:"s"`
	End      float64 `json:"e"`
	Category string  `json:"c"`
}

const (
	// sbMinSegment is the shortest stretch worth a jump: the two decoders
	// start again for every skip, which takes about as long as a one-second
	// stretch does to play.
	sbMinSegment = 1.0
	// sbMinLeft is how much of a stretch must be left for a jump to be made:
	// with less, the jump would land after the stretch had played out anyway.
	sbMinLeft = 1.0
	// sbJoinGap is how close the next stretch may start for it to go in the
	// same jump: a sponsor read that runs into the self-promotion after it is
	// one restart of the decoders, not two.
	sbJoinGap = 0.5
)

// The setting's levels.
const (
	sbModeOff = iota
	// sbModeSponsors skips what is sold or asked for: sponsor reads,
	// self-promotion and subscribe reminders. It is the default.
	sbModeSponsors
	// sbModeAll also skips intros, end credits, recaps and the non-music
	// parts of music videos.
	sbModeAll
)

// sbSettingKey is the setting (Custom): "off", "sponsors" or "all". A config
// without it skips sponsors.
const sbSettingKey = "media_sponsorblock"

// sbCategories are the kinds of stretch the player knows, in the order the
// request names them, with the word the skip note uses and the colour the
// seek bar marks them in (SponsorBlock's own, so they read the same as in a
// browser; only the end credits' navy is lightened, to show on a dark bar).
// "filler" — tangents and jokes — is left out on purpose: skipping it changes
// what a video says.
var sbCategories = [...]struct {
	id      string
	label   string
	extra   bool // skipped only at the "everything" level
	r, g, b uint8
}{
	{"sponsor", "sponsor", false, 0, 212, 0},
	{"selfpromo", "self-promotion", false, 255, 255, 0},
	{"interaction", "subscribe reminder", false, 204, 0, 255},
	{"intro", "intro", true, 0, 255, 255},
	{"outro", "end credits", true, 60, 90, 255},
	{"preview", "recap", true, 0, 143, 214},
	{"music_offtopic", "non-music part", true, 255, 153, 0},
}

// sbCategoryLabel is the word for a kind of stretch, "" for an unknown kind.
func sbCategoryLabel(category string) string {
	for _, c := range sbCategories {
		if c.id == category {
			return c.label
		}
	}
	return ""
}

// sbCategoryColor is the seek bar's colour for a kind of stretch.
func sbCategoryColor(category string) sdl.Color {
	for _, c := range sbCategories {
		if c.id == category {
			return sdl.Color{R: c.r, G: c.g, B: c.b, A: 255}
		}
	}
	return sdl.Color{R: 0, G: 212, B: 0, A: 255}
}

// sbModeSkips reports whether a level of the setting skips a kind of stretch.
func sbModeSkips(mode int, category string) bool {
	if mode == sbModeOff {
		return false
	}
	for _, c := range sbCategories {
		if c.id == category {
			return mode == sbModeAll || !c.extra
		}
	}
	return false
}

// sbSkipTarget is the rule for one moment of playback: at pos (seconds), is
// the video inside a stretch this level skips and has not jumped yet — and if
// so, where does the jump land? The landing is the stretch's end, moved on
// past any stretch that starts before (or within sbJoinGap of) it. done marks
// the stretches already jumped or chosen to be watched, by index.
func sbSkipTarget(segs []sbSegment, mode int, pos float64, done []bool) (float64, int, bool) {
	for i, s := range segs {
		if (i < len(done) && done[i]) || !sbModeSkips(mode, s.Category) {
			continue
		}
		if pos < s.Start || pos >= s.End-sbMinLeft {
			continue
		}
		target := s.End
		for moved := true; moved; {
			moved = false
			for j, next := range segs {
				if j == i || (j < len(done) && done[j]) || !sbModeSkips(mode, next.Category) {
					continue
				}
				if next.Start <= target+sbJoinGap && next.End > target {
					target = next.End
					moved = true
				}
			}
		}
		return target, i, true
	}
	return 0, -1, false
}

// sbMarkDone marks every stretch that lies between from and to as dealt with:
// the ones a jump went over, so going back into them plays them.
func sbMarkDone(segs []sbSegment, done []bool, from, to float64) {
	for i, s := range segs {
		if i < len(done) && s.Start >= from-sbJoinGap && s.End <= to+sbJoinGap {
			done[i] = true
		}
	}
}

// sbSegmentAt is the index of the stretch that holds pos, -1 when none does.
func sbSegmentAt(segs []sbSegment, pos float64) int {
	for i, s := range segs {
		if pos >= s.Start && pos < s.End {
			return i
		}
	}
	return -1
}

// sbModeFromText reads the setting's stored word; anything else (and a config
// without the key) is the default.
func sbModeFromText(v interface{}) int {
	text, _ := v.(string)
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "off":
		return sbModeOff
	case "all":
		return sbModeAll
	}
	return sbModeSponsors
}

// sbModeOf is the level the config sets.
func sbModeOf(config *Config) int {
	if config == nil || config.Variables.Custom == nil {
		return sbModeSponsors
	}
	return sbModeFromText(config.Variables.Custom[sbSettingKey])
}

// sbModeWord is the stored word for a level.
func sbModeWord(mode int) string {
	switch mode {
	case sbModeOff:
		return "off"
	case sbModeAll:
		return "all"
	}
	return "sponsors"
}

// sbModeLabel names a level for the player's sheet and the Settings row.
func sbModeLabel(mode int) string {
	switch mode {
	case sbModeOff:
		return "Off"
	case sbModeAll:
		return "Sponsors, intros and credits"
	}
	return "Sponsors"
}

// sbSetMode stores a level and saves it with the rest of the settings.
func sbSetMode(config *Config, mode int) {
	if config == nil {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[sbSettingKey] = sbModeWord(mode)
	syncVariableOverrides(config)
}

// sbCycleMode steps the setting Sponsors → Sponsors, intros and credits → Off
// and returns the new level.
func sbCycleMode(config *Config) int {
	next := sbModeSponsors
	switch sbModeOf(config) {
	case sbModeSponsors:
		next = sbModeAll
	case sbModeAll:
		next = sbModeOff
	}
	sbSetMode(config, next)
	return next
}
