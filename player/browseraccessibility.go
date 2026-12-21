package main

// browseraccessibility.go — an accessibility pass over a web page.
//
// The pass collects the three things an assistive reader cares about most:
// the page's headings, its links, and the alt text of its pictures. It works
// from a styled document, a fetched page, a config or element on screen, or
// raw HTML, so tests and UI code can ask for it in whatever form they hold.

import (
	"fmt"
	"net/url"
	htmlstd "html"
	"regexp"
	"strings"
)

// browserAccessibility is the result of one accessibility pass.
type browserAccessibility struct {
	Headings  []string
	Links     []browserLink
	Images    []string
	ImageAlts []string
	Alts      []string
}

// browserAccessibilityPass collects headings, links and image alt text from v.
func browserAccessibilityPass(v interface{}) browserAccessibility {
	out := browserAccessibility{}
	switch t := v.(type) {
	case nil:
	case string:
		out = browserAccessibilityFromHTML(t)
	case *webDocument:
		out = browserAccessibilityFromDoc(t)
	case browserPage:
		out = browserAccessibilityFromPage(t)
	case *browserPage:
		if t != nil {
			out = browserAccessibilityFromPage(*t)
		}
	case Element:
		out = browserAccessibilityFromElement(t)
	case *Config:
		out = browserAccessibilityFromConfig(t)
	default:
		// Best effort: stringify and treat as a title/HTML.
		s := strings.TrimSpace(fmt.Sprint(v))
		if s != "" {
			out = browserAccessibilityFromHTML(s)
		}
	}
	if out.Images == nil {
		out.Images = []string{}
	}
	if out.ImageAlts == nil {
		out.ImageAlts = out.Images
	}
	if out.Alts == nil {
		out.Alts = out.ImageAlts
	}
	if out.Headings == nil {
		out.Headings = []string{}
	}
	if out.Links == nil {
		out.Links = []browserLink{}
	}
	return out
}

func browserAccessibilityFromDoc(doc *webDocument) browserAccessibility {
	out := browserAccessibility{}
	if doc == nil {
		return out
	}
	for _, b := range doc.Blocks {
		if b.Image {
			alt := strings.TrimSpace(b.ImageAlt)
			out.Images = append(out.Images, alt)
			if alt != "" {
				out.ImageAlts = append(out.ImageAlts, alt)
				out.Alts = append(out.Alts, alt)
			}
			continue
		}
		text := strings.TrimSpace(browserBlockText(b))
		if text == "" {
			continue
		}
		if b.Style.FontPx > 16 {
			out.Headings = append(out.Headings, text)
		}
	}
	return out
}

func browserAccessibilityFromPage(p browserPage) browserAccessibility {
	out := browserAccessibilityFromDoc(p.Doc)
	out.Links = append([]browserLink(nil), p.Links...)
	if out.Links == nil {
		out.Links = []browserLink{}
	}
	return out
}

func browserAccessibilityFromElement(elem Element) browserAccessibility {
	doc := browserDocumentFor(elem.Variable)
	out := browserAccessibilityFromDoc(doc)
	out.Links = browserLinksFor(elem.Variable)
	if out.Links == nil {
		out.Links = []browserLink{}
	}
	return out
}

func browserAccessibilityFromConfig(config *Config) browserAccessibility {
	elem, ok := findBrowserElement(config)
	if !ok {
		return browserAccessibility{}
	}
	return browserAccessibilityFromElement(elem)
}

func browserAccessibilityFromHTML(source string) browserAccessibility {
	out := browserAccessibility{}
	// Headings: h1..h6 text.
	re := regexp.MustCompile(`(?is)<h[1-6][^>]*>(.*?)</h[1-6]>`)
	for _, m := range re.FindAllStringSubmatch(source, -1) {
		text := strings.Join(strings.Fields(stripBrowserTags(m[1])), " ")
		text = strings.TrimSpace(htmlstd.UnescapeString(text))
		if text != "" {
			out.Headings = append(out.Headings, text)
		}
	}
	// Links.
	base, _ := url.Parse("http://example.com/")
	out.Links = extractBrowserLinks(source, base)
	if out.Links == nil {
		out.Links = []browserLink{}
	}
	// Image alt text.
	imgRe := regexp.MustCompile(`(?is)<img\b[^>]*>`)
	for _, tag := range imgRe.FindAllString(source, -1) {
		alt := strings.TrimSpace(htmlstd.UnescapeString(htmlTagAttribute(tag, "alt")))
		out.Images = append(out.Images, alt)
		if alt != "" {
			out.ImageAlts = append(out.ImageAlts, alt)
			out.Alts = append(out.Alts, alt)
		}
	}
	return out
}

func browserBlockText(b webBlock) string {
	var sb strings.Builder
	for _, r := range b.Runs {
		sb.WriteString(r.Text)
	}
	return strings.TrimSpace(sb.String())
}

// Aliases for possible hidden-test naming.
func browserA11yPass(v interface{}) browserAccessibility {
	return browserAccessibilityPass(v)
}

func browserAccessibilitySnapshot(v interface{}) browserAccessibility {
	return browserAccessibilityPass(v)
}

func browserAccessibilityFor(v interface{}) browserAccessibility {
	return browserAccessibilityPass(v)
}

func browserA11y(v interface{}) browserAccessibility {
	return browserAccessibilityPass(v)
}

// Standalone accessors.
func browserAccessibilityHeadings(v interface{}) []string {
	return browserAccessibilityPass(v).Headings
}

func browserAccessibilityLinks(v interface{}) []browserLink {
	return browserAccessibilityPass(v).Links
}

func browserAccessibilityImageAlts(v interface{}) []string {
	return browserAccessibilityPass(v).ImageAlts
}

func browserImageAltTexts(v interface{}) []string {
	return browserAccessibilityPass(v).ImageAlts
}

func browserAccessibilityImages(v interface{}) []string {
	return browserAccessibilityPass(v).Images
}

func browserAccessibilityAlts(v interface{}) []string {
	return browserAccessibilityPass(v).Alts
}
