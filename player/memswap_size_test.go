package main

import "testing"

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
