package main

// jukalinux_term.go — the JukaLinux Terminal.
//
// Each terminal window runs one command at a time through the system shell
// (sh, or cmd.exe on Windows) and shows what it prints as it prints it. The
// command runs on its own goroutine, so several terminals run several
// commands at once, and each goes on running while its window is behind
// another one, minimized, or while the desktop itself is hidden. Closing the
// window stops its command.
//
// It is a line terminal, not a screen one: a program that wants a real tty
// (vi, top) belongs in JukaHub's own Terminal, which has one.
//
// With a pad: A on the line opens the keyboard, whose top row has Tab (path
// completion), the history and the characters a command line is made of; Up
// from the line walks into the output, where the D-pad scrolls back; History
// lists the last commands to pick from; Stop is beside the line (under it on
// a narrow window), in the window's menu (X) and on the keyboard while a
// command runs.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	// A terminal keeps this much scrollback; past jlxTermMaxLines the oldest
	// lines go, down to jlxTermKeepLines.
	jlxTermMaxLines  = 2400
	jlxTermKeepLines = 2000
	jlxTermHistory   = 50
	// jlxTermMenuHistory is how many commands the History menu offers.
	jlxTermMenuHistory = 10
	// jlxOutputFrameEvery is the most often a command's output asks for a
	// frame: ten a second reads as a stream and costs a third of what every
	// write did.
	jlxOutputFrameEvery = 100 * time.Millisecond
)

type jlxTermJob struct {
	label   string
	cancel  context.CancelFunc
	started time.Time
	done    atomic.Bool
	stopped atomic.Bool
}

// jlxTerm is one terminal window's state. lines and partial are written by
// the running command's goroutine and read by the frame, under mu; the rest
// belongs to the main thread.
type jlxTerm struct {
	mu      sync.Mutex
	lines   []string
	partial string
	// fresh: output arrived that no frame has shown yet. Any goroutine.
	fresh atomic.Bool

	input   string
	cwd     string
	history []string
	histPos int
	// scroll is how many lines up from the newest the view is, and rows how
	// many lines the last frame had room for.
	scroll int
	rows   int
	job    *jlxTermJob
	// clearHidden: the bar could not hold the Clear button, so the window
	// menu offers it instead (jlxWinMenu).
	clearHidden bool
}

// jlxOutputPending says some terminal has output no frame has shown; the
// tick looks through the windows only when it is set. jlxOutputAt is when
// output last asked for a frame (main thread).
var (
	jlxOutputPending atomic.Bool
	jlxOutputAt      time.Time
)

// jlxWakeFrame asks for a frame from any goroutine. It also wakes a main
// loop that is parked because nothing on the desktop was changing.
func jlxWakeFrame() {
	frameMarkDirty()
	stillWake()
}

// Write takes the running command's output. Whole lines go to the
// scrollback; the rest waits for its newline. It does not ask for a frame
// itself: a command that prints a thousand lines a second would then redraw
// the desktop on every turn of the loop. It leaves a note, and the tick turns
// notes into at most one frame every jlxOutputFrameEvery, and into none while
// the terminal cannot be seen (jlxOutputTick).
func (t *jlxTerm) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.partial += string(p)
	for {
		i := strings.IndexByte(t.partial, '\n')
		if i < 0 {
			break
		}
		t.addLocked(termCleanOutput(t.partial[:i]))
		t.partial = t.partial[i+1:]
	}
	// A program that prints without newlines must not grow one line forever.
	if len(t.partial) > 4096 {
		t.addLocked(termCleanOutput(t.partial))
		t.partial = ""
	}
	t.mu.Unlock()
	t.fresh.Store(true)
	if !jlxOutputPending.Swap(true) {
		stillWake()
	}
	return len(p), nil
}

func (t *jlxTerm) addLocked(line string) {
	t.lines = append(t.lines, line)
	if len(t.lines) > jlxTermMaxLines {
		t.lines = append(t.lines[:0], t.lines[len(t.lines)-jlxTermKeepLines:]...)
	}
}

func (t *jlxTerm) print(line string) {
	t.mu.Lock()
	t.addLocked(line)
	t.mu.Unlock()
	frameMarkDirty()
}

func (t *jlxTerm) running() bool {
	return t.job != nil && !t.job.done.Load()
}

// jlxOutputTick turns terminals' output into frames, on the main thread: one
// frame at most every jlxOutputFrameEvery, and only for a terminal that is on
// screen. Output of a minimized or covered terminal is kept and costs no
// frame until its window is looked at.
func jlxOutputTick(now time.Time) {
	if !jlxOutputPending.Load() {
		return
	}
	if now.Sub(jlxOutputAt) < jlxOutputFrameEvery {
		return
	}
	jlxOutputPending.Store(false)
	seen := false
	for _, w := range jlx.wins {
		if w.kind != jlxWinTerm || w.term == nil || !w.term.fresh.Swap(false) {
			continue
		}
		if !w.minimized && !jlxWinCovered(w) {
			seen = true
		}
	}
	if seen {
		jlxOutputAt = now
		frameMarkDirty()
	}
}

// jlxTermBusy reports whether a command is running in a terminal that is on
// screen: its "running 12s" keeps counting, so the desktop is not still.
func jlxTermBusy() bool {
	for _, w := range jlx.wins {
		if w.kind == jlxWinTerm && w.term != nil && w.term.running() && !w.minimized && !jlxWinCovered(w) {
			return true
		}
	}
	return false
}

// jlxTermHome is where a new terminal starts: the user's own folder.
func jlxTermHome() string {
	return jlxUserHome(jlx.paths, jlxCurrentID())
}

func jlxNewTerm(dir string) *jlxTerm {
	if dir == "" {
		dir = jlxTermHome()
	}
	return &jlxTerm{cwd: dir}
}

// jlxOpenTerminal opens a terminal window in dir (the user's folder when
// dir is "").
func jlxOpenTerminal(config *Config, dir string) {
	w := jlxWinOpen(jlxWinTerm, "terminal", "Terminal", "terminal", 720, 430, 380, 220)
	if w == nil {
		return
	}
	w.term = jlxNewTerm(dir)
	w.term.print(jlxName() + " terminal. Type a command and press Enter; help lists what it knows itself.")
}

// jlxOpenPackages opens a terminal ready to install and run Ubuntu packages
// through apt, which the handheld's Linux packages put on PATH.
func jlxOpenPackages(config *Config) {
	w := jlxWinOpen(jlxWinTerm, "packages", "Packages", "packages", 720, 430, 380, 220)
	if w == nil {
		return
	}
	w.term = jlxNewTerm("")
	w.term.print("Ubuntu packages (apt). Examples:")
	w.term.print("  apt search <name>")
	w.term.print("  apt install <package>")
	w.term.print("  apt remove <package>")
	w.term.print("  apt list --installed")
}

// jlxOpenTerminalFor runs an installed console app in a terminal window of
// its own, marked on the shelf as that app.
func jlxOpenTerminalFor(config *Config, app jlxApp) {
	w := jlxWinOpen(jlxWinTerm, jlxAppKey(app), app.Name, jlxAppIcon(app), 720, 430, 380, 220)
	if w == nil {
		return
	}
	w.term = jlxNewTerm(filepath.Dir(app.Exec))
	t := w.term
	t.print("$ " + app.Exec + " " + strings.Join(app.Args, " "))
	jlxTermStart(t, app.Name, func(ctx context.Context) *exec.Cmd {
		return hiddenCommandContext(ctx, app.Exec, app.Args...)
	})
}

// jlxTermStart runs a command as the terminal's job, its output streamed
// into the scrollback.
func jlxTermStart(t *jlxTerm, label string, build func(context.Context) *exec.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := build(ctx)
	if cmd == nil {
		cancel()
		t.print("There is no shell on this system to run that.")
		return
	}
	if cmd.Dir == "" {
		cmd.Dir = t.cwd
	}
	// On the handheld, the programs Linux packages installed come first and
	// JukaHub's Java is on PATH, as in JukaHub's own Terminal.
	cmd.Env = javaShellEnv(linuxPkgShellEnv(append(os.Environ(), "TERM=dumb")))
	cmd.Stdout = t
	cmd.Stderr = t
	// Its own process group (POSIX) or process tree (Windows), so Stop takes
	// everything the command started, and a bounded wait for output pipes a
	// stray grandchild still holds.
	screenChildGroupConfigure(cmd)
	cmd.Cancel = func() error { return termKillTree(cmd) }
	cmd.WaitDelay = 2 * time.Second
	job := &jlxTermJob{label: label, cancel: cancel, started: time.Now()}
	t.job = job
	go func() {
		defer cancel()
		err := cmd.Run()
		t.mu.Lock()
		if t.partial != "" {
			t.addLocked(termCleanOutput(t.partial))
			t.partial = ""
		}
		switch {
		case job.stopped.Load():
			t.addLocked("[stopped]")
		case err != nil:
			t.addLocked("[" + err.Error() + "]")
		}
		t.mu.Unlock()
		job.done.Store(true)
		jlxWakeFrame()
	}()
}

// jlxTermStop stops the terminal's running command, if it has one.
func jlxTermStop(t *jlxTerm) {
	if t == nil || !t.running() {
		return
	}
	t.job.stopped.Store(true)
	t.job.cancel()
}

func jlxTermPrompt(t *jlxTerm) string {
	name := filepath.Base(t.cwd)
	if name == "." || name == string(os.PathSeparator) || name == "" {
		name = t.cwd
	}
	return name + " $ "
}

// jlxTermChangeDir is the cd built-in: the shell that runs each command is
// a new one every time, so the folder has to be kept here.
func jlxTermChangeDir(t *jlxTerm, arg string) {
	arg = strings.TrimSpace(arg)
	// cmd.exe's "cd /d D:" is a habit worth honouring.
	if len(arg) > 3 && strings.EqualFold(arg[:3], "/d ") {
		arg = strings.TrimSpace(arg[3:])
	}
	arg = strings.Trim(arg, `"'`)
	target := jlxTermResolve(t, strings.ReplaceAll(arg, `\ `, " "))
	if arg == "" {
		target = jlxTermHome()
	}
	info, err := os.Stat(target)
	switch {
	case err != nil:
		t.print("cd: " + err.Error())
	case !info.IsDir():
		t.print("cd: not a folder: " + target)
	default:
		t.cwd = target
	}
}

// jlxTermResolve is a path as the terminal reads it: ~ is the user's folder,
// a relative path starts at the terminal's own.
func jlxTermResolve(t *jlxTerm, path string) string {
	switch {
	case path == "" || path == "~":
		if path == "" {
			return t.cwd
		}
		return jlxTermHome()
	case strings.HasPrefix(path, "~/"):
		return filepath.Clean(filepath.Join(jlxTermHome(), path[2:]))
	case !filepath.IsAbs(path):
		return filepath.Clean(filepath.Join(t.cwd, path))
	}
	return filepath.Clean(path)
}

// jlxTermSubmit runs the line in the input field.
func jlxTermSubmit(w *jlxWindow, config *Config) {
	t := w.term
	line := strings.TrimSpace(t.input)
	if line == "" {
		return
	}
	if t.running() {
		t.print("A command is still running here. Stop it first, or open another terminal.")
		return
	}
	t.input = ""
	t.scroll = 0
	if n := len(t.history); n == 0 || t.history[n-1] != line {
		t.history = append(t.history, line)
		if len(t.history) > jlxTermHistory {
			t.history = t.history[len(t.history)-jlxTermHistory:]
		}
	}
	t.histPos = len(t.history)
	t.print(jlxTermPrompt(t) + line)
	fields := strings.Fields(line)
	// The terminal's own commands, when they are the whole line: "cd a && ls"
	// is the shell's.
	word := fields[0]
	if strings.ContainsAny(line, "&|;<>") {
		word = ""
	}
	switch word {
	case "exit":
		jlxWinClose(w, config)
		return
	case "clear", "cls":
		jlxTermClear(t)
		return
	case "cd":
		jlxTermChangeDir(t, strings.TrimPrefix(line, "cd"))
		return
	case "cd..":
		jlxTermChangeDir(t, "..")
		return
	case "pwd":
		t.print(t.cwd)
		return
	case "help":
		t.print("cd <folder>, pwd, clear, exit are the terminal's own. Anything else goes to the system shell.")
		t.print("Stop ends the running command. Open another terminal to run something beside it.")
		return
	}
	jlxTermStart(t, line, func(ctx context.Context) *exec.Cmd {
		return termShellCommand(ctx, line)
	})
}

func jlxTermClear(t *jlxTerm) {
	t.mu.Lock()
	t.lines = nil
	t.partial = ""
	t.mu.Unlock()
	t.scroll = 0
	frameMarkDirty()
}

func jlxTermText(w *jlxWindow, text string) {
	t := w.term
	if len([]rune(t.input))+len([]rune(text)) > 1000 {
		return
	}
	t.input += text
	t.scroll = 0
}

func jlxTermHistoryStep(t *jlxTerm, delta int) {
	if len(t.history) == 0 {
		return
	}
	pos := t.histPos + delta
	if pos < 0 {
		pos = 0
	}
	if pos >= len(t.history) {
		t.histPos = len(t.history)
		t.input = ""
		return
	}
	t.histPos = pos
	t.input = t.history[pos]
}

// jlxTermHistoryMenu lists the last commands, newest first. Picking one puts
// it on the line to be changed or run: it is never run by the pick.
func jlxTermHistoryMenu(w *jlxWindow) {
	t := w.term
	var items []jlxMenuItem
	for i := len(t.history) - 1; i >= 0 && len(items) < jlxTermMenuHistory; i-- {
		cmd := t.history[i]
		items = append(items, jlxMenuItem{label: cmd, icon: "terminal", raw: true, act: func(*Config) {
			t.input = cmd
			t.scroll = 0
			jlx.focusID = jlxWinID(w, "in")
		}})
	}
	if len(items) == 0 {
		jlxNotice("No commands have been run here yet.", false)
		return
	}
	frame := jlxWinFrame(w)
	jlxMenuOpen("Command history", frame.X+2*jlxM().pad, frame.Y+frame.H, items)
}

// jlxTermScroll moves the view by lines: positive is back, towards older
// output. The frame clamps it to what there is.
func jlxTermScroll(t *jlxTerm, lines int) {
	t.scroll += lines
	if t.scroll < 0 {
		t.scroll = 0
	}
	frameMarkDirty()
}

// jlxTermPageRows is a page of the terminal's output: what one frame shows,
// less a line to keep the place.
func jlxTermPageRows(t *jlxTerm) int {
	if t.rows > 1 {
		return t.rows - 1
	}
	return 1
}

// jlxTermPad is the D-pad in a terminal. Up from the line or its buttons
// walks into the output; there Up and Down scroll a line, Left and Right a
// page, and Down at the newest line comes back to the line being typed.
func jlxTermPad(w *jlxWindow, button uint8) bool {
	t := w.term
	field := jlxWinID(w, "in")
	switch jlxHitName(jlx.focusID) {
	case "out":
		switch button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			jlxTermScroll(t, 1)
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			if t.scroll <= 0 {
				jlx.focusID = field
				jlx.navFocus = true
				PlayNavSound()
				frameMarkDirty()
				return true
			}
			jlxTermScroll(t, -1)
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			jlxTermScroll(t, jlxTermPageRows(t))
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			jlxTermScroll(t, -jlxTermPageRows(t))
		default:
			return false
		}
		return true
	case "in", "run", "stop", "hist", "clear":
		if button == sdl.CONTROLLER_BUTTON_DPAD_UP {
			jlx.focusID = jlxWinID(w, "out")
			jlx.navFocus = true
			PlayNavSound()
			frameMarkDirty()
			return true
		}
	}
	return false
}

func jlxTermKey(w *jlxWindow, e *sdl.KeyboardEvent, config *Config) bool {
	t := w.term
	ctrl := e.Keysym.Mod&sdl.KMOD_CTRL != 0
	switch e.Keysym.Sym {
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		// Enter runs the line. It presses one of the window's other buttons
		// (Stop, Clear, the title bar's) only when the focus was walked
		// there with the arrows: a button the pointer merely passed over
		// must not swallow the Enter of someone typing.
		switch name := jlxHitName(jlx.focusID); {
		case name == "" || name == "in" || name == "run" || name == "out" || !jlx.navFocus:
			jlxTermSubmit(w, config)
		default:
			return false
		}
	case sdl.K_BACKSPACE:
		t.input = jlxDropLastRune(t.input)
	case sdl.K_TAB:
		jlxTermComplete(t)
	case sdl.K_UP:
		jlxTermHistoryStep(t, -1)
	case sdl.K_DOWN:
		jlxTermHistoryStep(t, 1)
	case sdl.K_PAGEUP:
		jlxTermScroll(t, jlxTermPageRows(t))
	case sdl.K_PAGEDOWN:
		jlxTermScroll(t, -jlxTermPageRows(t))
	case sdl.K_c:
		if !ctrl {
			return false
		}
		jlxTermStop(t)
	case sdl.K_l:
		if !ctrl {
			return false
		}
		jlxTermClear(t)
	default:
		return false
	}
	frameMarkDirty()
	return true
}

// ── Tab completion ───────────────────────────────────────────────────────

// jlxTermBuiltins are the terminal's own commands, offered when the first
// word of a line is completed.
var jlxTermBuiltins = []string{"cd", "clear", "exit", "help", "pwd"}

// jlxTermWordStart is where the word being typed starts: after the last
// space that is not escaped with a backslash.
func jlxTermWordStart(line string) int {
	for i := len(line) - 1; i >= 0; i-- {
		if line[i] == ' ' && (i == 0 || line[i-1] != '\\') {
			return i + 1
		}
	}
	return 0
}

// jlxTermCandidates is what the word being typed could become: the entries
// of the folder it names that start with what is typed (a folder ends in
// "/"), and for the first word of a line the terminal's own commands too.
// dir is the part of the word that names the folder, kept as typed.
func jlxTermCandidates(t *jlxTerm, line string) (dir string, names []string) {
	start := jlxTermWordStart(line)
	word := strings.ReplaceAll(line[start:], `\ `, " ")
	prefix := word
	if i := strings.LastIndex(word, "/"); i >= 0 {
		dir, prefix = word[:i+1], word[i+1:]
	}
	base := jlxTermResolve(t, dir)
	if dir == "" {
		base = t.cwd
	}
	if entries, err := os.ReadDir(base); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			// Hidden files are offered only to someone who typed the dot.
			if !strings.HasPrefix(name, prefix) || (strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".")) {
				continue
			}
			isDir := entry.IsDir()
			if info, err := os.Stat(filepath.Join(base, name)); err == nil {
				isDir = info.IsDir()
			}
			if isDir {
				name += "/"
			}
			names = append(names, name)
			if len(names) >= 200 {
				break
			}
		}
	}
	if dir == "" && strings.TrimSpace(line[:start]) == "" {
		for _, b := range jlxTermBuiltins {
			if strings.HasPrefix(b, prefix) && prefix != "" {
				names = append(names, b)
			}
		}
	}
	return dir, names
}

// jlxTermCommonPrefix is the longest start all the names share.
func jlxTermCommonPrefix(names []string) string {
	if len(names) == 0 {
		return ""
	}
	common := []rune(names[0])
	for _, name := range names[1:] {
		r := []rune(name)
		n := 0
		for n < len(common) && n < len(r) && common[n] == r[n] {
			n++
		}
		common = common[:n]
	}
	return string(common)
}

// jlxTermComplete is Tab: it finishes the word being typed as a path. One
// match is completed (a folder keeps its "/" for the next Tab, a file gets a
// space); several are completed as far as they agree, and when that adds
// nothing they are listed in the output, the way a shell does on a second Tab.
func jlxTermComplete(t *jlxTerm) {
	line := t.input
	start := jlxTermWordStart(line)
	dir, names := jlxTermCandidates(t, line)
	if len(names) == 0 {
		PlayErrorSound()
		return
	}
	typed := strings.ReplaceAll(line[start:], `\ `, " ")
	done := jlxTermCommonPrefix(names)
	if len(names) == 1 && !strings.HasSuffix(done, "/") {
		done += " "
	}
	word := dir + done
	if len(names) > 1 && word == typed {
		shown := names
		more := ""
		if len(shown) > 40 {
			more = "  …"
			shown = shown[:40]
		}
		t.print(strings.Join(shown, "  ") + more)
		return
	}
	// A space inside a name is escaped, so the shell reads one word; the
	// space that ends a finished word is not.
	end := ""
	if strings.HasSuffix(word, " ") {
		word, end = strings.TrimSuffix(word, " "), " "
	}
	t.input = line[:start] + strings.ReplaceAll(word, " ", `\ `) + end
	t.scroll = 0
	PlayNavSound()
	frameMarkDirty()
}

// ── Drawing ──────────────────────────────────────────────────────────────

// jlxWrapKey names one wrapped line: the face it was measured in, its text
// and the width it was cut to.
type jlxWrapKey struct {
	font *ttf.Font
	text string
	w    int32
}

// jlxWrapCache keeps how a line of output was cut into rows. Wrapping
// measures text, and a terminal full of long lines measured about 130 times a
// frame for lines that had not changed since the last one.
var jlxWrapCache = map[jlxWrapKey][]string{}

// jlxWrapRaw cuts one line of output into rows no wider than maxW, by
// characters: output has no words to keep whole, and its spacing matters.
func jlxWrapRaw(config *Config, font, text string, maxW int32, maxRows int) []string {
	key := jlxWrapKey{font: jlxFont(config, font), text: text, w: maxW}
	if rows, ok := jlxWrapCache[key]; ok {
		return rows
	}
	rows := jlxWrapMeasure(config, font, text, maxW, maxRows)
	if len(jlxWrapCache) >= 2048 {
		jlxWrapCache = map[jlxWrapKey][]string{}
	}
	jlxWrapCache[key] = rows
	return rows
}

func jlxWrapMeasure(config *Config, font, text string, maxW int32, maxRows int) []string {
	if jlxTextWidthRaw(config, font, text) <= maxW {
		return []string{text}
	}
	runes := []rune(text)
	var rows []string
	for len(runes) > 0 && len(rows) < maxRows {
		// The longest prefix that fits, found by halving.
		lo, hi := 1, len(runes)
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if jlxTextWidthRaw(config, font, string(runes[:mid])) <= maxW {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		rows = append(rows, string(runes[:lo]))
		runes = runes[lo:]
	}
	return rows
}

func jlxDrawTerm(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	t := w.term
	// A terminal is dark in both themes: the logo tile's navy, with cyan-white
	// output and the prompt in the brand's cyan.
	paper := sdl.Color{R: 5, G: 8, B: 15, A: 255}
	ink := sdl.Color{R: 221, G: 247, B: 255, A: 255}
	dim := sdl.Color{R: 143, G: 160, B: 186, A: 255}
	promptInk := jlxMix(dim, L.accent, 0.55)
	jlxSetColor(r, paper)
	_ = r.FillRect(&body)

	const font = "label"
	lineH := m.lineH[jlxRoleLabel] + jlxS(2)
	running := t.running()
	btnW := func(label string) int32 {
		bw := jlxTextWidth(config, "label", label) + 3*m.pad
		if min := jlxS(56); bw < min {
			bw = min
		}
		return bw
	}
	primary := "Run"
	if running {
		primary = "Stop"
	}
	type termButton struct {
		name, label string
	}
	buttons := []termButton{{strings.ToLower(primary), primary}, {"hist", "History"}, {"clear", "Clear"}}
	total := func() int32 {
		sum := int32(0)
		for _, b := range buttons {
			sum += btnW(b.label) + m.gap
		}
		return sum
	}
	// The line and its buttons share one row while the line keeps jlxS(200)
	// beside them; on a narrower window the buttons take a second row under
	// it, so every button stays on screen and the line keeps its room.
	barRows := int32(1)
	if body.W-2*m.pad-total() < jlxS(200) {
		barRows = 2
	}
	// At the largest text even a row of its own may be too short for all of
	// them: Clear goes first, then History, and the menu says where Clear went.
	for len(buttons) > 1 && total()-m.gap > body.W-2*m.pad {
		buttons = buttons[:len(buttons)-1]
	}
	t.clearHidden = true
	for _, b := range buttons {
		if b.name == "clear" {
			t.clearHidden = false
		}
	}
	barH := barRows*m.btnH + (barRows+1)*m.pad
	out := sdl.Rect{X: body.X + m.pad, Y: body.Y + m.gap, W: body.W - 2*m.pad, H: body.H - barH - m.gap}
	rows := int(out.H / lineH)
	if rows < 1 {
		rows = 1
	}
	t.rows = rows

	// The line being typed is the window's first control: it is where the
	// D-pad starts. Its bar is laid out before anything is drawn.
	bar := sdl.Rect{X: body.X, Y: body.Y + body.H - barH, W: body.W, H: barH}
	fieldW := bar.W - 2*m.pad
	if barRows == 1 {
		fieldW -= total()
	}
	field := sdl.Rect{X: bar.X + m.pad, Y: bar.Y + m.pad, W: fieldW, H: m.btnH}
	fieldID := jlxWinID(w, "in")
	jlxAddHit(fieldID, field, true, func(*Config) {
		jlx.focusID = fieldID
		jlxKeyboardOpen("win")
	})
	outID := jlxWinID(w, "out")
	jlxAddHit(outID, out, true, func(*Config) {
		// A on the output goes back to the newest line and the prompt.
		t.scroll = 0
		jlx.focusID = fieldID
	})

	// Copy the lines in view under the lock; wrap and draw them outside it.
	t.mu.Lock()
	lineCount := len(t.lines)
	live := t.partial
	if live != "" {
		lineCount++
	}
	maxScroll := lineCount - rows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if t.scroll > maxScroll {
		t.scroll = maxScroll
	}
	if t.scroll < 0 {
		t.scroll = 0
	}
	end := lineCount - t.scroll
	start := end - rows
	if start < 0 {
		start = 0
	}
	tail := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		if i < len(t.lines) {
			tail = append(tail, t.lines[i])
		} else {
			// The line still being printed is cleaned like a finished one:
			// a progress bar's carriage returns, colour codes.
			tail = append(tail, termCleanOutput(live))
		}
	}
	t.mu.Unlock()

	// Newest at the bottom: fill the rows from the last line upwards.
	var shown []string
	for i := len(tail) - 1; i >= 0 && len(shown) < rows; i-- {
		parts := jlxWrapRaw(config, font, tail[i], out.W, 6)
		for k := len(parts) - 1; k >= 0 && len(shown) < rows; k-- {
			shown = append(shown, parts[k])
		}
	}
	y := out.Y + out.H - int32(len(shown))*lineH
	for i := len(shown) - 1; i >= 0; i-- {
		jlxTextRaw(r, config, font, shown[i], ink, out.X, y)
		y += lineH
	}
	if jlx.focusID == outID {
		// The output has the focus: a mark down its side, and in the title
		// bar what the pad does here. Nothing is drawn over the output.
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: body.X, Y: out.Y, W: jlxS(3), H: out.H})
		if hintsUseKeyboard() {
			// On a keyboard the arrows are the history: the page keys scroll.
			w.note = jlxHintLine(FooterHint{"PgUp/PgDn", "Scroll"})
		} else {
			w.note = jlxHintLine(FooterHint{"D-pad", "Scroll"}, FooterHint{"B", "Back"})
		}
	} else if t.scroll > 0 {
		w.note = uiT("scrolled back")
	}

	// The input row: prompt and field, then Run or Stop, History and Clear.
	jlxSetColor(r, sdl.Color{R: 11, G: 20, B: 38, A: 255})
	_ = r.FillRect(&bar)
	border := sdl.Color{R: 46, G: 64, B: 91, A: 255}
	if jlx.focusID == fieldID {
		border = L.accent
	}
	jlxPanel(r, field, jlxS(8), paper, border)
	prompt := jlxTermPrompt(t)
	if running {
		prompt = uiT("running") + " " + jlxElapsed(t.job.started) + " "
	}
	textY := jlxMidY(field.Y, field.H, font)
	promptW := jlxTextWidthRaw(config, font, prompt)
	// A prompt may take a third of the field, no more: a long folder name
	// must leave room to type.
	if max := field.W / 3; promptW > max {
		prompt = jlxTailRaw(config, font, prompt, max)
		promptW = jlxTextWidthRaw(config, font, prompt)
	}
	jlxTextRaw(r, config, font, prompt, promptInk, field.X+m.pad, textY)
	// The end of a long line stays in view: the caret is always there.
	typed := t.input
	room := field.W - 3*m.pad - promptW
	for jlxTextWidthRaw(config, font, typed) > room && len(typed) > 0 {
		cut := []rune(typed)
		typed = string(cut[1+len(cut)/8:])
	}
	jlxTextRaw(r, config, font, typed, ink, field.X+m.pad+promptW, textY)
	if jlx.activeWin == w.id {
		// A caret that stands still: a blinking one would need a frame twice
		// a second from a desktop that is otherwise not changing.
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: field.X + m.pad + 2 + promptW + jlxTextWidthRaw(config, font, typed), Y: field.Y + field.H/5, W: 2, H: field.H * 3 / 5})
	}

	bx, buttonY := field.X+field.W+m.gap, field.Y
	if barRows > 1 {
		bx, buttonY = bar.X+m.pad, bar.Y+2*m.pad+m.btnH
	}
	for _, b := range buttons {
		bw := btnW(b.label)
		rect := sdl.Rect{X: bx, Y: buttonY, W: bw, H: field.H}
		switch b.name {
		case "stop":
			jlxWinButton(r, config, L, jlxWinID(w, "stop"), rect, "Stop", true, func(*Config) {
				jlxTermStop(t)
				jlx.focusID = fieldID
			})
		case "run":
			jlxWinButton(r, config, L, jlxWinID(w, "run"), rect, "Run", true, func(c *Config) { jlxTermSubmit(w, c) })
		case "hist":
			jlxWinButton(r, config, L, jlxWinID(w, "hist"), rect, "History", false, func(*Config) { jlxTermHistoryMenu(w) })
		case "clear":
			jlxWinButton(r, config, L, jlxWinID(w, "clear"), rect, "Clear", false, func(*Config) {
				jlxTermClear(t)
				jlx.focusID = fieldID
			})
		}
		bx += bw + m.gap
	}
}
