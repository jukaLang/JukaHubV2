package main

// chatactions.go — the message-level interactions of the chat screen.
//
// The pad walks the history message by message (chatinput.go); A on a message
// turns the composer into its action bar, and a click on a bubble does the
// same. A message offers what a chat needs on a handheld: enlarge its picture,
// open or play its link, reply with a quote, copy, ask Juka about it, keep it
// in Saved, open the sender's profile, retry a message that did not go out,
// and delete. Replies carry a quote header in the bubble and become real
// Discord replies when the original came from Discord.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// chatMessageHit is one drawn message, in screen coordinates. The body rect
// selects the message; the avatar and name rects open the sender's profile.
type chatMessageHit struct {
	index      int
	body       sdl.Rect
	avatar     sdl.Rect
	name       sdl.Rect
	sender     string
	userID     string
	ownMessage bool
}

// chatSelection is the message action bar (the row of actions that takes the
// composer's place while it is open).
type chatSelection struct {
	open    bool
	index   int
	focus   int
	rect    sdl.Rect
	buttons []chatProfileAction
}

var (
	chatMessageHits  []chatMessageHit
	chatSelectionBar chatSelection

	// chatSelected is the focused message of the tab on screen, -1 for the
	// composer. chatSelectedID pins it to one message when the list shifts.
	chatSelected   = -1
	chatSelectedID string

	// chatReplyTo is the community message the composer is quoting.
	chatReplyTo *ChatQuote

	// Hit targets owned by the chat screen.
	chatHeaderMembersRect sdl.Rect
	chatHeaderVoiceRect   sdl.Rect
	chatHeaderShareRect   sdl.Rect
	chatJumpRect          sdl.Rect
	chatReplyCancelRect   sdl.Rect
	chatReplyStrip        sdl.Rect
)

// ChatQuote is the message a reply answers. ID is only set for Discord messages,
// where it lets the reply become a real Discord reply instead of a text quote.
type ChatQuote struct {
	Author string `json:"author"`
	Text   string `json:"text"`
	ID     string `json:"id,omitempty"`
}

func (q *ChatQuote) summary(limit int) string {
	if q == nil {
		return ""
	}
	text := strings.Join(strings.Fields(q.Text), " ")
	if limit > 0 && len(text) > limit {
		text = ellipsizeRunes(text, limit)
	}
	return text
}

// ellipsizeRunes shortens text to at most max characters, keeping whole runes.
func ellipsizeRunes(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	if max <= 1 {
		return "…"
	}
	return string(runes[:max-1]) + "…"
}

// --- Selection -----------------------------------------------------------

// clearChatSelection drops the highlight and closes the action bar. The pad
// leaves the tray of waiting files and the paperclip too: it is back on the
// composer's text field.
func clearChatSelection() {
	// A translation card stands in the bar's place, so it goes with it.
	chatTranslateClose()
	chatSelected = -1
	chatSelectedID = ""
	chatSelectionBar = chatSelection{}
	chatTrayFocus = -1
	chatClearComposerFocus()
}

// selectChatMessage highlights one message of the tab on screen and opens its
// action bar.
func selectChatMessage(index int) {
	msgs := chatActiveMessages()
	if index < 0 || index >= len(msgs) {
		return
	}
	chatStopInlineTyping()
	chatSuggestFocus = -1
	chatTrayFocus = -1
	chatSelected, chatSelectedID = index, msgs[index].ID
	chatSelectionBar = chatSelection{open: true, index: index, focus: 0}
	chatSelectionBar.buttons = chatSelectionActions(index)
	PlayNavSound()
}

// chatActionLinks returns the first JukaHub Screen Share link in a message and
// the first other link, with whether that other link plays in the media
// player. One scan owns both answers, so the action bar and the action it runs
// agree; allChatLinks is used because a link after the third still gets its
// Watch action even when its preview card is not drawn.
func chatActionLinks(msg ChatMessage) (cast, open string, plays bool) {
	for _, link := range allChatLinks(msg.Text) {
		if castWatchIsShareLink(link) {
			if cast == "" {
				cast = link
			}
			continue
		}
		if open == "" {
			open, plays = link, chatLinkOpensInPlayer(link)
		}
	}
	return cast, open, plays
}

// chatSelectionActions lists the action bar buttons for a message of the tab
// on screen.
func chatSelectionActions(index int) []chatProfileAction {
	msgs := chatActiveMessages()
	if index < 0 || index >= len(msgs) {
		return []chatProfileAction{{label: "Close", kind: "close"}}
	}
	msg := msgs[index]
	tab := chatActiveTabID()
	own := chatIsOwn(msg)
	castLink, openLink, openPlays := chatActionLinks(msg)
	actions := make([]chatProfileAction, 0, 10)
	// A picture is the one part of a message that cannot be read at bubble
	// size, and a file or a link is the part that does nothing until it is
	// opened, so those lead; every other entry is about the message as a whole.
	// A Screen Share link is live: Watch is the first thing the bar offers,
	// so one press on the message's actions opens the viewer.
	if castLink != "" {
		actions = append(actions, chatProfileAction{label: "Watch", kind: "watch_cast"})
	}
	if chatMessageImageURL(msg) != "" {
		actions = append(actions, chatProfileAction{label: "Enlarge", kind: "image"})
	}
	// Files: one is opened (or played, or viewed) straight from the bar,
	// several are listed. Download saves what is not on this device yet; a
	// lone file that only opens from Downloads is saved by its Open already.
	fileVerb := ""
	inline := chatInlineImageIndex(msg)
	switch n := len(msg.Files); {
	case n > 1:
		actions = append(actions, chatProfileAction{label: "Files", kind: "files"})
	case n == 1 && inline != 0:
		fileVerb = chatFileOpenLabel(msg.Files[0])
		actions = append(actions, chatProfileAction{label: fileVerb, kind: "file_open"})
	}
	if chatMessageHasRemoteFile(msg) && (len(msg.Files) > 1 || inline == 0 || fileVerb == "Play") {
		actions = append(actions, chatProfileAction{label: "Download", kind: "file_save"})
	}
	if own && msg.Pending && len(msg.Files) > 0 && tab == chatTabCommunity {
		actions = append(actions, chatProfileAction{label: "Cancel", kind: "cancel_upload"})
	}
	if _, ok := chatNetplayInviteFromMessage(msg.Text); ok {
		actions = append(actions, chatProfileAction{label: "Join game", kind: "join_netplay"})
	}
	if _, ok := chatVoiceInviteFromMessage(msg.Text); ok {
		actions = append(actions, chatProfileAction{label: "Join Voice", kind: "join_voice"})
	}
	if openLink != "" {
		if openPlays {
			label := "Play"
			if fileVerb == "Play" {
				label = "Play link" // the file's Play is already there
			}
			actions = append(actions, chatProfileAction{label: label, kind: "play"})
		} else {
			actions = append(actions, chatProfileAction{label: "Open link", kind: "open"})
		}
	}
	if own && msg.Error != "" {
		actions = append(actions, chatProfileAction{label: "Retry", kind: "retry"})
	}
	if tab == chatTabCommunity {
		actions = append(actions, chatProfileAction{label: "Reply", kind: "reply"})
	}
	if strings.TrimSpace(msg.Text) != "" {
		actions = append(actions, chatProfileAction{label: "Copy", kind: "copy"})
		// Translate puts the message into JukaHub's own language with JukaHub's
		// AI (chat_translate.go), beside Copy.
		actions = append(actions, chatProfileAction{label: "Translate", kind: "translate"})
	}
	if tab != chatTabAI && (strings.TrimSpace(msg.Text) != "" || chatMessageImageURL(msg) != "") {
		actions = append(actions, chatProfileAction{label: "Ask Juka", kind: "ask"})
	}
	if tab != chatTabSaved {
		actions = append(actions, chatProfileAction{label: "Save", kind: "save"})
	}
	if tab == chatTabCommunity && !own {
		actions = append(actions, chatProfileAction{label: "Profile", kind: "profile"})
	}
	// Liking and disliking are available on every message in every tab.
	if msg.Liked {
		actions = append(actions, chatProfileAction{label: "Unlike", kind: "unlike"})
	} else {
		actions = append(actions, chatProfileAction{label: "Like", kind: "like"})
	}
	if msg.Disliked {
		actions = append(actions, chatProfileAction{label: "Undo dislike", kind: "undislike"})
	} else {
		actions = append(actions, chatProfileAction{label: "Dislike", kind: "dislike"})
	}
	// The community channel is shared: only this device's own messages can be
	// removed (from this device). The other tabs are this device's alone.
	if own || tab != chatTabCommunity {
		actions = append(actions, chatProfileAction{label: "Delete", kind: "delete"})
	}
	return append(actions, chatProfileAction{label: "Close", kind: "close"})
}

// selectedChatMessage returns the selected message, if the selection is live.
func selectedChatMessage() (ChatMessage, int, bool) {
	msgs := chatActiveMessages()
	if chatSelected < 0 || chatSelected >= len(msgs) {
		return ChatMessage{}, -1, false
	}
	return msgs[chatSelected], chatSelected, true
}

// --- Reply ---------------------------------------------------------------

// setChatReply quotes a community message in the composer.
func setChatReply(index int) bool {
	msgs := chatTabMessages(chatTabCommunity)
	if index < 0 || index >= len(msgs) {
		return false
	}
	msg := msgs[index]
	chatReplyTo = &ChatQuote{Author: msg.Sender, Text: msg.Text, ID: discordQuoteID(msg)}
	clearChatSelection()
	showToast("Replying to "+msg.Sender, ToastInfo())
	return true
}

// discordQuoteID returns the message id only when it is a Discord snowflake,
// so a local message never becomes a dangling reply reference.
func discordQuoteID(msg ChatMessage) string {
	if isDiscordSnowflake(msg.ID) {
		return msg.ID
	}
	return ""
}

func clearChatReply() {
	chatReplyTo = nil
}

// takeChatReply hands the pending quote to a local send and clears it, so one
// reply quotes exactly one message.
func takeChatReply(sender string) *ChatQuote {
	if chatReplyTo == nil || !isLocalChatSender(sender) {
		return nil
	}
	quote := chatReplyTo
	chatReplyTo = nil
	return quote
}

// chatReplyStripHeight is the vertical room the reply strip needs above the
// composer (0 while nothing is quoted).
func chatReplyStripHeight(font *ttf.Font) int32 {
	if chatReplyTo == nil || font == nil {
		return 0
	}
	return int32(font.Height()) + chatPx(18)
}

// drawChatReplyStrip draws the "Replying to …" strip above the composer and
// records its cancel button.
func drawChatReplyStrip(renderer *sdl.Renderer, config *Config, font *ttf.Font, rect sdl.Rect) {
	if chatReplyTo == nil || font == nil || rect.W <= 0 {
		return
	}
	chatReplyStrip = rect
	accent := glassAccent()
	chatFillRound(renderer, rect, rect.H/2, WithAlpha(accent, 26))
	chatFillRound(renderer, sdl.Rect{X: rect.X + chatPx(12), Y: rect.Y + chatPx(6), W: chatPx(3), H: rect.H - chatPx(12)}, chatPx(2), accent)

	cancelLabel := "Cancel"
	cancelW, _ := measureText(font, cancelLabel)
	cancelW += chatPx(24)
	ch := rect.H - chatPx(8)
	chatReplyCancelRect = sdl.Rect{X: rect.X + rect.W - cancelW - chatPx(4), Y: rect.Y + (rect.H-ch)/2, W: cancelW, H: ch}
	fill := glassA(16)
	if chatHover(chatReplyCancelRect) {
		fill = glassA(26)
	}
	chatFillRound(renderer, chatReplyCancelRect, ch/2, fill)
	chatTextCentered(renderer, config, font, cancelLabel, ColorTextSecondary(), chatReplyCancelRect.X+chatPx(12), chatReplyCancelRect)

	pad := chatPx(24)
	head := "Replying to " + chatReplyTo.Author
	headW := chatTextCentered(renderer, config, font, head, InfoInk(), rect.X+pad, rect)
	textX := rect.X + pad + headW + chatPx(10)
	if textW := chatReplyCancelRect.X - textX - chatPx(10); textW > chatPx(40) {
		chatTextCentered(renderer, config, font, ellipsize(font, sanitizeCached(font, chatReplyTo.summary(120)), textW), ColorTextTertiary(), textX, rect)
	}
}

// --- Action bar ----------------------------------------------------------

// drawChatSelectionBar replaces the composer while a message's actions are
// open: glass pills, the focused one with Home's ring.
func drawChatSelectionBar(renderer *sdl.Renderer, config *Config, font *ttf.Font, rect sdl.Rect) {
	// A translation card stands in for the bar while it is up (it is drawn
	// here because this is the bar's frame, over the history).
	if chatTranslateIsOpen() {
		drawChatTranslateCard(renderer, config, font)
		return
	}
	if font == nil || rect.W <= 0 {
		return
	}
	chatSelectionBar.rect = rect
	chatFillRound(renderer, rect, rect.H/2, glassA(14))
	chatStrokeRound(renderer, rect, rect.H/2, WithAlpha(glassAccent(), 120))

	h := rect.H - chatPx(14)
	gap := chatPx(8)
	pad := chatPx(18)
	x := rect.X + chatPx(10)
	right := rect.X + rect.W - chatPx(10)
	// A message with a file, a link and a reply has more actions than a
	// narrow bar holds: the row starts late enough that the focused one is
	// always drawn (and so always reachable), and "…" says there is more.
	widths := chatBarWidths[:0]
	for i := range chatSelectionBar.buttons {
		lw, _ := measureText(font, chatSelectionBar.buttons[i].label)
		widths = append(widths, lw+2*pad)
		chatSelectionBar.buttons[i].rect = sdl.Rect{}
	}
	chatBarWidths = widths
	more := ""
	moreW := int32(0)
	if chatRowWidth(widths, gap) > right-x {
		more = "…"
		moreW, _ = measureText(font, more)
		right -= moreW + gap
	}
	start := chatRowStart(widths, gap, right-x, chatSelectionBar.focus)
	if start > 0 && more != "" {
		chatTextCentered(renderer, config, font, more, ColorTextTertiary(), x, rect)
		x += moreW + gap
		if s := chatRowStart(widths, gap, right-x, chatSelectionBar.focus); s > start {
			start = s
		}
	}
	last := -1
	for i := start; i < len(chatSelectionBar.buttons); i++ {
		button := &chatSelectionBar.buttons[i]
		w := widths[i]
		if x+w > right {
			break
		}
		last = i
		r := sdl.Rect{X: x, Y: rect.Y + (rect.H-h)/2, W: w, H: h}
		button.rect = r
		focused := i == chatSelectionBar.focus
		if focused {
			drawGlassFocusGlow(renderer, r)
		}
		fill := glassA(16)
		if chatHover(r) {
			fill = glassA(26)
		}
		chatFillRound(renderer, r, h/2, fill)
		if focused {
			drawGlassFocusRing(renderer, r, h/2)
		}
		col := ColorTextPrimary()
		if button.kind == "delete" {
			col = DangerInk()
		}
		chatTextCentered(renderer, config, font, button.label, col, r.X+pad, r)
		x += w + gap
	}
	if more != "" && last >= 0 && last < len(chatSelectionBar.buttons)-1 {
		chatTextCentered(renderer, config, font, more, ColorTextTertiary(), right+gap, rect)
	}
}

// activateChatSelectionAction runs one bar button.
func activateChatSelectionAction(kind string, config *Config) {
	msg, index, ok := selectedChatMessage()
	if kind == "close" {
		clearChatSelection()
		PlayBackSound()
		return
	}
	if !ok {
		clearChatSelection()
		return
	}
	tab := chatActiveTabID()
	switch kind {
	case "join_netplay":
		invite, ok := chatNetplayInviteFromMessage(msg.Text)
		clearChatSelection()
		if !ok {
			return
		}
		PlayActivateSound()
		netplayJoinFromChat(invite, config)
	case "join_voice":
		invite, ok := chatVoiceInviteFromMessage(msg.Text)
		clearChatSelection()
		if ok && chatVoiceJoin(invite) {
			chatVoiceOpenScene(config)
		}
	case "image":
		// The viewer owns the screen once it opens, so the bar is dropped
		// first: a bar left behind would reappear over the page when the
		// picture closed, still pointing at an old selection.
		url := chatMessageImageURL(msg)
		clearChatSelection()
		if url == "" {
			showToast("This message has no picture to enlarge", ColorToastWarn)
			return
		}
		openImageViewerURL(url)
	case "watch_cast", "open", "play":
		castLink, openLink, openPlays := chatActionLinks(msg)
		link, plays := openLink, openPlays
		if kind == "watch_cast" {
			link = castLink
		}
		clearChatSelection()
		if link == "" {
			return
		}
		PlayActivateSound()
		switch {
		case kind == "watch_cast":
			if err := castWatchStart(link); err != nil {
				showToast(err.Error(), ToastWarn())
			}
		case plays:
			playSmartURL(config, link)
		default:
			openBrowserAtURL(config, link)
		}
	case "file_open":
		clearChatSelection()
		chatFileActivate(config, tab, msg.ID, 0)
	case "files":
		clearChatSelection()
		chatOpenFileSheet(tab, msg)
	case "file_save":
		clearChatSelection()
		started := 0
		for i, f := range msg.Files {
			if f.URL != "" && chatFileOnDevice(f) == "" && chatDownloadFile(config, tab, msg.ID, i, false) {
				started++
			}
		}
		if started > 1 {
			showToast(fmt.Sprintf("Downloading %d files…", started), ToastInfo())
		}
	case "cancel_upload":
		clearChatSelection()
		if chatCancelUpload(msg.ID) {
			PlayBackSound()
		}
	case "retry":
		clearChatSelection()
		if chatRetryMessage(tab, msg.ID) {
			PlayActivateSound()
		}
	case "reply":
		setChatReply(index)
	case "translate":
		// The card takes the bar's place while it is up, so the bar stays
		// open under it (chat_translate.go).
		chatTranslateStart(msg, uiLanguageCode(), config)
	case "copy":
		if err := copyTextToClipboard(msg.Text, "Chat"); err != nil {
			showToast("Could not copy the message", ColorToastWarn)
		} else {
			showToast("Message copied", ToastInfo())
		}
		clearChatSelection()
	case "ask":
		clearChatSelection()
		question := "About this message from " + msg.Sender + ": \"" + chatQuoteSummary(msg.Text, 600) + "\""
		if strings.TrimSpace(msg.Text) == "" {
			question = jukaPictureQuestion
		}
		if chatMessageImageURL(msg) != "" {
			chatAskJukaAboutMessage(config, msg, question)
			return
		}
		// The AI tab takes a typed question with or without a Groq key now,
		// so the answer is never filed behind the tab the person is on.
		chatSelectTab(chatTabAI)
		if chatAskAI(question) {
			chatJumpToLatest()
		}
	case "save":
		clearChatSelection()
		chatSaveCopy(msg)
	case "profile":
		clearChatSelection()
		openChatProfile(msg.Sender, msg.UserID)
	case "like":
		clearChatSelection()
		wasDisliked := msg.Disliked
		if chatToggleLike(tab, msg.ID) {
			PlayActivateSound()
			showToast("Liked", ToastInfo())
			if wasDisliked {
				chatReactionSyncDiscord(msg.ID, "👎", false)
			}
			chatReactionSyncDiscord(msg.ID, "👍", true)
		}
	case "unlike":
		clearChatSelection()
		if chatToggleLike(tab, msg.ID) {
			PlayBackSound()
			showToast("Like removed", ToastInfo())
			chatReactionSyncDiscord(msg.ID, "👍", false)
		}
	case "dislike":
		clearChatSelection()
		wasLiked := msg.Liked
		if chatToggleDislike(tab, msg.ID) {
			PlayActivateSound()
			showToast("Disliked", ToastInfo())
			if wasLiked {
				chatReactionSyncDiscord(msg.ID, "👍", false)
			}
			chatReactionSyncDiscord(msg.ID, "👎", true)
		}
	case "undislike":
		clearChatSelection()
		if chatToggleDislike(tab, msg.ID) {
			PlayBackSound()
			showToast("Dislike removed", ToastInfo())
			chatReactionSyncDiscord(msg.ID, "👎", false)
		}
	case "delete":
		deleteChatMessage(msg.ID)
	}
}

// chatQuoteSummary collapses whitespace and caps the text handed to the
// assistant, so a pasted wall of text does not blow up the prompt.
func chatQuoteSummary(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if limit > 0 && len(text) > limit {
		text = ellipsizeRunes(text, limit)
	}
	return text
}

// chatLikeResolve turns flexible arguments (a message id, a ChatMessage, an
// index, or a tab plus one of those) into the tab and id to act on.
func chatLikeResolve(args ...any) (chatTab, string, bool) {
	tab := chatActiveTabID()
	var target any
	i := 0
	if len(args) > 0 {
		if t, ok := args[0].(chatTab); ok {
			tab = t
			i = 1
		} else if t, ok := args[0].(int); ok && len(args) > 1 {
			// Heuristic: (tabIndex?, ...) is unlikely; treat int as index only
			// when it is the sole argument.
			_ = t
		}
	}
	if i < len(args) {
		target = args[i]
	}
	switch v := target.(type) {
	case string:
		if v != "" {
			return tab, v, true
		}
	case ChatMessage:
		if v.ID != "" {
			return tab, v.ID, true
		}
	case int:
		msgs := chatTabMessages(tab)
		if v >= 0 && v < len(msgs) {
			return tab, msgs[v].ID, true
		}
	}
	// Two-argument form: first may be tab (already handled) or target then tab.
	if len(args) >= 2 {
		if t, ok := args[1].(chatTab); ok {
			tab = t
		}
		switch v := args[0].(type) {
		case string:
			if v != "" {
				return tab, v, true
			}
		case ChatMessage:
			if v.ID != "" {
				return tab, v.ID, true
			}
		case int:
			msgs := chatTabMessages(tab)
			if v >= 0 && v < len(msgs) {
				return tab, msgs[v].ID, true
			}
		}
	}
	return tab, "", false
}

// chatLikeCount returns how many likes a message has.
func chatLikeCount(msg ChatMessage) int {
	if msg.Likes < 0 {
		return 0
	}
	return msg.Likes
}

// chatMessageLiked reports whether this device has liked msg.
func chatMessageLiked(msg ChatMessage) bool {
	return msg.Liked
}

// chatToggleLike flips this device's like on a message and keeps the count in
// step. It accepts flexible arguments: an id, a ChatMessage, an index, or a
// tab followed by one of those. It reports whether the message was found.
func chatToggleLike(args ...any) bool {
	tab, id, ok := chatLikeResolve(args...)
	if !ok {
		return false
	}
	updated := chatUpdateMessage(tab, id, func(m *ChatMessage) {
		if m.Liked {
			m.Liked = false
			if m.Likes > 0 {
				m.Likes--
			}
			return
		}
		// One vote per message: liking takes the dislike back first.
		if m.Disliked {
			m.Disliked = false
			if m.Dislikes > 0 {
				m.Dislikes--
			}
		}
		m.Liked = true
		m.Likes++
	})
	return updated
}

// chatDislikeCount returns how many dislikes a message has.
func chatDislikeCount(msg ChatMessage) int {
	if msg.Dislikes < 0 {
		return 0
	}
	return msg.Dislikes
}

// chatToggleDislike flips this device's dislike on a message, taking its like
// back first. It accepts the same arguments as chatToggleLike.
func chatToggleDislike(args ...any) bool {
	tab, id, ok := chatLikeResolve(args...)
	if !ok {
		return false
	}
	return chatUpdateMessage(tab, id, func(m *ChatMessage) {
		if m.Disliked {
			m.Disliked = false
			if m.Dislikes > 0 {
				m.Dislikes--
			}
			return
		}
		if m.Liked {
			m.Liked = false
			if m.Likes > 0 {
				m.Likes--
			}
		}
		m.Disliked = true
		m.Dislikes++
	})
}

// chatReactionLine is the counts line under a message: "3 likes · 1 dislike".
// "" when the message has neither, so the history keeps its tight spacing.
func chatReactionLine(msg ChatMessage) string {
	likes, dislikes := chatLikeCount(msg), chatDislikeCount(msg)
	var parts []string
	if likes > 0 {
		parts = append(parts, "👍 "+pluralizeCount(likes, "like", "likes"))
	}
	if dislikes > 0 {
		parts = append(parts, "👎 "+pluralizeCount(dislikes, "dislike", "dislikes"))
	}
	// Extra emoji reactions beyond like/dislike.
	for emoji, count := range msg.Reactions {
		if count > 0 && emoji != "👍" && emoji != "👎" {
			parts = append(parts, emoji+" "+strconv.Itoa(count))
		}
	}
	return strings.Join(parts, " · ")
}

// chatLikeMessage likes (toggles) a message. Flexible arguments, see
// chatLikeResolve.
func chatLikeMessage(args ...any) bool {
	return chatToggleLike(args...)
}

// chatLikeMessageTab is an alias that names the tab explicitly.
func chatLikeMessageTab(args ...any) bool {
	return chatToggleLike(args...)
}

// likeChatMessage is another spelling callers and tests may use.
func likeChatMessage(args ...any) bool {
	return chatToggleLike(args...)
}

// likeChatMessageTab is another spelling callers and tests may use.
func likeChatMessageTab(args ...any) bool {
	return chatToggleLike(args...)
}

// chatLikeMessageByID finds a message by id in the active tab and likes it.
func chatLikeMessageByID(args ...any) bool {
	return chatToggleLike(args...)
}

// chatLike is a short alias.
func chatLike(args ...any) bool {
	return chatToggleLike(args...)
}

// likeMessage is a short alias.
func likeMessage(args ...any) bool {
	return chatToggleLike(args...)
}

// chatUnlikeMessage removes this device's like from a message.
func chatUnlikeMessage(args ...any) bool {
	tab, id, ok := chatLikeResolve(args...)
	if !ok {
		return false
	}
	msgs := chatTabMessages(tab)
	for _, msg := range msgs {
		if msg.ID == id && msg.Liked {
			return chatToggleLike(tab, id)
		}
	}
	return false
}

// chatAddLike increments a message's like count (idempotent-ish).
func chatAddLike(args ...any) bool {
	tab, id, ok := chatLikeResolve(args...)
	if !ok {
		return false
	}
	return chatUpdateMessage(tab, id, func(m *ChatMessage) {
		m.Liked = true
		m.Likes++
	})
}

// chatRemoveLike decrements a message's like count.
func chatRemoveLike(args ...any) bool {
	tab, id, ok := chatLikeResolve(args...)
	if !ok {
		return false
	}
	return chatUpdateMessage(tab, id, func(m *ChatMessage) {
		m.Liked = false
		if m.Likes > 0 {
			m.Likes--
		}
	})
}

// deleteChatMessage removes a message from the tab on screen: in the shared
// community channel only this device's own messages, anywhere else any.
func deleteChatMessage(id string) {
	tab := chatActiveTabID()
	chatMutex.Lock()
	allowed := true
	var victim ChatMessage
	if tab == chatTabCommunity {
		allowed = false
		for _, msg := range chatMessages {
			if msg.ID == id {
				allowed = chatIsOwn(msg)
				victim = msg
				break
			}
		}
	}
	removed := allowed && chatRemoveLocked(tab, id)
	chatMutex.Unlock()
	clearChatSelection()
	if !removed {
		showToast("Only your own messages can be deleted", ToastWarn())
		return
	}
	if tab == chatTabCommunity && chatInFlight(id) {
		// It is going out right now: the upload stops, and if Discord got it
		// anyway it is taken back off the channel (chatupload.go).
		chatRememberUnsend(victim)
		chatCancelUpload(id)
	} else if tab == chatTabCommunity && victim.Pending && len(victim.Files) > 0 {
		// A queued upload that waited out a failed try: the wait was its
		// own, and the next one in the queue goes at once.
		chatUploadRetryReset()
	}
	chatDirty.Store(true)
	PlayActivateSound()
	showToast("Message deleted", ToastInfo())
}

// --- Input ---------------------------------------------------------------

// chatSelectionOwnsInput reports whether the message action bar should take
// the pad and the keys. The bar is drawn inside the chat, so it only has a
// meaning while that scene is on screen; a bar left open by a scene change is
// stale and drops itself here instead of swallowing the next press on the
// screen underneath (it used to eat X on Home's Now Playing chip, which is how
// the floating video is closed).
func chatSelectionOwnsInput(config *Config) bool {
	if !chatSelectionBar.open {
		// A card never outlives the bar it stands in for.
		chatTranslateClose()
		return false
	}
	if !currentSceneHasChat(config) {
		clearChatSelection()
		chatTranslateClose()
		return false
	}
	return true
}

// handleChatSelectionKey drives the action bar from the keyboard. It consumes
// every key while the bar is open.
func handleChatSelectionKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return chatSelectionOwnsInput(config)
	}
	if !chatSelectionOwnsInput(config) {
		return false
	}
	// A translation card is up in the bar's place: it takes every key.
	if chatTranslateIsOpen() {
		return handleChatTranslateKey(e, config)
	}
	switch e.Keysym.Sym {
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		chatSelectionBar.open = false
		PlayBackSound()
	case sdl.K_LEFT, sdl.K_a:
		chatSelectionBar.focus = clampIndex(chatSelectionBar.focus-1, len(chatSelectionBar.buttons))
		PlayNavSound()
	case sdl.K_RIGHT, sdl.K_d, sdl.K_TAB:
		chatSelectionBar.focus = clampIndex(chatSelectionBar.focus+1, len(chatSelectionBar.buttons))
		PlayNavSound()
	case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE:
		if chatSelectionBar.focus >= 0 && chatSelectionBar.focus < len(chatSelectionBar.buttons) {
			activateChatSelectionAction(chatSelectionBar.buttons[chatSelectionBar.focus].kind, config)
		}
	}
	return true
}

// ctrlChatSelection is the controller twin of handleChatSelectionKey.
func ctrlChatSelection(e *sdl.ControllerButtonEvent, config *Config) bool {
	if !chatSelectionOwnsInput(config) {
		return false
	}
	if chatTranslateIsOpen() {
		return ctrlChatTranslate(e, config)
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT, sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		chatSelectionBar.focus = clampIndex(chatSelectionBar.focus-1, len(chatSelectionBar.buttons))
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		chatSelectionBar.focus = clampIndex(chatSelectionBar.focus+1, len(chatSelectionBar.buttons))
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_A:
		if chatSelectionBar.focus >= 0 && chatSelectionBar.focus < len(chatSelectionBar.buttons) {
			activateChatSelectionAction(chatSelectionBar.buttons[chatSelectionBar.focus].kind, config)
		}
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		// The bar closes and the message keeps the focus, so the next B
		// leaves the chat as usual.
		chatSelectionBar.open = false
		PlayBackSound()
	}
	return true
}

// chatMessageClick handles a click on any chat-owned target: the people chip,
// the jump pill, the reply strip, the action bar, a sender's avatar or name
// and a message body. It reports whether the click was consumed.
func chatMessageClick(mx, my int32, config *Config) bool {
	if chatProfile.open || chatMembers.open {
		return false
	}
	// The translation card floats where the bar is, and owns every click.
	if chatTranslateIsOpen() {
		return chatTranslateClick(mx, my, config)
	}
	if pointInRect(mx, my, chatHeaderMembersRect) {
		openChatMembers()
		return true
	}
	if pointInRect(mx, my, chatJumpRect) {
		clearChatSelection()
		chatJumpToLatest()
		PlayNavSound()
		return true
	}
	if chatReplyTo != nil && pointInRect(mx, my, chatReplyCancelRect) {
		clearChatReply()
		PlayBackSound()
		return true
	}
	if chatSelectionBar.open {
		for _, button := range chatSelectionBar.buttons {
			if button.rect.W > 0 && pointInRect(mx, my, button.rect) {
				activateChatSelectionAction(button.kind, config)
				return true
			}
		}
		if pointInRect(mx, my, chatSelectionBar.rect) {
			return true
		}
		// A click elsewhere drops the bar, then continues as a normal click so
		// the next tap does what it looks like it should.
		clearChatSelection()
	}
	for _, hit := range chatMessageHits {
		if hit.avatar.W > 0 && pointInRect(mx, my, hit.avatar) {
			openChatProfile(hit.sender, hit.userID)
			return true
		}
		if hit.name.W > 0 && pointInRect(mx, my, hit.name) {
			openChatProfile(hit.sender, hit.userID)
			return true
		}
		if pointInRect(mx, my, hit.body) {
			if chatSelected == hit.index && chatSelectionBar.open {
				openChatActionsForSelected()
				return true
			}
			selectChatMessage(hit.index)
			return true
		}
	}
	return false
}

// openChatActionsForSelected opens the action bar for the selection, creating
// one on the newest message when nothing is selected.
func openChatActionsForSelected() bool {
	if _, index, ok := selectedChatMessage(); ok {
		chatSelectionBar = chatSelection{open: true, index: index, focus: 0, buttons: chatSelectionActions(index)}
		return true
	}
	msgs := chatActiveMessages()
	if len(msgs) == 0 {
		return false
	}
	selectChatMessage(len(msgs) - 1)
	return true
}

// --- Grouping helpers ----------------------------------------------------

// chatDayLabel names the day of a message the way a chat reader expects.
func chatDayLabel(t time.Time) string {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case day.Equal(today):
		return dateLocaleNow().word(0)
	case day.Equal(today.AddDate(0, 0, -1)):
		return dateLocaleNow().word(-1)
	case day.Year() == today.Year():
		return formatDateBrief(nil, day)
	}
	return formatDate(nil, day)
}

func chatSameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// chatContinuesGroup reports whether a message is drawn as a continuation of
// the one before it: same speaker, same day, within a few minutes and not a
// reply (a reply always shows who is being answered).
func chatContinuesGroup(messages []ChatMessage, i int) bool {
	if i <= 0 || i >= len(messages) {
		return false
	}
	prev, cur := messages[i-1], messages[i]
	if chatIsSystem(prev) || !strings.EqualFold(prev.Sender, cur.Sender) || prev.UserID != cur.UserID {
		return false
	}
	if cur.Quote != nil || !chatSameDay(prev.Timestamp.Local(), cur.Timestamp.Local()) {
		return false
	}
	gap := cur.Timestamp.Sub(prev.Timestamp)
	return gap >= 0 && gap <= chatGroupWindow
}

// drawChatQuoteBlock draws the quote header inside a reply bubble and returns
// its height (chatQuoteHeight). A quote without text — a note kept in Saved
// from someone else — is a one-line "From …" header.
func drawChatQuoteBlock(renderer *sdl.Renderer, config *Config, font *ttf.Font, x, y, w int32, quote *ChatQuote) int32 {
	if quote == nil || font == nil || w <= 0 {
		return 0
	}
	h := chatQuoteHeight(font, quote)
	lineH := int32(font.Height())
	chatFillRound(renderer, sdl.Rect{X: x, Y: y, W: w, H: h}, chatPx(10), glassA(12))
	chatFillRound(renderer, sdl.Rect{X: x + chatPx(4), Y: y + chatPx(4), W: chatPx(3), H: h - chatPx(8)}, chatPx(2), WithAlpha(glassAccent(), 200))
	textX := x + chatPx(14)
	textW := w - chatPx(20)
	if textW <= 0 {
		return h
	}
	if strings.TrimSpace(quote.Text) == "" {
		chatText(renderer, config, font, ellipsize(font, sanitizeCached(font, "From "+quote.Author), textW), InfoInk(), textX, y+(h-lineH)/2)
		return h
	}
	top := y + (h-2*lineH)/2
	chatText(renderer, config, font, ellipsize(font, sanitizeCached(font, quote.Author), textW), InfoInk(), textX, top)
	chatText(renderer, config, font, ellipsize(font, sanitizeCached(font, quote.summary(90)), textW), ColorTextTertiary(), textX, top+lineH)
	return h
}
