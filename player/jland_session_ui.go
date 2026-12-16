package main

// jland_session_ui.go — the session sheet, the chat sheet and their keyboard.
//
// Both sheets are drawn into the game's own rectangle, so they work on the
// JukaLand screen and in the browser's offline page. The session sheet hosts,
// lists the sessions heard on the Wi-Fi, joins one with a press or with a code,
// and says who is in the world. The chat sheet is the session's chat: a quick
// phrase for a pad, a real message through the on-screen keyboard, and the
// Discord switch that also posts what you say to the community channel, and
// shows what the channel says back.

import (
	"fmt"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	jlandSheetNone = iota
	jlandSheetSession
	jlandSheetChat
)

// jlandSheetAction is what a row does when it is pressed.
type jlandSheetAction int

const (
	jlandActHost         jlandSheetAction = iota
	jlandActJoin                          // a listed session, its address in invite
	jlandActJoinCode                      // type an address and code
	jlandActStop                          // stop hosting
	jlandActLeave                         // leave the session
	jlandActChat                          // open the chat sheet
	jlandActDiscord                       // switch the Discord mirror
	jlandActRelay                         // set the internet relay
	jlandActRefresh                       // scan again
	jlandActSay                           // type a message
	jlandActQuick                         // send the quick phrase on screen
	jlandActRetry                         // post the last unsent line again
	jlandActClose                         // close the sheet
	jlandActHostInternet                  // host through a relay this device runs
)

type jlandSheetRow struct {
	label  string
	detail string
	action jlandSheetAction
	invite string
}

// jlandQuickPhrases are what a pad can say without a keyboard.
var jlandQuickPhrases = [...]string{
	"Hello!", "Nice build!", "Where are you?", "Follow me", "Thanks!", "Look at this!",
}

// jlandUI is the sheets' focus and the text the keyboard is editing. Only the
// main thread touches it.
// The sheet's row geometry. The card starts at the full height and shrinks its
// rows down to the minimum when the view cannot hold them at 48 px.
const (
	jlandSheetRowH    = int32(48)
	jlandSheetMinRowH = int32(34)
	jlandSheetRowGap  = int32(10)
)

var jlandUI struct {
	sheet int
	focus int
	rows  []jlandSheetRow
	rects [14]sdl.Rect
	count int

	// The view the sheet was last laid out in and the card it filled: the hit
	// rects are checked against these (a row outside the card is a row nobody
	// can press).
	view sdl.Rect
	card sdl.Rect

	quick int
	input string // the join field's buffer
	draft string // the chat field's buffer
	// relayInput is the internet relay address being typed, and chatHidden
	// is the player's word on the always-on chat feed (hold L2).
	relayInput string
	chatHidden bool

	rowsAt    uint64
	rowSig    string
	rowsW     int32 // the view the rows were built for
	rowsH     int32
	chatAt    uint64
	shownAt   int64
	lastFeedN int
}

// jlandSheetOpen reports whether a sheet owns the screen's input.
func jlandSheetOpen() bool { return jlandUI.sheet != jlandSheetNone }

// jlandSheetOpenChat reports whether the chat sheet is up.
func jlandSheetOpenChat() bool { return jlandUI.sheet == jlandSheetChat }

// vkOpenJLandJoin opens the keyboard on the session invite: an address and a
// five-character code, or just the code when the session is listed nearby.
func vkOpenJLandJoin() {
	chatInputActive = false
	unitInputActive = false
	vkTarget = vkTargetJLand
	vkLayer = vkLayerLetters
	vkLayoutSig = ""
	keyboardPosY, keyboardPosX = 0, 0
	jlandUI.input = ""
	virtualKeyboardActive = true
	vkAnimStart = sdl.GetTicks64()
	sdl.StartTextInput()
	vkEnsureLayout()
}

// vkOpenJLandChat opens the keyboard on the session's chat.
func vkOpenJLandChat() {
	chatInputActive = false
	unitInputActive = false
	vkTarget = vkTargetJLandChat
	vkLayer = vkLayerLetters
	vkLayoutSig = ""
	keyboardPosY, keyboardPosX = 0, 0
	jlandUI.draft = ""
	virtualKeyboardActive = true
	vkAnimStart = sdl.GetTicks64()
	sdl.StartTextInput()
	vkEnsureLayout()
}

// jlandJoinSubmit joins from what was typed in the keyboard.
func jlandJoinSubmit(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	jlandUI.input = text
	if err := jlandNetJoin(appConfig, text); err != nil {
		jlandNoteJoinFailure(text)
		ShowToast(err.Error(), ToastKindWarning)
		return
	}
	ShowToast("Joined "+jlandNet.roomName, ToastKindSuccess)
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
}

// jlandChatSubmit sends what was typed in the keyboard's session-chat field.
func jlandChatSubmit(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if err := jlandNetSay(text); err != nil {
		ShowToast(err.Error(), ToastKindWarning)
		return
	}
	PlayActivateSound()
	if jlandUI.sheet == jlandSheetNone {
		jlandUI.sheet = jlandSheetChat
	}
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
}

// jlandDeviceName is the name this device is known by in a session: the user's
// name from Settings, else the name Chat already signs messages with.
func jlandDeviceName(config *Config) string {
	name := ""
	if config != nil {
		name = strings.TrimSpace(userName(config))
	}
	if name == "" {
		name = chatDisplayName()
	}
	return partyMemberName(name)
}

// jlandSheetMessage is the one-line hint under a sheet's rows: what is wrong,
// or what to try next.
func jlandSheetMessage() string {
	if jlandNet.err != "" {
		return jlandNet.err
	}
	if jlandNet.active() {
		if n := jlandSessionCount(jlandNet.hosting, len(jlandNet.players)); n != "" {
			return n
		}
		return "In the session"
	}
	if rooms := jlandNearbySnapshot(); len(rooms) > 0 {
		return "Sessions found on this Wi-Fi"
	}
	if jlandNearbyBusy() {
		return "Looking for sessions nearby…"
	}
	return "Host a world for friends on this Wi-Fi"
}

// jlandSessionCount is how many people the session sheet's hint and the
// world's chip both name: a host on their own is waiting for friends rather
// than "1 in the world" — the room seats the host — and a joiner on their own
// is one person in the world. Empty when the world has nobody. One owner, so
// the sheet and the chip cannot disagree on the first frame of hosting.
func jlandSessionCount(hosting bool, players int) string {
	switch {
	case players > 1:
		return fmt.Sprintf("%d in the world", players)
	case hosting:
		return "waiting for friends"
	case players == 1:
		return "1 in the world"
	}
	return ""
}

// jlandSheetCardWidth is the width of a sheet's card in a view: the sheet's
// 640 px cap, with 16 px of edge each side on a narrower view. The row width
// is this less OverlayPadX each side.
func jlandSheetCardWidth(view sdl.Rect) int32 {
	return min(int32(640), view.W-32)
}

// jlandNearbyBusy reports whether a scan has been started and is still going.
func jlandNearbyBusy() bool {
	jlandNearby.mu.Lock()
	defer jlandNearby.mu.Unlock()
	return jlandNearby.cancel != nil && jlandNearby.scans == 0
}

// jlandSessionRows builds the session sheet's rows from the live state.
// jlandSheetRowCap is how many rows the panel can show at the smallest row
// height it uses. A short canvas (the compact 4:3 profile, or the largest
// accessibility text) cannot hold a long nearby list plus the action rows; the
// list yields so every row that is drawn has room inside the card.
func jlandSheetRowCap(config *Config, view sdl.Rect) int {
	maxRows := len(jlandUI.rects)
	if config == nil || view.H <= 0 {
		return maxRows
	}
	hintFont, _ := getCachedFont(config, "small")
	if hintFont == nil {
		return maxRows
	}
	title, detail := jlandSheetInfo()
	headerH := UIPanelHeaderBand(config, UIPanelHeader(title, detail, "gamepad"), 14)
	hintH := int32(hintFont.Height()) + 18
	avail := view.H - 16 - headerH - hintH - 8
	if avail <= 0 {
		return 1
	}
	fit := int((avail + jlandSheetRowGap) / (jlandSheetMinRowH + jlandSheetRowGap))
	if fit < 1 {
		fit = 1
	}
	if fit < maxRows {
		maxRows = fit
	}
	return maxRows
}

func jlandSessionRows() []jlandSheetRow {
	rows := make([]jlandSheetRow, 0, len(jlandUI.rects))
	switch {
	case jlandNet.hosting:
		rows = append(rows,
			jlandSheetRow{label: "Chat", detail: "Talk to everyone in the world", action: jlandActChat},
			jlandSheetRow{label: "Stop hosting", detail: "The world stays on this card", action: jlandActStop},
			jlandSheetRow{label: jlandDiscordLabel(), action: jlandActDiscord},
			jlandSheetRow{label: "Close", action: jlandActClose},
		)
		return rows
	case jlandNet.client != nil:
		rows = append(rows,
			jlandSheetRow{label: "Chat", detail: "Talk to everyone in the world", action: jlandActChat},
			jlandSheetRow{label: "Leave the session", detail: "Your own world comes back", action: jlandActLeave},
			jlandSheetRow{label: jlandDiscordLabel(), action: jlandActDiscord},
			jlandSheetRow{label: "Close", action: jlandActClose},
		)
		return rows
	}
	relay := jlandRelayConfigured(appConfig)
	host := jlandSheetRow{label: "Host a session", detail: "Share this world on your Wi-Fi", action: jlandActHost}
	if relay != "" {
		host = jlandSheetRow{label: "Host on the internet", detail: "Through " + relay, action: jlandActHost}
	}
	settings := jlandSheetRow{label: jlandRelayRowLabel(relay), detail: jlandRelayRowDetail(relay), action: jlandActRelay}
	// With no relay set, this device can publish one itself, so a friend in
	// another home needs nothing but the invite (jland_internet.go).
	internetHost := relay == "" && jlandInternetPossible()

	// One press to get back into the session joined last time, and one press
	// to try what just failed, so a filtered Wi-Fi never means retyping an
	// address.
	saved := jlandSavedInvite()
	failed := strings.TrimSpace(jlandFailedInvite)

	// The nearby list is what gives way on a short panel; these rows after it
	// are always offered.
	tail := 3 // Join with a code, Look again, Close
	if saved != "" {
		tail++
	}
	if failed != "" && failed != saved {
		tail++
	}
	capRows := jlandSheetRowCap(appConfig, jlandUI.view)
	head := []jlandSheetRow{host}
	if internetHost && capRows >= len(head)+2+tail {
		head = append(head, jlandSheetRow{label: "Host over the internet", detail: "Friends type the invite — no server to run", action: jlandActHostInternet})
	}
	if capRows >= len(head)+1+tail {
		// The relay address is a setting, set once and rarely looked at again,
		// so it is the first row to give way when the panel cannot hold it:
		// what a player needs now is to host, join, scan again or close.
		head = append(head, settings)
	}
	rows = append(rows, head...)
	nearby := capRows - len(head) - tail
	if nearby > 0 {
		for _, room := range jlandNearbySnapshot() {
			if nearby == 0 {
				break
			}
			detail := room.Host
			if detail == "" {
				detail = "JukaHub"
			}
			detail = fmt.Sprintf("%s · %d in the world", detail, room.Players)
			rows = append(rows, jlandSheetRow{
				label: room.Room, detail: detail, action: jlandActJoin, invite: room.Invite(),
			})
			nearby--
		}
	}
	if saved != "" {
		rows = append(rows, jlandSheetRow{label: "Join again", detail: saved, action: jlandActJoin, invite: saved})
	}
	if failed != "" && failed != saved {
		rows = append(rows, jlandSheetRow{label: "Try again", detail: failed, action: jlandActJoin, invite: failed})
	}
	detail := "Type the address and code"
	if relay != "" {
		detail = "Type the code — the relay finds the world"
	}
	rows = append(rows, jlandSheetRow{label: "Join with a code", detail: detail, action: jlandActJoinCode})
	rows = append(rows, jlandSheetRow{label: "Look again", detail: "Scan this Wi-Fi again", action: jlandActRefresh})
	rows = append(rows, jlandSheetRow{label: "Close", action: jlandActClose})
	return rows
}

// jlandRelayRowLabel and jlandRelayRowDetail name the internet row: with no
// relay set it explains what one buys, and with one it shows it.
func jlandRelayRowLabel(relay string) string {
	if relay == "" {
		return "Play over the internet"
	}
	return "Internet relay: set"
}

func jlandRelayRowDetail(relay string) string {
	if relay == "" {
		return "Enter a relay address to play anywhere, not just on this Wi-Fi"
	}
	return relay
}

// vkOpenJLandRelay opens the keyboard on the relay address.
func vkOpenJLandRelay() {
	chatInputActive = false
	unitInputActive = false
	vkTarget = vkTargetJLandRelay
	vkLayer = vkLayerLetters
	vkLayoutSig = ""
	keyboardPosY, keyboardPosX = 0, 0
	jlandUI.relayInput = jlandRelayConfigured(appConfig)
	virtualKeyboardActive = true
	vkAnimStart = sdl.GetTicks64()
	sdl.StartTextInput()
}

// jlandRelaySubmit stores the relay address typed on the keyboard ("" clears
// it), and says which kind of session the next host or join will be.
func jlandRelaySubmit(text string) {
	if err := jlandRelaySet(appConfig, text); err != nil {
		ShowToast(err.Error(), ToastKindWarning)
		return
	}
	relay := jlandRelayConfigured(appConfig)
	if relay == "" {
		ShowToast("Internet relay cleared — sessions stay on your Wi-Fi", ToastKindInfo)
		return
	}
	ShowToast("Internet relay set — host, or join a friend's code", ToastKindSuccess)
}

// jlandToggleChatFeed shows or hides the always-on chat feed (hold L2).
func jlandToggleChatFeed() {
	if !jlandNet.active() {
		return
	}
	jlandUI.chatHidden = !jlandUI.chatHidden
	PlayNavSound()
	if jlandUI.chatHidden {
		ShowToast("Chat hidden — hold L2 to show it", ToastKindInfo)
	} else {
		ShowToast("Chat on screen", ToastKindInfo)
	}
}

// jlandShowChatFeed makes the always-on chat feed visible (tap L2), so the
// last Discord/chat messages stay in the translucent box instead of opening a
// menu.
func jlandShowChatFeed() {
	if !jlandNet.active() {
		return
	}
	if jlandUI.chatHidden {
		jlandUI.chatHidden = false
		PlayNavSound()
		ShowToast("Chat on screen", ToastKindInfo)
	}
}

// jlandQuickChat opens the keyboard on the session's chat (tap L2, or T):
// the quick way to say something without leaving the world. Without a session
// it opens the session sheet, where a world can be hosted or joined.
func jlandQuickChat() {
	if jlandRT.paused || jlandSheetOpen() {
		return
	}
	if !jlandNet.active() {
		jlandOpenSessionSheet()
		return
	}
	jlandUI.chatHidden = false
	vkOpenJLandChat()
}

// jlandChatRows builds the chat sheet's rows.
func jlandChatRows() []jlandSheetRow {
	rows := []jlandSheetRow{
		{label: "Say something…", detail: "Opens the keyboard", action: jlandActSay},
		{label: jlandQuickPhrases[jlandUI.quick%len(jlandQuickPhrases)], detail: "Left / Right changes it", action: jlandActQuick},
	}
	// A line the channel did not take is offered again here, word for word:
	// the player does not have to type it a second time.
	if line, ok := jlandChatUnsent(); ok {
		rows = append(rows, jlandSheetRow{
			label:  "Retry: " + partyCleanLabel(line.Text, 22),
			detail: "Post it again",
			action: jlandActRetry,
		})
	}
	if jlandNet.active() {
		rows = append(rows, jlandSheetRow{label: jlandDiscordLabel(), action: jlandActDiscord})
	}
	rows = append(rows, jlandSheetRow{label: "Close", action: jlandActClose})
	return rows
}

// jlandDiscordLabel names the Discord mirror's state in one row.
func jlandDiscordLabel() string {
	if jlandNet.bridgeDiscord {
		return "Discord chat: On"
	}
	return "Discord chat: Off"
}

// jlandSheetSignature changes whenever the session sheet's rows would.
func jlandSheetSignature() string {
	rooms := jlandNearbySnapshot()
	var b strings.Builder
	unsent := ""
	if line, ok := jlandChatUnsent(); ok {
		unsent = line.ChatID
	}
	fmt.Fprintf(&b, "%d|%v|%v|%d|%v|%d|%s|%s|%s|%d|%d|", jlandUI.sheet, jlandNet.hosting, jlandNet.client != nil,
		len(jlandNet.players), jlandNet.bridgeDiscord, len(rooms), unsent, jlandSavedInvite(), jlandFailedInvite,
		jlandUI.view.H, jlandUI.view.W)
	for _, r := range rooms {
		b.WriteString(r.Addr)
		b.WriteString(r.Code)
		b.WriteString(r.Room)
		fmt.Fprintf(&b, "%d", r.Players)
	}
	return b.String()
}

// jlandSheetRefresh rebuilds the rows when the state behind them changed. It
// runs at most twice a second: the nearby list updates live and the rows must
// follow, but rebuilding a list every frame allocates for nothing.
func jlandSheetRefresh(now uint64) {
	if jlandUI.sheet == jlandSheetNone {
		return
	}
	// A resize changes how many rows fit, so it takes effect at once rather
	// than waiting out the twice-a-second rebuild.
	resized := jlandUI.view.W != jlandUI.rowsW || jlandUI.view.H != jlandUI.rowsH
	if !resized && now-jlandUI.rowsAt < 400 && jlandUI.rows != nil {
		return
	}
	jlandUI.rowsAt = now
	jlandUI.rowsW, jlandUI.rowsH = jlandUI.view.W, jlandUI.view.H
	sig := jlandSheetSignature()
	if sig == jlandUI.rowSig && jlandUI.rows != nil {
		return
	}
	jlandUI.rowSig = sig
	if jlandUI.sheet == jlandSheetChat {
		jlandUI.rows = jlandChatRows()
	} else {
		jlandUI.rows = jlandSessionRows()
	}
	if jlandUI.focus >= len(jlandUI.rows) {
		jlandUI.focus = 0
	}
}

// jlandOpenSessionSheet opens the sheet that hosts or joins, and starts
// looking for sessions on the Wi-Fi.
func jlandOpenSessionSheet() {
	jlandUI.sheet = jlandSheetSession
	jlandUI.focus = 0
	jlandUI.rows = nil
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	jlandSheetRefresh(sdl.GetTicks64())
	if !jlandNet.active() {
		jlandStartDiscovery()
	}
	PlayActivateSound()
}

// jlandOpenChatSheet opens the session chat.
func jlandOpenChatSheet() {
	if !jlandNet.active() {
		ShowToast("Join a session to chat in the game", ToastKindInfo)
		return
	}
	jlandUI.sheet = jlandSheetChat
	jlandUI.focus = 0
	jlandUI.rows = nil
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	jlandSheetRefresh(sdl.GetTicks64())
	PlayActivateSound()
}

// jlandCloseSheet closes whichever sheet is up.
func jlandCloseSheet() {
	if jlandUI.sheet == jlandSheetNone {
		return
	}
	jlandUI.sheet = jlandSheetNone
	jlandUI.rows = nil
	jlandUI.count = 0
	// Nothing is on screen to show a scan's finds, so stop asking the Wi-Fi.
	if !jlandNet.active() {
		jlandStopDiscovery()
	}
	PlayBackSound()
}

// jlandSheetMove walks the rows, wrapping at both ends.
func jlandSheetMove(delta int) {
	n := len(jlandUI.rows)
	if n == 0 {
		return
	}
	jlandUI.focus = ((jlandUI.focus+delta)%n + n) % n
	PlayNavSound()
}

// jlandSheetActivate runs the focused row, or the row under a tap.
func jlandSheetActivate(config *Config, i int) {
	if i < 0 || i >= len(jlandUI.rows) {
		return
	}
	row := jlandUI.rows[i]
	switch row.action {
	case jlandActHost:
		if err := jlandNetHost(config); err != nil {
			ShowToast(err.Error(), ToastKindWarning)
			return
		}
		if jlandNet.relay != nil {
			ShowToast("Hosting on the internet — code "+jlandNet.code, ToastKindSuccess)
		} else {
			ShowToast("Hosting on this Wi-Fi — "+jlandNet.invite, ToastKindSuccess)
		}
	case jlandActHostInternet:
		if err := jlandNetHostInternet(config); err != nil {
			ShowToast(jlandInternetErrorWords(err), ToastKindWarning)
			return
		}
		ShowToast("Hosting over the internet — invite "+jlandNet.invite, ToastKindSuccess)
	case jlandActJoin:
		if err := jlandNetJoin(config, row.invite); err != nil {
			jlandNoteJoinFailure(row.invite)
			ShowToast(err.Error(), ToastKindWarning)
			return
		}
		ShowToast("Joined "+jlandNet.roomName, ToastKindSuccess)
	case jlandActJoinCode:
		vkOpenJLandJoin()
		return
	case jlandActStop:
		jlandNetLeave()
		ShowToast("Stopped hosting — your world is still here", ToastKindSuccess)
	case jlandActLeave:
		jlandNetLeave()
		ShowToast("Left the session — your own world is back", ToastKindSuccess)
	case jlandActChat:
		jlandOpenChatSheet()
		return
	case jlandActRelay:
		vkOpenJLandRelay()
		return
	case jlandActDiscord:
		jlandNetToggleDiscord()
	case jlandActRefresh:
		jlandStartDiscovery()
		jlandUI.rowsAt = 0
		PlayNavSound()
		return
	case jlandActSay:
		vkOpenJLandChat()
		return
	case jlandActQuick:
		jlandSayFromSheet(jlandQuickPhrases[jlandUI.quick%len(jlandQuickPhrases)])
		return
	case jlandActRetry:
		if jlandChatRetry() {
			ShowToast("Sending that line again", ToastKindInfo)
		} else {
			ShowToast("There is no line waiting to be sent", ToastKindInfo)
		}
	case jlandActClose:
		jlandCloseSheet()
		return
	}
	jlandUI.rowsAt = 0
	jlandSheetRefresh(sdl.GetTicks64())
}

// jlandSayFromSheet sends a quick phrase and keeps the sheet up, so a pad can
// talk without leaving the world.
func jlandSayFromSheet(text string) {
	if err := jlandNetSay(text); err != nil {
		ShowToast(err.Error(), ToastKindWarning)
		return
	}
	PlayActivateSound()
}

// jlandSheetPad answers a pad press while a sheet is up.
func jlandSheetPad(config *Config, e *sdl.ControllerButtonEvent) jlandOutcome {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		jlandSheetMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		jlandSheetMove(1)
	case sdl.CONTROLLER_BUTTON_A:
		jlandSheetActivate(config, jlandUI.focus)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		jlandCloseSheet()
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		if jlandSheetQuickFocused() {
			jlandStepQuick(-1)
		}
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		if jlandSheetQuickFocused() {
			jlandStepQuick(1)
		}
	}
	return jlandHandled
}

// jlandSheetKey answers a key press while a sheet is up.
func jlandSheetKey(config *Config, e *sdl.KeyboardEvent) jlandOutcome {
	switch e.Keysym.Sym {
	case sdl.K_UP:
		jlandSheetMove(-1)
	case sdl.K_DOWN:
		jlandSheetMove(1)
	case sdl.K_RETURN, sdl.K_SPACE:
		jlandSheetActivate(config, jlandUI.focus)
	case sdl.K_ESCAPE, sdl.K_BACKSPACE, sdl.K_b:
		jlandCloseSheet()
	case sdl.K_LEFT:
		if jlandSheetQuickFocused() {
			jlandStepQuick(-1)
		}
	case sdl.K_RIGHT:
		if jlandSheetQuickFocused() {
			jlandStepQuick(1)
		}
	case sdl.K_t:
		if jlandUI.sheet != jlandSheetChat {
			jlandOpenChatSheet()
		}
	}
	return jlandHandled
}

// jlandSheetQuickFocused reports whether the pad is on the quick-phrase row.
func jlandSheetQuickFocused() bool {
	if jlandUI.sheet != jlandSheetChat || jlandUI.focus >= len(jlandUI.rows) {
		return false
	}
	return jlandUI.rows[jlandUI.focus].action == jlandActQuick
}

func jlandStepQuick(delta int) {
	n := len(jlandQuickPhrases)
	jlandUI.quick = ((jlandUI.quick+delta)%n + n) % n
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	PlayNavSound()
}

// jlandSheetTap takes a click or tap at (mx, my). It reports whether a sheet
// was there to take it.
func jlandSheetTap(config *Config, mx, my int32) bool {
	if jlandUI.sheet == jlandSheetNone {
		return false
	}
	for i := 0; i < jlandUI.count && i < len(jlandUI.rects); i++ {
		if pointInRect(mx, my, jlandUI.rects[i]) {
			jlandUI.focus = i
			jlandSheetActivate(config, i)
			return true
		}
	}
	return true
}

// ── Drawing ──────────────────────────────────────────────────────────────

// jlandSheetInfo is the two lines under a sheet's title: the invite while
// hosting, the host while joining, and who else is in the world.
func jlandSheetInfo() (string, string) {
	switch {
	case jlandNet.hosting:
		title := "Session " + jlandNet.code
		detail := jlandNet.invite
		if detail == "" {
			detail = "On this Wi-Fi"
		}
		return title, detail
	case jlandNet.client != nil:
		detail := jlandNet.hostAddr
		if detail == "" {
			detail = "On this Wi-Fi"
		}
		return "In a session", detail
	}
	return "Multiplayer", "Share the world you are in, or join a friend's"
}

// jlandDrawSheet paints the session or chat sheet over the game.
func jlandDrawSheet(r *sdl.Renderer, config *Config, view sdl.Rect) {
	if r == nil || config == nil || jlandUI.sheet == jlandSheetNone || view.W <= 0 || view.H <= 0 {
		return
	}
	jlandUI.chatAt = sdl.GetTicks64()
	// The rows are built for the panel they will be drawn in, so a resize (or a
	// different row cap) rebuilds them.
	jlandUI.view = view
	jlandSheetRefresh(jlandUI.chatAt)
	if n := jlandSheetRowCap(config, view); len(jlandUI.rows) > n {
		// A view too short for even the fixed rows: cut the end rather than draw
		// past the card, and keep the focus on a row that is drawn.
		jlandUI.rows = jlandUI.rows[:n]
		if jlandUI.focus >= n {
			jlandUI.focus = 0
		}
	}

	font := FontForRole(config, TypeBody)
	hintFont, _ := getCachedFont(config, "small")
	if font == nil || hintFont == nil {
		return
	}
	chat := jlandUI.sheet == jlandSheetChat

	// The chat sheet shows the conversation above its rows; the session sheet
	// has no list.
	feed := jlandNet.feedLines()
	lines := 0
	if chat {
		lines = min(len(feed), 5)
	}
	lineH := int32(hintFont.Height()) + 8

	title, detail := jlandSheetInfo()
	header := UIPanelHeader(title, detail, "gamepad")
	headerH := UIPanelHeaderBand(config, header, 14)
	rowH := jlandSheetRowH
	gap := jlandSheetRowGap
	msgH := int32(0)
	if lines > 0 {
		msgH = int32(lines)*lineH + 14
	}
	hintH := int32(hintFont.Height()) + 18
	cardW := jlandSheetCardWidth(view)
	cardH := headerH + msgH + int32(len(jlandUI.rows))*rowH + int32(max(0, len(jlandUI.rows)-1))*gap + hintH + 8
	if cardH > view.H-16 {
		// A short view (the browser's page area): rows shrink instead of the
		// card running off the picture.
		rowH = max(jlandSheetMinRowH, (view.H-16-headerH-msgH-hintH-gap*int32(len(jlandUI.rows)))/int32(max(1, len(jlandUI.rows))))
		cardH = headerH + msgH + int32(len(jlandUI.rows))*rowH + int32(max(0, len(jlandUI.rows)-1))*gap + hintH + 8
		cardH = min(cardH, view.H-8)
	}
	card := sdl.Rect{X: view.X + (view.W-cardW)/2, Y: view.Y + (view.H-cardH)/2, W: cardW, H: cardH}
	jlandUI.card = card

	drawOverlayScrim(r)
	drawOverlayCard(r, card)
	drawOverlayCardAccent(r, card.X, card.Y, card.W)
	UIPageHeaderDraw(r, config, overlayHeaderOnCard(header, card))

	y := card.Y + headerH
	if msgH > 0 {
		inner := card.W - 2*OverlayPadX
		x := card.X + OverlayPadX
		for i := len(feed) - lines; i < len(feed); i++ {
			line := feed[i]
			name := line.Name
			if name == "" {
				name = "Guest"
			}
			text := name + ": " + line.Text
			ink := ColorTextSecondary()
			if line.Source == "discord" {
				text = "# " + name + ": " + line.Text
				ink = WithAlpha(glassAccent(), 235)
			}
			text = jlandChatLineLabel(text, line)
			renderText(r, config, hintFont, ellipsize(hintFont, text, inner), ink, x, y)
			y += lineH
		}
		y += 14
	}

	jlandUI.count = 0
	for i, row := range jlandUI.rows {
		if i >= len(jlandUI.rects) {
			break
		}
		rect := sdl.Rect{X: card.X + OverlayPadX, Y: y, W: card.W - 2*OverlayPadX, H: rowH}
		// Every row through the row layout — the label at the left, the
		// detail whole at the right — so one card never mixes a left label
		// with a centred one. The detail is the row's reason to exist (the
		// invite's address and code, or a room's name and count), so one
		// ellipsized line is not allowed to cut it and no row height drops
		// it whole.
		drawGlassRow(r, config, rect, row.label, row.detail, font, glassState{Focused: i == jlandUI.focus})
		jlandUI.rects[i] = rect
		jlandUI.count++
		y += rowH + gap
	}

	hint := hintLine(FooterHint{Button: "A", Label: "Select"}, FooterHint{Button: "B", Label: "Close"})
	if chat {
		hint = hintLine(FooterHint{Button: "A", Label: "Select"}, FooterHint{Button: "Left/Right", Label: "Phrase"}, FooterHint{Button: "B", Label: "Close"})
	}
	hw, _ := measureText(hintFont, hint)
	renderText(r, config, hintFont, hint, ColorTextSecondary(), card.X+(card.W-hw)/2, card.Y+card.H-hintH+6)
}

// jlandChatLineLabel is a feed line with what Discord has done with this
// device's copy: "…" while it waits, "not sent" when it was refused. Other
// people's lines carry no state and are left as they are.
func jlandChatLineLabel(text string, line jlandChatLine) string {
	switch line.State {
	case "sending":
		return text + " (sending…)"
	case "not sent":
		return text + " (not sent)"
	}
	return text
}

// jlandDrawChatFeed paints the last few lines of session chat in the corner of
// the world, so what friends say is readable without opening a sheet. It fades
// away when nothing new has been said for a while.
func jlandDrawChatFeed(r *sdl.Renderer, config *Config, view sdl.Rect, hudBottom int32) {
	if r == nil || config == nil || !jlandNet.active() || jlandUI.sheet != jlandSheetNone {
		return
	}
	feed := jlandNet.feedLines()
	if len(feed) == 0 {
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	// The feed is always on screen while a session runs (Juka, 2026-12-05).
	// It used to fade away twenty seconds after the last line, so a friend's
	// message could land on a screen with nothing on it; hiding it is the
	// player's own choice now — hold L2 (jlandToggleChatFeed).
	alpha := uint8(255)
	if jlandUI.chatHidden {
		hint := "Chat hidden · hold L2"
		tw, th := measureText(font, hint)
		chip := sdl.Rect{X: view.X + 10, Y: hudBottom - th - 12, W: tw + 16, H: th + 6}
		fillRoundedRect(r, chip.X, chip.Y, chip.W, chip.H, chip.H/2, WithAlpha(ColorBackground, 110))
		renderText(r, config, font, hint, WithAlpha(ColorTextSecondary(), 170), chip.X+8, chip.Y+3)
		return
	}
	n := min(len(feed), 4)
	lineH := int32(font.Height()) + 6
	width := min(int32(420), view.W/2)
	y := hudBottom - int32(n)*(lineH+4) - 8
	for i := len(feed) - n; i < len(feed); i++ {
		line := feed[i]
		name := line.Name
		if name == "" {
			name = "Guest"
		}
		text := name + ": " + line.Text
		if line.Source == "discord" {
			text = "# " + name + ": " + line.Text
		}
		text = ellipsize(font, jlandChatLineLabel(text, line), width-16)
		tw, th := measureText(font, text)
		chip := sdl.Rect{X: view.X + 10, Y: y, W: tw + 16, H: th + 6}
		fillRoundedRect(r, chip.X, chip.Y, chip.W, chip.H, chip.H/2, WithAlpha(ColorBackground, uint8(150*alpha/255)))
		ink := WithAlpha(ColorTextPrimary(), alpha)
		if line.Source == "discord" {
			ink = WithAlpha(glassAccent(), alpha)
		}
		renderText(r, config, font, text, ink, chip.X+8, chip.Y+3)
		y += lineH + 4
	}
}
