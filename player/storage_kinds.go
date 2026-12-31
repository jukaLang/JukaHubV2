package main

// storage_kinds.go — Storage's "by kind" view, its one-press clean-ups, the
// 90% warning and the card's dirty flag (backlog SYS-8).
//
// The Storage screen (systool_disk.go) has always said how full each drive is.
// This says what the space goes to, in the eight kinds a player cares about,
// counted from the app's own folders: games, media, downloads, saves and
// states, caches, backups, old JukaHub versions and the trash. Only the kinds
// the app owns are cleanable (its caches, its kept versions, the Files trash);
// a game or a save is the player's and is never removed here.
//
// The walk is bounded per kind so a card with a hundred thousand ROMs cannot
// hold the screen, and it runs on a goroutine (the screen only reads the last
// result). Threshold warning and the FAT dirty flag are pure enough to test
// away from a card: the flag is the volume's own FAT[1] status word, read from
// the mounted device when the app may open it.

import (
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// The kinds, in the order the screen shows them.
const (
	storageKindGames       = "games"
	storageKindMedia       = "media"
	storageKindDownloads   = "downloads"
	storageKindSaves       = "saves"
	storageKindCaches      = "caches"
	storageKindBackups     = "backups"
	storageKindOldVersions = "old-versions"
	storageKindTrash       = "trash"
)

const (
	// storageKindFileLimit bounds one kind's walk; the figure is then "at
	// least this much", which the screen does not distinguish.
	storageKindFileLimit = 50000
	// storageCleanKeepVersions is how many kept JukaHub versions survive a
	// clean: the newest one, the same one a rollback offers.
	storageCleanKeepVersions = 1
	// storageFullWarnPercent is where the card is called full: at 90% an
	// update's staged copy no longer fits comfortably.
	storageFullWarnPercent = 90
)

// storageKindDef is one row of the screen.
type storageKindDef struct {
	ID        string
	Label     string
	Cleanable bool
}

// storageKindDefs is the order and wording of the eight rows.
var storageKindDefs = []storageKindDef{
	{storageKindGames, "Games", false},
	{storageKindMedia, "Media", false},
	{storageKindDownloads, "Downloads", false},
	{storageKindSaves, "Saves & states", false},
	{storageKindCaches, "Caches", true},
	{storageKindBackups, "Backups", false},
	{storageKindOldVersions, "Old versions", true},
	{storageKindTrash, "Trash", true},
}

// storageKindRoot is one folder counted under a kind.
type storageKindRoot struct {
	Kind string
	Path string
}

// storageKindUse is one finished row.
type storageKindUse struct {
	ID        string
	Label     string
	Bytes     int64
	Cleanable bool
}

// storageCardRoot is the card the game and media folders live on: the
// firmware's SD root, or on a PC the folder JukaHub runs in.
func storageCardRoot() string {
	if root := strings.TrimSpace(fileServerCardRoot()); root != "" {
		return root
	}
	return strings.TrimSpace(sysToolAppVolumePath())
}

// storageKindRoots lists the folders counted on this device. A folder that is
// absent is skipped by the counter; the Patch state folder's cache and version
// directories are joined by hand so opening Storage never creates those.
func storageKindRoots() []storageKindRoot {
	card := storageCardRoot()
	var roots []storageKindRoot
	add := func(kind, path string) {
		if path = strings.TrimSpace(path); path != "" {
			roots = append(roots, storageKindRoot{Kind: kind, Path: path})
		}
	}
	if card != "" {
		add(storageKindGames, filepath.Join(card, "Roms"))
		add(storageKindGames, filepath.Join(card, "roms"))
		for _, name := range []string{"Music", "Videos", "Audiobooks", "Pictures"} {
			add(storageKindMedia, filepath.Join(card, name))
		}
		add(storageKindSaves, filepath.Join(card, "Saves"))
		add(storageKindSaves, filepath.Join(card, "States"))
		add(storageKindTrash, filepath.Join(card, ".trash"))
	}
	add(storageKindDownloads, downloadsRoot())
	add(storageKindCaches, musicCacheDir())
	add(storageKindCaches, subtitleCacheDir())
	if base, err := PatchStateDir(); err == nil && strings.TrimSpace(base) != "" {
		add(storageKindCaches, filepath.Join(base, "update-cache"))
		add(storageKindOldVersions, filepath.Join(base, "versions"))
	}
	add(storageKindBackups, bkupSafetyDir())
	return roots
}

// storageDirUsage sums the regular files below root. Symlinks are not followed
// or counted (a link takes no space worth naming), unreadable entries are
// passed over, and limit ends the walk with capped set.
func storageDirUsage(root string, limit int) (bytes int64, files int, capped bool) {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" || root == "." {
		return 0, 0, false
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return 0, 0, false
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		bytes += fi.Size()
		files++
		if limit > 0 && files >= limit {
			capped = true
			return fs.SkipAll
		}
		return nil
	})
	return bytes, files, capped
}

// storageKindTotals sums every root into its kind. A path named twice is
// counted once (data and card can resolve to the same folder on a PC), and a
// kind with nothing in it is still a row, so the screen's order never changes.
func storageKindTotals(roots []storageKindRoot) []storageKindUse {
	sums := make(map[string]int64, len(storageKindDefs))
	seen := make(map[string]bool, len(roots))
	for _, root := range roots {
		path := filepath.Clean(strings.TrimSpace(root.Path))
		if path == "" || path == "." || seen[path] {
			continue
		}
		seen[path] = true
		if b, _, _ := storageDirUsage(path, storageKindFileLimit); b > 0 {
			sums[root.Kind] += b
		}
	}
	out := make([]storageKindUse, 0, len(storageKindDefs))
	for _, def := range storageKindDefs {
		out = append(out, storageKindUse{ID: def.ID, Label: def.Label, Bytes: sums[def.ID], Cleanable: def.Cleanable})
	}
	return out
}

// storageEntrySize is one entry's size: a file's own, or a folder's contents.
func storageEntrySize(path string, limit int) int64 {
	if info, err := os.Lstat(path); err == nil && !info.IsDir() {
		return info.Size()
	}
	bytes, _, _ := storageDirUsage(path, limit)
	return bytes
}

// storageCleanableNames are the folders a one-press clean may empty: the app's
// caches and the Files trash. Nothing the player put there by hand is in this
// list, and the run checks the name again before removing anything.
var storageCleanableNames = map[string]bool{
	".trash":       true,
	"music-cache":  true,
	"subtitles":    true,
	"update-cache": true,
}

// storageCleanPlan is what one clean removes.
type storageCleanPlan struct {
	// Empty lists folders whose contents go; the folders stay.
	Empty []string
	// VersionsDir holds kept JukaHub versions; the newest KeepVersions stay.
	VersionsDir  string
	KeepVersions int
}

// storageCleanPlanKind builds the plan for one cleanable kind. An empty plan
// means there is nothing there the app owns.
func storageCleanPlanKind(kind string) storageCleanPlan {
	plan := storageCleanPlan{KeepVersions: storageCleanKeepVersions}
	seen := map[string]bool{}
	for _, root := range storageKindRoots() {
		if root.Kind != kind {
			continue
		}
		path := filepath.Clean(strings.TrimSpace(root.Path))
		if path == "" || path == "." || seen[path] {
			continue
		}
		switch kind {
		case storageKindCaches, storageKindTrash:
			if storageCleanPathSafe(path) {
				seen[path] = true
				plan.Empty = append(plan.Empty, path)
			}
		case storageKindOldVersions:
			seen[path] = true
			plan.VersionsDir = path
		}
	}
	return plan
}

// storageCleanPathSafe is the last check before a folder's contents go: only
// the app's own cache and trash names, never a drive root or a folder whose
// name the player chose.
func storageCleanPathSafe(path string) bool {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." || clean == string(filepath.Separator) {
		return false
	}
	if volume := filepath.VolumeName(clean); volume != "" &&
		(volume == clean || clean == volume+string(filepath.Separator)) {
		return false
	}
	base := strings.ToLower(filepath.Base(clean))
	if base == "versions" {
		return true
	}
	return storageCleanableNames[base]
}

// storageCleanResult is what one clean did.
type storageCleanResult struct {
	Bytes   int64
	Removed int
	Skipped []string
}

// storageCleanRun empties the plan's folders and drops all but the newest kept
// versions. A folder that fails its safety check is skipped and reported, not
// forced.
func storageCleanRun(plan storageCleanPlan) storageCleanResult {
	var res storageCleanResult
	for _, dir := range plan.Empty {
		if !storageCleanPathSafe(dir) {
			res.Skipped = append(res.Skipped, dir)
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			full := filepath.Join(dir, entry.Name())
			size := storageEntrySize(full, storageKindFileLimit)
			if err := os.RemoveAll(full); err != nil {
				res.Skipped = append(res.Skipped, full)
				continue
			}
			res.Bytes += size
			res.Removed++
		}
	}
	if plan.VersionsDir != "" && storageCleanPathSafe(plan.VersionsDir) {
		entries, err := os.ReadDir(plan.VersionsDir)
		if err == nil {
			type kept struct {
				path string
				mod  time.Time
				size int64
			}
			dirs := make([]kept, 0, len(entries))
			for _, entry := range entries {
				if !entry.IsDir() {
					continue
				}
				full := filepath.Join(plan.VersionsDir, entry.Name())
				info, err := entry.Info()
				if err != nil {
					continue
				}
				size := storageEntrySize(full, storageKindFileLimit)
				dirs = append(dirs, kept{path: full, mod: info.ModTime(), size: size})
			}
			sort.Slice(dirs, func(i, j int) bool { return dirs[i].mod.After(dirs[j].mod) })
			keep := plan.KeepVersions
			if keep < 0 {
				keep = 0
			}
			for _, d := range dirs[min(keep, len(dirs)):] {
				if err := os.RemoveAll(d.path); err != nil {
					res.Skipped = append(res.Skipped, d.path)
					continue
				}
				res.Bytes += d.size
				res.Removed++
			}
		}
	}
	return res
}

// storagePercentUsed is the filled share of a volume, rounded.
func storagePercentUsed(total, free uint64) int {
	if total == 0 {
		return 0
	}
	if free > total {
		free = total
	}
	used := total - free
	return int((used*100 + total/2) / total)
}

// storageFullWarning is the line the screen shows at 90% full and above, ""
// while there is room.
func storageFullWarning(total, free uint64) string {
	if total == 0 {
		return ""
	}
	pct := storagePercentUsed(total, free)
	if pct < storageFullWarnPercent {
		return ""
	}
	return fmt.Sprintf("%d%% full — move games or media off, or clean the caches and trash", pct)
}

// ── The card's dirty flag ────────────────────────────────────────────────

// fatDirtyFromEntry reads FAT[1]'s status word: bit 27 marks a volume in use
// (dirty), bit 26 a clean shutdown. Neither set is unknown, not clean.
func fatDirtyFromEntry(entry uint32) (dirty, known bool) {
	const dirtyBit, cleanBit = uint32(1) << 27, uint32(1) << 26
	if entry&(dirtyBit|cleanBit) == 0 {
		return false, false
	}
	return entry&dirtyBit != 0, true
}

// fatDirtyFromFAT reads the status word at the start of a FAT. The first eight
// bytes are FAT[0] and FAT[1]; only FAT[1] carries the bits.
func fatDirtyFromFAT(fat []byte) (dirty, known bool) {
	if len(fat) < 8 {
		return false, false
	}
	return fatDirtyFromEntry(binary.LittleEndian.Uint32(fat[4:8]))
}

// fatGeometry reads the bytes per sector and reserved sector count a FAT boot
// sector states, refusing values no real volume uses.
func fatGeometry(boot []byte) (bytesPerSector, reservedSectors uint32, ok bool) {
	if len(boot) < 512 {
		return 0, 0, false
	}
	bps := uint32(binary.LittleEndian.Uint16(boot[11:13]))
	reserved := uint32(binary.LittleEndian.Uint16(boot[14:16]))
	if bps < 512 || bps > 8192 || bps&(bps-1) != 0 || reserved == 0 {
		return 0, 0, false
	}
	return bps, reserved, true
}

// storageMountFor finds the mount entry holding path, the longest point
// winning so a nested mount resolves correctly.
func storageMountFor(mounts []mountEntry, path string) (mountEntry, bool) {
	clean := pathpkg.Clean(strings.ReplaceAll(path, `\`, "/"))
	best, bestLen := mountEntry{}, -1
	for _, m := range mounts {
		point := pathpkg.Clean(strings.ReplaceAll(m.Point, `\`, "/"))
		if point == "/" || clean == point || strings.HasPrefix(clean, point+"/") {
			if len(point) > bestLen {
				best, bestLen = m, len(point)
			}
		}
	}
	return best, bestLen >= 0
}

// cardDirtyRead reads the FAT dirty bit of the volume holding path. It opens
// the mounted device read-only; an unreadable device (no permission, not a
// FAT volume, a PC) answers unknown rather than a false alarm.
func cardDirtyRead(mounts []mountEntry, path string) (dirty, known bool) {
	m, ok := storageMountFor(mounts, path)
	if !ok {
		return false, false
	}
	switch strings.ToLower(m.Type) {
	case "vfat", "msdos", "fat", "fat32":
	default:
		return false, false
	}
	if !strings.HasPrefix(m.Device, "/dev/") {
		return false, false
	}
	f, err := os.Open(m.Device)
	if err != nil {
		return false, false
	}
	defer f.Close()
	boot := make([]byte, 512)
	if _, err := io.ReadFull(f, boot); err != nil {
		return false, false
	}
	bps, reserved, ok := fatGeometry(boot)
	if !ok {
		return false, false
	}
	fat := make([]byte, 8)
	if _, err := f.ReadAt(fat, int64(reserved)*int64(bps)); err != nil {
		return false, false
	}
	return fatDirtyFromFAT(fat)
}

var cardDirtyState struct {
	mu      sync.Mutex
	checked bool
	known   bool
	dirty   bool
}

// cardDirtyBoot starts the check once per start (deferStartupTask); the read
// runs off the first frame. The Storage screen shows the same state.
func cardDirtyBoot() {
	if runtime.GOOS == "windows" {
		return
	}
	go cardDirtyCheck()
}

// cardDirtyCheck reads the card's dirty bit and says so in the log.
func cardDirtyCheck() {
	dirty, known := cardDirtyRead(readMounts(), sysToolAppVolumePath())
	cardDirtyState.mu.Lock()
	cardDirtyState.checked, cardDirtyState.known, cardDirtyState.dirty = true, known, dirty
	cardDirtyState.mu.Unlock()
	if known && dirty {
		logWarn("storage", "the card was not shut down cleanly (FAT dirty flag set); check it on a PC before trusting new saves")
	}
}

// cardDirtyText is the Storage screen's line for an unclean card, "" when the
// card is clean or cannot be read.
func cardDirtyText() string {
	cardDirtyState.mu.Lock()
	defer cardDirtyState.mu.Unlock()
	if !cardDirtyState.known || !cardDirtyState.dirty {
		return ""
	}
	return "The card was not shut down cleanly — check it on a PC"
}

// storageDiskWarning is the one line the Storage header shows: the dirty card,
// the primary volume at 90%, or both.
func storageDiskWarning(rows []sysToolDiskRow) string {
	var parts []string
	if text := cardDirtyText(); text != "" {
		parts = append(parts, text)
	}
	if len(rows) > 0 {
		if warn := storageFullWarning(rows[0].vol.Total, rows[0].vol.Free); warn != "" {
			parts = append(parts, rows[0].vol.Name+" is "+warn)
		}
	}
	return strings.Join(parts, " · ")
}

// storageKindsState is the last finished by-kind count, read by the screen.
var storageKindsState struct {
	mu      sync.Mutex
	version uint64
	uses    []storageKindUse
	at      time.Time
}

// storageKindsReadNow counts every kind on a goroutine and publishes it.
func storageKindsReadNow() {
	uses := storageKindTotals(storageKindRoots())
	storageKindsState.mu.Lock()
	storageKindsState.uses = uses
	storageKindsState.at = time.Now()
	storageKindsState.version++
	storageKindsState.mu.Unlock()
}

// storageKindsSnapshot copies the last count for the screen.
func storageKindsSnapshot() ([]storageKindUse, uint64, time.Time) {
	storageKindsState.mu.Lock()
	defer storageKindsState.mu.Unlock()
	return append([]storageKindUse(nil), storageKindsState.uses...), storageKindsState.version, storageKindsState.at
}

func init() { deferStartupTask("card-dirty", cardDirtyBoot) }
