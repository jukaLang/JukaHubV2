package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxDrawDesktopWidgets paints a compact strip of Home-style info widgets on
// the desktop: the date, the battery and, when a forecast is ready, today's
// weather. The time stays on the top bar and the shelf, so the strip does not
// repeat it. It is a read-only surface; the full widgets live on Home.
func jlxDrawDesktopWidgets(r *sdl.Renderer, config *Config, L jlxPalette, area sdl.Rect, hintH int32) {
	if r == nil {
		return
	}
	// The tray clock's month card is modal and, on a small screen at a large
	// text size, it reaches this corner: the strip steps aside while it is up.
	if jlx.clockOpen {
		return
	}
	m := jlxM()

	type row struct {
		icon string
		text string
	}
	var rows []row

	tray := jlxTrayNow(config)
	if tray.date != "" {
		rows = append(rows, row{icon: "calendar", text: tray.date})
	}
	if pct, charging := jlxBatteryNow(); pct >= 0 {
		text := fmt.Sprintf("%d%%", pct)
		if charging {
			// The whole line is drawn as written, so the word is translated
			// here rather than by the draw call.
			text += "  " + uiT("charging")
		}
		rows = append(rows, row{icon: "battery", text: text})
	}
	if weatherEnabledFor(config) {
		desc, temps := ambientWeather(config)
		// "Weather" is the placeholder before the first forecast arrives.
		// Leave the row out until there is real weather to show.
		if strings.TrimSpace(desc) != "" && desc != "Weather" {
			text := desc
			if strings.TrimSpace(temps) != "" {
				text += "  " + temps
			}
			rows = append(rows, row{icon: saverDockWeatherIcon(time.Now()), text: text})
		}
	}

	if len(rows) == 0 {
		return
	}

	panelW := jlxS(220)
	panelH := m.pad*2 + int32(len(rows))*(m.lineH[jlxRoleLabel]+m.gap) - m.gap
	if panelH < m.rowH {
		panelH = m.rowH
	}
	panel := sdl.Rect{X: area.X + area.W - m.pad - panelW, Y: area.Y + m.pad, W: panelW, H: panelH}
	jlxPanel(r, panel, m.radius, L.surface, L.border)
	// The strip is read-only but still covers any desktop icon behind it: a
	// click on it must not reach through to that icon.
	jlxAddHit("desk:widgets", panel, false, nil)

	y := panel.Y + m.pad
	for _, rw := range rows {
		iconRect := sdl.Rect{X: panel.X + m.pad, Y: y + (m.lineH[jlxRoleLabel]-m.icon)/2, W: m.icon, H: m.icon}
		iconDraw(r, rw.icon, iconRect, L.accent)
		textX := panel.X + m.pad + m.icon + m.gap
		room := panel.X + panel.W - m.pad - textX
		jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", rw.text, room), L.ink, textX, y)
		y += m.lineH[jlxRoleLabel] + m.gap
	}
}
