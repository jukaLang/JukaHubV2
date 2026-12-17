package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// ── Helpers ──────────────────────────────────────────────────────────────

// jlxTestPanel lays the desktop out for one device until the test ends: the
// canvas, the panel's diagonal in inches (0: a PC window), whether it is a
// handheld's own screen and whether its pad has sticks. Without it a test
// would be laid out for whatever machine runs it, and a Linux runner counts as
// a handheld. The battery, the remap, the sticks and a held D-pad are pinned
// the same way, so nothing the test machine has leaks in.
func jlxTestPanel(t *testing.T, w, h int32, inch float64, handheld, sticks bool) {
	t.Helper()
	oldW, oldH := screenWidth, screenHeight
	oldPanel, oldSticks, oldBattery, oldWiFi := jlxPanelHW, jlxSticksHW, jlxBatteryNow, jlxTrayHasWiFi
	oldRemap, oldStick, oldHeld := jlxRemapPad, jlxStickNow, padRepeatHeldDirection
	oldKeyboard := hintKeyboardNow.Load()
	screenWidth, screenHeight = w, h
	jlxPanelHW = func() (int32, int32, float64, bool) { return w, h, inch, handheld }
	jlxSticksHW = func() bool { return sticks }
	jlxBatteryNow = func() (int, bool) { return 80, false }
	jlxTrayHasWiFi = func() bool { return handheld }
	jlxRemapPad = func(*sdl.ControllerButtonEvent) bool { return false }
	jlxStickNow = func(*Config, int) (float64, float64) { return 0, 0 }
	padRepeatHeldDirection = func() (int, int) { return 0, 0 }
	hintKeyboardNow.Store(false)
	jlxMetricsReset()
	t.Cleanup(func() {
		screenWidth, screenHeight = oldW, oldH
		jlxPanelHW, jlxSticksHW, jlxBatteryNow, jlxTrayHasWiFi = oldPanel, oldSticks, oldBattery, oldWiFi
		jlxRemapPad, jlxStickNow, padRepeatHeldDirection = oldRemap, oldStick, oldHeld
		hintKeyboardNow.Store(oldKeyboard)
		jlxMetricsReset()
	})
}

// jlxTestDesktop gives a test an empty 1280x720 desktop in a PC window, where
// windows float, and puts the shell back afterwards.
func jlxTestDesktop(t *testing.T) {
	t.Helper()
	jlxTestPanel(t, 1280, 720, 0, false, true)
	oldUI, oldCursor := jlx, vcursor
	jlx = jlxUI{active: true, screen: jlxScreenDesktop, state: jlxState{Taskbar: "bottom"}, paths: jlxPathsFor(t.TempDir())}
	jlxNc.reset()
	jlxNotifyLive.Store(true)
	t.Cleanup(func() {
		jlxWinCloseAll()
		jlxNotifyLive.Store(false)
		jlxNc.reset()
		jlx, vcursor = oldUI, oldCursor
	})
}

// jlxTestUser signs a user in on the test desktop, with a folder of their own.
func jlxTestUser(t *testing.T, id, name string) string {
	t.Helper()
	if err := jlx.paths.ensure(); err != nil {
		t.Fatal(err)
	}
	jlx.users = append(jlx.users, jlxUser{ID: id, Name: name, LoginKind: "none", Theme: "dark"})
	jlx.current, jlx.winUser = len(jlx.users)-1, id
	return jlxUserHome(jlx.paths, id)
}

// jlxTestTap presses and lets go of pad buttons, one after the other.
func jlxTestTap(cfg *Config, buttons ...uint8) {
	for _, b := range buttons {
		jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: b, State: sdl.PRESSED}, cfg)
		jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: b, State: sdl.RELEASED}, cfg)
	}
}

// jlxTestTrigger moves L2 (left) or R2 to a value, as its axis event does.
func jlxTestTrigger(right bool, value int16) {
	axis := uint8(sdl.CONTROLLER_AXIS_TRIGGERLEFT)
	if right {
		axis = sdl.CONTROLLER_AXIS_TRIGGERRIGHT
	}
	jlxAxis(&sdl.ControllerAxisEvent{Type: sdl.CONTROLLERAXISMOTION, Axis: axis, Value: value})
}

// jlxTestTextSize draws at one accessibility text size until the test ends.
func jlxTestTextSize(t *testing.T, scale float64) {
	t.Helper()
	old := a11y.fontScale
	a11y.fontScale = scale
	a11yRefreshFonts()
	jlxMetricsReset()
	t.Cleanup(func() {
		a11y.fontScale = old
		a11yRefreshFonts()
		jlxMetricsReset()
	})
}

// jlxTestRig is a desktop with a renderer under it. A test presses pad
// buttons and the rig draws a frame after each, the way the main loop does,
// so the controls on screen are the ones the next press acts on.
type jlxTestRig struct {
	t       *testing.T
	r       *sdl.Renderer
	surface *sdl.Surface
	cfg     *Config
	// png writes the frame on screen to a file (real SDL only).
	png func(path string)
}

func newJlxTestRig(t *testing.T, w, h int32, inch float64, handheld, sticks bool) *jlxTestRig {
	t.Helper()
	legibleTestInitFonts(t)
	surf := newCursorTestSurface(t, w, h)
	if surf == nil || surf.renderer == nil {
		t.Fatal("no software renderer")
	}
	jlxTestPanel(t, w, h, inch, handheld, sticks)
	oldApp, oldUI, oldCursor := appConfig, jlx, vcursor
	appConfig = &Config{}
	jlx = jlxUI{active: true, screen: jlxScreenDesktop, state: jlxState{Taskbar: "bottom"}, paths: jlxPathsFor(t.TempDir())}
	if err := jlx.paths.ensure(); err != nil {
		t.Fatal(err)
	}
	jlxNc.reset()
	jlxNotifyLive.Store(true)
	jlxPointerHide()
	t.Cleanup(func() {
		jlxWinCloseAll()
		// Free this test's wallpaper and gallery textures before the software
		// renderer goes away: SDL can give the next test's renderer the same
		// address, and a cached texture would then look current but be dead.
		jlxWallpaperRelease()
		jlxNotifyLive.Store(false)
		jlxNc.reset()
		// A scan jlxRefreshApps started keeps running after the test. Do not
		// roll its generation back, or a later test can hand it the same
		// number and let that stale scan overwrite the newer app list.
		jlxExtMu().Lock()
		if jlx.externalGen > oldUI.externalGen {
			oldUI.externalGen = jlx.externalGen
		}
		oldUI.externalPending = false
		jlxExtMu().Unlock()
		appConfig, jlx, vcursor = oldApp, oldUI, oldCursor
	})
	g := &jlxTestRig{t: t, r: surf.renderer, surface: surf.surface, cfg: appConfig}
	g.png = func(path string) { jlxTestSavePNG(t, surf.surface, path) }
	return g
}

// jlxTestSurfaceImage copies a software renderer's surface into an image.
func jlxTestSurfaceImage(t *testing.T, surface *sdl.Surface) *image.NRGBA {
	t.Helper()
	conv, err := surface.ConvertFormat(sdl.PIXELFORMAT_ABGR8888, 0)
	if err != nil || conv == nil {
		t.Fatalf("convert: %v", err)
	}
	defer conv.Free()
	w, h, pitch := int(conv.W), int(conv.H), int(conv.Pitch)
	src := conv.Pixels()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for row := 0; row < h; row++ {
		copy(img.Pix[row*img.Stride:row*img.Stride+w*4], src[row*pitch:row*pitch+w*4])
	}
	// The surface has no alpha of its own: every pixel is opaque.
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img
}

// pixel reads one rendered pixel from the software surface.
func (g *jlxTestRig) pixel(x, y int32) sdl.Color {
	g.t.Helper()
	img := jlxTestSurfaceImage(g.t, g.surface)
	b := img.Bounds()
	if x < 0 || y < 0 || int(x) >= b.Dx() || int(y) >= b.Dy() {
		g.t.Fatalf("pixel %d,%d is outside the %dx%d surface", x, y, b.Dx(), b.Dy())
	}
	i := img.PixOffset(int(x), int(y))
	return sdl.Color{R: img.Pix[i], G: img.Pix[i+1], B: img.Pix[i+2], A: img.Pix[i+3]}
}

// jlxTestSavePNG writes a software renderer's surface to a PNG file.
func jlxTestSavePNG(t *testing.T, surface *sdl.Surface, path string) {
	t.Helper()
	img := jlxTestSurfaceImage(t, surface)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
}

// frame draws one frame.
func (g *jlxTestRig) frame() {
	g.t.Helper()
	_ = g.r.SetDrawColor(0, 0, 0, 255)
	_ = g.r.Clear()
	jlxRender(g.r, g.cfg)
	g.r.Present()
}

// press presses and lets go of pad buttons, one after the other, and draws a
// frame after each. A press the desktop does not take fails the test.
func (g *jlxTestRig) press(buttons ...uint8) {
	g.t.Helper()
	for _, b := range buttons {
		if !jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: b, State: sdl.PRESSED}, g.cfg) {
			g.t.Fatalf("the desktop did not take pad button %d", b)
		}
		jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: b, State: sdl.RELEASED}, g.cfg)
		g.frame()
	}
}

// walk takes the focus to a control with the D-pad alone. It finds the
// shortest way the focus can travel there by trying the moves on the frame
// that is on screen, then presses that way for real. A control the D-pad
// cannot reach fails the test: that is what "no stick needed" means.
func (g *jlxTestRig) walk(id string) {
	g.t.Helper()
	g.frame()
	start, startNav := jlx.focusID, jlx.navFocus
	if start == id {
		return
	}
	type hop struct {
		from   string
		button uint8
	}
	dirs := []struct {
		button uint8
		dx, dy int32
	}{
		{button: sdl.CONTROLLER_BUTTON_DPAD_UP, dx: 0, dy: -1},
		{button: sdl.CONTROLLER_BUTTON_DPAD_DOWN, dx: 0, dy: 1},
		{button: sdl.CONTROLLER_BUTTON_DPAD_LEFT, dx: -1, dy: 0},
		{button: sdl.CONTROLLER_BUTTON_DPAD_RIGHT, dx: 1, dy: 0},
	}
	scope := jlxNavScope()
	came := map[string]hop{start: {}}
	queue := []string{start}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if at == id {
			break
		}
		for _, d := range dirs {
			jlx.focusID = at
			if !jlxMoveFocusIn(d.dx, d.dy, scope) {
				continue
			}
			next := jlx.focusID
			if _, seen := came[next]; !seen {
				came[next] = hop{from: at, button: d.button}
				queue = append(queue, next)
			}
		}
	}
	jlx.focusID, jlx.navFocus = start, startNav
	if _, ok := came[id]; !ok {
		g.t.Fatalf("the D-pad cannot reach %q from %q", id, start)
	}
	var path []uint8
	for at := id; at != start; at = came[at].from {
		path = append([]uint8{came[at].button}, path...)
	}
	g.press(path...)
	if jlx.focusID != id {
		g.t.Fatalf("the D-pad went to %q, not to %q", jlx.focusID, id)
	}
}

// key takes the on-screen keyboard's highlight to the key with a label and
// presses it: the D-pad to walk there, A to press.
func (g *jlxTestRig) key(label string) {
	g.t.Helper()
	rows := jlxKbRowsNow()
	wantRow, wantCol := -1, -1
	for r, row := range rows {
		for c, k := range row {
			if k.label == label && wantRow < 0 {
				wantRow, wantCol = r, c
			}
		}
	}
	if wantRow < 0 {
		g.t.Fatalf("the keyboard has no %q key", label)
	}
	for n := 0; n <= len(rows); n++ {
		r, _, ok := jlxKbFocus()
		if !ok {
			g.t.Fatalf("the keyboard's highlight is on %q", jlx.focusID)
		}
		if r == wantRow {
			break
		}
		if r < wantRow {
			g.press(sdl.CONTROLLER_BUTTON_DPAD_DOWN)
		} else {
			g.press(sdl.CONTROLLER_BUTTON_DPAD_UP)
		}
	}
	for n := 0; n <= len(rows[wantRow]); n++ {
		_, c, _ := jlxKbFocus()
		if c == wantCol {
			break
		}
		if c < wantCol {
			g.press(sdl.CONTROLLER_BUTTON_DPAD_RIGHT)
		} else {
			g.press(sdl.CONTROLLER_BUTTON_DPAD_LEFT)
		}
	}
	if want := fmt.Sprintf("kbk:%d:%d", wantRow, wantCol); jlx.focusID != want {
		g.t.Fatalf("the highlight is on %q, the %q key is %q", jlx.focusID, label, want)
	}
	g.press(sdl.CONTROLLER_BUTTON_A)
}

// typeText types text on the on-screen keyboard, a key at a time.
func (g *jlxTestRig) typeText(text string) {
	g.t.Helper()
	for _, r := range text {
		g.key(string(r))
	}
}

// menuRow is the id of the open menu's row with a label.
func (g *jlxTestRig) menuRow(label string) string {
	g.t.Helper()
	if !jlx.menu.open {
		g.t.Fatalf("no menu is open to choose %q from", label)
	}
	for i, item := range jlx.menu.items {
		if item.label == label {
			return fmt.Sprintf("menu:%d", i)
		}
	}
	g.t.Fatalf("the menu has no %q row", label)
	return ""
}

// ── Accounts, files on disk and apps ─────────────────────────────────────

func TestJukaLinuxEmailRules(t *testing.T) {
	good := []string{
		"stepan@jukalang.com",
		"a.b_c@jukalang.com",
		"PLAYER@JUKALANG.COM",
	}
	for _, email := range good {
		if !jlxEmailOK(email) {
			t.Errorf("jlxEmailOK(%q) = false, want true", email)
		}
	}
	bad := []string{
		"", "stepan", "stepan@example.com", "@jukalang.com", "stepan@",
		"step an@jukalang.com", "a@jukalang.com.evil", "a@jukalang.com\n",
		// A new account takes JukaLang's domain and no other.
	}
	for _, email := range bad {
		if jlxEmailOK(email) {
			t.Errorf("jlxEmailOK(%q) = true, want false", email)
		}
	}
}

func TestJukaLinuxNameFromEmail(t *testing.T) {
	cases := map[string]string{
		"stepan@jukalang.com":      "Stepan",
		"little.jane@jukalang.com": "Little Jane",
		"x_y@jukalang.com":         "X Y",
		"@jukalang.com":            "JukaLinux user",
	}
	for email, want := range cases {
		if got := jlxEmailName(email); got != want {
			t.Errorf("jlxEmailName(%q) = %q, want %q", email, got, want)
		}
	}
}

func TestJukaLinuxSecretsAreSaltedAndChecked(t *testing.T) {
	salt, err := jlxNewSalt()
	if err != nil {
		t.Fatal(err)
	}
	hash := jlxHashSecret("correct horse battery staple", salt, 300)
	if !jlxCheckSecret("correct horse battery staple", salt, hash, 300) {
		t.Fatal("the right secret did not verify")
	}
	if jlxCheckSecret("wrong", salt, hash, 300) {
		t.Fatal("a wrong secret verified")
	}
	if hash == jlxHashSecret("correct horse battery staple", salt, 301) {
		t.Fatal("the iteration count did not change the hash")
	}
}

func TestJukaLinuxUsersRoundTripWithoutPlaintext(t *testing.T) {
	p := jlxPathsFor(t.TempDir())
	if err := p.ensure(); err != nil {
		t.Fatal(err)
	}
	salt, _ := jlxNewSalt()
	loginSalt, _ := jlxNewSalt()
	u := jlxUser{
		ID:          "u1",
		Name:        "Stepan",
		Email:       "stepan@jukalang.com",
		AccountSalt: salt,
		AccountHash: jlxHashSecret("account-password", salt, 500),
		AccountIter: 500,
		LoginKind:   "pattern",
		LoginSalt:   loginSalt,
		LoginHash:   jlxHashSecret(jlxLoginDigest("pattern", "0-1-2-5"), loginSalt, 500),
		LoginIter:   500,
		Theme:       "dark",
		Created:     123,
	}
	if err := jlxWriteUsers(p, []jlxUser{u}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p.Users)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "account-password") || strings.Contains(string(data), "0-1-2-5") {
		t.Fatalf("users.txt contains a plaintext secret:\n%s", data)
	}
	users, err := jlxLoadUsers(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 || users[0].ID != "u1" || users[0].LoginKind != "pattern" {
		t.Fatalf("round trip = %+v", users)
	}
	if !jlxVerifyLogin(users[0], "0-1-2-5") {
		t.Fatal("the stored pattern did not verify")
	}
	if jlxVerifyLogin(users[0], "0-1-2-6") {
		t.Fatal("a wrong pattern verified")
	}
}

func TestJukaLinuxStateRoundTrip(t *testing.T) {
	p := jlxPathsFor(t.TempDir())
	st := jlxState{SetupDone: true, Current: "u2", Boot: true, Mode: jlxModeEvergreen, Taskbar: "left", Collapsed: true, SeenStore: true, Pins: "files,scene:Browser", Maximize: "half"}
	if err := jlxWriteState(p, st); err != nil {
		t.Fatal(err)
	}
	got, err := jlxLoadState(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != st {
		t.Fatalf("state round trip = %+v, want %+v", got, st)
	}
}

func TestJukaLinuxLoginSubmitAllMethods(t *testing.T) {
	jlxTestDesktop(t)
	p := jlx.paths
	if err := p.ensure(); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		kind, secret, entry string
		pattern             []int
		buttons             []string
	}{
		{kind: "pin", secret: "1234", entry: "1234"},
		{kind: "password", secret: "open-sesame", entry: "open-sesame"},
		{kind: "pattern", secret: "0-1-4-7", pattern: []int{0, 1, 4, 7}},
		{kind: "buttons", secret: "A,B,X", buttons: []string{"A", "B", "X"}},
		{kind: "none"},
	}
	for _, tc := range cases {
		salt, _ := jlxNewSalt()
		u := jlxUser{ID: "u1", Name: "Stepan", LoginKind: tc.kind, LoginSalt: salt, LoginIter: 500}
		if tc.kind != "none" {
			u.LoginHash = jlxHashSecret(jlxLoginDigest(tc.kind, tc.secret), salt, 500)
		}
		jlx.paths = p
		jlx.users = []jlxUser{u}
		jlx.current = 0
		jlx.state = jlxState{SetupDone: true, Current: "u1", Taskbar: "bottom"}
		jlx.screen = jlxScreenLogin
		jlx.login = jlxLogin{userIndex: 0, entry: tc.entry, pattern: tc.pattern, buttons: tc.buttons}
		jlxLoginSubmit(&Config{})
		if jlx.screen != jlxScreenDesktop {
			t.Fatalf("%s login did not reach the desktop (err=%q)", tc.kind, jlx.login.err)
		}
	}
}

func TestJukaLinuxWrongLoginKeepsError(t *testing.T) {
	jlxTestDesktop(t)
	salt, _ := jlxNewSalt()
	jlx.users = []jlxUser{{
		ID: "u1", Name: "Stepan", Email: "stepan@jukalang.com",
		LoginKind: "pin", LoginSalt: salt,
		LoginHash: jlxHashSecret(jlxLoginDigest("pin", "1234"), salt, 500), LoginIter: 500,
	}}
	jlx.current = 0
	jlx.screen = jlxScreenLogin
	jlx.login = jlxLogin{userIndex: 0, entry: "9999"}
	jlx.login.err = ""
	jlxLoginSubmit(&Config{})
	if jlx.login.err == "" {
		t.Fatal("a wrong PIN cleared its error before the frame could show it")
	}
	if jlx.login.entry != "" {
		t.Fatalf("the wrong PIN was left in the field: %q", jlx.login.entry)
	}
}

func TestJukaLinuxAppInstallAndValidation(t *testing.T) {
	p := jlxPathsFor(t.TempDir())
	if err := p.ensure(); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(p.Store, "hello.jlx")
	body := `{"name":"Hello","version":"1.0","description":"A test app","icon":"edit","scene":"Notes"}`
	if err := os.WriteFile(src, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	app, err := jlxInstallApp(p, src)
	if err != nil {
		t.Fatal(err)
	}
	if app.Path != filepath.Join(p.Apps, "hello.jlx") {
		t.Fatalf("installed path = %q", app.Path)
	}
	if _, err := os.Stat(app.Path); err != nil {
		t.Fatalf("installed file: %v", err)
	}
	list := jlxInstalledApps(p)
	if len(list) != 1 || list[0].Name != "Hello" || list[0].Scene != "Notes" {
		t.Fatalf("installed list = %+v", list)
	}

	runner := filepath.Join(p.Store, "run.sh")
	if err := os.WriteFile(runner, []byte("#!/bin/sh\necho hi\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	execSrc := filepath.Join(p.Store, "runner.jlx")
	if err := os.WriteFile(execSrc, []byte(`{"name":"Runner","exec":"run.sh"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := jlxInstallApp(p, execSrc); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.Apps, "run.sh")); err != nil {
		t.Fatalf("the companion program was not installed: %v", err)
	}
	if _, err := jlxParseAppFile(filepath.Join(p.Apps, "runner.jlx")); err != nil {
		t.Fatalf("the installed manifest no longer parses: %v", err)
	}

	if err := os.MkdirAll(filepath.Join(p.Store, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Store, "bin", "tool.sh"), []byte("#!/bin/sh\necho nested\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(p.Store, "nested.jlx")
	if err := os.WriteFile(nested, []byte(`{"name":"Nested","exec":"bin/tool.sh"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := jlxInstallApp(p, nested); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.Apps, "bin", "tool.sh")); err != nil {
		t.Fatalf("the nested program was not installed: %v", err)
	}
	installed, err := jlxParseAppFile(filepath.Join(p.Apps, "nested.jlx"))
	if err != nil {
		t.Fatalf("the nested manifest no longer parses: %v", err)
	}
	if !installed.RelativeExec || installed.Exec != filepath.Join(p.Apps, "bin", "tool.sh") {
		t.Fatalf("nested exec resolved to %q (relative=%v)", installed.Exec, installed.RelativeExec)
	}

	// .jlx is the only app file. The Store does not offer a text file, and
	// Files does not take one for an app.
	if err := os.WriteFile(filepath.Join(p.Store, "old.txt"), []byte(`{"name":"Old","scene":"Notes"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	offered := jlxStoreApps(p)
	if len(offered) != 3 {
		t.Fatalf("the Store offers %d apps, want the three .jlx files: %+v", len(offered), offered)
	}
	for _, o := range offered {
		if !strings.HasSuffix(o.Path, ".jlx") {
			t.Fatalf("the Store offers %q", o.Path)
		}
	}
	if jlxIsAppFile("old.txt") || jlxIsAppFile("OLD.TXT") || !jlxIsAppFile("hello.jlx") || !jlxIsAppFile("HELLO.JLX") {
		t.Fatal("an app file is a .jlx file, in any case, and nothing else")
	}
}

func TestJukaLinuxStoreReadmeIsCreatedAndKept(t *testing.T) {
	p := jlxPathsFor(t.TempDir())
	jlxEnsureStoreReadme(p)
	readme, err := os.ReadFile(p.StoreReadme)
	if err != nil || !strings.Contains(string(readme), ".jlx") {
		t.Fatalf("the Store README was not written: %q, %v", readme, err)
	}

	edited := "my own notes\n"
	if err := os.WriteFile(p.StoreReadme, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	jlxEnsureStoreReadme(p)
	kept, err := os.ReadFile(p.StoreReadme)
	if err != nil || string(kept) != edited {
		t.Fatalf("an edited README was replaced: %q, %v", kept, err)
	}
}

func TestJukaLinuxAppRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.jlx")
	if err := os.WriteFile(path, []byte(`{"name":"Bad","exec":"../../bin/sh"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := jlxParseAppFile(path); err == nil {
		t.Fatal("a relative exec outside the app folder was accepted")
	}
	if err := os.WriteFile(path, []byte(`{"name":"Bad","exec":"run.sh","args":["--ok"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	app, err := jlxParseAppFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "run.sh")
	if app.Exec != want {
		t.Fatalf("relative exec = %q, want %q", app.Exec, want)
	}
}

func TestJukaLinuxPatternValue(t *testing.T) {
	if got := jlxPatternValue([]int{0, 1, 4, 8}); got != "0-1-4-8" {
		t.Fatalf("pattern value = %q", got)
	}
	if !jlxValidPattern([]int{0, 1, 4, 8}) {
		t.Fatal("four dots were rejected")
	}
	if jlxValidPattern([]int{0, 1, 2}) {
		t.Fatal("three dots were accepted")
	}
	if !jlxValidPIN("0427") || jlxValidPIN("12ab") || jlxValidPIN("123") {
		t.Fatal("PIN validation is wrong")
	}
}

func TestJukaLinuxBeltWraps(t *testing.T) {
	indices, offsets := jlxBeltWindow(8, 0, 5)
	wantIdx := []int{6, 7, 0, 1, 2}
	wantOff := []int{-2, -1, 0, 1, 2}
	for i := range wantIdx {
		if indices[i] != wantIdx[i] || offsets[i] != wantOff[i] {
			t.Fatalf("belt at 0 = %v %v, want %v %v", indices, offsets, wantIdx, wantOff)
		}
	}
	indices, _ = jlxBeltWindow(8, 7, 5)
	wantIdx = []int{5, 6, 7, 0, 1}
	for i := range wantIdx {
		if indices[i] != wantIdx[i] {
			t.Fatalf("belt at 7 = %v, want %v", indices, wantIdx)
		}
	}
	indices, offsets = jlxBeltWindow(3, 1, 5)
	if len(indices) != 3 {
		t.Fatalf("short belt has %d slots, want 3", len(indices))
	}
	for _, off := range offsets {
		if off != 0 {
			t.Fatalf("short belt offset = %d, want 0", off)
		}
	}
}

// ── Windows ──────────────────────────────────────────────────────────────

func TestJukaLinuxWindowStack(t *testing.T) {
	jlxTestDesktop(t)
	jlxOpenCalc(nil)
	jlxOpenSettings(nil)
	jlxOpenTasks(nil)
	if len(jlx.wins) != 3 {
		t.Fatalf("%d windows, want 3", len(jlx.wins))
	}
	calc, settings, tasks := jlx.wins[0], jlx.wins[1], jlx.wins[2]
	if jlxActiveWindow() != tasks {
		t.Fatal("the window opened last does not have the focus")
	}
	// A second Settings is the first one brought forward.
	jlxOpenSettings(nil)
	if len(jlx.wins) != 3 || jlxActiveWindow() != settings || jlxWinTop() != settings {
		t.Fatal("opening Settings twice did not bring the one window forward")
	}
	// Alt+Tab walks the whole stack and comes back round.
	seen := map[*jlxWindow]bool{}
	for i := 0; i < 3; i++ {
		jlxWinCycle(1)
		seen[jlxActiveWindow()] = true
	}
	if len(seen) != 3 || jlxActiveWindow() != settings {
		t.Fatalf("cycling visited %d windows and ended on %q", len(seen), jlxActiveWindow().title)
	}
	jlxWinMinimize(settings)
	if !settings.minimized || jlxActiveWindow() == settings || jlxActiveWindow() == nil {
		t.Fatal("minimizing did not hand the focus to the window underneath")
	}
	jlxWinActivate(settings.id)
	if settings.minimized || jlxActiveWindow() != settings {
		t.Fatal("activating a minimized window did not restore it")
	}
	jlxWinClose(settings, nil)
	jlxWinClose(tasks, nil)
	if len(jlx.wins) != 1 || jlxActiveWindow() != calc {
		t.Fatal("closing windows did not leave the last one focused")
	}
	jlxDesktopFocus()
	if jlxActiveWindow() != nil {
		t.Fatal("the desktop did not take the focus")
	}

	id := jlxWinID(calc, "row:12")
	if jlxHitWinID(id) != calc.id || jlxHitName(id) != "row:12" {
		t.Fatalf("hit id %q parsed as window %d, name %q", id, jlxHitWinID(id), jlxHitName(id))
	}
	for _, other := range []string{"", "tb:3", "dapp:0", "start:win:1", "w:x", "wx:1"} {
		if jlxHitWinID(other) != 0 {
			t.Fatalf("%q was taken for a window's control", other)
		}
	}
}

func TestJukaLinuxWindowMoveSnapAndClamp(t *testing.T) {
	jlxTestDesktop(t)
	jlxOpenSettings(nil)
	w := jlxWinTop()
	area := jlxWorkArea()
	if area.H != 720-jlxM().bar-jlxTopBarH() || area.Y != jlxTopBarH() {
		t.Fatalf("work area = %+v with the shelf at the bottom and the top bar %d high", area, jlxTopBarH())
	}
	if w.place != jlxPlaceNormal {
		t.Fatal("a window in a PC window did not open floating")
	}
	start := jlxWinFrame(w)

	// A press that does not travel is a click: nothing moves.
	jlxWinBeginDrag(w, start.X+40, start.Y+10, false)
	jlxWinDragTo(start.X+42, start.Y+11)
	jlxWinEndDrag(start.X+42, start.Y+11)
	if jlxWinFrame(w) != start || w.place != jlxPlaceNormal {
		t.Fatal("a click on the title bar moved the window")
	}

	// A drag moves it; letting go on the left edge takes that half.
	jlxWinBeginDrag(w, start.X+40, start.Y+10, false)
	jlxWinDragTo(start.X+140, start.Y+60)
	if got := jlxWinFrame(w); got.X != start.X+100 || got.Y != start.Y+50 {
		t.Fatalf("dragged to %+v, want 100 right and 50 down of %+v", got, start)
	}
	jlxWinDragTo(0, 300)
	jlxWinEndDrag(0, 300)
	if got := jlxWinFrame(w); w.place != jlxPlaceLeft || got.W != area.W/2 || got.H != area.H {
		t.Fatalf("left snap = place %d, frame %+v", w.place, got)
	}
	// Dragging it off the edge restores its own size.
	jlxWinBeginDrag(w, 100, 10, false)
	jlxWinDragTo(500, 200)
	jlxWinEndDrag(500, 200)
	if got := jlxWinFrame(w); w.place != jlxPlaceNormal || got.W != start.W || got.H != start.H {
		t.Fatalf("after leaving the snap: place %d, frame %+v", w.place, got)
	}

	// Resizing stops at the app's smallest size; no drag loses the title bar.
	frame := jlxWinFrame(w)
	jlxWinBeginDrag(w, frame.X+frame.W-2, frame.Y+frame.H-2, true)
	jlxWinDragTo(frame.X+10, frame.Y+10)
	jlxWinEndDrag(frame.X+10, frame.Y+10)
	if got := jlxWinFrame(w); got.W != w.minW || got.H != w.minH {
		t.Fatalf("shrunk to %dx%d, want the minimum %dx%d", got.W, got.H, w.minW, w.minH)
	}
	jlxWinBeginDrag(w, frame.X+20, frame.Y+10, false)
	jlxWinDragTo(5000, 5000)
	jlx.drag = jlxDrag{}
	if got := jlxWinFrame(w); got.Y > area.Y+area.H-jlxM().titleH || got.X > area.X+area.W-96 {
		t.Fatalf("the window was dragged out of reach: %+v", got)
	}
}

func TestJukaLinuxNewWindowsOpenInHalfOnAHandheld(t *testing.T) {
	jlxTestDesktop(t)
	if got := jlxMaximizeWord(); got != "Auto (floating)" {
		t.Fatalf("in a PC window Settings says %q", got)
	}
	// A Smart Pro: the first window takes the left half, the next the right.
	jlxTestPanel(t, 1280, 720, 4.96, true, true)
	jlxOpenSettings(nil)
	w := jlxWinTop()
	area := jlxWorkArea()
	frame := jlxWinFrame(w)
	if w == nil || w.place != jlxPlaceNormal || frame.W != area.W/2 || frame.H != area.H || frame.X != area.X || frame.Y != area.Y {
		t.Fatalf("a new window on a handheld = place %d, frame %+v in a work area of %+v", w.place, frame, area)
	}
	// A Smart Pro's half is wider than every app's own smallest width, so
	// its windows keep that width and nothing about them changes.
	if got := jlxWinMinW(w, area); got != w.minW {
		t.Fatalf("on a Smart Pro Settings may shrink to %d, not its own %d", got, w.minW)
	}
	if got := jlxMaximizeWord(); got != "Auto (half screen)" {
		t.Fatalf("on a handheld Settings says %q", got)
	}
	jlxOpenTasks(nil)
	second := jlxWinTop()
	secondFrame := jlxWinFrame(second)
	if second == w || second.place != jlxPlaceNormal || secondFrame.X != area.X+area.W/2 || secondFrame.W != area.W-area.W/2 || secondFrame.H != area.H {
		t.Fatalf("the second half window = place %d, frame %+v", second.place, secondFrame)
	}
	if frame.X+frame.W > secondFrame.X {
		t.Fatalf("the two halves overlap: %+v and %+v", frame, secondFrame)
	}
	// Y maximizes it and gives back the half it opened at.
	jlxWinToggleMax(w)
	if w.place != jlxPlaceMax || jlxWinFrame(w) != area {
		t.Fatalf("Y did not maximize: place %d, frame %+v", w.place, jlxWinFrame(w))
	}
	jlxWinToggleMax(w)
	if w.place != jlxPlaceNormal || jlxWinFrame(w) != frame {
		t.Fatalf("restore = place %d, frame %+v, want %+v", w.place, jlxWinFrame(w), frame)
	}
	// Half screen is a choice on a PC too; Maximized and Floating stay.
	jlxTestPanel(t, 1280, 720, 0, false, true)
	jlx.state.Maximize = "half"
	jlxOpenCalc(nil)
	top := jlxWinTop()
	area = jlxWorkArea()
	if top == nil || top.place != jlxPlaceNormal || jlxWinFrame(top).W != area.W/2 || jlxMaximizeWord() != "Half screen" {
		t.Fatalf("Half screen on a PC = %+v, word %q", top, jlxMaximizeWord())
	}
	jlx.state.Maximize = "on"
	jlxOpenCalc(nil)
	if top := jlxWinTop(); top.place != jlxPlaceMax || jlxMaximizeWord() != "Maximized" {
		t.Fatalf("with new windows set to maximized one opened at place %d", top.place)
	}
	jlx.state.Maximize = "off"
	jlxOpenCalc(nil)
	if top := jlxWinTop(); top.place != jlxPlaceNormal || jlxMaximizeWord() != "Floating" {
		t.Fatalf("with new windows set to floating one opened at place %d", top.place)
	}
	// The Settings row walks the four choices in order.
	jlx.state.Maximize = ""
	var cycle func(*Config)
	for _, row := range jlxSettingsRows(nil) {
		if row.label == "New windows" {
			cycle = row.act
			break
		}
	}
	if cycle == nil {
		t.Fatal("Settings has no New windows row")
	}
	for _, want := range []string{"half", "on", "off", ""} {
		cycle(nil)
		if jlx.state.Maximize != want {
			t.Fatalf("New windows cycled to %q, want %q", jlx.state.Maximize, want)
		}
	}
}

// jlxTestControlsInside fails when a control of w is drawn outside frame: a
// layout that spills over its half would cover its neighbour.
func jlxTestControlsInside(t *testing.T, w *jlxWindow, frame sdl.Rect) {
	t.Helper()
	seen := 0
	for _, h := range jlx.hits {
		if !strings.HasPrefix(h.id, jlxWinPrefix(w)) {
			continue
		}
		seen++
		if h.rect.X < frame.X || h.rect.Y < frame.Y || h.rect.X+h.rect.W > frame.X+frame.W || h.rect.Y+h.rect.H > frame.Y+frame.H {
			t.Errorf("%q is drawn at %+v, outside the window's half %+v", h.id, h.rect, frame)
		}
	}
	if seen == 0 {
		t.Errorf("%q drew no controls at the Brick's half", w.title)
	}
}

// TestJukaLinuxBrickHalfWindowsSitSideBySide is the narrow half: on the
// Brick's 1024x768 panel, where a reference size is 1.35 times its pixels,
// Settings, Files and the Terminal open on a true half and draw every control
// inside it, so two windows sit side by side with no overlap.
func TestJukaLinuxBrickHalfWindowsSitSideBySide(t *testing.T) {
	g := newJlxTestRig(t, 1024, 768, 3.2, true, false)
	area := jlxWorkArea()
	half := area.W / 2
	if half != 512 {
		t.Fatalf("the Brick's work area is %+v, so its half is %d", area, half)
	}
	left := sdl.Rect{X: area.X, Y: area.Y, W: half, H: area.H}
	right := sdl.Rect{X: area.X + half, Y: area.Y, W: area.W - half, H: area.H}

	// The control of a window with a name.
	control := func(w *jlxWindow, name string) (sdl.Rect, bool) {
		for _, h := range jlx.hits {
			if h.id == jlxWinID(w, name) {
				return h.rect, true
			}
		}
		return sdl.Rect{}, false
	}
	dir := t.TempDir()
	for _, name := range []string{"notes.txt", "photo.png", "music.mp3"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Settings on the left half, Files on the right.
	jlxOpenSettings(g.cfg)
	settings := jlxWinTop()
	jlxOpenFiles(g.cfg, dir)
	files := jlxWinTop()
	if got := jlxWinFrame(settings); got != left {
		t.Fatalf("Settings at the Brick's half = %+v, want %+v", got, left)
	}
	if got := jlxWinFrame(files); got != right {
		t.Fatalf("Files at the Brick's half = %+v, want %+v", got, right)
	}
	if settings.minW <= half || files.minW <= half {
		t.Fatalf("the apps' own smallest widths are %d and %d; the test needs them wider than %d", settings.minW, files.minW, half)
	}
	for _, w := range []*jlxWindow{settings, files} {
		if got := jlxWinMinW(w, area); got != half {
			t.Fatalf("%q may shrink to %d, not to the Brick's half %d", w.title, got, half)
		}
	}
	g.frame()
	jlxTestControlsInside(t, settings, left)
	jlxTestControlsInside(t, files, right)
	if row, ok := control(settings, "row:0"); !ok || row.H < jlxM().row2H {
		t.Fatalf("a Settings row at the Brick's half is %+v, not the two-line row", row)
	}
	for _, name := range []string{"row:0", "term", "up"} {
		if _, ok := control(files, name); !ok {
			t.Fatalf("Files drew no %q at the Brick's half", name)
		}
	}

	// Pulling Settings' right edge left stops at the middle: the two halves
	// still meet without one covering the other.
	title := jlxM().titleH / 2
	jlxWinBeginResize(settings, left.X+left.W-1, left.Y+title, 1, 0)
	jlxWinDragTo(left.X+40, left.Y+title)
	jlxWinEndDrag(left.X+40, left.Y+title)
	if got := jlxWinFrame(settings); got != left {
		t.Fatalf("Settings was pulled to %+v, want to stop at its half %+v", got, left)
	}

	// The Terminal: the line keeps its room, the buttons take a second row,
	// and again two windows sit beside each other.
	jlxWinCloseAll()
	jlxOpenTerminal(g.cfg, dir)
	term := jlxWinTop()
	jlxOpenFiles(g.cfg, dir)
	neighbour := jlxWinTop()
	if got := jlxWinFrame(term); got != left {
		t.Fatalf("Terminal at the Brick's half = %+v, want %+v", got, left)
	}
	if got := jlxWinFrame(neighbour); got != right {
		t.Fatalf("Files beside the Terminal = %+v, want %+v", got, right)
	}
	g.frame()
	jlxTestControlsInside(t, term, left)
	jlxTestControlsInside(t, neighbour, right)
	field, ok := control(term, "in")
	if !ok || field.W < jlxS(200) {
		t.Fatalf("the Terminal's line is %+v, too narrow to type in", field)
	}
	buttonW := func(label string) int32 {
		w := jlxTextWidth(g.cfg, "label", label) + 3*jlxM().pad
		if min := jlxS(56); w < min {
			w = min
		}
		return w
	}
	for _, b := range []struct{ name, label string }{{"run", "Run"}, {"hist", "History"}, {"clear", "Clear"}} {
		rect, ok := control(term, b.name)
		if !ok {
			t.Fatalf("the Terminal hid its %q button at the Brick's half", b.name)
		}
		if rect.W != buttonW(b.label) {
			t.Fatalf("the Terminal's %q button is cut to %dx%d, want its whole %d", b.name, rect.W, rect.H, buttonW(b.label))
		}
		if rect.Y < field.Y+field.H {
			t.Fatalf("the Terminal's %q button is at %+v, not under the line %+v", b.name, rect, field)
		}
	}
}

// TestJukaLinuxTerminalBarAtItsSmallestWindow checks the bar at the window's
// own smallest width and the largest text: every button that is drawn is
// whole, and when one does not fit, Clear waits in the window menu.
func TestJukaLinuxTerminalBarAtItsSmallestWindow(t *testing.T) {
	g := newJlxTestRig(t, 800, 600, 0, false, true)
	jlxTestTextSize(t, 1.45)
	jlxOpenTerminal(g.cfg, t.TempDir())
	term := jlxWinTop()
	area := jlxWorkArea()
	term.rect = jlxWinClamp(sdl.Rect{X: area.X, Y: area.Y, W: jlxWinMinW(term, area), H: 320}, term, area)
	g.frame()
	labels := map[string]string{"run": "Run", "hist": "History", "clear": "Clear"}
	clearShown := false
	for _, name := range []string{"run", "hist", "clear"} {
		var rect sdl.Rect
		found := false
		for _, h := range jlx.hits {
			if h.id == jlxWinID(term, name) {
				rect, found = h.rect, true
			}
		}
		if !found {
			if name != "clear" {
				t.Fatalf("the %q button is missing from the smallest bar", name)
			}
			continue
		}
		if name == "clear" {
			clearShown = true
		}
		want := jlxTextWidth(g.cfg, "label", labels[name]) + 3*jlxM().pad
		if min := jlxS(56); want < min {
			want = min
		}
		if rect.W != want {
			t.Fatalf("the %q button is cut to %dx%d, want its whole %d", name, rect.W, rect.H, want)
		}
	}
	if !clearShown {
		jlxWinMenu(term, 20, 20)
		found := false
		for _, item := range jlx.menu.items {
			if item.label == "Clear the output" {
				found = true
			}
		}
		jlx.menu.open = false
		if !found {
			t.Fatal("Clear is neither on the smallest bar nor in the window menu")
		}
	}
}

// TestJukaLinuxMoreAppsFitTheBrickHalf opens Store, Tasks, Themes, Camera and
// All apps on the Brick's 512-pixel half and checks that each window and every
// control in it stay inside that half. With JLX_SHOTS set it writes one frame
// per app there, to be looked at.
func TestJukaLinuxMoreAppsFitTheBrickHalf(t *testing.T) {
	g := newJlxTestRig(t, 1024, 768, 3.2, true, false)
	area := jlxWorkArea()
	half := area.W / 2
	if half != 512 {
		t.Fatalf("the Brick's work area is %+v, so its half is %d", area, half)
	}
	sample := []jlxApp{
		{Name: "Notes", Version: "1.0", Description: "A notepad app", Path: "notes.jlx"},
		{Name: "Weather", Version: "2.1", Description: "The forecast on the desktop", Path: "weather.jlx"},
	}
	apps := []struct {
		name string
		open func(*Config) *jlxWindow
	}{
		{"Store", func(c *Config) *jlxWindow {
			jlxOpenStore(c)
			jlx.store = sample
			return jlxWinTop()
		}},
		{"Tasks", func(c *Config) *jlxWindow {
			jlxOpenTasks(c)
			tasks := jlxWinTop()
			jlxOpenTerminal(c, t.TempDir())
			jlxWinActivate(tasks.id)
			return tasks
		}},
		{"Themes", func(c *Config) *jlxWindow { jlxOpenThemes(c); return jlxWinTop() }},
		{"Camera", func(c *Config) *jlxWindow { jlxOpenCamera(c); return jlxWinTop() }},
		{"All apps", func(c *Config) *jlxWindow { jlxOpenLibrary(c); return jlxWinTop() }},
	}
	shots := os.Getenv("JLX_SHOTS")
	for _, scale := range []float64{1, 1.45} {
		tag := fmt.Sprintf("text%d", int(scale*100+0.5))
		t.Run(tag, func(t *testing.T) {
			jlxTestTextSize(t, scale)
			area := jlxWorkArea()
			half := area.W / 2
			left := sdl.Rect{X: area.X, Y: area.Y, W: half, H: area.H}
			for _, app := range apps {
				t.Run(app.name, func(t *testing.T) {
					jlxWinCloseAll()
					w := app.open(g.cfg)
					if w == nil {
						t.Fatalf("%s opened no window", app.name)
					}
					if got := jlxWinFrame(w); got != left {
						t.Fatalf("%s at the Brick's half = %+v, want %+v", app.name, got, left)
					}
					if app.name == "Camera" {
						// The first scan runs on a worker goroutine; wait for it to
						// settle before checking the empty-preview text.
						jlxTestCameraWaitScanIdle(t, w.camera)
					}
					var seen []string
					jlxTextSeen = func(text string, at sdl.Rect) { seen = append(seen, text) }
					g.frame()
					jlxTextSeen = nil
					jlxTestControlsInside(t, w, left)
					switch app.name {
					case "Store":
						note := fmt.Sprintf("Local apps from data/jukalinux/store  ·  %d installed", len(jlx.installed))
						if !jlxTestSawWhole(seen, note) {
							t.Errorf("Store cut its note: %q is not drawn whole", note)
						}
					case "Tasks":
						open := fmt.Sprintf(uiT("%d open"), len(jlxTaskRows()))
						sys := jlxSystemLine()
						head := open + "  ·  " + sys
						if !jlxTestSawWhole(seen, head) && !(jlxTestSawWhole(seen, open) && jlxTestSawWhole(seen, sys)) {
							t.Errorf("Tasks cut its header: %q", head)
						}
					case "Themes":
						shown := 0
						for _, key := range jlxThemeOrder {
							if !jlxTestSawWhole(seen, jlxThemeLabel(key)) {
								continue
							}
							shown++
							if !jlxTestSawWhole(seen, jlxThemeDescription(key)) {
								t.Errorf("Themes cut the description of %q: %q", key, jlxThemeDescription(key))
							}
						}
						if shown == 0 {
							t.Error("Themes drew no theme rows")
						}
						var row sdl.Rect
						found := false
						for _, h := range jlx.hits {
							if h.id == jlxWinID(w, "row:0") {
								row, found = h.rect, true
							}
						}
						if !found || row.H < jlxM().row2H+jlxM().lineH[jlxRoleCaption]+jlxS(4) {
							t.Errorf("Themes' first row is %+v, not tall enough for two description lines", row)
						}
					case "Camera":
						if !jlxTestSawWhole(seen, "No camera found") {
							t.Error("Camera cut its empty-preview words")
						}
						hintEnd := false
						for _, s := range seen {
							if strings.Contains(s, "Rescan.") {
								hintEnd = true
							}
						}
						if !hintEnd {
							t.Error("Camera cut the end of its empty-preview hint")
						}
					case "All apps":
						if !jlxTestSawWhole(seen, uiT("Search every app")) {
							t.Error("All apps cut the search field's words")
						}
						count := fmt.Sprintf(uiT("%d apps"), len(jlxLibraryRows(w, g.cfg)))
						if !jlxTestSawWhole(seen, count) {
							t.Errorf("All apps cut its count: %q", count)
						}
					}
					if shots != "" {
						name := strings.ReplaceAll(strings.ToLower(app.name), " ", "-")
						g.png(filepath.Join(shots, "brick-half-"+name+"-"+tag+".png"))
					}
				})
			}
		})
	}
}

// jlxTestSawWhole reports whether a frame drew want, as one piece or as the
// lines of a wrapped paragraph (the pieces in order, joining with spaces).
func jlxTestSawWhole(seen []string, want string) bool {
	// A wrapped line is drawn on its own, so the whole text is a run of
	// consecutive lines. Looking at every matching string instead let an
	// unrelated word that happens to be inside want join the run: the app tile
	// "JukaHub" sat before "JukaHub's navy backdrop…" and broke the check.
	for i := range seen {
		joined := ""
		for j := i; j < len(seen); j++ {
			s := seen[j]
			if s == want {
				return true
			}
			if s == "" {
				continue
			}
			if joined == "" {
				joined = s
			} else {
				joined += " " + s
			}
			if joined == want {
				return true
			}
			if !strings.HasPrefix(want, joined) {
				break
			}
		}
	}
	return false
}

func TestJukaLinuxResizeFromEveryEdgeAndCorner(t *testing.T) {
	area := sdl.Rect{X: 0, Y: 0, W: 1280, H: 720}
	base := sdl.Rect{X: 300, Y: 200, W: 400, H: 300}
	for _, tc := range []struct {
		name   string
		ex, ey int32
		x, y   int32
		want   sdl.Rect
	}{
		{"east", 1, 0, 800, 350, sdl.Rect{X: 300, Y: 200, W: 500, H: 300}},
		{"west", -1, 0, 200, 350, sdl.Rect{X: 200, Y: 200, W: 500, H: 300}},
		{"south", 0, 1, 500, 600, sdl.Rect{X: 300, Y: 200, W: 400, H: 400}},
		{"north", 0, -1, 500, 100, sdl.Rect{X: 300, Y: 100, W: 400, H: 400}},
		{"south-east", 1, 1, 800, 600, sdl.Rect{X: 300, Y: 200, W: 500, H: 400}},
		{"south-west", -1, 1, 200, 600, sdl.Rect{X: 200, Y: 200, W: 500, H: 400}},
		{"north-east", 1, -1, 800, 100, sdl.Rect{X: 300, Y: 100, W: 500, H: 400}},
		{"north-west", -1, -1, 200, 100, sdl.Rect{X: 200, Y: 100, W: 500, H: 400}},
	} {
		if got := jlxResizeRect(base, tc.x, tc.y, tc.ex, tc.ey, 200, 150, area); got != tc.want {
			t.Errorf("%s edge = %+v, want %+v", tc.name, got, tc.want)
		}
	}
	// The opposite edge stays put when a drag crosses its smallest size.
	if got := jlxResizeRect(base, 900, 560, -1, -1, 200, 150, area); got != (sdl.Rect{X: 500, Y: 350, W: 200, H: 150}) {
		t.Fatalf("minimum = %+v", got)
	}
	// And the moving edge stops at the work area.
	if got := jlxResizeRect(base, 5000, 5000, 1, 1, 200, 150, area); got != (sdl.Rect{X: 300, Y: 200, W: 980, H: 520}) {
		t.Fatalf("area edge = %+v", got)
	}
	// A pulled edge near the middle of the screen takes it exactly, so two
	// windows meet there instead of leaving a gap.
	if got := jlxResizeRect(base, 642, 350, 1, 0, 200, 150, area); got != (sdl.Rect{X: 300, Y: 200, W: 340, H: 300}) {
		t.Fatalf("snapped right edge = %+v", got)
	}
	if got := jlxResizeRect(base, 500, 362, 0, 1, 200, 150, area); got != (sdl.Rect{X: 300, Y: 200, W: 400, H: 160}) {
		t.Fatalf("snapped bottom edge = %+v", got)
	}
	if got := jlxResizeRect(base, 648, 350, 1, 0, 200, 150, area); got.W != 348 {
		t.Fatalf("an edge away from the middle snapped: %+v", got)
	}
	// The same on a work area with a non-zero origin and an odd width.
	odd := sdl.Rect{X: 10, Y: 20, W: 1279, H: 719}
	oddMidX := odd.X + odd.W/2
	if got := jlxResizeRect(base, oddMidX+2, 350, 1, 0, 200, 150, odd); got != (sdl.Rect{X: 300, Y: 200, W: oddMidX - 300, H: 300}) {
		t.Fatalf("an odd-origin right edge snapped to %+v", got)
	}
	if got := jlxResizeRect(base, 500, 381, 0, 1, 200, 150, odd); got.H != 179 {
		t.Fatalf("an odd-origin bottom edge snapped to %+v", got)
	}
	// A fixed edge too close to the middle cannot snap without going below
	// the app's smallest width.
	tooSmall := sdl.Rect{X: 400, Y: 200, W: 200, H: 300}
	if got := jlxResizeRect(tooSmall, 647, 350, -1, 0, 200, 150, area); got != tooSmall {
		t.Fatalf("a minimum-width window snapped across the middle: %+v", got)
	}
	for _, tc := range []struct {
		name   string
		ex, ey int32
	}{
		{"resize-n", 0, -1}, {"resize-s", 0, 1}, {"resize-e", 1, 0}, {"resize-w", -1, 0},
		{"resize-ne", 1, -1}, {"resize-nw", -1, -1}, {"resize-se", 1, 1}, {"resize-sw", -1, 1},
	} {
		if ex, ey, ok := jlxResizeEdge(tc.name); !ok || ex != tc.ex || ey != tc.ey {
			t.Errorf("%s = %d,%d,%v", tc.name, ex, ey, ok)
		}
	}
	if _, _, ok := jlxResizeEdge("grip"); ok {
		t.Error("the grip is read as a new resize edge")
	}

	// The pointer pulls the right edge through the same hit the draw adds.
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxOpenSettings(g.cfg)
	w := jlxWinTop()
	g.frame()
	frame := jlxWinFrame(w)
	start := w.rect
	px, py := frame.X+frame.W-2, frame.Y+frame.H/2
	jlxMouseMotion(px, py)
	jlxPointerDown(px, py, false, g.cfg)
	jlxMouseMotion(px+40, py+30)
	jlxPointerUp(px+40, py+30)
	if w.rect.W != start.W+40 || w.rect.H != start.H || w.rect.X != start.X {
		t.Fatalf("dragging the right edge resized %+v to %+v", start, w.rect)
	}
	// A grab inside a corner keeps its offset too; the edge follows the drag.
	g.frame()
	frame = jlxWinFrame(w)
	afterEdge := w.rect
	px, py = frame.X+frame.W-10, frame.Y+frame.H-10
	jlxMouseMotion(px, py)
	jlxPointerDown(px, py, false, g.cfg)
	jlxMouseMotion(px+30, py+20)
	jlxPointerUp(px+30, py+20)
	if w.rect.W != afterEdge.W+30 || w.rect.H != afterEdge.H+20 || w.rect.X != afterEdge.X || w.rect.Y != afterEdge.Y {
		t.Fatalf("dragging the corner resized %+v to %+v", afterEdge, w.rect)
	}
	// The title buttons own their whole square, even the top rim of Close.
	g.frame()
	var closeRect sdl.Rect
	found := false
	for _, h := range jlx.hits {
		if h.id == jlxWinID(w, "close") {
			closeRect, found = h.rect, true
		}
	}
	if !found {
		t.Fatal("the Settings window drew no close button")
	}
	cx, cy := closeRect.X+closeRect.W/2, closeRect.Y+1
	jlxMouseMotion(cx, cy)
	jlxPointerDown(cx, cy, false, g.cfg)
	jlxPointerUp(cx, cy)
	if jlxWinTop() != nil {
		t.Fatal("a click at the top of Close did not close the window")
	}
}

func TestJukaLinuxMoveAndResizeWithTheDpad(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	jlxOpenSettings(cfg)
	w := jlxWinTop()
	choose := func(label string) {
		t.Helper()
		jlxWinMenu(w, 10, 10)
		for _, item := range jlx.menu.items {
			if item.label == label {
				jlx.menu.open = false
				item.act(cfg)
				return
			}
		}
		t.Fatalf("the window menu has no %q", label)
	}
	step := jlxS(24)

	// Move: the D-pad carries the window, A keeps it there.
	from := w.rect
	choose("Move")
	if jlx.adjust.win != w.id || jlx.adjust.resize {
		t.Fatalf("Move did not start: %+v", jlx.adjust)
	}
	focus := jlx.focusID
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_RIGHT, sdl.CONTROLLER_BUTTON_DPAD_RIGHT, sdl.CONTROLLER_BUTTON_DPAD_DOWN)
	if w.rect.X != from.X+2*step || w.rect.Y != from.Y+step || w.rect.W != from.W || w.rect.H != from.H {
		t.Fatalf("moved from %+v to %+v with a step of %d", from, w.rect, step)
	}
	if jlx.focusID != focus {
		t.Fatalf("the D-pad moved the focus to %q while it was moving the window", jlx.focusID)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_A)
	if jlx.adjust.win != 0 || w.rect.X != from.X+2*step {
		t.Fatalf("A did not keep the move: %+v, %+v", jlx.adjust, w.rect)
	}

	// B puts the window back where it was.
	kept := w.rect
	choose("Move")
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_LEFT, sdl.CONTROLLER_BUTTON_DPAD_UP, sdl.CONTROLLER_BUTTON_B)
	if jlx.adjust.win != 0 || w.rect != kept {
		t.Fatalf("B did not cancel the move: %+v, want %+v", w.rect, kept)
	}

	// Resize: the D-pad carries the lower right corner. The window never gets
	// smaller than its app allows, and the corner stops at the screen's edge
	// without pushing the window along.
	choose("Resize")
	if jlx.adjust.win != w.id || !jlx.adjust.resize {
		t.Fatalf("Resize did not start: %+v", jlx.adjust)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_LEFT, sdl.CONTROLLER_BUTTON_DPAD_UP)
	if w.rect.W != kept.W-step || w.rect.H != kept.H-step || w.rect.X != kept.X || w.rect.Y != kept.Y {
		t.Fatalf("resized from %+v to %+v", kept, w.rect)
	}
	area := jlxWorkArea()
	for i := 0; i < 80; i++ {
		jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_RIGHT, sdl.CONTROLLER_BUTTON_DPAD_DOWN)
	}
	if w.rect.X != kept.X || w.rect.Y != kept.Y || w.rect.X+w.rect.W != area.X+area.W || w.rect.Y+w.rect.H != area.Y+area.H {
		t.Fatalf("grown to %+v in a work area of %+v", w.rect, area)
	}
	for i := 0; i < 80; i++ {
		jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_LEFT, sdl.CONTROLLER_BUTTON_DPAD_UP)
	}
	if w.rect.W != w.minW || w.rect.H != w.minH {
		t.Fatalf("shrunk to %dx%d, the app's smallest is %dx%d", w.rect.W, w.rect.H, w.minW, w.minH)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_A)

	// A maximized window first takes a size it can be moved in.
	w.place = jlxPlaceMax
	choose("Move")
	if w.place != jlxPlaceNormal || w.rect.W > area.W*4/5 || w.rect.H > area.H*4/5 {
		t.Fatalf("a maximized window was left at place %d, %+v", w.place, w.rect)
	}
	// The arrow keys and Enter do the same on a keyboard, Esc cancels.
	before := w.rect
	jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_RIGHT}}, cfg)
	if w.rect.X != before.X+step {
		t.Fatalf("the Right key moved the window from %d to %d", before.X, w.rect.X)
	}
	jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_ESCAPE}}, cfg)
	if jlx.adjust.win != 0 || w.rect != before {
		t.Fatalf("Esc did not cancel the move: %+v, want %+v", w.rect, before)
	}
}

func TestJukaLinuxWindowSwitcher(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	// With nothing open there is nothing to switch between.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER)
	if jlx.switcher.open {
		t.Fatal("the switcher opened on an empty desktop")
	}
	jlxOpenCalc(cfg)
	jlxOpenSettings(cfg)
	jlxOpenTasks(cfg)
	calc, settings, tasks := jlx.wins[0], jlx.wins[1], jlx.wins[2]

	// R1 opens it on the window used before this one; the shoulders and the
	// D-pad move, and it wraps round the desktop's card at the end.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER)
	cards := jlxSwitcherWindows()
	if !jlx.switcher.open || jlx.switcher.sel != 1 || jlx.focusID != "sw:1" || cards[0] != tasks || cards[1] != settings || cards[2] != calc {
		t.Fatalf("R1 opened the switcher at %d (focus %q)", jlx.switcher.sel, jlx.focusID)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER)
	if jlx.switcher.sel != 3 {
		t.Fatalf("two more steps reached card %d, want the desktop's (3)", jlx.switcher.sel)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_RIGHT)
	if jlx.switcher.sel != 0 {
		t.Fatalf("the switcher did not wrap round: card %d", jlx.switcher.sel)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_LEFTSHOULDER, sdl.CONTROLLER_BUTTON_DPAD_LEFT, sdl.CONTROLLER_BUTTON_LEFTSHOULDER)
	if jlx.switcher.sel != 1 {
		t.Fatalf("three steps back reached card %d, want 1", jlx.switcher.sel)
	}
	// A opens the card.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_A)
	if jlx.switcher.open || jlxActiveWindow() != settings || jlxWinTop() != settings {
		t.Fatal("A did not bring the highlighted window forward")
	}
	// B leaves everything as it was.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER, sdl.CONTROLLER_BUTTON_B)
	if jlx.switcher.open || jlxActiveWindow() != settings {
		t.Fatal("B did not close the switcher on the same window")
	}
	// L1 opens it on the last card: the desktop. Every window steps aside.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_LEFTSHOULDER)
	if jlx.switcher.sel != 3 {
		t.Fatalf("L1 opened the switcher at %d, want the desktop's card", jlx.switcher.sel)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_A)
	if jlxActiveWindow() != nil || !calc.minimized || !settings.minimized || !tasks.minimized {
		t.Fatal("the desktop's card did not put every window aside")
	}
	// X closes the highlighted window and stays for the next one.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER)
	if !jlx.switcher.open || jlx.switcher.sel != 0 {
		t.Fatalf("with the desktop in front the switcher opened at %d", jlx.switcher.sel)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_X)
	if len(jlx.wins) != 2 || jlxWinByID(settings.id) != nil || !jlx.switcher.open {
		t.Fatalf("X left %d windows, switcher open: %v", len(jlx.wins), jlx.switcher.open)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_X, sdl.CONTROLLER_BUTTON_X)
	if len(jlx.wins) != 0 || jlx.switcher.open {
		t.Fatalf("closing the last window left %d and the switcher open: %v", len(jlx.wins), jlx.switcher.open)
	}
}

// ── What a pad can do without a stick ────────────────────────────────────

func TestJukaLinuxHintsNameOnlyWhatIsInHand(t *testing.T) {
	jlxTestDesktop(t)
	names := func(hints []FooterHint, word string) bool {
		for _, h := range hints {
			if strings.Contains(h.Button, word) {
				return true
			}
		}
		return false
	}
	// A Brick has no sticks: its legend names no stick and no stick's click.
	jlxTestPanel(t, 1024, 768, 3.2, true, false)
	brick := jlxDesktopHints()
	if names(brick, "stick") || names(brick, "L2") || len(jlxPointerHints()) != 0 {
		t.Fatalf("a Brick is told about a stick: %+v", brick)
	}
	if !names(brick, "A") || !names(brick, "X") || !names(brick, "Menu") {
		t.Fatalf("a Brick's legend misses a button it has: %+v", brick)
	}
	// A Smart Pro has them, and the shoulders are named once there are
	// windows to switch between.
	jlxTestPanel(t, 1280, 720, 4.96, true, true)
	if hints := jlxDesktopHints(); !names(hints, "Left stick") || names(hints, "L1/R1") {
		t.Fatalf("a Smart Pro's legend: %+v", hints)
	}
	jlxOpenCalc(nil)
	if !names(jlxDesktopHints(), "L1/R1") {
		t.Fatal("with a window open the legend does not name L1/R1")
	}
	// The on-screen keyboard's own legend is the pad's keys on a pad, and
	// only the way out for someone typing on a real keyboard.
	pad := jlxKbHints()
	for _, button := range []string{"X", "Y", "Start", "L1", "R1", "B"} {
		if !names(pad, button) {
			t.Fatalf("the keyboard's legend does not name %s: %+v", button, pad)
		}
	}
	hintKeyboardNow.Store(true)
	keys := jlxKbHints()
	if names(keys, "L1") || names(keys, "Start") || !names(keys, "Esc") {
		t.Fatalf("someone at a keyboard is shown the pad's keys: %+v", keys)
	}
	if names(jlxDesktopHints(), "stick") {
		t.Fatal("someone at a keyboard is told about a stick")
	}
}

func TestJukaLinuxPointerShowsOnlyWhileSomethingMovesIt(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	var push [2]float64
	jlxStickNow = func(_ *Config, stick int) (float64, float64) {
		if stick == stickLeft {
			return push[0], push[1]
		}
		return 0, 0
	}
	jlxPointerHide()
	jlxSetCursor(640, 360)

	// A stick that drifts brings no pointer out.
	push = [2]float64{0.12, 0}
	jlxTick(cfg)
	if jlx.pointer.shown || vcursor.active || vcursor.x != 640 {
		t.Fatalf("a drifting stick showed the pointer (shown %v, x %v)", jlx.pointer.shown, vcursor.x)
	}
	// A push does, and moves it.
	push = [2]float64{0.9, 0}
	jlx.lastTick = time.Now().Add(-20 * time.Millisecond)
	jlxTick(cfg)
	if !jlx.pointer.shown || !vcursor.active || vcursor.x <= 640 {
		t.Fatalf("a pushed stick did not bring the pointer out (shown %v, x %v)", jlx.pointer.shown, vcursor.x)
	}
	// With the pointer up L2 is its button, down while the trigger is held.
	jlxTestTrigger(false, 32000)
	if !vcursor.pressed {
		t.Fatal("L2 did not press the pointer's button")
	}
	jlxTestTrigger(false, 0)
	if vcursor.pressed {
		t.Fatal("letting go of L2 left the pointer's button down")
	}
	// The D-pad takes over: the arrow steps aside.
	push = [2]float64{}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_DOWN)
	if jlx.pointer.shown || vcursor.active {
		t.Fatal("the pointer stayed on screen after a D-pad press")
	}
	// A mouse brings it back where the mouse is, and left alone it goes.
	jlxMouseMotion(300, 200)
	if x, y := jlxPointer(); !jlx.pointer.shown || x != 300 || y != 200 {
		t.Fatalf("after a mouse move the pointer is at %d,%d (shown %v)", x, y, jlx.pointer.shown)
	}
	jlxPointerTick(time.Now().Add(pointerIdleHide + time.Second))
	if jlx.pointer.shown || vcursor.active {
		t.Fatal("a pointer nobody touched stayed on screen")
	}
}

func TestJukaLinuxPadFollowsTheAccessibilityRemap(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	seen := 0
	// This user has made Y their Back and switched X off.
	jlxRemapPad = func(e *sdl.ControllerButtonEvent) bool {
		seen++
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_Y:
			e.Button = sdl.CONTROLLER_BUTTON_B
		case sdl.CONTROLLER_BUTTON_X:
			return e.Type == sdl.CONTROLLERBUTTONDOWN
		}
		return false
	}
	jlxOpenCalc(cfg)
	jlx.startOpen = true
	press := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_Y}
	if !jlxPad(press, cfg) || jlx.startOpen {
		t.Fatal("Y remapped to B did not go back out of Start")
	}
	if press.Button != sdl.CONTROLLER_BUTTON_Y {
		t.Fatal("the remap rewrote the event itself: JukaHub would remap it a second time")
	}
	jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: sdl.CONTROLLER_BUTTON_Y}, cfg)
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_X)
	if jlx.menu.open {
		t.Fatal("a button switched off in Accessibility opened the window's menu")
	}
	if seen != 4 {
		t.Fatalf("two presses and two releases went through the remap %d times", seen)
	}
	// A held direction's repeat is the logical button already.
	jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Which: padRepeatWhich, Button: sdl.CONTROLLER_BUTTON_DPAD_DOWN}, cfg)
	if seen != 4 {
		t.Fatal("a queued repeat was remapped a second time")
	}
	// Menu is read from the button itself: no remap can take away the one
	// way out of the JukaHub window.
	jlxRemapPad = func(*sdl.ControllerButtonEvent) bool { return true }
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_GUIDE)
	if !jlx.startOpen {
		t.Fatal("with every button switched off Menu no longer opens Start")
	}
}

func TestJukaLinuxButtonComboLetsThePadLeave(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	down := func(pad func(*sdl.ControllerButtonEvent, *Config) bool, button uint8) bool {
		return pad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: button}, cfg)
	}
	jlx.screen = jlxScreenSetup
	jlx.setup = jlxSetup{step: jlxSetupLogin, loginKind: "buttons", theme: "dark"}
	// On the row of button caps every face button is part of the combo.
	jlx.focusID = "setup:btn:A"
	for _, b := range []uint8{sdl.CONTROLLER_BUTTON_A, sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_X} {
		if !down(jlxSetupPad, b) {
			t.Fatalf("button %d was not taken for the combo", b)
		}
	}
	if got := strings.Join(jlx.setup.buttons, ","); got != "A,B,X" {
		t.Fatalf("the combo is %q", got)
	}
	// Off the row they are the buttons they always are, so the pad can press
	// Undo, go back, or pick another method. It used to be stuck here.
	for _, id := range []string{"setup:btn:undo", "setup:btn:clear", "setup:back", "setup:method:pin", "setup:next"} {
		jlx.focusID = id
		if down(jlxSetupPad, sdl.CONTROLLER_BUTTON_A) || down(jlxSetupPad, sdl.CONTROLLER_BUTTON_B) {
			t.Fatalf("on %q A or B was swallowed as combo input", id)
		}
	}
	if len(jlx.setup.buttons) != 3 {
		t.Fatalf("the combo grew to %v off its row", jlx.setup.buttons)
	}
	// The same at sign-in.
	jlx.screen = jlxScreenLogin
	jlx.users = []jlxUser{{ID: "u1", Name: "Stepan", LoginKind: "buttons"}}
	jlx.login = jlxLogin{}
	jlx.focusID = "login:btn:A"
	if !down(jlxLoginPad, sdl.CONTROLLER_BUTTON_A) || len(jlx.login.buttons) != 1 {
		t.Fatalf("A on the sign-in row was not combo input: %v", jlx.login.buttons)
	}
	jlx.focusID = "login:juka"
	if down(jlxLoginPad, sdl.CONTROLLER_BUTTON_A) || len(jlx.login.buttons) != 1 {
		t.Fatalf("A on \"Use JukaHub\" was swallowed as combo input: %v", jlx.login.buttons)
	}
}

// ── Typing ───────────────────────────────────────────────────────────────

func TestJukaLinuxKeyboardWrapsAndHasThePadsKeys(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	dir := t.TempDir()
	jlxOpenTerminal(cfg, dir)
	w := jlxWinTop()
	term := w.term
	field := jlxWinID(w, "in")
	jlx.focusID = field
	jlxKeyboardOpen("win")
	rows := jlxKbRowsNow()
	r, c, ok := jlxKbFocus()
	if !ok || rows[r][c].label != "q" {
		t.Fatalf("the keyboard opened on %q, not on the first letter", jlx.focusID)
	}
	at := func() (int, int) {
		row, col, _ := jlxKbFocus()
		return row, col
	}
	// Every edge wraps round to the other side.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_LEFT)
	if _, col := at(); col != len(rows[r])-1 {
		t.Fatalf("Left from the first key went to column %d", col)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_RIGHT)
	if _, col := at(); col != 0 {
		t.Fatalf("Right from the last key went to column %d", col)
	}
	jlx.focusID = "kbk:0:0"
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_UP)
	if row, _ := at(); row != len(rows)-1 {
		t.Fatalf("Up from the top row went to row %d of %d", row, len(rows))
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_DOWN)
	if row, _ := at(); row != 0 {
		t.Fatalf("Down from the bottom row went to row %d", row)
	}

	// The buttons are the keys a thumb wants most, as on JukaHub's keyboard.
	jlxKeyboardActivate(rows[r][c])
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_Y)
	if term.input != "q " {
		t.Fatalf("a key and Y typed %q", term.input)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_X)
	if term.input != "q" {
		t.Fatalf("X left %q", term.input)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_LEFTSHOULDER)
	if got := jlxKbRowsNow()[r][c].label; got != "Q" {
		t.Fatalf("L1 did not shift the letters: %q", got)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_LEFTSHOULDER, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER)
	if !jlx.kb.sym || jlxKbRowsNow()[r][c].label == "q" {
		t.Fatal("R1 did not turn the keys to symbols")
	}
	if _, _, ok := jlxKbFocus(); !ok {
		t.Fatalf("the highlight was lost when the keys changed: %q", jlx.focusID)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER)
	// Start is Enter: the terminal runs the line and the keyboard stays.
	term.input = "pwd"
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_START)
	if term.input != "" || term.lines[len(term.lines)-1] != dir || !jlx.kb.active {
		t.Fatalf("Start did not run the line: input %q, last line %q", term.input, term.lines[len(term.lines)-1])
	}

	// X held down goes on deleting, after a pause, until it is let go.
	term.input = "abcdef"
	now := time.Now()
	jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_X}, cfg)
	jlxHoldTick(now)
	if term.input != "abcde" || !jlx.hold.on {
		t.Fatalf("a press of X left %q (held: %v)", term.input, jlx.hold.on)
	}
	jlxHoldTick(now.Add(2 * time.Second))
	jlxHoldTick(now.Add(4 * time.Second))
	if term.input != "abc" {
		t.Fatalf("X held down left %q", term.input)
	}
	jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: sdl.CONTROLLER_BUTTON_X}, cfg)
	jlxHoldTick(now.Add(6 * time.Second))
	if term.input != "abc" || jlx.hold.on {
		t.Fatalf("X let go still deleted: %q", term.input)
	}

	// B puts the keyboard away and the focus back on the line.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_B)
	if jlx.kb.active || jlx.focusID != field {
		t.Fatalf("B left the keyboard up or the focus on %q", jlx.focusID)
	}
}

func TestJukaLinuxKeyboardRowsForWhatIsTyped(t *testing.T) {
	labels := func(row []jlxKbKey) string {
		var out []string
		for _, k := range row {
			out = append(out, k.label)
		}
		return strings.Join(out, " ")
	}
	// A terminal: Tab, the history, and what a path is made of, one press each.
	quick := jlxKbRows(false, false, "win", true, false)[0]
	if got := labels(quick); got != "Tab ↑ ↓ ~ / - . | _" {
		t.Fatalf("the terminal's quick row is %q", got)
	}
	// While a command runs, Stop is on the keyboard.
	running := jlxKbRows(false, false, "win", true, true)[0]
	if last := running[len(running)-1]; last.kind != "stop" {
		t.Fatalf("with a command running the row ends in %q", last.label)
	}
	// An email: the whole domain is one key.
	email := jlxKbRows(false, false, "email", false, false)[0]
	if email[0].insert != "@"+jlxEmailDomain {
		t.Fatalf("the email row starts with %q", email[0].insert)
	}
	// Every row is laid out on the same scale and none is wider than it.
	for _, target := range []string{"win", "email", "name"} {
		for _, sym := range []bool{false, true} {
			for i, row := range jlxKbRows(false, sym, target, target == "win", false) {
				if width := jlxKbRowWidth(row); width > 100 {
					t.Fatalf("row %d for %q is %d wide (symbols %v): %s", i, target, width, sym, labels(row))
				}
			}
		}
	}
}

func TestJukaLinuxHeldDpadRepeatsWithoutAFrame(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	oldPush, oldNow, oldTracker := padRepeatPush, padRepeatNow, padNavRepeat
	t.Cleanup(func() { padRepeatPush, padRepeatNow, padNavRepeat = oldPush, oldNow, oldTracker })
	clock := uint64(1000)
	var queued []uint8
	padRepeatHeldDirection = func() (int, int) { return 0, 1 }
	padRepeatNow = func() uint64 { return clock }
	padRepeatPush = func(button uint8) { queued = append(queued, button) }
	padNavRepeat = navRepeatTracker{}

	// The desktop draws a frame only when something changes, so the held
	// direction is followed from the tick, which runs on every turn of the loop.
	drawn := jlx.renders
	jlxTick(cfg)
	clock += uint64(a11yRepeatDelayMs()) + 1
	jlxTick(cfg)
	clock += uint64(a11yRepeatRateMs()) + 1
	jlxTick(cfg)
	if len(queued) != 2 || queued[0] != sdl.CONTROLLER_BUTTON_DPAD_DOWN {
		t.Fatalf("a held Down queued %v", queued)
	}
	if jlx.renders != drawn {
		t.Fatal("the repeat needed a frame to be drawn")
	}
	// A repeat is a press like any other: here it walks the keyboard.
	jlxOpenTerminal(cfg, t.TempDir())
	jlx.focusID = jlxWinID(jlxWinTop(), "in")
	jlxKeyboardOpen("win")
	before, _, _ := jlxKbFocus()
	jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Which: padRepeatWhich, Button: queued[0]}, cfg)
	if after, _, _ := jlxKbFocus(); after != before+1 {
		t.Fatalf("the repeat moved the highlight from row %d to row %d", before, after)
	}
}

// ── Terminal ─────────────────────────────────────────────────────────────

func TestJukaLinuxTerminalOutputAndCd(t *testing.T) {
	jlxTestDesktop(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	term := jlxNewTerm(dir)
	// Output arrives in pieces that do not end on line ends.
	for _, chunk := range []string{"first li", "ne\nsecond\nthi", "rd"} {
		if _, err := term.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if len(term.lines) != 2 || term.lines[0] != "first line" || term.lines[1] != "second" || term.partial != "third" {
		t.Fatalf("lines = %q, partial = %q", term.lines, term.partial)
	}
	for i := 0; i < jlxTermMaxLines+10; i++ {
		term.print("x")
	}
	if len(term.lines) > jlxTermMaxLines {
		t.Fatalf("the scrollback grew to %d lines", len(term.lines))
	}

	jlxTermChangeDir(term, "sub")
	if term.cwd != filepath.Join(dir, "sub") {
		t.Fatalf("cd sub left the terminal in %q", term.cwd)
	}
	jlxTermChangeDir(term, "..")
	jlxTermChangeDir(term, "no-such-folder")
	if term.cwd != dir {
		t.Fatalf("a failed cd moved the terminal to %q", term.cwd)
	}
}

func TestJukaLinuxTerminalWithAPad(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	jlxOpenTerminal(cfg, t.TempDir())
	w := jlxWinTop()
	term := w.term
	for i := 0; i < 200; i++ {
		term.print(fmt.Sprintf("line %d", i))
	}
	term.rows = 20 // what a frame has room for
	page := jlxTermPageRows(term)
	field, output := jlxWinID(w, "in"), jlxWinID(w, "out")
	jlx.focusID = field

	// Up from the line walks into the output. There Up and Down scroll a
	// line, Left and Right a page, and Down at the newest line comes back.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_UP)
	if jlx.focusID != output {
		t.Fatalf("Up from the line went to %q", jlx.focusID)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_UP, sdl.CONTROLLER_BUTTON_DPAD_UP)
	if term.scroll != 2 {
		t.Fatalf("two presses of Up scrolled back %d lines", term.scroll)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_LEFT)
	if term.scroll != 2+page {
		t.Fatalf("Left scrolled back to %d, want a page of %d more", term.scroll, page)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_RIGHT, sdl.CONTROLLER_BUTTON_DPAD_DOWN, sdl.CONTROLLER_BUTTON_DPAD_DOWN)
	if term.scroll != 0 || jlx.focusID != output {
		t.Fatalf("back at the newest line: scroll %d, focus %q", term.scroll, jlx.focusID)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_DOWN)
	if jlx.focusID != field {
		t.Fatalf("Down at the newest line went to %q", jlx.focusID)
	}
	// B is the way back from anywhere in the scrollback.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_UP, sdl.CONTROLLER_BUTTON_DPAD_UP, sdl.CONTROLLER_BUTTON_B)
	if jlx.focusID != field || term.scroll != 0 {
		t.Fatalf("B left the focus on %q, scrolled back %d", jlx.focusID, term.scroll)
	}
	// With no pointer on screen L2 and R2 page, from the line too.
	jlxPointerHide()
	jlxTestTrigger(false, 32000)
	jlxTestTrigger(false, 0)
	if term.scroll != page {
		t.Fatalf("L2 scrolled back %d lines, want a page of %d", term.scroll, page)
	}
	jlxTestTrigger(true, 32000)
	jlxTestTrigger(true, 0)
	if term.scroll != 0 {
		t.Fatalf("R2 left the view %d lines back", term.scroll)
	}

	// History lists the last commands, newest first. Picking one puts it on
	// the line; it is not run.
	for _, line := range []string{"pwd", "help"} {
		term.input = line
		jlxTermSubmit(w, cfg)
	}
	printed := len(term.lines)
	jlxTermHistoryMenu(w)
	if !jlx.menu.open || len(jlx.menu.items) != 2 || jlx.menu.items[0].label != "help" || !jlx.menu.items[0].raw {
		t.Fatalf("the history menu: %+v", jlx.menu.items)
	}
	jlx.menu.open = false
	jlx.menu.items[1].act(cfg)
	if term.input != "pwd" || len(term.lines) != printed || term.running() {
		t.Fatalf("picking a command from History ran it: input %q", term.input)
	}
	// The keyboard's arrows walk the same history.
	term.input = ""
	jlx.focusID = field
	jlxKeyboardOpen("win")
	jlxKeyboardActivate(jlxKbKey{kind: "up"})
	jlxKeyboardActivate(jlxKbKey{kind: "up"})
	if term.input != "pwd" {
		t.Fatalf("two presses of the keyboard's Up left %q on the line", term.input)
	}
	jlxKeyboardActivate(jlxKbKey{kind: "down"})
	if term.input != "help" {
		t.Fatalf("the keyboard's Down left %q on the line", term.input)
	}

	// Stop is in the window's menu and on the keyboard while a command runs.
	stopped := false
	term.job = &jlxTermJob{label: "sleep 100", cancel: func() { stopped = true }, started: time.Now()}
	jlxWinMenu(w, 10, 10)
	if jlx.menu.items[0].label != "Stop the command" {
		t.Fatalf("with a command running the window menu starts with %q", jlx.menu.items[0].label)
	}
	jlx.menu.open = false
	jlx.focusID = field
	jlxKeyboardOpen("win")
	quick := jlxKbRowsNow()[0]
	jlxKeyboardActivate(quick[len(quick)-1])
	if !stopped || !term.job.stopped.Load() {
		t.Fatal("the keyboard's Stop did not stop the command")
	}
	term.job.done.Store(true)
}

func TestJukaLinuxTerminalCompletesPaths(t *testing.T) {
	jlxTestDesktop(t)
	dir := t.TempDir()
	for _, name := range []string{"Documents", "Downloads"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"notes.txt", "my file.txt", ".hidden"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	term := jlxNewTerm(dir)
	cases := []struct{ typed, want string }{
		// One match is finished, with the space that ends a word; a folder
		// keeps its slash for the next Tab; several go as far as they agree.
		{"cat no", "cat notes.txt "},
		{"cd Doc", "cd Documents/"},
		{"cd D", "cd Do"},
		// A space in a name is escaped, and read back when typed that way.
		{"cat my", `cat my\ file.txt `},
		{`cat my\ f`, `cat my\ file.txt `},
		// Hidden files are for someone who typed the dot.
		{"cat .h", "cat .hidden "},
		// The first word of a line can be one of the terminal's own commands.
		{"pw", "pwd "},
		{"cat nothing-like-this", "cat nothing-like-this"},
	}
	for _, tc := range cases {
		term.input = tc.typed
		jlxTermComplete(term)
		if term.input != tc.want {
			t.Errorf("Tab on %q gave %q, want %q", tc.typed, term.input, tc.want)
		}
	}
	// When Tab can add nothing, the choices are listed, as a shell does.
	term.input = "cd Do"
	jlxTermComplete(term)
	if last := term.lines[len(term.lines)-1]; term.input != "cd Do" || last != "Documents/  Downloads/" {
		t.Fatalf("Tab on an ambiguous word left %q and printed %q", term.input, last)
	}
	term.input = "cat "
	jlxTermComplete(term)
	if last := term.lines[len(term.lines)-1]; strings.Contains(last, ".hidden") || !strings.Contains(last, "notes.txt") {
		t.Fatalf("Tab on an empty word listed %q", last)
	}
	// ~ is the user's own folder.
	term.input = "cd ~/Doc"
	jlxTermComplete(term)
	if term.input != "cd ~/Documents/" {
		t.Fatalf("Tab on ~/Doc gave %q", term.input)
	}
	// The real keyboard's Tab is the same key.
	w := &jlxWindow{id: 1, kind: jlxWinTerm, term: term}
	term.input = "cat no"
	jlxTermKey(w, &sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_TAB}}, nil)
	if term.input != "cat notes.txt " {
		t.Fatalf("the Tab key gave %q", term.input)
	}
}

func TestJukaLinuxTerminalOutputAsksForFewFrames(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	jlxOpenTerminal(cfg, t.TempDir())
	w := jlxWinTop()
	term := w.term
	write := func(lines int) {
		for i := 0; i < lines; i++ {
			_, _ = term.Write([]byte("a line of output\n"))
		}
	}
	t0 := time.Now()
	jlxOutputAt = time.Time{}
	jlxOutputPending.Store(false)
	frameDirtyFlag.Store(false)
	stillDirty.Store(false)

	// A thousand lines are one note for the tick, not a thousand frames.
	write(1000)
	if frameDirtyFlag.Load() {
		t.Fatal("printing asked for a frame by itself")
	}
	if !jlxOutputPending.Load() || !stillDirty.Load() {
		t.Fatal("printing left no note, or did not wake a parked loop")
	}
	jlxOutputTick(t0)
	if !frameDirtyFlag.Load() || jlxOutputPending.Load() {
		t.Fatal("the tick did not turn the output into a frame")
	}
	// The next frame for output is a tenth of a second away at the earliest.
	frameDirtyFlag.Store(false)
	write(10)
	jlxOutputTick(t0.Add(jlxOutputFrameEvery / 2))
	if frameDirtyFlag.Load() {
		t.Fatal("output drew a second frame within the same tenth of a second")
	}
	jlxOutputTick(t0.Add(jlxOutputFrameEvery))
	if !frameDirtyFlag.Load() {
		t.Fatal("output waiting for its frame never got one")
	}
	// A terminal nobody can see costs no frame, and keeps its lines.
	jlxWinMinimize(w)
	frameDirtyFlag.Store(false)
	before := len(term.lines)
	write(5)
	jlxOutputTick(t0.Add(time.Second))
	if frameDirtyFlag.Load() || len(term.lines) != before+5 {
		t.Fatalf("a minimized terminal's output drew a frame, or was lost (%d lines, want %d)", len(term.lines), before+5)
	}
}

func TestJukaLinuxTerminalLinesAreWrappedOnce(t *testing.T) {
	old := jlxWrapCache
	jlxWrapCache = map[jlxWrapKey][]string{}
	t.Cleanup(func() { jlxWrapCache = old })
	line := strings.Repeat("x", 300)
	first := jlxWrapRaw(nil, "label", line, 200, 6)
	again := jlxWrapRaw(nil, "label", line, 200, 6)
	if len(jlxWrapCache) != 1 || len(first) == 0 || len(again) != len(first) {
		t.Fatalf("the same line at the same width is in the cache %d times", len(jlxWrapCache))
	}
	// Another width is another answer.
	jlxWrapRaw(nil, "label", line, 300, 6)
	if len(jlxWrapCache) != 2 {
		t.Fatalf("a second width left %d entries", len(jlxWrapCache))
	}
	// The cache does not grow with the scrollback.
	for i := 0; i < 5000; i++ {
		jlxWrapRaw(nil, "label", fmt.Sprintf("line %d", i), 200, 6)
	}
	if len(jlxWrapCache) > 2048 {
		t.Fatalf("the wrap cache holds %d lines", len(jlxWrapCache))
	}
}

// ── Calculator, editor, the JukaHub window ───────────────────────────────

func TestJukaLinuxCalculator(t *testing.T) {
	cases := []struct {
		keys []string
		want string
	}{
		{[]string{"1", "2", "+", "3", "="}, "15"},
		{[]string{"7", "x", "6", "-", "2", "="}, "40"},
		{[]string{"1", "/", "4", "="}, "0.25"},
		{[]string{"0", ".", "1", "+", "0", ".", "2", "="}, "0.3"},
		{[]string{"9", "+", "-", "4", "="}, "5"},
		{[]string{"5", "/", "0", "="}, "Error"},
		{[]string{"5", "/", "0", "=", "8"}, "8"},
		{[]string{"1", "2", "3", "Del", "+/-"}, "-12"},
		{[]string{"5", "0", "%"}, "0.5"},
	}
	for _, tc := range cases {
		c := &jlxCalc{display: "0", fresh: true}
		for _, key := range tc.keys {
			jlxCalcPress(c, key)
		}
		if c.display != tc.want {
			t.Errorf("%v shows %q, want %q", tc.keys, c.display, tc.want)
		}
	}
}

func TestJukaLinuxEditorEdits(t *testing.T) {
	jlxTestDesktop(t)
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("alpha\r\nbeta\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	jlxOpenEditor(nil, path)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinEdit || len(w.edit.lines) != 3 || !w.edit.crlf {
		t.Fatalf("the editor did not open the file: %+v", w)
	}
	ed := w.edit
	ed.row, ed.col = 0, 5
	jlxEditInsert(w, "!")
	jlxEditNewline(w)
	jlxEditInsert(w, "gamma")
	if got := string(ed.lines[0]) + "|" + string(ed.lines[1]) + "|" + string(ed.lines[2]); got != "alpha!|gamma|beta" {
		t.Fatalf("after typing: %q", got)
	}
	// Backspace at the start of a line joins it to the one above; Delete at
	// the end of a line pulls the next one up.
	ed.col = 0
	jlxEditBackspace(w)
	if string(ed.lines[0]) != "alpha!gamma" || ed.row != 0 || ed.col != 6 {
		t.Fatalf("after the join: %q at %d,%d", string(ed.lines[0]), ed.row, ed.col)
	}
	ed.col = len(ed.lines[0])
	jlxEditDelete(w)
	if string(ed.lines[0]) != "alpha!gammabeta" || len(ed.lines) != 2 {
		t.Fatalf("after Delete: %q, %d lines", string(ed.lines[0]), len(ed.lines))
	}
	// Left from the start of a line lands at the end of the one above.
	ed.row, ed.col = 1, 0
	jlxEditMove(w, -1, 0)
	if ed.row != 0 || ed.col != len(ed.lines[0]) {
		t.Fatalf("left at a line start went to %d,%d", ed.row, ed.col)
	}

	if !ed.dirty {
		t.Fatal("the edits did not mark the text changed")
	}
	// Closing with unsaved text asks first; saving keeps the file's line ends.
	jlxWinClose(w, nil)
	if jlxWinTop() != w {
		t.Fatal("an editor with unsaved text closed without asking")
	}
	jlxEditSave(w)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "alpha!gammabeta\r\n" {
		t.Fatalf("saved %q, %v", data, err)
	}
	if _, err := os.Stat(path + ".bak"); err == nil {
		t.Fatal("saving left a .bak beside the user's file")
	}
	jlxWinClose(w, nil)
	if jlxWinTop() != nil {
		t.Fatal("the saved editor did not close")
	}
}

func TestJukaLinuxViewPointMapsIntoThePicture(t *testing.T) {
	jlxTestDesktop(t)
	if x, y := jlxViewPoint(640, 360); x != 640 || y != 360 {
		t.Fatalf("with no JukaHub window a point moved to %d,%d", x, y)
	}
	jlxOpenView(&Config{}, "")
	v := jlxViewWindow()
	if v == nil {
		t.Fatal("the JukaHub window did not open")
	}
	// The picture is half size at (100, 50): its corners are the canvas's.
	jlx.view.dst = sdl.Rect{X: 100, Y: 50, W: 640, H: 360}
	jlx.view.fresh = true
	for _, tc := range [][4]int32{{100, 50, 0, 0}, {420, 230, 640, 360}, {740, 410, 1280, 720}, {0, 0, -200, -100}} {
		if x, y := jlxViewPoint(tc[0], tc[1]); x != tc[2] || y != tc[3] {
			t.Errorf("point %d,%d maps to %d,%d, want %d,%d", tc[0], tc[1], x, y, tc[2], tc[3])
		}
	}
	if !jlxViewHasInput() {
		t.Fatal("the focused JukaHub window does not get the keys")
	}
	jlx.startOpen = true
	if jlxViewHasInput() {
		t.Fatal("JukaHub gets the keys with Start open over it")
	}
	jlx.startOpen = false
	jlxWinMinimize(v)
	if x, y := jlxViewPoint(420, 230); x != 420 || y != 230 || jlxViewHasInput() {
		t.Fatal("a minimized JukaHub window still takes the pointer or the keys")
	}
}

// ── Pick up and play ─────────────────────────────────────────────────────

func TestJukaLinuxSessionComesBackAfterARestart(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	docs := filepath.Join(jlxTestUser(t, "u1", "Stepan"), "Documents")
	note := filepath.Join(docs, "note.txt")
	if err := os.WriteFile(note, []byte("on the card\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	jlxOpenFiles(cfg, docs)
	jlxOpenTerminal(cfg, docs)
	term := jlxWinTop()
	term.term.history = []string{"ls", "make build"}
	term.term.input = "cat no"
	// A command is running when the battery goes.
	term.term.job = &jlxTermJob{label: "make build", cancel: func() {}, started: time.Now()}
	jlxOpenEditor(cfg, note)
	edit := jlxWinTop()
	edit.edit.row, edit.edit.col = 0, 2
	jlxEditInsert(edit, "ly")
	jlxWinActivate(term.id)
	jlxSessionSave(true)

	if _, err := os.Stat(jlxSessionFile("u1")); err != nil {
		t.Fatalf("the session was not written: %v", err)
	}
	draft := filepath.Join(jlxDraftDir("u1"), edit.edit.draft)
	if data, err := os.ReadFile(draft); edit.edit.draft == "" || err != nil || string(data) != "only the card\n" {
		t.Fatalf("the draft holds %q (%v)", data, err)
	}
	if data, _ := os.ReadFile(note); string(data) != "on the card\n" {
		t.Fatalf("keeping a draft changed the file itself: %q", data)
	}

	// The app is gone and started again: nothing in memory survived.
	jlx.wins, jlx.activeWin, jlx.focusID = nil, 0, ""
	jlx.session = jlxSessionState{}
	jlxSessionRestore(cfg)
	if len(jlx.wins) != 3 {
		t.Fatalf("%d windows came back, want 3", len(jlx.wins))
	}
	files, edited, shell := jlx.wins[0], jlx.wins[1], jlx.wins[2]
	if files.kind != jlxWinFiles || files.files.dir != docs {
		t.Fatalf("Files came back as kind %d in %q", files.kind, files.files.dir)
	}
	// The terminal is in its folder with its history and the line being
	// typed. What it was running is not run again.
	if shell.kind != jlxWinTerm || shell.term.cwd != docs || strings.Join(shell.term.history, "|") != "ls|make build" || shell.term.input != "cat no" {
		t.Fatalf("the terminal came back in %q with %v and %q", shell.term.cwd, shell.term.history, shell.term.input)
	}
	if shell.term.job != nil || shell.term.running() {
		t.Fatal("restoring a terminal ran its command again")
	}
	if last := shell.term.lines[len(shell.term.lines)-1]; !strings.Contains(last, "Nothing was run again") {
		t.Fatalf("the restored terminal says %q", last)
	}
	if jlxActiveWindow() != shell {
		t.Fatal("the window that had the focus did not get it back")
	}
	// The editor has its unsaved text, still unsaved, and its caret.
	ed := edited.edit
	if edited.kind != jlxWinEdit || ed.path != note || string(jlxEditText(ed)) != "only the card\n" || !ed.dirty || !ed.drafted {
		t.Fatalf("the editor came back with %q (dirty %v)", jlxEditText(ed), ed.dirty)
	}
	if ed.row != 0 || ed.col != 4 {
		t.Fatalf("the caret came back at %d,%d", ed.row, ed.col)
	}
	if data, _ := os.ReadFile(note); string(data) != "on the card\n" {
		t.Fatalf("restoring changed the file itself: %q", data)
	}
	// Save is still the only thing that writes the file, and ends the draft.
	jlxEditSave(edited)
	if data, _ := os.ReadFile(note); string(data) != "only the card\n" {
		t.Fatalf("Save wrote %q", data)
	}
	if _, err := os.Stat(draft); err == nil {
		t.Fatal("the draft outlived the save")
	}

	// A session file that cannot be read opens an empty desktop, not a crash.
	if err := os.WriteFile(jlxSessionFile("u1"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	jlx.wins, jlx.activeWin = nil, 0
	jlxSessionRestore(cfg)
	if len(jlx.wins) != 0 {
		t.Fatalf("a damaged session opened %d windows", len(jlx.wins))
	}
}

func TestJukaLinuxUnsavedTextIsKeptAsADraft(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenEditor(cfg, "")
	w := jlxWinTop()
	ed := w.edit
	kept := func() string {
		if ed.draft == "" {
			return ""
		}
		data, _ := os.ReadFile(filepath.Join(jlxDraftDir("u1"), ed.draft))
		return string(data)
	}
	jlxEditInsert(w, "first words")
	// While the typing goes on nothing is written, and the loop may not go
	// still: the draft is still owed.
	jlxSessionSave(false)
	if ed.drafted || kept() != "" {
		t.Fatalf("a draft was written in the middle of typing: %q", kept())
	}
	if !jlxDraftsPending() || jlxQuiet(time.Now()) {
		t.Fatal("the desktop counts as still with text that is in no draft")
	}
	// Two seconds after it stops, the text is on the card.
	ed.changed = time.Now().Add(-jlxDraftAfter - time.Second)
	jlxSessionSave(false)
	if !ed.drafted || kept() != "first words" {
		t.Fatalf("after a pause the draft holds %q", kept())
	}
	// Someone who never pauses still gets one every ten seconds.
	jlxEditInsert(w, " and more")
	jlxSessionSave(false)
	if ed.drafted || kept() != "first words" {
		t.Fatalf("the draft was rewritten on the next keystroke: %q", kept())
	}
	ed.since = time.Now().Add(-jlxDraftAtMost - time.Second)
	jlxSessionSave(false)
	if !ed.drafted || kept() != "first words and more" {
		t.Fatalf("after ten seconds of typing the draft holds %q", kept())
	}
	// Closing asks once. Closing again throws the text away, draft included.
	path := filepath.Join(jlxDraftDir("u1"), ed.draft)
	jlxWinClose(w, cfg)
	if jlxWinTop() != w {
		t.Fatal("an editor with unsaved text closed without asking")
	}
	jlxWinClose(w, cfg)
	if jlxWinTop() != nil {
		t.Fatal("the second close did not close the editor")
	}
	for _, left := range []string{path, path + ".bak"} {
		if _, err := os.Stat(left); err == nil {
			t.Fatalf("discarded text is still on the card: %s", filepath.Base(left))
		}
	}
}

func TestJukaLinuxAnotherUserFindsTheirOwnDesktop(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	if err := jlx.paths.ensure(); err != nil {
		t.Fatal(err)
	}
	jlx.users = []jlxUser{{ID: "u1", Name: "Stepan", LoginKind: "none"}, {ID: "u2", Name: "Jane", LoginKind: "none"}}
	signIn := func(i int) {
		jlx.current = i
		jlxDesktopStart(cfg)
	}
	signIn(0)
	jlxOpenEditor(cfg, "")
	jlxEditInsert(jlxWinTop(), "half a thought")

	// Jane signs in. Stepan's desktop is put away, not thrown away, and his
	// unsaved text is not dropped into a file he never asked for.
	signIn(1)
	if len(jlx.wins) != 0 || jlx.winUser != "u2" {
		t.Fatalf("Jane found %d of Stepan's windows", len(jlx.wins))
	}
	docs, _ := os.ReadDir(filepath.Join(jlxUserHome(jlx.paths, "u1"), "Documents"))
	if len(docs) != 0 {
		t.Fatalf("Stepan's unsaved text was written into his Documents: %v", docs[0].Name())
	}
	jlxOpenCalc(cfg)

	signIn(0)
	if len(jlx.wins) != 1 || jlx.wins[0].kind != jlxWinEdit || string(jlxEditText(jlx.wins[0].edit)) != "half a thought" || !jlx.wins[0].edit.dirty {
		t.Fatalf("Stepan came back to %d windows", len(jlx.wins))
	}
	signIn(1)
	if len(jlx.wins) != 1 || jlx.wins[0].kind != jlxWinCalc {
		t.Fatalf("Jane came back to %d windows", len(jlx.wins))
	}
}

func TestJukaLinuxWakeLeavesNothingHeld(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	jlxOpenSettings(cfg)
	w := jlxWinTop()
	hold := func() {
		jlxSetCursor(500, 300)
		jlxPointerShow()
		jlx.triggerHeld = [2]bool{true, true}
		jlx.drag = jlxDrag{win: w.id, moved: true}
		jlx.hold = jlxHold{on: true, button: sdl.CONTROLLER_BUTTON_X}
		jlx.guiDown = true
		vcursor.pressed = true
	}
	held := func() bool {
		return jlx.triggerHeld[0] || jlx.triggerHeld[1] || jlx.drag.win != 0 || jlx.hold.on || jlx.guiDown || vcursor.pressed
	}
	// A frame apart, what is held stays held.
	hold()
	jlxWakeTick(16 * time.Millisecond)
	if !held() || !jlx.pointer.shown {
		t.Fatal("an ordinary frame let go of what was held")
	}
	// The loop stood still (a sleep, a game that had the screen): the
	// releases never came, so nothing is held, and nothing jumps.
	frame := w.rect
	jlxWakeTick(5 * time.Second)
	if held() || jlx.pointer.shown {
		t.Fatal("after a sleep a trigger, a drag or a key was still held")
	}
	if vcursor.x != 500 || vcursor.y != 300 || w.rect != frame {
		t.Fatalf("after a sleep the pointer is at %v,%v and the window at %+v", vcursor.x, vcursor.y, w.rect)
	}
	// The same through the tick itself, ten seconds late.
	hold()
	jlx.lastTick = time.Now().Add(-10 * time.Second)
	jlxTick(cfg)
	if held() || vcursor.x != 500 || vcursor.y != 300 || w.rect != frame {
		t.Fatalf("a late tick left something held, or moved the pointer to %v,%v", vcursor.x, vcursor.y)
	}
}

// ── Speed and battery ────────────────────────────────────────────────────

func TestJukaLinuxDesktopLeftAloneIsStill(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	now := time.Now()
	jlxOpenSettings(cfg)
	if !jlxQuiet(now) {
		t.Fatal("a desktop with a Settings window on it is not still")
	}
	if !jlxCoversScene() {
		t.Fatal("the desktop does not count as covering the screen under it")
	}
	jlx.view.capturing = true
	if jlxCoversScene() {
		t.Fatal("the scene is not drawn in a frame that is the JukaHub window's picture")
	}
	jlx.view.capturing = false

	// Whatever moves by itself keeps the frames coming.
	moving := []struct {
		name    string
		on, off func()
	}{
		{"a notice", func() { jlx.notice = "Saved" }, func() { jlx.notice = "" }},
		{"a drag", func() { jlx.drag = jlxDrag{win: 1} }, func() { jlx.drag = jlxDrag{} }},
		{"Move", func() { jlx.adjust = jlxAdjust{win: 1} }, func() { jlx.adjust = jlxAdjust{} }},
		{"a held key", func() { jlx.hold = jlxHold{on: true} }, func() { jlx.hold = jlxHold{} }},
		{"a held trigger", func() { jlx.triggerHeld[1] = true }, func() { jlx.triggerHeld[1] = false }},
		{"output", func() { jlxOutputPending.Store(true) }, func() { jlxOutputPending.Store(false) }},
	}
	for _, m := range moving {
		m.on()
		if jlxQuiet(now) {
			t.Errorf("the desktop counts as still with %s", m.name)
		}
		m.off()
		if !jlxQuiet(now) {
			t.Errorf("the desktop does not go still again after %s", m.name)
		}
	}

	// A command counting its seconds, but only where it can be seen.
	jlxOpenTerminal(cfg, t.TempDir())
	term := jlxWinTop()
	term.term.job = &jlxTermJob{label: "sleep 100", cancel: func() {}, started: now}
	if jlxQuiet(now) {
		t.Fatal("the desktop counts as still while a command runs in view")
	}
	jlxWinMinimize(term)
	if !jlxQuiet(now) {
		t.Fatal("a command in a minimized terminal keeps the frames coming")
	}
	term.term.job.done.Store(true)
	// A list that follows the system, until a maximized window covers it.
	jlxOpenTasks(cfg)
	if jlxQuiet(now) {
		t.Fatal("the desktop counts as still with Tasks in view")
	}
	jlxOpenCalc(cfg)
	jlxWinTop().place = jlxPlaceMax
	if !jlxQuiet(now) {
		t.Fatal("Tasks behind a maximized window keeps the frames coming")
	}

	// A notice that has run out leaves with a frame of its own.
	jlxNotice("Saved", false)
	jlx.noticeUntil = time.Now().Add(-time.Second)
	frameDirtyFlag.Store(false)
	jlxTick(cfg)
	if jlx.notice != "" || !frameDirtyFlag.Load() {
		t.Fatalf("an expired notice is still %q, or left without a frame", jlx.notice)
	}
}

func TestJukaLinuxMeasuresAnIdleMinute(t *testing.T) {
	jlxTestDesktop(t)
	t0 := time.Now()
	const presses = uint64(42)
	jlxIdleTick(t0, presses)
	jlxIdleTick(t0.Add(time.Second), presses)
	started := t0.Add(time.Second + jlxIdleSettle)
	jlxIdleTick(started, presses)
	if !jlx.idle.running {
		t.Fatal("left alone, the desktop did not start measuring")
	}
	stillPresented.Add(60)
	jlx.renders += 2
	jlxIdleTick(started.Add(30*time.Second), presses)
	if jlx.idle.last != "" {
		t.Fatalf("half a minute was reported: %q", jlx.idle.last)
	}
	jlxIdleTick(started.Add(time.Minute), presses)
	if !strings.HasPrefix(jlx.idle.last, "60 frames shown in 60 s, 2 of them drawn") {
		t.Fatalf("the idle minute reads %q", jlx.idle.last)
	}
	// It is measured once per stretch of quiet; a press starts over and keeps
	// the last result to show.
	last := jlx.idle.last
	stillPresented.Add(600)
	jlxIdleTick(started.Add(5*time.Minute), presses)
	if jlx.idle.last != last {
		t.Fatalf("the same quiet was measured twice: %q", jlx.idle.last)
	}
	jlxIdleTick(started.Add(6*time.Minute), presses+1)
	if jlx.idle.running || jlx.idle.done || jlx.idle.last != last {
		t.Fatalf("a press did not start the meter over: %+v", jlx.idle)
	}
	// Something moving on the desktop is not an idle minute.
	jlxIdleTick(started.Add(7*time.Minute), presses+1)
	jlxIdleTick(started.Add(8*time.Minute), presses+1)
	if !jlx.idle.running {
		t.Fatal("the meter did not start again")
	}
	jlx.notice = "Saved"
	jlxIdleTick(started.Add(8*time.Minute+time.Second), presses+1)
	if jlx.idle.running {
		t.Fatal("the meter went on measuring with a notice on screen")
	}
}

func TestJukaLinuxTrayShowsWiFiAndBattery(t *testing.T) {
	jlxTestDesktop(t)
	pct, charging := 55, false
	jlxBatteryNow = func() (int, bool) { return pct, charging }
	jlxTrayHasWiFi = func() bool { return true }
	tray := jlxTrayNow(nil)
	if tray.battery != "55%" || tray.low || tray.charge || !tray.wifiOn {
		t.Fatalf("the tray reads %+v", tray)
	}
	// The meter takes room on the shelf, so the app icons end before it.
	wide := jlxTrayWidth(nil, tray)
	jlxTrayHasWiFi = func() bool { return false }
	if narrow := jlxTrayWidth(nil, jlxTrayNow(nil)); narrow >= wide {
		t.Fatalf("the tray is %d wide with the Wi-Fi meter and %d without", wide, narrow)
	}
	// Low is JukaHub's own level, and the charger takes the warning away.
	pct = batteryWarnNow().messagePct()
	if low := jlxTrayNow(nil); !low.low || low.charge {
		t.Fatalf("at %d%% the tray reads %+v", pct, low)
	}
	charging = true
	if plugged := jlxTrayNow(nil); plugged.low || !plugged.charge {
		t.Fatalf("on the charger the tray reads %+v", plugged)
	}
	// A PC has no battery to show.
	pct = -1
	if none := jlxTrayNow(nil); none.battery != "" {
		t.Fatalf("with no battery the tray shows %q", none.battery)
	}
}

func TestJukaLinuxLowBatterySavesWhatIsOpen(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenEditor(cfg, "")
	w := jlxWinTop()
	jlxEditInsert(w, "typed a moment ago")
	pct, charging := 60, false
	jlxBatteryNow = func() (int, bool) { return pct, charging }
	now := time.Now()
	check := func() {
		now = now.Add(jlxBatteryEvery)
		jlx.notice = ""
		jlxBatteryTick(now)
	}
	check()
	if jlx.notice != "" || w.edit.drafted {
		t.Fatalf("a healthy battery raised %q", jlx.notice)
	}
	nearlyFlat := batteryWarnNow().messagePct()
	// Getting low: said once, and everything open is written down at once,
	// text typed a moment ago included.
	for low := nearlyFlat + 1; low < 100; low++ {
		if !batteryWarnHeaderRed(low) {
			continue
		}
		pct = low
		check()
		if jlx.notice == "" || jlx.noticeBad || !w.edit.drafted {
			t.Fatalf("at %d%% the notice is %q and the draft written: %v", low, jlx.notice, w.edit.drafted)
		}
		if _, err := os.Stat(jlxSessionFile("u1")); err != nil {
			t.Fatalf("the session was not written at %d%%: %v", low, err)
		}
		check()
		if jlx.notice != "" {
			t.Fatalf("the same warning was raised twice: %q", jlx.notice)
		}
		break
	}
	// Nearly flat: said again, as a warning, and written again.
	jlxEditInsert(w, "!")
	pct = nearlyFlat
	check()
	if jlx.notice == "" || !jlx.noticeBad || !w.edit.drafted || !strings.Contains(jlx.notice, fmt.Sprint(nearlyFlat)) {
		t.Fatalf("at %d%% the notice is %q and the draft written: %v", nearlyFlat, jlx.notice, w.edit.drafted)
	}
	check()
	if jlx.notice != "" {
		t.Fatalf("the last warning was raised twice: %q", jlx.notice)
	}
	// On the charger the warnings start over.
	charging = true
	check()
	charging = false
	check()
	if jlx.notice == "" {
		t.Fatal("after charging and running down again there was no warning")
	}
}

// ── Sizes ────────────────────────────────────────────────────────────────

func TestJukaLinuxSizesFollowThePanel(t *testing.T) {
	// A size is the same number of millimetres on every handheld. The Smart
	// Pro is the reference; a Brick's pixels are a third smaller.
	densities := []struct {
		name           string
		cw, ch, pw, ph int32
		inch, want     float64
	}{
		{"Smart Pro", 1280, 720, 1280, 720, 4.96, 1},
		{"Brick", 1024, 768, 1024, 768, 3.2, 1.351},
		{"Brick Pro", 1024, 768, 1024, 768, 3.95, 1.094},
		{"a PC window", 1280, 720, 0, 0, 0, 1},
		{"a TV on a Smart Pro", 1920, 1080, 1280, 720, 4.96, 1},
		{"a panel nobody measured", 1024, 768, 1024, 768, 0, 1},
		{"a wrong row in the table", 1024, 768, 1024, 768, 1.5, jlxMaxDensity},
	}
	for _, tc := range densities {
		if got := jlxDensityFor(tc.cw, tc.ch, tc.pw, tc.ph, tc.inch); got < tc.want-0.002 || got > tc.want+0.002 {
			t.Errorf("%s: density %.3f, want %.3f", tc.name, got, tc.want)
		}
	}

	// Text: the 1024-wide canvas draws type at 0.8, on a panel a third
	// denser. A Brick's roles step up until they are at least 0.7 of their
	// size on the Smart Pro; a Brick Pro's are large enough as they are.
	compact := [jlxRoleCount]int{12, 13, 14, 18, 22}
	same := [jlxRoleCount]int{jlxRoleCaption, jlxRoleLabel, jlxRoleBody, jlxRoleHeading, jlxRoleTitle}
	brickLift := jlxRoleLift(jlxDensityFor(1024, 768, 1024, 768, 3.2), compact)
	if want := [jlxRoleCount]int{jlxRoleBody, jlxRoleHeading, jlxRoleHeading, jlxRoleTitle, jlxRoleTitle}; brickLift != want {
		t.Errorf("a Brick draws the roles as %v, want %v", brickLift, want)
	}
	if got := jlxRoleLift(jlxDensityFor(1024, 768, 1024, 768, 3.95), compact); got != same {
		t.Errorf("a Brick Pro draws the roles as %v, want them unchanged", got)
	}
	if got := jlxRoleLift(1, [jlxRoleCount]int{14, 16, 18, 22, 28}); got != same {
		t.Errorf("the reference panel draws the roles as %v", got)
	}

	// Boxes: scaled by the density, and never smaller than the text in them.
	jlxTestPanel(t, 1280, 720, 4.96, true, true)
	smartPro := *jlxM()
	jlxTestPanel(t, 1024, 768, 3.2, true, false)
	brick := *jlxM()
	if smartPro.density != 1 || !smartPro.compact || smartPro.titleH != 36 || smartPro.bar != 60 {
		t.Errorf("the Smart Pro's metrics: %+v", smartPro)
	}
	mm := func(px int32, ppi float64) float64 { return float64(px) / ppi * 25.4 }
	for _, box := range []struct {
		name           string
		onPro, onBrick int32
	}{
		{"title bar", smartPro.titleH, brick.titleH},
		{"shelf", smartPro.bar, brick.bar},
		{"resize corner", smartPro.grip, brick.grip},
		{"desktop icon", smartPro.tile, brick.tile},
	} {
		a, b := mm(box.onPro, 296.1), mm(box.onBrick, 400)
		if b < a*0.97 || b > a*1.03 {
			t.Errorf("the %s is %.2f mm on a Smart Pro and %.2f mm on a Brick", box.name, a, b)
		}
	}
	for _, m := range []jlxMetrics{smartPro, brick} {
		lh := m.lineH
		if m.keyH < lh[jlxRoleHeading] || m.btnH < lh[jlxRoleLabel] || m.titleH < lh[jlxRoleLabel] || m.rowH < lh[jlxRoleBody] ||
			m.menuRowH < lh[jlxRoleBody] || m.fieldH < lh[jlxRoleBody] || m.row2H < lh[jlxRoleBody]+lh[jlxRoleCaption] || m.bar < lh[jlxRoleLabel]+lh[jlxRoleCaption] {
			t.Errorf("a box is smaller than its text at density %.2f: %+v", m.density, m)
		}
	}
	if got := jlxS(100); got != 135 || jlxUnscale(got) != 100 {
		t.Errorf("100 reference pixels are %d on a Brick, and back %d", got, jlxUnscale(got))
	}
}

// jlxTestScreens walks every screen of the desktop and calls shot when each
// is set up: setup, sign-in, the desktop, Start, every app, the menus, the
// switcher, Move and the keyboard.
func jlxTestScreens(g *jlxTestRig, shot func(name string)) {
	cfg := g.cfg
	jlx.users = []jlxUser{{ID: "u1", Name: "Stepan", Email: "stepan@jukalang.com", LoginKind: "pin", Theme: "dark"}}
	jlx.current = 0

	jlx.screen = jlxScreenSetup
	jlx.setup = jlxSetup{step: jlxSetupWelcome, theme: "dark", loginKind: "pin"}
	jlx.focusID = "setup:next"
	shot("setup-welcome")
	jlx.setup.step = jlxSetupAccount
	jlx.setup.email, jlx.setup.accountPass = "stepan", "long-enough"
	jlx.focusID = "setup:field:email"
	shot("setup-account")
	jlxKeyboardOpen("email")
	shot("setup-account-typing")
	jlxKeyboardClose()
	jlx.setup.err = "Use an email ending in @" + jlxEmailDomainDisplay + "."
	shot("setup-account-error")
	jlx.setup.err = ""
	jlx.setup.step = jlxSetupName
	jlx.setup.name = "Stepan"
	jlx.focusID = "setup:field:name"
	shot("setup-name")
	jlx.setup.step = jlxSetupLogin
	jlx.setup.pin = "1234"
	jlx.setup.pattern = []int{0, 1, 4, 7}
	jlx.setup.buttons = []string{"A", "B", "X"}
	jlx.setup.loginPass = "open"
	for _, kind := range []string{"pin", "pattern", "buttons", "password", "none"} {
		jlx.setup.loginKind = kind
		jlx.focusID = jlxSetupSecretFocus()
		shot("setup-signin-" + kind)
	}
	jlx.setup.step = jlxSetupTheme
	jlx.focusID = "setup:next"
	shot("setup-look")

	jlx.users = append(jlx.users, jlxUser{ID: "u2", Name: "Little Jane", Email: "little.jane@jukalang.com", LoginKind: "pattern", Theme: "dark"})
	jlx.screen = jlxScreenLogin
	jlx.login = jlxLogin{pick: true}
	jlx.focusID = "login:user:0"
	shot("signin-pick")
	for _, kind := range []string{"pin", "pattern", "buttons", "password", "none"} {
		jlx.users[0].LoginKind = kind
		jlx.login = jlxLogin{entry: "12", pattern: []int{0, 1, 4}, buttons: []string{"A", "B"}}
		jlx.focusID = jlxLoginFocus()
		shot("signin-" + kind)
	}
	jlx.users[0].LoginKind = "password"
	jlx.login = jlxLogin{entry: "open", err: "That did not match. Try again."}
	jlxKeyboardOpen("loginEntry")
	shot("signin-password-typing")
	jlxKeyboardClose()
	jlx.users[0].LoginKind = "pin"
	jlx.users = jlx.users[:1]
	jlx.login = jlxLogin{}

	jlx.screen = jlxScreenDesktop
	jlx.winUser = "u1"
	jlx.focusID = "dapp:0"
	shot("desktop")
	for _, edge := range []string{"top", "left", "right"} {
		jlx.state.Taskbar = edge
		shot("desktop-shelf-" + edge)
	}
	jlx.state.Taskbar = "bottom"
	jlx.state.Collapsed = true
	shot("desktop-shelf-hidden")
	jlx.state.Collapsed = false
	jlx.state.Pins = "files,terminal,editor,calc,tasks,store,settings,camera,juka"
	shot("desktop-shelf-belt")
	if !jlx.beltOn {
		g.t.Error("nine pinned apps did not turn the shelf into a belt")
	}
	jlx.state.Pins = ""
	jlx.users[0].Accent = "rose"
	shot("desktop-rose")
	jlx.users[0].Accent = ""
	jlx.users[0].Theme = "highcontrast"
	shot("desktop-highcontrast")
	jlx.users[0].Theme = "dark"
	jlx.state.Wallpaper = ""
	// The global top bar's menu and its Control Center quick-settings panel.
	jlxOpenGlobalMenu(screenWidth/2, jlxTopBarH()+jlxS(4))
	shot("global-menu")
	jlx.menu.open = false
	jlx.focusID = "gmb:control"
	jlxControlCenterOpen()
	shot("control-center")
	jlxControlCenterClose()
	// The tray clock's month card, on this month and the next one.
	jlx.focusID = "tb:clock"
	jlxClockOpen()
	shot("clock")
	jlxClockStep(1)
	shot("clock-next-month")
	jlxClockClose()
	// The same card under a top shelf (it opens below it) and on a vertical
	// shelf, where the clock has its own control.
	for _, edge := range []string{"top", "left"} {
		jlx.state.Taskbar = edge
		jlx.focusID = "tb:clock"
		jlxClockOpen()
		shot("clock-shelf-" + edge)
		jlxClockClose()
	}
	jlx.state.Taskbar = "bottom"
	// The bare desktop's own menu.
	jlxOpenDesktopMenu(screenWidth/2, screenHeight/2)
	shot("desktop-menu")
	jlx.menu.open = false
	jlx.startOpen = true
	jlx.focusID = "start:app:0"
	shot("start")
	jlx.startOpen = false

	home := jlxUserHome(jlx.paths, "u1")
	docs := filepath.Join(home, "Documents")
	note := filepath.Join(docs, "notes.txt")
	_ = os.WriteFile(note, []byte("Shopping\n- batteries\n- a longer line of text that runs on for a while, to show what a long line does in a narrow window\n"), 0o600)
	for i := 0; i < 14; i++ {
		_ = os.WriteFile(filepath.Join(home, fmt.Sprintf("save-%02d.srm", i)), []byte("x"), 0o600)
	}
	jlxOpenFiles(cfg, home)
	shot("files")
	jlxWinMenu(jlxWinTop(), 40, 60)
	shot("files-menu")
	jlx.menu.open = false
	jlxOpenTerminal(cfg, home)
	term := jlxWinTop()
	for i := 0; i < 40; i++ {
		term.term.print(fmt.Sprintf("-rw------- 1 juka juka %5d Dec 10 21:40 save-%02d.srm with a name long enough to need a second row on a narrow panel", 100*i, i))
	}
	term.term.history = []string{"ls -la", "cd Documents", "cat notes.txt"}
	term.term.input = "cat no"
	jlx.focusID = jlxWinID(term, "in")
	shot("terminal")
	jlx.focusID = jlxWinID(term, "out")
	term.term.scroll = 3
	shot("terminal-scrollback")
	term.term.scroll = 0
	jlx.focusID = jlxWinID(term, "in")
	jlxKeyboardOpen("win")
	shot("terminal-keyboard")
	jlx.kb.sym = true
	shot("terminal-keyboard-symbols")
	jlxKeyboardClose()
	jlxTermHistoryMenu(term)
	shot("terminal-history")
	jlx.menu.open = false
	jlxWinMenu(term, 40, 60)
	shot("window-menu")
	jlx.menu.open = false
	jlxAdjustBegin(term, false)
	shot("move")
	jlxAdjustEnd(true)
	jlxAdjustBegin(term, true)
	shot("resize")
	jlxAdjustEnd(true)
	jlxWinSetPlace(term, jlxPlaceLeft)
	shot("terminal-snapped")
	jlxWinSetPlace(term, jlxPlaceMax)
	jlxOpenEditor(cfg, note)
	edit := jlxWinTop()
	jlxEditInsert(edit, "!")
	shot("editor")
	jlx.focusID = jlxWinID(edit, "text")
	jlxKeyboardOpen("win")
	shot("editor-keyboard")
	jlxKeyboardClose()
	jlxOpenSettings(cfg)
	shot("settings")
	jlxOpenThemes(cfg)
	jlx.focusID = jlxWinID(jlxWinTop(), "row:0")
	shot("themes")
	jlx.users[0].Accent = "emerald"
	jlx.focusID = jlxWinID(jlxWinTop(), "accent:emerald")
	shot("themes-emerald")
	jlx.users[0].Accent = ""
	jlx.users[0].Theme = "light"
	shot("themes-light")
	jlx.users[0].Theme = "highcontrast"
	jlx.focusID = jlxWinID(jlxWinTop(), fmt.Sprintf("row:%d", jlxThemeIndex("highcontrast")))
	shot("themes-highcontrast")
	jlx.users[0].Theme = "dark"
	jlxWinClose(jlxWinTop(), cfg)
	jlxOpenWallpapers(cfg)
	jlx.focusID = jlxWinID(jlxWinTop(), "row:1")
	shot("wallpapers")
	jlxWinClose(jlxWinTop(), cfg)
	jlxOpenCalc(cfg)
	shot("calculator")
	jlxOpenTasks(cfg)
	shot("tasks")
	sample := []jlxApp{{Name: "Example", Version: "1.0", Scene: "Notes", Description: "A sample app with a description long enough to be cut short"}}
	jlxOpenStore(cfg)
	jlx.store = sample
	shot("store")
	jlxOpenCamera(cfg)
	shot("camera")
	jlxOpenView(cfg, "")
	shot("jukahub-window")
	jlxWinClose(jlxWinTop(), cfg)
	jlxSwitcherOpen(1)
	shot("switcher")
	jlxSwitcherClose()
	jlx.startOpen = true
	jlx.focusID = "start:win:0"
	shot("start-with-windows")
	jlx.startOpen = false
	jlxOpenTaskbarMenu(screenWidth-80, screenHeight-80)
	shot("shelf-menu")
	jlx.taskbarMenu = false
	jlx.pendingApp = &jlxApp{Name: "Example", Exec: "/mnt/SDCARD/Apps/example/run.sh"}
	jlx.focusID = "confirm:run"
	shot("confirm")
	jlx.pendingApp = nil
	// The Task view: four cards, with windows on three workspaces.
	if len(jlx.wins) > 2 {
		jlx.wins[0].workspace = 1
		jlx.wins[1].workspace = 2
		jlx.wins[2].workspace = 3
	}
	jlx.workspace = 0
	jlxTaskViewOpen()
	shot("taskview")
	jlxTaskViewClose()
	for _, w := range jlx.wins {
		w.workspace = 0
	}
	jlx.workspace = 0
	// The notification center, its rows and quick settings, and one banner.
	jlxNc.reset()
	jlxNotify("JukaLinux", "Update ready", "Version 2.0 is ready to install.", "juka", jlxUrgencyInfo)
	jlxNotify("JukaHub", "Download finished", "A new update is ready to install.", "juka", jlxUrgencySuccess)
	jlxNotify("JukaLinux", "Battery 14%. Plug in now.", "", "alert", jlxUrgencyWarning)
	jlxNotifyPanelOpen()
	shot("notifications")
	jlxNotifyPanelClose()
	jlxNc.reset()
	jlxNotify("JukaLinux", "Update ready", "Version 2.0 is ready to install.", "juka", jlxUrgencyInfo)
	shot("notification-banner")
	jlxNc.reset()
	jlxNotice("Battery 14%. What is open is saved as you go.", false)
	shot("notice")
	jlx.notice = ""
	jlxWinCloseAll()
}

// jlxTestOwner is which part of the desktop a control belongs to: a window,
// Start, the shelf, a menu. Controls of one owner may not overlap.
func jlxTestOwner(id string) string {
	if i := strings.IndexByte(id, ':'); i > 0 {
		return id[:i]
	}
	return id
}

// TestJukaLinuxEveryScreenFitsEveryPanel draws every screen for the Smart Pro
// (1280x720) and the Brick (1024x768) at the default text size and at the
// largest, and checks what a look at a screenshot would: nothing is off the
// panel, no two controls of the same window lie over each other, and every
// control and keyboard key is at least as tall as its text. With JLX_SHOTS
// set to a folder it also writes each frame there as a PNG, to be looked at.
func TestJukaLinuxEveryScreenFitsEveryPanel(t *testing.T) {
	panels := []struct {
		tag    string
		w, h   int32
		inch   float64
		sticks bool
	}{
		{"smartpro-1280x720", 1280, 720, 4.96, true},
		{"brick-1024x768", 1024, 768, 3.2, false},
	}
	for _, panel := range panels {
		for _, scale := range []float64{1.0, 1.45} {
			tag := fmt.Sprintf("%s-text%d", panel.tag, int(scale*100+0.5))
			t.Run(tag, func(t *testing.T) {
				g := newJlxTestRig(t, panel.w, panel.h, panel.inch, true, panel.sticks)
				jlxTestTextSize(t, scale)
				var texts []sdl.Rect
				var words []string
				jlxTextSeen = func(text string, at sdl.Rect) {
					// Text inside a window's body is cut to the body by the
					// renderer; what is checked here is everything else.
					if !jlx.clipOn {
						texts = append(texts, at)
						words = append(words, text)
					}
				}
				t.Cleanup(func() { jlxTextSeen = nil })
				shots := os.Getenv("JLX_SHOTS")
				count, textCount, controlCount := 0, 0, 0
				jlxTestScreens(g, func(name string) {
					// Two frames: the first places the focus, the second shows it.
					g.frame()
					texts, words = texts[:0], words[:0]
					g.frame()
					count++
					if shots != "" {
						g.png(filepath.Join(shots, fmt.Sprintf("%s-%02d-%s.png", tag, count, name)))
					}
					if len(jlx.hits) == 0 {
						t.Errorf("%s: nothing on screen can be pressed", name)
					}
					m := jlxM()
					textCount += len(texts)
					controlCount += len(jlx.nav)
					for i, at := range texts {
						if at.X < 0 || at.Y < 0 || at.X+at.W > screenWidth || at.Y+at.H > screenHeight {
							t.Errorf("%s: %q is drawn off the panel at %+v", name, words[i], at)
						}
					}
					for _, h := range jlx.hits {
						if h.rect.X < 0 || h.rect.Y < 0 || h.rect.X+h.rect.W > screenWidth || h.rect.Y+h.rect.H > screenHeight {
							t.Errorf("%s: %q is off the panel at %+v", name, h.id, h.rect)
						}
						if strings.HasPrefix(h.id, "gmb:") {
							barH := jlxTopBarH()
							if h.rect.X < 0 || h.rect.Y < 0 || h.rect.X+h.rect.W > screenWidth || h.rect.Y+h.rect.H > barH {
								t.Errorf("%s: top bar control %q %+v is outside the top bar (height %d)", name, h.id, h.rect, barH)
							}
						}
					}
					// The Control Center's controls belong inside its panel, below
					// the global top bar.
					if strings.HasPrefix(name, "control-center") {
						var card sdl.Rect
						for _, h := range jlx.hits {
							if h.id == "cc:card" {
								card = h.rect
							}
						}
						if card.W < 1 || card.H < 1 {
							t.Errorf("%s: the Control Center has no bounds", name)
						} else {
							if card.Y < jlxTopBarH() {
								t.Errorf("%s: the Control Center starts at %d over the %d-high top bar", name, card.Y, jlxTopBarH())
							}
							for _, h := range jlx.hits {
								if !strings.HasPrefix(h.id, "cc:") || h.id == "cc:bg" || h.id == "cc:card" {
									continue
								}
								if h.rect.X < card.X || h.rect.Y < card.Y || h.rect.X+h.rect.W > card.X+card.W || h.rect.Y+h.rect.H > card.Y+card.H {
									t.Errorf("%s: %q %+v is outside the Control Center %+v", name, h.id, h.rect, card)
								}
							}
						}
					}
					// The clock card's controls belong inside its card, not only
					// inside the panel: a footer that slipped out would still
					// pass the panel check above.
					if strings.HasPrefix(name, "clock") {
						var card sdl.Rect
						for _, h := range jlx.hits {
							if h.id == "clock:card" {
								card = h.rect
							}
						}
						if card.W < 1 || card.H < 1 {
							t.Errorf("%s: the clock card has no bounds", name)
						}
						for _, h := range jlx.hits {
							if !strings.HasPrefix(h.id, "clock:") || h.id == "clock:bg" || h.id == "clock:card" {
								continue
							}
							if h.rect.X < card.X || h.rect.Y < card.Y || h.rect.X+h.rect.W > card.X+card.W || h.rect.Y+h.rect.H > card.Y+card.H {
								t.Errorf("%s: %q %+v is outside the clock card %+v", name, h.id, h.rect, card)
							}
						}
					}
					for i, a := range jlx.nav {
						if a.rect.W < jlxS(16) || a.rect.H < jlxS(16) {
							t.Errorf("%s: %q is only %dx%d", name, a.id, a.rect.W, a.rect.H)
						}
						if strings.HasPrefix(a.id, "kbk:") && a.rect.H < m.lineH[jlxRoleCaption] {
							t.Errorf("%s: key %q is %d high, lower than its label (%d)", name, a.id, a.rect.H, m.lineH[jlxRoleCaption])
						}
						for _, b := range jlx.nav[i+1:] {
							if jlxTestOwner(a.id) != jlxTestOwner(b.id) {
								continue
							}
							if cut, ok := a.rect.Intersect(&b.rect); ok && cut.W > 2 && cut.H > 2 {
								t.Errorf("%s: %q %+v lies over %q %+v", name, a.id, a.rect, b.id, b.rect)
							}
						}
					}
				})
				if count < 40 || textCount < 10*count || controlCount < 5*count {
					t.Fatalf("only %d screens, %d pieces of text and %d controls were checked", count, textCount, controlCount)
				}
				t.Logf("%d screens, %d pieces of text and %d controls checked", count, textCount, controlCount)
				// A long line of output is cut into rows that fit, in order.
				line := strings.Repeat("0123456789", 30)
				rows := jlxWrapRaw(g.cfg, "label", line, 300, 6)
				if len(rows) < 2 || len(rows) > 6 || !strings.HasPrefix(line, strings.Join(rows, "")) {
					t.Fatalf("a long line was wrapped into %d rows", len(rows))
				}
				for _, row := range rows {
					if jlxTextWidthRaw(g.cfg, "label", row) > 300 {
						t.Fatalf("a wrapped row is wider than its window: %q", row)
					}
				}
			})
		}
	}
}

// TestJukaLinuxMouseAndKeyboardStillDriveIt is the other half of the pad
// work: in a PC window the desktop is still a mouse's and a keyboard's.
func TestJukaLinuxMouseAndKeyboardStillDriveIt(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	cfg := g.cfg
	jlxOpenSettings(cfg)
	w := jlxWinTop()
	g.frame()
	if w.place != jlxPlaceNormal {
		t.Fatal("in a PC window a new window did not float")
	}
	// The title bar drags the window; the pointer is on screen for it.
	title, ok := sdl.Rect{}, false
	for _, h := range jlx.hits {
		if h.id == jlxWinID(w, "title") {
			title, ok = h.rect, true
		}
	}
	if !ok {
		t.Fatal("the window drew no title bar")
	}
	from := w.rect
	x, y := title.X+title.W/3, title.Y+title.H/2
	jlxMouseMotion(x, y)
	jlxPointerDown(x, y, false, cfg)
	jlxMouseMotion(x+90, y+40)
	jlxPointerUp(x+90, y+40)
	if !jlx.pointer.shown || w.rect.X != from.X+90 || w.rect.Y != from.Y+40 {
		t.Fatalf("a drag by the title bar moved the window from %+v to %+v", from, w.rect)
	}
	// A click presses the row under it; the wheel scrolls the list.
	g.frame()
	rowIndex := -1
	for i, r := range jlxSettingsRows(cfg) {
		if r.label == "Hide the shelf" {
			rowIndex = i
			break
		}
	}
	if rowIndex < 0 {
		t.Fatal("Settings drew no \"Hide the shelf\" row")
	}
	row, found := jlxNavByID(jlxWinID(w, "row:"+fmt.Sprintf("%d", rowIndex)))
	if !found {
		t.Fatalf("Settings drew no row %d", rowIndex)
	}
	hidden := jlx.state.Collapsed
	cx, cy := row.center()
	jlxMouseMotion(cx, cy)
	jlxPointerDown(cx, cy, false, cfg)
	jlxPointerUp(cx, cy)
	if jlx.state.Collapsed == hidden {
		t.Fatal("a click on \"Hide the shelf\" did nothing")
	}
	jlx.state.Collapsed = hidden
	g.frame()
	jlxWheel(-1, cfg)
	g.frame()
	if w.scroll == 0 && w.rows < jlxSettingsCount {
		t.Fatal("the wheel did not scroll a list longer than its window")
	}
	// A right click on the title bar opens the window's menu.
	g.frame()
	jlxPointerDown(w.rect.X+w.rect.W/3, w.rect.Y+jlxM().titleH/2, true, cfg)
	if !jlx.menu.open {
		t.Fatal("a right click on the title bar did not open the window's menu")
	}
	jlx.menu.open = false

	// Keys: Alt+Tab switches, typing goes to the terminal, Enter runs the
	// line, Esc closes what is open.
	key := func(sym sdl.Keycode, mod uint16) {
		jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sym, Mod: mod}}, cfg)
	}
	altUp := func() {
		jlxKeyUp(&sdl.KeyboardEvent{Type: sdl.KEYUP, Keysym: sdl.Keysym{Sym: sdl.K_LALT}}, cfg)
	}
	dir := t.TempDir()
	jlxOpenTerminal(cfg, dir)
	term := jlxWinTop()
	g.frame()
	key(sdl.K_TAB, sdl.KMOD_LALT)
	if !jlx.switcher.open {
		t.Fatal("Alt+Tab did not open the window switcher")
	}
	altUp()
	if jlxActiveWindow() != w {
		t.Fatal("letting go of Alt+Tab did not switch windows")
	}
	key(sdl.K_TAB, sdl.KMOD_LALT)
	altUp()
	if jlxActiveWindow() != term {
		t.Fatal("Alt+Tab did not come back")
	}
	g.frame()
	jlxWinText(term, "pwd")
	key(sdl.K_RETURN, 0)
	if last := term.term.lines[len(term.term.lines)-1]; last != dir {
		t.Fatalf("Enter did not run the line: the last line is %q", last)
	}
	jlx.startOpen = true
	key(sdl.K_ESCAPE, 0)
	if jlx.startOpen {
		t.Fatal("Esc did not close Start")
	}
}

// TestJukaLinuxWholeShellWithAPadOnly drives the desktop from first run to an
// empty desktop with the D-pad, the face buttons, the shoulders, L2 and Menu,
// on a Brick (no sticks) and on a Smart Pro: set up, sign in, open two
// windows, move one, resize it, switch, type a command, scroll its output,
// close both. No pointer is shown and no key of a keyboard is pressed.
func TestJukaLinuxWholeShellWithAPadOnly(t *testing.T) {
	const (
		a, b, x     = sdl.CONTROLLER_BUTTON_A, sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_X
		start, menu = sdl.CONTROLLER_BUTTON_START, sdl.CONTROLLER_BUTTON_GUIDE
		l1, r1      = sdl.CONTROLLER_BUTTON_LEFTSHOULDER, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER
		up          = sdl.CONTROLLER_BUTTON_DPAD_UP
		left, right = sdl.CONTROLLER_BUTTON_DPAD_LEFT, sdl.CONTROLLER_BUTTON_DPAD_RIGHT
	)
	panels := []struct {
		name   string
		w, h   int32
		inch   float64
		sticks bool
	}{
		{"Brick", 1024, 768, 3.2, false},
		{"Smart Pro", 1280, 720, 4.96, true},
	}
	for _, panel := range panels {
		t.Run(panel.name, func(t *testing.T) {
			g := newJlxTestRig(t, panel.w, panel.h, panel.inch, true, panel.sticks)
			jlx.users = nil
			jlxSetupStart(g.cfg, false)
			g.frame()

			// Set up: the account, the name, a PIN, the look.
			g.press(a)
			if jlx.setup.step != jlxSetupAccount || !jlx.kb.active {
				t.Fatalf("Get started led to step %d (keyboard up: %v)", jlx.setup.step, jlx.kb.active)
			}
			g.typeText("stepan")
			g.key("@" + jlxEmailDomain)
			g.press(start)
			if jlx.kb.target != "accountPass" {
				t.Fatalf("Start on the email went on to %q", jlx.kb.target)
			}
			g.typeText("handheld")
			g.press(start)
			if jlx.setup.step != jlxSetupName || jlx.setup.name != "Stepan" {
				t.Fatalf("the account step led to step %d (%q): %s", jlx.setup.step, jlx.setup.name, jlx.setup.err)
			}
			g.walk("setup:next")
			g.press(a)
			if jlx.setup.step != jlxSetupLogin {
				t.Fatalf("the name step led to step %d: %s", jlx.setup.step, jlx.setup.err)
			}
			for _, digit := range []string{"2", "5", "8", "0"} {
				g.walk("setup:pin:" + digit)
				g.press(a)
			}
			g.press(start)
			if jlx.setup.step != jlxSetupTheme {
				t.Fatalf("the PIN %q led to step %d: %s", jlx.setup.pin, jlx.setup.step, jlx.setup.err)
			}
			g.walk("setup:next")
			g.press(a)
			if jlx.screen != jlxScreenDesktop || len(jlx.users) != 1 || jlx.users[0].Email != "stepan@jukalang.com" {
				t.Fatalf("setup ended on screen %d with %d users: %s", jlx.screen, len(jlx.users), jlx.setup.err)
			}
			if saved, err := jlxLoadUsers(jlx.paths); err != nil || len(saved) != 1 || !jlxVerifyLogin(saved[0], "2580") {
				t.Fatalf("the account on the card: %+v, %v", saved, err)
			}

			// Lock from Start, then sign in with the PIN.
			g.press(menu)
			if !jlx.startOpen {
				t.Fatal("Menu did not open Start")
			}
			g.walk("start:lock")
			g.press(a)
			if jlx.screen != jlxScreenLogin {
				t.Fatalf("Lock led to screen %d", jlx.screen)
			}
			for _, digit := range []string{"2", "5", "8", "0"} {
				g.walk("login:pin:" + digit)
				g.press(a)
			}
			g.press(start)
			if jlx.screen != jlxScreenDesktop {
				t.Fatalf("the PIN did not sign in: %s", jlx.login.err)
			}

			// Two windows: a terminal from its desktop icon, Files from Start.
			g.walk("dapp:1")
			g.press(a)
			shell := jlxActiveWindow()
			if shell == nil || shell.kind != jlxWinTerm || shell.place != jlxPlaceNormal {
				t.Fatalf("the Terminal icon opened %+v", shell)
			}
			area := jlxWorkArea()
			half := area.W / 2
			if frame := jlxWinFrame(shell); frame != (sdl.Rect{X: area.X, Y: area.Y, W: half, H: area.H}) {
				t.Fatalf("the Terminal icon opened at %+v, want the left half %+v", frame, sdl.Rect{X: area.X, Y: area.Y, W: half, H: area.H})
			}
			g.press(menu)
			g.walk("start:app:0")
			g.press(a)
			files := jlxActiveWindow()
			if files == nil || files.kind != jlxWinFiles || len(jlx.wins) != 2 {
				t.Fatalf("Start's first app opened %+v (%d windows)", files, len(jlx.wins))
			}

			// Move it, then resize it, from its menu.
			step := jlxS(24)
			g.press(x)
			g.walk(g.menuRow("Move"))
			g.press(a)
			if jlx.adjust.win != files.id || files.place != jlxPlaceNormal {
				t.Fatalf("Move did not start: %+v, place %d", jlx.adjust, files.place)
			}
			from := files.rect
			g.press(left, left, a)
			if jlx.adjust.win != 0 || files.rect.X != from.X-2*step || files.rect.Y != from.Y {
				t.Fatalf("moved from %+v to %+v", from, files.rect)
			}
			g.press(x)
			g.walk(g.menuRow("Resize"))
			g.press(a)
			from = files.rect
			g.press(right, right, up, a)
			if jlx.adjust.win != 0 || files.rect.W != from.W+2*step || files.rect.H != from.H-step || files.rect.X != from.X {
				t.Fatalf("resized from %+v to %+v", from, files.rect)
			}

			// Switch back to the terminal.
			g.press(r1)
			if !jlx.switcher.open {
				t.Fatal("R1 did not open the switcher")
			}
			g.press(a)
			if jlxActiveWindow() != shell {
				t.Fatal("the switcher did not bring the terminal forward")
			}

			// Type a command and run it; run it again from the history until
			// there is more output than the window shows.
			field := jlxWinID(shell, "in")
			g.walk(field)
			g.press(a)
			if !jlx.kb.active || jlx.kb.target != "win" {
				t.Fatal("A on the line did not open the keyboard")
			}
			g.typeText("help")
			if shell.term.input != "help" {
				t.Fatalf("typing help left %q on the line", shell.term.input)
			}
			g.press(start)
			if shell.term.input != "" || len(shell.term.history) != 1 {
				t.Fatalf("Start did not run the line: %q, history %v", shell.term.input, shell.term.history)
			}
			g.key("↑")
			g.press(start)
			for i := 0; i < 14; i++ {
				g.press(a, start)
			}
			if shell.term.running() {
				t.Fatal("help started a program")
			}
			g.press(b)
			if jlx.kb.active || jlx.focusID != field {
				t.Fatalf("B left the keyboard up, or the focus on %q", jlx.focusID)
			}

			// Scroll the output: the D-pad a line at a time, L2 a page.
			g.press(up)
			if jlx.focusID != jlxWinID(shell, "out") {
				t.Fatalf("Up from the line went to %q", jlx.focusID)
			}
			g.press(up, up, up)
			if shell.term.scroll != 3 {
				t.Fatalf("three presses of Up scrolled back %d lines (%d lines, %d rows)", shell.term.scroll, len(shell.term.lines), shell.term.rows)
			}
			jlxTestTrigger(false, 32000)
			jlxTestTrigger(false, 0)
			g.frame()
			if shell.term.scroll <= 3 {
				t.Fatalf("L2 did not page back: %d", shell.term.scroll)
			}
			g.press(b)
			if shell.term.scroll != 0 || jlx.focusID != field {
				t.Fatalf("B did not come back to the line: scroll %d, focus %q", shell.term.scroll, jlx.focusID)
			}

			// Close the terminal from its menu, Files from the switcher.
			g.press(x)
			g.walk(g.menuRow("Close"))
			g.press(a)
			if len(jlx.wins) != 1 || jlxActiveWindow() != files {
				t.Fatalf("closing the terminal left %d windows", len(jlx.wins))
			}
			g.press(l1, left, x)
			if len(jlx.wins) != 0 || jlx.switcher.open {
				t.Fatalf("closing Files from the switcher left %d windows", len(jlx.wins))
			}
			g.frame()
			if !strings.HasPrefix(jlx.focusID, "dapp:") && !strings.HasPrefix(jlx.focusID, "tb:") {
				t.Fatalf("on the empty desktop the focus is on %q", jlx.focusID)
			}
			if jlx.pointer.shown || vcursor.active {
				t.Fatal("a pointer came on screen though nothing moved one")
			}
		})
	}
}
