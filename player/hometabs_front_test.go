package main

import "testing"

// TestHomeTabsFrontIsFirstAndVisible pins the Front page as the default first
// tab, and the old stored order's migration: an order written before Front
// page existed gets it at the front without disturbing any other tab.
func TestHomeTabsFrontIsFirstAndVisible(t *testing.T) {
	wasShown, wasRaw, wasOK := homeTabs.shown, homeTabs.shownRaw, homeTabs.shownOK
	t.Cleanup(func() { homeTabs.shown, homeTabs.shownRaw, homeTabs.shownOK = wasShown, wasRaw, wasOK })
	homeTabs.shown, homeTabs.shownRaw, homeTabs.shownOK = nil, "", false
	if homeTabOrder[0] != homeTabFront {
		t.Fatalf("first tab = %q, want %q", homeTabOrder[0], homeTabFront)
	}
	if got := homeTabLabel(homeTabFront); got != "Front page" {
		t.Fatalf("Front page label = %q", got)
	}
	order, hidden := parseHomeTabsShown("recent,main,games,-entertainment,smarthome,favourites,collections,tools")
	if len(order) == 0 || order[0] != homeTabFront {
		t.Fatalf("old order did not put Front page first: %v", order)
	}
	if hidden[homeTabFront] {
		t.Fatal("Front page should be shown by default")
	}
	if order[1] != homeTabRecent || order[2] != homeTabMain || order[3] != homeTabGames || !hidden[homeTabEntertainment] {
		t.Fatalf("old order changed: %v hidden=%v", order, hidden)
	}
	if _, hidden := parseHomeTabsShown("-front,recent,main"); !hidden[homeTabFront] {
		t.Fatal("explicit -front did not hide Front page")
	}
	vis := homeTabsVisible(nil)
	if len(vis) == 0 || vis[0] != homeTabFront {
		t.Fatalf("default visible tabs = %v, want Front page first", vis)
	}
}

// TestHomeTabsSearchRectSitsAboveTheBody checks the bar's geometry: inside
// the page's width, above the body, with a real height and the body's top
// lowered by the same band so the bar never covers the first row.
func TestHomeTabsSearchRectSitsAboveTheBody(t *testing.T) {
	h := &HomeLayout{Width: 1280, Height: 720}
	body := h.tabsBody(&homeTabsLevel{key: homeTabMain})
	sr := h.tabsSearchRect(body)
	if sr.W <= 0 || sr.H <= 0 || sr.Y >= body.Y {
		t.Fatalf("search rect %+v is not above body %+v", sr, body)
	}
	if sr.Y+sr.H > body.Y {
		t.Fatalf("search rect %+v overlaps body %+v", sr, body)
	}
	if sr.X < body.X || sr.X+sr.W > body.X+body.W {
		t.Fatalf("search rect %+v leaves the page width %+v", sr, body)
	}
	if sr.W > scaleX(720, h.Width) {
		t.Fatalf("search rect width %d exceeds the 720 px cap", sr.W)
	}
}
