package main

// webpage_pointer_events_test.go — `pointer-events: none` in hit testing.
//
// CSS makes an element declared pointer-events: none transparent to the
// pointer: it is not a tap target, and a tap goes to whatever is painted under
// it. The property is inherited, so an overlay switches its whole subtree off,
// while a descendant that declares pointer-events: auto is a target again. The
// reader's hits are collected from the layout, so these fixtures read them back
// the way the browser's tap path does.

import (
	"fmt"
	"testing"
)

func pointerPage(body string) string {
	return `<style>body{margin:0;font-size:16px}</style>` + body + `<p>tail</p>`
}

// pointerHrefs lists the destinations the page offers as cursor stops.
func pointerHrefs(layout *webLayout) []string {
	var out []string
	for _, hit := range layout.Links {
		if hit.Href != "" {
			out = append(out, hit.Href)
		}
	}
	return out
}

func pointerHasHref(layout *webLayout, href string) bool {
	for _, got := range pointerHrefs(layout) {
		if got == href {
			return true
		}
	}
	return false
}

// pointerOverlayPage stacks a link over another one. The overlay is positioned
// over the whole card, so both cover the same point; property decides which is
// the tap target.
const pointerOverlayPage = `<style>
	body{margin:0;font-size:16px}
	.card{position:relative;height:120px}
	.under{display:block;width:300px;height:60px}
	.over{position:absolute;top:0;left:0;width:300px;height:120px;background:rgba(0,0,0,.15)%s}
</style>
<div class="card"><a class="under" href="/under">underneath</a><a class="over" href="/over">overlay</a></div>`

// TestWebPointerEventsOverlayFallsThrough proves a link declared
// pointer-events: none is not a cursor stop while the link it covers is one,
// which is what makes a tap on the overlay reach the page beneath it.
func TestWebPointerEventsOverlayFallsThrough(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("pointer-overlay-none", pointerPage(fmt.Sprintf(pointerOverlayPage, ";pointer-events:none")))

	if pointerHasHref(layout, "/over") {
		t.Fatalf("a pointer-events: none overlay is still a tap target; stops=%v", pointerHrefs(layout))
	}
	if !pointerHasHref(layout, "/under") {
		t.Fatalf("the link under the overlay is not a tap target; stops=%v", pointerHrefs(layout))
	}
}

// TestWebPointerEventsWaivedOverlayIsAStop is the control for the overlay
// fixture: with the property back at auto the overlay is the stop, so the test
// above fails for the property and not for the markup.
func TestWebPointerEventsWaivedOverlayIsAStop(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("pointer-overlay-auto", pointerPage(fmt.Sprintf(pointerOverlayPage, ";pointer-events:auto")))

	if !pointerHasHref(layout, "/over") {
		t.Fatalf("an overlay with pointer-events: auto is not a tap target; stops=%v", pointerHrefs(layout))
	}
}

// TestWebPointerEventsInherited proves the property reaches the descendants of
// the element that declares it: the overlay's child link is not a stop.
func TestWebPointerEventsInherited(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := pointerPage(`<div style="pointer-events:none"><a href="/child">childlink</a></div>`)
	_, layout := h.load("pointer-inherited", html)

	if pointerHasHref(layout, "/child") {
		t.Fatalf("a link inside a pointer-events: none element is still a tap target; stops=%v", pointerHrefs(layout))
	}
}

// TestWebPointerEventsAutoReenablesChild proves a descendant may opt back in:
// pointer-events: auto inside a none ancestor is a tap target again, as in a
// page whose decorative overlay passes one control through.
func TestWebPointerEventsAutoReenablesChild(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := pointerPage(`<div style="pointer-events:none"><a href="/child" style="pointer-events:auto">childlink</a><a href="/other">otherlink</a></div>`)
	_, layout := h.load("pointer-auto-child", html)

	if !pointerHasHref(layout, "/child") {
		t.Fatalf("pointer-events: auto did not re-enable the child; stops=%v", pointerHrefs(layout))
	}
	if pointerHasHref(layout, "/other") {
		t.Fatalf("the sibling that inherited none is a tap target; stops=%v", pointerHrefs(layout))
	}
}

// TestWebPointerEventsImageLink proves the property covers the picture-only
// link path too, so an image swapped in by a hover or overlay is not a stop.
func TestWebPointerEventsImageLink(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := pointerPage(`<a href="/photo" style="pointer-events:none"><img src="` + clickPixelGIF + `" width="160" height="90" alt="Cover"></a>`)
	_, layout := h.load("pointer-image-link", html)

	if pointerHasHref(layout, "/photo") {
		t.Fatalf("a pointer-events: none image link is still a tap target; stops=%v", pointerHrefs(layout))
	}
}

// TestWebPointerEventsControl proves a form control declared pointer-events:
// none does not swallow a tap either.
func TestWebPointerEventsControl(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := pointerPage(`<form><input type="checkbox" name="off" style="pointer-events:none"></form>`)
	_, layout := h.load("pointer-control", html)

	for _, hit := range layout.Links {
		if hit.Control != nil && hit.Control.Kind == "check" {
			t.Fatalf("a pointer-events: none checkbox is still a tap target: %+v", hit.Box)
		}
	}
}
