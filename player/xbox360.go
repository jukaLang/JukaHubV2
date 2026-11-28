package main

// xbox360.go — read-only recognition of Xbox 360 digital packages. The
// originals have no extension; their first four bytes say LIVE, PIRS or
// "CON ". A display name in the header titles them for Xenia Canary. Nothing
// here mounts, extracts or changes a package.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	xbox360HeaderBytes = 0x2000
	xbox360NameOffset  = 0x0411
	xbox360NameRoom    = 0x900
	xbox360TitleOffset = 0x1691
	xbox360TitleRoom   = 0x80
)

type xbox360Game struct {
	Path  string
	Kind  string
	Title string
}

// xbox360PackageInfo reads a package header prefix. It needs only the first
// 0x2000 bytes, so a large game file is never read into memory.
func xbox360PackageInfo(header []byte) (kind, title string, ok bool) {
	if len(header) < xbox360HeaderBytes {
		return "", "", false
	}
	switch string(header[:4]) {
	case "LIVE", "PIRS", "CON ":
		kind = strings.TrimSpace(string(header[:4]))
	default:
		return "", "", false
	}
	readField := func(offset, room int) string {
		if offset+room > len(header) {
			return ""
		}
		field := header[offset : offset+room]
		if i := bytes.IndexByte(field, 0); i >= 0 {
			field = field[:i]
		}
		field = bytes.TrimSpace(field)
		if !utf8.Valid(field) {
			return ""
		}
		return strings.TrimSpace(string(field))
	}
	title = readField(xbox360NameOffset, xbox360NameRoom)
	if title == "" {
		title = readField(xbox360TitleOffset, xbox360TitleRoom)
	}
	if title == "" {
		title = "Xbox 360 " + kind + " package"
	}
	return kind, title, true
}

// listXbox360 scans one folder for extensionless STFS packages. It follows no
// symlinks and accepts a bounded header read on each candidate.
func listXbox360(dir string) []xbox360Game {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []xbox360Game
	for _, entry := range entries {
		if entry.IsDir() || strings.Contains(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		header := make([]byte, xbox360HeaderBytes)
		n, _ := f.Read(header)
		_ = f.Close()
		kind, title, ok := xbox360PackageInfo(header[:n])
		if !ok {
			continue
		}
		out = append(out, xbox360Game{Path: path, Kind: kind, Title: title})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out
}

// handleListXbox360Command handles `JukaHub --list-xbox360 <folder>`.
func handleListXbox360Command(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--list-xbox360" {
		return false, 0
	}
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --list-xbox360 <Roms/XBOX360 folder>")
		return true, 2
	}
	games := listXbox360(args[1])
	if len(games) == 0 {
		fmt.Println("no Xbox 360 packages found")
		return true, 0
	}
	for _, g := range games {
		fmt.Printf("%s\t%s\t%s\n", g.Title, g.Kind, g.Path)
	}
	return true, 0
}
