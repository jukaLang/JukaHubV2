package main

// videopip.go — a video keeps playing over the running game.
//
// The in-game menu's Video overlay (gamemenu_video.go) used to stop its video
// when the menu closed: JukaHub draws nothing while a game owns the screen.
// With "Video over games" on (the default), a library launch that gets the
// hook library (RetroArch, PPSSPP; ingamehud.go) and whose hook carries the
// "JKOSD02" marker gets the video picture drawn into the game's own frames:
// the parked main loop (main.go) converts the floating video's current frame
// to a 480×270 RGBA picture and writes it to the hook's file about 11 times a
// second (ingameHUDPipTick). The hook puts it in the bottom-right corner
// (anchor 2) without fading, and hides it by itself when no new picture
// arrives for 900 ms — the overlay opened, or the game ended.
//
// Sound: the video's decoder feeds the shared output device, which the
// launch's shared sound mix keeps under the game (musicgame.go). A launch
// with nothing playing that gets the hook plans that mix with the output
// kept on it (musicGamePlan.videoReady), so a video started from the in-game
// menu is heard under the game as soon as the menu closes. Where the sound
// card cannot be shared (a Bluetooth headset, a firmware with its own
// routing) the picture still shows and the video plays silently at its
// normal speed: QueueVideoAudio waits out each buffer the game's hold keeps
// from being heard (sound.go).
//
// Turning "Video over games" off in the in-game menu brings back the old
// behaviour: a video closes when the menu closes, and the next launch plans
// no shared mix for it.

import (
	"bytes"
	"image"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// ingameHUDFileMaxH is the tallest picture the hook's file holds: a card
	// is at most ingameHUDMaxH high, a video picture ingameHUDPipH.
	ingameHUDFileMaxH = 288
	// The video picture is 480×270 (16:9) drawn for a 720-high screen, so
	// the hook scales it with the game's screen.
	ingameHUDPipW       = 480
	ingameHUDPipH       = 270
	ingameHUDPipDesignH = 720
	// ingameHUDPipAnchor is the hook's bottom-right anchor (ingame_osd.c:
	// 0 top centre, 1 top right, 2 bottom right, 3 top left, 4 bottom left).
	ingameHUDPipAnchor = 2
	// ingameHUDPipFlagVideo tells the hook it is a video picture: no fade,
	// and gone when no new picture arrives for OSD_VIDEO_TTL_MS (900 ms).
	ingameHUDPipFlagVideo = 1
	// ingameHUDPipEvery is the shortest gap between two published pictures:
	// about 11 a second (the parked loop ticks every 45 ms while a video
	// shows).
	ingameHUDPipEvery = 80 * time.Millisecond
	// ingameHUDPipRefresh republishes an unchanged picture (a paused video)
	// before the hook's 900 ms runs out.
	ingameHUDPipRefresh = 350 * time.Millisecond
	// ingameHUDLibMarker is the string a hook library carries when it knows
	// the anchor and video picture fields (native/ingame_osd.c).
	ingameHUDLibMarker = "JKOSD02"
	// videoOverGameKey is the Custom setting behind "Video over games" (on
	// unless stored false). The in-game menu (Select + L2) turns it off and
	// on.
	videoOverGameKey = "videoOverGame"
)

// gmVideoOverGame is the in-game menu's Video over games row, numbered past
// gamemenu.go's own rows (100–145) and chatnotify.go's 150.
const gmVideoOverGame gmItem = 160

// videoOverGameLive is the live value for launch plans and the parked loop.
// bootSfxBind (sound.go, once a second) refreshes it and the in-game menu row
// applies it at once.
var videoOverGameLive atomic.Bool

func init() { videoOverGameLive.Store(true) }

// videoOverGameEnabled reads the setting: on unless stored false.
func videoOverGameEnabled(c *Config) bool {
	if c == nil {
		return true
	}
	return customBool(c.Variables.Custom, videoOverGameKey, true)
}

// videoOverGameSet stores the switch from the in-game menu, applies it at
// once and saves the config.
func videoOverGameSet(c *Config, on bool) {
	videoOverGameLive.Store(on)
	if c == nil {
		return
	}
	setStoreBool(c, videoOverGameKey, on)
}

// videoOverGameBind refreshes the live value from config (bootSfxBind).
func videoOverGameBind(c *Config) {
	if c == nil {
		return
	}
	videoOverGameLive.Store(videoOverGameEnabled(c))
}

// videoOverGameHookReady reports whether this JukaHub's hook library can draw
// a video picture. A variable so tests can stand in for a v2 library.
var videoOverGameHookReady = ingameHUDLibPipCapable

// videoOverGameRowShown reports whether the in-game menu carries the Video
// over games row: when this JukaHub's hook library draws video pictures (only
// a handheld package has the hook at all).
func videoOverGameRowShown() bool {
	return videoOverGameHookReady()
}

// gmVideoOverGameLabel is the row's title and line. attached: the running
// game was started with the hook, so the switch works for it now.
func gmVideoOverGameLabel(on, attached bool) (string, string) {
	const label = "Video over games"
	if !on {
		return label, "Off · a video closes when the game resumes · A turns on"
	}
	if attached {
		return label, "On · a video stays over the running game, with sound · A turns off"
	}
	return label, "On · starts with the next game · A turns off"
}

// videoPiPReady reports a video left over the run of the game stays in the
// game's own picture: the hook can draw it and "Video over games" is on.
func videoPiPReady() bool {
	return ingameHUD.file != nil && ingameHUD.pip && videoOverGameLive.Load()
}

// videoPiPStreaming reports a video session to show over the running game:
// the floating window's, playing or paused, but not one drawn full screen.
func videoPiPStreaming() bool {
	return videoMiniActive() && !videoFullscreen && playerPhase() != "idle"
}

// videoStaysOverGame reports a floating video over the in-game menu that keeps
// playing over the live game when the menu closes.
func videoStaysOverGame() bool {
	return videoPiPReady() && videoPiPStreaming()
}

// ingameHUDPipWake reports the parked main loop should tick faster: a video
// picture streams into the game's screen now, and no card holds the picture.
func ingameHUDPipWake() bool {
	return videoPiPStreaming() && videoPiPReady() && !ingameHUD.busyUntil.After(time.Now())
}

// ── The hook library's capability ────────────────────────────────────────

var ingameHUDLibProbe struct {
	mu   sync.Mutex
	path string
	size int64
	mod  time.Time
	ok   bool
}

// ingameHUDLibPipCapable reports whether this JukaHub's hook library draws a
// video picture (it carries ingameHUDLibMarker). The answer is kept per file
// version. Any goroutine.
func ingameHUDLibPipCapable() bool {
	lib := ingameHUDLibPath()
	if lib == "" {
		return false
	}
	st, err := os.Stat(lib)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	ingameHUDLibProbe.mu.Lock()
	if ingameHUDLibProbe.path == lib && ingameHUDLibProbe.size == st.Size() && ingameHUDLibProbe.mod.Equal(st.ModTime()) {
		ok := ingameHUDLibProbe.ok
		ingameHUDLibProbe.mu.Unlock()
		return ok
	}
	ingameHUDLibProbe.mu.Unlock()
	data, err := os.ReadFile(lib)
	ok := err == nil && bytes.Contains(data, []byte(ingameHUDLibMarker))
	ingameHUDLibProbe.mu.Lock()
	ingameHUDLibProbe.path, ingameHUDLibProbe.size, ingameHUDLibProbe.mod, ingameHUDLibProbe.ok = lib, st.Size(), st.ModTime(), ok
	ingameHUDLibProbe.mu.Unlock()
	return ok
}

// ── The launch's arm ────────────────────────────────────────────────────

// ingameHUDVideoArmState is the launch being prepared: ok says its hook can
// draw the video and "Video over games" was on when the launch began.
type ingameHUDVideoArmState struct {
	ok bool
	at time.Time
}

var ingameHUDVideoArm atomic.Pointer[ingameHUDVideoArmState]

// ingameHUDArmVideoOverGame records, right before the child's environment is
// built (screenChildGroupConfigure, game_library.go), whether this launch
// gets a hook that draws video pictures, so the launch keeps a shared sound
// mix ready for one (musicGamePlanNow).
func ingameHUDArmVideoOverGame(launcher, system string) {
	ok := videoOverGameLive.Load() && gameAssistSupported() && !IsWindows() &&
		ingameHUDTarget(launcher, system) && videoOverGameHookReady()
	ingameHUDVideoArm.Store(&ingameHUDVideoArmState{ok: ok, at: time.Now()})
}

// ingameHUDDisarmVideoOverGame forgets the launch's arm: its environment is
// built (ingameHUDPrepareLaunch) or the launch went on without the hook.
func ingameHUDDisarmVideoOverGame() {
	ingameHUDVideoArm.Store(nil)
}

// ingameHUDVideoArmed reports whether the launch being prepared keeps the
// shared sound mix ready for a video over the game.
func ingameHUDVideoArmed() bool {
	st := ingameHUDVideoArm.Load()
	return st != nil && st.ok && time.Since(st.at) < 10*time.Second && videoOverGameLive.Load()
}

// ── The picture ─────────────────────────────────────────────────────────

// ingameHUDPipFrame converts one IYUV frame (yuv420p: the Y plane vw×vh, then
// U and V at half size) into the ingameHUDPipW×ingameHUDPipH RGBA picture,
// whole and centred on black, in BT.601 colours. Pure; dst needs
// ingameHUDPipW*ingameHUDPipH*4 bytes. false: raw is not such a frame.
func ingameHUDPipFrame(raw []byte, vw, vh int, dst []byte) bool {
	const dw, dh = ingameHUDPipW, ingameHUDPipH
	if vw <= 0 || vh <= 0 || vw&1 != 0 || vh&1 != 0 || len(raw) < vw*vh*3/2 || len(dst) < dw*dh*4 {
		return false
	}
	// Whole picture: bars top and bottom for a source wider than 16:9, bars
	// left and right for a taller one.
	tw, th := dw, dh
	if vw*dh > vh*dw {
		th = vh * dw / vw
		if th < 1 {
			th = 1
		}
	} else if vw*dh < vh*dw {
		tw = vw * dh / vh
		if tw < 1 {
			tw = 1
		}
	}
	x0, y0 := (dw-tw)/2, (dh-th)/2
	for i := 0; i < dw*dh*4; i += 4 {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = 0, 0, 0, 255
	}
	ySize := vw * vh
	uvW := vw / 2
	uStart := ySize
	vStart := ySize + ySize/4
	for y := 0; y < th; y++ {
		sy := (y*vh + vh/2) / th
		if sy >= vh {
			sy = vh - 1
		}
		cy := sy >> 1
		row := dst[(y+y0)*dw*4+x0*4:]
		yRow := sy * vw
		uvRow := cy * uvW
		for x := 0; x < tw; x++ {
			sx := (x*vw + vw/2) / tw
			if sx >= vw {
				sx = vw - 1
			}
			cx := sx >> 1
			c := int(raw[yRow+sx]) - 16
			u := int(raw[uStart+uvRow+cx]) - 128
			v := int(raw[vStart+uvRow+cx]) - 128
			r := (298*c + 409*v + 128) >> 8
			g := (298*c - 100*u - 208*v + 128) >> 8
			b := (298*c + 516*u + 128) >> 8
			if r < 0 {
				r = 0
			} else if r > 255 {
				r = 255
			}
			if g < 0 {
				g = 0
			} else if g > 255 {
				g = 255
			}
			if b < 0 {
				b = 0
			} else if b > 255 {
				b = 255
			}
			o := x * 4
			row[o], row[o+1], row[o+2], row[o+3] = uint8(r), uint8(g), uint8(b), 255
		}
	}
	return true
}

// ingameHUDPipTick streams the floating video's picture into the game's
// screen through the hook. Called from the parked main loop (main.go) after
// ingameHUDTick, on the main thread. It also moves the video's position on
// and releases the player at the end of the file, as the floating window's
// own tick does while JukaHub draws.
func ingameHUDPipTick() {
	if !videoPiPReady() || !videoPiPStreaming() {
		return
	}
	now := time.Now()
	if now.Before(ingameHUD.busyUntil) {
		return // a card (volume, a toast) holds the hook's picture; it comes back after
	}
	if now.Sub(ingameHUD.pipAt) < ingameHUDPipEvery {
		return
	}
	state := snapshotVideoState()
	if state.phase == "idle" {
		return
	}
	videoAdvanceProgress(&state)
	videoSyncPlaybackEnd()
	if playerPhase() == "idle" {
		return
	}
	embeddedPlayer.mu.Lock()
	vw, vh := int(embeddedPlayer.width), int(embeddedPlayer.height)
	raw := embeddedPlayer.currentRaw
	seq := embeddedPlayer.frameSeq
	n := 0
	if raw != nil && vw > 0 && vh > 0 && vw&1 == 0 && vh&1 == 0 && len(raw) >= vw*vh*3/2 {
		n = vw * vh * 3 / 2
	}
	if n > 0 {
		// The decoder takes its retired buffer back on the next frame, so
		// the picture is copied out under the lock.
		if cap(ingameHUD.pipRaw) < n {
			ingameHUD.pipRaw = make([]byte, n)
		}
		ingameHUD.pipRaw = append(ingameHUD.pipRaw[:0], raw[:n]...)
	}
	embeddedPlayer.mu.Unlock()
	if n == 0 {
		return // loading: no picture yet (the hook hides an old one by itself)
	}
	if seq == ingameHUD.pipSeq && now.Sub(ingameHUD.pipLast) < ingameHUDPipRefresh {
		return
	}
	if ingameHUD.pipImg == nil {
		ingameHUD.pipImg = image.NewRGBA(image.Rect(0, 0, ingameHUDPipW, ingameHUDPipH))
	}
	if !ingameHUDPipFrame(ingameHUD.pipRaw, vw, vh, ingameHUD.pipImg.Pix) {
		return
	}
	if ingameHUDPublishFrame(ingameHUD.pipImg, 0, ingameHUDPipDesignH, ingameHUDPipAnchor, ingameHUDPipFlagVideo) {
		ingameHUD.pipAt, ingameHUD.pipSeq, ingameHUD.pipLast = now, seq, now
	}
}
