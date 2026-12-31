package main

// cardspace_home_test.go — Home's card space line: the widget tile for the
// Widgets and Carousel Homes, the Main row for the Tabs Home, and the count
// the Empty trash sheet shows. Only the low state puts either of them there.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCardSpaceHomeTileOnlyWhenLow(t *testing.T) {
	const mb = int64(1 << 20)

	tile, ok := cardSpaceHomeTile(20*mb, true, false)
	if !ok {
		t.Fatal("a low card made no Home tile")
	}
	if tile.Ref != "w:cardspace" || tile.ID != HomeFocusID("w:cardspace") || tile.Kind != homeTileWidget {
		t.Fatalf("tile = %+v, want the cardspace widget", tile)
	}
	if _, ok := cardSpaceHomeTile(300*mb, true, false); ok {
		t.Fatal("a card with room made a tile")
	}
	if _, ok := cardSpaceHomeTile(20*mb, false, false); ok {
		t.Fatal("an unknown reading made a tile")
	}
	if _, ok := cardSpaceHomeTile(20*mb, true, true); ok {
		t.Fatal("edit mode made a tile, which could then be stored")
	}
}

func TestHomeTabsCardSpaceRowOnlyWhenLow(t *testing.T) {
	set := func(free int64, known bool) {
		cardSpace.mu.Lock()
		cardSpace.free, cardSpace.known = free, known
		cardSpace.mu.Unlock()
	}
	set(0, false)
	defer set(0, false)

	set(20<<20, true)
	row, ok := homeTabsCardSpaceRow()
	if !ok {
		t.Fatal("a low card made no Main row")
	}
	if row.Key != "x:cardspace" || row.Activate == nil {
		t.Fatalf("row = %+v, want a pressable card space row", row)
	}
	if !strings.Contains(row.Sub, "20.0 MB") {
		t.Fatalf("row subtitle = %q, want the free space", row.Sub)
	}

	set(300<<20, true)
	if _, ok := homeTabsCardSpaceRow(); ok {
		t.Fatal("a card with room made a Main row")
	}
}

// The background writers' pause is said on the row too, not only in the toast
// that named it once (cardspace.go).
func TestCardSpaceRowSubNamesTheStoppedWriters(t *testing.T) {
	if got := cardSpaceRowSub(20<<20, false); strings.Contains(got, "background") {
		t.Fatalf("subtitle = %q, want no pause while the writers run", got)
	}
	got := cardSpaceRowSub(20<<20, true)
	if !strings.Contains(got, "20.0 MB") || !strings.Contains(got, "background work paused") {
		t.Fatalf("subtitle = %q, want the free space and the pause", got)
	}
	if !strings.Contains(got, "empty the trash") {
		t.Fatalf("subtitle = %q, want the press", got)
	}
}

func TestCardSpaceTrashUseCountsNestedFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "folder", "a.bin"), make([]byte, 1024), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.bin"), make([]byte, 512), 0o644); err != nil {
		t.Fatal(err)
	}
	items, bytes := cardSpaceTrashUse(dir)
	if items != 2 || bytes != 1536 {
		t.Fatalf("trash use = %d items, %d bytes; want 2 and 1536", items, bytes)
	}
	if items, bytes := cardSpaceTrashUse(filepath.Join(dir, "missing")); items != 0 || bytes != 0 {
		t.Fatalf("missing trash = %d items, %d bytes", items, bytes)
	}
}
