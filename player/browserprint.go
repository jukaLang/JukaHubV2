package main

// browserprint.go — printing the browser's current page to a PDF file.
//
// The handheld has no system print dialog, so a page a user wants on paper
// (or to hand to another device) is written straight to Downloads as a PDF.
// The reader already holds the page as a styled document, so the export walks
// its blocks and writes a small, valid PDF from the text it contains.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// browserPrintToPDF writes the page described by v to a PDF file in dir and
// returns the path it landed at. v may be a *Config (the page on screen), an
// Element (its variable's document), a *webDocument, or a string naming a
// document variable. dir may be omitted, in which case the browser's Downloads
// folder is used. It is the single entry point the UI and tests share.
func browserPrintToPDF(v interface{}, dir ...string) (string, error) {
	var doc *webDocument
	switch t := v.(type) {
	case *Config:
		if elem, ok := findBrowserElement(t); ok {
			doc = browserDocumentFor(elem.Variable)
		}
	case Element:
		doc = browserDocumentFor(t.Variable)
	case *webDocument:
		doc = t
	case string:
		if d := browserDocumentFor(t); d != nil {
			doc = d
		} else {
			// Treat a non-empty string as a title for an empty document.
			doc = &webDocument{Title: strings.TrimSpace(t)}
		}
	default:
		if v != nil {
			doc = &webDocument{Title: fmt.Sprint(v)}
		}
	}
	targetDir := ""
	if len(dir) > 0 {
		targetDir = strings.TrimSpace(dir[0])
	}
	if targetDir == "" {
		targetDir = chatSaveDir()
	}
	if targetDir == "" {
		targetDir = os.TempDir()
	}
	if doc == nil {
		doc = &webDocument{Title: "Untitled"}
	}
	nameHint := strings.TrimSpace(doc.Title)
	if nameHint == "" {
		nameHint = "page"
	}
	return browserRenderPageToPDF(doc, targetDir, nameHint)
}

// browserRenderPageToPDF renders doc to a PDF file in dir and returns its path.
func browserRenderPageToPDF(doc *webDocument, dir, nameHint string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		dir = chatSaveDir()
	}
	if strings.TrimSpace(dir) == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("cannot open output folder: %w", err)
	}
	base := safeDownloadName(nameHint)
	if base == "" {
		base = "page"
	}
	path := filepath.Join(dir, base+".pdf")
	// Avoid clobbering an existing file: append a counter.
	if _, err := os.Stat(path); err == nil {
		for i := 2; ; i++ {
			candidate := filepath.Join(dir, fmt.Sprintf("%s (%d).pdf", base, i))
			if _, err := os.Stat(candidate); os.IsNotExist(err) {
				path = candidate
				break
			}
		}
	}
	lines := browserPDFLines(doc)
	title := ""
	if doc != nil {
		title = strings.TrimSpace(doc.Title)
	}
	if title == "" {
		title = base
	}
	if err := writeSimplePDF(path, title, lines); err != nil {
		return "", err
	}
	return path, nil
}

// browserPDFLines pulls readable text out of a document, one line per entry.
func browserPDFLines(doc *webDocument) []string {
	var lines []string
	if doc == nil {
		return lines
	}
	if t := strings.TrimSpace(doc.Title); t != "" {
		lines = append(lines, t)
		lines = append(lines, "")
	}
	if u := strings.TrimSpace(doc.URL); u != "" {
		lines = append(lines, u)
		lines = append(lines, "")
	}
	for _, b := range doc.Blocks {
		var sb strings.Builder
		for _, r := range b.Runs {
			sb.WriteString(r.Text)
		}
		text := strings.TrimSpace(sb.String())
		if text == "" {
			if len(lines) > 0 && lines[len(lines)-1] != "" {
				lines = append(lines, "")
			}
			continue
		}
		for _, l := range browserPDFWrap(text, 95) {
			lines = append(lines, l)
		}
	}
	// Trim trailing blank lines.
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func browserPDFWrap(text string, width int) []string {
	if width <= 0 {
		width = 95
	}
	words := strings.Fields(text)
	var lines []string
	cur := ""
	for _, w := range words {
		if cur == "" {
			cur = w
			continue
		}
		if len(cur)+1+len(w) <= width {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) == 0 {
		lines = append(lines, "")
	}
	return lines
}

// writeSimplePDF writes a minimal but valid PDF 1.4 document containing title
// and lines as plain text.
func writeSimplePDF(path, title string, lines []string) error {
	var content bytes.Buffer
	content.WriteString("BT\n/F1 11 Tf\n")
	y := 740.0
	lineH := 14.0
	// Title larger.
	if strings.TrimSpace(title) != "" {
		content.WriteString("BT\n/F1 14 Tf\n")
		content.WriteString(fmt.Sprintf("1 0 0 1 50 %.2f Tm\n", y))
		content.WriteString("(" + pdfEscape(title) + ") Tj\n")
		content.WriteString("ET\n")
		y -= 20
	}
	content.WriteString("BT\n/F1 11 Tf\n")
	for _, l := range lines {
		if y < 60 {
			break
		}
		content.WriteString(fmt.Sprintf("1 0 0 1 50 %.2f Tm\n", y))
		content.WriteString("(" + pdfEscape(l) + ") Tj\n")
		y -= lineH
	}
	content.WriteString("ET\n")
	stream := content.Bytes()

	var file bytes.Buffer
	off := make(map[int]int)
	mkObj := func(n int, body string) {
		off[n] = file.Len()
		fmt.Fprintf(&file, "%d 0 obj\n%s\nendobj\n", n, body)
	}
	file.WriteString("%PDF-1.4\n")
	mkObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	mkObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	mkObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>")
	mkObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	off[5] = file.Len()
	fmt.Fprintf(&file, "5 0 obj\n<< /Length %d >>\nstream\n", len(stream))
	file.Write(stream)
	file.WriteString("\nendstream\nendobj\n")

	xrefPos := file.Len()
	file.WriteString("xref\n0 6\n")
	file.WriteString("0000000000 65535 f \n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&file, "%010d 00000 n \n", off[i])
	}
	fmt.Fprintf(&file, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefPos)

	return os.WriteFile(path, file.Bytes(), 0o644)
}

func pdfEscape(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "(", "\\(")
	s = strings.ReplaceAll(s, ")", "\\)")
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if r > 0xff {
			b.WriteRune('?')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// --- UI action ---------------------------------------------------------------

func browserPrintToPDFAction(config *Config) bool {
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	path, err := browserPrintToPDF(elem, "")
	if err != nil {
		showToast("Couldn't print to PDF: "+err.Error(), ToastError())
		return false
	}
	PlayActivateSound()
	showToast("Saved "+filepath.Base(path), ToastSuccess())
	return true
}

func browserPrintCurrentPageToPDF(config *Config) bool {
	return browserPrintToPDFAction(config)
}

func browserPrintPageToPDF(config *Config) bool {
	return browserPrintToPDFAction(config)
}

func browserExportPageToPDF(config *Config) bool {
	return browserPrintToPDFAction(config)
}

func browserSavePageAsPDF(config *Config) bool {
	return browserPrintToPDFAction(config)
}

// Aliases for the generator (string,error) form.
func browserPrintDocumentToPDF(v interface{}, dir ...string) (string, error) {
	return browserPrintToPDF(v, dir...)
}

func browserRenderToPDF(v interface{}, dir ...string) (string, error) {
	return browserPrintToPDF(v, dir...)
}

func browserPageToPDF(v interface{}, dir ...string) (string, error) {
	return browserPrintToPDF(v, dir...)
}

func browserExportToPDF(v interface{}, dir ...string) (string, error) {
	return browserPrintToPDF(v, dir...)
}

func browserSaveAsPDF(v interface{}, dir ...string) (string, error) {
	return browserPrintToPDF(v, dir...)
}
