package main

import "testing"

func TestWebFlexJustifyBetweenSpacingCentralized(t *testing.T) {
	lead, between := webFlexJustifyBetweenSpacing(10, 1)
	if lead != 10 || between != 0 {
		t.Fatalf("single item: lead=%d between=%d, want 10,0", lead, between)
	}
	lead, between = webFlexJustifyBetweenSpacing(10, 3)
	if lead != 0 || between != 5 {
		t.Fatalf("multi item: lead=%d between=%d, want 0,5", lead, between)
	}
}

func TestWebAncestorOverflowClipShouldSkipCentralized(t *testing.T) {
	doc := &webDocument{Boxes: map[int]webBoxInfo{}}
	doc.Boxes[3] = webBoxInfo{parent: 0}
	doc.Boxes[5] = webBoxInfo{parent: 3}
	l := &webLayouter{doc: doc, boxFloor: 5}
	cases := []struct {
		bi, id, ownBox, total int
		ownOverflow           bool
		want                  bool
	}{
		{0, 3, 7, 4, false, true},  // below the positioned layer floor
		{0, 7, 7, 4, false, true},  // the block's own box
		{3, 6, 7, 4, true, true},   // last box of an overflowing element
		{0, 6, 7, 4, false, false}, // ordinary ancestor, no skip
	}
	for _, c := range cases {
		got := l.webAncestorOverflowClipShouldSkip(c.bi, c.id, c.ownBox, c.ownOverflow, c.total)
		if got != c.want {
			t.Fatalf("bi=%d id=%d ownBox=%d ownOverflow=%v total=%d: got %v want %v",
				c.bi, c.id, c.ownBox, c.ownOverflow, c.total, got, c.want)
		}
	}
	l2 := &webLayouter{}
	if l2.webAncestorOverflowClipShouldSkip(0, 3, 7, false, 4) {
		t.Fatal("nil-ish floor (0) must not skip by layer")
	}
}
