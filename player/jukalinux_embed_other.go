//go:build !linux || !cgo

package main

// jukalinux_embed_other.go — the fallback where native window embedding is
// unavailable (Windows, macOS, Android, handheld KMSDRM builds without cgo).
// Installed desktop programs run in their own window and stay listed in Tasks.

import "github.com/veandco/go-sdl2/sdl"

func init() {
	jlxEmbed = jlxEmbedDriver{
		supported: func() bool { return false },
		parent:    func() (uintptr, uintptr, bool) { return 0, 0, false },
		find:      func(int) (uintptr, bool) { return 0, false },
		attach:    func(uintptr, uintptr, sdl.Rect) bool { return false },
		place:     func(uintptr, uintptr, sdl.Rect) {},
		show:      func(uintptr, bool) {},
		focus:     func(uintptr, uintptr) {},
		close:     func(uintptr) {},
	}
}
