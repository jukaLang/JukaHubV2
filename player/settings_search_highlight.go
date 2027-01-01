package main

// settings_search_highlight.go — highlights the words a Settings search
// matched inside each result row.
//
// setSearch matches on a folded copy of every row's label and detail
// (setsearch.go): lowercase, punctuation as spaces, and the query's words and
// their synonyms. The result rows are drawn by setHubDrawRow as ordinary
// settings rows; this file finds the matching stretches in the text that is
// actually drawn and paints them in the accent ink on a soft accent pill, so
// the reason a row matched stands out at a glance.

import (
	"sort"
	"strings"
	"unicode"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// setSearchFoldText is a drawn string with its search-folded copy and a map
// from every folded rune back to the rune it came from. squash is the same
// copy without spaces, so "wifi" finds "Wi-Fi".
type setSearchFoldText struct {
	orig   []rune
	folded []rune
	at     []int
	squash []rune
	sqAt   []int
}

func newSetSearchFoldText(text string) setSearchFoldText {
	ft := setSearchFoldText{orig: []rune(text)}
	pendingSpace := false
	for i, r := range ft.orig {
		lr := unicode.ToLower(r)
		if lr >= 'a' && lr <= 'z' || lr >= '0' && lr <= '9' || lr > 127 {
			if pendingSpace && len(ft.folded) > 0 {
				ft.folded = append(ft.folded, ' ')
				ft.at = append(ft.at, i)
			}
			pendingSpace = false
			ft.folded = append(ft.folded, lr)
			ft.at = append(ft.at, i)
		} else {
			pendingSpace = true
		}
	}
	for i, r := range ft.folded {
		if r == ' ' {
			continue
		}
		ft.squash = append(ft.squash, r)
		ft.sqAt = append(ft.sqAt, ft.at[i])
	}
	return ft
}

// setSearchHighlightTerms flattens the query's groups into the folded words
// and synonyms worth marking in a result.
func setSearchHighlightTerms(query string) []string {
	groups := setSearchGroups(query)
	if len(groups) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, g := range groups {
		for _, term := range g {
			t := setSearchFold(term)
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// setSearchRunesAt reports whether hay starts with needle at off.
func setSearchRunesAt(hay, needle []rune, off int) bool {
	if off < 0 || off+len(needle) > len(hay) {
		return false
	}
	for i, r := range needle {
		if hay[off+i] != r {
			return false
		}
	}
	return true
}

// setSearchHighlightSpans returns the rune ranges [start,end) in text that
// match the query's words (or their synonyms), in order and with overlaps
// merged. A folded match is used first; a squash match (no spaces) catches
// "wifi" against "Wi-Fi" and similar labels.
func setSearchHighlightSpans(text, query string) [][2]int {
	terms := setSearchHighlightTerms(query)
	if len(terms) == 0 || text == "" {
		return nil
	}
	ft := newSetSearchFoldText(text)
	if len(ft.folded) == 0 {
		return nil
	}
	var spans [][2]int
	for _, term := range terms {
		needle := []rune(term)
		if len(needle) == 0 {
			continue
		}
		found := false
		for i := 0; i+len(needle) <= len(ft.folded); i++ {
			if !setSearchRunesAt(ft.folded, needle, i) {
				continue
			}
			// A short word inside a longer word did not match the search
			// either (setSearchFieldScore), so do not highlight it.
			if len(needle) < 3 && i > 0 && ft.folded[i-1] != ' ' {
				continue
			}
			spans = append(spans, [2]int{ft.at[i], ft.at[i+len(needle)-1] + 1})
			found = true
		}
		if found {
			continue
		}
		var sq []rune
		for _, r := range needle {
			if r != ' ' {
				sq = append(sq, r)
			}
		}
		if len(sq) < 4 || len(sq) > len(ft.squash) {
			continue
		}
		for i := 0; i+len(sq) <= len(ft.squash); i++ {
			if !setSearchRunesAt(ft.squash, sq, i) {
				continue
			}
			spans = append(spans, [2]int{ft.sqAt[i], ft.sqAt[i+len(sq)-1] + 1})
		}
	}
	if len(spans) == 0 {
		return nil
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i][0] != spans[j][0] {
			return spans[i][0] < spans[j][0]
		}
		return spans[i][1] < spans[j][1]
	})
	out := spans[:1]
	for _, sp := range spans[1:] {
		last := &out[len(out)-1]
		if sp[0] <= last[1] {
			if sp[1] > last[1] {
				last[1] = sp[1]
			}
			continue
		}
		out = append(out, sp)
	}
	return out
}

// setSearchDrawRawText draws one line of a Settings search result with the
// parts matching query marked in the accent ink on a soft accent pill. text
// is drawn as written (already translated), the way drawTextRaw draws the
// expanded detail lines. It returns the drawn width.
func setSearchDrawRawText(renderer *sdl.Renderer, font *ttf.Font, text, query string, x, y int32, ink sdl.Color) int32 {
	if renderer == nil || font == nil || strings.TrimSpace(text) == "" {
		return 0
	}
	spans := setSearchHighlightSpans(text, query)
	if len(spans) == 0 {
		drawTextRaw(renderer, font, text, x, y, ink, textAlignLeft)
		w, _ := measureTextRaw(font, text)
		return w
	}
	accent := glassAccent()
	runes := []rune(text)
	_, lineH := measureTextRaw(font, text)
	cx, cur := x, 0
	for _, sp := range spans {
		if sp[0] < cur {
			sp[0] = cur
		}
		if sp[1] > len(runes) {
			sp[1] = len(runes)
		}
		if sp[0] >= sp[1] {
			continue
		}
		if sp[0] > cur {
			seg := string(runes[cur:sp[0]])
			drawTextRaw(renderer, font, seg, cx, y, ink, textAlignLeft)
			w, _ := measureTextRaw(font, seg)
			cx += w
		}
		seg := string(runes[sp[0]:sp[1]])
		sw, _ := measureTextRaw(font, seg)
		if sw > 0 {
			_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
			fillRoundedRect(renderer, cx-2, y-1, sw+4, lineH+2, 4, WithAlpha(accent, 42))
			drawTextRaw(renderer, font, seg, cx, y, accent, textAlignLeft)
		}
		cx += sw
		cur = sp[1]
	}
	if cur < len(runes) {
		seg := string(runes[cur:])
		drawTextRaw(renderer, font, seg, cx, y, ink, textAlignLeft)
		w, _ := measureTextRaw(font, seg)
		cx += w
	}
	return cx - x
}

// setSearchDrawText is setSearchDrawRawText for a UI label: it translates
// text the same way drawText does before marking the matched words.
func setSearchDrawText(renderer *sdl.Renderer, font *ttf.Font, text, query string, x, y int32, ink sdl.Color) int32 {
	if renderer == nil || font == nil || strings.TrimSpace(text) == "" {
		return 0
	}
	display := uiT(text)
	if display == "" {
		return 0
	}
	return setSearchDrawRawText(renderer, font, display, query, x, y, ink)
}

// setSearchDrawRowText draws a Settings row's label or detail: with no search
// query it is the ordinary drawText call, and in search results it marks the
// matched words.
func setSearchDrawRowText(renderer *sdl.Renderer, font *ttf.Font, text, query string, x, y int32, ink sdl.Color) {
	if query == "" {
		drawText(renderer, font, text, x, y, ink, textAlignLeft)
		return
	}
	setSearchDrawText(renderer, font, text, query, x, y, ink)
}

// setSearchDrawRowRawText is setSearchDrawRowText for an already-translated
// line drawn as written (the expanded detail lines).
func setSearchDrawRowRawText(renderer *sdl.Renderer, font *ttf.Font, text, query string, x, y int32, ink sdl.Color) {
	if query == "" {
		drawTextRaw(renderer, font, text, x, y, ink, textAlignLeft)
		return
	}
	setSearchDrawRawText(renderer, font, text, query, x, y, ink)
}
