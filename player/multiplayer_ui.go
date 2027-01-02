package main

// multiplayer_ui.go — the Multiplayer room tool screen.
//
// Lobby: pick a game, host a room on Wi-Fi or online, or join with a pasted
// invite. The room shows the mode chosen for the game and emulator, the four
// seats with each player's colour, the invite QR and code, and the action for
// that mode: Start game / Join game / Send to chat.
//
// Guests paste the invite (Y) or press Join room on a Chat message; their own
// controller drives their seat.

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/skip2/go-qrcode"
	"github.com/veandco/go-sdl2/sdl"
)

const multiplayerSceneName = "MultiplayerRoom"

type multiplayerRoomModel struct {
	builtAt time.Time
	inRoom  bool
	hosting bool
	header  UIPageHeader
	lan     string

	// Lobby.
	picked     libraryGame
	mode       multiplayerMode
	modeWhy    string
	busy       bool
	busyLabel  string
	emptyTitle string
	emptyBody  string

	// Room.
	snap       multiplayerSnapshot
	seats      []multiplayerSeat
	inviteURL  string
	onlineOn   bool
	onlineBusy bool
	onlineErr  string
	netLink    string
	padHint    string
}

type multiplayerScreenState struct {
	visit     tbxVisit
	nav       tbxNav
	model     multiplayerRoomModel
	busy      bool
	busyLabel string
	pick      libraryGame
	online    bool
	qr        [][]bool
	qrFor     string
	wrap      tbxWrapCache
}

var multiplayerScreen multiplayerScreenState

func multiplayerOpenScreen(config *Config) { tbxOpenScene(config, multiplayerSceneName) }

type multiplayerScene struct{ sceneBase }

func (multiplayerScene) render(r *sdl.Renderer, c *Config) bool {
	multiplayerRender(r, c)
	return true
}

func (multiplayerScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return tbxDispatch(c, tbxKeyAction(e), multiplayerSceneAction)
}

func (multiplayerScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return tbxDispatch(c, tbxPadAction(e), multiplayerSceneAction)
}

func init() { registerScene(multiplayerScene{sceneBase{name: multiplayerSceneName}}) }

func multiplayerScreenEnter() {
	multiplayerScreen.nav.scroll = 0
	multiplayerScreen.nav.focus = ""
	multiplayerScreen.model.builtAt = time.Time{}
	if multiplayerScreen.pick.Path == "" {
		if g, ok := selectedLibraryGame(); ok {
			multiplayerScreen.pick = g
		}
	}
}

func multiplayerBuildModel(now time.Time) multiplayerRoomModel {
	m := multiplayerRoomModel{builtAt: now, lan: partyLANAddress()}
	multiplayerSession.mu.Lock()
	client, hosting, has, snap := multiplayerSession.client, multiplayerSession.hosting, multiplayerSession.has, multiplayerSession.snap
	multiplayerSession.mu.Unlock()
	if has && client != nil {
		m.inRoom, m.hosting, m.snap = true, hosting, snap
		if s, received := client.Snapshot(); s.Code != "" && !received.IsZero() {
			m.snap = s
		}
		m.onlineOn, m.onlineBusy, _, m.onlineErr = multiplayerOnlineStatus()
		multiplayerBuildRoom(&m)
		return m
	}
	multiplayerBuildLobby(&m)
	return m
}

func multiplayerBuildLobby(m *multiplayerRoomModel) {
	game := multiplayerScreen.pick
	if game.Path == "" {
		if g, ok := selectedLibraryGame(); ok {
			game = g
		}
	}
	m.picked = game
	m.mode, m.modeWhy = multiplayerModeFor(game)
	m.busy = multiplayerScreen.busy
	m.busyLabel = multiplayerScreen.busyLabel
	switch {
	case m.busy:
		m.header = tbxHeader("Multiplayer room", m.busyLabel, "users", "Working…", glassAccent())
	case m.lan == "" && !IsOnline():
		m.header = tbxHeader("Multiplayer room", "Connect to Wi-Fi or the internet", "users", "Offline", ToastWarnInk())
	default:
		m.header = tbxHeader("Multiplayer room", "Play together, each with your own controller", "users", "Ready", glassAccent())
	}
	if len(recentGames()) == 0 && game.Path == "" {
		m.emptyTitle = "No games yet"
		m.emptyBody = "Play a game in the library first, then come back to open a room."
	}
}

func multiplayerBuildRoom(m *multiplayerRoomModel) {
	snap := m.snap
	status := fmt.Sprintf("%d players", len(snap.Seats))
	if len(snap.Seats) == 1 {
		status = "Waiting for friends"
	}
	m.header = tbxHeader("Multiplayer room", snap.Game+" · "+string(snap.Mode), "users", status, glassAccent())
	m.seats = append([]multiplayerSeat(nil), snap.Seats...)
	addr := strings.TrimSpace(snap.HostAddr)
	if addr == "" || snap.Code == "" {
		return
	}
	scheme := "http"
	if strings.HasPrefix(strings.ToLower(addr), "https://") {
		addr = addr[len("https://"):]
		scheme = "https"
	}
	m.inviteURL = scheme + "://" + strings.TrimRight(addr, "/") + "/room?code=" + snap.Code
	m.netLink = snap.JoinLink
	switch snap.Mode {
	case multiplayerModeNetplay:
		m.padHint = "Each friend runs this game on their own handheld, with their own controller."
	case multiplayerModeLocal:
		if m.hosting && !multiplayerPadsSupported() {
			m.padHint = "This host cannot make virtual pads — use locally attached controllers, or switch to Netplay."
		} else {
			m.padHint = "Each friend turns on “Use my controller in the game” here; their pad drives that player on the host. Start the game after they have joined."
		}
	}
}

func multiplayerInviteQR(link string) [][]bool {
	if link == "" {
		return nil
	}
	if link == multiplayerScreen.qrFor && multiplayerScreen.qr != nil {
		return multiplayerScreen.qr
	}
	multiplayerScreen.qrFor = link
	multiplayerScreen.qr = nil
	if code, err := qrcode.New(link, qrcode.Medium); err == nil {
		multiplayerScreen.qr = code.Bitmap()
	}
	return multiplayerScreen.qr
}

// ── Render ──────────────────────────────────────────────────────────────────

func multiplayerRender(renderer *sdl.Renderer, config *Config) {
	if multiplayerScreen.visit.begin() {
		multiplayerScreenEnter()
	}
	now := time.Now()
	if now.Sub(multiplayerScreen.model.builtAt) > 250*time.Millisecond {
		multiplayerScreen.model = multiplayerBuildModel(now)
	}
	m := &multiplayerScreen.model
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	frame := tbxBeginFrame(renderer, config, m.header)
	body := frame.bodyRect()
	nav := &multiplayerScreen.nav
	nav.begin(body.Y, body.H)
	tbxClip(renderer, body)
	if m.inRoom {
		multiplayerRenderRoom(renderer, config, fonts, frame, m)
	} else {
		multiplayerRenderLobby(renderer, config, fonts, frame, m)
	}
	tbxUnclip(renderer)
	nav.end()
	tbxDrawScrollbar(renderer, frame.x+frame.w+10, body.Y, body.H, nav.contentH, nav.scroll)
	tbxEndFrame(renderer, config)
}

func multiplayerRenderLobby(renderer *sdl.Renderer, config *Config, fonts tbxFonts, frame tbxFrame, m *multiplayerRoomModel) {
	nav := &multiplayerScreen.nav
	top := frame.bodyTop - nav.scroll
	x, w := frame.x, frame.w
	scr := func(r sdl.Rect) sdl.Rect { r.Y += top; return r }
	y, row := int32(0), 0

	heroH := int32(160)
	hero := sdl.Rect{X: x, Y: y, W: w, H: heroH}
	UICard(renderer, scr(hero), DefaultUICardStyle())
	badge := int32(64)
	box := drawGlassBadge(renderer, scr(sdl.Rect{X: x + 24, Y: y + (heroH-badge)/2, W: badge, H: badge}))
	DrawHomeIcon(renderer, "users", box, false)
	btnH := int32(48)
	hostW := tbxButtonWidth(fonts.body, "Host a room", 160)
	joinW := tbxButtonWidth(fonts.body, "Join with a code", 168)
	hostRect := sdl.Rect{X: x + w - 24 - hostW, Y: y + (heroH-btnH)/2, W: hostW, H: btnH}
	joinRect := sdl.Rect{X: hostRect.X - 12 - joinW, Y: hostRect.Y, W: joinW, H: btnH}
	textX := x + 24 + badge + 20
	textW := joinRect.X - 24 - textX
	if textW < 120 {
		textW = 120
	}
	body := "Host a room for a game, then friends join with their own controller — over Wi-Fi or the internet."
	lines := multiplayerScreen.wrap.get(fonts.small, body, textW)
	if len(lines) > 3 {
		lines = lines[:3]
	}
	blockH := fonts.titleH + 6 + int32(len(lines))*(fonts.smallH+2)
	ty := top + y + (heroH-blockH)/2
	renderText(renderer, config, fonts.title, ellipsize(fonts.title, "Play together", textW), ColorTextPrimary(), textX, ty)
	ty += fonts.titleH + 6
	for _, line := range lines {
		renderText(renderer, config, fonts.small, line, ColorTextMuted(), textX, ty)
		ty += fonts.smallH + 2
	}
	tbxDrawButton(renderer, config, fonts.body, scr(hostRect), "Host a room", true, nav.focused("host"), multiplayerScreen.busy)
	tbxDrawButton(renderer, config, fonts.body, scr(joinRect), "Join with a code", false, nav.focused("join"), multiplayerScreen.busy)
	nav.add("host", hostRect, row, multiplayerScreen.busy)
	nav.add("join", joinRect, row, multiplayerScreen.busy)
	row++
	y += heroH + 22

	tbxDrawSection(renderer, config, "Game and play mode", "gamepad", x, top+y, w)
	y += tbxSectionHeight
	rowH := tbxRowHeight(fonts)
	title := m.picked.Label()
	if title == "" {
		title = "Pick a game"
	}
	sub := m.modeWhy
	pickRect := sdl.Rect{X: x, Y: y, W: w, H: rowH}
	tbxDrawRow(renderer, config, fonts, scr(pickRect), tbxRowSpec{
		icon: "gamepad", title: title, subtitle: sub, pill: string(m.mode), tone: tbxToneAccent,
	}, nav.focused("pick"))
	nav.add("pick", pickRect, row, false)
	row++
	y += rowH + 10

	modeRect := sdl.Rect{X: x, Y: y, W: w, H: rowH}
	tbxDrawRow(renderer, config, fonts, scr(modeRect), tbxRowSpec{
		icon: "users", title: "Switch play mode",
		subtitle: "Netplay: each handheld runs the game · Local: friends' controllers join one game",
	}, nav.focused("mode"))
	nav.add("mode", modeRect, row, false)
	row++
	y += rowH + 10

	localRect := sdl.Rect{X: x, Y: y, W: w, H: rowH}
	tbxDrawRow(renderer, config, fonts, scr(localRect), tbxRowSpec{
		icon: "gamepad", title: "Play on this device",
		subtitle: "Join two to four controllers to this handheld — works for every game",
	}, nav.focused("localplay"))
	nav.add("localplay", localRect, row, false)
	row++
	y += rowH + 18

	tbxDrawSection(renderer, config, "How it works", "info", x, top+y, w)
	y += tbxSectionHeight
	infoH := int32(112)
	card := sdl.Rect{X: x, Y: y, W: w, H: infoH}
	UICard(renderer, scr(card), DefaultUICardStyle())
	var sb strings.Builder
	sb.WriteString("• Netplay — the emulator has its own link protocol (RetroArch or PSP Ad-Hoc). " +
		"Everyone runs the same game on their own handheld with their own controller.\n")
	sb.WriteString("• Local controllers — no link protocol for this emulator. One handheld runs the game; " +
		"friends' controllers join over the internet as P2–P4 (Linux host).")
	lines = multiplayerScreen.wrap.get(fonts.small, sb.String(), w-44)
	for i, line := range lines {
		if i > 4 {
			break
		}
		renderText(renderer, config, fonts.small, line, ColorTextSecondary(), x+22, top+y+18+int32(i)*(fonts.smallH+4))
	}
	nav.extend(y + infoH + 8)
}

func multiplayerRenderRoom(renderer *sdl.Renderer, config *Config, fonts tbxFonts, frame tbxFrame, m *multiplayerRoomModel) {
	nav := &multiplayerScreen.nav
	top := frame.bodyTop - nav.scroll
	scr := func(r sdl.Rect) sdl.Rect { r.Y += top; return r }
	gap := int32(20)
	leftW := frame.w * 60 / 100
	x := frame.x
	rightX := x + leftW + gap
	rightW := frame.w - leftW - gap
	y, row := int32(0), 0

	// Seats card.
	seatH := int32(24 + fonts.tinyH + 10 + int32(multiplayerMaxSeats)*(fonts.bodyH+10) + 14)
	seats := sdl.Rect{X: x, Y: y, W: leftW, H: seatH}
	UICard(renderer, scr(seats), DefaultUICardStyle())
	cy := scr(seats).Y + 18
	renderText(renderer, config, fonts.tiny, "PLAYERS · "+string(m.snap.Mode), ColorTextTertiary(), scr(seats).X+20, cy)
	cy += fonts.tinyH + 10
	for port := 1; port <= multiplayerMaxSeats; port++ {
		seat, ok := multiplayerSeatAt(m.seats, port)
		fillCircle(renderer, scr(seats).X+26, cy+fonts.bodyH/2, 4, hotseatColor(port-1))
		label := "P" + strconv.Itoa(port) + " · open"
		if ok {
			label = "P" + strconv.Itoa(port) + " · " + seat.Name
			if seat.Host {
				label += " · host"
			}
		}
		renderText(renderer, config, fonts.body, ellipsize(fonts.body, label, leftW-56), ColorTextPrimary(), scr(seats).X+40, cy)
		cy += fonts.bodyH + 10
	}
	y += seatH + 18

	rowH := tbxRowHeight(fonts)
	if m.hosting {
		startRect := sdl.Rect{X: x, Y: y, W: leftW, H: rowH}
		tbxDrawRow(renderer, config, fonts, scr(startRect), tbxRowSpec{
			icon: "play", title: "Start game",
			subtitle: m.snap.Game + " · " + string(m.snap.Mode) + " mode", tone: tbxToneAccent,
		}, nav.focused("start"))
		nav.add("start", startRect, row, false)
		row++
		y += rowH + 8
	} else if m.netLink != "" {
		joinRect := sdl.Rect{X: x, Y: y, W: leftW, H: rowH}
		tbxDrawRow(renderer, config, fonts, scr(joinRect), tbxRowSpec{
			icon: "play", title: "Join game",
			subtitle: "Launch your copy and play with your own controller", tone: tbxToneAccent,
		}, nav.focused("joingame"))
		nav.add("joingame", joinRect, row, false)
		row++
		y += rowH + 8
	} else if m.snap.Mode == multiplayerModeLocal {
		playRect := sdl.Rect{X: x, Y: y, W: leftW, H: rowH}
		title, sub := "Use my controller in the game", "Your buttons and sticks play on the host's screen"
		if multiplayerCapturing() {
			title, sub = "Your controller is playing", "Press Select + Start together to stop"
		}
		tbxDrawRow(renderer, config, fonts, scr(playRect), tbxRowSpec{
			icon: "gamepad", title: title, subtitle: sub, tone: tbxToneAccent,
		}, nav.focused("play"))
		nav.add("play", playRect, row, false)
		row++
		y += rowH + 8
	}

	inviteRect := sdl.Rect{X: x, Y: y, W: leftW, H: rowH}
	tbxDrawRow(renderer, config, fonts, scr(inviteRect), tbxRowSpec{
		icon: "qr", title: "Invite friends",
		subtitle: "Copy, send to JukaHub Chat, or open online",
	}, nav.focused("invite"))
	nav.add("invite", inviteRect, row, false)
	row++
	y += rowH + 8

	desc := sdl.Rect{X: x, Y: y, W: leftW, H: rowH}
	tbxDrawRow(renderer, config, fonts, scr(desc), tbxRowSpec{
		icon: "info", title: "How controllers work", subtitle: m.padHint,
	}, nav.focused("how"))
	nav.add("how", desc, row, false)
	row++
	y += rowH + 18

	btnH := int32(48)
	leaveLabel := "Leave room"
	if m.hosting {
		leaveLabel = "Close room"
	}
	lw := tbxButtonWidth(fonts.body, leaveLabel, 150)
	leave := sdl.Rect{X: x, Y: y, W: lw, H: btnH}
	tbxDrawButton(renderer, config, fonts.body, scr(leave), leaveLabel, false, nav.focused("leave"), false)
	nav.add("leave", leave, row, false)
	nav.extend(y + btnH + 8)

	// Right column: invite QR and code.
	ry := int32(0)
	qrSize := rightW - 48
	if qrSize > 176 {
		qrSize = 176
	}
	if qrSize < 96 {
		qrSize = 96
	}
	codeFont := FontForRole(config, TypeTitle)
	if codeFont == nil {
		codeFont = fonts.title
	}
	codeH := int32(codeFont.Height())
	inviteH := 18 + fonts.tinyH + 12 + qrSize + 12 + codeH + 6 + fonts.smallH*2 + 22
	invite := sdl.Rect{X: rightX, Y: ry, W: rightW, H: inviteH}
	is := scr(invite)
	UIListRow(renderer, is, homeTileRadius, nav.focused("qr"), false)
	nav.add("qr", invite, 0, false)
	cy = is.Y + 18
	renderText(renderer, config, fonts.tiny, "INVITE FRIENDS", ColorTextTertiary(), is.X+20, cy)
	cy += fonts.tinyH + 12
	tile := sdl.Rect{X: is.X + (is.W-qrSize)/2, Y: cy, W: qrSize, H: qrSize}
	fillRoundedRect(renderer, tile.X, tile.Y, tile.W, tile.H, 12, sdl.Color{R: 255, G: 255, B: 255, A: 255})
	if modules := multiplayerInviteQR(m.inviteURL); len(modules) > 0 {
		drawCompanionQR(renderer, insetRect(tile, 8), modules)
	}
	cy += qrSize + 12
	cw, _ := measureText(codeFont, m.snap.Code)
	renderText(renderer, config, codeFont, m.snap.Code, glassAccent(), is.X+(is.W-cw)/2, cy)
	cy += codeH + 6
	hint := "Paste the invite in JukaHub Chat"
	if m.onlineBusy {
		hint = "Opening online link…"
	} else if m.onlineOn {
		hint = "ONLINE · anyone with the invite can join"
	} else if m.onlineErr != "" {
		hint = firstLine(m.onlineErr)
	}
	multiplayerCentred(renderer, config, fonts, hint, is, cy)
	if m.hosting {
		label := "A: invite options · Y: host online"
		if m.onlineOn || m.onlineBusy {
			label = "A: invite options · Y: online off"
		}
		multiplayerCentred(renderer, config, fonts, label, is, cy+fonts.smallH)
	}
	nav.extend(ry + inviteH + 8)
}

func multiplayerCentred(renderer *sdl.Renderer, config *Config, fonts tbxFonts, text string, card sdl.Rect, y int32) {
	text = ellipsize(fonts.small, text, card.W-24)
	w, _ := measureText(fonts.small, text)
	renderText(renderer, config, fonts.small, text, ColorTextMuted(), card.X+(card.W-w)/2, y)
}

func multiplayerSeatAt(seats []multiplayerSeat, port int) (multiplayerSeat, bool) {
	for _, s := range seats {
		if s.Port == port {
			return s, true
		}
	}
	return multiplayerSeat{}, false
}

// ── Input ───────────────────────────────────────────────────────────────────

func multiplayerSceneAction(config *Config, act tbxAction) bool {
	nav := &multiplayerScreen.nav
	switch act {
	case tbxActConfirm:
		multiplayerActivate(config, nav.focus)
		return true
	case tbxActY:
		if multiplayerScreen.model.inRoom {
			if multiplayerScreen.model.hosting {
				multiplayerOnlineToggle()
			}
			return true
		}
		PlayActivateSound()
		multiplayerPasteInvite()
		return true
	case tbxActBack:
		return false
	}
	return tbxNavAction(nav, act)
}

func multiplayerSceneClick(mx, my int32, config *Config) bool {
	it, ok := multiplayerScreen.nav.hit(mx, my)
	if !ok {
		return false
	}
	multiplayerScreen.nav.focus = it.id
	multiplayerActivate(config, it.id)
	return true
}

func multiplayerSceneHints() []FooterHint {
	id := multiplayerScreen.nav.focus
	m := &multiplayerScreen.model
	hints := []FooterHint{{Button: "D-Pad", Label: "Navigate"}}
	if !m.inRoom {
		hints = append(hints, FooterHint{Button: "Y", Label: "Paste invite"})
	}
	switch {
	case !m.inRoom && id == "host":
		hints = append(hints, FooterHint{Button: "A", Label: "Host"})
	case !m.inRoom && id == "join":
		hints = append(hints, FooterHint{Button: "A", Label: "Join"})
	case !m.inRoom && id == "localplay":
		hints = append(hints, FooterHint{Button: "A", Label: "Open"})
	case !m.inRoom && (id == "pick" || id == "mode"):
		hints = append(hints, FooterHint{Button: "A", Label: "Choose"})
	case m.inRoom && m.hosting && (id == "qr" || id == "invite"):
		label := "Host online"
		if m.onlineOn || m.onlineBusy {
			label = "Online off"
		}
		hints = append(hints, FooterHint{Button: "Y", Label: label})
	case m.inRoom && (id == "start" || id == "joingame" || id == "play"):
		hints = append(hints, FooterHint{Button: "A", Label: "Play"})
	case m.inRoom && id == "invite":
		hints = append(hints, FooterHint{Button: "A", Label: "Invite"})
	case m.inRoom && id == "leave":
		hints = append(hints, FooterHint{Button: "A", Label: "Leave"})
	}
	return append(hints, FooterHint{Button: "B", Label: "Back"})
}

func multiplayerActivate(config *Config, id string) {
	switch id {
	case "host":
		PlayActivateSound()
		multiplayerOpenHostSheet(config)
	case "join":
		PlayActivateSound()
		tbxOpenPrompt("ROOM INVITE", "https://… ABCD2  or  192.168.1.5:8325 ABCD2", "", func(text string) {
			multiplayerJoinFlow(text)
		})
	case "pick", "mode":
		PlayActivateSound()
		multiplayerOpenGameSheet(config)
	case "localplay":
		PlayActivateSound()
		hotseatOpen(config)
	case "start":
		PlayActivateSound()
		multiplayerStartGame(config)
	case "joingame":
		PlayActivateSound()
		if link := multiplayerScreen.model.netLink; link != "" {
			netplayJoinFromChat(link, config)
		}
	case "play":
		PlayActivateSound()
		if multiplayerCapturing() {
			multiplayerCaptureStop()
		} else {
			multiplayerCaptureStart()
		}
	case "invite", "qr":
		PlayActivateSound()
		multiplayerOpenInviteSheet(config)
	case "leave":
		PlayActivateSound()
		multiplayerOpenLeaveSheet(config)
	}
}

// ── Flows ───────────────────────────────────────────────────────────────────

func multiplayerOpenGameSheet(config *Config) {
	var buttons []tbxSheetButton
	if g, ok := selectedLibraryGame(); ok && g.Path != "" {
		buttons = append(buttons, tbxSheetButton{label: "Selected: " + g.Label(), primary: true, run: func() {
			multiplayerScreen.pick = g
		}})
	}
	for _, r := range recentGames() {
		if r.Hidden || r.Path == "" {
			continue
		}
		g := libraryGame{Path: r.Path, System: r.System, Title: r.Title}
		buttons = append(buttons, tbxSheetButton{label: g.Label(), run: func() {
			multiplayerScreen.pick = g
		}})
		if len(buttons) >= 10 {
			break
		}
	}
	if len(buttons) == 0 {
		ShowToast("Play a game in the library first", ToastKindInfo)
		return
	}
	tbxOpenSheet(config, tbxSheetSpec{
		title:   "Pick a game",
		body:    "The room picks Netplay or shared controllers from this game's console and installed emulator.",
		icon:    "gamepad",
		buttons: buttons,
	})
}

func multiplayerOpenHostSheet(config *Config) {
	if multiplayerScreen.busy {
		return
	}
	buttons := []tbxSheetButton{{label: "On this Wi-Fi", primary: true, run: func() { multiplayerHostFlow(false) }}}
	if IsOnline() {
		buttons = append(buttons, tbxSheetButton{label: "On the internet", run: func() { multiplayerHostFlow(true) }})
	}
	buttons = append(buttons, tbxSheetButton{label: "Cancel"})
	tbxOpenSheet(config, tbxSheetSpec{
		title:    "Host a Multiplayer room",
		subtitle: multiplayerScreen.pick.Label(),
		icon:     "users",
		body:     "On the internet opens a temporary HTTPS tunnel so friends anywhere can paste the room invite into JukaHub. The invite is posted to JukaHub Chat, which mirrors to Discord, so anyone who reads it can join.",
		buttons:  buttons,
		focus:    len(buttons) - 1,
	})
}

func multiplayerHostFlow(online bool) {
	if multiplayerScreen.busy {
		return
	}
	if online && !IsOnline() {
		ShowToast("Connect to the internet to host online", ToastKindWarning)
		return
	}
	if !online && partyLANAddress() == "" {
		ShowToast("Connect to Wi-Fi to host locally", ToastKindWarning)
		return
	}
	game := multiplayerScreen.pick
	if game.Path == "" {
		if g, ok := selectedLibraryGame(); ok {
			game = g
		}
	}
	if game.Path == "" {
		ShowToast("Pick a game before hosting", ToastKindWarning)
		return
	}
	if err := multiplayerHost(game, online); err != nil {
		ShowToast("Could not open the room: "+firstLine(err.Error()), ToastKindError)
		return
	}
	multiplayerScreen.model.builtAt = time.Time{}
	multiplayerScreen.nav.focus = "invite"
	PlaySuccessSound()
	_, why := multiplayerModeFor(game)
	ShowToast("Room open · "+why, ToastKindInfo)
}

func multiplayerJoinFlow(text string) {
	text = strings.TrimSpace(text)
	if text == "" || multiplayerScreen.busy {
		return
	}
	multiplayerScreen.busy, multiplayerScreen.busyLabel = true, "Joining…"
	multiplayerScreen.model.builtAt = time.Time{}
	PlayActivateSound()
	go func() {
		err := multiplayerJoin(text)
		tbxPost(func() {
			multiplayerScreen.busy = false
			multiplayerScreen.model.builtAt = time.Time{}
			if err != nil {
				ShowToast("Could not join: "+plainNetworkError(err), ToastKindError)
				return
			}
			PlaySuccessSound()
			ShowToast("You are in the room", ToastKindSuccess)
		})
	}()
}

func multiplayerPasteInvite() {
	text, err := pasteTextFromClipboard()
	text = strings.TrimSpace(text)
	if err != nil || text == "" {
		ShowToast("The clipboard has no room invite — copy one first", ToastKindWarning)
		return
	}
	if invite := multiplayerChatInviteFromMessage(text); invite != "" {
		text = invite
	}
	multiplayerJoinFlow(text)
}

func multiplayerStartGame(config *Config) {
	multiplayerSession.mu.Lock()
	game := multiplayerSession.game
	hosting := multiplayerSession.hosting
	multiplayerSession.mu.Unlock()
	if !hosting || game.Path == "" {
		ShowToast("Pick a game to start", ToastKindWarning)
		return
	}
	if multiplayerScreen.model.snap.Mode == multiplayerModeNetplay {
		if err := netTunnelHostBegin(game, config); err != nil {
			ShowToast("Could not host Netplay: "+firstLine(err.Error()), ToastKindError)
			return
		}
		// The tunnel announces the join link when it opens; hand it to the room
		// so joined friends get a Join game button too.
		go multiplayerPublishNetplayLink(game.Path)
		return
	}
	if err := launchLibraryGame(game, ""); err != nil {
		ShowToast("Could not start the game: "+firstLine(err.Error()), ToastKindError)
	}
}

func multiplayerPublishNetplayLink(gamePath string) {
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if plan, ok := netTunnelHostLivePlan(gamePath); ok {
			multiplayerSession.mu.Lock()
			client := multiplayerSession.client
			multiplayerSession.mu.Unlock()
			if client != nil {
				_ = client.SetLink(netplayInviteLink(plan))
			}
			return
		}
		on, busy, _, _, _, _ := netTunnelHostSnapshot()
		if on && !busy {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func multiplayerOnlineToggle() {
	on, busy, _, _ := multiplayerOnlineStatus()
	if on || busy {
		multiplayerOnlineStop()
		PlayBackSound()
		ShowToast("Online link off — the Wi-Fi invite still works", ToastKindInfo)
	} else {
		multiplayerSession.mu.Lock()
		srv := multiplayerSession.server
		multiplayerSession.mu.Unlock()
		PlayActivateSound()
		multiplayerOnlineStart(srv)
	}
	multiplayerScreen.model.builtAt = time.Time{}
}

func multiplayerOpenInviteSheet(config *Config) {
	m := &multiplayerScreen.model
	invite := multiplayerInviteText()
	body := "## Room " + m.snap.Code + "\n" + invite + "\n\n" +
		"Paste this invite in JukaHub Chat so friends can press Join room, or copy it and paste it in Watch Party / Multiplayer room.\n\n" +
		m.padHint
	buttons := []tbxSheetButton{{label: "Copy invite", run: func() {
		if invite == "" {
			ShowToast("No invite yet", ToastKindInfo)
			return
		}
		_ = copyTextToClipboard(invite, "Multiplayer room")
		ShowToast("Copied "+invite, ToastKindSuccess)
	}}}
	if m.onlineOn && invite != "" {
		buttons = append(buttons, tbxSheetButton{label: "Send to chat", primary: true, run: func() {
			postChatMessageFiles(chatDisplayName(), multiplayerChatMessageText(invite), nil, true)
			ShowToast("Invite sent to Chat — friends press Join room on it", ToastKindSuccess)
		}})
	}
	if m.hosting {
		if m.onlineOn || m.onlineBusy {
			buttons = append(buttons, tbxSheetButton{label: "Online off", run: multiplayerOnlineToggle})
		} else {
			buttons = append(buttons, tbxSheetButton{label: "Host online", run: multiplayerOnlineToggle})
		}
	}
	buttons = append(buttons, tbxSheetButton{label: "Done", primary: !m.onlineOn})
	tbxOpenSheet(config, tbxSheetSpec{
		title:    "Invite friends",
		subtitle: m.snap.Game,
		icon:     "qr",
		body:     body,
		qr:       multiplayerInviteQR(m.inviteURL),
		qrLabel:  "Tap it or press Y to enlarge",
		buttons:  buttons,
		focus:    len(buttons) - 1,
	})
}

func multiplayerOpenLeaveSheet(config *Config) {
	hosting := multiplayerScreen.model.hosting
	label := "Leave room"
	body := "You leave the room; it stays open for the others."
	if hosting {
		label = "Close room"
		body = "Closing the room ends the session, closes its online link and stops shared virtual pads."
	}
	tbxOpenSheet(config, tbxSheetSpec{
		title: label + "?",
		body:  body,
		icon:  "users",
		buttons: []tbxSheetButton{
			{label: "Stay"},
			{label: label, primary: true, run: func() {
				multiplayerLeave()
				multiplayerScreen.model.builtAt = time.Time{}
				multiplayerScreen.nav.focus = ""
				ShowToast("You left the room", ToastKindInfo)
			}},
		},
	})
}

// multiplayerCapture is a guest's "use my controller in the game": while it is
// on, every button goes to the host's virtual pad and none to JukaHub's menus.
var multiplayerCapture struct {
	on      atomic.Bool
	sending atomic.Bool
}

func multiplayerCapturing() bool { return multiplayerCapture.on.Load() }

func multiplayerCaptureStart() {
	if gameController == nil {
		ShowToast("No controller found on this device", ToastKindWarning)
		return
	}
	multiplayerCapture.on.Store(true)
	ShowToast("Your controller now plays on the host — press Select + Start together to stop", ToastKindInfo)
}

func multiplayerCaptureStop() { multiplayerCapture.on.Store(false) }

// multiplayerTick streams a guest's controller to the host while capture is on.
// (The room itself is polled by multiplayerKeepAlive.)
func multiplayerTick() {
	if !multiplayerCapturing() {
		return
	}
	multiplayerSession.mu.Lock()
	client := multiplayerSession.client
	hosting := multiplayerSession.hosting
	mode := multiplayerSession.snap.Mode
	multiplayerSession.mu.Unlock()
	if client == nil || hosting || mode != multiplayerModeLocal || gameController == nil {
		multiplayerCaptureStop()
		return
	}
	if frameRateCtrl != nil {
		frameRateCtrl.NotifyInput() // keep sampling at full rate
	}
	pad := sdlPadState(gameController)
	stop := pad.Buttons&(1<<uint(sdl.CONTROLLER_BUTTON_BACK)) != 0 &&
		pad.Buttons&(1<<uint(sdl.CONTROLLER_BUTTON_START)) != 0
	if stop {
		multiplayerCaptureStop()
		pad = multiplayerPadState{} // leave nothing held on the host
		ShowToast("Your controller is back in JukaHub", ToastKindInfo)
	} else {
		multiplayerSession.mu.Lock()
		due := time.Since(multiplayerSession.lastPad) >= 33*time.Millisecond
		if due {
			multiplayerSession.lastPad = time.Now()
		}
		multiplayerSession.mu.Unlock()
		// One send at a time, so a slow link cannot deliver them out of order.
		if !due || !multiplayerCapture.sending.CompareAndSwap(false, true) {
			return
		}
	}
	go func() {
		_ = client.SendPad(pad)
		if !stop {
			multiplayerCapture.sending.Store(false)
		}
	}()
}
