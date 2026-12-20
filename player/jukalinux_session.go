package main

// jukalinux_session.go — what is open on the desktop, kept across a restart.
//
// A handheld is put down mid-thought and its battery runs flat without
// asking. The desktop's windows used to live only in memory: after a reboot
// they were gone, and so was text an editor had not saved. Now, per user:
//
//	data/jukalinux/sessions/<user>.json   the windows: which, where, and for
//	                                      Files its folder, for a terminal
//	                                      its folder, history and the line
//	                                      being typed, for an editor its file
//	                                      and caret
//	data/jukalinux/sessions/<user>/       one draft per editor with unsaved
//	                                      text: the text itself
//
// The session is compared with what is on disk once a second and written
// only when it differs. A draft is written two seconds after typing stops,
// and every ten seconds while it does not. Both are also written when the
// desktop closes, when another user signs in, when JukaHub quits and when the
// battery runs low.
//
// Coming back restores the windows where they were. A terminal comes back in
// its folder with its history; nothing it ran is ever run again. An editor
// comes back with its unsaved text, still unsaved: the file on the card is
// only changed by Save.
//
// The file is 0600, like users.txt: a terminal's history can hold what was
// typed into it.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	jlxSessionVersion = 1
	// jlxSessionEvery is how often the session is compared with the disk.
	jlxSessionEvery = time.Second
	// A draft is written jlxDraftAfter after the last change, and no later
	// than jlxDraftAtMost after the first one while the changes keep coming.
	jlxDraftAfter  = 2 * time.Second
	jlxDraftAtMost = 10 * time.Second
	// jlxBatteryEvery is how often the charge is looked at for the warning.
	jlxBatteryEvery = 15 * time.Second
)

// jlxSessWin is one window as the session file holds it.
type jlxSessWin struct {
	Kind string `json:"kind"`
	// Workspace is where the window lived; an older file has none and the
	// window comes back on workspace 1, as it was.
	Workspace int      `json:"workspace,omitempty"`
	Title     string   `json:"title,omitempty"`
	X         int32    `json:"x"`
	Y         int32    `json:"y"`
	W         int32    `json:"w"`
	H         int32    `json:"h"`
	Place     int      `json:"place"`
	Min       bool     `json:"min,omitempty"`
	Scroll    int32    `json:"scroll,omitempty"`
	Dir       string   `json:"dir,omitempty"`
	Input     string   `json:"input,omitempty"`
	History   []string `json:"history,omitempty"`
	Path      string   `json:"path,omitempty"`
	Row       int      `json:"row,omitempty"`
	Col       int      `json:"col,omitempty"`
	Top       int      `json:"top,omitempty"`
	Draft     string   `json:"draft,omitempty"`
	Display   string   `json:"display,omitempty"`
}

// jlxSession is the file: the windows bottom of the stack first, and which
// of them had the focus (-1: the desktop).
type jlxSession struct {
	Version int          `json:"version"`
	Active  int          `json:"active"`
	Windows []jlxSessWin `json:"windows"`
	// Workspace is the one that was on screen; the desktop comes back to it.
	Workspace int `json:"workspace,omitempty"`
	// DND is the notification center's Do Not Disturb flag. It is part of the
	// session so a restart does not start popups the user asked to silence.
	DND bool `json:"dnd,omitempty"`
}

// jlxSessionState is the bookkeeping of the saves. Main thread.
type jlxSessionState struct {
	// checked is when the session was last compared with the disk.
	checked time.Time
	// written is the session as it was last written, for whom.
	written string
	user    string
	// battery is when the charge was last looked at; drafts counts the
	// drafts named this run, so two made in one second get two names.
	battery time.Time
	drafts  int
}

func jlxSessionFile(user string) string {
	return filepath.Join(jlx.paths.Sessions, jlxSafeFileStem(user)+".json")
}

func jlxDraftDir(user string) string {
	return filepath.Join(jlx.paths.Sessions, jlxSafeFileStem(user))
}

// jlxSessionKind names a window's kind in the file.
func jlxSessionKind(w *jlxWindow) string {
	switch w.kind {
	case jlxWinFiles:
		return "files"
	case jlxWinTerm:
		return "term"
	case jlxWinEdit:
		return "edit"
	case jlxWinCalc:
		return "calc"
	case jlxWinSettings:
		return "settings"
	case jlxWinStore:
		return "store"
	case jlxWinTasks:
		return "tasks"
	case jlxWinCamera:
		return "camera"
	case jlxWinView:
		return "view"
	case jlxWinLibrary:
		return "library"
	case jlxWinThemes:
		return "themes"
	case jlxWinInstaller:
		return "installer"
	case jlxWinWallpapers:
		return "wallpapers"
	}
	return ""
}

// jlxSessionSnapshot is the desktop as the file would hold it now.
func jlxSessionSnapshot() jlxSession {
	s := jlxSession{Version: jlxSessionVersion, Active: -1, Windows: []jlxSessWin{}, Workspace: jlx.workspace, DND: jlxNc.dndOn()}
	for _, w := range jlx.wins {
		kind := jlxSessionKind(w)
		if kind == "" {
			continue
		}
		sw := jlxSessWin{Kind: kind, Workspace: w.workspace, X: w.rect.X, Y: w.rect.Y, W: w.rect.W, H: w.rect.H, Place: w.place, Min: w.minimized}
		switch {
		case w.kind == jlxWinFiles && w.files != nil:
			sw.Dir, sw.Scroll = w.files.dir, w.scroll
		case w.kind == jlxWinTerm && w.term != nil:
			sw.Dir, sw.Input = w.term.cwd, w.term.input
			sw.History = append([]string(nil), w.term.history...)
			sw.Title = w.title
		case w.kind == jlxWinEdit && w.edit != nil:
			sw.Path, sw.Row, sw.Col, sw.Top = w.edit.path, w.edit.row, w.edit.col, w.edit.top
			sw.Title = w.title
			// Only a draft that is on disk is named: a name with no file
			// behind it would restore an empty document.
			if w.edit.dirty && w.edit.draft != "" {
				sw.Draft = w.edit.draft
			}
		case w.kind == jlxWinCalc && w.calc != nil:
			sw.Display = w.calc.display
		}
		if w.id == jlx.activeWin && !w.minimized {
			s.Active = len(s.Windows)
		}
		s.Windows = append(s.Windows, sw)
	}
	return s
}

// jlxDraftWrite writes an editor's unsaved text to its draft. It reports
// whether the draft now holds the text.
func jlxDraftWrite(user string, ed *jlxEdit) bool {
	if ed == nil || !ed.dirty {
		return true
	}
	if ed.drafted {
		return true
	}
	dir := jlxDraftDir(user)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	if ed.draft == "" {
		// A name nothing else has: the time, and a count for the same second.
		jlx.session.drafts++
		ed.draft = fmt.Sprintf("draft-%s-%d.txt", time.Now().Format("20060102-150405"), jlx.session.drafts)
	}
	if err := AtomicWrite(filepath.Join(dir, ed.draft), jlxEditText(ed), 0o600); err != nil {
		logInfo("jukalinux", "draft %s: %v", ed.draft, err)
		return false
	}
	ed.drafted = true
	frameMarkDirty()
	return true
}

// jlxDraftDrop removes an editor's draft: its text was saved, or thrown away
// by its owner.
func jlxDraftDrop(ed *jlxEdit) {
	if ed == nil {
		return
	}
	if ed.draft != "" && jlx.winUser != "" {
		path := filepath.Join(jlxDraftDir(jlx.winUser), ed.draft)
		_ = os.Remove(path)
		// And the copy of the draft's last text AtomicWrite keeps beside it.
		_ = os.Remove(path + ".bak")
	}
	ed.draft = ""
	ed.drafted = false
}

// jlxDraftsPending reports whether an editor holds text that is in no draft
// yet. The desktop is not still while one does: the loop must go on turning
// until the draft is written.
func jlxDraftsPending() bool {
	for _, w := range jlx.wins {
		if w.kind == jlxWinEdit && w.edit != nil && w.edit.dirty && !w.edit.drafted {
			return true
		}
	}
	return false
}

// jlxSessionSave writes the session if it differs from what is on disk. With
// all it first writes every draft, due or not: the desktop is closing, or
// the battery is low.
func jlxSessionSave(all bool) {
	user := jlx.winUser
	if user == "" || jlx.paths.Sessions == "" {
		return
	}
	now := time.Now()
	for _, w := range jlx.wins {
		if w.kind != jlxWinEdit || w.edit == nil || !w.edit.dirty || w.edit.drafted {
			continue
		}
		if all || now.Sub(w.edit.changed) >= jlxDraftAfter || now.Sub(w.edit.since) >= jlxDraftAtMost {
			jlxDraftWrite(user, w.edit)
		}
	}
	data, err := json.Marshal(jlxSessionSnapshot())
	if err != nil {
		return
	}
	if jlx.session.user == user && jlx.session.written == string(data) {
		return
	}
	if err := os.MkdirAll(jlx.paths.Sessions, 0o700); err != nil {
		return
	}
	// The once-a-second save follows a window opening or moving, and an fsync on
	// a slow card held the render thread for seconds right then. Closing (all)
	// still writes and waits; the rest goes to a goroutine (asyncwrite.go).
	file := jlxSessionFile(user)
	if all {
		if err := atomicWriteLatestPerm(file, data, 0o600, true, nil); err != nil {
			logInfo("jukalinux", "session: %v", err)
			return
		}
	} else {
		_ = atomicWriteLatestPerm(file, data, 0o600, false, func(err error) { logInfo("jukalinux", "session: %v", err) })
	}
	jlx.session.user, jlx.session.written = user, string(data)
}

// jlxSessionTick keeps the session and the drafts on disk up to date: one
// compare a second, a write only for a difference. A change comes from a
// press, and the loop goes on turning for two seconds after one, so a compare
// always falls between a change and the loop going still.
func jlxSessionTick(now time.Time) {
	if jlx.screen != jlxScreenDesktop {
		return
	}
	if now.Sub(jlx.session.checked) < jlxSessionEvery {
		return
	}
	jlx.session.checked = now
	jlxSessionSave(false)
}

// jlxSessionPark writes the session of the user whose windows are about to
// be closed because someone else is signing in. Unsaved text that reached its
// draft is safe there, and its editor is no longer "unsaved" for the close.
func jlxSessionPark() {
	jlxSessionSave(true)
	for _, w := range jlx.wins {
		if w.kind == jlxWinEdit && w.edit != nil && w.edit.dirty && w.edit.drafted {
			w.edit.dirty = false
		}
	}
}

// jlxSessionRestore opens the signed-in user's windows as the session file
// has them. It does nothing with windows already open. No command is run:
// a terminal comes back in its folder, with its history and the line that
// was being typed, and says so.
func jlxSessionRestore(config *Config) {
	user := jlx.winUser
	if user == "" || len(jlx.wins) > 0 || jlx.paths.Sessions == "" {
		return
	}
	data, err := os.ReadFile(jlxSessionFile(user))
	if err != nil {
		return
	}
	var s jlxSession
	if err := json.Unmarshal(data, &s); err != nil || s.Version != jlxSessionVersion {
		logInfo("jukalinux", "session of %s was not read (%v)", user, err)
		return
	}
	// The quick settings come back with the windows: Do Not Disturb is the
	// one flag the shell has to restore by itself (the theme is the user's,
	// and the shelf's place is in the state file).
	jlxNc.setDND(s.DND)
	// Come back to the workspace that was on screen. Opening the windows
	// below starts them here; each one then takes the workspace it was on.
	jlx.workspace = jlxWorkspaceClamp(s.Workspace)
	area := jlxWorkArea()
	focus := 0
	used := map[string]bool{}
	for i, sw := range s.Windows {
		if len(jlx.wins) >= jlxMaxWindows {
			break
		}
		before := len(jlx.wins)
		switch sw.Kind {
		case "files":
			dir := sw.Dir
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				dir = ""
			}
			jlxOpenFiles(config, dir)
		case "term":
			dir := sw.Dir
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				dir = ""
			}
			jlxOpenTerminal(config, dir)
			if w := jlxSessionOpened(before); w != nil && w.term != nil {
				w.term.history = append([]string(nil), sw.History...)
				w.term.histPos = len(w.term.history)
				w.term.input = sw.Input
				w.term.print("Restored after a restart. Nothing was run again.")
			}
		case "edit":
			jlxSessionRestoreEdit(config, user, sw)
			if w := jlxSessionOpened(before); w != nil && w.edit != nil && w.edit.draft != "" {
				used[w.edit.draft] = true
			}
		case "calc":
			jlxOpenCalc(config)
			if w := jlxSessionOpened(before); w != nil && w.calc != nil && sw.Display != "" {
				w.calc.display = sw.Display
			}
		case "settings":
			jlxOpenSettings(config)
		case "store":
			jlxOpenStore(config)
		case "tasks":
			jlxOpenTasks(config)
		case "camera":
			jlxOpenCamera(config)
		case "view":
			jlxOpenView(config, "")
		case "library":
			jlxOpenLibrary(config)
		case "themes":
			jlxOpenThemes(config)
		case "installer":
			jlxOpenInstaller(config)
		case "wallpapers":
			jlxOpenWallpapers(config)
		}
		w := jlxSessionOpened(before)
		if w == nil {
			continue
		}
		w.workspace = jlxWorkspaceClamp(sw.Workspace)
		if sw.W > 0 && sw.H > 0 {
			w.rect = jlxWinClamp(sdl.Rect{X: sw.X, Y: sw.Y, W: sw.W, H: sw.H}, w, area)
		}
		if sw.Place >= jlxPlaceNormal && sw.Place <= jlxPlaceRight {
			w.place = sw.Place
		}
		w.minimized = sw.Min
		w.scroll = sw.Scroll
		if i == s.Active {
			focus = w.id
		}
	}
	jlxDraftSweep(user, used)
	// The file is what the desktop now is: it is not written again until
	// something changes.
	if again, err := json.Marshal(jlxSessionSnapshot()); err == nil {
		jlx.session.user, jlx.session.written = user, string(again)
	}
	jlx.activeWin = 0
	jlx.focusID = ""
	if focus != 0 {
		jlxWinActivate(focus)
	} else if top := jlxWinTop(); top != nil && s.Active >= 0 {
		jlxWinActivate(top.id)
	}
	if len(jlx.wins) > 0 {
		logInfo("jukalinux", "restored %s of %s", pluralizeCount(len(jlx.wins), "window", "windows"), user)
		// A quiet, already-read entry so the center says what happened. It
		// does not pop up over the session it just restored.
		jlxNotifyRead(jlxName(), uiT("Session restored"), "", "files", jlxUrgencyInfo)
	}
}

// jlxSessionOpened is the window a restore step just opened, or nil.
func jlxSessionOpened(before int) *jlxWindow {
	if len(jlx.wins) <= before {
		return nil
	}
	return jlx.wins[len(jlx.wins)-1]
}

// jlxSessionRestoreEdit opens one editor of a session. With a draft the
// document is the draft's text, unsaved, over the file's name; without one it
// is the file as it is on the card, and an editor whose file is gone is not
// brought back.
func jlxSessionRestoreEdit(config *Config, user string, sw jlxSessWin) {
	var draft []byte
	hasDraft := false
	if sw.Draft != "" && !strings.ContainsAny(sw.Draft, `/\`) {
		if data, err := os.ReadFile(filepath.Join(jlxDraftDir(user), sw.Draft)); err == nil {
			draft, hasDraft = data, true
		}
	}
	exists := false
	if sw.Path != "" {
		if info, err := os.Stat(sw.Path); err == nil && !info.IsDir() {
			exists = true
		}
	}
	if !hasDraft && !exists {
		return
	}
	before := len(jlx.wins)
	if exists {
		jlxOpenEditor(config, sw.Path)
	} else {
		jlxOpenEditor(config, "")
	}
	w := jlxSessionOpened(before)
	if w == nil || w.edit == nil {
		return
	}
	ed := w.edit
	if hasDraft {
		jlxEditSetText(ed, string(draft))
		ed.path = sw.Path
		ed.dirty, ed.drafted, ed.draft = true, true, sw.Draft
		ed.changed = time.Now()
		ed.since = ed.changed
		if sw.Path != "" {
			w.title = filepath.Base(sw.Path)
		}
	}
	ed.row, ed.col, ed.top = sw.Row, sw.Col, sw.Top
	jlxEditClamp(ed)
}

// jlxDraftSweep removes the drafts no window of the session uses any more.
func jlxDraftSweep(user string, used map[string]bool) {
	entries, err := os.ReadDir(jlxDraftDir(user))
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || used[name] || !strings.HasPrefix(name, "draft-") {
			continue
		}
		_ = os.Remove(filepath.Join(jlxDraftDir(user), name))
	}
}

// ── Still frames ─────────────────────────────────────────────────────────

// jlxQuiet reports whether nothing on the desktop changes by itself. While
// it holds, JukaHub's still-frame gate treats the desktop as it treats a Home
// left alone (stillframes.go): the picture is drawn once and kept, and the
// main loop sleeps until a press, an output line or the clock's next minute.
// Things that move on their own keep it false: a drag, a held key, a notice
// on its way out, a command printing or counting its seconds, JukaHub live in
// its window, the Tasks list, a camera that is live, opening, starting or
// stopping, and text not yet in its draft.
func jlxQuiet(now time.Time) bool {
	if !jlx.active {
		return true
	}
	switch {
	case jlx.drag.win != 0, jlx.adjust.win != 0, jlx.hold.on, jlx.triggerHeld[0], jlx.triggerHeld[1]:
		return false
	case jlx.notice != "":
		return false
	case jlxOutputPending.Load(), jlxTermBusy():
		return false
	case jlxDraftsPending():
		return false
	}
	for _, w := range jlx.wins {
		live := w.kind == jlxWinView || w.kind == jlxWinTasks
		if w.kind == jlxWinCamera && w.camera != nil {
			// A streaming camera moves, and so does one that is opening,
			// starting or stopping; one with no device or a failure is a
			// still message.
			live = w.camera.live() || w.camera.busy()
		}
		if live && w.workspace == jlx.workspace && !w.minimized && !jlxWinCovered(w) {
			return false
		}
	}
	return true
}

// ── What a desktop left alone costs ──────────────────────────────────────

// jlxIdleMeter measures one whole minute in which nobody touched the desktop
// and nothing on it moved: the frames presented, how many of them the desktop
// had to draw, and the CPU JukaHub used, read with the battery life check's
// own counters (powercheck.go, stillframes.go). It is how the still-frame work
// is checked on a handheld, where it matters: the result is one line in the
// log and a line in Settings → About.
type jlxIdleMeter struct {
	// input is the press count the quiet started at, quietAt when.
	input   uint64
	quietAt time.Time
	// The measurement under way: when it started and the counters then.
	running bool
	startAt time.Time
	frames  uint64
	drawn   uint64
	cpu     powerCPUStat
	cpuOK   bool
	// done: this stretch of quiet has been measured; the next measurement
	// starts after the next press. last is the newest result.
	done bool
	last string
}

// jlxIdleSettle is how long the desktop is left alone before a measurement
// starts: the still-frame gate's own wait, and a little more.
const jlxIdleSettle = 5 * time.Second

// jlxIdleTick runs the meter. input is when a press was last seen
// (frameRateCtrl.LastInput): a press ends the measurement under way.
func jlxIdleTick(now time.Time, input uint64) {
	m := &jlx.idle
	if input != m.input || jlx.screen != jlxScreenDesktop || !jlxQuiet(now) {
		*m = jlxIdleMeter{input: input, last: m.last}
		return
	}
	switch {
	case m.done:
	case m.quietAt.IsZero():
		m.quietAt = now
	case !m.running:
		if now.Sub(m.quietAt) >= jlxIdleSettle {
			m.running, m.startAt = true, now
			m.frames, m.drawn = stillPresented.Load(), jlx.renders
			m.cpu, m.cpuOK = powerCheckCPUNow()
		}
	case now.Sub(m.startAt) >= time.Minute:
		m.done = true
		m.last = jlxIdleLine(stillPresented.Load()-m.frames, jlx.renders-m.drawn, now.Sub(m.startAt), m.cpu, m.cpuOK)
		logInfo("jukalinux", "desktop left alone: %s", m.last)
	}
}

// jlxIdleLine words one measurement. The CPU figures are there only where
// the system's counters can be read (Linux).
func jlxIdleLine(frames, drawn uint64, over time.Duration, from powerCPUStat, fromOK bool) string {
	line := fmt.Sprintf("%d frames shown in %d s, %d of them drawn", frames, int(over.Seconds()+0.5), drawn)
	if to, ok := powerCheckCPUNow(); ok && fromOK {
		own, all := powerCheckCPUShares(from, to)
		line += fmt.Sprintf("; JukaHub %.1f%% of one core, system %.1f%%", own, all)
	}
	return line
}

// ── Battery ──────────────────────────────────────────────────────────────

// jlxBatteryTick warns once when the battery gets low and once more when it
// is nearly flat, and writes everything down both times: a handheld that
// dies mid-sentence keeps the sentence. The levels are JukaHub's own
// (batterywarn.go), so the notice comes when the header's chip turns red
// and again where JukaHub says "plug in".
func jlxBatteryTick(now time.Time) {
	if now.Sub(jlx.session.battery) < jlxBatteryEvery {
		return
	}
	jlx.session.battery = now
	pct, charging := jlxBatteryNow()
	if pct < 0 || charging {
		jlx.lowBattery = 0
		return
	}
	level := 0
	switch {
	case pct <= batteryWarnNow().messagePct():
		level = 2
	case batteryWarnHeaderRed(pct):
		level = 1
	}
	if level <= jlx.lowBattery {
		if level == 0 {
			jlx.lowBattery = 0
		}
		return
	}
	jlx.lowBattery = level
	jlxSessionSave(true)
	if level == 2 {
		jlxNotice(fmt.Sprintf("Battery %d%%. Plug in now. What is open has been saved.", pct), true)
	} else {
		jlxNotice(fmt.Sprintf("Battery %d%%. What is open is saved as you go.", pct), false)
	}
}
