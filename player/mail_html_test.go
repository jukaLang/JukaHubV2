package main

// mail_html_test.go — an HTML mail drawn by the browser engine, with the
// pictures it embeds: the message's own parts (Content-ID) become data: URIs,
// and an attachment that is an HTML page or a picture gets a page of its own.

import (
	"encoding/base64"
	"strings"
	"testing"
)

// TestMailHTMLKeepsEmbeddedPictures parses a real multipart/related message:
// the cid: reference becomes a data: URI, so the engine draws the logo without
// ever reaching the network, and the part is not listed as a file.
func TestMailHTMLKeepsEmbeddedPictures(t *testing.T) {
	img := []byte("\x89PNG\r\n\x1a\nnot-a-real-png")
	raw := "MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/related; boundary=\"RR\"; type=\"text/html\"\r\n\r\n" +
		"--RR\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" +
		`<html><body><p>Hello <b>there</b></p><img src="cid:Logo@Example" alt="logo"></body></html>` + "\r\n" +
		"--RR\r\nContent-Type: image/png\r\nContent-ID: <Logo@Example>\r\n" +
		"Content-Disposition: inline; filename=\"logo.png\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		base64.StdEncoding.EncodeToString(img) + "\r\n--RR--\r\n"

	b := mailParseBody([]byte(raw), false)
	if !b.FromHTML || !strings.Contains(b.HTML, "<b>there</b>") {
		t.Fatalf("html body: %+v", b)
	}
	if !strings.Contains(b.HTML, "data:image/png;base64,") {
		t.Fatalf("the embedded picture is not a data URI: %s", b.HTML)
	}
	if strings.Contains(strings.ToLower(b.HTML), "cid:") {
		t.Fatalf("a cid: reference reached the engine: %s", b.HTML)
	}
	if len(b.Attachments) != 1 || !b.Attachments[0].Inline {
		t.Fatalf("the inline part must be marked inline: %+v", b.Attachments)
	}

	// Show images off keeps what the message itself carries: nothing is
	// fetched for a data: URI, and it is the only way the logo shows at all.
	withTracker := b.HTML + `<img src="https://tracker.example/pixel.png">`
	off := mailSafeHTML(withTracker, false)
	if !strings.Contains(off, "data:image/png;base64,") {
		t.Errorf("Show images off dropped the embedded logo: %s", off)
	}
	if strings.Contains(off, "tracker.example") {
		t.Errorf("Show images off kept a remote picture: %s", off)
	}
	if on := mailSafeHTML(withTracker, true); !strings.Contains(on, "tracker.example") {
		t.Errorf("Show images on dropped the remote picture: %s", on)
	}
}

// TestMailAttachmentPagesGoThroughTheEngine: an attached HTML page is sanitised
// and drawn as a page, a text file is escaped into one, a picture becomes a
// data: URI, and a type the engine cannot draw is refused rather than opened
// as garbage.
func TestMailAttachmentPagesGoThroughTheEngine(t *testing.T) {
	prevShow := mailUI.showImages
	mailUI.showImages = false
	t.Cleanup(func() { mailUI.showImages = prevShow })

	html := mailAttachment{Name: "page.html", Type: "text/html", Charset: "utf-8"}
	v, err := mailAttachmentPage(html, []byte(`<h1>Hi</h1><script>alert(1)</script><a href="javascript:x()">a</a>`))
	if err != nil || v.kind != "html" {
		t.Fatalf("html page: %+v %v", v, err)
	}
	if !strings.Contains(v.html, "<h1>Hi</h1>") || strings.Contains(v.html, "<script") || strings.Contains(v.html, "javascript:") {
		t.Errorf("html page not sanitised: %s", v.html)
	}

	text := mailAttachment{Name: "notes.txt", Type: "text/plain", Charset: "utf-8"}
	v, err = mailAttachmentPage(text, []byte("<b>not markup</b>\r\nline"))
	if err != nil || v.kind != "text" || !strings.Contains(v.html, "&lt;b&gt;not markup&lt;/b&gt;") {
		t.Errorf("text page: %+v %v", v, err)
	}

	pic := mailAttachment{Name: `a"b.png`, Type: "image/png"}
	v, err = mailAttachmentPage(pic, []byte("\x89PNG\r\n\x1a\nxx"))
	if err != nil || v.kind != "image" || !strings.Contains(v.html, "data:image/png;base64,") {
		t.Fatalf("picture page: %+v %v", v, err)
	}
	if strings.Contains(v.html, `alt="a"b.png"`) {
		t.Errorf("the file name must be escaped into the page: %s", v.html)
	}

	pdf := mailAttachment{Name: "doc.pdf", Type: "application/pdf"}
	if _, err := mailAttachmentPage(pdf, []byte("%PDF-1.7")); err == nil {
		t.Error("a PDF must be refused, not drawn as a page")
	}
	if _, err := mailAttachmentPage(mailAttachment{Name: "empty.html", Type: "text/html"}, nil); err == nil {
		t.Error("an empty HTML attachment has no page")
	}
}
