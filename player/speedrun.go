package main

// speedrun.go — a stopwatch with splits and a saved personal best for
// JukaHub's own games. The timing maths is pure (all instants are Unix
// nanoseconds), so it can be tested without sleeping. The CLI keeps one JSON
// file beside the other data files; nothing here reads a game's memory, which
// is what a real auto-splitter would need.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const speedrunStoreFile = "speedruns.json"

type speedrunSplit struct {
	Name string `json:"name"`
	At   int64  `json:"at"` // nanoseconds since the start
}

type speedrunSession struct {
	Game    string          `json:"game"`
	Started int64           `json:"started"` // Unix nanoseconds
	Splits  []speedrunSplit `json:"splits"`
	Running bool            `json:"running"`
}

type speedrunStore struct {
	Sessions map[string]*speedrunSession `json:"sessions"`
	Best     map[string]int64            `json:"best"`
}

// speedrunFormat renders a duration as MM:SS.mmm, or H:MM:SS.mmm past an hour.
func speedrunFormat(ns int64) string {
	if ns < 0 {
		ns = 0
	}
	ms := ns / 1e6
	hours := ms / 3600000
	ms -= hours * 3600000
	minutes := ms / 60000
	ms -= minutes * 60000
	seconds := ms / 1000
	ms -= seconds * 1000
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d.%03d", hours, minutes, seconds, ms)
	}
	return fmt.Sprintf("%02d:%02d.%03d", minutes, seconds, ms)
}

// speedrunAddSplit records a split and returns the time since the previous
// one. A split with no name, or on a stopped watch, is refused.
func speedrunAddSplit(s *speedrunSession, name string, now int64) (int64, bool) {
	if s == nil || !s.Running || strings.TrimSpace(name) == "" {
		return 0, false
	}
	previous := int64(0)
	if len(s.Splits) > 0 {
		previous = s.Splits[len(s.Splits)-1].At
	}
	at := now - s.Started
	if at < previous {
		at = previous
	}
	s.Splits = append(s.Splits, speedrunSplit{Name: strings.TrimSpace(name), At: at})
	return at - previous, true
}

// speedrunFinish stops the watch and returns the total. A watch that was
// never started, or has no splits, is not a run.
func speedrunFinish(s *speedrunSession, now int64) (int64, bool) {
	if s == nil || !s.Running || len(s.Splits) == 0 {
		return 0, false
	}
	s.Running = false
	total := now - s.Started
	if total < s.Splits[len(s.Splits)-1].At {
		total = s.Splits[len(s.Splits)-1].At
	}
	return total, true
}

// speedrunRecordBest keeps only the fastest completed run. A zero previous
// best means no run was recorded yet.
func speedrunRecordBest(store *speedrunStore, game string, total int64) bool {
	if store == nil || game == "" || total <= 0 {
		return false
	}
	if store.Best == nil {
		store.Best = map[string]int64{}
	}
	old := store.Best[game]
	if old > 0 && old <= total {
		return false
	}
	store.Best[game] = total
	return true
}

func speedrunStorePath() string { return filepath.Join("data", speedrunStoreFile) }

func speedrunLoad() speedrunStore {
	data, err := os.ReadFile(speedrunStorePath())
	if err != nil {
		return speedrunStore{}
	}
	var store speedrunStore
	if err := json.Unmarshal(data, &store); err != nil {
		return speedrunStore{}
	}
	if store.Sessions == nil {
		store.Sessions = map[string]*speedrunSession{}
	}
	if store.Best == nil {
		store.Best = map[string]int64{}
	}
	return store
}

func speedrunSave(store speedrunStore) error {
	if err := os.MkdirAll(filepath.Dir(speedrunStorePath()), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(speedrunStorePath(), data, 0o644)
}

// handleSpeedrunCommand handles
// `JukaHub --speedrun <game> <start|split|status|finish|reset> [split name]`.
func handleSpeedrunCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--speedrun" {
		return false, 0
	}
	if len(args) < 3 || len(args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --speedrun <game> <start|split|status|finish|reset> [split name]")
		return true, 2
	}
	game := strings.TrimSpace(args[1])
	verb := strings.ToLower(strings.TrimSpace(args[2]))
	if game == "" {
		fmt.Fprintln(os.Stderr, "JukaHub: speedrun: a game name is required")
		return true, 1
	}
	store := speedrunLoad()
	now := time.Now().UnixNano()
	switch verb {
	case "start":
		store.Sessions[game] = &speedrunSession{Game: game, Started: now, Running: true}
		fmt.Printf("Started %s\n", game)
	case "split":
		label := ""
		if len(args) == 4 {
			label = args[3]
		}
		delta, ok := speedrunAddSplit(store.Sessions[game], label, now)
		if !ok {
			fmt.Fprintln(os.Stderr, "JukaHub: speedrun: start a run and give the split a name")
			return true, 1
		}
		fmt.Printf("%s: %s (+%s)\n", label, speedrunFormat(store.Sessions[game].Splits[len(store.Sessions[game].Splits)-1].At), speedrunFormat(delta))
	case "finish":
		total, ok := speedrunFinish(store.Sessions[game], now)
		if !ok {
			fmt.Fprintln(os.Stderr, "JukaHub: speedrun: no run with splits to finish")
			return true, 1
		}
		if speedrunRecordBest(&store, game, total) {
			fmt.Printf("Finished in %s — personal best!\n", speedrunFormat(total))
		} else {
			fmt.Printf("Finished in %s\n", speedrunFormat(total))
		}
	case "splits":
		names := speedrunSplitNames(store.Sessions[game])
		if len(names) == 0 {
			fmt.Println("no splits yet")
		}
		for i, name := range names {
			fmt.Printf("%d\t%s\n", i+1, name)
		}
	case "reset":
		delete(store.Sessions, game)
		fmt.Printf("Reset %s\n", game)
	case "status":
		session := store.Sessions[game]
		if session == nil || !session.Running {
			fmt.Printf("%s: not running; best %s\n", game, speedrunFormat(store.Best[game]))
			break
		}
		fmt.Printf("%s: %s, %d splits; best %s\n", game, speedrunFormat(now-session.Started), len(session.Splits), speedrunFormat(store.Best[game]))
	default:
		fmt.Fprintln(os.Stderr, "JukaHub: speedrun: unknown command", verb)
		return true, 2
	}
	if err := speedrunSave(store); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: speedrun:", err)
		return true, 1
	}
	return true, 0
}

// speedrunSplitNames lists a run's split labels, used by the status view and
// by the CLI hint text.
func speedrunSplitNames(s *speedrunSession) []string {
	if s == nil {
		return nil
	}
	names := make([]string, 0, len(s.Splits))
	for _, split := range s.Splits {
		names = append(names, split.Name)
	}
	return names
}
