package main

// cardsweep_ui.go — the "Clean up card" screen (Tools → System, Home search).
//
// One list of cleanable groups, each with a switch (all on by default), its
// size and count, and a Clean button that asks once and deletes what is
// marked. X on a group shows the files that will go. Games, saves, BIOS and
// the JukaHub app are never in the list; see cardsweep.go for what each group
// holds. The scan and the delete run on goroutines; the screen reads their
// progress every frame.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// cardSweepSceneName is the scene the Tools hub and Home search open.
const cardSweepSceneName = "CardCleanup"

// cardSweepUI is the screen's state. Main thread only.
var cardSweepUI struct {
	nav      tbxNav
	on       map[string]bool
	onInit   bool
	groups   []cardSweepGroup
	scanned  bool
	scanning bool
	cleaning bool
	readOnly bool
	free     int64
	total    int64
	folders  []cardSweepFolderUse
	report   string
	gen      uint64
}

// cardCleanupOpen opens the screen (cross-area contract: Tools hub and Home
// search call it).
func cardCleanupOpen(config *Config) {
	toolsPagesOpen(config, cardSweepSceneName)
}

// cardSweepEnter runs once per visit: the card is scanned at once.
func cardSweepEnter(config *Config) {
	_ = config
	cardSweepUI.nav.scroll = 0
	cardSweepUI.nav.focus = ""
	cardSweepUI.scanned = false
	cardSweepUI.report = ""
	cardSweepStartScan()
}

// cardSweepLeave forgets any scan answer still on its way.
func cardSweepLeave() {
	cardSweepUI.gen++
	cardSweepUI.scanning = false
}

type cardSweepScene struct{ sceneBase }

func (cardSweepScene) render(r *sdl.Renderer, c *Config) bool {
	cardSweepRender(r, c)
	return true
}

func (cardSweepScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return tbxDispatch(c, tbxKeyAction(e), cardSweepAction)
}

func (cardSweepScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return tbxDispatch(c, tbxPadAction(e), cardSweepAction)
}

func init() { registerScene(cardSweepScene{sceneBase{name: cardSweepSceneName}}) }

// cardSweepHubTile is the Tools hub's tile (System).
func cardSweepHubTile() toolsHubTile {
	t := toolsHubTile{id: "cardcleanup", label: "Clean up card", icon: "broom",
		value: "Free space safely: swap file, old logs, backups and junk"}
	if cardSweepUI.cleaning {
		t.value, t.tone = "Cleaning…", toolsHubToneBusy
	} else if cardSweepUI.scanning {
		t.value, t.tone = "Scanning…", toolsHubToneBusy
	} else if cardSweepUI.scanned {
		if total, files := cardSweepTotal(cardSweepUI.groups, cardSweepUI.on); total > 0 || files > 0 {
			t.tone = toolsHubToneGood
			if total > 0 {
				t.value = formatSize(total) + " can be freed"
			} else {
				t.value = pluralizeCount(files, "item", "items") + " can be removed"
			}
		} else {
			t.value = "Nothing to clean"
		}
	}
	return t
}

// cardSweepStartScan scans the card off the render thread.
func cardSweepStartScan() {
	if cardSweepUI.scanning || cardSweepUI.cleaning {
		return
	}
	cardSweepUI.scanning = true
	cardSweepUI.gen++
	gen := cardSweepUI.gen
	roots := cardSweepDefaultRoots()
	go func() {
		res := cardSweepScanAll(roots)
		tbxPost(func() {
			if cardSweepUI.gen != gen || !cardSweepUI.scanning {
				return
			}
			cardSweepUI.scanning = false
			cardSweepUI.scanned = true
			cardSweepUI.groups = res.Groups
			cardSweepUI.readOnly = res.ReadOnly
			cardSweepUI.free = res.Free
			cardSweepUI.total = res.Total
			cardSweepUI.folders = res.Folders
			if cardSweepUI.on == nil {
				cardSweepUI.on = map[string]bool{}
			}
			for _, g := range res.Groups {
				if len(g.Paths) == 0 {
					continue
				}
				if !cardSweepUI.onInit {
					cardSweepUI.on[g.ID] = cardSweepDefaultOn(g.ID)
				} else if _, ok := cardSweepUI.on[g.ID]; !ok {
					cardSweepUI.on[g.ID] = cardSweepDefaultOn(g.ID)
				}
			}
			cardSweepUI.onInit = true
			// One press is enough: the Clean row takes the focus on a fresh visit.
			if cardSweepUI.nav.focus == "" {
				cardSweepUI.nav.focus = "clean"
			}
		})
	}()
}

// cardSweepGroupOn reports whether group id is switched on.
func cardSweepGroupOn(id string) bool {
	if cardSweepUI.on == nil {
		return false
	}
	return cardSweepUI.on[id]
}

// cardSweepSelectedGroups lists the switched-on groups that have something.
func cardSweepSelectedGroups() []cardSweepGroup {
	var out []cardSweepGroup
	for _, g := range cardSweepUI.groups {
		if cardSweepGroupOn(g.ID) && len(g.Paths) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// cardSweepToggle flips one group's switch.
func cardSweepToggle(id string) {
	if cardSweepUI.on == nil {
		cardSweepUI.on = map[string]bool{}
	}
	cardSweepUI.on[id] = !cardSweepUI.on[id]
}

// cardSweepAllSelected reports whether every group with something in it is
// switched on.
func cardSweepAllSelected() bool {
	any := false
	for _, g := range cardSweepUI.groups {
		if len(g.Paths) == 0 {
			continue
		}
		if !cardSweepGroupOn(g.ID) {
			return false
		}
		any = true
	}
	return any
}

// cardSweepToggleAll turns every group with something on, or all off when
// they are all on already.
func cardSweepToggleAll() {
	anyOn := false
	for _, g := range cardSweepUI.groups {
		if len(g.Paths) > 0 && cardSweepGroupOn(g.ID) {
			anyOn = true
			break
		}
	}
	if cardSweepUI.on == nil {
		cardSweepUI.on = map[string]bool{}
	}
	for _, g := range cardSweepUI.groups {
		if len(g.Paths) > 0 {
			cardSweepUI.on[g.ID] = !anyOn
		}
	}
}

// cardSweepGroupByID finds a group from the last scan.
func cardSweepGroupByID(id string) (cardSweepGroup, bool) {
	for _, g := range cardSweepUI.groups {
		if g.ID == id {
			return g, true
		}
	}
	return cardSweepGroup{}, false
}

// cardSweepSub is a group's subtitle: its detail, or "Nothing found".
func cardSweepSub(g cardSweepGroup) string {
	if g.Note != "" && len(g.Paths) == 0 {
		return g.Note
	}
	if len(g.Paths) == 0 {
		return "Nothing found · " + g.Detail
	}
	return g.Detail
}

// cardSweepSizeText is a group's right-hand size and count.
func cardSweepSizeText(g cardSweepGroup) string {
	if len(g.Paths) == 0 {
		return "Nothing"
	}
	if g.ID == cardSweepEmpty {
		return pluralizeCount(g.Count, "folder", "folders")
	}
	return formatSize(g.Bytes) + " · " + pluralizeCount(g.Count, "file", "files")
}

// cardSweepPreviewBody lists what a group will remove, for the details sheet.
func cardSweepPreviewBody(g cardSweepGroup) string {
	if len(g.Paths) == 0 {
		if g.Note != "" {
			return g.Note
		}
		return "Nothing to remove in this group."
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%s in %s:\n", pluralizeCount(g.Count, "file", "files"), formatSize(g.Bytes)))
	const maxShown = 40
	for i, p := range g.Paths {
		if i >= maxShown {
			b.WriteString(fmt.Sprintf("…and %d more\n", len(g.Paths)-maxShown))
			break
		}
		line := filepath.Base(p)
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			line += "/"
		}
		b.WriteString("• " + line + "\n")
	}
	if g.Note != "" {
		b.WriteString("\n" + g.Note)
	}
	b.WriteString("\n## Kept\nGames, saves, BIOS, media and the JukaHub app itself are never touched.")
	return b.String()
}

// ── Drawing ──────────────────────────────────────────────────────────────

func cardSweepRender(renderer *sdl.Renderer, config *Config) {
	groups := cardSweepUI.groups
	total, files := cardSweepTotal(groups, cardSweepUI.on)
	selectedGroups := 0
	hasAny := false
	for _, g := range groups {
		if len(g.Paths) == 0 {
			continue
		}
		hasAny = true
		if cardSweepGroupOn(g.ID) {
			selectedGroups++
		}
	}
	status, statusColor := "", ColorTextMuted()
	switch {
	case cardSweepUI.cleaning:
		status, statusColor = "Cleaning…", ToastWarnInk()
	case cardSweepUI.scanning:
		status, statusColor = "Scanning…", ColorTextAccent()
	case cardSweepUI.scanned && cardSweepUI.readOnly:
		status, statusColor = "Card is read-only", ToastWarnInk()
	case cardSweepUI.scanned && total > 0:
		status, statusColor = formatSize(total)+" can be freed", ToastSuccessInk()
	case cardSweepUI.scanned && files > 0:
		status, statusColor = pluralizeCount(files, "item", "items")+" can be removed", ToastSuccessInk()
	case cardSweepUI.scanned:
		status = "Nothing to clean"
	}
	header := tbxHeader("Clean up card", "Free space safely in one press", "broom", status, statusColor)
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	frame := tbxBeginFrame(renderer, config, header)
	body := frame.bodyRect()
	nav := &cardSweepUI.nav
	nav.begin(body.Y, body.H)
	tbxClip(renderer, body)
	top := body.Y - nav.scroll
	x, w := frame.x, frame.w
	y := int32(0)
	row := 0
	rowH := tbxRowHeight(fonts)
	drawRow := func(id string, spec tbxRowSpec) sdl.Rect {
		rect := sdl.Rect{X: x, Y: y, W: w, H: rowH}
		screen := rect
		screen.Y += top
		if screen.Y+rowH >= body.Y && screen.Y <= body.Y+body.H {
			tbxDrawRow(renderer, config, fonts, screen, spec, id != "" && nav.focused(id))
		}
		if id != "" {
			nav.add(id, rect, row, false)
			row++
		}
		y += rowH + 8
		return screen
	}

	// The summary card: the one number that matters, what it means, and the
	// progress of a scan or a clean.
	heroH := rowH + 24
	cardSweepDrawHero(renderer, config, fonts, sdl.Rect{X: x, Y: top + y, W: w, H: heroH},
		total, files, selectedGroups, cardSweepUI.free, cardSweepUI.total)
	nav.extend(y + heroH)
	y += heroH + 16

	// Where the space is: the biggest folders on the card, from the scan.
	if cardSweepUI.scanned && !cardSweepUI.scanning && len(cardSweepUI.folders) > 0 {
		tbxDrawSection(renderer, config, "Where the space is", "folder", x, top+y, w)
		y += tbxSectionHeight
		for _, f := range cardSweepUI.folders {
			sub := pluralizeCount(f.Files, "file", "files")
			if cardSweepUI.total > 0 {
				sub += fmt.Sprintf(" · %d%% of the card", int(float64(f.Bytes)*100/float64(cardSweepUI.total)+0.5))
			}
			drawRow("", tbxRowSpec{icon: "folder", title: f.Name + "/", subtitle: sub, pill: formatSize(f.Bytes), tone: tbxToneNeutral})
		}
		y += 6
	}

	if cardSweepUI.scanned && !cardSweepUI.scanning && !hasAny {
		tbxDrawEmpty(renderer, config, sdl.Rect{X: x, Y: top + y, W: w, H: 170}, "check",
			"The card is clean", "No swap file, old logs, backups, junk, caches or leftovers were found.")
		y += 186
	} else if hasAny || cardSweepUI.scanning {
		tbxDrawSection(renderer, config, "What to clean", "broom", x, top+y, w)
		y += tbxSectionHeight
		for _, g := range groups {
			id := "g:" + g.ID
			rect := sdl.Rect{X: x, Y: y, W: w, H: rowH}
			screen := rect
			screen.Y += top
			if screen.Y+rowH >= body.Y && screen.Y <= body.Y+body.H {
				cardSweepDrawGroupRow(renderer, config, fonts, screen, g, cardSweepGroupOn(g.ID), nav.focused(id))
			}
			nav.add(id, rect, row, false)
			row++
			y += rowH + 8
		}
		y += 6

		tbxDrawSection(renderer, config, "Clean", "play", x, top+y, w)
		y += tbxSectionHeight
		allLabel := cardSweepAllHint()
		drawRow("all", tbxRowSpec{icon: "checklist", title: allLabel, subtitle: "X on a group shows its files", pill: allLabel, tone: tbxToneNeutral})
		cleanSub := "Nothing selected"
		cleanTone := tbxToneNeutral
		if cardSweepUI.cleaning {
			done := cardSweepCleanDone.Load()
			all := cardSweepCleanTotal.Load()
			cleanSub = "Removing the selected files…"
			if all > 0 {
				cleanSub = fmt.Sprintf("Removing %d of %d…", done, all)
			}
			cleanTone = tbxToneWarn
		} else if total > 0 || files > 0 {
			if total > 0 {
				cleanSub = fmt.Sprintf("Frees %s from %s", formatSize(total), pluralizeCount(files, "file", "files"))
			} else {
				cleanSub = fmt.Sprintf("Removes %s", pluralizeCount(files, "empty folder", "empty folders"))
			}
			cleanTone = tbxToneAccent
		}
		cleanDisabled := (total == 0 && files == 0) || cardSweepUI.cleaning || cardSweepUI.scanning || cardSweepUI.readOnly
		cleanRect := drawRow("clean", tbxRowSpec{icon: "broom", title: "Clean selected", subtitle: cleanSub, pill: "Clean", tone: cleanTone, dim: cleanDisabled})
		if cardSweepUI.cleaning && cleanRect.Y+rowH >= body.Y && cleanRect.Y <= body.Y+body.H {
			frac := 0.0
			if all := cardSweepCleanTotal.Load(); all > 0 {
				frac = float64(cardSweepCleanDone.Load()) / float64(all)
			}
			UIProgressBar(renderer, sdl.Rect{X: cleanRect.X + 18, Y: cleanRect.Y + cleanRect.H - 12, W: cleanRect.W - 36, H: 4}, frac, glassA(16), WithAlpha(glassAccent(), 220))
		}
		y += 12

		tbxDrawSection(renderer, config, "What stays", "shield", x, top+y, w)
		y += tbxSectionHeight
		drawRow("", tbxRowSpec{icon: "info", title: "Games, saves, BIOS and JukaHub itself", subtitle: "Never removed — only the files listed above go", dim: true})
		drawRow("", tbxRowSpec{icon: "info", title: "A swap file comes back if Extra memory is on", subtitle: "Settings → Games & emulators → Extra memory (swap)", dim: true})
		if cardSweepUI.report != "" {
			drawRow("", tbxRowSpec{icon: "info", title: "Clean-up report saved", subtitle: cardSweepUI.report, dim: true})
		}
	}

	nav.extend(y)
	tbxUnclip(renderer)
	nav.end()
	tbxDrawScrollbar(renderer, frame.x+frame.w+10, body.Y, body.H, nav.contentH, nav.scroll)
	tbxEndFrame(renderer, config)
}

// cardSweepDrawHero draws the summary card at the top of the screen.
func cardSweepDrawHero(renderer *sdl.Renderer, config *Config, fonts tbxFonts, rect sdl.Rect, total int64, files, selGroups int, free, whole int64) {
	UIListRow(renderer, rect, glassRowRadius, false, false)
	icon := "broom"
	title := "Clean up card"
	sub := "Looking for files that are safe to remove"
	titleInk := ColorTextPrimary()
	progress := -1.0
	switch {
	case cardSweepUI.cleaning:
		icon = "broom"
		title = "Cleaning the card…"
		titleInk = ToastWarnInk()
		done, all := cardSweepCleanDone.Load(), cardSweepCleanTotal.Load()
		if all > 0 {
			sub = fmt.Sprintf("%d of %d items removed", done, all)
			progress = float64(done) / float64(all)
		} else {
			sub = "Removing the selected files"
			progress = 0
		}
	case cardSweepUI.scanning:
		icon = "scan"
		title = "Scanning the card…"
		if seen := cardSweepScanSeen.Load(); seen > 0 {
			sub = fmt.Sprintf("Looking through %s files…", formatNumber(seen))
		}
	case cardSweepUI.readOnly:
		icon = "warning"
		title = "The card is read-only"
		titleInk = ToastWarnInk()
		sub = "Remove the files on a computer, or restart the device first"
	case !cardSweepUI.scanned:
		// Waiting for the first scan.
	case total > 0 || files > 0:
		if total > 0 {
			title = formatSize(total) + " can be freed"
		} else {
			title = pluralizeCount(files, "item", "items") + " can be removed"
		}
		titleInk = ToastSuccessInk()
		sub = pluralizeCount(files, "file", "files") + " in " + pluralizeCount(selGroups, "group", "groups")
		if free > 0 && whole > 0 {
			after := free - total
			if after < 0 {
				after = 0
			}
			sub += " · " + formatSize(free) + " free, " + formatSize(after) + " after"
		}
	default:
		icon = "check"
		title = "The card is clean"
		titleInk = ToastSuccessInk()
		sub = "No swap file, old logs, backups, junk or caches found"
		if free > 0 && whole > 0 {
			sub += " · " + formatSize(free) + " free"
		}
	}
	badge := rect.H - 32
	if badge > 56 {
		badge = 56
	}
	if badge < 32 {
		badge = 32
	}
	box := drawGlassBadge(renderer, sdl.Rect{X: rect.X + 18, Y: rect.Y + (rect.H-badge)/2, W: badge, H: badge})
	DrawHomeIcon(renderer, icon, box, false)
	tx := box.X + box.W + 18
	right := rect.X + rect.W - 20
	textW := right - tx
	if textW < 80 {
		textW = 80
	}
	block := fonts.titleH + 4 + fonts.smallH
	if progress >= 0 {
		block += 12
	}
	y := rect.Y + (rect.H-block)/2
	renderText(renderer, config, fonts.title, ellipsize(fonts.title, title, textW), titleInk, tx, y)
	renderText(renderer, config, fonts.small, ellipsize(fonts.small, sub, textW), ColorTextMuted(), tx, y+fonts.titleH+4)
	if progress >= 0 {
		UIProgressBar(renderer, sdl.Rect{X: tx, Y: y + fonts.titleH + 4 + fonts.smallH + 8, W: textW, H: 5}, progress, glassA(16), WithAlpha(glassAccent(), 220))
	}
}

// cardSweepDrawCheckbox draws a square checkmark: filled accent with a white
// tick when on, an empty outline when off.
func cardSweepDrawCheckbox(renderer *sdl.Renderer, right, cy int32, on bool) sdl.Rect {
	const s = 30
	r := sdl.Rect{X: right - s, Y: cy - s/2, W: s, H: s}
	if on {
		fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, 9, glassAccent())
		strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, 9, 1, glassA(40))
		inner := sdl.Rect{X: r.X + 6, Y: r.Y + 6, W: s - 12, H: s - 12}
		drawHomeGlyphTinted(renderer, "check", inner, sdl.Color{R: 255, G: 255, B: 255, A: 255})
	} else {
		fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, 9, glassA(14))
		strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, 9, 1, glassA(60))
	}
	return r
}

// cardSweepDrawGroupRow draws a group row: icon badge, title and its line,
// the size, and a checkmark. A group with nothing in it has no checkmark and
// is drawn dim.
func cardSweepDrawGroupRow(renderer *sdl.Renderer, config *Config, fonts tbxFonts, r sdl.Rect, g cardSweepGroup, on, focused bool) {
	UIListRow(renderer, r, glassRowRadius, focused, false)
	dim := len(g.Paths) == 0
	x := r.X + 14
	if g.Icon != "" {
		badge := r.H - 24
		if badge > 44 {
			badge = 44
		}
		if badge < 28 {
			badge = 28
		}
		box := drawGlassBadge(renderer, sdl.Rect{X: x, Y: r.Y + (r.H-badge)/2, W: badge, H: badge})
		DrawHomeIcon(renderer, g.Icon, box, focused && !dim)
		x += badge + 14
	}
	right := r.X + r.W - 16
	if !dim {
		cb := cardSweepDrawCheckbox(renderer, right, r.Y+r.H/2, on)
		right = cb.X - 14
	}
	size := cardSweepSizeText(g)
	if size != "" {
		if nw, _ := measureText(fonts.small, size); nw < right-x-100 {
			renderText(renderer, config, fonts.small, size, ColorTextSecondary(), right-nw, r.Y+(r.H-fonts.smallH)/2)
			right -= nw + 14
		}
	}
	textW := right - x
	if textW < 60 {
		textW = 60
	}
	block := fonts.titleH + 3 + fonts.smallH
	y := r.Y + (r.H-block)/2
	titleInk, subInk := ColorTextPrimary(), ColorTextMuted()
	if dim {
		titleInk = ColorTextTertiary()
		subInk = ColorTextTertiary()
	}
	renderText(renderer, config, fonts.title, ellipsize(fonts.title, g.Title, textW), titleInk, x, y)
	renderText(renderer, config, fonts.small, ellipsize(fonts.small, cardSweepSub(g), textW), subInk, x, y+fonts.titleH+3)
}

// ── Input ────────────────────────────────────────────────────────────────

func cardSweepAction(config *Config, act tbxAction) bool {
	nav := &cardSweepUI.nav
	switch act {
	case tbxActConfirm:
		cardSweepActivate(config, nav.focus)
		return true
	case tbxActX:
		if strings.HasPrefix(nav.focus, "g:") {
			cardSweepShowGroup(config, strings.TrimPrefix(nav.focus, "g:"))
			return true
		}
		if !cardSweepUI.cleaning {
			cardSweepToggleAll()
			PlayActivateSound()
		}
		return true
	case tbxActY:
		if !cardSweepUI.cleaning {
			cardSweepStartScan()
			ShowToast("Scanning the card…", ToastKindInfo)
		}
		return true
	case tbxActBack:
		return false
	}
	return tbxNavAction(nav, act)
}

func cardSweepClick(mx, my int32, config *Config) bool {
	it, ok := cardSweepUI.nav.hit(mx, my)
	if !ok {
		return false
	}
	cardSweepUI.nav.focus = it.id
	cardSweepActivate(config, it.id)
	return true
}

func cardSweepHints() []FooterHint {
	hints := []FooterHint{{Button: "D-Pad", Label: "Navigate"}}
	focus := cardSweepUI.nav.focus
	switch {
	case strings.HasPrefix(focus, "g:"):
		hints = append(hints, FooterHint{Button: "A", Label: "Switch"}, FooterHint{Button: "X", Label: "Show files"})
	case focus == "clean":
		hints = append(hints, FooterHint{Button: "A", Label: "Clean"}, FooterHint{Button: "X", Label: cardSweepAllHint()})
	case focus == "all":
		hints = append(hints, FooterHint{Button: "A", Label: cardSweepAllHint()})
	default:
		hints = append(hints, FooterHint{Button: "X", Label: cardSweepAllHint()})
	}
	return append(hints, FooterHint{Button: "Y", Label: "Rescan"}, FooterHint{Button: "B", Label: "Back"})
}

// cardSweepAllHint is the X label for select all/none.
func cardSweepAllHint() string {
	if cardSweepAllSelected() {
		return "Select none"
	}
	return "Select all"
}

func cardSweepActivate(config *Config, id string) {
	switch {
	case strings.HasPrefix(id, "g:"):
		if cardSweepUI.cleaning {
			return
		}
		gid := strings.TrimPrefix(id, "g:")
		g, ok := cardSweepGroupByID(gid)
		if !ok || len(g.Paths) == 0 {
			return
		}
		PlayActivateSound()
		cardSweepToggle(gid)
	case id == "all":
		if cardSweepUI.cleaning || !cardSweepUI.scanned {
			return
		}
		PlayActivateSound()
		cardSweepToggleAll()
	case id == "clean":
		cardSweepAskClean(config)
	}
}

// cardSweepShowGroup shows the files one group will remove.
func cardSweepShowGroup(config *Config, gid string) {
	g, ok := cardSweepGroupByID(gid)
	if !ok {
		return
	}
	PlayActivateSound()
	tbxOpenSheet(config, tbxSheetSpec{
		title: g.Title, subtitle: cardSweepSizeText(g), icon: g.Icon,
		body: cardSweepPreviewBody(g), tall: len(g.Paths) > 8,
		buttons: []tbxSheetButton{{label: "Close", primary: true}},
	})
}

// cardSweepAskClean asks once before anything is deleted.
func cardSweepAskClean(config *Config) {
	if cardSweepUI.cleaning || cardSweepUI.scanning {
		return
	}
	if cardSweepUI.readOnly {
		ShowToast("The card is read-only — nothing was changed", ToastKindWarning)
		return
	}
	sel := cardSweepSelectedGroups()
	if len(sel) == 0 {
		ShowToast("Nothing selected to clean", ToastKindInfo)
		return
	}
	bytes, files := cardSweepTotal(sel, cardSweepUI.on)
	var b strings.Builder
	if bytes > 0 {
		b.WriteString(fmt.Sprintf("These %s (%s) are deleted for good:\n", pluralizeCount(files, "item", "items"), formatSize(bytes)))
	} else {
		b.WriteString(fmt.Sprintf("These %s are deleted for good:\n", pluralizeCount(files, "item", "items")))
	}
	for _, g := range sel {
		b.WriteString("• " + g.Title + " — " + cardSweepSizeText(g) + "\n")
	}
	b.WriteString("\n## Kept\nGames, saves, BIOS, media and the JukaHub app itself are never touched.")
	sub := formatSize(bytes) + " will be freed"
	if bytes == 0 {
		sub = pluralizeCount(files, "folder", "folders") + " will be removed"
	}
	tbxOpenSheet(config, tbxSheetSpec{
		title: "Clean up the card?", subtitle: sub, icon: "broom",
		body: b.String(), buttons: []tbxSheetButton{{label: "Cancel"}, {label: "Clean", primary: true, run: func() { cardSweepRunClean(sel) }}},
	})
}

// cardSweepRunClean deletes the selected groups off the render thread, then
// rescans.
func cardSweepRunClean(sel []cardSweepGroup) {
	if cardSweepUI.cleaning {
		return
	}
	cardSweepUI.cleaning = true
	roots := cardSweepDefaultRoots()
	on := map[string]bool{}
	for _, g := range sel {
		on[g.ID] = true
	}
	ShowToast("Cleaning the card…", ToastKindInfo)
	go func() {
		res := cardSweepDelete(sel, on, roots)
		report := ""
		if res.Removed > 0 || res.Failed > 0 {
			report = cardSweepWriteReport(roots, res, sel)
		}
		tbxPost(func() {
			cardSweepUI.cleaning = false
			cardSweepUI.report = report
			switch {
			case res.Removed == 0 && res.Failed > 0:
				msg := "Could not clean: " + firstLine(res.FirstError)
				ShowToast(msg, ToastKindError)
			case res.Failed > 0:
				ShowToast(fmt.Sprintf("Cleaned %s · %d items left (%s)", formatSize(res.Freed), res.Failed, firstLine(res.FirstError)), ToastKindWarning)
			case res.Removed == 0:
				ShowToast("Nothing was there to clean", ToastKindInfo)
			case res.Freed == 0:
				ShowToast(fmt.Sprintf("Cleaned · %s removed", pluralizeCount(res.Removed, "item", "items")), ToastKindSuccess)
			default:
				ShowToast(fmt.Sprintf("Cleaned %s · %s removed", formatSize(res.Freed), pluralizeCount(res.Removed, "item", "items")), ToastKindSuccess)
			}
			cardSweepStartScan()
		})
	}()
}
