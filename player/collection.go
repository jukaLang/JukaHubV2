package main

// collection.go — the Collection overview and the library list export.
//
// Both are one-press tools on the Tools hub. The overview reads the same scan
// the Games library uses (scanROMLibrary/buildGameLibrary), so it reports the
// card as it is now rather than a cached demo: games per system, cover-art
// coverage, the library's size, missing recents and save states, and the free
// space left on the first library root. The list export writes the same scan as
// a CSV next to JukaHub's data, for a spreadsheet or a bug report.

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// collectionSystemStat is one console's line in the overview.
type collectionSystemStat struct {
	Name    string
	Games   int
	WithArt int
	Bytes   int64
}

// collectionOverview is what the overview sheet shows.
type collectionOverview struct {
	Games          int
	Systems        int
	WithArt        int
	MissingArt     int
	Bytes          int64
	Recents        int
	MissingRecents int
	SaveStates     int
	OrphanStates   int
	FreeBytes      int64
	Top            []collectionSystemStat
}

// collectionOverviewBuild folds a library scan and the current recents/states
// into the overview. It is pure apart from stat calls on the scanned paths.
func collectionOverviewBuild(report romScanReport, lib gameLibraryReport,
	recents []recentGame, states []SaveStateEntry, free int64) collectionOverview {
	o := collectionOverview{FreeBytes: free, Recents: len(recents)}
	o.Games = lib.Total
	if o.Games == 0 {
		o.Games = len(report.Games)
	}
	o.Systems = len(lib.Systems)
	o.WithArt = lib.WithArt
	o.MissingArt = o.Games - o.WithArt
	if o.MissingArt < 0 {
		o.MissingArt = 0
	}

	// The library report does not carry file sizes: stat the scanned files.
	// A path that vanished between scan and overview is still counted as a
	// game (it is in the library) but adds nothing to the size.
	for _, rom := range report.Games {
		if info, err := os.Stat(rom.Path); err == nil && !info.IsDir() {
			o.Bytes += info.Size()
		}
	}

	for _, r := range recents {
		if strings.TrimSpace(r.Path) == "" || !regularFile(r.Path) {
			o.MissingRecents++
		}
	}
	o.SaveStates = len(states)
	for _, e := range states {
		if strings.TrimSpace(e.ID) == "" || !regularFile(e.ID) ||
			(strings.TrimSpace(e.GamePath) != "" && !regularFile(e.GamePath)) {
			o.OrphanStates++
		}
	}

	for _, sys := range lib.Systems {
		if len(sys.Games) == 0 {
			continue
		}
		stat := collectionSystemStat{Name: sys.Name, Games: len(sys.Games), WithArt: sys.WithArt}
		for _, game := range sys.Games {
			if info, err := os.Stat(game.Path); err == nil && !info.IsDir() {
				stat.Bytes += info.Size()
			}
		}
		o.Top = append(o.Top, stat)
	}
	sort.Slice(o.Top, func(i, j int) bool {
		if o.Top[i].Games != o.Top[j].Games {
			return o.Top[i].Games > o.Top[j].Games
		}
		return strings.ToLower(o.Top[i].Name) < strings.ToLower(o.Top[j].Name)
	})
	if len(o.Top) > 5 {
		o.Top = o.Top[:5]
	}
	return o
}

// collectionOverviewLoad reads the live library and returns the overview. The
// states come from the caller because the save-state list is owned by the main
// thread; the scan itself is safe off it.
func collectionOverviewLoad(states []SaveStateEntry) collectionOverview {
	roots := romLibraryRoots()
	report := scanROMLibrary(roots)
	// Off the render thread: an empty playtime map, so the build never reads
	// the live ledger the render thread writes (a fatal map race); the
	// overview shows no playtime.
	lib := buildGameLibraryWith(report, libraryArtworkRoot(), map[string]int64{})
	free := int64(-1)
	for _, root := range roots {
		if _, f, err := diskUsage(root); err == nil {
			free = f
			break
		}
	}
	if free < 0 {
		if dir, err := P().DataDir(); err == nil && strings.TrimSpace(dir) != "" {
			if _, f, err := diskUsage(dir); err == nil {
				free = f
			}
		}
	}
	return collectionOverviewBuild(report, lib, recentGames(), states, free)
}

// collectionOverviewReport is the sheet body.
func collectionOverviewReport(o collectionOverview) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Library\n")
	fmt.Fprintf(&b, "Games: %d across %d systems\n", o.Games, o.Systems)
	fmt.Fprintf(&b, "Cover art: %d of %d", o.WithArt, o.Games)
	if o.Games > 0 {
		fmt.Fprintf(&b, " (%d%%)", o.WithArt*100/o.Games)
	}
	b.WriteString("\n")
	if o.MissingArt > 0 {
		fmt.Fprintf(&b, "Missing covers: %d\n", o.MissingArt)
	}
	fmt.Fprintf(&b, "Library size: %s\n", formatBytes(uint64(o.Bytes)))
	if o.FreeBytes >= 0 {
		fmt.Fprintf(&b, "Free space: %s\n", formatBytes(uint64(o.FreeBytes)))
	}

	fmt.Fprintf(&b, "\n## Recently played\n")
	fmt.Fprintf(&b, "Recent games: %d", o.Recents)
	if o.MissingRecents > 0 {
		fmt.Fprintf(&b, " · %d missing from the card", o.MissingRecents)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "Save states: %d", o.SaveStates)
	if o.OrphanStates > 0 {
		fmt.Fprintf(&b, " · %d missing or orphaned", o.OrphanStates)
	}
	b.WriteString("\n")

	if len(o.Top) > 0 {
		fmt.Fprintf(&b, "\n## Biggest systems\n")
		for _, s := range o.Top {
			fmt.Fprintf(&b, "%s — %d games · %d covers · %s\n", s.Name, s.Games, s.WithArt,
				formatBytes(uint64(s.Bytes)))
		}
	}
	return b.String()
}

// collectionOverviewToken keeps an older scan from replacing a newer sheet.
var collectionOverviewToken atomic.Int64

// collectionOverviewOpen opens the overview sheet and reads the library on a
// goroutine, so a large card does not hold the menu.
func collectionOverviewOpen(config *Config) {
	// Read the states on the main thread; the scan below may run for a while.
	saveStateSyncFromDisk()
	states := append([]SaveStateEntry(nil), saveStateEntries...)
	token := "collection-overview-" + strconv.FormatInt(collectionOverviewToken.Add(1), 10)
	tbxOpenSheet(config, tbxSheetSpec{
		token:    token,
		title:    "Collection overview",
		subtitle: "Reading the library…",
		icon:     "rom",
		body:     "Scanning the games, their covers and the save states…",
		buttons: []tbxSheetButton{
			{label: "Close", primary: true},
			{label: "Open library", run: func() { openGameLibraryPanel() }},
			{label: "Artwork manager", run: func() { artManagerOpen(config) }},
			{label: "ROM manager", run: func() { rommOpen(config) }},
		},
	})
	go func() {
		o := collectionOverviewLoad(states)
		tbxPost(func() {
			tbxUpdateSheet(token, collectionOverviewReport(o), nil)
		})
	}()
}

// libraryCSVHeader is the export's first row.
var libraryCSVHeader = []string{"system", "title", "path", "cover", "has_cover", "playtime_seconds", "last_played"}

// libraryCSVBytes renders a library report as CSV. Rows follow the library's
// console order, then title, so two exports of the same card diff cleanly.
func libraryCSVBytes(lib gameLibraryReport) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(libraryCSVHeader)
	for _, sys := range lib.Systems {
		for _, game := range sys.Games {
			last := ""
			if !game.LastPlayed.IsZero() {
				last = game.LastPlayed.UTC().Format(time.RFC3339)
			}
			_ = w.Write([]string{
				sys.Name,
				game.Label(),
				game.Path,
				game.Art,
				strconv.FormatBool(game.HasArt),
				strconv.FormatInt(game.Playtime, 10),
				last,
			})
		}
	}
	w.Flush()
	return buf.Bytes()
}

// libraryExportWriteTo writes the library CSV into dir and reports the path and
// row count. A temp file plus a rename keeps a half-written export out of the
// folder.
func libraryExportWriteTo(dir string, lib gameLibraryReport) (string, int, error) {
	if strings.TrimSpace(dir) == "" {
		return "", 0, fmt.Errorf("no export folder")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", 0, err
	}
	path := filepath.Join(dir, "library.csv")
	if err := AtomicWrite(path, libraryCSVBytes(lib), 0o644); err != nil {
		return "", 0, err
	}
	return path, lib.Total, nil
}

// libraryExportOpen writes the current library list and says where it went.
func libraryExportOpen(config *Config) {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		ShowToast("Cannot find JukaHub's data folder", ToastKindError)
		return
	}
	ShowToast("Exporting the game list…", ToastKindInfo)
	// The playtime column is copied here, on the render thread: the build
	// below runs on a goroutine, and reading the live ledger there while the
	// render thread writes it ends the process (a fatal map race).
	seconds := libraryPlaytimeSnapshot()
	go func() {
		report := scanROMLibrary(romLibraryRoots())
		lib := buildGameLibraryWith(report, libraryArtworkRoot(), seconds)
		path, count, err := libraryExportWriteTo(filepath.Join(dir, "exports"), lib)
		if err != nil {
			logWarn("collection", "game list export failed: %v", err)
			tbxPost(func() { ShowToast("Could not export the game list", ToastKindError) })
			return
		}
		logInfo("collection", "exported %d games to %s", count, path)
		tbxPost(func() {
			ShowToast("Game list saved · "+filepath.Base(path)+" · "+strconv.Itoa(count)+" games", ToastKindSuccess)
		})
	}()
}
