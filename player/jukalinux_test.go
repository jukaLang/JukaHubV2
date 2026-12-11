package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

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
	st := jlxState{SetupDone: true, Current: "u2", Boot: true, Taskbar: "left", Collapsed: true, SeenStore: true, Pins: "files,scene:Browser"}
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
	p := jlxPathsFor(t.TempDir())
	if err := p.ensure(); err != nil {
		t.Fatal(err)
	}
	old := jlx
	t.Cleanup(func() { jlx = old })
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
	old := jlx
	t.Cleanup(func() { jlx = old })
	salt, _ := jlxNewSalt()
	jlx.users = []jlxUser{{
		ID: "u1", Name: "Stepan", Email: "stepan@jukalang.com",
		LoginKind: "pin", LoginSalt: salt,
		LoginHash: jlxHashSecret(jlxLoginDigest("pin", "1234"), salt, 500), LoginIter: 500,
	}}
	jlx.current = 0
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

func TestJukaLinuxRenderSmoke(t *testing.T) {
	legibleTestInitFonts(t)
	surf := newCursorTestSurface(t, 1280, 720)
	if surf == nil || surf.renderer == nil {
		t.Fatal("no software renderer")
	}

	oldW, oldH := screenWidth, screenHeight
	oldApp := appConfig
	oldUI := jlx
	oldCursor := vcursor
	screenWidth, screenHeight = 1280, 720
	appConfig = &Config{}
	t.Cleanup(func() {
		screenWidth, screenHeight = oldW, oldH
		appConfig = oldApp
		jlx = oldUI
		vcursor = oldCursor
	})

	jlx.active = true
	jlx.paths = jlxPathsFor(t.TempDir())
	_ = jlx.paths.ensure()
	jlx.users = []jlxUser{{
		ID: "u1", Name: "Stepan", Email: "stepan@jukalang.com", LoginKind: "pin", Theme: "dark",
	}}
	jlx.current = 0
	jlx.setup = jlxSetup{step: jlxSetupWelcome, theme: "dark", loginKind: "pin"}
	jlx.screen = jlxScreenSetup
	jlx.focusID = "setup:next"

	render := func() {
		t.Helper()
		surf.renderer.SetDrawColor(0, 0, 0, 255)
		_ = surf.renderer.Clear()
		jlxRender(surf.renderer, appConfig)
		surf.renderer.Present()
		if len(jlx.hits) == 0 {
			t.Fatalf("screen %d rendered no hit targets", jlx.screen)
		}
	}

	for step := jlxSetupWelcome; step <= jlxSetupTheme; step++ {
		jlx.setup.step = step
		jlx.setup.field = 0
		jlx.kb.active = false
		if step == jlxSetupAccount {
			jlx.setup.email = "stepan@jukalang.com"
			jlx.setup.accountPass = "long-enough"
			jlx.setup.field = 0
			jlx.kb = jlxKeyboard{active: true, target: "email"}
			jlx.focusID = "kbk:0:0"
		}
		if step == jlxSetupName {
			jlx.setup.name = "Stepan"
			jlx.focusID = "setup:field:name"
		}
		if step == jlxSetupLogin {
			jlx.focusID = "setup:pin:1"
		}
		if step == jlxSetupTheme {
			jlx.focusID = "setup:theme:toggle"
		}
		render()
	}

	for _, kind := range []string{"pin", "pattern", "buttons", "password", "none"} {
		jlx.screen = jlxScreenSetup
		jlx.setup.step = jlxSetupLogin
		jlx.setup.loginKind = kind
		jlx.setup.pin = "1234"
		jlx.setup.pattern = []int{0, 1, 4, 7}
		jlx.setup.buttons = []string{"A", "B", "X"}
		jlx.setup.loginPass = "open-sesame"
		jlx.kb.active = kind == "password"
		jlx.kb.target = "loginPass"
		jlx.focusID = "setup:pin:1"
		if kind == "pattern" {
			jlx.focusID = "setup:dot:0"
		}
		if kind == "buttons" {
			jlx.focusID = "setup:btn:A"
		}
		if kind == "password" {
			jlx.focusID = "kbk:0:0"
		}
		render()
	}

	jlx.screen = jlxScreenLogin
	jlx.login.pick = true
	jlx.focusID = "login:user:0"
	render()
	jlx.login.pick = false
	for _, kind := range []string{"pin", "pattern", "buttons", "password", "none"} {
		jlx.users[0].LoginKind = kind
		jlx.login.userIndex = 0
		jlx.login.entry = "1234"
		jlx.login.pattern = []int{0, 1, 4, 7}
		jlx.login.buttons = []string{"A", "B", "X"}
		jlx.focusID = jlxLoginFocus()
		render()
	}

	jlx.screen = jlxScreenDesktop
	jlx.startOpen = false
	jlx.focusID = "dapp:0"
	jlx.installed = nil
	jlx.store = nil
	jlx.state = jlxState{Taskbar: "bottom"}
	render()
	for _, edge := range []string{"top", "left", "right"} {
		jlx.state.Taskbar = edge
		render()
	}
	jlx.state.Taskbar = "bottom"
	jlx.state.Collapsed = true
	render()
	jlx.state.Collapsed = false

	// More icons than the shelf shows side by side turn into the belt, on a
	// vertical shelf too.
	jlx.state.Pins = "files,terminal,editor,calc,tasks,store,settings,camera,juka"
	jlx.state.Taskbar = "left"
	render()
	if !jlx.beltOn {
		t.Fatal("nine pinned apps did not turn the shelf into a belt")
	}
	jlx.state.Pins = ""
	jlx.state.Taskbar = "bottom"

	// One window of every kind, all open at once.
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "notes.txt"), []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	jlx.store = []jlxApp{{Name: "Example", Version: "1.0", Scene: "Notes", Description: "Test"}}
	jlxOpenSettings(appConfig)
	jlxOpenStore(appConfig)
	jlx.store = []jlxApp{{Name: "Example", Version: "1.0", Scene: "Notes", Description: "Test"}}
	jlxOpenCamera(appConfig)
	jlxOpenCalc(appConfig)
	jlxOpenTasks(appConfig)
	jlxOpenFiles(appConfig, home)
	jlxOpenTerminal(appConfig, home)
	jlxOpenEditor(appConfig, filepath.Join(home, "notes.txt"))
	jlxOpenView(appConfig, "")
	if len(jlx.wins) != 9 {
		t.Fatalf("%d windows are open, want 9", len(jlx.wins))
	}
	// The JukaHub window's picture is drawn between jlxViewBegin and
	// jlxViewEnd, as the main loop does it.
	if jlxViewBegin(surf.renderer) {
		surf.renderer.SetDrawColor(40, 80, 60, 255)
		_ = surf.renderer.Clear()
		jlxViewEnd(surf.renderer)
	}
	render()
	for _, w := range jlx.wins {
		if _, ok := jlxNavByID(jlxWinID(w, "close")); !ok {
			t.Fatalf("window %q drew no close button", w.title)
		}
	}
	// Every placement, then the keyboard over a terminal, then the menus.
	top := jlxWinTop()
	for _, place := range []int{jlxPlaceMax, jlxPlaceLeft, jlxPlaceRight, jlxPlaceNormal} {
		top.place = place
		render()
	}
	var term *jlxWindow
	for _, w := range jlx.wins {
		if w.kind == jlxWinTerm {
			term = w
		}
	}
	if term == nil {
		t.Fatal("no terminal window")
	}
	jlxWinActivate(term.id)
	term.term.input = "echo hi"
	jlxKeyboardOpen("win")
	render()
	if _, ok := jlxNavByID("kbk:4:7"); !ok {
		t.Fatal("the window keyboard has no Enter key")
	}
	jlx.kb.sym = true
	render()
	jlxKeyboardClose()
	jlxWinMenu(term, 300, 200)
	render()
	jlx.menu.open = false
	jlx.startOpen = true
	jlx.startPage = 0
	jlx.focusID = "start:app:0"
	render()
	if _, ok := jlxNavByID("start:win:0"); !ok {
		t.Fatal("Start does not list the open windows")
	}
	jlx.startOpen = false
	jlx.taskbarMenu = true
	jlx.menuX, jlx.menuY = 1200, 640
	jlx.focusID = "tbm:pos:bottom"
	render()
	jlx.taskbarMenu = false

	jlx.pendingApp = &jlxApp{Name: "Example", Exec: "/tmp/example"}
	jlx.focusID = "confirm:run"
	render()
	jlx.pendingApp = nil
	jlx.notice = "A notice"
	jlx.noticeUntil = time.Now().Add(time.Minute)
	render()
	jlxWinCloseAll()
	render()

	if vcursor.dozing {
		t.Fatal("the JukaLinux pointer was left dozing")
	}
}

// jlxTestDesktop gives a test an empty 1280x720 desktop and puts the shell
// back afterwards.
func jlxTestDesktop(t *testing.T) {
	t.Helper()
	oldW, oldH, oldUI := screenWidth, screenHeight, jlx
	screenWidth, screenHeight = 1280, 720
	jlx = jlxUI{active: true, screen: jlxScreenDesktop, state: jlxState{Taskbar: "bottom"}, paths: jlxPathsFor(t.TempDir())}
	t.Cleanup(func() {
		jlxWinCloseAll()
		screenWidth, screenHeight, jlx = oldW, oldH, oldUI
	})
}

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
	if area.H != 720-jlxBarSize {
		t.Fatalf("work area = %+v with the shelf at the bottom", area)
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
	if got := jlxWinFrame(w); got.Y > area.Y+area.H-jlxTitleH || got.X > area.X+area.W-96 {
		t.Fatalf("the window was dragged out of reach: %+v", got)
	}
}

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
