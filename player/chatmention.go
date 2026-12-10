package main

// chatmention.go — @mentions in the chat composer and history.
//
// Discord's own chat resolves a ping to <@id> markup. JukaHub's community
// channel is relayed through a shared bot, and most people in it hold a TrimUI
// handheld rather than a Discord account, so the ping never leaves this device:
// a mention is the plain "@name" people type. This file makes that plain form
// useful in both directions:
//
//   - while the composer holds an open "@pre" token, a short list of the people
//     this chat knows about is offered above it, and Enter/Tab (or a click)
//     finishes the name;
//   - in the history, "@name" is drawn in the accent colour with a soft pill,
//     so a reference reads differently from ordinary words whether the person
//     has a Discord account or only posts through the relay.
//
// Names come from the same member list the People panel uses, which is built
// from the message history (chatprofile.go). That is what makes an @ mention
// work for a TrimUI user who never had an official Discord account.

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
)

// chatMentionPanel is the open suggestion list. Source is the draft the rows
// were computed for, so the list is rebuilt only when the text changes.
type chatMentionPanel struct {
	Active     bool
	Source     string
	suppressed string
	Start      int // byte offset of the '@' in chatInputText
	Prefix     string
	Rows       []chatMemberProfile
	Focus      int
	Rect       sdl.Rect
	RowRects   []sdl.Rect
}

var chatMention chatMentionPanel

const chatMentionMaxRows = 4

// chatMentionRowH and chatMentionPad are the popup's spacing, scaled to the
// canvas at call time.
func chatMentionRowH() int32 { return chatPx(40) }
func chatMentionPad() int32  { return chatPx(7) }

// chatMentionPopupHeight is the space the open list needs above the composer.
func chatMentionPopupHeight() int32 {
	if !chatMention.Active || len(chatMention.Rows) == 0 {
		return 0
	}
	return int32(len(chatMention.Rows))*chatMentionRowH() + 2*chatMentionPad()
}

// chatMentionBoundary reports whether r may sit immediately before an '@' for
// it to start a mention. A letter, digit or underscore means an email address
// (bob@example.com) or a half-typed word, not a reference.
func chatMentionBoundary(r rune) bool {
	return r == 0 || (!unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' && r != '@')
}

// chatMentionNameRune reports whether r belongs in a mention name. Spaces are
// deliberately absent: chatProfileSearchText collapses them so a name stays
// one token ("@Alex[TSP]").
func chatMentionNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) ||
		r == '_' || r == '-' || r == '.' || r == '[' || r == ']' || r == '\'' || r == '’'
}

// chatMentionToken finds the open @token at the end of draft, which is where
// the composer always appends text. ok is false when the text does not end in
// one ("hi @alex " is a finished mention, "hi bob@x" is an address).
func chatMentionToken(draft string) (start int, prefix string, ok bool) {
	at := strings.LastIndexByte(draft, '@')
	if at < 0 {
		return 0, "", false
	}
	if at > 0 {
		prev, _ := utf8.DecodeLastRuneInString(draft[:at])
		if !chatMentionBoundary(prev) {
			return 0, "", false
		}
	}
	prefix = draft[at+1:]
	if strings.ContainsAny(prefix, " \n\r\t") || strings.ContainsRune(prefix, '@') {
		return 0, "", false
	}
	if utf8.RuneCountInString(prefix) > 64 {
		return 0, "", false
	}
	for _, r := range prefix {
		if !chatMentionNameRune(r) {
			return 0, "", false
		}
	}
	return at, prefix, true
}

// chatMentionSpans returns the byte ranges of the @names in a finished message.
// It is used by the layout, not the composer, so the trailing punctuation of a
// sentence ("@alex,") is not part of the name.
func chatMentionSpans(s string) [][2]int {
	if !strings.ContainsRune(s, '@') {
		return nil
	}
	var spans [][2]int
	for i := 0; i < len(s); {
		off := strings.IndexByte(s[i:], '@')
		if off < 0 {
			break
		}
		at := i + off
		ok := true
		if at > 0 {
			prev, _ := utf8.DecodeLastRuneInString(s[:at])
			ok = chatMentionBoundary(prev)
		}
		end := at + 1
		if ok {
			hasName := false
			for end < len(s) {
				r, size := utf8.DecodeRuneInString(s[end:])
				if !chatMentionNameRune(r) {
					break
				}
				if unicode.IsLetter(r) || unicode.IsNumber(r) {
					hasName = true
				}
				end += size
			}
			// A full stop at the end of a sentence is punctuation, not part of
			// the name. Brackets stay: they carry the device tag.
			for end > at+1 && s[end-1] == '.' {
				end--
			}
			if hasName {
				spans = append(spans, [2]int{at, end})
			}
		}
		i = at + 1
	}
	return spans
}

// chatMentionMatches reports whether a member answers the prefix typed after
// '@'. The device tag ([TSP]) is part of the token, but the bare name matches
// it too, so "@Alex" finds "Alex [TSP]".
func chatMentionMatches(p chatMemberProfile, prefix string) bool {
	if p.System || p.AI || strings.TrimSpace(p.Name) == "" {
		return false
	}
	if prefix == "" {
		return true
	}
	needle := strings.ToLower(strings.ReplaceAll(prefix, " ", ""))
	name := strings.ToLower(strings.ReplaceAll(p.Name, " ", ""))
	if strings.HasPrefix(name, needle) {
		return true
	}
	base, _, _, _ := chatGroupTagForName(p.Name)
	base = strings.ToLower(strings.ReplaceAll(base, " ", ""))
	return base != "" && strings.HasPrefix(base, needle)
}

// chatMentionCandidates builds the short list offered above the composer:
// the local user first (as in People), then the community by recency, with
// duplicate names folded so one person is not offered twice.
func chatMentionCandidates(prefix string) []chatMemberProfile {
	members := chatMembersList()
	out := make([]chatMemberProfile, 0, chatMentionMaxRows)
	seen := make(map[string]bool, chatMentionMaxRows)
	for _, p := range members {
		if len(out) >= chatMentionMaxRows {
			break
		}
		if !chatMentionMatches(p, prefix) {
			continue
		}
		token := strings.ToLower(chatProfileSearchText(p))
		if token == "" || seen[token] {
			continue
		}
		seen[token] = true
		out = append(out, p)
	}
	return out
}

// chatMentionRefresh recomputes the open list for the current draft. It is
// called from the renderer and from key handling; Source keeps it from walking
// the whole history on every idle frame.
func chatMentionRefresh() {
	if chatSelectionBar.open || chatOverlayOpen() {
		chatMention.Active = false
		chatMention.Rows = nil
		return
	}
	draft := chatInputText
	if chatMention.suppressed != "" {
		if chatMention.suppressed == draft {
			chatMention.Active = false
			chatMention.Rows = nil
			return
		}
		chatMention.suppressed = ""
	}
	if draft == chatMention.Source {
		return
	}
	chatMention.Source = draft
	start, prefix, ok := chatMentionToken(draft)
	if !ok {
		chatMention.Active = false
		chatMention.Rows = nil
		chatMention.Focus = 0
		return
	}
	rows := chatMentionCandidates(prefix)
	chatMention.Start = start
	chatMention.Prefix = prefix
	chatMention.Rows = rows
	chatMention.Focus = 0
	chatMention.Active = len(rows) > 0
}

// chatMentionMove moves the highlight in the open list.
func chatMentionMove(delta int) {
	if !chatMention.Active || len(chatMention.Rows) == 0 {
		return
	}
	next := chatMention.Focus + delta
	if next < 0 || next >= len(chatMention.Rows) {
		return
	}
	chatMention.Focus = next
	PlayNavSound()
}

// chatMentionInsert puts the highlighted name into the draft in place of the
// open @token. It reports false when there is nothing to insert.
func chatMentionInsert(p chatMemberProfile) bool {
	token := chatProfileSearchText(p)
	if token == "" || !chatMention.Active {
		return false
	}
	if chatMention.Start < 0 || chatMention.Start > len(chatInputText) {
		return false
	}
	// The draft may have been edited since the list was built (a paste, a
	// clipboard insert). Only replace the token the list was shown for.
	tokenAt := "@" + chatMention.Prefix
	if !strings.HasPrefix(chatInputText[chatMention.Start:], tokenAt) {
		return false
	}
	chatInputText = chatInputText[:chatMention.Start] + token
	chatMention.Active = false
	chatMention.Rows = nil
	chatMention.Source = chatInputText
	chatMention.suppressed = ""
	PlayActivateSound()
	return true
}

// chatMentionInsertFocused finishes the highlighted row.
func chatMentionInsertFocused() bool {
	if !chatMention.Active || chatMention.Focus < 0 || chatMention.Focus >= len(chatMention.Rows) {
		return false
	}
	return chatMentionInsert(chatMention.Rows[chatMention.Focus])
}

// chatMentionSuppress closes the list without touching the draft. Esc uses it
// while typing: the token stays as text, but the list does not pop back until
// the next keystroke.
func chatMentionSuppress() {
	if !chatMention.Active {
		return
	}
	chatMention.Active = false
	chatMention.Rows = nil
	chatMention.suppressed = chatInputText
}

// chatMentionProfile finds the member a finished @token names. The lookup is
// by the same collapsed spelling the composer inserts, so a click on an old
// mention opens that person's card.
func chatMentionProfile(token string) (chatMemberProfile, bool) {
	token = strings.TrimPrefix(strings.TrimSpace(token), "@")
	if token == "" {
		return chatMemberProfile{}, false
	}
	want := strings.ToLower(strings.ReplaceAll(token, " ", ""))
	for _, p := range chatMembersList() {
		have := strings.TrimPrefix(chatProfileSearchText(p), "@")
		if strings.EqualFold(strings.ReplaceAll(have, " ", ""), want) {
			return p, true
		}
	}
	return chatMemberProfile{}, false
}

// chatDrawMentionPopup draws the open list in rect.
func chatDrawMentionPopup(renderer *sdl.Renderer, config *Config, fonts chatFonts, rect sdl.Rect) {
	chatMention.RowRects = chatMention.RowRects[:0]
	chatMention.Rect = rect
	if rect.H <= 0 || !chatMention.Active || len(chatMention.Rows) == 0 {
		return
	}
	radius := chatPx(14)
	chatFillRound(renderer, rect, radius, glassA(22))
	chatStrokeRound(renderer, rect, radius, glassA(34))
	pad := chatMentionPad()
	rowH := chatMentionRowH()
	accent := glassAccent()
	avatar := chatPx(26)
	for i, p := range chatMention.Rows {
		r := sdl.Rect{X: rect.X + pad, Y: rect.Y + pad + int32(i)*rowH, W: rect.W - 2*pad, H: rowH}
		if i == chatMention.Focus {
			chatFillRound(renderer, r, chatPx(10), WithAlpha(accent, 42))
		}
		ax := r.X + chatPx(8)
		ay := r.Y + (r.H-avatar)/2
		renderChatAvatar(renderer, config, fonts.meta, ax, ay, avatar, p.Name, p.AvatarURL, senderColorForName(p.Name))
		nameX := ax + avatar + chatPx(10)
		nameCol := senderColorForName(p.Name)
		if p.Local {
			nameCol = accent
		}
		ny := r.Y + (r.H-int32(fonts.meta.Height()))/2
		source := chatProfileSource(p)
		sourceW, _ := measureText(fonts.meta, source)
		nameMax := r.X + r.W - chatPx(8) - sourceW - chatPx(12) - nameX
		if nameMax > chatPx(24) {
			chatDrawSenderName(renderer, config, fonts.meta, p.Name, nameCol, nameX, ny, nameMax)
			chatText(renderer, config, fonts.meta, source, ColorTextTertiary(), r.X+r.W-sourceW-chatPx(8), ny)
		} else {
			chatDrawSenderName(renderer, config, fonts.meta, p.Name, nameCol, nameX, ny, r.X+r.W-nameX-chatPx(8))
		}
		chatMention.RowRects = append(chatMention.RowRects, r)
	}
}

// chatMentionRowAt returns the row under a point, or -1.
func chatMentionRowAt(mx, my int32) int {
	for i, r := range chatMention.RowRects {
		if r.W > 0 && pointInRect(mx, my, r) {
			return i
		}
	}
	return -1
}

// chatMentionTextAt finds the mention token at a point inside a drawn bubble.
// The renderer records the token with each drawn run; this is just the lookup
// used by a click.
func chatMentionTextAt(mx, my int32) (string, bool) {
	for i := len(chatMentionHits) - 1; i >= 0; i-- {
		h := chatMentionHits[i]
		if h.rect.W > 0 && pointInRect(mx, my, h.rect) {
			return h.token, true
		}
	}
	return "", false
}

// chatMentionHit is one drawn @name in a bubble.
type chatMentionHit struct {
	rect  sdl.Rect
	token string
}

var chatMentionHits []chatMentionHit

// clearChatMentionHits forgets the previous frame's mention hit boxes.
func clearChatMentionHits() {
	chatMentionHits = chatMentionHits[:0]
	chatMention.RowRects = chatMention.RowRects[:0]
	chatMention.Rect = sdl.Rect{}
}
