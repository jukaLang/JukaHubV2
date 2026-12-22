package main

import "testing"

func TestSimulated1GBCgroupBudget(t *testing.T) {
	// A 1 GB cgroup with 880 MB used leaves 144 MB, even when the host
	// reports plenty of MemAvailable.
	if got := effectiveAvailMB(400, 1024, 880); got != 144 {
		t.Fatalf("effective available = %d MB, want 144 MB", got)
	}
	if got := effectiveAvailMB(400, 1024, 750); got != 274 {
		t.Fatalf("effective available = %d MB, want 274 MB", got)
	}
}

func TestCgroupParsing(t *testing.T) {
	if _, ok := parseCgroupLimit("max\n"); ok {
		t.Fatal("max must mean no limit")
	}
	if limit, ok := parseCgroupLimit("1073741824\n"); !ok || limit != 1073741824 {
		t.Fatalf("1 GiB limit = %d ok=%v", limit, ok)
	}
	if used, ok := parseCgroupUsage("922746880\n"); !ok || used != 922746880 {
		t.Fatalf("usage = %d ok=%v", used, ok)
	}
}
