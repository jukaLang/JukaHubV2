package main

// bootchecks_test.go — the once-per-boot low storage notice.

import (
	"errors"
	"strings"
	"testing"
)

func TestBootStorageSpaceNote(t *testing.T) {
	free := int64(100 << 20)
	note, warning := bootStorageSpaceNote("card", free, nil)
	if note != "only "+bootFormatBytes(free)+" free" {
		t.Fatalf("low note = %q", note)
	}
	if !strings.Contains(warning, "almost full") || !strings.Contains(warning, bootFormatBytes(free)) {
		t.Fatalf("low warning = %q, want it to name the free space", warning)
	}

	roomy := int64(1 << 30)
	note, warning = bootStorageSpaceNote("card", roomy, nil)
	if warning != "" || note != bootFormatBytes(roomy)+" free" {
		t.Fatalf("roomy note/warning = %q / %q", note, warning)
	}

	note, warning = bootStorageSpaceNote("card", 0, errors.New("statfs failed"))
	if warning != "" || note != "card is writable" {
		t.Fatalf("unknown space note/warning = %q / %q", note, warning)
	}
}
