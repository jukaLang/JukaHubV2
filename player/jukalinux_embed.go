package main

// jukalinux_embed.go — native Linux programs inside JukaLinux windows.
//
// A Flatpak or Wine desktop program draws its own X11 window. Left to itself
// it would sit on top of JukaHub's full-screen SDL window and hide the shelf,
// the title bar and every other JukaLinux window. On an X11 display JukaLinux
// reparents the program's window into the body of a jlxWinForeign window, so
// it behaves like any other desktop window: it opens centered, has the same
// title bar and traffic lights, can be moved, resized, minimized, maximized,
// raised and closed, and the shelf and menus still sit above it.
//
// The native window is hidden whenever a JukaLinux overlay (Start, a menu, the
// notification center, the Task view) is up, because those are drawn by SDL
// underneath an X11 child window. On displays without X11 (the handheld's
// KMSDRM / mali framebuffer) the program is started detached and listed in
// Tasks instead, and its window says so.
//
// The platform hooks live in jukalinux_embed_linux.go (X11 through libX11,
// loaded dynamically so no X11 development headers are needed) and
// jukalinux_embed_other.go.

import (
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxForeign is one embedded native program.
type jlxForeign struct {
	cmd     *exec.Cmd
	app     jlxApp
	key     string
	pid     int
	started time.Time
	// handle is the platform window handle (an X11 Window on Linux).
	handle   uintptr
	attached bool
	placed   bool
	done     atomic.Bool
	// note explains what is happening while the program's window is awaited.
	note string
}

// jlxEmbedDriver is the small set of native calls the desktop needs. A test
// can replace jlxEmbed with a fake driver; the platform files install the
// real one.
type jlxEmbedDriver struct {
	supported func() bool
	parent    func() (uintptr, uintptr, bool)
	find      func(pid int) (uintptr, bool)
	attach    func(child, parent uintptr, rect sdl.Rect) bool
	place     func(child, parent uintptr, rect sdl.Rect)
	show      func(child uintptr, visible bool)
	focus     func(child, parent uintptr)
	close     func(child uintptr)
}

var jlxEmbed jlxEmbedDriver

// jlxEmbedFocusedWin is the JukaLinux window whose native child currently has
// X11 input focus. Setting focus once on a window change lets a program like
// LibreOffice manage focus within its own dialogs afterwards.
var jlxEmbedFocusedWin int

// jlxEmbedBodyRect converts a JukaLinux window's body from screen coordinates
// to the SDL window's own coordinates, which is where an embedded child lives.
func jlxEmbedBodyRect(body sdl.Rect) sdl.Rect {
	if mainWindow != nil {
		wx, wy := mainWindow.GetPosition()
		body.X -= wx
		body.Y -= wy
	}
	if body.X < 0 {
		body.X = 0
	}
	if body.Y < 0 {
		body.Y = 0
	}
	return body
}

// jlxOpenForeign starts cmd and gives it a JukaLinux window. On X11 the
// program's own window is embedded in that frame; elsewhere it runs detached
// and the frame explains how to reach it.
func jlxOpenForeign(config *Config, app jlxApp, cmd *exec.Cmd) bool {
	if cmd == nil {
		return false
	}
	if !jlxEmbed.supported() || jlxEmbed.parent == nil {
		return jlxOpenDetachedForeign(config, app, cmd)
	}
	if _, _, ok := jlxEmbed.parent(); !ok {
		return jlxOpenDetachedForeign(config, app, cmd)
	}
	if cmd.Start() != nil {
		jlxNotice("Could not start "+app.Name+": "+cmd.Start().Error(), true)
		return false
	}
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	// A generous, natural window: LibreOffice and Notepad++ both have toolbars
	// and menus that need room, and the window reflows on a smaller panel.
	w := jlxWinOpen(jlxWinForeign, jlxAppKey(app), app.Name, jlxAppIcon(app), 980, 660, 460, 320)
	if w == nil {
		termKillTree(cmd)
		return false
	}
	f := &jlxForeign{cmd: cmd, app: app, key: jlxAppKey(app), pid: pid, started: time.Now(),
		note: "Waiting for " + app.Name + "’s window…"}
	w.foreign = f
	jlxAddProc(app, cmd)
	jlxWinActivate(w.id)
	frameMarkDirty()
	go jlxForeignAwait(w, f)
	jlxNotice("Opening "+app.Name+" in a window.", false)
	PlaySuccessSound()
	return true
}

// jlxOpenDetachedForeign is the path on displays that cannot embed an X11
// window: the program owns its own window and Tasks can end it.
func jlxOpenDetachedForeign(config *Config, app jlxApp, cmd *exec.Cmd) bool {
	startDetached(cmd)
	if err := cmd.Start(); err != nil {
		jlxNotice("Could not start "+app.Name+": "+err.Error(), true)
		return false
	}
	jlxAddProc(app, cmd)
	jlxNotice(app.Name+" is running in its own window. Tasks lists it and can end it.", false)
	PlaySuccessSound()
	return true
}

// jlxForeignAwait looks for the top-level window the new process creates and
// attaches it as soon as it maps. Flatpak and Wine can take several seconds
// before their first window appears.
func jlxForeignAwait(w *jlxWindow, f *jlxForeign) {
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if f.done.Load() || w.foreign != f {
			return
		}
		if f.pid > 0 {
			if h, ok := jlxEmbed.find(f.pid); ok && h != 0 {
				f.handle, f.attached, f.note = h, true, ""
				frameMarkDirty()
				jlxWakeFrame()
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !f.done.Load() && w.foreign == f {
		f.note = "Waiting for " + f.app.Name + "’s window…"
		frameMarkDirty()
	}
}

// jlxEmbedSync runs on the render thread after all JukaLinux drawing is done.
// It keeps each embedded window aligned with its frame, and hides the native
// windows whenever an overlay would otherwise be covered by them.
func jlxEmbedSync() {
	if !jlxEmbed.supported() || jlxEmbed.show == nil {
		return
	}
	parent, _, ok := jlxEmbed.parent()
	if !ok {
		return
	}
	modal := jlxModalOpen()
	active := jlx.active && jlx.screen == jlxScreenDesktop && !jlxStoodDown()
	focusSet := false
	for _, w := range jlx.wins {
		f := w.foreign
		if f == nil || !f.attached || f.handle == 0 {
			continue
		}
		visible := active && !modal && !w.minimized && w.workspace == jlx.workspace && !jlxWinCovered(w)
		if !visible {
			jlxEmbed.show(f.handle, false)
			continue
		}
		body := jlxEmbedBodyRect(jlxWinBody(jlxWinFrame(w)))
		if body.W < 32 || body.H < 32 {
			jlxEmbed.show(f.handle, false)
			continue
		}
		if !f.placed {
			f.placed = jlxEmbed.attach(f.handle, parent, body)
		}
		if !f.placed {
			jlxEmbed.place(f.handle, parent, body)
		}
		jlxEmbed.show(f.handle, true)
		if !focusSet && jlx.activeWin == w.id {
			if jlxEmbedFocusedWin != w.id {
				jlxEmbed.focus(f.handle, parent)
				jlxEmbedFocusedWin = w.id
			}
			focusSet = true
		}
	}
	if !focusSet && jlxEmbedFocusedWin != 0 {
		jlxEmbed.focus(0, parent)
		jlxEmbedFocusedWin = 0
	}
}

// jlxForeignStop politely closes the native window and stops its process.
func jlxForeignStop(f *jlxForeign) {
	if f == nil {
		return
	}
	f.done.Store(true)
	if jlxEmbedFocusedWin != 0 {
		jlxEmbedFocusedWin = 0
		jlxEmbed.focus(0, 0)
	}
	if f.attached && f.handle != 0 {
		jlxEmbed.show(f.handle, false)
		jlxEmbed.close(f.handle)
		f.attached = false
		f.placed = false
		f.handle = 0
	}
	for _, p := range jlx.procs {
		if p.cmd == f.cmd {
			jlxProcStop(p)
			break
		}
	}
	if f.cmd != nil && f.cmd.Process != nil {
		_ = termKillTree(f.cmd)
	}
}

// jlxForeignClose stops the native program and takes its window off the stack.
func jlxForeignClose(w *jlxWindow) {
	if w == nil {
		return
	}
	jlxForeignStop(w.foreign)
	w.foreign = nil
	jlxWinRemove(w)
}

// jlxDrawForeign paints the frame while the native window is being awaited,
// or explains the detached fallback when the display has no X11.
func jlxDrawForeign(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	app := ""
	note := ""
	if f := w.foreign; f != nil {
		app = f.app.Name
		note = f.note
	}
	if app == "" {
		app = w.title
	}
	jlxSetColor(r, L.surface2)
	_ = r.FillRect(&body)
	iconSize := jlxS(48)
	cx := body.X + body.W/2
	iy := body.Y + (body.H-iconSize)/2 - jlxS(28)
	iconDraw(r, w.icon, sdl.Rect{X: cx - iconSize/2, Y: iy, W: iconSize, H: iconSize}, L.accent)
	title := app
	jlxCenterText(r, config, "heading", jlxTruncateRaw(config, "heading", title, body.W-2*m.pad), L.ink, cx, iy+iconSize+m.gap)
	if note != "" {
		jlxCenterText(r, config, "caption", jlxTruncateRaw(config, "caption", note, body.W-2*m.pad), L.muted, cx, iy+iconSize+m.gap+m.lineH[jlxRoleHeading]+m.gap)
	}
}
