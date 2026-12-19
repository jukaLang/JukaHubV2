//go:build windows

package main

// audiohotplug_windows.go — reading the default Windows playback output.
//
// SDL posts an audio device event when an endpoint appears or disappears, but
// not when Windows merely moves the default output to another endpoint that
// was already there. Polling SDL's default-device lookup catches that move.

/*
#cgo windows LDFLAGS: -lSDL2
#include <stdlib.h>
#if __has_include(<SDL2/SDL.h>)
#include <SDL2/SDL.h>
#else
#include <SDL.h>
#endif

static char *jhDefaultAudioName(void) {
	SDL_AudioSpec spec;
	char *name = NULL;
	SDL_zero(spec);
	if (SDL_GetDefaultAudioInfo(&name, &spec, 0) != 0)
		return NULL;
	return name;
}

static void jhFreeDefaultAudioName(char *name) {
	SDL_free(name);
}
*/
import "C"

// sdlDefaultAudioName returns the friendly name of Windows' default playback
// device, or "" when it cannot be read.
func sdlDefaultAudioName() string {
	name := C.jhDefaultAudioName()
	if name == nil {
		return ""
	}
	defer C.jhFreeDefaultAudioName(name)
	return C.GoString(name)
}
