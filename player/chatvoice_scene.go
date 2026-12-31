package main

// chatvoice_scene.go — the Voice page: Chat's Voice tab, and where a Voice
// Channel invitation or the People list lands. One press joins the
// community's room on the free voice server (chatvoice_mumble.go); the call
// keeps running when this page closes. It sits second in Chat's tab strip
// (Chat, Voice, Juka AI, Notes): the strip stays on top of the page, and
// L1/R1, Tab/Ctrl+Tab and 1–4 step through the tabs.

import (
	"net"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const chatVoiceSceneName = "VoiceChannel"

var chatVoiceScreen struct{ nav tbxNav }

type chatVoiceScene struct{ sceneBase }

func (chatVoiceScene) render(r *sdl.Renderer, c *Config) bool {
	chatVoiceRenderScene(r, c)
	return true
}
func (chatVoiceScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	// Chat's tab keys keep working on its Voice tab, in strip order:
	// Chat, Voice, Juka AI, Theme AI, Plug AI, Notes.
	if e != nil && e.Type == sdl.KEYDOWN && !tbxSheetVisible(c) && chatVoiceAsTab(c) {
		mod := e.Keysym.Mod
		if mod&sdl.KMOD_ALT == 0 {
			shift := mod&sdl.KMOD_SHIFT != 0
			ctrl := mod&sdl.KMOD_CTRL != 0
			switch e.Keysym.Sym {
			case sdl.K_TAB:
				chatVoiceStepTab(c, chatTabStep(shift))
				return true
			case sdl.K_1, sdl.K_2, sdl.K_3, sdl.K_4, sdl.K_5, sdl.K_6:
				if !ctrl {
					if slot := int(e.Keysym.Sym - sdl.K_1); slot >= 0 && slot < len(chatTabSlots) {
						chatVoiceGoSlot(c, chatTabSlots[slot])
					}
					return true
				}
			}
		}
	}
	return tbxDispatch(c, tbxKeyAction(e), chatVoiceSceneAction)
}
func (chatVoiceScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return tbxDispatch(c, tbxPadAction(e), chatVoiceSceneAction)
}
func init() { registerScene(chatVoiceScene{sceneBase{name: chatVoiceSceneName}}) }

func chatVoiceOpenScene(config *Config) { tbxOpenScene(config, chatVoiceSceneName) }

// chatVoiceAsTab reports whether the page sits on top of Chat (B would go
// back there), so the tab keys step back into Chat's conversations.
func chatVoiceAsTab(config *Config) bool {
	if config == nil {
		config = appConfig
	}
	return config != nil && len(sceneHistory) > 0 &&
		sceneHistory[len(sceneHistory)-1] == sceneIndexExact(config, chatSceneName)
}

// chatVoiceTabOpen opens the Voice page as Chat's Voice tab. join is a click
// or tap on the tab: when no call is running it also joins the community
// room, so one click connects (a running call is only shown, never left).
// Stepping onto the tab with L1/R1 only opens the page, with Join focused —
// passing by never turns the microphone on.
func chatVoiceTabOpen(config *Config, join bool) bool {
	if transitionPhase != "none" {
		return false // a scene change is under way; the press would be lost
	}
	if chatVoiceRecording() {
		showToast("Attach or discard the voice clip before switching chats", ToastInfo())
		return false
	}
	if config == nil {
		config = appConfig
	}
	snap := chatVoiceSnapshotNow()
	if join && (snap.Invite == "" || (snap.Ended && snap.Community)) {
		chatVoiceJoinCommunity(config)
		chatVoiceScreen.nav.focus = "phone"
	} else if snap.Invite == "" {
		chatVoiceScreen.nav.focus = "room"
	}
	return tbxOpenScene(config, chatVoiceSceneName)
}

// chatVoiceBackToChat leaves the Voice tab for one of Chat's conversations.
func chatVoiceBackToChat(config *Config, tab chatTab) {
	if transitionPhase != "none" {
		return
	}
	goBackScene(config)
	chatSelectTab(tab)
}

// chatVoiceStepTab moves from the Voice page to the previous or next slot of
// the tab strip and enters it.
func chatVoiceStepTab(config *Config, delta int) {
	chatVoiceGoSlot(config, chatTabSlots[chatTabSlotStep(chatVoiceSlotIndex(), delta)])
}

// chatVoiceGoSlot leaves the Voice page for a conversation tab. The Voice
// slot itself keeps the page open.
func chatVoiceGoSlot(config *Config, slot chatTabSlot) {
	if slot.voice {
		return
	}
	chatVoiceBackToChat(config, slot.tab)
}

func chatVoiceServerHost(server string) string {
	if host, _, err := net.SplitHostPort(server); err == nil {
		return host
	}
	return server
}

func chatVoiceRenderScene(renderer *sdl.Renderer, config *Config) {
	snap := chatVoiceSnapshotNow()
	community := snap.Community
	status := snap.Status
	color := ColorTextSecondary()
	switch {
	case status == "":
		status = "Not in a room"
	case snap.Ended:
		status = "Stopped" // the sentence is in the Try again row
	}
	if snap.Connected {
		color = ColorToastSuccess
		if status == "Connected" && snap.PingMS > 0 {
			status += " · " + strconv.Itoa(snap.PingMS) + " ms"
		}
	}
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	server := chatVoiceServerConfigured(config)
	room := chatVoiceRoomConfigured(config)
	header := tbxHeader("Voice", "Free voice room — nothing to sign up for", "mic", status, color)
	frame := tbxMeasureFrame(config, header)
	drawAppBackdrop(renderer, config, screenWidth, screenHeight)
	// Stale hit boxes from the Chat strip or a previous page must not answer.
	chatView.tabs = [chatTabCount]sdl.Rect{}
	chatHeaderVoiceRect = sdl.Rect{}
	band := int32(0)
	if chatVoiceAsTab(config) {
		tabsRect := sdl.Rect{X: frame.x, Y: headerBarHeight() + 16, W: frame.w, H: chatPx(42)}
		if cf := chatLoadFonts(config); cf.body != nil {
			chatDrawTabs(renderer, config, cf, tabsRect, -1, true)
		}
		band = tabsRect.Y + tabsRect.H + chatPx(10) - frame.headerY
		if band < 0 {
			band = 0
		}
	}
	frame.headerY += band
	frame.bodyTop += band
	header.X, header.Y, header.W = frame.x, frame.headerY, frame.w
	UIPageHeaderDraw(renderer, config, header)
	body := frame.bodyRect()
	nav := &chatVoiceScreen.nav
	nav.begin(body.Y, body.H)
	tbxClip(renderer, body)
	x, w := frame.x, frame.w
	y := int32(0)
	rowH := tbxRowHeight(fonts)
	drawRow := func(id string, spec tbxRowSpec) {
		r := sdl.Rect{X: x, Y: y, W: w, H: rowH}
		screen := r
		screen.Y += body.Y - nav.scroll
		tbxDrawRow(renderer, config, fonts, screen, spec, nav.focused(id))
		nav.add(id, r, len(nav.items), false)
		y += rowH + 10
	}
	section := func(title, icon string) {
		y += 12
		tbxDrawSection(renderer, config, title, icon, x, body.Y+y-nav.scroll, w)
		y += tbxSectionHeight
	}
	if snap.Invite == "" {
		drawRow("room", tbxRowSpec{icon: "mic", title: "Join the voice room",
			subtitle: "One room for everyone in JukaHub Chat · " + chatVoiceServerHost(server), pill: "Join", tone: tbxToneAccent})
		drawRow("start", tbxRowSpec{icon: "users", title: "Start a private Voice Channel", subtitle: "Post an invitation in community Chat", pill: "Start", tone: tbxToneNeutral})
		drawRow("join", tbxRowSpec{icon: "users", title: "Join with an invitation", subtitle: "Paste an invitation shared in Chat", pill: "Join", tone: tbxToneNeutral})
	} else {
		label, detail := "Mute microphone", "The room hears you while you speak"
		if snap.Muted {
			label, detail = "Unmute microphone", "You can listen while muted"
		}
		if snap.Ended {
			drawRow("retry", tbxRowSpec{icon: "mic", title: "Try again", subtitle: snap.Status, pill: "Retry", tone: tbxToneAccent})
		} else {
			drawRow("mute", tbxRowSpec{icon: "mic", title: label, subtitle: detail, pill: "Toggle", tone: tbxToneAccent})
			if snap.Connected {
				chatVoiceDrawMic(renderer, config, fonts, snap, sdl.Rect{X: x, Y: body.Y + y - nav.scroll, W: w, H: chatVoiceMicCardH})
				y += chatVoiceMicCardH + 10
			}
		}
		if community {
			drawRow("phone", tbxRowSpec{icon: "copy", title: "Join from a phone or PC",
				subtitle: "Any Mumble app · " + server + " · " + room, pill: "Copy", tone: tbxToneNeutral})
		} else {
			drawRow("invite", tbxRowSpec{icon: "users", title: "Invite from Chat", subtitle: "Anyone in community Chat can use the invitation", pill: "Share", tone: tbxToneNeutral})
			drawRow("copy", tbxRowSpec{icon: "copy", title: "Copy invitation", subtitle: "Works in JukaHub and in Mumble apps", pill: "Copy", tone: tbxToneNeutral})
		}
		leave := "Leave Voice Channel"
		if community {
			leave = "Leave the voice room"
		}
		drawRow("leave", tbxRowSpec{icon: "close", title: leave, subtitle: "Stop speaking and listening", pill: "Leave", tone: tbxToneWarn})
	}

	section("In this room", "users")
	if len(snap.People) == 0 {
		caption := "Join the room to see who's here."
		switch {
		case snap.Ended:
			caption = "Not connected."
		case snap.Invite != "" && !snap.Connected:
			caption = "Connecting…"
		case snap.Invite != "":
			caption = "Just you so far."
		}
		renderText(renderer, config, fonts.body, caption, ColorTextMuted(), x+16, body.Y+y-nav.scroll+12)
		y += fonts.bodyH + 30
	} else {
		for _, p := range snap.People {
			name := p.Name
			if p.Slot != 0 && p.Slot == snap.OwnSlot {
				name += " · you"
			}
			if p.Muted {
				name += " · muted"
			}
			r := sdl.Rect{X: x, Y: body.Y + y - nav.scroll, W: w, H: 46}
			UICard(renderer, r, DefaultUICardStyle())
			dot := int32(10)
			if p.Talking {
				chatFillDisc(renderer, r.X+18, r.Y+(r.H-dot)/2, dot, ColorToastSuccess)
			}
			renderText(renderer, config, fonts.body, ellipsize(fonts.body, name, w-60), ColorTextPrimary(), r.X+38, r.Y+(r.H-fonts.bodyH)/2)
			y += 52
		}
	}

	section("Voice settings", "network")
	serverDetail := server
	if server == chatVoiceDefaultServer {
		serverDetail += " · free public Mumble server"
	}
	drawRow("server", tbxRowSpec{icon: "network", title: "Voice server", subtitle: serverDetail, pill: "Edit", tone: tbxToneNeutral})
	drawRow("roomcfg", tbxRowSpec{icon: "users", title: "Voice room", subtitle: room, pill: "Edit", tone: tbxToneNeutral})
	relay := chatVoiceRelayConfigured(config)
	relayDetail := "Not set — private channels use the voice server"
	if relay != "" {
		relayDetail = relay
	}
	drawRow("relay", tbxRowSpec{icon: "network", title: "Own voice relay (optional)", subtitle: relayDetail, pill: "Edit", tone: tbxToneNeutral})
	nav.extend(y + 12)
	nav.end()
	tbxUnclip(renderer)
	tbxDrawScrollbar(renderer, frame.x+frame.w+10, body.Y, body.H, nav.contentH, nav.scroll)
	tbxEndFrame(renderer, config)
}

// chatVoiceMicCardH is the height of the microphone card under Mute.
const chatVoiceMicCardH = int32(46)

// chatVoiceDrawMic draws the microphone card: which device records and a
// meter that moves with your voice, or why the room cannot hear you. It is
// how you know the microphone works before anyone has to tell you.
func chatVoiceDrawMic(renderer *sdl.Renderer, config *Config, fonts tbxFonts, snap chatVoiceSnapshot, r sdl.Rect) {
	UICard(renderer, r, DefaultUICardStyle())
	label, ink := "Microphone · "+chatVoiceMicName(snap.MicVia), ColorTextSecondary()
	meter := true
	switch {
	case snap.Muted:
		label, ink, meter = "Microphone off — the room cannot hear you", ColorTextMuted(), false
	case !snap.MicOpen:
		label, ink, meter = "Starting the microphone…", ColorTextMuted(), false
	case snap.MicSilent:
		label, ink = "The microphone gives no sound — is it switched off or blocked?", ToastWarnInk()
	}
	meterW := r.W / 3
	textW := r.W - 32
	if meter {
		textW -= meterW + 16
		vmDrawMeter(renderer, sdl.Rect{X: r.X + r.W - meterW - 16, Y: r.Y + r.H/2 - 4, W: meterW, H: 8}, snap.MicLevel)
	}
	renderText(renderer, config, fonts.small, ellipsize(fonts.small, label, textW), ink, r.X+16, r.Y+(r.H-fonts.smallH)/2)
}

// chatVoiceMicName turns the microphone's log label into a name for people.
func chatVoiceMicName(via string) string {
	switch {
	case via == "", via == "SDL default device":
		return "default device"
	case strings.HasPrefix(via, "SDL device "):
		return strings.Trim(strings.TrimPrefix(via, "SDL device "), "\"")
	}
	return via
}

func chatVoiceSceneAction(config *Config, act tbxAction) bool {
	switch act {
	case tbxActConfirm:
		chatVoiceSceneActivate(config, chatVoiceScreen.nav.focus)
		return true
	case tbxActPageUp:
		// L1 steps back one tab in strip order (Voice -> Chat); D-pad
		// Left/Right never switch tabs.
		if chatVoiceAsTab(config) {
			chatVoiceStepTab(config, -1)
			return true
		}
	case tbxActPageDown:
		// R1 steps forward one tab in strip order (Voice -> Juka AI).
		if chatVoiceAsTab(config) {
			chatVoiceStepTab(config, 1)
			return true
		}
	case tbxActY:
		// Y mutes from anywhere on the page.
		if snap := chatVoiceSnapshotNow(); snap.Invite != "" && !snap.Ended {
			chatVoiceToggleMute()
			return true
		}
	}
	return tbxNavAction(&chatVoiceScreen.nav, act)
}

// chatVoiceTabStripClick handles a click on the tab strip drawn on top of the
// Voice page. Clicking the Chat, Juka AI or Notes tab leaves the Voice page and
// selects that tab; clicking Voice itself changes nothing.
func chatVoiceTabStripClick(mx, my int32, config *Config) bool {
	if !chatVoiceAsTab(config) {
		return false
	}
	for _, slot := range chatTabSlots {
		var r sdl.Rect
		if slot.voice {
			r = chatHeaderVoiceRect
		} else {
			r = chatView.tabs[slot.tab]
		}
		if r.W <= 0 || !pointInRect(mx, my, r) {
			continue
		}
		if !slot.voice {
			PlayNavSound()
			chatVoiceBackToChat(config, slot.tab)
		}
		return true
	}
	return false
}

func chatVoiceSceneClick(mx, my int32, config *Config) bool {
	if chatVoiceTabStripClick(mx, my, config) {
		return true
	}
	it, ok := chatVoiceScreen.nav.hit(mx, my)
	if !ok {
		return false
	}
	chatVoiceScreen.nav.focus = it.id
	chatVoiceSceneActivate(config, it.id)
	return true
}

func chatVoiceSceneActivate(config *Config, id string) {
	switch id {
	case "room":
		chatVoiceJoinCommunity(config)
		chatVoiceScreen.nav.focus = "phone" // a second A must not mute
	case "start":
		chatVoiceStartFor(config, nil)
	case "join":
		tbxOpenPrompt("Voice Channel invitation", "mumble://… or wss://…", "", func(value string) {
			invite, ok := chatVoiceInviteURL(strings.TrimSpace(value))
			if !ok {
				invite, ok = chatVoiceInviteFromMessage(value)
			}
			if !ok {
				showToast("That is not a JukaHub Voice Channel invitation", ToastWarn())
				return
			}
			chatVoiceJoin(invite)
		})
	case "retry":
		chatVoiceRetry(config)
	case "mute":
		chatVoiceToggleMute()
	case "invite":
		if invite := chatVoiceSnapshotNow().Invite; invite != "" {
			postChatMessageFiles(chatDisplayName(), chatVoiceInviteLabel(nil)+"\n"+chatVoiceInviteLine+invite, nil, true)
			showToast("Voice invitation posted in Chat", ToastInfo())
		}
	case "phone":
		chatVoicePhoneSheet(config)
	case "copy":
		if invite := chatVoiceSnapshotNow().Invite; invite != "" {
			if err := copyTextToClipboard(invite, "Voice Channel"); err != nil {
				showToast("Could not copy the invitation", ToastWarn())
			} else {
				showToast("Voice invitation copied", ToastInfo())
			}
		}
	case "leave":
		community := chatVoiceSnapshotNow().Community
		chatVoiceLeave()
		chatVoiceScreen.nav.focus = "room"
		if community {
			showToast("Left the voice room", ToastInfo())
		} else {
			showToast("Left Voice Channel", ToastInfo())
		}
	case "server":
		tbxOpenPrompt("Voice server (empty = free default)", chatVoiceDefaultServer, chatVoiceServerConfigured(config), func(value string) {
			if err := chatVoiceSetServer(config, value); err != nil {
				showToast(err.Error(), ToastWarn())
				return
			}
			showToast("Voice server saved — used the next time you join", ToastInfo())
		})
	case "roomcfg":
		tbxOpenPrompt("Voice room (empty = default)", chatVoiceDefaultRoom, chatVoiceRoomConfigured(config), func(value string) {
			if err := chatVoiceSetRoom(config, value); err != nil {
				showToast(err.Error(), ToastWarn())
				return
			}
			showToast("Voice room saved — used the next time you join", ToastInfo())
		})
	case "relay":
		chatVoicePromptRelay(config, nil)
	}
}

// chatVoicePhoneSheet shows the room's address as a QR code: a handheld has
// no use for its own clipboard, a phone's camera does.
func chatVoicePhoneSheet(config *Config) {
	snap := chatVoiceSnapshotNow()
	if snap.Invite == "" {
		return
	}
	server, room, ok := chatVoiceMumbleInvite(snap.Invite)
	if !ok {
		return
	}
	host, port, _ := net.SplitHostPort(server)
	invite := snap.Invite
	body := "Install Mumla (Android) or Mumble (iPhone, Windows, Mac, Linux), then scan the code " +
		"or open this address:\n\n" + invite + "\n\nOr add the server by hand: " + host + ", port " + port +
		", any name, then open " + strings.ReplaceAll(room, "/", " → ") + "."
	tbxOpenSheet(config, tbxSheetSpec{title: "Join from a phone or PC", icon: "mic", body: body,
		qr: tbxQRModules(invite), qrLabel: "Scan with a phone",
		buttons: []tbxSheetButton{
			{label: "Close", primary: true, run: func() {}},
			{label: "Copy address", run: func() {
				if err := copyTextToClipboard(invite, "Voice"); err != nil {
					showToast("Could not copy the address", ToastWarn())
				} else {
					showToast("Room address copied", ToastInfo())
				}
			}},
		}})
}

func chatVoiceSceneHints() []FooterHint {
	hints := []FooterHint{{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Select"}, {Button: "B", Label: "Back"}}
	if snap := chatVoiceSnapshotNow(); snap.Invite != "" && !snap.Ended {
		hints = append(hints, FooterHint{Button: "Y", Label: "Mute"})
	}
	if chatVoiceAsTab(nil) {
		hints = append(hints, FooterHint{Button: "L1/R1", Label: "Tabs"})
	}
	return hints
}

// chatDrawVoiceTab draws the Voice tab in its place in the strip (after Chat,
// before Juka AI) and returns its width. A green outline and the number of
// people show a live call; active paints it like the other active tabs. Its
// hit box is chatHeaderVoiceRect (chatinput.go).
func chatDrawVoiceTab(renderer *sdl.Renderer, config *Config, fonts chatFonts, x, y, h int32, active bool) int32 {
	pad, icon := chatPx(14), chatTabIconSize(config)
	label := "Voice"
	snap := chatVoiceSnapshotNow()
	badge := ""
	if snap.Connected && len(snap.People) > 0 {
		badge = strconv.Itoa(len(snap.People))
	}
	lw, _ := measureText(fonts.tab, label)
	badgeW := int32(0)
	if badge != "" {
		bw, _ := measureText(fonts.meta, badge)
		badgeW = max32(bw+chatPx(12), int32(fonts.meta.Height())+chatPx(4))
	}
	w := pad + icon + chatPx(8) + lw + pad
	if badgeW > 0 {
		w += badgeW + chatPx(8)
	}
	r := sdl.Rect{X: x, Y: y, W: w, H: h}
	chatHeaderVoiceRect = r
	iconRect := sdl.Rect{X: r.X + pad, Y: r.Y + (h-icon)/2, W: icon, H: icon}
	labelX := iconRect.X + icon + chatPx(8)
	if active {
		chatFillRound(renderer, r, h/2, glassAccent())
		DrawHomeIcon(renderer, "mic", iconRect, true)
		chatTextCentered(renderer, config, fonts.tab, label, contrastText(glassAccent()), labelX, r)
	} else {
		if chatHover(r) {
			chatFillRound(renderer, r, h/2, glassA(14))
		}
		if snap.Connected {
			chatStrokeRound(renderer, r, h/2, WithAlpha(SuccessInk(), 170))
		}
		DrawHomeIcon(renderer, "mic", iconRect, false)
		chatTextCentered(renderer, config, fonts.tab, label, ColorTextSecondary(), labelX, r)
	}
	if badgeW > 0 {
		bh := int32(fonts.meta.Height()) + chatPx(4)
		b := sdl.Rect{X: labelX + lw + chatPx(8), Y: r.Y + (h-bh)/2, W: badgeW, H: bh}
		ink := SuccessInk()
		chatFillRound(renderer, b, bh/2, ink)
		bw, _ := measureText(fonts.meta, badge)
		chatTextCentered(renderer, config, fonts.meta, badge, contrastText(ink), b.X+(b.W-bw)/2, b)
	}
	return w
}
