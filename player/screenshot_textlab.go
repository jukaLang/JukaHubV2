package main

// screenshot_textlab.go — the scene dump's extra stills for the Text lab and
// the Convert tile. Each one is reached through the same action a controller
// or key sends, so a dump proves the screen's behavior and not only its layout.
//
// They are written after every configured scene, at both canvas sizes:
// textlab-read, textlab-replace, textlab-clear, textlab-format, textlab-case,
// textlab-tidy, textlab-hash, textlab-password, textlab-literal, textlab-use,
// textlab-cap and tools-convert. The last one is the cap notice, so nothing
// after it can have its toast taken for the message being checked.

import (
	"fmt"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// shotTextLabDumpSteps is appended to a scene dump. The Text lab and the Tools
// hub are injected scenes the shipped config always has; a config without them
// skips its steps like any other missing page.
func shotTextLabDumpSteps(w, h int32) []shotStep {
	name := func(s string) string { return fmt.Sprintf("%dx%d/%s.png", w, h, s) }
	scene := func(c *Config, sceneName string) int { return sceneIndexExact(c, sceneName) }
	enterText := func(c *Config) bool { return shotDumpEnter(c, scene(c, textLabSceneName)) }
	readyText := func(c *Config) bool { return shotOnScene(c, scene(c, textLabSceneName)) }
	enterTools := func(c *Config) bool { return shotDumpEnter(c, scene(c, toolsHubSceneName)) }
	readyTools := func(c *Config) bool { return shotOnScene(c, scene(c, toolsHubSceneName)) }

	// The replace and capped-paste steps write the real clipboard. Save what
	// was there before the first Text lab step (the window and SDL clipboard
	// are up by then) and put it back after the last.
	var savedClipboard string
	var savedClipErr error
	clipSaved := false
	step := func(file string, run func(*Config)) shotStep {
		return shotStep{
			file:   name(file),
			settle: 250 * time.Millisecond,
			enter:  enterText,
			ready:  readyText,
			arrive: func(c *Config) {
				if !clipSaved {
					savedClipboard, savedClipErr = clipboardGetText()
					clipSaved = true
				}
				tbxCloseSheet()
				textLabSetText("")
				textLabUI.nav.focus = "input"
				run(c)
			},
			leave: func(*Config) { tbxCloseSheet() },
		}
	}

	steps := []shotStep{
		step("textlab-read", func(c *Config) {
			textLabSetText("first line\nsecond line")
			textLabUI.nav.focus = "input"
			textLabAction(c, tbxActConfirm)
		}),
		step("textlab-replace", func(c *Config) {
			textLabSetText("old text")
			textLabUI.nav.focus = "input"
			_ = clipboardSetText("new text")
			textLabAction(c, tbxActY)
		}),
		step("textlab-clear", func(c *Config) {
			textLabSetText("text to clear")
			textLabAction(c, tbxActX)
		}),
		step("textlab-format", func(c *Config) {
			textLabSetText(`{"b": 1, "a": 2}`)
			textLabUI.nav.focus = "op:json-pretty"
			textLabAction(c, tbxActConfirm)
		}),
		step("textlab-case", func(c *Config) {
			textLabSetText("HTTPServer fooBar")
			textLabUI.nav.focus = "op:snake"
			textLabAction(c, tbxActConfirm)
		}),
		step("textlab-tidy", func(c *Config) {
			textLabSetText("b\r\na\r\n")
			textLabUI.nav.focus = "op:sort-lines"
			textLabAction(c, tbxActConfirm)
		}),
		step("textlab-hash", func(c *Config) {
			textLabSetText("abc")
			textLabUI.nav.focus = "op:hash"
			textLabAction(c, tbxActConfirm)
		}),
		step("textlab-password", func(c *Config) {
			textLabUI.nav.focus = "op:password"
			textLabAction(c, tbxActRight)
			textLabAction(c, tbxActRight)
			textLabAction(c, tbxActConfirm)
		}),
		step("textlab-literal", func(c *Config) {
			// A result that looks like the sheet's own markup must stay literal.
			textLabSetText("## HEADING\n• bullet")
			textLabUI.nav.focus = "op:lower"
			textLabAction(c, tbxActConfirm)
		}),
		step("textlab-use", func(c *Config) {
			textLabSetText("b\na")
			textLabUI.nav.focus = "op:sort-lines"
			textLabAction(c, tbxActConfirm)
			tbxSheetActivate(0) // Use as input
		}),
	}

	// The Everyday apps section with the Convert tile scrolled into view: the
	// tile's line is from a real 1 km -> m conversion, not a typed string.
	steps = append(steps, shotStep{
		file:   name("tools-convert"),
		settle: 900 * time.Millisecond,
		enter:  enterTools,
		ready:  readyTools,
		arrive: func(c *Config) {
			unitPickCategory("length")
			unitFrom, unitTo, unitInputValue = "km", "m", "1"
			handleUnitInput(&sdl.KeyboardEvent{
				Type:   sdl.KEYDOWN,
				Keysym: sdl.Keysym{Sym: sdl.K_RETURN},
			}, c)
			toolsHubRebuild(c)
			if i := toolsHubIndexOf(toolsHub.tiles, "unitconv"); i >= 0 {
				toolsHub.page.cursor = i
				toolsHub.page.follow = true
			}
			// The first conversion earns a trophy; its card and confetti would
			// cover the row being photographed. The card is a celebration, not
			// the screen: put it away so the still is the page.
			trophyDismiss()
		},
		leave: func(*Config) { unitPickCategory("length") },
	})

	steps = append(steps, shotStep{
		file:   name("textlab-cap"),
		settle: 300 * time.Millisecond,
		enter:  enterText,
		ready:  readyText,
		arrive: func(*Config) {
			tbxCloseSheet()
			textLabSetText("")
			textLabUI.nav.focus = "input"
			if err := clipboardSetText(strings.Repeat("x", textLabMaxRunes+100)); err != nil {
				logWarn("screenshot", "textlab cap: clipboard unavailable: %v", err)
			}
			textLabPaste()
		},
		leave: func(*Config) {
			if savedClipErr == nil {
				_ = clipboardSetText(savedClipboard)
			}
		},
	})
	return steps
}
