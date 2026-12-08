package main

// cursorpack_settings_test.go — the cursor pack switched the way a user
// switches it: the real Settings page is drawn, the real "Cursor pack" widget
// is clicked (the carousel's next arrow) and stepped back with the Left key,
// and the pointer is drawn and read back from pixels at each step. It also
// checks the choice survives a save and a reload, which is what a user sees
// after a restart.

import (
	"bytes"
	"image"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// settingsTestRenderer is a software renderer big enough for the Settings page,
// over a surface the test can read back.
func settingsTestRenderer(t *testing.T, w, h int32) (*sdl.Renderer, *sdl.Surface) {
	t.Helper()
	surface, err := sdl.CreateRGBSurface(0, w, h, 32, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("settings surface: %v", err)
	}
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		surface.Free()
		t.Fatalf("settings renderer: %v", err)
	}
	t.Cleanup(func() {
		_ = renderer.Destroy()
		surface.Free()
	})
	return renderer, surface
}

// openSettingsControls puts the Settings hub on the Controls section with the
// cursor pack row focused and a laid-out page, the state a user is in when they
// reach that row.
func openSettingsControls(t *testing.T, cfg *Config, renderer *sdl.Renderer) int {
	t.Helper()
	if _, ok := setHubLoadFonts(cfg); !ok {
		t.Fatal("the Settings page has no fonts to draw with")
	}
	section := setSectionIndex("controls")
	if section < 0 {
		t.Fatal("Settings has no controls section")
	}
	setHubSelectSection(cfg, section, false)
	setHubRender(renderer, cfg)
	if !setHubFocusRow(cursorPackKey, "") {
		t.Fatalf("Settings → Controls has no %q row", cursorPackKey)
	}
	// A second frame lays the list out around the newly focused row.
	setHubRender(renderer, cfg)
	row := setHub.row
	if row < 0 || row >= len(setHub.rows) || setHub.rows[row].ID != cursorPackKey {
		id := "(none)"
		if row >= 0 && row < len(setHub.rows) {
			id = setHub.rows[row].ID
		}
		t.Fatalf("the focus is on row %d of %d (%s), not %q (section %d)", row, len(setHub.rows), id, cursorPackKey, setHub.section)
	}
	if row >= len(setHub.rowParts) || setHub.rowParts[row].Next.W <= 0 {
		t.Fatalf("the pack row was not laid out: %+v", setHub.rowParts[row])
	}
	return row
}

// clickCarousel clicks one arrow of row: dir -1 is the previous arrow, +1 the
// next one, at the rectangle the page really drew.
func clickCarousel(t *testing.T, cfg *Config, row, dir int) {
	t.Helper()
	parts := setHub.rowParts[row]
	target := parts.Next
	if dir < 0 {
		target = parts.Prev
	}
	if target.W <= 0 {
		t.Fatalf("carousel arrow %d of row %d has no rectangle", dir, row)
	}
	x := target.X + target.W/2
	y := target.Y + target.H/2
	// The point really is the arrow the page drew, not the row's value well
	// (which would step the choice the same way, but it is not the widget).
	if part, hit := setCarouselHit(parts, x, y); !hit || part != dir {
		t.Fatalf("the click at %d,%d lands on part %d (hit %v), want arrow %d", x, y, part, hit, dir)
	}
	if !setHubMouse(x, y, cfg) {
		t.Fatalf("the click at %d,%d was not taken by Settings", x, y)
	}
}

// pointerOn draws the pointer exactly as the app does, on its own software
// surface, and returns the pixels.
func pointerOn(t *testing.T, s *cursorTestSurface, cfg *Config, pressed bool) *image.NRGBA {
	t.Helper()
	return s.draw(t, cfg, 60, 60, cursorHand, pressed)
}

// hasOldBlue reports whether the old hard-coded press blue appears.
func hasOldBlue(img *image.NRGBA) bool {
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if c.R == 120 && c.G == 190 && c.B == 255 {
				return true
			}
		}
	}
	return false
}

// TestCursorPackSwitchThroughSettings drives Default → Blossom → Default
// through the Settings widget itself and checks the pointer pixels at each
// step, then that the choice is on disk and a reloaded config draws the same
// artwork.
func TestCursorPackSwitchThroughSettings(t *testing.T) {
	legibleTestInitFonts(t)
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("SDL video: %v", err)
	}

	prevWrites, prevCache, prevTimer, prevPending := userConfigWritesEnabled, userConfigCache, userConfigSaveTimer, pendingUserConfig
	keepUserConfigLatest(t)
	userConfigWritesEnabled = true
	userConfigCache, userConfigSaveTimer, pendingUserConfig = nil, nil, nil
	t.Cleanup(func() {
		userConfigWritesEnabled, userConfigCache, userConfigSaveTimer, pendingUserConfig = prevWrites, prevCache, prevTimer, prevPending
	})

	oldW, oldH, oldScene, oldHub := screenWidth, screenHeight, currentSceneIndex, setHub
	t.Cleanup(func() {
		screenWidth, screenHeight, currentSceneIndex, setHub = oldW, oldH, oldScene, oldHub
	})
	screenWidth, screenHeight = 1280, 720
	cfg := &Config{Scenes: []SceneConfig{{Name: "Settings"}}}
	cfg.Variables.Custom = map[string]interface{}{}
	currentSceneIndex = 0
	setHub = setHubState{viewSection: -1, expandRow: -1}
	setHub.scene, setHub.cfg, setHub.visit = "Settings", cfg, sceneWorkContext()
	setHub.sheet.open = false

	renderer, _ := settingsTestRenderer(t, screenWidth, screenHeight)
	row := openSettingsControls(t, cfg, renderer)

	// What the page says before anything is pressed, and the pointer it draws.
	if value := setHub.views[row].value; value != "Default" {
		t.Fatalf("the pack row starts on %q, want Default", value)
	}
	pointer := newCursorTestSurface(t, 120, 120)
	defaultHover := pointerOn(t, pointer, cfg, false)
	if hasOldBlue(pointerOn(t, pointer, cfg, true)) {
		t.Fatal("the default pointer's press drew the old blue")
	}
	if n, _, _ := cursorDrawnPixels(defaultHover); n == 0 {
		t.Fatal("the default pointer drew nothing")
	}

	// Click the carousel's next arrow: Default → Blossom.
	clickCarousel(t, cfg, row, +1)
	if got := cursorStoredValue(cfg, cursorPackKey); got != cursorPackBlossom {
		t.Fatalf("after the click the stored pack is %q, want %q", got, cursorPackBlossom)
	}
	if got := cursorPackName(cfg); got != cursorPackBlossom {
		t.Fatalf("after the click the pointer's pack is %q", got)
	}
	// The page re-reads the row for the next frame.
	setHubRender(renderer, cfg)
	if value := setHub.views[row].value; value != "Blossom" {
		t.Fatalf("the pack row shows %q after the click, want Blossom", value)
	}

	// The artwork is there to draw (not the bitmap fallback the pointer keeps
	// when a frame cannot be built).
	art, known := cursorPacks[cursorPackName(cfg)]
	if !known {
		t.Fatal("the switched pack is not one the app ships")
	}
	if _, w, h, ok := cursorPackImage(art.Hover); !ok || w <= 0 || h <= 0 {
		t.Fatal("the Blossom pack's hover frame does not rasterise: the pointer would fall back to the bitmap")
	}
	if frame, ok := cursorPackFrame(art, cursorHand, false); !ok || frame != art.Hover {
		t.Fatalf("hovering with the Blossom pack picks %q, %v", frame, ok)
	}

	blossomHover := pointerOn(t, pointer, cfg, false)
	if bytes.Equal(blossomHover.Pix, defaultHover.Pix) {
		t.Fatal("the pointer still draws the default arrow after switching to Blossom")
	}
	if n, topY, topX := cursorDrawnPixels(blossomHover); n == 0 || topY != 60 || topX < 50 || topX > 70 {
		t.Fatalf("the Blossom pointer drew %d pixels with its tip at %d,%d", n, topX, topY)
	}
	blossomPress := pointerOn(t, pointer, cfg, true)
	if bytes.Equal(blossomPress.Pix, blossomHover.Pix) {
		t.Fatal("pressing drew the hover frame: the pack's click frame was not used")
	}
	if hasOldBlue(blossomPress) {
		t.Fatal("the Blossom press drew the old blue")
	}

	// The choice is written to the user config and read back by a new config,
	// exactly as a restart does.
	// saveUserConfigFile is what the app's save writes, into a temp folder
	// instead of the real one; readUserConfigFile is what a restart reads.
	saveDir := t.TempDir()
	if err := saveUserConfigFile(saveDir, userConfigFromVariables(cfg), false); err != nil {
		t.Fatalf("the switch did not reach the user config file: %v", err)
	}
	savedPath := filepath.Join(saveDir, "jukauser.json")
	reloaded, err := readUserConfigFile(savedPath)
	if err != nil {
		t.Fatalf("read the user config back: %v", err)
	}
	if got := customStringValue(reloaded.Variables.Custom, cursorPackKey); got != cursorPackBlossom {
		t.Fatalf("the saved user config says %q, want %q", got, cursorPackBlossom)
	}
	afterRestart := &Config{}
	afterRestart.Variables.Custom = reloaded.Variables.Custom
	if got := cursorPackName(afterRestart); got != cursorPackBlossom {
		t.Fatalf("a config reloaded from disk draws pack %q", got)
	}
	if again := pointerOn(t, pointer, afterRestart, false); !bytes.Equal(again.Pix, blossomHover.Pix) {
		t.Fatal("the artwork after a reload differs from the one the switch drew")
	}

	// Step back with the Left key: Blossom → Default, through the same widget.
	setHubRender(renderer, cfg)
	if !setHubFocusRow(cursorPackKey, "") {
		t.Fatal("the pack row lost its focus")
	}
	key := &sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_LEFT}}
	if !setHubKey(key, cfg) {
		t.Fatal("the Left key was not taken by Settings")
	}
	if got := cursorStoredValue(cfg, cursorPackKey); got != cursorPackDefaultName {
		t.Fatalf("after Left the stored pack is %q, want %q", got, cursorPackDefaultName)
	}
	if got := cursorPackName(cfg); got != "" {
		t.Fatalf("after Left the pointer still wears pack %q", got)
	}
	backToDefault := pointerOn(t, pointer, cfg, false)
	if !bytes.Equal(backToDefault.Pix, defaultHover.Pix) {
		t.Fatal("switching back to Default did not restore the default arrow")
	}
	if hasOldBlue(pointerOn(t, pointer, cfg, true)) {
		t.Fatal("the default pointer's press drew the old blue after switching back")
	}

	// And that way round is on disk too.
	if err := saveUserConfigFile(saveDir, userConfigFromVariables(cfg), false); err != nil {
		t.Fatalf("the switch back did not reach the user config file: %v", err)
	}
	reloaded, err = readUserConfigFile(savedPath)
	if err != nil {
		t.Fatalf("the user config could not be read back: %v", err)
	}
	if got := strings.TrimSpace(customStringValue(reloaded.Variables.Custom, cursorPackKey)); got != cursorPackDefaultName {
		t.Fatalf("the reloaded user config says %q, want %q", got, cursorPackDefaultName)
	}
	afterRestart = &Config{}
	afterRestart.Variables.Custom = reloaded.Variables.Custom
	if got := cursorPackName(afterRestart); got != "" {
		t.Fatalf("a config reloaded from disk still wears pack %q", got)
	}
	if again := pointerOn(t, pointer, afterRestart, false); !bytes.Equal(again.Pix, defaultHover.Pix) {
		t.Fatal("after a reload the pointer is not the default arrow")
	}
}
