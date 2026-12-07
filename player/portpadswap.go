package main

// portpadswap.go — handing a launched port or OldBits game the A/B (and X/Y)
// mapping JukaHub's own menus use.
//
// The TrimUI firmware reports the shell's face buttons mirrored: the button
// printed A (right) arrives as SDL's B, and the printed B (bottom) as SDL's A.
// JukaHub corrects that once, at the event entry (core.go's applyButtonSwap),
// so its own screens are right — but a port or an OldBits game is a separate
// program reading the pad itself, and it sees the raw mapping: the game asks
// for A and the other button answers.
//
// SDL2 lets the parent state the mapping: SDL_GAMECONTROLLERCONFIG overrides
// the built-in database for the pads it names. So a launch gets every connected
// pad's own mapping with its face buttons swapped, exactly when JukaHub swaps
// them for its menus. A program that reads /dev/input itself, or does not use
// SDL2, keeps its own mapping — there is no way to rewrite that from here.
//
// The swap is its own inverse, so the same function also says what a pad
// reports when the setting is off (nothing is exported then).

import (
	"runtime"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// portPadSwapEnv returns SDL_GAMECONTROLLERCONFIG for a launch, when this
// shell's A/B or X/Y swap is on — or when the port script being launched has a
// mapping of its own (gameoptions.go's swap_ab / swap_xy, written by the
// in-game menu's Buttons card, gamemenu_controls.go): that port's pair wins
// over the shell's switches, so one mixed-up port is fixed without changing
// every other one. script "" asks for the shell's own. Main thread (it asks
// SDL for the pads).
func portPadSwapEnv(config *Config, script string) []string {
	if config == nil || runtime.GOOS != "linux" {
		return nil
	}
	swapAB, swapXY := effectiveFaceSwapAB(config), effectiveFaceSwapXY(config)
	if strings.TrimSpace(script) != "" {
		swapAB, swapXY = gamePadSwapFor(gameOptionsFor(script), swapAB, swapXY)
	}
	if !swapAB && !swapXY {
		return nil
	}
	pads := make([]string, 0, 2)
	for i := 0; i < sdl.NumJoysticks(); i++ {
		if mapping := strings.TrimSpace(sdl.GameControllerMappingForDeviceIndex(i)); mapping != "" {
			pads = append(pads, mapping)
		}
	}
	return portPadSwapEnvFor(runtime.GOOS, swapAB, swapXY, pads)
}

// effectiveFaceSwapAB reports how JukaHub's own screens end up: the app-wide
// swap (applyButtonSwap) and Accessibility's layout (a11yRemapEvent) both
// rewrite the same press, so two swaps cancel out. A launched game must be
// handed this, not one of the two settings.
func effectiveFaceSwapAB(config *Config) bool {
	return abButtonsSwapped(config) != a11y.swapAB
}

// effectiveFaceSwapXY is effectiveFaceSwapAB for X and Y.
func effectiveFaceSwapXY(config *Config) bool {
	return xyButtonsSwapped(config) != a11y.swapXY
}

// portPadSwapEnvFor is the pure form, so the policy is testable on any host:
// pads are the SDL mapping lines of the connected controllers.
func portPadSwapEnvFor(goos string, swapAB, swapXY bool, pads []string) []string {
	if goos != "linux" || (!swapAB && !swapXY) {
		return nil
	}
	lines := make([]string, 0, len(pads))
	for _, pad := range pads {
		pad = strings.TrimSpace(pad)
		if pad == "" {
			continue
		}
		lines = append(lines, swapPadMappingFaceButtons(pad, swapAB, swapXY))
	}
	if len(lines) == 0 {
		return nil
	}
	return []string{"SDL_GAMECONTROLLERCONFIG=" + strings.Join(lines, "\n")}
}

// swapPadMappingFaceButtons swaps the a/b (and x/y) bindings in one SDL game
// controller mapping line and leaves every other binding, the GUID and the
// name as they are. "a:b0,b:b1" becomes "a:b1,b:b0"; a pad that binds only one
// of the pair is left alone, so a half-mapped pad is never broken.
func swapPadMappingFaceButtons(line string, swapAB, swapXY bool) string {
	fields := strings.Split(line, ",")
	values := map[string]int{} // "a" → index in fields
	for i, f := range fields {
		key, _, ok := strings.Cut(f, ":")
		if !ok || key == "" {
			continue
		}
		switch key {
		case "a", "b", "x", "y":
			values[key] = i
		}
	}
	swap := func(first, second string) {
		i, okFirst := values[first]
		j, okSecond := values[second]
		if !okFirst || !okSecond {
			return
		}
		_, vi, _ := strings.Cut(fields[i], ":")
		_, vj, _ := strings.Cut(fields[j], ":")
		if strings.TrimSpace(vi) == "" || strings.TrimSpace(vj) == "" || vi == vj {
			return
		}
		fields[i] = first + ":" + vj
		fields[j] = second + ":" + vi
	}
	if swapAB {
		swap("a", "b")
	}
	if swapXY {
		swap("x", "y")
	}
	return strings.Join(fields, ",")
}
