package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// ──────────────────────────────────────────────────────────────────────
// Lock-screen image
//
// Files can hand the picture it is showing to the idle screen. The choice is a
// user setting, so it lives in jukauser.json, and the renderer treats it as
// best-effort: a photo that was deleted, unplugged or replaced falls back to the
// default idle screen instead of failing a frame.
//
// Both idle screens draw it: the starfield saver and the dock, which is the idle
// screen most devices actually show (ambientMode is on by default). The dock
// used to ignore the setting entirely, which is why a picture set from Files
// "did nothing" — the photo was saved, and the screen that appeared never
// looked for it.
//
// The picture is decoded and scaled once per version and screen size by the
// worker in saver_backdrop.go; this file owns the setting, the on-disk
// bookkeeping and the one screen-sized texture uploaded from that rendition.
// ──────────────────────────────────────────────────────────────────────

const screenlockImageKey = "screenlockImage"
const screenlockImagesKey = "screenlockImages"

// screenlockSlideInterval is how long one lock-screen picture stays before
// the next selected one takes its place.
const screenlockSlideInterval = 10 * time.Second

// screenlockRetryInterval keeps a missing or broken file from being stat'ed and
// logged on every rendered frame. The idle screen redraws continuously and the
// handheld's SD card is slow enough that per-frame I/O is visible.
const screenlockRetryInterval = 5 * time.Second

// saverLockFadeIn is how long a freshly decoded picture takes to appear. The
// worker finishes a moment after the idle screen does, and a picture that
// fades in reads as intended instead of as a pop.
const saverLockFadeIn = 600 * time.Millisecond

// ssImage is the render thread's view of the lock picture. path and stamp say
// which file version it describes; texture is the screen-sized upload of that
// version's rendition and belongs to owner.
var ssImage struct {
	path    string
	stamp   string
	texture *sdl.Texture
	owner   *sdl.Renderer
	width   int32
	height  int32
	failed  bool
	checked time.Time
	logged  string
	shownAt time.Time
	index   int
	// shown is the picture whose upload is in texture: during a change it is
	// still the old one, while path names the one being decoded.
	shown string
	// prev is the picture before shown, kept under it for the cross-fade.
	prev         *sdl.Texture
	prevW, prevH int32
	// dead are the pictures this round of the slideshow could not show.
	dead map[string]bool
}

// screenlockPathCache keeps the resolved path off the render loop. The idle
// screen asks for the picture every frame, and resolving a relative path means
// asking the OS for the working directory, which is not free on a handheld.
var screenlockPathCache struct {
	raw      string
	resolved string
}

// screenlockImagePaths returns every picture chosen for the lock screen, in the
// order they are shown. An empty list means the default idle screen.
func screenlockImagePaths(config *Config) []string {
	if config == nil || config.Variables.Custom == nil {
		return nil
	}
	var raws []string
	if v, ok := config.Variables.Custom[screenlockImagesKey]; ok {
		switch t := v.(type) {
		case []string:
			for _, p := range t {
				if s := strings.TrimSpace(p); s != "" {
					raws = append(raws, s)
				}
			}
		case []interface{}:
			for _, e := range t {
				if s, ok := e.(string); ok {
					if s := strings.TrimSpace(s); s != "" {
						raws = append(raws, s)
					}
				}
			}
		case string:
			if s := strings.TrimSpace(t); s != "" {
				raws = append(raws, s)
			}
		}
	}
	if len(raws) == 0 {
		if raw, _ := config.Variables.Custom[screenlockImageKey].(string); strings.TrimSpace(raw) != "" {
			raws = append(raws, strings.TrimSpace(raw))
		}
	}
	out := make([]string, 0, len(raws))
	seen := map[string]bool{}
	for _, raw := range raws {
		resolved := filepath.Clean(raw)
		if !filepath.IsAbs(resolved) {
			if abs, err := filepath.Abs(resolved); err == nil {
				resolved = filepath.Clean(abs)
			}
		}
		if !seen[resolved] {
			seen[resolved] = true
			out = append(out, resolved)
		}
	}
	return out
}

// screenlockImagePath returns the picture currently shown, or "" when none is
// set. With several chosen it is the first of them.
func screenlockImagePath(config *Config) string {
	paths := screenlockImagePaths(config)
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

// validateScreenlockImage checks a Files entry before it is remembered: it must
// be a picture the idle screen can actually decode, and it must exist right
// now. It returns the absolute path that gets stored, so a later
// working-directory change cannot redirect it.
func validateScreenlockImage(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("no image selected")
	}
	if !isViewableImagePath(path) {
		return "", fmt.Errorf("not an image: %s", filepath.Base(path))
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("image not found: %s", filepath.Base(path))
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a file: %s", filepath.Base(path))
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	abs = filepath.Clean(abs)
	// The header is read now, so a picture the idle screen could never show
	// is refused here with a reason rather than silently drawing nothing.
	if err := saverPicProbe(abs); err != nil {
		return "", err
	}
	return abs, nil
}

// addScreenlockImage adds path to the lock-screen pictures and saves it. A
// picture already in the list is left alone.
func addScreenlockImage(config *Config, path string) error {
	abs, err := validateScreenlockImage(path)
	if err != nil {
		return err
	}
	if config == nil {
		return fmt.Errorf("no configuration loaded")
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	paths := screenlockImagePaths(config)
	for _, p := range paths {
		if p == abs {
			return nil
		}
	}
	paths = append(paths, abs)
	config.Variables.Custom[screenlockImagesKey] = paths
	delete(config.Variables.Custom, screenlockImageKey)
	// Start decoding the new picture right away, so it is ready by the time
	// the screen goes idle.
	if stamp := screenlockStamp(abs); stamp != "" && screenWidth > 0 && screenHeight > 0 {
		saverPicRequest(saverPicKey{path: abs, stamp: stamp, w: int(screenWidth), h: int(screenHeight)})
	}
	if ssImage.path == "" || !screenlockContains(paths, ssImage.path) {
		resetScreenlockState()
		ssImage.path = paths[0]
	}
	saveUserConfigDebounced(userConfigFromVariables(config))
	return nil
}

// removeScreenlockImage takes path out of the lock-screen pictures and saves.
func removeScreenlockImage(config *Config, path string) error {
	if config == nil {
		return fmt.Errorf("no configuration loaded")
	}
	abs := filepath.Clean(path)
	if !filepath.IsAbs(abs) {
		if a, err := filepath.Abs(abs); err == nil {
			abs = filepath.Clean(a)
		}
	}
	paths := screenlockImagePaths(config)
	var kept []string
	for _, p := range paths {
		if p != abs {
			kept = append(kept, p)
		}
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	if len(kept) == 0 {
		delete(config.Variables.Custom, screenlockImagesKey)
		delete(config.Variables.Custom, screenlockImageKey)
	} else {
		config.Variables.Custom[screenlockImagesKey] = kept
		delete(config.Variables.Custom, screenlockImageKey)
	}
	resetScreenlockState()
	saveUserConfigDebounced(userConfigFromVariables(config))
	return nil
}

// setScreenlockImage keeps the old single-picture behaviour: replace the list
// with just this picture.
func setScreenlockImage(config *Config, path string) error {
	if config != nil && config.Variables.Custom != nil {
		delete(config.Variables.Custom, screenlockImagesKey)
		delete(config.Variables.Custom, screenlockImageKey)
	}
	return addScreenlockImage(config, path)
}

// clearScreenlockImage empties the lock-screen pictures.
func clearScreenlockImage(config *Config) error {
	if config == nil {
		return fmt.Errorf("no configuration loaded")
	}
	if config.Variables.Custom != nil {
		delete(config.Variables.Custom, screenlockImagesKey)
		delete(config.Variables.Custom, screenlockImageKey)
	}
	resetScreenlockState()
	saverPicForget("")
	saveUserConfigDebounced(userConfigFromVariables(config))
	return nil
}

// screenlockImageIsCurrent reports whether path is one of the pictures assigned
// to the idle screen.
func screenlockImageIsCurrent(config *Config, path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	abs = filepath.Clean(abs)
	for _, p := range screenlockImagePaths(config) {
		if p == abs {
			return true
		}
	}
	return false
}

// releaseScreenlockTexture frees the uploaded pictures but keeps what is known
// about the file — its version, a decode failure, the last check — which the
// retry and logging logic still needs. The rendition stays cached, so the next
// idle screen uploads it again without decoding.
func releaseScreenlockTexture() {
	releaseScreenlockPrev()
	if ssImage.texture != nil {
		ssImage.texture.Destroy()
	}
	ssImage.texture = nil
	ssImage.owner = nil
	ssImage.shown = ""
	ssImage.width, ssImage.height = 0, 0
	ssImage.shownAt = time.Time{}
}

// releaseScreenlockPrev frees the picture under the cross-fade.
func releaseScreenlockPrev() {
	if ssImage.prev != nil {
		ssImage.prev.Destroy()
	}
	ssImage.prev = nil
}

// resetScreenlockState forgets the cached picture and the failure memory, so
// the next draw asks the disk again.
func resetScreenlockState() {
	releaseScreenlockTexture()
	ssImage.path = ""
	ssImage.stamp = ""
	ssImage.failed = false
	ssImage.checked = time.Time{}
	ssImage.logged = ""
	ssImage.dead = nil
}

// screenlockForgetCheck makes the next look at the target ask the disk again.
func screenlockForgetCheck() {
	ssImage.stamp = ""
	ssImage.failed = false
	ssImage.checked = time.Time{}
	ssImage.logged = ""
}

// screenlockSkip marks the target as one that cannot be shown and moves the
// slideshow to the next that might be. It reports whether there is one.
func screenlockSkip(paths []string) bool {
	if len(paths) < 2 {
		return false
	}
	if ssImage.dead == nil {
		ssImage.dead = map[string]bool{}
	}
	ssImage.dead[ssImage.path] = true
	return screenlockAdvance(paths)
}

// screenlockAdvance makes the next picture not marked dead the target.
func screenlockAdvance(paths []string) bool {
	for step := 1; step <= len(paths); step++ {
		i := (ssImage.index + step) % len(paths)
		// A new round: a restored or replaced file gets another try.
		if i == 0 {
			ssImage.dead = nil
		}
		if !ssImage.dead[paths[i]] {
			ssImage.index, ssImage.path = i, paths[i]
			screenlockForgetCheck()
			return true
		}
	}
	return false
}

func screenlockContains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// screenlockStamp identifies one version of the file on disk. An empty stamp
// means the file is missing or is no longer a regular file.
func screenlockStamp(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return fmt.Sprintf("%d:%d", info.ModTime().UnixNano(), info.Size())
}

// saverLockLogOnce logs one line per file version and problem, so a picture
// that keeps failing is reported once rather than every few seconds.
func saverLockLogOnce(key, format string, args ...interface{}) {
	if ssImage.logged == key {
		return
	}
	ssImage.logged = key
	logWarn("screenlock", format, args...)
}

// screenlockTexture returns the configured picture as a screen-sized texture.
// A nil texture is the normal "use the default idle screen" answer, not an
// error: the picture is not set, is missing, cannot be decoded, or is still
// being decoded by the worker (it appears on a later frame).
func screenlockTexture(renderer *sdl.Renderer, config *Config) (*sdl.Texture, int32, int32) {
	if renderer == nil {
		return nil, 0, 0
	}
	paths := screenlockImagePaths(config)
	if len(paths) == 0 {
		if ssImage.path != "" || ssImage.texture != nil {
			resetScreenlockState()
		}
		return nil, 0, 0
	}
	if ssImage.index >= len(paths) {
		ssImage.index = 0
	}
	if ssImage.path == "" || !screenlockContains(paths, ssImage.path) {
		ssImage.index = 0
		ssImage.path = paths[0]
		resetScreenlockState()
		ssImage.path = paths[0]
	}
	if ssImage.texture != nil && ssImage.owner != renderer {
		// A texture belongs to the renderer that made it. Another renderer's
		// handle is dropped, never destroyed through this one.
		ssImage.texture, ssImage.owner, ssImage.prev = nil, nil, nil
		ssImage.shown = ""
		ssImage.width, ssImage.height = 0, 0
	}
	// Move on once the current picture has been up long enough. It stays up
	// until the next one is ready, so the default screen never shows between.
	if len(paths) > 1 && ssImage.texture != nil && ssImage.shown == ssImage.path &&
		time.Since(ssImage.shownAt) >= screenlockSlideInterval {
		screenlockAdvance(paths)
	}
	// held is what to draw while the target is not on screen.
	held := func() (*sdl.Texture, int32, int32) {
		if ssImage.texture == nil {
			return nil, 0, 0
		}
		return ssImage.texture, ssImage.width, ssImage.height
	}
	path := ssImage.path

	// The file is looked at again at most every screenlockRetryInterval: one
	// stat notices a replaced, removed or restored picture.
	now := time.Now()
	if ssImage.checked.IsZero() || now.Sub(ssImage.checked) >= screenlockRetryInterval {
		ssImage.checked = now
		stamp := screenlockStamp(path)
		if stamp == "" {
			saverLockLogOnce(path, "Screen lock image %q is unavailable", path)
			if screenlockSkip(paths) {
				return held()
			}
			releaseScreenlockTexture()
			ssImage.stamp = ""
			ssImage.failed = false
			return nil, 0, 0
		}
		if stamp != ssImage.stamp {
			// A new version: drop any failure of the old file, so restoring
			// or replacing the picture brings it back. Its upload stays on
			// screen until the new one is decoded.
			if ssImage.stamp != "" && ssImage.shown == path {
				ssImage.shown = ""
			}
			ssImage.stamp = stamp
			ssImage.failed = false
		}
	}
	if ssImage.stamp == "" || ssImage.failed {
		return held()
	}

	w, h := screenWidth, screenHeight
	if w <= 0 || h <= 0 {
		return nil, 0, 0
	}
	if ssImage.texture != nil && ssImage.shown == path && ssImage.width == w && ssImage.height == h {
		return ssImage.texture, w, h
	}

	pix, done, err := saverPicRequest(saverPicKey{path: path, stamp: ssImage.stamp, w: int(w), h: int(h)})
	if !done {
		return held()
	}
	var texture *sdl.Texture
	if err == nil {
		texture, err = saverPicTexture(renderer, pix)
	}
	if err != nil {
		// The setting is left alone, so fixing or replacing the file brings
		// the picture back on a later round or check.
		saverLockLogOnce(path+ssImage.stamp, "Screen lock image %q cannot be shown (%v)", path, err)
		if screenlockSkip(paths) {
			return held()
		}
		releaseScreenlockTexture()
		ssImage.failed = true
		return nil, 0, 0
	}
	releaseScreenlockPrev()
	ssImage.prev, ssImage.prevW, ssImage.prevH = ssImage.texture, ssImage.width, ssImage.height
	ssImage.texture, ssImage.owner, ssImage.shown = texture, renderer, path
	ssImage.width, ssImage.height = w, h
	ssImage.shownAt = now
	return texture, w, h
}

// saverBackdropFading reports whether the lock picture is still fading in, so
// the idle frame budget keeps the fade smooth instead of stepping through it.
func saverBackdropFading(now time.Time) bool {
	return ssImage.texture != nil && !ssImage.shownAt.IsZero() && now.Sub(ssImage.shownAt) < saverLockFadeIn
}

// saverLockShowing reports whether the idle screen should treat the
// lock picture as its backdrop this frame: one is set, and it is neither
// missing nor undecodable (it may still be on its way from the worker). The
// starfield and the quote stay out of a photo's way; a broken picture leaves
// them exactly as the default screen has them.
func saverLockShowing(config *Config) bool {
	if len(screenlockImagePaths(config)) == 0 {
		return false
	}
	return ssImage.texture != nil || (ssImage.path != "" && ssImage.stamp != "" && !ssImage.failed)
}

// drawScreenlockImage paints the chosen picture across the whole idle screen.
// The rendition is already cover-cropped to the screen and carries its own
// legibility scrim, so this is one copy; alpha follows the caller's fade, and a
// picture that has only just been decoded fades in on top of it. It reports
// whether a picture was drawn.
func drawScreenlockImage(renderer *sdl.Renderer, config *Config, alpha uint8) bool {
	if renderer == nil || alpha == 0 || screenWidth <= 0 || screenHeight <= 0 {
		return false
	}
	texture, w, h := screenlockTexture(renderer, config)
	if texture == nil || w <= 0 || h <= 0 {
		return false
	}
	a := saverFadeIn(ssImage.shownAt, time.Now(), saverLockFadeIn)
	if alpha < a {
		a = alpha
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	// The picture before stays under the new one until that one has faded in.
	if ssImage.prev != nil {
		if time.Since(ssImage.shownAt) < saverLockFadeIn {
			_ = ssImage.prev.SetAlphaMod(alpha)
			renderer.Copy(ssImage.prev, nil, &sdl.Rect{X: 0, Y: 0, W: ssImage.prevW, H: ssImage.prevH})
		} else {
			releaseScreenlockPrev()
		}
	}
	_ = texture.SetAlphaMod(a)
	renderer.Copy(texture, nil, &sdl.Rect{X: 0, Y: 0, W: w, H: h})
	_ = texture.SetAlphaMod(255)
	return true
}
