package main

// jukalinux_files.go — Files and the Text Editor.
//
// Files is the desktop's folder browser: it walks folders, opens pictures in
// JukaHub's picture viewer, opens text in the Text Editor and starts app files.
// The focused row can be renamed, copied, cut, pasted, deleted to Trash and
// restored from Trash; multi-select and copy progress stay in JukaHub's own
// Files manager, which the toolbar button and a file's default action can
// still open.
// Every Files window and every editor is its own window, so two folders, or
// a folder and the file being edited, sit side by side.
//
// What an editor holds that is not saved yet is kept as a draft beside the
// session (jukalinux_session.go): a flat battery loses a couple of seconds of
// typing, not the document.

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// jlxFilesMaxEntries bounds one folder's list; a ROM folder can hold tens
	// of thousands of files and each one is a stat on a slow card.
	jlxFilesMaxEntries = 3000
	// jlxEditMaxBytes is the largest file the Text Editor opens.
	jlxEditMaxBytes = 512 << 10
	// jlxEditShowRunes is how much of one line the editor draws at a time: a
	// line is one texture, and a very long one would not fit the GPU's limit.
	jlxEditShowRunes = 320
)

type jlxFileEntry struct {
	name string
	dir  bool
	size int64
	mod  time.Time
}

type jlxFiles struct {
	mu      sync.Mutex
	dir     string
	entries []jlxFileEntry
	err     string
	more    bool
	// gen is bumped on every jlxFilesGo; a stale read must not overwrite.
	gen     uint64
	pending bool
	ready   bool
	// focusName is the entry to focus once the read completes; "" means the
	// first row. Set by callers (jlxFilesUp) before the read.
	focusName string
	// Rename is an inline field in the path bar: renameName starts on the
	// entry's current name, and the first keystroke replaces it, like a
	// desktop rename field with its name selected. renameTouched is true once
	// the user has started changing it.
	renameActive  bool
	renameFrom    string
	renameName    string
	renameTouched bool
	// filter narrows the list to entries whose name holds every word of it
	// (the All apps search, jukalinux_library.go). filterOn says the filter
	// field in the path bar is being edited, so typed text goes there. The
	// filter is view state, like the library's query: it is not saved, and
	// going to another folder clears it.
	filter   string
	filterOn bool
	// sortMode orders the entries: 0 by name, 1 largest first, 2 newest
	// first. Folders always come first.
	sortMode int
}

// jlxFileClipboard is the one item copied or cut in Files. It lives on the
// shell, so it survives going to another folder or closing the window.
type jlxFileClipboard struct {
	path string
	cut  bool
}

// ── Files ────────────────────────────────────────────────────────────────

// jlxOpenFiles opens a Files window on dir (the user's folder when dir is
// "").
func jlxOpenFiles(config *Config, dir string) {
	w := jlxWinOpen(jlxWinFiles, "files", "Files", "files", 720, 460, 420, 240)
	if w == nil {
		return
	}
	if dir == "" {
		dir = jlxUserHome(jlx.paths, jlxCurrentID())
	}
	w.files = &jlxFiles{}
	jlxFilesGo(w, dir)
}

// jlxFilesGo shows a folder. One that cannot be read leaves the window where
// it was and says why.
func jlxFilesGo(w *jlxWindow, dir string) bool {
	f := w.files
	if f == nil {
		return false
	}
	dir = filepath.Clean(dir)
	f.mu.Lock()
	wasRenaming := f.renameActive
	f.renameActive = false
	f.renameFrom = ""
	f.renameName = ""
	f.renameTouched = false
	if filepath.Clean(f.dir) != dir {
		// Another folder, another list: the old folder's filter would only
		// hide this one's files. A refresh of the same folder keeps it.
		f.filter = ""
		f.filterOn = false
	}
	f.gen++
	gen := f.gen
	f.pending = true
	f.ready = false
	f.dir = dir
	f.err = ""
	f.mu.Unlock()
	if wasRenaming && jlx.kb.active && jlx.kb.target == "win" {
		jlxKeyboardClose()
	}
	// Title can be set now: the folder name is known without reading it.
	w.title = "Files · " + jlxFilesName(dir)
	w.scroll = 0
	frameMarkDirty()
	// The directory read runs on its own goroutine so a slow or huge folder
	// cannot freeze the desktop's main loop. Stale results (an older gen)
	// are discarded.
	go func(w *jlxWindow, f *jlxFiles, dir string, gen uint64) {
		// The read builds its own list and touches nothing shared, so a
		// stale result can simply be dropped: it cannot overwrite the
		// newer folder's state, whichever goroutine finishes last.
		entries, more, err := jlxFilesList(f, dir)
		f.mu.Lock()
		defer f.mu.Unlock()
		if gen != f.gen {
			return
		}
		f.pending = false
		if err != nil {
			if f.dir == "" {
				f.dir = dir
			}
			f.err = err.Error()
			f.more = more
			f.ready = false
			frameMarkDirty()
			return
		}
		// Order by the sort in force now, not the one when the read began.
		jlxFilesSortEntries(entries, f.sortMode)
		f.dir = dir
		f.entries = entries
		f.more = more
		f.ready = true
		frameMarkDirty()
	}(w, f, dir, gen)
	return true
}

// jlxFilesRefresh lists again every Files window that shows dir, where it
// is: a file was just saved there.
func jlxFilesRefresh(dir string) {
	dir = filepath.Clean(dir)
	for _, w := range jlx.wins {
		if w.kind == jlxWinFiles && w.files != nil && w.files.dir == dir {
			_ = jlxFilesRead(w.files, dir)
		}
	}
	frameMarkDirty()
}

// jlxFilesList reads a folder into a fresh list, ordered by f's current
// sort, without touching f's state. The async reader in jlxFilesGo uses it
// so a stale result has nothing to clobber.
func jlxFilesList(f *jlxFiles, dir string) ([]jlxFileEntry, bool, error) {
	f.mu.Lock()
	sortMode := f.sortMode
	f.mu.Unlock()
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, err
	}
	entries := make([]jlxFileEntry, 0, min(len(list), jlxFilesMaxEntries))
	for _, item := range list {
		if len(entries) >= jlxFilesMaxEntries {
			break
		}
		entry := jlxFileEntry{name: item.Name(), dir: item.IsDir()}
		if info, err := item.Info(); err == nil {
			entry.size = info.Size()
			entry.mod = info.ModTime()
			if info.Mode()&os.ModeSymlink != 0 {
				// A link is shown as what it points at.
				if target, err := os.Stat(filepath.Join(dir, entry.name)); err == nil {
					entry.dir = target.IsDir()
					entry.size = target.Size()
				}
			}
		}
		entries = append(entries, entry)
	}
	jlxFilesSortEntries(entries, sortMode)
	return entries, len(list) > jlxFilesMaxEntries, nil
}

// jlxFilesRead lists a folder into f, folders first. It is the synchronous
// form jlxFilesRefresh uses; jlxFilesGo reads through jlxFilesList instead.
func jlxFilesRead(f *jlxFiles, dir string) error {
	entries, more, err := jlxFilesList(f, dir)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dir = dir
	f.err = ""
	f.more = more
	f.entries = entries
	return nil
}

// jlxFilesSortModes are the orders a Files window can show: by name, by
// size (largest first) and by newest first. Folders are always first, the
// way a folder browser keeps them, and a tie falls back to the name.
const (
	jlxFilesSortName = iota
	jlxFilesSortSize
	jlxFilesSortNewest
	jlxFilesSortCount
)

// jlxFilesSortEntries orders entries in place for mode.
func jlxFilesSortEntries(entries []jlxFileEntry, mode int) {
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.dir != b.dir {
			return a.dir
		}
		switch mode {
		case jlxFilesSortSize:
			if a.size != b.size {
				return a.size > b.size
			}
		case jlxFilesSortNewest:
			if !a.mod.Equal(b.mod) {
				return a.mod.After(b.mod)
			}
		}
		return strings.ToLower(a.name) < strings.ToLower(b.name)
	})
}

// jlxFilesSortLabel is the toolbar button's key for the current order: the
// word is the catalogue's, so the button reads in the interface language.
func jlxFilesSortLabel(mode int) string {
	switch mode {
	case jlxFilesSortSize:
		return "Sort by size"
	case jlxFilesSortNewest:
		return "Sort by newest"
	}
	return "Sort by name"
}

// jlxFilesFiltered is entries narrowed by filter: every word of the filter
// must appear in the entry's name, as in the All apps search. An empty
// filter keeps the whole list.
func jlxFilesFiltered(entries []jlxFileEntry, filter string) []jlxFileEntry {
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(filter)))
	if len(terms) == 0 {
		return entries
	}
	out := make([]jlxFileEntry, 0, len(entries))
	for _, e := range entries {
		name := strings.ToLower(e.name)
		matches := true
		for _, term := range terms {
			if !strings.Contains(name, term) {
				matches = false
				break
			}
		}
		if matches {
			out = append(out, e)
		}
	}
	return out
}

// jlxFilesView is what a Files window shows: its entries after the filter.
// Every row number in a Files window counts into this list, so opening a
// row, focusing one and counting the list all go through here.
func jlxFilesView(f *jlxFiles) []jlxFileEntry {
	f.mu.Lock()
	defer f.mu.Unlock()
	return jlxFilesFiltered(f.entries, f.filter)
}

// jlxFilesName is a folder's short name for a title: its last part, or the
// whole of it for a root.
func jlxFilesDir(f *jlxFiles) string {
	if f == nil {
		return ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dir
}

func jlxFilesWait(f *jlxFiles) {
	if f == nil {
		return
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		pending := f.pending
		f.mu.Unlock()
		if !pending {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func jlxFilesName(dir string) string {
	name := filepath.Base(dir)
	if name == "." || name == string(os.PathSeparator) || name == "" {
		return dir
	}
	return name
}

// jlxFilesUp goes to the parent folder, with the focus on the folder it
// came out of. It reports false at a root.
func jlxFilesUp(w *jlxWindow) bool {
	f := w.files
	if f == nil {
		return false
	}
	f.mu.Lock()
	dir := f.dir
	f.mu.Unlock()
	if dir == "" {
		return false
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return false
	}
	was := filepath.Base(dir)
	f.mu.Lock()
	f.focusName = was
	f.mu.Unlock()
	return jlxFilesGo(w, parent)
}

// jlxFilesRoot is the top of the storage a folder is on: the drive on
// Windows, the SD card on the handheld, / anywhere else.
func jlxFilesRoot(dir string) string {
	if vol := filepath.VolumeName(dir); vol != "" {
		return vol + string(os.PathSeparator)
	}
	for _, card := range []string{"/mnt/SDCARD", "/mnt/sdcard"} {
		if info, err := os.Stat(card); err == nil && info.IsDir() {
			return card
		}
	}
	return string(os.PathSeparator)
}

// jlxLooksLikeText reports whether a file's first few kilobytes read as
// text: no NUL byte in them.
func jlxLooksLikeText(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	buf := make([]byte, 4096)
	n, _ := file.Read(buf)
	return !bytes.Contains(buf[:n], []byte{0})
}

func jlxFilesOpenEntry(w *jlxWindow, config *Config, i int) {
	f := w.files
	// i counts into what is drawn: the filtered view, so opening the row
	// under the focus opens the file that is seen there.
	view := jlxFilesView(f)
	if i < 0 || i >= len(view) {
		return
	}
	entry := view[i]
	f.mu.Lock()
	dir := f.dir
	f.mu.Unlock()
	path := filepath.Join(dir, entry.name)
	// File associations: folders open in place, .jlx apps start, pictures show
	// in JukaHub's picture viewer, text opens in the editor, and
	// .flatpak/.exe/.msi files are handed to the installer (flatpak or Wine).
	// Anything else goes to JukaHub's Files manager.
	switch {
	case entry.dir:
		jlxFilesGo(w, path)
	case jlxIsAppFile(entry.name):
		app, err := jlxParseAppFile(path)
		if err != nil {
			jlxNotice("Not a "+jlxName()+" app: "+err.Error(), true)
			return
		}
		jlxLaunchApp(config, app)
	case strings.EqualFold(filepath.Ext(entry.name), ".flatpak"),
		strings.EqualFold(filepath.Ext(entry.name), ".deb"),
		strings.EqualFold(filepath.Ext(entry.name), ".exe"),
		strings.EqualFold(filepath.Ext(entry.name), ".msi"):
		jlxPkgInstallLocal(config, path)
	case isImageExtension(filepath.Ext(entry.name)):
		// A picture opens in JukaHub's picture viewer, not the Text Editor,
		// so its 512 KB limit does not refuse a camera JPEG. The JukaHub
		// window comes forward first, as it does for a dropped picture
		// (jukalinux_drop.go), so the frame drawn next shows the picture.
		jlxOpenView(config, "")
		openImageViewer(config, path)
	case entry.size > jlxEditMaxBytes:
		jlxNotice(entry.name+" is "+formatBytes(uint64(entry.size))+", too large for the Text Editor.", true)
	case jlxLooksLikeText(path):
		jlxOpenEditor(config, path)
	default:
		// The JukaHub Files manager has the other viewers and actions, so an
		// audio file, video or document goes to its window.
		jlxOpenView(config, "FileExplorer")
	}
}

// jlxFilesNewFolder makes a folder in the window's folder and puts the focus
// on it. The first is "New folder"; the next is "New folder 2", so a press
// never fails only because the obvious name is taken. The new row can then
// be renamed from its Actions menu or with F2 like any other.
func jlxFilesNewFolder(w *jlxWindow) {
	f := w.files
	if f == nil || f.dir == "" {
		return
	}
	base := uiT("New folder")
	name := ""
	for n := 1; n <= 999; n++ {
		candidate := base
		if n > 1 {
			candidate = base + " " + strconv.Itoa(n)
		}
		path := filepath.Join(f.dir, candidate)
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			jlxNotice("Cannot make a folder here: "+err.Error(), true)
			return
		}
		if err := os.Mkdir(path, 0o755); err != nil {
			jlxNotice("Cannot make a folder here: "+err.Error(), true)
			return
		}
		name = candidate
		break
	}
	if name == "" {
		jlxNotice("Could not find a free folder name.", true)
		return
	}
	f.mu.Lock()
	f.focusName = name
	f.mu.Unlock()
	_ = jlxFilesGo(w, f.dir)
	jlxNotice("Created "+name, false)
	PlaySuccessSound()
}

func jlxFileIcon(entry jlxFileEntry) string {
	if entry.dir {
		return "folder"
	}
	if jlxIsAppFile(entry.name) {
		return "apps"
	}
	switch strings.ToLower(filepath.Ext(entry.name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp":
		return "image"
	case ".mp3", ".ogg", ".flac", ".wav", ".m4a", ".opus":
		return "music"
	case ".mp4", ".mkv", ".webm", ".avi", ".mov":
		return "video"
	case ".pdf":
		return "pdf"
	case ".zip", ".7z", ".tar", ".gz", ".xz", ".rar":
		return "packages"
	case ".flatpak":
		return "packages"
	case ".exe", ".msi":
		return "apps"
	}
	return "text"
}

func jlxFilesKey(w *jlxWindow, e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || w == nil || w.files == nil {
		return false
	}
	f := w.files
	f.mu.Lock()
	renaming := f.renameActive
	f.mu.Unlock()
	ctrl := e.Keysym.Mod&sdl.KMOD_CTRL != 0
	if renaming {
		switch e.Keysym.Sym {
		case sdl.K_ESCAPE:
			jlxFilesCancelRename(w)
			return true
		case sdl.K_RETURN, sdl.K_KP_ENTER:
			jlxFilesCommitRename(w)
			return true
		case sdl.K_BACKSPACE:
			jlxFilesBackspace(w)
			return true
		}
		return false
	}
	// The filter field owns its keys while it is up, as a rename does: Esc
	// clears it (and the whole list is back), Enter opens the first match,
	// Backspace shortens the filter instead of going up a folder. Gated on
	// filterOn, not the focus, so Esc still clears while the on-screen
	// keyboard holds the highlight on one of its keys.
	f.mu.Lock()
	filterOn := f.filterOn
	f.mu.Unlock()
	if filterOn {
		switch e.Keysym.Sym {
		case sdl.K_ESCAPE:
			jlxFilesClearFilter(w, false)
			return true
		case sdl.K_RETURN, sdl.K_KP_ENTER:
			jlxFilesFilterEnter(w, config)
			return true
		case sdl.K_BACKSPACE:
			jlxFilesBackspace(w)
			return true
		}
	}
	switch e.Keysym.Sym {
	case sdl.K_f:
		if ctrl {
			jlxFilesFocusFilter(w)
			return true
		}
		return false
	case sdl.K_UP:
		return jlxListStep(w, -1)
	case sdl.K_DOWN:
		return jlxListStep(w, 1)
	case sdl.K_PAGEUP:
		return jlxListPage(w, -1)
	case sdl.K_PAGEDOWN:
		return jlxListPage(w, 1)
	case sdl.K_BACKSPACE:
		jlxFilesUp(w)
		return true
	case sdl.K_SPACE:
		// While the filter is up a space belongs to its text.
		if entry, ok := jlxFilesFocusedEntry(w); ok && !filterOn {
			jlxQuickLookOpen(w, entry)
			return true
		}
		return false
	case sdl.K_F2:
		if entry, ok := jlxFilesFocusedEntry(w); ok {
			jlxFilesBeginRename(w, entry)
			return true
		}
	case sdl.K_DELETE:
		if entry, ok := jlxFilesFocusedEntry(w); ok {
			jlxFilesDeleteEntry(w, entry)
			return true
		}
	case sdl.K_c, sdl.K_x, sdl.K_v:
		if !ctrl {
			return false
		}
		switch e.Keysym.Sym {
		case sdl.K_c:
			if entry, ok := jlxFilesFocusedEntry(w); ok {
				jlxFilesCopyEntry(w, entry, false)
			}
		case sdl.K_x:
			if entry, ok := jlxFilesFocusedEntry(w); ok {
				jlxFilesCopyEntry(w, entry, true)
			}
		case sdl.K_v:
			jlxFilesPaste(w)
		}
		return true
	case sdl.K_F5:
		f.mu.Lock()
		dir := f.dir
		f.mu.Unlock()
		jlxFilesGo(w, dir)
		return true
	}
	return false
}

// ── Files: item actions ─────────────────────────────────────────────────

// jlxFilesFocusedEntry is the row the focus is on in a Files window.
func jlxFilesFocusedEntry(w *jlxWindow) (jlxFileEntry, bool) {
	if w == nil || w.files == nil || !strings.HasPrefix(jlx.focusID, jlxWinPrefix(w)) {
		return jlxFileEntry{}, false
	}
	return jlxFilesEntryAtRowID(w, jlx.focusID)
}

// jlxFilesEntryAtRowID is the entry of one of a Files window's "row:<n>"
// hits: the row the focus is on, or the row under the pointer.
func jlxFilesEntryAtRowID(w *jlxWindow, id string) (jlxFileEntry, bool) {
	if w == nil || w.files == nil || jlxHitWinID(id) != w.id {
		return jlxFileEntry{}, false
	}
	name := jlxHitName(id)
	if !strings.HasPrefix(name, "row:") {
		return jlxFileEntry{}, false
	}
	idx, err := strconv.Atoi(strings.TrimPrefix(name, "row:"))
	if err != nil {
		return jlxFileEntry{}, false
	}
	// A row number counts into what is drawn: the filtered view.
	view := jlxFilesView(w.files)
	if idx < 0 || idx >= len(view) {
		return jlxFileEntry{}, false
	}
	return view[idx], true
}

// jlxFilesFocusName puts the focus on a row and scrolls it into view without
// a sound, for when an action has just finished.
func jlxFilesFocusName(w *jlxWindow, name string) bool {
	if w == nil || w.files == nil {
		return false
	}
	f := w.files
	idx := -1
	for i, e := range jlxFilesView(f) {
		if e.name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	if w.rows > 0 {
		if idx < int(w.scroll) {
			w.scroll = int32(idx)
		} else if idx >= int(w.scroll)+w.rows {
			w.scroll = int32(idx - w.rows + 1)
		}
	}
	jlx.focusID = jlxWinID(w, "row:"+strconv.Itoa(idx))
	jlx.navFocus = true
	frameMarkDirty()
	return true
}

// jlxFilesCopyEntry puts one entry on the desktop's file clipboard. A cut
// entry moves on Paste; a copied one stays where it is.
func jlxFilesCopyEntry(w *jlxWindow, entry jlxFileEntry, cut bool) {
	if w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	dir := f.dir
	f.mu.Unlock()
	path := filepath.Join(dir, entry.name)
	if _, err := os.Lstat(path); err != nil {
		jlxNotice("Cannot find "+entry.name+".", true)
		return
	}
	jlx.fileClip = jlxFileClipboard{path: path, cut: cut}
	if cut {
		jlxNotice(uiT("Cut")+": "+entry.name, false)
	} else {
		jlxNotice(uiT("Copied to clipboard")+": "+entry.name, false)
	}
	frameMarkDirty()
}

// jlxUniqueName is a free name in dir: name itself while it is free, then
// "name 2", "name 3", and so on, keeping a file's extension at the end.
func jlxUniqueName(dir, name string, isDir bool) string {
	if _, err := os.Lstat(filepath.Join(dir, name)); os.IsNotExist(err) {
		return name
	}
	stem, ext := name, ""
	if !isDir {
		if e := filepath.Ext(name); e != "" && e != name {
			ext = e
			stem = strings.TrimSuffix(name, e)
		}
	}
	for n := 2; n < 1000; n++ {
		cand := fmt.Sprintf("%s %d%s", stem, n, ext)
		if _, err := os.Lstat(filepath.Join(dir, cand)); os.IsNotExist(err) {
			return cand
		}
	}
	return fmt.Sprintf("%s %d%s", stem, time.Now().UnixNano(), ext)
}

// jlxPathWithin reports whether child is parent itself or inside it.
func jlxPathWithin(parent, child string) bool {
	p, err := filepath.Abs(parent)
	if err != nil {
		return false
	}
	c, err := filepath.Abs(child)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(p, c)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel))
}

// jlxCopyPath copies a file, a symlink or a whole folder to a destination
// that does not exist yet.
func jlxCopyPath(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	mode := info.Mode()
	switch {
	case mode&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	case mode.IsDir():
		if err := os.Mkdir(dst, mode.Perm()|0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := jlxCopyPath(filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name())); err != nil {
				return err
			}
		}
		return os.Chmod(dst, mode.Perm()|0o700)
	case mode.IsRegular():
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode.Perm())
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		if copyErr != nil {
			_ = os.Remove(dst)
			return copyErr
		}
		if closeErr != nil {
			_ = os.Remove(dst)
			return closeErr
		}
		return os.Chmod(dst, mode.Perm())
	default:
		return fmt.Errorf("unsupported file type")
	}
}

// jlxMovePath moves an item, falling back to copy and remove when a rename
// crosses volumes.
func jlxMovePath(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// A destination that was there before is not ours to clean up when the
	// copy fails: the copy stops at it (O_EXCL / Mkdir) and RemoveAll(dst) used
	// to take the person's existing item with it.
	_, wasThere := os.Lstat(dst) // nil: it was there
	if err := jlxCopyPath(src, dst); err != nil {
		if wasThere != nil {
			_ = os.RemoveAll(dst)
		}
		return err
	}
	return os.RemoveAll(src)
}

// jlxFilesPathsChanged keeps the clipboard and any open editor pointing at
// the file's new path after a rename or move. An empty newPath means the item
// was deleted, so only the clipboard is cleared.
func jlxFilesPathsChanged(oldPath, newPath string, moveEditors bool) {
	cleanOld := filepath.Clean(oldPath)
	if jlx.fileClip.path != "" && filepath.Clean(jlx.fileClip.path) == cleanOld {
		if newPath == "" {
			jlx.fileClip = jlxFileClipboard{}
		} else {
			jlx.fileClip.path = newPath
		}
	}
	if !moveEditors || newPath == "" {
		return
	}
	for _, w := range jlx.wins {
		if w.kind == jlxWinEdit && w.edit != nil && w.edit.path != "" && filepath.Clean(w.edit.path) == cleanOld {
			w.edit.path = newPath
			w.title = filepath.Base(newPath)
		}
	}
}

// jlxFilesPaste copies or moves the clipboard item into the window's folder.
func jlxFilesPaste(w *jlxWindow) {
	if w == nil || w.files == nil {
		return
	}
	clip := jlx.fileClip
	if clip.path == "" {
		jlxNotice("Nothing to paste.", false)
		return
	}
	info, err := os.Lstat(clip.path)
	if err != nil {
		jlx.fileClip = jlxFileClipboard{}
		jlxNotice("Cannot paste: the item is gone.", true)
		return
	}
	f := w.files
	f.mu.Lock()
	dir := f.dir
	f.mu.Unlock()
	if dir == "" {
		return
	}
	srcName := filepath.Base(clip.path)
	srcDir := filepath.Dir(clip.path)
	if !clip.cut {
		dstName := jlxUniqueName(dir, srcName, info.IsDir())
		dst := filepath.Join(dir, dstName)
		if info.IsDir() && jlxPathWithin(clip.path, dst) {
			jlxNotice("Cannot copy a folder into itself.", true)
			return
		}
		if err := jlxCopyPath(clip.path, dst); err != nil {
			_ = os.RemoveAll(dst)
			jlxNotice("Could not copy "+srcName+": "+err.Error(), true)
			return
		}
		f.mu.Lock()
		f.focusName = dstName
		f.mu.Unlock()
		jlxFilesRefresh(dir)
		_ = jlxFilesGo(w, dir)
		jlxNotice("Copied "+srcName+" to "+dstName, false)
		PlaySuccessSound()
		return
	}
	if filepath.Clean(srcDir) == filepath.Clean(dir) {
		jlxNotice("That item is already in this folder.", false)
		return
	}
	dst := filepath.Join(dir, srcName)
	if _, err := os.Lstat(dst); err == nil {
		jlxNotice(srcName+" already exists here.", true)
		return
	}
	if info.IsDir() && jlxPathWithin(clip.path, dst) {
		jlxNotice("Cannot move a folder into itself.", true)
		return
	}
	if err := jlxMovePath(clip.path, dst); err != nil {
		jlxNotice("Could not move "+srcName+": "+err.Error(), true)
		return
	}
	jlxFilesPathsChanged(clip.path, dst, true)
	jlx.fileClip = jlxFileClipboard{}
	jlxFilesRefresh(srcDir)
	f.mu.Lock()
	f.focusName = srcName
	f.mu.Unlock()
	_ = jlxFilesGo(w, dir)
	jlxNotice("Moved "+srcName, false)
	PlaySuccessSound()
}

// jlxFilesTrash moves an item into the signed-in user's Trash folder and
// writes its freedesktop .trashinfo record so a restore can find where it
// came from.
func jlxFilesTrash(path string) (string, error) {
	home := jlxUserHome(jlx.paths, jlxCurrentID())
	if home == "" {
		return "", fmt.Errorf("no user folder")
	}
	root := filepath.Join(home, ".local", "share", "Trash")
	filesDir := filepath.Join(root, "files")
	infoDir := filepath.Join(root, "info")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return "", err
	}
	if err := os.MkdirAll(infoDir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Base(path)
	name := base
	for n := 2; n < 1000; n++ {
		collides := false
		if _, err := os.Lstat(filepath.Join(filesDir, name)); err == nil {
			collides = true
		}
		if _, err := os.Lstat(filepath.Join(infoDir, name+".trashinfo")); err == nil {
			collides = true
		}
		if !collides {
			break
		}
		name = fmt.Sprintf("%s.%d", base, n)
	}
	target := filepath.Join(filesDir, name)
	infoPath := filepath.Join(infoDir, name+".trashinfo")
	record := "[Trash Info]\nPath=" + url.PathEscape(path) + "\nDeletionDate=" + time.Now().Format("2006-01-02T15:04:05") + "\n"
	if err := os.WriteFile(infoPath, []byte(record), 0o600); err != nil {
		return "", err
	}
	if err := jlxMovePath(path, target); err != nil {
		_ = os.Remove(infoPath)
		return "", err
	}
	return target, nil
}

func jlxFilesDeleteEntry(w *jlxWindow, entry jlxFileEntry) {
	if w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	dir := f.dir
	f.mu.Unlock()
	path := filepath.Join(dir, entry.name)
	if _, err := jlxFilesTrash(path); err != nil {
		jlxNotice("Could not delete "+entry.name+": "+err.Error(), true)
		return
	}
	jlxFilesPathsChanged(path, "", false)
	f.mu.Lock()
	f.focusName = ""
	f.mu.Unlock()
	_ = jlxFilesGo(w, dir)
	jlxNotice("Moved "+entry.name+" to Trash", false)
	PlaySuccessSound()
}

func jlxFilesValidName(name string) bool {
	if name == "" || strings.TrimSpace(name) == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return false
	}
	if runtime.GOOS == "windows" {
		if strings.ContainsAny(name, `<>:"|?*`) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
			return false
		}
	}
	return len(name) <= 255
}

func jlxFilesBeginRename(w *jlxWindow, entry jlxFileEntry) {
	if w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	f.renameActive = true
	f.renameFrom = entry.name
	f.renameName = entry.name
	f.renameTouched = false
	// One field at a time owns the typing.
	f.filterOn = false
	f.mu.Unlock()
	jlx.focusID = jlxWinID(w, "rename")
	if !hintsUseKeyboard() {
		jlxKeyboardOpen("win")
	}
	frameMarkDirty()
}

func jlxFilesText(w *jlxWindow, text string) {
	if w == nil || w.files == nil || text == "" {
		return
	}
	f := w.files
	f.mu.Lock()
	if f.renameActive {
		if !f.renameTouched {
			f.renameName = ""
			f.renameTouched = true
		}
		if len([]rune(f.renameName))+len([]rune(text)) <= 255 {
			f.renameName += text
		}
		f.mu.Unlock()
		jlx.focusID = jlxWinID(w, "rename")
		frameMarkDirty()
		return
	}
	if !f.filterOn {
		f.mu.Unlock()
		return
	}
	// The filter field takes typed text like the library's search does.
	if len([]rune(f.filter))+len([]rune(text)) > 64 {
		f.mu.Unlock()
		return
	}
	f.filter += text
	f.mu.Unlock()
	w.scroll = 0
	jlx.focusID = jlxWinID(w, "filter")
	frameMarkDirty()
}

func jlxFilesBackspace(w *jlxWindow) {
	if w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	if f.renameActive {
		if !f.renameTouched {
			f.renameName = ""
			f.renameTouched = true
		} else {
			f.renameName = jlxDropLastRune(f.renameName)
		}
		f.mu.Unlock()
		jlx.focusID = jlxWinID(w, "rename")
		frameMarkDirty()
		return
	}
	if !f.filterOn {
		f.mu.Unlock()
		return
	}
	f.filter = jlxDropLastRune(f.filter)
	f.mu.Unlock()
	w.scroll = 0
	jlx.focusID = jlxWinID(w, "filter")
	frameMarkDirty()
}

// jlxFilesFocusFilter puts the typing on the filter field: the path bar
// becomes the field, a pad gets the on-screen keyboard, and a rename in
// progress is given up (one field owns the typing at a time).
func jlxFilesFocusFilter(w *jlxWindow) {
	if w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	wasRenaming := f.renameActive
	f.renameActive = false
	f.renameFrom = ""
	f.renameName = ""
	f.renameTouched = false
	f.filterOn = true
	f.mu.Unlock()
	_ = wasRenaming
	jlx.focusID = jlxWinID(w, "filter")
	if !hintsUseKeyboard() {
		jlxKeyboardOpen("win")
	}
	frameMarkDirty()
}

// jlxFilesClearFilter empties the filter. With toField the field stays up
// for the next word (the field's clear cross); without it the field closes,
// the keyboard goes, and the focus lands on the list's first row.
func jlxFilesClearFilter(w *jlxWindow, toField bool) {
	if w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	f.filter = ""
	if !toField {
		f.filterOn = false
	}
	f.mu.Unlock()
	w.scroll = 0
	if toField {
		jlx.focusID = jlxWinID(w, "filter")
	} else {
		if jlx.kb.active && jlx.kb.target == "win" {
			jlxKeyboardClose()
		}
		if view := jlxFilesView(f); len(view) > 0 && jlx.activeWin == w.id {
			jlx.focusID = jlxWinID(w, "row:0")
		} else {
			jlxSetFocusDefault()
		}
	}
	frameMarkDirty()
}

// jlxFilesFilterEnter is Enter on the filter field: the first match opens,
// the way the library's search opens its first app. With no match it does
// nothing, so Enter never surprises.
func jlxFilesFilterEnter(w *jlxWindow, config *Config) {
	if w == nil || w.files == nil {
		return
	}
	if len(jlxFilesView(w.files)) == 0 {
		return
	}
	if jlx.kb.active && jlx.kb.target == "win" {
		jlxKeyboardClose()
	}
	jlxFilesOpenEntry(w, config, 0)
}

// jlxFilesEnter is Enter from the on-screen keyboard in a Files window: a
// rename commits, the filter otherwise opens its first match.
func jlxFilesEnter(w *jlxWindow, config *Config) {
	if w == nil || w.files == nil {
		return
	}
	w.files.mu.Lock()
	renaming := w.files.renameActive
	w.files.mu.Unlock()
	if renaming {
		jlxFilesCommitRename(w)
		return
	}
	jlxFilesFilterEnter(w, config)
}

// jlxFilesCycleSort moves the window to the next order (name, size,
// newest) and says so. The focused row keeps its file: its name is
// remembered across the re-sort and focused again in the new order.
func jlxFilesCycleSort(w *jlxWindow) {
	if w == nil || w.files == nil {
		return
	}
	focused := ""
	if entry, ok := jlxFilesFocusedEntry(w); ok {
		focused = entry.name
	}
	f := w.files
	f.mu.Lock()
	f.sortMode = (f.sortMode + 1) % jlxFilesSortCount
	jlxFilesSortEntries(f.entries, f.sortMode)
	mode := f.sortMode
	f.mu.Unlock()
	if focused != "" {
		jlxFilesFocusName(w, focused)
	}
	switch mode {
	case jlxFilesSortSize:
		jlxNotice(uiT("Sorted by size"), false)
	case jlxFilesSortNewest:
		jlxNotice(uiT("Sorted by newest"), false)
	default:
		jlxNotice(uiT("Sorted by name"), false)
	}
	frameMarkDirty()
}

func jlxFilesCancelRename(w *jlxWindow) {
	if w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	was := f.renameActive
	from := f.renameFrom
	f.renameActive = false
	f.renameFrom = ""
	f.renameName = ""
	f.renameTouched = false
	f.mu.Unlock()
	if !was {
		return
	}
	if jlx.kb.active && jlx.kb.target == "win" {
		jlxKeyboardClose()
	}
	if !jlxFilesFocusName(w, from) {
		jlxSetFocusDefault()
	}
	frameMarkDirty()
}

func jlxFilesCommitRename(w *jlxWindow) {
	if w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	if !f.renameActive {
		f.mu.Unlock()
		return
	}
	from, name, dir := f.renameFrom, f.renameName, f.dir
	f.mu.Unlock()
	if name == from {
		jlxFilesCancelRename(w)
		return
	}
	if strings.TrimSpace(name) == "" {
		jlxNotice("A name cannot be empty.", true)
		jlx.focusID = jlxWinID(w, "rename")
		return
	}
	if !jlxFilesValidName(name) {
		jlxNotice("That name cannot be used.", true)
		jlx.focusID = jlxWinID(w, "rename")
		return
	}
	src := filepath.Join(dir, from)
	dst := filepath.Join(dir, name)
	oldInfo, err := os.Lstat(src)
	if err != nil {
		jlxFilesCancelRename(w)
		jlxNotice("Cannot rename: the item is gone.", true)
		return
	}
	if newInfo, err := os.Lstat(dst); err == nil && !os.SameFile(oldInfo, newInfo) {
		jlxNotice(name+" already exists here.", true)
		jlx.focusID = jlxWinID(w, "rename")
		return
	}
	if err := os.Rename(src, dst); err != nil {
		jlxNotice("Could not rename: "+err.Error(), true)
		return
	}
	f.mu.Lock()
	f.renameActive = false
	f.renameFrom = ""
	f.renameName = ""
	f.renameTouched = false
	f.focusName = name
	f.mu.Unlock()
	if jlx.kb.active && jlx.kb.target == "win" {
		jlxKeyboardClose()
	}
	jlxFilesPathsChanged(src, dst, true)
	_ = jlxFilesGo(w, dir)
	jlxNotice("Renamed to "+name, false)
	PlaySuccessSound()
}

// jlxFilesTrashRecord reads an item's freedesktop .trashinfo record in the
// signed-in user's Trash and returns its original path.
func jlxFilesTrashRecord(path string) (string, string, bool) {
	home := jlxUserHome(jlx.paths, jlxCurrentID())
	if home == "" {
		return "", "", false
	}
	root := filepath.Join(home, ".local", "share", "Trash")
	if filepath.Clean(filepath.Dir(path)) != filepath.Clean(filepath.Join(root, "files")) {
		return "", "", false
	}
	infoPath := filepath.Join(root, "info", filepath.Base(path)+".trashinfo")
	data, err := os.ReadFile(infoPath)
	if err != nil {
		return "", "", false
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Path=") {
			continue
		}
		orig, err := url.PathUnescape(strings.TrimPrefix(line, "Path="))
		if err != nil || orig == "" {
			return "", "", false
		}
		return orig, infoPath, true
	}
	return "", "", false
}

// jlxFilesRestoreEntry puts an item from Trash back where it came from. A
// file that is already at that path is never overwritten.
func jlxFilesRestoreEntry(w *jlxWindow, entry jlxFileEntry) {
	if w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	dir := f.dir
	f.mu.Unlock()
	path := filepath.Join(dir, entry.name)
	orig, infoPath, ok := jlxFilesTrashRecord(path)
	if !ok {
		jlxNotice("Cannot restore "+entry.name+": its Trash record is missing or unreadable.", true)
		return
	}
	if _, err := os.Lstat(orig); err == nil {
		jlxNotice(filepath.Base(orig)+" already exists there; move it first.", true)
		return
	}
	if err := os.MkdirAll(filepath.Dir(orig), 0o755); err != nil {
		jlxNotice("Could not restore "+entry.name+": "+err.Error(), true)
		return
	}
	if err := jlxMovePath(path, orig); err != nil {
		jlxNotice("Could not restore "+entry.name+": "+err.Error(), true)
		return
	}
	_ = os.Remove(infoPath)
	jlxFilesPathsChanged(path, orig, true)
	jlxFilesRefresh(filepath.Dir(orig))
	f.mu.Lock()
	f.focusName = ""
	f.mu.Unlock()
	_ = jlxFilesGo(w, dir)
	jlxNotice("Restored "+entry.name, false)
	PlaySuccessSound()
}

// jlxFilesMenu is the focused entry's own menu, opened from the window
// menu's Actions row. The window menu stays short enough for a handheld.
func jlxFilesMenu(w *jlxWindow, entry jlxFileEntry, x, y int32) {
	if w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	dir := f.dir
	f.mu.Unlock()
	var items []jlxMenuItem
	if _, _, ok := jlxFilesTrashRecord(filepath.Join(dir, entry.name)); ok {
		items = append(items, jlxMenuItem{label: "Restore", icon: "refresh", act: func(*Config) { jlxFilesRestoreEntry(w, entry) }})
	}
	items = append(items,
		jlxMenuItem{label: "Rename", icon: "rename", key: "F2", act: func(*Config) { jlxFilesBeginRename(w, entry) }},
		jlxMenuItem{label: "Copy", icon: "copy", key: "Ctrl+C", act: func(*Config) { jlxFilesCopyEntry(w, entry, false) }},
		jlxMenuItem{label: "Cut", icon: "minus", key: "Ctrl+X", act: func(*Config) { jlxFilesCopyEntry(w, entry, true) }},
	)
	if jlx.fileClip.path != "" {
		items = append(items, jlxMenuItem{label: "Paste", icon: "paste", key: "Ctrl+V", act: func(*Config) { jlxFilesPaste(w) }})
	}
	items = append(items, jlxMenuItem{label: "Delete", icon: "trash", key: "Delete", act: func(*Config) { jlxFilesDeleteEntry(w, entry) }})
	jlxMenuOpen(entry.name, x, y, items)
}

// jlxTailRaw is jlxTruncateRaw from the other end: a path's last folders are
// the ones worth reading.
func jlxTailRaw(config *Config, font, text string, maxW int32) string {
	if jlxTextWidthRaw(config, font, text) <= maxW {
		return text
	}
	runes := []rune(text)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi) / 2
		if jlxTextWidthRaw(config, font, "…"+string(runes[mid:])) <= maxW {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return "…" + string(runes[lo:])
}

func jlxDrawFiles(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	f := w.files
	// Apply a finished background read on the main thread: set the focus the
	// caller asked for, then drop the ready flag so it happens once.
	f.mu.Lock()
	dir := f.dir
	snap := append([]jlxFileEntry(nil), f.entries...)
	errStr := f.err
	more := f.more
	renameActive := f.renameActive
	renameName := f.renameName
	filter := f.filter
	filterOn := f.filterOn
	sortMode := f.sortMode
	wasReady := f.ready
	readyName := f.focusName
	if f.ready {
		f.focusName = ""
		f.ready = false
	}
	f.mu.Unlock()
	// What is drawn is the filtered view; row numbers count into it.
	entries := jlxFilesFiltered(snap, filter)
	if wasReady {
		if readyName != "" {
			for i, e := range entries {
				if e.name == readyName {
					w.scroll = int32(i)
					if jlx.activeWin == w.id {
						jlx.focusID = jlxWinID(w, "row:"+strconv.Itoa(i))
					}
					break
				}
			}
		} else if jlx.activeWin == w.id && len(entries) > 0 {
			jlx.focusID = jlxWinID(w, "row:0")
		}
	}
	// Toolbar. Its buttons are as wide as their words, and take a second row
	// when the window is too narrow for one.
	bx, by := body.X+m.pad, body.Y+m.pad
	button := func(name, label string, act func(*Config)) {
		width := jlxWinButtonW(config, label)
		if bx+width > body.X+body.W-m.pad && bx > body.X+m.pad {
			bx = body.X + m.pad
			by += m.btnH + m.gap
		}
		jlxWinButton(r, config, L, jlxWinID(w, name), sdl.Rect{X: bx, Y: by, W: width, H: m.btnH}, label, false, act)
		bx += width + m.gap
	}
	button("up", "Up", func(*Config) { jlxFilesUp(w) })
	button("home", "Home", func(*Config) { jlxFilesGo(w, jlxUserHome(jlx.paths, jlxCurrentID())) })
	button("root", "Device", func(*Config) { jlxFilesGo(w, jlxFilesRoot(jlxFilesDir(f))) })
	button("filterbtn", "Filter", func(*Config) { jlxFilesFocusFilter(w) })
	button("sort", jlxFilesSortLabel(sortMode), func(*Config) { jlxFilesCycleSort(w) })
	button("term", "Terminal here", func(c *Config) { jlxOpenTerminal(c, jlxFilesDir(f)) })
	button("folder", "New folder", func(c *Config) { jlxFilesNewFolder(w) })
	button("new", "New file", func(c *Config) { jlxOpenEditorIn(c, f.dir) })
	button("full", "Open with JukaHub", func(c *Config) { jlxOpenView(c, "FileExplorer") })

	// Where we are, or the rename field while an entry is being renamed.
	lhCap := m.lineH[jlxRoleCaption]
	bar := sdl.Rect{X: body.X + m.pad, Y: by + m.btnH + m.gap, W: body.W - 2*m.pad, H: lhCap + m.pad}
	if renameActive {
		renameID := jlxWinID(w, "rename")
		border := L.border
		if jlx.focusID == renameID || (jlx.kb.active && jlx.kb.target == "win" && jlxActiveWindow() == w) {
			border = L.accent
		}
		jlxPanel(r, bar, jlxS(7), L.surface2, border)
		label, ink := renameName, L.ink
		if label == "" {
			label, ink = uiT("New name"), L.muted
		}
		jlxTextRaw(r, config, "body", jlxTailRaw(config, "body", label, bar.W-2*m.pad), ink, bar.X+m.pad, jlxMidY(bar.Y, bar.H, "body"))
		jlxAddHit(renameID, bar, true, func(*Config) {
			jlx.focusID = renameID
			jlxKeyboardOpen("win")
		})
	} else if filterOn || filter != "" {
		// The filter field takes the path bar's place while it is up: the
		// search icon, the words typed, how much of the folder they leave
		// and a cross to clear them. Pressing it puts the typing there.
		filterID := jlxWinID(w, "filter")
		border := L.border
		if jlx.focusID == filterID || (jlx.kb.active && jlx.kb.target == "win" && jlxActiveWindow() == w) {
			border = L.accent
		}
		jlxPanel(r, bar, jlxS(7), L.surface2, border)
		icon := m.icon
		iconDraw(r, "search", sdl.Rect{X: bar.X + m.pad, Y: bar.Y + (bar.H-icon)/2, W: icon, H: icon}, L.muted)
		tx := bar.X + m.pad + icon + m.gap
		clearRoom := int32(0)
		if filter != "" {
			clearRoom = icon + m.gap
		}
		count := ""
		countW := int32(0)
		if filter != "" {
			count = strconv.Itoa(len(entries)) + "/" + strconv.Itoa(len(snap))
			countW = jlxTextWidthRaw(config, "caption", count) + m.gap
		}
		room := bar.X + bar.W - m.pad - clearRoom - countW - tx
		if room < 0 {
			room = 0
		}
		label, ink := filter, L.ink
		if label == "" {
			label, ink = uiT("Filter this folder"), L.muted
		}
		jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", label, room), ink, tx, jlxMidY(bar.Y, bar.H, "body"))
		if count != "" {
			jlxRightText(r, config, "caption", count, L.muted, bar.X+bar.W-m.pad-clearRoom, jlxMidY(bar.Y, bar.H, "caption"))
		}
		jlxAddHit(filterID, bar, true, func(*Config) {
			jlxFilesFocusFilter(w)
		})
		if filter != "" {
			clear := sdl.Rect{X: bar.X + bar.W - m.pad - icon, Y: bar.Y + (bar.H-icon)/2, W: icon, H: icon}
			iconDraw(r, "close", clear, L.muted)
			jlxAddHit(jlxWinID(w, "filter:clear"), sdl.Rect{X: clear.X - m.gap/2, Y: bar.Y, W: clear.W + m.gap, H: bar.H}, true, func(*Config) {
				jlxFilesClearFilter(w, true)
			})
		}
	} else {
		jlxPanel(r, bar, jlxS(7), L.surface2, sdl.Color{})
		where := dir
		if more {
			// A cut list says so: a missing file must not look deleted.
			where += "   (" + uiT("the first") + " " + strconv.Itoa(jlxFilesMaxEntries) + ")"
		}
		jlxTextRaw(r, config, "caption", jlxTailRaw(config, "caption", where, bar.W-2*m.pad), L.muted, bar.X+m.pad, jlxMidY(bar.Y, bar.H, "caption"))
	}

	top := bar.Y + bar.H + m.gap
	list := sdl.Rect{X: body.X + m.pad, Y: top, W: body.W - 2*m.pad, H: body.Y + body.H - m.pad - top}
	if errStr != "" || len(entries) == 0 {
		w.rows = 0
		switch {
		case errStr != "":
			jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", errStr, list.W-2*m.pad), L.muted, list.X+m.pad, list.Y+m.pad)
		case len(snap) > 0:
			// The folder has files; the filter hides them all. A pad should
			// not have to reach the field, then the keyboard's delete key,
			// to get its list back: one button clears the filter.
			jlxText(r, config, "label", jlxTruncate(config, "label", "No file matches", list.W-2*m.pad), L.muted, list.X+m.pad, list.Y+m.pad)
			jlxWrappedText(r, config, "caption", "Try another name, or clear the filter.", L.muted, list.X+m.pad, list.Y+m.pad+m.lineH[jlxRoleLabel]+m.gap, list.W-2*m.pad, 3)
			label := "Clear the filter"
			btnW := jlxWinButtonW(config, label)
			if btnW > list.W-2*m.pad {
				btnW = list.W - 2*m.pad
			}
			by := list.Y + m.pad + m.lineH[jlxRoleLabel] + m.gap + m.lineH[jlxRoleCaption] + m.gap
			if by+m.btnH <= list.Y+list.H {
				jlxWinButton(r, config, L, jlxWinID(w, "filter:none"), sdl.Rect{X: list.X + m.pad, Y: by, W: btnW, H: m.btnH}, label, true, func(*Config) {
					jlxFilesClearFilter(w, false)
				})
			}
		default:
			jlxText(r, config, "label", jlxTruncate(config, "label", "This folder is empty.", list.W-2*m.pad), L.muted, list.X+m.pad, list.Y+m.pad)
		}
		return
	}
	rowH := m.rowH
	first, last := jlxListWindow(w, len(entries), int(list.H/rowH))
	folderWord := uiT("Folder")
	for i := first; i < last; i++ {
		entry := entries[i]
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - m.pad, H: rowH - jlxS(2)}
		id := jlxWinID(w, "row:"+strconv.Itoa(i))
		if jlx.focusID == id {
			jlxPanel(r, rect, jlxS(7), L.raised, L.accent)
		}
		ink := L.ink
		if strings.HasPrefix(entry.name, ".") {
			ink = L.muted
		}
		iconDraw(r, jlxFileIcon(entry), sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-m.icon)/2, W: m.icon, H: m.icon}, ink)
		detail := folderWord
		if !entry.dir {
			detail = formatBytes(uint64(entry.size))
		}
		// The date goes first when the row is too narrow for both.
		if !entry.mod.IsZero() && rect.W > jlxS(520) {
			detail += "  ·  " + formatDate(config, entry.mod)
		}
		detailW := jlxTextWidthRaw(config, "caption", detail)
		nameX := rect.X + m.pad + m.icon + m.gap
		// A name keeps at least half the row.
		if detailW > (rect.W-(nameX-rect.X))/2 {
			detail, detailW = "", 0
		}
		if detail != "" {
			jlxTextRaw(r, config, "caption", detail, L.muted, rect.X+rect.W-m.pad-detailW, jlxMidY(rect.Y, rect.H, "caption"))
		}
		jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", entry.name, rect.X+rect.W-2*m.pad-detailW-nameX), ink, nameX, jlxMidY(rect.Y, rect.H, "label"))
		n := i
		jlxAddHit(id, rect, true, func(c *Config) { jlxFilesOpenEntry(w, c, n) })
	}
	jlxScrollMark(r, L, list, first, last-first, len(entries))
}

// ── Text Editor ──────────────────────────────────────────────────────────

// jlxEdit is one editor window's text and caret. Lines are kept as runes so
// the caret counts characters, not bytes.
type jlxEdit struct {
	path  string
	lines [][]rune
	row   int
	col   int
	// top is the first line in view, left how far the text is scrolled
	// sideways (pixels), shown how many lines the last frame had room for.
	top   int
	left  int32
	shown int
	dirty bool
	crlf  bool
	// The unsaved text on disk (jukalinux_session.go): draft is its file's
	// name, drafted whether the draft holds the text as it is now, changed
	// when the text last changed and since when it first changed after it was
	// last safe (saved, or in its draft).
	draft   string
	drafted bool
	changed time.Time
	since   time.Time
}

// jlxEditTouch marks the text changed: unsaved, and newer than its draft.
func jlxEditTouch(ed *jlxEdit) {
	now := time.Now()
	if !ed.dirty || ed.drafted {
		ed.since = now
	}
	ed.dirty = true
	ed.drafted = false
	ed.changed = now
}

// jlxOpenEditor opens a file in the Text Editor, or an empty document when
// path is "". A file that is already open comes forward instead.
func jlxOpenEditor(config *Config, path string) {
	ed := &jlxEdit{lines: [][]rune{{}}}
	title := "Untitled"
	if path != "" {
		for _, w := range jlx.wins {
			if w.kind == jlxWinEdit && w.edit != nil && w.edit.path == path {
				jlxWinActivate(w.id)
				return
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			jlxNotice("Cannot open that file: "+err.Error(), true)
			return
		}
		if len(data) > jlxEditMaxBytes {
			jlxNotice(filepath.Base(path)+" is too large for the Text Editor.", true)
			return
		}
		// Text in another encoding would come back from a save with every
		// accented letter turned into "?", so it is not opened at all.
		if !utf8.Valid(data) {
			jlxNotice(filepath.Base(path)+" is not UTF-8 text; the Text Editor would damage it.", true)
			return
		}
		jlxEditSetText(ed, string(data))
		ed.path = path
		title = filepath.Base(path)
	}
	w := jlxWinOpen(jlxWinEdit, "editor", title, "edit", 720, 460, 380, 220)
	if w == nil {
		return
	}
	w.edit = ed
}

// jlxEditSetText replaces the document with text, keeping its line ends'
// kind for the next save.
func jlxEditSetText(ed *jlxEdit, text string) {
	ed.crlf = strings.Contains(text, "\r\n")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	ed.lines = ed.lines[:0]
	for _, line := range strings.Split(text, "\n") {
		ed.lines = append(ed.lines, []rune(line))
	}
	if len(ed.lines) == 0 {
		ed.lines = [][]rune{{}}
	}
}

// jlxOpenEditorIn opens an empty document that will be saved into dir.
func jlxOpenEditorIn(config *Config, dir string) {
	before := len(jlx.wins)
	jlxOpenEditor(config, "")
	if len(jlx.wins) == before {
		return
	}
	if w := jlxActiveWindow(); w != nil && w.kind == jlxWinEdit && w.edit != nil && w.edit.path == "" && dir != "" {
		w.edit.path = jlxFreshNote(dir, "note")
		w.title = filepath.Base(w.edit.path)
		jlxEditTouch(w.edit)
	}
}

// jlxFreshNote is a file name in dir that nothing has yet: <stem>-<date>-
// <time>.txt, with a counter when two are made in the same second. An open
// editor's unsaved path counts as taken.
func jlxFreshNote(dir, stem string) string {
	base := stem + "-" + time.Now().Format("20060102-150405")
	for n := 1; ; n++ {
		name := base + ".txt"
		if n > 1 {
			name = base + "-" + strconv.Itoa(n) + ".txt"
		}
		path := filepath.Join(dir, name)
		taken := false
		if _, err := os.Lstat(path); err == nil {
			taken = true
		}
		for _, w := range jlx.wins {
			if w.kind == jlxWinEdit && w.edit != nil && w.edit.path == path {
				taken = true
			}
		}
		if !taken || n > 999 {
			return path
		}
	}
}

// jlxEditText is the document as it is written to disk.
func jlxEditText(ed *jlxEdit) []byte {
	parts := make([]string, len(ed.lines))
	for i, line := range ed.lines {
		parts[i] = string(line)
	}
	sep := "\n"
	if ed.crlf {
		sep = "\r\n"
	}
	return []byte(strings.Join(parts, sep))
}

// jlxEditRescue keeps text nobody can be asked about and no draft holds: its
// window is being closed because another user signed in and the draft could
// not be written. It goes to a file of its own in the owner's Documents; the
// file it came from is left as it was.
func jlxEditRescue(w *jlxWindow, owner string) {
	dir := filepath.Join(jlxUserHome(jlx.paths, owner), "Documents")
	path := jlxFreshNote(dir, "unsaved")
	if err := os.WriteFile(path, jlxEditText(w.edit), 0o600); err != nil {
		logInfo("jukalinux", "unsaved text of %q could not be kept: %v", w.title, err)
		return
	}
	w.edit.dirty = false
}

func jlxEditSave(w *jlxWindow) {
	ed := w.edit
	if ed.path == "" {
		ed.path = jlxFreshNote(filepath.Join(jlxUserHome(jlx.paths, jlxCurrentID()), "Documents"), "note")
		w.title = filepath.Base(ed.path)
	}
	// A link is saved through: the file it points at gets the text, and the
	// link stays a link.
	dest := ed.path
	if resolved, err := filepath.EvalSymlinks(dest); err == nil {
		dest = resolved
	}
	// A script keeps its executable bit.
	perm := os.FileMode(0o644)
	if info, err := os.Stat(dest); err == nil {
		perm = info.Mode().Perm()
	}
	// Written beside the file and renamed over it, so a full card or a pulled
	// plug leaves the old text, not half of the new one. No .bak copy: this
	// is the user's folder, not a config file.
	tmp := dest + ".jlxsave"
	err := os.WriteFile(tmp, jlxEditText(ed), perm)
	if err == nil {
		// WriteFile's mode is cut by the umask; the file's own is put back.
		_ = os.Chmod(tmp, perm)
		err = os.Rename(tmp, dest)
	}
	if err != nil {
		_ = os.Remove(tmp)
		jlxNotice("Could not save: "+err.Error(), true)
		return
	}
	ed.dirty = false
	// The file has the text now: its draft has nothing left to keep.
	jlxDraftDrop(ed)
	jlxFilesRefresh(filepath.Dir(ed.path))
	jlxNotice("Saved "+ed.path, false)
	PlaySuccessSound()
}

// jlxEditClamp keeps the caret on a line that exists and inside it.
func jlxEditClamp(ed *jlxEdit) {
	if len(ed.lines) == 0 {
		ed.lines = [][]rune{{}}
	}
	if ed.row < 0 {
		ed.row = 0
	}
	if ed.row >= len(ed.lines) {
		ed.row = len(ed.lines) - 1
	}
	if ed.col < 0 {
		ed.col = 0
	}
	if ed.col > len(ed.lines[ed.row]) {
		ed.col = len(ed.lines[ed.row])
	}
}

// jlxEditFollow scrolls so the caret's line is in view.
func jlxEditFollow(ed *jlxEdit) {
	jlxEditClamp(ed)
	if ed.row < ed.top {
		ed.top = ed.row
	}
	if ed.shown > 0 && ed.row >= ed.top+ed.shown {
		ed.top = ed.row - ed.shown + 1
	}
}

func jlxEditInsert(w *jlxWindow, text string) {
	ed := w.edit
	jlxEditClamp(ed)
	for _, r := range text {
		if r == '\n' {
			jlxEditNewline(w)
			continue
		}
		line := ed.lines[ed.row]
		if len(line) >= 20000 {
			break
		}
		line = append(line[:ed.col], append([]rune{r}, line[ed.col:]...)...)
		ed.lines[ed.row] = line
		ed.col++
	}
	jlxEditTouch(ed)
	jlxEditFollow(ed)
}

func jlxEditNewline(w *jlxWindow) {
	ed := w.edit
	jlxEditClamp(ed)
	line := ed.lines[ed.row]
	head := append([]rune(nil), line[:ed.col]...)
	tail := append([]rune(nil), line[ed.col:]...)
	ed.lines[ed.row] = head
	ed.lines = append(ed.lines, nil)
	copy(ed.lines[ed.row+2:], ed.lines[ed.row+1:])
	ed.lines[ed.row+1] = tail
	ed.row++
	ed.col = 0
	jlxEditTouch(ed)
	jlxEditFollow(ed)
}

func jlxEditBackspace(w *jlxWindow) {
	ed := w.edit
	jlxEditClamp(ed)
	switch {
	case ed.col > 0:
		line := ed.lines[ed.row]
		ed.lines[ed.row] = append(line[:ed.col-1], line[ed.col:]...)
		ed.col--
	case ed.row > 0:
		prev := ed.lines[ed.row-1]
		joined := append(append([]rune(nil), prev...), ed.lines[ed.row]...)
		ed.lines[ed.row-1] = joined
		ed.lines = append(ed.lines[:ed.row], ed.lines[ed.row+1:]...)
		ed.row--
		ed.col = len(prev)
	default:
		return
	}
	jlxEditTouch(ed)
	jlxEditFollow(ed)
}

func jlxEditDelete(w *jlxWindow) {
	ed := w.edit
	jlxEditClamp(ed)
	line := ed.lines[ed.row]
	switch {
	case ed.col < len(line):
		ed.lines[ed.row] = append(line[:ed.col], line[ed.col+1:]...)
	case ed.row < len(ed.lines)-1:
		ed.lines[ed.row] = append(append([]rune(nil), line...), ed.lines[ed.row+1]...)
		ed.lines = append(ed.lines[:ed.row+1], ed.lines[ed.row+2:]...)
	default:
		return
	}
	jlxEditTouch(ed)
}

// jlxEditMove moves the caret by characters (dx) and lines (dy). Left at the
// start of a line goes to the end of the one above, as in any editor.
func jlxEditMove(w *jlxWindow, dx, dy int) {
	ed := w.edit
	jlxEditClamp(ed)
	switch {
	case dx < 0 && ed.col > 0:
		ed.col--
	case dx < 0 && ed.row > 0:
		ed.row--
		ed.col = len(ed.lines[ed.row])
	case dx > 0 && ed.col < len(ed.lines[ed.row]):
		ed.col++
	case dx > 0 && ed.row < len(ed.lines)-1:
		ed.row++
		ed.col = 0
	}
	ed.row += dy
	jlxEditFollow(ed)
	frameMarkDirty()
}

// jlxEditExpand is a line's text with its tabs opened out, as it is measured
// and drawn.
func jlxEditExpand(line []rune) string {
	return strings.ReplaceAll(string(line), "\t", "    ")
}

// jlxEditSlice is the part of a line that is drawn, and the character it
// starts at. A line is one texture, so a very long one is drawn as a window
// of jlxEditShowRunes characters around the caret (col), not whole.
func jlxEditSlice(line []rune, col int) (int, string) {
	if len(line) <= jlxEditShowRunes {
		return 0, jlxEditExpand(line)
	}
	from := col - jlxEditShowRunes/2
	if from > len(line)-jlxEditShowRunes {
		from = len(line) - jlxEditShowRunes
	}
	if from < 0 {
		from = 0
	}
	return from, jlxEditExpand(line[from : from+jlxEditShowRunes])
}

// jlxEditLineText is the text before the caret on its line, for the
// on-screen keyboard's preview.
func jlxEditLineText(w *jlxWindow) string {
	ed := w.edit
	jlxEditClamp(ed)
	return jlxEditExpand(ed.lines[ed.row][:ed.col])
}

func jlxEditKey(w *jlxWindow, e *sdl.KeyboardEvent, config *Config) bool {
	ed := w.edit
	ctrl := e.Keysym.Mod&sdl.KMOD_CTRL != 0
	page := ed.shown - 1
	if page < 1 {
		page = 1
	}
	switch e.Keysym.Sym {
	case sdl.K_s:
		if !ctrl {
			return false
		}
		jlxEditSave(w)
	case sdl.K_LEFT:
		jlxEditMove(w, -1, 0)
	case sdl.K_RIGHT:
		jlxEditMove(w, 1, 0)
	case sdl.K_UP:
		jlxEditMove(w, 0, -1)
	case sdl.K_DOWN:
		jlxEditMove(w, 0, 1)
	case sdl.K_PAGEUP:
		jlxEditMove(w, 0, -page)
	case sdl.K_PAGEDOWN:
		jlxEditMove(w, 0, page)
	case sdl.K_HOME:
		ed.col = 0
	case sdl.K_END:
		jlxEditClamp(ed)
		ed.col = len(ed.lines[ed.row])
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		// Enter is a new line. It presses the toolbar's or the title bar's
		// button only when the focus was walked there with the pad.
		switch name := jlxHitName(jlx.focusID); {
		case name == "" || name == "text" || !jlx.navFocus:
			jlxEditNewline(w)
		default:
			return false
		}
	case sdl.K_BACKSPACE:
		jlxEditBackspace(w)
	case sdl.K_DELETE:
		jlxEditDelete(w)
	case sdl.K_TAB:
		jlxEditInsert(w, "\t")
	default:
		return false
	}
	frameMarkDirty()
	return true
}

// jlxEditPad is the D-pad on the text: it moves the caret. Up on the first
// line is not taken, so the focus can leave for the toolbar.
func jlxEditPad(w *jlxWindow, button uint8) bool {
	if jlxHitName(jlx.focusID) != "text" {
		return false
	}
	switch button {
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		jlxEditMove(w, -1, 0)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		jlxEditMove(w, 1, 0)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		jlxEditMove(w, 0, 1)
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		if w.edit.row <= 0 {
			return false
		}
		jlxEditMove(w, 0, -1)
	default:
		return false
	}
	return true
}

// jlxEditState is the status line's word for the document: saved, or changed
// and whether the change is already in its draft.
func jlxEditState(ed *jlxEdit) string {
	switch {
	case !ed.dirty:
		return "saved"
	case ed.drafted:
		return "changed, draft kept"
	}
	return "changed"
}

func jlxDrawEdit(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	ed := w.edit
	jlxEditClamp(ed)
	const font = "label"
	lineH := m.lineH[jlxRoleLabel] + jlxS(4)
	toolH := m.btnH + 2*m.pad
	statusH := m.lineH[jlxRoleCaption] + m.pad
	gutter := jlxTextWidthRaw(config, "caption", "9999") + m.pad
	area := sdl.Rect{X: body.X, Y: body.Y + toolH, W: body.W, H: body.H - toolH - statusH}
	if area.H < lineH {
		area.H = lineH
	}
	textID := jlxWinID(w, "text")
	jlxSetColor(r, L.surface2)
	_ = r.FillRect(&area)
	if jlx.focusID == textID {
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: area.X, Y: area.Y, W: jlxS(3), H: area.H})
	}
	// The text is the first control the window adds, so it is where the
	// D-pad starts.
	jlxAddHit(textID, area, true, func(*Config) {
		jlx.focusID = textID
		jlxKeyboardOpen("win")
	})

	rows := int(area.H / lineH)
	if rows < 1 {
		rows = 1
	}
	ed.shown = rows
	if maxTop := len(ed.lines) - 1; ed.top > maxTop {
		ed.top = maxTop
	}
	if ed.top < 0 {
		ed.top = 0
	}
	textX := area.X + gutter + m.gap
	textW := area.W - gutter - 2*m.pad
	margin := jlxS(60)
	caretX := jlxTextWidthRaw(config, font, jlxEditExpand(ed.lines[ed.row][:ed.col]))
	if caretX-ed.left > textW-m.pad {
		ed.left = caretX - textW + margin
	}
	if caretX < ed.left {
		ed.left = caretX - margin
	}
	if ed.left < 0 {
		ed.left = 0
	}
	lhCap := m.lineH[jlxRoleCaption]
	for i := 0; i < rows && ed.top+i < len(ed.lines); i++ {
		y := area.Y + jlxS(3) + int32(i)*lineH
		num := strconv.Itoa(ed.top + i + 1)
		jlxTextRaw(r, config, "caption", num, L.muted, area.X+gutter-m.gap-jlxTextWidthRaw(config, "caption", num), y+(lineH-lhCap)/2)
	}
	column := sdl.Rect{X: textX, Y: area.Y, W: textW, H: area.H}
	if clip, ok := column.Intersect(&body); ok {
		_ = r.SetClipRect(&clip)
		for i := 0; i < rows && ed.top+i < len(ed.lines); i++ {
			n := ed.top + i
			y := area.Y + jlxS(3) + int32(i)*lineH
			col := 0
			if n == ed.row {
				col = ed.col
			}
			from, text := jlxEditSlice(ed.lines[n], col)
			x := textX - ed.left
			if from > 0 {
				x += jlxTextWidthRaw(config, font, jlxEditExpand(ed.lines[n][:from]))
			}
			jlxTextRaw(r, config, font, text, L.ink, x, y)
			if n == ed.row && jlx.activeWin == w.id {
				// A caret that stands still: see the terminal's.
				jlxSetColor(r, L.accent)
				_ = r.FillRect(&sdl.Rect{X: textX - ed.left + caretX, Y: y, W: 2, H: lineH - 2})
			}
		}
		_ = r.SetClipRect(&body)
	}

	// Toolbar: Save, then the file's path.
	saveW := jlxWinButtonW(config, "Save")
	jlxWinButton(r, config, L, jlxWinID(w, "save"), sdl.Rect{X: body.X + m.pad, Y: body.Y + m.pad, W: saveW, H: m.btnH}, "Save", ed.dirty, func(*Config) {
		jlxEditSave(w)
		jlx.focusID = textID
	})
	pathX := body.X + 2*m.pad + saveW
	pathW := body.X + body.W - m.pad - pathX
	if ed.path == "" {
		jlxText(r, config, "caption", jlxTruncate(config, "caption", "Not saved yet. Save puts it in your Documents folder.", pathW), L.muted, pathX, jlxMidY(body.Y+m.pad, m.btnH, "caption"))
	} else {
		jlxTextRaw(r, config, "caption", jlxTailRaw(config, "caption", ed.path, pathW), L.muted, pathX, jlxMidY(body.Y+m.pad, m.btnH, "caption"))
	}

	// Status line: where the caret is, and whether the text is safe. The
	// save key is named only to someone who has that key.
	status := sdl.Rect{X: body.X, Y: body.Y + body.H - statusH, W: body.W, H: statusH}
	fill := L.surface
	fill.A = 255
	jlxSetColor(r, fill)
	_ = r.FillRect(&status)
	line := uiT("Line") + " " + strconv.Itoa(ed.row+1) + ", " + uiT("column") + " " + strconv.Itoa(ed.col+1) +
		"  ·  " + strconv.Itoa(len(ed.lines)) + " " + uiT("lines") + "  ·  " + uiT(jlxEditState(ed))
	if hintsUseKeyboard() {
		line += "  ·  " + jlxHintLine(FooterHint{"Ctrl+S", "Save"})
	}
	jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", line, status.W-2*m.pad), L.muted, status.X+m.pad, jlxMidY(status.Y, status.H, "caption"))
}
