package main

import "testing"

func TestBrowserFindRowTextJoinsRuns(t *testing.T) {
	row := webRow{Runs: []webRunPos{
		{Text: "hello"},
		{Text: "world", SpaceBefore: 4},
	}}
	if got := browserFindRowText(row); got != "hello world" {
		t.Fatalf("got %q, want %q", got, "hello world")
	}
}

func TestBrowserFindScanFindsMatchingRows(t *testing.T) {
	layout := &webLayout{
		RowH: 16,
		Rows: []webRow{
			{Runs: []webRunPos{{Text: "nothing here"}}},
			{Runs: []webRunPos{{Text: "needle in haystack"}}},
		},
	}
	rows := browserFindScan(layout, "needle")
	if len(rows) != 1 || rows[0] != 1 {
		t.Fatalf("rows=%v, want [1]", rows)
	}
	if rows := browserFindScan(layout, "  "); rows != nil {
		t.Fatalf("blank query should return nil, got %v", rows)
	}
}
