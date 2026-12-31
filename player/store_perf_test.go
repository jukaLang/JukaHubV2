package main

// store_perf_test.go — benchmarks for the shared JSON state-store primitives.
// Run with: go test . -run '^$' -bench 'Benchmark(AtomicWrite|StoreJSON)' -benchtime=200ms

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
)

func benchmarkStorePayload(size int) []byte {
	type row struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
		Note  string `json:"note"`
	}
	rows := make([]row, size/128)
	for i := range rows {
		rows[i] = row{ID: i, Title: fmt.Sprintf("entry %d", i), Note: "some note text with <angle> & symbols"}
	}
	b, err := json.Marshal(rows)
	if err != nil {
		panic(err)
	}
	return b
}

func BenchmarkAtomicWriteSmall(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "state.json")
	data := []byte(`{"version":1,"items":["alpha","beta","gamma"]}`)
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		updated := append([]byte(nil), data...)
		updated[len(updated)-2] = byte('0' + i%10)
		if err := AtomicWrite(path, updated, 0o644); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAtomicWriteLarge(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "state.json")
	doc := make([]byte, 256*1024)
	for i := range doc {
		doc[i] = 'a'
	}
	doc[0], doc[len(doc)-1] = '{', '}'
	b.SetBytes(int64(len(doc)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc[len(doc)-2] = byte('0' + i%10)
		if err := AtomicWrite(path, doc, 0o644); err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkRows() []map[string]any {
	rows := make([]map[string]any, 500)
	for i := range rows {
		rows[i] = map[string]any{"id": i, "title": "a game title", "note": "line one\nline two"}
	}
	return rows
}

func BenchmarkStoreJSONMarshalIndent(b *testing.B) {
	rows := benchmarkRows()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := json.MarshalIndent(rows, "", "  "); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStoreJSONMarshal(b *testing.B) {
	rows := benchmarkRows()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := json.Marshal(rows); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStoreJSONNoEscape(b *testing.B) {
	rows := benchmarkRows()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := marshalStoreJSON(rows); err != nil {
			b.Fatal(err)
		}
	}
}
