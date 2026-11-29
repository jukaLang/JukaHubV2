package main

// timecapsule.go — sealed notes that only reveal themselves after a date.
// This is a toy, not a vault: the text sits in a local JSON file in plain
// sight. The guard is the date check the reader applies, so a note cannot be
// opened by accident early; anyone with the file can read it directly.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const capsuleStoreFile = "timecapsule.json"

type capsuleNote struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	SealedUntil time.Time `json:"sealedUntil"`
	Created     time.Time `json:"created"`
	Opened      bool      `json:"opened"`
}

type capsuleStore struct {
	Notes []capsuleNote `json:"notes"`
}

// capsuleID is stable for a title created at a given instant, so a retry
// cannot produce a second note with a different name.
func capsuleID(title string, created time.Time) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(title)) + "|" + created.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(sum[:])[:10]
}

// capsuleAdd validates and appends one note. An empty title or message, or a
// date that has already passed, is refused: the point is to seal something
// for later, not to write an empty card.
func capsuleAdd(store *capsuleStore, title, body string, until, now time.Time) (string, error) {
	if store == nil {
		return "", errors.New("no capsule box")
	}
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	if title == "" || body == "" {
		return "", errors.New("a capsule needs a title and a message")
	}
	if !until.After(now) {
		return "", errors.New("the opening date must be in the future")
	}
	for _, note := range store.Notes {
		if strings.EqualFold(note.Title, title) && note.SealedUntil.Equal(until) {
			return note.ID, nil
		}
	}
	id := capsuleID(title, now)
	store.Notes = append(store.Notes, capsuleNote{
		ID: id, Title: title, Body: body, SealedUntil: until, Created: now,
	})
	return id, nil
}

// capsuleIsSealed reports whether now is still before the opening date.
func capsuleIsSealed(note capsuleNote, now time.Time) bool {
	return now.Before(note.SealedUntil)
}

// capsuleOpen reveals one note. An unknown id and a still-sealed note are
// both refused; opening marks the note so the list can show it was read.
func capsuleOpen(store *capsuleStore, id string, now time.Time) (capsuleNote, bool) {
	if store == nil {
		return capsuleNote{}, false
	}
	for i := range store.Notes {
		if store.Notes[i].ID != id {
			continue
		}
		if capsuleIsSealed(store.Notes[i], now) {
			return capsuleNote{}, false
		}
		store.Notes[i].Opened = true
		return store.Notes[i], true
	}
	return capsuleNote{}, false
}

// capsuleList renders the box without leaking a sealed note's text.
func capsuleList(store capsuleStore, now time.Time) []string {
	var lines []string
	for _, note := range store.Notes {
		label := "sealed"
		if !capsuleIsSealed(note, now) {
			label = "open"
		}
		read := ""
		if note.Opened {
			read = ", opened"
		}
		lines = append(lines, fmt.Sprintf("%s\t%s\t%s until %s%s", note.ID, label, note.Title,
			note.SealedUntil.Format("2006-01-02"), read))
	}
	return lines
}

func capsuleStorePath() string { return filepath.Join("data", capsuleStoreFile) }

func capsuleLoad() capsuleStore {
	data, err := os.ReadFile(capsuleStorePath())
	if err != nil {
		return capsuleStore{}
	}
	var store capsuleStore
	if err := json.Unmarshal(data, &store); err != nil {
		return capsuleStore{}
	}
	return store
}

func capsuleSave(store capsuleStore) error {
	if err := os.MkdirAll(filepath.Dir(capsuleStorePath()), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(capsuleStorePath(), data, 0o644)
}

// handleTimeCapsuleCommand handles
// `JukaHub --time-capsule seal <title> <YYYY-MM-DD> <message>`,
// `--time-capsule list` and `--time-capsule open <id>`.
func handleTimeCapsuleCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--time-capsule" {
		return false, 0
	}
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --time-capsule <seal|list|open> ...")
		return true, 2
	}
	now := time.Now()
	store := capsuleLoad()
	switch args[1] {
	case "seal":
		if len(args) != 5 {
			fmt.Fprintln(os.Stderr, "usage: JukaHub --time-capsule seal <title> <YYYY-MM-DD> <message>")
			return true, 2
		}
		until, err := time.ParseInLocation("2006-01-02", args[3], time.Local)
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: time capsule:", err)
			return true, 1
		}
		id, err := capsuleAdd(&store, args[2], args[4], until, now)
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: time capsule:", err)
			return true, 1
		}
		fmt.Println("Sealed as", id)
	case "list":
		for _, line := range capsuleList(store, now) {
			fmt.Println(line)
		}
	case "open":
		if len(args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: JukaHub --time-capsule open <id>")
			return true, 2
		}
		note, ok := capsuleOpen(&store, args[2], now)
		if !ok {
			fmt.Fprintln(os.Stderr, "JukaHub: time capsule: unknown or still sealed")
			return true, 1
		}
		fmt.Printf("%s\n\n%s\n", note.Title, note.Body)
	default:
		fmt.Fprintln(os.Stderr, "JukaHub: time capsule: unknown command", args[1])
		return true, 2
	}
	if err := capsuleSave(store); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: time capsule:", err)
		return true, 1
	}
	return true, 0
}
