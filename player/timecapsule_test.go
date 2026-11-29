package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTimeCapsule(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	until := now.AddDate(0, 1, 0)
	var store capsuleStore
	id, err := capsuleAdd(&store, "  Hello  ", " A message ", until, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 10 || capsuleID("hello", now) != id {
		t.Fatalf("id = %q", id)
	}
	if _, err := capsuleAdd(&store, "", "body", until, now); err == nil {
		t.Fatal("an empty title was accepted")
	}
	if _, err := capsuleAdd(&store, "Past", "body", now, now); err == nil {
		t.Fatal("a note sealed in the past was accepted")
	}
	if again, err := capsuleAdd(&store, "Hello", " A message ", until, now); err != nil || again != id {
		t.Fatalf("retry = %q, %v", again, err)
	}

	if _, ok := capsuleOpen(&store, id, now); ok {
		t.Fatal("a sealed note opened early")
	}
	lines := capsuleList(store, now)
	if len(lines) != 1 || !strings.Contains(lines[0], "sealed") || strings.Contains(lines[0], "A message") {
		t.Fatalf("sealed list = %v", lines)
	}
	note, ok := capsuleOpen(&store, id, until.Add(time.Second))
	if !ok || note.Body != "A message" || !note.Opened {
		t.Fatalf("opened = %+v, %v", note, ok)
	}
	if _, ok := capsuleOpen(&store, id, until.Add(time.Second)); !ok {
		t.Fatal("an opened note refused a second read")
	}
	if _, ok := capsuleOpen(&store, "unknown", until); ok {
		t.Fatal("an unknown id opened")
	}
	lines = capsuleList(store, until)
	if !strings.Contains(lines[0], "opened") {
		t.Fatalf("opened list = %v", lines)
	}
}

func TestTimeCapsuleFile(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()

	tomorrow := time.Now().AddDate(0, 0, 2)
	if handled, code := handleTimeCapsuleCommand([]string{"--time-capsule", "seal", "Later", tomorrow.Format("2006-01-02"), "hello"}); !handled || code != 0 {
		t.Fatalf("seal = %v, %d", handled, code)
	}
	if _, err := os.Stat(filepath.Join(dir, "data", capsuleStoreFile)); err != nil {
		t.Fatal(err)
	}
	loaded := capsuleLoad()
	if len(loaded.Notes) != 1 || loaded.Notes[0].Title != "Later" {
		t.Fatalf("loaded = %+v", loaded)
	}
	if handled, code := handleTimeCapsuleCommand([]string{"--time-capsule", "list"}); !handled || code != 0 {
		t.Fatalf("list = %v, %d", handled, code)
	}
	if handled, code := handleTimeCapsuleCommand([]string{"--time-capsule", "open", loaded.Notes[0].ID}); !handled || code != 1 {
		t.Fatalf("early open = %v, %d", handled, code)
	}
}
