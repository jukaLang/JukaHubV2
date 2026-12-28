package main

// emustore_ui.go — drawing and hints for Get Emulators (emustore.go).
//
// The page uses the tool screens' frame (tbxui.go) like Get Homebrew and the
// App Center: the shared header with a live read-out, a compact row of chips
// (platform, search, Update all), a one-line count, then glass rows grouped
// under console headings with Install / Update / Installed / Installing… pills.
// A opens the details sheet, X installs or updates straight from the row.

import (
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// emuStoreHeader is the page bar: count and install state opposite the title.
func emuStoreHeader() UIPageHeader {
	status := ""
	ink := ColorTextTertiary()
	if inst := emuInstallingName(); inst != "" {
		status = "Installing " + emuTileDisplayName(inst) + "…"
		ink = ToastSuccessInk()
	} else if !IsOnline() {
		status = "Offline · browsing"
		ink = ToastWarnInk()
	} else if len(emuStore.offers) > 0 {
		status = pluralizeCount(len(emuStore.offers), "emulator", "emulators")
		if emuStore.installed > 0 {
			status += " · " + strconv.Itoa(emuStore.installed) + " installed"
		}
		if emuStore.updates > 0 {
			status += " · " + pluralizeCount(emuStore.updates, "update", "updates")
			ink = ToastSuccessInk()
		}
	}
	return tbxHeader(emuStoreEntryName, "Emulators and RetroArch cores for your consoles", emuStoreGlyph, status, ink)
}

// emuStoreRender draws the screen.
func emuStoreRender(renderer *sdl.Renderer, config *Config) {
	if emuStore.visit.begin() {
		emuStoreEnter()
	}
	emuStoreRefresh(false)
	if emuInstallingName() != "" {
		// Keep the Installing pill and header read-out moving while a download
		// runs behind the install bar.
		requestFrameEvery(200)
	}
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	frame := tbxBeginFrame(renderer, config, emuStoreHeader())
	body := frame.bodyRect()
	nav := &emuStore.nav
	nav.begin(body.Y, body.H)
	tbxClip(renderer, body)
	top := body.Y - nav.scroll
	y, row := emuStoreDrawChips(renderer, config, fonts, frame, top)
	if emuStore.note != "" {
		renderText(renderer, config, fonts.small, ellipsize(fonts.small, emuStore.note, frame.w),
			ColorTextTertiary(), frame.x, top+y)
	}
	y += fonts.smallH + 12
	nav.extend(y)

	if len(emuStore.view) == 0 {
		title := "No emulators found"
		text := "All emulators and cores are already here, or the search has no match. Clear the search or press L1/R1 to change platform."
		if len(emuStore.offers) == 0 {
			text = "Nothing can be installed here yet. The Emulators page lists installed emulators and other options."
		}
		tbxDrawEmpty(renderer, config, sdl.Rect{X: frame.x, Y: top + y, W: frame.w, H: 200},
			emuStoreGlyph, title, text)
		nav.extend(y + 200)
	} else {
		installing := emuInstallingName()
		lastPlatform := "\x00"
		for i := range emuStore.view {
			o := emuStore.view[i]
			if o.Platform != lastPlatform {
				if lastPlatform != "\x00" {
					y += 10
				}
				tbxDrawSection(renderer, config, o.Platform, "emulator", frame.x, top+y, frame.w)
				y += tbxSectionHeight
				lastPlatform = o.Platform
			}
			rect := sdl.Rect{X: frame.x, Y: y, W: frame.w, H: tbxRowHeight(fonts)}
			screen := rect
			screen.Y += top
			pill, tone := emuStoreOfferPill(o, installing, emuStoreQueueIndex(o.Key))
			tbxDrawRow(renderer, config, fonts, screen, tbxRowSpec{
				icon:     o.Glyph,
				title:    o.Name,
				subtitle: o.Subtitle,
				pill:     pill,
				tone:     tone,
			}, nav.focused("offer:"+o.Key))
			nav.add("offer:"+o.Key, rect, row, false)
			row++
			y += rect.H + 8
		}
	}
	nav.extend(y)
	tbxUnclip(renderer)
	nav.end()
	tbxDrawScrollbar(renderer, frame.x+frame.w+10, body.Y, body.H, nav.contentH, nav.scroll)
	peerEndFrame(renderer, config, emuStoreHints())
}

// emuStoreDrawChips draws the platform, search and Update all chips, wrapping
// if the window is narrow, and returns the y below them and the next row.
func emuStoreDrawChips(renderer *sdl.Renderer, config *Config, fonts tbxFonts, frame tbxFrame, top int32) (int32, int) {
	nav := &emuStore.nav
	x, y, row := frame.x, int32(0), 0
	right := frame.x + frame.w
	chip := func(id, label string, on bool) {
		w := tbxButtonWidth(fonts.small, label, 0)
		if w > frame.w {
			w = frame.w
		}
		if x+w > right && x > frame.x {
			x, y, row = frame.x, y+emuStoreChipH+8, row+1
		}
		if tw, _, err := measureUIText(fonts.small, label); err == nil && int(tw) > int(w-16) {
			label = ellipsize(fonts.small, label, w-16)
		}
		rect := sdl.Rect{X: x, Y: y, W: w, H: emuStoreChipH}
		screen := rect
		screen.Y += top
		tbxDrawButton(renderer, config, fonts.small, screen, label, on, nav.focused(id), false)
		if on {
			drawTabUnderline(renderer, screen)
		}
		nav.add(id, rect, row, false)
		x += w + 8
	}
	platformLabel := "Platform: All"
	if emuStore.platform != "" {
		platformLabel = "Platform: " + emuStore.platform
	}
	chip("platform", platformLabel, emuStore.platform != "")
	chip("search", emuStore.searchLabel, emuStore.query != "")
	if emuStore.updates > 0 {
		chip("updall", "Update all · "+strconv.Itoa(emuStore.updates), true)
	}
	y += emuStoreChipH
	nav.extend(y)
	return y + 12, row + 1
}

// emuStoreHints is the footer for the focused chip or row.
func emuStoreHints() []FooterHint {
	id := emuStore.nav.focus
	hints := []FooterHint{{Button: "D-Pad", Label: "Navigate"}}
	switch {
	case id == "platform":
		hints = append(hints, FooterHint{Button: "A", Label: "Next platform"})
	case id == "search":
		hints = append(hints, FooterHint{Button: "A", Label: "Search"})
		if emuStore.query != "" {
			hints = append(hints, FooterHint{Button: "X", Label: "Clear"})
		}
	case id == "updall":
		hints = append(hints, FooterHint{Button: "A", Label: "Update all"})
	case strings.HasPrefix(id, "offer:"):
		if o := emuStoreOfferByKey(strings.TrimPrefix(id, "offer:")); o != nil {
			hints = append(hints, FooterHint{Button: "A", Label: "Details"})
			if emuStoreCanInstall(*o) {
				label := "Install"
				if o.Installed {
					label = "Update"
				}
				hints = append(hints, FooterHint{Button: "X", Label: label})
			}
		}
	}
	hints = append(hints, FooterHint{Button: "Y", Label: "About"})
	if len(emuStore.platforms) > 1 {
		hints = append(hints, FooterHint{Button: "L1/R1", Label: "Platform"})
	}
	return append(hints, FooterHint{Button: "B", Label: "Back"})
}
