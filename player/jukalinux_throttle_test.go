package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestJlxLoginWaitStartsAfterFreeTriesAndDoubles(t *testing.T) {
	jlxLoginTracks = map[string]*jlxLoginTrack{}
	now := time.Now()
	for i := 0; i < jlxLoginFreeTries-1; i++ {
		jlxLoginMiss("a", now)
		if w := jlxLoginWait("a", now); w != 0 {
			t.Fatalf("waited %v after %d misses", w, i+1)
		}
	}
	jlxLoginMiss("a", now)
	if w := jlxLoginWait("a", now); w != jlxLoginWaitBase {
		t.Fatalf("first wait = %v", w)
	}
	jlxLoginMiss("a", now)
	if w := jlxLoginWait("a", now); w != 2*jlxLoginWaitBase {
		t.Fatalf("second wait = %v", w)
	}
	for i := 0; i < 20; i++ {
		jlxLoginMiss("a", now)
	}
	if w := jlxLoginWait("a", now); w != jlxLoginWaitMax {
		t.Fatalf("wait not capped: %v", w)
	}
	if w := jlxLoginWait("b", now); w != 0 {
		t.Fatal("another account waits too")
	}
	if w := jlxLoginWait("a", now.Add(jlxLoginWaitMax+time.Second)); w != 0 {
		t.Fatal("the wait never ends")
	}
	jlxLoginClear("a")
	if jlxLoginWait("a", now) != 0 {
		t.Fatal("clear kept the wait")
	}
}

func TestJlxMovePathLeavesAnExistingDestinationAlone(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	for _, d := range []string{src, dst} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(src, "a"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dst, "mine")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := jlxMovePath(src, dst); err == nil {
		t.Fatal("moving onto a non-empty folder should fail")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("the existing item was deleted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(src, "a")); err != nil {
		t.Fatalf("the source was lost: %v", err)
	}
}
