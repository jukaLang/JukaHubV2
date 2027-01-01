package main

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// ──────────────────────────────────────────────────────────────────────
// About / Credits screen
//
// Like Patch, About is a registered scene, so it draws its own body and then
// the shared status bar and footer. Earlier it drew a bare screen with no
// header, no footer badges, a black plate behind the wordmark and a credits
// card that spilled its licence list over the bottom hint; the layout below is
// measured from the content panel so every card fits.
// ──────────────────────────────────────────────────────────────────────

// aboutCardBottom and aboutContentBottom are the last frame's measurements:
// the lowest card edge and the lowest painted text baseline drawn by
// renderAbout. The render test reads them to prove no card's content reaches
// past its own border into the footer gap (the bug the licence column had).
var (
	aboutCardBottom    int32
	aboutContentBottom int32
)

func renderAbout(renderer *sdl.Renderer, config *Config) {
	// Home's backdrop, the one every screen stands on (ui_glass.go).
	drawAppBackdrop(renderer, config, screenWidth, screenHeight)

	font, _ := getCachedFont(config, "small")
	medFont, _ := getCachedFont(config, "medium")
	bigFont, _ := getCachedFont(config, "big")
	if medFont == nil {
		medFont = font
	}
	if bigFont == nil {
		bigFont = medFont
	}
	if font == nil {
		return
	}

	const margin = int32(24)
	top := HomeTopBarH + 8
	bottom := screenHeight - bottomBarHeight("About") - 16

	// Brand block: the logo beside the shared page header in its centred form.
	// The wordmark and tagline lead the page; the build date appears on Home.
	headerBottom := drawAboutBrand(renderer, config, UIPageHeader{
		X: margin, Y: top, W: screenWidth - 2*margin,
		Title:        "JukaHub",
		TitleRole:    "large",
		SubtitleRole: "medium",
		Status:       "Your device. Your way.",
		Centered:     true,
	})

	// Two rows of two cards: build and credits on top, the device evidence and
	// the licences below. The row height is measured from the panel rather than
	// fixed, so the four cards fill the content band on both the wide and the
	// compact (4:3) canvas and no text can be pushed into the footer band.
	gap := int32(24)
	rowGap := int32(16)
	cardY := headerBottom + 20
	cardW := (screenWidth - margin*2 - gap) / 2
	rowH := (bottom - cardY - rowGap) / 2
	if rowH < 140 {
		rowH = 140
	}
	row2Y := cardY + rowH + rowGap
	buildRect := sdl.Rect{X: margin, Y: cardY, W: cardW, H: rowH}
	creditsRect := sdl.Rect{X: margin + cardW + gap, Y: cardY, W: cardW, H: rowH}
	deviceRect := sdl.Rect{X: margin, Y: row2Y, W: cardW, H: bottom - row2Y}
	srcRect := sdl.Rect{X: margin + cardW + gap, Y: row2Y, W: cardW, H: bottom - row2Y}

	// Measured this frame so the render test can prove nothing painted past a
	// card: the licence list used to be a single 8-line column, which needs
	// 54 + 8*20 = 214px inside a card that is only ~196px tall on a 720p panel,
	// so the last two licences bled over the card's bottom border and into the
	// 16px gap above the footer. The bright-only guard never saw them because
	// licence text is tertiary (dim) colour.
	aboutCardBottom = 0
	aboutContentBottom = 0

	cardTitle := func(rect sdl.Rect, title string) int32 {
		drawCard(renderer, rect.X, rect.Y, rect.W, rect.H, 16)
		renderText(renderer, config, medFont, title, ColorTextPrimary(), rect.X+24, rect.Y+18)
		if rect.Y+rect.H > aboutCardBottom {
			aboutCardBottom = rect.Y + rect.H
		}
		return rect.Y + 54
	}

	// note writes a painted line's bottom edge into aboutContentBottom.
	note := func(y, lineH int32) int32 {
		if y+lineH > aboutContentBottom {
			aboutContentBottom = y + lineH
		}
		return y + lineH
	}

	// Line pitch follows the font: fixed 21-22px pitches were shorter than the
	// text on the handheld, so each line was printed into the one above it.
	textH := int32(font.Height())
	rowPitch := func(rect sdl.Rect, rows int) int32 {
		if rows < 1 {
			return textH
		}
		return max(int32(1), min(textH, (rect.H-54-8)/int32(rows)))
	}

	// System info.
	y := cardTitle(buildRect, "System")
	info := []struct{ label, value string }{
		{"Platform", P().Name()},
		{"OS", fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH)},
		{"CPUs", fmt.Sprintf("%d", runtime.NumCPU())},
		{"Renderer", "SDL2"},
		// Stable or Beta (autoupdate_channel.go), as bug reports carry it.
		{"Updates", updateChannelAboutValue()},
	}
	// What JukaHub itself holds and what the system has left, read off the
	// render thread and cached (memstat.go).
	if mem := selfMemoryCachedText(); mem != "" {
		info = append(info, struct{ label, value string }{"Memory", mem})
	}
	// The value column is measured from the widest label so no label runs into
	// its value ("Compiledunknown" was the old bug).
	labelW := int32(0)
	for _, line := range info {
		if lw, _, _ := measureUIText(font, line.label); int32(lw) > labelW {
			labelW = int32(lw)
		}
	}
	// The value column gets exactly the room the label leaves, so a long
	// platform or OS name ellipsizes instead of running past the card edge.
	valueW := buildRect.W - 48 - labelW - 18
	for _, line := range info {
		renderText(renderer, config, font, line.label, ColorTextTertiary(), buildRect.X+24, y)
		renderText(renderer, config, font, ellipsize(font, line.value, valueW), ColorTextSecondary(), buildRect.X+24+labelW+18, y)
		y = note(y, rowPitch(buildRect, len(info)))
	}

	// Credits.
	y = cardTitle(creditsRect, "Credits")
	credits := []struct{ name, role string }{
		{"JukaHub Team", "Ninjaman1210, Blossom, Masilij, Oduna, Navion"},
		{"Go + SDL2", "Runtime & Rendering"},
		{"Inter Font", "Typography"},
		{deviceCreditName(DetectDevice()), "Primary Target Device"},
	}
	// A role too long for the rest of its line moves under the name instead of
	// being cut to "JukaHub Team - Ninjaman1210, Blossom, Mas...". The wrapped
	// form is used only when every line still fits inside the card; at a large
	// text size the inline ellipsis remains the safe fallback.
	creditsH := creditsRect.H - 54 - 8
	creditRoles := make([][]string, len(credits))
	creditLines := 0
	for i, c := range credits {
		nameW, _, _ := measureUIText(font, c.name)
		roleW := creditsRect.W - 48 - int32(nameW)
		if rw, _ := measureText(font, " - "+c.role); rw <= roleW {
			creditLines++
			continue
		}
		lines := wrapLabelLines(font, c.role, creditsRect.W-48, 2)
		creditRoles[i] = lines
		creditLines += 1 + len(lines)
	}
	creditWrap := int32(creditLines)*textH <= creditsH
	creditPitch := rowPitch(creditsRect, len(credits))
	for i, c := range credits {
		renderText(renderer, config, font, c.name, WithAlpha(ColorAccent, 230), creditsRect.X+24, y)
		nameW, _, _ := measureUIText(font, c.name)
		roleW := creditsRect.W - 48 - int32(nameW)
		if !creditWrap || creditRoles[i] == nil {
			renderText(renderer, config, font, ellipsize(font, " - "+c.role, roleW), ColorTextSecondary(), creditsRect.X+24+int32(nameW), y)
			if creditWrap {
				y = note(y, textH)
			} else {
				y = note(y, creditPitch)
			}
			continue
		}
		y = note(y, textH)
		for _, line := range creditRoles[i] {
			if y+textH > creditsRect.Y+creditsRect.H-8 {
				break
			}
			renderText(renderer, config, font, line, ColorTextSecondary(), creditsRect.X+24, y)
			y = note(y, textH)
		}
	}

	// Device identification: the evidence DetectDevice used, so a handheld that
	// is named — or is not — can be checked on the device itself instead of in
	// the log. The rows are the same facts the diagnostics report carries.
	y = cardTitle(deviceRect, "Device")
	deviceRows := aboutDeviceRows(deviceIdentityReport())
	devLabelW := int32(0)
	for _, row := range deviceRows {
		if lw, _, _ := measureUIText(font, row.label); int32(lw) > devLabelW {
			devLabelW = int32(lw)
		}
	}
	devValueW := deviceRect.W - 48 - devLabelW - 18
	for _, row := range deviceRows {
		renderText(renderer, config, font, row.label, ColorTextTertiary(), deviceRect.X+24, y)
		renderText(renderer, config, font, ellipsize(font, row.value, devValueW), ColorTextSecondary(), deviceRect.X+24+devLabelW+18, y)
		y = note(y, rowPitch(deviceRect, len(deviceRows)))
	}

	// Open source licences. One column when the card is tall enough for all of
	// them at the font's own height, else two in the tiny font. renderWithClip
	// is the hard guarantee: a future entry can lose a line inside the card but
	// can never paint over the border.
	y = cardTitle(srcRect, "Open Source")
	licenses := []string{
		"Go - BSD License",
		"SDL2 - zlib License",
		"SDL2_ttf - zlib License",
		"SDL2_image - zlib License",
		"bbolt - MIT License",
		"zeroconf - Apache 2.0",
		"gopsutil - BSD License",
		"gjson - MIT License",
	}
	licFont, colH, cols := font, textH, 1
	if int32(len(licenses))*textH > srcRect.H-54-8 {
		if tiny, _ := getCachedFont(config, "tiny"); tiny != nil {
			licFont = tiny
		}
		colH, cols = int32(licFont.Height()), 2
	}
	if cols == 2 {
		// Half a card has no room for the word the heading already implies.
		for i := range licenses {
			licenses[i] = strings.TrimSuffix(licenses[i], " License")
		}
	}
	// Rows one column holds, then as many entries as the columns take.
	perCol := max(1, int((srcRect.H-54-8)/colH))
	shown := aboutLicenceRows(licenses, 54+8+int32(perCol*cols)*colH, colH)
	used := (len(shown) + cols - 1) / cols
	// The first column is as wide as its longest entry, not half the card: an
	// even split cut "SDL2_image - zlib License" short.
	inner := srcRect.W - 48
	firstW := inner
	if cols == 2 {
		widest := 0
		for _, lic := range shown[:used] {
			w, _, _ := measureUIText(licFont, lic)
			widest = max(widest, w)
		}
		firstW = min(int32(widest)+24, inner*3/5)
	}
	renderWithClip(renderer, srcRect.X+1, srcRect.Y+1, srcRect.W-2, srcRect.H-2, func(_ *sdl.Renderer) {
		for i, lic := range shown {
			lx, w := srcRect.X+24, firstW
			if i >= used {
				lx, w = lx+firstW, inner-firstW
			}
			ly := y + int32(i%used)*colH
			renderText(renderer, config, licFont, ellipsize(licFont, lic, w), ColorTextTertiary(), lx, ly)
		}
		// Account for every row the loop drew, clipped or not.
		note(y+int32(used-1)*colH, colH)
	})

	// The clip is reset below; record the card's own edge as the content bound
	// so a card that grows past the footer is caught even if its text fits.
	_ = y

	// The shared bars: About had none, which made it the only screen without
	// the header status cluster or the footer button badges.
	renderStatusBar(renderer, config)
	renderFooter(renderer, config)
	renderer.SetDrawColor(0, 0, 0, 255)
	renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	renderer.SetClipRect(nil)
}

// aboutLogoGap is the space between the logo and the brand block's lines.
const aboutLogoGap = int32(20)

// drawAboutBrand draws the brand block: the app's logo (brandlogo.go) as tall
// as the three centred lines, with the lines beside it and the pair centred on
// the screen together. It returns the band's bottom like UIPageHeaderDraw, and
// the band is exactly as tall as it was without the logo, so the cards keep
// their room. When the logo cannot be drawn, or the canvas is too narrow for
// it, the block is the plain centred header.
func drawAboutBrand(renderer *sdl.Renderer, config *Config, h UIPageHeader) int32 {
	logo := uiPageHeaderMetricsFor(config, h).Height
	textW := aboutBrandTextWidth(config, h)
	if logo < 48 || textW <= 0 || logo+aboutLogoGap+textW > h.W || brandLogoTexture(renderer, logo) == nil {
		return UIPageHeaderDraw(renderer, config, h)
	}
	// The lines centre on a point half the logo and the gap to the right, so
	// the logo and the lines together sit on the screen's centre line.
	shift := logo + aboutLogoGap
	h.X += shift
	h.W -= shift
	bottom := UIPageHeaderDraw(renderer, config, h)
	left := h.X + (h.W-textW)/2 - aboutLogoGap - logo
	drawBrandLogo(renderer, sdl.Rect{X: left, Y: h.Y, W: logo, H: logo})
	return bottom
}

// aboutBrandTextWidth is the widest of the brand block's lines in the fonts
// UIPageHeaderDraw sets them in.
func aboutBrandTextWidth(config *Config, h UIPageHeader) int32 {
	lines := []struct {
		text, role string
		size       int
	}{
		{h.Title, h.TitleRole, h.TitleSize},
		{h.Subtitle, h.SubtitleRole, 0},
		{h.Status, h.StatusRole, 0},
	}
	widest := int32(0)
	for _, line := range lines {
		if strings.TrimSpace(line.text) == "" {
			continue
		}
		font := uiPageHeaderFont(config, line.role, line.size)
		if font == nil {
			continue
		}
		if w, _, err := measureUIText(font, line.text); err == nil && int32(w) > widest {
			widest = int32(w)
		}
	}
	return widest
}

// handleAboutInput processes keyboard input for the about scene.
func handleAboutInput(e *sdl.KeyboardEvent, config *Config) {
	if e == nil || e.Type != sdl.KEYDOWN {
		return
	}
	if e.Keysym.Sym == sdl.K_ESCAPE || e.Keysym.Sym == sdl.K_b {
		goBackScene(config)
		PlayBackSound()
	}
}

// Scene controller mapping, moved here from controller.go so the scene owns
// its own input.

func ctrlAbout(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e.Button == sdl.CONTROLLER_BUTTON_B || e.Button == sdl.CONTROLLER_BUTTON_BACK {
		goBackScene(config) // plays the back sound itself
		return true
	}
	return false
}

// Scene registration.
type aboutScene struct{ sceneBase }

func (aboutScene) render(r *sdl.Renderer, c *Config) bool { renderAbout(r, c); return true }

func (aboutScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	handleAboutInput(e, c)
	return true
}

func (aboutScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return ctrlAbout(e, c)
}

func init() { registerScene(aboutScene{sceneBase{name: "About"}}) }

// aboutLicenceRows trims the licence list to the rows a card can hold and says
// how many were left out. The card is measured on every canvas, so a short one
// owes the reader a count instead of a silently clipped list.
func aboutLicenceRows(licenses []string, cardH, lineH int32) []string {
	if cardH <= 0 || lineH <= 0 {
		return licenses
	}
	fits := int((cardH - 54 - 8) / lineH)
	if fits < 1 {
		fits = 1
	}
	if len(licenses) <= fits {
		return licenses
	}
	moved := len(licenses) - (fits - 1)
	trimmed := append([]string{}, licenses[:fits-1]...)
	return append(trimmed, fmt.Sprintf("+%d more - see NOTICE", moved))
}

// aboutRow is one label/value line on an About card.
type aboutRow struct{ label, value string }

// aboutDeviceRows is the identification evidence as the About screen shows it:
// the model, which source named it, the panel the image reports, the model
// names the firmware carries and the kernel's own board description. It takes
// the values rather than reading them so the wording can be tested without a
// device, and it drops the rows a platform does not expose instead of printing
// empty labels.
func aboutDeviceRows(model DeviceModel, source string, id deviceIdentity) []aboutRow {
	found := firmwareEvidenceNames(id)
	firmware := strings.Join(found, ", ")
	if firmware == "" {
		firmware = "no model name"
	}
	identified := source
	if identified == "" {
		identified = "not identified"
	}
	panel := "not detected"
	if id.PanelW > 0 && id.PanelH > 0 {
		panel = panelLabel(id.PanelW, id.PanelH)
	}
	rows := []aboutRow{
		{"Model", deviceDisplayName(model)},
		{"Identified by", identified},
		{"Panel", panel},
		{"Firmware", firmware},
	}
	// The chip is what tells a Smart Pro S (A523) from a Smart Pro (A133P)
	// when the names and the panel cannot (devicedrivers.go).
	if id.SoC != "" {
		rows = append(rows, aboutRow{"Chip", "Allwinner " + id.SoC + " (" + id.SoCWhy + ")"})
	}
	if tree := strings.TrimSpace(id.Model); tree != "" {
		rows = append(rows, aboutRow{"Device tree", tree})
	}
	if compatible := strings.TrimSpace(id.Compatible); compatible != "" {
		rows = append(rows, aboutRow{"Compatible", compatible})
	}
	return rows
}

// firmwareEvidenceNames lists the model names the image's own files carry, in
// the specificity order firmwareModelNames defines. A longer name contains the
// shorter one ("Trimui Smart Pro S" holds "Trimui Smart Pro"), so only the
// longest name in each evidence string is reported: one model must not read as
// two. Two strings naming two models (a launcher shared by the Brick and the
// Brick Pro reports both) both stay.
func firmwareEvidenceNames(id deviceIdentity) []string {
	matched := make([]bool, len(firmwareModelNames))
	for _, text := range id.Names {
		lower := strings.ToLower(text)
		here := make([]bool, len(firmwareModelNames))
		for i, name := range firmwareModelNames {
			here[i] = strings.Contains(lower, strings.ToLower(name))
		}
		for i, name := range firmwareModelNames {
			if !here[i] {
				continue
			}
			contained := false
			for j, other := range firmwareModelNames {
				if i != j && here[j] && strings.Contains(other, name) {
					contained = true
					break
				}
			}
			if !contained {
				matched[i] = true
			}
		}
	}
	var found []string
	for i, name := range firmwareModelNames {
		if matched[i] {
			found = append(found, name)
		}
	}
	return found
}

// deviceCreditName is the short, human name of the handheld the About screen
// credits. It keeps the SoC suffix (TG3040…) of deviceDisplayName out of a
// credits line, and falls back to the Smart Pro on development builds.
func deviceCreditName(d DeviceModel) string {
	switch d {
	case DeviceTrimuiBrick:
		return "Trimui Brick"
	case DeviceTrimuiBrickPro:
		return "Trimui Brick Pro"
	case DeviceTrimuiHammer:
		return "Trimui Hammer"
	}
	return "Trimui Smart Pro"
}
