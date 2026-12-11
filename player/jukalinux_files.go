package main

// jukalinux_files.go — Files and the Text Editor.
//
// Files is a plain folder browser: it walks folders, opens text in the Text
// Editor and starts app files. Copying, moving and deleting stay with
// JukaHub's own Files, which has the confirmations and the undo for them.
// Every Files window and every editor is its own window, so two folders, or
// a folder and the file being edited, sit side by side.

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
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
	dir     string
	entries []jlxFileEntry
	err     string
	more    bool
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
	dir = filepath.Clean(dir)
	if err := jlxFilesRead(f, dir); err != nil {
		if f.dir == "" {
			f.dir = dir
			f.err = err.Error()
		}
		jlxNotice("Cannot open that folder: "+err.Error(), true)
		return false
	}
	w.scroll = 0
	w.title = "Files · " + jlxFilesName(dir)
	if jlx.activeWin == w.id && len(f.entries) > 0 {
		jlx.focusID = jlxWinID(w, "row:0")
	}
	frameMarkDirty()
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

// jlxFilesRead lists a folder into f: folders first, then by name.
func jlxFilesRead(f *jlxFiles, dir string) error {
	list, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	f.dir = dir
	f.err = ""
	f.more = len(list) > jlxFilesMaxEntries
	f.entries = f.entries[:0]
	for _, item := range list {
		if len(f.entries) >= jlxFilesMaxEntries {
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
		f.entries = append(f.entries, entry)
	}
	sort.SliceStable(f.entries, func(i, j int) bool {
		a, b := f.entries[i], f.entries[j]
		if a.dir != b.dir {
			return a.dir
		}
		return strings.ToLower(a.name) < strings.ToLower(b.name)
	})
	return nil
}

// jlxFilesName is a folder's short name for a title: its last part, or the
// whole of it for a root.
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
	if f == nil || f.dir == "" {
		return false
	}
	parent := filepath.Dir(f.dir)
	if parent == f.dir {
		return false
	}
	was := filepath.Base(f.dir)
	if !jlxFilesGo(w, parent) {
		return false
	}
	for i, entry := range f.entries {
		if entry.name == was {
			w.scroll = int32(i)
			if jlx.activeWin == w.id {
				jlx.focusID = jlxWinID(w, "row:"+strconv.Itoa(i))
			}
			break
		}
	}
	return true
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
	if i < 0 || i >= len(f.entries) {
		return
	}
	entry := f.entries[i]
	path := filepath.Join(f.dir, entry.name)
	switch {
	case entry.dir:
		jlxFilesGo(w, path)
	case jlxIsAppFile(entry.name):
		app, err := jlxParseAppFile(path)
		if err != nil {
			jlxNotice("Not a JukaLinux app: "+err.Error(), true)
			return
		}
		jlxLaunchApp(config, app)
	case entry.size > jlxEditMaxBytes:
		jlxNotice(entry.name+" is "+formatBytes(uint64(entry.size))+", too large for the Text Editor.", true)
	case jlxLooksLikeText(path):
		jlxOpenEditor(config, path)
	default:
		jlxNotice("No JukaLinux app opens "+entry.name+" yet. JukaHub's own Files can.", false)
	}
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
	}
	return "text"
}

func jlxFilesKey(w *jlxWindow, e *sdl.KeyboardEvent, config *Config) bool {
	switch e.Keysym.Sym {
	case sdl.K_UP:
		return jlxListStep(w, -1)
	case sdl.K_DOWN:
		return jlxListStep(w, 1)
	case sdl.K_BACKSPACE:
		jlxFilesUp(w)
		return true
	case sdl.K_F5:
		jlxFilesGo(w, w.files.dir)
		return true
	}
	return false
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
	f := w.files
	// Toolbar.
	bx := body.X + 12
	button := func(name, label string, width int32, act func(*Config)) {
		jlxWinButton(r, config, L, jlxWinID(w, name), sdl.Rect{X: bx, Y: body.Y + 8, W: width, H: 30}, label, false, act)
		bx += width + 6
	}
	button("up", "Up", 52, func(*Config) { jlxFilesUp(w) })
	button("home", "Home", 64, func(*Config) { jlxFilesGo(w, jlxUserHome(jlx.paths, jlxCurrentID())) })
	button("root", "Device", 74, func(*Config) { jlxFilesGo(w, jlxFilesRoot(f.dir)) })
	button("term", "Terminal here", 122, func(c *Config) { jlxOpenTerminal(c, f.dir) })
	button("new", "New file", 86, func(c *Config) { jlxOpenEditorIn(c, f.dir) })

	// Where we are.
	bar := sdl.Rect{X: body.X + 12, Y: body.Y + 44, W: body.W - 24, H: 26}
	jlxPanel(r, bar, 7, L.surface2, sdl.Color{})
	where := f.dir
	if f.more {
		// A cut list says so: a missing file must not look deleted.
		where += "   (the first " + strconv.Itoa(jlxFilesMaxEntries) + " entries)"
	}
	jlxTextRaw(r, config, "caption", jlxTailRaw(config, "caption", where, bar.W-20), L.muted, bar.X+10, bar.Y+(bar.H-jlxLineH(config, "caption"))/2)

	list := sdl.Rect{X: body.X + 12, Y: body.Y + 76, W: body.W - 24, H: body.H - 84}
	if f.err != "" || len(f.entries) == 0 {
		w.rows = 0
		msg := "This folder is empty."
		if f.err != "" {
			msg = f.err
		}
		jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", msg, list.W-16), L.muted, list.X+8, list.Y+10)
		return
	}
	const rowH = 30
	first, last := jlxListWindow(w, len(f.entries), int(list.H/rowH))
	lineLabel := jlxLineH(config, "label")
	lineCaption := jlxLineH(config, "caption")
	for i := first; i < last; i++ {
		entry := f.entries[i]
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - 8, H: rowH - 2}
		id := jlxWinID(w, "row:"+strconv.Itoa(i))
		if jlx.focusID == id {
			jlxPanel(r, rect, 7, L.raised, L.accent)
		}
		ink := L.ink
		if strings.HasPrefix(entry.name, ".") {
			ink = L.muted
		}
		iconDraw(r, jlxFileIcon(entry), sdl.Rect{X: rect.X + 8, Y: rect.Y + (rect.H-18)/2, W: 18, H: 18}, ink)
		detail := "Folder"
		if !entry.dir {
			detail = formatBytes(uint64(entry.size))
		}
		if !entry.mod.IsZero() {
			detail += "  ·  " + entry.mod.Format("2 Jan 2006")
		}
		detailW := jlxTextWidthRaw(config, "caption", detail)
		jlxTextRaw(r, config, "caption", detail, L.muted, rect.X+rect.W-10-detailW, rect.Y+(rect.H-lineCaption)/2)
		jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", entry.name, rect.W-56-detailW), ink, rect.X+34, rect.Y+(rect.H-lineLabel)/2)
		n := i
		jlxAddHit(id, rect, true, func(c *Config) { jlxFilesOpenEntry(w, c, n) })
	}
	jlxScrollMark(r, L, list, first, last-first, len(f.entries))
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
		text := string(data)
		ed.crlf = strings.Contains(text, "\r\n")
		text = strings.ReplaceAll(text, "\r\n", "\n")
		ed.lines = ed.lines[:0]
		for _, line := range strings.Split(text, "\n") {
			ed.lines = append(ed.lines, []rune(line))
		}
		ed.path = path
		title = filepath.Base(path)
	}
	w := jlxWinOpen(jlxWinEdit, "editor", title, "edit", 720, 460, 380, 220)
	if w == nil {
		return
	}
	w.edit = ed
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
		w.edit.dirty = true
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

// jlxEditRescue keeps text nobody can be asked about: its window is being
// closed because another user signed in. It goes to a file of its own in the
// owner's Documents; the file it came from is left as it was.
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
	ed.dirty = true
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
	ed.dirty = true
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
	ed.dirty = true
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
	ed.dirty = true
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

func jlxDrawEdit(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	ed := w.edit
	jlxEditClamp(ed)
	const font = "label"
	lineH := jlxLineH(config, font) + 4
	if lineH < 8 {
		lineH = 8
	}
	const toolH, statusH, gutter = 44, 24, 48
	area := sdl.Rect{X: body.X, Y: body.Y + toolH, W: body.W, H: body.H - toolH - statusH}
	if area.H < lineH {
		area.H = lineH
	}
	textID := jlxWinID(w, "text")
	jlxSetColor(r, L.surface2)
	_ = r.FillRect(&area)
	if jlx.focusID == textID {
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: area.X, Y: area.Y, W: 3, H: area.H})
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
	textX := area.X + gutter + 6
	textW := area.W - gutter - 16
	caretX := jlxTextWidthRaw(config, font, jlxEditExpand(ed.lines[ed.row][:ed.col]))
	if caretX-ed.left > textW-12 {
		ed.left = caretX - textW + 60
	}
	if caretX < ed.left {
		ed.left = caretX - 60
	}
	if ed.left < 0 {
		ed.left = 0
	}
	for i := 0; i < rows && ed.top+i < len(ed.lines); i++ {
		y := area.Y + 3 + int32(i)*lineH
		jlxRightText(r, config, "caption", strconv.Itoa(ed.top+i+1), L.muted, area.X+gutter-6, y+1)
	}
	column := sdl.Rect{X: textX, Y: area.Y, W: textW, H: area.H}
	if clip, ok := column.Intersect(&body); ok {
		_ = r.SetClipRect(&clip)
		for i := 0; i < rows && ed.top+i < len(ed.lines); i++ {
			n := ed.top + i
			y := area.Y + 3 + int32(i)*lineH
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
			if n == ed.row && jlx.activeWin == w.id && time.Now().UnixMilli()/530%2 == 0 {
				jlxSetColor(r, L.accent)
				_ = r.FillRect(&sdl.Rect{X: textX - ed.left + caretX, Y: y, W: 2, H: lineH - 2})
			}
		}
		_ = r.SetClipRect(&body)
	}

	// Toolbar: Save, then the file's path.
	jlxWinButton(r, config, L, jlxWinID(w, "save"), sdl.Rect{X: body.X + 12, Y: body.Y + 7, W: 76, H: 30}, "Save", ed.dirty, func(*Config) {
		jlxEditSave(w)
		jlx.focusID = textID
	})
	where := ed.path
	if where == "" {
		where = "Not saved yet. Save puts it in your Documents folder."
	}
	jlxTextRaw(r, config, "caption", jlxTailRaw(config, "caption", where, body.W-116), L.muted, body.X+100, body.Y+7+(30-jlxLineH(config, "caption"))/2)

	// Status line.
	status := sdl.Rect{X: body.X, Y: body.Y + body.H - statusH, W: body.W, H: statusH}
	fill := L.surface
	fill.A = 255
	jlxSetColor(r, fill)
	_ = r.FillRect(&status)
	state := "saved"
	if ed.dirty {
		state = "changed"
	}
	line := "Line " + strconv.Itoa(ed.row+1) + ", column " + strconv.Itoa(ed.col+1) + "  ·  " + strconv.Itoa(len(ed.lines)) + " lines  ·  " + state + "  ·  Ctrl+S saves"
	jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", line, status.W-24), L.muted, status.X+12, status.Y+(statusH-jlxLineH(config, "caption"))/2)
}
