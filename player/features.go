package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// openFileInCanvasSandbox loads a .html or .js file into the Canvas Sandbox.
// For .html files it reads the content and checks for canvas-related code.
// For .js files it wraps the content in a basic HTML template with a canvas.
func openFileInCanvasSandbox(path string) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".html" && ext != ".js" {
		showToast("Only .html and .js files can open in Canvas Sandbox", ToastError())
		return
	}
	root := "."
	if appConfig != nil {
		root = feRoot(appConfig)
	}
	f, err := openRegularFileWithin(root, path)
	if err != nil {
		showToast("Cannot open file: "+err.Error(), ToastError())
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		showToast("Failed to read file: "+err.Error(), ToastError())
		return
	}
	content := string(data)
	if ext == ".js" {
		content = "<canvas id=\"c\" width=\"400\" height=\"300\"></canvas>\n<script>\n" + content + "\n</script>"
	} else if ext == ".html" {
		if !strings.Contains(strings.ToLower(content), "<canvas") && !strings.Contains(content, "getContext") {
			showToast("No canvas element found in HTML file", ToastError())
			return
		}
	}
	for _, e := range appConfig.Scenes {
		if e.Name == "CanvasSandbox" {
			for _, el := range e.Elements {
				if el.Variable == "canvas_code" {
					appConfig.Variables.Custom["canvas_code"] = content
				}
			}
		}
	}
	canvasCode = content
	if canvasSurface != nil {
		canvasSurface.Free()
		canvasSurface = nil
	}
	canvasSurface = executeCanvasCode(canvasCode)
	for i, e := range appConfig.Scenes {
		if e.Name == "CanvasSandbox" {
			changeSceneTo(appConfig, i)
			break
		}
	}
}

// FileEntry represents a single entry in the File Explorer.
type FileEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	// Size and Mod are what a file manager's rows show on the right. The File
	// Explorer fills them when it reads a folder; every other list leaves them
	// zero, which reads as "unknown" rather than "empty file".
	Size int64     `json:"size,omitempty"`
	Mod  time.Time `json:"mod,omitempty"`
	// Icon is an optional image that belongs to the entry. Only the Apps
	// launcher sets it: the file explorer and the media lists leave it empty.
	Icon string `json:"icon,omitempty"`
}

// focusedFileIndex is the currently highlighted entry inside a dynamiclist.
var focusedFileIndex = -1

var mediaExtensions = []string{
	".mp4", ".mkv", ".avi", ".mov", ".webm", ".m3u8", ".flv", ".wmv",
	".mpg", ".mpeg", ".ts", ".m2ts", ".mp3", ".wav", ".ogg", ".m4a",
}

// openSearchShortcut is the "X Search" affordance the footer advertises on
// Tube: from another scene it jumps to the search screen, and on Tube itself it
// opens the on-screen keyboard for the search field, so a controller-only
// handheld can type a query. The footer hint, the controller button and the
// keyboard key all go through here so they cannot drift apart.
func openSearchShortcut(config *Config) bool {
	if config == nil {
		return false
	}
	idx := sceneIndexExact(config, "Tube")
	if idx < 0 {
		return false
	}
	if idx != currentSceneIndex {
		changeSceneTo(config, idx)
		return true
	}
	for i, el := range config.Scenes[idx].Elements {
		if el.Type == "input" {
			vkOpenSceneInput(config, idx, i)
			return true
		}
	}
	return false
}

// mediaPlayLinkPending marks the one keyboard session that was opened by the
// Play Link button. Its submit plays the typed text instead of searching for
// it, so asking for a link and searching for a query cannot be confused.
var mediaPlayLinkPending bool

// openMediaPlayLink asks for a link to play. Play Link used to act only on a
// link that was already typed into the URL field, which on a handheld means
// walking the focus to a small input before the button does anything at all.
// It now opens that field on the on-screen keyboard with an empty buffer, so
// the button itself is the way in.
func openMediaPlayLink(config *Config) bool {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return false
	}
	for i, el := range config.Scenes[currentSceneIndex].Elements {
		if el.Type != "input" {
			continue
		}
		mediaPlayLinkPending = true
		vkOpenSceneInput(config, currentSceneIndex, i)
		// An empty field, not the old search query: the keyboard is asking for
		// a link, and a stale query would read as a pre-filled answer.
		inputTextBuffer = ""
		vkTextSelected = false
		showToast("Paste a video link, then Save", ToastInfo())
		return true
	}
	return false
}

// mediaPlayPlan is what a media scene's play button asks for, worked out
// without running anything so it can be tested.
type mediaPlayPlan struct {
	result int    // index of the highlighted result, -1 when none
	url    string // play this link
	askURL bool   // ask the user for a link
}

// planYouTubePlay decides what the Play Link button should do: a highlighted
// result plays, otherwise a link already in the field plays, otherwise the
// keyboard asks for one. The button never ends in a dead press.
func planYouTubePlay(videos []VideoInfo, focus int, fieldValue string) mediaPlayPlan {
	if focus >= 0 && focus < len(videos) {
		return mediaPlayPlan{result: focus}
	}
	if url := strings.TrimSpace(fieldValue); looksLikeStreamURL(url) {
		return mediaPlayPlan{result: -1, url: url}
	}
	return mediaPlayPlan{result: -1, askURL: true}
}

// mediaPlayLinkPlay plays a link. It is a variable so the prompt's submit path
// can be tested without starting a real playback.
var mediaPlayLinkPlay = playVideoURL

// submitMediaPlayLink plays the link the Play Link keyboard was opened for.
func submitMediaPlayLink(config *Config, text string) {
	link := strings.TrimSpace(text)
	if link == "" {
		showToast("Nothing to play — type a video link", ToastInfo())
		return
	}
	mediaPlayLinkPlay(config, link)
}

func isMediaFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, e := range mediaExtensions {
		if ext == e {
			return true
		}
	}
	return false
}

// isAudioEntry accepts a file by its displayed name or its path. A podcast
// row can have a title instead of a filename, and remote URLs can have a query.
func isAudioEntry(entry FileEntry) bool {
	return isAudioFile(entry.Name) || isAudioFile(entry.Path) || isAudioURL(entry.Path)
}

// feRoot is the root of the tree being browsed: the location picked from the
// Files Locations list (files_locations.go), else the configured directory —
// on TrimUI, an unset root starts at the SD card rather than the application's
// own directory. Every containment check in Files is made against it.
func feRoot(config *Config) string {
	if loc := filesActiveLocation(); loc != "" {
		return loc
	}
	// Reopen the folder the user was in last time: restore the location it
	// belonged to on the first read of a session.
	if filesNav.location == "" && config != nil {
		if v, ok := config.Variables.Custom["files_last_loc"].(string); ok {
			if info, err := os.Stat(v); err == nil && info.IsDir() {
				filesNav.location = v
			}
		}
	}
	if loc := filesActiveLocation(); loc != "" {
		return loc
	}
	return filesDefaultRoot(config)
}

// resolveExplorerEntry validates a FileEntry path selected from a scene list:
// it must be an existing regular file below the File Explorer root. Callers
// use the returned (absolute) path for the actual open so a tampered list
// value cannot reach outside the browsable tree.
func resolveExplorerEntry(config *Config, path string) (string, error) {
	root := "."
	if config != nil {
		root = feRoot(config)
	}
	return regularFileWithin(root, path)
}

// feCurrentPath returns the directory currently being browsed. The stored
// fe_path is validated against the File Explorer root on every read, so a
// tampered or stale value falls back to the root instead of listing an
// arbitrary directory.
func feCurrentPath(config *Config) string {
	root := feRoot(config)
	if config == nil {
		return root
	}
	if p, ok := config.Variables.Custom["fe_path"].(string); ok && strings.TrimSpace(p) != "" {
		if dir, err := existingDirWithin(root, p); err == nil {
			return dir
		}
	}
	// Reopen the folder last open across restarts when nothing else names one.
	if v, ok := config.Variables.Custom["files_last_path"].(string); ok && strings.TrimSpace(v) != "" {
		if dir, err := existingDirWithin(root, v); err == nil {
			config.Variables.Custom["fe_path"] = dir
			return dir
		}
	}
	return root
}

// feListDirectory reads the current path and stores its entries in fe_entries:
// a ".." row first (every folder but a filesystem root has one, the Files root
// included — it leads to the folders around the card), then folders and files
// in the chosen sort order. While the Locations list is up it lists those
// instead (files_locations.go).
func feListDirectory(config *Config) {
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	if filesNav.atLocations {
		filesListLocations(config)
		return
	}
	path := feCurrentPath(config)
	changed := !filesSamePath(path, filesNav.listedPath)
	list, hidden, err := filesReadFolder(config, path)
	if err != nil {
		// The folder stays on screen with its ".." row and a sentence saying
		// why it is empty, rather than a raw error toast over an empty panel.
		logWarn("features", "File Explorer: cannot read %q: %v", path, err)
	}
	list = feFilterEntries(list)
	feSortEntries(list, feSortModeOf(config))
	config.Variables.Custom["fe_entries"] = list
	config.Variables.Custom["fe_path"] = path
	filesNav.listedPath = path
	// Remember the folder that is open so Files can reopen it next time.
	if !filesNav.atLocations {
		if config.Variables.Custom == nil {
			config.Variables.Custom = map[string]interface{}{}
		}
		config.Variables.Custom["files_last_loc"] = filesNav.location
		config.Variables.Custom["files_last_path"] = path
		// Keep the last five opened folders for the Locations list.
		recent := []string{path}
		seen := map[string]bool{filepath.Clean(path): true}
		for _, d := range filesRecentDirs(config) {
			c := filepath.Clean(d)
			if seen[c] {
				continue
			}
			seen[c] = true
			recent = append(recent, d)
			if len(recent) >= 5 {
				break
			}
		}
		config.Variables.Custom["files_recent_dirs"] = recent
		if changed {
			saveConfigAsync(config)
		}
	}
	filesNav.listedRoot = feRoot(config)
	filesNav.listErr = err
	filesNav.hiddenCount = hidden
	if changed || filesNav.userAreas == nil {
		filesNav.userAreas = filesComputeUserAreas(config)
	}
	filesNav.systemFolder = filesIsSystemPath(path, filesNav.userAreas)
	// The bar's free-space reading, refreshed with the listing rather than per
	// frame: this is the one place a new folder makes it stale.
	feRefreshFreeSpace(path)

	if filesNav.restore {
		filesNav.restore = false
		filesRestoreFocus(path, list)
	}
	if focusedFileIndex < 0 && len(list) > 0 {
		focusedFileIndex = 0
	}
	if focusedFileIndex >= len(list) {
		focusedFileIndex = len(list) - 1
	}
}

// feDisplayCache remembers the validated path shown in the File Explorer
// toolbar. feCurrentPath stats the directory (and resolves it against the
// root) to validate it; the toolbar is redrawn every frame, and on the SD card
// that stat was the only disk I/O the render loop performed.
var feDisplayCache struct {
	raw     string
	root    string
	display string
}

// feDisplayPath is the cached variant of feCurrentPath for rendering only.
func feDisplayPath(config *Config) string {
	raw := ""
	root := ""
	if config != nil {
		raw, _ = config.Variables.Custom["fe_path"].(string)
		root = config.Variables.FileExplorerRoot
	}
	if feDisplayCache.display != "" && feDisplayCache.raw == raw && feDisplayCache.root == root {
		return feDisplayCache.display
	}
	path := feCurrentPath(config)
	feDisplayCache.raw = raw
	feDisplayCache.root = root
	feDisplayCache.display = path
	return path
}

// feBack handles B/Escape in the File Explorer: inside a folder it goes up one
// level, at the root of a location it steps up to the Locations list, and on
// the Locations list it returns to the previous scene/Home. It never
// terminates the application.
func feBack(config *Config) {
	// A B pressed to close a finished extraction's sheet as it closed by
	// itself is not one for the folder under it (files_extract_ui.go).
	if feExtractJustClosed() {
		return
	}
	// Picking background music, a browser file or chat attachments, B
	// cancels the pick.
	if webPickBack(config) {
		return
	}
	if bgmPickBack(config) {
		return
	}
	if themeImagePickBack(config) {
		return
	}
	if chatPickBack(config) {
		return
	}
	if currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) &&
		config.Scenes[currentSceneIndex].Name == "FileExplorer" && !filesNav.atLocations {
		if filesAtLocationRoot(config) {
			filesShowLocations(config)
			return
		}
		feUp(config)
		return
	}
	goBackScene(config)
}

// feUp moves one directory up (the ".." row and the fe_up trigger). Above a
// location's root it keeps climbing into the system folders around it; a
// filesystem root has no parent and steps up to the Locations list.
func feUp(config *Config) {
	filesGoParent(config)
}

// feEnterFocused acts on the highlighted entry of the current scene's
// dynamiclist: enter directories, unzip archives, view images, or play media/URLs.
func feEnterFocused(config *Config) {
	entries, ok := getSceneFileEntries(config, config.Scenes[currentSceneIndex])
	if !ok || focusedFileIndex < 0 || focusedFileIndex >= len(entries) {
		return
	}
	entry := entries[focusedFileIndex]
	// The Apps list is a program launcher: entries open a built-in scene or
	// start an external application instead of browsing files.
	if el, ok := sceneDynamicListElement(config.Scenes[currentSceneIndex]); ok && el.Variable == appsEntriesVar {
		launchAppEntry(config, entry)
		return
	}
	// Live TV channels are stream URLs, and many playlists use extension-less
	// URLs (http://host:8080/user/pass/1234). They must play even though the
	// media-extension check below cannot recognize them.
	if el, ok := sceneDynamicListElement(config.Scenes[currentSceneIndex]); ok && el.Variable == tvEntriesVar {
		recordPlayed(config, entry.Path)
		playSmartURL(config, entry.Path)
		return
	}
	// Files: a Locations row opens that place, and ".." climbs to the real
	// parent folder (files_locations.go).
	if el, ok := sceneDynamicListElement(config.Scenes[currentSceneIndex]); ok && el.Variable == "fe_entries" {
		// The A that met a finished extraction's sheet as it closed was meant
		// for the sheet, not for the list it uncovered (files_extract_ui.go).
		if feExtractJustClosed() {
			return
		}
		if loc, ok := filesLocationAt(focusedFileIndex); ok {
			filesEnterLocation(config, loc)
			return
		}
		if entry.Name == ".." {
			filesGoParent(config)
			return
		}
	}
	if entry.IsDir {
		// Only a directory that really lives below the active location's root
		// is entered; one that cannot be read opens with the reason shown.
		filesEnterDir(config, entry)
		return
	}
	// Picking a file for a browser form: A chooses a file; folders still open.
	if el, ok := sceneDynamicListElement(config.Scenes[currentSceneIndex]); ok && el.Variable == "fe_entries" && webPickFromFiles(config, entry) {
		return
	}
	// Picking background music: A chooses an audio file; folders still open.
	if el, ok := sceneDynamicListElement(config.Scenes[currentSceneIndex]); ok && el.Variable == "fe_entries" && bgmPickFromFiles(config, entry) {
		return
	}
	// Picking a picture for a theme: A chooses it and the new palette is
	// applied at once; folders still open (themeimage.go).
	if el, ok := sceneDynamicListElement(config.Scenes[currentSceneIndex]); ok && el.Variable == "fe_entries" && themeImagePickFromFiles(config, entry) {
		return
	}
	// Picking files for the chat: A attaches the file (or the rows X marked)
	// instead of opening, running or unpacking it, and the chat comes back
	// (chatfiles.go).
	if el, ok := sceneDynamicListElement(config.Scenes[currentSceneIndex]); ok && el.Variable == "fe_entries" && chatPickFromFiles(config, entry) {
		return
	}
	// A type with a default app (Open with… → Always use), or a format only
	// one verified app on the card reads, opens there (openwith.go). Games in
	// a console folder still play below.
	if el, ok := sceneDynamicListElement(config.Scenes[currentSceneIndex]); ok && el.Variable == "fe_entries" && owOpenWithDefault(config, entry) {
		return
	}
	// A comic or e-book JukaHub has no viewer for opens in KOReader when it is
	// on the card (koreader.go).
	if koreaderFilesOpen(config, entry) {
		return
	}
	if strings.EqualFold(filepath.Ext(entry.Path), ".sh") {
		// A script saved from the chat (any script in Downloads) runs on a
		// second press only (chatfiles.go).
		if !chatConfirmRun(entry.Path) {
			return
		}
		if err := feLaunchScript(config, entry.Path); err != nil {
			showToast("Cannot run script: "+err.Error(), ToastError())
		} else {
			showToast("Started "+entry.Name, ToastSuccess())
		}
		return
	}
	// Java: a .jar in a phone-game console folder is a game (romsetup.go);
	// any other .jar, .java or .class runs (javarun.go).
	if javaIsFile(entry.Name) {
		if filesOpenROM(config, entry) {
			return
		}
		if javaFilesOpen(config, entry) {
			return
		}
	}
	// A comic (CBZ) opens in JukaHub's own page reader instead of the
	// archive sheet, so its pages can be browsed like pictures.
	if strings.EqualFold(filepath.Ext(entry.Path), ".cbz") {
		comicPath, err := resolveExplorerEntry(config, entry.Path)
		if err != nil {
			showToast("Cannot open comic: "+filesFriendlyError(err), ToastError())
			return
		}
		openComicViewer(config, comicPath)
		return
	}
	if feArchiveKindOf(entry.Name) != feArchiveNone {
		// A zipped game in a console folder (Roms/GBA/game.zip) is a game, not
		// an archive to unpack beside itself; Y → Extract… still unpacks it.
		if filesOpenROM(config, entry) {
			return
		}
		// Any other archive opens its sheet: what is in it, Extract and
		// Extract here (files_extract_ui.go). It used to be unzipped on the
		// spot, on the render thread, into "<name>_unzipped", with no word
		// about how it went.
		if feSceneActive(config) {
			openFeArchiveSheet(config, entry.Path, false)
			return
		}
	}
	// A WireGuard configuration offers itself as the VPN's; A again imports
	// it (vpn.go). Any other .conf opens as text below.
	if strings.EqualFold(filepath.Ext(entry.Path), ".conf") {
		if confPath, err := resolveExplorerEntry(config, entry.Path); err == nil && vpnFilesOpen(config, confPath) {
			return
		}
	}
	// An .ics calendar offers itself to the clock's calendar; A again adds
	// it (calsync.go). One already in the calendar's folder opens as text.
	if strings.EqualFold(filepath.Ext(entry.Path), ".ics") {
		if icsPath, err := resolveExplorerEntry(config, entry.Path); err == nil && calFilesOpen(config, icsPath) {
			return
		}
	}
	ext := strings.ToLower(filepath.Ext(entry.Path))
	if isImageExtension(ext) {
		imagePath, err := resolveExplorerEntry(config, entry.Path)
		if err != nil {
			showToast("Cannot open image: "+err.Error(), ToastError())
			return
		}
		openImageViewer(config, imagePath)
		return
	}
	if ext == ".html" || ext == ".js" {
		openFileInCanvasSandbox(entry.Path)
		return
	}
	if ext == ".pdf" || ext == ".epub" {
		// findSceneIndex answers 0 (Home) for a scene the config lacks, and no
		// shipped config has the reader, so this used to land on Home.
		pdfvOpenDocument(config, entry.Path)
		return
	}
	if isMusicPlaylistFile(entry.Name) {
		openMusicPlaylistFile(config, entry.Path)
		return
	}
	// The audio player's format list is wider than mediaExtensions (notably
	// DSF/DFF). Check it first so those files do not fall through to the hex
	// viewer, and so audio always gets a folder playlist.
	if isAudioEntry(entry) {
		recordPlayed(config, entry.Path)
		openAudioPlayer(config, entry.Path)
		return
	}
	if isMediaFile(entry.Name) || hasMediaExtension(entry.Path) {
		recordPlayed(config, entry.Path)
		playSmartURL(config, entry.Path)
	} else if !filesOpenROM(config, entry) {
		// Everything without a viewer of its own opens in the built-in editor;
		// binary data opens in its read-only hex view (files_open.go). A file
		// used to answer "No handler for …" here.
		filesOpenDefault(config, entry)
	}
}

// feScriptFile validates an explicitly selected shell script below the
// explorer root. It resolves symlinks before the containment check, so a link
// cannot turn a listed file into a script elsewhere on the card.
func feScriptFile(config *Config, path string) (string, error) {
	file, err := resolveExplorerEntry(config, path)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(feRoot(config))
	if err != nil {
		return "", err
	}
	file, err = filepath.EvalSymlinks(file)
	if err != nil {
		return "", err
	}
	if !isPathWithin(file, root) || !strings.EqualFold(filepath.Ext(file), ".sh") {
		return "", fmt.Errorf("script is outside the Files root or has an unsupported type")
	}
	return file, nil
}

// feScriptCommand only accepts an explicitly selected shell script inside the
// explorer root, resolving symlinks before starting it.
func feScriptCommand(config *Config, path string) (*exec.Cmd, error) {
	if runtime.GOOS == "windows" {
		return nil, fmt.Errorf("shell scripts require Linux")
	}
	file, err := feScriptFile(config, path)
	if err != nil {
		return nil, err
	}
	cmd := hiddenCommand("sh", "--", file)
	cmd.Dir = filepath.Dir(file)
	return cmd, nil
}

func feLaunchScript(config *Config, path string) error {
	cmd, err := feScriptCommand(config, path)
	if err != nil {
		return err
	}
	// Same hand-off rule as the emulator launchers: the child leads its own
	// process group, so a wrapper script that backgrounds the game keeps the
	// screen parked until the game itself exits.
	screenChildGroupConfigure(cmd)
	if err = screenChildStart(cmd); err != nil {
		return err
	}
	noteGameChildStarted(cmd)
	go func() {
		if err := cmd.Wait(); err != nil {
			logWarn("features", "File Explorer: script %q failed: %v", path, err)
		}
		screenChildReaped(cmd)
	}()
	return nil
}

// feFocusList returns focus to the list from the Files action row.
func feFocusList(config *Config) bool {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return false
	}
	for i, el := range config.Scenes[currentSceneIndex].Elements {
		if el.Type == "dynamiclist" && el.Variable == "fe_entries" && focusEngine.SetByElementIndex(i) {
			selectedButtonIndex = i
			return true
		}
	}
	return false
}

func feKeyAction(key sdl.Keycode) (Action, bool) {
	switch key {
	case sdl.K_UP:
		return ActionNavigateUp, true
	case sdl.K_DOWN:
		return ActionNavigateDown, true
	case sdl.K_LEFT:
		return ActionNavigateLeft, true
	case sdl.K_RIGHT:
		return ActionNavigateRight, true
	case sdl.K_RETURN, sdl.K_SPACE, sdl.K_a:
		return ActionConfirm, true
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		return ActionBack, true
	}
	return 0, false
}

func feControllerAction(button uint8) (Action, bool) {
	switch button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		return ActionNavigateUp, true
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		return ActionNavigateDown, true
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		return ActionNavigateLeft, true
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		return ActionNavigateRight, true
	case sdl.CONTROLLER_BUTTON_A:
		return ActionConfirm, true
	}
	return 0, false
}

// feListAction owns row navigation while the file list has focus. Right or
// Down at the end reaches the action buttons; Up from a button returns to the
// list via the usual focus graph.
func feListAction(config *Config, action Action) bool {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return false
	}
	scene := config.Scenes[currentSceneIndex]
	if scene.Name != "FileExplorer" || selectedButtonIndex < 0 || selectedButtonIndex >= len(scene.Elements) || scene.Elements[selectedButtonIndex].Variable != "fe_entries" {
		return false
	}
	entries, _ := getSceneFileEntries(config, scene)
	switch action {
	case ActionNavigateUp:
		if focusedFileIndex > 0 {
			focusedFileIndex--
		} else {
			moveSelection(config, action)
		}
	case ActionNavigateDown:
		if focusedFileIndex < len(entries)-1 {
			focusedFileIndex++
		} else {
			moveSelection(config, action)
		}
	case ActionNavigateRight:
		// The list is wider than the button row, so spatial Right has no
		// neighbor. Enter the first action explicitly; a screen with no action
		// row (the shipped one) opens the focused folder instead, the way a
		// column browser does.
		for i, el := range scene.Elements {
			if el.Type == "button" && focusEngine.SetByElementIndex(i) {
				selectedButtonIndex = i
				return true
			}
		}
		if focusedFileIndex >= 0 && focusedFileIndex < len(entries) {
			if entry := entries[focusedFileIndex]; entry.IsDir && entry.Name != ".." {
				feEnterFocused(config)
			}
		}
	case ActionNavigateLeft:
		// Left climbs one folder, like the ".." row; it never leaves Files.
		if !filesNav.atLocations {
			if filesAtLocationRoot(config) {
				filesShowLocations(config)
			} else {
				filesGoParent(config)
			}
		}
	case ActionConfirm:
		feEnterFocused(config)
	case ActionBack:
		feBack(config)
	default:
		return false
	}
	return true
}

// --- dynamiclist helpers (config-driven, mirrors searchresults helpers) ---

func sceneDynamicListElement(scene SceneConfig) (Element, bool) {
	for _, e := range scene.Elements {
		if e.Type == "dynamiclist" {
			return e, true
		}
	}
	return Element{}, false
}

func getSceneFileEntries(config *Config, scene SceneConfig) ([]FileEntry, bool) {
	e, ok := sceneDynamicListElement(scene)
	if !ok {
		return nil, false
	}
	entries, ok := config.Variables.Custom[e.Variable].([]FileEntry)
	return entries, ok
}

// dynamicListRowH is the height of one row including the gap under it.
const dynamicListRowH = int32(40)

// dynamicListListOffset is where the first row starts inside a dynamic list.
// Live TV reserves the space for its filter bar; every other list leaves a
// small top margin. Rendering and click hit-testing share it so the two can
// never drift apart.
func dynamicListListOffset(element Element) int32 {
	if element.Variable == tvEntriesVar {
		return 8 + tvFilterBarH + 6
	}
	return 30
}

// dynamicListMaxVisible is how many rows fit in the element.
func dynamicListMaxVisible(element Element) int {
	elemH := getElementHeight(element, 500)
	n := int((elemH - dynamicListListOffset(element) - 4) / dynamicListRowH)
	if n < 1 {
		return 1
	}
	return n
}

// dynamicListRowAt reports which row a click at my selects, or -1 when the
// click lands above the first row (the filter bar or the list's top margin).
func dynamicListRowAt(element Element, start, end int, my int32) int {
	top := element.Y + dynamicListListOffset(element)
	for i := start; i < end; i++ {
		y := top + int32(i-start)*dynamicListRowH
		if my >= y-2 && my <= y+dynamicListRowH-2 {
			return i
		}
	}
	return -1
}

// renderFileExplorerPathBar is kept for the callers that still order the path
// above the list; the Files screen draws the richer breadcrumb bar itself (see
// renderFilesBreadcrumbBar in files_manager.go).
func renderFileExplorerPathBar(renderer *sdl.Renderer, config *Config, element Element, elemW int32, font *ttf.Font) {
	renderFilesBreadcrumbBar(renderer, config, element, elemW, font)
}

// renderDynamicList draws a vertical, scrollable list of file entries.
func renderDynamicList(renderer *sdl.Renderer, config *Config, element Element) {
	// The Apps scene is a program launcher, not a file browser: it draws as a
	// tile grid (see appgrid.go). Every other list keeps the row layout.
	if element.Variable == appsEntriesVar {
		renderAppGrid(renderer, config, element)
		return
	}
	font, _ := getCachedFont(config, element.Font)
	if font == nil {
		font, _ = getCachedFont(config, "small")
	}
	if font == nil {
		return
	}

	elemW := getElementWidth(element, 600)
	elemH := getElementHeight(element, 500)
	// Files in two panes draws both lists itself (files_dualpane.go).
	if filesDualRender(renderer, config, element, font) {
		return
	}
	drawPanel(renderer, element.X, element.Y, elemW, elemH, PanelFill(220), accentColor)

	// File Explorer gets a compact path toolbar above the list: one dark flat
	// field holding the current path (measured ellipsis, clipped). Other
	// dynamic lists (Live TV, Podcasts) have no path concept and draw nothing.
	//
	// It is drawn before the empty check so an empty folder still says where it
	// is: the toolbar used to be skipped with the rows, which left the band it
	// occupies blank — an empty card floating above the list panel — on every
	// folder with nothing in it.
	isFileExplorer := currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) &&
		config.Scenes[currentSceneIndex].Name == "FileExplorer"
	if isFileExplorer {
		renderFileExplorerPathBar(renderer, config, element, elemW, font)
	}

	entries, ok := config.Variables.Custom[element.Variable].([]FileEntry)
	if !ok || len(entries) == 0 {
		// A folder glyph, not the media play badge: this list is a directory.
		title, body := "No items", "This list is empty right now."
		glyph := "@media"
		if isFileExplorer {
			glyph = "@files"
			title = "This folder is empty"
			body = hintSentence2("Press %s to go back up, or %s for Actions (New folder).", "B", "Back", "Y", "Actions")
			if filesNav.listErr != nil {
				title, body = filesListErrorText(filesNav.listErr)
			}
		}
		if element.Variable == tvEntriesVar {
			// The empty list has a button that fills it, so the block names it
			// instead of saying the panel is empty: on Live TV that sentence
			// sat next to Load Playlist without ever pointing at it.
			title, body = "No channels yet", "Load Playlist below fetches public channels."
		}
		// Name what is missing and how to get it, not "No items".
		switch element.Variable {
		case "recording_entries":
			title, body = "No recordings yet", "Record from RetroArch's Quick Menu, then choose Rescan."
		case "podcast_entries":
			title, body = "No episodes yet", "Choose Load to fetch the feeds."
		}
		UIEmptyState(renderer, config, sdl.Rect{X: element.X, Y: element.Y, W: elemW, H: elemH},
			glyph, title, body)
		return
	}

	// Live TV adds a category/search bar inside the panel. It is drawn before
	// the rows so the list starts below it, and it must stay visible even when
	// the current filter has no matches.
	isLiveTV := element.Variable == tvEntriesVar
	if isLiveTV {
		renderTVFilterBar(renderer, config, element.X+8, element.Y+8, elemW-16)
	}
	listOffset := dynamicListListOffset(element)

	lineH := dynamicListRowH
	maxVisible := dynamicListMaxVisible(element)

	start := 0
	if focusedFileIndex >= maxVisible {
		start = focusedFileIndex - maxVisible + 1
	}
	end := start + maxVisible
	if end > len(entries) {
		end = len(entries)
	}

	if isLiveTV && len(entries) == 0 {
		renderTVEmptyState(renderer, config, font, element, elemW, element.Y+listOffset)
	}

	for i := start; i < end; i++ {
		y := element.Y + listOffset + int32(i-start)*lineH
		rowW := elemW - 16
		rowH := lineH - 4
		rowX := element.X + 8
		rowY := y + 2

		drawRow(renderer, rowX, rowY, rowW, rowH, 8, i == focusedFileIndex, false)

		if isFileExplorer {
			// The rows carry a type badge, the name and the size/date, so the
			// list is scanned rather than read row by row.
			renderFilesRow(renderer, config, font, entries[i], rowX, rowY, rowW, rowH, i == focusedFileIndex)
			continue
		}

		if isRecentlyPlayed(entries[i].Path) {
			renderer.SetDrawColor(accentColor.R, accentColor.G, accentColor.B, 200)
			renderer.FillRect(&sdl.Rect{X: rowX + rowW - 6, Y: rowY + 6, W: 4, H: rowH - 12})
		}

		prefix := ""
		color := ColorTextSecondary()
		nameMaxW := rowW - 40
		if entries[i].IsDir {
			// Use ▶ (U+25B6), which Inter contains — ▸ (U+25B8) does not exist
			// in Inter and renders as a missing-glyph box.
			prefix = "> "
			// The folder gold, in the palette's warning hue so it follows the
			// theme instead of one fixed pale yellow.
			color = TextInk(ColorWarning)
		} else if isMediaFile(entries[i].Name) {
			prefix = "> "
			color = ColorTextAccent()
		}
		if isLiveTV {
			// Favorites are marked with an asterisk (Inter has no star glyph)
			// and the channel's category sits on the right, so a long "All"
			// list still shows where each channel belongs.
			group, fav := tvRowMeta(entries[i].Path)
			if fav {
				prefix = "* "
				color = ColorTextAccent()
			}
			if group != "" {
				g := ellipsize(font, group, rowW/4)
				gw, _, _ := measureUIText(font, g)
				if int32(gw)+80 < rowW {
					renderText(renderer, config, font, g, ColorTextTertiary(),
						rowX+rowW-int32(gw)-14, rowY+9)
					nameMaxW = rowW - int32(gw) - 48
				}
			}
		}
		txt := ellipsize(font, prefix+entries[i].Name, nameMaxW)
		renderText(renderer, config, font, txt, color, rowX+14, rowY+9)
	}

	// scrollbar
	if len(entries) > maxVisible {
		thumbFrac := float64(maxVisible) / float64(len(entries))
		scrollFrac := 0.0
		if len(entries) > maxVisible {
			scrollFrac = float64(start) / float64(len(entries)-maxVisible)
		}
		drawScrollbar(renderer, element.X+elemW-6, element.Y+listOffset, 3, elemH-listOffset-4, thumbFrac, scrollFrac)
	}
}

// renderTVEmptyState explains an empty filtered list instead of leaving a
// blank panel: the user needs to know whether to load a playlist, relax the
// search, or star something first.
func renderTVEmptyState(renderer *sdl.Renderer, config *Config, font *ttf.Font, element Element, elemW, top int32) {
	msg := "No channels found. Put an .m3u playlist in the tv/ folder, then press Load Playlist."
	switch {
	case tvQuery() != "":
		msg = "No channels match \"" + tvQuery() + "\". " + hintSentence("Press %s to change the search.", "X", "Search")
	case tvCategory() == tvFavoritesCategory:
		msg = hintSentence("No favorites yet. Highlight a channel and press %s to star it.", "Y", "Favorite")
	}
	wrapped := wrapMeasured([]rune(msg), elemW-56, func(s string) int32 {
		w, _, _ := measureUIText(font, s)
		return int32(w)
	})
	y := top + 8
	for _, line := range wrapped {
		w, _, _ := measureUIText(font, line)
		renderText(renderer, config, font, line, ColorTextTertiary(),
			element.X+(elemW-int32(w))/2, y)
		y += int32(font.Height()) + 4
	}
}

// colorSettingVariables are the theme colors edited from Settings → Appearance.
// Their fields always render a swatch, even before the value is valid.
var colorSettingVariables = map[string]bool{
	"buttonColor": true,
	"labelColor":  true,
	"inputColor":  true,
}

// settingsFieldColor resolves the color a settings input currently represents.
// editing makes it follow the live text buffer, so the swatch updates while the
// value is typed rather than only after the config is saved.
func settingsFieldColor(config *Config, element Element, editing bool) (sdl.Color, bool, bool) {
	if element.Type != "input" || element.Variable == "" {
		return sdl.Color{}, false, false
	}
	isColorField := colorSettingVariables[element.Variable]
	value := inputVariableValue(config, element.Variable)
	if editing {
		value = inputTextBuffer
	}
	c, ok := parseHexColor(value)
	if ok {
		// Any field holding a valid #rrggbb gets a swatch, so custom color
		// variables added by a config get the same treatment.
		isColorField = true
	}
	return c, ok, isColorField
}

// applyColorVar parses an "r,g,b" or "#rrggbb" string and updates a named
// theme variable. The canonical colour string is stored in Custom too, which
// records an explicit choice (including black) and lets a later theme preset
// replace it instead of being overridden by a stale value.
func applyColorVar(config *Config, name, value string) {
	c, ok := parseColorValue(value)
	if !ok {
		logWarn("features", "applyColorVar: invalid colour %q", value)
		return
	}
	if !setThemeColorValue(config, name, c) {
		logWarn("features", "applyColorVar: unknown colour variable %q", name)
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[name] = rgbHex(c)
	logDebug("features", "Set %s = %d,%d,%d", name, c.R, c.G, c.B)
}
