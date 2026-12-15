package main

// jukalinux_drop_test.go — a file dragged onto the window with the desktop up.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestJukaLinuxDropLandsOnTheDesktop(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, false, true)
	jlxTestUser(t, "u1", "Stepan")
	dir := t.TempDir()

	// A folder dropped on the desktop opens Files at that folder.
	if !jlxDropFile(g.cfg, dir) {
		t.Fatal("the desktop did not take a dropped folder")
	}
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles {
		t.Fatal("a dropped folder did not open the Files window")
	}
	if w.files == nil || w.files.dir != dir {
		t.Fatalf("Files shows %q, not the dropped folder %q", w.files.dir, dir)
	}

	// A text file dropped on the desktop opens in the editor.
	text := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(text, []byte("a dropped note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pollDropEvent(g.cfg, &sdl.DropEvent{Type: sdl.DROPFILE, File: text})
	w = jlxWinTop()
	if w == nil || w.kind != jlxWinEdit || w.edit == nil || w.edit.path != text {
		t.Fatal("a dropped text file did not open in the editor")
	}

	// A .jpeg picture dropped on the desktop opens in the JukaHub window's
	// picture viewer, even when it is larger than the Text Editor's limit.
	closeImageViewer()
	defer closeImageViewer()
	jpeg := filepath.Join(dir, "photo.jpeg")
	jlxTestWriteJPEG(t, jpeg, jlxEditMaxBytes+1024)
	pollDropEvent(g.cfg, &sdl.DropEvent{Type: sdl.DROPFILE, File: jpeg})
	v := jlxViewWindow()
	if v == nil {
		t.Fatal("a dropped .jpeg did not bring up the JukaHub window")
	}
	if jlx.activeWin != v.id {
		t.Fatal("a dropped .jpeg left the JukaHub window behind")
	}
	jlxTestWaitPicture(t, "dropped .jpeg", jpeg)

	// A file that does not exist says so instead of doing nothing.
	jlxDropFile(g.cfg, filepath.Join(dir, "gone.txt"))
	if !jlx.noticeBad {
		t.Fatal("a drop of a missing file gave no warning")
	}

	// With the desktop down the drop is JukaHub's own again.
	jlx.active = false
	if jlxDropFile(g.cfg, dir) {
		t.Fatal("a drop was taken with the desktop down")
	}
}
