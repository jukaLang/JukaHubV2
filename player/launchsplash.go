package main

// launchsplash.go — the emulator launch splash.
//
// JukaHub hands the screen to an emulator in two ways: it closes for the
// programs that need the panel to themselves (PPSSPP's PSP games, hakuX's Xbox
// games, OldBits, Remote Play, Moonlight — hakux_handoff.go), or it stays
// parked behind a child it starts (RetroArch and the other library launches).
// The first used to end on the shutdown card ("Shutting down safely" with the
// teardown rows), which read as JukaHub quitting rather than a game starting;
// the second left whatever JukaHub last drew on the panel while the emulator
// loaded. Both now show this splash: the emulator's own picture (or its
// system glyph), its name and the game about to start, with a quiet "Starting"
// line. For a hand-off it is the last frame JukaHub leaves on the panel and
// the teardown still runs beneath it; for a child it is the frame the emulator
// draws over.

import (
	"math"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// launchSplashFadeMS is the splash's entrance.
	launchSplashFadeMS = 180.0
	// handoffSplashMinShow is how long the splash is held while JukaHub closes
	// for an emulator, so it can be read before the emulator takes over.
	handoffSplashMinShow = 650 * time.Millisecond
	// launchSplashChildMS is the elapsed time the one-frame splash before a
	// child starts is drawn at: fully faded in.
	launchSplashChildMS = 240.0
	// launchSplashChildHold is the brief hold that lets the frame land before
	// the child starts. It is small enough not to slow the launch.
	launchSplashChildHold = 90 * time.Millisecond
)

// launchSplashInfo is what the launch splash shows: the emulator's name and
// picture (a file when the install ships one, its system glyph otherwise), and
// the game being started when there is one.
type launchSplashInfo struct {
	Emulator string
	Title    string
	System   string
	Glyph    string
	IconPath string
}

// handoffSplash is the emulator a hand-off is closing JukaHub for, set just
// before requestAppExit so the teardown draws the launch splash instead of the
// shutdown card.
var handoffSplash struct {
	mu     sync.Mutex
	active bool
	info   launchSplashInfo
}

// handoffSplashSet records the hand-off's emulator. Main thread, before
// requestAppExit.
func handoffSplashSet(info launchSplashInfo) {
	info = normalizeLaunchSplashInfo(info)
	handoffSplash.mu.Lock()
	handoffSplash.active = info.Emulator != ""
	handoffSplash.info = info
	handoffSplash.mu.Unlock()
}

// handoffSplashSnapshot returns the pending hand-off splash, if any.
func handoffSplashSnapshot() (launchSplashInfo, bool) {
	handoffSplash.mu.Lock()
	defer handoffSplash.mu.Unlock()
	return handoffSplash.info, handoffSplash.active
}

// handoffSplashClear forgets the pending hand-off splash.
func handoffSplashClear() {
	handoffSplash.mu.Lock()
	handoffSplash.active = false
	handoffSplash.info = launchSplashInfo{}
	handoffSplash.mu.Unlock()
}

// normalizeLaunchSplashInfo trims the fields and fills the glyph from the
// emulator's name, then its system, so the splash never draws nothing.
func normalizeLaunchSplashInfo(info launchSplashInfo) launchSplashInfo {
	info.Emulator = strings.TrimSpace(info.Emulator)
	info.Title = strings.TrimSpace(info.Title)
	info.System = strings.TrimSpace(info.System)
	info.IconPath = strings.TrimSpace(info.IconPath)
	info.Glyph = strings.TrimSpace(info.Glyph)
	if info.Emulator == "" {
		return launchSplashInfo{}
	}
	generic := func(g string) bool { return g == "" || g == "emu-generic" }
	if generic(info.Glyph) {
		if g := emuGlyphFor(info.Emulator, ""); !generic(g) {
			info.Glyph = g
		}
	}
	if generic(info.Glyph) && info.System != "" {
		if g := emuGlyphFor(info.System, ""); !generic(g) {
			info.Glyph = g
		}
	}
	if info.Glyph == "" {
		info.Glyph = "emu-generic"
	}
	return info
}

// emulatorEntryCachedForLauncher finds the emulator tile whose launcher is
// launcher, when the catalog is already built. It never builds the catalog: a
// launch must not scan the card (emuhotpath_test.go).
func emulatorEntryCachedForLauncher(launcher string) (emuEntry, bool) {
	clean := filepath.Clean(launcher)
	emuCache.mu.Lock()
	defer emuCache.mu.Unlock()
	if !emuCache.built {
		return emuEntry{}, false
	}
	for _, e := range emuCache.entries {
		if e.Pinned || strings.TrimSpace(e.Launch) == "" {
			continue
		}
		if strings.EqualFold(filepath.Clean(e.Launch), clean) {
			return e, true
		}
	}
	return emuEntry{}, false
}

// emulatorEntryCachedForSystem finds the tile named after system (PSP, Xbox,
// PS2, …), when the catalog is already built.
func emulatorEntryCachedForSystem(system string) (emuEntry, bool) {
	system = strings.TrimSpace(system)
	if system == "" {
		return emuEntry{}, false
	}
	emuCache.mu.Lock()
	defer emuCache.mu.Unlock()
	if !emuCache.built {
		return emuEntry{}, false
	}
	for _, e := range emuCache.entries {
		if e.Pinned {
			continue
		}
		if strings.EqualFold(emuTileDisplayName(e.Name), system) {
			return e, true
		}
	}
	return emuEntry{}, false
}

// launchSplashEmulatorName names the emulator a launcher runs when the caller
// did not already know it: RetroArch and the common standalone names by their
// path or folder, else the game's system.
func launchSplashEmulatorName(launcher, system string) string {
	p := strings.TrimSpace(launcher)
	if p != "" {
		if retroArchLauncher(p) {
			return "RetroArch"
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".so", ".dll":
			return "RetroArch"
		}
		base := strings.ToLower(filepath.Base(p))
		for _, k := range []struct{ key, name string }{
			{"ppsspp", "PPSSPP"},
			{"retroarch", "RetroArch"},
			{"dolphin", "Dolphin"},
			{"duckstation", "DuckStation"},
			{"armsx2", "ARMSX2"},
			{"pcsx2", "PCSX2"},
			{"melonds", "melonDS"},
			{"mgba", "mGBA"},
			{"flycast", "Flycast"},
			{"mednafen", "Mednafen"},
			{"mupen", "Mupen64Plus"},
			{"pico8", "PICO-8"},
			{"pico-8", "PICO-8"},
			{"xemu", "xemu"},
			{"hakux", "hakuX"},
			{"azahar", "Azahar"},
		} {
			if strings.Contains(base, k.key) {
				return k.name
			}
		}
	}
	if s := strings.TrimSpace(system); s != "" {
		return s
	}
	if p != "" {
		if base := filepath.Base(p); base != "." && base != string(filepath.Separator) && base != "" {
			return emuTileDisplayName(base)
		}
	}
	return "Emulator"
}

// launchSplashForEmulator builds the splash for an emulator name and optional
// game title, finding its picture beside the launcher or in the card's
// emulator folders. launcher may be "" (a stream helper, a menu).
func launchSplashForEmulator(emulator, title, system, launcher string) launchSplashInfo {
	info := launchSplashInfo{Emulator: strings.TrimSpace(emulator), Title: title, System: system}
	launcher = strings.TrimSpace(launcher)
	if launcher != "" {
		if e, ok := emulatorEntryCachedForLauncher(launcher); ok {
			if info.Emulator == "" {
				info.Emulator = emuTileDisplayName(e.Name)
			}
			if info.IconPath == "" {
				info.IconPath = e.IconPath
			}
			if info.Glyph == "" {
				info.Glyph = e.Glyph
			}
		}
		if info.IconPath == "" {
			info.IconPath = sidecarIcon(launcher)
		}
		if info.IconPath == "" {
			if dir := filepath.Dir(launcher); dir != "" && dir != "." {
				info.IconPath = emuFolderIcon(dir)
			}
		}
	}
	if info.Emulator == "" {
		info.Emulator = launchSplashEmulatorName(launcher, system)
	}
	if info.IconPath == "" || info.Glyph == "" || info.Glyph == "emu-generic" {
		if e, ok := emulatorEntryCachedForSystem(system); ok {
			if info.IconPath == "" {
				info.IconPath = e.IconPath
			}
			if info.Glyph == "" || info.Glyph == "emu-generic" {
				info.Glyph = e.Glyph
			}
		}
	}
	return normalizeLaunchSplashInfo(info)
}

// launchSplashForLibraryGame builds the splash for a library start beside
// JukaHub (RetroArch or a standalone emulator).
func launchSplashForLibraryGame(game libraryGame, launcher, prepLauncher string) launchSplashInfo {
	use := strings.TrimSpace(prepLauncher)
	if use == "" {
		use = strings.TrimSpace(launcher)
	}
	return launchSplashForEmulator("", game.Title, game.System, use)
}

// launchSplashForStream builds the splash for a screen-streaming helper
// (Moonlight), which has no emulator glyph of its own: the TV glyph stands in
// when nothing more specific was found.
func launchSplashForStream(name, title, system string) launchSplashInfo {
	info := launchSplashForEmulator(name, title, system, "")
	if info.Glyph == "" || info.Glyph == "emu-generic" {
		info.Glyph = "tv"
	}
	return normalizeLaunchSplashInfo(info)
}

// launchSplashForEmuEntry builds the splash for a tile on the Emulators page.
func launchSplashForEmuEntry(e emuEntry, launcher string) launchSplashInfo {
	name := emuTileDisplayName(e.Name)
	system := ""
	if ppssppPSPName(e.Name) {
		name, system = "PPSSPP", "PSP"
	}
	if strings.EqualFold(strings.TrimSpace(e.Name), emuRetroArchTileName) {
		name = "RetroArch"
	}
	info := launchSplashForEmulator(name, "", system, launcher)
	if e.IconPath != "" {
		info.IconPath = e.IconPath
	}
	if e.Glyph != "" {
		info.Glyph = e.Glyph
	}
	return normalizeLaunchSplashInfo(info)
}

// handoffSplashForKind builds the splash for a screen hand-off
// (hakux_handoff.go, oldbits_handoff.go). menu is PPSSPP's own menu, which
// has no game title.
func handoffSplashForKind(kind string, game libraryGame, launcher string, menu bool) launchSplashInfo {
	switch kind {
	case handoffKindPSP:
		title := game.Title
		if menu {
			title = ""
		}
		return launchSplashForEmulator("PPSSPP", title, "PSP", launcher)
	case handoffKindXbox:
		return launchSplashForEmulator(hakuxName, game.Title, emuXboxEntryName, launcher)
	case handoffKindOldBits:
		info := launchSplashForEmulator("OldBits", game.Title, game.System, launcher)
		if g := emuGlyphFor(game.System, ""); g != "" && g != "emu-generic" {
			info.Glyph = g
		}
		return normalizeLaunchSplashInfo(info)
	}
	return launchSplashInfo{}
}

// launchSplashBeforeChild draws the splash as JukaHub's last frame before a
// child takes the screen (RetroArch and the other emulators that start beside
// JukaHub). Main thread only. A missing window (tests, headless) does nothing.
func launchSplashBeforeChild(info launchSplashInfo) {
	info = normalizeLaunchSplashInfo(info)
	if info.Emulator == "" || mainWindow == nil || gameScreenSuspended() || exitRequested.Load() {
		return
	}
	renderer, err := mainWindow.GetRenderer()
	if err != nil || renderer == nil {
		return
	}
	config := appConfig
	if config == nil {
		config = &Config{}
	}
	motion := !effectiveReducedMotion(config)
	drawLaunchSplash(renderer, config, info, launchSplashChildMS, motion, false)
	brightnessSoftRender(renderer)
	renderer.Present()
	if launchSplashChildHold > 0 {
		sdl.Delay(uint32(launchSplashChildHold / time.Millisecond))
	}
}

// launchSplashStatus is the splash's animated line: "Starting your game…" for
// a game, "Opening <emulator>…" for a menu, with the dots stepping while
// motion is on.
func launchSplashStatus(info launchSplashInfo, t float64, motion bool) string {
	base := uiT("Starting your game")
	if info.Title == "" {
		base = uiT("Opening") + " " + info.Emulator
	}
	dots := 3
	if motion {
		dots = 1 + int(t*2.5)%3
	}
	return base + strings.Repeat(".", dots)
}

// drawLaunchSplash paints the launch splash: the emulator's logo in a lit
// well, its name, the game about to start and a quiet starting line with an
// indeterminate progress track. liquid uses the boot's liquid-glass kit when
// it is prepared (the hand-off teardown prepares it); otherwise the app
// backdrop and a flat glass card are drawn, so a child's splash costs no
// texture building.
func drawLaunchSplash(renderer *sdl.Renderer, config *Config, info launchSplashInfo, elapsedMS float64, motion, liquid bool) {
	if renderer == nil {
		return
	}
	info = normalizeLaunchSplashInfo(info)
	if info.Emulator == "" {
		info.Emulator = "Emulator"
	}
	if config == nil {
		config = &Config{}
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	_ = renderer.SetClipRect(nil)
	t := elapsedMS / 1000
	useLiquid := liquid && bootLiquid.ready && bootLiquid.renderer == renderer
	if useLiquid {
		bootLiquidDrawBackdrop(renderer, t, 1, motion)
	} else {
		drawAppBackdrop(renderer, config, screenWidth, screenHeight)
	}
	in := bootSmoothstep(0, launchSplashFadeMS, elapsedMS)
	if in <= 0 {
		return
	}
	card := stageCardRect()
	if card.W <= 0 || card.H <= 0 {
		return
	}
	radius := stageCardRadius
	if radius > card.W/6 {
		radius = card.W / 6
	}
	scale := 1.0
	if motion {
		scale = 1 - 0.02*(1-in)
	}
	if useLiquid {
		bootLiquidDrawSheet(renderer, card, in, scale, t, motion)
	} else {
		fillRoundedRect(renderer, card.X, card.Y+scaleY(10, screenHeight), card.W, card.H, radius, stageFade(WithAlpha(ColorBackground, 96), in))
		fillRoundedRect(renderer, card.X, card.Y, card.W, card.H, radius, stageFade(glassSheetFill(), in))
		strokeRoundedRect(renderer, card.X, card.Y, card.W, card.H, radius, 1, stageFade(glassSheetEdge(), in))
	}

	pad := scaleX(40, screenWidth)
	if pad*2 > card.W {
		pad = card.W / 8
	}
	cx := card.X + card.W/2
	accent := glassAccent()
	tint := appGridTileTint(info.Emulator)

	well := int32(148)
	if card.H < 420 {
		well = card.H / 3
	}
	if well < 72 {
		well = 72
	}
	wellX := cx - well/2
	wellY := card.Y + scaleY(38, screenHeight)
	pulse := 0.5
	if motion {
		pulse = 0.5 + 0.5*math.Sin(t*3.2)
	}
	fillCircle(renderer, cx, wellY+well/2, well*3/5+int32(8*pulse), stageFade(sdl.Color{R: accent.R, G: accent.G, B: accent.B, A: uint8(20 + 14*pulse)}, in))
	fillRoundedRect(renderer, wellX, wellY, well, well, 28, stageFade(WithAlpha(tint, 44), in))
	strokeRoundedRect(renderer, wellX, wellY, well, well, 28, 2, stageFade(WithAlpha(accent, 150), in))

	drewLogo := false
	if tex := appIconTexture(renderer, info.IconPath); tex != nil {
		if _, _, tw, th, err := tex.Query(); err == nil && tw > 0 && th > 0 {
			box := well - 28
			if box < 32 {
				box = well * 3 / 4
			}
			dw, dh := box, box
			if tw >= th {
				dh = max32(1, box*th/tw)
			} else {
				dw = max32(1, box*tw/th)
			}
			dst := sdl.Rect{X: cx - dw/2, Y: wellY + (well-dh)/2, W: dw, H: dh}
			_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
			_ = tex.SetAlphaMod(uint8(math.Round(255 * in)))
			_ = renderer.Copy(tex, nil, &dst)
			_ = tex.SetAlphaMod(255)
			drewLogo = true
		}
	}
	if !drewLogo {
		glyph := info.Glyph
		if glyph == "" {
			glyph = "emu-generic"
		}
		inner := well * 62 / 100
		if inner < 24 {
			inner = 24
		}
		iconDraw(renderer, glyph, sdl.Rect{X: cx - inner/2, Y: wellY + (well-inner)/2, W: inner, H: inner}, stageFade(ColorTextPrimary(), in))
	}

	maxW := card.W - 2*pad
	if maxW < 80 {
		maxW = 80
	}
	y := wellY + well + scaleY(20, screenHeight)

	nameFont := getFontSized(config, "big", 44)
	if nameFont == nil {
		nameFont, _ = getCachedFont(config, "big")
	}
	if nameFont != nil {
		name := ellipsizeRaw(nameFont, info.Emulator, maxW)
		nw, nh := measureTextRaw(nameFont, name)
		renderTextRaw(renderer, config, nameFont, name, stageInk(ColorTextPrimary(), in), cx-nw/2, y)
		y += nh + scaleY(4, screenHeight)
	}
	if info.Title != "" {
		titleFont, _ := getCachedFont(config, "medium")
		if titleFont != nil {
			title := ellipsizeRaw(titleFont, info.Title, maxW)
			tw, th := measureTextRaw(titleFont, title)
			renderTextRaw(renderer, config, titleFont, title, stageInk(ColorTextSecondary(), in), cx-tw/2, y)
			y += th + scaleY(8, screenHeight)
		}
	} else {
		y += scaleY(8, screenHeight)
	}

	small, _ := getCachedFont(config, "small")
	if small == nil {
		return
	}
	_, smallH := measureText(small, "Ag")
	status := launchSplashStatus(info, t, motion)
	sw, _ := measureText(small, status)
	renderText(renderer, config, small, status, stageInk(WithAlpha(accent, 235), in), cx-sw/2, y)
	y += smallH + scaleY(14, screenHeight)

	trackW := int32(220)
	if trackW > maxW {
		trackW = maxW
	}
	trackH := scaleY(5, screenHeight)
	if trackH < 4 {
		trackH = 4
	}
	trackX := cx - trackW/2
	fillRoundedRect(renderer, trackX, y, trackW, trackH, trackH/2, stageFade(glassA(24), in))
	segW := trackW / 4
	if segW < trackH {
		segW = trackH
	}
	pos := 0.35
	if motion {
		pos = math.Mod(t*0.8, 1.0)
	}
	segX := trackX + int32(float64(trackW-segW)*pos)
	fillRoundedRect(renderer, segX, y, segW, trackH, trackH/2, stageFade(accent, in))
	y += trackH

	footY := card.Y + card.H - pad*3/4 - smallH
	if footY > y+scaleY(6, screenHeight) {
		footer := "JukaHub · " + info.Emulator
		fw, _ := measureTextRaw(small, footer)
		if fw > maxW {
			footer = ellipsizeRaw(small, footer, maxW)
			fw, _ = measureTextRaw(small, footer)
		}
		renderTextRaw(renderer, config, small, footer, stageInk(ColorTextTertiary(), in), cx-fw/2, footY)
	}
}
