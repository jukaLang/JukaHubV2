package main

// boxartaccent.go — a focused game's box art as an accent in the Games
// library (ROADMAP_LOG.md, ZyperOS). When the focused console has no accent
// of its own (consoleaccents.go), the library takes the dominant colour of
// the focused game's cover, decoded off the render thread with the same cover
// reader the library uses, and the existing accent easing blends to it. A
// theme file can turn this off with "boxArtAccents": false.

import (
	"context"
	"strings"
	"sync"

	"github.com/veandco/go-sdl2/sdl"
)

// boxArtAccentCacheMax bounds the remembered cover colours; past it the
// cache starts again rather than grow without limit.
const boxArtAccentCacheMax = 512

// boxArtAccentStore remembers decoded cover colours so moving back over a
// game costs no second decode. Failed paths are remembered too, so a cover
// that is unreadable is not retried every frame.
type boxArtAccentStore struct {
	mu      sync.Mutex
	colours map[string]sdl.Color
	pending map[string]bool
	failed  map[string]bool
}

var boxArtAccentCache = boxArtAccentStore{
	colours: map[string]sdl.Color{},
	pending: map[string]bool{},
	failed:  map[string]bool{},
}

// boxArtAccentReset forgets every decoded colour, pending decode and failed
// path.
func boxArtAccentReset() {
	c := &boxArtAccentCache
	c.mu.Lock()
	c.colours = map[string]sdl.Color{}
	c.pending = map[string]bool{}
	c.failed = map[string]bool{}
	c.mu.Unlock()
}

// boxArtAccentFor returns the cached dominant colour of the cover at path.
// The first call for a path starts one background decode and reports false;
// when that decode lands it posts a frame burst so the library eases to it.
func boxArtAccentFor(path string) (sdl.Color, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return sdl.Color{}, false
	}
	c := &boxArtAccentCache
	c.mu.Lock()
	if col, ok := c.colours[path]; ok {
		c.mu.Unlock()
		return col, true
	}
	if c.failed[path] || c.pending[path] || !regularFile(path) {
		c.mu.Unlock()
		return sdl.Color{}, false
	}
	c.pending[path] = true
	c.mu.Unlock()

	go func() {
		var col sdl.Color
		ok := false
		if img, err := decodeLibraryArt(path, context.Background()); err == nil {
			col, ok = dominantImageColour(img)
		}
		c.mu.Lock()
		delete(c.pending, path)
		if ok {
			if len(c.colours) >= boxArtAccentCacheMax {
				c.colours = map[string]sdl.Color{}
			}
			c.colours[path] = col
		} else {
			c.failed[path] = true
		}
		c.mu.Unlock()
		if ok {
			tbxPost(requestFrameBurst)
		}
	}()
	return sdl.Color{}, false
}
