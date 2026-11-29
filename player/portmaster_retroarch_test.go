package main

import (
	"strings"
	"testing"
)

// The 2048 report (JH-SGEFJ2): a port script started a RetroArch the firmware
// does not keep at /usr/bin.
func TestGameDiagPortRetroArchLine(t *testing.T) {
	matches := []struct{ line, want string }{
		{"/mnt/SDCARD/Data/ports/2048.sh: line 55: /usr/bin/retroarch: No such file or directory", "/usr/bin/retroarch"},
		{"sh: /usr/bin/retroarch: not found", "/usr/bin/retroarch"},
		{"line 3: retroarch: command not found", "retroarch"},
		{"/usr/local/bin/ra64.trimui: No such file or directory", "/usr/local/bin/ra64.trimui"},
	}
	for _, c := range matches {
		m := gameDiagPortRetroArchRe.FindStringSubmatch(c.line)
		if m == nil || m[1] != c.want {
			t.Errorf("%q: got %v, want %q", c.line, m, c.want)
		}
	}
	others := []string{
		"control.txt: line 9: /mnt/SDCARD/System/etc/ex_config: No such file or directory",
		"./game: No such file or directory",
		"retroarch: error while loading shared libraries: libEGL.so.1: cannot open shared object file",
		"data/level1.pak: not found",
	}
	for _, line := range others {
		if m := gameDiagPortRetroArchRe.FindStringSubmatch(line); m != nil {
			t.Errorf("%q matched %v, want no match", line, m)
		}
	}
}

// A /bin and a /usr/bin that are the same folder after their links (a merged
// /usr) must share one cover: a second bind over the same folder would undo
// the first, and a port would lose its RetroArch or its bash.
func TestNsGroupOneCoverPerFolder(t *testing.T) {
	asks := []pmNsAsk{
		{path: "/bin", adds: []pmNsEntry{{name: "bash", to: "/opt/bash"}}, what: "/bin/bash", desc: "a real bash"},
		{path: "/usr/bin", adds: []pmNsEntry{{name: "retroarch", to: "/tmp/ra"}}, what: "/usr/bin/retroarch", desc: "the card's RetroArch"},
	}
	merged := func(string) (string, bool) { return "/usr/bin", true }
	covers, notes := pmNsGroup(asks, merged)
	if len(notes) != 0 || len(covers) != 1 {
		t.Fatalf("merged: %d covers, notes %v", len(covers), notes)
	}
	got := covers[0]
	if got.dir != "/usr/bin" || len(got.adds) != 2 || got.adds[0].name != "bash" || got.adds[1].name != "retroarch" {
		t.Errorf("merged cover: %+v", got)
	}
	if !strings.Contains(got.what, "/bin/bash") || !strings.Contains(got.what, "/usr/bin/retroarch") ||
		!strings.Contains(got.desc, "a real bash") || !strings.Contains(got.desc, "the card's RetroArch") {
		t.Errorf("merged words: %q / %q", got.what, got.desc)
	}

	asIs := func(p string) (string, bool) { return p, true }
	covers, _ = pmNsGroup(asks, asIs)
	if len(covers) != 2 || covers[0].dir != "/bin" || covers[1].dir != "/usr/bin" {
		t.Fatalf("separate folders: %+v", covers)
	}
	if len(covers[1].adds) != 1 || covers[1].adds[0].name != "retroarch" {
		t.Errorf("usr/bin cover: %+v", covers[1])
	}

	missing := func(p string) (string, bool) { return p, p == "/bin" }
	covers, notes = pmNsGroup(asks, missing)
	if len(covers) != 1 || len(notes) != 1 || !strings.Contains(notes[0], "/usr/bin") {
		t.Fatalf("missing /usr/bin: %+v notes %v", covers, notes)
	}
}

func TestNsSetupTextCoversEveryFolder(t *testing.T) {
	covers := []pmNsCover{
		{dir: "/bin", orig: "/tmp/ns/orig-bin", farm: "/tmp/ns/farm-bin", what: "/bin/bash", desc: "a real bash (/opt/bash)"},
		{dir: "/usr/bin", orig: "/tmp/ns/orig-usr-bin", farm: "/tmp/ns/farm-usr-bin",
			what: "/usr/bin/retroarch", desc: "the card's RetroArch (/card/RetroArch/ra64.trimui)"},
	}
	text := pmNsSetupText("/bin/mount", "/bin/umount", "/bin/readlink", covers)
	wants := []string{
		"#!/bin/sh",
		"unset JUKAHUB_NS_HOST",
		"'/bin/readlink' /proc/self/ns/mnt",
		"'/bin/mount' -n -o bind '/bin' '/tmp/ns/orig-bin'",
		"'/bin/mount' -n -o bind '/tmp/ns/farm-bin' '/bin'",
		"'/bin/mount' -n -o bind '/usr/bin' '/tmp/ns/orig-usr-bin'",
		"'/bin/mount' -n -o bind '/tmp/ns/farm-usr-bin' '/usr/bin'",
		"jukahub: /bin/bash is a real bash (/opt/bash) for this launch",
		"jukahub: /usr/bin/retroarch is the card",
		"jukahub: /bin/bash stays the firmware",
		"jukahub: /usr/bin/retroarch stays the firmware",
	}
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("setup text lacks %q:\n%s", want, text)
		}
	}
	// Each cover is unmounted when its read-only remount fails.
	if got := strings.Count(text, "'/bin/umount' -n "); got != len(covers)*3 {
		t.Errorf("%d umounts in the rollback paths, want %d:\n%s", got, len(covers)*3, text)
	}
	if !strings.HasSuffix(text, "exec \"$@\"\n") {
		t.Errorf("setup text does not end in the launch's command:\n%s", text)
	}
}

func TestRetroArchWrapperStartsTheCardOne(t *testing.T) {
	text := portRetroArchWrapperText("/mnt/SDCARD/RetroArch/ra64.trimui")
	for _, want := range []string{
		"#!/bin/sh",
		"ra='/mnt/SDCARD/RetroArch'",
		"HOME=$ra",
		"export HOME",
		"exec '/mnt/SDCARD/RetroArch/ra64.trimui' \"$@\"",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("wrapper lacks %q:\n%s", want, text)
		}
	}
	// The working folder stays the port's, so a core it names relatively
	// still resolves.
	if strings.Contains(text, "cd ") {
		t.Errorf("wrapper changes folder:\n%s", text)
	}
}
