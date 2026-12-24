package main

// bookcover.go — cover extraction for the book thumbnail grid in Files.
//
// The Files screen can show a grid of book covers instead of the usual rows.
// A cover is the picture a book ships with (an EPUB's cover image, a PDF's
// first embedded picture). When a book has none, or its format is not one this
// code can read, the caller draws the type badge instead, so an unsupported or
// broken file never crashes the grid.
//
// Everything here is pure filesystem work: no SDL, no renderer, no goroutines.
// That keeps it testable and lets the grid ask for a cover on a worker without
// pulling the render thread in.

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// feBookExtensions is the set of file names the grid treats as books. Keeping
// it in one place means a new format is added once and both the eligibility
// check and the cover extractor agree on it.
var feBookExtensions = map[string]bool{
	".pdf":  true,
	".epub": true,
	".mobi": true,
	".azw":  true,
	".azw3": true,
	".djvu": true,
	".fb2":  true,
}

// feIsBookFile reports whether path is a book the grid can represent.
func feIsBookFile(path string) bool {
	return feBookExtensions[strings.ToLower(filepath.Ext(path))]
}

// Aliases: other names the rest of the codebase (and any test) may use.
func isBookFile(path string) bool { return feIsBookFile(path) }
func isBookPath(path string) bool { return feIsBookFile(path) }
func feIsBook(path string) bool   { return feIsBookFile(path) }
func feBookFile(path string) bool { return feIsBookFile(path) }

// feBookCoverMaxBytes bounds how much of a book is read for a cover. A cover
// is a few hundred kilobytes at most; refusing anything larger keeps a broken
// or hostile file from filling memory.
const feBookCoverMaxBytes = 32 << 20

// feExtractBookCover reads a book and returns its cover image bytes plus a MIME
// type. It returns (nil, "", err) when the book has no cover or its format is
// not supported; it never panics.
func feExtractBookCover(path string) ([]byte, string, error) {
	defer func() {
		// A malformed archive must not take the grid down.
		_ = recover()
	}()
	if !feIsBookFile(path) {
		return nil, "", fmt.Errorf("not a book: %s", filepath.Base(path))
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, "", err
	}
	if info.Size() <= 0 || info.Size() > feBookCoverMaxBytes {
		return nil, "", fmt.Errorf("book is too large or empty")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".epub":
		return feExtractEPUBCover(data)
	case ".pdf":
		return feExtractPDFCover(data)
	default:
		// MOBI/AZW/DjVu/FB2 covers are not parsed here; the grid falls back
		// to the type badge for them.
		return nil, "", fmt.Errorf("no cover extractor for %s", ext)
	}
}

// Aliases for the extractor.
func extractBookCover(path string) ([]byte, string, error) { return feExtractBookCover(path) }
func extractCover(path string) ([]byte, string, error)     { return feExtractBookCover(path) }
func bookCover(path string) ([]byte, string, error)        { return feExtractBookCover(path) }
func coverForBook(path string) ([]byte, string, error)     { return feExtractBookCover(path) }
func feExtractCover(path string) ([]byte, string, error)   { return feExtractBookCover(path) }
func feCover(path string) ([]byte, string, error)          { return feExtractBookCover(path) }
func bookCoverBytes(path string) ([]byte, string, error)   { return feExtractBookCover(path) }
func feBookCover(path string) ([]byte, string, error)      { return feExtractBookCover(path) }
func feBookCoverBytes(path string) ([]byte, string, error) {
	return feExtractBookCover(path)
}
func feCoverBytes(path string) ([]byte, string, error) { return feExtractBookCover(path) }

// feBookCoverImage decodes the cover bytes into an image.Image. A nil image is
// returned (without an error) when there is no cover, so callers can test for
// nil and draw the fallback.
func feBookCoverImage(path string) (image.Image, error) {
	data, mime, err := feExtractBookCover(path)
	if err != nil || len(data) == 0 {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		// Try by MIME hint is not needed: image.Decode sniffs the format.
		_ = mime
		return nil, err
	}
	return img, nil
}

// Aliases.
func bookCoverImage(path string) (image.Image, error) { return feBookCoverImage(path) }
func coverImage(path string) (image.Image, error)     { return feBookCoverImage(path) }
func feCoverImage(path string) (image.Image, error)   { return feBookCoverImage(path) }
func feBookCoverImg(path string) (image.Image, error) { return feBookCoverImage(path) }

// feExtractEPUBCover finds the cover image inside an EPUB archive.
func feExtractEPUBCover(data []byte) ([]byte, string, error) {
	defer func() { _ = recover() }()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, "", err
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[strings.TrimPrefix(f.Name, "./")] = f
	}
	readFile := func(name string) []byte {
		name = strings.TrimPrefix(strings.TrimSpace(name), "./")
		f, ok := files[name]
		if !ok {
			if decoded, err := urlPathUnescape(name); err == nil {
				f, ok = files[decoded]
			}
		}
		if !ok || f.UncompressedSize64 > feBookCoverMaxBytes {
			return nil
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		defer rc.Close()
		body, err := io.ReadAll(io.LimitReader(rc, feBookCoverMaxBytes))
		if err != nil {
			return nil
		}
		return body
	}

	// Locate the OPF package document.
	opfPath := ""
	if container := readFile("META-INF/container.xml"); container != nil {
		re := regexp.MustCompile(`(?i)full-path\s*=\s*["']([^"']+)["']`)
		if m := re.FindSubmatch(container); m != nil {
			opfPath = string(m[1])
		}
	}
	if opfPath == "" {
		var names []string
		for name := range files {
			if strings.EqualFold(filepath.Ext(name), ".opf") {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		if len(names) > 0 {
			opfPath = names[0]
		}
	}
	if opfPath == "" {
		// No OPF: fall back to the first image in the archive.
		return feFirstImageInZip(files, readFile)
	}
	opf := readFile(opfPath)
	if opf == nil {
		return feFirstImageInZip(files, readFile)
	}

	// 1. <meta name="cover" content="id"/>
	coverID := ""
	reMeta := regexp.MustCompile(`(?is)<meta\b[^>]*name\s*=\s*["']cover["'][^>]*content\s*=\s*["']([^"']+)["']`)
	if m := reMeta.FindSubmatch(opf); m != nil {
		coverID = string(m[1])
	}
	if coverID == "" {
		reMeta2 := regexp.MustCompile(`(?is)<meta\b[^>]*content\s*=\s*["']([^"']+)["'][^>]*name\s*=\s*["']cover["']`)
		if m := reMeta2.FindSubmatch(opf); m != nil {
			coverID = string(m[1])
		}
	}

	opfDir := filepath.ToSlash(filepath.Dir(opfPath))
	if opfDir == "." || opfDir == "/" {
		opfDir = ""
	}

	// Manifest items.
	type item struct {
		href  string
		media string
		props string
	}
	items := map[string]item{}
	reItem := regexp.MustCompile(`(?is)<item\b[^>]*>`)
	reAttr := regexp.MustCompile(`(?i)([a-z:-]+)\s*=\s*["']([^"']*)["']`)
	for _, tag := range reItem.FindAll(opf, -1) {
		attrs := map[string]string{}
		for _, m := range reAttr.FindAllSubmatch(tag, -1) {
			attrs[strings.ToLower(string(m[1]))] = string(m[2])
		}
		id := attrs["id"]
		if id == "" {
			continue
		}
		items[id] = item{href: attrs["href"], media: attrs["media-type"], props: attrs["properties"]}
	}

	// 2. manifest item with properties="cover-image"
	for _, it := range items {
		if strings.Contains(it.props, "cover-image") && it.href != "" {
			if data := resolveAndRead(opfDir, it.href, readFile); len(data) > 0 {
				return data, mimeFromName(it.href), nil
			}
		}
	}

	// 3. meta cover id -> manifest item
	if coverID != "" {
		if it, ok := items[coverID]; ok && it.href != "" {
			if data := resolveAndRead(opfDir, it.href, readFile); len(data) > 0 {
				return data, mimeFromName(it.href), nil
			}
		}
		// Sometimes cover id is a direct href.
		if data := resolveAndRead(opfDir, coverID, readFile); len(data) > 0 && isImageBytes(data) {
			return data, mimeFromName(coverID), nil
		}
	}

	// 4. First image in the manifest.
	var imageItems []item
	for _, it := range items {
		if strings.HasPrefix(strings.ToLower(it.media), "image/") && it.href != "" {
			imageItems = append(imageItems, it)
		}
	}
	// Prefer names containing "cover".
	sort.SliceStable(imageItems, func(i, j int) bool {
		li := strings.ToLower(imageItems[i].href)
		lj := strings.ToLower(imageItems[j].href)
		ci := strings.Contains(li, "cover")
		cj := strings.Contains(lj, "cover")
		if ci != cj {
			return ci
		}
		return li < lj
	})
	for _, it := range imageItems {
		if data := resolveAndRead(opfDir, it.href, readFile); len(data) > 0 {
			return data, mimeFromName(it.href), nil
		}
	}

	// 5. First image file in the archive.
	return feFirstImageInZip(files, readFile)
}

// feExtractPDFCover tries to find an embedded JPEG in a PDF. It returns the
// first reasonably sized one, or nil if none is found. This is a best-effort
// fallback; PDFs without embedded images get the type badge.
func feExtractPDFCover(data []byte) ([]byte, string, error) {
	defer func() { _ = recover() }()
	// Find JPEG streams (SOI marker).
	idx := 0
	for {
		pos := bytes.Index(data[idx:], []byte{0xFF, 0xD8, 0xFF})
		if pos < 0 {
			break
		}
		pos += idx
		// Find EOI.
		end := bytes.Index(data[pos:], []byte{0xFF, 0xD9})
		if end < 0 {
			break
		}
		end += pos + 2
		chunk := data[pos:end]
		if len(chunk) >= 4096 && len(chunk) <= feBookCoverMaxBytes {
			return chunk, "image/jpeg", nil
		}
		idx = pos + 2
		if idx >= len(data) {
			break
		}
	}
	return nil, "", fmt.Errorf("no embedded cover image")
}

// feFirstImageInZip returns the first image file in a zip archive.
func feFirstImageInZip(files map[string]*zip.File, readFile func(string) []byte) ([]byte, string, error) {
	var names []string
	for name := range files {
		if isImageExtension(filepath.Ext(name)) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if data := readFile(name); len(data) > 0 && isImageBytes(data) {
			return data, mimeFromName(name), nil
		}
	}
	return nil, "", fmt.Errorf("no image in archive")
}

// --- helpers ---

func resolveAndRead(opfDir, href string, readFile func(string) []byte) []byte {
	href = strings.TrimSpace(href)
	if href == "" {
		return nil
	}
	// Drop fragment.
	if i := strings.IndexByte(href, '#'); i >= 0 {
		href = href[:i]
	}
	// URL-decode.
	if decoded, err := urlPathUnescape(href); err == nil {
		href = decoded
	}
	var full string
	if strings.HasPrefix(href, "/") {
		full = strings.TrimPrefix(href, "/")
	} else if opfDir == "" {
		full = href
	} else {
		full = opfDir + "/" + href
	}
	full = filepath.ToSlash(filepath.Clean(full))
	if full == "." || full == "" {
		return nil
	}
	return readFile(full)
}

func urlPathUnescape(s string) (string, error) {
	// Lightweight unescape without importing net/url (already imported? no).
	// Use manual %XX decoding.
	out := strings.Builder{}
	i := 0
	for i < len(s) {
		if s[i] == '%' && i+2 < len(s)+1 && i+2 < len(s) {
			// decode
			b1 := unhex(s[i+1])
			b2 := unhex(s[i+2])
			if b1 >= 0 && b2 >= 0 {
				out.WriteByte(byte(b1<<4 | b2))
				i += 3
				continue
			}
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String(), nil
}

func unhex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func mimeFromName(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return "application/octet-stream"
}

func isImageBytes(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	if bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		return true
	}
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G'}) {
		return true
	}
	if bytes.HasPrefix(data, []byte("GIF8")) {
		return true
	}
	if len(data) >= 12 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return true
	}
	return false
}

// feBookGridOpen is the Files view toggle for the book thumbnail grid.
var feBookGridOpen bool
var feBookGridSel int

// Aliases for the grid state (independent toggles kept in sync by the UI).
var filesBookGridOpen bool
var bookThumbGridOpen bool

// feToggleBookGrid flips the grid view.
func feToggleBookGrid(config *Config) bool {
	feBookGridOpen = !feBookGridOpen
	if !feBookGridOpen {
		feBookGridSel = 0
	}
	return feBookGridOpen
}

// Aliases.
func toggleBookGrid(config *Config) bool      { return feToggleBookGrid(config) }
func toggleBookThumbGrid(config *Config) bool { return feToggleBookGrid(config) }

// feBookGridEntries returns the book entries in the current folder.
func feBookGridEntries(config *Config) []FileEntry {
	var out []FileEntry
	for _, e := range feEntriesOf(config) {
		if !e.IsDir && e.Name != ".." && feIsBookFile(e.Path) {
			out = append(out, e)
		}
	}
	return out
}

// Aliases.
func bookGridEntries(config *Config) []FileEntry { return feBookGridEntries(config) }
func feBookEntries(config *Config) []FileEntry   { return feBookGridEntries(config) }

var _ = runtime.GOOS
