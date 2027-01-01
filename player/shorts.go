package main

import (
	"strings"
	"sync"

	"github.com/veandco/go-sdl2/sdl"
)

// --- YouTube Shorts ---

var (
	shortsList      []VideoInfo
	shortsMutex     sync.Mutex
	currentShortIdx int = -1
	shortsScrollY   int32
	shortsCols      = 1

	// shortsAutoplay keeps the feed running: when a short ends the next one
	// starts, until the list runs out or the user opens something else.
	shortsAutoplay bool
	// shortsAutoAdvance is raised by the player on a natural end of stream.
	shortsAutoAdvance bool
	// shortsPendingStart waits for the feed to download before playing the
	// first short, so the combo does not open an empty grid.
	shortsPendingStart bool
	// shortsPreloadIdx is the feed index whose ahead-window has already been
	// queued, so the main loop asks for it once per short instead of every
	// frame.
	shortsPreloadIdx = -1
)

// shortsPreloadAhead is how many upcoming shorts are resolved in the
// background while the current one plays. Four is the floor the feed needs:
// pressing next a few times in a row must never sit on a cold card.
const shortsPreloadAhead = 4

// triggerShortsOpen is the scene trigger behind the Media screen's Shorts
// button. It is shared with the trigger switch so the config cannot drift away
// from the code.
const triggerShortsOpen = "shorts_open"

type shortsGridLayout struct {
	thumbWidth  int32
	thumbHeight int32
	cellWidth   int32
	cellHeight  int32
	gap         int32
	cols        int
	originX     int32
}

func newShortsGridLayout(element Element, elemW int32) shortsGridLayout {
	layout := shortsGridLayout{
		thumbWidth:  160,
		thumbHeight: 250,
		cellWidth:   180,
		cellHeight:  330,
		gap:         16,
		cols:        1,
	}
	if elemW <= 0 {
		return layout
	}
	layout.cols = int((elemW + layout.gap) / (layout.cellWidth + layout.gap))
	if layout.cols < 1 {
		layout.cols = 1
	}
	gridWidth := int32(layout.cols)*layout.cellWidth + int32(layout.cols-1)*layout.gap
	layout.originX = element.X + (elemW-gridWidth)/2 + (layout.cellWidth-layout.thumbWidth)/2
	return layout
}

func shortsGridCellRect(element Element, layout shortsGridLayout, index int, scrollY int32) sdl.Rect {
	col := int32(index % layout.cols)
	row := int32(index / layout.cols)
	return sdl.Rect{
		X: element.X + (layout.originX - element.X - (layout.cellWidth-layout.thumbWidth)/2) + col*(layout.cellWidth+layout.gap),
		Y: element.Y + 10 + row*(layout.cellHeight+layout.gap) - scrollY,
		W: layout.cellWidth,
		H: layout.cellHeight,
	}
}

func fetchYouTubeShorts(config *Config, resultVar string, vars map[string]interface{}) {
	if contentBlockShortsHidden() {
		return
	}
	cmd := `yt-dlp --flat-playlist --dump-single-json --no-playlist --no-check-certificate --geo-bypass --skip-download --quiet --ignore-errors "ytsearch10:shorts"` + " " + ytDlpExtraArgs(config)
	executeYouTubeSearch(config, cmd, resultVar, vars)
}

// prefetchShortsFocused warms the highlighted short and the ones after it, so
// Play does not wait for yt-dlp, matching the results grid.
func prefetchShortsFocused(config *Config, videos []VideoInfo) {
	prefetchVideos(config, videos, currentShortIdx)
}

// shortsVideos returns the feed published by the search worker.
func shortsVideos(config *Config) []VideoInfo {
	if config == nil {
		return nil
	}
	videos, _ := config.Variables.Custom["shorts_list"].([]VideoInfo)
	return videos
}

// nextShortIndex is the feed step after a finished short. It reports false when
// the list is exhausted, which ends autoplay.
func nextShortIndex(current, total int) (int, bool) {
	next := current + 1
	if next < 0 || next >= total {
		return 0, false
	}
	return next, true
}

// openShortsFeed is the Media shortcut: jump to the Shorts feed, pre-load it
// and start playing the first short. Playback then continues on its own.
func openShortsFeed(config *Config) bool {
	if contentBlockShortsHidden() {
		ShowToast("Shorts are hidden — Settings → Media & playback → Hide Shorts", ToastKindInfo)
		return false
	}
	idx := sceneIndexExact(config, "Shorts")
	if idx < 0 {
		ShowToast("This build has no Shorts feed", ToastKindWarning)
		return false
	}
	shortsAutoplay = true
	if currentSceneIndex != idx {
		changeSceneTo(config, idx)
	}
	videos := shortsVideos(config)
	if len(videos) == 0 {
		// Entering the scene already starts the download; play as soon as the
		// list lands instead of leaving a blank grid behind the combo.
		shortsPendingStart = true
		ShowToast("Loading Shorts…", ToastKindInfo)
		return true
	}
	start := currentShortIdx
	if start < 0 || start >= len(videos) {
		start = 0
	}
	startShortAt(config, start)
	return true
}

// startShortAt plays one short and pre-loads the ones after it, so the
// auto-advance does not wait for yt-dlp between videos.
func startShortAt(config *Config, index int) {
	videos := shortsVideos(config)
	if index < 0 || index >= len(videos) {
		return
	}
	currentShortIdx = index
	// The ahead-window is queued again once this short is actually running:
	// starting a video cancels preload work, so a window queued here would be
	// thrown away (see ensureShortsPreload).
	shortsPreloadIdx = -1
	prefetchShortsFocused(config, videos)
	// Trophies: a Short other than the video started last (A on it restarts it).
	if _, same := playingVideoQuality(videos[index].GetURL()); !same {
		trophyEvent(tkShorts)
	}
	playVideoInfo(config, videos[index])
	shortsAutoplay = true
}

// shortsAheadURLs lists the sources of the next `ahead` videos after index.
// It is the preload window of the feed, kept separate so its bounds are easy
// to test.
func shortsAheadURLs(videos []VideoInfo, index, ahead int) []string {
	if ahead < 1 {
		ahead = 1
	}
	// Bounds are decided before the sums: index+1 and start+ahead are integer
	// expressions the analyser cannot assume stay in range, and everything past
	// the list is "nothing to preload" anyway.
	if index < 0 {
		index = 0
	}
	if index >= len(videos) {
		return nil
	}
	start := index + 1
	if start >= len(videos) {
		return nil
	}
	end := len(videos)
	if ahead < end-start {
		end = start + ahead
	}
	var urls []string
	for _, v := range videos[start:end] {
		if u := strings.TrimSpace(v.GetURL()); u != "" {
			urls = append(urls, u)
		}
	}
	return urls
}

// shortsPreloadDue reports whether the ahead-window still has to be queued for
// this feed index: the feed is armed, a short is really playing, and this index
// has not been queued yet.
func shortsPreloadDue(index, queued int, autoplay, playing bool) bool {
	if index < 0 || !autoplay || !playing {
		return false
	}
	return queued != index
}

// shortsQueuePrefetch queues a preload window. It is prefetchSources in the
// app; tests swap it so a window can be checked without starting yt-dlp.
var shortsQueuePrefetch = prefetchSources

// ensureShortsPreload keeps at least shortsPreloadAhead videos resolved ahead
// of the one playing. It only asks once the player is really running: the
// resolution of the current short cancels background preload work, so the
// window has to be requested after that, not when the short is started.
func ensureShortsPreload(config *Config) {
	if config == nil {
		return
	}
	playing := snapshotVideoState().phase == "playing"
	if !shortsPreloadDue(currentShortIdx, shortsPreloadIdx, shortsAutoplay, playing) {
		return
	}
	urls := shortsAheadURLs(shortsVideos(config), currentShortIdx, shortsPreloadAhead)
	if len(urls) == 0 {
		return
	}
	shortsPreloadIdx = currentShortIdx
	shortsQueuePrefetch(config, urls)
}

// drainShortsAutoplay runs on the main loop: it starts a feed that was waiting
// for its list and advances after a short ends. Everything here touches the
// player on the event thread, like the rest of the scene code.
func drainShortsAutoplay(config *Config) {
	if shortsPendingStart {
		// Waiting for the feed only makes sense while the Shorts screen is up:
		// leaving it must not start a video behind whatever the user opened.
		if currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) ||
			config.Scenes[currentSceneIndex].Name != "Shorts" {
			shortsPendingStart = false
			shortsAutoplay = false
			return
		}
		videos := shortsVideos(config)
		if len(videos) == 0 {
			return
		}
		shortsPendingStart = false
		startShortAt(config, 0)
	} else if shortsAutoAdvance {
		shortsAutoAdvance = false
		if shortsAutoplay {
			videos := shortsVideos(config)
			next, ok := nextShortIndex(currentShortIdx, len(videos))
			if !ok {
				shortsAutoplay = false
				shortsPreloadIdx = -1
				ShowToast("That was the last Short", ToastKindInfo)
			} else {
				startShortAt(config, next)
			}
		}
	}
	// Keep the next shorts warm while this one plays.
	ensureShortsPreload(config)
}

func renderShortsGrid(renderer *sdl.Renderer, config *Config, element Element) {
	// Read from the config variable (published by executeYouTubeSearch).
	shortsMutex.Lock()
	if vs, ok := config.Variables.Custom["shorts_list"].([]VideoInfo); ok {
		shortsList = vs
	}
	videos := shortsList
	shortsMutex.Unlock()

	font, _ := getCachedFont(config, element.Font)
	if font == nil {
		return
	}

	elemW := getElementWidth(element, 1080)
	elemH := getElementHeight(element, 500)
	layout := newShortsGridLayout(element, elemW)
	shortsCols = layout.cols
	thumbWidth, thumbHeight := layout.thumbWidth, layout.thumbHeight
	cellWidth, cellHeight, cols := layout.cellWidth, layout.cellHeight, layout.cols
	rowGap := layout.gap

	totalRows := (len(videos) + cols - 1) / cols
	if totalRows < 1 {
		totalRows = 1
	}
	maxVisibleRows := int((elemH - 20 + rowGap) / (cellHeight + rowGap))
	if maxVisibleRows < 1 {
		maxVisibleRows = 1
	}

	targetScrollY := int32(0)
	if currentShortIdx >= 0 {
		focusedRow := int32(currentShortIdx) / int32(cols)
		if int(focusedRow) >= maxVisibleRows {
			targetScrollY = (focusedRow - int32(maxVisibleRows) + 1) * (cellHeight + rowGap)
		}
	}
	if targetScrollY < 0 {
		targetScrollY = 0
	}
	maxScroll := int32(0)
	if totalRows > maxVisibleRows {
		maxScroll = int32(totalRows-maxVisibleRows) * (cellHeight + rowGap)
		if maxScroll < 0 {
			maxScroll = 0
		}
	}
	if targetScrollY > maxScroll {
		targetScrollY = maxScroll
	}
	shortsScrollY = int32(float64(shortsScrollY) + (float64(targetScrollY-shortsScrollY) * 0.3))
	if abs(int(shortsScrollY-targetScrollY)) < 1 {
		shortsScrollY = targetScrollY
	}

	drawPanel(renderer, element.X, element.Y, elemW, elemH, PanelFill(220), accentColor)

	// An empty feed used to paint the bare panel: the page looked broken rather
	// than empty, with no hint that a search has to run first.
	if len(videos) == 0 {
		title, body := "No shorts yet", "Run a Media search, then open Shorts to see the vertical picks."
		if config != nil && coerceBool(config.Variables.Custom[contentBlockShortsKey]) {
			// The scene is reachable through change_scene even while the tab
			// is gone; its empty state names the switch that emptied it.
			title, body = "Shorts are hidden", "Turn off Hide Shorts in Settings → Media & playback to see them again."
		}
		UIEmptyState(renderer, config, sdl.Rect{X: element.X, Y: element.Y, W: elemW, H: elemH},
			"@media", title, body)
		return
	}

	// Warm the artwork like the results list does: the feed is small enough
	// to prefetch whole, so entering the scene does not paint grey tiles.
	for _, vid := range videos {
		prefetchCardThumbnail(vid)
	}
	fontSmall, _ := getCachedFont(config, "small")
	if fontSmall == nil {
		fontSmall = font
	}

	renderWithClip(renderer, element.X, element.Y, elemW, elemH, func(r *sdl.Renderer) {
		for i, vid := range videos {
			cell := shortsGridCellRect(element, layout, i, shortsScrollY)
			cellX, yPos := cell.X, cell.Y
			xPos := cellX + (cellWidth-thumbWidth)/2

			if yPos+cellHeight < element.Y || yPos > element.Y+elemH {
				continue
			}

			// Home's tile: glass with a hairline, and the current short
			// lifted 3px with the accent ring, where a translucent accent
			// halo used to sit behind a slate card.
			drawGlassSurface(r, sdl.Rect{X: cellX, Y: yPos, W: cellWidth, H: cellHeight}, 12,
				glassState{Focused: i == currentShortIdx})

			// Real artwork through the shared card loader: the feed's own
			// metadata first, then the URL-derived YouTube art — the same
			// treatment the reader's play cards and the results list use —
			// so a flat-playlist Shorts row without thumbnails still paints
			// its actual frame, falling back to the shared placeholder.
			drawThumbnail(r, config, vid, xPos, yPos, thumbWidth, thumbHeight)

			drawDurationBadge(r, config, fontSmall, vid.Duration, xPos+thumbWidth-58, yPos+thumbHeight-23, 52, 18)
			// Same preload marker as the results list: bolt plus yellow title
			// once the stream is resolved, so Play starts immediately.
			titleX, titleW := cellX+8, cellWidth-16
			titleColor := ColorTextPrimary()
			if videoStreamPreloaded(vid.GetURL()) {
				const boltSize = 12
				titleColor = WarningInk()
				drawPreloadBolt(r, titleX, yPos+thumbHeight+14, boltSize, ColorWarning)
				titleX += boltSize + 5
				titleW -= boltSize + 5
			}
			titleLines := wrapLabelLines(font, vid.Title, titleW, 2)
			lineH := int32(font.Height()) + 2
			for li, line := range titleLines {
				renderText(r, config, font, line, titleColor, titleX, yPos+thumbHeight+12+int32(li)*lineH)
			}
		}
	})
}

func handleShortsInput(e *sdl.KeyboardEvent, config *Config) {
	if currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) {
		for _, element := range config.Scenes[currentSceneIndex].Elements {
			if element.Type == "shortslist" {
				shortsCols = newShortsGridLayout(element, getElementWidth(element, 1080)).cols
				break
			}
		}
	}
	shortsMutex.Lock()
	videos := shortsList
	shortsMutex.Unlock()

	switch e.Keysym.Sym {
	case sdl.K_UP:
		if currentShortIdx >= 0 {
			if next := currentShortIdx - shortsCols; next >= 0 {
				currentShortIdx = next
			}
		}
		prefetchShortsFocused(config, videos)
	case sdl.K_DOWN:
		if currentShortIdx < 0 && len(videos) > 0 {
			currentShortIdx = 0
		} else if currentShortIdx >= 0 {
			if next := currentShortIdx + shortsCols; next < len(videos) {
				currentShortIdx = next
			}
		}
		prefetchShortsFocused(config, videos)
	case sdl.K_LEFT:
		if currentShortIdx > 0 {
			currentShortIdx--
		}
		prefetchShortsFocused(config, videos)
	case sdl.K_RIGHT:
		if currentShortIdx < len(videos)-1 {
			currentShortIdx++
		}
		prefetchShortsFocused(config, videos)
	case sdl.K_RETURN, sdl.K_SPACE:
		if currentShortIdx >= 0 && currentShortIdx < len(videos) {
			// Playing from the grid starts the feed, so the next short follows.
			startShortAt(config, currentShortIdx)
		}
	case sdl.K_ESCAPE:
		for _, scene := range config.Scenes {
			if scene.Name == "Main" {
				changeSceneTo(config, findSceneIndex(config, "Main"))
				break
			}
		}
	}
}
