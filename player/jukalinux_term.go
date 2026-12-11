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
)

const (
	// A terminal keeps this much scrollback; past jlxTermMaxLines the oldest
	// lines go, down to jlxTermKeepLines.
	jlxTermMaxLines  = 2400
	jlxTermKeepLines = 2000
	jlxTermHistory   = 50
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

	input   string
	cwd     string
	history []string
	histPos int
	// scroll is how many lines up from the newest the view is.
	scroll int
	job    *jlxTermJob
}

// Write takes the running command's output. Whole lines go to the
// scrollback; the rest waits for its newline.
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
	frameMarkDirty()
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
	w.term.print("JukaLinux terminal. Type a command and press Enter; help lists what it knows itself.")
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
		frameMarkDirty()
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
	target := arg
	switch {
	case arg == "" || arg == "~":
		target = jlxTermHome()
	case strings.HasPrefix(arg, "~/"):
		target = filepath.Join(jlxTermHome(), arg[2:])
	case !filepath.IsAbs(arg):
		target = filepath.Join(t.cwd, arg)
	}
	target = filepath.Clean(target)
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
		t.mu.Lock()
		t.lines = nil
		t.partial = ""
		t.mu.Unlock()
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
		t.print("Ctrl+C or Stop ends the running command. Open another terminal to run something beside it.")
		return
	}
	jlxTermStart(t, line, func(ctx context.Context) *exec.Cmd {
		return termShellCommand(ctx, line)
	})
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
		case name == "" || name == "in" || name == "run" || !jlx.navFocus:
			jlxTermSubmit(w, config)
		default:
			return false
		}
	case sdl.K_BACKSPACE:
		t.input = jlxDropLastRune(t.input)
	case sdl.K_UP:
		jlxTermHistoryStep(t, -1)
	case sdl.K_DOWN:
		jlxTermHistoryStep(t, 1)
	case sdl.K_PAGEUP:
		t.scroll += 8
	case sdl.K_PAGEDOWN:
		t.scroll -= 8
	case sdl.K_c:
		if !ctrl {
			return false
		}
		jlxTermStop(t)
	case sdl.K_l:
		if !ctrl {
			return false
		}
		t.mu.Lock()
		t.lines = nil
		t.partial = ""
		t.mu.Unlock()
	default:
		return false
	}
	frameMarkDirty()
	return true
}

// jlxWrapRaw cuts one line of output into rows no wider than maxW, by
// characters: output has no words to keep whole, and its spacing matters.
func jlxWrapRaw(config *Config, font, text string, maxW int32, maxRows int) []string {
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
	t := w.term
	// A terminal is dark in both themes.
	paper := sdl.Color{R: 6, G: 12, B: 10, A: 255}
	ink := sdl.Color{R: 208, G: 236, B: 220, A: 255}
	dim := sdl.Color{R: 122, G: 160, B: 142, A: 255}
	jlxSetColor(r, paper)
	_ = r.FillRect(&body)

	const font = "label"
	lineH := jlxLineH(config, font) + 2
	if lineH < 8 {
		lineH = 8
	}
	const barH = 40
	out := sdl.Rect{X: body.X + 10, Y: body.Y + 6, W: body.W - 20, H: body.H - barH - 10}
	rows := int(out.H / lineH)
	if rows < 1 {
		rows = 1
	}

	// Copy the lines in view under the lock; wrap and draw them outside it.
	t.mu.Lock()
	total := len(t.lines)
	live := t.partial
	if live != "" {
		total++
	}
	maxScroll := total - rows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if t.scroll > maxScroll {
		t.scroll = maxScroll
	}
	if t.scroll < 0 {
		t.scroll = 0
	}
	end := total - t.scroll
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
	if t.scroll > 0 {
		jlxRightText(r, config, "caption", "scrolled back", dim, out.X+out.W, out.Y)
	}

	// The input row: prompt and field, then Run or Stop, and Clear.
	bar := sdl.Rect{X: body.X, Y: body.Y + body.H - barH, W: body.W, H: barH}
	jlxSetColor(r, sdl.Color{R: 14, G: 26, B: 21, A: 255})
	_ = r.FillRect(&bar)
	running := t.running()
	btnW := int32(64)
	field := sdl.Rect{X: bar.X + 8, Y: bar.Y + 5, W: bar.W - 16 - 2*(btnW+6), H: barH - 10}
	fieldID := jlxWinID(w, "in")
	border := sdl.Color{R: 40, G: 70, B: 58, A: 255}
	if jlx.focusID == fieldID {
		border = L.accent
	}
	jlxPanel(r, field, 8, paper, border)
	prompt := jlxTermPrompt(t)
	if running {
		prompt = "running " + jlxElapsed(t.job.started) + " "
	}
	textY := field.Y + (field.H-jlxLineH(config, font))/2
	promptW := jlxTextWidthRaw(config, font, prompt)
	jlxTextRaw(r, config, font, prompt, dim, field.X+10, textY)
	// The end of a long line stays in view: the caret is always there.
	typed := t.input
	room := field.W - 28 - promptW
	for jlxTextWidthRaw(config, font, typed) > room && len(typed) > 0 {
		cut := []rune(typed)
		typed = string(cut[1+len(cut)/8:])
	}
	jlxTextRaw(r, config, font, typed, ink, field.X+10+promptW, textY)
	if jlx.activeWin == w.id && time.Now().UnixMilli()/530%2 == 0 {
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: field.X + 12 + promptW + jlxTextWidthRaw(config, font, typed), Y: field.Y + 6, W: 2, H: field.H - 12})
	}
	jlxAddHit(fieldID, field, true, func(*Config) {
		jlx.focusID = fieldID
		jlxKeyboardOpen("win")
	})

	bx := field.X + field.W + 6
	if running {
		jlxWinButton(r, config, L, jlxWinID(w, "stop"), sdl.Rect{X: bx, Y: field.Y, W: btnW, H: field.H}, "Stop", true, func(*Config) {
			jlxTermStop(t)
			jlx.focusID = fieldID
		})
	} else {
		jlxWinButton(r, config, L, jlxWinID(w, "run"), sdl.Rect{X: bx, Y: field.Y, W: btnW, H: field.H}, "Run", true, func(c *Config) { jlxTermSubmit(w, c) })
	}
	jlxWinButton(r, config, L, jlxWinID(w, "clear"), sdl.Rect{X: bx + btnW + 6, Y: field.Y, W: btnW, H: field.H}, "Clear", false, func(*Config) {
		t.mu.Lock()
		t.lines = nil
		t.partial = ""
		t.mu.Unlock()
		jlx.focusID = fieldID
	})
}
