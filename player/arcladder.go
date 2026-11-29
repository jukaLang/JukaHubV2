package main

// arcladder.go — the local half of a LAN arcade leaderboard: a bounded,
// deterministic score table for JukaHub's own games. Ranking is pure; the CLI
// persists one JSON file beside the other data files. Sharing the table with
// other machines is deliberately not part of this step.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	arcadeBoardFile  = "arcade-leaderboard.json"
	arcadeBoardCap   = 5000
	arcadeTopDefault = 10
)

type arcadeScore struct {
	ID     string    `json:"id"`
	Game   string    `json:"game"`
	Player string    `json:"player"`
	Score  int64     `json:"score"`
	At     time.Time `json:"at"`
}

type arcadeBoard struct {
	Scores []arcadeScore `json:"scores"`
}

// arcadeScoreLess orders a score before another when it is higher, or — on a
// tie — was set earlier, or — on a full tie — has the earlier id. Every rule
// is stable across restarts and machines.
func arcadeScoreLess(a, b arcadeScore) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	if !a.At.Equal(b.At) {
		return a.At.Before(b.At)
	}
	return a.ID < b.ID
}

// arcadeAddScore inserts one score and returns its one-based rank in that
// game's table. A repeated id replaces the earlier entry, so a retry after a
// lost reply cannot double-count a run.
func arcadeAddScore(board *arcadeBoard, entry arcadeScore) (int, bool) {
	entry.Game = strings.TrimSpace(entry.Game)
	entry.Player = strings.TrimSpace(entry.Player)
	if entry.Game == "" || entry.Player == "" || entry.Score < 0 {
		return 0, false
	}
	if strings.TrimSpace(entry.ID) == "" {
		entry.ID = strconv.FormatInt(entry.At.UnixNano(), 10) + "-" + entry.Player
	}
	kept := board.Scores[:0]
	replaced := false
	for _, old := range board.Scores {
		if old.ID == entry.ID {
			replaced = true
			continue
		}
		kept = append(kept, old)
	}
	board.Scores = append(kept, entry)
	if len(board.Scores) > arcadeBoardCap {
		// Drop the weakest scores across all games, not the newest entries.
		sort.SliceStable(board.Scores, func(i, j int) bool { return arcadeScoreLess(board.Scores[i], board.Scores[j]) })
		board.Scores = board.Scores[:arcadeBoardCap]
	}
	rank := 0
	for _, s := range arcadeTop(*board, entry.Game, arcadeBoardCap) {
		rank++
		if s.ID == entry.ID {
			return rank, true
		}
	}
	return 0, replaced
}

// arcadeTop returns the best n scores of one game in rank order. An empty
// game name means every game.
func arcadeTop(board arcadeBoard, game string, n int) []arcadeScore {
	var list []arcadeScore
	for _, s := range board.Scores {
		if game == "" || s.Game == game {
			list = append(list, s)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return arcadeScoreLess(list[i], list[j]) })
	if n > 0 && len(list) > n {
		list = list[:n]
	}
	return list
}

func arcadeBoardPath() string { return filepath.Join("data", arcadeBoardFile) }

func arcadeLoadBoard() arcadeBoard {
	data, err := os.ReadFile(arcadeBoardPath())
	if err != nil {
		return arcadeBoard{}
	}
	var board arcadeBoard
	if err := json.Unmarshal(data, &board); err != nil {
		return arcadeBoard{}
	}
	return board
}

func arcadeSaveBoard(board arcadeBoard) error {
	if err := os.MkdirAll(filepath.Dir(arcadeBoardPath()), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(board, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(arcadeBoardPath(), data, 0o644)
}

// handleArcadeScoreCommand handles
// `JukaHub --arcade-score <game> <player> <score>`.
func handleArcadeScoreCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--arcade-score" {
		return false, 0
	}
	if len(args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --arcade-score <game> <player> <score>")
		return true, 2
	}
	score, err := strconv.ParseInt(args[3], 10, 64)
	if err != nil || score < 0 {
		fmt.Fprintln(os.Stderr, "JukaHub: arcade score:", err)
		return true, 1
	}
	board := arcadeLoadBoard()
	rank, ok := arcadeAddScore(&board, arcadeScore{
		Game: args[1], Player: args[2], Score: score, At: time.Now(),
	})
	if !ok {
		fmt.Fprintln(os.Stderr, "JukaHub: arcade score: game, player and score are required")
		return true, 1
	}
	if err := arcadeSaveBoard(board); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: arcade score:", err)
		return true, 1
	}
	fmt.Printf("Rank %d for %s\n", rank, strings.TrimSpace(args[2]))
	return true, 0
}

// handleArcadeTopCommand handles `JukaHub --arcade-top <game> [n]`.
func handleArcadeTopCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--arcade-top" {
		return false, 0
	}
	if len(args) < 2 || len(args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --arcade-top <game> [n]")
		return true, 2
	}
	n := arcadeTopDefault
	if len(args) == 3 {
		parsed, err := strconv.Atoi(args[2])
		if err != nil || parsed <= 0 {
			fmt.Fprintln(os.Stderr, "JukaHub: arcade top: n must be a positive number")
			return true, 1
		}
		n = parsed
	}
	for i, s := range arcadeTop(arcadeLoadBoard(), args[1], n) {
		fmt.Printf("%d\t%d\t%s\t%s\n", i+1, s.Score, s.Player, s.At.Format("2006-01-02 15:04"))
	}
	return true, 0
}
