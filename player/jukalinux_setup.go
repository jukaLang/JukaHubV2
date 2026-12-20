package main

// jukalinux_setup.go — first-run setup and the sign-in screen. The account
// email/password is asked once; the login secret is a separate choice (PIN,
// pattern, button combo, password or none).
//
// Both screens are laid out from the panel and the text size
// (jukalinux_metrics.go) and flow downwards: nothing sits at a fixed pixel.
// While a field is being typed, the screen shows that field and the keyboard
// and nothing else, which is what fits a 720-line panel at the largest text.
// Every hint names the buttons of what is in hand (ADR 0003).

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

// jlxSetupStepNamesForMode leaves the Look step out in Evergreen, whose green
// skin is the mode, not a choice.
func jlxSetupStepNamesForMode() []string {
	if jlxFixedSkin() {
		return jlxSetupStepNames[:jlxSetupTheme]
	}
	return jlxSetupStepNames
}

type jlxSetup struct {
	step int
	// addUser means this is the "Add another user" flow, not first-run setup.
	addUser bool
	// quickStart means this setup is the Quick start variant: the account
	// email is generated, the sign-in is a 4-digit PIN, and the Name and
	// Look steps are skipped.
	quickStart bool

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
	jlx.switcher.open = false
	jlx.adjust = jlxAdjust{}
	jlx.drag = jlxDrag{}
	jlx.kb.active = false

	theme := jlxModeTheme()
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

// jlxSetupQuick starts the Quick start variant from the Welcome step. The
// account email is generated as you@<mode domain>, the name comes from it,
// and the sign-in is a 4-digit PIN, so the Name and Look steps are skipped.
func jlxSetupQuick(config *Config) {
	if config == nil {
		return
	}
	email := "you@" + jlxEmailDomainForMode()
	jlx.setup.quickStart = true
	jlx.setup.email = email
	jlx.setup.name = jlxEmailName(email)
	jlx.setup.loginKind = "pin"
	jlx.setup.step = jlxSetupAccount
	jlx.setup.field = 0
	jlx.focusID = "setup:field:email"
	jlxKeyboardOpen("email")
	PlayActivateSound()
	frameMarkDirty()
}

func jlxSetupBack(config *Config) {
	if jlx.kb.active {
		jlxKeyboardClose()
		return
	}
	if jlx.setup.step > jlxSetupWelcome {
		jlx.setup.step--
		if jlx.setup.step == jlxSetupWelcome {
			jlx.setup.quickStart = false
		}
		jlx.setup.err = ""
		if jlx.setup.step == jlxSetupAccount {
			jlx.focusID = "setup:field:email"
		} else if jlx.setup.step == jlxSetupName {
			jlx.focusID = "setup:field:name"
		} else if jlx.setup.step == jlxSetupLogin {
			jlx.focusID = "setup:method:" + jlxNormalizeLoginKind(jlx.setup.loginKind)
		} else {
			jlx.focusID = "setup:next"
		}
		PlayBackSound()
		frameMarkDirty()
		return
	}
	if jlx.setup.addUser {
		jlx.screen = jlxScreenDesktop
		jlx.setup = jlxSetup{}
		jlx.focusID = ""
		PlayBackSound()
		frameMarkDirty()
		return
	}
	jlxClose(config)
	PlayBackSound()
}

func jlxSetupNext(config *Config) {
	jlx.setup.err = ""
	switch jlx.setup.step {
	case jlxSetupWelcome:
		jlx.setup.quickStart = false
		jlx.setup.step = jlxSetupAccount
		jlx.setup.field = 0
		jlx.focusID = "setup:field:email"
		jlxKeyboardOpen("email")
	case jlxSetupAccount:
		email := strings.ToLower(strings.TrimSpace(jlx.setup.email))
		if jlx.setup.quickStart && email != "you@"+jlxEmailDomainForMode() {
			jlxSetupError("Quick start uses the generated account email.")
			return
		}
		if !jlxEmailOK(email) {
			jlxSetupError("Use an email ending in @" + jlxEmailDomainDisplayForMode() + ".")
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
		if jlx.setup.quickStart {
			// Quick start skips the Name step: the email names the user.
			jlx.setup.step = jlxSetupLogin
			jlx.setup.field = 3
			jlx.focusID = jlxSetupSecretFocus()
		} else {
			jlx.setup.step = jlxSetupName
			jlx.setup.field = 2
			jlx.focusID = "setup:field:name"
		}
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
		if jlxFixedSkin() || jlx.setup.quickStart {
			// Evergreen is a fixed skin: there is no look to pick.
			// Quick start also skips the Look step.
			jlxFinishSetup(config)
		} else {
			jlx.setup.step = jlxSetupTheme
			jlx.focusID = "setup:next"
		}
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
		if jlx.setup.quickStart && len(jlx.setup.pin) != 4 {
			return "Quick start uses a 4-digit PIN."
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
	frameMarkDirty()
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
	userTheme := jlxNormalizeTheme(jlx.setup.theme)
	if jlxFixedSkin() {
		// Evergreen keeps its own green. The account keeps a normal theme for
		// when the same user opens JukaLinux.
		userTheme = "dark"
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
		Theme:       userTheme,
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
		jlxSetupError("Could not save " + jlxName() + " state: " + err.Error())
		return
	}
	// The new shell's pointer is Blossom, as requested. This is a normal
	// JukaHub setting, so it also survives when JukaLinux is closed.
	jlxSetBlossomCursor(config)
	PlaySuccessSound()
	jlxDesktopStart(config)
	jlxNotice("Welcome to "+jlxName()+", "+user.Name+".", false)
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
		frameMarkDirty()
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
	frameMarkDirty()
	return true
}

// jlxComboFocus reports whether the highlight is on the combo's own row of
// button caps. Only there are A, B, X, Y, L1 and R1 the combo's: on any other
// control they are the buttons they always are, so a pad can walk off the row
// and press Undo, Clear, Back or another method. (They used to be combo input
// everywhere on the step, and a pad that picked this method could not leave.)
func jlxComboFocus(prefix string) bool {
	rest, ok := strings.CutPrefix(jlx.focusID, prefix)
	return ok && rest != "undo" && rest != "clear"
}

// jlxComboButton names a pad button for a combo, or "".
func jlxComboButton(button uint8) string {
	switch button {
	case sdl.CONTROLLER_BUTTON_A:
		return "A"
	case sdl.CONTROLLER_BUTTON_B:
		return "B"
	case sdl.CONTROLLER_BUTTON_X:
		return "X"
	case sdl.CONTROLLER_BUTTON_Y:
		return "Y"
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		return "L1"
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		return "R1"
	}
	return ""
}

func jlxSetupPad(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	if jlx.setup.step != jlxSetupLogin {
		return false
	}
	switch jlxNormalizeLoginKind(jlx.setup.loginKind) {
	case "buttons":
		if !jlxComboFocus("setup:btn:") {
			return false
		}
		if name := jlxComboButton(uint8(e.Button)); name != "" {
			jlxSetupButtonAdd(name, config)
			return true
		}
		if e.Button == sdl.CONTROLLER_BUTTON_START {
			jlxSetupNext(config)
			return true
		}
	case "pattern":
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_A:
			if idx, ok := jlxPatternFocusIndex(jlx.focusID, "setup:dot:"); ok {
				jlxSetupPatternAdd(idx, config)
				return true
			}
		case sdl.CONTROLLER_BUTTON_X:
			jlxSetupPatternUndo()
			return true
		case sdl.CONTROLLER_BUTTON_START:
			jlxSetupNext(config)
			return true
		}
	case "pin":
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_START:
			jlxSetupNext(config)
			return true
		case sdl.CONTROLLER_BUTTON_X:
			// X is Backspace here as it is on the keyboard.
			if strings.HasPrefix(jlx.focusID, "setup:pin:") {
				jlxSetupPinBack()
				return true
			}
		}
	}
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
		frameMarkDirty()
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
		frameMarkDirty()
	}
}

func jlxSetupPinAdd(digit string) {
	if len(jlx.setup.pin) >= 8 {
		return
	}
	jlx.setup.pin += digit
	jlx.setup.err = ""
	PlayActivateSound()
	frameMarkDirty()
}

func jlxSetupPinBack() {
	jlx.setup.pin = jlxDropLastRune(jlx.setup.pin)
	jlx.setup.err = ""
	PlayBackSound()
	frameMarkDirty()
}

func jlxDropLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	return string(r[:len(r)-1])
}

func jlxSetupSetKind(kind string) {
	if jlx.setup.quickStart && jlxNormalizeLoginKind(kind) != "pin" {
		// Quick start signs in with a 4-digit PIN.
		kind = "pin"
	}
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
	jlx.switcher.open = false
	jlx.adjust = jlxAdjust{}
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
		return "login:pin:1"
	case "pattern":
		return "login:dot:0"
	case "password":
		return "login:field"
	case "buttons":
		return "login:btn:A"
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
			jlxMoveFocus(-1, 0, "login:")
		case sdl.K_DOWN, sdl.K_RIGHT, sdl.K_TAB:
			jlxMoveFocus(1, 0, "login:")
		case sdl.K_RETURN, sdl.K_KP_ENTER:
			if idx, ok := jlxLoginFocusIndex(jlx.focusID); ok {
				jlxPickLoginUser(idx)
			} else {
				jlxActivateFocused(config)
			}
		}
		frameMarkDirty()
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
		frameMarkDirty()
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
	frameMarkDirty()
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
		case sdl.CONTROLLER_BUTTON_A, sdl.CONTROLLER_BUTTON_START:
			if idx, ok := jlxLoginFocusIndex(jlx.focusID); ok {
				jlxPickLoginUser(idx)
				return true
			}
		}
		return false
	}
	switch jlxNormalizeLoginKind(u.LoginKind) {
	case "buttons":
		if !jlxComboFocus("login:btn:") {
			if e.Button == sdl.CONTROLLER_BUTTON_START {
				jlxLoginSubmit(config)
				return true
			}
			return false
		}
		if name := jlxComboButton(uint8(e.Button)); name != "" {
			jlxLoginButtonAdd(name, config)
			return true
		}
		if e.Button == sdl.CONTROLLER_BUTTON_START {
			jlxLoginSubmit(config)
			return true
		}
	case "pattern":
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_A:
			if idx, ok := jlxPatternFocusIndex(jlx.focusID, "login:dot:"); ok {
				jlxLoginPatternAdd(idx, config)
				return true
			}
		case sdl.CONTROLLER_BUTTON_X:
			if n := len(jlx.login.pattern); n > 0 {
				jlx.login.pattern = jlx.login.pattern[:n-1]
				PlayBackSound()
				frameMarkDirty()
			}
			return true
		case sdl.CONTROLLER_BUTTON_START:
			jlxLoginSubmit(config)
			return true
		}
	case "pin":
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_START:
			jlxLoginSubmit(config)
			return true
		case sdl.CONTROLLER_BUTTON_X:
			if strings.HasPrefix(jlx.focusID, "login:pin:") {
				jlxLoginPinBack()
				return true
			}
		}
	case "none", "password":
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
	frameMarkDirty()
}

func jlxLoginPinBack() {
	jlx.login.entry = jlxDropLastRune(jlx.login.entry)
	jlx.login.err = ""
	PlayBackSound()
	frameMarkDirty()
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
	frameMarkDirty()
}

func jlxLoginSubmit(config *Config) {
	u := jlxLoginUser()
	if u == nil {
		return
	}
	frameMarkDirty()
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
	if wait := jlxLoginWait(u.ID, time.Now()); wait > 0 && jlxNormalizeLoginKind(u.LoginKind) != "none" {
		jlxLoginResetInput()
		jlx.login.err = fmt.Sprintf("Too many wrong tries. Wait %d s.", int(wait.Round(time.Second)/time.Second))
		PlayErrorSound()
		return
	}
	if !jlxVerifyLogin(*u, value) {
		jlxLoginMiss(u.ID, time.Now())
		jlxLoginResetInput()
		// Clear the entry, not the error: the next frame must still say why.
		jlx.login.err = "That did not match. Try again."
		PlayErrorSound()
		return
	}
	jlxLoginClear(u.ID)
	jlx.kb.active = false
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
	showToast(jlxName()+" auto-start is off; it is still in Start → Tools → "+jlxName(), sdl.Color{R: 85, G: 214, B: 255, A: 255})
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

// ── Shared UI pieces ─────────────────────────────────────────────────────

// jlxTextField draws a labelled field with its top at y and returns the y
// under it. The label is over the field; the value is content and drawn as
// typed.
func jlxTextField(r *sdl.Renderer, config *Config, L jlxPalette, id, label, value string, secret bool, x, y, width int32, target string) int32 {
	m := jlxM()
	jlxText(r, config, "caption", jlxTruncate(config, "caption", label, width), L.muted, x, y)
	rect := sdl.Rect{X: x, Y: y + m.lineH[jlxRoleCaption] + jlxS(4), W: width, H: m.fieldH}
	focused := jlx.focusID == id || (jlx.kb.active && jlx.kb.target == target)
	fill, border := L.surface2, L.border
	if focused {
		fill, border = L.raised, L.accent
	}
	jlxPanel(r, rect, m.radius, fill, border)
	display := value
	if secret {
		display = strings.Repeat("*", len([]rune(value)))
	}
	textX, textY := rect.X+m.pad+m.gap, jlxMidY(rect.Y, rect.H, "body")
	room := rect.W - 2*(m.pad+m.gap)
	if display == "" {
		// What opens the keyboard, in the words of what is in hand.
		hint := hintSentence("Press %s to type", "A", "Type")
		jlxText(r, config, "body", jlxTruncate(config, "body", hint, room), L.muted, textX, textY)
	} else {
		display = jlxTailRaw(config, "body", display, room-jlxS(4))
		jlxTextRaw(r, config, "body", display, L.ink, textX, textY)
	}
	if focused {
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: textX + 2 + jlxTextWidthRaw(config, "body", display)*jlxBoolInt(value != ""), Y: rect.Y + rect.H/5, W: 2, H: rect.H * 3 / 5})
	}
	jlxAddHit(id, rect, true, func(c *Config) {
		jlx.focusID = id
		if target != "" {
			jlxKeyboardOpen(target)
		}
		PlayActivateSound()
	})
	return rect.Y + rect.H
}

func jlxBoolInt(on bool) int32 {
	if on {
		return 1
	}
	return 0
}

// jlxPinDots draws the eight PIN places centred on cx and returns the y
// under them.
func jlxPinDots(r *sdl.Renderer, config *Config, L jlxPalette, current string, cx, y int32) int32 {
	const count = 8
	dot := jlxS(12)
	gap := jlxS(12)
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
	return y + dot
}

// jlxPinPadSize is the size of the PIN pad: three keys across, four down.
func jlxPinPadSize() (cellW, cellH, gap int32) {
	m := jlxM()
	cellW = jlxS(72)
	if min := m.lineH[jlxRoleHeading] * 2; cellW < min {
		cellW = min
	}
	return cellW, m.keyH, m.gap
}

// jlxPinPad draws the PIN pad with its top centre at (cx, y) and returns the
// y under it. maxH bounds its height: on a short panel the keys get lower.
func jlxPinPad(r *sdl.Renderer, config *Config, L jlxPalette, cx, y, maxH int32, setup bool) int32 {
	keys := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "back", "0", "clear"}
	cellW, cellH, gap := jlxPinPadSize()
	if need := 4*cellH + 3*gap; need > maxH && maxH > 0 {
		cellH = (maxH - 3*gap) / 4
	}
	font := "heading"
	if jlxLineH(config, font) > cellH {
		font = "label"
	}
	x := cx - (3*cellW+2*gap)/2
	for i, key := range keys {
		col := int32(i % 3)
		row := int32(i / 3)
		rect := sdl.Rect{X: x + col*(cellW+gap), Y: y + row*(cellH+gap), W: cellW, H: cellH}
		idPrefix := "login:pin:"
		if setup {
			idPrefix = "setup:pin:"
		}
		id := idPrefix + key
		border := L.border
		if jlx.focusID == id {
			border = L.accent
		}
		jlxPanel(r, rect, jlxS(9), L.surface2, border)
		label := key
		if key == "back" {
			label = "←"
		} else if key == "clear" {
			label = "C"
		}
		lw := jlxTextWidthRaw(config, font, label)
		jlxTextRaw(r, config, font, label, L.ink, rect.X+(rect.W-lw)/2, jlxMidY(rect.Y, rect.H, font))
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
	return y + 4*cellH + 3*gap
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

// jlxPatternGrid draws the nine dots in a square of the given side with its
// top left at (x, y).
func jlxPatternGrid(r *sdl.Renderer, config *Config, L jlxPalette, points []int, idPrefix string, x, y, side int32, setup bool) {
	gap := jlxS(12)
	cell := (side - 2*gap) / 3
	center := func(i int) (int32, int32) {
		col, row := int32(i%3), int32(i/3)
		return x + col*(cell+gap) + cell/2, y + row*(cell+gap) + cell/2
	}
	// Lines first, dots after.
	jlxSetColor(r, L.accent)
	for i := 1; i < len(points); i++ {
		x1, y1 := center(points[i-1])
		x2, y2 := center(points[i])
		_ = r.DrawLine(x1, y1, x2, y2)
	}
	font := "label"
	if jlxLineH(config, font) > cell/2 {
		font = "caption"
	}
	for i := 0; i < 9; i++ {
		col, row := int32(i%3), int32(i/3)
		dot := sdl.Rect{X: x + col*(cell+gap), Y: y + row*(cell+gap), W: cell, H: cell}
		id := fmt.Sprintf("%s%d", idPrefix, i)
		focused := jlx.focusID == id
		fill, border := L.surface2, L.border
		if focused {
			fill, border = L.raised, L.accent
		}
		jlxPanel(r, dot, cell/2, fill, border)
		// The dot and its order number.
		in := cell / 2
		inner := sdl.Rect{X: dot.X + (cell-in)/2, Y: dot.Y + (cell-in)/2, W: in, H: in}
		c := L.border
		n := indexOfInt(points, i)
		if n >= 0 {
			c = L.accent
		}
		jlxPanel(r, inner, in/2, c, sdl.Color{})
		if n >= 0 && jlxLineH(config, font) <= in {
			num := fmt.Sprintf("%d", n+1)
			jlxTextRaw(r, config, font, num, jlxDarkInk, inner.X+(inner.W-jlxTextWidthRaw(config, font, num))/2, jlxMidY(inner.Y, inner.H, font))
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

// jlxPatternHint says how the dots are joined, in the words of what is in
// hand.
func jlxPatternHint(points int) string {
	count := fmt.Sprintf(uiT("%d points"), points)
	if hintsUseKeyboard() {
		return count + "  ·  " + uiT("Click the dots in order.")
	}
	return count + "  ·  " + jlxHintLine(FooterHint{"A", "Add"}, FooterHint{"X", "Undo"}, FooterHint{"Start", "Done"})
}

// jlxComboHint says how a button combo is entered.
func jlxComboHint() string {
	if hintsUseKeyboard() {
		return uiT("Click the buttons in order.")
	}
	return hintSentence2("Press your combo, then %s. The %s leaves this row.", "Start", "Done", "D-pad", "Move")
}

// jlxButtonCombo draws the combo's row of button caps, the combo so far, and
// Undo and Clear, in a column width wide with its top left at (x, y). It
// returns the y under it.
func jlxButtonCombo(r *sdl.Renderer, config *Config, L jlxPalette, buttons []string, idPrefix string, x, y, width int32, setup bool) int32 {
	m := jlxM()
	labels := []string{"A", "B", "X", "Y", "L1", "R1"}
	capW := (width - 5*m.gap) / 6
	if max := jlxS(72); capW > max {
		capW = max
	}
	font := "heading"
	if jlxTextWidthRaw(config, font, "R1") > capW-4 {
		font = "label"
	}
	// The row with the combo's focus is marked: here every button is input.
	if jlxComboFocus(idPrefix) {
		jlxPanel(r, sdl.Rect{X: x - m.gap, Y: y - m.gap, W: 6*capW + 5*m.gap + 2*m.gap, H: m.keyH + 2*m.gap}, m.radius, sdl.Color{R: L.accent.R, G: L.accent.G, B: L.accent.B, A: 36}, L.accent)
	}
	for i, label := range labels {
		rect := sdl.Rect{X: x + int32(i)*(capW+m.gap), Y: y, W: capW, H: m.keyH}
		id := idPrefix + label
		border := L.border
		if jlx.focusID == id {
			border = L.accent
		}
		jlxPanel(r, rect, jlxS(9), L.surface2, border)
		lw := jlxTextWidthRaw(config, font, label)
		jlxTextRaw(r, config, font, label, L.ink, rect.X+(rect.W-lw)/2, jlxMidY(rect.Y, rect.H, font))
		jlxAddHit(id, rect, true, func(c *Config) {
			if setup {
				jlxSetupButtonAdd(label, c)
			} else {
				jlxLoginButtonAdd(label, c)
			}
		})
	}
	y += m.keyH + 2*m.gap
	// The combo itself is never shown at sign-in: only how long it is.
	seq := strings.Join(buttons, "  ›  ")
	if !setup {
		seq = strings.Repeat("●  ", len(buttons))
	}
	if seq == "" {
		jlxText(r, config, "body", jlxTruncate(config, "body", "Nothing pressed yet", width), L.muted, x, y)
	} else {
		jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", seq, width), L.ink, x, y)
	}
	y += m.lineH[jlxRoleBody] + m.gap
	undoW, clearW := jlxButtonW(config, "Undo"), jlxButtonW(config, "Clear")
	jlxButton(r, config, L, idPrefix+"undo", sdl.Rect{X: x, Y: y, W: undoW, H: m.btnH}, "Undo", false, func(*Config) {
		if setup {
			jlxSetupButtonUndo()
		} else if n := len(jlx.login.buttons); n > 0 {
			jlx.login.buttons = jlx.login.buttons[:n-1]
		}
	})
	jlxButton(r, config, L, idPrefix+"clear", sdl.Rect{X: x + undoW + m.gap, Y: y, W: clearW, H: m.btnH}, "Clear", false, func(*Config) {
		if setup {
			jlx.setup.buttons = nil
		} else {
			jlx.login.buttons = nil
		}
	})
	return y + m.btnH
}

// jlxDrawTyping is a screen while one of its fields is being typed: the field
// at the top of area and the keyboard filling the rest.
func jlxDrawTyping(r *sdl.Renderer, config *Config, L jlxPalette, area sdl.Rect, id, label, value string, secret bool) {
	m := jlxM()
	width := area.W
	if max := jlxS(620); width > max {
		width = max
	}
	y := jlxTextField(r, config, L, id, label, value, secret, area.X, area.Y, width, jlx.kb.target)
	y += 2 * m.gap
	rows := len(jlxKbRowsNow())
	h := jlxKbHeight(rows, false)
	if room := area.Y + area.H - y; h > room {
		h = room
	}
	jlxDrawKeyboard(r, config, L, sdl.Rect{X: area.X, Y: y, W: area.W, H: h}, false)
}

// jlxTypingField is the field the keyboard is typing into on setup or
// sign-in: its id, label and value.
func jlxTypingField() (id, label, value string, secret bool) {
	switch jlx.kb.target {
	case "email":
		return "setup:field:email", "Email", jlx.setup.email, false
	case "accountPass":
		return "setup:field:pass", "Account password", jlx.setup.accountPass, true
	case "name":
		return "setup:field:name", "Your name", jlx.setup.name, false
	case "loginPass":
		return "setup:field:loginpass", "Login password", jlx.setup.loginPass, true
	case "loginEntry":
		return "login:field", "Password", jlx.login.entry, true
	}
	return "", "", "", false
}

// ── Setup render ─────────────────────────────────────────────────────────

func jlxDrawSetup(r *sdl.Renderer, config *Config, L jlxPalette) {
	m := jlxM()
	jlxDrawWallpaper(r, config, L)
	margin := 2 * m.pad
	w := jlxS(1000)
	if w > screenWidth-2*margin {
		w = screenWidth - 2*margin
	}
	h := jlxS(650)
	if h > screenHeight-2*margin {
		h = screenHeight - 2*margin
	}
	x, y := (screenWidth-w)/2, (screenHeight-h)/2
	card := sdl.Rect{X: x, Y: y, W: w, H: h}
	radius := jlxS(26)
	jlxPanel(r, sdl.Rect{X: x + jlxS(7), Y: y + jlxS(9), W: w, H: h}, radius, sdl.Color{R: 0, G: 0, B: 0, A: 140}, sdl.Color{})
	jlxPanel(r, card, radius, L.surface, L.border)

	inset := 3 * m.pad
	lhTitle, lhBody, lhCap := m.lineH[jlxRoleTitle], m.lineH[jlxRoleBody], m.lineH[jlxRoleCaption]
	railW := w * 28 / 100
	rail := sdl.Rect{X: x, Y: y, W: railW, H: h}
	jlxPanel(r, rail, radius, jlxMix(L.surface2, L.accent2, 0.18), sdl.Color{})
	// Soft vertical bands inside the brand rail, running cyan to violet. They
	// start and end inside the rounded corners, so the rail keeps its shape.
	innerH := rail.H - 2*radius
	if innerH < 10 {
		innerH = 10
	}
	for i := int32(0); i < 10; i++ {
		a := uint8(10 + i*2)
		c := jlxMix(L.accent, L.accent2, float64(i)/9)
		jlxSetColor(r, sdl.Color{R: c.R, G: c.G, B: c.B, A: a})
		_ = r.FillRect(&sdl.Rect{X: rail.X, Y: rail.Y + radius + i*innerH/10, W: rail.W, H: innerH/10 + 1})
	}
	// The brand rule down the rail's inner edge, clear of its rounded corners.
	jlxBrandRule(r, sdl.Rect{X: rail.X + rail.W - 3, Y: rail.Y + radius, W: 3, H: rail.H - 2*radius}, L)
	rx, rw := rail.X+inset, railW-2*inset
	ry := rail.Y + inset
	mark := sdl.Rect{X: rx, Y: ry, W: jlxS(52), H: jlxS(52)}
	jlxBrandMark(r, mark, L)
	ry += mark.H + m.gap
	pale := L.muted
	jlxText(r, config, "title", jlxTruncate(config, "title", jlxName(), rw), L.ink, rx, ry)
	ry += lhTitle
	jlxText(r, config, "caption", jlxTruncate(config, "caption", "A JukaHub shell", rw), pale, rx, ry)
	ry += lhCap + 2*m.pad
	useY := rail.Y + rail.H - inset - m.btnH
	stepH := lhBody + m.gap
	stepNames := jlxSetupStepNamesForMode()
	if jlx.setup.quickStart {
		// Quick start skips the Name step, so its rail row is left out.
		kept := make([]string, 0, len(stepNames))
		for i, n := range stepNames {
			if i == int(jlxSetupName) {
				continue
			}
			kept = append(kept, n)
		}
		stepNames = kept
	}
	for i, name := range stepNames {
		top := ry + int32(i)*stepH
		if top+stepH > useY-m.gap {
			break
		}
		active := i == jlx.setup.step
		done := i < jlx.setup.step
		c := jlxMix(L.muted, L.ink, 0.25)
		if active {
			c = L.ink
		} else if done {
			c = L.accent
		}
		dot := jlxS(12)
		dotRect := sdl.Rect{X: rx, Y: top + (lhBody-dot)/2, W: dot, H: dot}
		if active {
			jlxPanel(r, sdl.Rect{X: dotRect.X - jlxS(4), Y: dotRect.Y - jlxS(4), W: dot + jlxS(8), H: dot + jlxS(8)}, dot, sdl.Color{}, L.accent)
		}
		jlxPanel(r, dotRect, dot/2, c, sdl.Color{})
		jlxText(r, config, "body", jlxTruncate(config, "body", name, rw-dot-m.pad), c, rx+dot+m.pad, top)
	}
	use := sdl.Rect{X: rail.X + 2*m.pad, Y: useY, W: railW - 4*m.pad, H: m.btnH}
	useBorder := jlxMix(L.border, L.ink, 0.35)
	if jlx.focusID == "setup:juka" {
		useBorder = L.accent
	}
	jlxPanel(r, use, m.radius, L.raised, useBorder)
	jlxCenterText(r, config, "label", jlxTruncate(config, "label", "Use JukaHub", use.W-2*m.pad), L.ink, use.X+use.W/2, jlxMidY(use.Y, use.H, "label"))
	jlxAddHit("setup:juka", use, true, func(c *Config) { jlxSwitchToJukaHub(c) })

	cx := x + railW + inset
	cw := w - railW - 2*inset
	top := y + inset
	bottom := y + h - inset

	// While a field is typed, the field and the keyboard have the card.
	if jlx.kb.active {
		id, label, value, secret := jlxTypingField()
		area := sdl.Rect{X: cx, Y: top, W: cw, H: bottom - top}
		if jlx.setup.err != "" {
			jlxText(r, config, "body", jlxTruncate(config, "body", jlx.setup.err, cw), L.bad, cx, bottom-lhBody)
			area.H -= lhBody + m.gap
		}
		jlxDrawTyping(r, config, L, area, id, label, value, secret)
		return
	}

	// The footer: Back, the next step, and between them what the buttons do.
	label := "Continue"
	if jlx.setup.step == jlxSetupWelcome {
		label = "Get started"
	}
	if jlx.setup.step == jlxSetupTheme {
		label = "Finish setup"
	}
	footY := bottom - m.btnH
	backW, nextW := jlxButtonW(config, "Back"), jlxButtonW(config, label)
	jlxButton(r, config, L, "setup:back", sdl.Rect{X: cx, Y: footY, W: backW, H: m.btnH}, "Back", false, func(c *Config) { jlxSetupBack(c) })
	jlxButton(r, config, L, "setup:next", sdl.Rect{X: cx + cw - nextW, Y: footY, W: nextW, H: m.btnH}, label, true, func(c *Config) { jlxSetupNext(c) })
	if hintW := cw - backW - nextW - 2*m.pad; hintW > jlxS(120) {
		jlxDrawHint(r, config, L, sdl.Rect{X: cx + backW + m.pad, Y: footY, W: hintW, H: m.btnH}, FooterHint{"A", "Select"}, FooterHint{"B", "Back"})
	}
	// The error line sits over the footer.
	errY := footY - m.gap - lhBody
	if jlx.setup.err != "" {
		jlxText(r, config, "body", jlxTruncate(config, "body", jlx.setup.err, cw), L.bad, cx, errY)
	}
	limit := errY - m.gap

	// The step: a title, a line under it, then its own content, flowing down.
	title, sub := "", ""
	switch jlx.setup.step {
	case jlxSetupWelcome:
		title, sub = "Welcome to "+jlxName(), "Set up this device in a few steps."
	case jlxSetupAccount:
		title, sub = "Create your account", "The device account, not the login secret."
	case jlxSetupName:
		title, sub = "What should we call you?", "The name appears on the login screen, the desktop and the Start menu."
	case jlxSetupLogin:
		title, sub = "How will you sign in?", "This is the login secret, separate from the account password."
	case jlxSetupTheme:
		title, sub = "Choose a look", fmt.Sprintf("%d themes, one brand. %s is the default.", len(jlxThemeOrder), jlxThemeLabel(jlxModeTheme()))
	}
	cy := top
	jlxText(r, config, "title", jlxTruncate(config, "title", title, cw), L.ink, cx, cy)
	cy += lhTitle + jlxS(4)
	cy = jlxWrappedText(r, config, "body", sub, L.muted, cx, cy, cw, 2) + m.pad

	switch jlx.setup.step {
	case jlxSetupWelcome:
		body := "Give " + jlxName() + " its own account, choose how you sign in, and land on a desktop built for the pad as much as the mouse."
		cy = jlxWrappedText(r, config, "body", body, L.muted, cx, cy, cw, 4) + m.pad
		bullets := []string{"A separate account email and password", "A PIN, pattern, button combo, password or no login"}
		if !jlxFixedSkin() {
			bullets = append(bullets, fmt.Sprintf("%d looks, changeable any time", len(jlxThemeOrder)))
		}
		for _, b := range bullets {
			if cy+lhBody > limit {
				break
			}
			dot := jlxS(10)
			jlxPanel(r, sdl.Rect{X: cx, Y: cy + (lhBody-dot)/2, W: dot, H: dot}, dot/2, L.accent, sdl.Color{})
			cy = jlxWrappedText(r, config, "body", b, L.ink, cx+dot+m.pad, cy, cw-dot-m.pad, 2) + jlxS(4)
		}
		// The Quick start variant: the account email is generated, the
		// sign-in is a 4-digit PIN, and the Name and Look steps are
		// skipped.
		if cy+m.btnH <= limit {
			btnW := jlxButtonW(config, "Quick start")
			if btnW <= cw-2*m.pad {
				rect := sdl.Rect{X: cx, Y: cy, W: btnW, H: m.btnH}
				jlxButton(r, config, L, "setup:quick", rect, "Quick start", false, func(c *Config) { jlxSetupQuick(c) })
			}
		}
	case jlxSetupAccount:
		fieldW := cw
		if max := jlxS(560); fieldW > max {
			fieldW = max
		}
		cy = jlxTextField(r, config, L, "setup:field:email", "Email", jlx.setup.email, false, cx, cy, fieldW, "email") + m.pad
		cy = jlxTextField(r, config, L, "setup:field:pass", "Account password", jlx.setup.accountPass, true, cx, cy, fieldW, "accountPass") + m.pad
		if cy+lhBody <= limit {
			cy = jlxWrappedText(r, config, "body", "Use an address ending in @"+jlxEmailDomainDisplayForMode()+".", L.muted, cx, cy, cw, 2)
		}
		if cy+lhBody <= limit {
			jlxWrappedText(r, config, "body", hintSentence("Press %s on a field to open the keyboard.", "A", "Open"), L.muted, cx, cy, cw, 2)
		}
	case jlxSetupName:
		fieldW := cw
		if max := jlxS(520); fieldW > max {
			fieldW = max
		}
		jlxTextField(r, config, L, "setup:field:name", "Your name", jlx.setup.name, false, cx, cy, fieldW, "name")
	case jlxSetupLogin:
		cy = jlxDrawMethodCards(r, config, L, cx, cy, cw) + 2*m.pad
		jlxDrawSecret(r, config, L, cx, cy, cw, limit-cy)
	case jlxSetupTheme:
		jlxDrawThemeStep(r, config, L, sdl.Rect{X: cx, Y: cy, W: cw, H: limit - cy})
	}
}

// jlxDrawSecret draws the entry of the sign-in secret being set up, in the
// room it is given.
func jlxDrawSecret(r *sdl.Renderer, config *Config, L jlxPalette, x, y, width, room int32) {
	m := jlxM()
	lhBody := m.lineH[jlxRoleBody]
	switch jlxNormalizeLoginKind(jlx.setup.loginKind) {
	case "pin":
		py := jlxPinDots(r, config, L, jlx.setup.pin, x+width/2, y) + m.pad
		jlxPinPad(r, config, L, x+width/2, py, room-(py-y), true)
	case "pattern":
		side := room - lhBody - m.gap
		if max := jlxS(232); side > max {
			side = max
		}
		if side > width {
			side = width
		}
		jlxPatternGrid(r, config, L, jlx.setup.pattern, "setup:dot:", x, y, side, true)
		// The hint goes beside the dots where there is room, under them
		// otherwise.
		if tw := width - side - 2*m.pad; tw > jlxS(180) {
			ty := jlxWrappedText(r, config, "body", jlxPatternHint(len(jlx.setup.pattern)), L.muted, x+side+2*m.pad, y, tw, 3)
			jlxWrappedText(r, config, "body", "Connect at least 4 dots.", L.muted, x+side+2*m.pad, ty+m.gap, tw, 2)
		} else {
			jlxText(r, config, "body", jlxTruncate(config, "body", jlxPatternHint(len(jlx.setup.pattern)), width), L.muted, x, y+side+m.gap)
		}
	case "buttons":
		cy := jlxButtonCombo(r, config, L, jlx.setup.buttons, "setup:btn:", x, y+m.gap, width, true) + m.pad
		if cy+lhBody <= y+room {
			jlxWrappedText(r, config, "body", jlxComboHint(), L.muted, x, cy, width, 2)
		}
	case "password":
		fieldW := width
		if max := jlxS(520); fieldW > max {
			fieldW = max
		}
		jlxTextField(r, config, L, "setup:field:loginpass", "Login password", jlx.setup.loginPass, true, x, y, fieldW, "loginPass")
	case "none":
		h := 2*m.pad + m.lineH[jlxRoleHeading] + 2*(lhBody+jlxS(4))
		if h > room {
			h = room
		}
		box := sdl.Rect{X: x, Y: y, W: width, H: h}
		jlxPanel(r, box, jlxS(12), L.surface2, L.border)
		jlxText(r, config, "heading", jlxTruncate(config, "heading", "No login secret", width-4*m.pad), L.ink, x+2*m.pad, y+m.pad)
		jlxWrappedText(r, config, "body", "Anyone who picks this user gets in. Choose this only on a trusted device.", L.muted, x+2*m.pad, y+m.pad+m.lineH[jlxRoleHeading], width-4*m.pad, 2)
	}
}

// jlxDrawThemeStep is setup's last step: a miniature desktop in the look
// being chosen, and the button that switches it.
func jlxDrawThemeStep(r *sdl.Renderer, config *Config, L jlxPalette, area sdl.Rect) {
	m := jlxM()
	key := jlxNormalizeTheme(jlx.setup.theme)
	rowH := m.btnH
	preview := sdl.Rect{X: area.X, Y: area.Y, W: area.W, H: area.H - rowH - m.pad}
	if max := jlxS(250); preview.H > max {
		preview.H = max
	}
	if preview.H > jlxS(60) {
		jlxPanel(r, preview, jlxS(16), L.surface2, L.border)
		inner := sdl.Rect{X: preview.X + m.pad, Y: preview.Y + m.pad, W: preview.W - 2*m.pad, H: preview.H - 2*m.pad}
		// L already is the chosen theme's palette: jlxThemeName reads the
		// setup's own theme while setup is on screen.
		jlxPanel(r, inner, m.radius, L.bg, L.border)
		// The look's own light: the cyan and violet blooms, so the miniature
		// reads as the desktop rather than a flat swatch. High Contrast has
		// none, matching its wallpaper.
		if key != "highcontrast" {
			blob := inner.H * 2
			homeGlowBlob(r, sdl.Rect{X: inner.X - blob/3, Y: inner.Y - blob/2, W: blob, H: blob}, L.accent, 34)
			homeGlowBlob(r, sdl.Rect{X: inner.X + inner.W - blob*2/3, Y: inner.Y + inner.H - blob/2, W: blob, H: blob}, L.accent2, 30)
		}
		// A miniature desktop: three app tiles and a shelf.
		tile := inner.H / 4
		for i := int32(0); i < 3; i++ {
			rect := sdl.Rect{X: inner.X + m.pad + i*(tile+m.gap), Y: inner.Y + m.pad, W: tile, H: tile}
			jlxPanel(r, rect, tile/4, L.raised, L.border)
			iconDraw(r, []string{"store", "settings", "camera"}[i], sdl.Rect{X: rect.X + tile/4, Y: rect.Y + tile/4, W: tile / 2, H: tile / 2}, L.accent)
		}
		shelfH := inner.H / 6
		shelf := sdl.Rect{X: inner.X + m.pad, Y: inner.Y + inner.H - m.pad - shelfH, W: inner.W - 2*m.pad, H: shelfH}
		jlxPanel(r, shelf, shelfH/3, L.surface, L.border)
		jlxBrandRule(r, sdl.Rect{X: shelf.X + shelfH/3, Y: shelf.Y, W: shelf.W - 2*(shelfH/3), H: 2}, L)
		jlxSetColor(r, L.muted)
		for i := int32(0); i < 3; i++ {
			_ = r.FillRect(&sdl.Rect{X: shelf.X + m.pad + i*(shelfH+m.gap), Y: shelf.Y + shelfH/4, W: shelfH / 2, H: shelfH / 2})
		}
	}
	rowY := preview.Y + preview.H + m.pad
	toggleLabel := "Next theme"
	toggleW := jlxButtonW(config, toggleLabel)
	// The name, and which of the looks this is, so the button's next press
	// is not a guess.
	name := jlxThemeLabel(key)
	count := fmt.Sprintf("%d of %d", jlxThemeIndex(key)+1, len(jlxThemeOrder))
	room := area.W - toggleW - 2*m.pad
	countW := jlxTextWidth(config, "caption", count)
	nameRoom, showCount := room, false
	if countW+m.gap < room {
		nameRoom, showCount = room-countW-m.gap, true
	}
	jlxText(r, config, "heading", jlxTruncate(config, "heading", name, nameRoom), L.ink, area.X, jlxMidY(rowY, rowH, "heading"))
	if showCount {
		jlxRightText(r, config, "caption", count, L.muted, area.X+room, jlxMidY(rowY, rowH, "caption"))
	}
	jlxButton(r, config, L, "setup:theme:toggle", sdl.Rect{X: area.X + area.W - toggleW, Y: rowY, W: toggleW, H: rowH}, toggleLabel, false, func(*Config) { jlxThemeCycle(config) })
}

// jlxDrawMethodCards draws the five sign-in methods as one row of chips (two
// rows when the words do not fit one) and returns the y under them.
func jlxDrawMethodCards(r *sdl.Renderer, config *Config, L jlxPalette, x, y, width int32) int32 {
	m := jlxM()
	kinds := []struct {
		kind, label string
	}{
		{"pin", "PIN"},
		{"pattern", "Pattern"},
		{"buttons", "Buttons"},
		{"password", "Password"},
		{"none", "None"},
	}
	need := int32(0)
	for _, k := range kinds {
		if tw := jlxTextWidth(config, "label", k.label) + 2*m.pad; tw > need {
			need = tw
		}
	}
	cols := int32(5)
	if (width-4*m.gap)/5 < need {
		cols = 3
	}
	cw := (width - (cols-1)*m.gap) / cols
	selected := jlxNormalizeLoginKind(jlx.setup.loginKind)
	rows := (int32(len(kinds)) + cols - 1) / cols
	for i, k := range kinds {
		col, row := int32(i)%cols, int32(i)/cols
		rect := sdl.Rect{X: x + col*(cw+m.gap), Y: y + row*(m.btnH+m.gap), W: cw, H: m.btnH}
		id := "setup:method:" + k.kind
		on := selected == k.kind
		fill, border, ink := L.surface2, L.border, L.ink
		if on {
			fill, border, ink = L.accent, L.accent, jlxDarkInk
		}
		if jlx.focusID == id {
			border = L.ink
		}
		jlxPanel(r, rect, m.radius, fill, border)
		jlxCenterText(r, config, "label", jlxTruncate(config, "label", k.label, cw-m.pad), ink, rect.X+cw/2, jlxMidY(rect.Y, rect.H, "label"))
		kind := k.kind
		jlxAddHit(id, rect, true, func(*Config) { jlxSetupSetKind(kind) })
	}
	return y + rows*m.btnH + (rows-1)*m.gap
}

// ── Login render ─────────────────────────────────────────────────────────

func jlxDrawLogin(r *sdl.Renderer, config *Config, L jlxPalette) {
	m := jlxM()
	jlxDrawWallpaper(r, config, L)
	margin := 2 * m.pad
	inset := 3 * m.pad
	lhTitle, lhBody, lhCap := m.lineH[jlxRoleTitle], m.lineH[jlxRoleBody], m.lineH[jlxRoleCaption]
	w := jlxS(660)
	if jlx.login.pick {
		w = jlxS(780)
	}
	if w > screenWidth-2*margin {
		w = screenWidth - 2*margin
	}
	h := jlxS(650)
	if h > screenHeight-2*margin {
		h = screenHeight - 2*margin
	}
	x, y := (screenWidth-w)/2, (screenHeight-h)/2
	card := sdl.Rect{X: x, Y: y, W: w, H: h}
	radius := jlxS(24)
	jlxPanel(r, sdl.Rect{X: x + jlxS(6), Y: y + jlxS(8), W: w, H: h}, radius, sdl.Color{R: 0, G: 0, B: 0, A: 140}, sdl.Color{})
	jlxPanel(r, card, radius, L.surface, L.border)
	// The brand on the sign-in card: the same rule an active window wears, and
	// a faint J in the lower corner so the card is Juka's even before a user is
	// picked. Both are behind the card's own words.
	jlxBrandRule(r, sdl.Rect{X: x + radius, Y: y, W: w - 2*radius, H: 3}, L)
	watermark := L.accent
	watermark.A = 16
	markSize := jlxS(150)
	iconDraw(r, "juka", sdl.Rect{X: x + w - markSize - jlxS(18), Y: y + h - markSize - jlxS(18), W: markSize, H: markSize}, watermark)
	cx, cw := x+inset, w-2*inset
	top, bottom := y+inset, y+h-inset

	// While the password is typed, the field and the keyboard have the card.
	if jlx.kb.active {
		id, label, value, secret := jlxTypingField()
		area := sdl.Rect{X: cx, Y: top, W: cw, H: bottom - top}
		if jlx.login.err != "" {
			jlxText(r, config, "body", jlxTruncate(config, "body", jlx.login.err, cw), L.bad, cx, bottom-lhBody)
			area.H -= lhBody + m.gap
		}
		jlxDrawTyping(r, config, L, area, id, label, value, secret)
		return
	}

	// Links along the bottom.
	footY := bottom - m.btnH
	switchable := !jlx.login.pick && len(jlx.users) > 1
	useLabel := "Use JukaHub instead"
	useW := jlxButtonW(config, useLabel)
	if useW > cw {
		useW = cw
	}
	jlxButton(r, config, L, "login:juka", sdl.Rect{X: cx, Y: footY, W: useW, H: m.btnH}, useLabel, false, func(c *Config) { jlxLoginUseJuka(c) })
	if switchable {
		swW := jlxButtonW(config, "Switch user")
		if swW > cw-useW-m.gap {
			swW = cw - useW - m.gap
		}
		jlxButton(r, config, L, "login:switch", sdl.Rect{X: cx + cw - swW, Y: footY, W: swW, H: m.btnH}, "Switch user", false, func(c *Config) {
			jlx.login.pick = true
			jlx.focusID = fmt.Sprintf("login:user:%d", jlx.login.userIndex)
			PlayBackSound()
		})
	}
	errY := footY - m.gap - lhBody
	if jlx.login.err != "" {
		jlxText(r, config, "body", jlxTruncate(config, "body", jlx.login.err, cw), L.bad, cx, errY)
	}
	limit := errY - m.gap

	cy := top
	if jlx.login.pick {
		jlxText(r, config, "title", jlxTruncate(config, "title", "Who's signing in?", cw), L.ink, cx, cy)
		cy += lhTitle + jlxS(4)
		cy = jlxWrappedText(r, config, "body", jlxName()+" · Choose a user, then enter their login secret.", L.muted, cx, cy, cw, 2) + m.pad
		avatar := jlxS(46)
		tileH := 2*m.pad + avatar
		if min := 2*m.pad + lhBody + lhCap; tileH < min {
			tileH = min
		}
		cols := cw / jlxS(300)
		if cols < 1 {
			cols = 1
		}
		tw := (cw - (cols-1)*m.gap) / cols
		for i, u := range jlx.users {
			col, row := int32(i)%cols, int32(i)/cols
			tile := sdl.Rect{X: cx + col*(tw+m.gap), Y: cy + row*(tileH+m.gap), W: tw, H: tileH}
			if tile.Y+tile.H > limit {
				break
			}
			id := fmt.Sprintf("login:user:%d", i)
			fill, border := L.surface2, L.border
			if jlx.focusID == id {
				fill, border = L.raised, L.accent
			}
			jlxPanel(r, tile, jlxS(14), fill, border)
			jlxDrawAvatar(r, config, L, sdl.Rect{X: tile.X + m.pad, Y: tile.Y + (tileH-avatar)/2, W: avatar, H: avatar}, u.Name)
			tx := tile.X + 2*m.pad + avatar
			room := tile.X + tile.W - m.pad - tx
			ty := tile.Y + (tileH-lhBody-lhCap)/2
			jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", u.Name, room), L.ink, tx, ty)
			jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", u.Email, room), L.muted, tx, ty+lhBody)
			jlxAddHit(id, tile, true, func(*Config) { jlxPickLoginUser(i) })
		}
		return
	}
	u := jlxLoginUser()
	if u == nil {
		return
	}
	// Who is signing in, and how.
	avatar := jlxS(58)
	headH := lhTitle + lhCap
	if headH < avatar {
		headH = avatar
	}
	jlxDrawAvatar(r, config, L, sdl.Rect{X: cx, Y: cy + (headH-avatar)/2, W: avatar, H: avatar}, u.Name)
	tx := cx + avatar + 2*m.pad
	room := cx + cw - tx
	ty := cy + (headH-lhTitle-lhCap)/2
	jlxTextRaw(r, config, "title", jlxTruncateRaw(config, "title", u.Name, room), L.ink, tx, ty)
	jlxText(r, config, "caption", jlxTruncate(config, "caption", jlxName()+" · Login method: "+jlxLoginKindLabel(u.LoginKind), room), L.muted, tx, ty+lhTitle)
	cy += headH + 2*m.pad
	jlxDrawLoginMethod(r, config, L, u, cx, cy, cw, limit-cy)
}

// jlxDrawLoginMethod draws the entry of one user's sign-in secret in the room
// it is given: width wide, room high, its top left at (x, y).
func jlxDrawLoginMethod(r *sdl.Renderer, config *Config, L jlxPalette, u *jlxUser, x, y, width, room int32) {
	m := jlxM()
	lhBody := m.lineH[jlxRoleBody]
	goW := jlxButtonW(config, "Sign in")
	kind := jlxNormalizeLoginKind(u.LoginKind)
	switch kind {
	case "none":
		cy := jlxWrappedText(r, config, "body", "This user has no login secret.", L.ink, x, y, width, 2) + 2*m.pad
		jlxButton(r, config, L, "login:go", sdl.Rect{X: x, Y: cy, W: goW, H: m.btnH}, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
	case "pin":
		// The pad, and Sign in under it; Start signs in from anywhere.
		py := jlxPinDots(r, config, L, jlx.login.entry, x+width/2, y) + m.pad
		by := jlxPinPad(r, config, L, x+width/2, py, room-(py-y)-m.btnH-m.pad, false) + m.pad
		jlxButton(r, config, L, "login:go", sdl.Rect{X: x + (width-goW)/2, Y: by, W: goW, H: m.btnH}, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
	case "pattern":
		side := room - m.btnH - m.pad
		if max := jlxS(232); side > max {
			side = max
		}
		if side > width {
			side = width
		}
		jlxPatternGrid(r, config, L, jlx.login.pattern, "login:dot:", x, y, side, false)
		tx := x + side + 2*m.pad
		if tw := width - side - 2*m.pad; tw > jlxS(180) {
			ty := jlxWrappedText(r, config, "body", jlxPatternHint(len(jlx.login.pattern)), L.muted, tx, y, tw, 3) + m.pad
			jlxButton(r, config, L, "login:go", sdl.Rect{X: tx, Y: ty, W: goW, H: m.btnH}, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
		} else {
			jlxButton(r, config, L, "login:go", sdl.Rect{X: x, Y: y + side + m.pad, W: goW, H: m.btnH}, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
		}
	case "buttons":
		cy := jlxButtonCombo(r, config, L, jlx.login.buttons, "login:btn:", x, y+m.gap, width, false) + m.pad
		if cy+lhBody <= y+room-m.btnH {
			cy = jlxWrappedText(r, config, "body", jlxComboHint(), L.muted, x, cy, width, 2) + m.pad
		}
		jlxButton(r, config, L, "login:go", sdl.Rect{X: x, Y: cy, W: goW, H: m.btnH}, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
	case "password":
		cy := jlxTextField(r, config, L, "login:field", "Password", jlx.login.entry, true, x, y, width, "loginEntry") + 2*m.pad
		jlxButton(r, config, L, "login:go", sdl.Rect{X: x, Y: cy, W: goW, H: m.btnH}, "Sign in", true, func(c *Config) { jlxLoginSubmit(c) })
	}
}

// jlxSetupStepLabel is used by the audit and by the brand rail.
func jlxSetupStepLabel(step int) string {
	if step < 0 || step >= len(jlxSetupStepNames) {
		return ""
	}
	return jlxSetupStepNames[step]
}
