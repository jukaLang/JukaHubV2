package main

// jukalinux_notifications_test.go — the store's own filter and cap, the panel
// driven by key and pad events, and the quick settings as they are written to
// and read back from the session and state files.

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

func TestJukaLinuxNotifyStore(t *testing.T) {
	jlxNotifyReset()
	defer jlxNotifyReset()

	for i := 0; i < 55; i++ {
		jlxNc.add("JukaLinux", fmt.Sprintf("Event %d", i), "A body", "alert", jlxUrgencyInfo, false, true, time.Now())
	}
	items := jlxNc.visible()
	if len(items) != jlxNotifyCap {
		t.Fatalf("history holds %d rows, want %d", len(items), jlxNotifyCap)
	}
	if items[0].title != "Event 54" {
		t.Fatalf("newest row is %q", items[0].title)
	}
	if got := jlxNc.unread(); got != jlxNotifyCap {
		t.Fatalf("unread %d, want %d", got, jlxNotifyCap)
	}
	if got := len(jlxNc.banners(time.Now())); got != jlxNotifyBannersMax {
		t.Fatalf("banners %d, want %d", got, jlxNotifyBannersMax)
	}

	jlxNc.markRead(items[0].id)
	if got := jlxNc.unread(); got != jlxNotifyCap-1 {
		t.Fatalf("unread after read %d", got)
	}
	if got := len(jlxNc.banners(time.Now())); got != jlxNotifyBannersMax {
		t.Fatalf("a read row still has a banner (%d)", got)
	}

	jlxNc.dismiss(items[1].id)
	if got := len(jlxNc.visible()); got != jlxNotifyCap-1 {
		t.Fatalf("dismissed row is still visible (%d)", got)
	}
	if got := jlxNc.unread(); got != jlxNotifyCap-2 {
		t.Fatalf("unread after dismiss %d", got)
	}

	jlxNc.clear()
	if got := len(jlxNc.visible()); got != 0 {
		t.Fatalf("clear left %d rows", got)
	}
	if got := jlxNc.unread(); got != 0 {
		t.Fatalf("clear left %d unread", got)
	}

	// Do Not Disturb records the row but gives it no banner. Turning it off
	// does not resurrect a popup that was never armed.
	jlxNc.setDND(true)
	jlxNc.add("JukaLinux", "Quiet one", "", "alert", jlxUrgencyWarning, false, true, time.Now())
	if got := len(jlxNc.banners(time.Now())); got != 0 {
		t.Fatalf("DND let %d banners through", got)
	}
	if got := len(jlxNc.visible()); got != 1 {
		t.Fatalf("DND did not record history (%d)", got)
	}
	jlxNc.setDND(false)
	if got := len(jlxNc.banners(time.Now())); got != 0 {
		t.Fatalf("an old DND row popped up later (%d)", got)
	}
	jlxNc.add("JukaLinux", "Loud one", "", "alert", jlxUrgencyInfo, false, true, time.Now())
	if got := len(jlxNc.banners(time.Now())); got != 1 {
		t.Fatalf("banners after DND off %d, want 1", got)
	}
}

func TestJukaLinuxNotificationKeyKeepsWindowFocus(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenTerminal(g.cfg, "")
	w := jlxWinTop()
	if w == nil {
		t.Fatal("no terminal window")
	}
	active := w.id
	g.frame()

	key := func(sym sdl.Keycode, mod sdl.Keymod) bool {
		return jlxKey(&sdl.KeyboardEvent{
			Type:   sdl.KEYDOWN,
			Keysym: sdl.Keysym{Sym: sym, Mod: uint16(mod)},
		}, g.cfg)
	}
	if !key(sdl.K_n, sdl.KMOD_GUI) {
		t.Fatal("Super+N was not taken")
	}
	if !jlx.notifyPanel {
		t.Fatal("Super+N did not open the notification center")
	}
	if jlx.activeWin != active {
		t.Fatalf("the center changed the active window from %d to %d", active, jlx.activeWin)
	}
	if jlx.focusID == "" || jlx.focusID[:3] != "nc:" {
		t.Fatalf("the center's focus is %q", jlx.focusID)
	}

	// Typing still goes to the terminal's field while the sheet is up.
	e := &sdl.TextInputEvent{Type: sdl.TEXTINPUT}
	copy(e.Text[:], "z")
	if !jlxTextInput(e, g.cfg) {
		t.Fatal("text input was not taken")
	}
	if w.term == nil || w.term.input != "z" {
		got := ""
		if w.term != nil {
			got = w.term.input
		}
		t.Fatalf("typing reached %q, want the terminal to get %q", got, "z")
	}
	if jlx.activeWin != active {
		t.Fatal("typing while the center was open changed the active window")
	}

	if !key(sdl.K_n, sdl.KMOD_GUI) || jlx.notifyPanel {
		t.Fatal("Super+N did not close the center")
	}
	if jlx.activeWin != active {
		t.Fatal("closing the center changed the active window")
	}
	if !key(sdl.K_n, sdl.KMOD_GUI) || !jlx.notifyPanel {
		t.Fatal("the shortcut did not open the center again")
	}
	if !key(sdl.K_ESCAPE, 0) || jlx.notifyPanel {
		t.Fatal("Esc did not close the center")
	}
	if jlx.activeWin != active {
		t.Fatal("the center took the window focus")
	}
}

func TestJukaLinuxNotifyBellPad(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxNotify("JukaLinux", "One event", "", "alert", jlxUrgencyInfo)
	g.frame()
	if unread := jlxNc.unread(); unread != 1 {
		t.Fatalf("the bell has %d unread, want 1", unread)
	}
	// No window has the focus, so the shelf is in the D-pad's reach.
	jlx.focusID = "tb:notify"
	g.frame()
	if jlx.focusID != "tb:notify" {
		t.Fatalf("the D-pad left the bell for %q", jlx.focusID)
	}
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.notifyPanel {
		t.Fatal("A on the tray bell did not open the center")
	}
	if id, ok := jlxNotifyFocusID(jlx.focusID); !ok {
		t.Fatalf("the center focused %q, not a notification row", jlx.focusID)
	} else if id == 0 {
		t.Fatal("the center focused an empty notification")
	}
	g.press(sdl.CONTROLLER_BUTTON_B)
	if jlx.notifyPanel {
		t.Fatal("B did not close the center")
	}
}

// TestJukaLinuxNotifyStartPadWithWindow proves the pad has a direct route to
// the center while a window owns the controls: Menu opens Start, and Start's
// Notifications row opens the center. The tray bell is out of the D-pad's
// reach there, and a Brick has no Super key.
func TestJukaLinuxNotifyStartPadWithWindow(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenTerminal(g.cfg, "")
	active := jlx.activeWin
	g.frame()
	g.press(sdl.CONTROLLER_BUTTON_GUIDE)
	if !jlx.startOpen {
		t.Fatal("Menu did not open Start while a window had the focus")
	}
	g.walk("start:notify")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.notifyPanel {
		t.Fatal("A on Start's Notifications row did not open the center")
	}
	if jlx.startOpen {
		t.Fatal("opening the center left Start behind it")
	}
	if jlx.activeWin != active {
		t.Fatal("opening the center changed the active window")
	}
	g.press(sdl.CONTROLLER_BUTTON_GUIDE)
	if jlx.notifyPanel {
		t.Fatal("Menu did not close the center")
	}
	if jlx.activeWin != active {
		t.Fatal("closing the center changed the active window")
	}
}

// TestJukaLinuxNotifyEvergreenQuickRows keeps Evergreen honest: it has no
// theme toggle, so the center must not draw a control its fixed palette
// ignores. The two settings it does own stay reachable.
func TestJukaLinuxNotifyEvergreenQuickRows(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	old := jlx.mode
	jlx.mode = jlxModeEvergreen
	defer func() { jlx.mode = old }()
	jlxNotifyPanelOpen()
	g.frame()
	if _, ok := jlxNavByID("nc:q:theme"); ok {
		t.Fatal("Evergreen still shows the dead Dark theme row")
	}
	if _, ok := jlxNavByID("nc:q:dnd"); !ok {
		t.Fatal("Evergreen lost Do not disturb")
	}
	if _, ok := jlxNavByID("nc:q:shelf"); !ok {
		t.Fatal("Evergreen lost Show shelf")
	}
}

// TestJukaLinuxNotificationBannerAboveKeyboard proves a banner is not hidden
// behind the on-screen keyboard; only Do not disturb suppresses popups.
func TestJukaLinuxNotificationBannerAboveKeyboard(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenTerminal(g.cfg, "")
	jlxKeyboardOpen("win")
	jlxNotify("JukaLinux", "Update ready", "Version 2.0 is ready to install.", "juka", jlxUrgencyInfo)
	g.frame()
	items := jlxNc.banners(time.Now())
	if len(items) != 1 {
		t.Fatalf("the keyboard got %d banners, want 1", len(items))
	}
	want := fmt.Sprintf("nbn:%d", items[0].id)
	found := false
	for _, h := range jlx.hits {
		if h.id == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("the banner was not drawn (and hit) above the keyboard")
	}
}

// TestJukaLinuxNotificationFromHubKeepsMetadata drives the bridge the hub's
// writer calls, not the store directly: a hub row keeps its own source and
// timestamp instead of becoming a made-up "JukaHub" event from now.
func TestJukaLinuxNotificationFromHubKeepsMetadata(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	at := time.Now().Add(-90 * time.Second).Round(time.Second)
	jlxNotifyFromHub(notification{Message: "Cloud save finished", Source: "Games", Priority: notifWarning, Timestamp: at})
	items := jlxNc.visible()
	if len(items) != 1 {
		t.Fatalf("the bridge filed %d rows, want 1", len(items))
	}
	if items[0].source != "Games" {
		t.Fatalf("the bridge replaced the source with %q", items[0].source)
	}
	if !items[0].at.Equal(at) {
		t.Fatalf("the bridge replaced the time %v with %v", at, items[0].at)
	}
	jlxNotifyFromHub(notification{Message: "No source"})
	if got := jlxNc.visible()[0].source; got != "JukaHub" {
		t.Fatalf("an empty source became %q, want JukaHub", got)
	}
	_ = g
}

func TestJukaLinuxNotificationPanelActions(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenTerminal(g.cfg, "")
	active := jlx.activeWin
	g.frame()

	// A real shell failure is a stored event, not only a four-second strip.
	jlxNotice("Could not save the settings: the card is full.", true)
	if got := jlxNc.unread(); got != 1 {
		t.Fatalf("a failed save left %d unread notifications", got)
	}
	if jlx.noticeUntil.After(time.Now()) {
		t.Fatal("the failure still draws the old notice strip as well")
	}
	if got := len(jlxNc.banners(time.Now())); got != 1 {
		t.Fatalf("the failure has %d banners", got)
	}
	// The hub's single writer reaches the same store.
	jlxNotifyFromHub(notification{Message: "Download finished: JukaHub update", Source: "JukaHub", Priority: notifSuccess})
	if got := jlxNc.unread(); got != 2 {
		t.Fatalf("hub event left %d unread, want 2", got)
	}
	items := jlxNc.visible()
	if len(items) != 2 || items[0].source != "JukaHub" {
		t.Fatalf("hub event did not reach the shell store: %+v", items)
	}

	// Open with the shortcut (the keyboard path), then act with X and Clear
	// all on the pad.
	if !jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_n, Mod: sdl.KMOD_GUI}}, g.cfg) || !jlx.notifyPanel {
		t.Fatal("Super+N did not open the center")
	}
	if jlx.activeWin != active {
		t.Fatal("opening the center changed the active window")
	}
	if jlxNc.unread() != 2 {
		t.Fatalf("the center shows %d unread", jlxNc.unread())
	}
	g.press(sdl.CONTROLLER_BUTTON_X)
	if got := len(jlxNc.visible()); got != 1 {
		t.Fatalf("X left %d visible notifications", got)
	}
	if jlxNc.unread() != 1 {
		t.Fatalf("X left %d unread", jlxNc.unread())
	}
	g.walk("nc:clear")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if got := len(jlxNc.visible()); got != 0 {
		t.Fatalf("Clear all left %d notifications", got)
	}
	if jlxNc.unread() != 0 {
		t.Fatalf("Clear all left %d unread", jlxNc.unread())
	}
	if !jlx.notifyPanel {
		t.Fatal("Clear all closed the center")
	}

	// DND records the new event without a popup.
	g.walk("nc:q:dnd")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlxNc.dndOn() {
		t.Fatal("A on Do not disturb did not turn it on")
	}
	jlxNotify("JukaLinux", "While quiet", "Still recorded.", "alert", jlxUrgencyInfo)
	g.frame()
	if jlxNc.unread() != 1 {
		t.Fatalf("DND event unread %d", jlxNc.unread())
	}
	if got := len(jlxNc.banners(time.Now())); got != 0 {
		t.Fatalf("DND allowed %d banners", got)
	}
	g.press(sdl.CONTROLLER_BUTTON_A) // off again
	if jlxNc.dndOn() {
		t.Fatal("A on Do not disturb did not turn it off")
	}

	g.press(sdl.CONTROLLER_BUTTON_B)
	if jlx.notifyPanel {
		t.Fatal("B did not close the center")
	}
	if jlx.activeWin != active {
		t.Fatal("closing the center changed the active window")
	}
}

func TestJukaLinuxNotificationQuickSettingsPersist(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenTerminal(g.cfg, "")
	g.frame()

	jlxNotifyPanelOpen()
	if !jlx.notifyPanel {
		t.Fatal("the center did not open directly")
	}
	g.frame()
	if !jlx.notifyPanel {
		t.Fatal("the center closed during the first frame")
	}
	g.walk("nc:q:dnd")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlxNc.dndOn() {
		t.Fatal("Do not disturb did not turn on")
	}
	if snap := jlxSessionSnapshot(); !snap.DND {
		t.Fatal("the session snapshot does not carry Do not disturb")
	}
	jlxSessionSave(true)

	// A workspace change keeps the quick setting on the shell, not the window.
	jlxWorkspaceGo(2)
	if !jlxNc.dndOn() {
		t.Fatal("changing workspace turned Do not disturb off")
	}

	// Reload the session: the flag comes back from the file.
	jlx.notifyPanel = false
	jlxWinCloseAll()
	jlxSessionRestore(g.cfg)
	if !jlxNc.dndOn() {
		t.Fatal("the restored session lost Do not disturb")
	}
	// A desktop start for the same person keeps the setting: another user's
	// sign-in is the only case that clears the store.
	jlxDesktopStart(g.cfg)
	if !jlxNc.dndOn() {
		t.Fatal("starting the same user's desktop turned Do not disturb off")
	}

	// The theme is written to the user record.
	jlxNotifyPanelOpen()
	g.frame()
	g.walk("nc:q:theme")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if got := jlxThemeName(); got != "light" {
		t.Fatalf("quick theme is %q, want light", got)
	}
	users, err := jlxLoadUsers(jlx.paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 || users[0].Theme != "light" {
		t.Fatalf("theme was not written to the user record: %+v", users)
	}
	g.press(sdl.CONTROLLER_BUTTON_A) // back to dark

	// The shelf is written to the shell state file.
	g.walk("nc:q:shelf")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.state.Collapsed {
		t.Fatal("Show shelf did not hide the shelf")
	}
	st, err := jlxLoadState(jlx.paths)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Collapsed {
		t.Fatal("the hidden shelf was not written to the state file")
	}
	// A session save and reload do not touch the shell's shelf setting.
	jlxSessionSave(true)
	jlx.notifyPanel = false
	jlxWinCloseAll()
	jlxSessionRestore(g.cfg)
	if !jlx.state.Collapsed {
		t.Fatal("the session reload changed the shelf setting")
	}
	if !jlxNc.dndOn() {
		t.Fatal("the second reload lost Do not disturb")
	}
}

// TestJukaLinuxNotificationScreenshots writes the center and a banner in both
// themes at both tested resolutions. It is skipped unless JLX_SHOTS names a
// folder; the layout test checks the same screens without writing files.
func TestJukaLinuxNotificationScreenshots(t *testing.T) {
	dir := os.Getenv("JLX_SHOTS")
	if dir == "" {
		t.Skip("JLX_SHOTS not set")
	}
	panels := []struct {
		tag  string
		w, h int32
		inch float64
	}{
		{"smartpro-1280x720", 1280, 720, 4.96},
		{"brick-1024x768", 1024, 768, 3.2},
	}
	for _, panel := range panels {
		for _, theme := range []string{"dark", "light"} {
			tag := panel.tag + "-" + theme
			t.Run(tag, func(t *testing.T) {
				g := newJlxTestRig(t, panel.w, panel.h, panel.inch, true, true)
				// The layout test always refreshes the role fonts; this test draws
				// alone, so it must too, or a large panel's text has no font.
				jlxTestTextSize(t, 1.0)
				jlxTestUser(t, "u1", "Stepan")
				jlx.users[0].Theme = theme
				jlxNc.reset()
				jlxNotify("JukaLinux", "Update ready", "Version 2.0 is ready to install.", "juka", jlxUrgencyInfo)
				jlxNotify("JukaHub", "Download finished", "A new update is ready to install.", "juka", jlxUrgencySuccess)
				jlxNotify("JukaLinux", "Battery 14%. Plug in now.", "", "alert", jlxUrgencyWarning)
				jlxNotifyPanelOpen()
				g.frame()
				g.frame()
				g.png(filepath.Join(dir, "notify-panel-"+tag+".png"))
				jlxNotifyPanelClose()
				jlxNc.reset()
				jlxNotify("JukaLinux", "Update ready", "Version 2.0 is ready to install.", "juka", jlxUrgencyInfo)
				g.frame()
				g.frame()
				g.png(filepath.Join(dir, "notify-banner-"+tag+".png"))
			})
		}
	}
}
