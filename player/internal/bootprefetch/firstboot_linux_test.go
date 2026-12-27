//go:build linux

package bootprefetch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFirstOfBoot(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	if !firstOfBoot(marker, 100) {
		t.Fatal("the first start was not the first")
	}
	if !firstOfBoot(marker, 100) {
		t.Fatal("a re-exec of the first start lost its place")
	}
	if firstOfBoot(marker, 200) {
		t.Fatal("a later start counted as the first")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if !firstOfBoot(marker, 200) {
		t.Fatal("after a boot cleared the marker, the next start was not the first")
	}
	if firstOfBoot(filepath.Join(marker, "below", "a-file"), 300) {
		t.Fatal("a marker that cannot be made counted as a first start")
	}
}

func TestSleepRestore(t *testing.T) {
	if !sleepRestore([]string{"JukaHub", "--sleep-restore"}) || sleepRestore([]string{"JukaHub"}) || sleepRestore([]string{"JukaHub", "--os-session"}) {
		t.Fatal("wrong runs taken for the sleep restore")
	}
}
