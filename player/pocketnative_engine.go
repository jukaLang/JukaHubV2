package main

// pocketnative_engine.go — building a 3DS game on the handheld without the app.
//
// Pocket Native 0.7.5 ships its recompiler for this chip inside its own folder:
// <Ports>/Pocket Native/engine/tools/3dsrecomp. Its app runs that program in a
// command line job when the player adds a game, and the program does the whole
// build itself; the screen is only the front end. Starting a 3DS file in the
// library used to open that app and leave the player to tick the game and press
// Start, which also meant the app had to be told where the ROM folder is (its
// default pointed at Data/ports on a card whose Ports fold there).
//
// This file runs the same build directly: from the file the player pressed
// Play on, which is already in Roms/3DS, with the same environment and
// arguments the app gives the recompiler, showing its progress in the install
// bar. When it finishes, the game starts like any Pocket Native game. The
// player's ROM stays where it is (the build copies it; no "move" argument), and
// a .cia, .zcia or encrypted dump still needs aes_keys.txt beside it or in the
// Pocket Native folder.
//
// The app's own settings are also pointed at the card's Roms/3DS when one of
// those folders exists, so opening the app by hand later lists the same games.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// pocketNativeRecompilerName is the recompiler program in the engine's
	// tools folder.
	pocketNativeRecompilerName = "3dsrecomp"
	// pocketNativeEngineBuildTimeout bounds one handheld build. A large game
	// takes many minutes on the card; two hours leaves room for it.
	pocketNativeEngineBuildTimeout = 2 * time.Hour
)

// pocketNativeEngineDir reports whether dir holds the 0.7.5+ engine and its
// recompiler (engine/tools/3dsrecomp). It accepts the .exe spelling too, so a
// Windows copy unpacked onto a card is still found.
func pocketNativeEngineDir(dir string) bool {
	tools := filepath.Join(dir, pocketNativeEngineFolder, "tools")
	return regularFile(filepath.Join(tools, pocketNativeRecompilerName)) ||
		regularFile(filepath.Join(tools, pocketNativeRecompilerName+".exe")) ||
		fileExists(filepath.Join(tools, pocketNativeRecompilerName)) ||
		fileExists(filepath.Join(tools, pocketNativeRecompilerName+".exe"))
}

// pocketNativeEngineRootIn returns the Pocket Native folder under roots that
// holds the recompiler, or "". The folder is normally <root>/Pocket Native; a
// copy whose engine sits directly in Ports counts too. A copy unpacked under
// another name (or one folder deeper) is found by its engine/tools/3dsrecomp,
// and a complete copy wins over a half-installed one. Any goroutine: it reads
// the card.
func pocketNativeEngineRootIn(roots []string) string {
	partial := ""
	consider := func(dir string) (string, bool) {
		if !pocketNativeEngineDir(dir) {
			return "", false
		}
		if pocketNativeEngineBuildReady(dir) == nil {
			return dir, true
		}
		if partial == "" {
			partial = dir
		}
		return "", false
	}
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		// The conventional name first, then the root itself.
		if dir, ok := consider(filepath.Join(root, pocketNativeAppName)); ok {
			return dir
		}
		if dir, ok := consider(root); ok {
			return dir
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		// Any folder directly in Ports: a different name or case still holds
		// a working recompiler.
		for _, item := range entries {
			if !item.IsDir() {
				continue
			}
			if dir, ok := consider(filepath.Join(root, item.Name())); ok {
				return dir
			}
		}
	}
	return partial
}

// pocketNativeEngineBuildReady checks that root has the parts a headless build
// needs. Its error names the missing file.
func pocketNativeEngineBuildReady(root string) error {
	if strings.TrimSpace(root) == "" {
		return errors.New("the " + pocketNativeAppName + " folder is not on the card yet")
	}
	for _, rel := range []string{
		filepath.Join(pocketNativeEngineFolder, "tools", pocketNativeRecompilerName),
		filepath.Join(pocketNativeEngineFolder, "tools", "llvm"),
		filepath.Join(pocketNativeEngineFolder, "run"),
		filepath.Join(pocketNativeEngineFolder, "pocket-native"),
	} {
		if !regularFile(filepath.Join(root, rel)) {
			return fmt.Errorf("Pocket Native is missing %s — copy the Pocket Native folder to the card again", filepath.ToSlash(rel))
		}
	}
	return nil
}

// pocketNativeMakeExecutable gives the engine's programs their run permission
// before a build: a zip unpacked on a card can lose it, and upstream's own
// run.sh chmods the same files on every start. Any goroutine: it writes file
// modes.
func pocketNativeMakeExecutable(root string) {
	for _, rel := range []string{
		filepath.Join(pocketNativeEngineFolder, "tools", pocketNativeRecompilerName),
		filepath.Join(pocketNativeEngineFolder, "tools", "llvm"),
		filepath.Join(pocketNativeEngineFolder, "run"),
		filepath.Join(pocketNativeEngineFolder, "pocket-native"),
	} {
		path := filepath.Join(root, rel)
		if regularFile(path) {
			_ = os.Chmod(path, 0o755)
		}
	}
}

// pocketNativeEngineCommand is one recompiler build: 3dsrecomp add <root> <rom>,
// with the environment the app's own job gives it (its manage.rs). The ROM is
// copied into the Pocket Native folder and stays where it is.
func pocketNativeEngineCommand(root, rom string) *exec.Cmd {
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	if abs, err := filepath.Abs(rom); err == nil {
		rom = abs
	}
	tools := filepath.Join(root, pocketNativeEngineFolder, "tools")
	cmd := hiddenCommand(filepath.Join(tools, pocketNativeRecompilerName), "add", root, rom)
	cmd.Dir = tools
	llvm := filepath.Join(tools, "llvm")
	far := "1"
	if pocketNativeLowPossible() {
		far = "0"
	}
	cmd.Env = pocketNativeWithEnv(os.Environ(),
		"RECOMP_DIRECT=1",
		"RECOMP_FAR="+far,
		"CC="+llvm,
		"RECOMP_LD="+llvm,
		"RECOMP_TARGET=aarch64-linux-gnu",
		"RECOMP_A64=1",
		"RECOMP_CFLAGS=-DRECOMP_FASTMEM -ffreestanding -nostdlibinc -isystem include",
	)
	return cmd
}

// pocketNativeWithEnv returns env with each key=value pair set, replacing an
// existing value of the same key instead of repeating it.
func pocketNativeWithEnv(env []string, pairs ...string) []string {
	out := append([]string(nil), env...)
	for _, kv := range pairs {
		key, _, ok := strings.Cut(kv, "=")
		if !ok || key == "" {
			continue
		}
		prefix := key + "="
		filtered := out[:0]
		for _, old := range out {
			if !strings.HasPrefix(old, prefix) {
				filtered = append(filtered, old)
			}
		}
		out = append(filtered, kv)
	}
	return out
}

// pocketNativeEngineProgressText turns one line of the recompiler's output into
// the step the install bar shows, the way the app's own progress reader does
// (manage.rs Progress::take). "" when the line says no step.
func pocketNativeEngineProgressText(line string) string {
	line = strings.TrimSpace(line)
	for _, item := range []struct{ prefix, step string }{
		{"compiled ", "Compiling"},
		{"shaders ", "Building shaders"},
		{"copied ", "Copying"},
	} {
		if rest, ok := strings.CutPrefix(line, item.prefix); ok {
			if done, total, ok := strings.Cut(rest, " of "); ok {
				if _, err := strconv.Atoi(strings.TrimSpace(done)); err == nil {
					if _, err := strconv.Atoi(strings.TrimSpace(total)); err == nil {
						return item.step + " " + strings.TrimSpace(done) + " of " + strings.TrimSpace(total)
					}
				}
			}
		}
	}
	if rest, ok := strings.CutPrefix(line, "== "); ok {
		switch {
		case strings.HasPrefix(rest, "recompiling"):
			return "Recompiling"
		case strings.HasPrefix(rest, "linking"):
			return "Linking"
		case strings.HasPrefix(rest, "finding"):
			return "Finding shaders"
		case strings.HasPrefix(rest, "copying the game"):
			return "Copying the ROM"
		case strings.HasPrefix(rest, "decrypting"):
			return "Decrypting"
		case strings.HasPrefix(rest, "decompressing"):
			return "Unpacking"
		}
	}
	return ""
}

// pocketNativeEngineWriter writes the recompiler's output to the log and puts
// its progress steps on the install bar. It keeps the failure line, if one is
// printed.
type pocketNativeEngineWriter struct {
	log    io.Writer
	buf    []byte
	last   string
	failed string
}

func (w *pocketNativeEngineWriter) Write(p []byte) (int, error) {
	if w.log != nil {
		if _, err := w.log.Write(p); err != nil {
			return 0, err
		}
	}
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSpace(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
		if msg, ok := strings.CutPrefix(line, "== failed "); ok {
			w.failed = strings.TrimSpace(msg)
		}
		if phase := pocketNativeEngineProgressText(line); phase != "" && phase != w.last {
			w.last = phase
			installBarPhase(phase)
		}
	}
	if len(w.buf) > 1<<16 {
		w.buf = w.buf[len(w.buf)-(1<<15):]
	}
	return len(p), nil
}

// pocketNativeEngineBuildLogPath is the log of the last headless build, in the
// Pocket Native folder's config directory.
func pocketNativeEngineBuildLogPath(root string) string {
	return filepath.Join(root, "config", "pocket-native-build.log")
}

// pocketNativeRunEngineBuild runs one recompiler build for rom, logs its output
// to logPath, and reports progress on the install bar. The child leads its own
// process group so a cancelled run stops its compilers too.
func pocketNativeRunEngineBuild(ctx context.Context, root, rom, logPath string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if dir := filepath.Dir(logPath); strings.TrimSpace(logPath) != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	var logFile *os.File
	if strings.TrimSpace(logPath) != "" {
		f, err := os.Create(logPath)
		if err != nil {
			return fmt.Errorf("creating the build log %s: %w", logPath, err)
		}
		logFile = f
		defer func() { _ = logFile.Close() }()
		fmt.Fprintf(logFile, "Pocket Native build (command line)\nroot: %s\nrom: %s\n----\n", root, rom)
	}
	pocketNativeMakeExecutable(root)
	cmd := pocketNativeEngineCommand(root, rom)
	processGroupConfigure(cmd)
	writer := &pocketNativeEngineWriter{log: logFile}
	cmd.Stdout = writer
	cmd.Stderr = writer
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting %s: %w", pocketNativeRecompilerName, err)
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	var err error
	select {
	case err = <-waited:
	case <-ctx.Done():
		_ = screenChildKill(cmd)
		err = <-waited
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("the build ran out of time%s", pocketNativeLogNote(logPath))
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return fmt.Errorf("the build was cancelled%s", pocketNativeLogNote(logPath))
	}
	if writer.failed != "" {
		return fmt.Errorf("%s%s", writer.failed, pocketNativeLogNote(logPath))
	}
	if err != nil {
		if tail := pocketNativeLogLastLine(logPath); tail != "" {
			return fmt.Errorf("%v: %s%s", err, tail, pocketNativeLogNote(logPath))
		}
		return fmt.Errorf("%v%s", err, pocketNativeLogNote(logPath))
	}
	return nil
}

// pocketNativeLauncherBody is the launcher script upstream's 3dsrecomp writes
// for a built game: it starts the engine beside it with the game's title ID.
func pocketNativeLauncherBody(id string) string {
	return "#!/bin/bash\nd=\"$(dirname \"$0\")\"; [ -f \"$d/engine/run\" ] || d=\"$d/Pocket Native\"\nexec bash \"$d/engine/run\" " + id + "\n"
}

// pocketNativeSanitizeLauncherName makes a game name safe for a file name the
// same way upstream does: ": " becomes " - " and the characters FAT or a
// shell dislikes are dropped. Pure.
func pocketNativeSanitizeLauncherName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, ": ", " - ")
	var b strings.Builder
	for _, r := range name {
		if strings.ContainsRune("\\/:*?\"<>|'!$`", r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// pocketNativeGameDirIn returns the built game folder games/<id> of root, or
// "".
func pocketNativeGameDirIn(root, id string) string {
	entries, err := os.ReadDir(filepath.Join(root, "games"))
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), id) {
			return filepath.Join(root, "games", e.Name())
		}
	}
	return ""
}

// pocketNativeGameDirs lists the game folders root holds, by name. Used to see
// which game a build added when the dump's title ID cannot be read.
func pocketNativeGameDirs(root string) map[string]bool {
	out := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join(root, "games"))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			out[e.Name()] = true
		}
	}
	return out
}

// pocketNativeGameName is the name a launcher for game id should carry: the
// title's profile name when the build wrote one, then the build's name.txt,
// then the dump's own file name.
func pocketNativeGameName(root, id, rom string) string {
	if f, err := os.Open(filepath.Join(root, "titles", id, "profile.toml")); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if rest, ok := strings.CutPrefix(line, "name"); ok {
				rest = strings.TrimSpace(rest)
				if strings.HasPrefix(rest, "=") {
					value := strings.TrimSpace(strings.TrimPrefix(rest, "="))
					if unq, err := strconv.Unquote(value); err == nil {
						if name := strings.TrimSpace(unq); name != "" {
							_ = f.Close()
							return name
						}
					}
				}
			}
		}
		_ = f.Close()
	}
	if data, err := os.ReadFile(filepath.Join(root, "games", id, "name.txt")); err == nil {
		line := strings.TrimSpace(strings.SplitN(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n", 2)[0])
		if line != "" {
			return line
		}
	}
	base := filepath.Base(rom)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// pocketNativeWriteLauncher writes the launcher script for game id when root
// does not already have one that starts it, and returns its path. If the
// name is taken by another game it adds " (<id>)", as upstream does. Any
// goroutine: it writes a file.
func pocketNativeWriteLauncher(root, id, name string) string {
	id = strings.TrimSpace(id)
	if strings.TrimSpace(root) == "" || id == "" {
		return ""
	}
	if name = pocketNativeSanitizeLauncherName(name); name == "" {
		name = id
	}
	body := pocketNativeLauncherBody(id)
	for _, candidate := range []string{name, name + " (" + id + ")", id} {
		path := filepath.Join(root, candidate+".sh")
		if data, err := os.ReadFile(path); err == nil {
			// A launcher that already starts this game is the one.
			if strings.Contains(strings.ToUpper(string(data)), strings.ToUpper(id)) {
				return path
			}
			continue
		}
		if regularFile(path) {
			continue
		}
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			logWarn("pocketnative", "writing launcher %s: %v", path, err)
			return ""
		}
		_ = os.Chmod(path, 0o755)
		logInfo("pocketnative", "launcher created: %s", path)
		return path
	}
	return ""
}

// pocketNativeBuiltTitleID names the game a build wrote under root: the dump's
// own title ID when games/<id> exists, else the one game folder the build
// added since before. "" when neither can be told.
func pocketNativeBuiltTitleID(root, rom string, before map[string]bool) string {
	for _, id := range pocketNativeRomTitleIDs(rom) {
		if dir := pocketNativeGameDirIn(root, id); dir != "" {
			return filepath.Base(dir)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, "games"))
	if err != nil {
		return ""
	}
	newest, newestAt := "", time.Time{}
	for _, e := range entries {
		if !e.IsDir() || before[e.Name()] {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return e.Name()
		}
		if newest == "" || info.ModTime().After(newestAt) {
			newest, newestAt = e.Name(), info.ModTime()
		}
	}
	return newest
}

// pocketNativeBuildScanRoots are the Ports roots that may hold the launchers
// for a game built in root: its own parent first, then the card's roots.
func pocketNativeBuildScanRoots(root string) []string {
	roots := []string{filepath.Dir(root)}
	roots = append(roots, pocketNativePortRoots()...)
	return roots
}

// pocketNativeEnsureBuildLauncher finds the launcher a finished build wrote,
// and writes the same launcher itself when the build left only games/<id>
// behind. A game built from JukaHub must always end with a launcher JukaHub can
// start. Any goroutine: it reads and writes the Pocket Native folder.
func pocketNativeEnsureBuildLauncher(root, rom string, before map[string]bool) string {
	if build := pocketNativeBuildForRomIn(rom, pocketNativeBuildScanRoots(root)); build != "" {
		return build
	}
	id := pocketNativeBuiltTitleID(root, rom, before)
	if id == "" {
		return ""
	}
	name := pocketNativeGameName(root, id, rom)
	path := pocketNativeWriteLauncher(root, id, name)
	if path != "" {
		pocketNativeGameCountInvalidate()
		invalidatePortsCache()
	}
	return path
}

// pocketNativeRomFolderForCard is the card's 3DS folder the app should list:
// the first of Roms/3DS, roms/3ds or Roms/Nintendo 3DS that exists, or "".
func pocketNativeRomFolderForCard() string {
	for _, dir := range pocketNativeRomDirs(portMasterSDRoot) {
		if dirExists(dir) {
			return dir
		}
	}
	return ""
}

// pocketNativeSetRomFolderSetting returns the text of the app's settings.toml
// with the top-level rom_folder set to folder. Any old top-level rom_folder is
// replaced, and the key goes before the first [section] table so it stays a
// top-level setting.
func pocketNativeSetRomFolderSetting(text, folder string) string {
	quoted := strconv.Quote(folder)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var lines []string
	if strings.TrimSpace(text) != "" {
		lines = strings.Split(text, "\n")
	}
	out := make([]string, 0, len(lines)+1)
	inserted, inTable := false, false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			if !inserted {
				out = append(out, "rom_folder = "+quoted)
				inserted = true
			}
			inTable = true
		}
		if !inTable && pocketNativeIsRomFolderKey(trim) {
			continue
		}
		out = append(out, line)
	}
	if !inserted {
		out = append(out, "rom_folder = "+quoted)
	}
	return strings.Join(out, "\n")
}

// pocketNativeIsRomFolderKey reports whether a trimmed settings line sets the
// top-level rom_folder key.
func pocketNativeIsRomFolderKey(trim string) bool {
	rest, ok := strings.CutPrefix(trim, "rom_folder")
	if !ok {
		return false
	}
	rest = strings.TrimLeft(rest, " \t")
	return strings.HasPrefix(rest, "=")
}

// pocketNativeEnsureRomFolder writes folder into the app's settings file under
// root when it exists on the card. It returns the folder it set, or "".
func pocketNativeEnsureRomFolderIn(root, folder string) string {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(folder) == "" {
		return ""
	}
	path := filepath.Join(root, "config", "settings.toml")
	old, _ := os.ReadFile(path)
	text := pocketNativeSetRomFolderSetting(string(old), folder)
	if text == string(old) {
		return folder
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		logWarn("pocketnative", "rom folder setting: %v", err)
		return folder
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		logWarn("pocketnative", "rom folder setting: %v", err)
		return folder
	}
	logInfo("pocketnative", "app ROM folder set to %s", folder)
	return folder
}

// pocketNativeEnsureRomFolder points the Pocket Native app at the card's 3DS
// folder, so opening the app by hand lists the same games as the library.
func pocketNativeEnsureRomFolder(root string) string {
	return pocketNativeEnsureRomFolderIn(root, pocketNativeRomFolderForCard())
}

// pocketNativeEngineKeysPresent reports whether aes_keys.txt is beside rom or
// in the Pocket Native folder, the two places the recompiler looks for it.
func pocketNativeEngineKeysPresent(root, rom string) bool {
	return fileExists(filepath.Join(filepath.Dir(rom), "aes_keys.txt")) ||
		fileExists(filepath.Join(root, "aes_keys.txt"))
}

// pocketNativeStartEngineBuild starts a headless build of rom with the
// recompiler in root, off the event thread, with progress on the install bar.
// When it ends, the new game starts. All refusal and error messages are shown
// here as toasts; it reports whether the build started.
func pocketNativeStartEngineBuild(rom, root string) bool {
	if err := pocketNativeEngineBuildReady(root); err != nil {
		ShowToast("Pocket Native: "+pocketNativeShortError(err), ToastKindError)
		return false
	}
	if !regularFile(rom) {
		ShowToast("Pocket Native: the 3DS file is missing: "+filepath.Base(rom), ToastKindError)
		return false
	}
	if pocketNativeBuildNeedsKeys([]string{rom}) && !pocketNativeEngineKeysPresent(root, rom) {
		ShowToast("Pocket Native: this dump needs aes_keys.txt beside it in "+filepath.Base(filepath.Dir(rom))+" or in the Pocket Native folder", ToastKindWarning)
		return false
	}
	if !tryBeginPatchOp() {
		ShowToast("Another download is already running", ToastKindInfo)
		return false
	}
	pocketNativeEnsureRomFolder(root)
	beforeGames := pocketNativeGameDirs(root)
	gameName := strings.TrimSuffix(filepath.Base(rom), filepath.Ext(rom))
	installBarBeginLabelled(pocketNativeAppName, "Building "+gameName+" with "+pocketNativeAppName)
	installBarPhase("Starting the Pocket Native recompiler")
	tbxCloseSheet()
	go func() {
		defer endPatchOp()
		ctx, cancel := context.WithTimeout(installBarRunContext(), pocketNativeEngineBuildTimeout)
		defer cancel()
		logPath := pocketNativeEngineBuildLogPath(root)
		if err := pocketNativeRunEngineBuild(ctx, root, rom, logPath); err != nil {
			msg := pocketNativeShortError(err)
			installBarFail(installCardDetail(msg))
			ShowToast("Pocket Native: "+msg, ToastKindError)
			if rp := pocketNativeWriteErrorReport(err, logPath); rp != "" {
				ShowToast("Report saved: "+rp+" — submit via Settings → Browser → Report issue", ToastKindInfo)
			}
			logWarn("pocketnative", "headless build failed: %v", err)
			return
		}
		pocketNativeGameCountInvalidate()
		invalidatePortsCache()
		invalidateEmulatorCache()
		installBarPhase(installPhaseDone)
		installBarDone()
		build := pocketNativeEnsureBuildLauncher(root, rom, beforeGames)
		if build == "" {
			ShowToast("Built "+gameName+" — start it from Ports → "+pocketNativeAppName, ToastKindSuccess)
			logInfo("pocketnative", "headless build finished but no launcher matched %s", filepath.Base(rom))
			return
		}
		invalidatePortsCache()
		pocketNativeGameCountInvalidate()
		if problem := pocketNativeLaunchProblem(build); problem != "" {
			ShowToast(problem, ToastKindError)
			return
		}
		title := strings.TrimSuffix(filepath.Base(build), filepath.Ext(build))
		ShowToast("Built "+title+" — starting it now", ToastKindSuccess)
		logInfo("pocketnative", "headless build ready: %s", build)
		tbxPost(func() {
			launchPortScript(title, build)
		})
	}()
	return true
}
