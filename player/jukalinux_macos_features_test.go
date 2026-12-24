package main

// jukalinux_macos_features_test.go — the macOS-style desktop features added
// together: Spotlight-style arithmetic in Search, Quick Look in Files,
// Calculator's history tape, and the Super+Shift+3 screenshot shortcut.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestJlxSearchMathEvaluates checks the arithmetic Search understands and the
// words it leaves alone.
func TestJlxSearchMathEvaluates(t *testing.T) {
	cases := []struct {
		query string
		want  string
	}{
		{"2+3*4", "14"},
		{"(2+3)*4", "20"},
		{"10/4", "2.5"},
		{"2^3", "8"},
		{"2^3^2", "512"},
		{"50%", "0.5"},
		{"7 x 6", "42"},
		{"8 ÷ 2", "4"},
		{"-3 + 5", "2"},
		{" ( 1.5 + 2.5 ) / 2 ", "2"},
		{"0.1+0.2", "0.3"},
	}
	for _, c := range cases {
		got, ok := jlxSearchMath(c.query)
		if !ok || got != c.want {
			t.Errorf("jlxSearchMath(%q) = %q, %v; want %q, true", c.query, got, ok, c.want)
		}
	}
	bad := []string{"", "   ", "calc", "fir", "2048", "2+", "+2+", "(2+3", "2..3", "1/0", "1/(2-2)", "2+cat", "*", "10%+", "0/0"}
	for _, q := range bad {
		if got, ok := jlxSearchMath(q); ok {
			t.Errorf("jlxSearchMath(%q) = %q, true; want no result", q, got)
		}
	}
}

// TestJlxSearchMathIsTheFirstResult types a sum into Search: the answer is the
// first row, and Enter opens Calculator the way a row press does.
func TestJlxSearchMathIsTheFirstResult(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")

	jlxOpenSearch(cfg, "2+3*4")
	w := jlxActiveWindow()
	if w == nil || w.kind != jlxWinLibrary || w.library == nil {
		t.Fatal("Search did not open the All apps window")
	}
	rows := jlxLibraryRows(w, cfg)
	if len(rows) == 0 || rows[0].Name != "= 14" || rows[0].Internal != "calc" {
		t.Fatalf("search \"2+3*4\" rows start with %+v, want first row \"= 14\" for Calculator", rows)
	}
	g.frame()
	if _, ok := jlxNavByID(jlxWinID(w, "row:0")); !ok {
		t.Fatal("the math result is not a row the pad can reach")
	}
	jlxLibraryEnter(w, cfg)
	top := jlxActiveWindow()
	if top == nil || top.kind != jlxWinCalc {
		t.Fatalf("Enter on the math result opened %v, want Calculator", top)
	}
}

// TestJlxSearchPlainWordStaysASearch checks that a word is not turned into a
// calculator row, and still finds the Calculator app by name.
func TestJlxSearchPlainWordStaysASearch(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")

	jlxOpenSearch(cfg, "calc")
	w := jlxActiveWindow()
	if w == nil || w.kind != jlxWinLibrary || w.library == nil {
		t.Fatal("Search did not open the All apps window")
	}
	found := false
	for _, row := range jlxLibraryRows(w, cfg) {
		if row.Internal == "calc" && strings.HasPrefix(row.Name, "= ") {
			t.Fatalf("the word \"calc\" produced a math result row %+v", row)
		}
		if row.Internal == "calc" && row.Name == "Calculator" {
			found = true
		}
	}
	if !found {
		t.Fatal("searching \"calc\" did not find the Calculator app")
	}
}

// TestJlxFilesQuickLookPreviewsText drives Space on a Files row: the card
// shows the file's first lines and its size, is modal for the pad and keys,
// closes on Space, and its Open button opens the file in the Text Editor.
func TestJlxFilesQuickLookPreviewsText(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	home := jlxTestUser(t, "u1", "Stepan")
	if err := os.WriteFile(filepath.Join(home, "notes.txt"), []byte("alpha\nbeta\tgamma\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	jlxOpenFiles(cfg, home)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles || w.files == nil {
		t.Fatal("Files did not open")
	}
	jlxFilesWait(w.files)
	g.frame()
	jlxFilesFocusName(w, "notes.txt")
	g.frame()

	if !jlxTestFileKey(cfg, sdl.K_SPACE, 0) {
		t.Fatal("Space was not taken in Files")
	}
	if !jlx.quickLook.open {
		t.Fatal("Space on a file did not open Quick Look")
	}
	if jlx.quickLook.title != "notes.txt" {
		t.Fatalf("Quick Look title is %q, want notes.txt", jlx.quickLook.title)
	}
	if !strings.Contains(jlx.quickLook.body, "alpha") || !strings.Contains(jlx.quickLook.body, "beta    gamma") {
		t.Fatalf("Quick Look body is %q, want the file's lines with the tab as spaces", jlx.quickLook.body)
	}
	if jlx.quickLook.info == "" {
		t.Fatal("Quick Look shows no size and date")
	}
	g.frame()
	if !strings.HasPrefix(jlx.focusID, "ql:") {
		t.Fatalf("the pad's scope inside Quick Look is %q", jlx.focusID)
	}
	for _, id := range []string{"ql:open", "ql:close"} {
		if _, ok := jlxNavByID(id); !ok {
			t.Fatalf("Quick Look draws no %q control", id)
		}
	}

	// Space closes it and the Files row has the focus back.
	if !jlxTestFileKey(cfg, sdl.K_SPACE, 0) {
		t.Fatal("Space was not taken by Quick Look")
	}
	if jlx.quickLook.open {
		t.Fatal("Space did not close Quick Look")
	}
	if !strings.HasPrefix(jlx.focusID, jlxWinPrefix(w)+"row:") {
		t.Fatalf("after closing, the focus is %q, want the Files row", jlx.focusID)
	}

	// Space again, then A on Open hands the file to the Text Editor.
	if !jlxTestFileKey(cfg, sdl.K_SPACE, 0) || !jlx.quickLook.open {
		t.Fatal("Space did not open Quick Look again")
	}
	g.frame()
	g.walk("ql:open")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if jlx.quickLook.open {
		t.Fatal("Open did not close Quick Look")
	}
	top := jlxActiveWindow()
	if top == nil || top.kind != jlxWinEdit || top.edit == nil {
		t.Fatalf("Open in Quick Look opened %v, want the Text Editor", top)
	}
	if filepath.Clean(top.edit.path) != filepath.Join(home, "notes.txt") {
		t.Fatalf("the editor opened %q, want notes.txt", top.edit.path)
	}
}

// TestJlxQuickLookFolderBinaryMenuAndClose covers the other previews and the
// ways out: a folder's entries, a binary file's note, the Files window menu's
// Quick Look row, B, Esc and closing the Files window.
func TestJlxQuickLookFolderBinaryMenuAndClose(t *testing.T) {
	g := newJlxTestRig(t, 1024, 768, 4.0, true, true)
	cfg := g.cfg
	home := jlxTestUser(t, "u1", "Stepan")
	if err := os.MkdirAll(filepath.Join(home, "Docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "Docs", "child.txt"), []byte("child"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "blob.bin"), []byte{0, 1, 2, 0}, 0o644); err != nil {
		t.Fatal(err)
	}

	jlxOpenFiles(cfg, home)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles || w.files == nil {
		t.Fatal("Files did not open")
	}
	jlxFilesWait(w.files)
	g.frame()

	// A folder preview lists what is inside it.
	jlxFilesFocusName(w, "Docs")
	g.frame()
	jlxWinMenu(w, 16, 16)
	if !jlx.menu.open {
		t.Fatal("the Files window menu did not open")
	}
	idx := -1
	for i, it := range jlx.menu.items {
		if it.label == "Quick Look" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("the Files window menu has no Quick Look row")
	}
	jlx.menu.items[idx].act(cfg)
	if !jlx.quickLook.open {
		t.Fatal("Quick Look in the window menu did not open the card")
	}
	if !strings.Contains(jlx.quickLook.body, "child.txt") {
		t.Fatalf("the folder preview shows %q, want child.txt", jlx.quickLook.body)
	}
	if !strings.Contains(jlx.quickLook.info, "1") {
		t.Fatalf("the folder preview's info is %q, want one item", jlx.quickLook.info)
	}
	g.frame()
	g.press(sdl.CONTROLLER_BUTTON_B)
	if jlx.quickLook.open {
		t.Fatal("B did not close Quick Look")
	}

	// A binary file has no text preview, and says so instead of guessing.
	jlxFilesFocusName(w, "blob.bin")
	g.frame()
	if !jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_SPACE}}, cfg) {
		t.Fatal("Space was not taken on the binary file")
	}
	if !jlx.quickLook.open || jlx.quickLook.body != "" || jlx.quickLook.note == "" {
		t.Fatalf("binary preview = open:%v body:%q note:%q, want open with a note", jlx.quickLook.open, jlx.quickLook.body, jlx.quickLook.note)
	}
	g.frame()
	jlxTestFileKey(cfg, sdl.K_ESCAPE, 0)
	if jlx.quickLook.open {
		t.Fatal("Esc did not close Quick Look")
	}

	// Closing the Files window closes its preview too.
	jlxTestFileKey(cfg, sdl.K_SPACE, 0)
	if !jlx.quickLook.open {
		t.Fatal("Space did not open Quick Look before the window closed")
	}
	jlxWinClose(w, cfg)
	if jlx.quickLook.open {
		t.Fatal("closing the Files window left Quick Look open")
	}
	if len(jlx.wins) != 0 {
		t.Fatalf("%d windows are open after closing Files, want 0", len(jlx.wins))
	}
}

// TestJlxCalcHistoryTape checks the sums Calculator keeps: each one finished
// with "=" is on the tape, the window menu's History row lists them newest
// first, picking one recalls its answer, and an error does not erase them.
func TestJlxCalcHistoryTape(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")

	jlxOpenCalc(cfg)
	w := jlxActiveWindow()
	if w == nil || w.kind != jlxWinCalc || w.calc == nil {
		t.Fatal("Calculator did not open")
	}
	for _, k := range []string{"2", "+", "3", "="} {
		jlxCalcPress(w.calc, k)
	}
	if w.calc.display != "5" {
		t.Fatalf("2 + 3 shows %q, want 5", w.calc.display)
	}
	if len(w.calc.history) != 1 || w.calc.history[0] != "2 + 3 = 5" {
		t.Fatalf("history = %v, want [2 + 3 = 5]", w.calc.history)
	}
	for _, k := range []string{"x", "4", "="} {
		jlxCalcPress(w.calc, k)
	}
	if w.calc.display != "20" || len(w.calc.history) != 2 || w.calc.history[1] != "5 x 4 = 20" {
		t.Fatalf("after 5 x 4: display %q, history %v", w.calc.display, w.calc.history)
	}

	jlxWinMenu(w, 16, 16)
	if !jlx.menu.open {
		t.Fatal("the Calculator window menu did not open")
	}
	hist := -1
	for i, it := range jlx.menu.items {
		if it.label == "History" {
			hist = i
			break
		}
	}
	if hist < 0 {
		t.Fatal("the Calculator window menu has no History row")
	}
	jlx.menu.items[hist].act(cfg)
	if !jlx.menu.open || jlx.menu.title != uiT("History") {
		t.Fatalf("History opened menu %q (open:%v)", jlx.menu.title, jlx.menu.open)
	}
	if len(jlx.menu.items) != 2 || jlx.menu.items[0].label != "5 x 4 = 20" || !jlx.menu.items[0].raw {
		t.Fatalf("History items = %+v, want the newest sum first, drawn as written", jlx.menu.items)
	}
	jlx.menu.items[0].act(cfg)
	if w.calc.display != "20" || w.calc.fresh != true {
		t.Fatalf("recalling the newest answer shows %q (fresh %v), want 20", w.calc.display, w.calc.fresh)
	}
	jlxCalcRecall(w.calc, 0)
	if w.calc.display != "5" {
		t.Fatalf("recalling 2 + 3's answer shows %q, want 5", w.calc.display)
	}

	// An error keeps the tape.
	for _, k := range []string{"9", "/", "0", "="} {
		jlxCalcPress(w.calc, k)
	}
	if w.calc.display != "Error" {
		t.Fatalf("9 / 0 shows %q, want Error", w.calc.display)
	}
	if len(w.calc.history) != 2 {
		t.Fatalf("an error cleared the tape: %v", w.calc.history)
	}
	jlxWinMenu(w, 16, 16)
	hist = -1
	for i, it := range jlx.menu.items {
		if it.label == "History" {
			hist = i
			break
		}
	}
	if hist < 0 {
		t.Fatal("History is gone from the window menu after an error")
	}
}

// TestJlxScreenshotShortcutSuperShift3 checks the macOS screenshot chord: it
// asks for a screenshot of the next frame and does not switch workspace, while
// plain Super+3 still goes to workspace 3.
func TestJlxScreenshotShortcutSuperShift3(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")
	jlx.workspace = 0
	old := screenshotRequested
	screenshotRequested = false
	defer func() { screenshotRequested = old }()

	if !jlxTestFileKey(cfg, sdl.K_3, sdl.KMOD_GUI|sdl.KMOD_SHIFT) {
		t.Fatal("Super+Shift+3 was not taken")
	}
	if !screenshotRequested {
		t.Fatal("Super+Shift+3 did not ask for a screenshot")
	}
	if jlx.workspace != 0 {
		t.Fatalf("Super+Shift+3 switched to workspace %d, want 0", jlx.workspace)
	}

	screenshotRequested = false
	if !jlxTestFileKey(cfg, sdl.K_3, sdl.KMOD_GUI) {
		t.Fatal("Super+3 was not taken")
	}
	if jlx.workspace != 2 {
		t.Fatalf("Super+3 went to workspace %d, want 2", jlx.workspace)
	}
	if screenshotRequested {
		t.Fatal("plain Super+3 took a screenshot")
	}
}
