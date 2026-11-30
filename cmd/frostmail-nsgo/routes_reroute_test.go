//go:build !js

package main

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// TestMovedDraftReplacesItsHistoryEntry: after a move gives the compose
// window's draft a new ID (ADR-0065), Lodge's address names the new draft
// and replaces the old entry, so Back does not go to the deleted draft.
func TestMovedDraftReplacesItsHistoryEntry(t *testing.T) {
	cx := core.NewRoot(core.RootOptions{})
	w := &workspace{cx: cx, overlay: core.NewSignal(cx, (*panel)(nil)), rerouted: core.NewSignal(cx, 0)}
	w.overlay.Set(&panel{render: func(*core.Scope) core.Node { return nil }})
	w.routePanel("/compose/1")
	before := w.location()
	w.rerouteDraft("/compose/2")
	after := w.location()
	if after.path != "/compose/2" || after.title != "Compose" {
		t.Fatalf("location after the move = %+v; want /compose/2, Compose", after)
	}
	if replace, _ := historyStep(before, after); !replace {
		t.Errorf("the move adds a history entry (%+v after %+v); want the entry replaced", after, before)
	}
	// Another window is another place.
	w.overlay.Set(&panel{render: func(*core.Scope) core.Node { return nil }})
	w.routePanel("/compose/3")
	if replace, _ := historyStep(after, w.location()); replace {
		t.Error("another compose window replaces the history entry; want a new one")
	}
}
