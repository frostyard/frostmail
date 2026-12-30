package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type testComposeWindow struct{ application.Window }

func TestRebindCompose(t *testing.T) {
	h := newHost(func(string) string { return "" }, nil)
	a, b := &testComposeWindow{}, &testComposeWindow{}
	h.open["compose-1"], h.open["compose-2"] = a, b
	h.composing[1], h.composing[2] = "compose-1", "compose-2"
	if err := h.rebindCompose("compose-1", 1, 2); err == nil {
		t.Fatal("claimed a draft already open in another window")
	}
	if err := h.rebindCompose("compose-1", 2, 3); err == nil {
		t.Fatal("rebound a window that does not hold the old draft")
	}
	if h.composeWindowLocked(1) != a || h.composeWindowLocked(2) != b {
		t.Fatal("a refusal changed which windows hold the drafts")
	}
	if err := h.rebindCompose("compose-1", 1, 3); err != nil {
		t.Fatal(err)
	}
	if h.composeWindowLocked(3) != a || h.composeWindowLocked(1) != a {
		t.Fatal("both drafts must be held while discard is pending")
	}
	h.releaseCompose("compose-2", 1, 3)
	if h.composeWindowLocked(1) != a {
		t.Fatal("another window released the old draft")
	}
	h.releaseCompose("compose-1", 1, 3)
	if h.composeWindowLocked(3) != a || h.composeWindowLocked(1) != nil {
		t.Fatal("the same window did not take the new draft")
	}
}
