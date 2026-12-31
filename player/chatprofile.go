package main

// chatprofile.go — Discord-style member profiles for the chat screen.
//
// A name in a bubble is a person, not just a label: selecting it opens a card
// with their picture, handle, roles and history, plus the actions that make
// sense on a handheld (mention them, copy their id, open the picture, rename
// yourself). The same card is reachable from a member list, which is how a
// controller user reaches someone who has not written recently.

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// chatMemberProfile is everything the chat knows about one speaker. It is
// derived from the message history (so it works offline and after a restart)
// and enriched with Discord member data when a session can answer.
type chatMemberProfile struct {
	Key       string
	Name      string
	Handle    string
	UserID    string
	AvatarURL string
	Bot       bool
	Local     bool
	AI        bool
	System    bool
	Messages  int
	FirstSeen time.Time
	LastSeen  time.Time
	LastText  string
}

// chatProfileCard is the open profile card. Focus indexes the action row.
type chatProfileCard struct {
	open     bool
	focus    int
	profile  chatMemberProfile
	fromList bool
	rect     sdl.Rect
	// avatar is the card's picture: tapping it opens the full image, the same
	// thing the Picture action does.
	avatar  sdl.Rect
	actions []chatProfileAction
}

type chatProfileAction struct {
	label string
	kind  string
	rect  sdl.Rect
}

var chatProfile chatProfileCard

// chatMembersPanel is the member list overlay.
type chatMembersPanel struct {
	open        bool
	focus       int
	scroll      int
	rows        []chatMemberProfile
	selected    map[string]chatMemberProfile
	rect        sdl.Rect
	voiceButton sdl.Rect
	layout      chatMembersLayout
}

var chatMembers chatMembersPanel

const (
	chatProfileCardW  = int32(470)
	chatProfileCardH  = int32(330)
	chatMembersCardW  = int32(470)
	chatMemberRowMinH = int32(64)
	chatMembersMax    = 5
	// chatGroupWindow is how close together two messages from one sender must
	// be to collapse into one group (name and avatar drawn once).
	chatGroupWindow = 5 * time.Minute
)

// --- Discord member details ----------------------------------------------

// discordGuildID is the guild of the configured channel, learned when the
// gateway connects. Member lookups need it.
var discordGuildID string

type discordMemberDetails struct {
	loaded   bool
	nickname string
	joined   time.Time
	roles    []string
}

var (
	chatDetailsMu sync.Mutex
	chatDetails   = map[string]*discordMemberDetails{}
)

// resetDiscordMemberDetails drops cached member data. Called when a new
// gateway session connects, because permissions and roles may have changed.
func resetDiscordMemberDetails() {
	chatDetailsMu.Lock()
	chatDetails = map[string]*discordMemberDetails{}
	chatDetailsMu.Unlock()
}

// requestDiscordMemberDetails fetches nickname, join date and roles for a
// Discord user once, in the background. A failure is remembered so a profile
// that stays open does not hammer the API.
func requestDiscordMemberDetails(userID string) {
	if userID == "" || discordSession == nil || !isDiscordSnowflake(userID) {
		return
	}
	chatDetailsMu.Lock()
	if _, ok := chatDetails[userID]; ok {
		chatDetailsMu.Unlock()
		return
	}
	chatDetails[userID] = &discordMemberDetails{}
	guildID := discordGuildID
	session := discordSession
	chatDetailsMu.Unlock()
	if guildID == "" {
		// No guild: the profile still shows what the message carried.
		chatDetailsMu.Lock()
		chatDetails[userID] = &discordMemberDetails{loaded: true}
		chatDetailsMu.Unlock()
		return
	}
	go func() {
		details := &discordMemberDetails{loaded: true}
		if member, err := session.GuildMember(guildID, userID); err == nil && member != nil {
			details.nickname = strings.TrimSpace(member.Nick)
			details.joined = member.JoinedAt
			for _, roleID := range member.Roles {
				if name := discordCachedName(discordRoleNames, roleID); name != "" {
					details.roles = append(details.roles, name)
				}
			}
		}
		chatDetailsMu.Lock()
		chatDetails[userID] = details
		chatDetailsMu.Unlock()
	}()
}

func chatDetailsFor(userID string) discordMemberDetails {
	chatDetailsMu.Lock()
	defer chatDetailsMu.Unlock()
	if d, ok := chatDetails[userID]; ok && d != nil {
		return *d
	}
	return discordMemberDetails{}
}

// isDiscordSnowflake reports whether an id looks like a Discord snowflake.
// Local messages use random hex ids, so this keeps the two apart without a
// separate flag in the saved history.
func isDiscordSnowflake(id string) bool {
	if len(id) < 15 || len(id) > 21 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// --- Profiles from the history -------------------------------------------

// chatMemberKey groups messages by speaker. The Discord user id is authoritative
// when the message carries one, so two people called "Alex" never merge.
func chatMemberKey(msg ChatMessage) string {
	if msg.UserID != "" {
		return "id:" + msg.UserID
	}
	return "name:" + strings.ToLower(strings.TrimSpace(msg.Sender))
}

// chatMemberProfiles aggregates the message history into one entry per speaker,
// most recently active first.
func chatMemberProfiles() []chatMemberProfile {
	chatMutex.Lock()
	messages := append([]ChatMessage(nil), chatMessages...)
	chatMutex.Unlock()

	byKey := map[string]*chatMemberProfile{}
	order := make([]string, 0, 8)
	for _, msg := range messages {
		name := strings.TrimSpace(msg.Sender)
		if name == "" || strings.EqualFold(name, "System") {
			continue
		}
		key := chatMemberKey(msg)
		entry, ok := byKey[key]
		if !ok {
			entry = &chatMemberProfile{
				Key:    key,
				Name:   name,
				Local:  isLocalChatSender(name),
				AI:     strings.EqualFold(name, "Juka AI"),
				System: false,
			}
			byKey[key] = entry
			order = append(order, key)
		}
		entry.Messages++
		if entry.FirstSeen.IsZero() || msg.Timestamp.Before(entry.FirstSeen) {
			entry.FirstSeen = msg.Timestamp
		}
		if !msg.Timestamp.Before(entry.LastSeen) {
			entry.LastSeen = msg.Timestamp
			// A message of files alone reads as what it carried.
			entry.LastText = chatMessagePreview(msg)
			entry.Name = name
			if msg.AvatarURL != "" {
				entry.AvatarURL = msg.AvatarURL
			}
		}
		if msg.UserID != "" {
			entry.UserID = msg.UserID
		}
		if msg.Handle != "" {
			entry.Handle = msg.Handle
		}
		if msg.Bot {
			entry.Bot = true
		}
		if entry.AvatarURL == "" && msg.AvatarURL != "" {
			entry.AvatarURL = msg.AvatarURL
		}
	}

	profiles := make([]chatMemberProfile, 0, len(order))
	for _, key := range order {
		profiles = append(profiles, *byKey[key])
	}
	sort.SliceStable(profiles, func(i, j int) bool {
		return profiles[i].LastSeen.After(profiles[j].LastSeen)
	})
	return profiles
}

// chatMembersList returns the member rows for the list overlay: the local user
// first (the person holding the device), then everyone else by recency. The
// local user is there before writing anything too: their card is where a pad
// renames them.
func chatMembersList() []chatMemberProfile {
	profiles := chatMemberProfiles()
	local := false
	for _, p := range profiles {
		if p.Local {
			local = true
			break
		}
	}
	if !local {
		name := chatDisplayName()
		profiles = append(profiles, chatMemberProfile{Key: "name:" + strings.ToLower(name), Name: name, Local: true})
	}
	sort.SliceStable(profiles, func(i, j int) bool {
		if profiles[i].Local != profiles[j].Local {
			return profiles[i].Local
		}
		return profiles[i].LastSeen.After(profiles[j].LastSeen)
	})
	return profiles
}

// chatProfileForSender builds the card contents for one name/id pair. When the
// message carried a user id the whole history of that id is used, otherwise the
// name alone decides — which is what a relayed or local message allows.
func chatProfileForSender(name, userID string) chatMemberProfile {
	key := "name:" + strings.ToLower(strings.TrimSpace(name))
	if userID != "" {
		key = "id:" + userID
	}
	for _, profile := range chatMemberProfiles() {
		if profile.Key == key {
			return profile
		}
	}
	name = strings.TrimSpace(name)
	return chatMemberProfile{
		Key:   key,
		Name:  name,
		Local: isLocalChatSender(name),
		AI:    strings.EqualFold(name, "Juka AI"),
	}
}

// chatProfileSource names where a profile comes from, in the same words the
// chat header uses.
func chatProfileSource(p chatMemberProfile) string {
	switch {
	case p.Local:
		return "This device"
	case p.AI:
		return "Built-in assistant"
	case p.UserID != "":
		return "Discord"
	default:
		return "Chat"
	}
}

// --- Overlay open/close ---------------------------------------------------

// chatOverlayOpen reports whether a chat profile, the member list, a
// message's file list or Plug AI's Share/Download sheet is up. All are modal
// over the scene.
func chatOverlayOpen() bool {
	return chatProfile.open || chatMembers.open || chatFileSheet.open || chatPlugSheet.open
}

// chatOverlayOwnsInput reports whether the member list or the profile card
// should take the pad, the keys and the clicks. Both float inside the chat
// panel, so off that scene they are stale: they drop themselves here instead of
// swallowing input meant for the screen underneath.
func chatOverlayOwnsInput(config *Config) bool {
	if !chatOverlayOpen() {
		return false
	}
	if !currentSceneHasChat(config) {
		chatProfile = chatProfileCard{}
		chatMembers = chatMembersPanel{}
		chatFileSheet.open = false
		chatFileSheet.choose = nil
		chatPlugSheet.open = false
		chatPlugSheet.choose = nil
		return false
	}
	return true
}

// openChatProfile shows the card for a speaker.
func openChatProfile(name, userID string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	profile := chatProfileForSender(name, userID)
	chatProfile = chatProfileCard{
		open:     true,
		profile:  profile,
		fromList: chatMembers.open,
	}
	chatMembers.open = false
	chatProfile.actions = chatProfileActions(profile)
	requestDiscordMemberDetails(profile.UserID)
	PlayActivateSound()
	return true
}

func closeChatProfile() {
	if chatProfile.open && chatProfile.fromList {
		chatProfile = chatProfileCard{}
		chatMembers.open = true
		return
	}
	chatProfile = chatProfileCard{}
}

// openChatMembers shows the member list for the chat panel.
func openChatMembers() bool {
	rows := chatMembersList()
	if len(rows) == 0 {
		return false
	}
	chatMembers = chatMembersPanel{open: true, rows: rows}
	if idx := chatProfileIndexFor(rows, 0); idx >= 0 {
		chatMembers.focus = idx
	}
	PlayActivateSound()
	return true
}

func closeChatMembers() {
	chatMembers = chatMembersPanel{}
}

// chatProfileIndexFor is a small helper used when the list opens: it keeps the
// focus inside the row slice.
func chatProfileIndexFor(rows []chatMemberProfile, idx int) int {
	if len(rows) == 0 {
		return -1
	}
	return clampIndex(idx, len(rows))
}

// chatProfileActions lists the buttons for a profile, in a stable order, so the
// focus index survives a refresh of the card.
func chatProfileActions(p chatMemberProfile) []chatProfileAction {
	actions := make([]chatProfileAction, 0, 6)
	if p.Local {
		actions = append(actions, chatProfileAction{label: "Rename", kind: "rename"})
	}
	if p.UserID != "" {
		actions = append(actions, chatProfileAction{label: "Copy ID", kind: "copy_id"})
	}
	if !p.System {
		actions = append(actions, chatProfileAction{label: "Mention", kind: "mention"})
	}
	if chatVoiceSelectable(p) {
		actions = append(actions, chatProfileAction{label: "Voice Channel", kind: "voice"})
	}
	if p.Messages > 0 {
		actions = append(actions, chatProfileAction{label: "Latest", kind: "jump"})
	}
	if p.AvatarURL != "" {
		actions = append(actions, chatProfileAction{label: "Picture", kind: "avatar"})
	}
	actions = append(actions, chatProfileAction{label: "Close", kind: "close"})
	return actions
}

// chatProfileSearchText is the mention token the chat inserts: "@name " with
// the spaces of a real name collapsed, so the mention stays one token.
func chatProfileSearchText(p chatMemberProfile) string {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return ""
	}
	return "@" + strings.ReplaceAll(name, " ", "") + " "
}

// --- Input ---------------------------------------------------------------

// handleChatOverlayKey drives both overlays from the keyboard. It reports
// whether the key was consumed, and always consumes while a card is up so the
// scene underneath cannot react.
func handleChatOverlayKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || !chatOverlayOwnsInput(config) {
		return false
	}
	if e.Type != sdl.KEYDOWN {
		return true
	}
	if chatFileSheet.open {
		if e.Keysym.Sym == sdl.K_b {
			setSheetClose(&chatFileSheet)
			return true
		}
		setSheetKey(&chatFileSheet, e.Keysym.Sym)
		return true
	}
	if chatPlugSheet.open {
		if e.Keysym.Sym == sdl.K_b {
			setSheetClose(&chatPlugSheet)
			return true
		}
		setSheetKey(&chatPlugSheet, e.Keysym.Sym)
		return true
	}
	if chatProfile.open {
		switch e.Keysym.Sym {
		case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
			closeChatProfile()
			PlayBackSound()
		case sdl.K_LEFT, sdl.K_a:
			chatProfile.focus = clampIndex(chatProfile.focus-1, len(chatProfile.actions))
			PlayNavSound()
		case sdl.K_RIGHT, sdl.K_d, sdl.K_TAB:
			chatProfile.focus = clampIndex(chatProfile.focus+1, len(chatProfile.actions))
			PlayNavSound()
		case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE:
			if chatProfile.focus >= 0 && chatProfile.focus < len(chatProfile.actions) {
				activateChatProfileAction(chatProfile.actions[chatProfile.focus].kind, config)
			}
		}
		return true
	}
	switch e.Keysym.Sym {
	case sdl.K_ESCAPE, sdl.K_b:
		closeChatMembers()
		PlayBackSound()
	case sdl.K_UP, sdl.K_w:
		if chatMembers.focus > 0 {
			chatMembers.focus--
			chatMembersEnsureVisible()
			PlayNavSound()
		}
	case sdl.K_DOWN, sdl.K_s:
		if chatMembers.focus < len(chatMembers.rows)-1 {
			chatMembers.focus++
			chatMembersEnsureVisible()
			PlayNavSound()
		}
	case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE:
		if chatMembers.focus >= 0 && chatMembers.focus < len(chatMembers.rows) {
			row := chatMembers.rows[chatMembers.focus]
			openChatProfile(row.Name, row.UserID)
		}
	case sdl.K_x:
		chatVoiceSelectFocused()
	case sdl.K_y:
		chatVoiceStartMembers(config)
	}
	return true
}

// ctrlChatOverlay is the controller twin of handleChatOverlayKey.
func ctrlChatOverlay(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil {
		return chatOverlayOwnsInput(config)
	}
	if !chatOverlayOwnsInput(config) {
		return false
	}
	if chatFileSheet.open {
		setSheetPad(&chatFileSheet, e.Button)
		return true
	}
	if chatPlugSheet.open {
		setSheetPad(&chatPlugSheet, e.Button)
		return true
	}
	if chatProfile.open {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			chatProfile.focus = clampIndex(chatProfile.focus-1, len(chatProfile.actions))
			PlayNavSound()
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			chatProfile.focus = clampIndex(chatProfile.focus+1, len(chatProfile.actions))
			PlayNavSound()
		case sdl.CONTROLLER_BUTTON_A:
			if chatProfile.focus >= 0 && chatProfile.focus < len(chatProfile.actions) {
				activateChatProfileAction(chatProfile.actions[chatProfile.focus].kind, config)
			}
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			closeChatProfile()
			PlayBackSound()
		}
		return true
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		if chatMembers.focus > 0 {
			chatMembers.focus--
			chatMembersEnsureVisible()
			PlayNavSound()
		}
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		if chatMembers.focus < len(chatMembers.rows)-1 {
			chatMembers.focus++
			chatMembersEnsureVisible()
			PlayNavSound()
		}
	case sdl.CONTROLLER_BUTTON_A:
		if chatMembers.focus >= 0 && chatMembers.focus < len(chatMembers.rows) {
			row := chatMembers.rows[chatMembers.focus]
			openChatProfile(row.Name, row.UserID)
		}
	case sdl.CONTROLLER_BUTTON_X:
		chatVoiceSelectFocused()
	case sdl.CONTROLLER_BUTTON_Y:
		chatVoiceStartMembers(config)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		closeChatMembers()
		PlayBackSound()
	}
	return true
}

func chatMembersEnsureVisible() {
	visible := chatMembers.layout.visible
	if visible < 1 {
		visible = chatMembersMax
	}
	if chatMembers.focus < chatMembers.scroll {
		chatMembers.scroll = chatMembers.focus
	}
	if chatMembers.focus >= chatMembers.scroll+visible {
		chatMembers.scroll = chatMembers.focus - visible + 1
	}
	chatMembers.scroll = clampIndex(chatMembers.scroll, len(chatMembers.rows)-visible+1)
}

// chatOverlayClick consumes clicks while either overlay is up: a click on an
// action or a member row activates it, anything else dismisses the card so the
// scene underneath never receives a stray tap.
func chatOverlayClick(mx, my int32, config *Config) bool {
	if !chatOverlayOpen() {
		return false
	}
	if chatFileSheet.open {
		setSheetMouse(&chatFileSheet, mx, my)
		return true
	}
	if chatPlugSheet.open {
		setSheetMouse(&chatPlugSheet, mx, my)
		return true
	}
	if chatProfile.open {
		if chatProfile.profile.AvatarURL != "" && pointInRect(mx, my, chatProfile.avatar) {
			activateChatProfileAction("avatar", config)
			return true
		}
		for _, action := range chatProfile.actions {
			if pointInRect(mx, my, action.rect) {
				activateChatProfileAction(action.kind, config)
				return true
			}
		}
		if !pointInRect(mx, my, chatProfileCardRect()) {
			closeChatProfile()
			PlayBackSound()
		}
		return true
	}
	if chatMembers.voiceButton.W > 0 && pointInRect(mx, my, chatMembers.voiceButton) {
		chatVoiceStartMembers(config)
		return true
	}
	for i := 0; i < chatMembers.layout.visible && chatMembers.scroll+i < len(chatMembers.rows); i++ {
		rowRect := chatMembers.layout.rowRect(i)
		if pointInRect(mx, my, rowRect) {
			chatMembers.focus = chatMembers.scroll + i
			row := chatMembers.rows[chatMembers.focus]
			if mx >= rowRect.X+rowRect.W-48 && chatVoiceSelectable(row) {
				chatVoiceSelectFocused()
				return true
			}
			openChatProfile(row.Name, row.UserID)
			return true
		}
	}
	if !pointInRect(mx, my, chatMembers.rect) {
		closeChatMembers()
		PlayBackSound()
	}
	return true
}

// activateChatProfileAction runs one card button.
func activateChatProfileAction(kind string, config *Config) {
	profile := chatProfile.profile
	switch kind {
	case "close":
		closeChatProfile()
		PlayBackSound()
	case "rename":
		closeChatProfile()
		closeChatMembers()
		vkOpenName()
	case "copy_id":
		if profile.UserID != "" {
			if err := copyTextToClipboard(profile.UserID, "Chat"); err != nil {
				showToast("Could not copy the user ID", ColorToastWarn)
			} else {
				showToast("User ID copied", ToastInfo())
			}
		}
	case "mention":
		if token := chatProfileSearchText(profile); token != "" {
			closeChatProfile()
			closeChatMembers()
			// A mention belongs in the community channel, whichever tab the
			// card was opened from.
			chatSelectTab(chatTabCommunity)
			chatInputText += token
			chatOpenKeyboard()
		}
	case "voice":
		closeChatProfile()
		closeChatMembers()
		chatVoiceStartFor(config, []string{profile.Name})
	case "jump":
		jumpToMemberLatest(profile)
	case "avatar":
		if profile.AvatarURL != "" {
			url := chatAvatarURLAtSize(profile.AvatarURL, 256)
			closeChatProfile()
			closeChatMembers()
			openImageViewerURL(url)
		}
	}
}

// jumpToMemberLatest closes the card and scrolls the history to the speaker's
// newest message, selecting it so the next press acts on it. It is how a
// profile answers "what did they say?" without leaving the chat.
func jumpToMemberLatest(p chatMemberProfile) bool {
	msgs := chatTabMessages(chatTabCommunity)
	index := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if chatMemberKey(msgs[i]) == p.Key {
			index = i
			break
		}
	}
	if index < 0 {
		showToast("No messages from "+p.Name+" in this history", ToastWarn())
		return false
	}
	closeChatProfile()
	closeChatMembers()
	chatSelectTab(chatTabCommunity)
	chatFocusMessage(msgs, index, chatAnchorBottom)
	return true
}

// chatAvatarURLAtSize asks Discord's CDN for a sharp avatar at the size the
// profile card draws. Other hosts keep whatever URL they had.
func chatAvatarURLAtSize(rawURL string, size int) string {
	idx := strings.Index(rawURL, "?size=")
	if idx < 0 {
		return rawURL
	}
	return fmt.Sprintf("%s?size=%d", rawURL[:idx], size)
}

// --- Layout and drawing ---------------------------------------------------

// chatProfileCardRect centers the profile card. It is clamped to the viewport
// so a small panel keeps the whole card on screen.
func chatProfileCardRect() sdl.Rect {
	w, h := chatProfileCardW, chatProfileCardH
	if w > screenWidth-32 {
		w = screenWidth - 32
	}
	if h > screenHeight-140 {
		h = screenHeight - 140
	}
	return sdl.Rect{
		X: (screenWidth - w) / 2,
		Y: (screenHeight - h) / 2,
		W: w,
		H: h,
	}
}

// chatMembersLayout is shared by drawing, navigation and hit testing. The
// font height is measured after UI and accessibility scaling have been applied.
type chatMembersLayout struct {
	rect    sdl.Rect
	headerH int32
	rowH    int32
	footerH int32
	visible int
}

func chatMembersLayoutFor(width, height, lineH int32, count int) chatMembersLayout {
	w := min32(chatMembersCardW, max32(1, width-32))
	lineH = max32(1, lineH)
	headerH := max32(52, lineH+24)
	footerH := max32(76, lineH+54)
	rowH := max32(chatMemberRowMinH, 2*lineH+14+SpaceXS)
	available := max32(1, height-32)
	visible := int(max32(0, (available-headerH-footerH)/rowH))
	visible = min(min(visible, chatMembersMax), count)
	// Preserve one scroll slot on a very small viewport; row drawing is
	// clipped to the space left between the header and footer.
	if count > 0 && visible == 0 {
		visible = 1
	}
	h := min32(available, headerH+int32(visible)*rowH+footerH)
	return chatMembersLayout{
		rect:    sdl.Rect{X: (width - w) / 2, Y: (height - h) / 2, W: w, H: h},
		headerH: headerH, rowH: rowH, footerH: footerH, visible: visible,
	}
}

func (l chatMembersLayout) rowRect(i int) sdl.Rect {
	y := l.rect.Y + l.headerH + int32(i)*l.rowH
	bottom := l.rect.Y + l.rect.H - l.footerH
	return sdl.Rect{X: l.rect.X + 16, Y: y, W: max32(0, l.rect.W-32),
		H: max32(0, min32(l.rowH-SpaceXS, bottom-y-SpaceXS))}
}

// drawChatScrim dims the scene behind a card so the card reads as foreground:
// the shared overlay scrim, in the backdrop's own tone.
func drawChatScrim(renderer *sdl.Renderer) {
	drawOverlayScrim(renderer)
}

// chatCardButtonStyle is a profile or member card's action pill: Home's glass
// with its focus ring.
func chatCardButtonStyle(font *ttf.Font) UIButtonStyle {
	return UIButtonStyle{
		Variant:  UIButtonSecondary,
		Font:     font,
		Pill:     true,
		NoShadow: true,
	}
}

// renderChatProfile draws the profile card. It is called by the shared render
// loop after the scene so it floats above the chat panel.
func renderChatProfile(renderer *sdl.Renderer, config *Config) {
	if !chatProfile.open || renderer == nil {
		return
	}
	font, _ := getCachedFont(config, "small")
	titleFont, _ := getCachedFont(config, "medium")
	if font == nil {
		return
	}
	if titleFont == nil {
		titleFont = font
	}

	r := chatProfileCardRect()
	chatProfile.rect = r
	drawChatScrim(renderer)
	drawOverlayCard(renderer, r)

	p := chatProfile.profile
	details := chatDetailsFor(p.UserID)
	displayName := p.Name
	if details.nickname != "" {
		displayName = details.nickname
	}

	avatarSize := int32(84)
	pad := int32(20)
	ax, ay := r.X+pad, r.Y+pad
	chatProfile.avatar = sdl.Rect{X: ax, Y: ay, W: avatarSize, H: avatarSize}
	renderChatAvatar(renderer, config, titleFont, ax, ay, avatarSize, p.Name,
		chatAvatarURLAtSize(p.AvatarURL, 128), senderColorForName(p.Name))

	// Discord puts the name on one line and the handle under it; the badge on
	// the right says how the account is known.
	textX := ax + avatarSize + SpaceMD
	textW := r.X + r.W - pad - textX
	if textW < 80 {
		textW = 80
	}
	nameCol := ColorTextPrimary()
	// Names and messages are what people wrote, so they are drawn without the
	// config's $variable substitution.
	chatDrawSenderName(renderer, config, titleFont, displayName, nameCol, textX, ay+2, textW)
	handle := ""
	if p.Handle != "" {
		handle = "@" + p.Handle
	} else if p.Local {
		handle = "Local chat name"
	} else if p.AI {
		handle = "Answers run on Groq"
	}
	if handle != "" {
		chatText(renderer, config, font, ellipsize(font, sanitizeCached(font, handle), textW), ColorTextSecondary(), textX, ay+2+int32(titleFont.Height())+2)
	}

	// Badges: BOT / YOU / AI, drawn after the handle so they never collide.
	badges := make([]string, 0, 2)
	if p.Bot {
		badges = append(badges, "BOT")
	}
	if p.Local {
		badges = append(badges, "YOU")
	}
	if p.AI {
		badges = append(badges, "AI")
	}
	badgeY := ay + 2 + int32(titleFont.Height()) + 2 + int32(font.Height()) + 4
	for _, label := range badges {
		bw, _ := measureText(font, label)
		bw += 14
		bh := int32(font.Height()) + 6
		chatFillRound(renderer, sdl.Rect{X: textX, Y: badgeY, W: bw, H: bh}, bh/2, WithAlpha(glassAccent(), 45))
		chatText(renderer, config, font, label, InfoInk(), textX+7, badgeY+3)
		textX += bw + 6
	}

	// Divider under the identity block.
	dividerY := r.Y + pad + avatarSize + 12
	setDrawColor(renderer, glassHairline())
	renderer.FillRect(&sdl.Rect{X: r.X + pad, Y: dividerY, W: r.W - pad*2, H: 1})

	rowY := dividerY + 10
	lineH := int32(font.Height())
	metaW := r.W - pad*2

	// Where the account lives, and when it joined.
	source := chatProfileSource(p)
	if p.UserID != "" && details.joined.Year() > 1 {
		source += " · member since " + formatDate(config, details.joined)
	}
	renderText(renderer, config, font, ellipsize(font, source, metaW), ColorTextTertiary(), r.X+pad, rowY)
	rowY += lineH + 4

	if len(details.roles) > 0 {
		label := "Roles: " + strings.Join(details.roles, ", ")
		chatText(renderer, config, font, ellipsize(font, sanitizeCached(font, label), metaW), ColorTextSecondary(), r.X+pad, rowY)
		rowY += lineH + 4
	}

	// What they said last, quoted the way a chat reply quotes it. It is the
	// most useful thing a profile can show before the player jumps there.
	if p.LastText != "" {
		last := "Last: " + chatQuoteSummary(p.LastText, 160)
		chatText(renderer, config, font, ellipsize(font, sanitizeCached(font, last), metaW), ColorTextSecondary(), r.X+pad, rowY)
		rowY += lineH + 4
	}

	stat := fmt.Sprintf("%d message", p.Messages)
	if p.Messages != 1 {
		stat += "s"
	}
	if !p.LastSeen.IsZero() {
		stat += " · last " + timeSince(p.LastSeen)
	}
	if !p.FirstSeen.IsZero() && p.LastSeen.Sub(p.FirstSeen) > 24*time.Hour {
		stat += " · first seen " + formatDate(config, p.FirstSeen)
	}
	if p.Messages > 0 {
		renderText(renderer, config, font, ellipsize(font, stat, metaW), ColorTextSecondary(), r.X+pad, rowY)
		rowY += lineH + 4
	}
	if p.UserID != "" {
		id := "ID " + p.UserID
		renderText(renderer, config, font, ellipsize(font, id, metaW), ColorTextTertiary(), r.X+pad, rowY)
	}

	// Actions along the bottom, wrapping to a second row on a narrow card.
	buttonH := int32(30)
	buttonY := r.Y + r.H - pad - buttonH
	if len(chatProfile.actions) > 4 {
		buttonY -= buttonH + SpaceSM
	}
	bx := r.X + pad
	for i := range chatProfile.actions {
		action := &chatProfile.actions[i]
		labelW, _, _ := measureUIText(font, action.label)
		w := int32(labelW) + 22
		if bx+w > r.X+r.W-pad {
			bx = r.X + pad
			buttonY += buttonH + SpaceSM
		}
		action.rect = UIButton(renderer, config, sdl.Rect{X: bx, Y: buttonY, W: w, H: buttonH}, action.label,
			chatCardButtonStyle(font), UIButtonState{Focused: i == chatProfile.focus})
		bx += w + SpaceSM
	}
}

// renderChatMembers draws the member list card.
func renderChatMembers(renderer *sdl.Renderer, config *Config) {
	if !chatMembers.open || renderer == nil {
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	chatMembers.rows = chatMembersList()
	chatMembers.focus = clampIndex(chatMembers.focus, len(chatMembers.rows))
	chatMembers.layout = chatMembersLayoutFor(screenWidth, screenHeight, int32(font.Height()), len(chatMembers.rows))
	chatMembersEnsureVisible()
	layout := chatMembers.layout
	r := layout.rect
	chatMembers.rect = r
	drawChatScrim(renderer)
	drawOverlayCard(renderer, r)

	pad := int32(16)
	renderText(renderer, config, font, "Members", ColorTextPrimary(), r.X+pad, r.Y+14)
	count := fmt.Sprintf("%d", len(chatMembers.rows))
	countW, _, _ := measureUIText(font, count)
	renderText(renderer, config, font, count, ColorTextTertiary(), r.X+r.W-pad-int32(countW), r.Y+14)

	setDrawColor(renderer, glassHairline())
	renderer.FillRect(&sdl.Rect{X: r.X + pad, Y: r.Y + layout.headerH - 8, W: r.W - pad*2, H: 1})

	for i := chatMembers.scroll; i < len(chatMembers.rows) && i < chatMembers.scroll+layout.visible; i++ {
		row := chatMembers.rows[i]
		rowRect := layout.rowRect(i - chatMembers.scroll)
		if rowRect.H <= 0 || rowRect.W <= 0 {
			continue
		}
		UIListRow(renderer, rowRect, RadiusSM, i == chatMembers.focus, false)
		renderWithClip(renderer, rowRect.X, rowRect.Y, rowRect.W, rowRect.H, func(renderer *sdl.Renderer) {
			avatar := int32(32)
			renderChatAvatar(renderer, config, font, rowRect.X+8, rowRect.Y+(rowRect.H-avatar)/2, avatar, row.Name, row.AvatarURL, senderColorForName(row.Name))
			nameX := rowRect.X + 8 + avatar + 10
			textW := max32(0, rowRect.X+rowRect.W-8-nameX)
			tag := ""
			switch {
			case row.Local:
				tag = "YOU"
			case row.AI:
				tag = "AI"
			case row.Bot:
				tag = "BOT"
			}
			nameW := textW
			if tag != "" {
				tw, _, _ := measureUIText(font, tag)
				nameW = max32(0, textW-int32(tw)-20)
			}
			textY := rowRect.Y + max32(0, (rowRect.H-2*int32(font.Height()))/2)
			if nameW > 0 {
				chatDrawSenderName(renderer, config, font, row.Name, ColorTextPrimary(), nameX, textY, nameW)
			}
			meta := fmt.Sprintf("%d msg", row.Messages)
			if !row.LastSeen.IsZero() {
				meta += " · " + timeSince(row.LastSeen)
			}
			if nameW > 0 {
				renderText(renderer, config, font, ellipsize(font, meta, nameW), ColorTextTertiary(), nameX, textY+int32(font.Height()))
			}
			if tag != "" {
				tw, _, _ := measureUIText(font, tag)
				chipW := int32(tw) + 12
				chipX := rowRect.X + rowRect.W - chipW - 8
				chipH := int32(font.Height()) + 4
				chipY := rowRect.Y + (rowRect.H-chipH)/2
				chatFillRound(renderer, sdl.Rect{X: chipX, Y: chipY, W: chipW, H: chipH}, chipH/2, WithAlpha(glassAccent(), 45))
				chatText(renderer, config, font, tag, InfoInk(), chipX+6, chipY+2)
			}
			if _, selected := chatMembers.selected[row.Key]; selected {
				chatFillDisc(renderer, rowRect.X+rowRect.W-25, rowRect.Y+(rowRect.H-18)/2, 18, glassAccent())
				chatText(renderer, config, font, "✓", ColorTextPrimary(), rowRect.X+rowRect.W-29, rowRect.Y+(rowRect.H-int32(font.Height()))/2)
			} else if chatVoiceSelectable(row) {
				chatFillDisc(renderer, rowRect.X+rowRect.W-25, rowRect.Y+(rowRect.H-18)/2, 18, glassA(20))
			}
		})
	}
	voiceLabel := "Voice Channel"
	if n := len(chatMembers.selected); n > 0 {
		voiceLabel = fmt.Sprintf("Voice Channel (%d)", n)
	}
	buttonW := int32(210)
	chatMembers.voiceButton = UIButton(renderer, config,
		sdl.Rect{X: r.X + (r.W-buttonW)/2, Y: r.Y + r.H - layout.footerH + 8, W: buttonW, H: 34},
		voiceLabel, UIButtonStyle{Variant: UIButtonPrimary, Font: font}, UIButtonState{})

	// Keep the action hints visible when a larger font leaves no room for the
	// optional scroll hint.
	hint := hintLine(FooterHint{"A", "Profile"}, FooterHint{"X", "Select"}, FooterHint{"Y", "Voice"}, FooterHint{"B", "Close"})
	if len(chatMembers.rows) > layout.visible {
		withScroll := hintLine(FooterHint{"Up/Down", "Move"}, FooterHint{"X", "Select"}, FooterHint{"Y", "Voice"}, FooterHint{"B", "Close"})
		if w, _, _ := measureUIText(font, withScroll); int32(w) <= r.W-2*pad {
			hint = withScroll
		}
	}
	hint = ellipsize(font, hint, max32(1, r.W-2*pad))
	hintW, _, _ := measureUIText(font, hint)
	renderText(renderer, config, font, hint, ColorTextTertiary(), r.X+(r.W-int32(hintW))/2, r.Y+r.H-23)
}

func chatVoiceSelectable(p chatMemberProfile) bool {
	return !p.Local && !p.Bot && !p.AI && !p.System && p.Name != ""
}

func chatVoiceSelectFocused() {
	if chatMembers.focus < 0 || chatMembers.focus >= len(chatMembers.rows) {
		return
	}
	p := chatMembers.rows[chatMembers.focus]
	if !chatVoiceSelectable(p) {
		showToast("Select someone else to invite", ToastInfo())
		return
	}
	if chatMembers.selected == nil {
		chatMembers.selected = make(map[string]chatMemberProfile)
	}
	if _, ok := chatMembers.selected[p.Key]; ok {
		delete(chatMembers.selected, p.Key)
	} else {
		if len(chatMembers.selected) >= chatVoiceMaxMembers-1 {
			showToast("A Voice Channel holds up to 8 people", ToastInfo())
			return
		}
		chatMembers.selected[p.Key] = p
	}
	PlayNavSound()
}

func chatVoiceStartMembers(config *Config) {
	names := make([]string, 0, len(chatMembers.selected))
	for _, p := range chatMembers.rows {
		if _, ok := chatMembers.selected[p.Key]; ok {
			names = append(names, p.Name)
		}
	}
	if len(names) == 0 && chatMembers.focus >= 0 && chatMembers.focus < len(chatMembers.rows) {
		if p := chatMembers.rows[chatMembers.focus]; chatVoiceSelectable(p) {
			names = append(names, p.Name)
		}
	}
	closeChatMembers()
	chatVoiceStartFor(config, names)
}
