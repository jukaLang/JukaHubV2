package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// raMasteryItem is one game with its remaining RetroAchievements count.
type raMasteryItem struct {
	game      libraryGame
	remaining int
	total     int
}

// raMasteryUI is the "Closest to mastery" panel state.
var raMasteryUI struct {
	open    bool
	loading bool
	err     string
	empty   bool
	items   []raMasteryItem
	cursor  int
	scroll  int
	hits    []raRowHit
	card    sdl.Rect
}

// raMasteryBuildItems builds the sorted list from cached RA progress matched
// to the library. Pure-ish: reads shared state.
func raMasteryBuildItems() []raMasteryItem {
	raEnsureCacheLoaded()
	raState.mu.Lock()
	progress := append([]raGameProgress(nil), raState.cache.Progress...)
	raState.mu.Unlock()

	var games []libraryGame
	for i := range gameLib.lib.Systems {
		games = append(games, gameLib.lib.Systems[i].Games...)
	}

	items := []raMasteryItem{}
	for _, p := range progress {
		if p.MaxPossible <= 0 {
			continue
		}
		remaining := p.MaxPossible - p.NumAwarded
		if remaining <= 0 {
			continue
		}
		want := gmetaLooseTitle(p.Title)
		var matched *libraryGame
		for i := range games {
			if gmetaLooseTitle(games[i].Title) == want {
				g := games[i]
				matched = &g
				break
			}
		}
		if matched == nil {
			continue
		}
		items = append(items, raMasteryItem{game: *matched, remaining: remaining, total: p.MaxPossible})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].remaining != items[j].remaining {
			return items[i].remaining < items[j].remaining
		}
		return strings.ToLower(items[i].game.Title) < strings.ToLower(items[j].game.Title)
	})
	return items
}

// raMasteryOpen builds the list and opens the panel.
func raMasteryOpen() {
	items := raMasteryBuildItems()
	ui := &raMasteryUI
	ui.open = true
	ui.loading = false
	ui.err = ""
	ui.items = items
	ui.cursor = 0
	ui.scroll = 0
	ui.hits = nil
	PlayActivateSound()
	if len(items) == 0 {
		ui.err = ""
		ui.empty = true
	} else {
		ui.empty = false
	}
}

func raMasteryClose() {
	raMasteryUI.open = false
	raMasteryUI.items = nil
	raMasteryUI.hits = nil
}

func raMasteryKey(e *sdl.KeyboardEvent, config *Config) bool {
	if !raMasteryUI.open {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		raMasteryClose()
		return true
	case sdl.K_UP:
		if raMasteryUI.cursor > 0 {
			raMasteryUI.cursor--
		}
		return true
	case sdl.K_DOWN:
		if raMasteryUI.cursor < len(raMasteryUI.items)-1 {
			raMasteryUI.cursor++
		}
		return true
	case sdl.K_RETURN, sdl.K_a:
		if len(raMasteryUI.items) == 0 {
			return true
		}
		it := raMasteryUI.items[raMasteryUI.cursor]
		launcher := strings.TrimSpace(resolveGameLauncherFor(it.game))
		if err := launchLibraryGame(it.game, launcher); err != nil {
			gameLaunchErrorToast(it.game.Label(), err)
		}
		raMasteryClose()
		return true
	}
	return true
}

func raMasteryPad(e *sdl.ControllerButtonEvent) bool {
	if !raMasteryUI.open {
		return false
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_B:
		raMasteryClose()
		return true
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		if raMasteryUI.cursor > 0 {
			raMasteryUI.cursor--
		}
		return true
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		if raMasteryUI.cursor < len(raMasteryUI.items)-1 {
			raMasteryUI.cursor++
		}
		return true
	case sdl.CONTROLLER_BUTTON_A:
		if len(raMasteryUI.items) == 0 {
			return true
		}
		it := raMasteryUI.items[raMasteryUI.cursor]
		launcher := strings.TrimSpace(resolveGameLauncherFor(it.game))
		if err := launchLibraryGame(it.game, launcher); err != nil {
			gameLaunchErrorToast(it.game.Label(), err)
		}
		raMasteryClose()
		return true
	}
	return false
}

func raMasteryMouse(x, y int32) bool {
	if !raMasteryUI.open {
		return false
	}
	for _, h := range raMasteryUI.hits {
		if x >= h.rect.X && x < h.rect.X+h.rect.W && y >= h.rect.Y && y < h.rect.Y+h.rect.H {
			if h.kind == "row" {
				raMasteryUI.cursor = h.index
				it := raMasteryUI.items[h.index]
				launcher := strings.TrimSpace(resolveGameLauncherFor(it.game))
				if err := launchLibraryGame(it.game, launcher); err != nil {
					gameLaunchErrorToast(it.game.Label(), err)
				}
				raMasteryClose()
			}
			if h.kind == "close" {
				raMasteryClose()
			}
			return true
		}
	}
	return true
}

func raMasteryRender(renderer *sdl.Renderer, config *Config) {
	if !raMasteryUI.open || renderer == nil {
		return
	}
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	w, h := int32(900), int32(600)
	if w > screenWidth-64 {
		w = screenWidth - 64
	}
	if h > screenHeight-48 {
		h = screenHeight - 48
	}
	card := sdl.Rect{X: (screenWidth - w) / 2, Y: (screenHeight - h) / 2, W: w, H: h}
	raMasteryUI.card = card
	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)
	drawOverlayCardAccent(renderer, card.X, card.Y, card.W)

	renderText(renderer, config, fonts.body, "Closest to mastery", ColorTextPrimary(), card.X+OverlayPadX, card.Y+12)

	y := card.Y + 50
	raMasteryUI.hits = nil
	if raMasteryUI.err != "" {
		renderText(renderer, config, fonts.small, raMasteryUI.err, ColorTextSecondary(), card.X+OverlayPadX, y)
	} else if raMasteryUI.empty {
		renderText(renderer, config, fonts.small, "No games with RetroAchievements left to unlock", ColorTextSecondary(), card.X+OverlayPadX, y)
	} else {
		for i, it := range raMasteryUI.items {
			rowY := y + int32(i)*36
			if rowY+32 > card.Y+card.H-40 {
				break
			}
			label := fmt.Sprintf("%s  -  %d of %d left", it.game.Label(), it.remaining, it.total)
			color := ColorTextSecondary()
			if i == raMasteryUI.cursor {
				color = ColorTextPrimary()
			}
			renderText(renderer, config, fonts.small, label, color, card.X+OverlayPadX, rowY)
			raMasteryUI.hits = append(raMasteryUI.hits, raRowHit{kind: "row", index: i, rect: sdl.Rect{X: card.X + OverlayPadX, Y: rowY, W: card.W - 2*OverlayPadX, H: 32}})
		}
	}
	hint := "A: launch  B: back"
	_, hw := measureText(fonts.small, hint)
	renderText(renderer, config, fonts.small, hint, ColorTextTertiary(), card.X+card.W-OverlayPadX-hw, card.Y+card.H-24)
}
