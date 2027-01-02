package main

// setui.go — the Settings hub: one screen for every setting.
//
// A rail of sections on the left, the open section's rows on the right — the
// layout console settings use, because it shows where everything is at a
// glance and never needs more than two presses to reach a value. Moving
// through the rail previews each section; Right or A steps into its rows; B or
// Left steps back; B on the rail leaves Settings; L1/R1 jump between sections
// from anywhere. Rows are the declarative ones in setmodel.go: switches,
// carousels, links to other screens, text fields and read-outs.
//
// The rail runs in clusters of related sections with a hairline between them,
// and a page shows all its rows under short headings ("Weather", "Low
// battery"); both come from the plan in setplan.go. Search sits above the
// sections: Y (Ctrl+F, or a letter typed on the rail) opens the keyboard and
// the pane lists matching rows from every section as you type (setsearch.go).
//
// The scene answers to "Settings" and to the pages it replaced
// (SettingsGeneral, SettingsAppearance, SettingsSmart), which open it on their
// section, so search results, achievements and old configs still land on the
// right rows. The config elements those scenes carry are left in place — other
// features inject rows there and tests read them — but nothing draws them: the
// hub owns the whole page.
//
// Values are read twice a second and after every change, never per frame, and
// the page's geometry is measured from the fonts, so nothing is cut off on the
// 1024-wide canvas or at 145% text size: labels ellipsize, the rail and the rows
// scroll, and carousels size themselves from their widest value.

import (
	"context"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// setHubSceneNames are the scenes the hub answers to.
var setHubSceneNames = [...]string{"Settings", "SettingsGeneral", "SettingsAppearance", "SettingsSmart"}

// setHubSceneSections is the section each old page name became.
var setHubSceneSections = map[string]string{
	"SettingsGeneral":    "general",
	"SettingsAppearance": "display",
	"SettingsSmart":      "power",
}

// setHubSectionForVisit is the section a visit to scene opens: an old page
// name's own, otherwise the last one. A deep link already chose.
func setHubSectionForVisit(scene string, last int, deepLink bool) int {
	if !deepLink {
		if id, ok := setHubSceneSections[scene]; ok {
			if i := setSectionIndex(id); i >= 0 {
				return i
			}
		}
	}
	return last
}

// setIsHubScene reports whether name is drawn by the hub.
func setIsHubScene(name string) bool {
	for _, n := range setHubSceneNames {
		if n == name {
			return true
		}
	}
	return false
}

// setRowView is one row as last read. The hub refreshes it twice a second and
// after every change; drawing only reads it.
type setRowView struct {
	visible  bool
	disabled bool
	detail   string
	value    string
	on       bool
	index    int
	options  []setOption
	swatch   sdl.Color
}

// setHubState is the hub's navigation and the last frame's geometry.
type setHubState struct {
	visit       context.Context // the scene visit this state belongs to
	scene       string
	cfg         *Config
	section     int
	lastSection int
	deepLink    bool
	// pendingRow is the row a search result asked for; setHubEnter applies it
	// after the first refresh, when the section's rows are known.
	pendingRow   string
	pendingLabel string
	row          int
	inPane       bool
	// follow keeps the focused row in view; the wheel turns it off until the
	// next D-pad or key press, so scrolling with the mouse is not undone.
	follow      bool
	scroll      float64
	target      float64
	railScroll  int32
	rows        []setRow
	views       []setRowView
	viewSection int
	refreshedAt uint64
	dirty       bool
	kbWasOpen   bool
	onSearch    bool     // the rail's Search entry is selected (setsearch.go)
	viewSearch  bool     // the rows on screen are search results
	searchRect  sdl.Rect // the Search entry, for the mouse
	sheet       setSheetState
	railRects   []sdl.Rect
	railY       []int32  // each section's top in the rail's content, clusters apart
	railRect    sdl.Rect // the scrolling section list, for its scrollbar and tests
	railBar     sdl.Rect
	rowRects    []sdl.Rect
	rowParts    []setCarouselParts
	rowClip     []uint8
	rowHeads    []int32 // the height of the group heading drawn above a row, 0 for none
	listRect    sdl.Rect
	// The focused row grows to show its whole description when one line
	// cuts it (setHubDetailLines): expandRow is that row (-1 for none),
	// expandLines how many description lines its height was laid out for,
	// and rowBaseH the height of every other row, which sizes the controls.
	expandRow   int
	expandLines int
	rowBaseH    int32
	// detailWrap is the last setHubDetailLines answer: the focused row's
	// description is wrapped twice a frame (to lay the row out, then to draw
	// it) and wrapping allocates, so the same question gets the same lines.
	detailWrap setHubDetailWrap
}

// setHubDetailWrap is one remembered wrap: the font, text, width and
// language it was made for, and its lines. Callers must not change lines.
type setHubDetailWrap struct {
	font   *ttf.Font
	detail string
	width  int32
	lang   *uiCatalog
	lines  []string
	cut    bool
}

var setHub = setHubState{viewSection: -1, expandRow: -1}

// setHubRefreshMs is how often the rows re-read their values while the page is
// up: often enough that a probe (Bluetooth, the snap count) lands quickly, rare
// enough that reading a value never costs a frame.
const setHubRefreshMs = 500

// setHubFonts are the hub's type sizes for one frame. They are looked up every
// frame (a cache hit) because the text size setting can change them.
type setHubFonts struct {
	rail, title, sub, label, detail, value *ttf.Font
}

func setHubLoadFonts(c *Config) (setHubFonts, bool) {
	f := setHubFonts{
		rail:   FontForRole(c, TypeBody),
		title:  FontForRole(c, TypeHeading),
		sub:    FontForRole(c, TypeLabel),
		label:  FontForRole(c, TypeBody),
		detail: FontForRole(c, TypeLabel),
		value:  FontForRole(c, TypeBody),
	}
	ok := f.rail != nil && f.title != nil && f.sub != nil && f.label != nil && f.detail != nil && f.value != nil
	return f, ok
}

// setHubSceneName is the scene on screen.
func setHubSceneName(c *Config) string {
	if c == nil || currentSceneIndex < 0 || currentSceneIndex >= len(c.Scenes) {
		return ""
	}
	return c.Scenes[currentSceneIndex].Name
}

// ── Visits ────────────────────────────────────────────────────────────────

// setHubEnsureVisit starts a new visit when the scene was (re)entered: the
// scene-work generation changes on every transition, which is the one signal
// that covers every way of arriving here. A different config (a reload, or a
// test drawing its own) is a new visit too: the rows read from the old one.
func setHubEnsureVisit(c *Config) {
	scene := setHubSceneName(c)
	if ctx := sceneWorkContext(); ctx != setHub.visit || scene != setHub.scene || c != setHub.cfg {
		setHubEnter(c, ctx, scene)
	}
}

// setHubEnter resets the page for a visit: the last section used (or the one a
// legacy page name or setOpenSection asked for), the rail focused unless the
// visit was a deep link, and every source the rows read refreshed once.
func setHubEnter(c *Config, ctx context.Context, scene string) {
	setHub.visit = ctx
	setHub.scene = scene
	setHub.cfg = c
	deep := setHub.deepLink
	section := setHubSectionForVisit(scene, setHub.lastSection, deep)
	pendingRow, pendingLabel := setHub.pendingRow, setHub.pendingLabel
	setHub.pendingRow, setHub.pendingLabel = "", ""
	setHub.deepLink = false

	if section < 0 || section >= len(setSections()) {
		section = 0
	}
	setHub.section = section
	setHub.lastSection = section
	setHub.inPane = false
	setHub.row = 0
	setHub.follow = true
	setHub.scroll, setHub.target = 0, 0
	setHub.railScroll = 0
	setHub.sheet.open = false
	// A confirmation left up on an earlier visit does not come back with it.
	if tbxSheet.open && setIsHubScene(tbxSheet.scene) {
		tbxCloseSheet()
	}
	setHub.onSearch = false
	setSearchReset()
	// The time-zone picker closes too, unless a deep link opened it for this
	// visit (tzpicker.go).
	tzPickerHubEnter()
	clockSheetHubEnter()
	colourPickHubEnter()
	setHub.viewSection = -1
	if c != nil {
		// A real arrival (the transition that opened this scene, not a redraw)
		// refreshes what the rows read in the background: Quick Settings
		// probes the radios and levels off-thread, and the Video snaps row gets
		// a fresh count. The page drains both as it refreshes. The cookie rows
		// read the jar live, so the old page's re-seed of its label is not
		// needed.
		if currentSceneWorkName() == scene {
			qsSyncFromConfig(c)
			snapClipCountRefresh(snapPreviewRoot(c))
		}
		a11ySyncFromTheme(c)
		LoadPlugins(c)
	}
	setHubRefresh(c)
	if deep {
		setHubEnterPane(false)
		setHubFocusRow(pendingRow, pendingLabel)
	}
	// Chat's "Add key" lands on the Groq key row with its sheet open
	// (groqkey_sheet.go).
	groqKeyHubEnter(c)
}

// ── Reading the rows ──────────────────────────────────────────────────────

// setHubRefresh re-reads the open section's rows.
func setHubRefresh(c *Config) {
	sections := setSections()
	if setHub.section < 0 || setHub.section >= len(sections) {
		setHub.section = 0
	}
	qsDrainProbe()
	// The legacy page's Video snaps value ($gameSnapsLabel) follows the count
	// the same way it did when that page was drawn, for anything that still
	// substitutes it.
	snapPreviewSyncRow(c)
	setHub.viewSearch = setHub.onSearch
	if setHub.onSearch {
		// The Search entry's pane: the results, read like any rows.
		setHub.rows, setHub.views = setSearchRows(c)
	} else {
		// A section shows every row it has (setessentials.go).
		sec := sections[setHub.section]
		rows := setSectionRows(c, sec)
		views := make([]setRowView, len(rows))
		for i := range rows {
			views[i] = setHubReadRow(c, rows[i])
		}
		setHub.rows, setHub.views = rows, views
	}
	setHub.viewSection = setHub.section
	setHub.refreshedAt = sdl.GetTicks64()
	setHub.dirty = false
	setHubFixRow()
}

// setHubReadRow reads one row's state.
func setHubReadRow(c *Config, row setRow) setRowView {
	v := setRowView{index: -1}
	if c == nil {
		return v
	}
	v.visible = setRowShown(c, row)
	if !v.visible {
		return v
	}
	v.disabled = row.Disabled != nil && row.Disabled(c)
	if row.Detail != nil {
		v.detail = row.Detail(c)
	}
	switch row.Kind {
	case setKindToggle:
		if row.Get != nil {
			v.on = row.Get(c)
		}
	case setKindChoice:
		if row.Options != nil {
			v.options = row.Options(c)
		}
		if row.Current != nil {
			v.index = row.Current(c)
		}
		if v.index >= 0 && v.index < len(v.options) {
			o := v.options[v.index]
			v.value = o.Label
			if col, ok := parseHexColor(o.Swatch); ok {
				v.swatch = col
			}
		} else {
			v.index = -1
			v.value = "—"
			if row.Value != nil {
				v.value = row.Value(c)
			}
			if colorSettingVariables[row.Field] {
				rgb := effectiveThemeColor(c, row.Field)
				v.swatch = sdl.Color{R: uint8(rgb.R), G: uint8(rgb.G), B: uint8(rgb.B), A: 255}
			}
		}
	default:
		if row.Value != nil {
			v.value = row.Value(c)
		}
	}
	return v
}

// setHubRowVisible reports whether row i is shown.
func setHubRowVisible(i int) bool {
	return i >= 0 && i < len(setHub.views) && setHub.views[i].visible
}

// setHubStep is the next shown row from i in dir, or -1.
func setHubStep(i, dir int) int {
	for j := i + dir; j >= 0 && j < len(setHub.views); j += dir {
		if setHub.views[j].visible {
			return j
		}
	}
	return -1
}

// setHubFixRow keeps the focus on a shown row after a refresh hid one.
func setHubFixRow() {
	if setHubRowVisible(setHub.row) {
		return
	}
	if next := setHubStep(setHub.row, 1); next >= 0 {
		setHub.row = next
		return
	}
	if prev := setHubStep(setHub.row, -1); prev >= 0 {
		setHub.row = prev
		return
	}
	setHub.row = 0
}

// ── Navigation ────────────────────────────────────────────────────────────

// setHubSelectSection opens section i in the pane.
func setHubSelectSection(c *Config, i int, sound bool) {
	n := len(setSections())
	if n == 0 {
		return
	}
	if i < 0 {
		i = 0
	}
	if i >= n {
		i = n - 1
	}
	// Leaving Search for a section, even the one it came from, re-reads the
	// section's rows in place of the results.
	wasSearch := setHub.onSearch
	setHub.onSearch = false
	if i == setHub.section && !wasSearch {
		return
	}
	setHub.section = i
	setHub.lastSection = i
	setHub.row = 0
	setHub.follow = true
	setHub.scroll, setHub.target = 0, 0
	if setSections()[i].ID == "plugins" && c != nil {
		LoadPlugins(c)
	}
	setHubRefresh(c)
	setHub.row = setHubStep(-1, 1)
	if setHub.row < 0 {
		setHub.row = 0
	}
	if sound {
		PlayNavSound()
	}
}

// setOpenSettingRow opens Settings on one row: Home search's row results land
// on the exact switch instead of the first line of its section.
func setOpenSettingRow(c *Config, sectionID, rowID, label string) {
	if c == nil {
		return
	}
	section := setSectionIndex(sectionID)
	if section < 0 {
		return
	}
	if setIsHubScene(setHubSceneName(c)) {
		setHubSelectSection(c, section, false)
		if !setHubFocusRow(rowID, label) {
			setHubEnterPane(false)
		}
		return
	}
	if sceneIndexExact(c, "Settings") < 0 {
		setToast("That screen is not part of this setup")
		return
	}
	setHub.lastSection = section
	setHub.deepLink = true
	setHub.pendingRow, setHub.pendingLabel = rowID, label
	setOpenScene("Settings")(c)
}

// setHubFocusRow puts the focus on the row with this id, or — for a row that
// predates ids — on the one with this label. It reports whether it found a
// visible row; the caller leaves the first row focused when it did not. Every
// row of a section is on show, so search, voice and deep links reach them all
// without unfolding anything first.
func setHubFocusRow(id, label string) bool {
	if id == "" && label == "" {
		// A deep link with no row (setHubEnter): nothing to find, and an
		// unlabelled row must not take the focus.
		return false
	}
	for i := range setHub.rows {
		if i >= len(setHub.views) || !setHub.views[i].visible {
			continue
		}
		row := setHub.rows[i]
		if (id != "" && row.ID == id) || (id == "" && row.Label == label) {
			setHub.row = i
			setHub.inPane = true
			setHub.follow = true
			return true
		}
	}
	return false
}

// setHubEnterPane moves the focus from the rail onto the first row.
func setHubEnterPane(sound bool) {
	first := setHubStep(-1, 1)
	if first < 0 {
		return
	}
	setHub.inPane = true
	setHub.row = first
	setHub.follow = true
	if sound {
		PlayNavSound()
	}
}

// setHubLeavePane hands the focus back to the rail.
func setHubLeavePane() {
	setHub.inPane = false
	PlayBackSound()
}

// setHubMoveRow steps the focused row.
func setHubMoveRow(dir int) {
	setHub.follow = true
	if next := setHubStep(setHub.row, dir); next >= 0 {
		setHub.row = next
		PlayNavSound()
	}
}

// setHubRowTakesSides reports whether Left/Right change the focused row's value
// rather than move between the rail and the rows. A choice row with no Choose
// handler (a list that only opens with A) or with a single stop has nothing to
// step, so the sides stay free to leave the pane instead of doing nothing.
func setHubRowTakesSides() bool {
	i := setHub.row
	if !setHubRowVisible(i) || i >= len(setHub.rows) || setHub.views[i].disabled {
		return false
	}
	row := setHub.rows[i]
	switch row.Kind {
	case setKindToggle:
		return true
	case setKindChoice:
		return row.Choose != nil && len(setHub.views[i].options) > 1
	}
	return false
}

// setHubAction is one navigation intent, whatever key or button produced it.
type setHubAction int

const (
	setActUp setHubAction = iota
	setActDown
	setActLeft
	setActRight
	setActOK
	setActBack
	setActPrevSection
	setActNextSection
	setActFirst
	setActLast
	setActSearch
)

// setHubAct applies one intent.
func setHubAct(c *Config, act setHubAction) {
	switch act {
	case setActSearch:
		setSearchStart(c)
		return
	case setActPrevSection:
		if setHub.onSearch {
			return
		}
		setHubSelectSection(c, setHub.section-1, true)
		return
	case setActNextSection:
		if setHub.onSearch {
			setHubSelectSection(c, 0, true)
			return
		}
		setHubSelectSection(c, setHub.section+1, true)
		return
	}
	if !setHub.inPane && setHub.onSearch {
		setHubActSearchEntry(c, act)
		return
	}
	if !setHub.inPane {
		switch act {
		case setActUp:
			if setHub.section == 0 {
				// Search sits above the first section; the top bar (Back
				// pill, clock, bell) is above Search.
				setSearchBegin(c)
				PlayNavSound()
				return
			}
			setHubSelectSection(c, setHub.section-1, true)
		case setActDown:
			setHubSelectSection(c, setHub.section+1, true)
		case setActRight, setActOK:
			setHubEnterPane(true)
		case setActBack, setActLeft:
			if act == setActBack {
				goBackScene(c)
			}
		case setActFirst:
			setHubSelectSection(c, 0, true)
		case setActLast:
			setHubSelectSection(c, len(setSections())-1, true)
		}
		return
	}
	switch act {
	case setActUp:
		if setHubStep(setHub.row, -1) < 0 {
			// Above the first row is the top bar, as on every screen.
			focusEngine.ClearFocus()
			focusChromeBar()
			return
		}
		setHubMoveRow(-1)
	case setActDown:
		setHubMoveRow(1)
	case setActLeft:
		if setHubRowTakesSides() {
			setHubActivate(c, setHub.row, -1)
		} else {
			setHubLeavePane()
		}
	case setActRight:
		if setHubRowTakesSides() {
			setHubActivate(c, setHub.row, 1)
		}
	case setActOK:
		if setHub.onSearch {
			// A result goes to its row; the row itself is pressed there.
			setSearchJump(c, setHub.row)
			return
		}
		setHubActivate(c, setHub.row, 0)
	case setActBack:
		setHubLeavePane()
	case setActFirst:
		if first := setHubStep(-1, 1); first >= 0 {
			setHub.row = first
			setHub.follow = true
		}
	case setActLast:
		if last := setHubStep(len(setHub.views), -1); last >= 0 {
			setHub.row = last
			setHub.follow = true
		}
	}
}

// setHubActivate presses row i: dir 0 is A (or a tap), -1/+1 are Left/Right
// (or a tap on a carousel arrow).
func setHubActivate(c *Config, i, dir int) {
	if c == nil || !setHubRowVisible(i) || i >= len(setHub.rows) {
		return
	}
	row, v := setHub.rows[i], setHub.views[i]
	if v.disabled {
		ShowToast(setOr(v.detail, row.Label+" is not available right now"), ToastKindInfo)
		return
	}
	switch row.Kind {
	case setKindToggle:
		on := !v.on
		switch {
		case dir < 0:
			on = false
		case dir > 0:
			on = true
		}
		if on == v.on || row.Set == nil {
			return
		}
		if !row.Quiet {
			PlayToggleSound()
		}
		row.Set(c, on)
	case setKindChoice:
		if dir == 0 && row.Pick != nil {
			// The colour rows' RGB picker (colourpick.go); it plays its own
			// sound and marks the page dirty when it applies.
			row.Pick(c)
			return
		}
		if dir == 0 && row.Sheet != nil && row.SheetChecked != nil {
			// A set: A on an option adds or takes it out, the list stays.
			setSheetOpenSet(c, row, setOr(row.SheetNote, v.detail))
			return
		}
		if dir == 0 && row.Sheet != nil {
			current := ""
			if row.SheetValue != nil {
				current = row.SheetValue(c)
			}
			choose := row.Choose
			setSheetOpen(&setHub.sheet, setOr(row.SheetTitle, row.Label), v.detail, row.Sheet(c), current,
				func(value string) {
					if choose != nil {
						choose(c, value)
					}
					setHub.dirty = true
				})
			return
		}
		if dir == 0 && row.Field != "" {
			PlayActivateSound()
			setEditField(c, row.Field)
			return
		}
		n := len(v.options)
		if n == 0 || row.Choose == nil {
			return
		}
		if dir == 0 {
			dir = 1
		}
		next := 0
		switch {
		case v.index >= 0:
			next = setCycleIndex(v.index, dir, n)
			if row.Clamp && next != v.index+dir {
				// A level at its end stays there (setRow.Clamp).
				return
			}
		case dir < 0:
			next = n - 1
		}
		if !row.Quiet {
			PlayNavSound()
		}
		row.Choose(c, v.options[next].Value)
	case setKindAction:
		if dir != 0 || row.Open == nil {
			return
		}
		PlayActivateSound()
		row.Open(c)
	case setKindText:
		if dir != 0 || row.Field == "" {
			return
		}
		PlayActivateSound()
		setEditField(c, row.Field)
	default:
		return
	}
	setHub.dirty = true
}

// setEditField opens the on-screen keyboard on a text setting. The keyboard
// edits scene input elements, so the field's own input from the old Settings
// pages is used as the backing element; a config without one gets one, in
// memory, on the General page.
func setEditField(c *Config, variable string) {
	sceneIdx, elemIdx := setFieldElement(c, variable)
	if sceneIdx < 0 {
		setToast("That setting cannot be edited in this setup")
		return
	}
	handleInputSelection(nil, c, sceneIdx, elemIdx)
}

// setFieldElement finds (or adds) the input element a variable is edited
// through.
func setFieldElement(c *Config, variable string) (int, int) {
	if c == nil || variable == "" {
		return -1, -1
	}
	for si := range c.Scenes {
		for ei, el := range c.Scenes[si].Elements {
			if el.Type == "input" && strings.EqualFold(strings.TrimSpace(el.Variable), variable) {
				return si, ei
			}
		}
	}
	si := sceneIndexExact(c, "SettingsGeneral")
	if si < 0 {
		si = currentSceneIndex
	}
	if si < 0 || si >= len(c.Scenes) {
		return -1, -1
	}
	c.Scenes[si].Elements = append(c.Scenes[si].Elements, Element{
		Type:     "input",
		Variable: variable,
		X:        -4000,
		Y:        -4000,
		Width:    "8",
		Height:   "8",
	})
	return si, len(c.Scenes[si].Elements) - 1
}

// ── Drawing ───────────────────────────────────────────────────────────────

// setHubRender draws the page.
func setHubRender(renderer *sdl.Renderer, c *Config) {
	// The music list opens before its background scan has found the tracks;
	// this fills it in as they arrive (soundmusic.go).
	soundMusicSheetTick()
	drawAppBackdrop(renderer, c, screenWidth, screenHeight)
	setHubEnsureVisit(c)
	f, ok := setHubLoadFonts(c)
	if !ok {
		renderStatusBar(renderer, c)
		renderFooter(renderer, c)
		return
	}
	// A typed value lands when the keyboard closes; read it then.
	if setHub.kbWasOpen && !virtualKeyboardActive {
		setHub.dirty = true
	}
	setHub.kbWasOpen = virtualKeyboardActive
	if setHub.dirty || setHub.viewSection != setHub.section || setHub.viewSearch != setHub.onSearch ||
		sdl.GetTicks64()-setHub.refreshedAt > setHubRefreshMs {
		setHubRefresh(c)
	}

	margin := scaleX(homeSideMargin, screenWidth)
	top := headerBarHeight() + scaleY(8, screenHeight)
	bottom := screenHeight - bottomBarHeight(setHub.scene) - 16
	header := UIPanelHeader("Settings", "", "settings")
	header.X, header.Y, header.W = margin, top, screenWidth-2*margin
	header.Status = "Changes save as you make them"
	contentY := UIPageHeaderDraw(renderer, c, header) + 14
	railW := setuiRailWidth(screenWidth)
	rail := sdl.Rect{X: margin, Y: contentY, W: railW, H: bottom - contentY}
	paneX := rail.X + rail.W + 20
	pane := sdl.Rect{X: paneX, Y: contentY, W: screenWidth - margin - paneX, H: bottom - contentY}

	// While the top bar holds the focus the page shows no ring of its own.
	chrome := chromeTier(focusEngine.ElementIndex()) != 0
	setHubDrawRail(renderer, c, f, rail, chrome)
	setHubDrawPane(renderer, c, f, pane, chrome)
	narrateSettingsFrame(c, chrome) // spoken navigation (narrate_hooks.go)
	renderStatusBar(renderer, c)
	if setHub.sheet.open {
		setSheetDraw(renderer, c, &setHub.sheet)
	}
	tzPickerDraw(renderer, c)
	clockSheetDraw(renderer, c)
	colourPickDraw(renderer, c)
	// The shared confirmation sheet (tbxOpenSheet): "Reset to defaults?" and
	// the like, opened by a row.
	tbxRenderSheet(renderer, c)
	// The footer goes last so its hints stay readable over a sheet's dim.
	renderFooter(renderer, c)
}

// setHubDrawRail draws the section list.
func setHubDrawRail(renderer *sdl.Renderer, c *Config, f setHubFonts, rail sdl.Rect, chrome bool) {
	sections := setSections()
	setHub.railBar = sdl.Rect{}
	if rail.W <= 0 || rail.H <= 0 || len(sections) == 0 {
		return
	}
	itemH := int32(f.rail.Height()) + 22
	if itemH < 44 {
		itemH = 44
	}
	// Search sits above the sections and stays put while they scroll
	// (setsearch.go).
	setHub.searchRect = sdl.Rect{X: rail.X, Y: rail.Y, W: rail.W, H: itemH}
	setHubDrawRailSearch(renderer, f, setHub.searchRect, chrome)
	rail.Y += itemH + 10
	rail.H -= itemH + 10
	if rail.H <= 0 {
		setHub.railRects = setHub.railRects[:0]
		return
	}
	// Sections of one cluster sit a few pixels apart; the next cluster starts
	// after a wider gap with a hairline in it (setSection.Cluster), so the
	// rail reads as five short lists instead of one long one.
	const gap = int32(4)
	const clusterGap = int32(17)
	if cap(setHub.railY) < len(sections) {
		setHub.railY = make([]int32, len(sections))
	}
	setHub.railY = setHub.railY[:len(sections)]
	total := int32(0)
	for i := range sections {
		switch {
		case i == 0:
		case sections[i].Cluster != sections[i-1].Cluster:
			total += clusterGap
		default:
			total += gap
		}
		setHub.railY[i] = total
		total += itemH
	}
	selY := int32(0)
	if setHub.section >= 0 && setHub.section < len(sections) {
		selY = setHub.railY[setHub.section]
	}
	if selY < setHub.railScroll {
		setHub.railScroll = selY
	}
	if selY+itemH > setHub.railScroll+rail.H {
		setHub.railScroll = selY + itemH - rail.H
	}
	if maxScroll := total - rail.H; setHub.railScroll > maxScroll {
		setHub.railScroll = maxScroll
	}
	if setHub.railScroll < 0 {
		setHub.railScroll = 0
	}
	if cap(setHub.railRects) < len(sections) {
		setHub.railRects = make([]sdl.Rect, len(sections))
	}
	setHub.railRects = setHub.railRects[:len(sections)]
	setHub.railRect = rail

	accent := glassAccent()
	icon := itemH - 22
	if icon > 24 {
		icon = 24
	}
	if icon < 18 {
		icon = 18
	}
	textH := int32(f.rail.Height())
	clip := rail
	_ = renderer.SetClipRect(&clip)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	for i, s := range sections {
		r := sdl.Rect{X: rail.X, Y: rail.Y + setHub.railY[i] - setHub.railScroll, W: rail.W, H: itemH}
		if i > 0 && s.Cluster != sections[i-1].Cluster {
			// The hairline between two clusters, in the middle of their gap.
			setDrawColor(renderer, glassHairline())
			_ = renderer.FillRect(&sdl.Rect{X: rail.X + 18, Y: r.Y - clusterGap/2 - 1, W: rail.W - 36, H: 1})
		}
		if r.Y+r.H < rail.Y || r.Y > rail.Y+rail.H {
			setHub.railRects[i] = sdl.Rect{}
			continue
		}
		setHub.railRects[i] = r
		selected := i == setHub.section && !setHub.onSearch
		focused := selected && !setHub.inPane && !chrome && !setHub.sheet.open
		switch {
		case selected:
			fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, glassRowRadius, WithAlpha(accent, 34))
			fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, glassRowRadius, glassFillFocus())
			if focused {
				drawGlassFocusRing(renderer, r, glassRowRadius)
			} else {
				// The open section keeps a mark while the rows hold the focus.
				fillRoundedRect(renderer, r.X+6, r.Y+11, 4, r.H-22, 2, accent)
			}
		case pointInRect(mouseX, mouseY, r):
			fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, glassRowRadius, glassFillHover())
		}
		ix := r.X + 18
		DrawHomeIcon(renderer, s.Glyph, sdl.Rect{X: ix, Y: r.Y + (r.H-icon)/2, W: icon, H: icon}, selected)
		tx := ix + icon + 12
		ink := ColorTextSecondary()
		if selected {
			ink = ColorTextPrimary()
		}
		drawText(renderer, f.rail, ellipsize(f.rail, s.Title, setuiRailTextRoom(r.W)), tx, r.Y+(r.H-textH)/2, ink, textAlignLeft)
	}
	// The rail scrolls with the selection; like every other scrolling list it
	// needs a track, or the sections below the fold have no visible cue.
	if total > rail.H {
		setHub.railBar = sdl.Rect{X: rail.X + rail.W - 4, Y: rail.Y, W: 3, H: rail.H}
		frac := 0.0
		if maxScroll := total - rail.H; maxScroll > 0 {
			frac = float64(setHub.railScroll) / float64(maxScroll)
		}
		drawScrollbar(renderer, setHub.railBar.X, setHub.railBar.Y, setHub.railBar.W, setHub.railBar.H,
			float64(rail.H)/float64(total), frac)
	}
	_ = renderer.SetClipRect(nil)
}

// setHubDrawPane draws the open section: its title, its line and its rows.
func setHubDrawPane(renderer *sdl.Renderer, c *Config, f setHubFonts, pane sdl.Rect, chrome bool) {
	sections := setSections()
	if pane.W <= 0 || pane.H <= 0 || setHub.section < 0 || setHub.section >= len(sections) {
		return
	}
	sec := sections[setHub.section]
	title, subtitle := sec.Title, sec.Subtitle
	if setHub.onSearch {
		title, subtitle = "Search", setSearchSubtitle()
	}
	th, sh := int32(f.title.Height()), int32(f.sub.Height())
	drawText(renderer, f.title, ellipsize(f.title, title, pane.W-8), pane.X+4, pane.Y, ColorTextPrimary(), textAlignLeft)
	drawText(renderer, f.sub, ellipsize(f.sub, subtitle, pane.W-8), pane.X+4, pane.Y+th+2, ColorTextMuted(), textAlignLeft)
	listTop := pane.Y + th + 2 + sh + 14
	list := sdl.Rect{X: pane.X, Y: listTop, W: pane.W, H: pane.Y + pane.H - listTop}
	setHub.listRect = list
	if list.H <= 0 {
		return
	}

	lh, dh := int32(f.label.Height()), int32(f.detail.Height())
	rowH := lh + dh + 22
	if rowH < 58 {
		rowH = 58
	}
	const gap = int32(8)
	n := len(setHub.rows)
	if n > len(setHub.views) {
		n = len(setHub.views)
	}
	if cap(setHub.rowRects) < n {
		setHub.rowRects = make([]sdl.Rect, n)
		setHub.rowParts = make([]setCarouselParts, n)
		setHub.rowClip = make([]uint8, n)
	}
	setHub.rowRects = setHub.rowRects[:n]
	setHub.rowParts = setHub.rowParts[:n]
	setHub.rowClip = setHub.rowClip[:n]
	if cap(setHub.rowHeads) < n {
		setHub.rowHeads = make([]int32, n)
	}
	setHub.rowHeads = setHub.rowHeads[:n]

	// Rows in content space first, so the scroll can keep the focus in view.
	// The focused row is laid out tall enough for its whole description; it
	// stays open under a sheet so the page does not shift behind the scrim.
	//
	// A page's rows sit under their group's heading (setRow.Group): the first
	// shown row of each group gets the heading above it, with a little more
	// air over it than between two rows, so a long page reads as a few short
	// lists. A group with nothing to show here gets no heading, and search
	// results are one flat list.
	const groupGap = int32(10)
	headH := dh + 16
	group, shown := "", false
	y := int32(0)
	focusTop, focusBottom := int32(-1), int32(-1)
	rowW := list.W - 12
	setHub.rowBaseH = rowH
	setHub.expandRow, setHub.expandLines = -1, 0
	for i := 0; i < n; i++ {
		setHub.rowParts[i] = setCarouselParts{}
		setHub.rowClip[i] = 0
		setHub.rowHeads[i] = 0
		if !setHub.views[i].visible {
			setHub.rowRects[i] = sdl.Rect{}
			continue
		}
		top := y
		if g := setHub.rows[i].Group; g != "" && !setHub.viewSearch && (!shown || g != group) {
			if shown {
				y += groupGap
				top = y
			}
			setHub.rowHeads[i] = headH
			y += headH
		}
		group, shown = setHub.rows[i].Group, true
		h := rowH
		if i == setHub.row && setHub.inPane && !chrome {
			r := sdl.Rect{X: list.X, W: rowW, H: rowH}
			lines, _ := setHubDetailLines(f.detail, setHub.views[i].detail, setHubDetailWidth(f, i, r))
			k := int32(len(lines))
			// Never taller than the list can show: on a short pane (a big
			// font, a long translation) the row keeps the lines that fit and
			// the draw ends the last one in an ellipsis.
			if dh > 0 {
				k = min(k, max((list.H-lh-24)/dh, 1))
			}
			if k > 1 {
				setHub.expandRow, setHub.expandLines = i, int(k)
				if tall := lh + 2 + k*dh + 22; tall > h {
					h = tall
				}
			}
		}
		setHub.rowRects[i] = sdl.Rect{X: list.X, Y: y, W: rowW, H: h}
		if i == setHub.row {
			// A group's first row brings its heading into view with it.
			focusTop, focusBottom = top, y+h
		}
		y += h + gap
	}
	if !shown && !setHub.viewSearch {
		// Every row of the page is for hardware this device lacks.
		drawText(renderer, f.detail, "Nothing on this page applies to this device", list.X+4, list.Y+6, ColorTextMuted(), textAlignLeft)
	}
	content := y - gap
	if content < 0 {
		content = 0
	}
	maxScroll := float64(content - list.H)
	if maxScroll < 0 {
		maxScroll = 0
	}
	if setHub.follow && setHub.inPane && focusTop >= 0 {
		if float64(focusTop) < setHub.target {
			setHub.target = float64(focusTop)
		}
		if float64(focusBottom) > setHub.target+float64(list.H) {
			setHub.target = float64(focusBottom - list.H)
		}
	}
	if setHub.target > maxScroll {
		setHub.target = maxScroll
	}
	if setHub.target < 0 {
		setHub.target = 0
	}
	// A focused row that is not wholly inside the list is brought into view on
	// this frame: Chrome scrolls a newly focused element into view at once
	// (scroll-behavior: auto), and while the view eased towards it the focused
	// row's ring sat under the list's clip and was never painted.
	snap := setHub.follow && setHub.inPane && focusTop >= 0 &&
		(float64(focusTop) < setHub.scroll || float64(focusBottom) > setHub.scroll+float64(list.H))
	if snap || effectiveReducedMotion(c) {
		setHub.scroll = setHub.target
	} else {
		setHub.scroll += (setHub.target - setHub.scroll) * 0.35
		if d := setHub.target - setHub.scroll; d < 0.5 && d > -0.5 {
			setHub.scroll = setHub.target
		}
	}
	scroll := int32(setHub.scroll + 0.5)

	clip := list
	_ = renderer.SetClipRect(&clip)
	for i := 0; i < n; i++ {
		r := setHub.rowRects[i]
		if r.H == 0 {
			continue
		}
		r.Y += list.Y - scroll
		setHub.rowRects[i] = r
		if hh := setHub.rowHeads[i]; hh > 0 && r.Y > list.Y && r.Y-hh < list.Y+list.H {
			// The group's heading: the shared section label, an uppercase
			// caption with a hairline running to the edge (components.go).
			UISectionLabel(renderer, c, setHub.rows[i].Group, r.X+4, r.Y-hh, r.W-8, nil)
		}
		if r.Y+r.H < list.Y || r.Y > list.Y+list.H {
			continue
		}
		focused := setHub.inPane && i == setHub.row && !chrome && !setHub.sheet.open && !tbxSheet.open
		setHub.rowParts[i] = setHubDrawRow(renderer, f, i, r, focused)
	}
	_ = renderer.SetClipRect(nil)
	if content > list.H {
		frac := 0.0
		if maxScroll > 0 {
			frac = setHub.scroll / maxScroll
		}
		drawScrollbar(renderer, list.X+list.W-4, list.Y, 3, list.H, float64(list.H)/float64(content), frac)
	}
}

// setHubDrawRow draws row i in r and returns its carousel's parts (zero for
// other kinds) for the mouse.
func setHubDrawRow(renderer *sdl.Renderer, f setHubFonts, i int, r sdl.Rect, focused bool) setCarouselParts {
	row, v := setHub.rows[i], setHub.views[i]
	// The row follows the point the user sees: the pad's pointer while it is
	// up, otherwise the real mouse (cursoricons.go).
	hx, hy := cursorHoverPoint()
	hovered := !focused && pointInRect(hx, hy, r) && pointInRect(hx, hy, setHub.listRect)
	// A row under the pointer wears the hand, unless it is greyed out
	// (cursoricons.go).
	if !v.disabled && pointInRect(hx, hy, setHub.listRect) {
		cursorNoteHover(cursorHand, r)
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	if focused {
		fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, glassRowRadius, WithAlpha(glassAccent(), 26))
	}
	drawGlassSurface(renderer, r, glassRowRadius, glassState{
		Focused:  focused,
		Hovered:  hovered,
		NoLift:   true,
		Disabled: v.disabled && !focused,
	})

	const padX = int32(18)
	right := r.X + r.W - padX
	parts := setCarouselParts{}
	ctrlW := int32(0)
	clip := uint8(0)
	// Controls keep the size of an ordinary row in a row grown for its
	// description, and sit centred on its full height.
	baseH := setHub.rowBaseH
	if baseH <= 0 || baseH > r.H {
		baseH = r.H
	}
	switch row.Kind {
	case setKindToggle:
		sw, sh := setSwitchSize(baseH)
		setSwitchDraw(renderer, sdl.Rect{X: right - sw, Y: r.Y + (r.H-sh)/2, W: sw, H: sh}, v.on, v.disabled)
		ctrlW = sw
	case setKindChoice:
		ch := setHubCarouselH(baseH)
		// Sized from the widest stop so the arrows stay put while the value
		// changes; a stop that would not fit even at the cap is noted.
		need := setCarouselWidthFor(f.value, v.options, v.value, ch, 150, 0)
		w := need
		if limit := r.W * 45 / 100; w > limit {
			w = limit
			clip |= setClipValue
		}
		rect := sdl.Rect{X: right - w, Y: r.Y + (r.H-ch)/2, W: w, H: ch}
		hoverPart := 0
		if part, hit := setCarouselHit(setCarouselLayout(rect), mouseX, mouseY); hit {
			hoverPart = part
		}
		many := len(v.options) > 1 && !v.disabled
		canPrev, canNext := many, many
		if row.Clamp && v.index >= 0 {
			// A level at its end dims the arrow that has nowhere to go.
			canPrev = many && v.index > 0
			canNext = many && v.index < len(v.options)-1
		}
		parts = setCarouselDraw(renderer, f.value, rect, v.value, v.swatch, focused, canPrev, canNext, hoverPart)
		ctrlW = w
	case setKindAction, setKindText:
		ink := ColorTextSecondary()
		if focused {
			ink = glassAccent()
		}
		switch {
		case row.Kind == setKindText:
			icon := int32(20)
			DrawHomeIcon(renderer, "edit", sdl.Rect{X: right - icon, Y: r.Y + (r.H-icon)/2, W: icon, H: icon}, focused)
			ctrlW = icon
		default:
			setDrawChevron(renderer, right-6, r.Y+r.H/2, 7, 1, ink)
			ctrlW = 12
		}
		if v.value != "" {
			text := ellipsize(f.value, v.value, r.W*40/100)
			if text != v.value {
				clip |= setClipValue
			}
			tw, tth := measureText(f.value, text)
			drawText(renderer, f.value, text, right-ctrlW-12-tw, r.Y+(r.H-tth)/2, ColorTextSecondary(), textAlignLeft)
			ctrlW += 12 + tw
		}
	case setKindInfo:
		if v.value != "" {
			text := ellipsize(f.value, v.value, r.W*50/100)
			if text != v.value {
				clip |= setClipValue
			}
			tw, tth := measureText(f.value, text)
			drawText(renderer, f.value, text, right-tw, r.Y+(r.H-tth)/2, ColorTextSecondary(), textAlignLeft)
			ctrlW = tw
		}
	}

	x := r.X + padX
	avail := right - ctrlW - 16 - x
	if avail < 40 {
		avail = 40
	}
	labelInk, detailInk := ColorTextPrimary(), ColorTextMuted()
	if v.disabled {
		labelInk, detailInk = ColorTextTertiary(), ColorTextTertiary()
	}
	searchQuery := ""
	if setHub.viewSearch {
		searchQuery = setSearch.query
	}
	lh, dh := int32(f.label.Height()), int32(f.detail.Height())
	label := ellipsize(f.label, row.Label, avail)
	if label != row.Label {
		clip |= setClipLabel
	}
	if v.detail == "" {
		setHubNoteClip(i, clip)
		setSearchDrawRowText(renderer, f.label, label, searchQuery, x, r.Y+(r.H-lh)/2, labelInk)
		return parts
	}
	if i == setHub.expandRow && setHub.expandLines > 1 {
		// The focused row's whole description, word-wrapped into the lines its
		// height was laid out for.
		lines, cut := setHubDetailLines(f.detail, v.detail, avail)
		if len(lines) > setHub.expandLines {
			// A copy: the wrapped lines are remembered (setHubDetailLines),
			// and the ellipsis must not end up in the next frame's wrap.
			lines, cut = append([]string(nil), lines[:setHub.expandLines]...), true
			lines[len(lines)-1] = ellipsize(f.detail, lines[len(lines)-1]+"…", avail)
		}
		if cut {
			clip |= setClipDetail
		}
		setHubNoteClip(i, clip)
		k := int32(len(lines))
		ty := r.Y + (r.H-lh-2-k*dh)/2
		setSearchDrawRowText(renderer, f.label, label, searchQuery, x, ty, labelInk)
		for j, line := range lines {
			setSearchDrawRowRawText(renderer, f.detail, line, searchQuery, x, ty+lh+2+int32(j)*dh, detailInk)
		}
		return parts
	}
	detail := ellipsize(f.detail, v.detail, avail)
	if detail != v.detail {
		clip |= setClipDetail
	}
	setHubNoteClip(i, clip)
	ty := r.Y + (r.H-lh-dh-2)/2
	setSearchDrawRowText(renderer, f.label, label, searchQuery, x, ty, labelInk)
	setSearchDrawRowText(renderer, f.detail, detail, searchQuery, x, ty+lh+2, detailInk)
	return parts
}

// setDetailMaxLines is the most lines a focused row's description is wrapped
// into; a longer one ends in an ellipsis on the last.
const setDetailMaxLines = 4

// setHubDetailLines word-wraps a row's description into at most
// setDetailMaxLines lines of width pixels, in the interface language, and
// reports whether it had to be cut. One line back means it fits as it is.
// The lines are shared with the next caller asking the same (detailWrap):
// copy them before changing any.
func setHubDetailLines(font *ttf.Font, detail string, width int32) ([]string, bool) {
	if font == nil || detail == "" {
		return nil, false
	}
	lang := uiActive.Load()
	if c := &setHub.detailWrap; c.font == font && c.detail == detail && c.width == width && c.lang == lang {
		return c.lines, c.cut
	}
	lines, cut := wrapWordsMeasured(uiT(detail), width, setDetailMaxLines, func(s string) int32 {
		w, _ := measureTextRaw(font, s)
		return w
	})
	setHub.detailWrap = setHubDetailWrap{font: font, detail: detail, width: width, lang: lang, lines: lines, cut: cut}
	return lines, cut
}

// setHubCarouselH is the height of a carousel in a row of height rowH.
func setHubCarouselH(rowH int32) int32 {
	if ch := rowH - 16; ch < 40 {
		return ch
	}
	return 40
}

// setHubDetailWidth is how wide row i's description may run in a row shaped
// like r, beside its control: setHubDrawRow's measurements without drawing,
// so the layout knows how many lines the focused row's description needs
// before the row is placed.
func setHubDetailWidth(f setHubFonts, i int, r sdl.Rect) int32 {
	const padX = int32(18)
	row, v := setHub.rows[i], setHub.views[i]
	ctrlW := int32(0)
	switch row.Kind {
	case setKindToggle:
		ctrlW, _ = setSwitchSize(r.H)
	case setKindChoice:
		ctrlW = setCarouselWidthFor(f.value, v.options, v.value, setHubCarouselH(r.H), 150, 0)
		if limit := r.W * 45 / 100; ctrlW > limit {
			ctrlW = limit
		}
	case setKindAction, setKindText:
		ctrlW = 12
		if row.Kind == setKindText {
			ctrlW = 20
		}
		if v.value != "" {
			tw, _ := measureText(f.value, ellipsize(f.value, v.value, r.W*40/100))
			ctrlW += 12 + tw
		}
	case setKindInfo:
		if v.value != "" {
			ctrlW, _ = measureText(f.value, ellipsize(f.value, v.value, r.W*50/100))
		}
	}
	avail := r.W - 2*padX - ctrlW - 16
	if avail < 40 {
		avail = 40
	}
	return avail
}

// The bits of setHubState.rowClip: which of a row's texts the last frame had
// to shorten. Labels may ellipsize at the largest text sizes by design; the
// render tests hold the rows that used to be cut off to never needing it at the
// default size, on either canvas.
const (
	setClipLabel uint8 = 1 << iota
	setClipDetail
	setClipValue
)

// setHubNoteClip records row i's clip bits for the last frame.
func setHubNoteClip(i int, clip uint8) {
	if i >= 0 && i < len(setHub.rowClip) {
		setHub.rowClip[i] = clip
	}
}

// ── Input ─────────────────────────────────────────────────────────────────

// setHubKey handles a key on the page.
func setHubKey(e *sdl.KeyboardEvent, c *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	setHubEnsureVisit(c)
	if tzPicker.open {
		tzPickerKey(e)
		return true
	}
	if clockSheet.open {
		clockSheetKey(e, c)
		return true
	}
	if colourPick.open {
		colourPickKey(e)
		return true
	}
	if setHub.sheet.open {
		setSheetKey(&setHub.sheet, e.Keysym.Sym)
		return true
	}
	if tbxSheetVisible(c) {
		// A held Enter's repeats must not press the sheet's button the
		// press that opened it is still holding down.
		if act := tbxKeyAction(e); act != tbxActConfirm || e.Repeat == 0 {
			tbxSheetAction(act)
		}
		return true
	}
	if setHubKeyStartsSearch(e) {
		setHubAct(c, setActSearch)
		return true
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		setHubAct(c, setActUp)
	case sdl.K_DOWN:
		setHubAct(c, setActDown)
	case sdl.K_LEFT:
		setHubAct(c, setActLeft)
	case sdl.K_RIGHT:
		setHubAct(c, setActRight)
	case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE:
		// Once per press: a held key's repeats must not arm and then confirm
		// a two-press action such as the boot logo (bootlogo.go).
		if e.Repeat == 0 {
			setHubAct(c, setActOK)
		}
	case sdl.K_ESCAPE, sdl.K_BACKSPACE:
		setHubAct(c, setActBack)
	case sdl.K_TAB:
		if e.Keysym.Mod&sdl.KMOD_SHIFT != 0 {
			setHubAct(c, setActPrevSection)
		} else {
			setHubAct(c, setActNextSection)
		}
	case sdl.K_PAGEUP:
		setHubAct(c, setActPrevSection)
	case sdl.K_PAGEDOWN:
		setHubAct(c, setActNextSection)
	case sdl.K_HOME:
		setHubAct(c, setActFirst)
	case sdl.K_END:
		setHubAct(c, setActLast)
	default:
		return false
	}
	return true
}

// setHubPad handles a controller button on the page. Start, the guide button
// and the stick clicks keep their app-wide meanings (the Start menu, the
// Brick's help card and Quick Settings).
func setHubPad(e *sdl.ControllerButtonEvent, c *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_START, sdl.CONTROLLER_BUTTON_GUIDE,
		sdl.CONTROLLER_BUTTON_LEFTSTICK, sdl.CONTROLLER_BUTTON_RIGHTSTICK:
		return false
	}
	setHubEnsureVisit(c)
	if tzPicker.open {
		tzPickerPad(e.Button)
		return true
	}
	if clockSheet.open {
		clockSheetPad(e.Button, c)
		return true
	}
	if colourPick.open {
		colourPickPad(e.Button)
		return true
	}
	if setHub.sheet.open {
		setSheetPad(&setHub.sheet, e.Button)
		return true
	}
	if tbxSheetVisible(c) {
		tbxSheetAction(tbxPadAction(e))
		return true
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		setHubAct(c, setActUp)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		setHubAct(c, setActDown)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		setHubAct(c, setActLeft)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		setHubAct(c, setActRight)
	case sdl.CONTROLLER_BUTTON_A:
		setHubAct(c, setActOK)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		setHubAct(c, setActBack)
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		setHubAct(c, setActPrevSection)
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		setHubAct(c, setActNextSection)
	case sdl.CONTROLLER_BUTTON_Y:
		// Y searches, as it does on Home (setsearch.go).
		setHubAct(c, setActSearch)
	}
	return true
}

// setHubMouse handles a click or a tap. Every click on the page is the hub's:
// the top bar has already had its turn (main.go asks the hub after it), and
// the config buttons under the page must never be pressed through it.
func setHubMouse(mx, my int32, c *Config) bool {
	setHubEnsureVisit(c)
	if tzPicker.open {
		tzPickerMouse(mx, my)
		return true
	}
	if clockSheet.open {
		clockSheetMouse(mx, my, c)
		return true
	}
	if colourPick.open {
		colourPickMouse(mx, my)
		return true
	}
	if setHub.sheet.open {
		setSheetMouse(&setHub.sheet, mx, my)
		return true
	}
	if tbxSheetVisible(c) {
		tbxSheetMouse(mx, my)
		return true
	}
	if setHub.searchRect.W > 0 && pointInRect(mx, my, setHub.searchRect) {
		setSearchStart(c)
		return true
	}
	for i, r := range setHub.railRects {
		if r.W <= 0 || !pointInRect(mx, my, r) {
			continue
		}
		if i == setHub.section && !setHub.onSearch {
			if !setHub.inPane {
				setHubEnterPane(true)
			}
		} else {
			setHubSelectSection(c, i, true)
			setHub.inPane = false
		}
		return true
	}
	if !pointInRect(mx, my, setHub.listRect) {
		return true
	}
	for i, r := range setHub.rowRects {
		if r.W <= 0 || !pointInRect(mx, my, r) || !setHubRowVisible(i) {
			continue
		}
		setHub.inPane = true
		setHub.row = i
		dir := 0
		if i < len(setHub.rows) && setHub.rows[i].Kind == setKindChoice && i < len(setHub.rowParts) {
			if part, hit := setCarouselHit(setHub.rowParts[i], mx, my); hit {
				dir = part
			}
		}
		if setHub.onSearch && dir == 0 {
			// A result goes to its row; its carousel arrows still step it.
			setSearchJump(c, i)
			return true
		}
		setHubActivate(c, i, dir)
		return true
	}
	return true
}

// setHubWheel scrolls the rows (or moves a sheet's cursor).
func setHubWheel(dy int32) {
	if tzPicker.open {
		tzPickerWheel(dy)
		return
	}
	if clockSheet.open {
		clockSheetWheel(dy)
		return
	}
	if colourPick.open {
		colourPickWheel(dy)
		return
	}
	if setHub.sheet.open {
		setSheetWheel(&setHub.sheet, dy)
		return
	}
	if tbxSheetVisible(setHub.cfg) {
		switch {
		case dy > 0:
			tbxSheetAction(tbxActUp)
		case dy < 0:
			tbxSheetAction(tbxActDown)
		}
		return
	}
	setHub.follow = false
	setHub.target -= float64(dy) * 72
	if setHub.target < 0 {
		setHub.target = 0
	}
}

// setHubHints is the footer for what holds the focus.
func setHubHints() []FooterHint {
	if tzPicker.open {
		return tzPickerHints()
	}
	if clockSheet.open {
		return clockSheetHints()
	}
	if colourPick.open {
		return colourPickHints()
	}
	if setHub.sheet.open {
		return []FooterHint{{Button: "D-Pad", Label: "Choose"}, {Button: "A", Label: "Select"}, {Button: "B", Label: "Close"}}
	}
	if tbxSheetVisible(setHub.cfg) {
		return tbxSheetHints()
	}
	search := setSearchHint()
	if !setHub.inPane {
		if setHub.onSearch {
			b := FooterHint{Button: "B", Label: "Back"}
			if strings.TrimSpace(setSearch.query) != "" {
				b.Label = "Clear"
			}
			return []FooterHint{{Button: "A", Label: "Type"}, {Button: "D-Pad", Label: "Sections"}, b}
		}
		return []FooterHint{{Button: "D-Pad", Label: "Sections"}, {Button: "A", Label: "Open"},
			{Button: "L1/R1 / Tab", Label: "Jump"}, search, {Button: "B", Label: "Back"}}
	}
	back := FooterHint{Button: "B", Label: "Sections"}
	if setHub.onSearch {
		back.Label = "Search"
	}
	i := setHub.row
	if !setHubRowVisible(i) || i >= len(setHub.rows) {
		return []FooterHint{{Button: "D-Pad", Label: "Navigate"}, search, back}
	}
	row := setHub.rows[i]
	if setHub.onSearch {
		return []FooterHint{{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Go to"}, search, back}
	}
	switch row.Kind {
	case setKindToggle:
		return []FooterHint{{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Switch"}, search, back}
	case setKindChoice:
		a := "Next"
		switch {
		case row.Pick != nil:
			a = "Pick"
		case row.SheetChecked != nil:
			a = "List"
		case row.Sheet != nil:
			a = "All"
		case row.Field != "":
			a = "Type"
		}
		if row.Choose != nil && len(setHub.views[i].options) > 1 {
			return []FooterHint{{Button: "Left/Right", Label: "Change"}, {Button: "A", Label: a}, search, back}
		}
		return []FooterHint{{Button: "A", Label: a}, search, back}
	case setKindAction:
		return []FooterHint{{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Open"}, search, back}
	case setKindText:
		return []FooterHint{{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Edit"}, search, back}
	}
	return []FooterHint{{Button: "D-Pad", Label: "Navigate"}, search, back}
}

// ── Routing hooks ─────────────────────────────────────────────────────────

// setSceneMouse routes a click while Settings or Plugins is on screen
// (main.go, after the top bar and the overlays have had their turn).
func setSceneMouse(mx, my int32, c *Config) bool {
	name := setHubSceneName(c)
	switch {
	case setIsHubScene(name):
		return setHubMouse(mx, my, c)
	case name == plugSceneName:
		return plugMouse(mx, my, c)
	}
	return false
}

// setSceneWheel routes the mouse wheel the same way.
func setSceneWheel(dy int32, c *Config) bool {
	name := setHubSceneName(c)
	switch {
	case setIsHubScene(name):
		setHubWheel(dy)
		return true
	case name == plugSceneName:
		plugWheel(dy)
		return true
	}
	return false
}

// setFooterHints is the footer of the Settings and Plugins screens
// (extras.go footerHints asks first), so the controls legend and the footer
// always describe what the focused control does.
func setFooterHints(scene SceneConfig) ([]FooterHint, bool) {
	switch {
	case setIsHubScene(scene.Name):
		return setHubHints(), true
	case scene.Name == plugSceneName:
		return plugHints(), true
	}
	return nil, false
}

// ── Scene registration ────────────────────────────────────────────────────

type setHubScene struct{ sceneBase }

func (setHubScene) render(r *sdl.Renderer, c *Config) bool {
	setHubRender(r, c)
	return true
}

func (setHubScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool { return setHubKey(e, c) }

func (setHubScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return setHubPad(e, c)
}

func init() {
	for _, name := range setHubSceneNames {
		registerScene(setHubScene{sceneBase{name: name}})
	}
}

// setuiRailWidth is the settings rail's width on a screen of screenW: 22% of
// the screen, between 200 and 290 px.
func setuiRailWidth(screenW int32) int32 {
	railW := screenW * 22 / 100
	if railW < 200 {
		railW = 200
	}
	if railW > 290 {
		railW = 290
	}
	return railW
}

// setuiRailTextRoom is a section title's room in a rail of railW: the rail's
// 18 px left inset, its widest icon (24 px), the 12 px gap and a 12 px margin.
func setuiRailTextRoom(railW int32) int32 {
	return overlayTextRoom(railW, 18+24+12, 12, 0)
}
