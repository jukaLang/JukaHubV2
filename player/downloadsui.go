package main

// downloadsui.go — the Downloads panel.
//
// One screen for everything JukaHub keeps on the card: the card's own storage
// bar at the top, then the queue grouped into downloading / queued / failed /
// saved rows. Rows carry the media they save — an m4a track, an mp4 video or a
// file the browser saved — and a row is actionable: A plays or opens a saved
// item, or retries a failed one, X cancels a running browser save or forgets a
// finished row, Y pauses the media queue. The screen is a transfer manager
// rather than a log.
//
// The panel is a pure view over downloads.go and browser_download.go: it never
// starts a transfer itself, only queues links and reads snapshots, which keeps
// both registries legal while the panel is closed.

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// downloadTab filters the list. Saved lives on its own tab because it grows
// without bound while the queue itself stays short.
type downloadTab int

const (
	downloadTabAll downloadTab = iota
	downloadTabActive
	downloadTabSaved
)

func downloadTabLabel(t downloadTab) string {
	switch t {
	case downloadTabActive:
		return "Active"
	case downloadTabSaved:
		return "Saved"
	}
	return "All"
}

// downloadRow is one line of the panel: either the "Add a link" affordance or
// one queued/saved track.
type downloadRow struct {
	add      bool
	retryAll bool // action row: retry every failed row in the group
	item     downloadItem
	browser  bool   // item is from the browser download registry
	section  string // section heading drawn above this row, when non-empty
}

// downloadLinkInput is the field the on-screen keyboard edits for this panel.
// It is only read on submit, so a half-typed link never queues anything.
var downloadLinkInput string

// downloadLinkSubmit validates and queues a pasted link. Every way of getting a
// link into the queue (keyboard, next turn's share sheet) ends up here.
func downloadLinkSubmit(raw string) {
	link := strings.TrimSpace(raw)
	downloadLinkInput = ""
	if link == "" {
		return
	}
	if _, err := downloadEnqueue(link); err != nil {
		// A link already on its way is a note; resolver chatter means "you are
		// offline", which the toast can say (mediaHubEnqueueRefused).
		mediaHubEnqueueRefused(err)
		return
	}
	// The row is already on screen and names itself once yt-dlp resolves the
	// link, so the toast only has to confirm the queue took it.
	ShowToast("Download queued", ToastKindInfo)
}

// downloadHit is one clickable row. The row index travels with the rect: the
// list scrolls, so a hit rect's position in the slice is not its row.
type downloadHit struct {
	index int
	rect  sdl.Rect
}

var dlPanel = struct {
	open   bool
	tab    downloadTab
	cursor int
	scroll int32
	rows   []downloadRow
	hits   []downloadHit
	tabs   []sdl.Rect
	panel  sdl.Rect
}{}

// openDownloadsPanel shows the panel. It is a modal like the rest: whatever
// panel it was opened from closes rather than stacking underneath.
func openDownloadsPanel() {
	qs.open = false
	toolsPanel.open = false
	gameLib.open = false
	dlPanel.open = true
	// The Saved tab lists files from earlier runs too (dl_library.go), not
	// just this run's queue: without its list a restart left the tab empty
	// while the videos were still on the card.
	dlLibraryRefresh()
	dlPanel.tab = downloadTabAll
	dlPanel.cursor = 0
	dlPanel.scroll = 0
	dlPanel.rows = nil
	dlPanel.hits = nil
	dlPanel.tabs = nil
	PlayActivateSound()
}

func closeDownloadsPanel() {
	if !dlPanel.open {
		return
	}
	dlPanel.open = false
	dlPanel.rows = nil
	dlPanel.hits = nil
	dlPanel.tabs = nil
	PlayBackSound()
}

// downloadRowsFor builds the visible rows for a tab, with one heading per
// non-empty section. The "Add a link" row always comes first so a fresh install
// Tests call this seam directly; it is kept for their table cases.
// has an obvious next step.
func downloadRowsFor(tab downloadTab) []downloadRow {
	return downloadRowsForItems(tab, downloadPanelItems())
}

// downloadRowsForItems builds rows from one queue snapshot. The render path
// shares that snapshot with its header and tabs instead of sorting it again.
func downloadRowsForItems(tab downloadTab, items []downloadItem) []downloadRow {
	rows := []downloadRow{{
		add:     true,
		section: "",
	}}
	add := func(section string, it downloadItem, first bool) {
		row := downloadRow{item: it, browser: it.Kind == downloadKindFile, section: ""}
		if first {
			row.section = section
		}
		rows = append(rows, row)
	}
	groups := []struct {
		name   string
		status downloadStatus
	}{
		{"Downloading", downloadActive},
		{"Queued", downloadQueued},
		{"Failed", downloadFailed},
		{"Saved", downloadDone},
	}
	if tab == downloadTabActive {
		groups = groups[:2]
	}
	if tab == downloadTabSaved {
		groups = groups[3:]
	}
	for _, g := range groups {
		// The heading carries its count ("FAILED · 2"), so scrolling a long
		// list answers "how much is stuck" without remembering the tab label.
		n := 0
		for _, it := range items {
			if it.Status == g.status {
				n++
			}
		}
		name := g.name
		if n > 0 {
			name = fmt.Sprintf("%s · %d", g.name, n)
		}
		first := true
		if g.status == downloadFailed && n > 0 {
			// One row heads the failed group and retries every row in it, so a
			// stuck queue clears with one press instead of one press per row.
			rows = append(rows, downloadRow{retryAll: true, section: name})
			first = false
		}
		for _, it := range items {
			if it.Status != g.status {
				continue
			}
			add(name, it, first)
			first = false
		}
	}
	return rows
}

// downloadPanelItems is the media queue plus browser saves. The panel is the
// one place both kinds share; Media and the activity strip stay media-only.
func downloadPanelItems() []downloadItem {
	items := downloadsSnapshot()
	lib, _, loaded := dlLibrarySnapshot()
	if loaded {
		items = downloadMergeLibrary(items, lib)
	}
	return append(items, browserDownloadsSnapshot()...)
}

// downloadRowCountFor counts only real tracks, for the empty-state checks.
func downloadRowCount(rows []downloadRow) int {
	n := 0
	for _, r := range rows {
		if !r.add && !r.retryAll {
			n++
		}
	}
	return n
}

// downloadCursorRows refreshes the rows and keeps the highlight on a real row.
func downloadCursorRows() []downloadRow {
	return downloadCursorRowsForItems(downloadPanelItems())
}

func downloadCursorRowsForItems(items []downloadItem) []downloadRow {
	rows := downloadRowsForItems(dlPanel.tab, items)
	dlPanel.rows = rows
	if dlPanel.cursor >= len(rows) {
		dlPanel.cursor = len(rows) - 1
	}
	if dlPanel.cursor < 0 {
		dlPanel.cursor = 0
	}
	return rows
}

func downloadPanelMove(delta int) {
	rows := downloadCursorRows()
	if len(rows) == 0 {
		return
	}
	next := dlPanel.cursor + delta
	if next < 0 {
		next = 0
	}
	if next >= len(rows) {
		next = len(rows) - 1
	}
	if next == dlPanel.cursor {
		return
	}
	dlPanel.cursor = next
	PlayNavSound()
}

// downloadPanelTab switches tabs and starts the list from the top; a cursor
// carried across tabs would point at a different track than the one under the
// user's thumb.
func downloadPanelTab(t downloadTab) {
	if dlPanel.tab == t {
		return
	}
	dlPanel.tab = t
	dlPanel.cursor = 0
	dlPanel.scroll = 0
	dlPanel.rows = downloadCursorRows()
	PlayNavSound()
}

func downloadPanelCycleTab(delta int) {
	tabs := []downloadTab{downloadTabAll, downloadTabActive, downloadTabSaved}
	idx := 0
	for i, t := range tabs {
		if t == dlPanel.tab {
			idx = i
		}
	}
	idx = (idx + delta + len(tabs)) % len(tabs)
	downloadPanelTab(tabs[idx])
}

// downloadPanelActivate runs the focused row.
func downloadPanelActivate(config *Config) {
	rows := downloadCursorRows()
	if dlPanel.cursor < 0 || dlPanel.cursor >= len(rows) {
		return
	}
	row := rows[dlPanel.cursor]
	if row.add {
		vkOpenDownloadLink()
		return
	}
	if row.retryAll {
		downloadPanelRetryAll()
		return
	}
	if row.browser {
		switch row.item.Status {
		case downloadFailed:
			if browserDownloadRetry(row.item.ID) {
				ShowToast("Retrying "+row.item.displayTitle(), ToastKindInfo)
			} else {
				ShowToast("That download can't be retried", ToastKindInfo)
			}
		case downloadDone:
			if info, err := os.Stat(row.item.Path); err != nil || info.Size() == 0 {
				ShowToast("That file is no longer in Downloads", ToastKindWarning)
				return
			}
			closeDownloadsPanel()
			chatOpenLocalFile(config, row.item.Path)
		case downloadQueued:
			ShowToast("Waiting for the downloads in progress — X cancels", ToastKindInfo)
		default:
			ShowToast("Still downloading — X cancels", ToastKindInfo)
		}
		return
	}
	if row.item.libraryID != "" {
		if info, err := os.Stat(row.item.Path); err != nil || info.Size() == 0 {
			ShowToast("That file is no longer on the card", ToastKindWarning)
			dlLibraryRefresh()
			return
		}
		closeDownloadsPanel()
		if row.item.Kind == downloadKindVideo {
			playStream(config, row.item.Path)
			return
		}
		openAudioPlayer(config, row.item.Path)
		return
	}
	it, ok := downloadFocused(row.item.ID)
	if !ok {
		return
	}
	switch it.Status {
	case downloadFailed:
		if downloadRetry(it.ID) {
			ShowToast("Retrying "+it.displayTitle(), ToastKindInfo)
		} else if downloadsHas(it.URL, it.Kind) {
			// The page was queued again meanwhile; that row is the one to wait for.
			ShowToast(dlAlreadyQueuedNotice, ToastKindInfo)
		}
	case downloadDone:
		if info, err := os.Stat(it.Path); err != nil || info.Size() == 0 {
			ShowToast("That file is no longer on the card", ToastKindWarning)
			return
		}
		closeDownloadsPanel()
		if it.Kind == downloadKindVideo {
			// Saved videos play in the embedded player, on the scene that owns
			// it, exactly like a stream.
			playStream(config, it.Path)
			return
		}
		openAudioPlayer(config, it.Path)
	case downloadQueued:
		if it.Paused {
			if downloadPauseRow(it.ID, false) {
				ShowToast("Resumed "+it.displayTitle(), ToastKindInfo)
			}
			return
		}
		if downloadsPaused() {
			downloadSetPaused(false)
			ShowToast("Resumed the queue", ToastKindInfo)
			return
		}
		ShowToast("Waiting for the downloads in progress", ToastKindInfo)
	case downloadActive:
		// A row that looks stuck is started again from here: its partial
		// file stays, so the new run continues instead of starting over.
		if downloadRestartRow(it.ID) {
			ShowToast("Restarting "+it.displayTitle(), ToastKindInfo)
			return
		}
		ShowToast("Still downloading", ToastKindInfo)
	default:
		ShowToast("Still downloading", ToastKindInfo)
	}
}

// downloadPanelRetryAll retries every failed row in the panel with one press.
func downloadPanelRetryAll() {
	n := downloadRetryAllFailed()
	if n > 0 {
		ShowToast("Retrying "+pluralizeCount(n, "download", "downloads"), ToastKindInfo)
		PlayNavSound()
	} else {
		ShowToast("Nothing failed to retry", ToastKindInfo)
	}
	downloadCursorRows()
}

// downloadPanelRemove forgets the focused media row (and deletes its file). A
// running browser save is canceled instead; a finished browser row is only
// forgotten, because its file belongs to the user's Downloads folder.
func downloadPanelRemove() {
	rows := downloadCursorRows()
	if dlPanel.cursor < 0 || dlPanel.cursor >= len(rows) {
		return
	}
	row := rows[dlPanel.cursor]
	if row.add || row.retryAll {
		return
	}
	if row.item.libraryID != "" {
		if e, ok := dlLibraryRemove(row.item.libraryID); ok {
			PlayBackSound()
			ShowToast("Removed "+dlShortTitle(e.Title, 40)+" · freed "+humanBytes(e.Size), ToastKindInfo)
			downloadCursorRows()
		}
		return
	}
	if row.browser {
		if browserDownloadCancel(row.item.ID) {
			PlayBackSound()
			ShowToast("Download canceled", ToastKindInfo)
			downloadCursorRows()
			return
		}
		if browserDownloadForget(row.item.ID) {
			PlayBackSound()
			if row.item.Status == downloadDone {
				ShowToast("Removed from the list — file kept in Downloads", ToastKindInfo)
			} else {
				ShowToast("Removed from downloads", ToastKindInfo)
			}
			downloadCursorRows()
		}
		return
	}
	// A running row is cancelled, not deleted: it pauses where it is, so A
	// starts it again and the bytes already on the card are kept.
	if row.item.Status == downloadActive {
		if downloadPauseRow(row.item.ID, true) {
			PlayBackSound()
			ShowToast("Download canceled — A starts it again", ToastKindInfo)
			downloadCursorRows()
		}
		return
	}
	if downloadRemove(row.item.ID) {
		PlayBackSound()
		ShowToast("Removed from downloads", ToastKindInfo)
		downloadCursorRows()
	}
}

// downloadPanelTogglePriority marks the focused queued row as high priority, so it
// jumps ahead of the other waiting rows. Pressing it again clears the flag.
func downloadPanelTogglePriority() {
	rows := downloadCursorRows()
	if dlPanel.cursor < 0 || dlPanel.cursor >= len(rows) {
		return
	}
	row := rows[dlPanel.cursor]
	if row.add || row.retryAll || row.browser || row.item.libraryID != "" {
		ShowToast("Only queued downloads can be prioritised", ToastKindInfo)
		return
	}
	it, ok := downloadFocused(row.item.ID)
	if !ok || it.Status != downloadQueued {
		ShowToast("Only queued downloads can be prioritised", ToastKindInfo)
		return
	}
	if downloadSetPriority(it.ID, !it.Priority) {
		if !it.Priority {
			ShowToast("High priority: "+it.displayTitle(), ToastKindInfo)
		} else {
			ShowToast("Priority cleared: "+it.displayTitle(), ToastKindInfo)
		}
		PlayNavSound()
		downloadCursorRows()
		return
	}
	ShowToast("Could not change priority", ToastKindWarning)
}

// downloadPanelTogglePause is Y: one press stops the transfer and one resumes it.
func downloadPanelTogglePause() {
	paused := downloadsPaused()
	downloadSetPaused(!paused)
	if paused {
		ShowToast("Resuming downloads", ToastKindInfo)
	} else {
		ShowToast("Queue paused", ToastKindInfo)
	}
	PlayNavSound()
}

// downloadPanelHeaderStatus is the header's aside line. While files arrive it
// is the live read-out (how many, how fast, when they are done). While any row
// waits or failed it is the queue's counts, because "1 failed" is the reason to
// open this panel; the panel's own explanation is left for the state where
// every row is saved, so it never hides a problem. A short window always gets
// the counts: it has no room for the sentence.
func downloadPanelHeaderStatus(items []downloadItem, compact bool) string {
	active, queued, failed, _ := downloadCounts(items)
	if !compact {
		if live := downloadPanelLiveSummary(items); live != "" {
			return live
		}
	}
	if compact || active+queued+failed > 0 {
		return downloadPanelStatusForItems(items)
	}
	return "Saved audio, video and files stay in Downloads"
}

// downloadPanelStatusForItems summarises the queue for the compact header.
func downloadPanelStatusForItems(items []downloadItem) string {
	active, queued, failed, done := downloadCounts(items)
	mediaPending := false
	// A row held back on its own says so at the top too: the queue is not
	// paused as a whole, but one file is waiting for the player.
	rowPaused := false
	for _, it := range items {
		if it.Kind != downloadKindFile && it.Paused && it.Status == downloadQueued {
			rowPaused = true
		}
		if it.Kind != downloadKindFile && (it.Status == downloadActive || it.Status == downloadQueued) {
			mediaPending = true
		}
	}
	var parts []string
	if active > 0 {
		parts = append(parts, fmt.Sprintf("%d downloading", active))
	}
	if queued > 0 {
		parts = append(parts, fmt.Sprintf("%d queued", queued))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	if done > 0 {
		parts = append(parts, fmt.Sprintf("%d saved", done))
	}
	if len(parts) == 0 {
		return hintSentence("Nothing queued — press %s on “Add a link” to save a track or file", "A", "Add")
	}
	status := strings.Join(parts, " · ")
	if (downloadsPaused() || rowPaused) && mediaPending {
		status = "Paused · " + status
	}
	return status
}

// ── Input ────────────────────────────────────────────────────────────────────

// handleDownloadsKey consumes every key while the panel is open, so nothing
// underneath reacts behind the modal.
func handleDownloadsKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !dlPanel.open {
		return false
	}
	// Space on the add-link row opens the link keyboard: its space must not
	// be typed into the link (vkopenertext.go).
	wasOpen := virtualKeyboardActive
	defer vkDropOpenerText(e, wasOpen)
	switch e.Keysym.Sym {
	case sdl.K_UP:
		downloadPanelMove(-1)
	case sdl.K_DOWN:
		downloadPanelMove(1)
	case sdl.K_LEFT:
		downloadPanelCycleTab(-1)
	case sdl.K_RIGHT:
		downloadPanelCycleTab(1)
	case sdl.K_TAB:
		// Tab is the keyboard twin of the pad's L1/R1 tab switch, as the
		// keyboard hints name it (inputhints.go); Shift+Tab goes back.
		if e.Keysym.Mod&sdl.KMOD_SHIFT != 0 {
			downloadPanelCycleTab(-1)
		} else {
			downloadPanelCycleTab(1)
		}
	case sdl.K_RETURN, sdl.K_SPACE:
		downloadPanelActivate(config)
	case sdl.K_x:
		downloadPanelRemove()
	case sdl.K_y:
		downloadPanelTogglePause()
	case sdl.K_p:
		downloadPanelTogglePriority()
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		closeDownloadsPanel()
	}
	return true
}

func ctrlDownloadsPanel(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || !dlPanel.open {
		return false
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		downloadPanelMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		downloadPanelMove(1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT, sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		downloadPanelCycleTab(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		downloadPanelCycleTab(1)
	case sdl.CONTROLLER_BUTTON_A:
		downloadPanelActivate(config)
	case sdl.CONTROLLER_BUTTON_X:
		downloadPanelRemove()
	case sdl.CONTROLLER_BUTTON_Y:
		downloadPanelTogglePause()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		closeDownloadsPanel()
	default:
		return false
	}
	return true
}

// handleDownloadsMouse selects a row or tab, and closes the panel on a click
// outside it.
func handleDownloadsMouse(mx, my int32, config *Config) bool {
	if !dlPanel.open {
		return false
	}
	for i, rect := range dlPanel.tabs {
		if pointInRect(mx, my, rect) {
			downloadPanelTab(downloadTab(i))
			return true
		}
	}
	for _, hit := range dlPanel.hits {
		if pointInRect(mx, my, hit.rect) {
			dlPanel.cursor = hit.index
			downloadPanelActivate(config)
			return true
		}
	}
	if dlPanel.panel.W > 0 && pointInRect(mx, my, dlPanel.panel) {
		return true
	}
	closeDownloadsPanel()
	return true
}

// ── Rendering ────────────────────────────────────────────────────────────────

func renderDownloadsPanel(renderer *sdl.Renderer, config *Config) {
	if !dlPanel.open || renderer == nil {
		return
	}
	small, _ := getCachedFont(config, "small")
	medium, _ := getCachedFont(config, "medium")
	if small == nil {
		return
	}
	if medium == nil {
		medium = small
	}
	// All three panel sections describe the same moment of the queue. A single
	// snapshot avoids three extra sorts and copies on every rendered frame.
	items := downloadPanelItems()
	// A row that is downloading carries a live percentage and speed from its
	// worker goroutine but requests nothing itself. Ask for a frame a few
	// times a second so the bar moves, instead of the one-second safety redraw
	// dirty-frame presentation would otherwise leave it at (dirtyframe.go).
	for _, it := range items {
		if it.Status == downloadActive {
			requestFrameEvery(100)
			break
		}
	}

	panelW := int32(940)
	if panelW > screenWidth-48 {
		panelW = screenWidth - 48
	}
	panelH := int32(620)
	if panelH > screenHeight-40 {
		panelH = screenHeight - 40
	}
	panelX := (screenWidth - panelW) / 2
	panelY := (screenHeight - panelH) / 2
	dlPanel.panel = sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}

	drawOverlayScrim(renderer)

	// Rows are the raised surface, so the panel itself recesses one step for the
	// list to read as separate bands. Radius, border, scrim and inside margin
	// still come from the shared card.
	// The recessed glass sheet, asked for by name: mapping a theme colour onto
	// it picked the wrong sheet on presets whose surface and raised surface
	// are the same colour (Light).
	drawGlassSheet(renderer, sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}, glassSheetDeepFill())
	drawOverlayCardAccent(renderer, panelX, panelY, panelW)

	const padX = OverlayPadX
	textW := panelW - 2*padX
	// A short window keeps the list usable by dropping the header's aside and
	// the card's legend before it lets the rows shrink.
	compact := panelH < 520

	// The title band is the shared page header: the aside that only fits a full
	// window becomes the status read-out opposite the title, so it moves up and
	// down with the same geometry every other page uses.
	status := downloadPanelHeaderStatus(items, compact)
	header := UIPanelHeader("Downloads", status, "media")
	header.SubtitleColor = ColorTextSecondary()
	if !compact {
		header.StatusColor = ColorTextTertiary()
	}
	// A failed row is the one thing in this panel that needs the eye first:
	// while nothing downloads, the aside turns to the warning ink so the
	// header repeats what the row says instead of staying quiet.
	if active, _, failed, _ := downloadCounts(items); failed > 0 && active == 0 {
		header.StatusColor = ColorToastWarn
	}
	header = overlayHeaderOnCard(header, sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH})
	UIPageHeaderDraw(renderer, config, header)

	cardH := downloadStorageCardHeight(small, !compact)
	cardY := panelY + UIPanelHeaderBand(config, header, 14)
	drawDownloadStorageCard(renderer, config, small, sdl.Rect{X: panelX + padX, Y: cardY, W: textW, H: cardH}, !compact)

	tabY := cardY + cardH + 12
	drawDownloadTabs(renderer, config, small, panelX+padX, tabY, textW, items)

	rows := downloadCursorRowsForItems(items)
	dlPanel.hits = dlPanel.hits[:0]

	footerH := int32(30)
	listTop, listBottom := downloadListBounds(tabY+int32(small.Height())+16, panelY+panelH-footerH-8)
	// Rows keep a readable height and the list scrolls instead of shrinking:
	// squeezing six rows into the panel used to push the detail line out of its
	// row and under the next section heading.
	rowH := int32(68)
	gap := int32(8)
	sectionH := int32(24)
	if avail := listBottom - listTop; avail < 2*(rowH+gap)+sectionH {
		rowH = 50
		if avail < 2*(rowH+gap)+sectionH {
			rowH = 44
		}
	}

	// Section headers are sparse (at most one per status group), so derive a
	// row's offset from its index instead of allocating an offsets slice for the
	// whole saved-media queue on every frame.
	sectionStarts := downloadSectionStarts(rows)
	visibleH := listBottom - listTop
	totalH := downloadRowOffset(len(rows), sectionStarts, rowH, gap, sectionH)
	maxScroll := totalH - visibleH
	if maxScroll < 0 {
		maxScroll = 0
	}
	want := downloadRowOffset(dlPanel.cursor, sectionStarts, rowH, gap, sectionH) + rowH + gap - visibleH
	if want > dlPanel.scroll {
		dlPanel.scroll = want
	}
	if below := downloadRowOffset(dlPanel.cursor, sectionStarts, rowH, gap, sectionH); below < dlPanel.scroll {
		dlPanel.scroll = below
	}
	if dlPanel.scroll > maxScroll {
		dlPanel.scroll = maxScroll
	}
	if dlPanel.scroll < 0 {
		dlPanel.scroll = 0
	}

	// Draw the list inside its own clip rectangle: a row that only half fits at
	// the bottom is cut off cleanly instead of painting over the footer, and a
	// scrolled heading cannot leak into the tabs above.
	listRect := sdl.Rect{X: panelX + padX - 14, Y: listTop, W: textW + 28, H: listBottom - listTop}
	renderer.SetClipRect(&listRect)
	firstRow, endRow := downloadVisibleRowRange(rows, dlPanel.scroll, visibleH, rowH, gap, sectionH, sectionStarts)
	for i := firstRow; i < endRow; i++ {
		row := rows[i]
		ry := listTop + downloadRowOffset(i, sectionStarts, rowH, gap, sectionH) - dlPanel.scroll
		if row.section != "" {
			if sy := ry - sectionH; sy >= listTop && sy+sectionH <= listBottom {
				drawDownloadSectionLabel(renderer, config, row.section, panelX+padX, sy, textW)
			}
		}
		rect := sdl.Rect{X: panelX + padX, Y: ry, W: textW, H: rowH}
		if ry+rowH > listTop && ry < listBottom {
			dlPanel.hits = append(dlPanel.hits, downloadHit{index: i, rect: rect})
		}
		if row.add {
			drawDownloadAddRow(renderer, config, small, medium, rect, i == dlPanel.cursor)
			continue
		}
		if row.retryAll {
			drawDownloadRetryAllRow(renderer, config, small, medium, rect, i == dlPanel.cursor)
			continue
		}
		drawDownloadItemRow(renderer, config, small, medium, rect, row.item, i == dlPanel.cursor)
	}
	renderer.SetClipRect(nil)

	if downloadRowCount(rows) == 0 && dlPanel.tab != downloadTabAll {
		msg := "Nothing saved yet"
		if dlPanel.tab == downloadTabActive {
			msg = "Nothing downloading"
		}
		// The panel is narrower than the sentence at a large text scale; keep
		// the empty state inside the card instead of letting it run off.
		msg = ellipsize(small, msg, panelW-2*padX)
		mw, _, _ := measureUIText(small, msg)
		renderText(renderer, config, small, msg, ColorTextTertiary(),
			panelX+(panelW-int32(mw))/2, listTop+rowH+gap+12)
	}

	pauseLabel := "Pause media"
	if downloadsPaused() {
		pauseLabel = "Resume"
	}
	removeLabel := "Remove"
	openLabel := "Open"
	if dlPanel.cursor >= 0 && dlPanel.cursor < len(rows) {
		row := rows[dlPanel.cursor]
		if row.browser && (row.item.Status == downloadActive || row.item.Status == downloadQueued) {
			removeLabel = "Cancel"
		}
		// The action line names what A does to this row, so Restart, Resume,
		// Retry and Retry all are found without a manual.
		if row.retryAll {
			openLabel = "Retry all"
		} else if row.browser {
			if row.item.Status == downloadFailed {
				openLabel = "Retry"
			}
		} else {
			switch {
			case row.item.Status == downloadActive:
				openLabel, removeLabel = "Restart", "Cancel"
			case row.item.Status == downloadQueued && row.item.Paused:
				openLabel = "Resume"
			case row.item.Status == downloadFailed:
				openLabel = "Retry"
			}
		}
	}
	footer := hintLine(FooterHint{"A", openLabel}, FooterHint{"X", removeLabel},
		FooterHint{"Y", pauseLabel}, FooterHint{"L1/R1", "Tabs"}, FooterHint{"B", "Close"})
	// The five hints do not fit a narrow window at a large text scale; the
	// footer ellipsizes rather than running off both edges of the panel.
	footer = ellipsize(small, footer, panelW-2*padX)
	fw, _, _ := measureUIText(small, footer)
	renderText(renderer, config, small, footer, ColorTextTertiary(),
		panelX+(panelW-int32(fw))/2, panelY+panelH-footerH+2)
}

// downloadSectionStarts records only the sparse indices at which a section
// heading precedes a row. Downloads has at most four status groups, independent
// of how many saved items the user has.
func downloadSectionStarts(rows []downloadRow) []int {
	starts := make([]int, 0, 4)
	for i := range rows {
		if rows[i].section != "" {
			starts = append(starts, i)
		}
	}
	return starts
}

// downloadRowOffset is a row's top position in the unscrolled list. A section
// heading occupies space immediately before its first row.
func downloadRowOffset(index int, sectionStarts []int, rowH, gap, sectionH int32) int32 {
	offset := int32(index) * (rowH + gap)
	for _, start := range sectionStarts {
		if start > index {
			break
		}
		offset += sectionH
	}
	return offset
}

// downloadListBounds is the list viewport's top and bottom for a panel. When
// the tabs and the storage card have already used the panel there is no room
// for a row, so the viewport collapses onto the panel's bottom edge: the old
// fallback (listTop + rowH) pushed the clipped list past the panel's own
// footer and the last row painted over the card frame.
func downloadListBounds(listTop, panelBottom int32) (top, bottom int32) {
	if panelBottom <= listTop {
		return panelBottom, panelBottom
	}
	return listTop, panelBottom
}

// downloadVisibleRowRange returns the row indices that overlap the viewport.
// Binary searches keep the draw/hit-test loop proportional to the rows on
// screen, not to the size of the saved queue.
func downloadVisibleRowRange(rows []downloadRow, scroll, visibleH, rowH, gap, sectionH int32, sectionStarts []int) (int, int) {
	first := sort.Search(len(rows), func(i int) bool {
		return downloadRowOffset(i, sectionStarts, rowH, gap, sectionH)+rowH > scroll
	})
	end := sort.Search(len(rows), func(i int) bool {
		return downloadRowOffset(i, sectionStarts, rowH, gap, sectionH) >= scroll+visibleH
	})
	if end < first {
		end = first
	}
	return first, end
}

// drawDownloadTabs paints the tab strip and records each tab's hit rect. The
// active tab is named in the accent colour with a short underline, matching the
// top bar's navigation, and carries its count so an empty tab is obvious.
func drawDownloadTabs(renderer *sdl.Renderer, config *Config, font *ttf.Font, x, y, w int32, items []downloadItem) {
	if font == nil {
		return
	}
	active, queued, failed, done := downloadCounts(items)
	tabs := []struct {
		tab   downloadTab
		count int
	}{
		{downloadTabAll, active + queued + failed + done},
		{downloadTabActive, active + queued},
		{downloadTabSaved, done},
	}
	dlPanel.tabs = dlPanel.tabs[:0]
	cx := x
	for _, entry := range tabs {
		label := downloadTabLabel(entry.tab)
		if entry.count > 0 {
			label = fmt.Sprintf("%s %d", label, entry.count)
		}
		tw, th, err := measureUIText(font, label)
		if err != nil {
			continue
		}
		// A tab that does not fit is shortened, not dropped: a hidden tab is
		// a list the user cannot reach at all.
		if avail := x + w - cx - 16; avail < int32(tw) && avail >= 40 {
			label = ellipsize(font, label, avail)
			tw, _, _ = measureUIText(font, label)
		} else if avail < 40 {
			break
		}
		dlPanel.tabs = append(dlPanel.tabs, sdl.Rect{
			X: cx - 8, Y: y - 6, W: int32(tw) + 16, H: int32(th) + 14,
		})
		color := ColorTextTertiary()
		if entry.tab == dlPanel.tab {
			color = ColorTextPrimary()
		}
		renderText(renderer, config, font, label, color, cx, y)
		if entry.tab == dlPanel.tab {
			drawTabUnderline(renderer, sdl.Rect{X: cx - 8, Y: y - 6, W: int32(tw) + 16, H: int32(th) + 14})
		}
		cx += int32(tw) + 30
		if cx > x+w {
			break
		}
	}
}

// downloadStorageCardHeight is the height the SD card needs at this font: the
// title row, the bar with padding, and (when shown) the legend row. Fixed
// offsets used to put the bar through the text and clip the legend at higher
// accessibility scales.
func downloadStorageCardHeight(font *ttf.Font, showLegend bool) int32 {
	if font == nil {
		return 92
	}
	h := 24 + int32(font.Height()) + 10 + 8 + 10
	if showLegend {
		h += int32(font.Height())
	}
	return h
}

// drawDownloadStorageCard paints the SD card summary: capacity on the right,
// a segmented usage bar, and a legend under it. The internal layout is driven
// by the font's own height, so every row keeps its breathing room at any
// text scale instead of a taller font sliding into the next row.
func drawDownloadStorageCard(renderer *sdl.Renderer, config *Config, font *ttf.Font, rect sdl.Rect, showLegend bool) {
	if font == nil || rect.W <= 0 {
		return
	}
	// Glass on the recessed sheet: the raised glass surface and its hairline.
	fillRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, RadiusMD, glassRaisedFill())
	strokeRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, RadiusMD, 1, glassEdge())

	label := "SD card"
	rowH := int32(font.Height())
	titleY := rect.Y + 12
	// A tiny card glyph: rounded body with a notch, drawn rather than fonted so
	// it renders on every theme.
	iconX := rect.X + 20
	iconY := titleY + rowH/2 - 8
	fillRoundedRect(renderer, iconX, iconY, 22, 16, 3, WithAlpha(ColorTextTertiary(), 160))
	fillRoundedRect(renderer, iconX+14, iconY-3, 6, 4, 1, WithAlpha(ColorTextTertiary(), 160))
	renderText(renderer, config, font, label, ColorTextPrimary(), iconX+32, titleY)

	stats := downloadSpace()
	if summary := downloadSpaceSummary(stats); summary != "" {
		// The title column ends after the icon and its text; past that, the
		// summary ellipsizes so a long reading never slides under the title on
		// a narrow window.
		if avail := rect.X + rect.W - 20 - (iconX + 32 + 24); avail > 0 {
			summary = ellipsize(font, summary, avail)
		}
		if sw, _, err := measureUIText(font, summary); err == nil {
			renderText(renderer, config, font, summary, ColorTextSecondary(),
				rect.X+rect.W-20-int32(sw), titleY)
		}
	}

	barX := rect.X + 20
	barY := titleY + rowH + 10
	barW := rect.W - 40
	barH := int32(8)
	fillRoundedRect(renderer, barX, barY, barW, barH, barH/2, ColorTrack)
	if stats.Available {
		shares := downloadSpaceShares(stats)
		music := int32(shares[0] * float64(barW))
		other := int32(shares[1] * float64(barW))
		if music > 0 {
			fillRoundedRect(renderer, barX, barY, music, barH, barH/2, accentColor)
		}
		if other > 0 {
			renderer.SetDrawColor(WithAlpha(ColorTextTertiary(), 150).R,
				WithAlpha(ColorTextTertiary(), 150).G,
				WithAlpha(ColorTextTertiary(), 150).B, 150)
			renderer.FillRect(&sdl.Rect{X: barX + music, Y: barY, W: other, H: barH})
		}
	}

	if !showLegend {
		return
	}
	legendY := barY + barH + 10
	baseY := legendY + rowH/2 - 8
	value := func(n int64) string {
		if !stats.Available {
			return "—"
		}
		return humanBytes(n)
	}
	entries := []struct {
		label string
		value string
		color sdl.Color
	}{
		// Both saved folders are counted here: "Downloads" is the app's own
		// media, audio and video together.
		{"Downloads", value(stats.Music), accentColor},
		{"Other", value(stats.Other), WithAlpha(ColorTextTertiary(), 150)},
		{"Free", value(stats.Free), trackSwatch()},
	}
	lx := barX
	for _, e := range entries {
		// An entry that does not fit would run under the card's right edge at a
		// large text scale; stop before it instead of painting half a legend.
		lw, _, _ := measureUIText(font, e.label)
		vw, _, _ := measureUIText(font, e.value)
		if lx+16+int32(lw)+6+int32(vw) > rect.X+rect.W-20 {
			break
		}
		fillRoundedRect(renderer, lx, baseY, 10, 10, 3, e.color)
		renderText(renderer, config, font, e.label, ColorTextTertiary(), lx+16, legendY)
		valueX := lx + 16 + int32(lw) + 6
		renderText(renderer, config, font, e.value, ColorTextSecondary(), valueX, legendY)
		lx = valueX + int32(vw) + 20
	}
}

// drawDownloadSectionLabel paints a group heading with a hairline, like the
// Tools panel, so the list reads in sections without spending a row on a rule.
func drawDownloadSectionLabel(renderer *sdl.Renderer, config *Config, title string, x, y, w int32) {
	font := FontForRole(config, TypeLabel)
	if font == nil {
		return
	}
	label := strings.ToUpper(title)
	tw, th, _ := measureUIText(font, label)
	renderText(renderer, config, font, label, ColorTextTertiary(), x, y+2)
	if lx := x + int32(tw) + 12; lx < x+w {
		renderer.SetDrawColor(ColorBorder.R, ColorBorder.G, ColorBorder.B, 80)
		renderer.FillRect(&sdl.Rect{X: lx, Y: y + 2 + int32(th)/2, W: x + w - lx, H: 1})
	}
}

// downloadTileColors gives a row's art tile its own two-tone hue, like the
// design: a stable color comes from the title hash, so the same track always
// wears the same tile without any stored state.
func downloadTileColors(it downloadItem) (top, bottom sdl.Color) {
	var h uint32
	for _, r := range it.displayTitle() {
		h = h*31 + uint32(r)
	}
	for _, r := range it.URL {
		h = h*31 + uint32(r)*7
	}
	hue := float64(h%1000) / 1000
	r, g, b := hsvToRGB(hue, 0.55, 0.62)
	top = sdl.Color{R: r, G: g, B: b, A: 255}
	r, g, b = hsvToRGB(hue, 0.58, 0.40)
	bottom = sdl.Color{R: r, G: g, B: b, A: 255}
	return top, bottom
}

// drawDownloadFocusRing paints the outline the design uses for the focused
// row: a bright rounded ring just outside the row plus a faint halo, so the
// selection reads on a handheld screen even in direct light.
func drawDownloadFocusRing(renderer *sdl.Renderer, rect sdl.Rect) {
	if renderer == nil {
		return
	}
	// Home's focus ring: 3px of accent on the control's lifted edge.
	drawGlassFocusRing(renderer, glassLifted(rect), RadiusMD+glassFocusLift)
}

// drawDownloadAddRow is the first row: paste a link to start a download.
func drawDownloadAddRow(renderer *sdl.Renderer, config *Config, small, medium *ttf.Font, rect sdl.Rect, focused bool) {
	UIListRow(renderer, rect, RadiusMD, focused, false)
	lineH := int32(medium.Height())
	twoLines := rect.H >= lineH+int32(small.Height())+8

	glyph := int32(30)
	if rect.H < lineH+8 {
		glyph = rect.H - 12
	}
	if glyph < 16 {
		glyph = 16
	}
	gx := rect.X + 18
	gy := rect.Y + (rect.H-glyph)/2
	fillRoundedRect(renderer, gx, gy, glyph, glyph, 8, WithAlpha(accentColor, 90))
	// A drawn plus keeps the row independent of the font's glyph coverage.
	plus := int32(2)
	arm := glyph - 16
	if arm < 6 {
		arm = 6
	}
	plusInk := contrastText(accentColor)
	renderer.SetDrawColor(plusInk.R, plusInk.G, plusInk.B, 220)
	renderer.FillRect(&sdl.Rect{X: gx + glyph/2 - plus/2, Y: gy + (glyph-arm)/2, W: plus, H: arm})
	renderer.FillRect(&sdl.Rect{X: gx + (glyph-arm)/2, Y: gy + glyph/2 - plus/2, W: arm, H: plus})

	textX := gx + glyph + 16
	if !twoLines {
		renderText(renderer, config, medium, "Add a link", ColorTextPrimary(),
			textX, rect.Y+(rect.H-lineH)/2)
		return
	}
	renderText(renderer, config, medium, "Add a link", ColorTextPrimary(), textX, rect.Y+6)
	renderText(renderer, config, small, "Paste a link to save its audio for offline listening",
		ColorTextTertiary(), textX, rect.Y+6+lineH)
	if focused {
		drawDownloadFocusRing(renderer, rect)
	}
}

// drawDownloadRetryAllRow is the action row at the head of the failed group:
// one press restarts every failed download in the panel.
func drawDownloadRetryAllRow(renderer *sdl.Renderer, config *Config, small, medium *ttf.Font, rect sdl.Rect, focused bool) {
	UIListRow(renderer, rect, RadiusMD, focused, false)
	lineH := int32(medium.Height())
	twoLines := rect.H >= lineH+int32(small.Height())+8

	glyph := int32(30)
	if rect.H < lineH+8 {
		glyph = rect.H - 12
	}
	if glyph < 16 {
		glyph = 16
	}
	gx := rect.X + 18
	gy := rect.Y + (rect.H-glyph)/2
	fillRoundedRect(renderer, gx, gy, glyph, glyph, 8, WithAlpha(accentColor, 90))
	iconDraw(renderer, "retry", sdl.Rect{X: gx + glyph/4, Y: gy + glyph/4, W: glyph / 2, H: glyph / 2}, contrastText(accentColor))

	textX := gx + glyph + 16
	titleY := rect.Y + (rect.H-lineH)/2
	if twoLines {
		titleY = rect.Y + 6
	}
	renderText(renderer, config, medium, "Retry all failed", ColorTextPrimary(), textX, titleY)
	if twoLines {
		renderText(renderer, config, small, "Start every failed download again",
			ColorTextTertiary(), textX, rect.Y+6+lineH)
	}
	if focused {
		drawDownloadFocusRing(renderer, rect)
	}
}

// drawDownloadItemRow paints one track: title — source, a status on the right,
// and a progress bar while it runs. A short row drops the second line instead
// of letting it spill under the next heading.
func drawDownloadItemRow(renderer *sdl.Renderer, config *Config, small, medium *ttf.Font, rect sdl.Rect, it downloadItem, focused bool) {
	UIListRow(renderer, rect, RadiusMD, focused, false)
	lineH := int32(medium.Height())
	twoLines := rect.H >= lineH+int32(small.Height())+8

	art := int32(36)
	if rect.H-12 < art {
		art = rect.H - 12
	}
	if art < 16 {
		art = 16
	}
	ax := rect.X + 16
	ay := rect.Y + (rect.H-art)/2
	// Two-tone tile in the row's own hue: the design's way of making the queue
	// scannable by color before any text is read.
	top, bottom := downloadTileColors(it)
	fillRoundedRect(renderer, ax, ay, art, art/2, 8, top)
	fillRoundedRect(renderer, ax, ay+art/2, art, art-art/2, 8, bottom)

	statusText, statusColor := downloadRowStatus(it)
	textX := ax + art + 14
	statusW := int32(0)
	if statusText != "" {
		if w, _, err := measureUIText(small, statusText); err == nil {
			statusW = int32(w)
		}
	}
	labelW := rect.X + rect.W - 16 - textX - statusW - 14
	if labelW < 40 {
		labelW = 40
	}

	title := it.displayTitle()
	source := strings.TrimSpace(it.Source)
	if !twoLines && it.Status == downloadFailed && it.Err != "" {
		// A short row has no second line for the reason, so it rides beside
		// the title instead of being lost.
		source = it.Err
	}
	line := title
	titleW, _, _ := measureUIText(medium, title)
	if source != "" && int32(titleW)+24 < labelW {
		line = title + " — " + source
	}
	titleY := rect.Y + 6
	if !twoLines {
		titleY = rect.Y + (rect.H-lineH)/2
	}
	renderText(renderer, config, medium, ellipsize(medium, line, labelW), ColorTextPrimary(), textX, titleY)

	if it.Status == downloadActive {
		// Progress under the title, matching the card's proportions: a track
		// with an unknown size still gets an empty track rather than a bar
		// that lies about being almost done.
		barY := rect.Y + 6 + lineH + 8
		barH := int32(5)
		if !twoLines {
			// One line: the bar becomes a thin strip along the row's bottom.
			barY = rect.Y + rect.H - 7
			barH = 3
		}
		if labelW > 0 {
			fillRoundedRect(renderer, textX, barY, labelW, barH, barH/2, ColorTrack)
			if p := it.percent(); p > 0 {
				fillRoundedRect(renderer, textX, barY, int32(float64(labelW)*p), barH, barH/2, accentColor)
			}
		}
	} else if twoLines {
		if detail := downloadRowDetail(it); detail != "" {
			renderText(renderer, config, small, ellipsize(small, detail, labelW), ColorTextTertiary(),
				textX, rect.Y+6+lineH)
		}
	}

	if statusText != "" {
		renderText(renderer, config, small, statusText, statusColor,
			rect.X+rect.W-16-int32(statusW), rect.Y+(rect.H-smallH(small))/2)
	}
	if focused {
		drawDownloadFocusRing(renderer, rect)
	}
}

// smallH is the font height as an int32 for centering.
func smallH(f *ttf.Font) int32 {
	if f == nil {
		return 0
	}
	return int32(f.Height())
}

// downloadRowStatus is the right-hand column: percent and speed while running,
// "Queued" while waiting, "Saved" once it is on the card, "Failed" otherwise.
func downloadRowStatus(it downloadItem) (string, sdl.Color) {
	switch it.Status {
	case downloadActive:
		// The install card's units (formatInstallSpeed), and the time left:
		// with two files arriving at once, each row says when it is done.
		speed := formatInstallSpeed(it.Speed)
		if it.Total > 0 {
			parts := []string{fmt.Sprintf("%d%%", int(it.percent()*100))}
			if speed != "" {
				parts = append(parts, speed)
			}
			if eta := formatInstallETA(installETA(it.Done, it.Total, it.Speed)); eta != "" {
				parts = append(parts, eta)
			}
			return strings.Join(parts, " · "), ColorTextSecondary()
		}
		if speed != "" {
			return speed, ColorTextSecondary()
		}
		return "Starting…", ColorTextSecondary()
	case downloadQueued:
		if it.Paused || downloadsPaused() {
			return "Paused", ColorToastWarn
		}
		if it.Priority {
			return "High priority", ColorAccent
		}
		return "Queued", ColorTextTertiary()
	case downloadDone:
		return "Saved", ColorToastSuccess
	}
	return "Failed", ColorToastError
}

// downloadRowDetail is the second line under a title for rows without progress.
func downloadRowDetail(it downloadItem) string {
	switch it.Status {
	case downloadFailed:
		if it.Err != "" {
			return it.Err
		}
		return hintSentence("Press %s to retry", "A", "Retry")
	case downloadDone:
		size := humanBytes(it.Done)
		if it.Done <= 0 {
			size = ""
		}
		if it.Kind == downloadKindFile {
			detail := "File · Saved in Downloads"
			if it.Dest != "" {
				detail = "File · Saved in " + it.Dest
			}
			if size != "" {
				detail += " · " + size
			}
			return detail + " · A opens it"
		}
		detail := it.Kind.label() + " · Ready offline"
		if size != "" {
			detail += " · " + size
		}
		return detail + " · A plays it"
	case downloadQueued:
		detail := "Waiting for its turn"
		if it.Paused {
			detail = "Paused · A starts it again"
		}
		if site := videoSiteForURL(it.URL); site != "" {
			detail += " · " + site
		}
		return detail
	}
	return ""
}

// downloadPanelLiveSummary is the header's read-out while files arrive: how
// many, their speed together and when the last should be done ("2
// downloading · 3.4 MB/s · 2m left"); "" while nothing downloads.
func downloadPanelLiveSummary(items []downloadItem) string {
	active := 0
	speed := 0.0
	var left int64
	sized := true
	for _, it := range items {
		if it.Status != downloadActive {
			continue
		}
		active++
		speed += it.Speed
		if it.Total > 0 && it.Done <= it.Total {
			left += it.Total - it.Done
		} else {
			sized = false
		}
	}
	if active == 0 {
		return ""
	}
	parts := []string{fmt.Sprintf("%d downloading", active)}
	if s := formatInstallSpeed(speed); s != "" {
		parts = append(parts, s)
		if sized {
			if eta := formatInstallETA(installETA(0, left, speed)); eta != "" {
				parts = append(parts, eta)
			}
		}
	}
	return strings.Join(parts, " · ")
}
