package main

// hometabs_roms.go — the Tabs Home's ROMs tab.
//
// A small, off-by-default tab with a real downloader. Get ROMs opens the
// popular-sites screen (romdl.go); Download from URL opens a picker of console
// folders, asks for a link, then downloads that ROM into the chosen folder
// under the first ROM root, with progress and error feedback.

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var romURLDownloading atomic.Bool

var (
	romDownloadMu           sync.Mutex
	romDownloadActive       bool
	romDownloadName         string
	romDownloadTargetFolder string
	romDownloadDone         int64
	romDownloadTotal        int64
	romDownloadLastPercent  int = -1
	romDownloadLastBump     time.Time
)

func homeTabsRomsItems(c *Config) []homeTabItem {
	sub := "Pick a console folder, then paste a link"
	badge := ""
	romDownloadMu.Lock()
	active := romDownloadActive
	target := romDownloadTargetFolder
	done := romDownloadDone
	total := romDownloadTotal
	name := romDownloadName
	romDownloadMu.Unlock()
	if active {
		if total > 0 {
			pct := int(done * 100 / total)
			sub = fmt.Sprintf("%s · %s · %d%%", target, name, pct)
			badge = fmt.Sprintf("%d%%", pct)
		} else {
			sub = target + " · " + name + " · downloading"
		}
	}
	return []homeTabItem{
		{
			Key:   "rom:get",
			Ref:   "",
			Title: "Get ROMs",
			Sub:   "Search popular ROM sites and download into the right console folder",
			Glyph: "download",
			Activate: func(c *Config) {
				if !IsOnline() && len(romdl.results) == 0 {
					wifiScrOpen(c)
					return
				}
				romdlOpen(c)
			},
		},
		{
			Key:      "rom:download-url",
			Ref:      "",
			Title:    "Download from URL",
			Sub:      sub,
			Glyph:    "download",
			Badge:    badge,
			Folder:   true,
			Children: romDownloadConsoleItems,
		},
	}
}

func romDownloadConsoleItems(c *Config) []homeTabItem {
	romDownloadMu.Lock()
	active := romDownloadActive
	target := romDownloadTargetFolder
	done := romDownloadDone
	total := romDownloadTotal
	romDownloadMu.Unlock()

	type entry struct {
		folder string
		name   string
	}
	list := make([]entry, 0, len(rommSystems))
	for _, rs := range rommSystems {
		folder := rs.Folder
		if folder == "" {
			folder = rs.Name
		}
		list = append(list, entry{folder: folder, name: rs.Name})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].name < list[j].name })

	out := make([]homeTabItem, 0, len(list))
	for _, e := range list {
		sub := "Paste a link to download here"
		badge := ""
		if active && e.folder == target {
			if total > 0 {
				pct := int(done * 100 / total)
				sub = fmt.Sprintf("%d%%", pct)
				badge = fmt.Sprintf("%d%%", pct)
			} else {
				sub = "downloading"
			}
		}
		folder := e.folder
		out = append(out, homeTabItem{
			Key:   "rom:dl:" + folder,
			Ref:   "",
			Title: e.name,
			Sub:   sub,
			Glyph: "download",
			Badge: badge,
			Activate: func(c *Config) {
				romDownloadMu.Lock()
				romDownloadTargetFolder = folder
				romDownloadMu.Unlock()
				vkOpenRomDownloadURL()
			},
		})
	}
	return out
}

// romConsoleFolderForURL guesses the console folder a downloaded ROM belongs
// to, from its file extension. It returns "" when it cannot tell.
func romConsoleFolderForURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	// A shared container (.zip, .7z, …) says nothing about the console, so
	// look at the path itself: a folder segment naming a console ("…/gba/…",
	// "…/PSX/game.zip") wins before the extension is even considered.
	for _, seg := range strings.Split(u.EscapedPath(), "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		// Strip a trailing extension so "gba.zip" is also recognised.
		base := seg
		if e := path.Ext(seg); e != "" {
			base = strings.TrimSuffix(seg, e)
		}
		low := strings.ToLower(base)
		if sys, ok := romSystemAliases[low]; ok {
			for _, rs := range rommSystems {
				if rs.Name == sys.Name && rs.Folder != "" {
					return rs.Folder
				}
			}
			// Systems that have no ROM-manager entry (PlayStation) still use
			// the firmware's canonical folder name, not the alias spelling.
			switch sys.Name {
			case "PlayStation":
				return "PS"
			case "PlayStation 2":
				return "PS2"
			}
			return strings.ToUpper(low)
		}
	}
	ext := strings.ToLower(path.Ext(u.Path))
	if ext == "" {
		return ""
	}
	for _, rs := range rommSystems {
		for _, e := range rs.Exts {
			if strings.EqualFold(e, ext) {
				if rs.Folder != "" {
					return rs.Folder
				}
				return rs.Name
			}
		}
	}
	if key, ok := filesROMExtSystem[ext]; ok {
		if sys, ok := romSystemAliases[key]; ok && sys.Name != "" {
			return strings.ToUpper(key)
		}
	}
	return ""
}

// romDownloadFromURL validates a URL and downloads it into the chosen (or
// guessed) console's ROM folder, reporting progress on the install bar and row.
func romDownloadFromURL(raw string) {
	raw = strings.TrimSpace(raw)
	if err := validateDownloadURL(raw); err != nil {
		ShowToast(err.Error(), ToastKindWarning)
		return
	}
	if !romURLDownloading.CompareAndSwap(false, true) {
		ShowToast("A ROM download is already running", ToastKindInfo)
		return
	}
	roots := romLibraryRoots()
	if len(roots) == 0 {
		romURLDownloading.Store(false)
		ShowToast("No ROM folder available", ToastKindWarning)
		return
	}
	destRoot := roots[0]

	romDownloadMu.Lock()
	target := romDownloadTargetFolder
	romDownloadMu.Unlock()
	if target != "" {
		destRoot = filepath.Join(destRoot, target)
	} else if console := romConsoleFolderForURL(raw); console != "" {
		destRoot = filepath.Join(destRoot, console)
	} else {
		romURLDownloading.Store(false)
		ShowToast("Pick a console folder first", ToastKindWarning)
		return
	}
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		romURLDownloading.Store(false)
		ShowToast("Could not create ROM folder", ToastKindWarning)
		return
	}
	u, _ := url.Parse(raw)
	name := path.Base(u.Path)
	if name == "" || name == "/" || name == "." {
		name = "rom.download"
	}
	name = filepath.Base(name)
	if name == "" || name == "." {
		name = "rom.download"
	}
	dest := filepath.Join(destRoot, name)
	// Avoid overwriting an existing file: pick a free name instead.
	dest = rommFreeName(dest, nil)
	name = filepath.Base(dest)
	if _, err := os.Stat(dest + ".part"); err == nil {
		ShowToast("Resuming partial download", ToastKindInfo)
	}

	romDownloadMu.Lock()
	romDownloadActive = true
	romDownloadName = name
	romDownloadDone = 0
	romDownloadTotal = 0
	romDownloadLastPercent = -1
	romDownloadLastBump = time.Now()
	romDownloadMu.Unlock()
	homeTabsTouch()
	requestFrameEvery(100)

	gen, runCtx := installBarBeginRun(name)
	go func() {
		defer romURLDownloading.Store(false)
		defer func() {
			romDownloadMu.Lock()
			romDownloadActive = false
			romDownloadName = ""
			romDownloadTargetFolder = ""
			romDownloadDone = 0
			romDownloadTotal = 0
			romDownloadMu.Unlock()
			homeTabsTouch()
		}()
		err := romDownloadURLFile(runCtx, gen, raw, dest)
		switch {
		case err == nil:
			installBarDoneRun(gen)
			tbxPost(func() { refreshGameLibrary() })
			ShowToast("ROM downloaded: "+name, ToastKindSuccess)
		case runCtx.Err() != nil:
			installBarAbortRun(gen)
		default:
			logWarn("roms", "ROM download failed: %v", err)
			installBarFailRun(gen, firstLine(err.Error()))
			ShowToast("ROM download failed: "+firstLine(err.Error()), ToastKindWarning)
		}
	}()
}

func romDownloadURLFile(parent context.Context, gen uint64, urlStr, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	installBarUpdateRun(gen, installPhaseDownload, 0, 0)
	return downloadFileWithProgressCtx(parent, urlStr, dest, func(done, total int64) {
		installBarUpdateRun(gen, installPhaseDownload, done, total)
		now := time.Now()
		romDownloadMu.Lock()
		romDownloadDone = done
		romDownloadTotal = total
		pct := 0
		if total > 0 {
			pct = int(done * 100 / total)
		}
		bump := pct != romDownloadLastPercent
		if bump {
			romDownloadLastPercent = pct
		}
		if now.Sub(romDownloadLastBump) >= 500*time.Millisecond {
			romDownloadLastBump = now
			bump = true
		}
		romDownloadMu.Unlock()
		if bump {
			homeTabsTouch()
			requestFrameEvery(100)
		}
	})
}
