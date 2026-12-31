package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestArcadeAddScore(t *testing.T) {
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	var board arcadeBoard
	for i, tc := range []struct {
		player string
		score  int64
		want   int
	}{{"Ada", 100, 1}, {"Ben", 300, 1}, {"Cy", 300, 2}, {"Dee", 50, 4}} {
		rank, ok := arcadeAddScore(&board, arcadeScore{
			ID: string(rune('a' + i)), Game: "Pong", Player: tc.player, Score: tc.score, At: at.Add(time.Duration(i) * time.Minute),
		})
		if !ok || rank != tc.want {
			t.Fatalf("%s rank = %d, ok = %v, want %d", tc.player, rank, ok, tc.want)
		}
	}
	top := arcadeTop(board, "Pong", 4)
	if len(top) != 4 || top[0].Player != "Ben" || top[1].Player != "Cy" || top[3].Player != "Dee" {
		t.Fatalf("top = %+v", top)
	}
	if other := arcadeTop(board, "Other", 4); len(other) != 0 {
		t.Fatalf("another game's table = %v", other)
	}

	// The same id replaces the old run instead of adding a second entry.
	count := len(board.Scores)
	rank, ok := arcadeAddScore(&board, arcadeScore{
		ID: "a", Game: "Pong", Player: "Ada", Score: 999, At: at.Add(9 * time.Minute),
	})
	if !ok || rank != 1 || len(board.Scores) != count {
		t.Fatalf("retry = %d, %v, %d entries", rank, ok, len(board.Scores))
	}
	if arcadeTop(board, "Pong", 1)[0].Score != 999 {
		t.Fatal("the replaced score was not used")
	}

	if _, ok := arcadeAddScore(&board, arcadeScore{Game: "", Player: "Ada", Score: 1, At: at}); ok {
		t.Fatal("a score with no game was accepted")
	}
}

func TestArcadeBoardFile(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()

	board := arcadeBoard{}
	if _, ok := arcadeAddScore(&board, arcadeScore{Game: "Pong", Player: "Ada", Score: 42, At: time.Now()}); !ok {
		t.Fatal("add failed")
	}
	if err := arcadeSaveBoard(board); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data", arcadeBoardFile)); err != nil {
		t.Fatal(err)
	}
	loaded := arcadeLoadBoard()
	if len(loaded.Scores) != 1 || loaded.Scores[0].Score != 42 {
		t.Fatalf("loaded = %+v", loaded)
	}
	if handled, code := handleArcadeTopCommand([]string{"--arcade-top", "Pong"}); !handled || code != 0 {
		t.Fatalf("top = %v, %d", handled, code)
	}
}
