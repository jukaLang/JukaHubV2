package main

// weather_popover.go — the "Local weather" panel behind the top-bar weather
// chip. The status cluster already showed today's high/low, but the numbers
// were plain text with no way to see the rest of the forecast. The chip now
// opens this card from both the home header and every scene status bar.

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

var (
	weatherPopoverOpen bool
	weatherStatusRect  sdl.Rect

	// weatherPopoverFetching is true while the card's own refresh is running,
	// so the empty state can say "fetching" instead of "unavailable" for the
	// few seconds the request takes.
	weatherPopoverFetchingMu sync.Mutex
	weatherPopoverFetching   bool
)

func setWeatherPopoverFetching(v bool) {
	weatherPopoverFetchingMu.Lock()
	weatherPopoverFetching = v
	weatherPopoverFetchingMu.Unlock()
}

func weatherPopoverIsFetching() bool {
	weatherPopoverFetchingMu.Lock()
	defer weatherPopoverFetchingMu.Unlock()
	return weatherPopoverFetching
}

const (
	weatherPanelW = int32(500)
	weatherRowGap = int32(6)
)

// isWeatherStatusPart recognises the hi/lo chip produced by
// headerStatusParts. Network SSIDs and the clock cannot match the "12C / 8C"
// shape, so the chip remains unambiguous without changing its visible text.
func isWeatherStatusPart(s string) bool {
	parts := strings.Split(strings.TrimSpace(s), " / ")
	if len(parts) != 2 {
		return false
	}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		p = strings.TrimSuffix(p, "C")
		p = strings.TrimSuffix(p, "F")
		p = strings.TrimSpace(p)
		p = strings.TrimPrefix(p, "-")
		if p == "" {
			return false
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

// weatherPopoverRect anchors the card below the weather chip. The card is
// clamped to the viewport so a narrow screen or a long SSID cannot push it off
// the edge.
func weatherPopoverRect(config *Config) sdl.Rect {
	w := weatherPanelW
	if w > screenWidth-32 {
		w = screenWidth - 32
	}
	wxMutex.Lock()
	days := len(weatherDaily)
	ready := weatherReady
	wxMutex.Unlock()

	font, _ := getCachedFont(config, "small")
	lineH := int32(22)
	if font != nil {
		lineH = int32(font.Height()) + weatherRowGap
	}
	h := int32(190)
	if ready && days > 0 {
		h = 52 + int32(days)*lineH + 10
	}

	x := screenWidth - 32 - w
	if weatherStatusRect.W > 0 {
		x = weatherStatusRect.X + weatherStatusRect.W/2 - w/2
	}
	if x < 16 {
		x = 16
	}
	if x+w > screenWidth-16 {
		x = screenWidth - 16 - w
	}
	y := HomeTopBarH + 8
	if y+h > screenHeight-16 {
		h = screenHeight - 16 - y
	}
	return sdl.Rect{X: x, Y: y, W: w, H: h}
}

// toggleWeatherPopover opens or closes the forecast. Like the calendar and the
// notification center it is exclusive with the other top-bar overlays.
func toggleWeatherPopover() {
	weatherPopoverOpen = !weatherPopoverOpen
	if weatherPopoverOpen {
		trophyEvent(tkWeather)
		homeCalendarOpen = false
		tb.startOpen = false
		nc.open = false
		dismissVolumePopover()
		dismissBrightnessPopover()
		dismissBatteryPopover()
		// Opening the card is the moment the user is asking for the
		// forecast, so refresh a missing or stale one instead of showing the
		// "unavailable" state until the next 10-minute tick.
		wxMutex.Lock()
		stale := !weatherReady || len(weatherDaily) == 0
		wxMutex.Unlock()
		// With the Settings switch off there is nothing to fetch: the card
		// says where to turn it on instead (renderWeatherPopover).
		if stale && weatherIsEnabled() {
			setWeatherPopoverFetching(true)
			go func() {
				defer setWeatherPopoverFetching(false)
				fetchWeatherOnce()
			}()
		}
	}
}

func dismissWeatherPopover() {
	weatherPopoverOpen = false
}

// ctrlWeatherPopover keeps the floating card modal for controller users: no
// D-pad event may reach the scene underneath, and A/B/Start close it.
func ctrlWeatherPopover(e *sdl.ControllerButtonEvent) bool {
	if e != nil {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_A, sdl.CONTROLLER_BUTTON_B,
			sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
			dismissWeatherPopover()
			PlayBackSound()
		}
	}
	return true
}

// weatherPopoverClick consumes clicks while the forecast is open: clicks on the
// card stay inside it, any other click dismisses it without activating the
// scene underneath.
func weatherPopoverClick(mx, my int32, config *Config) bool {
	if !weatherPopoverOpen {
		return false
	}
	if pointInRect(mx, my, weatherPopoverRect(config)) {
		return true
	}
	dismissWeatherPopover()
	return true
}

// weatherWeekEffect draws one compact, animated condition mark for a forecast
// day. It is only called while the weekly card is open, so rain, snow and sun
// effects never keep the full-screen background awake.
func weatherWeekEffect(renderer *sdl.Renderer, rect sdl.Rect, day WeatherDay, tick uint64, animate bool) {
	if renderer == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	kind := "cloud"
	tempColor := weatherTemperatureTint(day.TMax)
	color := tempColor
	switch {
	case day.Code == 0:
		kind = "sun"
	case day.Code == 1 || day.Code == 2:
		kind = "partly"
	case day.Code >= 45 && day.Code <= 48:
		kind, color = "fog", FocusInk(sdl.Color{R: 166, G: 190, B: 213, A: 255})
	case day.Code >= 51 && day.Code <= 67 || day.Code >= 80 && day.Code <= 82:
		kind, color = "rain", FocusInk(sdl.Color{R: 103, G: 181, B: 248, A: 255})
	case day.Code >= 71 && day.Code <= 77 || day.Code == 85 || day.Code == 86:
		kind, color = "snow", FocusInk(sdl.Color{R: 162, G: 222, B: 255, A: 255})
	case day.Code >= 95:
		kind, color = "storm", FocusInk(sdl.Color{R: 185, G: 158, B: 255, A: 255})
	}

	size := min(rect.W, rect.H)
	base := sdl.Rect{X: rect.X + (rect.W-size)/2, Y: rect.Y + (rect.H-size)/2, W: size, H: size}
	oldR, oldG, oldB, oldA, _ := renderer.GetDrawColor()
	switch kind {
	case "sun":
		var pulse int32
		if animate {
			pulse = int32((math.Sin(float64(tick%1800)/1800*2*math.Pi) + 1) * 1.5)
		}
		sun := base
		sun.X -= pulse / 2
		sun.Y -= pulse / 2
		sun.W += pulse
		sun.H += pulse
		drawHomeGlyphTinted(renderer, "sun", sun, color)
	case "partly":
		sun := sdl.Rect{X: base.X, Y: base.Y, W: size * 3 / 4, H: size * 3 / 4}
		drawHomeGlyphTinted(renderer, "sun", sun, weatherTemperatureTint(day.TMax))
		cloud := sdl.Rect{X: base.X + size/4, Y: base.Y + size/4, W: size * 3 / 4, H: size * 3 / 4}
		drawHomeGlyphTinted(renderer, "cloud", cloud, color)
	case "fog":
		drawHomeGlyphTinted(renderer, "cloud", base, color)
		_ = renderer.SetDrawColor(color.R, color.G, color.B, 190)
		for i := int32(0); i < 2; i++ {
			y := rect.Y + rect.H*2/3 + i*3
			shift := int32(0)
			if animate {
				phase := float64(tick%2200)/2200*2*math.Pi + float64(i)*math.Pi
				shift = int32(math.Round(math.Sin(phase) * 2))
			}
			_ = renderer.DrawLine(rect.X+size/4+shift, y, rect.X+size*3/4+shift, y)
		}
	case "rain", "snow", "storm":
		drawHomeGlyphTinted(renderer, "cloud", base, color)
		if kind == "storm" {
			if animate && tick%900 < 260 {
				bolt := sdl.Rect{X: base.X + size/3, Y: base.Y + size/2, W: size / 3, H: size / 2}
				drawHomeGlyphTinted(renderer, "bolt", bolt, FocusInk(sdl.Color{R: 255, G: 221, B: 120, A: 255}))
			}
		} else {
			_ = renderer.SetDrawColor(color.R, color.G, color.B, 255)
			for i := int32(0); i < 3; i++ {
				x := rect.X + size/4 + i*size/4
				offset := int32((tick/90 + uint64(i*3)) % 7)
				y := rect.Y + rect.H - 7 + offset
				if y > rect.Y+rect.H-3 {
					y = rect.Y + rect.H - 7
				}
				if kind == "snow" {
					_ = renderer.DrawLine(x-2, y, x+2, y)
					_ = renderer.DrawLine(x, y-2, x, y+2)
				} else {
					_ = renderer.DrawLine(x, y, x-1, y+3)
				}
			}
		}
	default:
		drift := int32(0)
		if animate {
			drift = int32(math.Round(math.Sin(float64(tick%2600)/2600*2*math.Pi) * 2))
		}
		base.X += drift
		drawHomeGlyphTinted(renderer, "cloud", base, color)
	}
	_ = renderer.SetDrawColor(tempColor.R, tempColor.G, tempColor.B, tempColor.A)
	tempMark := sdl.Rect{X: rect.X + (rect.W-size)/2 + size/4, Y: rect.Y + rect.H - 2, W: size / 2, H: 2}
	_ = renderer.FillRect(&tempMark)
	_ = renderer.SetDrawColor(oldR, oldG, oldB, oldA)
}

// weatherTemperatureTint gives each day's condition mark a compact cold-to-hot
// cue while the printed temperatures retain their normal text contrast. The
// marks are lifted to 3:1 as well, so the cue still reads on a light theme.
func weatherTemperatureTint(celsius float64) sdl.Color {
	switch {
	case celsius < 0:
		return FocusInk(sdl.Color{R: 112, G: 177, B: 255, A: 255})
	case celsius < 12:
		return FocusInk(sdl.Color{R: 105, G: 211, B: 218, A: 255})
	case celsius < 22:
		return FocusInk(sdl.Color{R: 145, G: 219, B: 159, A: 255})
	case celsius < 30:
		return FocusInk(sdl.Color{R: 255, G: 199, B: 111, A: 255})
	default:
		return FocusInk(sdl.Color{R: 255, G: 137, B: 115, A: 255})
	}
}

// renderWeatherPopover draws the local forecast card. It is called by the
// shared render loop on every screen, after the scene chrome so it floats
// above the content.
func renderWeatherPopover(renderer *sdl.Renderer, config *Config) {
	if !weatherPopoverOpen || renderer == nil {
		return
	}
	r := weatherPopoverRect(config)
	if r.W <= 0 || r.H <= 0 {
		return
	}

	font, _ := getCachedFont(config, "small")
	medium, _ := getCachedFont(config, "medium")
	if font == nil {
		return
	}
	if medium == nil {
		medium = font
	}

	// A light scrim (the backdrop's navy at a third of the overlay dim) makes
	// the card read as a foreground panel without hiding the scene completely.
	drawOverlayScrimFade(renderer, 0.35)
	drawOverlayCard(renderer, r)

	unit := weatherUnit(config)
	heading := "Local weather · °" + unit
	if place, _ := weatherUsedPlace(); place != "" {
		// The place the forecast is for (weather_location.go): its city, cut
		// to fit the card's width.
		city, _, _ := strings.Cut(place, ",")
		city = strings.TrimSpace(city)
		for city != "" {
			if w, _, _ := measureUIText(medium, city+" · °"+unit); int32(w)+36 <= r.W {
				break
			}
			rs := []rune(city)
			city = strings.TrimSpace(string(rs[:len(rs)-1]))
		}
		if city != "" {
			heading = city + " · °" + unit
		}
	}
	renderText(renderer, config, medium, heading, ColorTextPrimary(), r.X+18, r.Y+14)
	// When the forecast came from the cache, say so instead of pretending it is
	// live: a saved card is useful, a stale one presented as current is not.
	if note := weatherFreshnessNote(time.Now()); note != "" {
		hw, _, _ := measureUIText(medium, heading)
		nw, _, _ := measureUIText(font, note)
		if int32(hw)+int32(nw)+60 <= r.W {
			renderText(renderer, config, font, note, ColorTextTertiary(), r.X+r.W-int32(nw)-18, r.Y+18)
		}
	}

	wxMutex.Lock()
	ready := weatherReady
	days := append([]WeatherDay(nil), weatherDaily...)
	wxMutex.Unlock()

	if !ready || len(days) == 0 {
		title, body := "Weather unavailable", "Connect to the internet, then try again."
		switch {
		case !weatherIsEnabled():
			title, body = "Weather is off", "Turn it on in Settings › General."
		case weatherPopoverIsFetching():
			title, body = "Fetching local weather", "This needs an internet connection."
		}
		UIEmptyState(renderer, config,
			sdl.Rect{X: r.X, Y: r.Y + 52, W: r.W, H: r.H - 52},
			"!", title, body)
		return
	}

	convert := func(c float64) float64 { return weatherTemp(c, unit) }
	lineH := int32(font.Height()) + weatherRowGap
	rowY := r.Y + 52
	tick := sdl.GetTicks64()
	animate := uiMotionEnabled(config)
	// Rows are labelled by their own date. The first row used to be "Today"
	// whatever it was, so a forecast restored from yesterday's cache showed
	// yesterday's weather as today's; days already past are left out.
	today := weatherTodayDate(time.Now())
	for _, d := range days {
		if rowY+lineH > r.Y+r.H-8 {
			break
		}
		if d.Date < today {
			continue
		}
		label := d.Date
		if t, err := time.Parse("2006-01-02", d.Date); err == nil {
			if d.Date == today {
				label = "Today"
			} else {
				label = formatWeekdayShort(t)
			}
		}
		desc := weatherCodeDesc(d.Code)
		line := fmt.Sprintf("%s   %.0f° / %.0f°   %s", label, convert(d.TMax), convert(d.TMin), desc)
		if d.Pop > 0 {
			line += fmt.Sprintf("   %d%% rain", d.Pop)
		}
		col := ColorTextSecondary()
		if d.Date == today {
			col = ColorTextPrimary()
		}
		effectRect := sdl.Rect{X: r.X + 18, Y: rowY, W: 24, H: lineH - 1}
		weatherWeekEffect(renderer, effectRect, d, tick, animate)
		renderText(renderer, config, font, ellipsize(font, line, r.W-66), col, r.X+48, rowY)
		rowY += lineH
	}
}
