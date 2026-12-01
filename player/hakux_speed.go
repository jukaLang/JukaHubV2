package main

// hakux_speed.go — Settings → Games & emulators → "Xbox speed": the one speed
// dial hakuX's own settings file offers, written for one launch at a time.
//
// Juka, 2026-12-01: "keep improving emulator especially Gamecube and PS and
// XBOX... we do not care about accuracy but care more about raw performance."
// GameCube and PS2 got a speed level each (dolphin_speed.go, emuspeed.go); the
// Xbox's emulator on this handheld is hakuX (hakux.go), which is not a
// RetroArch core, so its level has to go into hakuX's own settings. The format
// is not a guess: it is the port's published source.
//
// What the source says (github.com/ToastedFrog2/hakux-trimui-smart-pro):
//
//   - port/platform/profile.c, hakux_profile_path(): a "scoped" name —
//     menu-settings, controller-map, render-scale, network-mode — resolves to
//     "profiles/<TITLEID.VERSION>/<name>" once the disc's key is known, and to
//     plain "<name>" in the process's working folder (the package's
//     Data/ports/hakux) before that. hakux_profile_open() opens the per-game
//     file first and falls back to the global one, so the global file is the
//     installation default that every game without its own override inherits.
//   - port/platform/menu.c, persist(): menu-settings holds five integers,
//     "%d %d %d %d %d" — aspect, upscale filter, FXAA, colour preset, frame
//     skip — written by write_setting(), which writes the text plus a newline
//     to "<path>.tmp", fsyncs it and renames it over the file.
//   - port/platform/menu.c, hakux_menu_init(): reads it back with
//     fscanf("%d %d %d %d %d"). Four numbers are accepted (frame skip off);
//     aspect must be 0-3, the filter and FXAA 0-1 and the colour 0-3; frame
//     skip counts as on only when the fifth number is exactly 1.
//     hakux_menu_frame_skip() answers 0 while the menu is open and that number
//     otherwise, and the presenter then updates the panel every other frame.
//   - the port's README: "Frame skip: Off / Skip 1 (Display)... Skip 1 omits
//     alternate display updates while preserving game rendering, texture
//     generation and emulated timing. The menu always updates normally. This is
//     a display-only option; its speed benefit may be small and motion can look
//     choppier." Its fresh-install default is Skip Off.
//
// So Fastest writes the ONE value it can prove: frame skip 1 in the *global*
// menu-settings, with the four picture fields left exactly as that file had
// them (or the emulator's own defaults, 0 0 0 0, when it had no file). It never
// touches profiles/<key>/menu-settings: a game whose player set a skip in
// hakuX's menu has its own file, and hakux_profile_open() reads that one first,
// so their choice wins for their game without JukaHub having to know the key.
// A menu-settings the emulator would not accept (more or fewer numbers, a value
// out of range) is never written over — it is the player's or a newer port's,
// and half-understood bytes are how a settings file gets broken.
//
// Render scale is left alone. Its per-game override is read at boot by
// hakux_profile_bootstrap() into HAKUX_RENDER_SCALE, but that function opens
// only the per-game file; the global render-scale is read by hakuX's own
// hle_host_render_scale(), which this port's platform code does not define, so
// writing a global render-scale and expecting it to be honoured is a fact
// JukaHub has not verified. The per-game file needs TITLEID.VERSION, which
// hakux_disc_game_key() derives from the disc's default.xbe certificate —
// reading a container JukaHub does not parse today.
//
// Journal and restore follow racfgscope.go's rule: the file's previous text is
// written to JukaHub's data folder before it changes, and the next launch (or
// the end of the game) puts it back — but only where the file still holds
// exactly what JukaHub wrote, so anything hakuX or the player changed since
// stays. A crash mid-game leaves the journal behind and the next Xbox start
// restores from it first.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// hakuxSpeedSetting stores the choice.
	hakuxSpeedSetting = "xboxSpeed"
	hakuxSpeedAuto    = "auto"
	hakuxSpeedFastest = "fastest"
	hakuxSpeedOwn     = "own"

	// hakuxSpeedSettingsFile is the installation default hakuX reads for a
	// game with no profile of its own (profile.c, hakux_profile_open).
	hakuxSpeedSettingsFile = "menu-settings"
	// hakuxSpeedDataRel is the package's data folder, relative to the card the
	// Emus/ folder is on.
	hakuxSpeedDataRel = "Data/ports/hakux"
	// hakuxSpeedJournalName is the journal in JukaHub's data folder.
	hakuxSpeedJournalName = "xbox-speed-scope.json"
	// hakuxSpeedJournalMax bounds the journal read; a real one is a line.
	hakuxSpeedJournalMax = 32 << 10
	// hakuxSpeedFrameSkipOn is the fifth number menu-settings takes for
	// "Skip 1 (Display)" (menu.c: `e==1`).
	hakuxSpeedFrameSkipOn = 1
)

// hakuxSpeedModes is the Settings row's order.
var hakuxSpeedModes = []string{hakuxSpeedAuto, hakuxSpeedFastest, hakuxSpeedOwn}

// hakuxSpeedFrom reads the setting: Automatic when unset or unknown.
func hakuxSpeedFrom(c *Config) string {
	if c != nil {
		if v, ok := customString(c.Variables.Custom, hakuxSpeedSetting); ok {
			v = strings.ToLower(strings.TrimSpace(v))
			if slices.Contains(hakuxSpeedModes, v) {
				return v
			}
		}
	}
	return hakuxSpeedAuto
}

// hakuxSpeedAutoLevel is what Automatic means: Fastest, as GameCube's is. The
// trade is display-only (no frame is not rendered), and the row turns it off.
func hakuxSpeedAutoLevel() string { return hakuxSpeedFastest }

// hakuxSpeedLevel is the level launches use.
func hakuxSpeedLevel(c *Config) string {
	if mode := hakuxSpeedFrom(c); mode != hakuxSpeedAuto {
		return mode
	}
	return hakuxSpeedAutoLevel()
}

func hakuxSpeedLabel(level string) string {
	switch level {
	case hakuxSpeedFastest:
		return "Fastest"
	case hakuxSpeedOwn:
		return "hakuX's own"
	}
	return "Automatic"
}

// ── hakuX's menu-settings, as its source parses it ───────────────────────

// hakuxMenuSettingsParse reads the numbers menu-settings holds: the fields,
// how many the text held, and whether hakux_menu_init() would accept them
// (menu.c: four or five numbers, aspect 0-3, filter 0-1, FXAA 0-1, colour
// 0-3). Pure.
func hakuxMenuSettingsParse(text string) (fields [5]int, count int, ok bool) {
	all := strings.Fields(text)
	if len(all) > len(fields) {
		// A sixth number: menu.c stops reading after five, so it would still
		// run this file, but the extra is data JukaHub did not understand and
		// rewriting the line would drop it.
		return fields, len(all), false
	}
	for _, f := range all {
		n, err := strconv.Atoi(f)
		if err != nil {
			return fields, count, false
		}
		fields[count] = n
		count++
	}
	if count < 4 {
		return fields, count, false
	}
	if fields[0] < 0 || fields[0] > 3 || fields[1] < 0 || fields[1] > 1 ||
		fields[2] < 0 || fields[2] > 1 || fields[3] < 0 || fields[3] > 3 {
		return fields, count, false
	}
	return fields, count, true
}

// hakuxMenuSettingsSkipOn is the text menu-settings takes for display frame
// skip on, its four picture fields unchanged: "" when the text nothing holds
// is a file hakuX would accept (then nothing is written over it). An empty
// text is a file that is not there yet: hakuX's own defaults, skip on. Pure.
func hakuxMenuSettingsSkipOn(text string) string {
	if strings.TrimSpace(text) == "" {
		return "0 0 0 0 1\n"
	}
	fields, _, ok := hakuxMenuSettingsParse(text)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d %d %d %d %d\n", fields[0], fields[1], fields[2], fields[3], hakuxSpeedFrameSkipOn)
}

// ── Where the settings live ──────────────────────────────────────────────

// hakuxSpeedFolder is the Data/ports/hakux folder of the install launcher
// belongs to: the Emus/ folder is its launcher's, the card is that folder's
// grandparent, and the package keeps its settings under Data/ports there
// (profile.c opens them relative to the working folder the launcher gives
// hakuX). "" when launcher is not an Xbox launcher or the folder is not there.
func hakuxSpeedFolder(launcher string) string {
	launcher = strings.TrimSpace(launcher)
	if launcher == "" || !launcherShellScript(launcher) {
		return ""
	}
	folder := filepath.Dir(launcher)
	if folder == "" || folder == "." || !hakuxIsXboxFolder(filepath.Base(folder), folder) {
		return ""
	}
	card := filepath.Dir(filepath.Dir(folder))
	if card == "" || card == "." || card == string(filepath.Separator) {
		return ""
	}
	dir := filepath.Join(card, filepath.FromSlash(hakuxSpeedDataRel))
	if !dirExists(dir) {
		return ""
	}
	return dir
}

// ── Journal ──────────────────────────────────────────────────────────────

// hakuxSpeedEdit is one settings file a launch changed and the text to put
// back (Had is false for a file the launch made).
type hakuxSpeedEdit struct {
	Path   string `json:"path"`
	Had    bool   `json:"had"`
	Before string `json:"before,omitempty"`
	Wrote  string `json:"wrote"`
}

// hakuxSpeedJournal is the file the edits are recorded in.
type hakuxSpeedJournal struct {
	Game  string           `json:"game,omitempty"`
	Edits []hakuxSpeedEdit `json:"edits"`
}

// hakuxSpeedJournalPath is where the journal lives: JukaHub's data folder, so
// it survives a restart, with the temp folder as the fallback.
var hakuxSpeedJournalPath = func() string {
	if data, err := P().DataDir(); err == nil && strings.TrimSpace(data) != "" {
		return filepath.Join(data, hakuxSpeedJournalName)
	}
	return filepath.Join(os.TempDir(), hakuxSpeedJournalName)
}

// hakuxSpeedState serialises a launch's apply and its restore.
var hakuxSpeedMu sync.Mutex

func hakuxSpeedReadJournal() hakuxSpeedJournal {
	var j hakuxSpeedJournal
	data, err := os.ReadFile(hakuxSpeedJournalPath())
	if err != nil || len(data) == 0 || len(data) > hakuxSpeedJournalMax {
		return j
	}
	if json.Unmarshal(data, &j) != nil {
		return hakuxSpeedJournal{}
	}
	return j
}

func hakuxSpeedWriteJournal(j hakuxSpeedJournal) error {
	path := hakuxSpeedJournalPath()
	if len(j.Edits) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return AtomicWrite(path, data, 0o600)
}

// ── Launch ───────────────────────────────────────────────────────────────

// hakuxSpeedPrepare is the launch hook (gamelaunch_hooks.go): an Xbox game
// started in hakuX gets its level's frame skip in the installation defaults
// for this launch. It never blocks or fails a launch: what cannot be set is
// logged and the game starts with hakuX's own settings. Main thread.
func hakuxSpeedPrepare(launcher string, game libraryGame) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("emulation", "Xbox speed: preparing the launch failed: %v", r)
		}
	}()
	if appConfig == nil || IsWindows() {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(game.System), emuXboxEntryName) {
		return
	}
	folder := hakuxSpeedFolder(launcher)
	if folder == "" {
		return
	}
	hakuxSpeedMu.Lock()
	defer hakuxSpeedMu.Unlock()
	// A previous game's values go back first: its game is over (a crash left
	// them), and this launch's journal replaces its own.
	if left := hakuxSpeedRestoreLocked(); len(left) > 0 {
		logInfo("emulation", "Xbox speed: put back %s an earlier Xbox game left changed", strings.Join(left, ", "))
	}
	level := hakuxSpeedLevel(appConfig)
	if level == hakuxSpeedOwn {
		return
	}
	set, err := hakuxSpeedApply(folder, game.Path, level)
	if err != nil {
		logWarn("emulation", "Xbox speed: %v", err)
		return
	}
	if len(set) == 0 {
		return
	}
	Log().Info("Xbox speed for this launch", "game", game.Title, "level", hakuxSpeedLabel(level),
		"settings", strings.Join(set, ", "))
}

// hakuxSpeedApply writes level's settings into the install's defaults in
// folder, journalling what it replaced, and returns what it set. It never
// writes over a menu-settings hakuX's own menu would not accept, and writes
// nothing when the file already holds the value. Under hakuxSpeedMu.
func hakuxSpeedApply(folder, gamePath, level string) ([]string, error) {
	if level == hakuxSpeedOwn || strings.TrimSpace(folder) == "" {
		return nil, nil
	}
	path := filepath.Join(folder, hakuxSpeedSettingsFile)
	before, err := os.ReadFile(path)
	had := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	text := string(before)
	after := hakuxMenuSettingsSkipOn(text)
	switch {
	case after == "":
		return nil, fmt.Errorf("%s holds something hakuX's own menu would not write; left alone", path)
	case after == text:
		return nil, nil
	}
	// Write-ahead: the file's own text is on the card before it changes, so a
	// power cut mid-game leaves something to put back.
	journal := hakuxSpeedJournal{Game: gamePath, Edits: []hakuxSpeedEdit{{Path: path, Had: had, Before: text, Wrote: after}}}
	if err := hakuxSpeedWriteJournal(journal); err != nil {
		return nil, fmt.Errorf("cannot record the value to put back in %s: %w", path, err)
	}
	if err := AtomicWrite(path, []byte(after), 0o644); err != nil {
		_ = hakuxSpeedWriteJournal(hakuxSpeedJournal{})
		return nil, fmt.Errorf("cannot write %s: %w", path, err)
	}
	return []string{hakuxSpeedSettingsFile + " = " + strings.TrimSpace(after)}, nil
}

// hakuxSpeedRestore puts the settings files back as they were before this
// launch, and returns what it changed. A file that no longer holds what
// JukaHub wrote was changed since — by hakuX's own menu, or the player — and is
// left alone.
func hakuxSpeedRestore() []string {
	hakuxSpeedMu.Lock()
	defer hakuxSpeedMu.Unlock()
	return hakuxSpeedRestoreLocked()
}

// hakuxSpeedRestoreLocked is hakuxSpeedRestore under hakuxSpeedMu.
func hakuxSpeedRestoreLocked() []string {
	journal := hakuxSpeedReadJournal()
	if len(journal.Edits) == 0 {
		return nil
	}
	var done []string
	for _, e := range journal.Edits {
		current, err := os.ReadFile(e.Path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) && !e.Had {
				done = append(done, filepath.Base(e.Path))
			}
			continue
		}
		if string(current) != e.Wrote {
			// Changed since: hakuX wrote it from its menu, so it is the
			// player's value now.
			continue
		}
		if e.Had {
			if err := AtomicWrite(e.Path, []byte(e.Before), 0o644); err != nil {
				logWarn("emulation", "Xbox speed: cannot put %s back: %v", e.Path, err)
				continue
			}
		} else if err := os.Remove(e.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
			logWarn("emulation", "Xbox speed: cannot remove %s: %v", e.Path, err)
			continue
		}
		done = append(done, filepath.Base(e.Path))
	}
	if err := hakuxSpeedWriteJournal(hakuxSpeedJournal{}); err != nil {
		logWarn("emulation", "Xbox speed: cannot clear %s: %v", hakuxSpeedJournalPath(), err)
	}
	if len(done) > 0 {
		logInfo("emulation", "Xbox speed: %s back to hakuX's own", strings.Join(done, ", "))
	}
	return done
}

// hakuxSpeedAfterGame is the exit hook (gamelaunch_hooks.go): the game's
// process group is gone, so the installation defaults go back. Reaper
// goroutine.
func hakuxSpeedAfterGame(game libraryGame, _ string, _ time.Duration, _ error) {
	if IsWindows() || !strings.EqualFold(strings.TrimSpace(game.System), emuXboxEntryName) {
		return
	}
	hakuxSpeedRestore()
}

// ── Settings → Games & emulators ─────────────────────────────────────────

// hakuxSpeedSettingsRow is "Xbox speed", under the Xbox tile's settings, on the
// handheld (hakuX is the handheld's Xbox emulator; a PC's Xbox is xemu, whose
// settings JukaHub leaves alone).
func hakuxSpeedSettingsRow() setRow {
	return setRow{
		ID: hakuxSpeedSetting, Label: "Xbox speed", Kind: setKindChoice,
		Visible: func(*Config) bool { return !IsWindows() && IsTrimuiDevice() },
		Detail:  hakuxSpeedDetail,
		Options: func(*Config) []setOption {
			auto := "Automatic · " + hakuxSpeedLabel(hakuxSpeedAutoLevel())
			notes := map[string]string{
				hakuxSpeedAuto:    "Fastest here: alternate display updates left out, so the panel needs less from the GPU",
				hakuxSpeedFastest: "hakuX's display-only frame skip (Skip 1): every frame is still rendered and the emulated timing is untouched; the picture can look choppier, and hakuX's own menu can still turn it off for one game",
				hakuxSpeedOwn:     "Only what you set in hakuX's menu, for this launch",
			}
			out := make([]setOption, 0, len(hakuxSpeedModes))
			for _, m := range hakuxSpeedModes {
				label := hakuxSpeedLabel(m)
				if m == hakuxSpeedAuto {
					label = auto
				}
				out = append(out, setOption{Value: m, Label: label, Note: notes[m]})
			}
			return out
		},
		Current: func(c *Config) int { return slices.Index(hakuxSpeedModes, hakuxSpeedFrom(c)) },
		Choose: func(c *Config, value string) {
			if !slices.Contains(hakuxSpeedModes, value) {
				value = hakuxSpeedAuto
			}
			setStoreString(c, hakuxSpeedSetting, value)
			setToast("Xbox speed: " + hakuxSpeedLabel(hakuxSpeedLevel(c)) + " · from the next game")
		},
	}
}

// hakuxSpeedDetail is the row's second line. Cheap: drawn every frame.
func hakuxSpeedDetail(c *Config) string {
	switch hakuxSpeedLevel(c) {
	case hakuxSpeedFastest:
		return "Fastest · display frame skip on; hakuX's own per-game choice wins"
	case hakuxSpeedOwn:
		return "hakuX's own settings · JukaHub changes none"
	}
	return "Automatic · display frame skip on"
}

func init() {
	gameLaunchRegisterPrepare(hakuxSpeedPrepare)
	gameLaunchRegisterExited(hakuxSpeedAfterGame)
}
