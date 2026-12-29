package main

// Temporary probe for the Calendar app's Upcoming view. Not part of the
// project: delete after the check.

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

func calProbeTitles(evs []calEvent) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.Title
	}
	return out
}

func calProbePNG(t *testing.T, name string, f focusFrame) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, int(f.w), int(f.h)))
	for y := int32(0); y < f.h; y++ {
		for x := int32(0); x < f.w; x++ {
			off := (int(y)*int(f.w) + int(x)) * 4
			i := img.PixOffset(int(x), int(y))
			img.Pix[i] = f.px[off+2]
			img.Pix[i+1] = f.px[off+1]
			img.Pix[i+2] = f.px[off]
			img.Pix[i+3] = 255
		}
	}
	path := filepath.Join(os.TempDir(), name+".png")
	fh, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	if err := png.Encode(fh, img); err != nil {
		fh.Close()
		t.Fatalf("encode %s: %v", name, err)
	}
	fh.Close()
	t.Logf("PNG %s", path)
}

func calProbeKey(sym sdl.Keycode, repeat uint8) *sdl.KeyboardEvent {
	return &sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sym}, Repeat: repeat}
}

func calProbePad(btn uint8) *sdl.ControllerButtonEvent {
	return &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: btn}
}

func TestCalendarProbe3(t *testing.T) {
	focusTestRestore(t)
	legibleTestInitFonts(t)
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("sdl init: %v", err)
	}
	focusTestTheme(t, "hub")
	cfg := focusMenuConfig()
	osAppsEnsureScenes(cfg)
	idx := sceneIndexExact(cfg, calendarSceneName)
	if idx < 0 {
		t.Fatal("osAppsEnsureScenes did not add the Calendar scene")
	}
	currentSceneIndex = idx
	screenWidth, screenHeight = 1280, 720
	a11y.fontScale = 1
	a11yRefreshFonts()
	ClearTextCache()
	ClearShapeCache()
	ClearIconAtlas()

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	day := func(n int) time.Time { return today.AddDate(0, 0, n) }

	// Two tasks on today, so the Day header shows its task count.
	tasksMu.Lock()
	tasksState.loaded = true
	tasksState.noSave = true
	tasksState.doc = tasksDoc{
		Version: 1, NextID: 4,
		Lists: []taskList{{ID: 1, Name: "Home"}},
		Items: []taskItem{
			{ID: 2, List: 1, Text: "Buy milk", Due: day(0).Format("2006-01-02")},
			{ID: 3, List: 1, Text: "Call Sam", Due: day(0).Format("2006-01-02") + "T18:00"},
		},
	}
	tasksMu.Unlock()
	tasksRev.Add(1)

	// Synced events: one past day, three today, one zero-length, three later.
	evs := []calEvent{
		{UID: "past", Title: "Past yesterday", Source: "Home", Start: day(-1).Add(10 * time.Hour), End: day(-1).Add(11 * time.Hour)},
		{UID: "allday", Title: "Day off", Source: "Home", AllDay: true, Start: day(0), End: day(1)},
		{UID: "early", Title: "Early call", Source: "Work", Start: day(0).Add(5 * time.Minute), End: day(0).Add(30 * time.Minute)},
		{UID: "late", Title: "Late dinner", Source: "Home", Location: "Kitchen", Start: day(0).Add(23*time.Hour + 30*time.Minute), End: day(0).Add(23*time.Hour + 50*time.Minute)},
		{UID: "dentist", Title: "Dentist", Source: "Work", Location: "Clinic", Start: day(1).Add(9 * time.Hour), End: day(1).Add(10 * time.Hour)},
		{UID: "zero", Title: "Zero length", Source: "Home", Start: day(2).Add(8 * time.Hour), End: day(2).Add(8 * time.Hour)},
		{UID: "trip", Title: "Trip", Source: "Home", AllDay: true, Start: day(3), End: day(5)},
		{UID: "future", Title: "Concert", Source: "Work", Location: "Hall", Start: day(10).Add(14 * time.Hour), End: day(10).Add(16 * time.Hour)},
	}
	calSync.mu.Lock()
	calSync.bySource = map[string][]calEvent{"probe": evs}
	calSync.etags = map[string]string{}
	calSync.fetched = map[string]time.Time{}
	calSync.lastRun = time.Now()
	calSyncRebuildLocked()
	calSync.mu.Unlock()
	calSync.hasSources.Store(true)

	calEvSelect(now.Year(), now.Month(), now.Day())
	calApp.detail = calAppDetailState{}
	calApp.keepDetail = false
	calApp.view = calAppViewDay
	calApp.scroll, calApp.visibleRows = 0, 0
	calApp.upIdx, calApp.upScroll, calApp.upRows = 0, 0, 0
	calApp.built = false
	calApp.upRev, calApp.upDay, calApp.up = 0, 0, nil
	calendarButtonFocus = calBtnNone

	// ── Upcoming list contents, order and day boundary ──
	up := calAppUpcomingList(now)
	wantOrder := []string{"Day off", "Early call", "Late dinner", "Dentist", "Zero length", "Trip", "Concert"}
	if got := calProbeTitles(up); len(got) != len(wantOrder) {
		t.Fatalf("upcoming list: got %v, want %v", got, wantOrder)
	}
	for i, w := range wantOrder {
		if up[i].Title != w {
			t.Fatalf("upcoming[%d] = %q, want %q (list %v)", i, up[i].Title, w, calProbeTitles(up))
		}
	}
	// From tomorrow on, today's events (and the all-day today) are behind.
	upT := calAppUpcomingList(day(1).Add(12 * time.Hour))
	wantT := []string{"Dentist", "Zero length", "Trip", "Concert"}
	if got := calProbeTitles(upT); len(got) != len(wantT) {
		t.Fatalf("upcoming from tomorrow: got %v, want %v", got, wantT)
	}
	for i, w := range wantT {
		if upT[i].Title != w {
			t.Fatalf("upcoming-tomorrow[%d] = %q, want %q", i, upT[i].Title, w)
		}
	}
	// The cache answers the same day from the same slice.
	again := calAppUpcomingList(day(1).Add(15 * time.Hour))
	if len(again) != len(wantT) || &again[0] != &calApp.up[0] {
		t.Fatal("upcoming list did not use its cache")
	}
	up = calAppUpcomingList(now)
	if len(up) != len(wantOrder) {
		t.Fatalf("upcoming list after cache rebuild: %v", calProbeTitles(up))
	}

	// ── View toggles ──
	if !calendarAppActive(cfg) {
		t.Fatal("calendarAppActive is false on the Calendar scene")
	}
	if !calendarAppHandleKey(calProbeKey(sdl.K_u, 0), cfg) || calApp.view != calAppViewUpcoming {
		t.Fatalf("U key: view %d, want Upcoming", calApp.view)
	}
	calAppToggleView()
	if calApp.view != calAppViewDay {
		t.Fatalf("toggle back: view %d, want Day", calApp.view)
	}
	calendarAppTrigger(cfg)
	if calApp.view != calAppViewUpcoming {
		t.Fatalf("L2 trigger: view %d, want Upcoming", calApp.view)
	}
	// Entering the app goes back to Day and today.
	calApp.upIdx = 3
	calApp.upScroll = 2
	calendarAppEnter(cfg)
	if calApp.view != calAppViewDay || calApp.upIdx != 0 || calApp.upScroll != 0 || calEvSelectedDay() != now.Day() {
		t.Fatalf("enter: view %d upIdx %d upScroll %d sel %d, want Day/today", calApp.view, calApp.upIdx, calApp.upScroll, calEvSelectedDay())
	}

	// ── Select / Tab step and wrap in both views ──
	calApp.view = calAppViewUpcoming
	calApp.upIdx, calApp.upScroll, calApp.upRows = 0, 0, 0
	calAppStep(1)
	if calApp.upIdx != 1 {
		t.Fatalf("upcoming step: upIdx %d, want 1", calApp.upIdx)
	}
	calAppStep(-1)
	calAppStep(-1)
	if calApp.upIdx != len(wantOrder)-1 {
		t.Fatalf("upcoming wrap back: upIdx %d, want %d", calApp.upIdx, len(wantOrder)-1)
	}
	if !calendarAppHandleKey(calProbeKey(sdl.K_TAB, 0), cfg) || calApp.upIdx != 0 {
		t.Fatalf("Tab in upcoming: upIdx %d, want wrap to 0", calApp.upIdx)
	}
	calAppWrap := 0
	for i := 0; i < len(wantOrder); i++ {
		calAppStep(1)
		calAppWrap++
	}
	if calApp.upIdx != 0 || calAppWrap != len(wantOrder) {
		t.Fatalf("upcoming full cycle: upIdx %d after %d steps", calApp.upIdx, calAppWrap)
	}

	// ── Enter opens the picked upcoming event's details ──
	calApp.upIdx = 3
	if !calendarAppHandleKey(calProbeKey(sdl.K_RETURN, 0), cfg) {
		t.Fatal("Enter not handled in Upcoming")
	}
	if !calApp.detail.open || calApp.detail.ev.Title != "Dentist" || calApp.detail.ev.Location != "Clinic" {
		t.Fatalf("Enter on upcoming pick opened %+v, want Dentist at Clinic", calApp.detail)
	}
	calendarAppTrigger(cfg)
	if calApp.view != calAppViewUpcoming || !calApp.detail.open {
		t.Fatal("L2 changed the view while details were open")
	}
	if !calAppDetailKey(calProbeKey(sdl.K_ESCAPE, 0)) || calApp.detail.open || calApp.view != calAppViewUpcoming {
		t.Fatalf("Esc close detail: open %v view %d, want closed and still Upcoming", calApp.detail.open, calApp.view)
	}

	// ── Wheel helper and real wheel handler ──
	idxW, scrW := 0, 0
	calWheelRow(&idxW, &scrW, 3, 7, 2)
	if scrW != 2 || idxW != 2 {
		t.Fatalf("calWheelRow scroll: idx %d scroll %d, want 2/2", idxW, scrW)
	}
	calWheelRow(&idxW, &scrW, 3, 7, 10)
	if scrW != 4 || idxW != 4 {
		t.Fatalf("calWheelRow clamp bottom: idx %d scroll %d, want 4/4", idxW, scrW)
	}
	calWheelRow(&idxW, &scrW, 3, 7, -10)
	if scrW != 0 || idxW != 2 {
		t.Fatalf("calWheelRow clamp top: idx %d scroll %d, want 2/0", idxW, scrW)
	}
	calApp.upIdx, calApp.upScroll, calApp.upRows = 0, 0, 2
	if !calendarAppWheel(2) {
		t.Fatal("wheel not handled in Upcoming")
	}
	if calApp.upScroll != 2 || calApp.upIdx != 2 {
		t.Fatalf("wheel upcoming: scroll %d idx %d, want 2/2", calApp.upScroll, calApp.upIdx)
	}
	if !calendarAppWheel(10) || calApp.upScroll != len(wantOrder)-2 || calApp.upIdx != len(wantOrder)-2 {
		t.Fatalf("wheel upcoming clamp: scroll %d idx %d, want %d", calApp.upScroll, calApp.upIdx, len(wantOrder)-2)
	}
	calApp.upIdx, calApp.upScroll, calApp.upRows = 0, 0, 0

	// ── Day 1280x720: render and check the header pills ──
	calApp.view = calAppViewDay
	calApp.upIdx, calApp.upScroll, calApp.upRows = 0, 0, 0
	calApp.built = false
	calEvSelect(now.Year(), now.Month(), now.Day())
	if n := len(tasksCalDays(now.Year(), now.Month())[now.Day()]); n != 2 {
		t.Fatalf("tasks seed: %d tasks today, want 2", n)
	}
	frame := focusRender(t, 1280, 720, func(r *sdl.Renderer) { calendarAppRender(r, cfg) })
	calProbePNG(t, "calprobe_day_1280", frame)
	if calApp.viewRect.W <= 0 || calApp.todayRect.W <= 0 || calApp.syncRect.W <= 0 {
		t.Fatalf("day header pills missing: view %+v today %+v sync %+v", calApp.viewRect, calApp.todayRect, calApp.syncRect)
	}
	if calApp.viewRect.X+calApp.viewRect.W > calApp.todayRect.X || calApp.todayRect.X+calApp.todayRect.W > calApp.syncRect.X {
		t.Fatalf("header pills overlap: view %+v today %+v sync %+v", calApp.viewRect, calApp.todayRect, calApp.syncRect)
	}
	if calApp.viewRect.X < 0 {
		t.Fatalf("Upcoming pill off screen: %+v", calApp.viewRect)
	}
	t.Logf("day 1280: rows %d, hits %d, view pill %+v", calApp.visibleRows, len(calApp.rowHits), calApp.viewRect)

	// Click the Upcoming pill.
	if !calendarAppClick(calApp.viewRect.X+calApp.viewRect.W/2, calApp.viewRect.Y+calApp.viewRect.H/2, cfg) {
		t.Fatal("click on Upcoming pill not handled")
	}
	if calApp.view != calAppViewUpcoming {
		t.Fatalf("Upcoming pill click: view %d, want Upcoming", calApp.view)
	}

	// ── Upcoming 1280x720: render and click a row ──
	frame = focusRender(t, 1280, 720, func(r *sdl.Renderer) { calendarAppRender(r, cfg) })
	calProbePNG(t, "calprobe_up_1280", frame)
	t.Logf("upcoming 1280: rows %d of %d, hits %d", calApp.upRows, len(wantOrder), len(calApp.rowHits))
	if calApp.upRows < 1 || len(calApp.rowHits) == 0 {
		t.Fatalf("upcoming render: rows %d hits %d", calApp.upRows, len(calApp.rowHits))
	}
	var hit calAppRowHit
	found := false
	for _, h := range calApp.rowHits {
		if h.idx == 2 {
			hit, found = h, true
			break
		}
	}
	if !found {
		t.Fatalf("no hit rect for upcoming row 2: %+v", calApp.rowHits)
	}
	if !calendarAppClick(hit.rect.X+hit.rect.W/2, hit.rect.Y+hit.rect.H/2, cfg) {
		t.Fatal("click on upcoming row not handled")
	}
	if !calApp.detail.open || calApp.detail.ev.Title != "Late dinner" {
		t.Fatalf("click on upcoming row 2 opened %q, want Late dinner", calApp.detail.ev.Title)
	}
	calAppCloseDetail()
	if calApp.detail.open || calApp.view != calAppViewUpcoming {
		t.Fatalf("close detail from upcoming: open %v view %d", calApp.detail.open, calApp.view)
	}

	// Click the pill again (now "Day") to return.
	if !calendarAppClick(calApp.viewRect.X+calApp.viewRect.W/2, calApp.viewRect.Y+calApp.viewRect.H/2, cfg) {
		t.Fatal("click on Day pill not handled")
	}
	if calApp.view != calAppViewDay {
		t.Fatalf("Day pill click: view %d, want Day", calApp.view)
	}
	// Day view select/Tab still steps the selected day's events.
	calApp.view = calAppViewDay
	calEvSel.idx, calApp.scroll = 0, 0
	calEvSelect(now.Year(), now.Month(), now.Day())
	calAppStep(1)
	if calEvSel.idx != 1 {
		t.Fatalf("day step: idx %d, want 1", calEvSel.idx)
	}

	// ── PgDn stays in Upcoming; a day move returns to Day ──
	calApp.view = calAppViewUpcoming
	if !calendarAppHandleKey(calProbeKey(sdl.K_PAGEDOWN, 0), cfg) || calApp.view != calAppViewUpcoming {
		t.Fatalf("PgDn in upcoming: view %d, want Upcoming", calApp.view)
	}
	if !calendarAppHandleKey(calProbeKey(sdl.K_LEFT, 0), cfg) {
		t.Fatal("Left not handled")
	}
	if calApp.view != calAppViewDay {
		t.Fatalf("Left in upcoming: view %d, want Day", calApp.view)
	}
	if !calendarAppHandlePad(calProbePad(sdl.CONTROLLER_BUTTON_DPAD_RIGHT), cfg) {
		t.Fatal("D-pad right not handled")
	}
	// Left moved to yesterday; D-pad right moves back to today and stays in Day.
	if calApp.view != calAppViewDay || calEvSelectedDay() != now.Day() {
		t.Fatalf("D-pad right: view %d sel %d, want Day today", calApp.view, calEvSelectedDay())
	}
	if !calendarAppHandlePad(calProbePad(sdl.CONTROLLER_BUTTON_DPAD_RIGHT), cfg) || calEvSelectedDay() != now.AddDate(0, 0, 1).Day() {
		t.Fatalf("D-pad right again: sel %d, want tomorrow", calEvSelectedDay())
	}
	if !calendarAppHandlePad(calProbePad(sdl.CONTROLLER_BUTTON_Y), cfg) {
		t.Fatal("Y not handled")
	}
	if calApp.view != calAppViewDay || calEvSelectedDay() != now.Day() {
		t.Fatalf("Y: view %d sel %d, want Day today", calApp.view, calEvSelectedDay())
	}
	calApp.view = calAppViewUpcoming
	if !calendarAppHandlePad(calProbePad(sdl.CONTROLLER_BUTTON_Y), cfg) || calApp.view != calAppViewDay {
		t.Fatalf("Y in upcoming: view %d, want Day", calApp.view)
	}

	// ── 1024x768 renders ──
	screenWidth, screenHeight = 1024, 768
	a11yRefreshFonts()
	ClearTextCache()
	ClearShapeCache()
	ClearIconAtlas()
	calApp.built = false
	calApp.visibleRows = 0
	calApp.upRows = 0
	calApp.upIdx = 0
	calApp.view = calAppViewDay
	calEvSelect(now.Year(), now.Month(), now.Day())
	frame = focusRender(t, 1024, 768, func(r *sdl.Renderer) { calendarAppRender(r, cfg) })
	calProbePNG(t, "calprobe_day_1024", frame)
	t.Logf("day 1024: rows %d, hits %d, view pill %+v", calApp.visibleRows, len(calApp.rowHits), calApp.viewRect)
	calAppToggleView()
	frame = focusRender(t, 1024, 768, func(r *sdl.Renderer) { calendarAppRender(r, cfg) })
	calProbePNG(t, "calprobe_up_1024", frame)
	t.Logf("upcoming 1024: rows %d of %d, hits %d", calApp.upRows, len(wantOrder), len(calApp.rowHits))

	// ── Footer fit at 1024 and 1280, both views ──
	for _, w := range []int32{1024, 1280} {
		screenWidth, screenHeight = w, 768
		a11yRefreshFonts()
		for _, view := range []int{calAppViewDay, calAppViewUpcoming} {
			calApp.view = view
			band := sceneFooterBand()
			pad := scaleX(16, screenWidth)
			hints := calendarAppFooterHints()
			hints = liquidFooterHint(cfg, hints)
			if v, ok := voiceOrbFooterHint(cfg); ok {
				hints = append([]FooterHint{v}, hints...)
			}
			plan := planFooterHints(cfg, hints, band.W-2*pad)
			name := "day"
			if view == calAppViewUpcoming {
				name = "upcoming"
			}
			t.Logf("%s at %d: %d/%d hints kept, fontH %d, width %d of %d", name, w, len(plan.hints), len(hints), plan.fontHeight, plan.width, band.W-2*pad)
			if len(plan.hints) != len(hints) {
				t.Errorf("%s at %d: footer kept %d of %d hints: %+v", name, w, len(plan.hints), len(hints), plan.hints)
			}
		}
	}

	// ── Empty Upcoming state ──
	screenWidth, screenHeight = 1024, 768
	a11yRefreshFonts()
	calApp.view = calAppViewUpcoming
	calApp.built = false
	calApp.upRows = 0
	calSync.mu.Lock()
	saved := calSync.bySource
	calSync.bySource = map[string][]calEvent{}
	calSyncRebuildLocked()
	calSync.mu.Unlock()
	calSync.hasSources.Store(false)
	calApp.upIdx, calApp.upScroll = 0, 0
	frame = focusRender(t, 1024, 768, func(r *sdl.Renderer) { calendarAppRender(r, cfg) })
	calProbePNG(t, "calprobe_up_empty", frame)
	if calApp.upRows != 1 || len(calApp.rowHits) != 0 {
		t.Fatalf("empty upcoming: rows %d hits %d, want 1/0", calApp.upRows, len(calApp.rowHits))
	}
	// Enter on an empty Upcoming list opens no card.
	calAppOpenDetail()
	if calApp.detail.open {
		t.Fatal("Enter opened a details card on an empty Upcoming list")
	}
	// Select on empty Upcoming does nothing.
	calAppStep(1)
	if calApp.upIdx != 0 {
		t.Fatalf("step on empty upcoming moved pick to %d", calApp.upIdx)
	}
	// Restore the seeded sources.
	calSync.mu.Lock()
	calSync.bySource = saved
	calSyncRebuildLocked()
	calSync.mu.Unlock()
	calSync.hasSources.Store(true)
}
