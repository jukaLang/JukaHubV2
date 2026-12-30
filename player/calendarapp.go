package main

// calendarapp.go — the Calendar app: a full-screen month view with the selected
// day's events, and a details card that opens one event.
//
// The clock's calendar popover (calendarpopover.go) is a quick look at the
// month. The Calendar app is the everyday way in: it is listed in the Start
// menu, the Apps screen, Tools → Everyday apps and Home search, and the
// Calendar widget opens it. The month card on the left works like the
// popover's (D-pad moves the day, L1/R1 change month, Y returns to today, and
// Up from the first week reaches the month arrows and title, then the top
// bar). The card on the right has two views: the Day view lists the selected
// day's events (time, title, place and calendar) with the day's tasks under
// them; the Upcoming view (the header pill, L2 or U on a keyboard) lists
// every event from today on with its date, stepped with Up/Down (the D-pad or
// the arrow keys) or Select. A (or a click on a row) opens the
// event's details — its full date and time, place, calendar and description —
// with buttons for a one-time alarm (a timed event that has not started
// yet), Show day (the event's day in the Day view) and Delete (an event from
// a calendar that takes writes; press it twice). Start (N on a keyboard, or
// the + pill in the card header) adds an event: the keyboard asks for its
// title and the event goes in at 9:00 on the chosen day of the first calendar
// that takes writes. The popover's tapped event opens the same details card.
//
// The app shares the popover's shown month and selected day (calEvSel,
// currentCalendarMonth), so stepping from one to the other keeps the date.
// The month's events come from the same cache (calEvMonthDays), rebuilt when
// the sync index changes, the month changes or the minute turns.

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	// calAppRowH and calAppRowGap size the event rows of the day list.
	calAppRowH   = int32(72)
	calAppRowGap = int32(8)
)

// The right card's views: the selected day, or every event from today on.
const (
	calAppViewDay = iota
	calAppViewUpcoming
)

// The details card's buttons; the focus names one of them.
const (
	calDetailBtnClose = iota
	calDetailBtnAlarm
	calDetailBtnDay
	calDetailBtnDelete
)

// calAppRowHit is a drawn event row's tap target (idx = event index in the list).
type calAppRowHit struct {
	rect sdl.Rect
	idx  int
}

// The detail card's blocks.
const (
	calBlockText = iota
	calBlockDivider
)

// calDetailBlock is one wrapped piece of an event's details: a title, a row
// with an icon or calendar dot, or a divider line.
type calDetailBlock struct {
	kind   int
	icon   string
	dot    sdl.Color
	lines  []string
	font   *ttf.Font
	ink    sdl.Color
	lineH  int32
	gap    int32
	indent int32
}

// calAppDetailState is the open event details card.
type calAppDetailState struct {
	open        bool
	ev          calEvent
	scroll      int32
	maxScroll   int32
	focus       int
	hasAlarmBtn bool
	deleteOK    bool
	deleteArm   bool
	card        sdl.Rect
	closeRect   sdl.Rect
	alarmRect   sdl.Rect
	dayRect     sdl.Rect
	delRect     sdl.Rect
	cacheOK     bool
	cacheSig    string
	blocks      []calDetailBlock
	contentH    int32
}

// calApp is the screen's state: the day list's scroll, the Upcoming view's
// cache, the hit targets the last frame recorded, and the open detail card.
// Main thread only.
var calApp struct {
	built       bool
	y           int
	m           time.Month
	day         int
	scroll      int
	visibleRows int
	keepDetail  bool
	view        int
	pendingAdd  time.Time
	up          []calEvent
	upRev       uint64
	upDay       int
	upIdx       int
	upScroll    int
	upRows      int
	cellW       int32
	cellH       int32
	gridRect    sdl.Rect
	prevRect    sdl.Rect
	nextRect    sdl.Rect
	titleRect   sdl.Rect
	todayRect   sdl.Rect
	syncRect    sdl.Rect
	viewRect    sdl.Rect
	addRect     sdl.Rect
	addCalRect  sdl.Rect
	rowHits     []calAppRowHit
	detail      calAppDetailState
}

// ── Opening ───────────────────────────────────────────────────────────────

// calendarOpenApp opens the Calendar app on today. Main thread.
func calendarOpenApp(config *Config) {
	if config == nil {
		config = appConfig
	}
	if config == nil {
		return
	}
	osAppsEnsureScenes(config)
	now := time.Now()
	calEvSelect(now.Year(), now.Month(), now.Day())
	calApp.detail = calAppDetailState{}
	calApp.keepDetail = false
	calApp.view = calAppViewDay
	calApp.scroll = 0
	calApp.visibleRows = 0
	calApp.upIdx, calApp.upScroll, calApp.upRows = 0, 0, 0
	calendarButtonFocus = calBtnNone
	calAppOpenScene(config)
}

// calendarOpenEvent opens the Calendar app on day y/m/d with event idx's
// details card up. The clock popover's tapped event and the widget's next
// event land here. Main thread.
func calendarOpenEvent(config *Config, y int, m time.Month, d, idx int) {
	if config == nil {
		config = appConfig
	}
	if config == nil {
		return
	}
	osAppsEnsureScenes(config)
	calEvSelect(y, m, d)
	calEvSel.idx = max(idx, 0)
	calApp.scroll = 0
	calApp.visibleRows = 0
	calApp.view = calAppViewDay
	calApp.upIdx, calApp.upScroll, calApp.upRows = 0, 0, 0
	homeCalendarOpen = false
	calendarButtonFocus = calBtnNone
	calApp.keepDetail = false
	changed := calAppOpenScene(config)
	evs := calEvDayEvents()
	if len(evs) == 0 {
		calApp.detail = calAppDetailState{}
		return
	}
	i := min(max(idx, 0), len(evs)-1)
	calEvSel.idx = i
	ev := evs[i]
	calApp.detail = calAppDetailState{
		open:        true,
		ev:          ev,
		hasAlarmBtn: calAppDetailAlarmOK(ev),
	}
	if changed {
		// The scene's enter runs when the fade ends: keep the detail card.
		calApp.keepDetail = true
	}
}

// calAppOpenScene switches to the Calendar scene, creating it in memory when
// the config lacks it. It reports whether a scene change started.
func calAppOpenScene(config *Config) bool {
	idx := sceneIndexExact(config, calendarSceneName)
	if idx < 0 {
		return false
	}
	if idx == currentSceneIndex {
		return false
	}
	changeSceneTo(config, idx)
	return true
}

// calendarAppEnter runs when the Calendar scene is entered (osapps.go). It
// opens on today unless an event's details are on their way in from the clock
// popover (calendarOpenEvent).
func calendarAppEnter(config *Config) {
	calendarButtonFocus = calBtnNone
	calApp.pendingAdd = time.Time{}
	if calApp.keepDetail {
		calApp.keepDetail = false
	} else {
		now := time.Now()
		calEvSelect(now.Year(), now.Month(), now.Day())
		calApp.detail = calAppDetailState{}
		calApp.view = calAppViewDay
		calApp.upIdx, calApp.upScroll, calApp.upRows = 0, 0, 0
	}
	calApp.scroll = 0
	calApp.visibleRows = 0
	calSyncKickIfStale(5 * time.Minute)
}

// ── Detail helpers ────────────────────────────────────────────────────────

// calAppDetailAlarmOK reports whether ev can have a one-time alarm: a timed
// event that has not started yet.
func calAppDetailAlarmOK(ev calEvent) bool {
	return !ev.AllDay && ev.Start.After(time.Now())
}

// calAppShowDetail opens ev's details card.
func calAppShowDetail(ev calEvent) {
	calendarButtonFocus = calBtnNone
	calApp.detail = calAppDetailState{
		open:        true,
		ev:          ev,
		focus:       calDetailBtnClose,
		hasAlarmBtn: calAppDetailAlarmOK(ev),
		deleteOK:    strings.TrimSpace(ev.URL) != "",
	}
	PlayActivateSound()
}

// calAppShowEventDay leaves the details card and shows ev's day in the Day
// view, with ev picked in the day's list.
func calAppShowEventDay(ev calEvent) {
	day := calAppEventDay(ev)
	calApp.detail = calAppDetailState{}
	calApp.view = calAppViewDay
	calApp.rowHits = calApp.rowHits[:0]
	calendarButtonFocus = calBtnNone
	y, m, d := day.Date()
	calEvSelect(y, m, d)
	calApp.scroll = 0
	calApp.visibleRows = 0
	calEvSel.idx = 0
	for i, e := range calEvDayEvents() {
		same := e.Start.Equal(ev.Start) && e.Title == ev.Title
		if ev.UID != "" {
			same = e.UID == ev.UID && e.Start.Equal(ev.Start)
		}
		if same {
			calEvSel.idx = i
			break
		}
	}
	PlayActivateSound()
}

// calAppAddDay is the day a new event goes on: the selected day in the Day
// view, and in Upcoming the picked event's day (today when the list is empty).
func calAppAddDay(now time.Time) time.Time {
	if calApp.view == calAppViewUpcoming {
		if evs := calAppUpcomingList(now); len(evs) > 0 {
			i := min(max(calApp.upIdx, 0), len(evs)-1)
			return calAppEventDay(evs[i])
		}
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	}
	y, m := currentCalendarMonth()
	return time.Date(y, m, calEvSelectedDay(), 0, 0, 0, 0, time.Local)
}

// calAppRequestAdd asks for a new event on day. The next frame opens the
// title prompt, so the key that asked for it (N) is not typed into it.
func calAppRequestAdd(day time.Time) {
	calApp.pendingAdd = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.Local)
	PlayActivateSound()
}

// calAppFlushPendingAdd opens the title prompt for a new event requested on
// the last input, or says that no calendar takes new events. It runs at the
// top of the frame (tasks_ui.go opens its prompts the same way).
func calAppFlushPendingAdd(config *Config) {
	if calApp.pendingAdd.IsZero() {
		return
	}
	day := calApp.pendingAdd
	calApp.pendingAdd = time.Time{}
	src := calFirstWritableSource()
	if src == nil {
		ShowToast("No writable calendar — add a CalDAV or Microsoft calendar", ToastKindInfo)
		return
	}
	title := "New event"
	if config != nil {
		title += " · " + formatDateBrief(config, day)
	}
	osPromptOpen(title, "Dentist", "Add", "", 120, func(text string) {
		text = calSafeText(text, 120)
		if text == "" {
			ShowToast("Type a title to add the event", ToastKindInfo)
			return
		}
		calAppCreateEvent(*src, day, text)
	})
}

// calAppNewEvent is the event a new title makes: 9:00 to 10:00 on day.
func calAppNewEvent(day time.Time, title string) calEvent {
	start := time.Date(day.Year(), day.Month(), day.Day(), 9, 0, 0, 0, time.Local)
	return calEvent{Title: title, Start: start, End: start.Add(time.Hour)}
}

// calAppCreateEvent adds a new event to src's calendar and syncs it back.
func calAppCreateEvent(src calSource, day time.Time, title string) {
	ShowToast("Adding event…", ToastKindInfo)
	calSyncEventCreate(src, calAppNewEvent(day, title))
}

// calAppDeleteEvent removes ev from its calendar on the server (the second
// press of Delete). The card closes and the calendar syncs after it. Without
// a calendar that owns ev the card stays open and Delete is disarmed.
func calAppDeleteEvent(ev calEvent) {
	src := calWritableSourceFor(ev)
	if src == nil {
		calApp.detail.deleteArm = false
		ShowToast("No writable calendar — add a CalDAV or Microsoft calendar", ToastKindInfo)
		return
	}
	calApp.detail = calAppDetailState{}
	calendarButtonFocus = calBtnNone
	PlayActivateSound()
	calSyncEventDelete(*src, ev)
}

// calAppNoSourcesAction opens Email & calendar settings when a list is empty
// because no calendar is set up yet. It is the empty state's button, reachable
// with A or Enter as well. It reports whether it ran.
func calAppNoSourcesAction(config *Config) bool {
	if config == nil || calSyncHasSources() {
		return false
	}
	PlayActivateSound()
	mailcalOpenSettings(config)
	return true
}

// calAppOpenDetailAt opens event idx's details card from the selected day.
func calAppOpenDetailAt(idx int, config *Config) {
	evs := calEvDayEvents()
	if len(evs) == 0 {
		if calAppNoSourcesAction(config) {
			return
		}
		ShowToast("No events on this day", ToastKindInfo)
		return
	}
	i := min(max(idx, 0), len(evs)-1)
	calEvSel.idx = i
	calAppFollow(len(evs))
	calAppShowDetail(evs[i])
}

// calAppOpenUpcomingDetailAt opens the details card of event idx in the
// Upcoming list.
func calAppOpenUpcomingDetailAt(idx int, config *Config) {
	evs := calAppUpcomingList(time.Now())
	if len(evs) == 0 {
		if calAppNoSourcesAction(config) {
			return
		}
		ShowToast("No upcoming events", ToastKindInfo)
		return
	}
	i := min(max(idx, 0), len(evs)-1)
	calApp.upIdx = i
	calAppFollowUpcoming(len(evs))
	calAppShowDetail(evs[i])
}

// calAppOpenDetail opens the picked event's details card in the active view.
func calAppOpenDetail(config *Config) {
	if calApp.view == calAppViewUpcoming {
		calAppOpenUpcomingDetailAt(calApp.upIdx, config)
		return
	}
	calAppOpenDetailAt(calEvSel.idx, config)
}

// calendarAppActive reports whether the Calendar app scene is on screen.
func calendarAppActive(config *Config) bool {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return false
	}
	return config.Scenes[currentSceneIndex].Name == calendarSceneName
}

// calendarAppTrigger is the Calendar app's L2 press. The analog trigger
// arrives as an axis, so shoulders.go sends it here instead of the button
// handler. L2 switches the right card between the Day view and Upcoming; an
// open details card keeps the trigger to itself.
func calendarAppTrigger(config *Config) {
	if !calendarAppActive(config) || calApp.detail.open {
		return
	}
	calAppToggleView()
}

// calAppCloseDetail closes the details card and returns to the calendar.
func calAppCloseDetail() {
	calendarButtonFocus = calBtnNone
	calApp.detail = calAppDetailState{}
	PlayBackSound()
}

// calAppDetailActivate presses the focused button of the details card.
func calAppDetailActivate() {
	d := &calApp.detail
	switch d.focus {
	case calDetailBtnAlarm:
		if d.hasAlarmBtn {
			calEvSetAlarm(d.ev)
			return
		}
		calAppCloseDetail()
	case calDetailBtnDay:
		calAppShowEventDay(d.ev)
	case calDetailBtnDelete:
		if !d.deleteOK {
			calAppCloseDetail()
			return
		}
		if !d.deleteArm {
			d.deleteArm = true
			PlayNavSound()
			return
		}
		calAppDeleteEvent(d.ev)
	default:
		calAppCloseDetail()
	}
}

// buttonOrder lists the details card's buttons from left to right.
func (d *calAppDetailState) buttonOrder() []int {
	out := make([]int, 0, 4)
	if d.deleteOK {
		out = append(out, calDetailBtnDelete)
	}
	out = append(out, calDetailBtnDay, calDetailBtnClose)
	if d.hasAlarmBtn {
		out = append(out, calDetailBtnAlarm)
	}
	return out
}

// moveFocus steps the details card's focus to the next button, wrapping.
// Arming Delete is dropped when the focus leaves it.
func (d *calAppDetailState) moveFocus(dir int) {
	order := d.buttonOrder()
	if len(order) < 2 {
		return
	}
	cur := 0
	for i, id := range order {
		if id == d.focus {
			cur = i
			break
		}
	}
	next := order[((cur+dir)%len(order)+len(order))%len(order)]
	if next != d.focus {
		d.focus = next
		d.deleteArm = false
		PlayNavSound()
	}
}

// calFollowRow scrolls a list so picked index idx is in view.
func calFollowRow(idx, scroll *int, rows, n int) {
	if n <= 0 {
		*scroll = 0
		return
	}
	rows = max(rows, 1)
	i := min(max(*idx, 0), n-1)
	if i < *scroll {
		*scroll = i
	}
	if i >= *scroll+rows {
		*scroll = i - rows + 1
	}
	*scroll = max(0, min(*scroll, max(n-rows, 0)))
}

// calAppFollow scrolls the day's event list so the picked row is shown.
func calAppFollow(n int) {
	calFollowRow(&calEvSel.idx, &calApp.scroll, calApp.visibleRows, n)
}

// calAppFollowUpcoming scrolls the Upcoming list so the picked row is shown.
func calAppFollowUpcoming(n int) {
	calFollowRow(&calApp.upIdx, &calApp.upScroll, calApp.upRows, n)
}

// calAppDayKey names the local date of t, so the Upcoming cache rebuilds when
// the day turns.
func calAppDayKey(t time.Time) int {
	y, m, d := t.Date()
	return y*10000 + int(m)*100 + d
}

// calAppUpcomingList is every event from today onward, in time order. The
// sync index is sorted by start and holds the synced window (31 days back to
// a year ahead); today's events stay even after they end, so the list reads
// as an agenda. The list is rebuilt when the index or the day changes.
func calAppUpcomingList(now time.Time) []calEvent {
	rev, key := calSyncRev(), calAppDayKey(now)
	if calApp.upRev == rev && calApp.upDay == key && calApp.up != nil {
		return calApp.up
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	calSync.mu.Lock()
	out := make([]calEvent, 0, 24)
	for _, e := range calSync.index {
		end := e.End
		if !end.After(e.Start) {
			if e.AllDay {
				end = e.Start.AddDate(0, 0, 1)
			} else {
				end = e.Start.Add(time.Minute)
			}
		}
		if !end.After(today) {
			continue
		}
		out = append(out, e)
	}
	calSync.mu.Unlock()
	calApp.up, calApp.upRev, calApp.upDay = out, rev, key
	return out
}

// calAppStep picks the next (or previous) event in the active view, wrapping.
func calAppStep(delta int) {
	if calApp.view == calAppViewUpcoming {
		n := len(calAppUpcomingList(time.Now()))
		if n == 0 {
			return
		}
		calApp.upIdx = ((calApp.upIdx+delta)%n + n) % n
		calAppFollowUpcoming(n)
		PlayNavSound()
		return
	}
	calEvStep(delta)
	calAppFollow(len(calEvDayEvents()))
}

// calAppUseDayView returns to the Day view when the Upcoming view is up: used
// by every action that picks a day.
func calAppUseDayView() {
	if calApp.view != calAppViewDay {
		calApp.view = calAppViewDay
		calendarButtonFocus = calBtnNone
		calApp.visibleRows = 0
		calApp.rowHits = calApp.rowHits[:0]
	}
}

// calAppToggleView switches between the Day view and the Upcoming view.
func calAppToggleView() {
	calendarButtonFocus = calBtnNone
	calApp.rowHits = calApp.rowHits[:0]
	if calApp.view == calAppViewUpcoming {
		calAppUseDayView()
		PlayNavSound()
		return
	}
	calApp.view = calAppViewUpcoming
	calApp.upRows = 0
	calAppFollowUpcoming(len(calAppUpcomingList(time.Now())))
	PlayActivateSound()
}

// calAppWhen is an event's full date line and time line for the details card.
// All-day events show their days alone (and "All day"); a timed event shows
// its start and end clock, and its end date when it ends on another day.
func calAppWhen(config *Config, ev calEvent) (string, string) {
	start, end := ev.Start.Local(), ev.End.Local()
	if ev.AllDay {
		last := start
		if ev.End.After(ev.Start) {
			last = ev.End.Add(-time.Nanosecond).Local()
		}
		date := formatDateLong(config, start)
		if !calSameDay(start, last) {
			date += " – " + formatDateLong(config, last)
		}
		return date, "All day"
	}
	date := formatDateLong(config, start)
	// The last instant inside the event: ending at midnight is still this day.
	last := calLastInstant(ev)
	if ev.End.After(ev.Start) && !calSameDay(start, last) {
		date += " – " + formatDateLong(config, end)
	}
	clock := clockDigits(config, start)
	if !ev.End.After(ev.Start) {
		return date, clock
	}
	if calSameDay(start, last) {
		if ec := clockDigits(config, end); ec != clock {
			clock += " – " + ec
		}
		return date, clock
	}
	return date, clock + " – " + clockDigits(config, end)
}

// calAppEndLabel is the agenda row's second time line: the end clock, or
// "until Thu" for an event that runs past the day. "" when there is nothing
// more to say (an all-day one-day event, an event that started earlier).
func calAppEndLabel(config *Config, ev calEvent, day time.Time) string {
	if ev.AllDay {
		if !ev.End.After(ev.Start) {
			return ""
		}
		last := ev.End.Add(-time.Nanosecond).Local()
		if calSameDay(last, day) || !last.After(day) {
			return ""
		}
		if last.Sub(day) < 7*24*time.Hour {
			return "until " + formatWeekdayShort(last)
		}
		return "until " + formatDateShort(config, last)
	}
	start, end := ev.Start.Local(), ev.End.Local()
	if !end.After(start) || ev.Start.Before(day) {
		return ""
	}
	last := calLastInstant(ev)
	if calSameDay(last, day) {
		ec, sc := clockDigits(config, end), clockDigits(config, start)
		if ec == sc {
			return ""
		}
		return "– " + ec
	}
	if last.Sub(day) < 7*24*time.Hour {
		return "until " + formatWeekdayShort(last)
	}
	return "until " + formatDateShort(config, last)
}

// calLastInstant is the final moment of a timed event, in local time.
func calLastInstant(ev calEvent) time.Time {
	return ev.End.Add(-time.Nanosecond).Local()
}

// calAppNotes cleans a calendar description for drawing: valid UTF-8, one
// line break style, no control characters, bounded length. Line breaks are
// kept so paragraphs still read as paragraphs.
func calAppNotes(s string) string {
	if s == "" {
		return ""
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	var b strings.Builder
	n := 0
	space := false
	for _, r := range s {
		switch {
		case r == '\n':
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteByte('\n')
			n++
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			continue
		case r == '\t' || unicode.IsSpace(r):
			space = b.Len() > 0
		default:
			if space {
				b.WriteByte(' ')
				n++
				space = false
			}
			b.WriteRune(r)
			n++
		}
		if n >= 4000 {
			break
		}
	}
	text := strings.TrimSpace(b.String())
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	return text
}

// calAppDetailBuild wraps the details card's text. The result is cached for
// the open card until the event, the width or the language changes.
func calAppDetailBuild(config *Config, d *calAppDetailState, innerW int32, head, body, small, tiny *ttf.Font) []calDetailBlock {
	ev := d.ev
	sig := fmt.Sprintf("%s|%d|%d|%s|%s|%s|%s|%v|%s|%d", ev.UID, ev.Start.Unix(), ev.End.Unix(),
		ev.Title, ev.Location, ev.Notes, ev.Source, ev.AllDay, uiLanguageCode(), innerW)
	if d.cacheOK && d.cacheSig == sig {
		return d.blocks
	}
	bodyH := int32(body.Height())
	smallH := int32(small.Height())
	headH := int32(head.Height())
	tinyH := int32(tiny.Height())
	const iconW = int32(32)
	blocks := make([]calDetailBlock, 0, 10)
	if lines := wrapTextLinesRaw(head, calEvTitle(ev), innerW, 3); len(lines) > 0 {
		blocks = append(blocks, calDetailBlock{lines: lines, font: head, ink: ColorTextPrimary(), lineH: headH + 2, gap: 12})
	}
	dateText, timeText := calAppWhen(config, ev)
	if lines := wrapTextLinesRaw(body, dateText, innerW-iconW, 2); len(lines) > 0 {
		blocks = append(blocks, calDetailBlock{icon: "calendar", lines: lines, font: body, ink: ColorTextPrimary(), lineH: bodyH + 3, gap: 3})
	}
	if timeText != "" {
		blocks = append(blocks, calDetailBlock{indent: iconW, lines: []string{ellipsize(small, timeText, innerW-iconW)},
			font: small, ink: ColorTextSecondary(), lineH: smallH + 2, gap: 12})
	}
	if loc := calSafeText(ev.Location, 160); loc != "" {
		if lines := wrapTextLinesRaw(body, loc, innerW-iconW, 3); len(lines) > 0 {
			blocks = append(blocks, calDetailBlock{icon: "home", lines: lines, font: body, ink: ColorTextPrimary(), lineH: bodyH + 3, gap: 12})
		}
	}
	src := calSafeText(ev.Source, 60)
	if src == "" {
		src = "Calendar"
	}
	blocks = append(blocks, calDetailBlock{dot: calEvColor(ev), lines: []string{ellipsize(small, src, innerW-iconW)},
		font: small, ink: ColorTextSecondary(), lineH: smallH + 2, gap: 14})
	if notes := calAppNotes(ev.Notes); notes != "" {
		blocks = append(blocks, calDetailBlock{kind: calBlockDivider, gap: 14})
		blocks = append(blocks, calDetailBlock{lines: []string{"NOTES"}, font: tiny, ink: ColorTextTertiary(), lineH: tinyH + 2, gap: 6})
		if lines := wrapTextLinesRaw(body, notes, innerW, 200); len(lines) > 0 {
			blocks = append(blocks, calDetailBlock{lines: lines, font: body, ink: ColorTextSecondary(), lineH: bodyH + 4})
		}
	}
	total := int32(0)
	for i, b := range blocks {
		if b.kind == calBlockDivider {
			total += 1 + b.gap
			continue
		}
		h := int32(len(b.lines)) * b.lineH
		if b.icon != "" && h < 24 {
			h = 24
		}
		total += h
		if i < len(blocks)-1 {
			total += b.gap
		}
	}
	d.blocks, d.contentH = blocks, total
	d.cacheOK, d.cacheSig = true, sig
	return blocks
}

// ── Input ─────────────────────────────────────────────────────────────────

// calendarAppHandleKey is the keyboard on the Calendar app.
func calendarAppHandleKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	if calApp.detail.open {
		return calAppDetailKey(e)
	}
	switch e.Keysym.Sym {
	case sdl.K_LEFT:
		calAppUseDayView()
		calEvMoveDays(-1)
		calApp.scroll = 0
	case sdl.K_RIGHT:
		calAppUseDayView()
		calEvMoveDays(1)
		calApp.scroll = 0
	case sdl.K_UP:
		if calApp.view == calAppViewUpcoming {
			calAppStep(-1)
			break
		}
		if calEvSelectedRow() == 0 {
			return focusChromeBar()
		}
		calAppUseDayView()
		calEvMoveDays(-7)
		calApp.scroll = 0
	case sdl.K_DOWN:
		if calApp.view == calAppViewUpcoming {
			calAppStep(1)
			break
		}
		calAppUseDayView()
		calEvMoveDays(7)
		calApp.scroll = 0
	case sdl.K_PAGEUP:
		shiftCalendarMonth(-1)
		calApp.scroll = 0
	case sdl.K_PAGEDOWN:
		shiftCalendarMonth(1)
		calApp.scroll = 0
	case sdl.K_HOME, sdl.K_t:
		calAppUseDayView()
		resetCalendarView()
		calApp.scroll = 0
		PlayActivateSound()
	case sdl.K_TAB:
		if e.Keysym.Mod&sdl.KMOD_SHIFT != 0 {
			calAppStep(-1)
		} else {
			calAppStep(1)
		}
	case sdl.K_u:
		if e.Repeat == 0 {
			calAppToggleView()
		}
	case sdl.K_n:
		if e.Repeat == 0 {
			calAppRequestAdd(calAppAddDay(time.Now()))
		}
	case sdl.K_RETURN, sdl.K_SPACE:
		calAppOpenDetail(config)
	case sdl.K_x:
		calEvSyncNow()
	case sdl.K_ESCAPE, sdl.K_b:
		return false
	default:
		return false
	}
	return true
}

// calAppDetailKey is the keyboard while the details card is open: it takes
// every key so nothing underneath moves while the card is up.
func calAppDetailKey(e *sdl.KeyboardEvent) bool {
	d := &calApp.detail
	switch e.Keysym.Sym {
	case sdl.K_ESCAPE, sdl.K_b:
		calAppCloseDetail()
	case sdl.K_UP:
		d.scroll -= 56
	case sdl.K_DOWN:
		d.scroll += 56
	case sdl.K_PAGEUP:
		d.scroll -= 180
	case sdl.K_PAGEDOWN:
		d.scroll += 180
	case sdl.K_HOME:
		d.scroll = 0
	case sdl.K_END:
		d.scroll = d.maxScroll
	case sdl.K_LEFT:
		d.moveFocus(-1)
	case sdl.K_RIGHT:
		d.moveFocus(1)
	case sdl.K_RETURN, sdl.K_SPACE:
		calAppDetailActivate()
	case sdl.K_y:
		if e.Repeat == 0 && d.hasAlarmBtn {
			calEvSetAlarm(d.ev)
		}
	}
	d.scroll = min(max(d.scroll, 0), d.maxScroll)
	return true
}

// calendarAppHandlePad is the controller on the Calendar app.
func calendarAppHandlePad(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	if calApp.detail.open {
		return calAppDetailPad(e.Button)
	}
	// In Upcoming the D-pad walks the list, the way it walks any list on the
	// handheld; Left/Right still pick a day and return to the Day view.
	if calApp.view == calAppViewUpcoming && calendarButtonFocus == calBtnNone {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			calAppStep(-1)
			return true
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			calAppStep(1)
			return true
		}
	}
	if calendarButtonFocus == calBtnNone && e.Button == sdl.CONTROLLER_BUTTON_DPAD_UP {
		if calEvSelectedRow() == 0 {
			calendarButtonFocus = calBtnTitle
			PlayNavSound()
			return true
		}
		calAppUseDayView()
		calEvMoveDays(-7)
		calApp.scroll = 0
		return true
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		// Up on the month header steps onto the top bar (back pill, clock).
		calendarButtonFocus = calBtnNone
		return focusChromeBar()
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		if calendarButtonFocus != calBtnNone {
			calendarButtonFocus = calBtnNone
			PlayNavSound()
		} else {
			calAppUseDayView()
			calEvMoveDays(7)
			calApp.scroll = 0
		}
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		if calendarButtonFocus != calBtnNone {
			return calEvMoveButtonFocus(-1)
		}
		calAppUseDayView()
		calEvMoveDays(-1)
		calApp.scroll = 0
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		if calendarButtonFocus != calBtnNone {
			return calEvMoveButtonFocus(1)
		}
		calAppUseDayView()
		calEvMoveDays(1)
		calApp.scroll = 0
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		shiftCalendarMonth(-1)
		calApp.scroll = 0
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		shiftCalendarMonth(1)
		calApp.scroll = 0
	case sdl.CONTROLLER_BUTTON_A:
		if calendarButtonFocus != calBtnNone {
			calEvActivateButton(config)
			calApp.scroll = 0
		} else {
			calAppOpenDetail(config)
		}
	case sdl.CONTROLLER_BUTTON_BACK:
		calAppStep(1)
	case sdl.CONTROLLER_BUTTON_Y:
		calAppUseDayView()
		resetCalendarView()
		calApp.scroll = 0
		PlayActivateSound()
	case sdl.CONTROLLER_BUTTON_X:
		calEvSyncNow()
	case sdl.CONTROLLER_BUTTON_START:
		// Start adds an event, like N on a keyboard (sceneClaimsStart).
		calAppRequestAdd(calAppAddDay(time.Now()))
	case sdl.CONTROLLER_BUTTON_B:
		return false
	default:
		return false
	}
	return true
}

// calAppDetailPad is the controller while the details card is open.
func calAppDetailPad(button uint8) bool {
	d := &calApp.detail
	switch button {
	case sdl.CONTROLLER_BUTTON_B:
		calAppCloseDetail()
	case sdl.CONTROLLER_BUTTON_A:
		calAppDetailActivate()
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		d.moveFocus(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		d.moveFocus(1)
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		d.scroll -= 56
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		d.scroll += 56
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		d.scroll -= 180
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		d.scroll += 180
	case sdl.CONTROLLER_BUTTON_Y:
		if d.hasAlarmBtn {
			calEvSetAlarm(d.ev)
		}
	}
	d.scroll = min(max(d.scroll, 0), d.maxScroll)
	return true
}

// calendarAppClick routes a click or tap on the Calendar app.
func calendarAppClick(mx, my int32, config *Config) bool {
	if config == nil {
		return false
	}
	if calApp.detail.open {
		return calAppDetailClick(mx, my)
	}
	calendarButtonFocus = calBtnNone
	if calApp.prevRect.W > 0 && pointInRect(mx, my, calApp.prevRect) {
		shiftCalendarMonth(-1)
		calApp.scroll = 0
		return true
	}
	if calApp.nextRect.W > 0 && pointInRect(mx, my, calApp.nextRect) {
		shiftCalendarMonth(1)
		calApp.scroll = 0
		return true
	}
	if calApp.titleRect.W > 0 && pointInRect(mx, my, calApp.titleRect) {
		calAppUseDayView()
		resetCalendarView()
		calApp.scroll = 0
		PlayActivateSound()
		return true
	}
	if calApp.todayRect.W > 0 && pointInRect(mx, my, calApp.todayRect) {
		calAppUseDayView()
		resetCalendarView()
		calApp.scroll = 0
		PlayActivateSound()
		return true
	}
	if calApp.viewRect.W > 0 && pointInRect(mx, my, calApp.viewRect) {
		calAppToggleView()
		return true
	}
	if calApp.addRect.W > 0 && pointInRect(mx, my, calApp.addRect) {
		calAppRequestAdd(calAppAddDay(time.Now()))
		return true
	}
	if calApp.syncRect.W > 0 && pointInRect(mx, my, calApp.syncRect) {
		calEvSyncNow()
		return true
	}
	if calApp.addCalRect.W > 0 && pointInRect(mx, my, calApp.addCalRect) {
		PlayActivateSound()
		mailcalOpenSettings(config)
		return true
	}
	for _, hit := range calApp.rowHits {
		if pointInRect(mx, my, hit.rect) {
			if calApp.view == calAppViewUpcoming {
				calAppOpenUpcomingDetailAt(hit.idx, config)
			} else {
				calAppOpenDetailAt(hit.idx, config)
			}
			return true
		}
	}
	if calApp.gridRect.W > 0 && calApp.cellW > 0 && calApp.cellH > 0 && pointInRect(mx, my, calApp.gridRect) {
		y, m := currentCalendarMonth()
		col := int((mx - calApp.gridRect.X) / calApp.cellW)
		row := int((my - calApp.gridRect.Y) / calApp.cellH)
		first := time.Date(y, m, 1, 0, 0, 0, 0, time.Local).Weekday()
		day := row*7 + col - int(first) + 1
		if day >= 1 && day <= icsDaysIn(y, m) {
			wasUpcoming := calApp.view == calAppViewUpcoming
			calAppUseDayView()
			if day != calEvSelectedDay() {
				calEvSelect(y, m, day)
				calApp.scroll = 0
				PlayNavSound()
			} else if wasUpcoming {
				calApp.scroll = 0
			}
			return true
		}
	}
	return false
}

// calAppDetailClick routes a click while the details card is open.
func calAppDetailClick(mx, my int32) bool {
	d := &calApp.detail
	clickBtn := func(btn int, rect sdl.Rect) bool {
		if rect.W <= 0 || !pointInRect(mx, my, rect) {
			return false
		}
		if d.focus != btn {
			d.focus = btn
			d.deleteArm = false
		}
		calAppDetailActivate()
		return true
	}
	if clickBtn(calDetailBtnDelete, d.delRect) || clickBtn(calDetailBtnDay, d.dayRect) ||
		clickBtn(calDetailBtnClose, d.closeRect) || (d.hasAlarmBtn && clickBtn(calDetailBtnAlarm, d.alarmRect)) {
		return true
	}
	if d.card.W > 0 && !pointInRect(mx, my, d.card) {
		calAppCloseDetail()
	}
	return true
}

// calendarAppWheel scrolls the active list (the selected day's events or the
// Upcoming list), or the event's description while the details card is open.
func calendarAppWheel(y int32) bool {
	if y == 0 {
		return false
	}
	if calApp.detail.open {
		d := &calApp.detail
		d.scroll += y * 48
		d.scroll = min(max(d.scroll, 0), d.maxScroll)
		return true
	}
	if calApp.view == calAppViewUpcoming {
		calWheelRow(&calApp.upIdx, &calApp.upScroll, calApp.upRows, len(calAppUpcomingList(time.Now())), y)
		return true
	}
	calWheelRow(&calEvSel.idx, &calApp.scroll, calApp.visibleRows, len(calEvDayEvents()), y)
	return true
}

// calWheelRow scrolls a list by y rows and keeps the picked row on screen:
// when the wheel moves its row out of view, the pick steps to the row at the
// edge.
func calWheelRow(idx, scroll *int, rows, n int, y int32) {
	rows = max(rows, 1)
	*scroll += int(y)
	*scroll = min(max(*scroll, 0), max(n-rows, 0))
	if n <= 0 {
		return
	}
	i := min(max(*idx, 0), n-1)
	if i < *scroll {
		i = *scroll
	}
	if i >= *scroll+rows {
		i = *scroll + rows - 1
	}
	*idx = i
}

// calendarAppFooterHints is the footer of the Calendar app.
func calendarAppFooterHints() []FooterHint {
	if calApp.detail.open {
		d := &calApp.detail
		hints := make([]FooterHint, 0, 4)
		if d.maxScroll > 0 {
			hints = append(hints, FooterHint{Button: "Up/Down", Label: "Scroll"})
		}
		if len(d.buttonOrder()) > 1 {
			hints = append(hints, FooterHint{Button: "Left/Right", Label: "Choose"})
		}
		label := "Close"
		switch d.focus {
		case calDetailBtnAlarm:
			label = "Set alarm"
		case calDetailBtnDay:
			label = "Show day"
		case calDetailBtnDelete:
			label = "Delete"
			if d.deleteArm {
				label = "Delete?"
				if d.ev.Repeating {
					label = "Delete series?"
				}
			}
		}
		hints = append(hints, FooterHint{Button: "A", Label: label})
		return append(hints, FooterHint{Button: "B", Label: "Close"})
	}
	if calApp.view == calAppViewUpcoming {
		n := len(calAppUpcomingList(time.Now()))
		hints := make([]FooterHint, 0, 7)
		if n > 0 {
			hints = append(hints, FooterHint{Button: "D-Pad", Label: "Pick"})
		}
		hints = append(hints, FooterHint{Button: "L2", Label: "Day"}, FooterHint{Button: "Start", Label: "New event"})
		if n > 0 {
			hints = append(hints, FooterHint{Button: "A", Label: "Details"})
		} else if !calSyncHasSources() {
			hints = append(hints, FooterHint{Button: "A", Label: "Add calendar"})
		}
		return append(hints,
			FooterHint{Button: "Y", Label: "Today"},
			FooterHint{Button: "X", Label: "Sync"},
			FooterHint{Button: "B", Label: "Back"})
	}
	n := len(calEvDayEvents())
	hints := []FooterHint{
		{Button: "D-Pad", Label: "Day"}, {Button: "L1/R1", Label: "Month"},
		{Button: "L2", Label: "Upcoming"}, {Button: "Start", Label: "New event"},
	}
	if n > 1 {
		hints = append(hints, FooterHint{Button: "Select", Label: "Next event"})
	}
	if n > 0 {
		hints = append(hints, FooterHint{Button: "A", Label: "Details"})
	} else if !calSyncHasSources() {
		hints = append(hints, FooterHint{Button: "A", Label: "Add calendar"})
	}
	return append(hints,
		FooterHint{Button: "Y", Label: "Today"},
		FooterHint{Button: "X", Label: "Sync"},
		FooterHint{Button: "B", Label: "Back"})
}

// ── Drawing ───────────────────────────────────────────────────────────────

// calendarAppRender draws the Calendar app: the month card, the day's events,
// and the details card over them when one is open.
func calendarAppRender(renderer *sdl.Renderer, config *Config) {
	calAppFlushPendingAdd(config)
	drawAppBackdrop(renderer, config, screenWidth, screenHeight)
	head := FontForRole(config, TypeHeading)
	body := FontForRole(config, TypeBody)
	small := FontForRole(config, TypeLabel)
	tiny := FontForRole(config, TypeCaption)
	if body == nil || small == nil {
		renderStatusBar(renderer, config)
		renderFooter(renderer, config)
		return
	}
	if head == nil {
		head = body
	}
	if tiny == nil {
		tiny = small
	}
	calApp.prevRect, calApp.nextRect, calApp.titleRect, calApp.viewRect = sdl.Rect{}, sdl.Rect{}, sdl.Rect{}, sdl.Rect{}
	calApp.todayRect, calApp.syncRect, calApp.addRect, calApp.addCalRect = sdl.Rect{}, sdl.Rect{}, sdl.Rect{}, sdl.Rect{}
	calApp.gridRect = sdl.Rect{}
	calApp.rowHits = calApp.rowHits[:0]

	y, m := currentCalendarMonth()
	sel := calEvSelectedDay()
	dayChanged := calApp.built && (calApp.y != y || calApp.m != m || calApp.day != sel)
	if dayChanged {
		calApp.scroll = 0
	}
	calApp.built = true
	calApp.y, calApp.m, calApp.day = y, m, sel

	margin := scaleX(homeSideMargin, screenWidth)
	if margin < 16 {
		margin = 16
	}
	top := headerBarHeight() + 10
	bottom := screenHeight - footerBarHeight() - 10
	bodyH := bottom - top
	gap := int32(14)
	leftW := min(max(screenWidth*35/100, 320), 452)
	pad := int32(12)
	cellW := (leftW - 2*pad) / 7
	cellH := cellW + 8
	navS := int32(34)
	weekdayH := int32(small.Height()) + 10
	headerH := navS + 6
	cardH := pad + headerH + weekdayH + calPopRows*cellH + pad
	if cardH > bodyH {
		cellH = (bodyH - pad*2 - headerH - weekdayH) / calPopRows
		if cellH < 30 {
			cellH = 30
		}
		cardH = pad + headerH + weekdayH + calPopRows*cellH + pad
	}
	calApp.cellW, calApp.cellH = cellW, cellH
	left := sdl.Rect{X: margin, Y: top, W: leftW, H: min(cardH, bodyH)}

	// ── Month card ──
	fillRoundedRect(renderer, left.X, left.Y, left.W, left.H, glassRowRadius+4, glassA(8))
	strokeRoundedRect(renderer, left.X, left.Y, left.W, left.H, glassRowRadius+4, 1, glassA(30))

	navY := left.Y + pad
	calApp.prevRect = sdl.Rect{X: left.X + pad, Y: navY, W: navS, H: navS}
	calApp.nextRect = sdl.Rect{X: left.X + left.W - pad - navS, Y: navY, W: navS, H: navS}
	calApp.titleRect = sdl.Rect{
		X: calApp.prevRect.X + navS + 4, Y: navY,
		W: calApp.nextRect.X - 4 - (calApp.prevRect.X + navS + 4), H: navS,
	}
	onToday := calendarShowsCurrentMonth()
	for i, nav := range []sdl.Rect{calApp.prevRect, calApp.nextRect} {
		fillRoundedRect(renderer, nav.X, nav.Y, nav.W, nav.H, 9, ColorIconSurface)
		focused := (i == 0 && calendarButtonFocus == calBtnPrev) || (i == 1 && calendarButtonFocus == calBtnNext)
		if focused {
			strokeRoundedRect(renderer, nav.X, nav.Y, nav.W, nav.H, 9, 2, ColorAccent)
		} else {
			strokeRoundedRect(renderer, nav.X, nav.Y, nav.W, nav.H, 9, 1, ColorBorder)
		}
	}
	iconCol := ColorTextSecondary()
	drawChevronLeft(renderer, calApp.prevRect.X+navS/2, calApp.prevRect.Y+navS/2, 9, iconCol)
	drawChevronRight(renderer, calApp.nextRect.X+navS/2, calApp.nextRect.Y+navS/2, 9, iconCol)
	titleCol := ColorTextPrimary()
	if !onToday {
		titleCol = ColorAccent
	}
	title := ellipsize(head, calendarMonthTitle(), calApp.titleRect.W-8)
	tw, th := measureText(head, title)
	if calendarButtonFocus == calBtnTitle {
		strokeRoundedRect(renderer, calApp.titleRect.X, calApp.titleRect.Y, calApp.titleRect.W, calApp.titleRect.H, 9, 2, ColorAccent)
	}
	renderText(renderer, config, head, title, titleCol,
		calApp.titleRect.X+(calApp.titleRect.W-tw)/2, calApp.titleRect.Y+(calApp.titleRect.H-th)/2)

	gridY := navY + headerH
	weekdayCol := ColorTextTertiary()
	if onToday {
		weekdayCol = WithAlpha(ColorAccent, 210)
	}
	for i := 0; i < 7; i++ {
		d := formatWeekdayInitial(time.Weekday(i))
		dw, dh := measureText(small, d)
		renderText(renderer, config, small, d, weekdayCol,
			left.X+pad+int32(i)*cellW+(cellW-dw)/2, gridY+(weekdayH-dh)/2)
	}
	gridY += weekdayH
	calApp.gridRect = sdl.Rect{X: left.X + pad, Y: gridY, W: 7 * cellW, H: calPopRows * cellH}

	firstDay := time.Date(y, m, 1, 0, 0, 0, 0, time.Local).Weekday()
	daysInMonth := icsDaysIn(y, m)
	now := time.Now()
	today := 0
	if onToday {
		today = now.Day()
	}
	days := calEvMonthDays()
	tasksCalDays(y, m)
	for row := 0; row < calPopRows; row++ {
		for col := 0; col < 7; col++ {
			dayNum := row*7 + col - int(firstDay) + 1
			if dayNum < 1 || dayNum > daysInMonth {
				continue
			}
			cellX := left.X + pad + int32(col)*cellW
			cellY := gridY + int32(row)*cellH
			if dayNum == today {
				ccx, ccy := cellX+cellW/2, cellY+cellH/2
				r := min(cellW, cellH)/2 - 6
				fillCircle(renderer, ccx, ccy, r, WithAlpha(ColorAccent, 55))
				fillCircle(renderer, ccx, ccy, r-2, WithAlpha(ColorAccent, 110))
			}
			if dayNum == sel {
				strokeRoundedRect(renderer, cellX+3, cellY+2, cellW-6, cellH-4, 10, 2, WithAlpha(ColorAccent, 230))
			}
			numStr := fmt.Sprintf("%d", dayNum)
			nw, nh := measureText(body, numStr)
			dayCol := ColorTextSecondary()
			switch {
			case dayNum == today:
				dayCol = ColorTextPrimary()
			case col == 0 || col == 6:
				dayCol = WithAlpha(TextInk(ColorDanger), 200)
			}
			renderText(renderer, config, body, numStr, dayCol,
				cellX+(cellW-nw)/2, cellY+(cellH-nh)/2-2)
			calEvDrawDots(renderer, days[dayNum], cellX+cellW/2, cellY+cellH-9)
			if dayNum >= 1 && dayNum <= 31 && tasksCalMonth.open[dayNum] {
				const s = int32(8)
				strokeRoundedRect(renderer, cellX+cellW-s-6, cellY+5, s, s, 2, 1, ColorTextSecondary())
			}
		}
	}

	// ── Day card ──
	right := sdl.Rect{X: left.X + left.W + gap, Y: top, W: screenWidth - margin - (left.X + left.W + gap), H: bodyH}
	fillRoundedRect(renderer, right.X, right.Y, right.W, right.H, glassRowRadius+4, glassA(8))
	strokeRoundedRect(renderer, right.X, right.Y, right.W, right.H, glassRowRadius+4, 1, glassA(30))
	rp := int32(18)
	inner := sdl.Rect{X: right.X + rp, Y: right.Y + rp, W: right.W - 2*rp, H: right.H - 2*rp}
	headRowH := max(int32(34), int32(head.Height()))
	pillH := int32(32)
	pillY := inner.Y + (headRowH-pillH)/2
	isUpcoming := calApp.view == calAppViewUpcoming
	var upList []calEvent
	if isUpcoming {
		upList = calAppUpcomingList(now)
	}
	syncLabel := "Sync"
	syncInk := ColorTextAccent()
	if calSyncBusy() {
		syncLabel = "Syncing…"
	} else if calSyncHasSources() && calSyncFailed() {
		syncLabel = "Sync failed"
		syncInk = TextInk(ColorDanger)
	}
	sw, _ := measureText(small, syncLabel)
	syncW := sw + 28
	calApp.syncRect = sdl.Rect{X: inner.X + inner.W - syncW, Y: pillY, W: syncW, H: pillH}
	todayLabel := "Today"
	tww, _ := measureText(small, todayLabel)
	todayW := tww + 28
	calApp.todayRect = sdl.Rect{X: calApp.syncRect.X - 8 - todayW, Y: pillY, W: todayW, H: pillH}
	viewLabel := "Upcoming"
	if isUpcoming {
		viewLabel = "Day"
	}
	vw, _ := measureText(small, viewLabel)
	viewW := vw + 28
	calApp.viewRect = sdl.Rect{X: calApp.todayRect.X - 8 - viewW, Y: pillY, W: viewW, H: pillH}
	calApp.addRect = sdl.Rect{X: calApp.viewRect.X - 8 - pillH, Y: pillY, W: pillH, H: pillH}
	calAppDrawPill(renderer, config, small, calApp.todayRect, todayLabel, ColorTextAccent())
	calAppDrawPill(renderer, config, small, calApp.syncRect, syncLabel, syncInk)
	calAppDrawPill(renderer, config, small, calApp.viewRect, viewLabel, ColorTextAccent())
	calAppDrawAddPill(renderer, config, calApp.addRect)

	dayDate := time.Date(y, m, sel, 0, 0, 0, 0, time.Local)
	evs := days[sel]
	avail := max(calApp.addRect.X-10-inner.X, 80)
	var cardTitle, sub string
	if isUpcoming {
		cardTitle = ellipsize(head, "Upcoming", avail)
		switch {
		case len(upList) > 0:
			sub = pluralizeCount(len(upList), "event", "events") + " from today"
		case !calSyncHasSources():
			sub = "No calendars yet"
		default:
			sub = "No upcoming events"
		}
	} else {
		cardTitle = ellipsize(head, formatDayLong(config, dayDate), avail)
		sub = pluralizeCount(len(evs), "event", "events")
		if len(evs) == 0 {
			sub = "No events"
		}
		if n := len(tasksCalDays(y, m)[sel]); n > 0 {
			sub += " · " + pluralizeCount(n, "task", "tasks")
		}
	}
	_, dth := measureText(head, cardTitle)
	renderText(renderer, config, head, cardTitle, ColorTextPrimary(), inner.X, inner.Y+(headRowH-dth)/2)
	renderText(renderer, config, small, sub, ColorTextTertiary(), inner.X, inner.Y+headRowH+2)
	divY := inner.Y + headRowH + 2 + int32(small.Height()) + 8
	dc := glassA(24)
	renderer.SetDrawColor(dc.R, dc.G, dc.B, dc.A)
	renderer.DrawLine(inner.X, divY, inner.X+inner.W, divY)
	list := sdl.Rect{X: inner.X, Y: divY + 10, W: inner.W, H: inner.Y + inner.H - (divY + 10)}
	if list.H < 20 {
		list.H = 20
	}

	if isUpcoming {
		calAppDrawUpcomingList(renderer, config, body, small, tiny, list, right, upList, now)
	} else if len(evs) == 0 {
		calApp.visibleRows = 1
		if calAppDrawTasks(renderer, config, small, tiny, dayDate, list.X, list.Y, list.W, list.H) == 0 {
			calAppDrawEmptyDay(renderer, config, body, small, list)
		}
	} else {
		step := calAppRowH + calAppRowGap
		rows := max(1, int((list.H+calAppRowGap)/step))
		prevRows := calApp.visibleRows
		calApp.visibleRows = rows
		// Keep the picked event in view when the day or the window changed;
		// a wheel scroll moves the list on its own and is left alone.
		if dayChanged || rows != prevRows {
			calAppFollow(len(evs))
		}
		calApp.scroll = max(0, min(calApp.scroll, max(len(evs)-rows, 0)))
		picked := min(max(calEvSel.idx, 0), len(evs)-1)
		calEvSel.idx = picked
		sample := "00:00"
		if clockHour12(config) {
			sample = "12:00 PM"
		}
		timeW, _ := measureText(small, sample)
		if aw, _ := measureText(small, "All day"); aw > timeW {
			timeW = aw
		}
		timeW += 12
		smallHf := int32(small.Height())
		renderWithClip(renderer, list.X-4, list.Y, list.W+8, list.H, func(r *sdl.Renderer) {
			for i := calApp.scroll; i < len(evs) && i < calApp.scroll+calApp.visibleRows; i++ {
				ry := list.Y + int32(i-calApp.scroll)*step
				if ry >= list.Y+list.H {
					break
				}
				row := sdl.Rect{X: list.X, Y: ry, W: list.W, H: calAppRowH}
				ev := evs[i]
				UIListRow(r, row, glassRowRadius, i == picked, i != picked && sysToolPointIn(row))
				if vis := tasksClipRect(row, list); vis.H > 0 {
					calApp.rowHits = append(calApp.rowHits, calAppRowHit{rect: vis, idx: i})
				}
				fillRoundedRect(r, row.X+14, row.Y+14, 4, row.H-28, 2, calEvColor(ev))
				tx := row.X + 14 + 4 + 10
				when := ellipsizeRaw(small, calEvTimeLabel(config, ev, dayDate), timeW-4)
				renderTextRaw(r, config, small, when, ColorTextSecondary(), tx, row.Y+16)
				if endT := calAppEndLabel(config, ev, dayDate); endT != "" {
					renderTextRaw(r, config, tiny, ellipsizeRaw(tiny, endT, timeW-4), ColorTextTertiary(), tx, row.Y+16+smallHf+4)
				}
				textX := tx + timeW
				textW := max(row.X+row.W-14-textX, 40)
				title := ellipsizeRaw(body, calEvTitle(ev), textW)
				_, th2 := measureTextRaw(body, title)
				var parts []string
				if loc := calSafeText(ev.Location, 40); loc != "" {
					parts = append(parts, loc)
				}
				if src := calSafeText(ev.Source, 40); src != "" {
					parts = append(parts, src)
				}
				subT := ""
				if len(parts) > 0 {
					subT = ellipsizeRaw(small, strings.Join(parts, " · "), textW)
				}
				_, sh2 := measureTextRaw(small, subT)
				total := th2
				if subT != "" {
					total += 4 + sh2
				}
				ty := row.Y + (row.H-total)/2
				renderTextRaw(r, config, body, title, ColorTextPrimary(), textX, ty)
				if subT != "" {
					renderTextRaw(r, config, small, subT, ColorTextSecondary(), textX, ty+th2+4)
				}
			}
		})
		if len(evs) > calApp.visibleRows {
			drawScrollbar(renderer, right.X+right.W-10, list.Y, 5, list.H,
				float64(calApp.visibleRows)/float64(len(evs)),
				float64(calApp.scroll)/float64(max(len(evs)-calApp.visibleRows, 1)))
		}
		// The day's tasks sit under its events when all of them fit.
		if calApp.scroll == 0 && len(evs) < calApp.visibleRows {
			ty := list.Y + int32(len(evs))*step + 4
			calAppDrawTasks(renderer, config, small, tiny, dayDate, list.X, ty, list.W, list.Y+list.H-ty)
		}
	}

	renderStatusBar(renderer, config)
	renderFooter(renderer, config)
	if calApp.detail.open {
		calAppDrawDetail(renderer, config, head, body, small, tiny)
	}
}

// calAppDrawPill draws one of the small pills in the right card's header.
func calAppDrawPill(renderer *sdl.Renderer, config *Config, font *ttf.Font, rect sdl.Rect, label string, ink sdl.Color) {
	calAppPillBox(renderer, rect)
	tw, th := measureText(font, label)
	renderText(renderer, config, font, label, ink, rect.X+(rect.W-tw)/2, rect.Y+(rect.H-th)/2)
}

// calAppDrawAddPill draws the square "+" pill at the left of the card header:
// it asks for a new event's title.
func calAppDrawAddPill(renderer *sdl.Renderer, config *Config, rect sdl.Rect) {
	calAppPillBox(renderer, rect)
	const isz = int32(16)
	iconDraw(renderer, "add", sdl.Rect{X: rect.X + (rect.W-isz)/2, Y: rect.Y + (rect.H-isz)/2, W: isz, H: isz}, ColorTextAccent())
}

// calAppPillBox is a header pill's glass.
func calAppPillBox(renderer *sdl.Renderer, rect sdl.Rect) {
	fill := glassA(14)
	if sysToolPointIn(rect) {
		fill = glassA(26)
	}
	fillRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, rect.H/2, fill)
	strokeRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, rect.H/2, 1, glassA(36))
}

// calAppDrawEmpty draws a card's empty state: a quiet calendar glyph, why the
// list is empty, and (with no calendar set up) a way to the settings.
func calAppDrawEmpty(renderer *sdl.Renderer, config *Config, body, small *ttf.Font, list sdl.Rect, title, sub string) {
	cx := list.X + list.W/2
	cy := list.Y + list.H/2 - 20
	const isz = int32(44)
	iconDraw(renderer, "calendar", sdl.Rect{X: cx - isz/2, Y: cy - 70, W: isz, H: isz}, ColorTextTertiary())
	tw, th := measureText(body, title)
	renderText(renderer, config, body, title, ColorTextSecondary(), cx-tw/2, cy-12)
	y := cy - 12 + th + 8
	for _, ln := range wrapTextLinesRaw(small, sub, min(list.W-40, 460), 2) {
		lw, lh := measureTextRaw(small, ln)
		renderTextRaw(renderer, config, small, ln, ColorTextTertiary(), cx-lw/2, y)
		y += lh + 2
	}
	if !calSyncHasSources() {
		label := "Open Email & calendar"
		w := tbxButtonWidth(small, label, 0)
		btn := sdl.Rect{X: cx - w/2, Y: y + 10, W: w, H: 40}
		calApp.addCalRect = btn
		fill := glassA(14)
		if sysToolPointIn(btn) {
			fill = glassA(26)
		}
		fillRoundedRect(renderer, btn.X, btn.Y, btn.W, btn.H, btn.H/2, fill)
		strokeRoundedRect(renderer, btn.X, btn.Y, btn.W, btn.H, btn.H/2, 1, glassA(36))
		lw, lh := measureText(small, label)
		renderText(renderer, config, small, label, ColorTextAccent(), btn.X+(btn.W-lw)/2, btn.Y+(btn.H-lh)/2)
	}
}

// calAppDrawEmptyDay draws the Day view's empty state.
func calAppDrawEmptyDay(renderer *sdl.Renderer, config *Config, body, small *ttf.Font, list sdl.Rect) {
	title, sub := "No events on this day", "Pick another day, or press X to sync."
	if !calSyncHasSources() {
		title, sub = "No calendars yet", "Add a calendar from your phone in Settings → Email & calendar."
	}
	calAppDrawEmpty(renderer, config, body, small, list, title, sub)
}

// calAppUpcomingWhen names an upcoming event's day for its row: "Today",
// "Tomorrow", or the short weekday and date ("Mon 9 Nov").
func calAppUpcomingWhen(config *Config, day, now time.Time) string {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	if calSameDay(day, today) {
		return "Today"
	}
	if calSameDay(day, today.AddDate(0, 0, 1)) {
		return "Tomorrow"
	}
	return formatDateBrief(config, day)
}

// calAppEventDay is the local midnight of ev's start day.
func calAppEventDay(ev calEvent) time.Time {
	s := ev.Start.Local()
	return time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, time.Local)
}

// calAppDrawUpcomingList draws the Upcoming view: every event from today on,
// each row with its time, title and its date, place and calendar, scrollable
// and pickable like the day list.
func calAppDrawUpcomingList(renderer *sdl.Renderer, config *Config, body, small, tiny *ttf.Font, list, right sdl.Rect, evs []calEvent, now time.Time) {
	if len(evs) == 0 {
		calApp.upRows = 1
		title, sub := "No upcoming events", "Pick a day on the left, or press X to sync."
		if !calSyncHasSources() {
			title, sub = "No calendars yet", "Add a calendar from your phone in Settings → Email & calendar."
		}
		calAppDrawEmpty(renderer, config, body, small, list, title, sub)
		return
	}
	step := calAppRowH + calAppRowGap
	rows := max(1, int((list.H+calAppRowGap)/step))
	prevRows := calApp.upRows
	calApp.upRows = rows
	// Keep the picked event in view when the window changed or the view just
	// opened; a wheel scroll moves the list on its own and is left alone.
	if rows != prevRows {
		calAppFollowUpcoming(len(evs))
	}
	calApp.upScroll = max(0, min(calApp.upScroll, max(len(evs)-rows, 0)))
	picked := min(max(calApp.upIdx, 0), len(evs)-1)
	calApp.upIdx = picked
	sample := "00:00"
	if clockHour12(config) {
		sample = "12:00 PM"
	}
	timeW, _ := measureText(small, sample)
	if aw, _ := measureText(small, "All day"); aw > timeW {
		timeW = aw
	}
	timeW += 12
	smallHf := int32(small.Height())
	renderWithClip(renderer, list.X-4, list.Y, list.W+8, list.H, func(r *sdl.Renderer) {
		for i := calApp.upScroll; i < len(evs) && i < calApp.upScroll+rows; i++ {
			ry := list.Y + int32(i-calApp.upScroll)*step
			if ry >= list.Y+list.H {
				break
			}
			row := sdl.Rect{X: list.X, Y: ry, W: list.W, H: calAppRowH}
			ev := evs[i]
			UIListRow(r, row, glassRowRadius, i == picked, i != picked && sysToolPointIn(row))
			if vis := tasksClipRect(row, list); vis.H > 0 {
				calApp.rowHits = append(calApp.rowHits, calAppRowHit{rect: vis, idx: i})
			}
			fillRoundedRect(r, row.X+14, row.Y+14, 4, row.H-28, 2, calEvColor(ev))
			evDay := calAppEventDay(ev)
			tx := row.X + 14 + 4 + 10
			when := ellipsizeRaw(small, calEvTimeLabel(config, ev, evDay), timeW-4)
			renderTextRaw(r, config, small, when, ColorTextSecondary(), tx, row.Y+16)
			if endT := calAppEndLabel(config, ev, evDay); endT != "" {
				renderTextRaw(r, config, tiny, ellipsizeRaw(tiny, endT, timeW-4), ColorTextTertiary(), tx, row.Y+16+smallHf+4)
			}
			textX := tx + timeW
			textW := max(row.X+row.W-14-textX, 40)
			title := ellipsizeRaw(body, calEvTitle(ev), textW)
			_, th2 := measureTextRaw(body, title)
			parts := []string{calAppUpcomingWhen(config, evDay, now)}
			if loc := calSafeText(ev.Location, 40); loc != "" {
				parts = append(parts, loc)
			}
			if src := calSafeText(ev.Source, 40); src != "" {
				parts = append(parts, src)
			}
			subT := ellipsizeRaw(small, strings.Join(parts, " · "), textW)
			_, sh2 := measureTextRaw(small, subT)
			ty := row.Y + (row.H-(th2+4+sh2))/2
			renderTextRaw(r, config, body, title, ColorTextPrimary(), textX, ty)
			renderTextRaw(r, config, small, subT, ColorTextSecondary(), textX, ty+th2+4)
		}
	})
	if len(evs) > rows {
		drawScrollbar(renderer, right.X+right.W-10, list.Y, 5, list.H,
			float64(rows)/float64(len(evs)),
			float64(calApp.upScroll)/float64(max(len(evs)-rows, 1)))
	}
}

// calAppTaskH is the height of one task row under the day's events.
const calAppTaskH = int32(40)

// calAppDrawTasks draws day's tasks under its events, in the room maxH and
// under a small "TASKS" heading, and returns the height it used (0 when the
// day has no tasks or no room). A last row names any tasks that did not fit.
func calAppDrawTasks(renderer *sdl.Renderer, config *Config, small, tiny *ttf.Font, day time.Time, x, y, w, maxH int32) int32 {
	if small == nil || tiny == nil || w < 120 {
		return 0
	}
	dy, dm, dd := day.Date()
	list := tasksCalDays(dy, dm)[dd]
	if len(list) == 0 {
		return 0
	}
	headH := int32(tiny.Height()) + 10
	rows := int((maxH - headH) / calAppTaskH)
	if rows <= 0 {
		return 0
	}
	show, more := min(len(list), rows), 0
	if len(list) > rows {
		show = rows - 1
		more = len(list) - show
	}
	renderTextRaw(renderer, config, tiny, "TASKS", ColorTextTertiary(), x, y)
	top := y + headH
	rowH := calAppTaskH - 4
	const box = int32(16)
	for i := 0; i < show; i++ {
		t := list[i]
		ry := top + int32(i)*calAppTaskH
		bx, by := x+1, ry+(rowH-box)/2
		ink := ColorTextPrimary()
		if t.done {
			ink = ColorTextTertiary()
			fillRoundedRect(renderer, bx, by, box, box, 4, WithAlpha(ColorAccent, 160))
			iconDraw(renderer, "check", sdl.Rect{X: bx + 3, Y: by + 3, W: box - 6, H: box - 6}, ColorIconDark)
		} else {
			strokeRoundedRect(renderer, bx, by, box, box, 4, 1, ColorTextSecondary())
		}
		right := x + w
		if t.timed {
			when := clockDigitsHM(config, t.min/60, t.min%60)
			ww, wh := measureTextRaw(tiny, when)
			renderTextRaw(renderer, config, tiny, when, ColorTextSecondary(), right-ww, ry+(rowH-wh)/2)
			right -= ww + 10
		}
		text := calSafeText(t.text, 120)
		if text == "" {
			text = "Task"
		}
		tx := bx + box + 10
		tw := max(right-tx, 24)
		_, th := measureTextRaw(small, text)
		renderTextRaw(renderer, config, small, ellipsizeRaw(small, text, tw), ink, tx, ry+(rowH-th)/2)
	}
	used := show
	if more > 0 {
		msg := fmt.Sprintf("+%d more in Tasks", more)
		_, mh := measureTextRaw(tiny, msg)
		renderTextRaw(renderer, config, tiny, ellipsizeRaw(tiny, msg, w), ColorTextTertiary(), x,
			top+int32(show)*calAppTaskH+(rowH-mh)/2)
		used++
	}
	return headH + int32(used)*calAppTaskH
}

func calAppDrawDetail(renderer *sdl.Renderer, config *Config, head, body, small, tiny *ttf.Font) {
	d := &calApp.detail
	if !d.open {
		return
	}
	margin := scaleX(homeSideMargin, screenWidth)
	if margin < 16 {
		margin = 16
	}
	cardW := min(screenWidth-2*margin, 760)
	const pad = int32(26)
	innerW := cardW - 2*pad
	blocks := calAppDetailBuild(config, d, innerW, head, body, small, tiny)
	top := headerBarHeight() + 8
	room := screenHeight - top - footerBarHeight() - 8
	if room < 200 {
		room = 200
	}
	const btnH = int32(46)
	const btnGap = int32(16)
	const btnSpace = int32(12)
	d.hasAlarmBtn = calAppDetailAlarmOK(d.ev)
	d.deleteOK = strings.TrimSpace(d.ev.URL) != ""
	if (d.focus == calDetailBtnAlarm && !d.hasAlarmBtn) || (d.focus == calDetailBtnDelete && !d.deleteOK) {
		d.focus = calDetailBtnClose
		d.deleteArm = false
	}
	wAlarm := tbxButtonWidth(body, "Set alarm", 140)
	wClose := tbxButtonWidth(body, "Close", 120)
	wDay := tbxButtonWidth(body, "Show day", 130)
	delLabel := "Delete"
	if d.deleteArm {
		delLabel = "Delete?"
		if d.ev.Repeating {
			delLabel = "Delete series?"
		}
	}
	wDel := tbxButtonWidth(body, delLabel, 120)
	rightW := wDay + btnSpace + wClose
	if d.hasAlarmBtn {
		rightW += btnSpace + wAlarm
	}
	twoRows := d.deleteOK && wDel+btnSpace+rightW > innerW
	buttonsH := btnH
	if twoRows {
		buttonsH = btnH*2 + btnSpace
	}
	maxView := max(room-pad*2-btnGap-buttonsH, 60)
	viewH := min(d.contentH, maxView)
	cardH := pad*2 + viewH + btnGap + buttonsH
	card := sdl.Rect{X: (screenWidth - cardW) / 2, Y: top + (room-cardH)/2, W: cardW, H: cardH}
	d.card = card
	d.maxScroll = max(d.contentH-viewH, 0)
	d.scroll = min(max(d.scroll, 0), d.maxScroll)
	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)
	view := sdl.Rect{X: card.X + pad, Y: card.Y + pad, W: innerW, H: viewH}
	renderWithClip(renderer, view.X-6, view.Y, view.W+12, view.H, func(r *sdl.Renderer) {
		y := view.Y - d.scroll
		for _, b := range blocks {
			if b.kind == calBlockDivider {
				c := glassA(28)
				r.SetDrawColor(c.R, c.G, c.B, c.A)
				r.DrawLine(view.X, y, view.X+innerW, y)
				y += 1 + b.gap
				continue
			}
			x := view.X + b.indent
			if b.icon != "" {
				const isz = int32(22)
				iconDraw(r, b.icon, sdl.Rect{X: x, Y: y + 1, W: isz, H: isz}, ColorTextSecondary())
				x += isz + 10
			} else if b.dot.A > 0 {
				fillCircle(r, x+8, y+b.lineH/2, 6, b.dot)
				x += 22
			}
			for _, line := range b.lines {
				renderTextRaw(r, config, b.font, line, b.ink, x, y)
				y += b.lineH
			}
			y += b.gap
		}
	})
	if d.maxScroll > 0 {
		drawScrollbar(renderer, card.X+card.W-12, view.Y, 5, view.H,
			float64(viewH)/float64(max(d.contentH, 1)),
			float64(d.scroll)/float64(max(d.maxScroll, 1)))
	}
	by := card.Y + pad + viewH + btnGap
	rowY := by
	if twoRows {
		rowY = by + btnH + btnSpace
	}
	right := card.X + card.W - pad
	d.alarmRect = sdl.Rect{}
	if d.hasAlarmBtn {
		d.alarmRect = sdl.Rect{X: right - wAlarm, Y: rowY, W: wAlarm, H: btnH}
		right = d.alarmRect.X - btnSpace
	}
	d.closeRect = sdl.Rect{X: right - wClose, Y: rowY, W: wClose, H: btnH}
	d.dayRect = sdl.Rect{X: d.closeRect.X - btnSpace - wDay, Y: rowY, W: wDay, H: btnH}
	d.delRect = sdl.Rect{}
	if d.deleteOK {
		d.delRect = sdl.Rect{X: card.X + pad, Y: by, W: wDel, H: btnH}
	}
	tbxDrawButton(renderer, config, body, d.dayRect, "Show day", false, d.focus == calDetailBtnDay, false)
	tbxDrawButton(renderer, config, body, d.closeRect, "Close", !d.hasAlarmBtn, d.focus == calDetailBtnClose, false)
	if d.hasAlarmBtn {
		tbxDrawButton(renderer, config, body, d.alarmRect, "Set alarm", true, d.focus == calDetailBtnAlarm, false)
	}
	if d.deleteOK {
		variant := UIButtonSecondary
		if d.deleteArm {
			variant = UIButtonDanger
		}
		UIButton(renderer, config, d.delRect, delLabel, UIButtonStyle{Variant: variant, Font: body},
			UIButtonState{Focused: d.focus == calDetailBtnDelete, Hovered: sysToolPointIn(d.delRect)})
	}
}

// ── Scene ─────────────────────────────────────────────────────────────────

// calendarScene is the registered module for the Calendar scene.
type calendarScene struct{ sceneBase }

func (calendarScene) render(r *sdl.Renderer, c *Config) bool { calendarAppRender(r, c); return true }

func (calendarScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return calendarAppHandleKey(e, c)
}

func (calendarScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return calendarAppHandlePad(e, c)
}

func init() { registerScene(calendarScene{sceneBase{name: calendarSceneName}}) }
