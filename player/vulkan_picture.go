package main

// vulkan_picture.go — a game that draws with Vulkan, shown from under
// JukaHub's last frame.
//
// On the A133P handhelds (Smart Pro, Brick, Hammer, Brick Pro) JukaHub,
// RetroArch's OpenGL driver and every other OpenGL ES program draw into the one
// framebuffer the display engine shows, /dev/fb0, and that framebuffer is ARGB:
// a pixel whose alpha is 0 shows what is under it (ppsspp_opaque.go — a PSP
// picture with the PSP's alpha was a black panel). A program that presents
// through Vulkan does not draw into that framebuffer. RetroArch's Vulkan driver
// on a Smart Pro reports a display surface of its own in RGB565 (RetroArch
// issue #18206), not the framebuffer's 32-bit format, and each time a Vulkan
// program ran beside JukaHub the panel kept JukaHub's last picture while the
// game's sound played: hakuX on 2026-11-21 (hakux_handoff.go), the firmware's
// PPSSPP on 2026-11-23 (ppsspp_picture.go). That is what a display layer under
// the framebuffer looks like — and JukaHub's last frame, opaque from corner to
// corner, is on top of it for as long as the game runs.
//
// ARMSX2 is such a program once it has a Vulkan loader it can use
// (ps2_vulkan_stage.go): RetroArch switches to its Vulkan driver for it.
// JukaHub's PPSSPP 2.0 build presents through Vulkan's pvrfb driver too, and
// PSP games stay beside JukaHub so its in-game menu and Juka AI remain
// available. So a PS2 start that was given that loader, an Xbox game started
// beside JukaHub (the hand-off switched off), and a PSP game started beside
// JukaHub are watched while they run, on a model with a framebuffer:
//
//   - twice a second the page the panel shows is looked at, sparsely
//     (ppsspp_picture.go's reader: about 15,000 pixels);
//   - a page that is already all zeros — transparent — needs nothing;
//   - a page that changes is somebody drawing: JukaHub's own overlay (the
//     in-game menu, the assistant, an alarm: no look is taken while one is
//     up), or a game that draws into the framebuffer after all;
//   - a page that holds a picture and has not changed for two looks is a
//     frame nobody redraws: JukaHub's last. The whole framebuffer is written
//     with zeros, so whatever is under it shows. A moment later it is looked
//     at again: zeros still means the game is indeed drawn under it (said once
//     in the log, with the display engine's own list of its layers), and the
//     watch goes on, for the frame JukaHub's overlay leaves when it closes;
//     a picture again means the game draws into the framebuffer itself, and
//     nothing is ever cleared again for that game — one black frame, once, is
//     all a wrong guess costs.
//
// Whether the panel works this way was not measured on a handheld: the watch
// is written to be right either way and to say in the log which way it was.
// JukaHub draws its whole screen again the moment the game ends
// (gamesuspend.go), and the hand-off's script clears the framebuffer the same
// way before the game it starts and keeps it clear while the game boots
// (hakux_handoff.go: clear_fb and fb_hold, which watches for the whole game,
// clears a picture two looks find unchanged, and stops as soon as one
// changes).

import (
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// vkPictureFirstLook is the first look after the start; vkPictureEvery
	// the gap between looks.
	vkPictureFirstLook = 3 * time.Second
	vkPictureEvery     = 500 * time.Millisecond
	// vkPictureStill is how many looks running must find the same picture
	// before it is taken for a frame nobody redraws.
	vkPictureStill = 2
	// vkPictureSettle is how long after a clear the page is looked at again:
	// a game that draws here has drawn its next frame by then.
	vkPictureSettle = 300 * time.Millisecond
	// vkPictureMaxClears bounds the clears of one game (an overlay opened and
	// closed that often is not a game being played).
	vkPictureMaxClears = 200
	// vkPictureClearMax bounds the framebuffer a clear writes.
	vkPictureClearMax = int64(64 << 20)
)

// vkPictureRun is one game's watch.
type vkPictureRun struct {
	title string
	tag   string
	done  atomic.Bool // the game's process group is gone
}

// vkPictureCur is the game being watched (one game at a time).
var vkPictureCur atomic.Pointer[vkPictureRun]

func init() {
	gameLaunchRegisterStarted(vkPictureStarted)
	gameLaunchRegisterExited(vkPictureExited)
}

// vkPictureWanted reports whether a start is one to watch, and the log tag
// for it: a PS2 game whose start was given the Vulkan loader, an Xbox game in
// hakuX started beside JukaHub, or a PSP game started beside JukaHub, on a
// TrimUI with a framebuffer. PSP games stay beside JukaHub so its in-game menu
// and Juka AI remain available; PPSSPP 2.0 draws through Vulkan under
// JukaHub's last frame (pvrfb), so that frame is cleared to show the game.
func vkPictureWanted(game libraryGame, launcher string) (string, bool) {
	if IsWindows() || !IsTrimuiDevice() {
		return "", false
	}
	tag := ""
	switch {
	case ps2VulkanApplied.Load() && ps2LauncherPlays(launcher, game.System):
		tag = "PS2"
	case strings.EqualFold(strings.TrimSpace(game.System), emuXboxEntryName) && launcherShellScript(launcher) &&
		hakuxIsXboxFolder(filepath.Base(filepath.Dir(launcher)), filepath.Dir(launcher)):
		tag = "xbox"
	case ppssppIsPSPGame(game, launcher) && (ppssppIsManagedLauncher(launcher) || launcherShellScript(launcher)) && vkPicturePSPWanted():
		tag = "ppsspp"
	default:
		return "", false
	}
	if _, err := os.Stat(castFBDevice); err != nil {
		return "", false
	}
	return tag, true
}

// vkPicturePSPWanted reports whether a PSP start can draw under JukaHub's
// last frame on this device: a PowerVR framebuffer TrimUI.
func vkPicturePSPWanted() bool {
	if IsWindows() || !IsTrimuiDevice() {
		return false
	}
	if deviceHardware(DetectDevice()).GPUStack != gpuStackPowerVRFbdev {
		return false
	}
	_, err := os.Stat(castFBDevice)
	return err == nil
}

// vkPictureStartEmulator starts the framebuffer-underlay watch for an emulator
// tile launch that is PPSSPP's own menu (the PSP tile), which does not go
// through gameLaunchRunStarted.
func vkPictureStartEmulator(title string) {
	if !vkPicturePSPWanted() {
		return
	}
	run := &vkPictureRun{title: title, tag: "ppsspp"}
	if old := vkPictureCur.Swap(run); old != nil {
		old.done.Store(true)
	}
	go vkPictureWatch(run)
}

// vkPictureStarted is the start hook (gamelaunch_hooks.go). Main thread.
func vkPictureStarted(game libraryGame, launcher string, _ *exec.Cmd) {
	tag, ok := vkPictureWanted(game, launcher)
	if !ok {
		return
	}
	run := &vkPictureRun{title: game.Label(), tag: tag}
	if old := vkPictureCur.Swap(run); old != nil {
		old.done.Store(true)
	}
	go vkPictureWatch(run)
}

// vkPictureExited is the exit hook: the watch ends with the game. Reaper
// goroutine.
func vkPictureExited(libraryGame, string, time.Duration, error) {
	if run := vkPictureCur.Swap(nil); run != nil {
		run.done.Store(true)
	}
}

// vkPictureWait sleeps d in short steps; false when the watch must stop.
func vkPictureWait(run *vkPictureRun, d time.Duration) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if run.done.Load() || exitRequested.Load() {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
	return !run.done.Load() && !exitRequested.Load()
}

// vkPictureZeroSum is the look's sum (ppssppPictureReader.sample) of a page
// that is all zeros: the same hash over as many zero bytes. Pure.
func vkPictureZeroSum(samples, bytesPerPixel int) uint64 {
	h := fnv.New64a()
	var px [4]byte
	if bytesPerPixel < 1 || bytesPerPixel > len(px) {
		return 0
	}
	for i := 0; i < samples; i++ {
		_, _ = h.Write(px[:bytesPerPixel])
	}
	return h.Sum64()
}

// vkPictureClear writes zeros over the whole framebuffer g describes: every
// page of it, since the panel may show either half of a double buffer.
func vkPictureClear(g castFBGeom) error {
	rows := g.VH
	if rows < g.H {
		rows = g.H
	}
	total := int64(g.Stride) * int64(rows)
	if total <= 0 || total > vkPictureClearMax {
		return fmt.Errorf("a framebuffer of %d bytes", total)
	}
	f, err := os.OpenFile(castFBDevice, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	zeros := make([]byte, 256<<10)
	for off := int64(0); off < total; {
		n := int64(len(zeros))
		if total-off < n {
			n = total - off
		}
		w, err := f.WriteAt(zeros[:n], off)
		off += int64(w)
		if err != nil {
			return err
		}
		if w <= 0 {
			return fmt.Errorf("the framebuffer took no more than %d of %d bytes", off, total)
		}
	}
	return nil
}

// vkPictureWatch is one game's watch (the file comment). Its own goroutine.
func vkPictureWatch(run *vkPictureRun) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("emulators", "%s: the watch for a picture under JukaHub's frame failed: %v", run.tag, r)
		}
	}()
	if !vkPictureWait(run, vkPictureFirstLook) {
		return
	}
	r, err := ppssppPictureOpen()
	if err != nil {
		logInfo("emulators", "%s: the framebuffer cannot be looked at (%v); %s is not checked for a picture under JukaHub's frame", run.tag, err, run.title)
		return
	}
	defer r.Close()
	started := time.Now().Add(-vkPictureFirstLook)
	var last, zero uint64
	haveLast, haveZero := false, false
	same, clears := 0, 0
	for {
		// The screen is JukaHub's again the moment the game's last process is
		// gone, a little before the exit hook runs: nothing JukaHub draws
		// then may be taken for a frame it left behind.
		if !gameScreenSuspended() {
			return
		}
		if ppssppPicturePaused() {
			// JukaHub draws over the game, or the handheld sleeps: the frame
			// left when that ends is looked at afresh.
			haveLast, same = false, 0
		} else if s, err := r.sample(); err == nil && s.Samples > 0 {
			if !haveZero {
				zero, haveZero = vkPictureZeroSum(s.Samples, r.geom.BPP/8), true
			}
			switch {
			case s.Sum == zero:
				// Transparent already: what is under it shows.
				haveLast, same = false, 0
			case !haveLast || s.Sum != last:
				// A new picture: JukaHub's last frame, or somebody drawing.
				last, haveLast, same = s.Sum, true, 0
			default:
				same++
			}
			// Asked again right before the write: an overlay that has just
			// opened, or a game that has just ended, leaves the frame alone.
			if same >= vkPictureStill && gameScreenSuspended() && !ppssppPicturePaused() {
				if err := vkPictureClear(r.geom); err != nil {
					logWarn("emulators", "%s: JukaHub's last frame could not be cleared from the framebuffer (%v); %s may stay hidden under it", run.tag, err, run.title)
					return
				}
				if !vkPictureWait(run, vkPictureSettle) {
					return
				}
				again, err := r.sample()
				switch {
				case err != nil:
					return
				case ppssppPicturePaused() || !gameScreenSuspended():
					// JukaHub drew in that moment: nothing to judge by.
				case again.Sum != zero:
					logInfo("emulators", "%s: %s draws into the framebuffer itself (%s); it is left alone from here on", run.tag, run.title, r.format())
					return
				default:
					clears++
					if clears == 1 {
						logInfo("emulators", "%s: %s after %s had started the panel still held JukaHub's last frame, redrawn by nobody; the framebuffer (%s) is transparent now, so a picture drawn under it shows. Display layers: %s",
							run.tag, time.Since(started).Round(time.Second), run.title, r.format(), ppssppPictureDisplayDump())
					}
					if clears >= vkPictureMaxClears {
						return
					}
				}
				haveLast, same = false, 0
			}
		}
		if !vkPictureWait(run, vkPictureEvery) {
			return
		}
	}
}
