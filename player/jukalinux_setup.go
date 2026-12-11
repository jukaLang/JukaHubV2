package main

// jukalinux_setup.go — first-run setup, the on-screen keyboard, and the
// sign-in screen. The account email/password is asked once; the login secret
// is a separate choice (PIN, pattern, button combo, password or none).

import (
	"fmt"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	jlxSetupWelcome = iota
	jlxSetupAccount
	jlxSetupName
	jlxSetupLogin
	jlxSetupTheme
)

var jlxSetupStepNames = []string{"Welcome", "Account", "Your name", "Sign-in", "Look"}

type jlxSetup struct {
	step int
	// addUser means this is the "Add another user" flow, not first-run setup.
	addUser bool

	email       string
	accountPass string
	name        string
	field       int // 0 email, 1 account password, 2 name, 3 login password

	loginKind string
	pin       string
	pattern   []int
	buttons   []string
	loginPass string
	theme     string
	err       string
}

type jlxLogin struct {
	pick      bool
	userIndex int
	entry     string
	pattern   []int
	buttons   []string
	err       string
}

type jlxKeyboard struct {
	active bool
	target string
	shift  bool
	// sym is the symbols page, and back the control that had the focus when
	// the keyboard opened for a window (target "win").
	sym  bool
	back string
}

type jlxKbKey struct {
	label  string
	insert string
	kind   string // text, shift, back, done, space
	w      int32
}

// ── Setup ────────────────────────────────────────────────────────────────

func jlxSetupStart(config *Config, addUser bool) {
	if config == nil {
		return
	}
	if !jlx.active {
		jlxOpen(config, false)
		if jlx.screen != jlxScreenSetup {
			// A complete install opens on the desktop; this action still means
			// "add a user", so switch the shell into the setup screen.
			jlx.active = true
		}
	}
	jlx.screen = jlxScreenSetup
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.pendingApp = nil
	jlx.menu.open = false
	jlx.drag = jlxDrag{}
	jlx.kb.active = false

	theme := "dark"
	if addUser {
		theme = jlxThemeName()
	}
	jlx.setup = jlxSetup{
		step:      jlxSetupWelcome,
		addUser:   addUser,
		theme:     theme,
		loginKind: "pin",
	}
	if addUser {
		jlx.setup.step = jlxSetupAccount
		jlx.setup.field = 0
		jlx.focusID = "setup:field:email"
		jlxKeyboardOpen("email")
	} else {
		jlx.focusID = "setup:next"
	}
	PlayToggleSound()
	frameMarkDirty()
}

func jlxSetupBack(config *Config) {
	if jlx.kb.active {
		jlxKeyboardClose()
		return
	}
	if jlx.setup.step > jlxSetupWelcome {
		jlx.setup.step--
		jlx.setup.err = ""
		if jlx.setup.step == jlxSetupAccount {
			jlx.focusID = "setup:field:email"
		} else if jlx.setup.step == jlxSetupName {
			jlx.focusID = "setup:field:name"
		} else if jlx.setup.step == jlxSetupLogin {
			jlx.focusID = "setup:method:" + jlxNormalizeLoginKind(jlx.setup.loginKind)
		} else {
			jlx.focusID = "setup:theme:toggle"
		}
		PlayBackSound()
		return
	}
	if jlx.setup.addUser {
		jlx.screen = jlxScreenDesktop
		jlx.setup = jlxSetup{}
		jlx.focusID = "dapp:0"
		PlayBackSound()
		return
	}
	jlxClose(config)
	PlayBackSound()
}

func jlxSetupNext(config *Config) {
	jlx.setup.err = ""
	switch jlx.setup.step {
	case jlxSetupWelcome:
		jlx.setup.step = jlxSetupAccount
		jlx.setup.field = 0
		jlx.focusID = "setup:field:email"
		jlxKeyboardOpen("email")
	case jlxSetupAccount:
		email := strings.ToLower(strings.TrimSpace(jlx.setup.email))
		if !jlxEmailOK(email) {
			jlxSetupError("Use an email ending in @" + jlxEmailDomainDisplay + ".")
			return
		}
		if len([]rune(jlx.setup.accountPass)) < 8 {
			jlxSetupError("Use at least 8 characters for the account password.")
			return
		}
		jlx.setup.email = email
		if strings.TrimSpace(jlx.setup.name) == "" {
			jlx.setup.name = jlxEmailName(email)
		}
		jlxKeyboardClose()
		jlx.setup.step = jlxSetupName
		jlx.setup.field = 2
		jlx.focusID = "setup:field:name"
	case jlxSetupName:
		jlx.setup.name = jlxLimitRunes(strings.TrimSpace(jlx.setup.name), 32)
		if strings.TrimSpace(jlx.setup.name) == "" {
			jlxSetupError("Give this user a name.")
			return
		}
		jlxKeyboardClose()
		jlx.setup.step = jlxSetupLogin
		jlx.setup.field = 3
		jlx.focusID = jlxSetupSecretFocus()
	case jlxSetupLogin:
		if err := jlxSetupLoginError(); err != "" {
			jlxSetupError(err)
			return
		}
		jlxKeyboardClose()
		jlx.setup.step = jlxSetupTheme
		jlx.focusID = "setup:theme:toggle"
	case jlxSetupTheme:
		jlxFinishSetup(config)
	}
	PlayActivateSound()
	frameMarkDirty()
}

func jlxSetupLoginError() string {
	switch jlxNormalizeLoginKind(jlx.setup.loginKind) {
	case "pin":
		if !jlxValidPIN(jlx.setup.pin) {
			return "Use a PIN of 4 to 8 digits."
		}
	case "pattern":
		if !jlxValidPattern(jlx.setup.pattern) {
			return "Connect at least 4 dots."
		}
	case "buttons":
		if !jlxValidButtons(jlx.setup.buttons) {
			return "Press at least 3 buttons."
		}
	case "password":
		if len([]rune(jlx.setup.loginPass)) < 4 {
			return "Use at least 4 characters for the login password."
		}
	}
	return ""
}

func jlxSetupError(msg string) {
	jlx.setup.err = msg
	PlayErrorSound()
}

func jlxFinishSetup(config *Config) {
	if config == nil {
		return
	}
	kind := jlxNormalizeLoginKind(jlx.setup.loginKind)
	secret := ""
	switch kind {
	case "pin":
		secret = jlx.setup.pin
	case "pattern":
		secret = jlxPatternValue(jlx.setup.pattern)
	case "buttons":
		secret = jlxButtonsValue(jlx.setup.buttons)
	case "password":
		secret = jlx.setup.loginPass
	}
	if kind != "none" && secret == "" {
		jlxSetupError("Set the sign-in secret first.")
		return
	}
	for _, user := range jlx.users {
		if strings.EqualFold(user.Email, jlx.setup.email) {
			jlxSetupError("That email already has an account.")
			return
		}
	}
	accountSalt, err := jlxNewSalt()
	if err != nil {
		jlxSetupError("Could not make the account secure: " + err.Error())
		return
	}
	loginSalt, err := jlxNewSalt()
	if err != nil {
		jlxSetupError("Could not make the login secure: " + err.Error())
		return
	}
	user := jlxUser{
		ID:          fmt.Sprintf("u%d", len(jlx.users)+1),
		Name:        jlxLimitRunes(strings.TrimSpace(jlx.setup.name), 32),
		Email:       strings.ToLower(strings.TrimSpace(jlx.setup.email)),
		AccountSalt: accountSalt,
		AccountHash: jlxHashSecret(jlx.setup.accountPass, accountSalt, jlxHashIterations),
		AccountIter: jlxHashIterations,
		LoginKind:   kind,
		LoginSalt:   loginSalt,
		LoginIter:   jlxHashIterations,
		Theme:       jlxNormalizeTheme(jlx.setup.theme),
		Created:     jlxNowSeconds(),
	}
	if kind != "none" {
		user.LoginHash = jlxHashSecret(jlxLoginDigest(kind, secret), loginSalt, jlxHashIterations)
	}
	jlx.users = append(jlx.users, user)
	jlx.current = len(jlx.users) - 1
	jlx.state.SetupDone = true
	jlx.state.Current = user.ID
	if !jlx.setup.addUser {
		jlx.state.Boot = true
	}
	if err := jlxWriteUsers(jlx.paths, jlx.users); err != nil {
		jlxSetupError("Could not save the account: " + err.Error())
		return
	}
	if err := jlxWriteState(jlx.paths, jlx.state); err != nil {
		jlxSetupError("Could not save JukaLinux state: " + err.Error())
		return
	}
	// The new shell's pointer is Blossom, as requested. This is a normal
	// JukaHub setting, so it also survives when JukaLinux is closed.
	jlxSetBlossomCursor(config)
	PlaySuccessSound()
	jlxDesktopStart(config)
	jlxNotice("Welcome to JukaLinux, "+user.Name+".", false)
}

// ── Setup text and pad ───────────────────────────────────────────────────

func jlxSetupText(text string, config *Config) {
	if jlx.setup.err != "" {
		jlx.setup.err = ""
	}
	field := ""
	switch {
	case jlx.setup.step == jlxSetupAccount && jlx.focusID == "setup:field:email":
		field = "email"
	case jlx.setup.step == jlxSetupAccount && jlx.focusID == "setup:field:pass":
		field = "accountPass"
	case jlx.setup.step == jlxSetupName && jlx.focusID == "setup:field:name":
		field = "name"
	case jlx.setup.step == jlxSetupLogin && jlx.focusID == "setup:field:loginpass":
		field = "loginPass"
	}
	if field == "" && jlx.kb.active {
		jlxKbInsert(text, config)
		return
	}
	if field == "" {
		return
	}
	jlxKbTargetInsert(field, text)
}

func jlxSetupKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil {
		return true
	}
	if e.Keysym.Sym == sdl.K_BACKSPACE {
		switch {
		case jlx.focusID == "setup:field:email":
			jlx.setup.email = jlxDropLastRune(jlx.setup.email)
		case jlx.focusID == "setup:field:pass":
			jlx.setup.accountPass = jlxDropLastRune(jlx.setup.accountPass)
		case jlx.focusID == "setup:field:name":
			jlx.setup.name = jlxDropLastRune(jlx.setup.name)
		case jlx.focusID == "setup:field:loginpass":
			jlx.setup.loginPass = jlxDropLastRune(jlx.setup.loginPass)
		}
		jlx.setup.err = ""
		return true
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		jlxMoveFocus(0, -1, "")
	case sdl.K_DOWN:
		jlxMoveFocus(0, 1, "")
	case sdl.K_LEFT:
		jlxMoveFocus(-1, 0, "")
	case sdl.K_RIGHT:
		jlxMoveFocus(1, 0, "")
	case sdl.K_TAB:
		if e.Keysym.Mod&sdl.KMOD_SHIFT != 0 {
			jlxMoveFocus(0, -1, "")
		} else {
			jlxMoveFocus(0, 1, "")
		}
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		jlxActivateFocused(config)
	default:
		return true
	}
	return true
}

func jlxSetupPad(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	kind := jlxNormalizeLoginKind(jlx.setup.loginKind)
	switch jlx.setup.step {
	case jlxSetupLogin:
		if kind == "buttons" && jlx.setup.step == jlxSetupLogin {
			switch e.Button {
			case sdl.CONTROLLER_BUTTON_A:
				jlxSetupButtonAdd("A", config)
				return true
			case sdl.CONTROLLER_BUTTON_B:
				jlxSetupButtonAdd("B", config)
				return true
			case sdl.CONTROLLER_BUTTON_X:
				jlxSetupButtonAdd("X", config)
				return true
			case sdl.CONTROLLER_BUTTON_Y:
				jlxSetupButtonAdd("Y", config)
				return true
			case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
				jlxSetupButtonAdd("L1", config)
				return true
			case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
				jlxSetupButtonAdd("R1", config)
				return true
			case sdl.CONTROLLER_BUTTON_START:
				jlxSetupNext(config)
				return true
			}
		}
		if kind == "pattern" {
			switch e.Button {
			case sdl.CONTROLLER_BUTTON_A:
				if idx, ok := jlxPatternFocusIndex(jlx.focusID, "setup:dot:"); ok {
					jlxSetupPatternAdd(idx, config)
				} else if jlx.focusID == "setup:next" {
					jlxSetupNext(config)
				}
				return true
			case sdl.CONTROLLER_BUTTON_X:
				jlxSetupPatternUndo()
				return true
			case sdl.CONTROLLER_BUTTON_START:
				jlxSetupNext(config)
				return true
			}
		}
		if kind == "pin" && e.Button == sdl.CONTROLLER_BUTTON_START {
			jlxSetupNext(config)
			return true
		}
	}
	// The on-screen keyboard consumes A itself in jlxPad; leave other
	// buttons to the common router.
	return false
}

func jlxSetupPatternAdd(idx int, config *Config) {
	if idx < 0 || idx > 8 {
		return
	}
	if n := len(jlx.setup.pattern); n > 0 && jlx.setup.pattern[n-1] == idx {
		return
	}
	if len(jlx.setup.pattern) >= 9 {
		return
	}
	jlx.setup.pattern = append(jlx.setup.pattern, idx)
	jlx.setup.err = ""
	PlayActivateSound()
	frameMarkDirty()
}

func jlxSetupPatternUndo() {
	if n := len(jlx.setup.pattern); n > 0 {
		jlx.setup.pattern = jlx.setup.pattern[:n-1]
		PlayBackSound()
	}
}

func jlxSetupButtonAdd(label string, config *Config) {
	if len(jlx.setup.buttons) >= 8 {
		return
	}
	jlx.setup.buttons = append(jlx.setup.buttons, label)
	jlx.setup.err = ""
	PlayActivateSound()
	frameMarkDirty()
}

func jlxSetupButtonUndo() {
	if n := len(jlx.setup.buttons); n > 0 {
		jlx.setup.buttons = jlx.setup.buttons[:n-1]
		PlayBackSound()
	}
}

func jlxSetupPinAdd(digit string) {
	if len(jlx.setup.pin) >= 8 {
		return
	}
	jlx.setup.pin += digit
	jlx.setup.err = ""
	PlayActivateSound()
}

func jlxSetupPinBack() {
	jlx.setup.pin = jlxDropLastRune(jlx.setup.pin)
	jlx.setup.err = ""
	PlayBackSound()
}

func jlxDropLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	return string(r[:len(r)-1])
}

func jlxSetupSetKind(kind string) {
	jlx.setup.loginKind = jlxNormalizeLoginKind(kind)
	jlx.setup.pin = ""
	jlx.setup.pattern = nil
	jlx.setup.buttons = nil
	jlx.setup.loginPass = ""
	jlx.setup.err = ""
	jlx.focusID = jlxSetupSecretFocus()
	PlayToggleSound()
	frameMarkDirty()
}

func jlxSetupSecretFocus() string {
	switch jlxNormalizeLoginKind(jlx.setup.loginKind) {
	case "pin":
		return "setup:pin:1"
	case "pattern":
		return "setup:dot:0"
	case "buttons":
		return "setup:btn:A"
	case "password":
		return "setup:field:loginpass"
	}
	return "setup:next"
}

// ── Login ────────────────────────────────────────────────────────────────

func jlxLoginStart(config *Config, pick bool) {
	if len(jlx.users) == 0 {
		jlxSetupStart(config, false)
		return
	}
	if jlx.current < 0 || jlx.current >= len(jlx.users) {
		jlx.current = 0
	}
	jlx.screen = jlxScreenLogin
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.kb.active = false
	jlx.pendingApp = nil
	jlx.login = jlxLogin{
		pick:      pick,
		userIndex: jlx.current,
	}
	if jlx.login.pick {
		jlx.focusID = fmt.Sprintf("login:user:%d", jlx.login.userIndex)
	} else {
		jlx.focusID = jlxLoginFocus()
	}
	jlx.triggerHeld = [2]bool{}
	PlayToggleSound()
	frameMarkDirty()
}

func jlxLoginFocus() string {
	u := jlxLoginUser()
	if u == nil {
		return "login:juka"
	}
	switch jlxNormalizeLoginKind(u.LoginKind) {
	case "none":
		return "login:go"
	case "pin":
		return "login:key:1"
	case "pattern":
		return "login:dot:0"
	case "password":
		return "login:field"
	default:
		return "login:go"
	}
}

func jlxLoginUser() *jlxUser {
	if jlx.login.userIndex < 0 || jlx.login.userIndex >= len(jlx.users) {
		return nil
	}
	return &jlx.users[jlx.login.userIndex]
}

func jlxPickLoginUser(i int) {
	if i < 0 || i >= len(jlx.users) {
		return
	}
	jlx.login.userIndex = i
	jlx.login.pick = false
	jlx.login.entry = ""
	jlx.login.pattern = nil
	jlx.login.buttons = nil
	jlx.login.err = ""
	jlx.focusID = jlxLoginFocus()
	PlayActivateSound()
	frameMarkDirty()
}

func jlxLoginResetInput() {
	jlx.login.entry = ""
	jlx.login.pattern = nil
	jlx.login.buttons = nil
	jlx.login.err = ""
}

func jlxLoginKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil {
		return true
	}
	if jlx.login.pick {
		switch e.Keysym.Sym {
		case sdl.K_UP, sdl.K_LEFT:
			jlxMoveFocus(-1, 0, "login:user:")
		case sdl.K_DOWN, sdl.K_RIGHT, sdl.K_TAB:
			jlxMoveFocus(1, 0, "login:user:")
		case sdl.K_RETURN, sdl.K_KP_ENTER:
			if idx, ok := jlxLoginFocusIndex(jlx.focusID); ok {
				jlxPickLoginUser(idx)
			}
		}
		return true
	}
	u := jlxLoginUser()
	if u == nil {
		return true
	}
	kind := jlxNormalizeLoginKind(u.LoginKind)
	if e.Keysym.Sym == sdl.K_BACKSPACE {
		switch kind {
		case "pin", "password":
			jlx.login.entry = jlxDropLastRune(jlx.login.entry)
			jlx.login.err = ""
		}
		return true
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		jlxMoveFocus(0, -1, "")
	case sdl.K_DOWN:
		jlxMoveFocus(0, 1, "")
	case sdl.K_LEFT:
		jlxMoveFocus(-1, 0, "")
	case sdl.K_RIGHT:
		jlxMoveFocus(1, 0, "")
	case sdl.K_TAB:
		jlxMoveFocus(0, 1, "")
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		jlxLoginSubmit(config)
	default:
		return true
	}
	return true
}

func jlxLoginPad(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	u := jlxLoginUser()
	if u == nil {
		return false
	}
	if jlx.login.pick {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_A:
			if idx, ok := jlxLoginFocusIndex(jlx.focusID); ok {
				jlxPickLoginUser(idx)
			}
			return true
		case sdl.CONTROLLER_BUTTON_START:
			if idx, ok := jlxLoginFocusIndex(jlx.focusID); ok {
				jlxPickLoginUser(idx)
			}
			return true
		}
		return false
	}
	kind := jlxNormalizeLoginKind(u.LoginKind)
	switch kind {
	case "buttons":
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_A:
			jlxLoginButtonAdd("A", config)
			return true
		case sdl.CONTROLLER_BUTTON_B:
			jlxLoginButtonAdd("B", config)
			return true
		case sdl.CONTROLLER_BUTTON_X:
			jlxLoginButtonAdd("X", config)
			return true
		case sdl.CONTROLLER_BUTTON_Y:
			jlxLoginButtonAdd("Y", config)
			return true
		case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
			jlxLoginButtonAdd("L1", config)
			return true
		case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
			jlxLoginButtonAdd("R1", config)
			return true
		case sdl.CONTROLLER_BUTTON_START:
			jlxLoginSubmit(config)
			return true
		}
	case "pattern":
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_A:
			if idx, ok := jlxPatternFocusIndex(jlx.focusID, "login:dot:"); ok {
				jlxLoginPatternAdd(idx, config)
			} else {
				jlxActivateFocused(config)
			}
			return true
		case sdl.CONTROLLER_BUTTON_X:
			if n := len(jlx.login.pattern); n > 0 {
				jlx.login.pattern = jlx.login.pattern[:n-1]
				PlayBackSound()
			}
			return true
		case sdl.CONTROLLER_BUTTON_START:
			jlxLoginSubmit(config)
			return true
		}
	case "pin":
		if e.Button == sdl.CONTROLLER_BUTTON_START {
			jlxLoginSubmit(config)
			return true
		}
	}
	return false
}

func jlxLoginButtonAdd(label string, config *Config) {
	if len(jlx.login.buttons) >= 8 {
		return
	}
	jlx.login.buttons = append(jlx.login.buttons, label)
	jlx.login.err = ""
	PlayActivateSound()
	frameMarkDirty()
}

func jlxLoginPatternAdd(idx int, config *Config) {
	if idx < 0 || idx > 8 {
		return
	}
	if n := len(jlx.login.pattern); n > 0 && jlx.login.pattern[n-1] == idx {
		return
	}
	if len(jlx.login.pattern) >= 9 {
		return
	}
	jlx.login.pattern = append(jlx.login.pattern, idx)
	jlx.login.err = ""
	PlayActivateSound()
	frameMarkDirty()
}

func jlxLoginPinAdd(digit string) {
	if len(jlx.login.entry) >= 8 {
		return
	}
	jlx.login.entry += digit
	jlx.login.err = ""
	PlayActivateSound()
}

func jlxLoginPinBack() {
	jlx.login.entry = jlxDropLastRune(jlx.login.entry)
	jlx.login.err = ""
	PlayBackSound()
}

func jlxLoginText(text string, config *Config) {
	u := jlxLoginUser()
	if u == nil || jlx.login.pick {
		return
	}
	kind := jlxNormalizeLoginKind(u.LoginKind)
	switch kind {
	case "pin":
		digits := ""
		for _, r := range text {
			if r >= '0' && r <= '9' {
				digits += string(r)
			}
		}
		if digits != "" && len(jlx.login.entry)+len(digits) <= 8 {
			jlx.login.entry += digits
			jlx.login.err = ""
		}
	case "password":
		if len([]rune(jlx.login.entry)) < 64 {
			jlx.login.entry += text
			jlx.login.err = ""
		}
	}
}

func jlxLoginSubmit(config *Config) {
	u := jlxLoginUser()
	if u == nil {
		return
	}
	kind := jlxNormalizeLoginKind(u.LoginKind)
	value := ""
	switch kind {
	case "pin", "password":
		value = jlx.login.entry
		if value == "" {
			jlx.login.err = "Enter your " + map[bool]string{true: "PIN", false: "password"}[kind == "pin"] + "."
			PlayErrorSound()
			return
		}
	case "pattern":
		if len(jlx.login.pattern) < 4 {
			jlx.login.err = "Connect at least 4 dots."
			PlayErrorSound()
			return
		}
		value = jlxPatternValue(jlx.login.pattern)
	case "buttons":
		if len(jlx.login.buttons) < 3 {
			jlx.login.err = "Press at least 3 buttons."
			PlayErrorSound()
			return
		}
		value = jlxButtonsValue(jlx.login.buttons)
	}
	if !jlxVerifyLogin(*u, value) {
		jlxLoginResetInput()
		// Clear the entry, not the error: the next frame must still say why.
		jlx.login.err = "That did not match. Try again."
		PlayErrorSound()
		return
	}
	jlx.current = jlx.login.userIndex
	jlx.state.Current = u.ID
	jlx.state.SetupDone = true
	jlxWriteState(jlx.paths, jlx.state)
	PlaySuccessSound()
	jlxDesktopStart(config)
	jlxNotice("Welcome back, "+u.Name+".", false)
}

func jlxLoginUseJuka(config *Config) {
	jlx.state.Boot = false
	jlxSaveState()
	jlxClose(config)
	showToast("JukaLinux auto-start is off; it is still in Start → Tools → JukaLinux", sdl.Color{R: 84, G: 227, B: 154, A: 255})
}

func jlxLoginFocusIndex(id string) (int, bool) {
	const prefix = "login:user:"
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	var idx int
	if _, err := fmt.Sscanf(strings.TrimPrefix(id, prefix), "%d", &idx); err != nil {
		return 0, false
	}
	if idx < 0 || idx >= len(jlx.users) {
		return 0, false
	}
	return idx, true
}

func jlxLoginKindLabel(kind string) string {
	switch jlxNormalizeLoginKind(kind) {
	case "pattern":
		return "Pattern"
	case "buttons":
		return "Button combo"
	case "password":
		return "Password"
	case "none":
		return "None"
	default:
		return "PIN"
	}
}

// ── Keyboard ─────────────────────────────────────────────────────────────

// jlxKbRows is the on-screen keyboard's layout. Setup and sign-in use the
// narrow one; a window gets the wide one, with a symbols page and Enter,
// because a terminal needs the characters a name never does.
func jlxKbRows(shift, sym, wide bool) [][]jlxKbKey {
	key := func(s string) jlxKbKey {
		return jlxKbKey{label: s, insert: s, kind: "text", w: 48}
	}
	letter := func(s string) jlxKbKey {
		if shift {
			s = strings.ToUpper(s)
		}
		return key(s)
	}
	row := func(keys string, one func(string) jlxKbKey) []jlxKbKey {
		var out []jlxKbKey
		for _, r := range keys {
			out = append(out, one(string(r)))
		}
		return out
	}
	rows := [][]jlxKbKey{row("1234567890", key)}
	if sym && wide {
		rows = append(rows, row("!@#$%^&*()", key), row("-_=+[]{}\\|", key), row(";:'\",<>?~`", key))
	} else {
		rows = append(rows, row("qwertyuiop", letter), row("asdfghjkl", letter), row("zxcvbnm", letter))
	}
	if wide {
		symLabel := "#+="
		if sym {
			symLabel = "abc"
		}
		return append(rows, []jlxKbKey{
			{label: "Shift", kind: "shift", w: 70},
			{label: symLabel, kind: "sym", w: 60},
			key("/"),
			key("."),
			key("-"),
			{label: "Space", insert: " ", kind: "space", w: 116},
			{label: "Back", kind: "back", w: 60},
			{label: "Enter", kind: "enter", w: 66},
			{label: "Done", kind: "done", w: 60},
		})
	}
	return append(rows, []jlxKbKey{
		{label: "Shift", kind: "shift", w: 86},
		key("@"),
		key("."),
		key("_"),
		key("-"),
		{label: "Space", insert: " ", kind: "space", w: 148},
		{label: "Back", kind: "back", w: 66},
		{label: "Done", kind: "done", w: 66},
	})
}

func jlxKeyboardOpen(target string) {
	if target == "" {
		return
	}
	if target == "win" && !(jlx.kb.active && jlx.kb.target == "win") {
		jlx.kb.back = jlx.focusID
	}
	jlx.kb.active = true
	jlx.kb.target = target
	jlx.kb.shift = false
	jlx.kb.sym = false
	jlx.focusID = "kbk:0:0"
	frameMarkDirty()
}

func jlxKeyboardClose() {
	if !jlx.kb.active {
		return
	}
	jlx.kb.active = false
	target := jlx.kb.target
	jlx.kb.target = ""
	switch target {
	case "email":
		jlx.focusID = "setup:field:email"
	case "accountPass":
		jlx.focusID = "setup:field:pass"
	case "name":
		jlx.focusID = "setup:field:name"
	case "loginPass":
		jlx.focusID = "setup:field:loginpass"
	case "loginEntry":
		jlx.focusID = "login:field"
	case "win":
		jlx.focusID = jlx.kb.back
	default:
		jlxSetFocusDefault()
	}
	frameMarkDirty()
}

func jlxKeyboardKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil {
		return true
	}
	// A real keyboard beside the on-screen one types into the window as if
	// the on-screen one were not there: Enter runs the line, arrows move the
	// caret. Only the pad walks the on-screen keys.
	if jlx.kb.target == "win" {
		if w := jlxActiveWindow(); w != nil && jlxWinKey(w, e, config) {
			return true
		}
	}
	switch e.Keysym.Sym {
	case sdl.K_BACKSPACE:
		jlxKbBackspace()
	case sdl.K_UP:
		jlxMoveFocus(0, -1, "kbk:")
	case sdl.K_DOWN:
		jlxMoveFocus(0, 1, "kbk:")
	case sdl.K_LEFT:
		jlxMoveFocus(-1, 0, "kbk:")
	case sdl.K_RIGHT:
		jlxMoveFocus(1, 0, "kbk:")
	case sdl.K_TAB:
		jlxMoveFocus(0, 1, "kbk:")
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		if strings.HasPrefix(jlx.focusID, "kbk:") {
			jlxActivateFocused(config)
		} else {
			jlxKeyboardClose()
		}
	default:
		return true
	}
	return true
}

func jlxKbInsert(text string, config *Config) {
	jlxKbTargetInsert(jlx.kb.target, text)
}

func jlxKbTargetInsert(target, text string) {
	if target == "" || text == "" {
		return
	}
	if target == "win" {
		if w := jlxActiveWindow(); w != nil {
			jlxWinText(w, text)
		}
		return
	}
	p := (*string)(nil)
	limit := 80
	switch target {
	case "email":
		p = &jlx.setup.email
		limit = 120
	case "accountPass":
		p = &jlx.setup.accountPass
		limit = 80
	case "name":
		p = &jlx.setup.name
		limit = 32
	case "loginPass":
		p = &jlx.setup.loginPass
		limit = 80
	case "loginEntry":
		p = &jlx.login.entry
		limit = 80
	}
	if p == nil {
		return
	}
	if len([]rune(*p))+len([]rune(text)) > limit {
		return
	}
	*p += text
	jlx.setup.err = ""
	jlx.login.err = ""
	frameMarkDirty()
}

func jlxKbBackspace() {
	switch jlx.kb.target {
	case "win":
		if w := jlxActiveWindow(); w != nil {
			jlxWinBackspace(w)
		}
	case "email":
		jlx.setup.email = jlxDropLastRune(jlx.setup.email)
	case "accountPass":
		jlx.setup.accountPass = jlxDropLastRune(jlx.setup.accountPass)
	case "name":
		jlx.setup.name = jlxDropLastRune(jlx.setup.name)
	case "loginPass":
		jlx.setup.loginPass = jlxDropLastRune(jlx.setup.loginPass)
	case "loginEntry":
		jlx.login.entry = jlxDropLastRune(jlx.login.entry)
	}
	jlx.setup.err = ""
	jlx.login.err = ""
	frameMarkDirty()
}

func jlxKeyboardActivate(key jlxKbKey) {
	switch key.kind {
	case "shift":
		jlx.kb.shift = !jlx.kb.shift
		PlayToggleSound()
	case "sym":
		jlx.kb.sym = !jlx.kb.sym
		PlayToggleSound()
	case "enter":
		if w := jlxActiveWindow(); w != nil && jlx.kb.target == "win" {
			jlxWinEnter(w, appConfig)
		} else {
			jlxKeyboardClose()
		}
		PlayActivateSound()
	case "back":
		jlxKbBackspace()
	case "done":
		jlxKeyboardClose()
		PlayActivateSound()
	case "space":
		jlxKbInsert(" ", appConfig)
		PlayActivateSound()
	case "text":
		jlxKbInsert(key.insert, appConfig)
		PlayActivateSound()
	}
}

// ── Shared UI pieces ─────────────────────────────────────────────────────

func jlxTextField(r *sdl.Renderer, config *Config, L jlxPalette, id, label, value string, secret bool, rect sdl.Rect, target string) {
	jlxText(r, config, "small", label, L.muted, rect.X, rect.Y-22)
	focused := jlx.focusID == id
	fill := L.surface2
	if focused {
		fill = L.raised
	}
	border := L.border
	if focused {
		border = L.accent
	}
	jlxPanel(r, rect, 10, fill, border)
	display := value
	if secret {
		display = strings.Repeat("*", len([]rune(value)))
	}
	color := L.ink
	if display == "" {
		display = "Click to type"
		color = L.muted
	}
	display = jlxTruncate(config, "small", display, rect.W-24)
	jlxText(r, config, "small", display, color, rect.X+12, rect.Y+12)
	if focused && time.Now().UnixMilli()/530%2 == 0 {
		x := rect.X + 12 + jlxTextWidth(config, "small", display)
		if display == "Click to type" {
			x = rect.X + 12
		}
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: x + 2, Y: rect.Y + 10, W: 2, H: rect.H - 20})
	}
	jlxAddHit(id, rect, true, func(c *Config) {
		jlx.focusID = id
		if target != "" {
			jlxKeyboardOpen(target)
		}
		PlayActivateSound()
	})
}

func jlxPinDots(r *sdl.Renderer, config *Config, L jlxPalette, current string, cx, y int32) {
	count := 8
	dot := int32(12)
	gap := int32(12)
	total := int32(count)*dot + int32(count-1)*gap
	x := cx - total/2
	for i := 0; i < count; i++ {
		c := L.border
		if i < len(current) {
			c = L.accent
		}
		rect := sdl.Rect{X: x + int32(i)*(dot+gap), Y: y, W: dot, H: dot}
		jlxPanel(r, rect, dot/2, c, sdl.Color{})
	}
	jlxCenterText(r, config, "small", fmt.Sprintf("%d/8 digits", len(current)), L.muted, cx, y+22)
}

func jlxPinPad(r *sdl.Renderer, config *Config, L jlxPalette, x, y int32, setup bool) {
	keys := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "back", "0", "clear"}
	cellW, cellH := int32(64), int32(42)
	gap := int32(8)
	for i, key := range keys {
		col := int32(i % 3)
		row := int32(i / 3)
		rect := sdl.Rect{X: x + col*(cellW+gap), Y: y + row*(cellH+gap), W: cellW, H: cellH}
		idPrefix := "login:pin:"
		if setup {
			idPrefix = "setup:pin:"
		}
		id := idPrefix + key
		jlxPanel(r, rect, 9, L.surface2, func() sdl.Color {
			if jlx.focusID == id {
				return L.accent
			}
			return L.border
		}())
		label := key
		if key == "back" {
			label = "←"
		} else if key == "clear" {
			label = "C"
		}
		jlxCenterText(r, config, "medium", label, L.ink, rect.X+rect.W/2, rect.Y+8)
		jlxAddHit(id, rect, true, func(c *Config) {
			switch key {
			case "back":
				if setup {
					jlxSetupPinBack()
				} else {
					jlxLoginPinBack()
				}
			case "clear":
				if setup {
					jlx.setup.pin = ""
				} else {
					jlx.login.entry = ""
				}
				PlayBackSound()
			default:
				if setup {
					jlxSetupPinAdd(key)
				} else {
					jlxLoginPinAdd(key)
				}
			}
		})
	}
}

func jlxPatternFocusIndex(id, prefix string) (int, bool) {
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	var idx int
	if _, err := fmt.Sscanf(strings.TrimPrefix(id, prefix), "%d", &idx); err != nil || idx < 0 || idx > 8 {
		return 0, false
	}
	return idx, true
}

func jlxPatternGrid(r *sdl.Renderer, config *Config, L jlxPalette, points []int, idPrefix string, x, y int32, setup bool) {
	cell := int32(64)
	gap := int32(12)
	originX, originY := x, y
	center := func(i int) (int32, int32) {
		col, row := int32(i%3), int32(i/3)
		return originX + col*(cell+gap) + cell/2, originY + row*(cell+gap) + cell/2
	}
	// Lines first, dots after.
	jlxSetColor(r, L.accent)
	for i := 1; i < len(points); i++ {
		x1, y1 := center(points[i-1])
		x2, y2 := center(points[i])
		_ = r.DrawLine(x1, y1, x2, y2)
	}
	for i := 0; i < 9; i++ {
		col, row := int32(i%3), int32(i/3)
		dot := sdl.Rect{X: originX + col*(cell+gap), Y: originY + row*(cell+gap), W: cell, H: cell}
		id := fmt.Sprintf("%s%d", idPrefix, i)
		focused := jlx.focusID == id
		fill := L.surface2
		if focused {
			fill = L.raised
		}
		jlxPanel(r, dot, cell/2, fill, func() sdl.Color {
			if focused {
				return L.accent
			}
			return L.border
		}())
		// The dot and its order number.
		inner := sdl.Rect{X: dot.X + 22, Y: dot.Y + 22, W: 20, H: 20}
		c := L.border
		if indexOfInt(points, i) >= 0 {
			c = L.accent
		}
		jlxPanel(r, inner, 10, c, sdl.Color{})
		if n := indexOfInt(points, i); n >= 0 {
			jlxCenterText(r, config, "small", fmt.Sprintf("%d", n+1), sdl.Color{R: 4, G: 29, B: 18, A: 255}, inner.X+inner.W/2, inner.Y+2)
		}
		jlxAddHit(id, dot, true, func(c *Config) {
			if setup {
				jlxSetupPatternAdd(i, c)
			} else {
				jlxLoginPatternAdd(i, c)
			}
		})
	}
}

func indexOfInt(list []int, want int) int {
	for i, v := range list {
		if v == want {
			return i
		}
	}
	return -1
}

func jlxButtonCombo(r *sdl.Renderer, config *Config, L jlxPalette, buttons []string, idPrefix string, x, y int32, setup bool) {
	labels := []string{"A", "B", "X", "Y", "L1", "R1"}
	for i, label := range labels {
		rect := sdl.Rect{X: x + int32(i)*66, Y: y, W: 56, H: 40}
		id := idPrefix + label
		jlxPanel(r, rect, 9, L.surface2, func() sdl.Color {
			if jlx.focusID == id {
				return L.accent
			}
			return L.border
		}())
		jlxCenterText(r, config, "medium", label, L.ink, rect.X+rect.W/2, rect.Y+7)
		jlxAddHit(id, rect, true, func(c *Config) {
			if setup {
				jlxSetupButtonAdd(label, c)
			} else {
				jlxLoginButtonAdd(label, c)
			}
		})
	}
	seq := strings.Join(buttons, "  ›  ")
	if seq == "" {
		seq = "Press any button"
	}
	jlxText(r, config, "small", jlxTruncate(config, "small", seq, 440), L.muted, x, y+54)
	undoID := idPrefix + "undo"
	clearID := idPrefix + "clear"
	undo := sdl.Rect{X: x + 330, Y: y + 82, W: 70, H: 30}
	jlxButton(r, config, L, undoID, undo, "Undo", false, func(*Config) {
		if setup {
			jlxSetupButtonUndo()
		} else if n := len(jlx.login.buttons); n > 0 {
			jlx.login.buttons = jlx.login.buttons[:n-1]
		}
	})
	clear := sdl.Rect{X: x + 408, Y: y + 82, W: 70, H: 30}
	jlxButton(r, config, L, clearID, clear, "Clear", false, func(*Config) {
		if setup {
			jlx.setup.buttons = nil
		} else {
			jlx.login.buttons = nil
		}
	})
}

// ── Setup render ─────────────────────────────────────────────────────────

func jlxDrawSetup(r *sdl.Renderer, config *Config, L jlxPalette) {
	jlxDrawWallpaper(r, config, L)
	w := int32(1000)
	if w > screenWidth-60 {
		w = screenWidth - 60
	}
	h := int32(650)
	if h > screenHeight-40 {
		h = screenHeight - 40
	}
	x, y := (screenWidth-w)/2, (screenHeight-h)/2
	card := sdl.Rect{X: x, Y: y, W: w, H: h}
	jlxPanel(r, sdl.Rect{X: x + 7, Y: y + 9, W: w, H: h}, 26, sdl.Color{R: 0, G: 0, B: 0, A: 140}, sdl.Color{})
	jlxPanel(r, card, 26, L.surface, L.border)

	railW := w * 30 / 100
	if railW < 260 {
		railW = 260
	}
	rail := sdl.Rect{X: x, Y: y, W: railW, H: h}
	jlxPanel(r, rail, 26, sdl.Color{R: L.accent2.R, G: L.accent2.G, B: L.accent2.B, A: 220}, sdl.Color{})
	// Soft vertical bands inside the brand rail.
	for i := int32(0); i < 10; i++ {
		a := uint8(18 + i*2)
		jlxSetColor(r, sdl.Color{R: L.accent.R, G: L.accent.G, B: L.accent.B, A: a})
		_ = r.FillRect(&sdl.Rect{X: rail.X, Y: rail.Y + i*rail.H/10, W: rail.W, H: rail.H/10 + 1})
	}
	mark := sdl.Rect{X: rail.X + 28, Y: rail.Y + 34, W: 48, H: 48}
	jlxPanel(r, mark, 15, sdl.Color{R: 5, G: 30, B: 19, A: 255}, L.accent)
	jlxCenterText(r, config, "large", "E", L.accent, mark.X+mark.W/2, mark.Y+6)
	jlxText(r, config, "large", "JukaLinux", L.ink, rail.X+28, rail.Y+102)
	jlxText(r, config, "small", "A JukaHub shell", sdl.Color{R: 220, G: 245, B: 232, A: 220}, rail.X+30, rail.Y+144)

	stepY := rail.Y + 216
	for i, name := range jlxSetupStepNames {
		active := i == jlx.setup.step
		done := i < jlx.setup.step
		c := sdl.Color{R: 200, G: 228, B: 214, A: 170}
		if active {
			c = L.ink
		} else if done {
			c = L.accent
		}
		dot := sdl.Rect{X: rail.X + 30, Y: stepY + int32(i)*34 + 7, W: 12, H: 12}
		jlxPanel(r, dot, 6, c, sdl.Color{})
		if active {
			jlxPanel(r, sdl.Rect{X: dot.X - 5, Y: dot.Y - 5, W: 22, H: 22}, 11, sdl.Color{}, L.accent)
		}
		jlxText(r, config, "small", name, c, rail.X+54, stepY+int32(i)*34)
	}
	jlxText(r, config, "small", "Your device, your account,", sdl.Color{R: 220, G: 245, B: 232, A: 200}, rail.X+30, rail.Y+h-132)
	jlxText(r, config, "small", "your desktop.", sdl.Color{R: 220, G: 245, B: 232, A: 200}, rail.X+30, rail.Y+h-104)
	use := sdl.Rect{X: rail.X + 24, Y: rail.Y + h - 62, W: rail.W - 48, H: 34}
	jlxPanel(r, use, 9, L.raised, sdl.Color{R: 200, G: 235, B: 218, A: 120})
	jlxCenterText(r, config, "small", "Use JukaHub", L.ink, use.X+use.W/2, use.Y+8)
	jlxAddHit("setup:juka", use, true, func(c *Config) { jlxSwitchToJukaHub(c) })

	contentX := x + railW + 34
	contentW := w - railW - 68
	contentY := y + 36
	switch jlx.setup.step {
	case jlxSetupWelcome:
		jlxText(r, config, "large", "Welcome to JukaLinux", L.ink, contentX, contentY+10)
		jlxText(r, config, "medium", "Set up this device in a few steps.", L.muted, contentX, contentY+58)
		body := "Give JukaLinux its own account, choose how you sign in, and land on a desktop built for the pad as much as the mouse."
		bodyEnd := jlxWrappedText(r, config, "small", body, L.muted, contentX, contentY+104, contentW, 3)
		bullets := []string{"A separate account email and password", "A PIN, pattern, button combo, password or no login", "Dark by default; F2 switches to light"}
		bulletY := bodyEnd + 14
		for i, b := range bullets {
			jlxPanel(r, sdl.Rect{X: contentX, Y: bulletY + 6 + int32(i)*38, W: 10, H: 10}, 5, L.accent, sdl.Color{})
			jlxText(r, config, "small", b, L.ink, contentX+22, bulletY+int32(i)*38)
		}
	case jlxSetupAccount:
		jlxText(r, config, "large", "Create your account", L.ink, contentX, contentY+6)
		jlxText(r, config, "small", "The device account, not the login secret.", L.muted, contentX, contentY+50)
		fieldW := contentW
		if fieldW > 560 {
			fieldW = 560
		}
		jlxTextField(r, config, L, "setup:field:email", "Email", jlx.setup.email, false,
			sdl.Rect{X: contentX, Y: contentY + 118, W: fieldW, H: 44}, "email")
		jlxTextField(r, config, L, "setup:field:pass", "Account password", jlx.setup.accountPass, true,
			sdl.Rect{X: contentX, Y: contentY + 194, W: fieldW, H: 44}, "accountPass")
		jlxText(r, config, "small", "Use an address ending in @"+jlxEmailDomainDisplay+".", L.muted, contentX, contentY+246)
		if jlx.kb.active {
			jlxDrawKeyboard(r, config, L, sdl.Rect{X: contentX, Y: contentY + 288, W: contentW, H: 212})
		} else {
			jlxText(r, config, "small", hintSentence("Press %s on a field to open the keyboard.", "A", "Open"), L.muted, contentX, contentY+292)
		}
	case jlxSetupName:
		jlxText(r, config, "large", "What should we call you?", L.ink, contentX, contentY+6)
		jlxText(r, config, "small", "The name appears on the login screen, the desktop and the Start menu.", L.muted, contentX, contentY+50)
		fieldW := contentW
		if fieldW > 520 {
			fieldW = 520
		}
		jlxTextField(r, config, L, "setup:field:name", "Your name", jlx.setup.name, false,
			sdl.Rect{X: contentX, Y: contentY + 118, W: fieldW, H: 44}, "name")
		if jlx.kb.active {
			jlxDrawKeyboard(r, config, L, sdl.Rect{X: contentX, Y: contentY + 278, W: contentW, H: 212})
		}
	case jlxSetupLogin:
		jlxText(r, config, "large", "How will you sign in?", L.ink, contentX, contentY+6)
		jlxText(r, config, "small", "This is the login secret, separate from the account password.", L.muted, contentX, contentY+50)
		jlxDrawMethodCards(r, config, L, contentX, contentY+94, contentW, true)
		kind := jlxNormalizeLoginKind(jlx.setup.loginKind)
		secretY := contentY + 190
		switch kind {
		case "pin":
			jlxPinDots(r, config, L, jlx.setup.pin, contentX+contentW/2, secretY)
			jlxPinPad(r, config, L, contentX+contentW/2-106, secretY+54, true)
		case "pattern":
			jlxPatternGrid(r, config, L, jlx.setup.pattern, "setup:dot:", contentX, secretY, true)
			jlxText(r, config, "small", fmt.Sprintf("%d points · A add · X undo", len(jlx.setup.pattern)), L.muted, contentX+230, secretY+18)
			jlxText(r, config, "small", "Connect at least 4 dots.", L.muted, contentX+230, secretY+46)
		case "buttons":
			jlxButtonCombo(r, config, L, jlx.setup.buttons, "setup:btn:", contentX, secretY, true)
			jlxText(r, config, "small", "Press buttons, then Start when the combo is done.", L.muted, contentX, secretY+126)
		case "password":
			fieldW := contentW
			if fieldW > 520 {
				fieldW = 520
			}
			jlxTextField(r, config, L, "setup:field:loginpass", "Login password", jlx.setup.loginPass, true,
				sdl.Rect{X: contentX, Y: secretY, W: fieldW, H: 44}, "loginPass")
			if jlx.kb.active {
				jlxDrawKeyboard(r, config, L, sdl.Rect{X: contentX, Y: secretY + 66, W: contentW, H: 212})
			}
		case "none":
			jlxPanel(r, sdl.Rect{X: contentX, Y: secretY, W: contentW, H: 76}, 12, L.surface2, L.border)
			jlxText(r, config, "medium", "No login secret", L.ink, contentX+16, secretY+12)
			jlxText(r, config, "small", "Anyone who picks this user gets in. Choose this only on a trusted device.", L.muted, contentX+16, secretY+42)
		}
	}

	// Error line, above the footer.
	if jlx.setup.err != "" {
		jlxText(r, config, "small", jlxTruncate(config, "small", jlx.setup.err, contentW), L.bad, contentX, y+h-105)
	}
	enabled := true
	label := "Continue"
	if jlx.setup.step == jlxSetupWelcome {
		label = "Get started"
	}
	if jlx.setup.step == jlxSetupTheme {
		label = "Finish setup"
	}
	back := sdl.Rect{X: contentX, Y: y + h - 62, W: 110, H: 34}
	jlxButton(r, config, L, "setup:back", back, "Back", false, func(c *Config) { jlxSetupBack(c) })
	next := sdl.Rect{X: contentX + contentW - 170, Y: y + h - 62, W: 170, H: 34}
	jlxButton(r, config, L, "setup:next", next, label, enabled, func(c *Config) { jlxSetupNext(c) })
	hintX := contentX + 130
	hintW := next.X - hintX - 16
	jlxText(r, config, "small", jlxTruncate(config, "small", "A select · B back", hintW), L.muted, hintX, y+h-52)

	if jlx.setup.step == jlxSetupTheme {
		// A look, not a preference question: dark is already selected.
		dark := jlxNormalizeTheme(jlx.setup.theme) == "dark"
		preview := sdl.Rect{X: contentX, Y: contentY + 92, W: contentW, H: 250}
		jlxPanel(r, preview, 16, L.surface2, L.border)
		inner := sdl.Rect{X: preview.X + 14, Y: preview.Y + 14, W: preview.W - 28, H: preview.H - 28}
		wall, wallBorder := sdl.Color{R: 7, G: 18, B: 14, A: 255}, sdl.Color{R: 44, G: 92, B: 74, A: 255}
		if !dark {
			wall, wallBorder = sdl.Color{R: 240, G: 249, B: 244, A: 255}, sdl.Color{R: 190, G: 217, B: 201, A: 255}
		}
		jlxPanel(r, inner, 10, wall, wallBorder)
		// A miniature desktop: top bar, three app tiles, and a shelf.
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: inner.X + 14, Y: inner.Y + 12, W: 10, H: 10})
		jlxText(r, config, "small", "JukaLinux", L.ink, inner.X+32, inner.Y+6)
		jlxRightText(r, config, "small", "12:00", L.muted, inner.X+inner.W-14, inner.Y+6)
		for i := 0; i < 3; i++ {
			tile := sdl.Rect{X: inner.X + 20 + int32(i)*48, Y: inner.Y + 54, W: 36, H: 36}
			jlxPanel(r, tile, 9, L.accent2, sdl.Color{})
			iconDraw(r, []string{"store", "settings", "camera"}[i], sdl.Rect{X: tile.X + 8, Y: tile.Y + 8, W: 20, H: 20}, L.ink)
		}
		shelf := sdl.Rect{X: inner.X + 12, Y: inner.Y + inner.H - 34, W: inner.W - 24, H: 22}
		jlxPanel(r, shelf, 7, L.raised, sdl.Color{})
		jlxSetColor(r, L.muted)
		for i := 0; i < 3; i++ {
			_ = r.FillRect(&sdl.Rect{X: shelf.X + 10 + int32(i)*22, Y: shelf.Y + 7, W: 10, H: 8})
		}
		labelY := preview.Y + preview.H + 14
		jlxText(r, config, "medium", map[bool]string{true: "Dark", false: "Light"}[dark], L.ink, contentX, labelY)
		jlxText(r, config, "small", "Dark is the default. F2 switches the preview.", L.muted, contentX, labelY+40)
		toggle := sdl.Rect{X: contentX + contentW - 190, Y: labelY, W: 190, H: 34}
		label := "Switch to light"
		if !dark {
			label = "Switch to dark"
		}
		jlxButton(r, config, L, "setup:theme:toggle", toggle, label, false, func(*Config) { jlxToggleTheme(config) })
	}
}

func jlxDrawMethodCards(r *sdl.Renderer, config *Config, L jlxPalette, x, y, width int32, setup bool) {
	kinds := []struct {
		kind, label, glyph string
	}{
		{"pin", "PIN", "lock"},
		{"pattern", "Pattern", "grid"},
		{"buttons", "Buttons", "gamepad"},
		{"password", "Password", "edit"},
		{"none", "None", "user"},
	}
	gap := int32(8)
	cw := (width - gap*4) / 5
	if cw < 86 {
		cw = 86
	}
	selected := jlx.setup.loginKind
	if !setup {
		if u := jlxLoginUser(); u != nil {
			selected = u.LoginKind
		}
	}
	for i, k := range kinds {
		rect := sdl.Rect{X: x + int32(i)*(cw+gap), Y: y, W: cw, H: 72}
		id := "setup:method:" + k.kind
		if !setup {
			id = "login:method:" + k.kind
		}
		on := jlxNormalizeLoginKind(selected) == k.kind
		jlxPanel(r, rect, 11, func() sdl.Color {
			if on || jlx.focusID == id {
				return L.raised
			}
			return L.surface2
		}(), func() sdl.Color {
			if on || jlx.focusID == id {
				return L.accent
			}
			return L.border
		}())
		iconDraw(r, k.glyph, sdl.Rect{X: rect.X + cw/2 - 11, Y: rect.Y + 8, W: 22, H: 22}, L.muted)
		jlxCenterText(r, config, "small", jlxTruncate(config, "small", k.label, cw-8), L.ink, rect.X+cw/2, rect.Y+38)
		if setup {
			kind := k.kind
			jlxAddHit(id, rect, true, func(*Config) { jlxSetupSetKind(kind) })
		}
	}
}

// ── Keyboard render ──────────────────────────────────────────────────────

func jlxDrawKeyboard(r *sdl.Renderer, config *Config, L jlxPalette, rect sdl.Rect) {
	if !jlx.kb.active {
		return
	}
	// A light plate around the keys separates typing from the card content.
	jlxPanel(r, rect, 12, sdl.Color{R: L.bg.R, G: L.bg.G, B: L.bg.B, A: 90}, L.border)
	wide := jlx.kb.target == "win"
	if wide {
		// The keyboard may be covering the field it types into, so it shows
		// the end of the text itself.
		typed := ""
		if w := jlxActiveWindow(); w != nil {
			typed = jlxWinTyping(w)
		}
		runes := []rune(typed)
		if len(runes) > 60 {
			typed = "…" + string(runes[len(runes)-60:])
		}
		jlxText(r, config, "caption", "B hides", L.muted, rect.X+rect.W-70, rect.Y+10)
		jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", typed+"|", rect.W-100), L.ink, rect.X+14, rect.Y+8)
	} else {
		target := map[string]string{
			"email": "Email", "accountPass": "Account password", "name": "Your name",
			"loginPass": "Login password", "loginEntry": "Login password",
		}[jlx.kb.target]
		jlxText(r, config, "small", "Typing: "+target+" · B hides", L.muted, rect.X+12, rect.Y+8)
	}
	rows := jlxKbRows(jlx.kb.shift, jlx.kb.sym, wide)
	y := rect.Y + 34
	keyH := int32(32)
	gap := int32(4)
	for ri, row := range rows {
		total := int32(0)
		for _, k := range row {
			total += k.w
		}
		total += int32(len(row)-1) * gap
		x := rect.X + (rect.W-total)/2
		for ci, k := range row {
			id := fmt.Sprintf("kbk:%d:%d", ri, ci)
			keyRect := sdl.Rect{X: x, Y: y, W: k.w, H: keyH}
			focused := jlx.focusID == id
			jlxPanel(r, keyRect, 7, func() sdl.Color {
				if focused {
					return L.accent
				}
				return L.surface2
			}(), func() sdl.Color {
				if focused {
					return L.accent
				}
				return L.border
			}())
			ink := L.ink
			if focused {
				ink = sdl.Color{R: 4, G: 29, B: 18, A: 255}
			}
			jlxCenterText(r, config, "small", k.label, ink, keyRect.X+keyRect.W/2, keyRect.Y+7)
			key := k
			jlxAddHit(id, keyRect, true, func(*Config) { jlxKeyboardActivate(key) })
			x += k.w + gap
		}
		y += keyH + gap
	}
}

// ── Login render ─────────────────────────────────────────────────────────

func jlxDrawLogin(r *sdl.Renderer, config *Config, L jlxPalette) {
	jlxDrawWallpaper(r, config, L)
	w, h := int32(660), int32(650)
	if jlx.login.pick {
		w, h = 780, 470
		if rows := (len(jlx.users) + 3) / 4; rows > 1 {
			h += int32(rows-1) * 136
		}
	}
	if w > screenWidth-50 {
		w = screenWidth - 50
	}
	if h > screenHeight-40 {
		h = screenHeight - 40
	}
	x, y := (screenWidth-w)/2, (screenHeight-h)/2
	card := sdl.Rect{X: x, Y: y, W: w, H: h}
	jlxPanel(r, sdl.Rect{X: x + 6, Y: y + 8, W: w, H: h}, 24, sdl.Color{R: 0, G: 0, B: 0, A: 140}, sdl.Color{})
	jlxPanel(r, card, 24, L.surface, L.border)
	jlxText(r, config, "large", "JukaLinux", L.ink, x+30, y+22)
	jlxText(r, config, "small", "Sign in to continue", L.muted, x+w-30-jlxTextWidth(config, "small", "Sign in to continue"), y+32)

	if jlx.login.pick {
		jlxText(r, config, "large", "Who's signing in?", L.ink, x+30, y+86)
		jlxText(r, config, "small", "Choose a user, then enter their login secret.", L.muted, x+30, y+124)
		cols := int32(4)
		cw := (w - 60 - (cols-1)*12) / cols
		for i, u := range jlx.users {
			col, row := int32(i)%cols, int32(i)/cols
			tile := sdl.Rect{X: x + 30 + col*(cw+12), Y: y + 170 + row*136, W: cw, H: 124}
			id := fmt.Sprintf("login:user:%d", i)
			focused := jlx.focusID == id
			jlxPanel(r, tile, 14, func() sdl.Color {
				if focused {
					return L.raised
				}
				return L.surface2
			}(), func() sdl.Color {
				if focused {
					return L.accent
				}
				return L.border
			}())
			jlxDrawAvatar(r, config, L, sdl.Rect{X: tile.X + 14, Y: tile.Y + 14, W: 46, H: 46}, u.Name)
			jlxText(r, config, "medium", jlxTruncate(config, "medium", u.Name, cw-70), L.ink, tile.X+70, tile.Y+18)
			jlxText(r, config, "small", jlxTruncate(config, "small", u.Email, cw-24), L.muted, tile.X+14, tile.Y+74)
			jlxAddHit(id, tile, true, func(*Config) { jlxPickLoginUser(i) })
		}
	} else {
		u := jlxLoginUser()
		if u != nil {
			jlxDrawAvatar(r, config, L, sdl.Rect{X: x + 30, Y: y + 78, W: 58, H: 58}, u.Name)
			jlxText(r, config, "large", jlxTruncate(config, "large", u.Name, w-180), L.ink, x+104, y+78)
			jlxText(r, config, "small", jlxTruncate(config, "small", u.Email, w-180), L.muted, x+104, y+116)
			jlxText(r, config, "small", "Login method: "+jlxLoginKindLabel(u.LoginKind), L.muted, x+104, y+140)
			jlxDrawLoginMethod(r, config, L, u, x, y, w, h)
		}
	}

	// Links along the bottom.
	useW := int32(380)
	if jlx.login.pick || len(jlx.users) <= 1 {
		useW = w - 60
	}
	use := sdl.Rect{X: x + 30, Y: y + h - 54, W: useW, H: 32}
	jlxPanel(r, use, 8, L.raised, L.border)
	jlxText(r, config, "small", jlxTruncate(config, "small", "Use JukaHub instead", use.W-24), L.ink, use.X+12, use.Y+8)
	jlxAddHit("login:juka", use, true, func(c *Config) { jlxLoginUseJuka(c) })
	if !jlx.login.pick && len(jlx.users) > 1 {
		switchUser := sdl.Rect{X: x + w - 160, Y: y + h - 54, W: 130, H: 32}
		jlxPanel(r, switchUser, 8, L.surface2, L.border)
		jlxCenterText(r, config, "small", "Switch user", L.ink, switchUser.X+switchUser.W/2, switchUser.Y+8)
		jlxAddHit("login:switch", switchUser, true, func(c *Config) {
			jlx.login.pick = true
			jlx.focusID = fmt.Sprintf("login:user:%d", jlx.login.userIndex)
			PlayBackSound()
		})
	}
}

func jlxDrawLoginMethod(r *sdl.Renderer, config *Config, L jlxPalette, u *jlxUser, x, y, w, h int32) {
	kind := jlxNormalizeLoginKind(u.LoginKind)
	contentX := x + 30
	contentW := w - 60
	switch kind {
	case "none":
		jlxText(r, config, "medium", "This user has no login secret.", L.ink, contentX, y+206)
		jlxText(r, config, "small", "Choose Sign in to open the desktop.", L.muted, contentX, y+240)
		btn := sdl.Rect{X: contentX, Y: y + 282, W: 180, H: 40}
		jlxButton(r, config, L, "login:go", btn, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
	case "pin":
		jlxPinDots(r, config, L, jlx.login.entry, x+w/2, y+202)
		jlxPinPad(r, config, L, x+w/2-106, y+250, false)
		btn := sdl.Rect{X: x + w/2 - 90, Y: y + 454, W: 180, H: 40}
		jlxButton(r, config, L, "login:go", btn, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
	case "pattern":
		jlxPatternGrid(r, config, L, jlx.login.pattern, "login:dot:", contentX+14, y+186, false)
		jlxText(r, config, "small", fmt.Sprintf("%d points · A add · X undo · Start sign in", len(jlx.login.pattern)), L.muted, contentX+250, y+206)
		btn := sdl.Rect{X: contentX + 250, Y: y + 250, W: 180, H: 40}
		jlxButton(r, config, L, "login:go", btn, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
	case "buttons":
		jlxButtonCombo(r, config, L, jlx.login.buttons, "login:btn:", contentX, y+196, false)
		jlxText(r, config, "small", "Press the combo on the pad, then Start. The screen buttons work with L2.", L.muted, contentX, y+344)
		btn := sdl.Rect{X: contentX, Y: y + 386, W: 180, H: 40}
		jlxButton(r, config, L, "login:go", btn, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
	case "password":
		jlxTextField(r, config, L, "login:field", "Password", jlx.login.entry, true,
			sdl.Rect{X: contentX, Y: y + 190, W: contentW, H: 44}, "loginEntry")
		if jlx.kb.active {
			jlxDrawKeyboard(r, config, L, sdl.Rect{X: contentX, Y: y + 258, W: contentW, H: 212})
		}
		btn := sdl.Rect{X: contentX, Y: y + 494, W: 180, H: 40}
		jlxButton(r, config, L, "login:go", btn, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
	}
	if jlx.login.err != "" {
		jlxText(r, config, "small", jlxTruncate(config, "small", jlx.login.err, contentW), L.bad, contentX, y+h-92)
	}
}

// jlxSetupStepLabel is used by the audit and by the brand rail.
func jlxSetupStepLabel(step int) string {
	if step < 0 || step >= len(jlxSetupStepNames) {
		return ""
	}
	return jlxSetupStepNames[step]
}

// jlxDrawWinKeyboard is the on-screen keyboard for a window: a panel docked
// at the bottom of the work area, above every window.
func jlxDrawWinKeyboard(r *sdl.Renderer, config *Config, L jlxPalette) {
	area := jlxWorkArea()
	w, h := int32(640), int32(222)
	if w > area.W-16 {
		w = area.W - 16
	}
	rect := sdl.Rect{X: area.X + (area.W-w)/2, Y: area.Y + area.H - h - 8, W: w, H: h}
	fill := L.surface
	fill.A = 255
	jlxPanel(r, sdl.Rect{X: rect.X + 4, Y: rect.Y + 6, W: rect.W, H: rect.H}, 12, sdl.Color{R: 0, G: 0, B: 0, A: 110}, sdl.Color{})
	jlxPanel(r, rect, 12, fill, L.border)
	// The panel swallows clicks between its keys, so one that misses a key
	// does not land on the window underneath.
	jlxAddHit("kbk:panel", rect, false, nil)
	jlxDrawKeyboard(r, config, L, rect)
}
