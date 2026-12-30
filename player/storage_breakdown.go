package main

// storage_breakdown.go — Storage usage breakdown (ROADMAP_LOG.md).
//
// Show a breakdown of storage usage by category.

import (
	"fmt"
)

// storageCategory is one usage bucket.
type storageCategory struct {
	Name  string
	Bytes int64
}

// storageBreakdown is the full report.
type storageBreakdown struct {
	Categories []storageCategory
	Total      int64
}

// storageBreakdownPercent returns the percentage for a category.
func storageBreakdownPercent(cat storageCategory, total int64) int {
	if total <= 0 {
		return 0
	}
	return int(cat.Bytes * 100 / total)
}

// storageBreakdownAdd adds a category.
func storageBreakdownAdd(b *storageBreakdown, name string, bytes int64) {
	if b == nil {
		return
	}
	b.Categories = append(b.Categories, storageCategory{Name: name, Bytes: bytes})
	b.Total += bytes
}

// storageBreakdownLabel formats a category line.
func storageBreakdownLabel(cat storageCategory, total int64) string {
	return fmt.Sprintf("%s: %d bytes (%d%%)", cat.Name, cat.Bytes, storageBreakdownPercent(cat, total))
}