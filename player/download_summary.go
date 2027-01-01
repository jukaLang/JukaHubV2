package main

// download_summary.go — one card when the download queue empties
// (ROADMAP_LOG.md).
//
// The media queue (downloads.go) and the browser saves (browser_download.go)
// share the Downloads panel. While any row of either is waiting or
// transferring, this card's state tracks it. When the last row finishes, one
// glass card lists the names and results ("Saved" or "Failed") of everything
// that finished in that run. Rows removed or cancelled during the run are not
// listed; a run that ended with nothing finished shows no card.
//
// The card sits bottom-left, above the footer (the toast and the screenshot
// card own the bottom-right corner), fades in and out on its own clock, and a
// click dismisses it without falling through to the screen behind. A new
// waiting or running row hides a card still up and starts a fresh summary. The
// render pass steps the state once a frame, so the bookkeeping is plain main-
// thread data and the pure transition (downloadSummaryStep) needs no renderer
// to test.

import (
	"fmt"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	downloadSummaryMs      = 6500 // on screen in all, fade in and out included
	downloadSummaryFadeIn  = 180  // ms
	downloadSummaryFadeOut = 360  // ms
	downloadSummaryMaxRows = 6    // item lines before "and N more"
)

// downloadSummaryKey identifies one row across the two download registries:
// the media queue and the browser saves both count their IDs from 1, so the
// kind keeps them apart.
type downloadSummaryKey struct {
	kind downloadKind
	id   int64
}

// downloadSummaryEntry is one finished item: its name and whether it landed.
type downloadSummaryEntry struct {
	name string
	ok   bool
}

// downloadSummaryState is the card's bookkeeping. Main thread only: the render
// pass steps it once a frame, and the click handler reads the hit rect.
type downloadSummaryState struct {
	// seen are the done/failed rows already accounted for, so a finished row
	// that stays listed is never counted twice. It survives the card going.
	seen map[downloadSummaryKey]bool
	// order is the run's rows in the order they were first seen (waiting,
	// running, or finished), and batch their results until the card shows.
	order   []downloadSummaryKey
	orderAt map[downloadSummaryKey]struct{}
	batch   map[downloadSummaryKey]downloadSummaryEntry
	results []downloadSummaryEntry
	showing bool
	shownAt uint64
	rect    sdl.Rect
}

var downloadSummary downloadSummaryState

// downloadSummaryStep advances the summary from one queue snapshot. A row
// that is waiting or transferring marks the queue busy; a row that is done or
// failed and has not been counted yet joins this run's results, so a transfer
// that finishes between two frames is still reported. Once no row is waiting
// or transferring and the run has results, the card appears with them in the
// order the rows were first seen. now is sdl.GetTicks64() (0 is fine in a
// test). Pure state math.
func downloadSummaryStep(st *downloadSummaryState, items []downloadItem, now uint64) {
	if st.seen == nil {
		st.seen = map[downloadSummaryKey]bool{}
	}
	if st.orderAt == nil {
		st.orderAt = map[downloadSummaryKey]struct{}{}
	}
	if st.batch == nil {
		st.batch = map[downloadSummaryKey]downloadSummaryEntry{}
	}
	noteOrder := func(key downloadSummaryKey) {
		if _, ok := st.orderAt[key]; !ok {
			st.orderAt[key] = struct{}{}
			st.order = append(st.order, key)
		}
	}
	clearRun := func() {
		st.order = st.order[:0]
		st.orderAt = map[downloadSummaryKey]struct{}{}
		st.batch = map[downloadSummaryKey]downloadSummaryEntry{}
	}

	// Both registries live only in memory and start empty, so any done or
	// failed row the summary has not seen before finished in this session.
	busy := false
	for _, it := range items {
		key := downloadSummaryKey{kind: it.Kind, id: it.ID}
		switch it.Status {
		case downloadActive, downloadQueued:
			if !busy {
				// New work starts a fresh run: a card from the last run goes
				// before this run's rows are recorded.
				if st.showing {
					st.showing = false
					st.results = nil
					clearRun()
				}
				busy = true
			}
			// A retried row gets a fresh result when it finishes again.
			delete(st.seen, key)
			delete(st.batch, key)
			noteOrder(key)
		case downloadDone, downloadFailed:
			if st.seen[key] {
				continue
			}
			st.seen[key] = true
			noteOrder(key)
			st.batch[key] = downloadSummaryEntry{name: it.displayTitle(), ok: it.Status == downloadDone}
		}
	}
	if busy {
		return
	}
	if len(st.batch) == 0 {
		// The run ended with nothing finished (all rows removed): forget its
		// order so a long session of cancelled downloads cannot grow it.
		clearRun()
		return
	}
	results := make([]downloadSummaryEntry, 0, len(st.batch))
	for _, key := range st.order {
		if entry, ok := st.batch[key]; ok {
			results = append(results, entry)
		}
	}
	clearRun()
	st.results = results
	st.showing = true
	st.shownAt = now
}

// downloadSummaryReset clears the summary, for tests and a fresh start.
func downloadSummaryReset() {
	downloadSummary = downloadSummaryState{}
}

// downloadSummaryVisible reports whether the card is up (and needs the render
// loop's animation frames). Main thread.
func downloadSummaryVisible() bool { return downloadSummary.showing }

// downloadSummaryRender steps the summary from the live queues and draws the
// card while it is up. Main thread, once a frame, with the other overlay cards
// (main.go).
func downloadSummaryRender(renderer *sdl.Renderer, config *Config) {
	downloadSummary.rect = sdl.Rect{}
	if renderer == nil {
		return
	}
	items := downloadsSnapshot()
	items = append(items, browserDownloadsSnapshot()...)
	now := sdl.GetTicks64()
	downloadSummaryStep(&downloadSummary, items, now)
	if !downloadSummary.showing {
		return
	}
	elapsed := now - downloadSummary.shownAt
	if elapsed >= downloadSummaryMs {
		downloadSummary.showing = false
		downloadSummary.results = nil
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}

	title := "Download finished"
	if len(downloadSummary.results) != 1 {
		title = "Downloads finished"
	}
	shown := downloadSummary.results
	more := 0
	if len(shown) > downloadSummaryMaxRows {
		more = len(shown) - downloadSummaryMaxRows
		shown = shown[:downloadSummaryMaxRows]
	}
	lineH := int32(font.Height())
	pad := int32(14)
	rowGap := int32(4)
	colGap := int32(10)
	savedW, _ := measureText(font, "Saved")
	failedW, _ := measureText(font, "Failed")
	statusW := max(savedW, failedW)

	maxCardW := screenWidth - 2*toastMarginMin
	maxNameW := min(max(screenWidth*45/100, 200), maxCardW-2*pad-statusW-colGap)
	if maxNameW < 80 {
		maxNameW = 80
	}
	names := make([]string, len(shown))
	nameW := int32(0)
	for i, r := range shown {
		names[i] = ellipsizeRaw(font, r.name, maxNameW)
		if w, _ := measureTextRaw(font, names[i]); w > nameW {
			nameW = w
		}
	}
	titleW, _ := measureText(font, title)
	moreLine, moreW := "", int32(0)
	if more > 0 {
		moreLine = fmt.Sprintf("and %d more", more)
		moreW, _ = measureTextRaw(font, moreLine)
	}
	contentW := max(titleW, statusW+colGap+nameW, moreW)
	cardW := contentW + 2*pad
	rows := int32(len(shown))
	cardH := 2*pad + lineH + 8 + rows*lineH
	if rows > 1 {
		cardH += (rows - 1) * rowGap
	}
	if moreLine != "" {
		cardH += rowGap + lineH
	}

	x := toastMarginMin
	y := screenHeight - HomeFooterH - 16 - cardH
	if config != nil && currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) {
		y = screenHeight - bottomBarHeight(config.Scenes[currentSceneIndex].Name) - 16 - cardH
	}
	x, y = max(x, toastMarginMin), max(y, toastMarginMin)

	// Fade in and out on the card's own clock; Reduced motion shows it plainly
	// until it goes.
	alpha := 1.0
	if !effectiveReducedMotion(config) {
		if elapsed < downloadSummaryFadeIn {
			alpha = uiEaseOutCubic(float64(elapsed) / downloadSummaryFadeIn)
		}
		if left := int64(downloadSummaryMs) - int64(elapsed); left < downloadSummaryFadeOut {
			if t := float64(left) / downloadSummaryFadeOut; t < alpha {
				alpha = t
			}
		}
	}
	alpha = uiClamp01(alpha)
	cardA := uint8(255 * alpha)

	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	if cardA > 0 {
		shadow := WithAlpha(ColorBackground, uint8(70*alpha))
		fillRoundedRect(renderer, x+2, y+4, cardW, cardH, 14, shadow)
		fill := glassSheetFill()
		fill.A = uint8(int(fill.A) * int(cardA) / 255)
		fillRoundedRect(renderer, x, y, cardW, cardH, 14, fill)
		edge := glassSheetEdge()
		edge.A = uint8(int(edge.A) * int(cardA) / 255)
		strokeRoundedRect(renderer, x, y, cardW, cardH, 14, 1, edge)

		titleC := ColorTextPrimary()
		titleC.A = cardA
		renderText(renderer, config, font, title, titleC, x+pad, y+pad)
		rowY := y + pad + lineH + 8
		for i, r := range shown {
			status, statusC := "Saved", SuccessInk()
			if !r.ok {
				status, statusC = "Failed", DangerInk()
			}
			statusC.A = cardA
			renderText(renderer, config, font, status, statusC, x+pad, rowY)
			nameC := ColorTextPrimary()
			nameC.A = cardA
			// Raw: a track's or file's name is content, not a catalogue string.
			renderTextRaw(renderer, config, font, names[i], nameC, x+pad+statusW+colGap, rowY)
			rowY += lineH
			if i < len(shown)-1 || moreLine != "" {
				rowY += rowGap
			}
		}
		if moreLine != "" {
			moreC := ColorTextTertiary()
			moreC.A = cardA
			renderTextRaw(renderer, config, font, moreLine, moreC, x+pad, rowY)
		}
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)

	if alpha >= 1 {
		downloadSummary.rect = sdl.Rect{X: x, Y: y, W: cardW, H: cardH}
	}
}

// downloadSummaryClick dismisses the summary card when a click or tap lands on
// it, so the press does not reach the screen behind. Main thread, from the
// mouse handler (main.go).
func downloadSummaryClick(mx, my int32) bool {
	r := downloadSummary.rect
	if r.W <= 0 || r.H <= 0 || !pointInRect(mx, my, r) {
		return false
	}
	downloadSummary.showing = false
	downloadSummary.results = nil
	downloadSummary.rect = sdl.Rect{}
	return true
}
