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
