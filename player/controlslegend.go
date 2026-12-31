package main

// controlslegend.go — the controller legend.
//
// A first-run card built from the footerHints registry instead of a second
// hardcoded list, and the same card reachable any time as the "?" row in Quick
// Settings (qsLinkControls in quicksettings.go).
//
// Content: the bindings of the scene it opened over — footerHints already
// mirrors what each scene's input handlers really do, so the legend and the
// footer can never disagree — plus the three pad bindings that hold on every
// screen, and the two Tools pages a new user would otherwise only find in the
// docs. It opens once right after the first-run tour is completed
// (onboardingFinish), and B closes it.

import (
	"github.com/veandco/go-sdl2/sdl"
)

// legendCardSection groups the rows under a heading. The row vocabulary is
// FooterHint, so section rows and footer rows stay interchangeable.
type legendCardSection struct {
	Title string
	Rows  []FooterHint
}

type controlsLegendState struct {
	open bool
	// scene is the snapshot taken when the legend was opened, so the rows
	// answer "what do the buttons do here?" for the screen the user saw.
	scene SceneConfig
	// brick is set when the card opened on a Brick, whose front F1 / F2 keys
	// get rows of their own (brickkeys.go). Read once at open, not per frame.
	brick bool
}

var controlsLegend controlsLegendState

// systemLegendRows lists the bindings that hold on every screen, each tied to
// its owner: Start opens the menu on ordinary scenes (startmenu.go — the
// arcade pause menu and Ambient keep it, and the sceneClaimsStart gate in
// controller.go enforces that), Select + Start is the quit chord
// (exit_chord.go), and F1 opens the full keyboard reference (shortcuts.go).
// The keyboard overlay keeps its own much longer list; this row only points
// at it, so there is still exactly one full list in the app.
func systemLegendRows() []FooterHint {
	if hintsUseKeyboard() {
		// The keyboard's own globals (main.go): F10 is Start, Ctrl+Q Quick
		// Settings, F2 search, F6 mouse mode, F1 this card and then the full
		// list. The pad's profile switch has no keyboard twin and is left out.
		keys := []FooterHint{
			{Button: "F10", Label: "Start menu"},
			{Button: "Ctrl+Q", Label: "Quick Settings"},
			{Button: "F2", Label: "Search"},
		}
		if row, ok := voiceOrbLegendRow(true); ok {
			keys = append(keys, row)
		}
		if row, ok := vcursorLegendRow(true); ok {
			keys = append(keys, row)
		}
		return append(keys,
			FooterHint{Button: hintQuitKeys(), Label: "Quit JukaHub"},
			FooterHint{Button: "F1", Label: "All keyboard shortcuts"},
		)
	}
	rows := []FooterHint{
		{Button: "Start", Label: "Start menu"},
		{Button: "Select + Start", Label: "Quit JukaHub"},
	}
	// On a stock TrimUI Smart Pro, Select opens the Quick menu instead of
	// going Back or opening Quick Settings.
	if stockTrimuiSelectQuickMenuDevice() {
		rows = append(rows, FooterHint{Button: "Select", Label: "Quick menu"})
	}
	// Menu: the voice orb (voiceorb.go), unless Settings gave Menu back to Back.
	voiceRow, menuIsVoice := voiceOrbLegendRow(false)
	if menuIsVoice {
		rows = append(rows, voiceRow)
	}
	// Menu on Home: the Quick menu, when Settings says so (quickmenu.go).
	if row, ok := quickMenuLegendRow(); ok {
		rows = append(rows, row)
	}
	// Hold Menu: a screenshot, in JukaHub and in a game (menushot.go).
	if row, ok := menuShotLegendRow(); ok {
		rows = append(rows, row)
	}
	// Hold Select, press R1: the next control profile (inmap_runtime.go).
	if inmapHotkeyEnabled() {
		rows = append(rows, FooterHint{Button: "Select + R1", Label: "Next control profile"})
	}
	// Select + R1 in a game: a screenshot (menushot.go).
	if row, ok := gameShotChordLegendRow(); ok {
		rows = append(rows, row)
	}
	// Hold Select + L1: mouse mode (vcursor_mode.go).
	if row, ok := vcursorLegendRow(false); ok {
		rows = append(rows, row)
	}
	// Hold Select + L2 in a game: the in-game menu (gamemenu.go).
	if gameAssistSupported() && gameMenuEnabled(appConfig) {
		rows = append(rows, FooterHint{Button: "Select + L2", Label: "In-game menu (hold, in a game)"})
	}
	if controlsLegend.brick {
		// On a Brick "F1" is a key on the device, not the keyboard's: F1 and
		// F2 do what Settings → Controls says (frontkeys.go; this card and
		// Quick Settings by default), and Menu is voice (listed above) or,
		// with that switched off, goes back like B.
		rows = append(rows, frontKeyLegendRows()...)
		if !menuIsVoice {
			rows = append(rows, FooterHint{Button: "Menu", Label: "Back"})
		}
		return rows
	}
	// F1 is a keyboard key: a PC has one beside its pad, a handheld does not
	// (with a keyboard plugged in, the keyboard rows above name F1 instead).
	if hintOnHandheld() {
		return rows
	}
	return append(rows, FooterHint{Button: "F1", Label: "Keyboard shortcuts"})
}

// controlsLegendSections builds the card's content. It never hardcodes scene
// bindings: the "On this screen" section is footerHints output for the
// captured scene, the same function the audited footers render.
func controlsLegendSections(config *Config) []legendCardSection {
	return []legendCardSection{
		{Title: sceneDisplayName(controlsLegend.scene.Name), Rows: footerHints(config, controlsLegend.scene)},
		{Title: "Every screen", Rows: systemLegendRows()},
		{Title: "Find it in Tools", Rows: toolsLegendRows()},
	}
}

// toolsLegendRows names the two Tools pages a new user cannot guess: what the
// Toolbox is for, and what the Security & trust page answers. They are rows on
// this card rather than a binding because neither has a key — both open from
// the Tools panel — and the legend is where someone reads when the footer did
// not answer the question. The section title carries the "where", so the rows
// stay short, and the card is sized to hold them whole (renderControlsLegend).
func toolsLegendRows() []FooterHint {
	return []FooterHint{
		{Button: "Toolbox", Label: "Install and run CLI tools"},
		{Button: "Security & trust", Label: "What this build protects"},
	}
}

// openControlsLegend captures the active scene and puts the legend up. It is
// a no-op before the config exists or a scene is on screen.
func openControlsLegend() {
	if appConfig == nil || currentSceneIndex < 0 || currentSceneIndex >= len(appConfig.Scenes) {
		return
	}
	controlsLegend.scene = appConfig.Scenes[currentSceneIndex]
	controlsLegend.brick = brickHasFunctionKeys()
	controlsLegend.open = true
}

// closeControlsLegend hides the card; it is idempotent so a key repeat on B
// cannot stack back sounds on an already-closed card.
func closeControlsLegend() {
	if !controlsLegend.open {
		return
	}
	controlsLegend.open = false
	PlayBackSound()
}

// handleControlsLegendKey consumes every key while the legend is up. F1 keeps
// the discoverability of the keyboard overlay: it dismisses the legend and
// opens the full shortcuts reference (handleGlobalKeys opened the legend; while
// it is up this handler sees every key first). Esc closes; B does not, because
// its letter would be typed into a terminal or chat field behind the card.
// Held keys' repeats are ignored, or holding F1 would cycle card → sheet →
// closed.
func handleControlsLegendKey(e *sdl.KeyboardEvent) bool {
	if !controlsLegend.open {
		return false
	}
	if e != nil && e.Type == sdl.KEYDOWN && e.Repeat == 0 {
		switch e.Keysym.Sym {
		case sdl.K_ESCAPE:
			closeControlsLegend()
		case sdl.K_F1:
			controlsLegend.open = false
			shortcutsOpen = true
		}
	}
	return true // consume all input while open
}

// ctrlControlsLegend is the controller twin: B/Back/Start close it, the rest
// of the pad is consumed so nothing underneath reacts while the card is up.
func ctrlControlsLegend(e *sdl.ControllerButtonEvent) bool {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		closeControlsLegend()
	case sdl.CONTROLLER_BUTTON_LEFTSTICK, sdl.CONTROLLER_BUTTON_RIGHTSTICK:
		// The Brick front key that opens the card (F1 unless Settings →
		// Controls says otherwise: frontkeys.go) puts it away.
		if controlsLegend.brick && frontKeyIs(e.Button, frontActControls) {
			closeControlsLegend()
		}
	}
	return true
}

// legendCardWidth is the card's width: wide enough for the widest binding and
// its label together (want), never narrower than the Quick Settings list it is
// a sibling of (base), and never wider than the screen's margin allows. It is
// content-sized because a fixed width left the value column only a few
// characters wide, and a label in a longer language was read as "На…"
// (Juka, 2026-12-04). Pure so the sizing can be tested off-screen.
func legendCardWidth(base, want, maxW int32) int32 {
	if want > base {
		base = want
	}
	if maxW > 0 && base > maxW {
		base = maxW
	}
	return base
}

// legendRowPitch fits every binding row inside a card of the given height.
// Headings keep their natural height, so only the rows compress, and the floor
// stops a very short screen from collapsing the text onto itself — the card is
// clipped rather than unreadable. Pure so the fit can be tested off-screen.
func legendRowPitch(cardH, headerH, footerH, sectionH int32, sections, rows int, natural, fontH int32) int32 {
	if rows <= 0 {
		return natural
	}
	fit := (cardH - headerH - footerH - int32(sections)*sectionH) / int32(rows)
	if fit >= natural {
		return natural
	}
	floor := fontH - 2
	if floor < 14 {
		floor = 14
	}
	if fit < floor {
		return floor
	}
	return fit
}

// renderControlsLegend draws the card in the Quick Settings modal style
// (scrim, UICard, centered title, one row per binding) so the two help
// surfaces read as siblings.
func renderControlsLegend(renderer *sdl.Renderer, config *Config) {
	if !controlsLegend.open {
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	sections := controlsLegendSections(config)

	const footerH = int32(36)

	fontH := int32(font.Height())
	rowH := fontH + 12
	sectionH := rowH + 8
	bindingCount := 0
	for _, s := range sections {
		bindingCount += len(s.Rows)
	}

	// The subtitle names what the first section describes; the scene snapshot
	// is the truth at open time, not whatever scene is focused while reading.
	sub := sceneDisplayName(controlsLegend.scene.Name)
	if sub == "" {
		sub = controlsLegend.scene.Name
	}

	// The legend opens with the shared page header, centered because the card
	// is: one band geometry for a title and its scene line, measured before the
	// card is sized so the rows start where the header ends.
	// The card names the device the hints speak for (inputhints.go).
	title := "Controller"
	if hintsUseKeyboard() {
		title = "Keyboard"
	}
	header := UIPanelHeader(title, sub, "")
	header.Centered = true
	headerH := UIPanelHeaderBand(config, header, 8)

	// The button column is the widest binding string, so "Select + Start"
	// never collides with its label, and the label column is as wide as the
	// longest label needs. The card holds both whole: a fixed width cut the
	// values to "На…" / "Инс…" in Russian (Juka, 2026-12-04). Section titles
	// share the card's padding.
	buttonCol := OverlayPadX
	buttonColMax := buttonCol
	labelMax, titleMax := int32(0), int32(0)
	for _, s := range sections {
		if w, _, err := measureUIText(font, s.Title); err == nil {
			titleMax = max32(titleMax, int32(w))
		}
		for _, h := range s.Rows {
			if w, _, err := measureUIText(font, hintKeyFor(h.Button, h.Label)); err == nil && buttonCol+int32(w) > buttonColMax {
				buttonColMax = buttonCol + int32(w)
			}
			if w, _, err := measureUIText(font, h.Label); err == nil {
				labelMax = max32(labelMax, int32(w))
			}
		}
	}
	contentW := max32(titleMax, buttonColMax-buttonCol+16+labelMax)
	cardW := legendCardWidth(qsPanelWide+20, contentW+2*OverlayPadX, screenWidth-24)
	cardH := headerH + int32(len(sections))*sectionH + int32(bindingCount)*rowH + footerH
	if maxH := screenHeight - 40; cardH > maxH {
		cardH = maxH
	}
	// A card clamped to a short screen still has to fit every row: shrink the
	// row pitch before a row can spill over the footer hint.
	rowH = legendRowPitch(cardH, headerH, footerH, sectionH, len(sections), bindingCount, rowH, fontH)
	cardX := (screenWidth - cardW) / 2
	cardY := (screenHeight - cardH) / 2

	card := sdl.Rect{X: cardX, Y: cardY, W: cardW, H: cardH}
	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)
	header = overlayHeaderOnCard(header, card)
	UIPageHeaderDraw(renderer, config, header)

	x := cardX + OverlayPadX
	textW := cardW - 2*OverlayPadX
	labelX := x + (buttonColMax - buttonCol) + 16
	labelW := textW - (labelX - x)
	y := cardY + headerH
	for _, s := range sections {
		renderText(renderer, config, font, s.Title, getAccentColor(config), x, y)
		y += sectionH
		for _, h := range s.Rows {
			renderText(renderer, config, font, hintKeyFor(h.Button, h.Label), accentColor, x, y)
			renderText(renderer, config, font, ellipsize(font, h.Label, labelW),
				WithAlpha(ColorTextSecondary(), 220), labelX, y)
			y += rowH
		}
	}

	hint := hintLine(FooterHint{"B", "Close"}, FooterHint{"F1", "Keyboard shortcuts"})
	if controlsLegend.brick && !hintsUseKeyboard() {
		// B, and the front key that opens the card (frontkeys.go).
		hint = hintLine(FooterHint{frontKeyLegendClose(), "Close"})
	}
	hw, _, _ := measureUIText(font, hint)
	renderText(renderer, config, font, hint,
		WithAlpha(ColorTextMuted(), 190),
		cardX+(cardW-int32(hw))/2, cardY+cardH-fontH-12)
}
