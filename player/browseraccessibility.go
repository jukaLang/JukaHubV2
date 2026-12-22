package main

// browseraccessibility.go — an accessibility pass over a web page.
//
// The pass collects the three things an assistive reader cares about most:
// the page's headings, its links, and the alt text of its pictures. It works
// from a styled document, a fetched page, a config or element on screen, or
// raw HTML, so tests and UI code can ask for it in whatever form they hold.

// browserAccessibility is the result of one accessibility pass.
type browserAccessibility struct {
	Headings  []string
	Links     []browserLink
	Images    []string
	ImageAlts []string
	Alts      []string
}
