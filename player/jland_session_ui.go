package main

// jland_session_ui.go — the session sheet, the chat sheet and their keyboard.
//
// Both sheets are drawn into the game's own rectangle, so they work on the
// JukaLand screen and in the browser's offline page. The session sheet hosts,
// lists the sessions heard on the Wi-Fi, joins one with a press or with a code,
// and says who is in the world. The chat sheet is the session's chat: a quick
// phrase for a pad, a real message through the on-screen keyboard, the
// destination switch (General chat or JukaLand only), and the Discord switch
// that reads the community channel and posts there when General chat is chosen.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	jlandSheetNone = iota
	jlandSheetSession
	jlandSheetChat
	jlandSheetWorlds
	jlandSheetBlocks
	jlandSheetTools
	jlandSheetAI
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
	jlandActChatDest                      // switch where chat is sent
	jlandActRelay                         // set the internet relay
	jlandActRefresh                       // scan again
	jlandActSay                           // type a message
	jlandActQuick                         // send the quick phrase on screen
	jlandActRetry                         // post the last unsent line again
	jlandActClose                         // close the sheet
	jlandActHostInternet                  // host through a relay this device runs
	jlandActWorld                         // switch to an archived world
	jlandActPick                          // copy the aimed block into the hotbar
	jlandActTime                          // switch between day and night
	jlandActSpawn                         // return to the spawn point
	jlandActNone                          // an info row: nothing to press
	jlandActAIOpen                        // open the AI Builder sheet
	jlandActAIPrompt                      // type what the AI should build
	jlandActAIBuild                       // ask the AI to build the prompt
	jlandActAIQuick                       // ask the AI to build a quick idea
	jlandActReconnect                     // join the current session again
	jlandActBrush                         // cycle the building brush
)

type jlandSheetRow struct {
	label  string
	detail string
	action jlandSheetAction
	invite string
	world  int // archive index for jlandActWorld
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
	jlandSheetMinRowH = int32(28)
	jlandSheetRowGap  = int32(10)
	// jlandSheetMaxRows caps the row sheets; the Blocks grid has its own
	// larger hit-rect capacity so every block cell can be tapped.
	jlandSheetMaxRows  = 24
	jlandSheetMaxCells = 48
)

var jlandUI struct {
	sheet int
	focus int
	rows  []jlandSheetRow
	rects [jlandSheetMaxCells]sdl.Rect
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
	// chatScroll is how many wrapped chat lines are scrolled up from the
	// newest line in the full chat box; chatTotal and chatVisible are what the
	// last draw laid out, so the scroll can be clamped to the history.
	chatScroll  int
	chatTotal   int
	chatVisible int

	// resumePause is true while the sheet was opened from the pause menu
	// (Start → Multiplayer), so closing it returns to the pause sheet rather
	// than dropping straight back into the world.
	resumePause bool

	rowsAt    uint64
	rowSig    string
	rowsW     int32 // the view the rows were built for
	rowsH     int32
	chatAt    uint64
	shownAt   int64
	lastFeedN int
	// The top-left chat's last reading (jland_overlay.go).
	overlayAt    uint64
	overlaySig   string
	overlayLines []jlandChatLine
	// The top-left chat's last laid-out panel: wrapping and measuring the
	// lines every frame was the feed's whole per-frame cost. Rebuilt when the
	// lines were re-read, the view moved or the font changed.
	layoutAt    uint64
	layoutSig   string
	layoutView  sdl.Rect
	layoutFont  *ttf.Font
	layoutPanel sdl.Rect
	layoutRows  []jlandChatOverlayRow
}

// jlandSheetOpen reports whether a sheet owns the screen's input.
func jlandSheetOpen() bool { return jlandUI.sheet != jlandSheetNone }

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

// jlandChatSubmit sends what was typed in the keyboard's chat field.
func jlandChatSubmit(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if err := jlandChatSend(text); err != nil {
		ShowToast(err.Error(), ToastKindWarning)
		return
	}
	PlayActivateSound()
	if jlandUI.sheet == jlandSheetNone {
		jlandUI.sheet = jlandSheetChat
		jlandUI.chatScroll = 0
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

// jlandWorldsRows builds the Worlds sheet's rows: one per archived world,
// newest first, then Close. The world on screen is named in the header (see
// jlandSheetInfo); the archive never holds it twice.
func jlandWorldsRows() []jlandSheetRow {
	entries := jlandArchiveEntries()
	rows := make([]jlandSheetRow, 0, len(entries)+1)
	for i, w := range entries {
		if w == nil {
			continue
		}
		rows = append(rows, jlandSheetRow{
			label:  fmt.Sprintf("Saved world %d", i+1),
			detail: jlandWorldDetail(w),
			action: jlandActWorld,
			world:  i,
		})
	}
	rows = append(rows, jlandSheetRow{label: "Close", action: jlandActClose})
	return rows
}

// jlandSessionRows builds the session sheet's rows from the live state.
// jlandSheetRowCap is how many rows the panel can show at the smallest row
// height it uses. A short canvas (the compact 4:3 profile, or the largest
// accessibility text) cannot hold a long nearby list plus the action rows; the
// list yields so every row that is drawn has room inside the card.
func jlandSheetRowCap(config *Config, view sdl.Rect) int {
	maxRows := jlandSheetMaxRows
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
	rows := make([]jlandSheetRow, 0, jlandSheetMaxRows)
	switch {
	case jlandNet.hosting:
		rows = append(rows,
			jlandSheetRow{label: "Chat", detail: "Talk to everyone in the world", action: jlandActChat},
			jlandSheetRow{label: "Stop hosting", detail: "The world stays on this card", action: jlandActStop},
			jlandSheetRow{label: jlandDiscordLabel(), action: jlandActDiscord},
		)
		if err := strings.TrimSpace(jlandNet.err); err != "" {
			rows = append(rows, jlandSheetRow{label: "Connection", detail: err, action: jlandActNone})
		}
		rows = append(rows, jlandSheetRow{label: "Close", action: jlandActClose})
		return rows
	case jlandNet.client != nil:
		rows = append(rows,
			jlandSheetRow{label: "Chat", detail: "Talk to everyone in the world", action: jlandActChat},
			jlandSheetRow{label: "Leave the session", detail: "Your own world comes back", action: jlandActLeave},
		)
		if err := strings.TrimSpace(jlandNet.err); err != "" {
			rows = append(rows,
				jlandSheetRow{label: "Connection", detail: err, action: jlandActNone},
				jlandSheetRow{label: "Reconnect", detail: "Join this session again", action: jlandActReconnect},
			)
		}
		rows = append(rows,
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
	if !jlandNet.active() && !jlandCloudSharedActive() {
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

// jlandQuickChat opens the full chat box on screen (tap L2, or T): the
// conversation, the Discord channel's log and the way to say something. It
// works alone as well as in a session, so the community chat is readable from
// JukaLand without hosting or joining a world first.
func jlandQuickChat() {
	if jlandRT.paused || jlandSheetOpen() {
		return
	}
	jlandUI.chatHidden = false
	jlandOpenChatSheet()
}

// jlandChatRows builds the chat sheet's rows. The destination row sits right
// under Say something so switching between the normal chat and JukaLand only
// is one step from the keyboard, and Y switches it from anywhere in the box.
func jlandChatRows() []jlandSheetRow {
	rows := []jlandSheetRow{
		{label: "Say something…", detail: "Opens the keyboard", action: jlandActSay},
		{label: jlandChatDestLabel(), detail: jlandChatDestDetail(), action: jlandActChatDest},
		{label: jlandQuickPhrases[jlandUI.quick%len(jlandQuickPhrases)], detail: "Left / Right changes it", action: jlandActQuick},
	}
	// A line the channel did not take is offered again here, word for word:
	// the player does not have to type it a second time. Retry posts to the
	// general channel, so it only appears while that is the destination.
	if jlandChatDestDiscord {
		if line, ok := jlandChatUnsent(); ok {
			rows = append(rows, jlandSheetRow{
				label:  "Retry: " + partyCleanLabel(line.Text, 22),
				detail: "Post it again",
				action: jlandActRetry,
			})
		}
	}
	if jlandNet.active() {
		rows = append(rows, jlandSheetRow{label: jlandDiscordLabel(), action: jlandActDiscord})
	}
	rows = append(rows, jlandSheetRow{label: "Close", action: jlandActClose})
	return rows
}

// jlandChatDestLabel names where the next message is sent.
func jlandChatDestLabel() string {
	if jlandChatDestDiscord {
		return "Send to: General chat"
	}
	return "Send to: JukaLand only"
}

// jlandChatDestDetail says what the chosen destination means right now, so the
// row is honest about a session that is not running or a Discord switch that is
// off.
func jlandChatDestDetail() string {
	if !jlandChatDestDiscord {
		if jlandNet.active() || jlandCloudSharedActive() {
			return "Stays in JukaLand"
		}
		return "Needs a session"
	}
	if jlandNet.active() {
		if jlandNet.bridgeDiscord {
			return "Session and Discord"
		}
		return "Session only (Discord off)"
	}
	if jlandCloudSharedActive() {
		return "Shared world and Discord"
	}
	return "Discord community"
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
	fmt.Fprintf(&b, "%d|%v|%v|%d|%s|%v|%d|%s|%s|%s|%d|%d|", jlandUI.sheet, jlandNet.hosting, jlandNet.client != nil,
		len(jlandNet.players), jlandNet.err, jlandNet.bridgeDiscord, jlandChatDestDiscord, len(rooms), unsent, jlandSavedInvite(), jlandFailedInvite,
		jlandUI.view.H, jlandUI.view.W)
	seed, mined, placed := int64(0), 0, 0
	if g := jlandRT.game; g != nil {
		seed, mined, placed = g.Seed, g.Stats.Mined, g.Stats.Placed
	}
	fmt.Fprintf(&b, "archive|%d|%d|%d|%d|", len(jlandArchiveEntries()), seed, mined, placed)
	for _, r := range rooms {
		b.WriteString(r.Addr)
		b.WriteString(r.Code)
		b.WriteString(r.Room)
		fmt.Fprintf(&b, "%d", r.Players)
	}
	if jlandUI.sheet == jlandSheetTools {
		when, aimed, slot, hint, brush := "day", "", 0, "", jlandBrushSingle
		if g := jlandRT.game; g != nil {
			brush = jlandBrushClamp(g.Brush)
		}
		if g := jlandRT.game; g != nil && g.World != nil {
			if jlandNightAt(g.Clock) {
				when = "night"
			}
			tx, ty := g.target()
			if t := g.World.at(tx, ty); jlandValidBlock(t) && g.inReach(tx, ty) {
				aimed = jlandDef(t).Name
			}
			slot = g.Slot
			hint = jlandNearestChestHint(g)
		}
		fmt.Fprintf(&b, "tools|%s|%s|%d|%s|%d|", when, aimed, slot, hint, brush)
	}
	if jlandUI.sheet == jlandSheetAI {
		fmt.Fprintf(&b, "ai|%s|%v|%s|%s|", jlandAI.prompt, jlandAI.busy, jlandAI.reply, jlandAI.source)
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
	switch jlandUI.sheet {
	case jlandSheetChat:
		jlandUI.rows = jlandChatRows()
	case jlandSheetWorlds:
		jlandUI.rows = jlandWorldsRows()
	case jlandSheetBlocks:
		jlandUI.rows = nil
		jlandUI.count = 0
		return
	case jlandSheetTools:
		jlandUI.rows = jlandToolsRows()
	case jlandSheetAI:
		jlandUI.rows = jlandAISheetRows()
	default:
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
	jlandUI.resumePause = false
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

// jlandOpenChatSheet opens the full chat box. It shows the Discord channel
// even with no session, so opening it asks for the chat history and wakes the
// community connection instead of waiting for Chat to be opened first.
func jlandOpenChatSheet() {
	jlandUI.sheet = jlandSheetChat
	jlandUI.focus = 0
	jlandUI.chatScroll = 0
	jlandUI.chatTotal, jlandUI.chatVisible = 0, 0
	jlandUI.rows = nil
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	chatEnsureLoaded()
	chatDiscordWanted.Store(true)
	chatEnsureSync()
	chatWakeSync()
	jlandSheetRefresh(sdl.GetTicks64())
	PlayActivateSound()
}

// jlandOpenWorldsSheet opens the Worlds sheet: the archived worlds to switch
// to, with this world's seed and tally in the header.
func jlandOpenWorldsSheet() {
	jlandUI.sheet = jlandSheetWorlds
	jlandUI.resumePause = false
	jlandUI.focus = 0
	jlandUI.rows = nil
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	jlandSheetRefresh(sdl.GetTicks64())
	PlayActivateSound()
}

// jlandBlockSheetCols is how many columns the Blocks sheet draws.
func jlandBlockSheetCols() int { return 4 }

// jlandOpenToolsSheet opens the Tools sheet (Start → Tools…): creative tools
// that act on the world at once.
func jlandOpenToolsSheet() {
	if virtualKeyboardActive || jlandSheetOpen() {
		return
	}
	jlandUI.sheet = jlandSheetTools
	jlandUI.resumePause = false
	jlandUI.focus = 0
	jlandUI.rows = nil
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	jlandSheetRefresh(sdl.GetTicks64())
	PlayActivateSound()
}

// jlandNearestChestHint points from the player to the nearest unopened chest:
// how many tiles east or west and below or above it is. When no chest is
// left, it says so. It scans the grid only while the Tools sheet is open.
func jlandNearestChestHint(g *jlandGame) string {
	if g == nil || g.World == nil {
		return "No chest left — try a new world"
	}
	w := g.World
	px, py := int(g.P.X), int(g.P.Y)
	best, bx, by := -1, 0, 0
	for y := 0; y < w.H; y++ {
		row := y * w.W
		for x := 0; x < w.W; x++ {
			if w.Tiles[row+x] != jlandChest {
				continue
			}
			dx, dy := x-px, y-py
			if d := dx*dx + dy*dy; best < 0 || d < best {
				best, bx, by = d, x, y
			}
		}
	}
	if best < 0 {
		return "No chest left — try a new world"
	}
	dx, dy := bx-px, by-py
	axis := func(d int, pos, neg string) string {
		if d < 0 {
			return fmt.Sprintf("%d %s", -d, neg)
		}
		return fmt.Sprintf("%d %s", d, pos)
	}
	switch {
	case dx == 0 && dy == 0:
		return "Right here"
	case dx == 0:
		return axis(dy, "tiles below", "tiles above")
	case dy == 0:
		return axis(dx, "tiles east", "tiles west")
	}
	return axis(dx, "tiles east", "tiles west") + ", " + axis(dy, "below", "above")
}

// jlandToolsRows builds the Tools sheet's rows: copy the aimed block into the
// hotbar, show where the nearest treasure is, switch between day and night,
// and return to the spawn point.
func jlandToolsRows() []jlandSheetRow {
	pick := "Aim at a block to copy it"
	when := "Bring on the night"
	treasure := "No chest left — try a new world"
	brush := jlandBrushDetail(jlandBrushSingle)
	if g := jlandRT.game; g != nil {
		brush = jlandBrushDetail(g.Brush)
	}
	if g := jlandRT.game; g != nil && g.World != nil {
		tx, ty := g.target()
		if t := g.World.at(tx, ty); jlandValidBlock(t) && g.inReach(tx, ty) {
			pick = jlandDef(t).Name + " into slot " + strconv.Itoa(g.Slot+1)
		}
		if jlandNightAt(g.Clock) {
			when = "Bring on the morning"
		}
		treasure = jlandNearestChestHint(g)
	}
	return []jlandSheetRow{
		{label: "Pick aimed block", detail: pick, action: jlandActPick},
		{label: "Nearest treasure", detail: treasure, action: jlandActNone},
		{label: "Build brush", detail: brush, action: jlandActBrush},
		{label: "Adventure goal", detail: jlandAdventureGoal, action: jlandActNone},
		{label: "AI Builder…", detail: "Describe a build for Juka AI to add", action: jlandActAIOpen},
		{label: "Switch day and night", detail: when, action: jlandActTime},
		{label: "Return to spawn", detail: "Back to where you started", action: jlandActSpawn},
		{label: "Close", action: jlandActClose},
	}
}

// jlandResumeFromTools closes the Tools sheet and drops straight back into the
// world, instead of returning to the pause sheet.
func jlandResumeFromTools() {
	jlandUI.sheet = jlandSheetNone
	jlandUI.rows = nil
	jlandUI.count = 0
	jlandUI.resumePause = false
}

// jlandOpenBlockSheet opens the Blocks sheet (R3 on a pad, Q on a keyboard,
// or Start → Blocks…): every placeable block, to put into the selected
// hotbar slot.
func jlandOpenBlockSheet() {
	if virtualKeyboardActive {
		return
	}
	if jlandSheetOpen() {
		return
	}
	g := jlandSession()
	if g == nil {
		return
	}
	jlandUI.sheet = jlandSheetBlocks
	jlandUI.resumePause = false
	jlandUI.focus = 0
	for i, t := range jlandPaletteTiles {
		if t == g.selected() {
			jlandUI.focus = i
			break
		}
	}
	jlandUI.rows = nil
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	jlandUI.count = 0
	PlayActivateSound()
}

// jlandPickBlockFromPalette puts a block into the current hotbar slot.
func jlandPickBlockFromPalette(t jlandTile) {
	g := jlandSession()
	if g == nil || !g.setHotbarBlock(g.Slot, t) {
		return
	}
	jlandRT.slotShownAt = sdl.GetTicks64()
	PlayActivateSound()
	ShowToast(fmt.Sprintf("Slot %d: %s", g.Slot+1, jlandDef(t).Name), ToastKindSuccess)
}

// jlandBlockSheetMove moves the Blocks sheet's focus, clamped to the grid.
func jlandBlockSheetMove(delta int) {
	n := len(jlandPaletteTiles)
	if n == 0 {
		return
	}
	next := jlandUI.focus + delta
	if next < 0 {
		next = 0
	}
	if next >= n {
		next = n - 1
	}
	if next == jlandUI.focus {
		return
	}
	jlandUI.focus = next
	PlayNavSound()
}

// jlandPickPaletteFocus puts the focused Blocks sheet cell into the hotbar and
// closes the sheet.
func jlandPickPaletteFocus() {
	if jlandUI.focus < 0 || jlandUI.focus >= len(jlandPaletteTiles) {
		return
	}
	tile := jlandPaletteTiles[jlandUI.focus]
	jlandUI.resumePause = false
	jlandPickBlockFromPalette(tile)
	jlandUI.sheet = jlandSheetNone
	jlandUI.rows = nil
	jlandUI.count = 0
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
	// Opened from the pause menu: closing the sheet returns to the pause sheet.
	if jlandUI.resumePause {
		jlandUI.resumePause = false
		jlandRT.paused = true
		jlandRT.pauseFocus = 0
		jlandRT.newArmedAt = 0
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
	case jlandActReconnect:
		if err := jlandNetReconnect(config); err != nil {
			ShowToast(err.Error(), ToastKindWarning)
			return
		}
		ShowToast("Rejoined the session", ToastKindSuccess)
		return
	case jlandActChat:
		jlandOpenChatSheet()
		return
	case jlandActRelay:
		vkOpenJLandRelay()
		return
	case jlandActDiscord:
		jlandNetToggleDiscord()
	case jlandActChatDest:
		jlandChatToggleDest()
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
	case jlandActPick:
		if jlandPickAimedBlock() {
			jlandResumeFromTools()
		}
		return
	case jlandActTime:
		jlandSwitchDayNight()
		jlandResumeFromTools()
		return
	case jlandActSpawn:
		jlandReturnToSpawn()
		jlandResumeFromTools()
		return
	case jlandActNone:
		PlayNavSound()
		return
	case jlandActBrush:
		jlandCycleBrush()
	case jlandActAIOpen:
		jlandOpenAISheet()
		return
	case jlandActAIPrompt:
		vkOpenJLandAI()
		return
	case jlandActAIBuild:
		jlandAISubmitPrompt()
		return
	case jlandActAIQuick:
		if jlandAI.busy {
			ShowToast("Juka AI is still building", ToastKindInfo)
			return
		}
		if jlandNet.client != nil {
			ShowToast("Leave the session to use AI Builder", ToastKindInfo)
			return
		}
		jlandAIStart(row.invite)
		return
	case jlandActWorld:
		jlandUI.resumePause = false
		if jlandSwitchWorld(row.world, config) {
			jlandUI.sheet = jlandSheetNone
			jlandUI.rows = nil
			jlandUI.count = 0
		}
		return
	}
	jlandUI.rowsAt = 0
	jlandSheetRefresh(sdl.GetTicks64())
}

// jlandSayFromSheet sends a quick phrase and keeps the sheet up, so a pad can
// talk without leaving the world.
func jlandSayFromSheet(text string) {
	if err := jlandChatSend(text); err != nil {
		ShowToast(err.Error(), ToastKindWarning)
		return
	}
	PlayActivateSound()
}

// jlandSheetPad answers a pad press while a sheet is up.
func jlandSheetPad(config *Config, e *sdl.ControllerButtonEvent) jlandOutcome {
	if jlandUI.sheet == jlandSheetBlocks {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			jlandBlockSheetMove(-jlandBlockSheetCols())
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			jlandBlockSheetMove(jlandBlockSheetCols())
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			jlandBlockSheetMove(-1)
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			jlandBlockSheetMove(1)
		case sdl.CONTROLLER_BUTTON_A:
			jlandPickPaletteFocus()
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
			jlandCloseSheet()
		}
		return jlandHandled
	}
	if jlandUI.sheet == jlandSheetChat {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
			jlandChatScrollBy(jlandChatPage())
			return jlandHandled
		case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
			jlandChatScrollBy(-jlandChatPage())
			return jlandHandled
		case sdl.CONTROLLER_BUTTON_Y:
			jlandChatToggleDest()
			return jlandHandled
		}
	}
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
	if jlandUI.sheet == jlandSheetBlocks {
		switch e.Keysym.Sym {
		case sdl.K_UP:
			jlandBlockSheetMove(-jlandBlockSheetCols())
		case sdl.K_DOWN:
			jlandBlockSheetMove(jlandBlockSheetCols())
		case sdl.K_LEFT:
			jlandBlockSheetMove(-1)
		case sdl.K_RIGHT:
			jlandBlockSheetMove(1)
		case sdl.K_RETURN, sdl.K_SPACE:
			jlandPickPaletteFocus()
		case sdl.K_ESCAPE, sdl.K_BACKSPACE, sdl.K_b, sdl.K_q:
			jlandCloseSheet()
		}
		return jlandHandled
	}
	if jlandUI.sheet == jlandSheetChat {
		switch e.Keysym.Sym {
		case sdl.K_PAGEUP:
			jlandChatScrollBy(jlandChatPage())
			return jlandHandled
		case sdl.K_PAGEDOWN:
			jlandChatScrollBy(-jlandChatPage())
			return jlandHandled
		case sdl.K_y:
			jlandChatToggleDest()
			return jlandHandled
		}
	}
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
	handled := jlandUI.sheet != jlandSheetNone
	jlandGuardMain("JukaLand sheet tap", func() { handled = jlandSheetTapMain(config, mx, my) })
	return handled
}

func jlandSheetTapMain(config *Config, mx, my int32) bool {
	if jlandUI.sheet == jlandSheetNone {
		return false
	}
	if jlandUI.sheet == jlandSheetBlocks {
		for i := 0; i < jlandUI.count && i < len(jlandUI.rects); i++ {
			if pointInRect(mx, my, jlandUI.rects[i]) {
				jlandUI.focus = i
				jlandPickPaletteFocus()
				return true
			}
		}
		return true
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
	switch jlandUI.sheet {
	case jlandSheetWorlds:
		detail := jlandWorldSummary(jlandRT.game)
		if detail == "" {
			detail = "A new world keeps the old one here"
		}
		return "Worlds", detail
	case jlandSheetBlocks:
		return "Blocks", "Pick a block for the selected hotbar slot"
	case jlandSheetTools:
		return "Tools", "Creative tools for this world"
	case jlandSheetAI:
		return "Juka AI Builder", "Describe a build and Juka AI adds it near you"
	}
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

// jlandDrawSheet paints the session sheet or the full chat box over the game.
func jlandDrawSheet(r *sdl.Renderer, config *Config, view sdl.Rect) {
	if r == nil || config == nil || jlandUI.sheet == jlandSheetNone || view.W <= 0 || view.H <= 0 {
		return
	}
	if jlandUI.sheet == jlandSheetChat {
		jlandDrawChatBox(r, config, view)
		return
	}
	if jlandUI.sheet == jlandSheetBlocks {
		jlandDrawBlockSheet(r, config, view)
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
	// has no list. The chat sheet reads the full log, so the shared world's
	// chat shows there too even without a session.
	feed := jlandNet.feedLines()
	if chat {
		feed = jlandChatLogLines()
	}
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

// jlandDrawBlockSheet paints the Blocks sheet: every placeable block in a
// grid, each cell with its icon and name. The focused cell carries the same
// ring as a focused hotbar slot, and every cell keeps its hit rectangle so a
// tap picks it.
func jlandDrawBlockSheet(r *sdl.Renderer, config *Config, view sdl.Rect) {
	font := FontForRole(config, TypeBody)
	labelFont := FontForRole(config, TypeLabel)
	hintFont, _ := getCachedFont(config, "small")
	if font == nil || hintFont == nil {
		return
	}
	if labelFont == nil {
		labelFont = font
	}
	jlandUI.view = view
	g := jlandRT.game
	selected := jlandAir
	detail := "Pick a block for the selected hotbar slot"
	if g != nil {
		selected = g.selected()
		detail = fmt.Sprintf("Slot %d · %s", g.Slot+1, jlandDef(selected).Name)
	}
	header := UIPanelHeader("Blocks", detail, "gamepad")
	headerH := UIPanelHeaderBand(config, header, 14)
	hintH := int32(hintFont.Height()) + 18
	cardW := min(int32(640), view.W-32)
	n := len(jlandPaletteTiles)
	cols := jlandBlockSheetCols()
	rows := (n + cols - 1) / cols
	pad := OverlayPadX
	innerW := cardW - 2*pad
	gapX, gapY := int32(8), int32(8)
	cellW := (innerW - gapX*int32(cols-1)) / int32(cols)
	avail := view.H - 16 - headerH - hintH - 8
	cellH := int32(54)
	if rows > 0 {
		if fit := (avail - gapY*int32(rows-1)) / int32(rows); fit < cellH {
			cellH = fit
		}
		if cellH < 30 {
			gapY = 6
			cellH = (avail - gapY*int32(rows-1)) / int32(rows)
		}
		if cellH < 24 {
			cellH = 24
		}
	}
	gridH := int32(rows)*cellH + int32(max(0, rows-1))*gapY
	cardH := headerH + gridH + hintH + 8
	if cardH > view.H-8 {
		cardH = view.H - 8
	}
	card := sdl.Rect{X: view.X + (view.W-cardW)/2, Y: view.Y + (view.H-cardH)/2, W: cardW, H: cardH}
	jlandUI.card = card

	drawOverlayScrim(r)
	drawOverlayCard(r, card)
	drawOverlayCardAccent(r, card.X, card.Y, card.W)
	UIPageHeaderDraw(r, config, overlayHeaderOnCard(header, card))

	atlas := jlandAtlasFor(r)
	jlandUI.count = 0
	x0 := card.X + pad
	y0 := card.Y + headerH
	for i, t := range jlandPaletteTiles {
		col, row := i%cols, i/cols
		rect := sdl.Rect{X: x0 + int32(col)*(cellW+gapX), Y: y0 + int32(row)*(cellH+gapY), W: cellW, H: cellH}
		if i == jlandUI.focus {
			fillRoundedRect(r, rect.X, rect.Y, rect.W, rect.H, 12, glassA(34))
			strokeRoundedRectAt(r, rect, homeFocusGlide.apply(rect), 12, glassFocusRingWidth, glassAccent())
		} else {
			fillRoundedRect(r, rect.X, rect.Y, rect.W, rect.H, 12, glassA(14))
			if t == selected {
				strokeRoundedRect(r, rect.X, rect.Y, rect.W, rect.H, 12, 1, glassEdge())
			}
		}
		icon := min(cellH-12, int32(32))
		if icon < 12 {
			icon = 12
		}
		iy := rect.Y + (rect.H-icon)/2
		ix := rect.X + 10
		if atlas != nil {
			jlandCopyCell(r, atlas, int(t), ix, iy, icon)
		} else {
			jlandFill(r, ix, iy, icon, icon, jlandTileColor(t))
		}
		name := jlandDef(t).Name
		tw, th := measureText(labelFont, name)
		tx := ix + icon + 8
		if room := rect.X + rect.W - 8 - tx; int32(tw) > room {
			name = ellipsize(labelFont, name, max(int32(12), room))
			tw, th = measureText(labelFont, name)
		}
		renderText(r, config, labelFont, name, ColorTextPrimary(), tx, rect.Y+(rect.H-int32(th))/2)
		if i < len(jlandUI.rects) {
			jlandUI.rects[i] = rect
			jlandUI.count++
		}
	}

	hint := hintLine(FooterHint{Button: "A", Label: "Select"}, FooterHint{Button: "B", Label: "Close"})
	hw, _ := measureText(hintFont, hint)
	renderText(r, config, hintFont, hint, ColorTextSecondary(), card.X+(card.W-int32(hw))/2, card.Y+card.H-hintH+6)
}

// jlandChatBoxFill is the opaque surface of the chat box and the corner feed
// chips: the world underneath never shows through the chat text.
func jlandChatBoxFill() sdl.Color { return overlayCardFill() }

// jlandChatSheetInfo names the chat box's header, including where a message
// said now will go.
func jlandChatSheetInfo() (string, string) {
	if jlandNet.active() {
		detail := "Session chat"
		if jlandNet.bridgeDiscord && jlandChatDestDiscord {
			detail = "Session and Discord chat"
		} else if !jlandChatDestDiscord {
			detail = "Session chat · JukaLand only"
		}
		if jlandNet.roomName != "" {
			detail = jlandNet.roomName + " · " + detail
		}
		return "Chat", detail
	}
	if jlandCloudSharedActive() {
		if jlandChatDestDiscord {
			return "Chat", "Shared world and Discord"
		}
		return "Chat", "Shared world · JukaLand only"
	}
	if !jlandChatDestDiscord {
		return "Chat", "JukaLand only · no session"
	}
	return "Chat", "Discord community"
}

// jlandChatPage is how many lines L1/R1 and Page Up/Down scroll the chat box.
func jlandChatPage() int {
	if jlandUI.chatVisible > 1 {
		return jlandUI.chatVisible - 1
	}
	return 4
}

// jlandChatScrollBy moves the chat box's log, clamped to the history.
func jlandChatScrollBy(delta int) {
	if jlandUI.sheet != jlandSheetChat {
		return
	}
	before := jlandUI.chatScroll
	jlandUI.chatScroll += delta
	if jlandUI.chatScroll < 0 {
		jlandUI.chatScroll = 0
	}
	if maxScroll := jlandUI.chatTotal - jlandUI.chatVisible; jlandUI.chatScroll > maxScroll {
		jlandUI.chatScroll = max(0, maxScroll)
	}
	// No click when the log is already at its end or fits the box.
	if jlandUI.chatScroll != before {
		PlayNavSound()
	}
}

// jlandDrawChatBox paints the full chat box: an opaque card over the dimmed
// world, a large scrollable log of the session and Discord conversation, and
// the input rows under it. It is drawn for both the JukaLand screen and the
// Browser's offline JukaLand page.
func jlandDrawChatBox(r *sdl.Renderer, config *Config, view sdl.Rect) {
	jlandUI.chatAt = sdl.GetTicks64()
	jlandUI.view = view
	jlandSheetRefresh(jlandUI.chatAt)

	font := FontForRole(config, TypeBody)
	hintFont, _ := getCachedFont(config, "small")
	if font == nil || hintFont == nil {
		return
	}

	cardW := min(view.W-32, int32(1120))
	cardH := view.H - 16
	if cardW <= 0 || cardH <= 0 {
		return
	}
	card := sdl.Rect{X: view.X + (view.W-cardW)/2, Y: view.Y + 8, W: cardW, H: cardH}
	jlandUI.card = card

	title, detail := jlandChatSheetInfo()
	header := UIPanelHeader(title, detail, "gamepad")
	headerH := UIPanelHeaderBand(config, header, 12)
	hintH := int32(hintFont.Height()) + 18
	rows := jlandUI.rows
	if capRows := jlandSheetRowCap(config, view); len(rows) > capRows {
		rows = rows[:capRows]
		if jlandUI.focus >= len(rows) {
			jlandUI.focus = 0
		}
	}

	// The rows sit under the log. On a short view they shrink to keep at
	// least three lines of the conversation visible.
	rowH := jlandSheetRowH
	gap := jlandSheetRowGap
	n := len(rows)
	avail := card.H - headerH - hintH - 8
	rowArea := int32(0)
	if n > 0 {
		rowArea = int32(n)*rowH + int32(n-1)*gap
		minLog := int32(hintFont.Height())*3 + 18
		if avail-rowArea < minLog {
			spare := avail - minLog - int32(n-1)*gap
			if spare < int32(n)*jlandSheetMinRowH {
				spare = int32(n) * jlandSheetMinRowH
			}
			rowH = max(jlandSheetMinRowH, spare/int32(n))
			rowArea = int32(n)*rowH + int32(n-1)*gap
			if rowArea > avail {
				rowArea = avail
			}
		}
	}
	logH := avail - rowArea
	if logH < int32(hintFont.Height())+8 {
		logH = int32(hintFont.Height()) + 8
	}

	drawOverlayScrim(r)
	drawGlassSheet(r, card, jlandChatBoxFill())
	drawOverlayCardAccent(r, card.X, card.Y, card.W)
	UIPageHeaderDraw(r, config, overlayHeaderOnCard(header, card))

	logRect := sdl.Rect{X: card.X + OverlayPadX, Y: card.Y + headerH, W: card.W - 2*OverlayPadX, H: logH}
	if logRect.H > 0 {
		fillRoundedRect(r, logRect.X, logRect.Y, logRect.W, logRect.H, 12, glassSheetDeepFill())
		strokeRoundedRect(r, logRect.X, logRect.Y, logRect.W, logRect.H, 12, 1, glassSheetEdge())
	}

	innerW := logRect.W - 24
	lineH := int32(hintFont.Height()) + 6
	texts := make([]string, 0, 32)
	inks := make([]sdl.Color, 0, 32)
	for _, line := range jlandChatLogLines() {
		name := line.Name
		if name == "" {
			name = "Guest"
		}
		text := name + ": " + line.Text
		ink := ColorTextPrimary()
		if line.Source == "discord" {
			text = "# " + name + ": " + line.Text
			ink = glassAccent()
		}
		text = jlandChatLineLabel(text, line)
		for _, wrapped := range wrapTextLinesRaw(hintFont, text, innerW, 4) {
			texts = append(texts, wrapped)
			inks = append(inks, ink)
		}
	}

	visible := int((logRect.H - 12) / lineH)
	if visible < 1 {
		visible = 1
	}
	jlandUI.chatTotal, jlandUI.chatVisible = len(texts), visible
	maxScroll := max(0, len(texts)-visible)
	if jlandUI.chatScroll > maxScroll {
		jlandUI.chatScroll = maxScroll
	}
	if jlandUI.chatScroll < 0 {
		jlandUI.chatScroll = 0
	}
	if len(texts) == 0 {
		msg := "No chat messages yet"
		mw, mh := measureText(hintFont, msg)
		renderText(r, config, hintFont, msg, ColorTextSecondary(), logRect.X+(logRect.W-mw)/2, logRect.Y+(logRect.H-mh)/2)
	} else {
		end := len(texts) - jlandUI.chatScroll
		start := end - visible
		if start < 0 {
			start = 0
		}
		y := logRect.Y + 6
		for i := start; i < end; i++ {
			renderText(r, config, hintFont, texts[i], inks[i], logRect.X+12, y)
			y += lineH
		}
	}

	y := logRect.Y + logRect.H + 6
	jlandUI.count = 0
	for i, row := range rows {
		if i >= len(jlandUI.rects) {
			break
		}
		rect := sdl.Rect{X: card.X + OverlayPadX, Y: y, W: card.W - 2*OverlayPadX, H: rowH}
		if rect.Y+rect.H > card.Y+card.H-hintH {
			break
		}
		drawGlassRow(r, config, rect, row.label, row.detail, font, glassState{Focused: i == jlandUI.focus})
		jlandUI.rects[i] = rect
		jlandUI.count++
		y += rowH + gap
	}

	hint := hintLine(FooterHint{Button: "A", Label: "Select"}, FooterHint{Button: "Y", Label: "Send to"}, FooterHint{Button: "L1/R1", Label: "Scroll"}, FooterHint{Button: "B", Label: "Close"})
	hw, _ := measureText(hintFont, hint)
	renderText(r, config, hintFont, hint, ColorTextSecondary(), card.X+(card.W-hw)/2, card.Y+card.H-hintH+4)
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

// jlandDrawChatFeed paints the chat in the corner of the world, so what
// people say is readable without opening a sheet (jland_overlay.go).
func jlandDrawChatFeed(r *sdl.Renderer, config *Config, view sdl.Rect, hudBottom int32) {
	if r == nil || config == nil || jlandUI.sheet != jlandSheetNone {
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	// The chat stays on screen (Juka, 2026-12-05); hiding it is the player's
	// own choice — hold L2 (jlandToggleChatFeed).
	if jlandUI.chatHidden {
		hint := "Chat hidden · hold L2"
		if jlandRT.keyboard {
			hint = "Chat hidden · press H"
		}
		tw, th := measureText(font, hint)
		chip := sdl.Rect{X: view.X + jlandOverlayMargin, Y: view.Y + jlandOverlayMargin, W: tw + 16, H: th + 6}
		fillRoundedRect(r, chip.X, chip.Y, chip.W, chip.H, chip.H/2, jlandChatOverlayFill())
		renderText(r, config, font, hint, ColorTextSecondary(), chip.X+8, chip.Y+3)
		return
	}
	jlandDrawChatOverlay(r, config, font, view)
}
