package main

import "testing"

func TestByteOrderedStoreEvictsUnderBytePressure(t *testing.T) {
	store := newByteOrderedStore[string, int](100, 10, func(v int) int64 { return int64(v) }, nil)
	store.put("a", 6)
	store.put("b", 6)
	if n, b := store.stats(); n != 1 || b != 6 {
		t.Fatalf("stats = %d entries, %d bytes; want 1 entry, 6 bytes", n, b)
	}
	if _, ok := store.get("a"); ok {
		t.Fatal("oldest entry survived byte pressure")
	}
	if _, ok := store.get("b"); !ok {
		t.Fatal("newest entry was evicted")
	}
}
