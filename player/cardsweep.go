package main

// cardsweep.go — the one-press SD card clean-up behind the "Clean up card"
// screen (cardsweep_ui.go).
//
// It looks for files that are safe to remove and never touches the user's
// games, saves, BIOS or the JukaHub app itself. The findings are split into
// groups, each shown with its size and file count and turned on by default, so
// one press cleans everything and a switch can leave any group alone:
//
//   - Swap file: jukahub.swap and a paused jukahub.swap.part in the data
//     folder. A swap file that is switched on right now (/proc/swaps) is kept
//     and noted. JukaHub makes the file again when Extra memory needs it.
//   - Backup files: loose *.bak, *.tmp, *.part and *.old files beside JukaHub
//     and at the top of its data folder, the safety backups in data/backups,
//     and the Patch update engine's old backups (patch/backups).
//   - Error and crash logs: the app log folder's files (errors.txt, logs.txt,
//     crash-*.txt, autostart.log, …; the current session's crash-session file
//     stays), the emulator log folder (data/gamediag), and the exported log
//     folder JukaHub-logs at the card's top.
//   - Mac and PC junk: .DS_Store, Thumbs.db, desktop.ini, AppleDouble ._ files,
//     __MACOSX folders, and the macOS folders .Trashes, .Spotlight-V100,
//     .fseventsd and .TemporaryItems at the card's top. System Volume
//     Information is never touched. The rules are the same as cardtidy.go.
//   - Caches: JukaHub's own regenerable caches (music-cache, subtitles,
//     narrate-cache, voice-cache, webp-covers, medialibrary, update-cache).
//   - Old JukaHub versions: kept copies of earlier builds in patch/versions;
//     the newest copy stays so a rollback still works.
//   - Update leftovers: staged and downloaded updates (patch/staging,
//     patch/downloads), an erase's .erased-trash, and the App Center's
//     .jukahub-staging / -rollback / -trash folders.
//   - Helper leftovers: interrupted helper-tool downloads and unpack folders
//     in required/ (.ffmpeg-bundle*, .tool-stage-*, .yt-dlp-*, .tmp).
//
// A path already inside a listed folder is not listed again, so nothing is
// counted or removed twice. The scan and the delete run on goroutines; nothing
// is removed until the user confirms the list on screen.

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// The group ids. They are stable because the screen remembers which groups
// are switched on.
const (
	cardSweepSwap       = "swap"
	cardSweepBackups    = "backups"
	cardSweepLogs       = "logs"
	cardSweepJunk       = "junk"
	cardSweepCaches     = "caches"
	cardSweepVersions   = "versions"
	cardSweepUpdates    = "updates"
	cardSweepHelpers    = "helpers"
	cardSweepDuplicates = "duplicates"
	cardSweepLarge      = "large"
	cardSweepEmpty      = "empty"
)

// cardSweepLargeBytes is the size a file needs to show in the large-files
// review group.
const cardSweepLargeBytes int64 = 200 << 20

// cardSweepDefaultOn reports whether a group starts switched on. Duplicate
// and large files are off until the person reviews them; every safe group is
// on.
func cardSweepDefaultOn(id string) bool {
	return id != cardSweepDuplicates && id != cardSweepLarge
}

const (
	// cardSweepMaxEntries bounds the junk walk.
	cardSweepMaxEntries = 250000
	// cardSweepMaxDepth bounds the junk walk's depth.
	cardSweepMaxDepth = 16
)

// Card-wide progress counters, read by the screen every frame.
var (
	cardSweepScanSeen   atomic.Int64
	cardSweepCleanDone  atomic.Int64
	cardSweepCleanTotal atomic.Int64
)

// cardSweepRoots are the folders a scan looks in. Defaults come from the app;
// tests pass a temporary tree.
type cardSweepRoots struct {
	AppDir     string
	DataDir    string
	CardRoot   string
	LogDir     string
	GameLogDir string
	PatchBase  string
	Now        time.Time
}

// cardSweepFolderUse is one top-level folder's share of the card.
type cardSweepFolderUse struct {
	Name  string
	Bytes int64
	Files int
}

// cardSweepResult is one finished scan.
type cardSweepResult struct {
	Groups   []cardSweepGroup
	Folders  []cardSweepFolderUse
	ReadOnly bool
	Free     int64
	Total    int64
}

// cardSweepActiveSwapsFn lists the paths /proc/swaps reports; a variable so a
// test can pretend a swap file is on.
var cardSweepActiveSwapsFn = cardSweepActiveSwaps

// cardSweepActiveSwaps reads /proc/swaps and returns the swap file paths.
func cardSweepActiveSwaps() map[string]bool {
	out := map[string]bool{}
	data, err := os.ReadFile("/proc/swaps")
	if err != nil {
		return out
	}
	for _, entry := range parseProcSwaps(data) {
		if entry.kind == "file" && entry.name != "" {
			out[filepath.Clean(entry.name)] = true
		}
	}
	return out
}

// cardSweepGroup is one cleanable group.
type cardSweepGroup struct {
	ID     string
	Title  string
	Detail string
	Icon   string
	Paths  []string
	Bytes  int64
	Count  int
	// Note is a short line about what was left out (for example a swap file
	// that is in use right now).
	Note string
}

// cardSweepDefaultRoots finds the folders on this device.
func cardSweepDefaultRoots() cardSweepRoots {
	app := strings.TrimSpace(bkupAppDir())
	data := strings.TrimSpace(bkupDataDir())
	card := strings.TrimSpace(fileServerCardRoot())
	if card == "" {
		card = cardSweepCardFromApp(app)
	}
	logDir, err := crashLogDir()
	if err != nil {
		logDir = ""
	}
	gameLogs := ""
	if data != "" {
		gameLogs = filepath.Join(data, gameDiagLogDirName)
	}
	patchBase := ""
	if app != "" {
		if DetectDevice().IsTrimui() {
			patchBase = filepath.Join(app, "patch")
		} else if data != "" {
			patchBase = filepath.Join(data, "patch")
		}
	}
	return cardSweepRoots{
		AppDir:     app,
		DataDir:    data,
		CardRoot:   card,
		LogDir:     logDir,
		GameLogDir: gameLogs,
		PatchBase:  patchBase,
		Now:        time.Now(),
	}
}

// cardSweepCardFromApp finds the card from <card>/Apps/JukaHub on a desktop
// tree (empty on Windows or when the app is not under an Apps folder).
func cardSweepCardFromApp(app string) string {
	if app == "" {
		return ""
	}
	clean := filepath.Clean(app)
	parent := filepath.Dir(clean)
	if strings.EqualFold(filepath.Base(parent), "Apps") {
		root := filepath.Dir(parent)
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			return root
		}
	}
	return ""
}

// cardSweepScan returns only the groups of a scan (cardSweepScanAll has the
// free space and read-only flag too).
func cardSweepScan(roots cardSweepRoots) []cardSweepGroup {
	return cardSweepScanAll(roots).Groups
}

// cardSweepScanAll builds the groups for roots and reads the free space and
// read-only state of the card. It only reads the file system.
func cardSweepScanAll(roots cardSweepRoots) cardSweepResult {
	cardSweepScanSeen.Store(0)
	groups := cardSweepBuildGroups(roots)
	var res cardSweepResult
	res.Groups = groups
	target := ""
	for _, p := range []string{roots.CardRoot, roots.DataDir, roots.AppDir} {
		if p != "" && dirExists(p) {
			target = p
			break
		}
	}
	if target != "" {
		if total, free, _, err := sdMoveStatfs(target); err == nil {
			res.Total, res.Free = total, free
		}
		res.ReadOnly = cardTidyReadOnly(target)
	}
	if roots.CardRoot != "" && dirExists(roots.CardRoot) {
		res.Folders = cardSweepFolderBreakdown(roots.CardRoot)
	}
	return res
}

// cardSweepBuildGroups collects the cleanable paths.
func cardSweepBuildGroups(roots cardSweepRoots) []cardSweepGroup {
	seen := map[string]bool{}
	var claimedDirs []string
	groups := []cardSweepGroup{
		{ID: cardSweepSwap, Title: "Swap file", Icon: "disk",
			Detail: "jukahub.swap on the card, and a half-written swap file"},
		{ID: cardSweepBackups, Title: "Backup files", Icon: "backup",
			Detail: "Old .bak files, safety backups and update backups"},
		{ID: cardSweepLogs, Title: "Error and crash logs", Icon: "logs",
			Detail: "errors.txt, crash reports, autostart.log and game logs"},
		{ID: cardSweepJunk, Title: "Mac and PC junk", Icon: "broom",
			Detail: "._ files, .DS_Store, Thumbs.db, __MACOSX and macOS folders"},
		{ID: cardSweepCaches, Title: "Caches", Icon: "cache",
			Detail: "Music covers, subtitles, voice and media caches that rebuild themselves"},
		{ID: cardSweepVersions, Title: "Old JukaHub versions", Icon: "history",
			Detail: "Earlier builds kept for rollback; the newest one stays"},
		{ID: cardSweepUpdates, Title: "Update leftovers", Icon: "update",
			Detail: "Staged downloads and old install and erase folders"},
		{ID: cardSweepHelpers, Title: "Helper downloads", Icon: "download",
			Detail: "Half-downloaded or unpacked yt-dlp and ffmpeg files in required"},
		{ID: cardSweepDuplicates, Title: "Duplicate files", Icon: "copy",
			Detail: "Extra copies of the same file in your game and media folders; one copy stays"},
		{ID: cardSweepLarge, Title: "Large files (review)", Icon: "disk",
			Detail: "Files over 200 MB in your game and media folders; check the list first"},
		{ID: cardSweepEmpty, Title: "Empty folders", Icon: "folder",
			Detail: "Empty folders left in your game and media folders"},
	}
	idx := map[string]int{}
	for i := range groups {
		idx[groups[i].ID] = i
	}
	inClaimedDir := func(p string) bool {
		for _, d := range claimedDirs {
			if isPathWithin(p, d) {
				return true
			}
		}
		return false
	}
	addPath := func(id, p string) bool {
		p = filepath.Clean(p)
		if p == "" || p == "." || seen[p] || !cardSweepPathSafe(p, roots) || cardSweepAppCoreFile(p, roots) {
			return false
		}
		if inClaimedDir(p) {
			return false
		}
		info, err := os.Lstat(p)
		if err != nil {
			return false
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return false
		}
		seen[p] = true
		g := &groups[idx[id]]
		if info.IsDir() {
			bytes, count := cardSweepTreeSize(p)
			g.Paths = append(g.Paths, p)
			g.Bytes += bytes
			g.Count += count
			if id == cardSweepEmpty {
				// An empty folder has no files; it still counts as one item.
				g.Count++
			}
			claimedDirs = append(claimedDirs, p)
			return true
		}
		if !info.Mode().IsRegular() {
			return false
		}
		g.Paths = append(g.Paths, p)
		g.Bytes += info.Size()
		g.Count++
		return true
	}

	// 1. Swap file.
	if roots.DataDir != "" {
		active := cardSweepActiveSwapsFn()
		for _, name := range []string{memSwapFileName, memSwapFileName + ".part"} {
			p := filepath.Join(roots.DataDir, name)
			if _, err := os.Lstat(p); err != nil {
				continue
			}
			if active[filepath.Clean(p)] {
				groups[idx[cardSweepSwap]].Note = "The swap file is in use right now, so it is kept"
				continue
			}
			addPath(cardSweepSwap, p)
		}
	}

	// 2. Backup files.
	addLooseBackups := func(dir string) {
		if dir == "" {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.Type().IsRegular() {
				continue
			}
			name := strings.ToLower(e.Name())
			if strings.HasPrefix(name, memSwapFileName) {
				continue
			}
			if strings.HasSuffix(name, ".bak") || strings.HasSuffix(name, ".tmp") ||
				strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".old") {
				addPath(cardSweepBackups, filepath.Join(dir, e.Name()))
			}
		}
	}
	addLooseBackups(roots.AppDir)
	addLooseBackups(roots.DataDir)
	if roots.DataDir != "" {
		for _, e := range cardSweepReadDir(filepath.Join(roots.DataDir, "backups")) {
			addPath(cardSweepBackups, filepath.Join(roots.DataDir, "backups", e.Name()))
		}
	}
	if roots.PatchBase != "" {
		for _, e := range cardSweepReadDir(filepath.Join(roots.PatchBase, "backups")) {
			addPath(cardSweepBackups, filepath.Join(roots.PatchBase, "backups", e.Name()))
		}
	}

	// 3. Error and crash logs. On the handheld the log folder is the app
	// folder (crashLogDir: launch.sh appends to errors.txt beside the
	// binary), so only files with a log name are taken: every other file
	// there (JukaHub, launch.sh, the configs) is the app and must stay. The
	// folder used to be emptied whole, which deleted launch.sh and JukaHub.
	if roots.LogDir != "" {
		self := crashSessionPrefix + itoaInt(os.Getpid()) + crashFileExt
		for _, e := range cardSweepReadDir(roots.LogDir) {
			name := e.Name()
			if !e.Type().IsRegular() || name == self || !companionLogAppName(name) {
				continue
			}
			addPath(cardSweepLogs, filepath.Join(roots.LogDir, name))
		}
	}
	if roots.GameLogDir != "" {
		for _, p := range cardSweepWalkFiles(roots.GameLogDir) {
			addPath(cardSweepLogs, p)
		}
	}
	if roots.CardRoot != "" {
		addPath(cardSweepLogs, filepath.Join(roots.CardRoot, devLogsFolder))
	}

	// 4. Caches.
	if roots.DataDir != "" {
		for _, name := range []string{"music-cache", "subtitles", "narrate-cache", "voice-cache", "webp-covers", "medialibrary", "update-cache"} {
			addPath(cardSweepCaches, filepath.Join(roots.DataDir, name))
		}
	}

	// 6. Old JukaHub versions: the newest copy stays for rollback.
	if roots.PatchBase != "" {
		dir := filepath.Join(roots.PatchBase, "versions")
		type entry struct {
			name string
			mod  time.Time
		}
		var list []entry
		for _, e := range cardSweepReadDir(dir) {
			info, err := e.Info()
			if err != nil {
				continue
			}
			list = append(list, entry{e.Name(), info.ModTime()})
		}
		sort.SliceStable(list, func(i, j int) bool {
			if !list[i].mod.Equal(list[j].mod) {
				return list[i].mod.After(list[j].mod)
			}
			return list[i].name > list[j].name
		})
		for i := 1; i < len(list); i++ {
			addPath(cardSweepVersions, filepath.Join(dir, list[i].name))
		}
	}

	// 7. Update leftovers.
	if roots.PatchBase != "" {
		for _, sub := range []string{"staging", "downloads"} {
			dir := filepath.Join(roots.PatchBase, sub)
			for _, e := range cardSweepReadDir(dir) {
				addPath(cardSweepUpdates, filepath.Join(dir, e.Name()))
			}
		}
	}
	for _, dir := range []string{roots.AppDir, roots.DataDir} {
		if dir != "" {
			addPath(cardSweepUpdates, filepath.Join(dir, factoryEraseTrash))
		}
	}
	if roots.CardRoot != "" {
		for _, base := range []string{"Apps", "packages"} {
			for _, name := range []string{pkgStagingDir, pkgRollbackDir, pkgTrashDir} {
				addPath(cardSweepUpdates, filepath.Join(roots.CardRoot, base, name))
			}
		}
	}

	// 8. Helper leftovers in the tools folder (required/ on the handheld).
	toolsDir := ""
	if roots.AppDir != "" {
		toolsDir = filepath.Join(roots.AppDir, "required")
	}
	for _, e := range cardSweepReadDir(toolsDir) {
		name := e.Name()
		lower := strings.ToLower(name)
		switch {
		case lower == ".tmp",
			strings.HasPrefix(lower, ".ffmpeg-bundle"),
			strings.HasPrefix(lower, ".ffmpeg-download-"),
			strings.HasPrefix(lower, ".tool-stage-"),
			strings.HasPrefix(lower, ".yt-dlp-"):
			addPath(cardSweepHelpers, filepath.Join(toolsDir, name))
		}
	}

	// 9. Mac and PC junk, last so folders already listed above (a cache, an
	// update folder) are not walked and counted a second time.
	junkRoot := roots.CardRoot
	if junkRoot == "" {
		junkRoot = roots.AppDir
	}
	if junkRoot != "" {
		cardSweepCollectJunk(junkRoot, addPath)
	}

	// 10. Content-folder review groups: duplicates, large files, empty folders.
	cardSweepCollectContent(roots, addPath)
	if len(groups[idx[cardSweepDuplicates]].Paths) > 0 {
		groups[idx[cardSweepDuplicates]].Note = "One copy of each file stays; only the extra copies are listed."
	}
	if len(groups[idx[cardSweepLarge]].Paths) > 0 {
		groups[idx[cardSweepLarge]].Note = "These may be games or videos you still want. Check the list before cleaning."
	}

	// Clear paths of empty groups so the screen can show "Nothing".
	for i := range groups {
		if groups[i].Count == 0 {
			groups[i].Paths = nil
		}
	}
	return groups
}

// cardSweepReadDir lists dir, empty when it cannot be read.
func cardSweepReadDir(dir string) []os.DirEntry {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	return entries
}

// cardSweepWalkFiles lists the regular files below dir, bounded, following no
// symlink.
func cardSweepWalkFiles(dir string) []string {
	var out []string
	limit := 5000
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Type().IsRegular() {
			out = append(out, p)
			if len(out) >= limit {
				return fs.SkipAll
			}
		}
		return nil
	})
	return out
}

// cardSweepCollectJunk walks root for litter (cardtidy.go's rules).
func cardSweepCollectJunk(root string, add func(id, p string) bool) {
	var walk func(dir string, depth int) bool
	walk = func(dir string, depth int) bool {
		if depth > cardSweepMaxDepth {
			return true
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return true
		}
		for _, e := range entries {
			seen := cardSweepScanSeen.Add(1)
			if seen%64 == 0 {
				// Keep the counter visible while a big card is walked.
				cardSweepScanSeen.Store(seen)
			}
			if seen > cardSweepMaxEntries {
				return false
			}
			name := e.Name()
			if e.Type()&fs.ModeSymlink != 0 {
				continue
			}
			full := filepath.Join(dir, name)
			if e.IsDir() {
				if strings.EqualFold(name, "System Volume Information") {
					continue
				}
				if strings.EqualFold(name, "__MACOSX") {
					add(cardSweepJunk, full)
					continue
				}
				if depth == 0 && cardTidyIsRootDir(name) {
					add(cardSweepJunk, full)
					continue
				}
				if !walk(full, depth+1) {
					return false
				}
				continue
			}
			lower := strings.ToLower(name)
			switch {
			case lower == ".ds_store" || lower == "thumbs.db" || lower == "desktop.ini":
				add(cardSweepJunk, full)
			case strings.HasPrefix(name, "._") && len(name) > 2 && cardTidyIsAppleDouble(full):
				add(cardSweepJunk, full)
			}
		}
		return true
	}
	walk(root, 0)
}

// cardSweepTreeSize sums the regular files below dir.
func cardSweepTreeSize(dir string) (int64, int) {
	var bytes int64
	count := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			bytes += info.Size()
			count++
		}
		return nil
	})
	return bytes, count
}

// cardSweepContentRoots lists the content folders at the card's top.
func cardSweepContentRoots(roots cardSweepRoots) []string {
	if roots.CardRoot == "" {
		return nil
	}
	entries, err := os.ReadDir(roots.CardRoot)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || e.Type()&fs.ModeSymlink != 0 || !cardTidyIsTree(e.Name()) {
			continue
		}
		out = append(out, filepath.Join(roots.CardRoot, e.Name()))
	}
	return out
}

// cardSweepHashFile returns the SHA-256 of a file's contents.
func cardSweepHashFile(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", false
	}
	return fmt.Sprintf("%x", h.Sum(nil)), true
}

// cardSweepReviewSafeTree reports whether duplicate and large-file review may
// look in a content folder. Saves, BIOS and Overlays are never offered as
// duplicates or large files: a copy there may be needed.
func cardSweepReviewSafeTree(name string) bool {
	switch strings.ToLower(name) {
	case "saves", "bios", "overlays":
		return false
	}
	return true
}

// cardSweepCollectContent finds empty folders, large files and duplicate files
// in the content trees (Roms, Music, Audiobooks, Videos, Pictures, Screenshots,
// Saves, BIOS, Overlays). Duplicates and large files are limited to the safe
// folders; empty folders are found everywhere. It never follows a symlink and
// stays bounded.
func cardSweepCollectContent(roots cardSweepRoots, add func(id, p string) bool) {
	dirs := cardSweepContentRoots(roots)
	if len(dirs) == 0 {
		return
	}
	type contentFile struct {
		path string
		size int64
	}
	var files []contentFile
	var emptyDirs []string
	seen := 0
	var walk func(dir string, depth int, review bool)
	walk = func(dir string, depth int, review bool) {
		if depth > cardSweepMaxDepth || seen > cardSweepMaxEntries {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		if len(entries) == 0 {
			if depth > 0 {
				emptyDirs = append(emptyDirs, dir)
			}
			return
		}
		for _, e := range entries {
			seen++
			if seen > cardSweepMaxEntries {
				return
			}
			if e.Type()&fs.ModeSymlink != 0 {
				continue
			}
			full := filepath.Join(dir, e.Name())
			if e.IsDir() {
				if strings.EqualFold(e.Name(), "__MACOSX") {
					continue
				}
				walk(full, depth+1, review)
				continue
			}
			if !review {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			files = append(files, contentFile{full, info.Size()})
		}
	}
	for _, d := range dirs {
		walk(d, 0, cardSweepReviewSafeTree(filepath.Base(d)))
	}
	for _, d := range emptyDirs {
		add(cardSweepEmpty, d)
	}
	for _, f := range files {
		if f.size >= cardSweepLargeBytes {
			add(cardSweepLarge, f.path)
		}
	}
	// Duplicates: only files of the same non-zero size are hashed.
	bySize := map[int64][]string{}
	for _, f := range files {
		if f.size > 0 {
			bySize[f.size] = append(bySize[f.size], f.path)
		}
	}
	var sizes []int64
	for size, list := range bySize {
		if len(list) > 1 {
			sizes = append(sizes, size)
		}
	}
	sort.Slice(sizes, func(i, j int) bool { return sizes[i] > sizes[j] })
	for _, size := range sizes {
		list := bySize[size]
		sort.Strings(list)
		firstByHash := map[string]string{}
		for _, p := range list {
			h, ok := cardSweepHashFile(p)
			if !ok {
				continue
			}
			if _, exists := firstByHash[h]; !exists {
				firstByHash[h] = p
				continue
			}
			add(cardSweepDuplicates, p)
		}
	}
}

// cardSweepFolderBreakdown sizes the card's top-level folders, biggest first,
// bounded so a huge card does not hold the scan up. Hidden folders and
// System Volume Information are left out.
func cardSweepFolderBreakdown(cardRoot string) []cardSweepFolderUse {
	entries, err := os.ReadDir(cardRoot)
	if err != nil {
		return nil
	}
	const maxFolders = 6
	budget := 200000
	var out []cardSweepFolderUse
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || e.Type()&fs.ModeSymlink != 0 || strings.HasPrefix(name, ".") || strings.EqualFold(name, "System Volume Information") {
			continue
		}
		use := cardSweepFolderUse{Name: name}
		_ = filepath.WalkDir(filepath.Join(cardRoot, name), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if budget <= 0 {
				return fs.SkipAll
			}
			budget--
			if !d.IsDir() && d.Type().IsRegular() {
				if info, err := d.Info(); err == nil {
					use.Bytes += info.Size()
					use.Files++
				}
			}
			return nil
		})
		if use.Files > 0 || use.Bytes > 0 {
			out = append(out, use)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > maxFolders {
		out = out[:maxFolders]
	}
	return out
}

// cardSweepAppCoreFile reports whether p is one of the files JukaHub needs to
// start, straight inside the app folder: the program, its launchers, its
// configs and its font. The clean-up never lists or removes them, even where
// the log folder and the app folder are the same folder. Pure.
func cardSweepAppCoreFile(p string, roots cardSweepRoots) bool {
	if roots.AppDir == "" {
		return false
	}
	clean := filepath.Clean(p)
	if !strings.EqualFold(filepath.Dir(clean), filepath.Clean(roots.AppDir)) {
		return false
	}
	switch strings.ToLower(filepath.Base(clean)) {
	case "jukahub", "jukahub.exe", "launch.sh", "launch-nx.sh", "custom.sh", "setterm",
		"config.json", "jukaconfig.json", "jukauser.json", "inter-regular.ttf",
		"release-info.json", "buildinfo.txt", "jukahub-notice.txt", "security.md":
		return true
	}
	return false
}

// cardSweepPathSafe is the last guard before scanning or removing a path: it
// must sit inside one of the JukaHub or card folders and never be any folder
// root itself.
func cardSweepPathSafe(p string, roots cardSweepRoots) bool {
	if p == "" {
		return false
	}
	clean := filepath.Clean(p)
	if filepath.Dir(clean) == clean {
		return false
	}
	base := strings.ToLower(filepath.Base(clean))
	if base == "." || base == ".." {
		return false
	}
	inside := false
	for _, root := range []string{roots.AppDir, roots.DataDir, roots.CardRoot, roots.LogDir, roots.GameLogDir, roots.PatchBase} {
		if root == "" {
			continue
		}
		rc := filepath.Clean(root)
		if clean == rc {
			return false
		}
		if isPathWithin(clean, rc) {
			inside = true
		}
	}
	return inside
}

// cardSweepDeleteResult is what one clean removed.
type cardSweepDeleteResult struct {
	Freed        int64
	Removed      int
	Failed       int
	FirstError   string
	RemovedPaths []string
}

// cardSweepDelete removes the paths of the selected groups. Every path is
// checked again against the roots before it goes. The counters
// cardSweepCleanDone and cardSweepCleanTotal show progress to the screen.
func cardSweepDelete(groups []cardSweepGroup, on map[string]bool, roots cardSweepRoots) cardSweepDeleteResult {
	var res cardSweepDeleteResult
	var total int64
	for _, g := range groups {
		if on[g.ID] {
			total += int64(len(g.Paths))
		}
	}
	cardSweepCleanDone.Store(0)
	cardSweepCleanTotal.Store(total)
	for _, g := range groups {
		if !on[g.ID] || len(g.Paths) == 0 {
			continue
		}
		for _, p := range g.Paths {
			cardSweepCleanDone.Add(1)
			if !cardSweepPathSafe(p, roots) {
				continue
			}
			info, err := os.Lstat(p)
			if err != nil {
				continue
			}
			if info.Mode()&fs.ModeSymlink != 0 {
				continue
			}
			size := info.Size()
			if info.IsDir() {
				bytes, _ := cardSweepTreeSize(p)
				size = bytes
				err = os.RemoveAll(p)
			} else {
				err = os.Remove(p)
			}
			if err != nil && !os.IsNotExist(err) {
				res.Failed++
				if res.FirstError == "" {
					res.FirstError = cardCheckErrText(err)
				}
				continue
			}
			res.Removed++
			res.Freed += size
			if len(res.RemovedPaths) < 500 {
				res.RemovedPaths = append(res.RemovedPaths, p)
			}
		}
	}
	logInfo("cardsweep", "card clean-up removed %d items (%s), %d failed", res.Removed, formatSize(res.Freed), res.Failed)
	return res
}

// cardSweepReportName is the report file saved in the data folder after a
// clean, so the person can see exactly what went.
const cardSweepReportName = "card-cleanup-report.txt"

// cardSweepWriteReport writes the last clean's report and returns its path
// (empty when it could not be written).
func cardSweepWriteReport(roots cardSweepRoots, res cardSweepDeleteResult, sel []cardSweepGroup) string {
	if roots.DataDir == "" {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "JukaHub card clean-up report\nTime: %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(&b, "Removed: %d items, freed %s\n", res.Removed, formatSize(res.Freed))
	if res.Failed > 0 {
		fmt.Fprintf(&b, "Failed: %d (%s)\n", res.Failed, firstLine(res.FirstError))
	}
	b.WriteString("\nGroups selected:\n")
	for _, g := range sel {
		fmt.Fprintf(&b, "- %s: %s, %s\n", g.Title, formatSize(g.Bytes), pluralizeCount(g.Count, "file", "files"))
	}
	b.WriteString("\nRemoved paths:\n")
	for _, p := range res.RemovedPaths {
		b.WriteString(p + "\n")
	}
	if res.Removed > len(res.RemovedPaths) {
		fmt.Fprintf(&b, "...and %d more\n", res.Removed-len(res.RemovedPaths))
	}
	if err := os.MkdirAll(roots.DataDir, 0o755); err != nil {
		return ""
	}
	path := filepath.Join(roots.DataDir, cardSweepReportName)
	if err := AtomicWrite(path, []byte(b.String()), 0o644); err != nil {
		return ""
	}
	return path
}

// cardSweepTotal sums the bytes and files of the selected groups.
func cardSweepTotal(groups []cardSweepGroup, on map[string]bool) (bytes int64, files int) {
	for _, g := range groups {
		if on[g.ID] && len(g.Paths) > 0 {
			bytes += g.Bytes
			files += g.Count
		}
	}
	return bytes, files
}

// itoaInt is a tiny int-to-string for file names.
func itoaInt(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
