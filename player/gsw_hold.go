package main

// gsw_hold.go — holding A on a Game switcher card opens that game's page in
// the library without starting it (ROADMAP_LOG.md, Chaos); a short A still
// resumes the game. The hold state is pure so its timing can be tested
// without a screen; gswRender advances it each frame (gswHoldTick), and the
// press and release reach it from the scene's input and main's release hooks.

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// gswHoldMS is how long A must be held on a card before its page opens.
const gswHoldMS = 450

// gswHoldState is the press in progress on the Game switcher. Main thread.
type gswHoldState struct {
	active bool
	fired  bool
	start  uint64
	card   int
}

var gswHold gswHoldState

// gswHoldPress records an A press on card at now. A second press while one is
// already down (key repeat) changes nothing.
func (s *gswHoldState) press(now uint64, card int) {
	if s.active {
		return
	}
	*s = gswHoldState{active: true, start: now, card: card}
}

// elapsed reports whether the press has been held to its threshold and has
// not fired yet.
func (s *gswHoldState) elapsed(now uint64) bool {
	return s.active && !s.fired && now >= s.start && now-s.start >= gswHoldMS
}

// takeFire reports true once when the hold has lasted long enough, and marks
// it fired so the later release does nothing else.
func (s *gswHoldState) takeFire(now uint64) bool {
	if !s.elapsed(now) {
		return false
	}
	s.fired = true
	return true
}

// release settles the press: it reports whether it was a short press (the
// card should resume) and clears the state. A release after the hold fired,
// or with no press down, reports false.
func (s *gswHoldState) release(now uint64) bool {
	if !s.active {
		return false
	}
	short := !s.fired && !s.elapsed(now)
	*s = gswHoldState{}
	return short
}

// cancel clears any press in progress.
func (s *gswHoldState) cancel() { *s = gswHoldState{} }

// gswHoldArmed reports whether A is down on the switcher (used by the release
// hooks so an unrelated A release elsewhere is not taken).
func gswHoldArmed() bool { return gswHold.active }

// gswHoldPressA starts a hold when the switcher is on screen with cards. It
// reports whether the press was taken.
func gswHoldPressA(now uint64, card int) bool {
	if !gsw.loaded || len(gsw.cards) == 0 || card < 0 || card >= len(gsw.cards) {
		return false
	}
	gswHold.press(now, card)
	return true
}

// gswHoldReleaseA settles an A release on the switcher: a short press resumes
// the highlighted card, a release after a long hold does nothing. It reports
// whether the release belonged to the switcher.
func gswHoldReleaseA(config *Config, now uint64) bool {
	if !gswHold.active {
		return false
	}
	card := gswHold.card
	if gswHold.release(now) {
		if card == gsw.cursor {
			gswResume(config)
		} else if card >= 0 && card < len(gsw.cards) {
			gsw.cursor = card
			gswResume(config)
		}
	}
	return true
}

// gswHoldTick advances the hold on the render thread: when A has been held on
// a card long enough, it opens that card's page in the library.
func gswHoldTick(config *Config, now uint64) {
	if !gswHold.takeFire(now) {
		return
	}
	gswOpenPage(config, gswHold.card)
}

// gswHoldKeyUp is main's KEYUP twin of gswHoldReleaseA: releasing Enter,
// Space or A settles a keyboard hold on the switcher.
func gswHoldKeyUp(e *sdl.KeyboardEvent, config *Config) bool {
	if !gswHold.active || e == nil || e.Type != sdl.KEYUP {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE, sdl.K_a:
	default:
		return false
	}
	return gswHoldReleaseA(config, uiClockMS())
}

// gswHoldPadRelease is main's CONTROLLERBUTTONUP twin of gswHoldReleaseA.
func gswHoldPadRelease(e *sdl.ControllerButtonEvent, config *Config) bool {
	if !gswHoldArmed() || e == nil || e.Type != sdl.CONTROLLERBUTTONUP || e.Button != sdl.CONTROLLER_BUTTON_A {
		return false
	}
	return gswHoldReleaseA(config, uiClockMS())
}

// gswOpenPage leaves the switcher without starting the game and opens the
// game's page in the library. The switcher stays the scene underneath, so
// backing out of the library returns to it.
func gswOpenPage(config *Config, idx int) {
	if config == nil {
		config = appConfig
	}
	if idx < 0 || idx >= len(gsw.cards) {
		return
	}
	g := gsw.cards[idx].game
	gswHold.cancel()
	// A fresh visit: the switcher is the scene underneath the library, and
	// when the library closes its cards and pictures are read again.
	gswEnter()
	openGameLibraryPageForRecent(g)
}

// openGameLibraryPageForRecent opens the library's page for a recent game
// without launching it. The console is selected when the current scan has it,
// and the cursor is put on the game so closing the page leaves the library
// where the game is.
func openGameLibraryPageForRecent(g recentGame) bool {
	if strings.TrimSpace(g.Path) == "" || !regularFile(g.Path) {
		return false
	}
	openGameLibraryPanel()
	target := libraryGame{Path: g.Path, System: g.System, Title: g.Title}
	if gameLibrarySelectSystem(g.System) {
		if system, ok := selectedLibrarySystem(); ok {
			for i := range system.Games {
				if system.Games[i].Path == g.Path {
					gameLib.cursor = i
					target = system.Games[i]
					break
				}
			}
		}
	}
	gmetaOpenDetails(target)
	return true
}
