package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func makeTestEPUBWithCover(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "book.epub")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	// cover image (written below)
	// Use a known 1x1 transparent PNG.
	realPNG := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
		0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
		0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49,
		0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}
	w2, _ := zw.Create("cover.png")
	w2.Write(realPNG)
	// OPF
	opf := `<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:title>Test</dc:title>
<meta name="cover" content="coverimg"/>
</metadata>
<manifest>
<item id="coverimg" href="cover.png" media-type="image/png" properties="cover-image"/>
</manifest>
<spine><itemref idref="c1"/></spine>
</package>`
	w3, _ := zw.Create("book.opf")
	w3.Write([]byte(opf))
	container := `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:container"><rootfiles><rootfile full-path="book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`
	w4, _ := zw.Create("META-INF/container.xml")
	w4.Write([]byte(container))
	// dummy html
	w5, _ := zw.Create("ch1.html")
	w5.Write([]byte("<html><body>hi</body></html>"))
	// fix manifest idref
	opf = stringsReplace(opf, "c1", "ch1")
	_ = opf
	zw.Close()
	return path
}

func stringsReplace(s, old, new string) string { return bytesReplace(s, old, new) }
func bytesReplace(s, old, new string) string {
	return string(bytes.ReplaceAll([]byte(s), []byte(old), []byte(new)))
}

func TestBookCoverEPUB(t *testing.T) {
	path := makeTestEPUBWithCover(t)
	data, mime, err := feExtractBookCover(path)
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("no cover bytes")
	}
	if mime != "image/png" {
		t.Fatalf("mime = %s", mime)
	}
	img, err := feBookCoverImage(path)
	if err != nil || img == nil {
		t.Fatalf("image decode: %v", err)
	}
}

func TestBookCoverUnsupportedDoesNotCrash(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.txt")
	os.WriteFile(path, []byte("hello"), 0o644)
	if _, _, err := feExtractBookCover(path); err == nil {
		t.Fatal("expected error for non-book")
	}
	// empty epub
	bad := filepath.Join(dir, "bad.epub")
	os.WriteFile(bad, []byte("not a zip"), 0o644)
	// should not panic
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panicked: %v", r)
			}
		}()
		_, _, _ = feExtractBookCover(bad)
	}()
	// feIsBookFile
	if !feIsBookFile(bad) {
		t.Fatal("epub should be book")
	}
	if feIsBookFile(path) {
		t.Fatal("txt should not be book")
	}
}
