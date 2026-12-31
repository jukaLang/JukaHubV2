package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func chatHeaderTestRect(x, y, w, h int32) sdl.Rect {
	return sdl.Rect{X: x, Y: y, W: w, H: h}
}

// The tab strip's chips (the name, People and Share) take the pad's focus:
// Up from the conversation lands on the rightmost chip, Left and Right walk
// the chips on screen, and only drawn chips can be focused.
func TestChatHeaderChipFocus(t *testing.T) {
	oldShare, oldPeople, oldName := chatHeaderShareRect, chatHeaderMembersRect, chatNameRect
	oldFocus := chatHeaderChipFocus
	defer func() {
		chatHeaderShareRect, chatHeaderMembersRect, chatNameRect = oldShare, oldPeople, oldName
		chatHeaderChipFocus = oldFocus
	}()

	chatHeaderClear()
	chatHeaderShareRect, chatHeaderMembersRect, chatNameRect = chatHeaderTestRect(10, 20, 80, 32), chatHeaderTestRect(100, 20, 90, 32), chatHeaderTestRect(200, 20, 70, 32)

	if !chatHeaderEnter() {
		t.Fatal("Enter found no chips with all three drawn")
	}
	if chatHeaderChipFocus != chatHeaderName {
		t.Fatalf("Enter focused chip %d, want the name (rightmost)", chatHeaderChipFocus)
	}
	chatHeaderMove(-1)
	if chatHeaderChipFocus != chatHeaderPeople {
		t.Fatalf("Left from the name went to chip %d, want People", chatHeaderChipFocus)
	}
	chatHeaderMove(-1)
	if chatHeaderChipFocus != chatHeaderShare {
		t.Fatalf("Left from People went to chip %d, want Share", chatHeaderChipFocus)
	}
	chatHeaderMove(-1)
	if chatHeaderChipFocus != chatHeaderShare {
		t.Fatalf("Left at the end moved to chip %d, want to stay on Share", chatHeaderChipFocus)
	}
	chatHeaderMove(1)
	if chatHeaderChipFocus != chatHeaderPeople {
		t.Fatalf("Right from Share went to chip %d, want People", chatHeaderChipFocus)
	}
	chatHeaderMove(1)
	chatHeaderMove(1)
	if chatHeaderChipFocus != chatHeaderName {
		t.Fatalf("Right past the end went to chip %d, want to stay on the name", chatHeaderChipFocus)
	}

	// A narrow strip that drops the People chip never focuses it.
	chatHeaderClear()
	chatHeaderMembersRect = sdl.Rect{}
	if !chatHeaderEnter() {
		t.Fatal("Enter found no chips with Share and the name drawn")
	}
	chatHeaderMove(-1)
	if chatHeaderChipFocus != chatHeaderShare {
		t.Fatalf("Left went to chip %d, want Share (People is off screen)", chatHeaderChipFocus)
	}
	chatHeaderMove(1)
	if chatHeaderChipFocus != chatHeaderName {
		t.Fatalf("Right went to chip %d, want the name (People is off screen)", chatHeaderChipFocus)
	}

	// With no chip drawn, Enter declines so the pad can go to the top bar.
	chatHeaderClear()
	chatHeaderShareRect, chatHeaderMembersRect, chatNameRect = sdl.Rect{}, sdl.Rect{}, sdl.Rect{}
	if chatHeaderEnter() {
		t.Fatal("Enter focused a chip that is not drawn")
	}
	if chatHeaderHasFocus() {
		t.Fatalf("focus left on chip %d with no chips drawn", chatHeaderChipFocus)
	}
	if chatHeaderMove(1) {
		t.Fatal("Move claimed focus when the pad is not on the strip")
	}
}
