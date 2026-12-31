package main

// padstatus_sdl.go — SDL's half of padstatus.go.
//
// The vendored go-sdl2 predates SDL's power-level and LED calls, so the two
// numbers Quick Settings wants (a pad's charge band, and its player light) come
// through a small cgo shim rather than a newer vendor tree. Everything here is
// thin: open the device, ask, close.

/*
#cgo windows LDFLAGS: -lSDL2
#cgo linux LDFLAGS: -lSDL2
#if __has_include(<SDL2/SDL.h>)
#include <SDL2/SDL.h>
#else
#include <SDL.h>
#endif

static int padCount(void) { return SDL_NumJoysticks(); }

static int padInstanceID(int i) { return (int)SDL_JoystickGetDeviceInstanceID(i); }

static const char *padName(int i) { return SDL_JoystickNameForIndex(i); }

static int padPower(int i) {
	SDL_Joystick *j = SDL_JoystickOpen(i);
	if (j == NULL) return SDL_JOYSTICK_POWER_UNKNOWN;
	int level = SDL_JoystickCurrentPowerLevel(j);
	SDL_JoystickClose(j);
	return level;
}

static int padSetLEDAt(int i, int r, int g, int b) {
	SDL_Joystick *j = SDL_JoystickOpen(i);
	if (j == NULL) return 0;
	int ok = SDL_JoystickSetLED(j, (Uint8)r, (Uint8)g, (Uint8)b) == 0;
	SDL_JoystickClose(j);
	return ok;
}
*/
import "C"

import "github.com/veandco/go-sdl2/sdl"

// padScanRows lists the connected pads with SDL's charge band. It is called
// when the panel opens, not per frame: opening and closing a device to ask its
// power level is not something the render thread does.
func padScanRows() []padScanRow {
	n := int(C.padCount())
	if n <= 0 {
		return nil
	}
	out := make([]padScanRow, 0, n)
	for i := 0; i < n; i++ {
		name := ""
		if c := C.padName(C.int(i)); c != nil {
			name = C.GoString(c)
		}
		out = append(out, padScanRow{
			Index: i,
			ID:    sdl.JoystickID(C.padInstanceID(C.int(i))),
			Name:  name,
			Level: int(C.padPower(C.int(i))),
		})
	}
	return out
}

// padSetPlayerLED sets a pad's light to its player's colour where the pad has
// one; a pad without one, or a driver that refuses, says so and nothing else
// happens. Retuning is cheap because it runs once per panel open, not per
// frame.
func padSetPlayerLED(index, player int) bool {
	if index < 0 || player < 0 {
		return false
	}
	c := hotseatColor(player)
	return C.padSetLEDAt(C.int(index), C.int(c.R), C.int(c.G), C.int(c.B)) != 0
}
