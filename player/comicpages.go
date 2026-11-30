package main

// comicpages.go — the page-index half of a comic reader: find the images in a
// CBZ/ZIP or a plain folder, put them in the order a reader would show them,
// and group them into spreads. Nothing here decodes or renders an image, so a
// whole shelf can be indexed without opening a single page.

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const comicPageCap = 20000

var comicImageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".webp": true, ".bmp": true, ".avif": true,
}

// comicIsImage accepts a page and rejects the files archives accumulate:
// macOS resource forks, desktop metadata and hidden thumbnails.
func comicIsImage(name string) bool {
	name = strings.TrimPrefix(name, "./")
	if strings.HasPrefix(filepath.Base(name), ".") {
		return false
	}
	lower := strings.ToLower(name)
	if strings.Contains(lower, "__macosx") || strings.Contains(lower, "thumbs.db") || strings.Contains(lower, "desktop.ini") {
		return false
	}
	return comicImageExts[strings.ToLower(filepath.Ext(lower))]
}

// comicNumber reads one digit run at i, capped before int64 overflow, and
// returns the index just after it.
func comicNumber(s string, i int) (uint64, int) {
	var value uint64
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		if value < (1<<63-1)/10 {
			value = value*10 + uint64(s[i]-'0')
		}
		i++
	}
	// Leading zeros do not change the number but are still part of the run.
	if i-start > 19 {
		value = 1<<63 - 1
	}
	return value, i
}

// comicNaturalLess orders "page2" before "page10", unlike a plain string
// sort. Non-numeric bytes compare as-is, so two files differing only in case
// keep their directory order under a stable sort.
func comicNaturalLess(a, b string) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		aDigit, bDigit := a[i] >= '0' && a[i] <= '9', b[j] >= '0' && b[j] <= '9'
		if aDigit && bDigit {
			an, ni := comicNumber(a, i)
			bn, nj := comicNumber(b, j)
			if an != bn {
				return an < bn
			}
			i, j = ni, nj
			continue
		}
		if aDigit != bDigit {
			return !aDigit // a number sorts before a letter at the same place
		}
		if a[i] != b[j] {
			return a[i] < b[j]
		}
		i++
		j++
	}
	return i == len(a) && j < len(b)
}

func comicSortPages(names []string) {
	sort.SliceStable(names, func(i, j int) bool { return comicNaturalLess(names[i], names[j]) })
}

// comicSpreads groups pages for a two-page view. The cover stands alone;
// every later pair is ordered left-to-right or right-to-left.
func comicSpreads(pages []string, rtl, twoUp bool) [][]string {
	out := make([][]string, 0, (len(pages)+1)/2)
	if len(pages) == 0 {
		return out
	}
	if !twoUp {
		for _, page := range pages {
			out = append(out, []string{page})
		}
		return out
	}
	out = append(out, []string{pages[0]})
	for i := 1; i < len(pages); i += 2 {
		spread := []string{pages[i]}
		if i+1 < len(pages) {
			spread = append(spread, pages[i+1])
			if rtl {
				spread[0], spread[1] = spread[1], spread[0]
			}
		}
		out = append(out, spread)
	}
	return out
}

// comicZipPages reads only the archive index, not the page bytes.
func comicZipPages(path string) ([]string, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	var pages []string
	for _, f := range reader.File {
		if f.FileInfo().IsDir() || !comicIsImage(f.Name) {
			continue
		}
		if len(pages) >= comicPageCap {
			return nil, fmt.Errorf("more than %d pages in %s", comicPageCap, filepath.Base(path))
		}
		pages = append(pages, f.Name)
	}
	comicSortPages(pages)
	return pages, nil
}

func comicDirPages(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var pages []string
	for _, entry := range entries {
		if entry.IsDir() || !comicIsImage(entry.Name()) {
			continue
		}
		pages = append(pages, entry.Name())
	}
	comicSortPages(pages)
	return pages, nil
}

// comicPages accepts a CBZ/ZIP archive or a folder of loose pages.
func comicPages(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return comicDirPages(path)
	}
	return comicZipPages(path)
}

// handleComicPagesCommand handles `JukaHub --comic-pages <archive|folder>`,
// printing the reading order without opening a window.
func handleComicPagesCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--comic-pages" {
		return false, 0
	}
	if len(args) < 2 || len(args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --comic-pages <comic.cbz|folder> [ltr|rtl]")
		return true, 2
	}
	pages, err := comicPages(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: comic pages:", err)
		return true, 1
	}
	if len(args) == 3 && (args[2] == "ltr" || args[2] == "rtl") {
		for i, spread := range comicSpreads(pages, args[2] == "rtl", true) {
			fmt.Printf("%d\t%s\n", i+1, strings.Join(spread, " "))
		}
		return true, 0
	}
	for i, page := range pages {
		fmt.Printf("%d\t%s\n", i+1, page)
	}
	return true, 0
}
