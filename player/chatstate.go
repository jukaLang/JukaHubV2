package main

// chatstate.go — the Chat screen's conversations: which tabs exist, what each
// one holds, and how a message gets in (typed, received or answered).
//
// The screen used to be one list that mixed the Discord channel, the Juka AI
// conversation and the app's own error notices, with "Ask AI" as a button on
// the composer. Each source is a tab of its own now:
//
//   - Community: the configured Discord channel (chatMessages, the history the
//     rest of the app already reads and writes);
//   - Juka AI: the Groq assistant (chatAIMessages), local to this device;
//   - Theme AI: makes a theme from words (chatThemeMessages);
//   - Plug AI: makes a plugin from words (chatPlugMessages);
//   - Saved: notes to self (chatSavedMessages), local to this device.
//
// Messages are immutable once they are in a history: an update replaces the
// slice with a copy (chatUpdateLocked), so the frame being drawn and the
// background sender can each hold a snapshot without holding chatMutex for the
// whole time they read it.

import (
	"strings"
	"sync/atomic"
	"time"
)

// chatSceneName is the config scene the chat lives in.
const chatSceneName = "Chat"

// Senders the app itself uses. They are display names too, which is why they
// are compared case-insensitively.
const (
	chatAISender     = "Juka AI"
	chatSystemSender = "System"
)

// chatTab names one conversation tab.
type chatTab int

const (
	chatTabCommunity chatTab = iota
	chatTabAI
	chatTabTheme
	chatTabPlug
	chatTabSaved
	chatTabCount
)

// chatTabKeys are the stable names a tab is saved and opened under.
// "saved" stays the stored key for the Notes tab so old history still loads.
var chatTabKeys = [chatTabCount]string{"community", "ai", "theme", "plug", "saved"}

// chatTabSlot is one place in Chat's tab strip. The Voice page is a scene of
// its own (chatvoice_scene.go), so its slot is marked voice instead of a chatTab.
type chatTabSlot struct {
	voice bool
	tab   chatTab
}

// chatTabSlots is the order of the tab strip, and the order L1/R1, Tab and the
// number keys step through: Chat, Voice, Juka AI, Theme AI, Plug AI, Notes.
var chatTabSlots = [...]chatTabSlot{
	{tab: chatTabCommunity},
	{voice: true},
	{tab: chatTabAI},
	{tab: chatTabTheme},
	{tab: chatTabPlug},
	{tab: chatTabSaved},
}

// chatTabSlotFor returns the slot a conversation tab sits in.
func chatTabSlotFor(tab chatTab) int {
	for i, s := range chatTabSlots {
		if !s.voice && s.tab == tab {
			return i
		}
	}
	return 0
}

// chatVoiceSlot returns the slot of the Voice page.
func chatVoiceSlotIndex() int {
	for i, s := range chatTabSlots {
		if s.voice {
			return i
		}
	}
	return 0
}

// chatTabSlotStep moves from one slot to another and wraps around the strip.
func chatTabSlotStep(from, delta int) int {
	n := len(chatTabSlots)
	return ((from+delta)%n + n) % n
}

// chatHistoryVersion marks a saved chat section that is already split into
// tabs. Version 0 is the old single mixed list.
const chatHistoryVersion = 2

// chatTabData is the part of a tab's state background goroutines touch (the
// Discord handler counts unread messages). chatMutex guards it.
type chatTabData struct {
	unread int
	seenAt int64 // unix ms of the newest message read
}

// chatAnchorMode says how a message the view must show is placed.
type chatAnchorMode int

const (
	chatAnchorNone chatAnchorMode = iota
	chatAnchorBottom
	chatAnchorTop
)

// chatTabView is a tab's on-screen state. Only the render thread and the input
// handlers (the same thread) touch it.
type chatTabView struct {
	draft string
	// files wait in the tray above the composer until the message goes
	// (chatfiles.go). Like the draft, they belong to their tab.
	files []ChatFile
	// scroll is how far the history is pushed down from "newest message at the
	// bottom", in pixels; target is where the smooth scroll is heading.
	scroll float64
	target float64
	// anchorID is a message the next frame must bring on screen.
	anchorID   string
	anchorMode chatAnchorMode
	// lastNewest and bottomExtra let the view hold still while a reader is
	// scrolled back and new messages (or a growing answer) arrive below.
	lastNewest  string
	bottomExtra int32
	// topReached is set when the oldest message was on screen last frame,
	// atBottom when the newest one was.
	topReached bool
	atBottom   bool
	// dividerID is the first message that arrived while the tab was unread;
	// the "New messages" divider sits above it until the tab is left.
	dividerID string
}

var (
	chatAIMessages    []ChatMessage
	chatThemeMessages []ChatMessage
	chatPlugMessages  []ChatMessage
	chatSavedMessages []ChatMessage

	chatTabs  [chatTabCount]chatTabData
	chatViews [chatTabCount]chatTabView

	// chatActiveTab is the tab on screen. The Discord goroutine reads it, so it
	// is atomic; everything else changes on the UI thread.
	chatActiveTab atomic.Int32
	// chatLiveTab is the tab that is on screen and scrolled to its newest
	// message (-1 when none): a message arriving there is read on arrival.
	chatLiveTab atomic.Int32

	// chatDirty asks chatTick to persist the history (background writers mark
	// it; the write itself happens from the main loop).
	chatDirty atomic.Bool
	// chatOutboxFlag tells chatTick a message is waiting to be sent.
	chatOutboxFlag atomic.Bool

	chatLoaded     bool
	chatWasVisible bool
)

func init() { chatLiveTab.Store(-1) }

// chatActiveTabID returns the tab on screen.
func chatActiveTabID() chatTab {
	t := chatTab(chatActiveTab.Load())
	if t < 0 || t >= chatTabCount {
		return chatTabCommunity
	}
	return t
}

// chatTabFromKey maps a saved or requested tab name onto a tab.
func chatTabFromKey(key string) (chatTab, bool) {
	key = strings.ToLower(strings.TrimSpace(key))
	for t := chatTabCommunity; t < chatTabCount; t++ {
		if chatTabKeys[t] == key {
			return t, true
		}
	}
	switch key {
	case "discord", "chat":
		return chatTabCommunity, true
	case "juka", "assistant", "groq":
		return chatTabAI, true
	case "themeai", "theme_ai", "theme-ai", "customize":
		return chatTabTheme, true
	case "plug", "plugai", "plug_ai", "plug-ai", "plugin", "plugins":
		return chatTabPlug, true
	case "notes", "self":
		return chatTabSaved, true
	}
	return chatTabCommunity, false
}

// chatTabCap is how many messages a tab keeps.
func chatTabCap(tab chatTab) int {
	switch tab {
	case chatTabAI:
		return 200
	case chatTabTheme:
		return 200
	case chatTabPlug:
		return 200
	case chatTabSaved:
		return 500
	}
	return 400
}

// chatTabSliceLocked returns the history of a tab. chatMutex must be held.
func chatTabSliceLocked(tab chatTab) *[]ChatMessage {
	switch tab {
	case chatTabAI:
		return &chatAIMessages
	case chatTabTheme:
		return &chatThemeMessages
	case chatTabPlug:
		return &chatPlugMessages
	case chatTabSaved:
		return &chatSavedMessages
	}
	return &chatMessages
}

// chatTabMessages returns a snapshot of a tab's history. Messages are never
// changed in place, so the snapshot may be read after the lock is released.
func chatTabMessages(tab chatTab) []ChatMessage {
	chatMutex.Lock()
	defer chatMutex.Unlock()
	return *chatTabSliceLocked(tab)
}

// chatActiveMessages is chatTabMessages for the tab on screen.
func chatActiveMessages() []ChatMessage {
	return chatTabMessages(chatActiveTabID())
}

// chatAppendLocked adds msg to a tab and trims the oldest messages past the
// tab's cap. chatMutex must be held.
func chatAppendLocked(tab chatTab, msg ChatMessage) {
	list := chatTabSliceLocked(tab)
	*list = append(*list, msg)
	if limit := chatTabCap(tab); len(*list) > limit {
		*list = (*list)[len(*list)-limit:]
	}
}

// chatUpdateLocked rewrites the message with id through fn, on a copy of the
// history, and reports whether it was found. chatMutex must be held.
func chatUpdateLocked(tab chatTab, id string, fn func(*ChatMessage)) bool {
	if id == "" {
		return false
	}
	list := chatTabSliceLocked(tab)
	for i := len(*list) - 1; i >= 0; i-- {
		if (*list)[i].ID != id {
			continue
		}
		next := make([]ChatMessage, len(*list))
		copy(next, *list)
		fn(&next[i])
		*list = next
		return true
	}
	return false
}

// chatUpdateMessage is chatUpdateLocked with the lock taken.
func chatUpdateMessage(tab chatTab, id string, fn func(*ChatMessage)) bool {
	chatMutex.Lock()
	ok := chatUpdateLocked(tab, id, fn)
	chatMutex.Unlock()
	if ok {
		chatDirty.Store(true)
	}
	return ok
}

// chatInsertAfterLocked inserts msg after the message afterID (and after any
// answers already given to it), or at the end when afterID is gone. An answer
// to a question queued while offline then sits under its own question, not
// under the next one. chatMutex must be held.
func chatInsertAfterLocked(tab chatTab, afterID string, msg ChatMessage) {
	list := chatTabSliceLocked(tab)
	at := len(*list)
	for i := len(*list) - 1; i >= 0; i-- {
		if (*list)[i].ID != afterID {
			continue
		}
		at = i + 1
		for at < len(*list) && strings.EqualFold((*list)[at].Sender, chatAISender) {
			at++
		}
		break
	}
	next := make([]ChatMessage, 0, len(*list)+1)
	next = append(next, (*list)[:at]...)
	next = append(next, msg)
	next = append(next, (*list)[at:]...)
	if limit := chatTabCap(tab); len(next) > limit {
		next = next[len(next)-limit:]
	}
	*list = next
}

// chatRemoveLocked drops the message with id from a tab and reports whether it
// was there. chatMutex must be held.
func chatRemoveLocked(tab chatTab, id string) bool {
	list := chatTabSliceLocked(tab)
	for i, msg := range *list {
		if msg.ID != id {
			continue
		}
		next := make([]ChatMessage, 0, len(*list)-1)
		next = append(next, (*list)[:i]...)
		next = append(next, (*list)[i+1:]...)
		*list = next
		return true
	}
	return false
}

// chatIsOwn reports whether a message was written on this device. A Discord
// message (snowflake id) never counts by name alone: different devices can
// share the same default name.
func chatIsOwn(msg ChatMessage) bool {
	if msg.Own {
		return true
	}
	return !isDiscordSnowflake(msg.ID) && isLocalChatSender(msg.Sender)
}

// chatIsSystem reports whether a message is the app's own notice (a divider
// such as "New conversation") rather than something a person wrote.
func chatIsSystem(msg ChatMessage) bool {
	return strings.EqualFold(msg.Sender, chatSystemSender)
}

// chatIsAI reports whether a message is the assistant's answer.
func chatIsAI(msg ChatMessage) bool {
	return strings.EqualFold(msg.Sender, chatAISender)
}

// ── Loading and saving ───────────────────────────────────────────────────

// chatEnsureLoaded reads the saved history once per session.
func chatEnsureLoaded() {
	if chatLoaded {
		return
	}
	loadChatMessages()
}

// loadChatMessages reads every tab from the saved chat section, splitting a
// history saved before the tabs existed.
func loadChatMessages() {
	var sec *ChatSection
	if userConfigCache != nil {
		sec = userConfigCache.Chat
	}
	community, ai, theme, plug, saved := chatSplitHistory(sec)
	// Every local path in the history was put there on this device: the
	// pictures among them may be drawn wherever they are (chatPathTrusted).
	chatTrustHistory(community, ai, theme, plug, saved)
	pending := false
	chatMutex.Lock()
	chatMessages, chatAIMessages, chatThemeMessages, chatPlugMessages, chatSavedMessages = community, ai, theme, plug, saved
	for t := chatTabCommunity; t < chatTabCount; t++ {
		seen := int64(0)
		if sec != nil && sec.Seen != nil {
			seen = sec.Seen[chatTabKeys[t]]
		}
		chatTabs[t] = chatTabData{seenAt: seen, unread: chatCountUnreadLocked(t, seen)}
		for _, msg := range *chatTabSliceLocked(t) {
			if msg.Pending {
				pending = true
			}
		}
	}
	chatMutex.Unlock()
	if sec != nil {
		if tab, ok := chatTabFromKey(sec.Tab); ok {
			chatActiveTab.Store(int32(tab))
		}
	}
	chatLoaded = true
	if pending {
		chatOutboxFlag.Store(true)
	}
}

// chatCountUnreadLocked counts messages from others newer than seen.
func chatCountUnreadLocked(tab chatTab, seen int64) int {
	if seen <= 0 {
		return 0
	}
	n := 0
	for _, msg := range *chatTabSliceLocked(tab) {
		if !chatIsOwn(msg) && !chatIsSystem(msg) && msg.Timestamp.UnixMilli() > seen {
			n++
		}
	}
	return n
}

// chatSplitHistory returns the five histories stored in sec.
func chatSplitHistory(sec *ChatSection) (community, ai, theme, plug, saved []ChatMessage) {
	if sec == nil {
		return []ChatMessage{}, []ChatMessage{}, []ChatMessage{}, []ChatMessage{}, []ChatMessage{}
	}
	if sec.Version >= chatHistoryVersion {
		return chatCleanHistory(sec.Messages, chatTabCap(chatTabCommunity)),
			chatCleanHistory(sec.AI, chatTabCap(chatTabAI)),
			chatCleanHistory(sec.Theme, chatTabCap(chatTabTheme)),
			chatCleanHistory(sec.Plug, chatTabCap(chatTabPlug)),
			chatCleanHistory(sec.Saved, chatTabCap(chatTabSaved))
	}
	// One mixed list from before the tabs. The assistant's answers, and the
	// question each one answered, belong to Juka AI; the app's own "System"
	// lines were error notices ("Groq API key not configured", raw network
	// errors) and are not kept; everything else is the community channel.
	var mixedCommunity, mixedAI []ChatMessage
	for _, msg := range sec.Messages {
		switch {
		case chatIsSystem(msg):
			continue
		case chatIsAI(msg):
			if n := len(mixedCommunity); n > 0 && chatIsOwn(mixedCommunity[n-1]) {
				prompt := mixedCommunity[n-1]
				if gap := msg.Timestamp.Sub(prompt.Timestamp); gap >= 0 && gap <= 10*time.Minute {
					mixedAI = append(mixedAI, prompt)
					mixedCommunity = mixedCommunity[:n-1]
				}
			}
			mixedAI = append(mixedAI, msg)
		default:
			mixedCommunity = append(mixedCommunity, msg)
		}
	}
	return chatCleanHistory(mixedCommunity, chatTabCap(chatTabCommunity)),
		chatCleanHistory(mixedAI, chatTabCap(chatTabAI)),
		[]ChatMessage{},
		[]ChatMessage{},
		[]ChatMessage{}
}

// chatCleanHistory copies a saved history, gives every message an id (the
// selection and the reply target follow ids) and keeps the newest limit.
func chatCleanHistory(list []ChatMessage, limit int) []ChatMessage {
	if len(list) > limit {
		list = list[len(list)-limit:]
	}
	out := make([]ChatMessage, 0, len(list))
	for _, msg := range list {
		if msg.ID == "" {
			msg.ID = newChatMessageID()
		}
		out = append(out, msg)
	}
	return out
}

// chatSnapshotSection builds the chat section to persist from the live state.
func chatSnapshotSection() *ChatSection {
	chatMutex.Lock()
	sec := &ChatSection{
		Messages: append([]ChatMessage(nil), chatMessages...),
		AI:       append([]ChatMessage(nil), chatAIMessages...),
		Theme:    append([]ChatMessage(nil), chatThemeMessages...),
		Plug:     append([]ChatMessage(nil), chatPlugMessages...),
		Saved:    append([]ChatMessage(nil), chatSavedMessages...),
		Version:  chatHistoryVersion,
	}
	for t := chatTabCommunity; t < chatTabCount; t++ {
		if chatTabs[t].seenAt > 0 {
			if sec.Seen == nil {
				sec.Seen = make(map[string]int64, int(chatTabCount))
			}
			sec.Seen[chatTabKeys[t]] = chatTabs[t].seenAt
		}
	}
	chatMutex.Unlock()
	sec.Tab = chatTabKeys[chatActiveTabID()]
	if userConfigCache != nil && userConfigCache.Chat != nil {
		// Rebuilding the section must not drop the display name.
		sec.Name = userConfigCache.Chat.Name
	}
	return sec
}

// saveChatMessages writes the chat section now.
func saveChatMessages() {
	sec := chatSnapshotSection()
	if userConfigCache == nil {
		userConfigCache = &UserConfig{Variables: UserVariables{Custom: make(map[string]interface{})}}
	}
	userConfigCache.Chat = sec
	saveUserConfig(userConfigCache)
}

// chatPersistSoon hands the chat section to the debounced user-config writer,
// so a busy channel is one card write every couple of seconds instead of one
// per message.
func chatPersistSoon() {
	sec := chatSnapshotSection()
	if userConfigCache == nil {
		userConfigCache = &UserConfig{Variables: UserVariables{Custom: make(map[string]interface{})}}
	}
	userConfigCache.Chat = sec
	saveUserConfigDebounced(userConfigCache)
}

// ── Scene lifecycle ──────────────────────────────────────────────────────

// chatSceneActive reports whether the Chat scene is the one on screen.
func chatSceneActive(config *Config) bool {
	return config != nil && currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) &&
		config.Scenes[currentSceneIndex].Name == chatSceneName
}

// chatTick runs once per frame from the main loop: it loads the history on the
// first frame, notices the Chat scene opening and closing, starts the sender
// when something is queued, and persists what background goroutines changed.
func chatTick(config *Config) {
	chatEnsureLoaded()
	chatVoiceTick(config)
	// The live call's microphone follows every frame, the in-game menu's
	// included: Select + L2 keeps the call live and can mute it (gamemenu.go).
	chatVoiceChannelTick()
	chatRefreshCreds(config, time.Now(), false)
	// The signing name, for callers off the main thread (chat.go).
	chatRefreshName(config)
	// New community messages reach the Home tile's badge without Chat being
	// opened first (chatbadge.go).
	chatBackgroundConnect(time.Now())
	chatSyncVisibility(config)
	// Picking in Files, and files saved from the chat that should open now.
	chatFilesTick(config)
	if chatOutboxFlag.Swap(false) {
		chatEnsureSync()
		chatWakeSync()
	}
	if chatDirty.Swap(false) {
		chatPersistSoon()
	}
	themeAIDrainUI()
	plugMainDrainUI()
	synthAIDrainUI()
	jlandAIDrainUI()
}

// chatSyncVisibility runs the enter/leave work when the Chat scene appears or
// goes away. The render calls it too, so the first frame of the scene already
// has its history even if the main loop ticks after drawing.
func chatSyncVisibility(config *Config) {
	visible := chatSceneActive(config)
	if visible == chatWasVisible {
		return
	}
	if visible {
		chatSceneEnter()
	} else {
		chatSceneLeave()
	}
}

// chatSceneEnter prepares the screen each time it opens: history loaded, the
// pad on the composer, the Discord connection asked for, and a "New messages"
// divider above whatever arrived while the user was away.
func chatSceneEnter() {
	chatWasVisible = true
	chatEnsureLoaded()
	chatComposerInline = false
	clearChatSelection()
	chatSuggestFocus = -1
	// Opening Chat reads it: every tab's "New messages" divider is placed
	// first, then the counts go to zero, so the Home tile's badge
	// (chatbadge.go) clears the moment the screen opens and a tab switched to
	// later still shows where its new messages begin.
	for t := chatTabCommunity; t < chatTabCount; t++ {
		chatMarkDivider(t)
	}
	chatMarkAllSeen()
	chatDiscordWanted.Store(true)
	chatEnsureSync()
	chatWakeSync()
}

// chatSceneLeave resets what belongs to one visit.
func chatSceneLeave() {
	chatWasVisible = false
	discardPendingChatImageDownloads()
	discardPendingChatAvatarDownloads()
	visionCacheKeepLatest()
	chatVoiceCancel()
	chatStopInlineTyping()
	chatStickSpeed = 0
	chatLiveTab.Store(-1)
	clearChatSelection()
	chatSuggestFocus = -1
	for t := chatTabCommunity; t < chatTabCount; t++ {
		chatViews[t].dividerID = ""
	}
	chatDirty.Store(true)
}

// chatSceneReleaseMemory runs after the outgoing scene has faded to black.
// The remote image viewer can outlive Chat and reads its current picture from
// the same cache, so keep that picture until the viewer closes.
func chatSceneReleaseMemory() {
	if imageViewerRemote && imageViewerPath != "" {
		keepChatViewerImage(imageViewerPath)
	} else {
		clearChatImageCache()
	}
	clearChatAvatarTextures()
	clearChatLayoutCache()
}

// chatMarkDivider remembers the first unread message of a tab, so the divider
// can mark where the new messages start.
func chatMarkDivider(tab chatTab) {
	chatMutex.Lock()
	defer chatMutex.Unlock()
	data := chatTabs[tab]
	if data.unread <= 0 || data.seenAt <= 0 {
		// Nothing new since the last look: the divider placed when Chat
		// opened (chatSceneEnter) stays; chatSceneLeave clears it.
		return
	}
	chatViews[tab].dividerID = ""
	for _, msg := range *chatTabSliceLocked(tab) {
		if !chatIsOwn(msg) && !chatIsSystem(msg) && msg.Timestamp.UnixMilli() > data.seenAt {
			chatViews[tab].dividerID = msg.ID
			return
		}
	}
}

// chatMarkSeenLocked marks a tab read up to its newest message. chatMutex must
// be held.
func chatMarkSeenLocked(tab chatTab) {
	list := *chatTabSliceLocked(tab)
	if n := len(list); n > 0 {
		if ms := list[n-1].Timestamp.UnixMilli(); ms > chatTabs[tab].seenAt {
			chatTabs[tab].seenAt = ms
			chatDirty.Store(true)
		}
	}
	chatTabs[tab].unread = 0
}

// chatMarkAllSeen marks every tab read up to its newest message.
func chatMarkAllSeen() {
	chatMutex.Lock()
	defer chatMutex.Unlock()
	for t := chatTabCommunity; t < chatTabCount; t++ {
		chatMarkSeenLocked(t)
	}
}

// chatTabUnread returns one tab's unread count.
func chatTabUnread(tab chatTab) int {
	chatMutex.Lock()
	defer chatMutex.Unlock()
	return chatTabs[tab].unread
}

// chatSelectTab switches the screen to tab: the draft of the tab being left is
// kept, the new tab's draft comes back, and the pad returns to the composer.
func chatSelectTab(tab chatTab) bool {
	if tab < 0 || tab >= chatTabCount {
		return false
	}
	cur := chatActiveTabID()
	if tab == cur {
		return false
	}
	if chatVoiceRecording() {
		showToast("Attach or discard the voice clip before switching chats", ToastInfo())
		return false
	}
	chatViews[cur].draft = chatInputText
	chatInputText = chatViews[tab].draft
	clearChatSelection()
	chatSuggestFocus = -1
	chatHeaderClear()
	chatActiveTab.Store(int32(tab))
	chatLiveTab.Store(-1)
	if chatWasVisible {
		chatMarkDivider(tab)
	}
	chatDirty.Store(true)
	return true
}

// ── Getting messages in ──────────────────────────────────────────────────

// newChatMessage builds a message from this device.
func newChatMessage(sender, text string) ChatMessage {
	return ChatMessage{
		ID:        newChatMessageID(),
		Sender:    sender,
		Text:      strings.TrimSpace(text),
		Timestamp: time.Now(),
		Own:       isLocalChatSender(sender),
	}
}

// chatOutboxPoke tells the main loop a message is queued. The sender loop is
// started from there (chatTick), not from whichever goroutine queued it.
func chatOutboxPoke() {
	chatOutboxFlag.Store(true)
	chatWakeSync()
}

// chatSubmitComposer sends a typed message, and the files waiting in the tray,
// to the tab on screen. askAI sends the text to Juka AI instead (the
// keyboard's Ask AI key), switching to that tab so the answer is in view; the
// tray stays with the tab it was filled for.
func chatSubmitComposer(text string, askAI bool) {
	text = strings.TrimSpace(text)
	tab := chatActiveTabID()
	if askAI && tab != chatTabAI {
		if text == "" {
			// Ask AI sends words; the files stay with the tab they wait in.
			showToast("Type a question for Juka first", ToastInfo())
			return
		}
		chatSelectTab(chatTabAI)
		tab = chatTabAI
	}
	files := chatStagedFiles(tab)
	if text == "" && len(files) == 0 {
		return
	}
	switch tab {
	case chatTabAI:
		if !chatAskAIWith(text, files) {
			// Nothing is lost while the key is missing: the text stays in the
			// composer and the setup hint says where the key goes.
			chatInputText = text
			return
		}
	case chatTabTheme:
		if !themeAIAsk(text) {
			chatInputText = text
			return
		}
	case chatTabPlug:
		if !plugAIAsk(text) {
			chatInputText = text
			return
		}
	case chatTabSaved:
		chatAppendSavedWith(text, files)
	default:
		// "System" lines are never posted to the channel (sendChatMessage).
		sender := chatDisplayName()
		postChatMessageFiles(sender, text, files, !strings.EqualFold(sender, chatSystemSender))
	}
	// The files went with the message.
	chatTakeStaged(tab)
	// The caller plays the press sound: the keyboard's Send already did.
	chatJumpToLatest()
}

// chatAskAI queues a question for Juka. It reports false only when the
// question cannot be taken at all (a file with no Groq key), so the caller can
// keep the text.
func chatAskAI(text string) bool {
	return chatAskAIWith(text, nil)
}

// chatAskAIWith is chatAskAI for a question that carries files: Juka is shown
// an excerpt of each text file (chatAIFileContext) and sees the pictures and
// videos (vision_chat.go). A file alone is a question too.
func chatAskAIWith(text string, files []ChatFile) bool {
	text = strings.TrimSpace(text)
	if text == "" && len(files) == 0 {
		return false
	}
	// Without a key a typed question is still answered on the device: offline
	// Juka's read-only checks, then the offline model when it is installed
	// (aiagent.go, "lite" mode). Only a file needs a key, because a picture,
	// a video or a document is read by the provider's vision model.
	if aiKeyNow() == "" {
		groqStatus = aiProviderName() + ": no API key"
		if len(files) > 0 {
			showToast("Pictures and files need a "+aiKeyLabelNow()+" in Settings → General", ToastWarn())
			return false
		}
	}
	msg := newChatMessage(chatDisplayName(), text)
	msg.Own = true
	msg.Pending = true
	msg.Files = files
	chatMutex.Lock()
	chatAppendLocked(chatTabAI, msg)
	chatMutex.Unlock()
	chatDirty.Store(true)
	chatOutboxPoke()
	return true
}

// chatAppendSavedWith stores a note to self with files: references to files
// on this device, opened from the note.
func chatAppendSavedWith(text string, files []ChatFile) {
	msg := newChatMessage(chatDisplayName(), text)
	msg.Own = true
	msg.Files = files
	if msg.Text == "" && len(msg.Files) == 0 {
		return
	}
	chatMutex.Lock()
	chatAppendLocked(chatTabSaved, msg)
	chatMutex.Unlock()
	chatDirty.Store(true)
}

// chatSaveCopy keeps a copy of any message in the Notes tab, its files
// included.
func chatSaveCopy(msg ChatMessage) {
	copyMsg := ChatMessage{
		ID:        newChatMessageID(),
		Sender:    chatDisplayName(),
		Text:      msg.Text,
		ImageURL:  msg.ImageURL,
		Timestamp: time.Now(),
		Own:       true,
		Files:     append([]ChatFile(nil), msg.Files...),
	}
	if !chatIsOwn(msg) {
		// Who said it travels with the note; a quote without text draws as a
		// one-line "From …" header.
		copyMsg.Quote = &ChatQuote{Author: msg.Sender}
	}
	chatMutex.Lock()
	chatAppendLocked(chatTabSaved, copyMsg)
	chatMutex.Unlock()
	chatDirty.Store(true)
	showToast("Saved to Notes", ToastInfo())
}

// chatAddMarker starts a new Juka AI conversation: a divider in the history,
// and the model only sees what comes after it.
func chatAddMarker() bool {
	chatMutex.Lock()
	list := chatAIMessages
	if n := len(list); n == 0 || chatIsSystem(list[n-1]) {
		chatMutex.Unlock()
		return false
	}
	chatAppendLocked(chatTabAI, ChatMessage{
		ID:        newChatMessageID(),
		Sender:    chatSystemSender,
		Text:      "New conversation",
		Timestamp: time.Now(),
	})
	chatMutex.Unlock()
	chatDirty.Store(true)
	aiConversationEnded() // a waiting card is a no; "allow for this chat" ends (aiagent.go)
	return true
}

// chatRetryMessage queues a failed message again. A Retry means now: the
// back-off a failed upload left is forgotten.
func chatRetryMessage(tab chatTab, id string) bool {
	ok := chatUpdateMessage(tab, id, func(m *ChatMessage) {
		m.Error = ""
		m.Pending = true
	})
	if ok {
		chatUploadRetryReset()
		chatOutboxPoke()
	}
	return ok
}

// chatRetryAnswer asks Juka again for the question a Juka AI answer replied
// to: the answer is dropped and its question queued again, one press from the
// answer's action bar.
func chatRetryAnswer(tab chatTab, answerID string) bool {
	if tab != chatTabAI {
		return false
	}
	chatMutex.Lock()
	list := chatTabSliceLocked(tab)
	ai := -1
	for i := len(*list) - 1; i >= 0; i-- {
		if (*list)[i].ID == answerID {
			ai = i
			break
		}
	}
	if ai < 0 || !chatIsAI((*list)[ai]) {
		chatMutex.Unlock()
		return false
	}
	qi := -1
	for i := ai - 1; i >= 0; i-- {
		m := (*list)[i]
		if chatIsSystem(m) {
			break
		}
		if chatIsOwn(m) || strings.EqualFold(m.Sender, "User") {
			qi = i
			break
		}
	}
	if qi < 0 {
		chatMutex.Unlock()
		return false
	}
	next := make([]ChatMessage, 0, len(*list)-1)
	for i, m := range *list {
		if i == ai {
			continue
		}
		if i == qi {
			m.Pending = true
			m.Error = ""
		}
		next = append(next, m)
	}
	*list = next
	chatMutex.Unlock()
	chatDirty.Store(true)
	chatOutboxPoke()
	return true
}

// chatClearTab empties one tab's history on this device (the chat_clear
// trigger). The community channel itself is untouched: its recent messages
// come back the next time the history is fetched.
func chatClearTab(tab chatTab) {
	if tab < 0 || tab >= chatTabCount {
		return
	}
	chatMutex.Lock()
	*chatTabSliceLocked(tab) = []ChatMessage{}
	chatTabs[tab].unread = 0
	chatMutex.Unlock()
	if tab == chatTabAI {
		aiConversationEnded() // aiagent.go
	}
	if tab == chatActiveTabID() {
		clearChatSelection()
	}
	view := &chatViews[tab]
	view.scroll, view.target, view.anchorID, view.dividerID = 0, 0, "", ""
	saveChatMessages()
}

// chatPendingCount is the number of queued messages in a tab.
func chatPendingCount(tab chatTab) int {
	n := 0
	for _, msg := range chatTabMessages(tab) {
		if msg.Pending && msg.Error == "" {
			n++
		}
	}
	return n
}

// chatAppendIncoming adds a message that arrived from Discord. A copy that is
// already there (the same id, or the echo of a message this device is sending
// through the shared bot) is skipped; it reports whether the message was new.
// The echo of a message deleted here while it went out is taken back off the
// channel instead.
func chatAppendIncoming(msg ChatMessage, echo bool) bool {
	chatMutex.Lock()
	list := chatMessages
	stop := len(list) - 80
	if stop < 0 {
		stop = 0
	}
	for i := len(list) - 1; i >= stop; i-- {
		have := list[i]
		if msg.ID != "" && have.ID == msg.ID {
			chatMutex.Unlock()
			return false
		}
		if !echo || !chatSameContent(have, msg) || !chatEchoCandidate(have, msg.Timestamp, false) {
			continue
		}
		// This device's own message, back through the shared bot: it keeps
		// its files' paths and takes Discord's id and links.
		chatUpdateLocked(chatTabCommunity, have.ID, func(m *ChatMessage) {
			chatAdoptEcho(m, msg)
		})
		chatMutex.Unlock()
		chatDirty.Store(true)
		return false
	}
	if echo && chatTakeUnsend("", &msg) {
		chatMutex.Unlock()
		chatDeleteRemote(msg.ID)
		return false
	}
	if chatWasDropped(msg.ID) {
		// Taken back already (Discord's answer came first): its late echo
		// is not shown either.
		chatMutex.Unlock()
		return false
	}
	chatAppendLocked(chatTabCommunity, msg)
	if !chatIsOwn(msg) {
		if chatLiveTab.Load() == int32(chatTabCommunity) {
			chatMarkSeenLocked(chatTabCommunity)
		} else {
			chatTabs[chatTabCommunity].unread++
		}
	}
	chatMutex.Unlock()
	chatDirty.Store(true)
	return true
}
