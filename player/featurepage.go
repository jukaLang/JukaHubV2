package main

// featurepage.go — the shared modern page for the feature screens injected by
// features_scenes.go and featureshub.go.
//
// Those screens used to draw their title as a raw legacy label and their state
// as a column of plain sentences, then a grid of buttons under it. On the
// light theme the label's white shadow doubled the title, and the page looked
// like a debug print next to the rest of the shell. The config elements stay
// in place — the generic input code still walks them, so the D-pad, mouse and
// triggers keep working — but this module draws the frame, a summary card and
// the action buttons in the shell's glass style instead.

import (
	"fmt"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// featurePageInfo is the page chrome (title, supporting line and glyph) for a
// generated feature screen. The glyph names come from icondefs.go.
type featurePageInfo struct {
	title    string
	subtitle string
	glyph    string
}

var featurePageInfos = map[string]featurePageInfo{
	"SaveStateBrowser":  {"Save-state browser", "Saved states on this card, ready to load", "backup"},
	"NetplayLobby":      {"Netplay lobby", "Rooms on your network and online", "network"},
	"OfflineCache":      {"Offline cache", "Artwork saved for when the network is away", "cloud"},
	"AccessibilityPack": {"Accessibility pack", "One-handed play, contrast, text size and screen reader", "user"},
	"ParentalProfiles":  {"Parental profiles", "Daily play limits for each profile", "lock"},
	"PerfProfiles":      {"Performance profiles", "Per-game governor, resolution and VSync", "speed"},
	"ROMOrganizer":      {"ROM organizer", "Find duplicate games and join multi-disc sets", "rom"},
	"SDGuardrail":       {"SD-card health", "Free space and warning signs on the card", "disk"},
	"ThermalScheduler":  {"Thermal scheduling", "Pause heavy work when the handheld runs hot", "thermometer"},
	"ResumeAnywhere":    {"Resume anywhere", "Pick up the last game on another handheld", "continue"},
	"FeaturesHub":       {"JukaHub features", "Every extra tool in one place", "tools"},
}

type featurePageModule struct{ sceneBase }

func (m featurePageModule) render(renderer *sdl.Renderer, config *Config) bool {
	return renderFeaturePage(renderer, config, m.name)
}

func init() {
	for name := range featurePageInfos {
		registerScene(featurePageModule{sceneBase{name: name}})
	}
}

// featurePageRow is one line of the summary card: a "Label: Value" pair, or a
// full-width message when the line carries no colon.
type featurePageRow struct {
	label string
	value string
}

func featurePageRowFrom(text string) featurePageRow {
	// Split on ": ", never a bare colon: a Windows path in the label
	// ("C:\\Games\\x.zip: performance profile") must stay in one piece.
	if idx := strings.Index(text, ": "); idx >= 0 {
		label := strings.TrimSpace(text[:idx])
		value := strings.TrimSpace(text[idx+2:])
		if label != "" {
			switch value {
			case "":
				value = "None"
			case "true":
				// Go's %v bool read as debug output on the summary card.
				value = "On"
			case "false":
				value = "Off"
			}
			return featurePageRow{label: label, value: value}
		}
	}
	// The caller trims the label, so an empty value arrives as "SD findings:".
	// Say "None" there; a plain sentence ("No findings") keeps no value.
	trimmed := strings.TrimSpace(text)
	if label, empty := strings.CutSuffix(trimmed, ":"); empty {
		return featurePageRow{label: label, value: "None"}
	}
	return featurePageRow{label: trimmed}
}

// renderFeaturePage draws one generated feature screen: the shared page header,
// the state in a glass summary card on the right and the action buttons on the
// left. The buttons are still the scene's own config elements, drawn at their
// live rects so mouse hit testing and focus navigation stay aligned.
func renderFeaturePage(renderer *sdl.Renderer, config *Config, name string) bool {
	if renderer == nil || config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return false
	}
	scene := config.Scenes[currentSceneIndex]
	info, ok := featurePageInfos[name]
	if !ok || scene.Name != name {
		return false
	}
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return false
	}

	frame := tbxBeginFrame(renderer, config, tbxHeader(info.title, info.subtitle, info.glyph, "", ColorTextTertiary()))
	body := frame.bodyRect()

	var rows []featurePageRow
	firstButtonY := int32(-1)
	firstButtonX := int32(0)
	buttonCount := 0
	for _, el := range scene.Elements {
		switch el.Type {
		case "label":
			// The "big" label is the legacy page title the header replaces.
			if strings.EqualFold(strings.TrimSpace(el.Font), "big") {
				continue
			}
			if t := strings.TrimSpace(el.Text); t != "" {
				rows = append(rows, featurePageRowFrom(t))
			}
		case "button":
			if firstButtonY < 0 {
				firstButtonY, firstButtonX = el.Y, el.X
			}
			buttonCount++
		}
	}
	if firstButtonY < 0 {
		firstButtonY = body.Y + scaleY(32, screenHeight)
		firstButtonX = body.X
	}

	// Match the right-hand card to the left button grid: same top edge, same
	// outer margin on the right as the shell's pages.
	margin := scaleX(homeSideMargin, screenWidth)
	cardW := scaleX(588, screenWidth)
	cardX := screenWidth - margin - cardW
	cardTop := firstButtonY

	// Section captions sit just above each column, like the shell's other pages.
	captionY := cardTop - fonts.tinyH - scaleY(8, screenHeight)
	if captionY < body.Y {
		captionY = body.Y
	}
	if buttonCount > 0 {
		drawGlassText(renderer, config, fonts.tiny, "ACTIONS", ColorTextSecondary(), firstButtonX, captionY)
	}

	if len(rows) > 0 {
		drawGlassText(renderer, config, fonts.tiny, "SUMMARY", ColorTextSecondary(), cardX+scaleX(4, screenWidth), captionY)
		rowH := fonts.bodyH + scaleY(14, screenHeight)
		padY := scaleY(14, screenHeight)
		shown := rows
		more := 0
		if avail := body.Y + body.H - cardTop - 2*padY; avail > 0 && rowH > 0 {
			if maxRows := int(avail / rowH); maxRows > 0 && len(rows) > maxRows {
				// Keep one row for the "… and N more" line so a long list
				// never loses entries without saying so.
				keep := maxRows - 1
				if keep < 0 {
					keep = 0
				}
				shown = rows[:keep]
				more = len(rows) - keep
			}
		}
		rowsShown := len(shown)
		if more > 0 {
			rowsShown++
		}
		cardH := int32(rowsShown)*rowH + 2*padY
		card := sdl.Rect{X: cardX, Y: cardTop, W: cardW, H: cardH}
		drawGlassSurface(renderer, card, scaleX(20, screenWidth), glassState{})
		innerPad := scaleX(20, screenWidth)
		rowY := card.Y + padY
		for i, row := range shown {
			if i > 0 {
				fillRoundedRect(renderer, card.X+innerPad, rowY, card.W-2*innerPad, 1, 0,
					WithAlpha(ColorTextTertiary(), 45))
			}
			textY := rowY + (rowH-fonts.bodyH)/2
			if row.value == "" {
				text := ellipsize(fonts.body, row.label, card.W-2*innerPad)
				drawGlassText(renderer, config, fonts.body, text, ColorTextPrimary(), card.X+innerPad, textY)
			} else {
				maxLabelW := card.W * 46 / 100
				label := ellipsize(fonts.body, row.label, maxLabelW)
				lw, _ := measureText(fonts.body, label)
				value := ellipsize(fonts.body, row.value, card.W-2*innerPad-lw-scaleX(16, screenWidth))
				vw, _ := measureText(fonts.body, value)
				drawGlassText(renderer, config, fonts.body, label, ColorTextSecondary(), card.X+innerPad, textY)
				drawGlassText(renderer, config, fonts.body, value, ColorTextPrimary(),
					card.X+card.W-innerPad-int32(vw), textY)
			}
			rowY += rowH
		}
		if more > 0 {
			if len(shown) > 0 {
				fillRoundedRect(renderer, card.X+innerPad, rowY, card.W-2*innerPad, 1, 0,
					WithAlpha(ColorTextTertiary(), 45))
			}
			text := ellipsize(fonts.body, fmt.Sprintf("… and %d more", more), card.W-2*innerPad)
			drawGlassText(renderer, config, fonts.body, text, ColorTextSecondary(),
				card.X+innerPad, rowY+(rowH-fonts.bodyH)/2)
		}
	}

	// Action buttons reuse the shell's glass button so focus, hover and press
	// look the same as on every other screen.
	for i, el := range scene.Elements {
		if el.Type != "button" {
			continue
		}
		renderButtonElement(renderer, config, el, i,
			i == selectedButtonIndex, i == hoveredButtonIndex, hoverAnimProgress, i == pressedButtonIndex)
	}

	tbxEndFrame(renderer, config)
	return true
}
