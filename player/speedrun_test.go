package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSpeedrunFormat(t *testing.T) {
	for _, tc := range []struct {
		ns   int64
		want string
	}{
		{0, "00:00.000"},
		{-5, "00:00.000"},
		{1234 * 1e6, "00:01.234"},
		{3661*1e9 + 250*1e6, "1:01:01.250"},
	} {
		if got := speedrunFormat(tc.ns); got != tc.want {
			t.Fatalf("format(%d) = %q, want %q", tc.ns, got, tc.want)
		}
	}
}

func TestSpeedrunSession(t *testing.T) {
	session := &speedrunSession{Started: 1000, Running: true}
	if _, ok := speedrunAddSplit(session, "", 2000); ok {
		t.Fatal("an unnamed split was accepted")
	}
	delta, ok := speedrunAddSplit(session, "Boss", 6000)
	if !ok || delta != 5000 {
		t.Fatalf("first split = %d, %v", delta, ok)
	}
	delta, ok = speedrunAddSplit(session, "Exit", 9000)
	if !ok || delta != 3000 {
		t.Fatalf("second split = %d, %v", delta, ok)
	}
	if names := speedrunSplitNames(session); len(names) != 2 || names[1] != "Exit" {
		t.Fatalf("names = %v", names)
	}
	// A clock that moves backwards cannot make a split negative.
	if delta, _ := speedrunAddSplit(session, "Late", 100); delta != 0 {
		t.Fatalf("negative delta = %d", delta)
	}
	total, ok := speedrunFinish(session, 12000)
	if !ok || total != 11000 {
		t.Fatalf("finish = %d, %v", total, ok)
	}
	if _, ok := speedrunFinish(session, 13000); ok {
		t.Fatal("a stopped watch finished again")
	}
	if _, ok := speedrunAddSplit(session, "More", 14000); ok {
		t.Fatal("a split was added after finishing")
	}
	if _, ok := speedrunFinish(&speedrunSession{Started: 1, Running: true}, 2); ok {
		t.Fatal("a run without splits finished")
	}
}

func TestSpeedrunBestAndFile(t *testing.T) {
	store := speedrunStore{}
	if !speedrunRecordBest(&store, "Pong", 3000) {
		t.Fatal("the first best was not recorded")
	}
	if speedrunRecordBest(&store, "Pong", 4000) {
		t.Fatal("a slower run replaced the best")
	}
	if !speedrunRecordBest(&store, "Pong", 2000) || store.Best["Pong"] != 2000 {
		t.Fatalf("best = %v", store.Best)
	}
	if speedrunRecordBest(&store, "", 1) {
		t.Fatal("an empty game name was recorded")
	}

	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()

	store.Sessions = map[string]*speedrunSession{}
	store.Sessions["Pong"] = &speedrunSession{Game: "Pong", Started: 10, Running: true}
	if err := speedrunSave(store); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data", speedrunStoreFile)); err != nil {
		t.Fatal(err)
	}
	loaded := speedrunLoad()
	if loaded.Best["Pong"] != 2000 || loaded.Sessions["Pong"] == nil {
		t.Fatalf("loaded = %+v", loaded)
	}
	if handled, code := handleSpeedrunCommand([]string{"--speedrun", "Pong", "status"}); !handled || code != 0 {
		t.Fatalf("status = %v, %d", handled, code)
	}
}
