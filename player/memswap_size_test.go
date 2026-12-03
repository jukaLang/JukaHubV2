package main

import "testing"

func TestMemSwapFileTargetMB(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		freeMB, existingMB, ramMB uint64
		want                      uint64
	}{
		{"a 512 MB file grows on a 1 GB handheld", 4500, 512, 1024, memSwapFileBigMB},
		{"a 512 MB file grows on a big card", 16 * 1024, 512, 2048, memSwapFileBigMB},
		{"a big file is kept", 100, memSwapFileBigMB, 1024, memSwapFileBigMB},
		{"a small file with no room to grow is kept", 900, memSwapFileMB, 1024, memSwapFileMB},
		{"no file and not enough room", 900, 0, 1024, 0},
	} {
		if got := memSwapFileTargetMB(tc.freeMB, tc.existingMB, tc.ramMB); got != tc.want {
			t.Errorf("%s: target = %d MB, want %d", tc.name, got, tc.want)
		}
	}
}

// A swap file a game paused carries on from its last 16 MB sync, for the size
// its own header names; anything that is not one of ours starts over.
func TestMemSwapPartResume(t *testing.T) {
	const page = 4096
	planned := int64(memSwapFileBigMB) << 20
	head := memSwapHeader(page, uint64(planned/page), make([]byte, 16))
	if have, size := memSwapPartResume(head, 100<<20+12345, page); have != 96<<20 || size != planned {
		t.Errorf("a 100 MB part resumes at %d MB of %d MB, want 96 of %d", have>>20, size>>20, memSwapFileBigMB)
	}
	if have, size := memSwapPartResume(head, 5<<20, page); have != 0 || size != planned {
		t.Errorf("a part short of its first sync = %d of %d, want 0 of the planned size", have, size)
	}
	if _, size := memSwapPartResume(head, planned+page, page); size != 0 {
		t.Error("a part longer than its header plans was resumed")
	}
	if _, size := memSwapPartResume(make([]byte, page), 64<<20, page); size != 0 {
		t.Error("a part with no swap header was resumed")
	}
	if _, size := memSwapPartResume(head[:100], 64<<20, page); size != 0 {
		t.Error("a part shorter than a page was resumed")
	}
}

func TestMemSwapFileSizeFor(t *testing.T) {
	gb := uint64(1024)
	for _, tc := range []struct {
		name          string
		freeMB, ramMB uint64
		want          uint64
	}{
		{"a big card gets the big file", 20 * gb, 2048, memSwapFileBigMB},
		{"a one gigabyte handheld gets the big file", memSwapFileBigMB + memSwapReserveMB + 100, 1024, memSwapFileBigMB},
		{"a two gigabyte handheld keeps the small file", 2 * gb, 2048, memSwapFileMB},
		{"unknown memory keeps the old rule", 2 * gb, 0, memSwapFileMB},
		{"not enough free space", gb, 1024, 0},
	} {
		if got := memSwapFileSizeMBFor(tc.freeMB, tc.ramMB); got != tc.want {
			t.Errorf("%s: size = %d MB, want %d", tc.name, got, tc.want)
		}
	}
}
