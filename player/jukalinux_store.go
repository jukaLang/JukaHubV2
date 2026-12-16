package main

// JukaLinux's account and app data, kept in plain-text files under the app's
// data folder (data/jukalinux):
//
//	state.txt     boot, current user, shelf edge, pinned apps and how windows
//	              open, key=value lines
//	users.txt     one JSON user record a line; secrets are salted hashes only
//	apps.txt      the installed app files, one path a line
//	store/        app files (.jlx) offered by the Store
//	apps/         app files the user installed
//	home/         one folder per user: where Files starts and the editor saves
//	sessions/     what each user had open, and their unsaved text
//	              (jukalinux_session.go)
//	sounds/       optional own boot sound (untitled*.wav/.ogg), left untouched
//
// Nothing here touches SDL, so the storage rules can be tested on their own.

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	jlxUsersFile = "users.txt"
	jlxStateFile = "state.txt"
	jlxAppsFile  = "apps.txt"
	jlxStoreDir  = "store"
	jlxAppsDir   = "apps"
	jlxSoundsDir = "sounds"
	jlxHomeDir   = "home"
	jlxSessDir   = "sessions"
	// jlxAppExt is the one extension of a JukaLinux app file.
	jlxAppExt = ".jlx"

	// jlxHashIterations is deliberately modest: this runs on a handheld at
	// setup and on every sign-in, not in a server farm. The count is stored
	// with each hash so a later build can raise it without breaking old users.
	jlxHashIterations = 24000
	jlxMaxAppBytes    = 128 << 10
)

// jlxPaths is every file the shell owns under one data folder.
type jlxPaths struct {
	Dir         string
	Users       string
	State       string
	Installed   string
	Store       string
	Apps        string
	Sounds      string
	Home        string
	Sessions    string
	StoreReadme string
}

func jlxPathsFor(base string) jlxPaths {
	return jlxPaths{
		Dir:         base,
		Users:       filepath.Join(base, jlxUsersFile),
		State:       filepath.Join(base, jlxStateFile),
		Installed:   filepath.Join(base, jlxAppsFile),
		Store:       filepath.Join(base, jlxStoreDir),
		Apps:        filepath.Join(base, jlxAppsDir),
		Sounds:      filepath.Join(base, jlxSoundsDir),
		Home:        filepath.Join(base, jlxHomeDir),
		Sessions:    filepath.Join(base, jlxSessDir),
		StoreReadme: filepath.Join(base, jlxStoreDir, "README.txt"),
	}
}

// jlxDefaultPaths resolves the app's data folder. P().DataDir is the same
// folder jukauser.json uses on the handheld and %APPDATA% on Windows.
func jlxDefaultPaths() jlxPaths {
	if dir, err := P().DataDir(); err == nil && strings.TrimSpace(dir) != "" {
		return jlxPathsFor(filepath.Join(dir, "jukalinux"))
	}
	return jlxPathsFor(filepath.Join("data", "jukalinux"))
}

func (p jlxPaths) ensure() error {
	for _, dir := range []string{p.Dir, p.Store, p.Apps, p.Sounds, p.Home, p.Sessions} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// jlxUserHome is the signed-in user's own folder, made on first use with a
// Documents folder in it.
func jlxUserHome(p jlxPaths, userID string) string {
	name := jlxSafeFileStem(userID)
	if name == "" {
		name = "user"
	}
	home := filepath.Join(p.Home, name)
	_ = os.MkdirAll(filepath.Join(home, "Documents"), 0o700)
	return home
}

// jlxIsAppFile reports whether a file name is a JukaLinux app file: one that
// ends in .jlx, in any case.
func jlxIsAppFile(name string) bool {
	return strings.ToLower(filepath.Ext(name)) == jlxAppExt
}

// ── State ─────────────────────────────────────────────────────────────────

type jlxState struct {
	SetupDone bool
	Current   string
	Boot      bool
	Taskbar   string // bottom, top, left, right
	Collapsed bool
	SeenStore bool
	// Mode is the desktop's skin: jukalinux or evergreen (jukalinux_modes.go).
	// Empty in an old file, which opens as JukaLinux.
	Mode string
	// Pins is the shelf's pinned apps, comma-separated app keys. Empty means
	// the default set and "-" none at all (jlxPins). A string, not a list, so
	// the state stays comparable.
	Pins string
	// Maximize is how a new window opens: "half" on half of the work area,
	// "on" maximized, "off" floating, empty for the device's own default
	// (half on a handheld's panel, floating on a PC or a TV).
	Maximize string
	// PrivacyCurtain hides the desktop behind a curtain while screen sharing
	// or streaming is on, so a shared screen does not show private content.
	PrivacyCurtain bool
	// Wallpaper is the backdrop picture: empty for Auto (follow the theme),
	// "none" for the plain gradient, or a shipped picture's id
	// (jukalinux_wallpaper.go).
	Wallpaper string
}

func jlxDefaultState() jlxState {
	return jlxState{Taskbar: "bottom"}
}

func jlxLoadState(p jlxPaths) (jlxState, error) {
	st := jlxDefaultState()
	data, err := os.ReadFile(p.State)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return st, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "setup":
			st.SetupDone = value == "done" || value == "1" || strings.EqualFold(value, "true")
		case "current":
			st.Current = value
		case "boot":
			st.Boot = value == "1" || strings.EqualFold(value, "true")
		case "taskbar":
			switch value {
			case "bottom", "top", "left", "right":
				st.Taskbar = value
			}
		case "collapsed":
			st.Collapsed = value == "1" || strings.EqualFold(value, "true")
		case "store_seen":
			st.SeenStore = value == "1" || strings.EqualFold(value, "true")
		case "mode":
			st.Mode = jlxNormalizeMode(value)
		case "pins":
			st.Pins = value
		case "maximize":
			switch value {
			case "half", "on", "off":
				st.Maximize = value
			}
		case "privacy_curtain":
			st.PrivacyCurtain = value == "1" || strings.EqualFold(value, "true")
		case "wallpaper":
			st.Wallpaper = jlxNormalizeWallpaper(value)
		}
	}
	return st, nil
}

func jlxWriteState(p jlxPaths, st jlxState) error {
	if err := p.ensure(); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# JukaLinux shell state. This file is safe to read and edit.\n")
	b.WriteString("setup=" + jlxBoolValue(st.SetupDone) + "\n")
	b.WriteString("current=" + st.Current + "\n")
	b.WriteString("boot=" + jlxBoolValue(st.Boot) + "\n")
	b.WriteString("mode=" + jlxNormalizeMode(st.Mode) + "\n")
	b.WriteString("taskbar=" + st.Taskbar + "\n")
	b.WriteString("collapsed=" + jlxBoolValue(st.Collapsed) + "\n")
	b.WriteString("store_seen=" + jlxBoolValue(st.SeenStore) + "\n")
	if pins := strings.TrimSpace(st.Pins); pins != "" && !strings.ContainsAny(pins, "\r\n") {
		b.WriteString("pins=" + pins + "\n")
	}
	if st.Maximize == "half" || st.Maximize == "on" || st.Maximize == "off" {
		b.WriteString("maximize=" + st.Maximize + "\n")
	}
	b.WriteString("privacy_curtain=" + jlxBoolValue(st.PrivacyCurtain) + "\n")
	if wp := jlxNormalizeWallpaper(st.Wallpaper); wp != "" {
		b.WriteString("wallpaper=" + wp + "\n")
	}
	return AtomicWrite(p.State, []byte(b.String()), 0o600)
}

func jlxBoolValue(on bool) string {
	if on {
		return "1"
	}
	return "0"
}

// ── Users ─────────────────────────────────────────────────────────────────

type jlxUser struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	AccountSalt string `json:"accountSalt"`
	AccountHash string `json:"accountHash"`
	AccountIter int    `json:"accountIter"`
	LoginKind   string `json:"loginKind"`
	LoginSalt   string `json:"loginSalt"`
	LoginHash   string `json:"loginHash"`
	LoginIter   int    `json:"loginIter"`
	Theme       string `json:"theme"`
	// Accent is the colour pair laid over the theme (jukalinux_accents.go).
	// Empty means the theme's own pair, so old records need no migration.
	Accent  string `json:"accent,omitempty"`
	Created int64  `json:"created"`
}

func jlxLoadUsers(p jlxPaths) ([]jlxUser, error) {
	f, err := os.Open(p.Users)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var users []jlxUser
	bad := 0
	sc := bufio.NewScanner(io.LimitReader(f, 4<<20))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var u jlxUser
		if err := json.Unmarshal([]byte(line), &u); err != nil || strings.TrimSpace(u.ID) == "" || strings.TrimSpace(u.Name) == "" {
			bad++
			continue
		}
		u.LoginKind = jlxNormalizeLoginKind(u.LoginKind)
		u.Theme = jlxNormalizeTheme(u.Theme)
		u.Accent = jlxNormalizeAccent(u.Accent)
		if u.Accent == "theme" {
			u.Accent = ""
		}
		users = append(users, u)
	}
	if err := sc.Err(); err != nil {
		return users, err
	}
	if bad > 0 {
		return users, fmt.Errorf("%s in %s", pluralizeCount(bad, "unreadable user record", "unreadable user records"), p.Users)
	}
	return users, nil
}

func jlxWriteUsers(p jlxPaths, users []jlxUser) error {
	if err := p.ensure(); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# JukaLinux users. One JSON object per line. Secrets are salted hashes, never passwords.\n")
	for _, u := range users {
		line, err := json.Marshal(u)
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return AtomicWrite(p.Users, []byte(b.String()), 0o600)
}

func jlxNormalizeLoginKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "pin":
		return "pin"
	case "pattern":
		return "pattern"
	case "buttons", "button", "combo":
		return "buttons"
	case "password":
		return "password"
	case "none":
		return "none"
	}
	return "pin"
}

// jlxNormalizeTheme maps a saved theme to one the shell knows. Old records
// hold "dark" or "light"; the newer looks have short aliases so a hand-edited
// file still lands on a sensible palette, and anything unreadable is Dark.
func jlxNormalizeTheme(theme string) string {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "light", "paper", "day":
		return "light"
	case "midnight", "night":
		return "midnight"
	case "oled", "black":
		return "oled"
	case "sunset", "warm":
		return "sunset"
	case "evergreen", "green", "forest":
		return "evergreen"
	case "highcontrast", "high-contrast", "contrast", "accessible":
		return "highcontrast"
	}
	return "dark"
}

// jlxNormalizeAccent maps a saved accent to one the Themes window offers.
// Empty, "theme" and "default" all mean the palette's own pair; anything
// unreadable falls back to it too.
func jlxNormalizeAccent(accent string) string {
	switch strings.ToLower(strings.TrimSpace(accent)) {
	case "violet", "purple":
		return "violet"
	case "emerald", "green":
		return "emerald"
	case "amber", "gold", "orange":
		return "amber"
	case "rose", "pink", "red":
		return "rose"
	case "sky", "blue", "azure":
		return "sky"
	}
	return "theme"
}

func jlxBoolWord(on bool) string {
	if on {
		return "On"
	}
	return "Off"
}

// ── Secrets ───────────────────────────────────────────────────────────────

func jlxNewSalt() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// jlxHashSecret is a salted, iterated SHA-256. It is not a password KDF of
// record, but it is many times better than a plain-text file and it needs no
// dependency the handheld build does not already carry.
func jlxHashSecret(secret, saltHex string, iter int) string {
	if iter < 1 {
		iter = jlxHashIterations
	}
	if iter > 1000000 {
		iter = 1000000
	}
	salt, err := hex.DecodeString(strings.TrimSpace(saltHex))
	if err != nil || len(salt) == 0 {
		salt = []byte(saltHex)
	}
	sum := sha256.Sum256(append(append([]byte{}, salt...), []byte(secret)...))
	for i := 1; i < iter; i++ {
		h := sha256.New()
		h.Write(sum[:])
		h.Write(salt)
		sum = sha256.Sum256(h.Sum(nil))
	}
	return hex.EncodeToString(sum[:])
}

func jlxCheckSecret(secret, saltHex, want string, iter int) bool {
	got := jlxHashSecret(secret, saltHex, iter)
	a, errA := hex.DecodeString(got)
	b, errB := hex.DecodeString(strings.TrimSpace(want))
	if errA != nil || errB != nil || len(a) != len(b) {
		return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
	}
	return subtle.ConstantTimeCompare(a, b) == 1
}

// jlxLoginDigest namespaces a login secret by method, so a PIN and a password
// with the same characters never produce the same stored hash.
func jlxLoginDigest(kind, value string) string {
	return jlxNormalizeLoginKind(kind) + ":" + value
}

func jlxPatternValue(points []int) string {
	parts := make([]string, 0, len(points))
	for _, p := range points {
		parts = append(parts, strconv.Itoa(p))
	}
	return strings.Join(parts, "-")
}

func jlxButtonsValue(buttons []string) string {
	return strings.Join(buttons, ",")
}

// jlxVerifyLogin checks one user's login secret without ever storing the
// secret itself. "none" is an explicit choice, and only then is it accepted.
func jlxVerifyLogin(u jlxUser, value string) bool {
	kind := jlxNormalizeLoginKind(u.LoginKind)
	if kind == "none" {
		return true
	}
	if strings.TrimSpace(u.LoginHash) == "" {
		return false
	}
	return jlxCheckSecret(jlxLoginDigest(kind, value), u.LoginSalt, u.LoginHash, u.LoginIter)
}

// jlxEmailDomain is the domain a new account's address ends in: JukaLang's
// own. The address only names the account on this device; no mail is sent
// to it.
const jlxEmailDomain = "jukalang.com"

// jlxEmailDomainDisplay is the brand spelling shown in setup. Matching is
// case-insensitive, so the stored value and the rule stay lowercase.
const jlxEmailDomainDisplay = "JukaLang.com"

// jlxEmailOK reports whether a new account may take this address. Setup is
// its only caller: the address is checked when the account is made, and an
// account that is already stored keeps signing in.
func jlxEmailOK(email string) bool {
	if strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	email = strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return false
	}
	local, domain := email[:at], email[at+1:]
	if strings.ContainsAny(email, " \t\r\n") || strings.Contains(local, "@") {
		return false
	}
	return domain == jlxEmailDomainForMode()
}

func jlxEmailName(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	if at := strings.IndexByte(email, '@'); at >= 0 {
		email = email[:at]
	}
	email = strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(email)
	parts := strings.Fields(email)
	for i, p := range parts {
		r := []rune(p)
		if len(r) > 0 {
			parts[i] = strings.ToUpper(string(r[0])) + string(r[1:])
		}
	}
	name := strings.TrimSpace(strings.Join(parts, " "))
	if name == "" {
		name = jlxName() + " user"
	}
	return jlxLimitRunes(name, 32)
}

func jlxLimitRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}

func jlxValidPIN(pin string) bool {
	if len(pin) < 4 || len(pin) > 8 {
		return false
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func jlxValidPattern(points []int) bool {
	return len(points) >= 4 && len(points) <= 9
}

func jlxValidButtons(buttons []string) bool {
	return len(buttons) >= 3 && len(buttons) <= 8
}

// ── App files ─────────────────────────────────────────────────────────────

// jlxApp is an JukaLinux executable. A built-in app names a JukaHub scene or
// one of the shell's own windows; an app file (.jlx) names a scene or a program.
type jlxApp struct {
	Name        string   `json:"name"`
	Version     string   `json:"version,omitempty"`
	Description string   `json:"description,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Scene       string   `json:"scene,omitempty"`
	Exec        string   `json:"exec,omitempty"`
	Args        []string `json:"args,omitempty"`
	// Console: the program is a command-line one. It runs in a terminal
	// window, its output on screen, instead of on its own.
	Console bool `json:"console,omitempty"`

	Path         string `json:"-"`
	Builtin      bool   `json:"-"`
	Internal     string `json:"-"`
	Source       string `json:"-"`
	RelativeExec bool   `json:"-"`
	// External: JukaHub's app scanner found this program on the device (the
	// portable folder, a system folder, a package). It is started detached
	// from its path, never as a scene or a built-in window, and the All apps
	// window says so (jukalinux_library.go).
	External bool `json:"-"`
	// Logo is the program's own icon when the device has one: a TrimUI app
	// folder's icon.png, a picture beside the program, or Windows' extracted
	// icon. Empty draws the Icon glyph instead.
	Logo string `json:"-"`
}

func jlxParseAppFile(path string) (jlxApp, error) {
	f, err := os.Open(path)
	if err != nil {
		return jlxApp{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, jlxMaxAppBytes+1))
	if err != nil {
		return jlxApp{}, err
	}
	if len(data) > jlxMaxAppBytes {
		return jlxApp{}, fmt.Errorf("the app file is larger than %d KB", jlxMaxAppBytes>>10)
	}
	var app jlxApp
	if err := json.Unmarshal(data, &app); err != nil {
		return jlxApp{}, fmt.Errorf("not a %s app file: %w", jlxName(), err)
	}
	app.Path = path
	if err := jlxValidateApp(&app); err != nil {
		return jlxApp{}, err
	}
	return app, nil
}

func jlxValidateApp(app *jlxApp) error {
	if app == nil {
		return errors.New("empty app")
	}
	app.Name = strings.TrimSpace(app.Name)
	app.Version = strings.TrimSpace(app.Version)
	app.Description = strings.TrimSpace(app.Description)
	app.Icon = strings.TrimSpace(app.Icon)
	app.Scene = strings.TrimSpace(app.Scene)
	app.Exec = strings.TrimSpace(app.Exec)
	if app.Name == "" {
		return errors.New("the app needs a name")
	}
	if len([]rune(app.Name)) > 48 {
		return errors.New("the app name is longer than 48 characters")
	}
	if len([]rune(app.Description)) > 240 {
		return errors.New("the app description is longer than 240 characters")
	}
	if len(app.Version) > 24 || len(app.Icon) > 32 {
		return errors.New("the app version or icon is too long")
	}
	if app.Scene == "" && app.Exec == "" {
		return errors.New(`the app needs "scene" or "exec"`)
	}
	if app.Scene != "" {
		if strings.ContainsAny(app.Scene, "\r\n\x00") {
			return errors.New("the scene name has a line break")
		}
	}
	if app.Exec != "" {
		if strings.ContainsAny(app.Exec, "\x00\r\n") {
			return errors.New("the executable path has a line break")
		}
		if !filepath.IsAbs(app.Exec) {
			clean := filepath.Clean(app.Exec)
			if clean == "." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) || clean == ".." {
				return errors.New("a relative executable must stay beside its app file")
			}
			// A bare command name (flatpak, wine) is looked up on PATH, so an
			// installed app can wrap a program that is not a file beside it. A
			// name that looks like a file beside the app (run.sh, or an existing
			// file) stays relative instead.
			bare := !strings.ContainsRune(clean, os.PathSeparator) && !strings.ContainsRune(clean, '/') && !strings.ContainsRune(clean, '\\')
			if _, err := os.Stat(filepath.Join(filepath.Dir(app.Path), clean)); err == nil {
				bare = false
			}
			if bare && !strings.ContainsRune(clean, '.') {
				app.Exec = clean
				app.RelativeExec = false
			} else {
				app.RelativeExec = true
				app.Exec = filepath.Join(filepath.Dir(app.Path), clean)
			}
		}
	}
	if len(app.Args) > 16 {
		return errors.New("the app has more than 16 arguments")
	}
	for _, a := range app.Args {
		if len([]rune(a)) > 200 || strings.ContainsAny(a, "\x00\r\n") {
			return errors.New("an app argument is too long or has a line break")
		}
	}
	return nil
}

func jlxReadInstalledPaths(p jlxPaths) []string {
	data, err := os.ReadFile(p.Installed)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var paths []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || seen[line] {
			continue
		}
		seen[line] = true
		paths = append(paths, line)
	}
	return paths
}

func jlxWriteInstalledPaths(p jlxPaths, paths []string) error {
	if err := p.ensure(); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Installed JukaLinux app files, one path a line.\n")
	for _, path := range paths {
		b.WriteString(path)
		b.WriteByte('\n')
	}
	return AtomicWrite(p.Installed, []byte(b.String()), 0o600)
}

func jlxInstalledApps(p jlxPaths) []jlxApp {
	var apps []jlxApp
	for _, path := range jlxReadInstalledPaths(p) {
		app, err := jlxParseAppFile(path)
		if err != nil {
			continue
		}
		app.Path = path
		apps = append(apps, app)
	}
	sort.Slice(apps, func(i, j int) bool {
		return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name)
	})
	return apps
}

func jlxStoreApps(p jlxPaths) []jlxApp {
	entries, err := os.ReadDir(p.Store)
	if err != nil {
		return nil
	}
	var apps []jlxApp
	for _, entry := range entries {
		if entry.IsDir() || !jlxIsAppFile(entry.Name()) {
			continue
		}
		path := filepath.Join(p.Store, entry.Name())
		app, err := jlxParseAppFile(path)
		if err != nil {
			continue
		}
		apps = append(apps, app)
	}
	sort.Slice(apps, func(i, j int) bool {
		return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name)
	})
	return apps
}

// jlxInstallApp copies one store app file into apps/ and records it. It never
// runs the app; the version check is a read of JSON and nothing more.
func jlxInstallApp(p jlxPaths, src string) (jlxApp, error) {
	app, err := jlxParseAppFile(src)
	if err != nil {
		return jlxApp{}, err
	}
	if err := p.ensure(); err != nil {
		return jlxApp{}, err
	}
	base := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	base = jlxSafeFileStem(base)
	if base == "" {
		base = "app"
	}
	dest := filepath.Join(p.Apps, base+jlxAppExt)
	for n := 2; ; n++ {
		_, err := os.Stat(dest)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return jlxApp{}, fmt.Errorf("check the apps folder: %w", err)
		}
		dest = filepath.Join(p.Apps, fmt.Sprintf("%s-%d%s", base, n, jlxAppExt))
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return jlxApp{}, err
	}
	if len(data) > jlxMaxAppBytes {
		return jlxApp{}, fmt.Errorf("the app file is larger than %d KB", jlxMaxAppBytes>>10)
	}

	// Copy a relative program before the manifest. A nested relative path
	// (bin/tool) is kept, so the installed manifest resolves to the same place.
	// Track whether this install created the file; a rollback must not delete
	// a program that was already there.
	companion := ""
	companionCreated := false
	if app.RelativeExec && app.Exec != "" {
		rel, err := filepath.Rel(filepath.Dir(src), app.Exec)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return jlxApp{}, errors.New("the relative program must stay inside the app folder")
		}
		info, err := os.Stat(app.Exec)
		if err != nil {
			return jlxApp{}, fmt.Errorf("the app's program is missing: %w", err)
		}
		if info.IsDir() {
			return jlxApp{}, errors.New("the app's program is a folder")
		}
		payload, err := os.ReadFile(app.Exec)
		if err != nil {
			return jlxApp{}, fmt.Errorf("read the app's program: %w", err)
		}
		target := filepath.Join(p.Apps, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return jlxApp{}, err
		}
		existing, readErr := os.ReadFile(target)
		switch {
		case readErr == nil:
			if string(existing) != string(payload) {
				return jlxApp{}, fmt.Errorf("apps/%s already exists with different content; rename one", filepath.ToSlash(rel))
			}
		case errors.Is(readErr, os.ErrNotExist):
			if err := os.WriteFile(target, payload, info.Mode().Perm()|0o700); err != nil {
				return jlxApp{}, err
			}
			companionCreated = true
		default:
			return jlxApp{}, readErr
		}
		companion = target
	}

	rollback := func() {
		_ = os.Remove(dest)
		if companionCreated && companion != "" {
			_ = os.Remove(companion)
		}
	}
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		if companionCreated && companion != "" {
			_ = os.Remove(companion)
		}
		return jlxApp{}, err
	}
	paths := jlxReadInstalledPaths(p)
	paths = append(paths, dest)
	if err := jlxWriteInstalledPaths(p, paths); err != nil {
		rollback()
		return jlxApp{}, err
	}
	app.Path = dest
	app.Source = src
	return app, nil
}

func jlxRemoveInstalled(p jlxPaths, path string) error {
	var keep []string
	for _, existing := range jlxReadInstalledPaths(p) {
		if existing != path {
			keep = append(keep, existing)
		}
	}
	return jlxWriteInstalledPaths(p, keep)
}

func jlxSafeFileStem(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == ' ' || r == '.':
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func jlxEnsureStoreReadme(p jlxPaths) {
	if err := p.ensure(); err != nil {
		return
	}
	if regularFile(p.StoreReadme) {
		return // a player's own notes stay as they are
	}
	text := jlxName() + ` Store

Put app files (.jlx) in this folder. The Store lists them on the
next visit. Install copies one to data/jukalinux/apps and adds it to
apps.txt; nothing is run until you open it from the desktop or Start.

One app file is one JSON object:

{
  "name": "My app",
  "version": "1.0",
  "description": "What it does",
  "icon": "apps",
  "scene": "Notes"
}

Use "scene" to open a JukaHub screen in the JukaHub window, or "exec" to
start a program:

{
  "name": "My program",
  "exec": "bin/my-program",
  "args": ["--verbose"],
  "console": true
}

An "exec" path may be absolute or relative to the app file. With
"console": true the program runs in a terminal window and its output is
shown there; without it the program starts on its own and Tasks can stop
	it. JukaLinux asks before it starts a program. Keep the file under 128 KB.
`
	_ = os.WriteFile(p.StoreReadme, []byte(text), 0o600)
}

// jlxCustomBootSoundPath returns the sound file in the sounds folder that JukaLinux
// plays as its own startup sound, or "" when the folder holds none. A file
// whose name starts with "untitled" is preferred (the documented shape,
// untitled*.wav/.ogg); otherwise the first audio file in the folder is used,
// so a file dropped there with any name still plays. Only the usual audio
// extensions are considered.
func jlxCustomBootSoundPath(p jlxPaths) string {
	entries, err := os.ReadDir(p.Sounds)
	if err != nil {
		return ""
	}
	type candidate struct {
		path     string
		untitled bool
	}
	var candidates []candidate
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".wav", ".ogg", ".mp3", ".flac", ".m4a":
		default:
			continue
		}
		candidates = append(candidates, candidate{
			path:     filepath.Join(p.Sounds, name),
			untitled: strings.HasPrefix(strings.ToLower(name), "untitled"),
		})
	}
	sort.Slice(candidates, func(i, j int) bool {
		// Untitled files first, then alphabetical by name.
		if candidates[i].untitled != candidates[j].untitled {
			return candidates[i].untitled
		}
		return candidates[i].path < candidates[j].path
	})
	if len(candidates) == 0 {
		return ""
	}
	return candidates[0].path
}

// jlxFirstExisting returns the first path that exists, or "".
func jlxFirstExisting(paths ...string) string {
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

// jlxNowSeconds is a small seam for tests.
var jlxNowSeconds = func() int64 { return time.Now().Unix() }
