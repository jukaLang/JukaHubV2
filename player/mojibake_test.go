package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An editor that reads UTF-8 as Windows-1252 and saves it again turns a dash or
// a middle dot into two or three letters, which then reach the screen.
func TestNoDoubleEncodedTextInSources(t *testing.T) {
	// Built from code points so this file does not match itself.
	bad := []string{
		string([]rune{0x00e2, 0x20ac}), // a dash, quote or ellipsis
		string([]rune{0x00c2, 0x00b7}), // a middle dot
		string([]rune{0x00e2, 0x2020}), // an arrow
		string([]rune{0x00e2, 0x201d}), // a box-drawing rule
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			for _, b := range bad {
				if strings.Contains(line, b) {
					t.Errorf("%s:%d: double-encoded UTF-8: %s", name, i+1, strings.TrimSpace(line))
					break
				}
			}
		}
	}
}
