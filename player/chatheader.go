package main

// chatheader.go — the tab strip's chips (the name, People and Share) on the pad.
//
// The three chips at the right of Chat's tab strip were click-only: a pad could
// not land on them, so renaming, opening the member list and sharing the screen
// needed the virtual mouse. Up from the top of the conversation (or from the
// composer with a short history) now puts the highlight on the rightmost chip;
// Left and Right walk the chips on screen, A runs the one under the highlight
// (the same action as a click), Down returns to the conversation and Up or B
// leaves the chips for the top bar or the chat as before.
//
// Only the chips actually drawn take focus, so a narrow screen that dropped one
// never focuses an empty rectangle.

// chatHeaderChip names one chip of the tab strip.
type chatHeaderChip int

const (
	chatHeaderShare chatHeaderChip = iota
	chatHeaderPlugShare
	chatHeaderPlugDownload
	chatHeaderPeople
	chatHeaderName
)

// chatHeaderChipFocus is the chip with the pad's focus, or -1 for none.
var chatHeaderChipFocus chatHeaderChip = -1

// chatHeaderHasFocus reports whether the pad is on a strip chip.
func chatHeaderHasFocus() bool { return chatHeaderChipFocus >= 0 }

// chatHeaderClear takes the focus off the strip.
func chatHeaderClear() { chatHeaderChipFocus = -1 }

// chatHeaderChips lists the chips drawn in the tab strip now, left to right.
func chatHeaderChips() []chatHeaderChip {
	var out []chatHeaderChip
	if chatPlugShareRect.W > 0 {
		out = append(out, chatHeaderPlugShare)
	}
	if chatPlugDownloadRect.W > 0 {
		out = append(out, chatHeaderPlugDownload)
	}
	if chatHeaderShareRect.W > 0 {
		out = append(out, chatHeaderShare)
	}
	if chatHeaderMembersRect.W > 0 {
		out = append(out, chatHeaderPeople)
	}
	if chatNameRect.W > 0 {
		out = append(out, chatHeaderName)
	}
	return out
}

// chatHeaderEnter puts the focus on the rightmost chip. It reports false when
// no chip is on screen, so the caller can fall back to the top bar.
func chatHeaderEnter() bool {
	chips := chatHeaderChips()
	if len(chips) == 0 {
		return false
	}
	chatHeaderChipFocus = chips[len(chips)-1]
	chatClearComposerFocus()
	chatSuggestFocus = -1
	PlayNavSound()
	return true
}

// chatHeaderEnterFirst puts the focus on the leftmost drawn chip (Share). It
// is the way in from the composer's Send button: Right from Send lands on
// Share, and Right again walks People, then the name.
func chatHeaderEnterFirst() bool {
	chips := chatHeaderChips()
	if len(chips) == 0 {
		return false
	}
	chatHeaderChipFocus = chips[0]
	chatClearComposerFocus()
	chatSuggestFocus = -1
	PlayNavSound()
	return true
}

// chatHeaderMove walks the highlight by dx chips, left or right. It reports
// false when the pad is not on the strip.
func chatHeaderMove(dx int) bool {
	if !chatHeaderHasFocus() {
		return false
	}
	chips := chatHeaderChips()
	at := -1
	for i, c := range chips {
		if c == chatHeaderChipFocus {
			at = i
		}
	}
	if at < 0 {
		// The focused chip scrolled off a narrow strip: fall back to the
		// rightmost one still drawn.
		if len(chips) == 0 {
			chatHeaderClear()
			return true
		}
		chatHeaderChipFocus = chips[len(chips)-1]
		return true
	}
	next := at + dx
	if next < 0 {
		next = 0
	}
	if next >= len(chips) {
		next = len(chips) - 1
	}
	if next != at {
		chatHeaderChipFocus = chips[next]
		PlayNavSound()
	}
	return true
}

// chatHeaderActivate runs the focused chip's action, the same one a click runs.
func chatHeaderActivate(config *Config) {
	chip := chatHeaderChipFocus
	chatHeaderClear()
	switch chip {
	case chatHeaderShare:
		PlayActivateSound()
		chatShareScreen(config)
	case chatHeaderPlugShare:
		plugShareOpenShare()
	case chatHeaderPlugDownload:
		plugShareOpenDownload()
	case chatHeaderPeople:
		PlayActivateSound()
		openChatMembers()
	case chatHeaderName:
		PlayActivateSound()
		vkOpenName()
	}
}
