package main

// sdlaudio_safe.go — opening SDL audio devices without passing a Go
// sdl.AudioSpec to cgo.
//
// go-sdl2's OpenAudioDevice passes a pointer to the caller's sdl.AudioSpec
// straight to C. That struct has pointer-shaped fields (the SDL callback and
// user data), so on newer Go runtimes the cgo pointer check can panic with
// "argument of cgo function has Go pointer to unpinned Go pointer", even when
// those fields are nil. Here C builds and owns both SDL_AudioSpec structs,
// with callback and user data zeroed, and only plain numbers and scalars cross
// the boundary.

/*
#include <stdlib.h>
#cgo windows LDFLAGS: -lSDL2
#cgo linux LDFLAGS: -lSDL2
#if __has_include(<SDL2/SDL.h>)
#include <SDL2/SDL.h>
#else
#include <SDL.h>
#endif

static unsigned int jhOpenAudioDevice(const char *name, int capture,
		int freq, unsigned short format, unsigned char channels, unsigned short samples,
		int allowed,
		int *oFreq, unsigned short *oFormat, unsigned char *oChannels,
		unsigned char *oSilence, unsigned short *oSamples, unsigned int *oSize) {
	SDL_AudioSpec want;
	SDL_AudioSpec have;
	SDL_zero(want);
	SDL_zero(have);
	want.freq = freq;
	want.format = format;
	want.channels = channels;
	want.samples = samples;
	SDL_AudioDeviceID id = SDL_OpenAudioDevice(name, capture, &want, &have, allowed);
	if (id == 0)
		return 0;
	if (oFreq) *oFreq = have.freq;
	if (oFormat) *oFormat = have.format;
	if (oChannels) *oChannels = have.channels;
	if (oSilence) *oSilence = have.silence;
	if (oSamples) *oSamples = have.samples;
	if (oSize) *oSize = have.size;
	return (unsigned int)id;
}
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

// sdlOpenAudioDeviceSafe opens a playback or capture device through C-owned
// SDL_AudioSpec structs. An empty name or a nil spec is handled without
// passing Go pointers to C. Obtained may be nil.
func sdlOpenAudioDeviceSafe(name string, capture bool, desired, obtained *sdl.AudioSpec, allowed int) (sdl.AudioDeviceID, error) {
	if desired == nil {
		return 0, errors.New("no audio spec")
	}
	var cname *C.char
	if name != "" {
		cname = C.CString(name)
		defer C.free(unsafe.Pointer(cname))
	}
	var oFreq C.int
	var oFormat, oSamples C.ushort
	var oChannels, oSilence C.uchar
	var oSize C.uint
	capFlag := C.int(0)
	if capture {
		capFlag = 1
	}
	id := C.jhOpenAudioDevice(cname, capFlag,
		C.int(desired.Freq), C.ushort(desired.Format), C.uchar(desired.Channels), C.ushort(desired.Samples),
		C.int(allowed),
		&oFreq, &oFormat, &oChannels, &oSilence, &oSamples, &oSize)
	if id == 0 {
		err := sdl.GetError()
		if err == nil {
			err = errors.New("SDL opened no device")
		}
		return 0, err
	}
	if obtained != nil {
		*obtained = sdl.AudioSpec{
			Freq:     int32(oFreq),
			Format:   sdl.AudioFormat(oFormat),
			Channels: uint8(oChannels),
			Silence:  uint8(oSilence),
			Samples:  uint16(oSamples),
			Size:     uint32(oSize),
		}
	}
	return sdl.AudioDeviceID(id), nil
}
