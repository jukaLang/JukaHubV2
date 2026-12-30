package main

import (
	"fmt"
	"math"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// ──────────────────────────────────────────────────────────────────────
// Pomodoro timer with visual circular countdown
// ──────────────────────────────────────────────────────────────────────

const (
	pomodoroWorkMin            = 25
	pomodoroBreakMin           = 5
	pomodoroLongBreakMin       = 15
	pomodoroSessionsBeforeLong = 4
	pomodoroArcRadius          = 140
)

type pomodoroPhase int

const (
	pomWork pomodoroPhase = iota
	pomBreak
	pomLongBreak
	pomPaused
	pomIdle
)

type pomodoroState struct {
	phase       pomodoroPhase
	total       time.Duration
	remaining   time.Duration
	sessions    int
	lastTick    time.Time
	completed   int
	sessionName string
	// resume is the phase a pause interrupted. Resuming used to guess it from
	// the time left, so a work session paused with ten minutes to go came
	// back as a break, and a long break as work.
	resume pomodoroPhase
}

var pom pomodoroState

func pomodoroStart() {
	pom.phase = pomWork
	pom.total = pomodoroWorkMin * time.Minute
	pom.remaining = pom.total
	pom.lastTick = time.Now()
	pom.sessionName = fmt.Sprintf("Session %d", pom.completed+1)
}

func pomodoroTogglePause() {
	if pom.phase == pomPaused {
		pom.lastTick = time.Now()
		switch pom.resume {
		case pomWork, pomBreak, pomLongBreak:
			pom.phase = pom.resume
		default:
			pom.phase = pomWork
		}
	} else if pom.phase == pomWork || pom.phase == pomBreak || pom.phase == pomLongBreak {
		pom.resume = pom.phase
		pom.phase = pomPaused
	}
}

func pomodoroSkip() {
	switch pom.phase {
	case pomWork:
		pomodoroFinishWork()
	case pomBreak, pomLongBreak:
		pomodoroStart()
	case pomPaused:
		// Skip what the pause interrupted, not the whole timer.
		switch pom.resume {
		case pomWork:
			pomodoroFinishWork()
		case pomBreak, pomLongBreak:
			pomodoroStart()
		default:
			pom.phase = pomIdle
			pom.remaining = 0
		}
	}
}

func pomodoroFinishWork() {
	pom.completed++
	pom.sessions++
	if pom.sessions >= pomodoroSessionsBeforeLong {
		pom.sessions = 0
		pom.phase = pomLongBreak
		pom.total = pomodoroLongBreakMin * time.Minute
	} else {
		pom.phase = pomBreak
		pom.total = pomodoroBreakMin * time.Minute
	}
	pom.remaining = pom.total
	pom.lastTick = time.Now()
	PlaySuccessSound()
}

func pomodoroFinishBreak() {
	pom.phase = pomWork
	pom.total = pomodoroWorkMin * time.Minute
	pom.remaining = pom.total
	pom.lastTick = time.Now()
	pom.sessionName = fmt.Sprintf("Session %d", pom.completed+1)
	PlayActivateSound()
}

func pomodoroReset() {
	pom.phase = pomIdle
	pom.remaining = 0
	pom.sessions = 0
	pom.completed = 0
}

// renderPomodoro draws the full-screen Pomodoro timer scene.
func renderPomodoro(renderer *sdl.Renderer, config *Config) {
	// Tick the timer.
	if pom.phase == pomWork || pom.phase == pomBreak || pom.phase == pomLongBreak {
		now := time.Now()
		elapsed := now.Sub(pom.lastTick)
		pom.lastTick = now
		pom.remaining -= elapsed
		if pom.remaining <= 0 {
			pom.remaining = 0
			if pom.phase == pomWork {
				trophyEvent(tkPomodoro) // the focus period ran out; a skip (X) is not counted
				pomodoroFinishWork()
			} else {
				pomodoroFinishBreak()
			}
		}
	}

	// Background: Home's backdrop, the one every screen stands on.
	drawAppBackdrop(renderer, config, screenWidth, screenHeight)

	// Centred in the body, between the shared header and the shared footer,
	// rather than at a fixed 640×380 that ignored both bars.
	cx := screenWidth / 2
	cy := (headerBarHeight() + screenHeight - footerBarHeight()) / 2
	r := int32(pomodoroArcRadius)

	// Outer ring (track): the theme's glass tint, not one fixed navy.
	renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	for i := int32(0); i < 3; i++ {
		track := glassA(uint8(80 - i*20))
		renderer.SetDrawColor(track.R, track.G, track.B, track.A)
		strokeCircle(renderer, cx, cy, r+i, track)
	}

	// Progress arc.
	var progress float64
	if pom.total > 0 {
		progress = float64(pom.remaining) / float64(pom.total)
	}
	if progress > 1 {
		progress = 1
	}

	// Color based on phase: the theme's semantic tokens, so work, break and
	// long break keep their meaning on every palette (and on a light page,
	// where the old fixed blues and greens sat below 2:1).
	arcColor := ColorAccent // work
	phaseText := "WORK"
	switch pom.phase {
	case pomBreak:
		arcColor = ColorSuccess // break
		phaseText = "BREAK"
	case pomLongBreak:
		arcColor = ColorWarning // long break
		phaseText = "LONG BREAK"
	case pomPaused:
		arcColor = WithAlpha(ColorTextTertiary(), 200)
		phaseText = "PAUSED"
	case pomIdle:
		arcColor = WithAlpha(ColorTextTertiary(), 150)
		phaseText = "READY"
	}

	// Draw progress arc as filled circle sectors.
	if progress > 0 && pom.phase != pomIdle {
		renderCircleSectorColor(renderer, cx, cy, r+1, r-6,
			-math.Pi/2, -math.Pi/2+2*math.Pi*progress, arcColor)
	}

	// Inner fill (the theme's surface, so it makes a ring on any page).
	innerFill := ColorSurfaceAlt
	if pom.phase == pomPaused {
		innerFill = ColorSurface
	}
	fillCircle(renderer, cx, cy, r-7, innerFill)

	// Phase label above the circle.
	font, _ := getCachedFont(config, "medium")
	if font != nil {
		lw, _, _ := measureUIText(font, phaseText)
		lx := cx - int32(lw)/2
		ly := cy - r - 36
		renderText(renderer, config, font, phaseText,
			WithAlpha(TextInk(arcColor), 200), lx, ly)
	}

	// Large time display in center.
	minutes := int(pom.remaining.Minutes())
	seconds := int(pom.remaining.Seconds()) % 60
	timeStr := fmt.Sprintf("%02d:%02d", minutes, seconds)

	bigFont, _ := getCachedFont(config, "big")
	if bigFont == nil {
		bigFont = font
	}
	if bigFont != nil {
		tw, th, _ := measureUIText(bigFont, timeStr)
		tx := cx - int32(tw)/2
		ty := cy - int32(th)/2

		// Subtle glow behind time.
		if pom.phase == pomWork {
			renderer.SetDrawColor(arcColor.R, arcColor.G, arcColor.B, 30)
			renderer.FillRect(&sdl.Rect{X: tx - 10, Y: ty - 6, W: int32(tw) + 20, H: int32(th) + 12})
		}

		renderText(renderer, config, bigFont, timeStr, ColorTextPrimary(), tx, ty)
	}

	// Session info below circle.
	textBottom := int32(0)
	smallFont, _ := getCachedFont(config, "small")
	if smallFont != nil {
		sessionStr := "Completed: " + pluralizeCount(pom.completed, "session", "sessions")
		sw, _, _ := measureUIText(smallFont, sessionStr)
		sx := cx - int32(sw)/2
		sy := cy + r + 18
		lineBottom := sy + int32(smallFont.Height())
		renderText(renderer, config, smallFont, sessionStr,
			WithAlpha(ColorTextTertiary(), 200), sx, sy)

		// Active session name.
		if pom.phase == pomWork || (pom.phase == pomPaused && pom.resume == pomWork) {
			nw, _, _ := measureUIText(smallFont, pom.sessionName)
			nx := cx - int32(nw)/2
			ny := lineBottom
			lineBottom += int32(smallFont.Height())
			renderText(renderer, config, smallFont, pom.sessionName,
				WithAlpha(ColorTextSecondary(), 180), nx, ny)
		}
		textBottom = lineBottom
	}

	// Progress dots (4 dots for 4 sessions before long break), below the text.
	dotR := int32(8)
	dotGap := int32(28)
	startDotX := cx - int32(pomodoroSessionsBeforeLong-1)*dotGap/2
	dotY := max(cy+r+52, textBottom+dotR+4)
	for i := 0; i < pomodoroSessionsBeforeLong; i++ {
		dx := startDotX + int32(i)*dotGap
		col := glassA(150)
		if i < pom.sessions {
			col = arcColor
			col.A = 220
		}
		fillCircle(renderer, dx, dotY, dotR, col)
		if i == pom.sessions && (pom.phase == pomWork || (pom.phase == pomPaused && pom.resume == pomWork)) {
			strokeCircle(renderer, dx, dotY, dotR+2, sdl.Color{
				R: arcColor.R, G: arcColor.G, B: arcColor.B, A: 100,
			})
		}
	}

	// The shared bars, so the timer is a screen of this app rather than a
	// separate one: the same header, Back pill and footer badges.
	renderStatusBar(renderer, config)
	renderFooter(renderer, config)
}

// handlePomodoroInput processes controller/keyboard input in the Pomodoro scene.
func handlePomodoroInput(e *sdl.KeyboardEvent, config *Config) {
	if e == nil || e.Type != sdl.KEYDOWN {
		return
	}
	switch e.Keysym.Sym {
	case sdl.K_RETURN, sdl.K_SPACE, sdl.K_a:
		if pom.phase == pomIdle {
			pomodoroStart()
		} else {
			pomodoroTogglePause()
		}
	case sdl.K_x:
		// X skips the phase and Esc goes back, as on the pad (ctrlPomodoro) and
		// as the footer says; Esc used to skip, leaving no key to leave by.
		pomodoroSkip()
	case sdl.K_b, sdl.K_ESCAPE:
		goBackScene(config)
	case sdl.K_y:
		pomodoroReset()
	}
}

// Scene controller mapping, moved here from controller.go so the scene owns
// its own input.

func ctrlPomodoro(e *sdl.ControllerButtonEvent) bool {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_A:
		pomodoroTogglePause()
		PlayActivateSound()
	case sdl.CONTROLLER_BUTTON_Y:
		pomodoroReset()
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_X:
		pomodoroSkip()
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		goBackScene(appConfig)
	default:
		return false
	}
	return true
}

// Scene registration.
type pomodoroScene struct{ sceneBase }

func (pomodoroScene) render(r *sdl.Renderer, c *Config) bool { renderPomodoro(r, c); return true }

func (pomodoroScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	handlePomodoroInput(e, c)
	return true
}

func (pomodoroScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return ctrlPomodoro(e)
}

func init() { registerScene(pomodoroScene{sceneBase{name: "Pomodoro"}}) }
